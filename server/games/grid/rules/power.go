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

// Build the same topology for a 100 ms slice or a full power cycle.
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

// Plain junctions can feed reachable loads, including during a blackout.
// Installed devices keep a private capacitor, never a source for another job.
func (n *network) addCharge(s *State, side int) {
	for _, v := range s.Nodes {
		if v.Side == side && v.ID >= 2 && (v.Device == "" || v.Build > 0) {
			n.charge[v.ID] = v.Charge
			n.source[v.ID] = v.Charge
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

func (v *Node) receive(tick, amount int) {
	v.Intake[tick%len(v.Intake)] += amount
	v.Charge += amount
}

func (s *State) work(side int, n *network) []payment {
	online := s.Offline[side] <= s.Tick
	var jobs []load
	var paid []payment
	add := func(id int, balance *int) {
		jobs = append(jobs, load{id, *balance})
		paid = append(paid, payment{id, balance, 0})
	}
	if online {
		for i := range s.Lines {
			l := &s.Lines[i]
			if l.Left > 0 && s.node(l.From).Side == side {
				add(l.From, &l.Left)
			}
		}
	}
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if v.Side != side {
			continue
		}
		v.Intake[s.Tick%len(v.Intake)] = 0
		if online && v.Build > 0 {
			add(v.ID, &v.Build)
		}
	}
	// Construction and devices draw from one fair queue. Idle shooters
	// precharge only with surplus, leaving active sites their full share.
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if v.Side != side || v.Build > 0 || v.Charge == Storage {
			continue
		}
		if v.Device == Shield || v.Device == Shooter && s.target(v) != nil {
			jobs = append(jobs, load{v.ID, Storage - v.Charge})
		}
	}
	if len(jobs) > 0 {
		n.addCharge(s, side)
		n.share(jobs, s.Tick)
		n.saveCharge(s, side)
		for i, bill := range paid {
			paid[i].amount = *bill.left - jobs[i].left
			*bill.left = jobs[i].left
		}
		for _, job := range jobs[len(paid):] {
			v := s.node(job.id)
			v.receive(s.Tick, Storage-job.left-v.Charge)
		}
	}
	s.recordFlow(n)
	if n.source[side] == 0 {
		return paid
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
		return paid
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
		v := s.node(job.id)
		v.receive(s.Tick, Storage-job.left-v.Charge)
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
	nets := s.networks(100)
	for side := range 2 {
		out.Connected[side] = nets[side].connected(s, side)
	}
	for side := range 2 {
		nets[side].addCharge(s, side)
	}
	for _, v := range s.Nodes {
		own := nets[v.Side]
		out.Available = append(out.Available, own.draw(v.ID, 10000))
	}
	return out
}
