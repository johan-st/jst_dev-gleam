package web

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"jst_dev/server/articles"
)

// A cursor is scoped to the lifetime of one audience's catalog. Clients
// advance it only after Ready or a complete live update, never on a body read.
type articleIndex struct {
	epoch       string
	head, floor uint64
	removals    []kvRecord
	idle        *time.Timer
}

func (a *articleIndex) cursor() string {
	if a.epoch == "" {
		a.epoch = uuid.NewString()
	}
	return a.epoch + "." + strconv.FormatUint(a.head, 10)
}

func (a *articleIndex) resume(token string) (uint64, bool) {
	epoch, pos, ok := strings.Cut(token, ".")
	if !ok || epoch == "" || epoch != a.epoch {
		return 0, false
	}
	after, err := strconv.ParseUint(pos, 10, 64)
	return after, err == nil && after >= a.floor && after <= a.head
}

func (c *rtClient) handleIndex(cmd clientMsg) {
	if c.srv.articles == nil || cmd.Target != "article" || !c.isAllowedKV("article", ">") {
		return
	}
	var input struct {
		Key, Cursor string
		Rev         uint64
	}
	if json.Unmarshal(cmd.Data, &input) != nil {
		return
	}
	if cmd.Op == "article_watch" {
		c.resume = input.Cursor
		c.listen(feedKey{kind: "index", name: "article", editor: c.editorValid != nil}, ">", 0, 0)
		return
	}
	c.srv.mu.Lock()
	l := c.listeners[clientKey{"index", "article"}]
	if l == nil || !l.feed.synced {
		c.srv.mu.Unlock()
		return
	}
	c.focus = input.Key
	cached := input.Rev > 0 && l.feed.latest[input.Key].rev == input.Rev
	c.srv.mu.Unlock()
	if cached || input.Key == "" {
		return
	}
	if _, err := uuid.Parse(input.Key); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 4*time.Second)
	defer cancel()
	a, err := c.srv.articles.Focus(ctx, l.feed.key.editor, input.Key)
	if err != nil {
		c.cancel()
		return
	}
	c.srv.mu.Lock()
	defer c.srv.mu.Unlock()
	// A newer change already sent to this focused tab wins the race.
	if latest, ok := l.feed.latest[input.Key]; ok && !latest.removed && a.Id != uuid.Nil && a.Rev >= latest.rev {
		c.send(articleFrame(input.Key, a.Rev, a, "", true))
	}
}

func articleFrame(key string, rev uint64, a articles.Article, cursor string, detail bool) serverMsg {
	v := serverKvMsg{Op: "delete", Key: key, Rev: rev, Cursor: cursor}
	if a.Id != uuid.Nil {
		v.Op = "put"
		if !detail {
			a.Content = ""
		}
		v.Value = string(a.Bytes())
	}
	data, _ := json.Marshal(v)
	op := "kv_msg"
	if detail {
		op = "article_body"
	}
	return serverMsg{Op: op, Target: "article", Data: data, private: a.Id != uuid.Nil && a.PublishedAt <= 0}
}

func (f *feed) indexChanged(key string, seq uint64, a articles.Article) {
	f.bridge.mu.Lock()
	defer f.bridge.mu.Unlock()
	if f.latest == nil {
		f.latest = map[string]kvRecord{}
	}
	if f.latest[key].rev >= seq {
		return
	}
	f.index.head = max(f.index.head, seq)
	cursor := ""
	if f.synced {
		cursor = f.index.cursor()
	}
	record := kvRecord{key: key, rev: seq, removed: a.Id == uuid.Nil, msg: articleFrame(key, seq, a, cursor, false)}
	f.latest[key] = record
	if record.removed {
		f.index.removals = append(f.index.removals, record)
		if len(f.index.removals) > 256 {
			first := f.index.removals[0]
			f.index.removals = f.index.removals[1:]
			f.index.floor = first.rev
			if f.latest[first.key].rev == first.rev {
				delete(f.latest, first.key)
			}
		}
	}
	f.fullSnapshot = nil
	if !f.synced {
		return
	}
	var detail serverMsg
	for l := range f.listeners {
		if !record.removed && l.client.focus == key {
			if detail.Op == "" {
				detail = articleFrame(key, seq, a, cursor, true)
			}
			l.client.send(detail)
		} else {
			l.client.send(record.msg)
		}
	}
}

func (f *feed) replayIndex(l *listener) {
	after, resume := f.index.resume(l.cursor)
	if !resume && l.cursor != "" {
		l.client.send(serverMsg{Op: "article_reset", Target: "article", Data: json.RawMessage(`{}`)})
	}
	if !resume && f.fullSnapshot != nil {
		l.client.send(f.fullSnapshot...)
		return
	}
	var rows []kvRecord
	for _, r := range f.latest {
		if resume && r.rev > after || !resume && !r.removed {
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows, compareRecords)
	batch := make([]serverMsg, 0, len(rows)+1)
	for _, r := range rows {
		batch = append(batch, r.msg)
	}
	data, _ := json.Marshal(serverKvMsg{Op: "in_sync", Cursor: f.index.cursor()})
	batch = append(batch, serverMsg{Op: "kv_msg", Target: "article", Data: data})
	if !resume {
		f.fullSnapshot = batch
	}
	l.client.send(batch...)
}

func (f *feed) keepForResume() {
	var timer *time.Timer
	timer = time.AfterFunc(30*time.Second, func() {
		b := f.bridge
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.feeds[f.key] == f && f.index.idle == timer && len(f.listeners) == 0 {
			delete(b.feeds, f.key)
			f.stop()
		}
	})
	f.index.idle = timer
}
