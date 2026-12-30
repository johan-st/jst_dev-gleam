package hnefatafl

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/projection"
)

const subject = "game.hnefatafl."
const (
	reported     = "GameReported"
	terminated   = "GameTerminated"
	linksRevoked = "LinksRevoked"
	created      = "GameCreated"
	joined       = "PlayerJoined"
	moved        = "MoveAccepted"
	offered      = "RematchOffered"
	closed       = "RematchClosed"
	restarted    = "RematchStarted"
)

// Private events never cross the WebSocket bridge. Previous is a stream
// sequence, independent of the public, zero-based game move number.
type event struct {
	Kind         string
	Previous     uint64
	Player       string
	NotifyUserID string       `json:",omitempty"`
	Side         rules.Side   `json:",omitempty"`
	InviteHash   string       `json:",omitempty"`
	WatchHash    string       `json:",omitempty"`
	CommandID    string       `json:",omitempty"`
	Frame        *rules.Frame `json:",omitempty"`
}

func (e event) Base() uint64 { return e.Previous }

// Only the current round stays in memory. Finished holds the last sequence
// before each rematch, so a replay can read exactly one earlier round.
type room struct {
	Reported, Terminated   bool
	NotifyUsers            map[string]string
	Creation               event
	Opponent               string
	History                []rules.Frame
	Commands               map[string]int
	Finished               []uint64
	OfferedBy, DeclinedFor string
	RematchVersion         int
}

func (r room) round() int { return len(r.Finished) + 1 }

func roomBytes(r room) int {
	return 1024 + len(r.History)*640 + len(r.Finished)*8
}

func apply(item projection.Item[room], e event) (room, error) {
	r := item.State
	switch e.Kind {
	case created:
		if item.Version != 0 || e.Frame == nil {
			return room{}, errors.New("bad creation event")
		}
		r.Creation = e
		r.Commands = make(map[string]int)
		r.History = append(slices.Clip(r.History), *e.Frame)
	case reported:
		r.Reported = true
	case terminated:
		r.Terminated = true
	case linksRevoked:
		r.Creation.WatchHash, r.Creation.InviteHash = "", ""
	case joined:
		if item.Version == 0 || r.Opponent != "" {
			return room{}, errors.New("bad join event")
		}
		r.Opponent = e.Player
	case moved:
		if r.Opponent == "" || e.Frame == nil {
			return room{}, errors.New("bad move event")
		}
		r.Commands = maps.Clone(r.Commands)
		r.Commands[e.CommandID] = len(r.History) - 1
		r.History = append(slices.Clip(r.History), *e.Frame)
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
		r.Finished = append(slices.Clip(r.Finished), item.Version)
		r.History = []rules.Frame{*e.Frame}
		r.Commands = make(map[string]int)
		r.OfferedBy, r.DeclinedFor, r.RematchVersion = "", "", 0
	default:
		return room{}, fmt.Errorf("unknown event %q", e.Kind)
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
