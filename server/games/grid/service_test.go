package grid

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/grid/api"
	"jst_dev/server/games/grid/rules"
	"jst_dev/server/internal/roomspace"
	"jst_dev/server/internal/testbroker"
)

// Stop the worker without stopping its journal. Advance the saved clock
// across the bot's opening so this test never has to sleep for a match.
func TestGridRestoreAndReplay(t *testing.T) {
	connect := testbroker.Start(t)
	// Keep the test client's request inbox separate from match subscriptions.
	nc, worker := connect(), connect()
	start := func() context.CancelFunc {
		t.Helper()
		ctx, stop := context.WithCancel(t.Context())
		if err := Register(ctx, worker, nc); err != nil {
			stop()
			t.Fatal(err)
		}
		if err := worker.Flush(); err != nil {
			stop()
			t.Fatal(err)
		}
		return stop
	}
	call := func(subject string, req api.Request) api.Reply {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		out, err := api.Call(ctx, nc, subject, req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	stop := start()
	opened := call(api.Create, api.Request{Op: "solo", Principal: "player"})
	if opened.Frame == nil || !opened.Frame.Ready || !opened.Frame.Computer {
		t.Fatal("computer room unavailable", opened.Err)
	}
	id := opened.ID
	owner := api.Owner(id)
	command := rules.Command{Seq: 1, Action: "build", From: 0, To: -1, X: 220, Y: 170}
	if out := call(owner, api.Request{Principal: "player", Op: "order", Round: 1, Order: command}); out.Err != "" {
		t.Fatal(out.Err)
	}
	stop()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for worker.NumSubscriptions() > 0 {
		if ctx.Err() != nil {
			t.Fatal("worker did not retire")
		}
		time.Sleep(time.Millisecond)
	}
	if err := worker.Flush(); err != nil {
		t.Fatal(err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.KeyValue(ctx, roomspace.Name("GRID_LIVE"))
	if err != nil {
		t.Fatal(err)
	}
	read := func(key string) checkpoint {
		t.Helper()
		data, err := kv.Get(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		var cp checkpoint
		if err = json.Unmarshal(data.Value(), &cp); err != nil {
			t.Fatal(err)
		}
		return cp
	}
	saved := read(id)
	saved.Saved = time.Now().Add(-6 * time.Second)
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.Put(ctx, id, data); err != nil {
		t.Fatal(err)
	}
	stop = start()
	defer stop()
	req := api.Request{ID: id, Op: "restore", Principal: "stranger"}
	if out := call(api.Create, req); out.Err == "" || out.Frame != nil {
		t.Fatal("unrelated player restored a room")
	}
	req.Principal = "player"
	restored := call(api.Create, req)
	if restored.Frame == nil || restored.Frame.Tick < int(6*time.Second/step) || restored.Frame.StepMillis*restored.Frame.CycleTicks != 8000 || restored.Frame.Last[0] != 1 || len(restored.Frame.Nodes) < 4 {
		t.Fatal("lost live state", restored.Err)
	}
	if out := call(api.Create, req); out.Frame == nil || out.Frame.Tick < restored.Frame.Tick {
		t.Fatal("second tab could not resume")
	}
	if out := call(owner, api.Request{Principal: "player", Op: "order", Round: 1, Order: rules.Command{Action: "resign", Seq: 2}}); out.Err != "" {
		t.Fatal(out.Err)
	}
	if out := call(owner, api.Request{Principal: "player", Op: "order", Round: 1, Order: rules.Command{Action: "rematch", Seq: 3}}); out.Err != "" {
		t.Fatal(out.Err)
	}
	old := read(id + ".1")
	now := read(id)
	if old.State.Winner != 1 || now.Round != 2 || len(now.History) != 0 || now.State.Winner != rules.Playing {
		t.Fatal("round history lost")
	}
	replay := rules.New()
	for _, e := range old.History {
		for replay.Tick < e.Tick {
			if replay.Winner != rules.Playing {
				t.Fatal("orders after match")
			}
			replay.Step()
		}
		if err := replay.Apply(e.Side, e.Order); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(replay, old.State) {
		t.Fatal("journal did not reproduce the match")
	}
}

// Each iteration steps and encodes a full frame for 16 live rooms.
// This excludes network traffic and storage.
func BenchmarkLiveRooms(b *testing.B) {
	var rooms [16]match
	for i := range rooms {
		m := &rooms[i]
		m.State = rules.New()
		m.Computer = true
		m.Seed = 7 + i
		m.Round = 1
		m.advance(800)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := range rooms {
			m := &rooms[j]
			if m.State.Winner != rules.Playing {
				m.State = rules.New()
				m.History = nil
			}
			m.advance(1)
			if _, err := json.Marshal(m.frame()); err != nil {
				b.Fatal(err)
			}
		}
	}
}
