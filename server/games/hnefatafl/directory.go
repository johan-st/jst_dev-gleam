package hnefatafl

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/projection"
)

// Summary is safe for one player or invitee. No board, account ID or link.
type Summary struct {
	ID            string     `json:"id"`
	Role          rules.Side `json:"role"`
	Status        string     `json:"status"`
	Other         string     `json:"other"`
	Round         int        `json:"round"`
	Branch        int        `json:"branch,omitempty"`
	InviteVersion int        `json:"invite_version"`
	sequence      uint64
}

type listing struct {
	seats
	round         int
	turn, winner  rules.Side
	ended, closed bool
	offer         string
	sequence      uint64
}

func (l listing) summary(id, userID string) (Summary, bool) {
	if userID == "" || l.closed || l.sequence == 0 {
		return Summary{}, false
	}
	// A browser proof can resume a specific guest room, never list rooms.
	player := api.Member(userID)
	row := Summary{ID: id, Role: l.role(player, l.round), Round: l.round, sequence: l.sequence}
	if l.Creation.Computer {
		line := l.Lines[l.round-1]
		row.Round, row.Branch = line.Number, line.Branch
	}
	if row.Role == "" {
		if l.Invitation == nil || l.Invitation.ID != userID {
			return Summary{}, false
		}
		row.Status, row.Other, row.InviteVersion = "invitation", l.Invitation.From, l.InviteVersion
		row.Role = rules.Attackers
		if l.Creation.Side == rules.Attackers {
			row.Role = rules.Defenders
		}
		return row, true
	}
	row.Other = l.opponent(player)
	switch {
	case l.Invitation != nil:
		row.Status = "sent"
		if l.Invitation.SenderID == userID {
			row.Other = l.Invitation.Name
		}
	case l.Opponent == "":
		row.Status = "waiting"
	case l.offer == player:
		row.Status = "offered"
	case l.offer != "":
		row.Status = "rematch"
	case l.ended && l.winner == "":
		row.Status = "draw"
	case l.ended && l.winner == row.Role:
		row.Status = "won"
	case l.ended:
		row.Status = "lost"
	case l.turn == row.Role:
		row.Status = "turn"
	default:
		row.Status = "playing"
	}
	return row, true
}

type directory struct {
	rooms   map[string]listing
	changed string
	before  listing
}

func (d *directory) apply(m jetstream.Msg, seq uint64) error {
	id := strings.TrimPrefix(m.Subject(), subject)
	l := d.rooms[id]
	var e event
	if !api.ValidID(id) || json.Unmarshal(m.Data(), &e) != nil || e.Previous != l.sequence {
		return projection.ErrGap
	}
	d.changed, d.before = id, l
	if e.Kind == watched {
		l.sequence = seq
		d.rooms[id] = l
		d.changed = ""
		return nil
	}
	l.seats.change(e)
	l.sequence = seq
	// Keep only the turn and result. The room runner owns move history.
	l.Creation.Frame = nil
	l.Creation.InviteHash, l.Creation.WatchHash, l.Creation.NotifyUserID = "", "", ""
	if e.Fork != nil {
		e.Frame = &e.Fork.History[len(e.Fork.History)-1]
	}
	if e.Frame != nil {
		l.turn, l.winner, l.ended = e.Frame.Turn, e.Frame.Winner, e.Frame.End != ""
	}
	switch e.Kind {
	case created, restarted, branched:
		l.round++
		l.offer = ""
	case offered:
		l.offer = e.Player
	case closed:
		l.offer = ""
	case terminated:
		l.closed = true
	}
	d.rooms[id] = l
	return nil
}

// Directory shares one journal consumer across all game lists on this gateway.
type Directory struct{ view *projection.View[directory] }

// OpenDirectory replays the existing game journal. The parent context owns it.
func OpenDirectory(ctx context.Context, nc *nats.Conn) (*Directory, error) {
	view, err := projection.Follow(ctx, nc, projection.Source[directory]{
		Stream: stream, Filter: subject + "*", Contiguous: true,
		Empty: func() directory { return directory{rooms: make(map[string]listing)} },
		Apply: (*directory).apply,
	})
	if err != nil {
		return nil, err
	}
	return &Directory{view}, nil
}

// Subscribe snapshots the authenticated account's seats and reservations before live changes.
// An invitation disappearing sends only its former room ID to the invitee.
func (d *Directory) Subscribe(ctx context.Context, userID string) ([]Summary, <-chan Summary, error) {
	rows, tail, err := projection.Subscribe(ctx, d.view, func(state directory) []Summary {
		out := []Summary{}
		for id, room := range state.rooms {
			if row, ok := room.summary(id, userID); ok {
				out = append(out, row)
			}
		}
		return out
	}, func(state directory) (Summary, bool) {
		id := state.changed
		if id == "" {
			return Summary{}, false
		}
		if row, ok := state.rooms[id].summary(id, userID); ok {
			return row, true
		}
		_, wasVisible := state.before.summary(id, userID)
		return Summary{ID: id, Status: "removed"}, wasVisible
	})
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(rows, func(a, b Summary) int { return cmp.Compare(b.sequence, a.sequence) })
	return rows, tail, nil
}
