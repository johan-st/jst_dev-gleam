package rules

import "testing"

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
	if n.Charge != 270 {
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
	if l.Rating != 1 || s.Snapshot().Available[2] != 105 {
		t.Fatal("first dot", s)
	}
	d := Dot{Path: []int{0, 2}}
	total := 0
	for range 21 {
		s.launch(&d)
		total += d.End - d.Start
	}
	if total != 100 {
		t.Fatal("21 trips at 1.05 slots should take 100 ticks", total)
	}
	apply(t, &s, 0, Command{Action: "widen", From: 0, To: 2})
	advance(&s, 17*Cycle)
	if l.Rating <= 32 || !l.Mode || s.Snapshot().Available[2] != 0 {
		t.Fatal("old slot cap or flow during upgrade", l)
	}
}
