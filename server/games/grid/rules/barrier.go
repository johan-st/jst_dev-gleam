package rules

import "slices"

// A segment touching the wall at a junction crosses on its front half
// only. Splitting a conduit at the exact wall position cannot bypass it.
func crossesWall(g, a, b *Node) bool {
	front := func(n *Node) bool {
		if g.Side == 0 {
			return n.X > g.X
		}
		return n.X < g.X
	}
	if front(a) == front(b) {
		return false
	}
	// Test the intersection height without rounding it to a map pixel.
	dx := b.X - a.X
	height := (a.Y-g.Y)*dx + (g.X-a.X)*(b.Y-a.Y)
	span := ShieldRange * max(dx, -dx)
	return -span <= height && height <= span
}

type barrier struct {
	node   *Node
	budget int
}

// A construction payment made on this tick. Power lost upstream must
// never undo earlier work or empty a capacitor beyond the wall.
type payment struct {
	at     int
	left   *int
	amount int
}

func (l *Line) direction() (int, int, int) {
	if l.Flow < 0 {
		return l.B, l.A, -Cycle
	}
	return l.A, l.B, Cycle
}

// Peel one hundredth off an actual delivery. Follow the signed final flows
// so parallel routes, rerouting and reverse feeds all pay at the right end.
func (s *State) withhold(id int, paid []payment, seen *[MaxNodes]bool) bool {
	if seen[id] {
		return false
	}
	seen[id] = true
	for i := range paid {
		p := &paid[(i+s.Tick)%len(paid)]
		if p.at == id && p.amount > 0 {
			p.amount--
			*p.left++
			return true
		}
	}
	n := s.node(id)
	slot := s.Tick % len(n.Intake)
	if n.Intake[slot] > 0 {
		n.Intake[slot]--
		n.Charge--
		return true
	}
	for i := range s.Lines {
		l := &s.Lines[(i+s.Tick)%len(s.Lines)]
		from, to, unit := l.direction()
		if l.Flow != 0 && from == id && s.withhold(to, paid, seen) {
			l.Flow -= unit
			return true
		}
	}
	return false
}

func (s *State) interdict(side int, shields []barrier, paid []payment) {
	if len(shields) == 0 {
		return
	}
	// Meet walls in the attacking side's direction. Each later wall can
	// only see deliveries that made it through the previous one.
	slices.SortStableFunc(shields, func(a, b barrier) int {
		return (a.node.X - b.node.X) * (1 - 2*side)
	})
	for _, wall := range shields {
		g := wall.node
		if g.Side == side {
			continue
		}
		var lines []*Line
		for i := range s.Lines {
			l := &s.Lines[i]
			if l.Flow == 0 {
				continue
			}
			a, b := s.node(l.A), s.node(l.B)
			if a.Side == side && crossesWall(g, a, b) {
				lines = append(lines, l)
			}
		}
		// Split one shared budget evenly. Reassign unused shares as a
		// line empties, rotating indivisible ties between ticks.
		left := wall.budget
		for left > 0 {
			before := left
			for i := range lines {
				l := lines[(i+s.Tick)%len(lines)]
				from, to, unit := l.direction()
				seen := [MaxNodes]bool{}
				seen[from] = true
				if l.Flow == 0 || !s.withhold(to, paid, &seen) {
					continue
				}
				l.Flow -= unit
				if l.Stopped == 0 {
					l.StopX = g.X
				}
				l.Stopped += unit
				left--
				if left == 0 {
					break
				}
			}
			if left == before {
				break
			}
		}
		// One hundredth buys three hundredths of interception. Carry any
		// unused fraction so thin lines cost exactly the same per unit.
		g.Absorbed = (wall.budget - left) * Cycle
		g.Charge -= wall.budget/Interception - left/Interception
		g.ZapCredit = left % Interception
	}
}
