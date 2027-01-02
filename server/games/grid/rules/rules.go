// Package rules implements the deterministic Grid simulation. All quantities
// are integers. One power cycle is 50 fixed steps and one energy is 100 units.
package rules

import (
	"errors"
	"slices"
)

const (
	Width       = 960
	Height      = 720
	Cycle       = 50
	UpgradeTime = 80
	Limit       = 3000
	MaxNodes    = 48
	MaxLines    = 96
	Storage     = 200
	Playing     = -1
	Draw        = 2
)

// Node is a core (IDs 0 and 1) or a junction. IDs survive captures.
type Node struct {
	ID, Side, X, Y, Level, Charge int
}

// Line carries its original capacity during a widening project.
type Line struct {
	A, B, Rating     int
	Flow             int
	Off              bool
	From, Cost, Left int
	Junction         bool
}

// Pulse commits one channel for a full cycle. Its target cannot be changed.
type Pulse struct {
	From, To, Start, Hit, Cost int
}

// State is the complete checkpoint. Slice order is part of the rules.
type State struct {
	Tick, Winner int
	Nodes        []Node
	Lines        []Line
	Offline      [2]int
	Pulses       [2]Pulse
	NextID       int
}

// Command contains only an intention. The worker assigns the seat and time.
type Command struct {
	Action         string
	From, To, X, Y int
	Seq            int
}

// New gives the two players identical starting positions.
func New() State {
	return State{Winner: Playing, NextID: 2, Nodes: []Node{
		{ID: 0, Side: 0, X: 114, Y: 360, Level: 1},
		{ID: 1, Side: 1, X: 846, Y: 360, Level: 1},
	}, Lines: []Line{}}
}

// Clone isolates a state for replay and checkpointing.
func (s State) Clone() State {
	s.Nodes = slices.Clone(s.Nodes)
	s.Lines = slices.Clone(s.Lines)
	return s
}

func (s *State) node(id int) *Node {
	for i := range s.Nodes {
		if s.Nodes[i].ID == id {
			return &s.Nodes[i]
		}
	}
	return nil
}

func (s *State) line(a, b int) *Line {
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.A == a && l.B == b || l.A == b && l.B == a {
			return l
		}
	}
	return nil
}

func (s *State) pending(id int) bool {
	for _, l := range s.Lines {
		if l.Junction && l.B == id {
			return true
		}
	}
	return false
}

func dist2(a, b Node) int {
	x, y := a.X-b.X, a.Y-b.Y
	return x*x + y*y
}

// Round the distance once after multiplying by the number of new lanes.
func price(a, b Node, lanes int) int {
	d := dist2(a, b) * lanes * lanes
	lo, hi := 0, (Width+Height)*lanes
	for lo+1 < hi {
		m := (lo + hi) / 2
		if m*m <= d {
			lo = m
		} else {
			hi = m
		}
	}
	if d-lo*lo > lo {
		return hi
	}
	return lo
}

// Apply validates a command against the current authoritative board.
// Invalid commands leave the match unchanged.
func (s *State) Apply(side int, c Command) error {
	if side < 0 || side > 1 || s.Winner != Playing {
		return errors.New("Match finished.")
	}
	if c.Action == "resign" {
		s.Winner = 1 - side
		return nil
	}
	if s.Offline[side] > s.Tick {
		return errors.New("Your core is upgrading.")
	}
	if s.Pulses[side].Hit > s.Tick {
		return errors.New("An overload is in flight.")
	}
	from := s.node(c.From)
	if from == nil || from.Side != side || s.pending(c.From) {
		return errors.New("Choose an active friendly node.")
	}
	if c.Action == "switch" {
		l := s.line(c.From, c.To)
		if l == nil || l.Rating == 0 || s.node(c.To).Side != side {
			return errors.New("Only a completed supply line can switch.")
		}
		l.Off = !l.Off
		return nil
	}
	grids := s.networks(100)
	net := &grids[side]
	if c.Action == "upgrade" {
		if c.From != side || from.Level >= 5 {
			return errors.New("Only a core below level 5 can upgrade.")
		}
		if net.connected(s, side) < from.Level {
			return errors.New("Connect another junction first.")
		}
		s.Offline[side] = s.Tick + UpgradeTime
		return nil
	}
	if c.Action == "overload" {
		victim := s.node(c.To)
		if victim == nil || victim.Side == side || s.pending(c.To) {
			return errors.New("Choose an enemy target.")
		}
		cost := defense(s, &grids[1-side], victim) + 100
		net.addCharge(s, side, 100)
		if net.draw(c.To, cost) != cost {
			return errors.New("Insufficient flow. Widen your route or wait for charge.")
		}
		// Commit only after the full cost can be delivered.
		net.saveCharge(s, side)
		launch := -1
		for _, l := range s.Lines {
			if l.A == c.To && net.flow[l.B][l.A] > 0 {
				launch = l.B
				break
			}
			if l.B == c.To && net.flow[l.A][l.B] > 0 {
				launch = l.A
				break
			}
		}
		s.Pulses[side] = Pulse{launch, c.To, s.Tick, s.Tick + Cycle, cost}
		return nil
	}
	if c.Action != "build" {
		return errors.New("Unknown order.")
	}
	net.addCharge(s, side, 100)
	if !net.reachable()[from.ID] {
		return errors.New("No power can reach the source.")
	}
	if c.To == -1 {
		if len(s.Lines) >= MaxLines || s.NextID >= MaxNodes {
			return errors.New("The field is full.")
		}
		if c.X < 52 || c.Y < 52 || c.X > Width-52 || c.Y > Height-52 {
			return errors.New("Drop inside the field.")
		}
		n := Node{ID: s.NextID, Side: side, X: c.X, Y: c.Y}
		for _, other := range s.Nodes {
			if dist2(n, other) < 108*108 {
				return errors.New("Leave more space between nodes.")
			}
		}
		cost := price(*from, n, 1) + 100
		s.Lines = append(s.Lines, Line{A: from.ID, B: n.ID, From: from.ID, Cost: cost, Left: cost, Junction: true})
		s.Nodes = append(s.Nodes, n)
		s.NextID++
		return nil
	}
	to := s.node(c.To)
	if to == nil || from == to || s.pending(c.To) {
		return errors.New("Select a different, completed node.")
	}
	if to.Side != side && from.ID == side {
		return errors.New("Start attacks at a junction.")
	}
	l := s.line(from.ID, to.ID)
	if l != nil {
		if l.Left > 0 {
			return errors.New("Work is underway on this line.")
		}
		if l.Rating >= 32 {
			return errors.New("Maximum conduit capacity reached.")
		}
		l.Cost = price(*from, *to, l.Rating)
		l.Left, l.From = l.Cost, from.ID
		return nil
	}
	if len(s.Lines) >= MaxLines {
		return errors.New("The field is full.")
	}
	cost := price(*from, *to, 1)
	s.Lines = append(s.Lines, Line{A: from.ID, B: to.ID, From: from.ID, Cost: cost, Left: cost})
	return nil
}

// Step resolves both networks from the same boundary. Neither side gets a
// head start when lines finish, cores restart or opposing pulses arrive.
func (s *State) Step() {
	if s.Winner != Playing {
		return
	}
	nets := s.networks(100 / Cycle)
	for i := range s.Lines {
		s.Lines[i].Flow = 0
	}
	for side := 0; side < 2; side++ {
		if s.Offline[side] <= s.Tick && s.Pulses[side].Hit <= s.Tick {
			s.work(side, &nets[side])
		}
	}
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.Cost > 0 && l.Left == 0 {
			l.Rating = max(1, l.Rating*2)
			l.Cost = 0
			l.Junction = false
		}
	}
	s.Tick++
	wins := [2]bool{}
	for side := range 2 {
		if s.Offline[side] == s.Tick {
			s.node(side).Level++
			s.Offline[side] = 0
		}
		shot := s.Pulses[side]
		if shot.Hit != s.Tick {
			continue
		}
		s.Pulses[side] = Pulse{}
		if shot.To < 2 {
			wins[side] = true
		} else {
			s.capture(shot.To, side)
		}
	}
	switch {
	case wins[0] && wins[1]:
		s.Winner = Draw
	case wins[0]:
		s.Winner = 0
	case wins[1]:
		s.Winner = 1
	case s.Tick >= Limit:
		s.Winner = Draw
	}
}

func (s *State) capture(id, side int) {
	n := s.node(id)
	if n == nil {
		return
	}
	n.Side = side
	n.Charge = 0
	var orphan [MaxNodes]bool
	s.Lines = slices.DeleteFunc(s.Lines, func(l Line) bool {
		if l.A != id && l.B != id {
			return false
		}
		if l.Junction && l.From == id {
			orphan[l.B] = true
		}
		return l.Rating == 0 || s.node(l.A).Side != side || s.node(l.B).Side != side
	})
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.A == id || l.B == id {
			l.Cost = 0
			l.Left = 0
			l.Off = false
		}
	}
	s.Nodes = slices.DeleteFunc(s.Nodes, func(n Node) bool { return orphan[n.ID] })
}
