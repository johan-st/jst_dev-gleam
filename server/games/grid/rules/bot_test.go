package rules

import (
	"reflect"
	"testing"
)

func botPosition(nodes ...Node) State {
	s := New()
	s.Tick = 15
	for _, n := range nodes {
		n.ID = s.NextID
		s.NextID++
		s.Nodes = append(s.Nodes, n)
		s.Lines = append(s.Lines, Line{A: n.Side, B: n.ID, Rating: 1})
	}
	return s
}

func TestBotCountersThreatToCore(t *testing.T) {
	s := botPosition(Node{Side: 1, X: 290, Y: 360, Attack: ShooterCost})
	before := s.Clone()
	c, ok := s.Bot(0, 7)
	if !ok || c.Action != "build" || c.From != 0 || c.To != -1 {
		t.Fatalf("expected a defensive junction, got %+v", c)
	}
	if again, ok := s.Bot(0, 7); !ok || again != c || !reflect.DeepEqual(before, s) {
		t.Fatal("bot decision changed the board or depended on earlier calls")
	}
	apply(t, &s, 0, c)
	if dist2(s.Nodes[3], s.Nodes[2]) > ShooterRange*ShooterRange {
		t.Fatalf("defense at %+v cannot hit the threat", c)
	}
	for range Cycle {
		s.Step()
		if next, ok := s.Bot(0, 7); ok {
			if next.Action != Shooter || next.From != 3 {
				t.Fatalf("expected a counter-shot, got %+v", next)
			}
			apply(t, &s, 0, next)
			return
		}
	}
	t.Fatal("bot never armed the defensive junction")
}

func TestBotFlanksDefender(t *testing.T) {
	s := botPosition(Node{Side: 1, X: 730, Y: 360, Funding: Shooter, Build: ShooterCost})
	c, ok := s.Bot(0, 7)
	if !ok || c.Action != "build" || c.To != -1 {
		t.Fatalf("expected an attack, got %+v", c)
	}
	apply(t, &s, 0, c)
	site := s.Nodes[3]
	if dist2(site, s.Nodes[2]) <= ShooterRange*ShooterRange || dist2(site, s.Nodes[1]) > botRange(4)*botRange(4) {
		t.Fatalf("exposed or out of range at %+v", c)
	}
}

func TestBotStopsAtPaidRangeAndFocusesCore(t *testing.T) {
	s := botPosition(
		Node{Side: 0, X: 688, Y: 360, Funding: Shooter, Attack: 170, Build: ShooterCost - 170},
		Node{Side: 1, X: 570, Y: 360},
	)
	c, ok := s.Bot(0, 7)
	if !ok || c.Action != "stop" || c.From != 2 {
		t.Fatalf("expected to use paid range immediately, got %+v", c)
	}
	apply(t, &s, 0, c)
	if s.target(s.node(2)) != s.node(3) {
		t.Fatal("expected the decoy to be closer")
	}
	c, ok = s.Bot(0, 7)
	if !ok || c.Action != "target" || c.From != 2 || c.To != 1 {
		t.Fatalf("expected to focus the core, got %+v", c)
	}
	apply(t, &s, 0, c)
}

func TestBotRestoresSupply(t *testing.T) {
	s := botPosition(
		Node{Side: 0, X: 220, Y: 470, Attack: ShooterCost},
		Node{Side: 0, X: 670, Y: 360},
	)
	s.Nodes[0].Invest = 4200
	s.Lines[1].Off = true
	c, ok := s.Bot(0, 7)
	if !ok || c.Action != "build" || c.From != 2 || c.To != 3 {
		t.Fatalf("expected a supply line through the idle guard, got %+v", c)
	}
	apply(t, &s, 0, c)
}

func TestBotExtendsDefenseWhenBehind(t *testing.T) {
	s := botPosition(
		Node{Side: 0, X: 220, Y: 420, Attack: ShooterCost},
		Node{Side: 1, X: 215, Y: 195, Attack: ShooterCost},
	)
	s.Nodes[0].Damage = 8
	c, ok := s.Bot(0, 7)
	if !ok || c.Action != Shooter || c.From != 2 {
		t.Fatalf("expected to extend the idle gun, got %+v", c)
	}
	apply(t, &s, 0, c)
}
