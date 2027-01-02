package ai

import (
	"cmp"
	"slices"
	"testing"

	"jst_dev/server/games/hnefatafl/rules"
)

func TestSearchLimitsAndSeed(t *testing.T) {
	g := rules.New()
	settings := Default()
	settings.Steps, settings.TimeMS, settings.Top, settings.Seed = 1200, 0, 6, 914
	for _, odds := range []string{"equal", "log"} {
		settings.Odds = odds
		move, report, err := Search(t.Context(), g, settings)
		if err != nil || report.Stop != "steps" || report.Steps != settings.Steps || report.ElapsedUS < 0 ||
			report.Depth < 1 || report.Candidates != 6 || report.Rank < 1 || report.Rank > 6 || !slices.Contains(g.LegalMoves(), move) {
			t.Fatalf("unexpected result: %v %+v %v", move, report, err)
		}
		again, other, err := Search(t.Context(), g, settings)
		other.ElapsedUS = report.ElapsedUS
		if err != nil || again != move || other != report {
			t.Fatalf("nonrepeatable %s search: %v %+v %v", odds, again, other, err)
		}
	}
	settings.TimeMS, settings.Steps = 5000, 2
	_, r, err := Search(t.Context(), g, settings)
	if err != nil || r.Stop != "steps" || r.Depth != 0 || r.Candidates != 2 || r.Steps != 2 {
		t.Fatal("partial opening pass", r, err)
	}
	settings.TimeMS, settings.Steps = 5, 10_000_000
	_, r, err = Search(t.Context(), g, settings)
	if err != nil || r.Stop != "time" || r.ElapsedUS < 5000 || r.Steps >= settings.Steps {
		t.Fatal("expected time cutoff", r, err)
	}
	settings.Depth, settings.TimeMS = 1, 0
	_, r, err = Search(t.Context(), g, settings)
	if err != nil || r.Stop != "depth" || r.Depth != 1 || r.Steps != len(g.LegalMoves()) {
		t.Fatal("opening depth", r, err)
	}
}

// Compare with independent full-window searches. A score cut off at the
// single best move is not a valid score for second or third place.
func TestShortlistMatchesUnprunedRoot(t *testing.T) {
	g := rules.New()
	var all []candidate
	for _, move := range g.LegalMoves() {
		next, err := g.Apply(move)
		if err != nil {
			t.Fatal(err)
		}
		s := search{ctx: t.Context()}
		score, err := s.negamax(next, 1, 1, -win, win)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, candidate{move, -score})
	}
	slices.SortStableFunc(all, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	for _, k := range []int{1, 3, 10, len(all)} {
		s := search{ctx: t.Context(), top: k}
		_, err := s.negamax(g, 2, 0, -win, win)
		if err != nil || !slices.Equal(s.ranked, all[:k]) {
			t.Fatalf("top %d: %v, want %v (%v)", k, s.ranked, all[:k], err)
		}
	}
}

func TestRankDistribution(t *testing.T) {
	position := rules.New().Position
	s := Default()
	counts := func() [3]int {
		var hits [3]int
		for seed := range 4000 {
			s.Seed = seed
			hits[s.pick(position, len(hits))]++
		}
		return hits
	}
	equal := counts()
	for _, n := range equal {
		if n < 1150 || n > 1500 {
			t.Fatal("unexpected equal distribution", equal)
		}
	}
	s.Odds = "log"
	log := counts()
	s.Coefficient = 8
	steep := counts()
	if log[0] <= log[1] || log[1] <= log[2] || steep[0] <= log[0] || steep[2] == 0 {
		t.Fatal("log odds", log, steep)
	}
}

func TestUnsupportedSettings(t *testing.T) {
	for _, change := range []func(*Settings){
		func(s *Settings) { s.TimeMS = 5001 }, func(s *Settings) { s.TimeMS = 0 },
		func(s *Settings) { s.TimeMS = -1 }, func(s *Settings) { s.Steps = -1 },
		func(s *Settings) { s.Depth = 17 }, func(s *Settings) { s.Top = 0 },
		func(s *Settings) { s.Odds = "random" }, func(s *Settings) { s.Coefficient = 0 },
		func(s *Settings) { s.Seed = -1 },
	} {
		settings := Default()
		change(&settings)
		if _, _, err := Search(t.Context(), rules.New(), settings); err == nil {
			t.Fatal("accepted", settings)
		}
	}
}

func TestWinningLineAndChosenMove(t *testing.T) {
	game := position(rules.Attackers, "KE4 AD4 AE3 AF7")
	settings := Default()
	settings.TimeMS, settings.Steps, settings.Seed = 0, 10000, 0
	for _, tc := range []struct {
		top  int
		want string
		won  bool
	}{
		{1, "win", true},
		{8, "win_found", false},
	} {
		settings.Top = tc.top
		move, report, err := Search(t.Context(), game, settings)
		if err != nil {
			t.Fatal(err)
		}
		after, err := game.Apply(move)
		if err != nil || report.Stop != tc.want || (after.Winner == game.Turn) != tc.won {
			t.Fatalf("top %d chose %v, winner %q, report %+v, error %v", tc.top, move, after.Winner, report, err)
		}
	}
}
