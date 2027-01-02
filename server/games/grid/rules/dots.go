package rules

import "slices"

// Dot is one paid tenth of energy. A wall may consume part of it in flight.
// Path starts at the current hop. Job identifies a capacitor (-1), a device
// (the destination itself) or the opposite endpoint of a construction site.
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
	d.End = s.Tick + s.travel(d.Path[0], d.Path[1])
}

// Widening closes both directions immediately. Dots already inside help
// fund the new lanes. Flipping a switch sends them back to the source end.
func (s *State) closeLine(l *Line) {
	l.Flow, l.Stopped, l.StopX = 0, 0, 0
	l.Lost, l.Delivered = [10]int{}, [10]int{}
	s.Dots = slices.DeleteFunc(s.Dots, func(d Dot) bool {
		a, b := d.Path[0], d.Path[1]
		if !(l.A == a && l.B == b || l.B == a && l.A == b) {
			return false
		}
		if l.Left > 0 {
			l.Left = max(0, l.Left-d.Amount)
		} else if a >= 2 {
			n := s.node(a)
			n.Charge = min(Storage, n.Charge+d.Amount)
		}
		return true
	})
}

func (s *State) receive(id, job, amount int) {
	n := s.node(id)
	if job != capacitor && job != id {
		if l := s.line(id, job); l != nil && l.Left > 0 {
			paid := min(l.Left, amount)
			l.Left -= paid
			amount -= paid
		}
	} else if n.Build > 0 {
		paid := min(n.Build, amount)
		n.Build -= paid
		amount -= paid
	}
	if amount > 0 && id >= 2 {
		amount = min(amount, Storage-n.Charge)
		n.Charge += amount
		n.Intake[s.Tick%len(n.Intake)] += amount
	}
}

func (s *State) transport(nets *[2]network) {
	bin := s.Tick / 5 % 10
	for i := range s.Nodes {
		n := &s.Nodes[i]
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
	// Only the opening balance can intercept current this tick.
	s.interdict(bin)
	s.move(nets, bin)
	for side := range 2 {
		n := &nets[side]
		if s.Upgrade[side] > 0 {
			// The core spends each newly generated dot locally. Nothing
			// leaves the core until the whole upgrade has been paid.
			core := s.node(side)
			power := s.Carry[side] + 4*core.Level*energyPerTick
			s.Carry[side] = power % DotEnergy
			s.Upgrade[side] = max(0, s.Upgrade[side]-power/DotEnergy*DotEnergy)
			s.dispatch(side, n, false)
			if s.Upgrade[side] == 0 {
				core.Level++
			}
			continue
		}
		power := s.Carry[side] + n.source[side]
		s.Carry[side] = power % DotEnergy
		n.source[side] = power - s.Carry[side]
		s.dispatch(side, n, true)
	}
}

func (n *network) free(a, b int) bool {
	return int(n.busy[a][b])*energyPerTick < n.cap[a][b]-max(0, n.flow[a][b])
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

func (s *State) dispatch(side int, n *network, online bool) {
	var active, idle []demand
	if online {
		for _, l := range s.Lines {
			if l.Left > 0 && s.node(l.From).Side == side {
				other := l.A + l.B - l.From
				active = append(active, demand{l.From, other, l.Left})
			}
		}
	}
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if v.Side != side || v.ID < 2 || s.pending(v.ID) {
			continue
		}
		if v.Build > 0 {
			if online {
				active = append(active, demand{v.ID, v.ID, v.Build})
			}
		} else if v.Charge < Storage {
			j := demand{v.ID, capacitor, Storage - v.Charge}
			if v.Device == Shield || v.Device == Shooter && s.target(v) != nil {
				active = append(active, j)
			} else if online {
				idle = append(idle, j)
			}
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
			if (v.Device == "" || v.Build > 0) && v.Charge >= DotEnergy && (at == b || n.free(b, next[b])) {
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
