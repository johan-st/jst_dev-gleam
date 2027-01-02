package rules

// Bot uses the same orders and visible resources as a human. It protects
// its core, then builds independent firing positions to overpower a shield.
func (s *State) Bot(side, seed int) (Command, bool) {
	if s.Winner != Playing || s.Tick < 15 {
		return Command{}, false
	}
	home, enemy := s.node(side), s.node(1-side)
	// Boost finishes in the simulation. Human and computer players can
	// leave the grid unattended without timing a second order.
	if home.Mode {
		return Command{}, false
	}
	if (s.Tick-15)%(83+seed%35) != 0 {
		return Command{}, false
	}
	dir := 1 - 2*side
	guard := false
	guns := 0
	pending := false
	var base, front *Node
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Side != side || n.ID < 2 {
			continue
		}
		path := s.line(side, n.ID)
		if path == nil {
			continue
		}
		if path.Left > 0 || n.Build > 0 {
			pending = true
			continue
		}
		if n.Barrier > 0 && n.Attack == 0 {
			guard = true
			continue
		}
		if n.Attack > 0 {
			guns++
		} else if dist2(*n, *enemy) > ShooterRange*ShooterRange {
			base = n
		} else {
			front = n
		}
	}
	order := func(op string, from int) (Command, bool) { return Command{Action: op, From: from}, true }
	if base != nil && !guard {
		return order(Shield, base.ID)
	}
	if front != nil {
		return order(Shooter, front.ID)
	}
	if pending {
		return Command{}, false
	}
	if home.output() < 800 && guard {
		return Command{Action: "boost", From: side, To: side}, true
	}
	if home.output() < 1200 && guns >= 2 && s.Snapshot().Connected[side] >= 2 {
		return Command{Action: "boost", From: side, To: side}, true
	}
	// Spread the firing line around the opponent, without merging occupied points.
	offsets := []int{-47, 47, 0, -36, 36, -21, 21}
	for i := 0; i < 21; i++ {
		var x, y int
		// Once a firing line exists, press the attack. Rebuilding the
		// same exposed shield would just feed the opposing shooter.
		if !guard && guns == 0 && i < 6 {
			x = home.X + dir*68
			y = home.Y + []int{-94, 94, 94}[(i+seed)%3]
			if i >= 3 {
				x = home.X - dir*15
				y = home.Y + []int{-130, 130, 122}[(i+seed)%3]
			}
		} else {
			x = enemy.X - dir*[]int{188, 110, 155}[i/7]
			y = enemy.Y + offsets[(i+seed)%len(offsets)]
			if dist2(Node{X: x, Y: y}, *enemy) > ShooterRange*ShooterRange {
				continue
			}
		}
		clear := true
		for _, v := range s.Nodes {
			if dist2(v, Node{X: x, Y: y}) < 108*108 {
				clear = false
				break
			}
		}
		if clear {
			return Command{Action: "build", From: side, To: -1, X: x, Y: y}, true
		}
	}
	return Command{}, false
}
