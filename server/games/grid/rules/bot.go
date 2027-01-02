package rules

// Bot uses the same orders and visible resources as a human. It protects
// its core, then builds independent firing positions to overpower a shield.
func (s *State) Bot(side, seed int) (Command, bool) {
	if s.Winner != Playing || s.Tick < 15 || (s.Tick-15)%(83+seed%35) != 0 || s.Offline[side] > s.Tick {
		return Command{}, false
	}
	home, enemy := s.node(side), s.node(1-side)
	dir := 1 - 2*side
	nets := s.networks(100)
	guard := false
	guns := 0
	pending := false
	var defense, base, front, reinforce *Node
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Side != side || n.ID < 2 {
			continue
		}
		path := s.line(side, n.ID)
		if path == nil {
			continue
		}
		if path.Rating > 0 && path.Left == 0 && path.Rating < 8 {
			// Widen a crossed or starved feed before ordering more equipment.
			check := nets[side]
			if path.Stopped != 0 && path.Flow == 0 || check.draw(n.ID, 100) == 0 && nets[side].source[side] > 0 {
				return Command{Action: "build", From: side, To: n.ID}, true
			}
		}
		if path.Left > 0 || n.Build > 0 {
			pending = true
			continue
		}
		if n.Device == Shield {
			guard = true
			if path.Rating < 4 {
				defense = n
			}
			continue
		}
		if n.Device == Shooter {
			guns++
			if path.Rating < 2 {
				reinforce = n
			}
		} else if dist2(*n, *home) <= ShieldRange*ShieldRange {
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
	if home.Level == 1 && guard {
		return order("upgrade", side)
	}
	// Match the first firing line with enough supply for the home shield.
	if guns > 0 && defense != nil {
		return Command{Action: "build", From: side, To: defense.ID}, true
	}
	if reinforce != nil {
		return Command{Action: "build", From: side, To: reinforce.ID}, true
	}
	if home.Level == 2 && guns >= 2 && s.Snapshot().Connected[side] >= 2 {
		return order("upgrade", side)
	}
	// Spread the firing line around the opponent, without merging occupied points.
	offsets := []int{0, -95, 95, -74, 74, -35, 35}
	for i := 0; i < 21; i++ {
		var x, y int
		if !guard && i < 6 {
			x = home.X + dir*125
			y = home.Y + []int{-124, 124, 0}[(i+seed)%3]
			if i >= 3 {
				x = home.X - dir*15
				y = home.Y + []int{-170, 170, 135}[(i+seed)%3]
			}
		} else {
			x = enemy.X - dir*[]int{334, 221, 380}[i/7]
			y = enemy.Y + offsets[(i+seed)%len(offsets)]
			if !inLane(&Node{Side: side, X: x, Y: y}, enemy) {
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
