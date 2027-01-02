package rules

import (
	"slices"
	"testing"
)

func TestPushIsIndependentOfDemand(t *testing.T) {
	idle := feeder(314, 1)
	idle.NextID = 4
	idle.Nodes = append(idle.Nodes, Node{ID: 3, X: 114, Y: 560})
	idle.Lines = append(idle.Lines, Line{A: 3, B: 0, Rating: 1})
	busy := idle.Clone()
	apply(t, &busy, 0, Command{Action: Shooter, From: 2})
	overflow := 0
	for range Cycle {
		idle.Step()
		busy.Step()
		first := idle.Lines[0]
		overflow += first.Overflow
		for _, line := range []Line{first, idle.Lines[1], busy.Lines[0], busy.Lines[1]} {
			if line.Push != 200 || line.Invest != first.Invest || line.GrowthCarry != first.GrowthCarry ||
				line.Invest*growthCost+line.GrowthCarry != overflow*pushScale {
				t.Fatal("the two lines did not receive equal shares or exactly 10% of excess", line, overflow)
			}
		}
	}
	if len(idle.Dots) != 0 || busy.Lines[0].Flow <= 0 || busy.Lines[1].Flow != 0 || idle.Lines[0].Invest == 0 {
		t.Fatal("push must not create free deliveries or block normal flow")
	}
}

func TestPressureWavePoolsIncomingLinesAndCannotCycle(t *testing.T) {
	s := feeder(314, 1)
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 114, Y: 560}, Node{ID: 4, X: 314, Y: 560}, Node{ID: 5, X: 514, Y: 560})
	s.Lines = append(s.Lines,
		Line{A: 3, B: 0, Rating: 1}, Line{A: 2, B: 3, Rating: 1},
		Line{A: 4, B: 2, Rating: 1}, Line{A: 3, B: 4, Rating: 1}, Line{A: 4, B: 5, Rating: 1})
	backwards := s.Clone()
	slices.Reverse(backwards.Lines)
	s.Step()
	backwards.Step()
	for i, want := range []int{200, 200, 0, 50, 50, 100} {
		line := s.Lines[i]
		if line.Push != want || line != *backwards.line(line.A, line.B) {
			t.Fatalf("line %d, want push %d, got %+v", i, want, line)
		}
	}
}

func TestPushStopsAtOfflineCoreAndSkippedBranches(t *testing.T) {
	s := feeder(314, 1)
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 514, Y: 360}, Node{ID: 4, X: 314, Y: 560})
	s.Lines = append(s.Lines, Line{A: 2, B: 3, Rating: 1, Off: true}, Line{A: 0, B: 4, Cost: 300, Left: 300})
	s.Step()
	if s.Lines[0].Push != 400 || s.Lines[1].Push != 0 || s.Lines[2].Push != 0 {
		t.Fatal("unavailable line split push", s.Lines)
	}
	s.Nodes[2].Bank, s.Nodes[2].Charge = 200, 200
	apply(t, &s, 0, Command{Action: "upgrade", From: 0})
	before := s.Lines[0]
	advance(&s, 12)
	l := s.Lines[0]
	if l.Push != 0 || l.Invest != before.Invest || l.GrowthCarry != before.GrowthCarry {
		t.Fatal("offline core or stored power grew a conduit", l)
	}
}

func TestPushOnlyWidensWhereThroughputIsInsufficient(t *testing.T) {
	s := feeder(314, 3)
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 514, Y: 360}, Node{ID: 4, X: 314, Y: 560})
	s.Lines = append(s.Lines, Line{A: 2, B: 3, Rating: 1}, Line{A: 4, B: 2, Rating: 2})
	s.Step()
	for i, want := range []int{100, 50, 0} {
		if s.Lines[i].Overflow != want {
			t.Fatalf("line %d, want overflow %d, got %+v", i, want, s.Lines[i])
		}
	}
	long := feeder(714, 1)
	long.Step()
	if l := long.Lines[0]; l.Push != 400 || l.Overflow != 350 {
		t.Fatal("long line must account for double travel time", l)
	}
	atCapacity := feeder(314, 4)
	advance(&atCapacity, Cycle)
	if l := atCapacity.Lines[0]; l.GrowthCarry != 0 || l.Invest != 0 || l.Overflow != 0 {
		t.Fatal("no overflow at rated push", l)
	}
}

func TestRestorePaidConduitWithoutManualWork(t *testing.T) {
	s := feeder(314, 1)
	l := &s.Lines[0]
	l.LegacyMode, l.LegacyBoost, l.Invest = true, 320, 35
	s.RestoreCapabilities()
	if l.LegacyMode || l.LegacyBoost != 0 || l.Invest != 35 || s.Snapshot().Available[2] <= 100 {
		t.Fatal("old widening order did not resume service", l)
	}
}
