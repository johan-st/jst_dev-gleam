package rules

// network holds signed flows. Reverse residual capacity can reroute a load
// through another branch without spending the same lane twice.
type network struct {
	core      int
	source    [MaxNodes]int
	charge    [MaxNodes]int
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

// Build the same topology for a 100 ms slice or a full attack cycle.
// Crossings are paid by both cores before stored power becomes available.
func (s *State) networks(unit int) [2]network {
	var nets [2]network
	var own [2][]Line
	for side := range 2 {
		nets[side].core = side
		if s.Tick >= s.Offline[side] {
			nets[side].source[side] = s.node(side).Level * 4 * unit
		}
	}
	for _, l := range s.Lines {
		if l.Rating == 0 || l.Off {
			continue
		}
		a, b := s.node(l.A), s.node(l.B)
		if a.Side == b.Side {
			nets[a.Side].link(l.A, l.B, l.Rating*unit, true)
			own[a.Side] = append(own[a.Side], l)
		} else {
			if l.A >= 2 {
				nets[a.Side].link(l.A, l.B, l.Rating*unit, false)
			}
			if l.B >= 2 {
				nets[b.Side].link(l.B, l.A, l.Rating*unit, false)
			}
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

func (n *network) addCharge(s *State, side, unit int) {
	if s.Offline[side] > s.Tick {
		return
	}
	for _, v := range s.Nodes {
		if v.Side == side && v.ID >= 2 {
			// A capacitor can release two energy per cycle, at most its balance.
			n.charge[v.ID] = min(v.Charge, 2*unit)
			n.source[v.ID] = n.charge[v.ID]
		}
	}
}

func (n *network) saveCharge(s *State, side int) {
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if v.Side == side && v.ID >= 2 {
			v.Charge -= n.charge[v.ID] - n.source[v.ID]
			n.source[v.ID] = 0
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

func defense(s *State, n *network, v *Node) int {
	if v.ID < 2 {
		return 400
	}
	copy := *n
	return copy.draw(v.ID, 2000) + v.Charge
}

type load struct{ id, left int }

// A centi-unit at a time keeps simultaneous sites fair. Rotate who gets
// the last centi-unit so even a crowded bottleneck keeps making progress.
func (n *network) share(loads []load, tick int) {
	if len(loads) == 0 {
		return
	}
	for {
		paid := 0
		for i := range loads {
			job := &loads[(i+tick)%len(loads)]
			if job.left > 0 && n.draw(job.id, 1) == 1 {
				job.left--
				paid++
			}
		}
		if paid == 0 {
			return
		}
	}
}

func (s *State) recordFlow(n *network) {
	for i := range s.Lines {
		l := &s.Lines[i]
		l.Flow += n.flow[l.A][l.B] * Cycle
	}
}

func (s *State) work(side int, n *network) {
	var jobs []load
	var indices []int
	for i, l := range s.Lines {
		if l.Left > 0 && s.node(l.From).Side == side {
			jobs = append(jobs, load{l.From, l.Left})
			indices = append(indices, i)
		}
	}
	if len(jobs) > 0 {
		n.addCharge(s, side, 100/Cycle)
		n.share(jobs, s.Tick)
		n.saveCharge(s, side)
		for i, index := range indices {
			s.Lines[index].Left = jobs[i].left
		}
	}
	s.recordFlow(n)
	if n.source[side] == 0 {
		return
	}
	// Freeze working flows. Only unused friendly capacity and core current
	// can fill capacitors. New junctions are still pending during this step.
	var charges []load
	for _, v := range s.Nodes {
		if v.Side == side && v.ID >= 2 && v.Charge < Storage && !s.pending(v.ID) {
			charges = append(charges, load{v.ID, Storage - v.Charge})
		}
	}
	if len(charges) == 0 {
		return
	}
	for _, l := range s.Lines {
		a, b := l.A, l.B
		spare := max(0, n.cap[a][b]-max(n.flow[a][b], -n.flow[a][b]))
		if s.node(a).Side != side || s.node(b).Side != side {
			spare = 0
		}
		n.cap[a][b], n.cap[b][a] = spare, spare
		n.flow[a][b], n.flow[b][a] = 0, 0
	}
	n.share(charges, s.Tick)
	s.recordFlow(n)
	for _, job := range charges {
		s.node(job.id).Charge = Storage - job.left
	}
}

// Snapshot includes legal attack and defense amounts calculated by the server.
type Snapshot struct {
	State
	Defense, Reach, Available []int
	Connected                 [2]int
}

// Snapshot returns the board and the amounts visible to both players.
func (s *State) Snapshot() Snapshot {
	out := Snapshot{State: s.Clone()}
	nets := s.networks(100)
	for side := range 2 {
		out.Connected[side] = nets[side].connected(s, side)
	}
	for _, v := range s.Nodes {
		out.Defense = append(out.Defense, defense(s, &nets[v.Side], &v))
	}
	for side := range 2 {
		nets[side].addCharge(s, side, 100)
		if s.Pulses[side].Hit > s.Tick {
			// A committed pulse reserves the whole work cycle.
			nets[side].source = [MaxNodes]int{}
		}
	}
	for _, v := range s.Nodes {
		own, other := nets[v.Side], nets[1-v.Side]
		out.Available = append(out.Available, own.draw(v.ID, 10000))
		out.Reach = append(out.Reach, other.draw(v.ID, 10000))
	}
	return out
}
