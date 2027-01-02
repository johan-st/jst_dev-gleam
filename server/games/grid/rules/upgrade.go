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
	unlimited = int(^uint(0) >> 1)
	// Keep capability jobs distinct from the negative shooter target IDs.
	fundAttack  = -MaxNodes - 10
	fundShield  = fundAttack - 1
	fundStorage = fundAttack - 2
	service     = -3
)

// The first +4 output costs
// 6 energy. Each equal gain doubles that bill. Inverting the price curve
// lets us apply every payment without accumulating rounding errors.
func (v *Node) gain() int {
	return int(math.Round(400 * math.Log2(1+float64(v.Invest)/600)))
}

func (v *Node) output() int { return 400 + v.gain() }

// The original sizes cost 3 attack / 2 shield / 2 storage. Each
// additional 40 reach or 4 storage doubles the next equal bill.
func (v *Node) reach() int {
	return int(math.Round(40 * math.Log2(1+31*float64(v.Attack)/ShooterCost)))
}
func (v *Node) span() int {
	return int(math.Round(40 * math.Log2(1+(math.Exp2(2.5)-1)*float64(v.Barrier)/(ShieldCost*Interception))))
}
func (v *Node) capacity() int {
	return int(math.Round(400 * math.Log2(1+(math.Sqrt2-1)*float64(v.Bank)/AccumulatorCost)))
}

func (v *Node) active() bool { return !v.Mode && v.Build == 0 }

func (s *State) setMode(n *Node, enabled bool) error {
	if n.Build > 0 || n.Mode == enabled {
		return errors.New("Choose a completed node and a new mode.")
	}
	n.Mode = enabled
	n.HoldUntil, n.Goal, n.Boost = 0, 0, 0
	return nil
}

func (s *State) setLineMode(l *Line, from int, on, boost bool) error {
	if l == nil || l.Rating == 0 || l.Mode == on {
		return errors.New("Choose a completed conduit and a new mode.")
	}
	l.Mode = on
	l.Boost, l.HoldUntil = 0, 0
	if on {
		if boost {
			// Double the actual capacity, including any fractional gain.
			l.Boost = s.boostCost(l)
		}
		l.From = from
		s.closeLine(l)
	}
	return nil
}

// Stop on the quoted bill, even if several dots arrive together or the
// rounded output reaches the displayed goal a little early.
func (v *Node) investCore(amount int) {
	if v.Boost > 0 {
		amount = min(v.Boost, amount)
		v.Boost -= amount
	}
	v.Invest += amount
	if v.Goal > 0 && v.Boost == 0 && v.output() >= v.Goal {
		v.Mode, v.Goal = false, 0
	}
}

// Fractional width speeds up each trip. The integral part controls
// simultaneous occupancy, so even a short upgrade improves throughput.
func (s *State) investLine(l *Line, amount int) {
	base := price(*s.node(l.A), *s.node(l.B), 1)
	l.Invest += amount
	for cost := slotPrice(base, l.Rating); l.Invest >= cost; cost = slotPrice(base, l.Rating) {
		l.Invest -= cost
		l.Rating++
	}
	if l.Boost > 0 {
		l.Boost = max(0, l.Boost-amount)
		l.Mode = l.Boost > 0
	}
}

// The first extra slot costs the original length bill. Marginal cost
// doubles every two slots. Only the unfinished slot's payments stay in Invest.
func slotPrice(base, rating int) int {
	// Old linear-price checkpoints can contain far wider lines than a
	// new game can afford. Never wrap a positive price into a credit.
	cost := math.Round(float64(base) * math.Exp2(float64(rating-1)/2))
	if cost >= float64(unlimited) {
		return unlimited
	}
	return int(cost)
}

func slotProgress(paid, cost int) float64 {
	return 2 * math.Log2(1+(math.Sqrt2-1)*float64(paid)/float64(cost))
}

// Quote the remaining work to double the exact width. Round only the
// final partial slot up to a payment the grid can deliver.
func (s *State) boostCost(l *Line) int {
	base := price(*s.node(l.A), *s.node(l.B), 1)
	target := 2 * (float64(l.Rating) + slotProgress(l.Invest, slotPrice(base, l.Rating)))
	whole := int(target)
	bill := -l.Invest
	for r := l.Rating; r < whole; r++ {
		cost := slotPrice(base, r)
		if bill > unlimited-cost {
			return unlimited
		}
		bill += cost
	}
	part := (math.Exp2((target-float64(whole))/2) - 1) / (math.Sqrt2 - 1)
	last := math.Round(part * float64(slotPrice(base, whole)))
	if last >= float64(unlimited-bill-DotEnergy) {
		return unlimited
	}
	return (bill + int(last) + DotEnergy - 1) / DotEnergy * DotEnergy
}

// lineWidth returns effective capacity in hundredths of a slot.
func (s *State) lineWidth(l *Line) int {
	if l.Invest == 0 {
		return 100 * l.Rating
	}
	base := price(*s.node(l.A), *s.node(l.B), 1)
	fraction := slotProgress(l.Invest, slotPrice(base, l.Rating))
	return 100*l.Rating + min(99, int(math.Round(100*fraction)))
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
	s.Shots = slices.DeleteFunc(s.Shots, func(p Shot) bool { return gone[p.From] || gone[p.To] })
	s.Dots = slices.DeleteFunc(s.Dots, func(d Dot) bool {
		if d.Job >= 0 && gone[d.Job] || d.Job < service && d.Job >= service-MaxNodes && gone[service-d.Job-1] {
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
