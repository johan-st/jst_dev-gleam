package rules

import "slices"

// Dot is one paid tenth of energy. A wall may consume part of it in flight.
// Path starts at the current hop. A positive job names an installation
// or opposite endpoint. Negative jobs identify charging, upgrades, shield
// resets or the particular target of a shooter.
type Dot struct {
	Path                    []int
	Start, End, Amount, Job int
}

const capacitor = -1
const energyPerTick = 100 / Cycle

// Normal links deliver one unit per slot per cycle. Long spans hold a
// slot for longer, so an intermediate junction can improve throughput.
func (s *State) travel(a, b int) int {
	return max(Cycle/10, ceilLength(dist2(*s.node(a), *s.node(b)), 60))
}

func (s *State) launch(d *Dot) {
	d.Start = s.Tick
	a, b := d.Path[0], d.Path[1]
	ticks := s.travel(a, b)
	l := s.line(a, b)
	if l.Invest != 0 {
		cost := price(*s.node(l.A), *s.node(l.B), 1)
		width := l.Rating*cost + l.Invest
		// Carry sub-tick time between departures to avoid a speed threshold.
		total := ticks*cost*l.Rating + l.Phase
		ticks, l.Phase = total/width, total%width
	}
	d.End = s.Tick + ticks
}

// Widening closes both directions immediately. Dots already inside help
// fund the new capacity. A switch can return a dot only to an accumulator.
func (s *State) closeLine(l *Line) {
	l.Flow, l.Stopped, l.StopX = 0, 0, 0
	l.Lost, l.Delivered = [10]int{}, [10]int{}
	s.Dots = slices.DeleteFunc(s.Dots, func(d Dot) bool {
		a, b := d.Path[0], d.Path[1]
		if !(l.A == a && l.B == b || l.B == a && l.A == b) {
			return false
		}
		if l.Mode {
			s.investLine(l, d.Amount)
		} else if a >= 2 {
			n := s.node(a)
			n.Charge = min(n.capacity(), n.Charge+d.Amount)
		}
		return true
	})
}

func (s *State) receive(id, job, amount int) {
	n := s.node(id)
	switch {
	case job >= 0 && job != id:
		if l := s.line(id, job); l != nil {
			if l.Rating > 0 {
				s.investLine(l, amount)
			} else {
				l.Left = max(0, l.Left-amount)
			}
		}
		return
	case job == investment:
		n.Invest += amount
	case job == id && n.Build > 0:
		n.Build = max(0, n.Build-amount)
		return
	case !n.active():
		return
	case n.Device == Accumulator && job == capacitor:
		n.Charge = min(n.capacity(), n.Charge+amount)
	case n.Device == Shooter && n.Aim > 0 && job == service-n.Aim:
		n.Work += amount
	case n.Device == Shield && job == service:
		n.Debt = max(0, n.Debt-amount*Interception)
	default:
		return
	}
	n.Intake[s.Tick%len(n.Intake)] += amount
}

func (s *State) transport(nets *[2]network) {
	bin := s.Tick / 5 % 10
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Device != Accumulator {
			n.Charge = 0
		}
		n.Intake[s.Tick%len(n.Intake)] = 0
		if s.Tick%5 == 0 {
			n.Absorbed -= n.Blocked[bin]
			n.Blocked[bin] = 0
		}
	}
	if s.Tick%5 == 0 {
		for i := range s.Lines {
			l := &s.Lines[i]
			l.Flow -= l.Delivered[bin]
			l.Stopped -= l.Lost[bin]
			l.Delivered[bin], l.Lost[bin] = 0, 0
		}
	}
	// An unpowered shield cannot block. A successful interception
	// creates a reset cost which is paid by subsequent real deliveries.
	for side := range 2 {
		net := &nets[side]
		net.addCharge(s, side)
		path := net.reachable()
		for i := range s.Nodes {
			n := &s.Nodes[i]
			if n.Side == side {
				n.Powered = path[n.ID] && n.active()
			}
		}
	}
	s.interdict(bin)
	s.move(nets, bin)
	for side := range 2 {
		n := &nets[side]
		core := s.node(side)
		generation := core.output() + s.Fraction[side]
		s.Fraction[side] = generation % Cycle
		if core.Mode {
			power := s.Carry[side] + generation/Cycle
			s.Carry[side] = power % DotEnergy
			core.Invest += power - s.Carry[side]
			if core.Goal > 0 && core.output() >= core.Goal {
				core.Mode, core.Goal = false, 0
			}
		}
		power := s.Carry[side] + n.source[side]
		s.Carry[side] = power % DotEnergy
		n.source[side] = power - s.Carry[side]
		s.dispatch(side, n)
	}
}

func (n *network) free(a, b int) bool {
	return n.busy[a][b]*energyPerTick < n.cap[a][b]-max(0, n.flow[a][b])
}

func (n *network) occupy(a, b int) {
	n.busy[a][b]++
	n.busy[b][a]++
}

// A dot awaiting another hop owns its slot until it successfully moves.
// Terminal deliveries release theirs at the start of this tick.
func (s *State) move(nets *[2]network, bin int) {
	for _, d := range s.Dots {
		if d.Amount > 0 && (d.End > s.Tick || len(d.Path) > 2) {
			a, b := d.Path[0], d.Path[1]
			nets[s.node(a).Side].occupy(a, b)
		}
	}
	moving := s.Dots[:0]
	for _, d := range s.Dots {
		if d.Amount == 0 {
			continue
		}
		if d.End > s.Tick {
			moving = append(moving, d)
			continue
		}
		a, b := d.Path[0], d.Path[1]
		l := s.line(a, b)
		net := &nets[s.node(a).Side]
		if len(d.Path) > 2 && net.cap[b][d.Path[2]] != 0 && !net.free(b, d.Path[2]) {
			moving = append(moving, d)
			continue
		}
		if len(d.Path) > 2 {
			net.busy[a][b]--
			net.busy[b][a]--
		}
		amount := d.Amount
		if a != l.A {
			amount = -amount
		}
		l.Flow += amount
		l.Delivered[bin] += amount
		switch {
		case len(d.Path) == 2:
			s.receive(b, d.Job, d.Amount)
		case net.cap[b][d.Path[2]] == 0:
			// A later segment closed while the dot was travelling.
			s.receive(b, capacitor, d.Amount)
		default:
			d.Path = d.Path[1:]
			s.launch(&d)
			net.occupy(b, d.Path[1])
			moving = append(moving, d)
		}
	}
	s.Dots = moving
}

// Reservations prevent a long route from spending the same construction
// bill or filling the same capacitor several times before the first arrival.
type demand struct{ at, job, need int }

func (s *State) dispatch(side int, n *network) {
	var active, idle []demand
	for _, l := range s.Lines {
		if (l.Mode || l.Left > 0) && s.node(l.From).Side == side {
			need := l.Left
			if l.Mode {
				need = unlimited
				if l.Boost > 0 {
					need = l.Boost
				}
			}
			active = append(active, demand{l.From, l.A + l.B - l.From, need})
		}
	}
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if v.Side != side || v.ID < 2 || s.pending(v.ID) {
			continue
		}
		switch {
		case v.Mode:
			active = append(active, demand{v.ID, investment, unlimited})
		case v.Build > 0:
			active = append(active, demand{v.ID, v.ID, v.Build})
		case v.Device == Shield && v.Debt >= DotEnergy*Interception:
			active = append(active, demand{v.ID, service, v.Debt / Interception / DotEnergy * DotEnergy})
		case v.Device == Shooter && v.Aim > 0:
			active = append(active, demand{v.ID, service - v.Aim, unlimited})
		case v.Device == Accumulator && v.Charge < v.capacity():
			idle = append(idle, demand{v.ID, capacitor, v.capacity() - v.Charge})
		}
	}
	for group, jobs := range [][]demand{active, idle} {
		if len(jobs) == 0 {
			continue
		}
		for _, d := range s.Dots {
			at := d.Path[len(d.Path)-1]
			for i, j := range jobs {
				if j.at == at && j.job == d.Job || j.at == d.Job && j.job == at {
					jobs[i].need -= d.Amount
					break
				}
			}
		}
		s.share(n, jobs, &s.Cursor[side][group], group == 0)
	}
}

// A persistent cursor matters when just one slot opens every few ticks.
// Always give each reachable load one dot before attempting a second.
func (s *State) share(n *network, jobs []demand, cursor *int, stored bool) {
	for {
		start := *cursor
		progress := false
		for i := range jobs {
			index := (start + i) % len(jobs)
			j := &jobs[index]
			if j.need <= 0 {
				continue
			}
			at, job := j.at, j.job
			path := s.route(n, at, stored)
			if len(path) == 0 && job >= 0 && job != at && s.line(at, job).Rating > 0 {
				// Widening can be funded from either bank of the cut.
				at, job = job, at
				path = s.route(n, at, stored)
			}
			if len(path) == 0 {
				continue
			}
			if path[0] == n.core {
				n.source[n.core] -= DotEnergy
			} else {
				s.node(path[0]).Charge -= DotEnergy
			}
			if len(path) == 1 {
				s.receive(at, job, DotEnergy)
			} else {
				d := Dot{Path: path, Job: job, Amount: DotEnergy}
				s.launch(&d)
				n.occupy(path[0], path[1])
				s.Dots = append(s.Dots, d)
			}
			j.need -= DotEnergy
			progress = true
			*cursor = index + 1
		}
		if !progress {
			return
		}
	}
}

// Search back from the consumer. Only the first hop needs a free slot
// now. Further hops are checked as the dot reaches each junction.
func (s *State) route(n *network, at int, stored bool) []int {
	var seen [MaxNodes]bool
	var next, q [MaxNodes]int
	q[0], seen[at] = at, true
	size, best := 1, -1
	for i := 0; i < size; i++ {
		b := q[i]
		if b == n.core {
			if n.source[b] >= DotEnergy {
				best = b
				break
			}
		} else if stored && best < 0 {
			v := s.node(b)
			if v.Device == Accumulator && v.active() && v.Charge >= DotEnergy && (at == b || n.free(b, next[b])) {
				best = b
			}
		}
		for _, a := range n.edges[b] {
			if seen[a] || n.cap[a][b] == 0 || (a == n.core && !n.free(a, b)) {
				continue
			}
			seen[a], next[a], q[size] = true, b, a
			size++
		}
	}
	if best < 0 {
		return nil
	}
	path := []int{best}
	for best != at {
		best = next[best]
		path = append(path, best)
	}
	return path
}
