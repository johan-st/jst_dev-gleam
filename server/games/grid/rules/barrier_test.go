package rules

import (
	"reflect"
	"testing"
)

// A Teal feeder runs through a Pink wall at x=480. The Pink generator is
// beyond the shooter's lane. The test can independently set either supply.
func across(rating int) State {
	s := New()
	s.Nodes[0].Invest = 600
	s.Nodes = append(s.Nodes,
		Node{ID: 2, X: 660, Y: 360, Attack: ShooterCost},
		Node{ID: 3, Side: 1, X: 480, Y: 440, Barrier: ShieldCost * Interception})
	s.Lines = []Line{{A: 0, B: 2, Rating: rating}}
	s.NextID = 4
	return s
}

func TestBarrierExchange(t *testing.T) {
	s := across(1)
	s.Lines = append(s.Lines, Line{A: 1, B: 3, Rating: 2})
	advance(&s, 98)
	if s.Nodes[1].Damage != 0 || s.Nodes[3].Charge != 0 || s.Nodes[3].Absorbed == 0 || s.Nodes[3].Barrier >= ShieldCost*Interception || s.Lines[0].Flow >= s.Nodes[3].Absorbed {
		t.Fatal("powered wall must consume hostile dots and reset", s)
	}
	apply(t, &s, 1, Command{Action: "switch", From: 1, To: 3})
	advance(&s, 350)
	if s.Nodes[1].Damage == 0 {
		t.Fatal("depleting a wall must reopen the path", s)
	}
}

func TestBarrierFairSplitAndReplay(t *testing.T) {
	s := across(2)
	s.Nodes = append(s.Nodes, Node{ID: 4, X: 660, Y: 354})
	s.Lines = append(s.Lines, Line{A: 4, B: 0, Rating: 2}, Line{A: 1, B: 3, Rating: 1})
	s.Nodes[3].Y = 360
	s.Nodes[3].Barrier = 15
	s.Dots = []Dot{{Path: []int{0, 2}, Amount: 10, Start: -6, End: 4, Job: capacitor}, {Path: []int{0, 4}, Amount: 10, Start: -6, End: 4, Job: capacitor}}
	replay := s.Clone()
	s.Step()
	replay.Step()
	if !reflect.DeepEqual(s, replay) || s.Nodes[3].Absorbed != 15 || s.Lines[0].Stopped != 7 || s.Lines[1].Stopped != -8 {
		t.Fatal("share hostile traffic including reverse feeds", s)
	}
}

func TestShieldOnlyPaysForHostileCurrent(t *testing.T) {
	s := across(1)
	g := &s.Nodes[3]
	d := Dot{Path: []int{0, 2}, Start: 0, End: 10, Amount: 10}
	s.Tick = 7
	if !s.touches(g, &d) {
		t.Fatal("expected crossing")
	}
	g.Side = 0
	if s.touches(g, &d) {
		t.Fatal("friendly current")
	}
	g.Side, g.Y = 1, 461
	if s.touches(g, &d) {
		t.Fatal("route around tip intercepted")
	}
	g.Barrier += 30
	if !s.touches(g, &d) {
		t.Fatal("first investment dot must widen field")
	}
	g.Powered = true
	g.Mode = true
	s.Dots = []Dot{d}
	s.interdict(0)
	if g.Barrier != 630 || s.Dots[0].Amount != 10 {
		t.Fatal("upgrading wall blocked")
	}
}

func TestBarrierLeavesPriorWork(t *testing.T) {
	s := across(2)
	s.Nodes[2].Attack = 0
	s.Lines = append(s.Lines, Line{A: 1, B: 3, Rating: 2})
	apply(t, &s, 0, Command{Action: Shooter, From: 2})
	s.Nodes[2].Build = 10
	advance(&s, 30)
	if s.Nodes[2].Build != 10 {
		t.Fatal("blocked power completed work", s)
	}
}

func TestCircleAndWallGeometry(t *testing.T) {
	for side := range 2 {
		dir := 1 - 2*side
		gun := Node{Side: side, X: 480, Y: 360, Attack: ShooterCost}
		for _, tc := range []struct {
			x, y int
			hit  bool
		}{{200, 0, true}, {120, -160, true}, {-150, 80, true}, {201, 0, false}, {0, -200, true}, {200, 1, false}} {
			v := Node{ID: 3, Side: 1 - side, X: 480 + dir*tc.x, Y: 360 + tc.y}
			s := New()
			if s.eligible(&gun, &v) != tc.hit {
				t.Fatal(side, tc)
			}
		}
		g := Node{Side: side, X: 480, Y: 360, Barrier: 600}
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
	guard.Powered = true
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
