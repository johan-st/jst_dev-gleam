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
		retry := api.Request{Round: 1, Principal: api.Member("host-user"), UserID: "host-user", Browser: "host", ExpectedMove: &zero, CommandID: "cmd", Move: next.Move}
		if e, why := got.State.decide(api.Move, retry); e.Kind != "" || why != "" {
			t.Fatal("lost move receipt", why)
		}
		if v := got.State.view(api.Request{Principal: "stranger"}); v.View != nil {
			t.Fatal("private view disclosed")
		}
		if ev, reason := got.State.decide(api.Join, api.Request{Principal: "stranger", Action: api.Watch, WatchHash: "watch"}); reason != "" || ev.Kind != watched {
			t.Fatal("lost spectator proof")
		}
	}
}

func TestGuestSeatAndMemberReservation(t *testing.T) {
	// This is the JSON shape of a pre-membership checkpoint. A notification
	// address is not proof of ownership, even if it matches the logged-in user.
	var r room
	if err := json.Unmarshal([]byte(`{"Creation":{"Player":"browser","Side":"defenders","InviteHash":"link"},"NotifyUsers":{"browser":"alice"}}`), &r); err != nil {
		t.Fatal(err)
	}
	host := api.Request{Principal: api.Member("alice"), UserID: "alice"}
	guest := api.Request{Principal: "browser"}
	if _, why := r.decide(api.Report, guest); why != "private game" || r.view(guest).View != nil {
		t.Fatal("old host cookie retained guest access")
	}
	if r.player(host) == "browser" {
		t.Fatal("alert recipient inherited an old seat")
	}
	host.Browser = "browser"
	host.Invitation = &api.Invitation{ID: "bob", Name: "Bob", SenderID: "alice", From: "Alice"}
	host.Action = api.Invite
	e, why := r.decide(api.Join, host)
	if why != "" || e.Kind != invited {
		t.Fatal("original browser could not invite", why)
	}
	r.seats.change(e)
	checkpoint, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var restored room
	if err = json.Unmarshal(checkpoint, &restored); err != nil || !reflect.DeepEqual(r, restored) {
		t.Fatal("lost invitation in checkpoint", err)
	}
	row := listing{seats: restored.seats, round: 1, sequence: 2}
	for _, id := range []string{"", "browser", "alice"} {
		if _, ok := row.summary("ABCD2345", id); ok {
			t.Fatal("guest seat appeared in account directory", id)
		}
	}
	invitee := api.Request{Principal: api.Member("bob"), UserID: "bob", Browser: "browser", InviteVersion: 1}
	if result, ok := row.summary("ABCD2345", invitee.UserID); !ok || result.Status != "invitation" || result.Other != "Alice" {
		t.Fatal("shared device hid invitation", result)
	}
	invitee.Action = api.Withdraw
	if _, why := restored.decide(api.Join, invitee); why == "" {
		t.Fatal("recipient used shared cookie to withdraw")
	}
	invitee.Action = api.Accept
	if e, why := restored.decide(api.Join, invitee); why != "" || e.Kind != joined || e.Player != invitee.Principal {
		t.Fatal("wrong account joined", why)
	}
}

func TestDirectoryTracksRematchesAndClosure(t *testing.T) {
	l := listing{round: 1, sequence: 5, ended: true, winner: rules.Defenders}
	l.change(event{Kind: created, Player: api.Member("host"), Side: rules.Defenders})
	l.change(event{Kind: joined, Player: api.Member("opponent")})
	check := func(player, status string, side rules.Side) {
		t.Helper()
		row, ok := l.summary("ABCD2345", player)
		if ok != (status != "") || row.Status != status || row.Role != side {
			t.Fatalf("%s got %+v visible %t", player, row, ok)
		}
	}
	check("host", "won", rules.Defenders)
	check("opponent", "lost", rules.Attackers)
	check("spectator", "", "")
	l.offer = api.Member("host")
	check("host", "offered", rules.Defenders)
	check("opponent", "rematch", rules.Attackers)
	l.round, l.ended, l.offer, l.turn = 2, false, "", rules.Defenders
	check("host", "playing", rules.Attackers)
	check("opponent", "turn", rules.Defenders)
	l.closed = true
	check("host", "", "")
}
