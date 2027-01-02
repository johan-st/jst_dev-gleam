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
	maxDepth = 16
	win      = 100_000
)

// Choose uses the default opponent for callers that don't need a report.
func Choose(ctx context.Context, game rules.Game) (rules.Move, error) {
	move, _, err := Search(ctx, game, Default())
	return move, err
}

// Search chooses among the highest ranked legal moves at the last completed
// depth. An internal cutoff allows a fallback, caller cancellation does not.
func Search(ctx context.Context, game rules.Game, settings Settings) (rules.Move, Report, error) {
	if !settings.Valid() {
		return rules.Move{}, Report{}, errors.New("invalid computer settings")
	}
	ms := settings.TimeMS
	if ms == 0 {
		ms = MaxTimeMS
	}
	return searchMoves(ctx, game, settings, time.Duration(ms)*time.Millisecond)
}

func searchMoves(ctx context.Context, game rules.Game, settings Settings, budget time.Duration) (rules.Move, Report, error) {
	if err := ctx.Err(); err != nil {
		return rules.Move{}, Report{}, err
	}
	start := time.Now()
	moves := game.LegalMoves()
	if len(moves) == 0 {
		return rules.Move{}, Report{}, errors.New("no legal moves")
	}
	report := Report{Settings: settings, Stop: "depth"}
	s := search{ctx: ctx, deadline: start.Add(budget), limit: settings.Steps, top: min(settings.Top, len(moves))}
	s.moves[0] = moves
	ranked := []candidate{{move: moves[0]}}
	if len(moves) == 1 {
		report.Stop = "only"
	}
	for depth := 1; depth <= settings.Depth && len(moves) > 1; depth++ {
		s.ranked = s.ranked[:0]
		score, err := s.negamax(game, depth, 0, -win, win)
		if err != nil {
			if err != errBudget {
				return rules.Move{}, Report{}, err
			}
			// Tiny budgets may not cover even the opening pass. Only compare
			// candidates already scored at that same depth.
			if report.Depth == 0 && len(s.ranked) > 0 {
				ranked = s.ranked
			}
			report.Stop = s.stop
			break
		}
		ranked = slices.Clone(s.ranked)
		report.Depth = depth
		if score >= win-depth-1 {
			report.Stop = "win_found"
			break
		}
		if score <= -win+depth+1 {
			report.Stop = "loss"
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return rules.Move{}, Report{}, err
	}
	index := settings.pick(game.Position, len(ranked))
	// Finding a forced win ends the search, but a top-K draw can pass it up.
	if report.Stop == "win_found" && ranked[index].score >= win-report.Depth-1 {
		report.Stop = "win"
	}
	report.Rank, report.Candidates = index+1, len(ranked)
	report.Steps = s.nodes
	elapsed := time.Since(start)
	report.ElapsedUS = elapsed.Microseconds()
	if elapsed >= MaxTimeMS*time.Millisecond {
		report.Stop = "cap"
	}
	return ranked[index].move, report, nil
}

type candidate struct {
	move  rules.Move
	score int
}

var errBudget = errors.New("search budget exhausted")

type search struct {
	ctx          context.Context
	deadline     time.Time
	limit, nodes int
	stop         string
	top          int
	ranked       []candidate
	moves        [maxDepth][]rules.Move
	preferred    [maxDepth]rules.Move
}

func (s *search) step() error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
		s.stop = "time"
		return errBudget
	}
	if s.limit > 0 && s.nodes >= s.limit {
		s.stop = "steps"
		return errBudget
	}
	s.nodes++
	return nil
}

// At the root, prune against the Kth score, not the best score. A reply
// cut off at that bound cannot beat the shortlist, even on a tie. Until
// the list fills, every candidate needs a full window.
func (s *search) rank(move rules.Move, score int) int {
	i := len(s.ranked)
	for i > 0 && s.ranked[i-1].score < score {
		i--
	}
	if i < s.top {
		s.ranked = slices.Insert(s.ranked, i, candidate{move, score})
		if len(s.ranked) > s.top {
			s.ranked = s.ranked[:s.top]
		}
	}
	if len(s.ranked) < s.top {
		return -win
	}
	return s.ranked[s.top-1].score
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
		if s.nodes > 0 && s.nodes%256 == 0 {
			runtime.Gosched()
		}
		if err := s.step(); err != nil {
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
		if ply == 0 && s.top > 0 {
			alpha = s.rank(move, score)
		} else {
			alpha = max(alpha, best)
		}
		if alpha >= beta || alpha == win-ply-1 {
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
