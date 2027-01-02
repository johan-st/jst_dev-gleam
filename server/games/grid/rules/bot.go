package rules

// Bot chooses at most one ordinary order per decision. The room seed
// varies the opening, approach and reaction time (about 4 to 6 seconds).
func (s *State) Bot(side, seed int) (Command, bool) {
	const firstDecision = 15
	if side < 0 || side > 1 || s.Winner != Playing || s.Tick < firstDecision || (s.Tick-firstDecision)%(26+seed%12) != 0 {
		return Command{}, false
	}
	home, enemy := s.node(side), s.node(1-side)
	if home.Mode {
		return Command{}, false
	}
	net := s.networks(100)[side]
	net.addCharge(s, side)
	supplied := net.reachable()
	boost := Command{Action: "boost", From: side, To: side}
	if !supplied[side] {
		return boost, true
	}

	threat := s.botThreat(home)
	var guard, fund, starved *Node
	attackers := 0
	building := false
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Side != side || n.ID < 2 {
			continue
		}
		pending := s.pending(n.ID)
		building = building || pending
		goal := enemy
		if dist2(*n, *home) < dist2(*n, *enemy) {
			guard = n
			goal = threat
		} else {
			attackers++
			if !pending && !supplied[n.ID] {
				starved = n
			}
		}

		// Stop keeps paid range and brings the gun online immediately.
		if goal == enemy && n.Funding == Shooter && n.Build > 0 && inReach(n, goal, n.reach()) {
			return Command{Action: "stop", From: n.ID}, true
		}
		if !n.active() {
			continue
		}
		if goal != nil && n.Attack > 0 && s.eligible(n, goal) && s.target(n) != goal {
			return Command{Action: "target", From: n.ID, To: goal.ID}, true
		}
		// A pending junction accepts queued work. After construction
		// the same order needs a live supply route.
		if (pending || supplied[n.ID]) && (n.Attack == 0 || goal == enemy && !botCovers(n, enemy)) {
			fund = n
		}
	}
	if fund != nil {
		return Command{Action: Shooter, From: fund.ID}, true
	}

	// Boosts cut power. Keep shooting when either core is near defeat.
	canBoost := home.Damage < CoreHP-10 && enemy.Damage < CoreHP-5 && attackers > 0
	if canBoost && home.output() < 800 {
		return boost, true
	}
	if building || len(s.Lines) >= MaxLines {
		return Command{}, false
	}
	if guard == nil && (threat != nil || attackers == 0 && seed%5 == 0) {
		if c, ok := s.botSite(home, home, threat, seed); ok {
			return c, true
		}
	}
	if canBoost && home.output() < 1600 {
		return boost, true
	}
	if guard != nil && supplied[guard.ID] && guard.active() && guard.Aim == 0 {
		// If we are falling behind, extend an idle gun to respond to a flank.
		if threat != nil && home.Damage-enemy.Damage >= 5 && !botCovers(guard, threat) && inReach(guard, threat, botRange(2)) {
			return Command{Action: Shooter, From: guard.ID}, true
		}
		if starved != nil && s.line(guard.ID, starved.ID) == nil && !s.botCrossing(guard, starved) {
			return Command{Action: "build", From: guard.ID, To: starved.ID}, true
		}
	}
	if attackers < 3 {
		if c, ok := s.botSite(home, enemy, nil, seed); ok {
			return c, true
		}
	}

	return Command{}, false
}

// Ignore nearby junctions that cannot fire on the core, including after
// any queued attack investment has been paid.
func (s *State) botThreat(home *Node) *Node {
	var threat *Node
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Side != home.Side && botCovers(n, home) && (threat == nil || n.Attack > threat.Attack) {
			threat = n
		}
	}
	return threat
}

func inReach(from, to *Node, reach int) bool {
	return dist2(*from, *to) <= reach*reach
}

func botRange(orders int) int {
	gun := Node{Attack: orders * ShooterCost}
	return gun.reach()
}

func botCovers(gun, target *Node) bool {
	future := Node{Attack: gun.Attack}
	if gun.Funding == Shooter {
		future.Attack += gun.Build
	}
	return future.Attack > 0 && inReach(gun, target, future.reach())
}

func (s *State) botCrossing(from, to *Node) bool {
	for _, l := range s.Lines {
		a, b := s.node(l.A), s.node(l.B)
		if a.Side != from.Side && !l.Off && intersects(from, to, a, b) {
			return true
		}
	}
	return false
}

// Sample both flanks, allowing up to four paid orders to outrange a
// defender. Rotate the search with the seat so neither side gets priority.
func (s *State) botSite(home, center, threat *Node, seed int) (Command, bool) {
	if s.freeID() < 0 {
		return Command{}, false
	}
	reach, second := botRange(4), botRange(2)
	dir := 1 - 2*home.Side
	best := unlimited
	var choice Command
	const stride = 32
	for dx := -8*stride + seed%20; dx <= reach; dx += stride {
		for dy := -8*stride + seed/20%20; dy <= reach; dy += stride {
			site := Node{X: center.X + dir*dx, Y: center.Y + dir*dy}
			if site.X < fieldInset || site.X > Width-fieldInset || site.Y < fieldInset || site.Y > Height-fieldInset {
				continue
			}
			if !inReach(&site, center, reach) || threat != nil && !inReach(&site, threat, ShooterRange) {
				continue
			}
			score := dist2(*home, site) / 1000
			if center != home {
				// Favor short shots over short supply lines. The cost of
				// extra range rises sharply after the second order.
				slant := dy - (75 + seed%160)
				score += (12*dist2(site, *center) + 3*slant*slant) / 1000
				if !inReach(&site, center, ShooterRange) {
					score += 200
				}
				if !inReach(&site, center, second) {
					score += 1000
				}
			}
			if score >= best {
				continue
			}
			penalty, safe := s.botExposure(home, &site, threat)
			if !safe || score+penalty >= best {
				continue
			}
			best = score + penalty
			choice = Command{Action: "build", From: home.ID, To: -1, X: site.X, Y: site.Y}
		}
	}
	return choice, best != unlimited
}

// A counter-shot can risk the gun it is meant to remove. Avoid every
// other gun and prefer a clear supply line over one that loses a slot.
func (s *State) botExposure(home, site, threat *Node) (int, bool) {
	penalty := 0
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if dist2(*site, *n) < nodeSpacing*nodeSpacing {
			return 0, false
		}
		if n.Side == home.Side {
			continue
		}
		if n != threat && botCovers(n, site) {
			return 0, false
		}
		if n.Barrier > 0 && crossesWall(n, home, site) {
			penalty += ShieldCost
		}
	}
	if s.botCrossing(home, site) {
		penalty += 1200
	}
	return penalty, true
}
