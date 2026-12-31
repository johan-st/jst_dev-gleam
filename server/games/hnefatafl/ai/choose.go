// Package ai chooses Hnefatafl moves for either army using the game rules.
package ai

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"time"

	"jst_dev/server/games/hnefatafl/rules"
)

const (
	thinkTime = 400 * time.Millisecond
	maxDepth  = 16
	win       = 100_000
)

// Choose returns the best move from the last completed search depth. Expiry
// of the internal budget permits a legal fallback. Caller cancellation does not.
func Choose(ctx context.Context, game rules.Game) (rules.Move, error) {
	return choose(ctx, game, thinkTime)
}

func choose(ctx context.Context, game rules.Game, budget time.Duration) (rules.Move, error) {
	if err := ctx.Err(); err != nil {
		return rules.Move{}, err
	}
	searchCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	moves := game.LegalMoves()
	if len(moves) == 0 {
		return rules.Move{}, errors.New("no legal moves")
	}
	best := moves[0]
	s := search{ctx: searchCtx}
	s.moves[0] = moves
	for depth := 1; depth <= maxDepth && len(moves) > 1; depth++ {
		score, err := s.negamax(game, depth, 0, -win, win)
		if err != nil {
			if searchCtx.Err() != nil {
				break
			}
			return rules.Move{}, err
		}
		best = s.preferred[0]
		if score >= win-depth-1 || score <= -win+depth+1 {
			break // A forced result. Escape threats can see one ply past the horizon.
		}
	}
	if err := ctx.Err(); err != nil {
		return rules.Move{}, err
	}
	return best, nil
}

type search struct {
	ctx       context.Context
	nodes     int
	moves     [maxDepth][]rules.Move
	preferred [maxDepth]rules.Move
}

// negamax scores a position for the side to move. A previous best reply is
// often strong against sibling moves too, so try it first for earlier cutoffs.
func (s *search) negamax(g rules.Game, depth, ply, alpha, beta int) (int, error) {
	moves := g.AppendLegalMoves(s.moves[ply][:0])
	s.moves[ply] = moves
	if i := slices.Index(moves, s.preferred[ply]); i > 0 {
		moves[0], moves[i] = moves[i], moves[0]
	}
	best := -win
	for _, move := range moves {
		// On a single CPU, give pending room commands and live updates a
		// chance to run between small batches of simulated moves.
		s.nodes++
		if s.nodes%256 == 0 {
			runtime.Gosched()
		}
		if err := s.ctx.Err(); err != nil {
			return 0, err
		}
		next, err := g.Apply(move)
		if err != nil {
			return 0, err
		}
		var score int
		switch {
		case next.End != "":
			// Escape and enclosure retain the mover's turn. A stalemate
			// switches it. The explicit winner is authoritative in both.
			if next.Winner != "" {
				score = win - ply - 1
				if next.Winner != g.Turn {
					score = -score
				}
			}
		case depth == 1:
			score = -evaluate(next.Position, ply+1)
		default:
			reply, err := s.negamax(next, depth-1, ply+1, -beta, -alpha)
			if err != nil {
				return 0, err
			}
			score = -reply
		}
		if score > best {
			best, s.preferred[ply] = score, move
		}
		alpha = max(alpha, best)
		if alpha >= beta || best == win-ply-1 {
			break
		}
	}
	return best, nil
}

func evaluate(p rules.Position, ply int) int {
	// Attackers can block a previously announced target. Only count escape
	// routes that are still legal on this board.
	moves, escapes, blocked := p.KingOptions()
	if p.Turn == rules.Defenders && escapes > 0 {
		return win - ply - 1
	}
	// Value the two starting armies equally. Escapes and imminent enclosure
	// matter more than trading an ordinary piece.
	score := 200*strings.Count(p.Board, "D") - 100*strings.Count(p.Board, "A")
	score += 18*moves - [...]int{0, 40, 130, 450, 2000}[blocked]
	if p.Turn == rules.Defenders {
		return score
	}
	if escapes >= 2 {
		score += 4000
	} else if escapes == 1 {
		score += 500
	}
	return -score
}
