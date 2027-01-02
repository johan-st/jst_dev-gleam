package rules

import (
	"reflect"
	"testing"
)

func TestPriorityAndPaidTurnBehindCore(t *testing.T) {
	// Pink has built toward the Teal core. Teal's weapon must be able to
	// shoot backwards as well as override the nearer Pink junction.
	s := feeder(360, 2)
	s.Nodes = append(s.Nodes, Node{ID: 3, X: 230, Y: 360, Side: 1}, Node{ID: 4, X: 480, Y: 360, Side: 1})
	gun := &s.Nodes[2]
	gun.Device = Shooter
	s.aim(gun)
	if gun.Aim != 5 {
		t.Fatal("nearest target", gun)
	}
	gun.Work = 90
	for _, c := range []Command{{Action: "target", From: 2, To: 0}, {Action: "target", From: 2, To: 1}, {Action: "target", From: 2, To: 42}} {
		if s.Apply(0, c) == nil {
			t.Fatal("invalid mark", c)
		}
	}
	apply(t, &s, 0, Command{Action: "target", From: 2, To: 3})
	if gun.Aim != 4 || gun.Work != 0 {
		t.Fatal("old shot must not transfer", gun)
	}
	s.combat()
	if gun.Heading != 0 {
		t.Fatal("unpaid turn")
	}
	for i := 1; i <= 4; i++ {
		s.receive(2, service-gun.Aim, DotEnergy)
		s.combat()
		if gun.Heading != 360-45*i || gun.Work != 0 || len(s.Shots) != 0 {
			t.Fatal("one paid arc", gun)
		}
	}
	s.receive(2, service-gun.Aim, ShotCost)
	s.combat()
	if s.Nodes[3].Damage != 1 || gun.Work != 0 || gun.Charge != 0 {
		t.Fatal("paid rear shot", s)
	}
	apply(t, &s, 0, Command{Action: "target", From: 2, To: -1})
	if gun.Aim != 5 || gun.Priority != 0 {
		t.Fatal("restore auto", gun)
	}
}

func TestExponentialSitePrices(t *testing.T) {
	for i, paid := range []int{0, 600, 1800, 4200, 9000} {
		n := Node{Invest: paid, Device: Accumulator}
		if n.output() != (i+1)*400 || n.capacity() != Storage+i*400 ||
			n.reach() != ShooterRange+i*40 || n.span() != ShieldRange+i*40 {
			t.Fatalf("cost must double with equal gains at %d: %+v", paid, n)
		}
	}
	// The same payment still makes progress, but less on a larger site.
	if (&Node{Invest: 200}).gain() != 166 || (&Node{Invest: 800}).gain()-400 >= 166 {
		t.Fatal("expected a continuous curve between boosts")
	}
}

func TestSequentialCoreBoostsStopAtExactPrice(t *testing.T) {
	s := New()
	n := &s.Nodes[0]
	for step, cost := range []int{600, 1200, 2400, 4800} {
		start := n.Invest
		apply(t, &s, 0, Command{Action: "boost"})
		if n.Boost != cost {
			t.Fatal("incorrect quote", n)
		}
		advance(&s, 4*Cycle)
		if n.Mode || n.Boost != 0 || n.Invest-start != cost || n.output() != (step+2)*400 {
			t.Fatal("automatic core upgrade did not match its quote", step, n)
		}
	}
	apply(t, &s, 0, Command{Action: "boost"})
	advance(&s, 5)
	apply(t, &s, 0, Command{Action: "resume"})
	if n.Boost != 0 || n.Goal != 0 || n.Invest <= 9000 {
		t.Fatal("canceled boost", n)
	}
}

func TestLegacyWideLineCannotOverflow(t *testing.T) {
	s := feeder(314, 150)
	l := &s.Lines[0]
	if s.boostCost(l) <= 0 {
		t.Fatal("overflow in legacy boost quote")
	}
	s.investLine(l, 10)
	if l.Rating != 150 || l.Invest != 10 {
		t.Fatal("legacy upgrade overflow", l)
	}
}

func TestExponentialConduitPrices(t *testing.T) {
	s := feeder(314, 1)
	l := &s.Lines[0]
	for _, cost := range []int{200, 283, 400, 566, 800} {
		from := l.Rating
		s.investLine(l, cost-1)
		if l.Rating != from || s.lineWidth(l) <= from*100 {
			t.Fatal("partial payment should improve speed only", l)
		}
		s.investLine(l, 1)
		if l.Rating != from+1 || l.Invest != 0 {
			t.Fatal("wrong incremental slot price", l)
		}
	}
	s = feeder(314, 2)
	quote := s.Snapshot().Lines[0].BoostCost
	if quote != 690 {
		t.Fatal("incorrect price for two more slots", quote)
	}
	apply(t, &s, 0, Command{Action: "boost", From: 0, To: 2})
	advance(&s, Cycle)
	if !s.Lines[0].Mode || s.Lines[0].Boost != quote-400 {
		t.Fatal("second boost undercharged", s.Lines)
	}
	advance(&s, Cycle)
	if s.Lines[0].Mode || s.Lines[0].Rating != 4 || s.Lines[0].Invest != 7 {
		t.Fatal("lost partial slot", s.Lines)
	}
}

func TestBoostUsesPaidWorkAndReopensWithoutAnOrder(t *testing.T) {
	s := feeder(314, 1)
	n := &s.Nodes[0]
	apply(t, &s, 0, Command{Action: "boost", From: 0, To: 0})
	advance(&s, 2)
	if n.output() <= 400 || !n.Mode || n.Goal != 800 || s.Snapshot().Available[0] > 0 {
		t.Fatal("boost must grow continuously while offline", n)
	}
	advance(&s, 2*Cycle)
	if n.Mode || n.Goal != 0 || n.output() < 800 || s.Snapshot().Available[2] != 100 {
		t.Fatal("boost failed to restore supply", n)
	}
	saved := n.Invest
	advance(&s, Cycle)
	if n.Invest != saved {
		t.Fatal("core boost ran past its goal")
	}
	l := &s.Lines[0]
	l.Invest = 50
	apply(t, &s, 0, Command{Action: "boost", From: 2, To: 0})
	if !l.Mode || l.Boost != 300 || s.Snapshot().Available[2] != 0 {
		t.Fatal("unfunded double", l)
	}
	advance(&s, Cycle)
	if l.Mode || l.Boost != 0 || s.lineWidth(l) != 257 || s.Snapshot().Available[2] != 257 {
		t.Fatal("fractional width was lost or exceeded", l)
	}
	apply(t, &s, 0, Command{Action: "boost", From: 0, To: 2})
	advance(&s, 3)
	apply(t, &s, 0, Command{Action: "reopen", From: 0, To: 2})
	if l.Mode || l.Boost != 0 || s.lineWidth(l) <= 257 {
		t.Fatal("stopping must keep work", l)
	}
}

func TestEarlyDeviceWaitsForJunctionAndFullPayment(t *testing.T) {
	for _, kind := range []string{Shooter, Shield, Accumulator} {
		s := New()
		apply(t, &s, 0, Command{Action: "build", From: 0, To: -1, X: 314, Y: 360})
		apply(t, &s, 0, Command{Action: kind, From: 2})
		pending := s.Clone()
		for _, cmd := range []Command{{Action: "boost", From: 0, To: 2}, {Action: "boost", From: 2, To: 2}, {Action: "upgrade", From: 2}, {Action: Shooter, From: 2}, {Action: "build", From: 2, To: -1, X: 500, Y: 360}} {
			if s.Apply(0, cmd) == nil {
				t.Fatal("pending site accepted command", cmd)
			}
		}
		if s.Apply(1, Command{Action: kind, From: 2}) == nil || !reflect.DeepEqual(s, pending) {
			t.Fatal("invalid orders changed construction")
		}
		cost := s.Nodes[2].Build
		if cost != 200 && kind != Shooter || kind == Shooter && cost != 300 {
			t.Fatal("missing install cost", kind, cost)
		}
		advance(&s, 38)
		if s.pending(2) || s.Nodes[2].Build != cost || s.Nodes[2].active() || len(s.Dots) > 0 {
			t.Fatal("device received power before junction was built", s)
		}
		advance(&s, Cycle)
		// Nine arrivals. The tenth dot still occupies the single slot.
		if s.Nodes[2].Build != cost-90 || len(s.Dots) != 1 || s.Dots[0].Amount != DotEnergy {
			t.Fatal("installation bypassed the feeder", s.Nodes[2])
		}
		advance(&s, 2)
		if s.Nodes[2].Build != cost-100 {
			t.Fatal("tenth dot missing")
		}
		advance(&s, 2*Cycle)
		if !s.Nodes[2].active() || s.Nodes[2].Device != kind {
			t.Fatal("queued installation did not complete", s.Nodes[2])
		}
		apply(t, &pending, 0, Command{Action: "destroy", From: 2})
		advance(&pending, Cycle)
		if len(pending.Nodes) != 2 || len(pending.Lines) > 0 || len(pending.Dots) > 0 {
			t.Fatal("orphaned construction")
		}
	}
}

func TestEachDeliveryMakesPermanentImprovements(t *testing.T) {
	for _, kind := range []string{"", Shooter, Shield, Accumulator} {
		s := feeder(645, 1)
		n := &s.Nodes[2]
		n.Device = kind
		if s.eligible(n, &s.Nodes[1]) {
			t.Fatal("outside radius")
		}
		apply(t, &s, 0, Command{Action: "upgrade", From: 2})
		s.receive(2, investment, DotEnergy)
		if !s.eligible(n, &s.Nodes[1]) || n.reach() != 201 || n.span() != 101 || n.active() || n.Invest != 10 {
			t.Fatal("first dot", n)
		}
		if kind == Accumulator && n.capacity() != 210 || kind != Accumulator && n.capacity() != 0 {
			t.Fatal("only accumulators have storage", n)
		}
		apply(t, &s, 0, Command{Action: "resume", From: 2})
		if !n.active() || n.Invest != 10 {
			t.Fatal("stopped before a whole energy", n)
		}
		apply(t, &s, 0, Command{Action: "upgrade", From: 2})
		advance(&s, 40*Cycle)
		if n.active() || n.Invest < 1900 || n.Charge != 0 || s.Nodes[1].Damage != 0 {
			t.Fatal("uncapped work must continue with device offline", n)
		}
	}
}

func TestUpgradeAndConstructionShareEveryDot(t *testing.T) {
	s := feeder(314, 5)
	apply(t, &s, 0, Command{Action: "upgrade", From: 2})
	apply(t, &s, 0, Command{Action: "build", From: 0, To: -1, X: 114, Y: 620})
	advance(&s, 25)
	construction := s.Lines[1].Cost - s.Lines[1].Left
	paid := s.Nodes[2].Invest
	for _, d := range s.Dots {
		if d.Job == investment {
			paid += d.Amount
		}
	}
	if construction != 100 || paid != 100 {
		t.Fatal("unlimited work cannot starve construction", s)
	}
}

func TestConversionAndDemolition(t *testing.T) {
	s := feeder(314, 4)
	n := &s.Nodes[2]
	n.Device = Shooter
	n.Invest = 70
	n.Heading, n.Work = 270, 80
	apply(t, &s, 0, Command{Action: Shield, From: 2})
	if n.active() || n.Build != ShieldCost || n.Work != 0 || n.Heading != 0 || n.Invest != 70 {
		t.Fatal("conversion", n)
	}
	if s.Apply(0, Command{Action: "upgrade", From: 2}) == nil {
		t.Fatal("upgraded mid-installation")
	}
	advance(&s, Cycle)
	apply(t, &s, 0, Command{Action: Shooter, From: 2})
	if n.Build != ShooterCost {
		t.Fatal("destination price")
	}
	advance(&s, 2*Cycle)
	if n.Charge != 0 || n.Work != 0 || len(s.Dots) > 0 {
		t.Fatal("an idle weapon hoarded power")
	}
	apply(t, &s, 0, Command{Action: Accumulator, From: 2})
	advance(&s, 2*Cycle)
	if n.Charge != 264 {
		t.Fatal("storage must include prior investment", n)
	}
	apply(t, &s, 0, Command{Action: "build", From: 2, To: -1, X: 608, Y: 360})
	advance(&s, 2)
	s.Nodes[1].Priority = 3
	if s.Apply(1, Command{Action: "destroy", From: 2}) == nil {
		t.Fatal("demolished enemy")
	}
	apply(t, &s, 0, Command{Action: "destroy", From: 2})
	if len(s.Nodes) != 2 || len(s.Lines) != 0 || len(s.Dots) != 0 || s.Nodes[1].Priority != 0 {
		t.Fatal("dangling attachments", s)
	}
	s.NextID = MaxNodes
	apply(t, &s, 0, Command{Action: "build", From: 0, To: -1, X: 314, Y: 360})
	if s.Nodes[2].ID != 2 {
		t.Fatal("demolished ID not reusable")
	}
}

func TestEvenTheLongestConduitBenefitsFromOneDot(t *testing.T) {
	s := feeder(908, 1)
	s.Nodes[0].X, s.Nodes[0].Y = 52, 52
	s.Nodes[2].Y = 668
	l := &s.Lines[0]
	s.investLine(l, DotEnergy)
	if s.lineWidth(l) <= 100 || l.Rating != 1 {
		t.Fatal("first fractional gain missing", l)
	}
	d := Dot{Path: []int{0, 2}}
	s.launch(&d)
	if d.End >= s.travel(0, 2) {
		t.Fatal("first dot must improve travel")
	}
}

func TestFractionalCapacityImprovesTravel(t *testing.T) {
	s := feeder(314, 1)
	l := &s.Lines[0]
	apply(t, &s, 0, Command{Action: "widen", From: 0, To: 2})
	advance(&s, 2)
	apply(t, &s, 0, Command{Action: "reopen", From: 2, To: 0})
	if l.Rating != 1 || s.Snapshot().Available[2] != 106 {
		t.Fatal("first dot", s)
	}
	d := Dot{Path: []int{0, 2}}
	total := 0
	for range 53 {
		s.launch(&d)
		total += d.End - d.Start
	}
	if total != 250 {
		t.Fatal("53 trips at 1.06 slots should take 250 ticks", total)
	}
	apply(t, &s, 0, Command{Action: "widen", From: 0, To: 2})
	advance(&s, 17*Cycle)
	if l.Rating != 8 || !l.Mode || s.Snapshot().Available[2] != 0 {
		t.Fatal("exponential price or flow during upgrade", l)
	}
}
