package rules

import (
	"errors"
	"math"
	"slices"
)

const (
	Accumulator     = "accumulator"
	AccumulatorCost = 200
	// Upgrades and operating weapons always compete for their fair share.
	// Even the largest possible order is bounded by the current supply.
	unlimited  = int(^uint(0) >> 1)
	investment = -2
	service    = -3
)

// Investment is work already performed, never spendable energy.
// Diminishing returns keep self-funded generation from growing exponentially.
func (v *Node) output() int { return int(math.Sqrt(float64(160000 + 800*v.Invest))) }
func (v *Node) reach() int  { return ShooterRange + v.Invest/DotEnergy }
func (v *Node) span() int   { return ShieldRange + v.Invest/DotEnergy }
func (v *Node) capacity() int {
	if v.Device == Accumulator && v.Build == 0 {
		return Storage + v.Invest
	}
	return 0
}
func (v *Node) active() bool { return !v.Mode && v.Build == 0 }

func (s *State) setMode(n *Node, enabled bool) error {
	if n.Build > 0 || n.Mode == enabled {
		return errors.New("Choose a completed node and a new mode.")
	}
	n.Mode = enabled
	n.Goal = 0
	if enabled {
		n.Work = 0
		for i := range s.Dots {
			d := &s.Dots[i]
			if d.Path[len(d.Path)-1] == n.ID && d.Job < 0 {
				d.Job = investment
			}
		}
	}
	return nil
}

func (s *State) setLineMode(l *Line, from int, on, boost bool) error {
	if l == nil || l.Rating == 0 || l.Mode == on {
		return errors.New("Choose a completed conduit and a new mode.")
	}
	l.Mode = on
	l.Boost = 0
	if on {
		if boost {
			// Double the actual capacity, including any fractional gain.
			l.Boost = l.Rating*price(*s.node(l.A), *s.node(l.B), 1) + l.Invest
		}
		l.From = from
		s.closeLine(l)
	}
	return nil
}

// Fractional width speeds up each trip. The integral part controls
// simultaneous occupancy, so even a short upgrade improves throughput.
func (s *State) investLine(l *Line, amount int) {
	cost := price(*s.node(l.A), *s.node(l.B), 1)
	l.Invest += amount
	l.Rating += l.Invest / cost
	l.Invest %= cost
	if l.Boost > 0 {
		l.Boost = max(0, l.Boost-amount)
		l.Mode = l.Boost > 0
	}
}

// lineWidth returns effective capacity in hundredths of a slot.
func (s *State) lineWidth(l *Line) int {
	if l.Invest == 0 {
		return 100 * l.Rating
	}
	cost := price(*s.node(l.A), *s.node(l.B), 1)
	return 100*l.Rating + min(99, (100*l.Invest+cost/2)/cost)
}

func (s *State) install(n *Node, kind string) error {
	if n.ID < 2 || !n.active() || n.Device == kind {
		return errors.New("Choose a different type on a working node.")
	}
	cost := ShooterCost
	if kind == Shield {
		cost = ShieldCost
	}
	if kind == Accumulator {
		cost = AccumulatorCost
	}
	// Stored power pays for replacing the accumulator. Other work is
	// specific to the old device and cannot be turned back into charge.
	n.Build = max(0, cost-n.Charge)
	n.Device = kind
	n.Charge, n.Work, n.Priority, n.Heading, n.Aim, n.Debt = 0, 0, 0, 0, 0, 0
	n.Intake, n.Blocked, n.Absorbed = [10]int{}, [10]int{}, 0
	for i := range s.Dots {
		d := &s.Dots[i]
		if d.Path[len(d.Path)-1] == n.ID && d.Job < 0 {
			d.Job = n.ID
		}
	}
	return nil
}

// Remove every reference to an old site, including remote payments for
// lost projects. An unbuilt junction has no independent way to survive.
func (s *State) remove(id int) {
	var gone [MaxNodes]bool
	gone[id] = true
	s.Lines = slices.DeleteFunc(s.Lines, func(l Line) bool {
		if l.A != id && l.B != id {
			return false
		}
		if l.Junction && l.From == id {
			gone[l.B] = true
		}
		return true
	})
	s.Nodes = slices.DeleteFunc(s.Nodes, func(n Node) bool { return gone[n.ID] })
	s.Dots = slices.DeleteFunc(s.Dots, func(d Dot) bool {
		if d.Job >= 0 && gone[d.Job] || d.Job < service && gone[service-d.Job-1] {
			return true
		}
		return slices.ContainsFunc(d.Path, func(at int) bool { return gone[at] })
	})
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Priority > 0 && gone[n.Priority-1] {
			n.Priority = 0
		}
		if n.Aim > 0 && gone[n.Aim-1] {
			n.Aim, n.Work = 0, 0
		}
	}
}

// Reuse a demolished site ID only once the monotonic ID pool is exhausted.
func (s *State) freeID() int {
	if s.NextID < MaxNodes {
		return s.NextID
	}
	for id := 2; id < MaxNodes; id++ {
		if s.node(id) == nil {
			return id
		}
	}
	return -1
}
