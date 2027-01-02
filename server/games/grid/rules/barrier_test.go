package rules

import (
	"reflect"
	"testing"
)

// A Teal feeder runs through a Pink wall at x=480. The Pink generator is
// beyond the shooter's lane. The test can independently set either supply.
func across(rating int) State {
	s := New()
	s.Nodes[0].Level = 2
	s.Nodes = append(s.Nodes,
		Node{ID: 2, X: 660, Y: 360, Device: Shooter},
		Node{ID: 3, Side: 1, X: 480, Y: 440, Device: Shield, Charge: 100})
	s.Lines = []Line{{A: 0, B: 2, Rating: rating}}
	s.NextID = 4
	return s
}

func transmit(s *State, count int) {
	// A level-one core launches at most one dot per tick. Pause its
	// output after the requested volume and allow those dots to arrive.
	s.Nodes[0].Level = 1
	sent := 0
	for sent < count && s.Tick < 2000 {
		s.Step()
		if n := len(s.Dots); n > 0 && s.Dots[n-1].Start == s.Tick {
			sent++
		}
	}
	s.Upgrade[0] = 400
	advance(s, 10)
}

func TestBarrierExchange(t *testing.T) {
	for _, tc := range []struct{ rating, supply, pass int }{{1, 1, 0}, {2, 1, 0}, {4, 1, 1}, {8, 1, 5}, {8, 2, 2}} {
		s := across(tc.rating)
		s.Nodes[3].Charge = 100 * tc.supply
		// Send exactly ten dots per unit and let the last crossing clear.
		transmit(&s, tc.rating*10)
		g := s.Nodes[3]
		if s.Nodes[1].Damage != tc.pass || s.Nodes[2].Charge != 0 ||
			g.Charge*Interception+g.ZapCredit != (tc.supply*3-(tc.rating-tc.pass))*100 {
			t.Fatalf("rating %d supply %d expected %d delivered: %+v", tc.rating, tc.supply, tc.pass, s)
		}
	}
}

func TestBarrierFairSplitAndReplay(t *testing.T) {
	s := across(2)
	s.Nodes = append(s.Nodes, Node{ID: 4, X: 660, Y: 300})
	s.NextID = 5
	s.Lines = append(s.Lines, Line{A: 4, B: 0, Rating: 2})
	s.Nodes[2].Device = ""
	s.Nodes[3].Y = 410
	// Ten pairs of dots cross together. Each pair faces a shared budget of 15.
	for range 10 {
		s.Nodes[3].Charge = 5
		s.Dots = []Dot{{Path: []int{0, 2}, Amount: 10, Start: s.Tick - 6, End: s.Tick + 4, Job: capacitor},
			{Path: []int{0, 4}, Amount: 10, Start: s.Tick - 6, End: s.Tick + 4, Job: capacitor}}
		replay := s.Clone()
		s.Step()
		replay.Step()
		if !reflect.DeepEqual(s, replay) {
			t.Fatal("interception replay mismatch")
		}
	}
	if s.Dots[0].Amount+s.Dots[1].Amount != 5 ||
		s.Nodes[3].Absorbed != 150 || s.Lines[0].StopX != 480 || s.Lines[0].Stopped != 75 || s.Lines[1].Stopped != -75 {
		t.Fatal("two lines must share one shield and respect reverse current", s)
	}
}

func TestShieldOnlyPaysForHostileCurrent(t *testing.T) {
	s := across(4)
	s.Nodes[2].Device = ""
	s.Nodes[2].Charge = Storage
	advance(&s, Cycle)
	if s.Nodes[3].Charge != 100 {
		t.Fatal("idle line drained a shield")
	}
	s.Lines[0].Off = true
	s.Nodes[2].Charge = 0
	s.Step()
	if s.Nodes[3].Charge != 100 || s.Lines[0].Stopped != 0 {
		t.Fatal("disconnected line drained shield")
	}
	s.Lines[0].Off = false
	s.Nodes[3].Side = 0
	advance(&s, 12)
	if s.Nodes[3].Charge != 100 || s.Nodes[2].Charge == 0 {
		t.Fatal("friendly current intercepted", s)
	}
	s.Nodes[3].Side = 1
	s.Nodes[3].Y = 461
	advance(&s, 10)
	if s.Nodes[3].Charge != 100 || s.Nodes[2].Charge == 0 {
		t.Fatal("flanking route blocked", s)
	}
	s.Nodes[3].Y = 440
	s.Nodes[3].Build = 20
	s.Step()
	if s.Lines[0].Stopped != 0 {
		t.Fatal("unfinished guard blocked a line")
	}
}

func TestBarrierLeavesStoredPowerAndPriorWork(t *testing.T) {
	s := across(2)
	s.Nodes[2].Charge = 100
	advance(&s, 10)
	if s.Nodes[1].Damage != 1 || s.Lines[0].Flow != 0 || s.Lines[0].Stopped != 20 {
		t.Fatal("behind the barrier a charged shooter must still fire", s)
	}
	s = across(2)
	s.Nodes[2].Device = ""
	s.Nodes = append(s.Nodes, Node{ID: 4, X: 360, Y: 360})
	s.Lines = []Line{{A: 0, B: 4, Rating: 2}, {A: 4, B: 2, Rating: 2}}
	s.NextID = 5
	apply(t, &s, 0, Command{Action: Shooter, From: 2})
	apply(t, &s, 0, Command{Action: "build", From: 2, To: -1, X: 640, Y: 560})
	s.Nodes[2].Build = 1
	s.Lines[2].Left = 1
	advance(&s, 20)
	if s.Nodes[2].Build != 1 || s.Lines[2].Left != 1 || s.Nodes[2].Charge != 0 {
		t.Fatal("blocked energy completed a job", s)
	}
}

func TestSerialBarriersCannotSpendTwice(t *testing.T) {
	s := across(1)
	s.Nodes = append(s.Nodes, Node{ID: 4, Side: 1, X: 300, Y: 280, Device: Shield, Charge: 100})
	transmit(&s, 10)
	if s.Nodes[2].Charge != 0 || s.Nodes[3].Charge != 100 || s.Nodes[4].Charge != 66 || s.Nodes[4].ZapCredit != 2 {
		t.Fatal("only the first wall should spend charge", s)
	}
}

func TestVolleyCanSplitAtWall(t *testing.T) {
	s := across(1)
	s.Nodes[2].Charge = Storage
	s.Nodes[3].X, s.Nodes[3].Charge = 740, BlockCost
	s.combat()
	if len(s.Shots) != 1 || s.Shots[0].Stops != [2]int{740, 0} || s.Nodes[1].Damage != 1 || s.Nodes[3].Charge != 0 {
		t.Fatal("one blocked shot and one hit expected", s)
	}
}

func TestLaneAndWallGeometry(t *testing.T) {
	for side := range 2 {
		dir := 1 - 2*side
		gun := Node{Side: side, X: 480, Y: 360}
		for _, tc := range []struct {
			x, y int
			hit  bool
		}{{200, 48, true}, {120, -48, true}, {1, 49, false}, {201, 0, false}, {-1, 0, false}, {0, 0, false}} {
			v := Node{X: 480 + dir*tc.x, Y: 360 + tc.y}
			if inLane(&gun, &v) != tc.hit {
				t.Fatal(side, tc)
			}
		}
		g := Node{Side: side, X: 480, Y: 360}
		a, b := Node{X: 240, Y: 460}, Node{X: 720, Y: 460}
		if !crossesWall(&g, &a, &b) || !crossesWall(&g, &b, &a) {
			t.Fatal("tip missed")
		}
		b.Y++
		if crossesWall(&g, &a, &b) {
			t.Fatal("rounded diagonal outside the tip")
		}
		a.Y, b.Y = 360, 360
		mid := Node{X: 480, Y: 360}
		if crossesWall(&g, &a, &mid) == crossesWall(&g, &mid, &b) {
			t.Fatal("endpoint must count once")
		}
	}
	s := across(1)
	gun, guard := &s.Nodes[2], &s.Nodes[3]
	guard.X, guard.Y = 744, 440
	guard.Charge = 125
	if s.guard(gun, &s.Nodes[1]) != guard {
		t.Fatal("crossing shot was not intercepted")
	}
	guard.X = 619
	if s.guard(gun, &s.Nodes[1]) != nil {
		t.Fatal("wall behind the gun intercepted shot")
	}
	guard.X, guard.Y = 744, 360
	if s.target(gun) != guard || s.guard(gun, guard) != nil {
		t.Fatal("the emitter must be vulnerable")
	}
}
