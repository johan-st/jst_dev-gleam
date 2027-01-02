package rules

import "errors"

// A tap queues a bounded payment. Holding requests a continuous stream.
// Dots carry their original purpose through a change of direction or release.
func (s *State) fund(n *Node, kind string) error {
	if n.ID < 2 || !n.active() {
		return errors.New("Choose an idle junction.")
	}
	n.Funding = kind
	switch kind {
	case Shooter:
		n.Build = ShooterCost
	case Shield:
		n.Build = ShieldCost
	case Accumulator:
		n.Build = AccumulatorCost
	}
	return nil
}

func fundingJob(kind string) int {
	switch kind {
	case Shooter:
		return fundAttack
	case Shield:
		return fundShield
	case Accumulator:
		return fundStorage
	}
	return 0
}

func (n *Node) collect(job, amount int) {
	switch job {
	case fundAttack:
		n.Attack += amount
	case fundShield:
		n.Barrier += amount * Interception
	case fundStorage:
		n.Bank += amount
	}
	if n.Build > 0 && job == fundingJob(n.Funding) {
		n.Build = max(0, n.Build-amount)
		if n.Build == 0 {
			n.Funding = ""
		}
	}
}

// A lost release (e.g. backgrounding a phone) must not leave a sink
// running. Renewal uses simulation ticks so replays expire identically.
const holdTicks = 9

func (s *State) hold(n *Node, c Command) error {
	until := s.Tick + holdTicks
	if c.From != c.To {
		l := s.line(c.From, c.To)
		if l == nil || l.Rating == 0 {
			return errors.New("Choose a completed conduit.")
		}
		if c.Action == "release" {
			if l.HoldUntil > 0 {
				l.HoldUntil, l.Mode = 0, false
			}
			return nil
		}
		if c.Action != "hold_line" {
			return errors.New("Choose a conduit.")
		}
		if l.HoldUntil == 0 {
			if err := s.setLineMode(l, n.ID, true, false); err != nil {
				return err
			}
		}
		l.HoldUntil = until
		return nil
	}
	if c.Action == "release" {
		if n.HoldUntil > 0 {
			n.Mode, n.Funding, n.HoldUntil = false, "", 0
		}
		return nil
	}
	if s.pending(n.ID) || n.Build > 0 || n.Mode && n.HoldUntil == 0 {
		return errors.New("Finish the current work first.")
	}
	kind := ""
	switch c.Action {
	case "hold_attack":
		kind = Shooter
	case "hold_shield":
		kind = Shield
	case "hold_storage":
		kind = Accumulator
	case "hold_core":
	default:
		return errors.New("Choose a site.")
	}
	if (kind == "") != (n.ID < 2) {
		return errors.New("Choose the matching upgrade.")
	}
	n.Mode, n.Funding, n.HoldUntil = true, kind, until
	return nil
}

func (s *State) expireHolds() {
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.HoldUntil > 0 && n.HoldUntil < s.Tick {
			n.Mode, n.Funding, n.HoldUntil = false, "", 0
		}
	}
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.HoldUntil > 0 && l.HoldUntil < s.Tick {
			l.HoldUntil, l.Mode = 0, false
		}
	}
}
