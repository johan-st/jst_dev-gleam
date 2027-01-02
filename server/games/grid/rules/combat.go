package rules

// Device prices and operating costs use hundredths, like capacitor balances.
const (
	Shooter      = "shooter"
	Shield       = "shield"
	ShooterCost  = 300
	ShieldCost   = 200
	ShotCost     = 200
	BlockCost    = 100
	ShooterRange = 320
	ShieldRange  = 200
	CoreHP       = 100
	JunctionHP   = 5
	Reload       = 80
	flight       = 12
)

func (s *State) ready(n *Node, kind string, cost int) bool {
	return n.Device == kind && n.Build == 0 && n.ReadyAt <= s.Tick && n.Charge >= cost && s.Offline[n.Side] <= s.Tick
}

// Ties use the oldest node. An installation cannot use a remote capacitor
// directly. It must recharge its own over the supply network.
func (s *State) nearest(center *Node, radius int, eligible func(*Node) bool) *Node {
	var result *Node
	best := radius*radius + 1
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if d := dist2(*center, *n); d < best && eligible(n) {
			best, result = d, n
		}
	}
	return result
}

func (s *State) combat() {
	// All impacts at this boundary see the same territory. A shield can
	// intercept only one and must recover for eight seconds before blocking again.
	var damage [MaxNodes]int
	pending := s.Shots[:0]
	for _, shot := range s.Shots {
		if shot.Hit > s.Tick {
			pending = append(pending, shot)
			continue
		}
		target := s.node(shot.To)
		if target == nil || target.Side == shot.Side {
			continue
		}
		guard := s.nearest(target, ShieldRange, func(n *Node) bool {
			return n.Side == target.Side && s.ready(n, Shield, BlockCost)
		})
		if guard != nil {
			guard.Charge -= BlockCost
			guard.ReadyAt = s.Tick + Reload
		} else {
			damage[target.ID]++
		}
	}
	s.Shots = pending
	for id, hits := range damage {
		if hits == 0 {
			continue
		}
		target := s.node(id)
		target.Damage += hits
		target.HitAt = s.Tick
		if id >= 2 && target.Damage >= JunctionHP {
			s.capture(id, 1-target.Side)
		}
	}
	if s.node(0).Damage >= CoreHP || s.node(1).Damage >= CoreHP || s.Tick >= Limit {
		return
	}
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if !s.ready(n, Shooter, ShotCost) {
			continue
		}
		target := s.nearest(n, ShooterRange, func(other *Node) bool {
			return other.Side != n.Side && !s.pending(other.ID)
		})
		if target == nil {
			continue
		}
		n.Charge -= ShotCost
		n.ReadyAt = s.Tick + Reload
		s.Shots = append(s.Shots, Shot{n.Side, n.ID, target.ID, s.Tick, s.Tick + flight})
	}
}
