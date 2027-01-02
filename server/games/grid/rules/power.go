package rules

// network holds signed flows. Reverse residual capacity can reroute a load
// through another branch without spending the same lane twice.
type network struct {
	core      int
	source    [MaxNodes]int
	busy      [MaxNodes][MaxNodes]int
	edges     [MaxNodes][]int
	cap, flow [MaxNodes][MaxNodes]int
}

func (n *network) link(a, b, amount int, both bool) {
	n.edges[a] = append(n.edges[a], b)
	n.edges[b] = append(n.edges[b], a)
	n.cap[a][b] = amount
	if both {
		n.cap[b][a] = amount
	}
}

func orient(a, b, c *Node) int {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}
func intersects(a, b, c, d *Node) bool {
	return orient(a, b, c)*orient(a, b, d) < 0 && orient(c, d, a)*orient(c, d, b) < 0
}

// Build the same topology for one tick or a full power cycle.
// Crossings are paid by both cores before stored power becomes available.
func (s *State) networks(unit int) [2]network {
	var nets [2]network
	var own [2][]Line
	for side := range 2 {
		nets[side].core = side
		core := s.node(side)
		if !core.Mode {
			nets[side].source[side] = core.output()
			if unit == energyPerTick {
				nets[side].source[side] = (core.output() + s.Fraction[side]) / Cycle
			}
		}
	}
	for _, l := range s.Lines {
		if l.Rating == 0 || l.Mode || l.Off || l.Cost > 0 {
			continue
		}
		a, b := s.node(l.A), s.node(l.B)
		if a.Side == b.Side {
			net := &nets[a.Side]
			net.link(l.A, l.B, l.Rating*unit, true)
			// A site being fitted can take delivery, but cannot relay it.
			if !a.active() {
				net.cap[l.A][l.B] = 0
			}
			if !b.active() {
				net.cap[l.B][l.A] = 0
			}
			own[a.Side] = append(own[a.Side], l)
		}
	}
	for _, a := range own[0] {
		for _, b := range own[1] {
			if !intersects(s.node(a.A), s.node(a.B), s.node(b.A), s.node(b.B)) {
				continue
			}
			t, p := nets[0], nets[1]
			if t.intercept(a, unit) && p.intercept(b, unit) {
				nets[0], nets[1] = t, p
			}
		}
	}
	return nets
}

func (n *network) intercept(l Line, unit int) bool {
	a, b := l.A, l.B
	if n.cap[a][b]-n.flow[a][b] < unit || n.cap[b][a]-n.flow[b][a] < unit {
		return false
	}
	n.cap[a][b] -= unit
	n.cap[b][a] -= unit
	return n.send(a, b, unit) == unit
}

// Only accumulators contribute stored power.
func (n *network) addCharge(s *State, side int) {
	for _, v := range s.Nodes {
		if v.Side == side && v.active() && v.Device == Accumulator {
			n.source[v.ID] = v.Charge
		}
	}
}

func (n *network) reachable() [MaxNodes]bool {
	var seen [MaxNodes]bool
	var queue [MaxNodes]int
	size := 0
	for id, v := range n.source {
		if v > 0 {
			seen[id] = true
			queue[size] = id
			size++
		}
	}
	for i := 0; i < size; i++ {
		a := queue[i]
		for _, b := range n.edges[a] {
			if !seen[b] && n.flow[a][b] < n.cap[a][b] {
				seen[b] = true
				queue[size] = b
				size++
			}
		}
	}
	return seen
}

func (n *network) connected(s *State, side int) int {
	seen := n.reachable()
	count := 0
	for _, v := range s.Nodes {
		if v.ID >= 2 && v.Side == side && seen[v.ID] {
			count++
		}
	}
	return count
}

// Search from a load, preferring fresh power over any stored charge.
func (n *network) send(target, other, limit int) int {
	var seen [MaxNodes]bool
	var path, queue [MaxNodes]int
	queue[0] = target
	seen[target] = true
	size := 1
	if other >= 0 {
		queue[1] = other
		seen[other] = true
		size++
	}
	best := -1
	for i := 0; i < size; i++ {
		b := queue[i]
		if n.source[b] > 0 {
			if b == n.core {
				best = b
				break
			}
			if best < 0 {
				best = b
			}
		}
		for _, a := range n.edges[b] {
			if !seen[a] && n.flow[a][b] < n.cap[a][b] {
				seen[a] = true
				path[a] = b
				queue[size] = a
				size++
			}
		}
	}
	if best < 0 {
		return 0
	}
	amount := min(limit, n.source[best])
	for a := best; a != target && a != other; a = path[a] {
		amount = min(amount, n.cap[a][path[a]]-n.flow[a][path[a]])
	}
	n.source[best] -= amount
	for a := best; a != target && a != other; a = path[a] {
		n.flow[a][path[a]] += amount
		n.flow[path[a]][a] -= amount
	}
	return amount
}

func (n *network) draw(id, limit int) int {
	paid := 0
	for paid < limit {
		v := n.send(id, -1, limit-paid)
		if v == 0 {
			break
		}
		paid += v
	}
	return paid
}

// Snapshot includes power deliverable at each node in one cycle.
type Snapshot struct {
	State
	Available []int
	Connected [2]int
}

// Snapshot returns the board and the amounts visible to both players.
func (s *State) Snapshot() Snapshot {
	out := Snapshot{State: s.Clone()}
	for i := range out.Lines {
		l := &out.Lines[i]
		if l.Rating > 0 && !l.Mode {
			l.BoostCost = s.boostCost(l)
		}
	}
	for _, d := range out.Dots {
		out.line(d.Path[0], d.Path[1]).Used++
	}
	nets := s.networks(100)
	for _, l := range s.Lines {
		n := &nets[s.node(l.A).Side]
		travel := s.travel(l.A, l.B)
		for _, p := range [][2]int{{l.A, l.B}, {l.B, l.A}} {
			a, b := p[0], p[1]
			if l.Rating > 0 {
				n.cap[a][b] = n.cap[a][b] * s.lineWidth(&l) * Cycle / (l.Rating * 100 * 10 * travel)
			}
		}
	}
	for side := range 2 {
		out.Connected[side] = nets[side].connected(s, side)
	}
	for side := range 2 {
		nets[side].addCharge(s, side)
	}
	for _, v := range s.Nodes {
		own := nets[v.Side]
		out.Available = append(out.Available, own.draw(v.ID, unlimited))
	}
	return out
}
