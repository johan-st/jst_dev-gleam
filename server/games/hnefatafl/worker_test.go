package hnefatafl

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"jst_dev/server/games/hnefatafl/ai"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/internal/testbroker"
)

func TestComputerSeatIsPrivate(t *testing.T) {
	s := new(Service)
	for _, forged := range []api.Request{
		{Principal: computer},
		{Principal: "guest", Browser: computer},
		{Principal: "guest", Legacy: computer},
		{Principal: "guest", CommandID: computer + "/1/1"},
		{Principal: "guest", Computer: true},
	} {
		forged.ID = "ABCD2345"
		if res, err := s.execute(t.Context(), api.Move, forged); err != nil || res.Error != "invalid request" {
			t.Fatal("external command reached the computer seat", res, err)
		}
	}
	req := api.Request{Principal: api.Member("host"), UserID: "host", Side: rules.Attackers, Computer: true, WatchHash: "watch"}
	guest := api.Request{Principal: strings.Repeat("x", 43), GuestHost: true, Side: rules.Attackers, Computer: true, WatchHash: "watch"}
	if e, reason := (room{}).decide(api.Create, guest); e.Kind != "" || reason != "private game" {
		t.Fatal("guest created a computer room")
	}
	req.Challenge = true
	if e, reason := (room{}).decide(api.Create, req); e.Kind != "" || reason != "invalid setup" {
		t.Fatal("computer game created a public challenge")
	}
	req.Challenge = false
	req.InviteHash = "player"
	if e, reason := (room{}).decide(api.Create, req); e.Kind != "" || reason != "invalid setup" {
		t.Fatal("computer game included a player link")
	}
	req.InviteHash = ""
	req.Invitation = &api.Invitation{ID: "invitee", Name: "Invitee", SenderID: "host"}
	if e, reason := (room{}).decide(api.Create, req); e.Kind != "" || reason != "invalid setup" {
		t.Fatal("computer seat reserved for a member")
	}
}

func TestComputerRecoveryAndRematch(t *testing.T) {
	const id = "ABCD2345"
	ctx := t.Context()
	// Preview uses a private room journal and a separate command bus.
	bus, storage := testbroker.Start(t), testbroker.Start(t)
	open := func() *Service {
		t.Helper()
		s, err := NewWithStorage(ctx, bus(), storage())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.rooms.Close)
		return s
	}
	writer := open()
	host := api.Request{ID: id, Principal: api.Member("host"), UserID: "host"}
	write := func(op string, req api.Request) {
		t.Helper()
		if res, err := writer.write(ctx, op, req); err != nil || res.Error != "" {
			t.Fatalf("%s: %s %v", op, res.Error, err)
		}
	}
	setup := host
	setup.Computer, setup.Side, setup.WatchHash = true, rules.Defenders, "watch"
	write(api.Create, setup)
	// Script a drawn first round through normal move validation with the
	// worker offline. Its first job after recovery will be a rematch reply.
	moves := []string{"E3D3", "E2C2", "D3E3", "C2B2", "E3D3", "B2C2", "D3E3", "C2B2", "E3D3", "B2C2"}
	for i, m := range moves {
		req := host
		if i%2 == 1 {
			req = api.Request{ID: id, Principal: computer}
		}
		req.Move = rules.Move{From: m[:2], To: m[2:]}
		req.Round, req.ExpectedMove, req.CommandID = 1, &i, fmt.Sprint(i)
		write(api.Move, req)
	}
	offer := host
	offer.Action, offer.Round = "offer", 1
	write(api.Rematch, offer)
	// The latest event need not contain a board or be the triggering offer.
	write(api.Join, api.Request{ID: id, Principal: "viewer", Action: api.Watch, WatchHash: "watch"})
	writer.rooms.Close()

	start := func(s *Service) func() {
		t.Helper()
		run, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- s.runComputer(run) }()
		return func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	}
	await := func(s *Service, ply int) room {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			item, err := s.rooms.Current(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			r := item.State
			if r.round() == 2 && len(r.History) == ply+1 {
				return r
			}
			if time.Now().After(deadline) {
				t.Fatalf("computer stalled at round %d, move %d", r.round(), len(r.History)-1)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	writer = open()
	stop := start(writer)
	r := await(writer, 1)
	stop()
	if r.role(computer, 2) != rules.Defenders || r.History[1].Turn != rules.Attackers ||
		r.OfferedBy != "" || len(r.NotifyUsers) != 0 || !r.Spectators["viewer"] {
		t.Fatal("rematch lost the seats, spectator, or notification settings")
	}
	archive := host
	archive.Round = 1
	old, err := writer.execute(ctx, api.Get, archive)
	if err != nil || old.View == nil || !old.View.Computer || old.View.Role != "defenders" ||
		len(old.View.History) != len(moves)+1 || old.View.History[len(moves)].End != "repetition" {
		t.Fatal("missing computer game replay", err)
	}
	// A human turn committed while the durable worker is offline must be
	// picked up by its replacement, even without any connected browsers.
	ply := 1
	req := host
	req.Move = r.History[1].LegalMoves()[0]
	req.Round, req.ExpectedMove, req.CommandID = 2, &ply, "second-round"
	write(api.Move, req)
	writer.rooms.Close()
	replacement := open()
	defer start(replacement)()
	r = await(replacement, 3)
	if r.History[3].Turn != rules.Attackers || len(r.Commands) != 3 {
		t.Fatal("expected exactly one computer reply after restart")
	}
}

// Run with -cpu=1 to compare the cost of opening an unrelated multiplayer
// board on the shared CPU while the computer is continuously searching.
func BenchmarkRoomRead(b *testing.B) {
	s, err := New(b.Context(), testbroker.Start(b)())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(s.rooms.Close)
	host := api.Request{ID: "ABCD2345", Principal: api.Member("host"), UserID: "host"}
	setup := host
	setup.Side, setup.InviteHash, setup.WatchHash = rules.Defenders, "player", "watch"
	if res, err := s.execute(b.Context(), api.Create, setup); err != nil || res.Error != "" {
		b.Fatal(res.Error, err)
	}
	join := api.Request{ID: host.ID, Principal: "guest", InviteHash: "player"}
	if res, err := s.execute(b.Context(), api.Join, join); err != nil || res.Error != "" {
		b.Fatal(res.Error, err)
	}
	for _, name := range []string{"Idle", "Searching"} {
		b.Run(name, func(b *testing.B) {
			if name == "Searching" {
				ctx, cancel := context.WithCancel(b.Context())
				done := make(chan error, 1)
				go func() {
					game := rules.New()
					for {
						if _, err := ai.Choose(ctx, game); err != nil {
							done <- err
							return
						}
					}
				}()
				defer func() {
					cancel()
					if err := <-done; !errors.Is(err, context.Canceled) {
						b.Error(err)
					}
				}()
			}
			for b.Loop() {
				if res, err := s.execute(b.Context(), api.Get, host); err != nil || res.View == nil {
					b.Fatal(res.Error, err)
				}
			}
		})
	}
}

func TestComputerBranchRecoveryAndRepetition(t *testing.T) {
	ctx, broker := t.Context(), testbroker.Start(t)
	open := func() *Service {
		s, err := New(ctx, broker())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.rooms.Close)
		return s
	}
	s := open()
	host := api.Request{ID: "FORK2345", Principal: api.Member("host"), UserID: "host"}
	write := func(op string, req api.Request, expected string) {
		t.Helper()
		res, err := s.write(ctx, op, req)
		if err != nil || res.Error != expected {
			t.Fatalf("%s: %v, %v; want %q", op, res, err, expected)
		}
	}
	state := func() room {
		t.Helper()
		item, err := s.rooms.Current(ctx, host.ID)
		if err != nil {
			t.Fatal(err)
		}
		return item.State
	}
	setup := host
	setup.Computer, setup.Side, setup.WatchHash = true, rules.Defenders, "watch"
	write(api.Create, setup, "")
	settings := ai.Default()
	settings.TimeMS, settings.Steps, settings.Seed = 0, 1200, 77
	change := host
	change.Round, change.Settings = 1, &settings
	moves := []string{"E3D3", "E2C2", "D3E3", "C2B2", "E3D3", "B2C2", "D3E3", "C2B2", "E3D3", "B2C2"}
	play := func(round, ply int) {
		t.Helper()
		req := host
		if ply%2 == 1 {
			req = api.Request{ID: host.ID, Principal: computer}
		}
		req.Round, req.ExpectedMove, req.CommandID = round, &ply, fmt.Sprint(ply)
		req.Move = rules.Move{From: moves[ply][:2], To: moves[ply][2:]}
		write(api.Move, req, "")
	}
	play(1, 0)
	write(api.Configure, change, "")
	if r := state(); r.TurnSettings != ai.Default() || r.Settings != settings {
		t.Fatal("changed the in-flight search")
	}
	for i := 1; i < len(moves); i++ {
		play(1, i)
	}
	if state().History[10].End != "repetition" {
		t.Fatal("missing draw")
	}
	branch := host
	ply := 10
	branch.Round, branch.SourceRound, branch.ExpectedMove, branch.SettingsVersion = 1, 1, &ply, 1
	write(api.Branch, branch, "invalid branch")
	ply = 8
	write(api.Branch, branch, "")
	before := state()
	s.rooms.Close()
	s = open()
	if after := state(); !reflect.DeepEqual(before, after) || after.Settings != settings || len(after.Commands) != 0 || after.role(computer, 2) != rules.Attackers {
		t.Fatal("branch changed after recovery", after)
	}
	play(2, 8)
	play(2, 9)
	if state().History[10].End != "repetition" {
		t.Fatal("branch discarded repetition history")
	}
	offer := host
	offer.Round, offer.Action = 2, "offer"
	write(api.Rematch, offer, "")
	write(api.Rematch, api.Request{ID: host.ID, Round: 2, Principal: computer, Action: "accept", RematchVersion: 1}, "")
	r := state()
	if r.Lines[2].Number != 2 || r.Lines[2].Branch != 0 || r.role(computer, 3) != rules.Defenders || r.TurnSettings != settings {
		t.Fatal("rematch after branch did not swap seats exactly once", r.Lines)
	}
	branch.Round, branch.SourceRound, ply = 3, 1, 0
	write(api.Branch, branch, "")
	r = state()
	if r.Lines[3].Number != 1 || r.Lines[3].Branch != 2 || r.role(computer, 4) != rules.Attackers {
		t.Fatal("wrong seats after branching across a rematch", r.Lines)
	}
	row, ok := (listing{seats: r.seats, sequence: 1, round: r.round(), turn: r.History[0].Turn}).summary(host.ID, host.UserID)
	if !ok || row.Round != 1 || row.Branch != 2 || row.Status != "turn" || row.Role != rules.Defenders {
		t.Fatal("directory mismatch", row)
	}
}

func TestSearchStopsOnRemoteBranch(t *testing.T) {
	ctx, connect := t.Context(), testbroker.Start(t)
	open := func() *Service {
		service, err := New(ctx, connect())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(service.rooms.Close)
		return service
	}
	writer, worker := open(), open()
	const id = "FORK2345"
	host := api.Request{ID: id, Principal: api.Member("host"), UserID: "host"}
	setup := host
	setup.Computer, setup.Side, setup.WatchHash = true, rules.Attackers, "watch"
	if res, err := writer.execute(ctx, api.Create, setup); err != nil || res.Error != "" {
		t.Fatal(res.Error, err)
	}

	search, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	changes, err := worker.rooms.Changes(search)
	if err != nil {
		t.Fatal(err)
	}
	first, err := worker.rooms.Current(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	go worker.watchTurn(search, changes, first, stop)

	// A new line from the opening has the exact same board, turn and ply.
	// Only the new round distinguishes it from the search in progress.
	ply := 0
	host.Round, host.SourceRound, host.ExpectedMove = 1, 1, &ply
	if res, err := writer.execute(ctx, api.Branch, host); err != nil || res.Error != "" {
		t.Fatal(res.Error, err)
	}
	select {
	case <-search.Done():
		if cause := context.Cause(search); !errors.Is(cause, errSuperseded) {
			t.Fatalf("unexpected cancellation: %v", cause)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("remote branch did not cancel the search")
	}
}
