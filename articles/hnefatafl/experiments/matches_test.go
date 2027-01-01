// Loaded into the existing ai package with go test -overlay. No live games.
package ai

import (
	"context"
	"encoding/csv"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"jst_dev/server/games/hnefatafl/rules"
)

const seriesSeed = 20270101
const limit = 120

type start struct {
	game rules.Game
	line string
}

func after(g rules.Game, m rules.Move) rules.Game {
	next, err := g.Apply(m)
	if err != nil {
		panic(err)
	}
	return next
}

func openings() []start {
	var positions []start
	g := rules.New()
	for _, a := range g.LegalMoves() {
		n := after(g, a)
		for _, b := range n.LegalMoves() {
			positions = append(positions, start{after(n, b), a.From + a.To + " " + b.From + b.To})
		}
	}
	if len(positions) != 4408 {
		panic("new opening set")
	}
	return positions
}

func fixed(g rules.Game, depth int) rules.Move {
	s := search{ctx: context.Background()}
	for d := 1; d <= depth; d++ {
		value, err := s.negamax(g, d, 0, -win, win)
		if err != nil {
			panic(err)
		}
		if value >= win-d-1 || value <= -win+d+1 {
			break
		}
	}
	return s.preferred[0]
}

type match struct {
	id                   int
	defenders, attackers string
	seed                 int64
}

// For both noise policies, classify the same first lottery pick. With the
// guarded policy, take an available win, or avoid an immediate loss if possible.
func lottery(g rules.Game, rng *rand.Rand, guard bool) (rules.Move, bool) {
	moves := g.LegalMoves()
	order := rng.Perm(len(moves))
	first := moves[order[0]]
	for _, i := range order {
		m := moves[i]
		if after(g, m).Winner == g.Turn {
			mistake := after(g, first).Winner != g.Turn
			if guard {
				return m, mistake
			}
			return first, mistake
		}
	}
	for _, i := range order {
		m := moves[i]
		n := after(g, m)
		safe := true
		for _, response := range n.LegalMoves() {
			if after(n, response).Winner == n.Turn {
				safe = false
				break
			}
		}
		if safe {
			if guard {
				return m, m != first
			}
			return first, m != first
		}
	}
	return first, false
}

func playTrial(ctx context.Context, p start, m match) []string {
	rng := rand.New(rand.NewSource(m.seed))
	g := p.game
	line := []string{p.line}
	var elapsed [2]time.Duration
	noisy, mistakes := 0, 0
	ply := 2
	for ; ply < limit && g.End == ""; ply++ {
		who := ply % 2
		policy := [2]string{m.defenders, m.attackers}[who]
		var move rules.Move
		switch policy {
		case "4ms", "40ms", "400ms", "1600ms":
			budget, err := time.ParseDuration(policy)
			if err != nil {
				panic(err)
			}
			started := time.Now()
			move, err = choose(ctx, g, budget)
			elapsed[who] += time.Since(started)
			if err != nil {
				panic(err)
			}
		case "d1", "d2", "d3":
			move = fixed(g, int(policy[1]-'0'))
		case "raw20", "guard20", "raw50", "guard50":
			rate := 20
			if strings.HasSuffix(policy, "50") {
				rate = 50
			}
			if rng.Intn(100) < rate {
				noisy++
				var missed bool
				move, missed = lottery(g, rng, strings.HasPrefix(policy, "guard"))
				if missed {
					mistakes++
				}
			} else {
				move = fixed(g, 2)
			}
		default:
			panic(policy)
		}
		g = after(g, move)
		line = append(line, move.From+move.To)
	}
	end := g.End
	if end == "" {
		end = "limit"
	}
	return []string{strconv.Itoa(m.id), m.defenders, m.attackers, string(g.Winner), end, strconv.Itoa(ply), strconv.Itoa(noisy), strconv.Itoa(mistakes), strconv.FormatInt(elapsed[0].Microseconds(), 10), strconv.FormatInt(elapsed[1].Microseconds(), 10), strings.Join(line, " ")}
}

func schedule(mode string, n int) []match {
	order := rand.New(rand.NewSource(seriesSeed)).Perm(n)
	var jobs []match
	for index, id := range order {
		pair := func(a, b string) {
			for side := 0; side < 2; side++ {
				jobs = append(jobs, match{id, a, b, int64(seriesSeed + 2*id + side)})
				a, b = b, a
			}
		}
		switch mode {
		case "clocks":
			if index >= 32 {
				return jobs
			}
			pair("4ms", "40ms")
			pair("4ms", "400ms")
			pair("40ms", "400ms")
		case "longclock":
			if index >= 32 {
				return jobs
			}
			pair("400ms", "1600ms")
		case "equal":
			if index >= 32 {
				return jobs
			}
			jobs = append(jobs, match{id, "400ms", "400ms", seriesSeed})
		case "difficulty":
			if index >= 256 {
				return jobs
			}
			for _, p := range []string{"raw20", "guard20", "raw50", "guard50"} {
				pair(p, "d2")
			}
		case "d1", "d2", "d3":
			jobs = append(jobs, match{id, mode, mode, seriesSeed})
		default:
			panic(mode)
		}
	}
	return jobs
}

func TestArticleMatches(t *testing.T) {
	mode := os.Getenv("TAFL_TRIAL")
	if mode == "" {
		t.Skip("select an experiment")
	}
	all := openings()
	work := schedule(mode, len(all))
	file, err := os.Create(filepath.Join(os.Getenv("TAFL_OUT"), mode+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	if err := writer.Write([]string{"opening", "defenders", "attackers", "winner", "end", "plies", "lottery", "avoidable", "def_us", "att_us", "moves"}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	queue := make(chan match, len(work))
	for _, m := range work {
		queue <- m
	}
	close(queue)
	rows := make(chan []string, 32)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for m := range queue {
				rows <- playTrial(ctx, all[m.id], m)
			}
		})
	}
	go func() { wg.Wait(); close(rows) }()
	count := 0
	for row := range rows {
		if err := writer.Write(row); err != nil {
			t.Fatal(err)
		}
		count++
		if count%16 == 0 {
			writer.Flush()
		}
	}
	writer.Flush()
	if writer.Error() != nil || count != len(work) {
		t.Fatalf("rows %d/%d, %v", count, len(work), writer.Error())
	}
	fmt.Printf("%s: %d games on %d workers\n", mode, count, runtime.GOMAXPROCS(0))
}
