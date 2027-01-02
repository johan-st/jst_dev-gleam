package rules

// Bot orders use the same Apply path as a player's. It can only use the
// visible board. The seed varies the approach lane and reaction interval.
func (s *State) Bot(side, seed int) (Command, bool) {
	if s.Winner != Playing || s.Tick < 15 || (s.Tick-15)%(115+seed%33) != 0 || s.Offline[side] > s.Tick || s.Pulses[side].Hit > s.Tick {
		return Command{}, false
	}
	snap := s.Snapshot()
	target := -1
	for i, v := range s.Nodes {
		if v.Side != side && !s.pending(v.ID) && snap.Reach[i] >= snap.Defense[i]+100 {
			target = v.ID
			break
		}
	}
	if target >= 0 {
		return Command{Action: "overload", From: side, To: target}, true
	}
	home, enemy := s.node(side), s.node(1-side)
	build := func(a, b int) (Command, bool) { return Command{Action: "build", From: a, To: b}, true }
	var front *Node
	busy := false
	for _, l := range s.Lines {
		if l.Left > 0 && s.node(l.From).Side == side {
			busy = true
		}
	}
	for i, v := range s.Nodes {
		if v.Side != side || v.ID < 2 || s.pending(v.ID) || snap.Available[i] == 0 {
			continue
		}
		if s.line(side, v.ID) != nil && (front == nil || dist2(v, *enemy) < dist2(*front, *enemy)) {
			front = &s.Nodes[i]
		}
	}
	if busy {
		return Command{}, false
	}
	if home.Level == 1 && snap.Connected[side] > 0 {
		return Command{Action: "upgrade", From: side}, true
	}
	// Establish a near junction and a forward junction. If the opponent
	// occupies the intended spot, try the next lane instead of stalling.
	if front == nil || dist2(*front, *enemy) > 450*450 {
		for i := range 8 {
			distance := 440
			if front == nil {
				distance = 168
			}
			distance += (i / 4) * 75
			x := home.X + (1-2*side)*distance
			y := []int{210, 510, 342, 625}[(i+seed)%4]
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
	}
	if front == nil {
		return Command{}, false
	}
	trunk := s.line(side, front.ID)
	if trunk.Off {
		return Command{Action: "switch", From: side, To: front.ID}, true
	}
	if trunk.Rating < 4 {
		return build(side, front.ID)
	}
	// Cut an exposed nearby enemy junction before committing to the core.
	for _, n := range s.Nodes {
		if n.Side == side || n.ID < 2 || s.pending(n.ID) || dist2(n, *front) > 220*220 {
			continue
		}
		if l := s.line(front.ID, n.ID); l == nil || l.Rating < 4 {
			return build(front.ID, n.ID)
		}
	}
	if home.Level == 2 && snap.Connected[side] >= 2 {
		return Command{Action: "upgrade", From: side}, true
	}
	if l := s.line(front.ID, enemy.ID); l == nil || l.Rating < 8 {
		return build(front.ID, enemy.ID)
	}
	if trunk.Rating < 8 {
		return build(side, front.ID)
	}
	return Command{}, false
}
