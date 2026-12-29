// Package projection maintains bounded, rebuildable views of a JetStream journal.
// Each key owns one subject. The journal must retain its entire history.
package projection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// SnapshotBucket contains private server state, including authorization data.
const SnapshotBucket = "PROJECTION_SNAPSHOTS"

// Event links a fact to the last committed stream sequence for this key.
type Event interface{ Base() uint64 }

// Item is immutable, including nested slices and maps. Version zero means absent.
type Item[S any] struct {
	Key     string
	Version uint64
	State   S
}

// Model describes one resource type. Apply must be pure and return a new state.
// Size estimates retained bytes. CheckpointEvery counts events for a single key.
type Model[S any, E Event] struct {
	Stream, Prefix           string
	JournalBytes, CacheBytes int64
	Schema, CheckpointEvery  int
	Apply                    func(Item[S], E) (S, error)
	Size                     func(S) int
}

var (
	// ErrConflict indicates another writer committed first. Re-decide explicitly.
	ErrConflict = errors.New("projection: version conflict")
	// ErrUnavailable prevents use of state after loss of feed continuity.
	ErrUnavailable = errors.New("projection: feed unavailable")
	// ErrGap means a required event is missing or out of order.
	ErrGap = errors.New("projection: broken event chain")
	token  = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	prefix = regexp.MustCompile("^([a-zA-Z0-9_-]+[.])+$")
)

// Runner serializes local decisions and uses subject CAS across instances.
type Runner[S any, E Event] struct {
	model      Model[S, E]
	js         jetstream.JetStream
	stream     jetstream.Stream
	kv         jetstream.KeyValue
	generation string
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	active     atomic.Pointer[session[S]]
	seed       maphash.Seed
	lanes      [64]chan struct{}
	snapshots  chan Item[S]
}

// Open starts an independent live reader. Cancel ctx or call Close to release it.
// CreateStream refuses an incompatible pre-existing journal.
func Open[S any, E Event](ctx context.Context, nc *nats.Conn, m Model[S, E]) (*Runner[S, E], error) {
	if !token.MatchString(m.Stream) || !prefix.MatchString(m.Prefix) || m.Schema < 1 ||
		m.CheckpointEvery < 1 || m.CacheBytes <= 0 || m.JournalBytes <= 0 || m.Apply == nil || m.Size == nil {
		return nil, errors.New("projection: invalid model")
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: m.Stream, Subjects: []string{m.Prefix + "*"}, Storage: jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy, Discard: jetstream.DiscardNew, MaxBytes: m.JournalBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", m.Stream, err)
	}
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket: SnapshotBucket, Storage: jetstream.FileStorage, MaxBytes: 64 << 20, History: 1, Compression: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open checkpoints: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	p := &Runner[S, E]{model: m, js: js, stream: stream, kv: kv, ctx: ctx, cancel: cancel,
		generation: stream.CachedInfo().Created.UTC().Format(time.RFC3339Nano),
		snapshots:  make(chan Item[S], 2), seed: maphash.MakeSeed()}
	for i := range p.lanes {
		p.lanes[i] = make(chan struct{}, 1)
	}
	feed, err := p.subscribe()
	if err != nil {
		cancel()
		return nil, err
	}
	p.wg.Add(2)
	go p.run(feed)
	go p.checkpointLoop()
	return p, nil
}

// Close stops live delivery and background checkpoints. Unwritten snapshots
// are disposable. The caller retains ownership of the NATS connection.
func (p *Runner[S, E]) Close() { p.cancel(); p.wg.Wait() }

func (p *Runner[S, E]) ready(s *session[S]) bool {
	nc := p.js.Conn()
	return s != nil && p.ctx.Err() == nil && s == p.active.Load() && nc.IsConnected() && s.reconnects == nc.Stats().Reconnects
}

// Fixed stripes bound lock storage even for untrusted, high-cardinality keys.
// No cache lock is held during broker I/O.
func (p *Runner[S, E]) lock(ctx context.Context, key string) (chan struct{}, error) {
	if !token.MatchString(key) {
		return nil, errors.New("projection: invalid resource key")
	}
	ch := p.lanes[maphash.String(p.seed, key)%uint64(len(p.lanes))]
	select {
	case <-p.ctx.Done():
		return nil, ErrUnavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	case ch <- struct{}{}:
		return ch, nil
	}
}

func release(lane chan struct{}) { <-lane }

// Read returns the local view, recovering a cold key from the journal.
func (p *Runner[S, E]) Read(ctx context.Context, key string) (Item[S], error) {
	return p.access(ctx, key, false, nil, nil)
}

// Current verifies the subject head with JetStream even on a cache hit.
// Use it for a read following a write on a different instance.
func (p *Runner[S, E]) Current(ctx context.Context, key string) (Item[S], error) {
	return p.access(ctx, key, true, nil, nil)
}

// Update runs decide once under the key lock. Return nil for a no-op.
// Success with a new version requires a publish acknowledgment. On uncertain
// publish errors reconcile the command identity before attempting another write.
func (p *Runner[S, E]) Update(ctx context.Context, key string, decide func(Item[S]) (*E, error)) (Item[S], error) {
	return p.access(ctx, key, false, decide, nil)
}

// UpdateAt also checks the stream position used for an index decision. This
// makes a rename or uniqueness check atomic with the individual key append.
func (p *Runner[S, E]) UpdateAt(ctx context.Context, key string, head uint64, decide func(Item[S]) (*E, error)) (Item[S], error) {
	return p.access(ctx, key, false, decide, &head)
}

func (p *Runner[S, E]) access(ctx context.Context, key string, verify bool, decide func(Item[S]) (*E, error), head *uint64) (Item[S], error) {
	var zero Item[S]
	lane, err := p.lock(ctx, key)
	if err != nil {
		return zero, err
	}
	defer release(lane)
	s := p.active.Load()
	if !p.ready(s) {
		return zero, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	entry, ok := s.get(key)
	if !ok || verify {
		entry, err = p.recover(ctx, key, entry)
		if err != nil {
			s.remove(key)
			return zero, err
		}
		p.remember(s, entry)
	}
	if !p.ready(s) {
		return zero, ErrUnavailable
	}
	if decide == nil {
		return entry.Item, nil
	}
	event, err := decide(entry.Item)
	if err != nil || event == nil {
		return entry.Item, err
	}
	data, err := json.Marshal(event)
	if err != nil {
		return zero, err
	}
	// Validate the exact stored representation before making a bad event
	// permanent. Nothing observes the candidate until JetStream commits it.
	var candidate E
	if err := json.Unmarshal(data, &candidate); err != nil {
		return zero, err
	}
	if candidate.Base() != entry.Version {
		return zero, ErrConflict
	}
	next, err := p.model.Apply(entry.Item, candidate)
	if err != nil {
		return zero, err
	}
	if !p.ready(s) {
		return zero, ErrUnavailable
	}
	opts := []jetstream.PublishOpt{jetstream.WithExpectStream(p.model.Stream), jetstream.WithExpectLastSequencePerSubject(entry.Version)}
	if head != nil {
		opts = append(opts, jetstream.WithExpectLastSequence(*head))
	}
	ack, err := p.js.Publish(ctx, p.model.Prefix+key, data, opts...)
	if err != nil {
		s.remove(key)
		if errors.Is(err, jetstream.ErrKeyExists) {
			return zero, ErrConflict
		}
		return zero, err
	}
	entry.State, entry.Version = next, ack.Sequence
	entry.changes++
	p.remember(s, entry)
	return entry.Item, nil
}

func (p *Runner[S, E]) advance(entry *record[S], seq uint64, data []byte) error {
	var event E
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	return p.apply(entry, seq, event)
}

func (p *Runner[S, E]) apply(entry *record[S], seq uint64, event E) error {
	if seq <= entry.Version || event.Base() != entry.Version {
		return ErrGap
	}
	next, err := p.model.Apply(entry.Item, event)
	if err != nil {
		return err
	}
	entry.State, entry.Version = next, seq
	entry.changes++
	return nil
}
