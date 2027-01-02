package rules

import (
	"encoding/json"
	"reflect"
	"testing"
)

func feeder(x, rating int) State {
	s := New()
	s.NextID = 3
	s.Nodes = append(s.Nodes, Node{ID: 2, X: x, Y: 360})
	s.Lines = []Line{{A: 0, B: 2, Rating: rating}}
	return s
}

func TestDotArrivesOnlyAfterFlight(t *testing.T) {
	s := feeder(314, 1)
	s.Nodes[2].Bank = AccumulatorCost
	advance(&s, 2)
	if len(s.Dots) != 1 || s.Dots[0].Amount != 10 || s.Dots[0].End != 7 || s.Snapshot().Lines[0].Used != 1 {
		t.Fatal("one occupied slot", s)
	}
	advance(&s, 4)
	if len(s.Dots) != 1 || s.Nodes[2].Charge != 0 {
		t.Fatal("credited before arrival", s)
	}
	advance(&s, 46)
	if s.Nodes[2].Charge != 100 || s.Lines[0].Flow != 100 || len(s.Dots) != 1 {
		t.Fatal("ten received dots must equal one energy", s)
	}
	far := feeder(714, 1)
	far.Nodes[2].Bank = AccumulatorCost
	advance(&far, 52)
	if far.Nodes[2].Charge != 50 || len(far.Dots) != 1 {
		t.Fatal("a long trip did not hold the slot", far)
	}
}

func TestWidenClosesBothDirectionsAndCostsDots(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s := feeder(314, 1)
		s.Nodes[2].Bank = AccumulatorCost
		advance(&s, 2)
		a, b := 0, 2
		if reverse {
			a, b = b, a
		}
		apply(t, &s, 0, Command{Action: "build", From: a, To: b})
		l := &s.Lines[0]
		if len(s.Dots) != 0 || !l.Mode || l.Invest != 10 || s.lineWidth(l) != 106 || s.Snapshot().Available[2] != 0 {
			t.Fatal("in-flight energy must pay the closed line", s)
		}
		if s.Apply(0, Command{Action: "switch", From: b, To: a}) == nil {
			t.Fatal("reopened before payment")
		}
		for l.Rating < 2 && s.Tick < 30 {
			s.Step()
			if len(s.Dots) > 0 || s.Nodes[2].Charge != 0 || l.Flow != 0 {
				t.Fatal("power leaked during work", s)
			}
		}
		if l.Rating != 2 || s.Tick != 25 {
			t.Fatal("wrong widening bill", s)
		}
		apply(t, &s, 0, Command{Action: "reopen", From: a, To: b})
		advance(&s, 3)
		if len(s.Dots) != 2 || s.Snapshot().Lines[0].Used != 2 {
			t.Fatal("slots did not double", s)
		}
	}
}

func TestRelayHoldsSlotUntilNextHopAndRestoresInFlight(t *testing.T) {
	s := feeder(274, 2)
	s.NextID = 4
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 710, Y: 360, Attack: ShooterCost})
	s.Lines = append(s.Lines, Line{A: 2, B: 3, Rating: 1})
	advance(&s, 12)
	if len(s.Dots) != 3 || s.Nodes[3].Charge != 0 {
		t.Fatal("two dots should queue behind the occupied span", s)
	}
	frozen := s.Clone()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var replay State
	if err = json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	for range 120 {
		s.Step()
		replay.Step()
		for _, l := range s.Snapshot().Lines {
			if l.Used > l.Rating {
				t.Fatalf("overflow on %d-%d at %d: %d", l.A, l.B, s.Tick, l.Used)
			}
		}
	}
	if !reflect.DeepEqual(replay, s) || frozen.Nodes[3].Charge != 0 || s.Nodes[1].Damage == 0 {
		t.Fatal("transport checkpoint or clone lost data")
	}
}

func TestDeviceInstallationClosesTransit(t *testing.T) {
	s := feeder(314, 1)
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 500, Y: 360})
	s.NextID = 4
	s.Lines = append(s.Lines, Line{A: 2, B: 3, Rating: 2})
	apply(t, &s, 0, Command{Action: Shield, From: 2})
	advance(&s, 52)
	if s.Nodes[2].Build != ShieldCost-100 || s.Nodes[3].Charge != 0 || s.Snapshot().Available[3] != 0 {
		t.Fatal("installation must consume arrivals without relaying", s)
	}
	advance(&s, 60)
	if s.Nodes[2].Build != 0 || s.Snapshot().Available[3] == 0 {
		t.Fatal("finished device did not reopen", s)
	}
}

func TestCoreConsumesGeneratedDots(t *testing.T) {
	s := feeder(314, 1)
	apply(t, &s, 0, Command{Action: "upgrade", From: 0})
	advance(&s, 2)
	if s.Nodes[0].Invest != 10 || s.Nodes[0].output() <= 400 {
		t.Fatal("first paid dot must increase output", s)
	}
	advance(&s, 600)
	if !s.Nodes[0].Mode || s.Nodes[0].output() <= 2000 || len(s.Dots) != 0 {
		t.Fatal("core mode must not stop at an old threshold", s)
	}
	apply(t, &s, 0, Command{Action: "resume"})
	power := s.Nodes[0].output()
	advance(&s, Cycle)
	if s.Nodes[0].output() != power || s.Snapshot().Available[0] != power {
		t.Fatal("stopped upgrading", s)
	}
}

func TestDestroyedPathCannotDeliver(t *testing.T) {
	s := feeder(314, 2)
	s.Nodes[2].Bank = AccumulatorCost
	advance(&s, 4)
	s.remove(2)
	advance(&s, 10)
	if len(s.Dots) != 0 || len(s.Lines) != 0 || s.node(2) != nil {
		t.Fatal("orphaned energy after destruction", s)
	}
}
