package rules

// A segment touching the wall at a junction crosses on its front half
// only. Splitting a conduit at the exact wall position cannot bypass it.
func crossesWall(g, a, b *Node) bool {
	if g.span() == 0 {
		return false
	}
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
	span := g.span() * max(dx, -dx)
	return -span <= height && height <= span
}

// A dot intersects a wall once, in the tick when its leading edge reaches
// the wall. A wall on the starting node catches it on the first step.
func (s *State) touches(g *Node, d *Dot) bool {
	if d.End < s.Tick || d.Amount == 0 {
		return false
	}
	a, b := s.node(d.Path[0]), s.node(d.Path[1])
	if a.Side == g.Side || !crossesWall(g, a, b) {
		return false
	}
	dx := max(b.X-a.X, a.X-b.X)
	toWall := max(a.X-g.X, g.X-a.X) * (d.End - d.Start)
	return s.Tick-d.Start == max(1, (toWall+dx-1)/dx)
}

// One shield dot stops up to three hostile dots. Each interception
// spends charge, shrinking the wall until the player feeds it again.
// A wider line gets a single share, regardless of how many dots arrive.
func (s *State) interdict(bin int) {
	type crossing struct {
		line *Line
		dots []*Dot
	}
	for i := range s.Nodes {
		g := &s.Nodes[i]
		budget := g.Barrier
		if budget <= 0 || !g.active() {
			continue
		}
		var lines []crossing
		for j := range s.Dots {
			d := &s.Dots[j]
			if !s.touches(g, d) {
				continue
			}
			l := s.line(d.Path[0], d.Path[1])
			k := 0
			for k < len(lines) && lines[k].line != l {
				k++
			}
			if k == len(lines) {
				lines = append(lines, crossing{line: l})
			}
			lines[k].dots = append(lines[k].dots, d)
		}
		left := budget
		for left > 0 {
			before := left
			for j := range lines {
				c := &lines[(j+s.Tick)%len(lines)]
				if len(c.dots) == 0 {
					continue
				}
				d, l := c.dots[0], c.line
				sign := 1
				if d.Path[0] != l.A {
					sign = -1
				}
				l.Stopped += sign
				l.Lost[bin] += sign
				l.StopX = g.X
				d.Amount--
				if d.Amount == 0 {
					c.dots = c.dots[1:]
				}
				left--
				if left == 0 {
					break
				}
			}
			if left == before {
				break
			}
		}
		g.Absorbed += budget - left
		g.Blocked[bin] += budget - left
		g.Barrier = left
	}
}
