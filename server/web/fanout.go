package web

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	"jst_dev/server/articles"
	"jst_dev/server/jst_log"
)

// One bridge per HTTP server. The first listener opens the upstream subscription
// and the last one releases it. Socket writes always run outside the bridge lock.
type realtime struct {
	management Management
	changes    directoryChanges
	ctx        context.Context
	nc         *nats.Conn
	js         nats.JetStreamContext
	log        *jst_log.Logger
	slow       time.Duration
	articles   *articles.Store

	mu    sync.Mutex
	feeds map[feedKey]*feed
}

func newRealtime(ctx context.Context, nc *nats.Conn, log *jst_log.Logger, slow time.Duration) (*realtime, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("realtime JetStream: %w", err)
	}
	return &realtime{ctx: ctx, nc: nc, js: js, log: log, slow: slow, feeds: make(map[feedKey]*feed)}, nil
}

type feedKey struct {
	kind, name   string
	user, filter string            // only for durable pull consumers
	audience     articles.Audience // cursors and snapshots belong to one draft scope
}

type clientKey struct {
	kind, target string
}

type listener struct {
	cursor  string
	client  *rtClient
	feed    *feed
	pattern string
}

type feed struct {
	index     articleIndex
	bridge    *realtime
	key       feedKey
	stop      func()
	listeners map[*listener]struct{}
	// Only KV feeds retain the latest revision per key, including tombstones.
	latest       map[string]kvRecord
	fullSnapshot []serverMsg // immutable until the next revision
	synced       bool
}

func compareRecords(a, b kvRecord) int { return cmp.Compare(a.rev, b.rev) }

type kvRecord struct {
	removed bool
	key     string
	rev     uint64
	msg     serverMsg
}

func (c *rtClient) listen(key feedKey, pattern string, startSeq uint64, batch int) {
	id := clientKey{key.kind, key.name}
	if key.kind == "sub" {
		id.target = pattern
	}
	b := c.srv
	b.mu.Lock()
	defer b.mu.Unlock()
	if old := c.listeners[id]; old != nil {
		if old.feed.key == key {
			if old.pattern != pattern {
				old.pattern = pattern
				if old.feed.synced {
					old.feed.replay(old)
				}
			}
			return
		}
		c.detach(id)
	}
	f := b.feeds[key]
	if f == nil {
		f = &feed{bridge: b, key: key, listeners: make(map[*listener]struct{})}
		if key.kind == "sub" {
			sub, err := b.nc.Subscribe(key.name, f.publishSubject)
			if err != nil {
				b.log.Error("subscribe %s: %v", key.name, err)
				return
			}
			f.stop = func() { _ = sub.Unsubscribe() }
		} else {
			ctx, cancel := context.WithCancel(b.ctx)
			f.stop = cancel
			go f.run(ctx, startSeq, batch)
		}
		b.feeds[key] = f
	}
	if f.index.idle != nil {
		f.index.idle.Stop()
		f.index.idle = nil
	}
	l := &listener{client: c, feed: f, pattern: pattern, cursor: c.resume}
	c.listeners[id] = l
	f.listeners[l] = struct{}{}
	if f.synced {
		f.replay(l)
	}
}

// detach is called with the bridge locked.
func (c *rtClient) detach(id clientKey) {
	l := c.listeners[id]
	delete(c.listeners, id)
	f := l.feed
	delete(f.listeners, l)
	if len(f.listeners) == 0 && c.srv.feeds[f.key] == f {
		if f.key.kind == "index" && c.srv.ctx.Err() == nil {
			f.keepForResume()
			return
		}
		delete(c.srv.feeds, f.key)
		f.stop()
	}
}

func (c *rtClient) handleUnsub(target string) {
	c.srv.mu.Lock()
	defer c.srv.mu.Unlock()
	for id := range c.listeners {
		if id.target == target && id.kind != "auth" {
			c.detach(id)
		}
	}
}

func (c *rtClient) unsubscribeAll() {
	c.srv.mu.Lock()
	defer c.srv.mu.Unlock()
	for id := range c.listeners {
		c.detach(id)
	}
}

func (f *feed) publishSubject(msg *nats.Msg) {
	if !json.Valid(msg.Data) {
		return
	}
	f.bridge.mu.Lock()
	defer f.bridge.mu.Unlock()
	for l := range f.listeners {
		if subjectMatch(l.pattern, msg.Subject) {
			l.client.send(serverMsg{Op: "sub_msg", Target: l.pattern, Data: msg.Data})
		}
	}
}

func (f *feed) run(ctx context.Context, startSeq uint64, batch int) {
	var err error
	if f.key.kind == "index" {
		err = f.bridge.articles.WatchIndex(ctx, f.key.audience, f.indexChanged, f.finishSnapshot)
	} else if f.key.kind == "js" {
		err = f.pull(ctx, startSeq, batch)
	} else if f.key.kind == "kv" && f.key.name == "article" && f.bridge.articles != nil {
		err = f.bridge.articles.Watch(ctx, f.key.audience, f.articleChanged, f.finishSnapshot)
	} else {
		err = f.watch(ctx)
	}
	f.bridge.mu.Lock()
	defer f.bridge.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	// Remove the failed feed before clients reconnect. Their old sockets may
	// still be detaching when a replacement subscription is opened.
	delete(f.bridge.feeds, f.key)
	f.stop()
	f.bridge.log.Error("realtime %s %s stopped: %v", f.key.kind, f.key.name, err)
	for l := range f.listeners {
		l.client.cancel()
	}
}

// Preserve the existing Gleam envelope. Only a filtered Article can cross
// this boundary. Private journal records and snapshot keys stay on the server.
func (f *feed) articleChanged(key string, rev uint64, a articles.Article) {
	value := serverKvMsg{Op: "delete", Key: key, Rev: rev}
	if a.Id != uuid.Nil {
		value.Op = "put"
		value.Value = string(a.Bytes())
	}
	data, _ := json.Marshal(value)
	f.publishKV(kvRecord{key: key, removed: a.Id == uuid.Nil, rev: rev, msg: serverMsg{Op: "kv_msg", Target: "article", Data: data, private: a.Id != uuid.Nil && a.PublishedAt <= 0}})
}

func (f *feed) watch(ctx context.Context) error {
	var kv nats.KeyValue
	var err error
	for attempt := 1; ; attempt++ {
		kv, err = f.bridge.js.KeyValue(f.key.name)
		if err == nil {
			break
		}
		if attempt == 5 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
		}
	}
	w, err := kv.WatchAll(nats.Context(ctx))
	if err != nil {
		return err
	}
	// nats.Context stops the subscription. Drain the channel through closure
	// so a callback blocked on a full snapshot can always finish.
	for entry := range w.Updates() {
		if ctx.Err() != nil {
			continue
		}
		if entry == nil {
			f.finishSnapshot()
			continue
		}
		record := kvRecord{key: entry.Key(), rev: entry.Revision()}
		if f.key.kind == "auth" {
			record.msg = serverMsg{Op: "cap_update", Data: entry.Value()}
		} else {
			op := "put"
			switch entry.Operation() {
			case nats.KeyValueDelete:
				op = "delete"
			case nats.KeyValuePurge:
				op = "purge"
			}
			data, err := json.Marshal(serverKvMsg{Op: op, Rev: record.rev, Key: record.key, Value: string(entry.Value())})
			if err != nil {
				return err
			}
			record.msg = serverMsg{Op: "kv_msg", Target: f.key.name, Data: data}
		}
		f.publishKV(record)
	}
	return fmt.Errorf("KV watcher closed")
}

func (l *listener) matches(key string) bool {
	if l.feed.key.kind == "auth" {
		return l.client.id == key
	}
	return subjectMatch(l.pattern, key)
}

func (f *feed) publishKV(record kvRecord) {
	f.bridge.mu.Lock()
	defer f.bridge.mu.Unlock()
	if f.latest == nil {
		f.latest = make(map[string]kvRecord)
	}
	if f.latest[record.key].rev >= record.rev {
		return
	}
	if record.removed {
		delete(f.latest, record.key)
	} else {
		f.latest[record.key] = record
	}
	f.fullSnapshot = nil
	if f.synced {
		for l := range f.listeners {
			if l.matches(record.key) {
				l.client.send(record.msg)
			}
		}
	}
}

func (f *feed) finishSnapshot() {
	f.bridge.mu.Lock()
	defer f.bridge.mu.Unlock()
	f.synced = true
	for l := range f.listeners {
		f.replay(l)
	}
}

// Enqueue the snapshot and sync marker as one batch under the same lock as
// live updates. Large buckets need only one slot in the socket's output queue.
func (f *feed) replay(l *listener) {
	if f.key.kind == "index" {
		f.replayIndex(l)
		return
	}
	if f.key.kind == "auth" {
		if record, ok := f.latest[l.client.id]; ok {
			l.client.send(record.msg)
		}
		return
	}
	if l.pattern == ">" && f.fullSnapshot != nil {
		l.client.send(f.fullSnapshot...)
		return
	}
	records := make([]kvRecord, 0, len(f.latest))
	for _, record := range f.latest {
		if l.matches(record.key) {
			records = append(records, record)
		}
	}
	slices.SortFunc(records, compareRecords)
	batch := make([]serverMsg, 0, len(records)+1)
	for _, record := range records {
		batch = append(batch, record.msg)
	}
	batch = append(batch, serverMsg{Op: "kv_msg", Target: f.key.name, Data: json.RawMessage(`{"op":"in_sync","rev":0}`)})
	if l.pattern == ">" {
		f.fullSnapshot = batch
	}
	l.client.send(batch...)
}

func (f *feed) pull(ctx context.Context, startSeq uint64, batch int) error {
	key := f.key
	opts := []nats.SubOpt{nats.BindStream(key.name)}
	if startSeq > 0 {
		opts = append(opts, nats.StartSequence(startSeq))
	}
	sub, err := f.bridge.js.PullSubscribe(key.filter, durableName(key.user, key.name, key.filter), opts...)
	if err != nil {
		return err
	}
	defer sub.Unsubscribe()
	for ctx.Err() == nil {
		msgs, err := sub.Fetch(batch, nats.MaxWait(200*time.Millisecond))
		if err == nats.ErrTimeout {
			continue
		}
		if err != nil {
			return err
		}
		for _, msg := range msgs {
			event := serverMsg{Op: "js_msg", Target: key.name, Data: msg.Data}
			// Preserve the existing nested JS envelope.
			event.Data, err = json.Marshal(event)
			if err != nil {
				return err
			}
			f.bridge.mu.Lock()
			delivered := false
			for l := range f.listeners {
				if l.client.send(event) {
					delivered = true
				}
			}
			f.bridge.mu.Unlock()
			if delivered {
				if err := msg.Ack(); err != nil {
					return err
				}
			}
		}
	}
	return ctx.Err()
}
