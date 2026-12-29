package hnefatafl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/hnefatafl/rules"
)

const subject = "game.hnefatafl."
const (
	created   = "GameCreated"
	joined    = "PlayerJoined"
	moved     = "MoveAccepted"
	offered   = "RematchOffered"
	closed    = "RematchClosed"
	restarted = "RematchStarted"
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

type room struct {
	last           uint64
	creation       event
	opponent       string
	notifyUsers    map[string]string
	history        []rules.Frame
	commands       map[string]int
	finished       [][]rules.Frame
	offeredBy      string
	declinedFor    string
	rematchVersion int
}

func (r room) round() int { return len(r.finished) + 1 }

func (r *room) replay(e event, seq uint64) error {
	if e.Previous != r.last {
		return errors.New("incomplete game history")
	}
	switch e.Kind {
	case created:
		if r.last != 0 || e.Frame == nil {
			return errors.New("bad creation event")
		}
		r.creation = e
		r.history = append(r.history, *e.Frame)
	case joined:
		if r.last == 0 || r.opponent != "" {
			return errors.New("bad join event")
		}
		r.opponent = e.Player
	case moved:
		if r.opponent == "" || e.Frame == nil {
			return errors.New("bad move event")
		}
		r.commands[e.CommandID] = len(r.history) - 1
		r.history = append(r.history, *e.Frame)
	case offered:
		if !r.canRematch(e.Player) || r.offeredBy != "" {
			return errors.New("bad rematch offer")
		}
		r.offeredBy, r.declinedFor = e.Player, ""
		r.rematchVersion++
	case closed:
		if !r.canRematch(e.Player) || r.offeredBy == "" {
			return errors.New("bad rematch withdrawal")
		}
		if r.offeredBy != e.Player {
			r.declinedFor = r.offeredBy
		}
		r.offeredBy = ""
		r.rematchVersion++
	case restarted:
		if !r.canRematch(e.Player) || r.offeredBy == "" || e.Player == r.offeredBy || e.Frame == nil {
			return errors.New("bad rematch acceptance")
		}
		// Commit both seats and the new opening in one room event.
		r.finished = append(r.finished, r.history)
		r.history = []rules.Frame{*e.Frame}
		clear(r.commands)
		r.offeredBy, r.declinedFor, r.rematchVersion = "", "", 0
	default:
		return fmt.Errorf("unknown event %q", e.Kind)
	}
	if e.NotifyUserID != "" {
		if r.notifyUsers == nil {
			r.notifyUsers = make(map[string]string, 2)
		}
		r.notifyUsers[e.Player] = e.NotifyUserID
	}
	r.last = seq
	return nil
}

// Capture the pending count at consumer creation so concurrent appends cannot
// extend this read. The conditional append checks that the snapshot is current.
func (s *Service) load(ctx context.Context, id string) (room, error) {
	r := room{commands: make(map[string]int)}
	c, err := s.stream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		FilterSubject: subject + id, AckPolicy: jetstream.AckNonePolicy, InactiveThreshold: 30 * time.Second,
	})
	if err != nil {
		return r, err
	}
	info := c.CachedInfo()
	defer s.stream.DeleteConsumer(ctx, info.Name)
	remaining := info.NumPending
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		batch, err := c.FetchNoWait(int(min(remaining, 256)))
		if err != nil {
			return r, err
		}
		before := remaining
		for msg := range batch.Messages() {
			meta, err := msg.Metadata()
			if err != nil {
				return r, err
			}
			var e event
			if err := json.Unmarshal(msg.Data(), &e); err != nil {
				return r, err
			}
			if err := r.replay(e, meta.Sequence.Stream); err != nil {
				return r, err
			}
			remaining--
		}
		if err := batch.Error(); err != nil {
			return r, err
		}
		if before == remaining {
			return r, errors.New("missing game events")
		}
	}
	return r, nil
}

func (s *Service) append(ctx context.Context, id string, e event) (uint64, error) {
	data, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	ack, err := s.js.Publish(ctx, subject+id, data, jetstream.WithExpectLastSequencePerSubject(e.Previous))
	if err != nil {
		return 0, err
	}
	return ack.Sequence, nil
}
