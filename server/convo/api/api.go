// Package api defines the room records shared with the web boundary.
package api

import (
	"errors"
	"slices"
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
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Public  bool     `json:"public"`
	Closed  bool     `json:"closed"`
}

// Member checks the room rule after Scion has authorized an action.
func (r Room) Member(id string) bool { return id != "" && slices.Contains(r.Members, id) }

// Waiting identifies private requests that a responder can still accept.
func (r Room) Waiting() bool { return !r.Public && !r.Closed && len(r.Members) == 1 }

// Readable allows members to read retained history after closing a room.
func (r Room) Readable(id string) bool { return r.Member(id) || r.Public && id != "" }

// Message stores only the immutable user content. JetStream supplies sequence and time.
type Message struct {
	ID     string    `json:"id"`
	Sender string    `json:"sender"`
	Text   string    `json:"text"`
	Seq    uint64    `json:"-"`
	At     time.Time `json:"-"`
}

// State is one room's warm projection. Treat the slices as immutable.
type State struct {
	ID      string
	Version uint64
	Room
	Posts []Message
}

// Since returns a room-local suffix. A missing cursor requires a fresh window.
func (s State) Since(after uint64, now time.Time) ([]Message, bool) {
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
