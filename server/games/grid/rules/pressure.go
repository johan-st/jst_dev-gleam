package rules

// Push is a separate calculation from dispatch. Give equal branches equal
// shares, retaining extra precision through successive splits. Keep every
// fractional payment across ticks, including across a save and reload.
const (
	pushScale  = 100
	growthCost = 10 * Cycle * pushScale // ten units of overflow buy one unit of work
)

// A wave starts at each online core. A node pools simultaneous arrivals
// and divides them between all open lines except those it received from.
// Resolve each line once so pressure cannot circulate around a loop.
func (s *State) growConduits() {
	var incoming [MaxNodes]int
	for side := range 2 {
		if core := s.node(side); !core.Mode {
			incoming[side] = core.output() * pushScale
		}
	}
	var open [MaxLines]bool
	var exits [MaxNodes]int
	for i := range s.Lines {
		l := &s.Lines[i]
		l.Push, l.Overflow = 0, 0
		if l.Rating > 0 && !l.Off && l.Cost == 0 {
			open[i] = true
			exits[l.A]++
			exits[l.B]++
		}
	}
	for {
		var share, next [MaxNodes]int
		for id, amount := range incoming {
			if exits[id] > 0 {
				share[id] = amount / exits[id]
			}
		}
		advanced := false
		for i := range s.Lines {
			l := &s.Lines[i]
			a, b := l.A, l.B
			if !open[i] || share[a] == 0 && share[b] == 0 {
				continue
			}
			open[i] = false
			exits[a]--
			exits[b]--
			// Opposed pushes on the same hop cancel before testing capacity.
			if share[a] < share[b] {
				a, b = b, a
			}
			push := share[a] - share[b]
			// One slot sends one dot per trip. Growth uses the physical
			// rating, independent of consumers, occupancy or interception.
			limit := s.lineWidth(l) * pushScale * Cycle / (10 * s.travel(a, b))
			sent := min(push, limit)
			next[b] += sent
			advanced = true
			l.Push = (push + pushScale/2) / pushScale
			l.Overflow = (push - sent + pushScale/2) / pushScale
			l.GrowthCarry += push - sent
			if l.GrowthCarry >= growthCost {
				s.investLine(l, l.GrowthCarry/growthCost)
				l.GrowthCarry %= growthCost
			}
		}
		if !advanced {
			return
		}
		incoming = next
	}
}
