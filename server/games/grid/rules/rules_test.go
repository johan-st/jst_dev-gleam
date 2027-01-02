package rules

import (
	"os"
	"reflect"
	"testing"
)

func advance(s *State, n int) {
	for range n {
		s.Step()
	}
}
func apply(t *testing.T, s *State, side int, c Command) {
	t.Helper()
	if err := s.Apply(side, c); err != nil {
		t.Fatalf("tick %d, order %+v: %v", s.Tick, c, err)
	}
}

func TestContinuousConstructionAndCharge(t *testing.T) {
	s := New()
	for _, p := range []int{160, 560} {
		apply(t, &s, 0, Command{Action: "build", From: 0, To: -1, X: 114, Y: p})
	}
	advance(&s, 25)
	if s.Lines[0].Left != 200 || s.Lines[1].Left != 200 {
		t.Fatal(s.Lines)
	}
	advance(&s, 50)
	if s.Lines[0].Rating != 1 || s.Nodes[2].Charge != 0 {
		t.Fatal(s)
	}
	advance(&s, Cycle)
	if s.Nodes[2].Charge != 100 || s.Nodes[3].Charge != 100 {
		t.Fatal(s.Nodes)
	}
	apply(t, &s, 0, Command{Action: "upgrade", From: 0})
	if s.Snapshot().Defense[2] != 100 {
		t.Fatal("blackout must preserve local defense")
	}
	advance(&s, UpgradeTime-1)
	if s.Nodes[0].Level != 1 || s.Nodes[2].Charge != 100 {
		t.Fatal(s)
	}
	s.Step()
	if s.Nodes[0].Level != 2 {
		t.Fatal("core did not restart")
	}
}

func TestServerRejectsInvalidOrders(t *testing.T) {
	s := New()
	before := s.Clone()
	for _, c := range []Command{
		{Action: "upgrade"}, {Action: "build", From: 1, To: -1, X: 450, Y: 300},
		{Action: "build", To: 1}, {Action: "build", To: -1, X: -1, Y: 150},
		{Action: "build", To: -1, X: 106, Y: 365}, {Action: "overload", To: 1},
		{Action: "build", To: 900}, {Action: "win"},
	} {
		if s.Apply(0, c) == nil || !reflect.DeepEqual(s, before) {
			t.Fatalf("accepted %+v", c)
		}
	}
}

func combat() State {
	s := New()
	s.Nodes = append(s.Nodes, Node{ID: 2, Side: 0, X: 310, Y: 300, Charge: 200}, Node{ID: 3, Side: 1, X: 610, Y: 440, Charge: 200})
	s.NextID = 4
	s.Lines = []Line{{A: 0, B: 2, Rating: 4}, {A: 1, B: 3, Rating: 4}, {A: 2, B: 1, Rating: 8}, {A: 3, B: 0, Rating: 8}}
	return s
}

func TestTravelAndSimultaneousOverloads(t *testing.T) {
	s := combat()
	for side := range 2 {
		apply(t, &s, side, Command{Action: "overload", From: side, To: 1 - side})
		if s.Nodes[side+2].Charge != 100 {
			t.Fatal("wrong reserve debit")
		}
		if got := s.Snapshot(); got.Available[side] != 0 || got.Reach[1-side] != 0 {
			t.Fatal("committed power still spendable")
		}
	}
	advance(&s, Cycle-1)
	if s.Winner != Playing {
		t.Fatal("early win")
	}
	s.Step()
	if s.Winner != Draw {
		t.Fatal(s.Winner)
	}
}

func TestCrossingAndSwitch(t *testing.T) {
	s := combat()
	s.Nodes[2].X = 588
	s.Nodes[2].Y = 112
	s.Nodes[3].X = 370
	s.Nodes[3].Y = 112
	s.Lines = s.Lines[:2]
	if s.Snapshot().Available[2] != 500 {
		t.Fatal(s.Snapshot())
	}
	apply(t, &s, 0, Command{Action: "switch", From: 0, To: 2})
	if s.Snapshot().Available[2] != 200 || s.Snapshot().Available[3] != 600 {
		t.Fatal(s.Snapshot())
	}
}

func TestBotAndReplay(t *testing.T) {
	s, replay := New(), New()
	for s.Winner == Playing {
		if c, ok := s.Bot(1, 7); ok {
			apply(t, &s, 1, c)
			apply(t, &replay, 1, c)
		}
		s.Step()
		replay.Step()
	}
	if s.Winner != 1 || !reflect.DeepEqual(s, replay) {
		t.Fatal(s)
	}
	t.Logf("Bot victory after %.1f seconds", float64(s.Tick)/10)
}

func duel(seed int) State {
	s := New()
	for s.Winner == Playing {
		a, goA := s.Bot(0, seed)
		b, goB := s.Bot(1, (seed*31+17)%131)
		if goA {
			_ = s.Apply(0, a)
		}
		if goB {
			_ = s.Apply(1, b)
		}
		s.Step()
	}
	return s
}
func TestDuelBalance(t *testing.T) {
	if os.Getenv("GRID_DUELS") == "" {
		t.Skip("set GRID_DUELS to run the balance sample")
	}
	var count [3]int
	ticks := 0
	for seed := range 1000 {
		s := duel(seed)
		count[s.Winner]++
		ticks += s.Tick
	}
	t.Logf("1,000 deterministic duels: Teal %d, Pink %d, draw %d, mean %.1fs", count[0], count[1], count[2], float64(ticks)/10000)
}

func BenchmarkMatch(b *testing.B) {
	for i := range b.N {
		duel(i)
	}
}
