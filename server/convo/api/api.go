// Package api defines the room records shared with the web boundary.
package api

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	Stream    = "CHAT"
	Retention = 7 * 24 * time.Hour
	Window    = 50
)

var (
	ErrDenied   = errors.New("room unavailable")
	ErrConflict = errors.New("room changed")
	ErrInvalid  = errors.New("invalid chat command")
)

// Room is a complete .meta event. The requester comes first, then the responder.
type Room struct {
	Reported bool     `json:"reported,omitempty"`
	Flagged  []uint64 `json:"flagged,omitempty"`
	Hidden   []uint64 `json:"hidden,omitempty"`
	Name     string   `json:"name"`
	Members  []string `json:"members"`
	Public   bool     `json:"public"`
	Closed   bool     `json:"closed"`
}

// Member checks the room rule after Scion has authorized an action.
func (r Room) Member(id string) bool { return id != "" && slices.Contains(r.Members, id) }

// Waiting identifies private requests that a responder can still accept.
func (r Room) Waiting() bool { return !r.Public && !r.Closed && len(r.Members) == 1 }

// Readable allows members to read retained history after closing a room.
func (r Room) Readable(id string) bool { return r.Member(id) || r.Public && id != "" }

// GameID recognizes the reserved, metadata-free game subjects on CHAT.
// A game has no chat roster. The gateway checks live game access instead.
func GameID(room string) string {
	if !gameRoom.MatchString(room) {
		return ""
	}
	return strings.TrimPrefix(room, "game-")
}

var gameRoom = regexp.MustCompile("^game-[A-Z2-7]{8}$")

// Message keeps the display identity and seat at send time for game replay.
type Message struct {
	Name   string    `json:"name,omitempty"`
	Role   string    `json:"role,omitempty"`
	ID     string    `json:"id"`
	Sender string    `json:"sender"`
	Text   string    `json:"text"`
	Seq    uint64    `json:"-"`
	At     time.Time `json:"-"`
}

// Report identifies a flagged room or message in the moderation queue.
type Report struct{ Room, Message string }

// State is one room's warm projection. Treat the slices as immutable.
type State struct {
	ID      string
	Version uint64
	Room
	Posts []Message
}

// Since returns a room-local suffix. A missing cursor requires a fresh window.
func (s State) Since(after uint64, now time.Time) ([]Message, bool) {
	// Rebuild the window on redaction, including after a reconnect with a
	// cursor newer than the hidden message. Never mutate a shared snapshot.
	if len(s.Hidden) > 0 && len(s.Posts) > 0 && slices.Max(s.Hidden) >= s.Posts[0].Seq {
		posts := slices.DeleteFunc(slices.Clone(s.Posts), func(p Message) bool {
			return slices.Contains(s.Hidden, p.Seq) || !p.At.Add(Retention).After(now)
		})
		return posts, true
	}
	first := 0
	for i, p := range s.Posts {
		if !p.At.Add(Retention).After(now) {
			first = i + 1
			continue
		}
		if p.Seq == after {
			return s.Posts[i+1:], false
		}
	}
	return s.Posts[first:], true
}
