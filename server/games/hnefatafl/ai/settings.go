package ai

import (
	"hash/fnv"
	"math"
	"math/rand/v2"

	"jst_dev/server/games/hnefatafl/rules"
)

// MaxTimeMS bounds every search, including searches limited only by steps.
const MaxTimeMS = 5000

// Settings describes one turn. Zero disables one of the two optional budgets.
type Settings struct {
	TimeMS      int     `json:"time_ms"`
	Steps       int     `json:"steps"`
	Depth       int     `json:"depth"`
	Top         int     `json:"top"`
	Odds        string  `json:"odds"`
	Coefficient float64 `json:"coefficient"`
	Seed        int     `json:"seed"`
}

// Default preserves the original 400 ms best-move opponent for existing rooms.
func Default() Settings {
	return Settings{TimeMS: 400, Depth: maxDepth, Top: 1, Odds: "equal", Coefficient: 1, Seed: 1}
}

// Valid checks the same bounds for creation, changes and direct engine use.
func (s Settings) Valid() bool {
	return s.TimeMS >= 0 && s.TimeMS <= MaxTimeMS && s.Steps >= 0 && s.Steps <= 10_000_000 &&
		(s.TimeMS > 0 || s.Steps > 0) && s.Depth >= 1 && s.Depth <= maxDepth &&
		s.Top >= 1 && s.Top <= 100 && (s.Odds == "equal" || s.Odds == "log") &&
		s.Coefficient >= 0.1 && s.Coefficient <= 10 && s.Seed >= 0 && s.Seed <= math.MaxInt32
}

// Report accompanies a committed computer move. Steps include work spent in
// an interrupted iteration. Depth counts only fully ranked iterations.
type Report struct {
	Ply        int      `json:"ply"`
	Steps      int      `json:"steps"`
	ElapsedUS  int64    `json:"elapsed_us"`
	Depth      int      `json:"depth"`
	Rank       int      `json:"rank"`
	Candidates int      `json:"candidates"`
	Stop       string   `json:"stop"`
	Settings   Settings `json:"settings"`
}

// Use an independent stream for each position. The room, branch, clock and
// earlier draws cannot affect the same decision on replay.
func (s Settings) pick(p rules.Position, count int) int {
	if count == 1 {
		return 0
	}
	h := fnv.New64a()
	h.Write([]byte(p.Board))
	h.Write([]byte(p.Turn))
	for _, target := range p.Targets {
		h.Write([]byte(target))
	}
	rng := rand.New(rand.NewPCG(uint64(s.Seed), h.Sum64()))
	if s.Odds == "equal" {
		return rng.IntN(count)
	}
	weight := func(i int) float64 { return 1 / (1 + s.Coefficient*math.Log(float64(i+1))) }
	var total float64
	for i := range count {
		total += weight(i)
	}
	draw := rng.Float64() * total
	for i := range count {
		draw -= weight(i)
		if draw < 0 {
			return i
		}
	}
	return count - 1
}
