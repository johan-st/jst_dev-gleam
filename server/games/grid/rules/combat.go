package rules

import "math"

// Device prices and operating costs use hundredths, like capacitor balances.
const (
	Shooter      = "shooter"
	Shield       = "shield"
	ShooterCost  = 300
	ShieldCost   = 200
	ShotCost     = 100
	BlockCost    = 125
	ShooterRange = 200
	Interception = 3
	ShieldRange  = 100
	CoreHP       = 60
	JunctionHP   = 5
)

func (s *State) eligible(gun, v *Node) bool {
	return v != nil && v.Side != gun.Side && !s.pending(v.ID) && dist2(*v, *gun) <= gun.reach()*gun.reach()
}

// Prefer the player's mark until it is lost. Ties use stable node IDs.
func (s *State) target(gun *Node) *Node {
	var best *Node
	for i := range s.Nodes {
		v := &s.Nodes[i]
		if !s.eligible(gun, v) {
			continue
		}
		if gun.Priority == v.ID+1 {
			return v
		}
		if best == nil || dist2(*v, *gun) < dist2(*best, *gun) || dist2(*v, *gun) == dist2(*best, *gun) && v.ID < best.ID {
			best = v
		}
	}
	return best
}

// Bearings are relative to the opposing edge. Each paid dot turns
// through at most 45 degrees, along the shorter arc.
func bearing(gun, v *Node) int {
	dir := 1 - 2*gun.Side
	return (360 + int(math.Round(math.Atan2(float64((v.Y-gun.Y)*dir), float64((v.X-gun.X)*dir))*180/math.Pi))) % 360
}
func turnDelta(from, to int) int { return (to-from+540)%360 - 180 }

func (s *State) aim(gun *Node) {
	next := 0
	if gun.active() {
		if v := s.target(gun); v != nil {
			next = v.ID + 1
		}
	}
	if next != gun.Aim {
		gun.Aim = next
		gun.Work = 0
	}
}

func (s *State) turn(gun *Node, v *Node) {
	delta := turnDelta(gun.Heading, bearing(gun, v))
	for delta != 0 && gun.Work >= DotEnergy {
		step := max(-45, min(45, delta))
		gun.Work -= DotEnergy
		gun.Heading = (gun.Heading + step + 360) % 360
		delta -= step
	}
}

// The first powered wall along the shot intercepts it. A direct hit on
// the generator itself can only be stopped by another wall in front.
func (s *State) guard(gun, target *Node) *Node {
	var first *Node
	for i := range s.Nodes {
		g := &s.Nodes[i]
		if g.Side != target.Side || g.ID == target.ID || g.Barrier <= 0 || !g.active() || !crossesWall(g, gun, target) {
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
		if n.Attack <= 0 || !n.active() || n.Aim == 0 {
			continue
		}
		target := s.node(n.Aim - 1)
		if !s.eligible(n, target) {
			continue
		}
		s.turn(n, target)
		for n.Work >= ShotCost {
			count := min(n.Work/ShotCost, 2)
			n.Work -= count * ShotCost
			volley := Shot{Side: n.Side, From: n.ID, To: target.ID, Tick: s.Tick, Count: count}
			for j := range count {
				guard := s.guard(n, target)
				if guard == nil {
					damage[target.ID]++
				} else {
					guard.Barrier = max(0, guard.Barrier-BlockCost*Interception)
					guard.BlockAt = s.Tick
					volley.Stops[j] = guard.X
				}
			}
			s.Shots = append(s.Shots, volley)
		}
	}
	// Both sides fire from the same board, including shooters lost this tick.
	for id, hits := range damage {
		if hits == 0 {
			continue
		}
		target := s.node(id)
		target.Damage += hits
		target.Barrier = max(0, target.Barrier-hits*BlockCost*Interception)
		target.HitAt = s.Tick
		if id >= 2 && target.Damage*100 >= JunctionHP*100+target.gain()/2 {
			s.remove(id)
		}
	}
}
