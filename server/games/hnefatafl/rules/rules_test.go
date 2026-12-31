package rules

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func setup(turn Side, pieces string, targets ...string) Game {
	board := []byte(strings.Repeat(".", 81))
	for _, entry := range strings.Fields(pieces) {
		board[parse(entry[1:]).index()] = entry[0]
	}
	return Restore([]Frame{{Position: Position{Board: string(board), Turn: turn, Targets: targets}}})
}

func play(t *testing.T, g Game, from, to string) Game {
	t.Helper()
	move := Move{from, to}
	next, err := g.Apply(move)
	if err != nil || !slices.Contains(g.LegalMoves(), move) {
		t.Fatalf("%v rejected: %v", move, err)
	}
	return next
}

func reject(t *testing.T, g Game, from, to string) {
	t.Helper()
	move := Move{from, to}
	before := g.Frame
	next, err := g.Apply(move)
	if err == nil || !reflect.DeepEqual(before, next.Frame) || slices.Contains(g.LegalMoves(), move) {
		t.Fatalf("%v accepted or changed state", move)
	}
}

func TestOpening(t *testing.T) {
	g := New()
	if strings.Count(g.Board, "D") != 8 || strings.Count(g.Board, "A") != 16 || strings.Count(g.Board, "K") != 1 || g.Turn != Defenders {
		t.Fatal(g)
	}
	for _, m := range []Move{{"E3", "D2"}, {"E3", "E1"}, {"E3", "E3"}, {"A1", "A2"}, {"E2", "D2"}, {"E3", "J3"}, {"", "E3"}} {
		reject(t, g, m.From, m.To)
	}
	next := play(t, g, "E3", "D3")
	if next.Turn != Attackers || !reflect.DeepEqual(g, New()) {
		t.Fatal(next)
	}
}

func TestRestrictions(t *testing.T) {
	g := setup(Defenders, "KC3 DC5")
	reject(t, g, "C5", "F5")
	reject(t, g, "C5", "E5")
	reject(t, g, "C5", "A5")
	reject(t, setup(Defenders, "KE4"), "E4", "E5")
	play(t, setup(Defenders, "KE5 AB5"), "E5", "E4")
	g = setup(Attackers, "KE5 AE2")
	play(t, g, "E2", "E3")
	play(t, g, "E2", "E1")
	reject(t, setup(Attackers, "KE5 AE3"), "E3", "E2")
	reject(t, setup(Attackers, "KC3 AE2"), "E2", "E8")
	reject(t, setup(Attackers, "KC3 AC1"), "C1", "G1")
}

func TestCaptures(t *testing.T) {
	g := play(t, setup(Defenders, "KE5 DD7 DB4 DF4 AC4 AE4"), "D7", "D4")
	if len(g.Captures) != 2 || g.Board[29] != '.' || g.Board[31] != '.' {
		t.Fatal(g)
	}
	g = play(t, setup(Defenders, "KE5 DD7 AC4 AE4"), "D7", "D4")
	if len(g.Captures) != 0 || g.Board[30] != 'D' {
		t.Fatal(g)
	}
	for _, pieces := range []string{"KD7 DB4 AC4", "DD7 KB4 AC4"} {
		if len(play(t, setup(Defenders, pieces), "D7", "D4").Captures) != 1 {
			t.Fatal(pieces)
		}
	}
}

func TestEnclosure(t *testing.T) {
	g := play(t, setup(Attackers, "KE4 AD4 AE3 AF7"), "F7", "F4")
	if g.Winner != Attackers || g.End != "enclosure" {
		t.Fatal(g)
	}
	reject(t, g, "E4", "E3")
	g = play(t, setup(Attackers, "KE5 AD5 AF5 AE3"), "E3", "E4")
	if g.End != "" || g.Board[40] != 'K' {
		t.Fatal(g)
	}
	g = play(t, setup(Attackers, "KD2 AC2 AD6"), "D6", "D3")
	if g.End != "enclosure" {
		t.Fatal(g)
	}
}

func TestEscape(t *testing.T) {
	g := play(t, setup(Defenders, "KC3", "C1"), "C3", "C1")
	if g.Winner != Defenders || g.End != "escape" {
		t.Fatal(g)
	}
	reject(t, setup(Defenders, "KC3"), "C3", "C1")
	g = play(t, setup(Attackers, "KC3 AD2", "C1"), "D2", "C2")
	if !slices.Equal(g.Targets, []string{"C1"}) {
		t.Fatal(g)
	}
	reject(t, g, "C3", "C1")
	reject(t, g, "C3", "C9")
	g = play(t, setup(Defenders, "KC3 AB3 AD3 DH7"), "H7", "H6")
	if g.Warning != "Tuichu" || g.End != "" || !slices.Equal(g.Targets, []string{"C1", "C9"}) {
		t.Fatal(g)
	}
	g = play(t, g, "B3", "B2")
	reject(t, g, "C3", "A3")
	play(t, g, "C3", "C9")
	g = play(t, setup(Defenders, "KC3 AB3 AD3 DC7 DH7"), "H7", "H6")
	if g.Warning != "Raichi" || !slices.Equal(g.Targets, []string{"C1"}) {
		t.Fatal(g)
	}
}

func TestNoLegalMoves(t *testing.T) {
	g := play(t, setup(Defenders, "KE5 DD3"), "D3", "D4")
	if g.End != "no_legal_moves" || g.Winner != Defenders {
		t.Fatal(g)
	}
}

func TestRepetition(t *testing.T) {
	g := setup(Defenders, "KE5 DD3 AG7")
	history := []Frame{g.Frame}
	for range 2 {
		for _, move := range []Move{{"D3", "D4"}, {"G7", "G6"}, {"D4", "D3"}, {"G6", "G7"}} {
			g = play(t, g, move.From, move.To)
			history = append(history, g.Frame)
		}
	}
	if g.End != "repetition" || !reflect.DeepEqual(g, Restore(history)) {
		t.Fatal(g)
	}
	history[0].Targets = []string{"C1"}
	replay := Restore(history[:8])
	if play(t, replay, "G6", "G7").End != "" {
		t.Fatal("different warnings must not repeat")
	}
}

func TestVariationHistory(t *testing.T) {
	g := setup(Defenders, "KE5 DD7 DB4 AC4 AG7")
	capture := play(t, g, "D7", "D4")
	for range 3 {
		reply := play(t, capture, "G7", "G6")
		if reply.End != "" || !reflect.DeepEqual(reply, Restore([]Frame{g.Frame, capture.Frame, reply.Frame})) {
			t.Fatal("moves in another variation changed repetition history")
		}
	}
}

func TestKingOptions(t *testing.T) {
	g := setup(Attackers, "KC3 AD2", "C1")
	if _, escapes, blocked := g.KingOptions(); escapes != 1 || blocked != 0 {
		t.Fatalf("expected one open announced route, got %d routes, %d blocked sides", escapes, blocked)
	}
	g = play(t, g, "D2", "C2")
	if _, escapes, blocked := g.KingOptions(); escapes != 0 || blocked != 1 {
		t.Fatalf("expected a blocked route, got %d routes, %d blocked sides", escapes, blocked)
	}
	if _, _, blocked := setup(Attackers, "KD2 AC2 AD6").KingOptions(); blocked != 3 {
		t.Fatalf("expected attacker and two camp squares, got %d blocked sides", blocked)
	}
}

func TestMoveGeneration(t *testing.T) {
	opening := New()
	if moves := opening.AppendLegalMoves([]Move{{}}); len(moves) != 57 || moves[0] != (Move{}) {
		t.Fatalf("expected prefix followed by 56 opening moves, got %v", moves)
	}
	for _, game := range []Game{
		opening, setup(Defenders, "KC3 AD2 DD5", "C1"), setup(Attackers, "KE5 AE2 AD1"),
	} {
		moves := game.LegalMoves()
		for _, from := range squareNames {
			for _, to := range squareNames {
				move := Move{From: from, To: to}
				next, err := game.Apply(move)
				if (err == nil) != slices.Contains(moves, move) {
					t.Fatalf("generated moves disagree with Apply for %v", move)
				}
				if err == nil && next.End == "" && len(next.LegalMoves()) == 0 {
					t.Fatalf("missed stalemate after %v", move)
				}
			}
		}
	}
}
