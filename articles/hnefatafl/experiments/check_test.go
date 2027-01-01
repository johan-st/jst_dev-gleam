package ai

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"jst_dev/server/games/hnefatafl/rules"
)

// Measure the length of the repetition list before each computer turn.
// The starting frame counts as a position. A capture starts a new list.
type archiveStats struct {
	lengths                           []int
	double, escapes, immediate, shown int
}

func (s *archiveStats) replay(t *testing.T, id int, line string) rules.Game {
	g := rules.New()
	length := 1
	moves := strings.Fields(line)
	announcement := -1
	for i, m := range moves {
		if i >= 2 {
			s.lengths = append(s.lengths, length)
		}
		g = after(g, rules.Move{From: m[:2], To: m[2:]})
		length++
		if len(g.Captures) > 0 {
			length = 1
		}
		if g.Warning == "Tuichu" && announcement < 0 {
			announcement = i
			if len(moves) == i+3 && len(moves) <= 17 && s.shown < 3 &&
				slices.Contains(g.Targets, moves[i+2][2:]) {
				t.Logf("opening %d: %s, announced %v, board %s", id, line, g.Targets, g.Board)
				s.shown++
			}
		}
	}
	if announcement >= 0 {
		s.double++
		if g.End == "escape" {
			s.escapes++
			if len(moves) == announcement+3 {
				s.immediate++
			}
		} else {
			ann := replayLine(strings.Join(moves[:announcement+1], " "))
			t.Logf("opening %d: announced %v on move %d, board %s, finish %s %s", id, ann.Targets, announcement+1, ann.Board, g.End, strings.Join(moves[announcement:], " "))
			// A separate one-move check. Preserve the 120-move result.
			if len(moves) == limit && g.End == "" {
				next := after(g, fixed(g, 3))
				t.Logf("opening %d: extra move %d %v produces %s", id, limit+1, next.Move, next.End)
			}
		}
	}
	return g
}

// Verify the schedules, replay every recorded move and enforce the distinction
// between a rules draw and an experimental cutoff.
func TestArticleArchive(t *testing.T) {
	all := openings()
	d2 := make(map[int]string)
	for _, mode := range []string{"d1", "d2", "d3", "difficulty", "clocks", "longclock", "equal", "extended"} {
		base, cap := mode, limit
		if mode == "extended" {
			base, cap = "d2", 600
		}
		expected := make(map[match]bool)
		for _, m := range schedule(base, len(all)) {
			m.seed = 0
			expected[m] = true
		}
		f, err := os.Open(filepath.Join(os.Getenv("TAFL_OUT"), mode+".csv"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		var stats archiveStats
		for i, row := range data[1:] {
			id, err := strconv.Atoi(row[0])
			if err != nil {
				t.Fatal(err)
			}
			m := match{id, row[1], row[2], 0}
			if !expected[m] {
				t.Fatalf("bad or repeated pairing %v", m)
			}
			delete(expected, m)
			line := row[10]
			if !strings.HasPrefix(line, all[id].line) {
				t.Fatal("wrong opening")
			}
			if mode == "d2" {
				d2[id] = line
			}
			if mode == "extended" && !strings.HasPrefix(line, d2[id]) {
				t.Fatal("broken continuation")
			}
			var g rules.Game
			if mode == "d3" {
				g = stats.replay(t, id, line)
			} else {
				g = replayLine(line)
			}
			n := len(strings.Fields(line))
			end := g.End
			if end == "" && n == cap {
				end = "limit"
			}
			if n > cap || end == "" || end != row[4] || string(g.Winner) != row[3] || strconv.Itoa(n) != row[5] {
				t.Fatalf("bad record %s %d", mode, i+2)
			}
		}
		if len(expected) != 0 {
			t.Fatalf("missing %d games", len(expected))
		}
		t.Logf("%s: %d legal histories", mode, len(data)-1)
		if n := len(stats.lengths); n > 0 {
			slices.Sort(stats.lengths)
			t.Logf("%s: %d computer turns, repetition list lengths middle %d/%d, p90 %d, max %d, %d games with Tuichu, %d ending in escape, %d immediately", mode, n, stats.lengths[(n-1)/2], stats.lengths[n/2], stats.lengths[9*n/10], stats.lengths[n-1], stats.double, stats.escapes, stats.immediate)
		}
	}
}

func TestArticleExample(t *testing.T) {
	t.Run("escape announcement", checkEscape)
	t.Run("third move", checkThirdMove)
	first := replayLine("E4F4")
	reply := replayLine("E4F4 A4E4")
	if -evaluate(first.Position, 1) != 18 || len(first.LegalMoves()) != 79 || evaluate(reply.Position, 2) != -240 || !slices.Equal(reply.Captures, []string{"E3"}) {
		t.Fatal("opening example changed")
	}
	for _, seq := range []string{"D5D6 F1F3", "F5F4 D9D7"} {
		start := replayLine(seq)
		pick := fixed(start, 3)
		t.Logf("%s, depth three chooses %v", seq, pick)
		for _, move := range start.LegalMoves() {
			if (move.From != "C5" && move.From != "G5") || (move.To[1] != '4' && move.To[1] != '6') {
				continue
			}
			s := search{ctx: t.Context()}
			score, err := s.negamax(after(start, move), 2, 1, -win, win)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%v has score %d", move, -score)
		}
	}
	line := "E7G7 E2C2 D5D3 D9D5 D3D4 D1D3 E6B6 I6E6 F5F3 F9F5"
	g := replayLine(line)
	for i := range 9 {
		t.Logf("%d %s", i+1, g.Board[9*i:9*i+9])
	}
	for _, suffix := range []string{"E4D4 I4E4", "F3F4 F1F3 G7E7 C2C6 E4E3 C6E6 E5E4 D3D4 E4G4 E1F1 G4G1"} {
		next := replayLine(line + " " + suffix)
		t.Logf("%s %s %s", suffix, next.End, next.Winner)
	}
}

// The two routes in the early draft leave identical boards. Only the first
// announced C1 before the attacker stepped away.
func checkEscape(t *testing.T) {
	const prefix = "E4F4 B5B3 E5E4 H5H3 E4C4 "
	announced := replayLine(prefix + "E2B2 C4C3 B2D2")
	blocked := replayLine(prefix + "E2C2 C4C3 C2D2")
	if announced.Board != blocked.Board || announced.Turn != blocked.Turn {
		t.Fatal("expected identical positions")
	}
	exit := rules.Move{From: "C3", To: "C1"}
	if after(announced, exit).End != "escape" || slices.Contains(blocked.LegalMoves(), exit) {
		t.Fatal("escape must have been announced")
	}
	fork := after(blocked, rules.Move{From: "C3", To: "C2"})
	if fork.Warning != "Tuichu" || !slices.Equal(fork.Targets, []string{"C1", "A2"}) {
		t.Fatal("expected two escape routes")
	}
	var onlyUp, onlyLeft, both int
	for _, reply := range fork.LegalMoves() {
		next := after(fork, reply)
		wins := func(square string) bool {
			end, err := next.Apply(rules.Move{From: "C2", To: square})
			return err == nil && end.End == "escape" && end.Winner == rules.Defenders
		}
		up, left := wins("C1"), wins("A2")
		switch {
		case up && left:
			both++
		case up:
			onlyUp++
		case left:
			onlyLeft++
		default:
			t.Fatalf("unexpected defense %v", reply)
		}
	}
	if onlyUp != 2 || onlyLeft != 1 || both != 66 {
		t.Fatalf("only up %d, only left %d, both %d", onlyUp, onlyLeft, both)
	}
}

func checkThirdMove(t *testing.T) {
	for _, opening := range []string{"E3G3", "E3F3"} {
		g := replayLine(opening + " E2E3 D5D3")
		if slices.Contains(g.Captures, "E3") != (opening == "E3F3") {
			t.Fatalf("unexpected capture after %s: %v", opening, g.Captures)
		}
	}
}
