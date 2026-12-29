package hnefatafl

import (
	"encoding/json"
	"reflect"
	"testing"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/projection"
)

// A checkpoint at any cut must preserve seat proofs, command receipts and
// enough position history for repetition checks.
func TestRoomRecoveryAtEveryCut(t *testing.T) {
	initial := rules.New()
	next, err := initial.Apply(rules.Move{From: "E3", To: "D3"})
	if err != nil {
		t.Fatal(err)
	}
	events := []event{
		{Kind: created, Player: "host", Side: rules.Defenders, InviteHash: "invite", WatchHash: "watch", Frame: &initial.Frame},
		{Kind: joined, Player: "guest", NotifyUserID: "guest-user", Previous: 1},
		{Kind: moved, Player: "host", NotifyUserID: "host-user", Previous: 3, Frame: &next.Frame, CommandID: "cmd"},
	}
	run := func(cut int) projection.Item[room] {
		item := projection.Item[room]{Key: "AAAAAAAA"}
		for i := 0; i <= len(events); i++ {
			if i == cut {
				data, err := json.Marshal(item)
				if err != nil {
					t.Fatal(err)
				}
				item = projection.Item[room]{}
				if err := json.Unmarshal(data, &item); err != nil {
					t.Fatal(err)
				}
			}
			if i < len(events) {
				old, _ := json.Marshal(item)
				state, err := apply(item, events[i])
				if err != nil {
					t.Fatal(err)
				}
				after, _ := json.Marshal(item)
				if string(old) != string(after) {
					t.Fatalf("mutated prior state at %d", i)
				}
				item.State, item.Version = state, uint64(2*i+1)
			}
		}
		return item
	}
	want := run(-1)
	for cut := 0; cut <= len(events); cut++ {
		got := run(cut)
		if got.State.NotifyUsers["host"] != "host-user" || got.State.NotifyUsers["guest"] != "guest-user" {
			t.Fatalf("lost notification binding after cut %d", cut)
		}
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("different room after cut %d", cut)
		}
		zero := 0
		retry := api.Request{Round: 1, Principal: "host", ExpectedMove: &zero, CommandID: "cmd", Move: next.Move}
		if e, why := got.State.decide(api.Move, retry); e.Kind != "" || why != "" {
			t.Fatal("lost move receipt", why)
		}
		if v := got.State.view(api.Request{Principal: "stranger"}); v.View != nil {
			t.Fatal("private view disclosed")
		}
		if v := got.State.view(api.Request{Principal: "stranger", WatchHash: "watch"}); v.View == nil || v.View.Role != "spectator" {
			t.Fatal("lost spectator proof")
		}
	}
}
