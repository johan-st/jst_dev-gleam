package rules

import (
	"os"
	"reflect"
	"slices"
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
	if s.Snapshot().Available[2] != 0 {
		t.Fatal("blackout must stop outgoing power")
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
	s.Lines = []Line{{A: 0, B: 2, Rating: 4}, {A: 1, B: 3, Rating: 4}}
	return s
}

func TestDevicesBuildShareAndSpendLocalCharge(t *testing.T) {
	s := combat()
	s.Nodes[2].X = 616
	s.Nodes[2].Charge = 0
	s.Nodes[3].Y = 660
	s.Lines[0].Rating = 1
	for _, c := range []Command{{Action: "build", From: 2, To: 1}, {Action: "overload", From: 2, To: 1}, {Action: Shield, From: 0}, {Action: Shooter, From: 3}} {
		if s.Apply(0, c) == nil {
			t.Fatal("illegal", c)
		}
	}
	apply(t, &s, 0, Command{Action: Shooter, From: 2})
	if s.Apply(0, Command{Action: Shield, From: 2}) == nil {
		t.Fatal("duplicate device")
	}
	apply(t, &s, 0, Command{Action: "build", From: 2, To: -1, X: 440, Y: 250})
	advance(&s, Cycle)
	if s.Nodes[2].Build != ShooterCost-50 || s.Lines[2].Cost-s.Lines[2].Left != 50 {
		t.Fatal("unfair sharing", s)
	}
	advance(&s, 7*Cycle)
	if s.Nodes[2].Build != 0 || len(s.Shots) != 0 {
		t.Fatal("fired before charging", s)
	}
	for len(s.Shots) == 0 && s.Tick < 10*Cycle {
		s.Step()
	}
	if len(s.Shots) != 1 || s.Nodes[2].Charge != 0 || s.Shots[0].To != 1 {
		t.Fatal("wrong shot", s)
	}
	advance(&s, flight-1)
	if s.Nodes[1].Damage != 0 {
		t.Fatal("early hit")
	}
	s.Step()
	if s.Nodes[1].Damage != 1 {
		t.Fatal(s)
	}
}

func TestShieldHasRangeEnergyCostAndRecovery(t *testing.T) {
	s := combat()
	s.Nodes[3].X = 846
	s.Nodes[3].Y = 200
	s.Nodes[3].Charge = 0
	s.Lines[1].Rating = 1
	apply(t, &s, 1, Command{Action: Shield, From: 3})
	advance(&s, 2*Cycle)
	if s.Nodes[3].Build != 0 || s.Nodes[3].Charge != 0 {
		t.Fatal("incorrect installation cost")
	}
	advance(&s, 2*Cycle)
	s.Lines[1].Off = true
	hit := func() { s.Shots = append(s.Shots, Shot{0, 2, 1, s.Tick, s.Tick + 1}) }
	hit()
	hit()
	s.Step()
	if s.Nodes[3].Charge != 100 || s.Nodes[1].Damage != 1 {
		t.Fatal("expected one block", s)
	}
	advance(&s, Reload)
	s.Nodes[3].Y = 130
	hit()
	s.Step()
	if s.Nodes[1].Damage != 2 || s.Nodes[3].Charge != 100 {
		t.Fatal("shield reached too far")
	}
	s.Nodes[3].Y = 200
	hit()
	s.Step()
	advance(&s, Reload)
	hit()
	s.Step()
	if s.Nodes[3].Charge != 0 || s.Nodes[1].Damage != 3 {
		t.Fatal("empty shield blocked shot")
	}
}

func TestSimultaneousShotsAndCapture(t *testing.T) {
	s := combat()
	for i := range 2 {
		n := &s.Nodes[i+2]
		n.X = 635 - 490*i
		n.Y = 360
		n.Device = Shooter
		s.Nodes[i].Damage = CoreHP - 1
	}
	advance(&s, flight+1)
	if s.Winner != Draw {
		t.Fatal(s)
	}
	s = combat()
	s.Nodes[3].Damage = JunctionHP - 1
	s.Nodes[3].Device = Shooter
	s.Shots = []Shot{{0, 2, 3, 0, 1}}
	s.Step()
	n := s.node(3)
	if n.Side != 0 || n.Charge != 0 || n.Device != "" || n.Damage != 0 || len(s.Lines) != 1 {
		t.Fatal(s)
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
	// Seeds are independent and indexed so scheduling cannot change the sample.
	type result struct{ tick, winner int }
	out := make(chan result, 1000)
	jobs := make(chan int, 1000)
	for seed := range 1000 {
		jobs <- seed
	}
	close(jobs)
	for range 5 {
		go func() {
			for seed := range jobs {
				s := duel(seed)
				out <- result{s.Tick, s.Winner}
			}
		}()
	}
	var count [3]int
	ticks := 0
	var durations []int
	for range 1000 {
		r := <-out
		count[r.winner]++
		ticks += r.tick
		durations = append(durations, r.tick)
	}
	slices.Sort(durations)
	t.Logf("1,000 deterministic duels: Teal %d, Pink %d, draw %d, mean %.1fs, median %.1fs", count[0], count[1], count[2], float64(ticks)/10000, float64(durations[500])/10)
}

func BenchmarkMatch(b *testing.B) {
	for i := range b.N {
		duel(i)
	}
}
