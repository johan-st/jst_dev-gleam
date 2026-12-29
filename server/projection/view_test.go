package projection

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/testbroker"
)

func viewFixture(t *testing.T) (context.Context, jetstream.JetStream, jetstream.Stream, Source[int]) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(cancel)
	js, err := jetstream.New(testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	s, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "TEST", Subjects: []string{"test.*"}})
	if err != nil {
		t.Fatal(err)
	}
	return ctx, js, s, Source[int]{
		Stream: "TEST", Filter: "test.*", Contiguous: true,
		Empty: func() int { return 0 },
		Apply: func(count *int, msg jetstream.Msg, seq uint64) error {
			if string(msg.Data()) != "inc" {
				return ErrGap
			}
			*count++
			return nil
		},
	}
}

func countTail(ctx context.Context, v *View[int]) ([]int, <-chan int, error) {
	return Subscribe(ctx, v, func(n int) []int { return []int{n} }, func(n int) (int, bool) { return n, true })
}

func TestViewSnapshotTailAndBackpressure(t *testing.T) {
	ctx, js, _, src := viewFixture(t)
	appendOne := func() uint64 {
		t.Helper()
		ack, err := js.Publish(ctx, "test.one", []byte("inc"))
		if err != nil {
			t.Fatal(err)
		}
		return ack.Sequence
	}
	appendOne()
	appendOne()
	v, err := Follow(ctx, js.Conn(), src)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	snapshot, slow, err := countTail(ctx, v)
	if err != nil || !slices.Equal(snapshot, []int{2}) {
		t.Fatal(snapshot, err)
	}
	var through uint64
	for range 65 {
		through = appendOne()
	}
	err = v.Read(ctx, through, func(n int, seq uint64) {
		if n != 67 || seq != through {
			t.Errorf("incomplete view %d at %d", n, seq)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 3; i <= 67; i++ {
		select {
		case n, ok := <-slow:
			if i == 67 && ok || i != 67 && (!ok || n != i) {
				t.Fatalf("tail at %d got %d, open=%t", i, n, ok)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	snapshot, tail, err := countTail(ctx, v)
	if err != nil || !slices.Equal(snapshot, []int{67}) {
		t.Fatal(snapshot, err)
	}
	appendOne()
	select {
	case n := <-tail:
		if n != 68 {
			t.Fatal(n)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	v.Close()
	if _, ok := <-tail; ok {
		t.Fatal("tail stayed open")
	}
	if err := v.Read(ctx, 0, func(int, uint64) {}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestViewRebuildsAfterConsumerLoss(t *testing.T) {
	ctx, js, stream, src := viewFixture(t)
	v, err := Follow(ctx, js.Conn(), src)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	_, tail, err := countTail(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	names := stream.ConsumerNames(ctx)
	name := <-names.Name()
	if name == "" {
		t.Fatal("missing consumer")
	}
	if err := stream.DeleteConsumer(ctx, name); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-tail:
		if ok {
			t.Fatal("old subscription survived consumer deletion")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ack, err := js.Publish(ctx, "test.after", []byte("inc"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		var restored bool
		err := v.Read(ctx, 0, func(n int, seq uint64) { restored = n == 1 && seq == ack.Sequence })
		return err == nil && restored
	})
}

func TestViewRejectsBadReplayAndConflictingStores(t *testing.T) {
	ctx, js, stream, src := viewFixture(t)
	ack, err := js.Publish(ctx, "test.bad", []byte("bad"))
	if err != nil {
		t.Fatal(err)
	}
	checkGap := func() {
		t.Helper()
		if v, err := Follow(ctx, js.Conn(), src); !errors.Is(err, ErrGap) {
			if v != nil {
				v.Close()
			}
			t.Fatalf("invalid replay accepted: %v", err)
		}
	}
	checkGap()
	checkMode := func(mode string, want, fail bool) {
		t.Helper()
		ok, err := UseJournal(ctx, js.Conn(), mode, src.Stream, "old")
		if (err != nil) != fail || ok != want {
			t.Fatalf("mode %q journal=%t err=%v", mode, ok, err)
		}
	}
	checkMode("", true, false)
	checkMode("kv", false, true)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.PutString(ctx, "x", "old"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "kv", "journal", "unknown"} {
		checkMode(mode, false, true)
	}
	if err := stream.DeleteMsg(ctx, ack.Sequence); err != nil {
		t.Fatal(err)
	}
	checkGap()
	checkMode("", false, false)
	checkMode("journal", false, true)
}
