// Package rules implements the deterministic Grid simulation. All quantities
// are integers. One power cycle is 50 fixed steps and one energy is 100 units.
package rules

import (
	"errors"
	"slices"
)

const (
	Width  = 960
	Height = 720
	Cycle  = 50
	// StepMillis sets the live pace. Prices and travel stay in simulation ticks.
	StepMillis = 160
	DotEnergy  = 10 // one tenth of a unit
	MaxNodes   = 48
	MaxLines   = 96
	Storage    = 200
	Playing    = -1
	Draw       = 2
)

// Node is a core (IDs 0 and 1) or a junction. Removing a node never renumbers its neighbors.
type Node struct {
	ID, Side, X, Y, Charge int
	// The three balances are independent. Barrier is expressed in
	// intercepted hundredths (three per hundredth of shield charge).
	Attack, Barrier, Bank         int
	Funding                       string
	Build, Damage, HitAt, BlockAt int
	HoldUntil                     int
	// Last ten ticks of actual deliveries in hundredths. A device
	// can spend each delivery immediately regardless of the displayed rate.
	Intake [10]int
	// Work belongs to one target and is spent on the current turn or shot.
	// Aim and Priority store ID+1, so a zero value means automatic.
	Work, Heading, Aim, Priority int

	Mode         bool
	Invest, Goal int
	Boost        int `json:",omitempty"` // unpaid core work for the quoted +4
	Powered      bool
	// Actual power absorbed by this shield, per cycle like line flow.
	Absorbed int
	Blocked  [10]int
	// Keep the previous wire keys during a rolling update. Only checkpoints
	// from the single-device rules carry values in them.
	LegacyDevice string `json:"Device"`
	LegacyDebt   int    `json:"Debt"`
}

// A completed line has one slot per rating. Work closes every slot.
// History counts actual deliveries and shield losses in five-tick bins.
type Line struct {
	A, B, Rating    int
	Flow, Used      int
	Mode            bool
	Invest, Phase   int
	Boost           int // remaining automatic work in hundredths of an energy
	HoldUntil       int
	BoostCost       int `json:",omitempty"` // quoted by Snapshot for an idle line
	Delivered, Lost [10]int
	// Signed power stopped at enemy barriers, in the same units as Flow.
	Stopped, StopX   int
	Off              bool
	From, Cost, Left int
	Junction         bool
}

// Shot records a resolved hit for the renderer. It never schedules damage.
type Shot struct {
	Side, From, To, Tick, Count int
	// World X of the wall that stopped each projectile, zero for a hit.
	Stops [Storage / ShotCost]int
}

// State is the complete checkpoint. Slice order is part of the rules.
type State struct {
	Tick, Winner int
	Nodes        []Node
	Lines        []Line
	// Fraction and Carry preserve fractional generation across ticks.
	Fraction, Carry [2]int
	Cursor          [2][2]int
	Dots            []Dot
	Shots           []Shot
	NextID          int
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
		{ID: 0, Side: 0, X: 114, Y: 360},
		{ID: 1, Side: 1, X: 846, Y: 360},
	}, Lines: []Line{}, Shots: []Shot{}, Dots: []Dot{}}
}

// Clone isolates a state for replay and checkpointing.
func (s State) Clone() State {
	s.Nodes = slices.Clone(s.Nodes)
	s.Lines = slices.Clone(s.Lines)
	s.Shots = slices.Clone(s.Shots)
	s.Dots = slices.Clone(s.Dots)
	for i := range s.Dots {
		s.Dots[i].Path = slices.Clone(s.Dots[i].Path)
	}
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

// Each started ten units of construction costs one dot. Round once
// after adding the lengths of all new lanes, including on diagonals.
func price(a, b Node, lanes int) int {
	return ceilLength(dist2(a, b)*lanes*lanes, DotEnergy) * DotEnergy
}

func ceilLength(squared, step int) int {
	lo, hi := 0, 1
	for hi*hi*step*step < squared {
		hi *= 2
	}
	for lo+1 < hi {
		m := (lo + hi) / 2
		if m*m*step*step >= squared {
			hi = m
		} else {
			lo = m
		}
	}
	return hi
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
	from := s.node(c.From)
	if from == nil || from.Side != side {
		return errors.New("Choose a friendly node.")
	}
	if c.Action == "destroy" {
		if from.ID < 2 {
			return errors.New("A core cannot be dismantled.")
		}
		s.remove(from.ID)
		return nil
	}
	kind := c.Action == Shooter || c.Action == Shield || c.Action == Accumulator
	switch c.Action {
	case "release", "hold_line", "hold_core", "hold_attack", "hold_shield", "hold_storage":
		return s.hold(from, c)
	case "stop":
		if from.Build <= 0 {
			return errors.New("No work to stop.")
		}
		from.Build, from.Funding = 0, ""
		return nil
	}
	if s.pending(c.From) {
		if kind {
			return s.fund(from, c.Action)
		}
		return errors.New("Finish the junction first.")
	}
	switch c.Action {
	case "boost":
		if c.From == c.To {
			if from.ID >= 2 {
				return errors.New("Choose a core or a completed conduit.")
			}
			if err := s.setMode(from, true); err != nil {
				return err
			}
			from.Goal = from.output() + 400
			// Doubling 1 + Invest/600 adds exactly four output.
			from.Boost = from.Invest + 600
			return nil
		}
		return s.setLineMode(s.line(c.From, c.To), from.ID, true, true)
	case "upgrade", "resume":
		if from.ID >= 2 {
			return errors.New("Choose attack, shield or storage.")
		}
		return s.setMode(from, c.Action == "upgrade")
	case "widen", "reopen":
		return s.setLineMode(s.line(c.From, c.To), from.ID, c.Action == "widen", false)
	case "target":
		if from.Attack <= 0 || !from.active() {
			return errors.New("Choose an active shooter.")
		}
		if c.To != -1 && !s.eligible(from, s.node(c.To)) {
			return errors.New("Choose an enemy inside the range circle.")
		}
		from.Priority = c.To + 1
		s.aim(from)
		return nil
	}
	if c.Action == "switch" {
		l := s.line(c.From, c.To)
		if l == nil || l.Rating == 0 || l.Mode || l.Cost > 0 || s.node(c.To).Side != side {
			return errors.New("Only a completed supply line can switch.")
		}
		l.Off = !l.Off
		s.closeLine(l)
		return nil
	}
	grids := s.networks(100)
	net := &grids[side]
	if c.Action != "build" && !kind {
		return errors.New("Unknown order.")
	}
	if !from.active() {
		return errors.New("Stop upgrading first.")
	}
	net.addCharge(s, side)
	if !net.reachable()[from.ID] {
		return errors.New("No power can reach the source.")
	}
	if c.Action != "build" {
		return s.fund(from, c.Action)
	}
	if c.To == -1 {
		id := s.freeID()
		if len(s.Lines) >= MaxLines || id < 0 {
			return errors.New("The field is full.")
		}
		if c.X < 52 || c.Y < 52 || c.X > Width-52 || c.Y > Height-52 {
			return errors.New("Drop inside the field.")
		}
		n := Node{ID: id, Side: side, X: c.X, Y: c.Y}
		for _, other := range s.Nodes {
			if dist2(n, other) < 108*108 {
				return errors.New("Leave more space between nodes.")
			}
		}
		cost := price(*from, n, 1) + 100
		s.Lines = append(s.Lines, Line{A: from.ID, B: n.ID, From: from.ID, Cost: cost, Left: cost, Junction: true})
		s.Nodes = append(s.Nodes, n)
		s.NextID = max(s.NextID, id+1)
		return nil
	}
	to := s.node(c.To)
	if to == nil || from == to || s.pending(c.To) {
		return errors.New("Select a different, completed node.")
	}
	if to.Side != side {
		return errors.New("Conduits only connect friendly nodes.")
	}
	l := s.line(from.ID, to.ID)
	if l != nil {
		return s.setLineMode(l, from.ID, true, false)
	}
	if len(s.Lines) >= MaxLines {
		return errors.New("The field is full.")
	}
	cost := price(*from, *to, 1)
	s.Lines = append(s.Lines, Line{A: from.ID, B: to.ID, From: from.ID, Cost: cost, Left: cost})
	return nil
}

// Step resolves both networks from the same boundary. Neither side gets a
// head start when lines finish, cores restart or opposing shots fire.
func (s *State) Step() {
	if s.Winner != Playing {
		return
	}
	s.Tick++
	s.expireHolds()
	for i := range s.Nodes {
		if s.Nodes[i].Attack > 0 {
			s.aim(&s.Nodes[i])
		}
	}
	nets := s.networks(100 / Cycle)
	s.transport(&nets)
	for i := range s.Lines {
		l := &s.Lines[i]
		if !l.Mode && l.Cost > 0 && l.Left == 0 {
			l.Rating = 1
			l.Cost = 0
			l.Junction = false
		}
	}
	s.combat()
	wins := [2]bool{s.node(1).Damage >= CoreHP, s.node(0).Damage >= CoreHP}
	switch {
	case wins[0] && wins[1]:
		s.Winner = Draw
	case wins[0]:
		s.Winner = 0
	case wins[1]:
		s.Winner = 1
	}
}
