package projection

import (
	"container/list"
	"context"
	"strings"
	"sync"
	"time"

	"jst_dev/server/jst_log"

	"github.com/nats-io/nats.go/jetstream"
)

type record[S any] struct {
	Item[S]
	changes int
	bytes   int64
}

// A session owns all data derived from one uninterrupted subscription.
// Late reads and acknowledgments can only populate their original session.
type session[S any] struct {
	reconnects uint64
	name       string
	consumer   jetstream.ConsumeContext
	failed     chan error
	mu         sync.Mutex
	entries    map[string]*list.Element
	lru        list.List
	bytes      int64
	watchers   map[chan Change]struct{}
}

func (s *session[S]) get(key string) (record[S], bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if el := s.entries[key]; el != nil {
		s.lru.MoveToFront(el)
		return el.Value.(record[S]), true
	}
	return record[S]{Item: Item[S]{Key: key}}, false
}

func (s *session[S]) evict(key string) {
	if el := s.entries[key]; el != nil {
		s.bytes -= s.lru.Remove(el).(record[S]).bytes
		delete(s.entries, key)
	}
}

func (s *session[S]) remove(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evict(key)
}

func (p *Runner[S, E]) remember(s *session[S], r record[S]) {
	if r.Version == 0 {
		return
	}
	r.bytes = 256 + int64(len(r.Key)) + int64(p.model.Size(r.State))
	if r.changes >= p.model.CheckpointEvery && r.bytes <= p.model.CacheBytes {
		select {
		case p.snapshots <- r.Item:
			r.changes = 0
		default: // The next event can try again. Never wait for KV on a write.
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evict(r.Key)
	if r.bytes <= 0 || r.bytes > p.model.CacheBytes {
		return
	}
	for s.bytes+r.bytes > p.model.CacheBytes {
		s.evict(s.lru.Back().Value.(record[S]).Key)
	}
	s.entries[r.Key] = s.lru.PushFront(r)
	s.bytes += r.bytes
}

// Change signals a committed key, even if its body was evicted.
type Change struct {
	Key     string
	Version uint64
}

// Changes subscribes to future commits for a local feed. Subscribe before
// enumerating the initial view and ignore versions already included in it.
// Closure on overload or interruption requires a fresh view and subscription.
func (p *Runner[S, E]) Changes(ctx context.Context) (<-chan Change, error) {
	s := p.active.Load()
	if s == nil {
		return nil, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !p.ready(s) {
		return nil, ErrUnavailable
	}
	ch := make(chan Change, 64)
	s.watchers[ch] = struct{}{}
	context.AfterFunc(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.watchers[ch]; ok {
			delete(s.watchers, ch)
			close(ch)
		}
	})
	return ch, nil
}

func (p *Runner[S, E]) deliver(s *session[S], msg jetstream.Msg, seq uint64) error {
	key := strings.TrimPrefix(msg.Subject(), p.model.Prefix)
	lane, err := p.lock(p.ctx, key)
	if err != nil {
		return err
	}
	defer release(lane)
	if r, ok := s.get(key); ok && seq > r.Version {
		if err := p.advance(&r, seq, msg.Data()); err != nil {
			// Recover on the next access. A bad key cannot poison other rooms.
			s.remove(key)
			jst_log.Events.Error("projection_apply", "stream", p.model.Stream, "sequence", seq, "error", jst_log.ErrorCode(err))
		} else {
			p.remember(s, r)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.watchers {
		select {
		case ch <- Change{Key: key, Version: seq}:
		default:
			delete(s.watchers, ch)
			close(ch)
		}
	}
	return nil
}

func (p *Runner[S, E]) subscribe() (*session[S], error) {
	s := &session[S]{reconnects: p.js.Conn().Stats().Reconnects, failed: make(chan error, 1),
		entries: make(map[string]*list.Element), watchers: make(map[chan Change]struct{})}
	c, err := p.stream.CreateConsumer(p.ctx, jetstream.ConsumerConfig{
		FilterSubject: p.model.Prefix + "*", DeliverPolicy: jetstream.DeliverNewPolicy,
		AckPolicy: jetstream.AckNonePolicy, InactiveThreshold: 30 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	s.name = c.CachedInfo().Name
	fail := func(err error) {
		p.active.CompareAndSwap(s, nil)
		select {
		case s.failed <- err:
		default:
		}
	}
	var received uint64
	s.consumer, err = c.Consume(func(msg jetstream.Msg) {
		meta, err := msg.Metadata()
		if err != nil {
			fail(err)
			return
		}
		received++
		if meta.Sequence.Consumer != received {
			fail(ErrGap)
			return
		}
		if err := p.deliver(s, msg, meta.Sequence.Stream); err != nil {
			fail(err)
		}
	}, jetstream.PullMaxMessages(16), jetstream.PullHeartbeat(time.Second),
		jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, err error) { fail(err) }))
	if err != nil {
		return nil, err
	}
	p.active.Store(s)
	return s, nil
}

func (p *Runner[S, E]) serve(s *session[S]) error {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	closed := s.consumer.Closed()
	for {
		select {
		case <-p.ctx.Done():
			return p.ctx.Err()
		case err := <-s.failed:
			return err
		case <-closed:
			return ErrUnavailable
		case <-tick.C:
			if !p.ready(s) {
				return ErrUnavailable
			}
		}
	}
}

func (p *Runner[S, E]) run(s *session[S]) {
	defer p.wg.Done()
	for {
		err := p.serve(s)
		p.active.Store(nil)
		s.consumer.Stop()
		s.mu.Lock()
		for ch := range s.watchers {
			delete(s.watchers, ch)
			close(ch)
		}
		s.mu.Unlock()
		if p.js.Conn().IsConnected() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = p.stream.DeleteConsumer(ctx, s.name)
			cancel()
		}
		if p.ctx.Err() != nil || p.js.Conn().IsClosed() {
			return
		}
		jst_log.Events.Warn("projection_restart", "stream", p.model.Stream, "error", jst_log.ErrorCode(err))
		for {
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			if p.js.Conn().IsClosed() {
				return
			}
			if !p.js.Conn().IsConnected() {
				continue
			}
			info, err := p.stream.Info(p.ctx)
			if err != nil {
				continue
			}
			if info.Created.UTC().Format(time.RFC3339Nano) != p.generation {
				jst_log.Events.Error("projection_reopen_required", "stream", p.model.Stream)
				return
			}
			s, err = p.subscribe()
			if err == nil {
				break
			}
		}
	}
}
