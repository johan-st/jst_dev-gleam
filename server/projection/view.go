package projection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"jst_dev/server/jst_log"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// View maintains a complete, small secondary index. Each session starts with
// a fresh state, then applies the retained prefix and live tail on one consumer.
// Read and apply run under the same lock. Neither may block or call the broker.
type View[S any] struct {
	mu         sync.RWMutex
	nc         *nats.Conn
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	state      S
	online     bool
	reconnects uint64
	version    uint64
	changed    chan struct{}
	subs       map[*subscription[S]]struct{}
}

// Source describes a committed read model. Latest is for independently
// replaceable values (KV). Ordered journals must fold every retained event.
type Source[S any] struct {
	Stream, Filter string
	Latest         bool
	Contiguous     bool // only for complete journals without expiration or filtering
	Empty          func() S
	Apply          func(*S, jetstream.Msg, uint64) error
}

// Follow waits for the captured initial snapshot. A broken or disconnected
// consumer invalidates the whole view and forces a new snapshot.
func Follow[S any](ctx context.Context, nc *nats.Conn, src Source[S]) (*View[S], error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	stream, err := js.Stream(ctx, src.Stream)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	v := &View[S]{nc: nc, ctx: ctx, cancel: cancel, done: make(chan struct{}), changed: make(chan struct{}), subs: make(map[*subscription[S]]struct{})}
	created := stream.CachedInfo().Created
	started := make(chan error, 1)
	go func() {
		defer close(v.done)
		initial := true
		for {
			err := v.consume(stream, created, src, func() {
				if initial {
					started <- nil
					initial = false
				}
			})
			if initial {
				started <- err
				return
			}
			if ctx.Err() != nil || nc.IsClosed() {
				return
			}
			jst_log.Events.Warn("projection_rebuild", "stream", src.Stream, "error", jst_log.ErrorCode(err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
	select {
	case <-time.After(30 * time.Second):
		v.Close()
		return nil, fmt.Errorf("initial %s projection timed out", src.Stream)
	case err := <-started:
		if err != nil {
			v.Close()
			return nil, err
		}
		return v, nil
	case <-ctx.Done():
		v.Close()
		return nil, ctx.Err()
	}
}

// Close stops the view. It never closes the shared NATS connection.
func (v *View[S]) Close() { v.cancel(); <-v.done }

func (v *View[S]) signal() {
	close(v.changed)
	v.changed = make(chan struct{})
}

// Read inspects a consistent local state at or after minimum. The callback
// must copy any mutable data it needs beyond the call.
func (v *View[S]) Read(ctx context.Context, minimum uint64, read func(S, uint64)) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		v.mu.RLock()
		if !v.online || !v.connected(v.reconnects) {
			v.mu.RUnlock()
			return ErrUnavailable
		}
		if v.version >= minimum {
			read(v.state, v.version)
			v.mu.RUnlock()
			return nil
		}
		changed := v.changed
		v.mu.RUnlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (v *View[S]) connected(reconnects uint64) bool {
	return v.ctx.Err() == nil && v.nc.IsConnected() && v.nc.Stats().Reconnects == reconnects
}

func (v *View[S]) offline() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.online = false
	for sub := range v.subs {
		v.drop(sub)
	}
	v.signal()
}

func (v *View[S]) consume(stream jetstream.Stream, created time.Time, src Source[S], ready func()) error {
	ctx := v.ctx
	cfg := jetstream.ConsumerConfig{FilterSubject: src.Filter, AckPolicy: jetstream.AckNonePolicy, InactiveThreshold: 30 * time.Second}
	if src.Latest {
		cfg.DeliverPolicy = jetstream.DeliverLastPerSubjectPolicy
	}
	reconnects := v.nc.Stats().Reconnects
	consumer, err := stream.CreateConsumer(ctx, cfg)
	if err != nil {
		return err
	}
	info := consumer.CachedInfo()
	defer func() {
		if v.nc.IsConnected() {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = stream.DeleteConsumer(cleanup, info.Name)
		}
	}()
	defer v.offline()
	// A replacement stream can reuse sequences. Never attach old watermarks
	// or permissions to a different generation.
	current, err := stream.Info(ctx)
	if err != nil {
		return err
	}
	if !current.Created.Equal(created) || src.Contiguous && current.State.Msgs != current.State.LastSeq {
		return ErrGap
	}
	messages, err := consumer.Messages(jetstream.PullMaxMessages(64), jetstream.PullHeartbeat(3*time.Second), jetstream.WithMessagesErrOnMissingHeartbeat(true))
	if err != nil {
		return err
	}
	// A quiet stream must also rebuild on a connection change.
	done := make(chan struct{})
	defer close(done)
	defer messages.Stop()
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				messages.Stop()
				return
			case <-ticker.C:
				if !v.connected(reconnects) {
					messages.Stop()
					return
				}
			}
		}
	}()
	if !v.connected(reconnects) {
		return ErrUnavailable
	}
	v.mu.Lock()
	v.state, v.version, v.reconnects = src.Empty(), 0, reconnects
	v.online = info.NumPending == 0
	v.mu.Unlock()
	if info.NumPending == 0 {
		ready()
	}
	for i := uint64(1); ; i++ {
		msg, err := messages.Next()
		if err != nil {
			return err
		}
		meta, err := msg.Metadata()
		if err != nil {
			return err
		}
		if !v.connected(reconnects) || meta.Sequence.Consumer != i {
			return ErrGap
		}
		v.mu.Lock()
		seq := meta.Sequence.Stream
		if seq <= v.version || src.Contiguous && seq != v.version+1 {
			v.mu.Unlock()
			return ErrGap
		}
		caughtUp := !v.online && (i == info.NumPending || meta.NumPending == 0)
		err = src.Apply(&v.state, msg, seq)
		if err == nil {
			v.version = seq
			if caughtUp {
				v.online = true
			}
			for sub := range v.subs {
				if !sub.push(v.state) {
					v.drop(sub)
				}
			}
			v.signal()
		} else {
			v.online = false
		}
		v.mu.Unlock()
		if err != nil {
			return fmt.Errorf("%s sequence %d: %w", src.Stream, seq, err)
		}
		if caughtUp {
			ready()
		}
	}
}

type subscription[S any] struct {
	push  func(S) bool
	close func()
}

func (v *View[S]) drop(sub *subscription[S]) {
	if _, ok := v.subs[sub]; ok {
		delete(v.subs, sub)
		sub.close()
	}
}

// Subscribe copies the snapshot and installs a bounded local tail under one
// lock. The latest callback returns false to skip unrelated events.
// On closure discard the cursor and resubscribe. Values must be immutable.
func Subscribe[S, T any](ctx context.Context, v *View[S], snapshot func(S) []T, latest func(S) (T, bool)) ([]T, <-chan T, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.online || ctx.Err() != nil || !v.connected(v.reconnects) {
		return nil, nil, ErrUnavailable
	}
	ch := make(chan T, 64)
	sub := &subscription[S]{push: func(s S) bool {
		value, ok := latest(s)
		if !ok {
			return true
		}
		select {
		case ch <- value:
			return true
		default:
			return false
		}
	}, close: func() { close(ch) }}
	v.subs[sub] = struct{}{}
	context.AfterFunc(ctx, func() { v.mu.Lock(); defer v.mu.Unlock(); v.drop(sub) })
	return snapshot(v.state), ch, nil
}

// UseJournal defaults new installations to a journal. Never silently start an
// empty writer over a populated store, or mix two live sources of truth.
func UseJournal(ctx context.Context, nc *nats.Conn, mode, journal, bucket string) (bool, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return false, err
	}
	populated := func(name string) (bool, error) {
		stream, err := js.Stream(ctx, name)
		if errors.Is(err, jetstream.ErrStreamNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return stream.CachedInfo().State.Msgs != 0, nil
	}
	old, err := populated("KV_" + bucket)
	if err != nil {
		return false, err
	}
	current, err := populated(journal)
	if err != nil {
		return false, err
	}
	switch mode {
	case "":
		if old && !current {
			return false, nil
		}
	case "journal":
	case "kv":
		if !current {
			return false, nil
		}
	default:
		return false, fmt.Errorf("unknown %s store %q", bucket, mode)
	}
	if old || mode == "kv" {
		return false, fmt.Errorf("existing %s data, refusing to switch stores without migration", bucket)
	}
	return true, nil
}

// CommitKV writes a regular entry to a local KV bucket. A nil value deletes
// the key. A name claim must also match the observed whole-bucket sequence.
// The returned sequence is a read barrier for the matching View.
func CommitKV(ctx context.Context, js jetstream.JetStream, bucket, key string, data []byte, previous uint64, claimAt *uint64) (uint64, error) {
	if !token.MatchString(bucket) || !token.MatchString(key) {
		return 0, errors.New("projection: invalid KV key")
	}
	msg := nats.NewMsg("$KV." + bucket + "." + key)
	if data == nil {
		msg.Header.Set("KV-Operation", "DEL")
	} else {
		msg.Data = data
	}
	opts := []jetstream.PublishOpt{jetstream.WithExpectStream("KV_" + bucket), jetstream.WithExpectLastSequencePerSubject(previous)}
	if claimAt != nil {
		opts = append(opts, jetstream.WithExpectLastSequence(*claimAt))
	}
	ack, err := js.PublishMsg(ctx, msg, opts...)
	if err != nil {
		return 0, err
	}
	return ack.Sequence, nil
}
