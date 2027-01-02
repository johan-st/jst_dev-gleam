package rules

// Device prices and operating costs use hundredths, like capacitor balances.
const (
	Shooter      = "shooter"
	Shield       = "shield"
	ShooterCost  = 300
	ShieldCost   = 200
	ShotCost     = 100
	BlockCost    = 125
	ShooterRange = 400
	HalfLane     = 96
	Interception = 3
	ShieldRange  = 200
	CoreHP       = 60
	JunctionHP   = 5
)

// The forward axis is fixed in world coordinates, independent of the screen.
func inLane(gun, target *Node) bool {
	dx, dy := target.X-gun.X, target.Y-gun.Y
	if gun.Side == 1 {
		dx = -dx
	}
	return dx > 0 && dx <= ShooterRange && dy >= -HalfLane && dy <= HalfLane
}

// Ties use the oldest node.
func (s *State) target(gun *Node) *Node {
	var result *Node
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Side == gun.Side || !inLane(gun, n) || s.pending(n.ID) {
			continue
		}
		if result == nil || dist2(*n, *gun) < dist2(*result, *gun) {
			result = n
		}
	}
	return result
}

// The first powered wall along the shot intercepts it. A direct hit on
// the generator itself can only be stopped by another wall in front.
func (s *State) guard(gun, target *Node) *Node {
	var first *Node
	for i := range s.Nodes {
		g := &s.Nodes[i]
		if g.Side != target.Side || g.ID == target.ID || g.Device != Shield || g.Build != 0 || g.Charge < BlockCost || !crossesWall(g, gun, target) {
			continue
		}
		if first == nil || (g.X-first.X)*(target.X-gun.X) < 0 {
			first = g
		}
	}
	return first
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
		volley := Shot{Side: n.Side, From: n.ID, To: target.ID, Tick: s.Tick, Count: count}
		for j := range count {
			guard := s.guard(n, target)
			if guard == nil {
				damage[target.ID]++
			} else {
				guard.Charge -= BlockCost
				guard.BlockAt = s.Tick
				volley.Stops[j] = guard.X
			}
		}
		s.Shots = append(s.Shots, volley)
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
