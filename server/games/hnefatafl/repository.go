package hnefatafl

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"jst_dev/server/games/hnefatafl/ai"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/internal/roomspace"
	"jst_dev/server/projection"
)

var stream = roomspace.Name("GAMES_HNEFATAFL")
var subject = roomspace.Subject("game.hnefatafl.")

// This seat is outside both the member and browser identity namespaces.
const computer = "computer/hnefatafl"

const (
	reported     = "GameReported"
	terminated   = "GameTerminated"
	linksRevoked = "LinksRevoked"
	created      = "GameCreated"
	watched      = "SpectatorAdmitted"
	invited      = "MemberInvited"
	dismissed    = "InvitationDismissed"
	joined       = "PlayerJoined"
	moved        = "MoveAccepted"
	offered      = "RematchOffered"
	closed       = "RematchClosed"
	restarted    = "RematchStarted"
	configured   = "ComputerConfigured"
	branched     = "BranchStarted"
)

// Private events never cross the WebSocket bridge. Previous is a stream
// sequence, independent of the public, zero-based game move number.
type event struct {
	GuestHost    bool `json:",omitempty"`
	Challenge    bool `json:",omitempty"`
	Kind         string
	Previous     uint64
	Player       string
	Computer     bool            `json:",omitempty"`
	Name         string          `json:",omitempty"`
	Invitation   *api.Invitation `json:",omitempty"`
	NotifyUserID string          `json:",omitempty"`
	Side         rules.Side      `json:",omitempty"`
	InviteHash   string          `json:",omitempty"`
	WatchHash    string          `json:",omitempty"`
	CommandID    string          `json:",omitempty"`
	Frame        *rules.Frame    `json:",omitempty"`
	Settings     *ai.Settings    `json:",omitempty"`
	Report       *ai.Report      `json:",omitempty"`
	Fork         *fork           `json:",omitempty"`
}

// The server supplies the exact prefix once, so recovery and archived
// replay never have to recursively fetch a chain of parent rounds.
type fork struct {
	Source  int
	History []rules.Frame
	Reports []ai.Report `json:",omitempty"`
}

func (e event) Base() uint64 { return e.Previous }

// Seat changes are folded identically for the board and the private game list.
type seats struct {
	Creation               event
	Opponent, OpponentName string
	Invitation             *api.Invitation
	InviteVersion          int
	Lines                  []api.Line
}

func (s *seats) change(e event) {
	switch e.Kind {
	case created:
		s.Creation = e
		s.Creation.Invitation = nil
		if e.Computer {
			s.Opponent, s.OpponentName = computer, "Computer"
			s.Lines = []api.Line{{Number: 1}}
		}
	case restarted:
		if s.Creation.Computer {
			number := 0
			for _, l := range s.Lines {
				number = max(number, l.Number)
			}
			s.Lines = append(slices.Clip(s.Lines), api.Line{Number: number + 1, Swapped: !s.Lines[len(s.Lines)-1].Swapped})
		}
	case branched:
		line := s.Lines[e.Fork.Source-1]
		line.Parent, line.Ply = e.Fork.Source, len(e.Fork.History)-1
		for _, l := range s.Lines {
			if l.Number == line.Number {
				line.Branch = max(line.Branch, l.Branch)
			}
		}
		line.Branch++
		s.Lines = append(slices.Clip(s.Lines), line)
	case joined:
		s.Opponent, s.OpponentName = e.Player, e.Name
		s.Invitation = nil
	case linksRevoked:
		s.Creation.WatchHash, s.Creation.InviteHash = "", ""
		s.Invitation = nil
	case dismissed, terminated:
		s.Invitation = nil
	}
	if e.Invitation != nil {
		s.Invitation = e.Invitation
		s.InviteVersion++
	}
}

func (s seats) player(req api.Request) string {
	// An addressed invitation takes precedence over an old guest cookie
	// when two different members use the same device.
	if s.Invitation != nil && s.Invitation.ID == req.UserID {
		return req.Principal
	}
	for _, player := range []string{req.Principal, req.Browser, req.Legacy} {
		if player != "" && (player == s.Creation.Player || player == s.Opponent) {
			return player
		}
	}
	return req.Principal
}

func (s seats) opponent(player string) string {
	if player == s.Creation.Player {
		return s.OpponentName
	}
	return s.Creation.Name
}

// Only the active board history stays in memory. Finished holds the last
// sequence before each rematch or fork for independent archive reads.
type room struct {
	Reported, Terminated bool
	NotifyUsers          map[string]string
	Spectators           map[string]bool
	seats
	History                []rules.Frame
	Reports                []ai.Report
	Settings, TurnSettings ai.Settings
	SettingsVersion        int
	Commands               map[string]int
	Finished               []uint64
	OfferedBy, DeclinedFor string
	RematchVersion         int
}

func (r room) round() int { return len(r.Finished) + 1 }

func roomBytes(r room) int {
	return 1024 + len(r.Spectators)*96 + len(r.History)*640 + len(r.Finished)*8 + len(r.Lines)*48 + len(r.Reports)*128
}

func apply(item projection.Item[room], e event) (room, error) {
	r := item.State
	switch e.Kind {
	case created:
		if item.Version != 0 || e.Frame == nil || e.Computer && (e.GuestHost || e.Challenge || e.Invitation != nil || e.InviteHash != "") {
			return room{}, errors.New("bad creation event")
		}
		if e.Computer {
			r.Settings = ai.Default()
			if e.Settings != nil {
				r.Settings = *e.Settings
			}
		}
		r.Commands = make(map[string]int)
		r.History = append(slices.Clip(r.History), *e.Frame)
	case reported:
		r.Reported = true
	case terminated:
		r.Terminated = true
	case watched:
		if e.Player == "" || r.Creation.WatchHash == "" {
			return room{}, errors.New("bad spectator admission")
		}
		r.Spectators = maps.Clone(r.Spectators)
		if r.Spectators == nil {
			r.Spectators = map[string]bool{}
		}
		r.Spectators[e.Player] = true
	case linksRevoked:
		r.Spectators = nil
	case invited, dismissed:
		// Applied with the other seat changes below.
	case joined:
		if item.Version == 0 || r.Opponent != "" {
			return room{}, errors.New("bad join event")
		}
	case moved:
		if r.Opponent == "" || e.Frame == nil {
			return room{}, errors.New("bad move event")
		}
		if e.Report != nil {
			if e.Player != computer || e.Report.Ply != len(r.History) {
				return room{}, errors.New("bad computer report")
			}
			r.Reports = append(slices.Clip(r.Reports), *e.Report)
		}
		r.Commands = maps.Clone(r.Commands)
		r.Commands[e.CommandID] = len(r.History) - 1
		r.History = append(slices.Clip(r.History), *e.Frame)
	case configured:
		if !r.Creation.Computer || e.Settings == nil || !e.Settings.Valid() {
			return room{}, errors.New("bad computer settings")
		}
		r.Settings = *e.Settings
		r.SettingsVersion++
	case branched:
		if !r.Creation.Computer || e.Fork == nil || e.Fork.Source < 1 || e.Fork.Source > r.round() || len(e.Fork.History) == 0 {
			return room{}, errors.New("bad branch")
		}
		r.startRound(item.Version, e.Fork.History, e.Fork.Reports)
	case offered:
		if !r.canRematch(e.Player) || r.OfferedBy != "" {
			return room{}, errors.New("bad rematch offer")
		}
		r.OfferedBy, r.DeclinedFor = e.Player, ""
		r.RematchVersion++
	case closed:
		if !r.canRematch(e.Player) || r.OfferedBy == "" {
			return room{}, errors.New("bad rematch withdrawal")
		}
		if r.OfferedBy != e.Player {
			r.DeclinedFor = r.OfferedBy
		}
		r.OfferedBy = ""
		r.RematchVersion++
	case restarted:
		if !r.canRematch(e.Player) || r.OfferedBy == "" || e.Player == r.OfferedBy || e.Frame == nil {
			return room{}, errors.New("bad rematch acceptance")
		}
		// Commit both seats and the new opening in one room event.
		r.startRound(item.Version, []rules.Frame{*e.Frame}, nil)
	default:
		return room{}, fmt.Errorf("unknown event %q", e.Kind)
	}
	r.seats.change(e)
	// A change during a search applies to the next turn, including on redelivery.
	if e.Frame != nil || e.Kind == branched {
		r.TurnSettings = r.Settings
	}
	if e.NotifyUserID != "" && r.NotifyUsers[e.Player] == "" {
		r.NotifyUsers = maps.Clone(r.NotifyUsers)
		if r.NotifyUsers == nil {
			r.NotifyUsers = make(map[string]string, 2)
		}
		r.NotifyUsers[e.Player] = e.NotifyUserID
	}
	return r, nil
}

func (r *room) startRound(previous uint64, history []rules.Frame, reports []ai.Report) {
	r.Finished = append(slices.Clip(r.Finished), previous)
	r.History, r.Reports = history, reports
	r.Commands = make(map[string]int)
	r.OfferedBy, r.DeclinedFor, r.RematchVersion = "", "", 0
}
