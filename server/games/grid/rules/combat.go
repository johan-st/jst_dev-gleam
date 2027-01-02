package rules

// Device prices and operating costs use hundredths, like capacitor balances.
const (
	Shooter      = "shooter"
	Shield       = "shield"
	ShooterCost  = 300
	ShieldCost   = 200
	ShotCost     = 100
	BlockCost    = 125
	ShooterRange = 320
	ShieldRange  = 200
	CoreHP       = 60
	JunctionHP   = 5
)

// A completed device keeps its own charge even when its core goes offline.
func (s *State) target(n *Node) *Node {
	return s.nearest(n, ShooterRange, func(other *Node) bool {
		return other.Side != n.Side && !s.pending(other.ID)
	})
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
	// Keep recent volleys visible across snapshots. Damage never depends on
	// this history or the time it takes the client to draw a projectile.
	recent := s.Shots[:0]
	for _, shot := range s.Shots {
		if s.Tick-shot.Tick < 5 {
			recent = append(recent, shot)
		}
	}
	s.Shots = recent
	var damage [MaxNodes]int
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Device != Shooter || n.Build > 0 || n.Charge < ShotCost {
			continue
		}
		target := s.target(n)
		if target == nil {
			continue
		}
		count := n.Charge / ShotCost
		n.Charge -= count * ShotCost
		s.Shots = append(s.Shots, Shot{n.Side, n.ID, target.ID, s.Tick, count})
		for range count {
			guard := s.nearest(target, ShieldRange, func(g *Node) bool {
				return g.Side == target.Side && g.Device == Shield && g.Build == 0 && g.Charge >= BlockCost
			})
			if guard == nil {
				damage[target.ID]++
			} else {
				guard.Charge -= BlockCost
				guard.BlockAt = s.Tick
			}
		}
	}
	// Both sides fire from the same board, including shooters lost this tick.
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
}
