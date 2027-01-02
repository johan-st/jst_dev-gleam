// Package rules implements the deterministic Grid simulation. All quantities
// are integers. One power cycle is 50 fixed steps and one energy is 100 units.
package rules

import (
	"errors"
	"slices"
)

const (
	Width     = 960
	Height    = 720
	Cycle     = 50
	DotEnergy = 10 // one tenth of a unit
	MaxNodes  = 48
	MaxLines  = 96
	Storage   = 200
	Playing   = -1
	Draw      = 2
)

// Node is a core (IDs 0 and 1) or a junction. IDs survive captures.
type Node struct {
	ID, Side, X, Y, Level, Charge int
	Device                        string
	Build, Damage, HitAt, BlockAt int
	// Last second of incoming capacitor energy in hundredths. A device
	// can spend each delivery immediately regardless of the displayed rate.
	Intake [10]int
	// Unused thirds of a hundredth, carried across interceptions.
	ZapCredit int
	// Actual power absorbed by this shield, per cycle like line flow.
	Absorbed int
	Blocked  [10]int
}

// A completed line has one slot per rating. Work closes every slot.
// History counts actual deliveries and shield losses in half-second bins.
type Line struct {
	A, B, Rating    int
	Flow, Used      int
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
	// Upgrade is unpaid work in hundredths. Carry holds only sub-dot
	// generation. Cursor rotates the next claim on a shared feeder.
	Upgrade, Carry [2]int
	Cursor         [2][2]int
	Dots           []Dot
	Shots          []Shot
	NextID         int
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
	if s.Upgrade[side] > 0 {
		return errors.New("Your core is upgrading.")
	}
	from := s.node(c.From)
	if from == nil || from.Side != side || s.pending(c.From) {
		return errors.New("Choose an active friendly node.")
	}
	if c.Action == "switch" {
		l := s.line(c.From, c.To)
		if l == nil || l.Rating == 0 || l.Cost > 0 || s.node(c.To).Side != side {
			return errors.New("Only a completed supply line can switch.")
		}
		l.Off = !l.Off
		s.closeLine(l)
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
		s.Upgrade[side] = from.Level * 400
		return nil
	}
	if c.Action != "build" && c.Action != Shooter && c.Action != Shield {
		return errors.New("Unknown order.")
	}
	net.addCharge(s, side)
	if !net.reachable()[from.ID] {
		return errors.New("No power can reach the source.")
	}
	if c.Action == Shooter || c.Action == Shield {
		if from.ID < 2 || from.Device != "" {
			return errors.New("Choose an unmodified junction.")
		}
		// Charge already on its way pays the installation once on arrival.
		for i := range s.Dots {
			d := &s.Dots[i]
			if d.Job == capacitor && d.Path[len(d.Path)-1] == from.ID {
				d.Job = from.ID
			}
		}
		from.Device = c.Action
		from.Build = ShooterCost
		if c.Action == Shield {
			from.Build = ShieldCost
		}
		return nil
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
	if to.Side != side {
		return errors.New("Conduits only connect friendly nodes. Upgrade a junction to a shooter.")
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
		s.closeLine(l)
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
// head start when lines finish, cores restart or opposing shots fire.
func (s *State) Step() {
	if s.Winner != Playing {
		return
	}
	s.Tick++
	nets := s.networks(100 / Cycle)
	s.transport(&nets)
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.Cost > 0 && l.Left == 0 {
			l.Rating = max(1, l.Rating*2)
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

func (s *State) capture(id, side int) {
	n := s.node(id)
	if n == nil {
		return
	}
	*n = Node{ID: id, Side: side, X: n.X, Y: n.Y}
	var orphan [MaxNodes]bool
	s.Lines = slices.DeleteFunc(s.Lines, func(l Line) bool {
		if l.A != id && l.B != id {
			return false
		}
		if l.Junction && l.From == id {
			orphan[l.B] = true
		}
		return true
	})
	s.Nodes = slices.DeleteFunc(s.Nodes, func(n Node) bool { return orphan[n.ID] })
	s.Dots = slices.DeleteFunc(s.Dots, func(d Dot) bool { return slices.Contains(d.Path, id) })
}
