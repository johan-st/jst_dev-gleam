package projection

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type increment struct {
	Previous uint64
	Amount   int
}

func (e increment) Base() uint64 { return e.Previous }

func TestMigratedCheckpointIdentity(t *testing.T) {
	p := &Runner[int, increment]{model: counter(), generation: "original"}
	key := fmt.Sprintf("COUNTERS.%x.1.x", sha256.Sum256([]byte("original")))
	raw := []byte(`{"Key":"x","State":37,"Version":4}`)
	encoded, err := json.Marshal(checkpoint{Data: raw, Digest: sha256.Sum256(append([]byte(key+"\n"), raw...))})
	if err != nil {
		t.Fatal(err)
	}
	item, ok := p.decode("x", encoded)
	if p.snapshotKey("x") != "snapshot."+key || !ok || item.State != 37 || item.Version != 4 {
		t.Fatal("checkpoint moved without preserving its identity")
	}
}

func counter() Model[int, increment] {
	return Model[int, increment]{
		Stream: "COUNTERS", Prefix: "counter.", Schema: 1, CacheBytes: 1 << 20, JournalBytes: 4 << 20, CheckpointEvery: 100,
		Size: func(int) int { return 8 },
		Apply: func(r Item[int], e increment) (int, error) {
			if e.Amount == 0 {
				return 0, errors.New("bad increment")
			}
			return r.State + e.Amount, nil
		},
	}
}

func broker(t testing.TB) *server.Server {
	t.Helper()
	ns, err := server.NewServer(&server.Options{DontListen: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("broker not ready")
	}
	t.Cleanup(func() { ns.Shutdown(); ns.WaitForShutdown() })
	return ns
}

func openCounter(t testing.TB, ns *server.Server, m Model[int, increment]) *Runner[int, increment] {
	t.Helper()
	nc, err := nats.Connect(ns.ClientURL(), nats.InProcessServer(ns))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	p, err := Open(context.Background(), nc, m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func add(p *Runner[int, increment], key string, n int) (Item[int], error) {
	return p.Update(context.Background(), key, func(r Item[int]) (*increment, error) {
		return &increment{r.Version, n}, nil
	})
}

func mustAdd(t testing.TB, p *Runner[int, increment], key string, n int) Item[int] {
	t.Helper()
	r, err := add(p, key, n)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal("condition timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestIndependentWarmReaders(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ns := broker(t)
	a := openCounter(t, ns, counter())
	b := openCounter(t, ns, counter())
	changes, err := b.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := mustAdd(t, a, "a", 1)
	if got, err := b.Read(ctx, "a"); err != nil || got != first {
		t.Fatal(got, err)
	}

	mustAdd(t, a, "b", 5)
	_, err = a.js.Publish(ctx, "counter.a", []byte("rejected"), jetstream.WithExpectLastSequencePerSubject(0))
	if !errors.Is(err, jetstream.ErrKeyExists) {
		t.Fatal(err)
	}
	last := mustAdd(t, a, "a", 2)
	if last.Version != 3 || last.State != 3 {
		t.Fatal(last)
	}
	for _, want := range []Change{{"a", 1}, {"b", 2}, {"a", 3}} {
		select {
		case got := <-changes:
			if got != want {
				t.Fatalf("change %+v, want %+v", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("missing change")
		}
	}
	if r, ok := b.active.Load().get("a"); !ok || r.Item != last {
		t.Fatalf("remote cache %+v", r)
	}
	for range 100 {
		if got, err := b.Read(ctx, "a"); err != nil || got != last {
			t.Fatal(got, err)
		}
	}
	info, err := a.stream.Info(ctx)
	if err != nil || info.State.Consumers != 2 || info.State.Msgs != 3 {
		t.Fatal(info, err)
	}
	keys, err := b.Keys(ctx)
	slices.Sort(keys)
	if err != nil || !slices.Equal(keys, []string{"a", "b"}) {
		t.Fatal(keys, err)
	}
}

func TestTwoWritersAndLocalSerialization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ns := broker(t)
	a, b := openCounter(t, ns, counter()), openCounter(t, ns, counter())
	first := mustAdd(t, a, "a", 1)
	decided := make(chan uint64, 2)
	release := make(chan struct{})
	results := make(chan error, 16)
	for _, p := range []*Runner[int, increment]{a, b} {
		go func() {
			_, err := p.Update(ctx, "a", func(r Item[int]) (*increment, error) {
				decided <- r.Version
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return &increment{r.Version, 1}, nil
			})
			results <- err
		}()
	}
	for range 2 {
		select {
		case v := <-decided:
			if v != first.Version {
				t.Fatal(v)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(release)
	x, y := <-results, <-results
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, ErrConflict) {
		t.Fatal(x, y)
	}
	for _, p := range []*Runner[int, increment]{a, b} {
		if r, err := p.Current(ctx, "a"); err != nil || r.State != 2 {
			t.Fatal(r, err)
		}
	}
	for range 16 {
		go func() { _, err := add(a, "a", 1); results <- err }()
	}
	for range 16 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if r, err := a.Read(ctx, "a"); err != nil || r.State != 18 {
		t.Fatal(r, err)
	}
}

func TestCheckpointRecovery(t *testing.T) {
	ctx := context.Background()
	ns := broker(t)
	m := counter()
	m.CheckpointEvery = 2
	p := openCounter(t, ns, m)
	old := mustAdd(t, p, "x", 2)
	mustAdd(t, p, "y", 12)
	at := mustAdd(t, p, "x", 3)
	key := p.snapshotKey("x")
	waitFor(t, func() bool {
		ent, err := p.kv.Get(ctx, key)
		if err != nil {
			return false
		}
		item, ok := p.decode("x", ent.Value())
		return ok && item == at
	})
	if err := p.save(ctx, old); err != nil {
		t.Fatal(err)
	}
	// Crash before a new checkpoint. The latest suffix is on a different
	// connection and includes unrelated global sequence numbers.
	p.Close()
	writer := openCounter(t, ns, counter())
	for range 17 {
		mustAdd(t, writer, "x", 1)
	}
	mustAdd(t, writer, "y", 10)
	latest := mustAdd(t, writer, "x", 9)
	writer.Close()
	m = counter()
	var applied atomic.Int32
	apply := m.Apply
	m.Apply = func(i Item[int], e increment) (int, error) { applied.Add(1); return apply(i, e) }
	restored := openCounter(t, ns, m)
	check := func(want int32) {
		t.Helper()
		applied.Store(0)
		restored.active.Load().remove("x")
		got, err := restored.Read(ctx, "x")
		if err != nil || got != latest || applied.Load() != want {
			t.Fatalf("got %+v after %d events, want %+v after %d, err=%v", got, applied.Load(), latest, want, err)
		}
	}
	check(18)
	ent, err := restored.kv.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	var c checkpoint
	if err := json.Unmarshal(ent.Value(), &c); err != nil {
		t.Fatal(err)
	}
	c.Data = []byte(`{"Key":"x","State":100,"Version":3}`)
	data, _ := json.Marshal(c)
	if _, err := restored.kv.Put(ctx, key, data); err != nil {
		t.Fatal(err)
	}
	check(20)
	if err := restored.save(ctx, Item[int]{Key: "x", Version: 999, State: 100}); err != nil {
		t.Fatal(err)
	}
	check(20)
	if err := restored.kv.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	check(20)
}

func TestInvalidHistoryIsIsolated(t *testing.T) {
	ctx := context.Background()
	p := openCounter(t, broker(t), counter())
	mustAdd(t, p, "broken", 1)
	mustAdd(t, p, "ok", 2)
	if _, err := add(p, "ok", 0); err == nil {
		t.Fatal("invalid command committed")
	}
	if _, err := p.stream.GetMsg(ctx, 3); !errors.Is(err, jetstream.ErrMsgNotFound) {
		t.Fatal(err)
	}
	for _, key := range []string{"a.*", "a.b", "", ">", "x y"} {
		if _, err := add(p, key, 1); err == nil {
			t.Fatal("accepted", key)
		}
	}
	if _, err := p.js.Publish(ctx, "counter.broken", []byte(`{"Previous":2,"Amount":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Current(ctx, "broken"); !errors.Is(err, ErrGap) {
		t.Fatal(err)
	}
	if _, err := p.Read(ctx, "broken"); !errors.Is(err, ErrGap) {
		t.Fatal(err)
	}
	if _, err := p.js.Publish(ctx, "counter.new", []byte(`{"unknown":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Read(ctx, "new"); err == nil {
		t.Fatal("unknown event accepted")
	}
	if r := mustAdd(t, p, "ok", 2); r.State != 4 {
		t.Fatal(r)
	}
}

func TestEvictionAndFeedLoss(t *testing.T) {
	ctx := context.Background()
	m := counter()
	m.CacheBytes = 300
	p := openCounter(t, broker(t), m)
	first := mustAdd(t, p, "a", 11)
	mustAdd(t, p, "b", 9)
	s := p.active.Load()
	if _, ok := s.get("a"); ok {
		t.Fatal("budget exceeded")
	}
	if got, err := p.Read(ctx, "a"); err != nil || got != first {
		t.Fatal(got, err)
	}
	watch, err := p.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.stream.DeleteConsumer(ctx, s.name); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return p.active.Load() != s })
	if _, err := p.js.Publish(ctx, "counter.a", []byte(`{"Previous":1,"Amount":3}`)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return p.ready(p.active.Load()) })
	if got, err := p.Read(ctx, "a"); err != nil || got.State != 14 {
		t.Fatal(got, err)
	}
	for {
		select {
		case _, ok := <-watch:
			if ok {
				continue
			}
		default:
			t.Fatal("subscription still open")
		}
		break
	}
	p.js.Conn().Close()
	if _, err := p.Read(ctx, "a"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestCheckpointNamespaceAndSlowFeed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ns := broker(t)
	p := openCounter(t, ns, counter())
	ch, err := p.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var latest Item[int]
	for range cap(ch) + 1 {
		latest = mustAdd(t, p, "x", 1)
	}
	waitFor(t, func() bool {
		s := p.active.Load()
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.watchers) == 0
	})
	for range ch {
	}
	if err := p.save(ctx, latest); err != nil {
		t.Fatal(err)
	}
	key := p.snapshotKey("x")
	p.Close()
	model := counter()
	model.Schema++
	next := openCounter(t, ns, model)
	if next.snapshotKey("x") == key {
		t.Fatal("schema reused checkpoint")
	}
	if got, err := next.Read(ctx, "x"); err != nil || got != latest {
		t.Fatal(got, err)
	}
	next.Close()
	if err := next.js.DeleteStream(ctx, model.Stream); err != nil {
		t.Fatal(err)
	}
	recreated := openCounter(t, ns, counter())
	if recreated.snapshotKey("x") == key {
		t.Fatal("replacement journal reused checkpoint")
	}
	if got := mustAdd(t, recreated, "x", 8); got.Version != 1 || got.State != 8 {
		t.Fatal(got)
	}
}

func BenchmarkWarmRead(b *testing.B) {
	p := openCounter(b, broker(b), counter())
	first := mustAdd(b, p, "a", 1)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if got, err := p.Read(context.Background(), "a"); err != nil || got != first {
			b.Fatal(got, err)
		}
	}
}
