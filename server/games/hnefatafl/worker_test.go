package hnefatafl

import (
	"context"
	"errors"
	"fmt"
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
