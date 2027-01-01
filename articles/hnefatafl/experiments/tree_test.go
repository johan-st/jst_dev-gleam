package ai

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"jst_dev/server/games/hnefatafl/rules"
)

// Walk each prefix once. Back up the minimax score for every horizon at once.
type census struct {
	nodes, wins, pieces [5]int
}

func (c *census) visit(g rules.Game, ply int) [5]int {
	var value [5]int
	c.nodes[ply]++
	c.pieces[ply] += len(g.Captures)
	if g.End != "" {
		if g.Winner != "" {
			c.wins[ply]++
			// This branch is terminal, return the value to the previous player
			// via the caller's negation, independently of the stored turn.
			for h := ply; h <= 4; h++ {
				value[h] = ply - win
			}
		}
		return value
	}
	value[ply] = evaluate(g.Position, ply)
	if ply == 4 {
		return value
	}
	for h := ply + 1; h <= 4; h++ {
		value[h] = -win
	}
	for _, m := range g.LegalMoves() {
		next, err := g.Apply(m)
		if err != nil {
			panic(err)
		}
		if next.Winner != "" && next.Winner != g.Turn {
			panic("unexpected winner")
		}
		child := c.visit(next, ply+1)
		for h := ply + 1; h <= 4; h++ {
			value[h] = max(value[h], -child[h])
		}
	}
	return value
}

func TestArticleTree(t *testing.T) {
	g := rules.New()
	s := search{ctx: t.Context()}
	var c census
	expected := [5]int{}
	if os.Getenv("TAFL_ORDER") == "normal" {
		expected = c.visit(g, 0)
		fmt.Printf("all edges by ply (index 0 = root) %v, captures %v, wins %v, scores %v\n", c.nodes, c.pieces, c.wins, expected)
	}
	for depth := 1; depth <= 5; depth++ {
		prior := s.nodes
		score, err := s.negamax(g, depth, 0, -win, win)
		if err != nil {
			t.Fatal(err)
		}
		if depth <= 4 && os.Getenv("TAFL_ORDER") == "normal" && score != expected[depth] {
			t.Fatalf("depth %d: %d != %d", depth, score, expected[depth])
		}
		fmt.Printf("%s depth %d nodes %d cumulative %d score %d move %v\n", os.Getenv("TAFL_ORDER"), depth, s.nodes-prior, s.nodes, score, s.preferred[0])
	}
}

// A diagnostic version of the chooser's outer loop. Only completed depths
// supply a move. The count excludes work in the interrupted iteration.
func TestArticleClockProbe(t *testing.T) {
	g := rules.New()
	for rep := 0; rep < 12; rep++ {
		for j := 0; j < 3; j++ {
			ms := []int{4, 40, 400}[(rep+j)%3]
			started := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), time.Duration(ms)*time.Millisecond)
			moves := g.LegalMoves()
			s := search{ctx: ctx}
			s.moves[0] = moves
			depth, nodes, move := 0, 0, moves[0]
			for d := 1; d <= maxDepth; d++ {
				score, err := s.negamax(g, d, 0, -win, win)
				if err != nil {
					if ctx.Err() == nil {
						t.Fatal(err)
					}
					break
				}
				depth, nodes, move = d, s.nodes, s.preferred[0]
				if score >= win-d-1 || score <= -win+d+1 {
					break
				}
			}
			elapsed := time.Since(started)
			cancel()
			fmt.Printf("trial %d budget %d elapsed_us %d depth %d completed_nodes %d move %v\n", rep, ms, elapsed.Microseconds(), depth, nodes, move)
		}
	}
}
