// Package rules implements the Viking Museum 9x9 game. It has no I/O or clock.
package rules

import (
	"errors"
	"iter"
	"slices"
	"strings"
)

// Side identifies the army to move or the winner.
type Side string

const (
	Defenders Side = "defenders"
	Attackers Side = "attackers"
)

// Move uses A1 through I9, with A1 at the upper left.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Position is a complete, replayable board after one turn. Board is row-major.
type Position struct {
	Board   string   `json:"board"`
	Turn    Side     `json:"turn"`
	Targets []string `json:"targets"`
	Winner  Side     `json:"winner"`
	End     string   `json:"end"`
}

// Frame records the transition and its outcome. The initial frame has no move.
type Frame struct {
	Position
	Move
	Captures []string `json:"captures"`
	Warning  string   `json:"warning"`
}

// Game includes the history needed to adjudicate repetition.
type Game struct {
	Frame
	seen *occurrence
}

// Each move shares immutable history with its parent and sibling variations.
// Once a piece is captured, no earlier board can occur again.
type occurrence struct {
	key
	previous *occurrence
}

type key struct {
	board   string
	turn    Side
	targets string
}

func (p Position) key() key {
	return key{p.Board, p.Turn, strings.Join(p.Targets, "")}
}

func (g *Game) record(f Frame) {
	if len(f.Captures) > 0 {
		g.seen = nil
	}
	g.Frame = f
	g.seen = &occurrence{key: f.key(), previous: g.seen}
}

func (o *occurrence) repeated() bool {
	count := 1
	for prev := o.previous; prev != nil; prev = prev.previous {
		if prev.key == o.key {
			count++
			if count == 3 {
				return true
			}
		}
	}
	return false
}

// New starts a game with the defenders to move.
func New() Game {
	start := Position{
		Board: "...AAA..." +
			"....A...." +
			"....D...." +
			"A...D...A" +
			"AADDKDDAA" +
			"A...D...A" +
			"....D...." +
			"....A...." +
			"...AAA...",
		Turn:    Defenders,
		Targets: []string{},
	}
	return Restore([]Frame{{Position: start, Captures: []string{}}})
}

// Restore rebuilds repetition history from a nonempty sequence starting at move zero.
func Restore(history []Frame) Game {
	var g Game
	for _, f := range history {
		g.record(f)
	}
	return g
}

type square struct{ x, y int }

func parse(s string) square {
	if len(s) != 2 {
		return square{-1, -1}
	}
	return square{int(s[0]) - 'A', int(s[1]) - '1'}
}

func (s square) valid() bool         { return s.x >= 0 && s.x < 9 && s.y >= 0 && s.y < 9 }
func (s square) index() int          { return s.y*9 + s.x }
func (s square) name() string        { return squareNames[s.index()] }
func (s square) add(d square) square { return square{s.x + d.x, s.y + d.y} }

var squareNames = func() [81]string {
	var names [81]string
	for i := range names {
		names[i] = string([]byte{byte('A' + i%9), byte('1' + i/9)})
	}
	return names
}()

var directions = [...]square{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}
var throne = square{4, 4}

// Each camp has a distinct identifier even after it empties.
func (s square) camp() int {
	switch {
	case s.y == 0 && s.x >= 3 && s.x <= 5 || s == (square{4, 1}):
		return 1
	case s.x == 8 && s.y >= 3 && s.y <= 5 || s == (square{7, 4}):
		return 2
	case s.y == 8 && s.x >= 3 && s.x <= 5 || s == (square{4, 7}):
		return 3
	case s.x == 0 && s.y >= 3 && s.y <= 5 || s == (square{1, 4}):
		return 4
	}
	return 0
}

func (s square) edge() bool { return s.x == 0 || s.x == 8 || s.y == 0 || s.y == 8 }

func side(piece byte) Side {
	switch piece {
	case 'K', 'D':
		return Defenders
	case 'A':
		return Attackers
	}
	return ""
}

// destinations walks unobstructed rays. Announcements examine the same rays
// without requiring an earlier announcement or checking whose turn is next.
func (p Position) destinations(from square, announcing bool) iter.Seq[square] {
	return func(yield func(square) bool) {
		piece := p.Board[from.index()]
		for _, d := range directions {
			camp := from.camp()
			for to := from.add(d); to.valid(); to = to.add(d) {
				if p.Board[to.index()] != '.' || to == throne {
					break
				}
				nextCamp := to.camp()
				if nextCamp != 0 && (piece != 'A' || nextCamp != camp) {
					break
				}
				camp = nextCamp
				if piece == 'K' && to.edge() && !announcing && !slices.Contains(p.Targets, to.name()) {
					continue
				}
				if !yield(to) {
					return
				}
			}
		}
	}
}

// LegalMoves lists exactly the moves accepted by Apply.
func (p Position) LegalMoves() []Move {
	return p.AppendLegalMoves([]Move{})
}

// AppendLegalMoves allows callers exploring variations to reuse a move buffer.
func (p Position) AppendLegalMoves(moves []Move) []Move {
	if p.End != "" {
		return moves
	}
	for i := range len(p.Board) {
		if side(p.Board[i]) != p.Turn {
			continue
		}
		from := square{i % 9, i / 9}
		for to := range p.destinations(from, false) {
			moves = append(moves, Move{from.name(), to.name()})
		}
	}
	return moves
}

func (p Position) canMove(from, to square) bool {
	for dest := range p.destinations(from, false) {
		if dest == to {
			return true
		}
	}
	return false
}

func (p Position) hasLegalMove() bool {
	for i := range len(p.Board) {
		if side(p.Board[i]) == p.Turn {
			for range p.destinations(square{i % 9, i / 9}, false) {
				return true
			}
		}
	}
	return false
}

func captures(board []byte, to square, mover Side) []string {
	taken := []string{}
	for _, d := range directions {
		middle := to.add(d)
		far := middle.add(d)
		if !far.valid() {
			continue
		}
		piece := board[middle.index()]
		if piece != 'K' && piece != '.' && side(piece) != mover && side(board[far.index()]) == mover {
			taken = append(taken, middle.name())
		}
	}
	for _, name := range taken {
		board[parse(name).index()] = '.'
	}
	return taken
}

func (p Position) blockedSides(king square) int {
	blocked := 0
	for _, d := range directions {
		s := king.add(d)
		if !s.valid() {
			continue
		}
		piece := p.Board[s.index()]
		if piece == 'A' || piece == '.' && (s == throne || s.camp() != 0) {
			blocked++
		}
	}
	return blocked
}

// KingOptions counts legal king destinations, the subset that are escapes,
// and sides blocked by attackers or hostile squares, regardless of turn.
func (p Position) KingOptions() (moves, escapes, blocked int) {
	i := strings.IndexByte(p.Board, 'K')
	if i < 0 || p.End != "" {
		return 0, 0, 0
	}
	king := square{i % 9, i / 9}
	for to := range p.destinations(king, false) {
		moves++
		if to.edge() {
			escapes++
		}
	}
	return moves, escapes, p.blockedSides(king)
}

func (f *Frame) announce(king square) {
	f.Targets = []string{}
	for to := range f.destinations(king, true) {
		if to.edge() {
			f.Targets = append(f.Targets, to.name())
		}
	}
	if len(f.Targets) == 1 {
		f.Warning = "Raichi"
	}
	if len(f.Targets) >= 2 {
		f.Warning = "Tuichu"
	}
}

// Apply validates before moving and leaves the original game unchanged.
func (g Game) Apply(move Move) (Game, error) {
	if g.End != "" {
		return g, errors.New("game over")
	}
	from, to := parse(move.From), parse(move.To)
	if !from.valid() || !to.valid() {
		return g, errors.New("invalid square")
	}
	piece := g.Board[from.index()]
	if side(piece) != g.Turn || !g.canMove(from, to) {
		return g, errors.New("illegal move")
	}
	board := []byte(g.Board)
	board[from.index()], board[to.index()] = '.', piece
	f := Frame{Position: g.Position, Move: move, Captures: captures(board, to, g.Turn)}
	f.Board = string(board)
	i := strings.IndexByte(f.Board, 'K')
	king := square{i % 9, i / 9}
	switch {
	case piece == 'K' && to.edge():
		f.End, f.Winner = "escape", Defenders
	case g.Turn == Attackers && f.blockedSides(king) == 4:
		f.End, f.Winner = "enclosure", Attackers
	case g.Turn == Defenders:
		f.announce(king)
		f.Turn = Attackers
	default:
		f.Turn = Defenders
	}
	next := g
	next.record(f)
	if next.End == "" {
		if !f.hasLegalMove() {
			next.End, next.Winner = "no_legal_moves", g.Turn
		} else if next.seen.repeated() {
			next.End = "repetition"
		}
	}
	return next, nil
}
