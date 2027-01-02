package rules

import "math"

// RestoreCapabilities converts single-device checkpoints before catch-up.
// Current holds always have a lease. An old open-ended site upgrade has
// no chosen capability and must not keep drawing power after a restart.
func (s *State) RestoreCapabilities() {
	// Resume old manual upgrades as open lines. Keep their paid Invest
	// and honor any upgrade dots already travelling to an endpoint.
	for i := range s.Lines {
		s.Lines[i].LegacyMode, s.Lines[i].LegacyBoost = false, 0
	}
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.ID < 2 {
			continue
		}
		if n.Mode && n.HoldUntil == 0 {
			n.Mode = false
		}
		kind := n.LegacyDevice
		if kind == "" {
			continue
		}
		// Invert the new price curve at the old reach or capacity. The
		// previous curve added log2(1 + Invest/600) increments to the base.
		paid := func(base int, scale float64) int {
			extra := float64(base) * scale / (scale - 1) * float64(n.Invest) / 600
			return max(0, base-n.Build+int(math.Round(extra)))
		}
		switch kind {
		case Shooter:
			n.Attack = paid(ShooterCost, 32)
		case Shield:
			n.Barrier = max(0, paid(ShieldCost, math.Exp2(2.5))*Interception-n.LegacyDebt)
		case Accumulator:
			n.Bank = paid(AccumulatorCost, math.Sqrt2)
		}
		if n.Build > 0 {
			n.Funding = kind
		}
		for j := range s.Dots {
			d := &s.Dots[j]
			if len(d.Path) == 0 || d.Path[len(d.Path)-1] != n.ID {
				continue
			}
			const oldInvestment = -2
			if d.Job == n.ID || d.Job == oldInvestment || (kind == Shield && d.Job == service) {
				d.Job = fundingJob(kind)
			}
		}
		n.LegacyDevice, n.LegacyDebt = "", 0
	}
}
