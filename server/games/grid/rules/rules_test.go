package rules

import (
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
)

func advance(s *State, n int) {
	for range n {
		s.Step()
	}
}
func apply(t *testing.T, s *State, side int, c Command) {
	t.Helper()
	if err := s.Apply(side, c); err != nil {
		t.Fatalf("tick %d, order %+v: %v", s.Tick, c, err)
	}
}

func TestContinuousConstructionAndCharge(t *testing.T) {
	s := New()
	for _, p := range []int{160, 560} {
		apply(t, &s, 0, Command{Action: "build", From: 0, To: -1, X: 114, Y: p})
	}
	advance(&s, 25)
	if s.Lines[0].Left != 200 || s.Lines[1].Left != 200 {
		t.Fatal(s.Lines)
	}
	advance(&s, 50)
	if s.Lines[0].Rating != 1 || s.Nodes[2].Charge != 0 {
		t.Fatal(s)
	}
	advance(&s, Cycle+3)
	if s.Nodes[2].Charge != 0 || s.Nodes[3].Charge != 0 || len(s.Dots) != 0 {
		t.Fatal("junctions cannot bank idle power", s)
	}
}

func TestServerRejectsInvalidOrders(t *testing.T) {
	s := New()
	before := s.Clone()
	for _, c := range []Command{
		{Action: "upgrade", From: 1}, {Action: "destroy"}, {Action: "resume"}, {Action: "build", From: 1, To: -1, X: 450, Y: 300},
		{Action: "build", To: 1}, {Action: "build", To: -1, X: -1, Y: 150},
		{Action: "build", To: -1, X: 106, Y: 365}, {Action: "overload", To: 1},
		{Action: "build", To: 900}, {Action: "win"},
	} {
		if s.Apply(0, c) == nil || !reflect.DeepEqual(s, before) {
			t.Fatalf("accepted %+v", c)
		}
	}
}

func combat() State {
	s := New()
	s.Nodes = append(s.Nodes, Node{ID: 2, Side: 0, X: 310, Y: 300}, Node{ID: 3, Side: 1, X: 610, Y: 440})
	s.NextID = 4
	s.Lines = []Line{{A: 0, B: 2, Rating: 4}, {A: 1, B: 3, Rating: 4}}
	return s
}

func TestDevicesBuildShareAndSpendLocalCharge(t *testing.T) {
	s := combat()
	s.Nodes[2].X, s.Nodes[2].Y = 666, 360
	s.Nodes[2].Charge = 0
	s.Nodes[3].Y = 660
	s.Lines[0].Rating = 1
	for _, c := range []Command{{Action: "build", From: 2, To: 1}, {Action: "overload", From: 2, To: 1}, {Action: Shield, From: 0}, {Action: Shooter, From: 3}} {
		if s.Apply(0, c) == nil {
			t.Fatal("illegal", c)
		}
	}
	apply(t, &s, 0, Command{Action: "build", From: 2, To: -1, X: 440, Y: 250})
	apply(t, &s, 0, Command{Action: Shooter, From: 2})
	if s.Apply(0, Command{Action: Shield, From: 2}) == nil {
		t.Fatal("duplicate device")
	}
	advance(&s, 2*Cycle+2)
	if s.Nodes[2].Build != ShooterCost-50 || s.Lines[2].Cost-s.Lines[2].Left != 50 {
		t.Fatal("unfair sharing", s)
	}
	for s.Nodes[2].Build > 0 && s.Tick < 16*Cycle {
		s.Step()
	}
	if s.Nodes[2].Build != 0 || s.Nodes[1].Damage != 0 {
		t.Fatal("fired before charging", s)
	}
	for len(s.Shots) == 0 && s.Tick < 20*Cycle {
		s.Step()
	}
	if len(s.Shots) != 1 || s.Nodes[2].Charge >= ShotCost || s.Shots[0].To != 1 || s.Nodes[1].Damage != 1 {
		t.Fatal("shot must resolve as soon as paid", s)
	}
}

func TestShotShrinksShieldAndNeedsExplicitRefill(t *testing.T) {
	s := combat()
	gun, guard := &s.Nodes[2], &s.Nodes[3]
	gun.X, gun.Y = 666, 360
	guard.X, guard.Y = 765, 438
	s.Lines[1].Rating = 1
	apply(t, &s, 1, Command{Action: Shield, From: 3})
	for guard.Build > 0 && s.Tick < 2*Cycle+2 {
		s.Step()
	}
	if guard.Build != 0 || guard.Charge != 0 {
		t.Fatal("installation cost")
	}
	if guard.Powered {
		t.Fatal("shield online during final installation tick")
	}
	s.Step()
	if !guard.Powered {
		t.Fatal("installed shield failed to power up")
	}
	gun.Attack = ShooterCost
	gun.Priority = 2
	s.aim(gun)
	gun.Work = 200
	s.combat()
	last := s.Shots[len(s.Shots)-1]
	if guard.Barrier != 225 || guard.span() >= 78 || last.Stops != [2]int{765, 0} {
		t.Fatal("only first shot should be stopped", s)
	}
	apply(t, &s, 0, Command{Action: "switch", From: 0, To: 2})
	advance(&s, 75)
	if guard.Barrier != 225 || guard.Charge != 0 {
		t.Fatal("shield regenerated without payment", guard)
	}
	apply(t, &s, 1, Command{Action: Shield, From: 3})
	advance(&s, 2*Cycle+8)
	if guard.Barrier != 825 || guard.span() <= 100 {
		t.Fatal("shield could not recharge", guard)
	}
	// Shooting the emitter drains its field as well as damaging it.
	gun.Priority = 4
	s.aim(gun)
	gun.Heading = bearing(gun, guard)
	gun.Work = ShotCost * 3
	s.combat()
	if guard.Barrier != 0 || guard.span() != 0 || guard.Damage != 3 || s.guard(gun, &s.Nodes[1]) != nil {
		t.Fatal("empty shield", guard)
	}
}

func TestSharedSupplyAndAccumulatorBlackout(t *testing.T) {
	s := New()
	s.NextID = 5
	s.Nodes = append(s.Nodes, Node{ID: 2, X: 660, Y: 360, Attack: ShooterCost}, Node{ID: 3, X: 460, Y: 180, Bank: AccumulatorCost, Charge: 200}, Node{ID: 4, X: 480, Y: 500, Funding: Shield, Build: 200})
	s.Lines = []Line{{A: 0, B: 2, Rating: 8}, {A: 0, B: 4, Rating: 8}, {A: 3, B: 2, Rating: 2}}
	apply(t, &s, 0, Command{Action: "upgrade"})
	advance(&s, 63)
	if s.Nodes[1].Damage == 0 || s.Nodes[3].Charge == 200 || s.Nodes[2].Charge != 0 || s.Nodes[0].Invest < 400 {
		t.Fatal("reserve must support a working weapon with core offline", s)
	}
}

func TestPowerLimitedFire(t *testing.T) {
	for _, rating := range []int{1, 2, 4, 8} {
		s := New()
		s.Nodes[0].Invest = 600
		s.Nodes = append(s.Nodes, Node{ID: 2, X: 666, Y: 360, Attack: ShooterCost})
		s.Lines = []Line{{A: 0, B: 2, Rating: rating}}
		advance(&s, 2*Cycle+10)
		if s.Nodes[1].Damage != rating {
			t.Fatalf("rating %d: %+v", rating, s)
		}
		apply(t, &s, 0, Command{Action: "switch", From: 0, To: 2})
		advance(&s, Cycle)
		if s.Nodes[1].Damage != rating {
			t.Fatal("animation reapplied damage")
		}
	}
}

func TestDeviceMeterTracksRealDeliveries(t *testing.T) {
	s := New()
	s.Nodes = append(s.Nodes, Node{ID: 2, X: 666, Y: 360, Attack: ShooterCost})
	s.Lines = []Line{{A: 0, B: 2, Rating: 1}}
	s.NextID = 3
	// Two construction sites and a shooter share one narrow feeder.
	for _, y := range []int{160, 560} {
		apply(t, &s, 0, Command{Action: "build", From: 2, To: -1, X: 666, Y: y})
	}
	advance(&s, 62)
	sum := 0
	for _, delivered := range s.Nodes[2].Intake {
		sum += delivered
	}
	if sum != DotEnergy || s.Nodes[2].Work != 20 {
		t.Fatal("expected every third dot on the shared feeder", s)
	}
	apply(t, &s, 0, Command{Action: "switch", From: 0, To: 2})
	advance(&s, 10)
	if s.Nodes[2].Intake != [10]int{} || s.Nodes[2].Work != 20 {
		t.Fatal("meter must return to zero without spending charge", s)
	}
}

func TestNoMatchDeadline(t *testing.T) {
	s := New()
	s.Tick = 5999
	advance(&s, Cycle)
	if s.Winner != Playing {
		t.Fatal("elapsed time decided the game")
	}
}

func TestSimultaneousShotsAndDestruction(t *testing.T) {
	s := combat()
	for i := range 2 {
		n := &s.Nodes[i+2]
		n.X = 680 - 490*i
		n.Y = 360
	}
	for i := range 2 {
		n := &s.Nodes[i+2]
		n.Attack = ShooterCost
		s.aim(n)
		n.Work = ShotCost
		s.Nodes[i].Damage = CoreHP - 1
	}
	s.Step()
	if s.Winner != Draw {
		t.Fatal(s)
	}
	s = combat()
	s.Nodes[3].Damage = JunctionHP - 1
	s.Nodes[3].Attack = ShooterCost
	s.Nodes[2].Attack = ShooterCost
	s.Nodes[2].X = 480
	s.Nodes[2].Y = s.Nodes[3].Y
	s.aim(&s.Nodes[2])
	s.Nodes[2].Work = ShotCost
	s.Step()
	if s.node(3) != nil || len(s.Lines) != 1 || s.node(2).Aim != 0 || len(s.Shots) != 0 {
		t.Fatal(s)
	}
}

func TestBothShootersDisappearOnMutualKill(t *testing.T) {
	s := combat()
	for i := range 2 {
		n := &s.Nodes[i+2]
		n.X, n.Y = 400+160*i, 360
		n.Attack = ShooterCost
		n.Damage = JunctionHP - 1
		n.Priority = 4 - i
	}
	for i := range 2 {
		s.aim(&s.Nodes[i+2])
		s.Nodes[i+2].Work = ShotCost
	}
	s.Step()
	if len(s.Nodes) != 2 || len(s.Lines) != 0 || len(s.Dots) != 0 || s.Winner != Playing {
		t.Fatal("lethal shots must land simultaneously and clear both sites", s)
	}
	apply(t, &s, 1, Command{Action: "build", From: 1, To: -1, X: 400, Y: 360})
	if s.node(4) == nil || !s.pending(4) {
		t.Fatal("a cleared site must be buildable for either side", s)
	}
}

func TestCrossingAndSwitch(t *testing.T) {
	s := combat()
	for i := 2; i <= 3; i++ {
		s.Nodes[i].Bank = AccumulatorCost
		s.Nodes[i].Charge = Storage
	}
	s.Nodes[2].X = 588
	s.Nodes[2].Y = 112
	s.Nodes[3].X = 370
	s.Nodes[3].Y = 112
	s.Lines = s.Lines[:2]
	if s.Snapshot().Available[2] != 366 {
		t.Fatal(s.Snapshot())
	}
	apply(t, &s, 0, Command{Action: "switch", From: 0, To: 2})
	if s.Snapshot().Available[2] != 200 || s.Snapshot().Available[3] != 422 {
		t.Fatal(s.Snapshot())
	}
}

func TestBotAndReplay(t *testing.T) {
	s, replay := New(), New()
	for s.Winner == Playing && s.Tick < observationLimit {
		if c, ok := s.Bot(1, 7); ok {
			apply(t, &s, 1, c)
			apply(t, &replay, 1, c)
		}
		s.Step()
		replay.Step()
	}
	if s.Winner != 1 || !reflect.DeepEqual(s, replay) {
		t.Fatal(s)
	}
	t.Logf("Bot victory after %.1f seconds", float64(s.Tick)*StepMillis/1000)
}

// The observation window only bounds tests. Unfinished games are not draws.
const observationLimit = 12 * 60 * 1000 / StepMillis

type result struct {
	tick, first, winner, orders int
	leader                      int
	unanswered                  bool
}

// Draw means both sides reached five on the same simulation tick.
// Never break a tie according to the order of the nodes in the slice.
func (r *result) observe(s *State) {
	if r.first == 0 && len(s.Shots) > 0 {
		r.first = s.Tick
	}
	if r.leader != Playing {
		return
	}
	a, b := s.node(1).Damage, s.node(0).Damage
	switch {
	case a >= 5 && b >= 5:
		r.leader = Draw
	case a >= 5:
		r.leader, r.unanswered = 0, b == 0
	case b >= 5:
		r.leader, r.unanswered = 1, a == 0
	}
}

// Sample the same two base32 characters as the room owner. Use distinct
// matchups even for the old bot (whose choices repeated every 105 seeds).
func duelSeeds() [1000][2]int {
	r := rand.New(rand.NewPCG(123, 456))
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	seed := func() int { return int(alphabet[r.IntN(32)])*31 + int(alphabet[r.IntN(32)]) }
	var pairs [1000][2]int
	var seen [105][105]bool
	for i := 0; i < len(pairs); {
		a, b := seed(), seed()
		lo, hi := min(a%105, b%105), max(a%105, b%105)
		if lo == hi || seen[lo][hi] {
			continue
		}
		seen[lo][hi] = true
		pairs[i], pairs[i+1] = [2]int{a, b}, [2]int{b, a}
		i += 2
	}
	return pairs
}

func duel(seeds [2]int) result {
	s := New()
	r := result{leader: Playing}
	// Give slow games a second window to resolve. Both bots see the
	// same board and Teal wins a simultaneous claim on the same spot.
	for s.Winner == Playing && s.Tick < 2*observationLimit {
		a, goA := s.Bot(0, seeds[0])
		b, goB := s.Bot(1, seeds[1])
		if goA && s.Apply(0, a) == nil {
			r.orders++
		}
		if goB && s.Apply(1, b) == nil {
			r.orders++
		}
		s.Step()
		r.observe(&s)
	}
	r.tick, r.winner = s.Tick, s.Winner
	return r
}

type outcomes struct{ wins, losses, draws int }

func (o *outcomes) record(winner, leader int) {
	switch winner {
	case leader:
		o.wins++
	case Draw:
		o.draws++
	default:
		o.losses++
	}
}

func TestFirstFive(t *testing.T) {
	s := New()
	r := result{leader: Playing}
	s.node(0).Damage = 6
	r.observe(&s)
	s.node(1).Damage = 7
	r.observe(&s)
	if r.leader != 1 || !r.unanswered {
		t.Fatal("lost Pink's opening lead")
	}
	r = result{leader: Playing}
	r.observe(&s)
	if r.leader != Draw || r.unanswered {
		t.Fatal("simultaneous threshold crossings need a separate count")
	}
	s.node(0).Damage = 3
	r = result{leader: Playing}
	r.observe(&s)
	if r.leader != 0 || r.unanswered {
		t.Fatal("Teal reached five first after taking damage")
	}
}

func TestDuelBalance(t *testing.T) {
	if os.Getenv("GRID_DUELS") == "" {
		t.Skip("set GRID_DUELS to run the balance sample")
	}
	pairs := duelSeeds()
	samples := len(pairs)
	out := make(chan result, samples)
	jobs := make(chan [2]int, samples)
	for _, seeds := range pairs {
		jobs <- seeds
	}
	close(jobs)
	for range 5 {
		go func() {
			for seed := range jobs {
				out <- duel(seed)
			}
		}()
	}
	var count [3]int
	var leaders, unanswered outcomes
	var simultaneous, beforeFive, slow int
	var durations, first []int
	var ticks, orders int
	for range samples {
		r := <-out
		ticks += r.tick
		orders += r.orders
		if r.tick > observationLimit {
			slow++
		}
		if r.winner != Playing {
			count[r.winner]++
			durations = append(durations, r.tick)
			switch r.leader {
			case Playing:
				beforeFive++
			case Draw:
				simultaneous++
			default:
				leaders.record(r.winner, r.leader)
				if r.unanswered {
					unanswered.record(r.winner, r.leader)
				}
			}
		}
		if r.first > 0 {
			first = append(first, r.first)
		}
	}
	median := func(values []int) float64 {
		if len(values) == 0 {
			return 0
		}
		slices.Sort(values)
		return float64(values[(len(values)-1)/2]+values[len(values)/2]) * StepMillis / 2000
	}
	t.Logf("First to deal five core damage, completed games: %d wins, %d losses, %d draws. Simultaneous %d, ended before five %d.", leaders.wins, leaders.losses, leaders.draws, simultaneous, beforeFive)
	t.Logf("Five unanswered: %d wins, %d losses, %d draws.", unanswered.wins, unanswered.losses, unanswered.draws)
	t.Logf("Accepted orders per player per minute %.2f", float64(orders)*60000/float64(2*ticks*StepMillis))
	t.Logf("%d mirrored duels: Teal %d, Pink %d, draws %d, unfinished after 12 min %d, unfinished after 24 min %d, median duration %.1fs, median first shot %.1fs, no combat %d", samples, count[0], count[1], count[2], slow, samples-len(durations), median(durations), median(first), samples-len(first))
}

func BenchmarkMatch(b *testing.B) {
	pairs := duelSeeds()
	b.ResetTimer()
	for i := range b.N {
		duel(pairs[i%len(pairs)])
	}
}
