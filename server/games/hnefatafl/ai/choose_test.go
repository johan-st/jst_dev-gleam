package ai

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"jst_dev/server/games/hnefatafl/rules"
)

func position(side rules.Side, pieces string, targets ...string) rules.Game {
	board := []byte(strings.Repeat(".", 81))
	for _, entry := range strings.Fields(pieces) {
		board[int(entry[2]-'1')*9+int(entry[1]-'A')] = entry[0]
	}
	return rules.Restore([]rules.Frame{{Position: rules.Position{
		Board: string(board), Turn: side, Targets: targets,
	}}})
}

func TestWinningMove(t *testing.T) {
	for _, tc := range []struct {
		game rules.Game
		end  string
	}{
		{position(rules.Defenders, "KC3 AH8", "C1"), "escape"},
		{position(rules.Attackers, "KE4 AD4 AE3 AF7"), "enclosure"},
		{position(rules.Attackers, "KD2 AC2 AD6"), "enclosure"},
		{position(rules.Defenders, "KE5 DD3"), "no_legal_moves"},
	} {
		move, err := Choose(t.Context(), tc.game)
		if err != nil {
			t.Fatal(err)
		}
		next, err := tc.game.Apply(move)
		if err != nil || next.End != tc.end || next.Winner != tc.game.Turn {
			t.Fatalf("%s: chose %v, got %q winner %q, err %v", tc.end, move, next.End, next.Winner, err)
		}
	}
}

func TestBlockOnlyEscape(t *testing.T) {
	game := position(rules.Attackers, "KC3 AD2", "C1")
	move, err := Choose(t.Context(), game)
	if err != nil || move != (rules.Move{From: "D2", To: "C2"}) {
		t.Fatalf("expected to block C1, got %v, err %v", move, err)
	}
}

func TestCreateMultipleEscapeRoutes(t *testing.T) {
	game := position(rules.Defenders, "KD3 AH8")
	move, err := Choose(t.Context(), game)
	if err != nil {
		t.Fatal(err)
	}
	next, err := game.Apply(move)
	if err != nil || next.Warning != "Tuichu" {
		t.Fatalf("missed a forced escape with multiple routes: %v, %v", move, err)
	}
}

func TestDoubleCapture(t *testing.T) {
	game := position(rules.Attackers, "KE5 DD5 DF5 DE4 DE6 AB3 AD2 AF3 DC3 DE3")
	s := search{ctx: t.Context()}
	if _, err := s.negamax(game, 1, 0, -win, win); err != nil {
		t.Fatal(err)
	}
	next, err := game.Apply(s.preferred[0])
	if err != nil || len(next.Captures) != 2 {
		t.Fatalf("missed the double capture on D3: %v, %v", s.preferred[0], err)
	}
}

func TestAvoidImmediateEnclosure(t *testing.T) {
	game := position(rules.Defenders, "KE4 AD4 AE3 AF7 DB2")
	s := search{ctx: t.Context()}
	if _, err := s.negamax(game, 2, 0, -win, win); err != nil {
		t.Fatal(err)
	}
	next, err := game.Apply(s.preferred[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, reply := range next.LegalMoves() {
		result, err := next.Apply(reply)
		if err != nil || result.Winner == rules.Attackers {
			t.Fatalf("chose %v, allowing %v: %s (%v)", next.Move, reply, result.End, err)
		}
	}
}

func TestRepetitionIsNeutral(t *testing.T) {
	// The defenders are behind on material and can secure a draw in one.
	game := position(rules.Attackers,
		"KE5 DD5 DF5 DE4 DE6 AA4 AA5 AA6 AC5 AG7 AD1 AE1 AF1 AE2 AI4 AI5 AI6 AH5 AD9 AE9 AF9")
	cycle := []rules.Move{
		{From: "G7", To: "G6"}, {From: "D5", To: "D4"},
		{From: "G6", To: "G7"}, {From: "D4", To: "D5"},
	}
	history := []rules.Frame{game.Frame}
	for i := range 7 {
		next, err := game.Apply(cycle[i%4])
		if err != nil {
			t.Fatal(err)
		}
		history = append(history, next.Frame)
		game = next
	}
	s := search{ctx: t.Context()}
	score, err := s.negamax(rules.Restore(history), 1, 0, -win, win)
	if err != nil || score != 0 || s.preferred[0] != cycle[3] {
		t.Fatalf("expected draw with %v, got %v score %d, err %v", cycle[3], s.preferred[0], score, err)
	}
}

func TestChooseBudget(t *testing.T) {
	game := rules.New()
	move, _, err := searchMoves(t.Context(), game, Default(), 0)
	if err != nil || !slices.Contains(game.LegalMoves(), move) {
		t.Fatalf("missing fallback: %v, %v", move, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if move, err := Choose(ctx, game); !errors.Is(err, context.Canceled) || move != (rules.Move{}) {
		t.Fatalf("canceled search returned %v, %v", move, err)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Millisecond)
	defer stop()
	if move, err := Choose(ctx, game); !errors.Is(err, context.DeadlineExceeded) || move != (rules.Move{}) {
		t.Fatalf("caller timeout returned %v, %v", move, err)
	}
}

func TestNoMove(t *testing.T) {
	game := rules.New()
	game.End = "repetition"
	if move, err := Choose(t.Context(), game); err == nil || move != (rules.Move{}) {
		t.Fatalf("finished game returned %v, %v", move, err)
	}
}

// Generate long, legal histories with no captures to stress repetition checks.
func benchmarkGame(b *testing.B, plies int) rules.Game {
	b.Helper()
	game := rules.New()
	history := []rules.Frame{game.Frame}
	for i := range plies {
		moves := game.LegalMoves()
		for j := range moves {
			next, err := game.Apply(moves[(i*11+j)%len(moves)])
			if err != nil {
				b.Fatal(err)
			}
			if next.End == "" && len(next.Captures) == 0 && len(next.Targets) == 0 {
				game = next
				history = append(history, next.Frame)
				break
			}
		}
		if len(history) != i+2 {
			b.Fatal("unable to extend history")
		}
	}
	return rules.Restore(history)
}

func BenchmarkSearch(b *testing.B) {
	for _, tc := range []struct {
		name  string
		plies int
	}{
		{"Opening", 0}, {"Midgame", 17}, {"LongHistory", 128},
	} {
		b.Run(tc.name, func(b *testing.B) {
			game := benchmarkGame(b, tc.plies)
			b.ReportAllocs()
			for b.Loop() {
				s := search{ctx: b.Context()}
				if _, err := s.negamax(game, 2, 0, -win, win); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkChoose(b *testing.B) {
	game := rules.New()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Choose(b.Context(), game); err != nil {
			b.Fatal(err)
		}
	}
}
