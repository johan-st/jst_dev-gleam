// Package api defines the room records shared with the web boundary.
package api

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const Stream = "CHAT"
const Prefix = "chat."

const (
	MaxMembers = 8
	Contact    = "contact"
	Direct     = "direct"
	Group      = "group"
	Retention  = 7 * 24 * time.Hour
	Window     = 50
	History    = 500
)

var (
	ErrDenied   = errors.New("room unavailable")
	ErrConflict = errors.New("room changed")
	ErrInvalid  = errors.New("invalid chat command")
	ErrTooSoon  = errors.New("please wait before retrying notification")
	ErrReply    = errors.New("reply target is unavailable")
	// ErrJoinRestricted indicates that a valid link cannot admit this account.
	ErrJoinRestricted = fmt.Errorf("cannot admit participant: %w", ErrDenied)
)

// Room is a complete .meta event. An empty Kind denotes the original two-seat format.
type Room struct {
	DirectKey    string                        `json:"direct_key,omitempty"`
	CreationKey  string                        `json:"creation_key,omitempty"`
	InviteID     string                        `json:"invite_id,omitempty"`
	InviteKey    string                        `json:"invite_key,omitempty"`
	Inviters     map[string]string             `json:"inviters,omitempty"`
	Kind         string                        `json:"kind,omitempty"`
	JoinHash     string                        `json:"join_hash,omitempty"`
	NotifyID     string                        `json:"notify_id,omitempty"`
	NotifyAt     int64                         `json:"notify_at,omitempty"`
	Notification string                        `json:"notification,omitempty"`
	Names        map[string]string             `json:"names,omitempty"`
	Invited      map[string]string             `json:"invited,omitempty"`
	Activity     []Activity                    `json:"activity,omitempty"`
	Guest        string                        `json:"guest,omitempty"`
	Transfer     bool                          `json:"transfer,omitempty"`
	Former       map[string]string             `json:"former,omitempty"`
	Muted        [MaxMembers]bool              `json:"muted"`
	Archived     [MaxMembers]bool              `json:"archived"`
	Blocked      [MaxMembers]bool              `json:"blocked"`
	Reactions    map[uint64][MaxMembers]string `json:"reactions,omitempty"`
	ClosedBy     string                        `json:"closed_by,omitempty"`

	Responder string   `json:"responder,omitempty"`
	Reported  bool     `json:"reported,omitempty"`
	Flagged   []uint64 `json:"flagged,omitempty"`
	Deleted   []uint64 `json:"deleted,omitempty"`
	Hidden    []uint64 `json:"hidden,omitempty"`
	Name      string   `json:"name"`
	Members   []string `json:"members"`
	Public    bool     `json:"public"`
	Closed    bool     `json:"closed"`
}

// Activity records a membership change without persisting message content.
type Activity struct {
	Name   string `json:"name"`
	Action string `json:"action"`
	At     int64  `json:"at"`
}

// Member checks the room rule after Scion has authorized an action.
func (r Room) Member(id string) bool { return id != "" && slices.Contains(r.Members, id) }

// Waiting identifies private requests that a responder can still accept.
func (r Room) Waiting() bool { return r.Kind == "" && !r.Public && !r.Closed && len(r.Members) == 1 }

// CanSend keeps pending invitations and active guest links writable. A sole
// participant without either can still read history and invite someone.
func (s State) CanSend() bool {
	if s.Closed || s.Suspended {
		return false
	}
	return s.Kind == "" || len(s.Members) > 1 || len(s.Invited) != 0 || s.Kind == Contact && s.JoinHash != ""
}

// InviteSlots returns the remaining capacity of a member-managed thread.
func (s State) InviteSlots(user string) int {
	if (s.Kind != Direct && s.Kind != Group) || s.Closed || s.Suspended || s.Reported || !s.Member(user) || strings.HasPrefix(user, "guest-") {
		return 0
	}
	return MaxMembers - len(s.Members) - len(s.Invited)
}

// NotificationStatus treats a stalled delivery attempt as unconfirmed.
func (r Room) NotificationStatus(now time.Time) string {
	if r.Notification == "publishing" && now.Sub(time.UnixMilli(r.NotifyAt)) >= 15*time.Second {
		return "unconfirmed"
	}
	return r.Notification
}

// CanNotify controls recovery of a contact with no other participants.
func (s State) CanNotify(user string, now time.Time) bool {
	if s.Kind != Contact || s.Suspended || s.Reported || len(s.Members) != 1 || s.Members[0] != user {
		return false
	}
	if s.Closed {
		return s.ClosedBy == user
	}
	return s.JoinHash == "" || s.NotificationStatus(now) == "unconfirmed"
}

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

// Revision holds one prior version of a message. The newest version is first.
type Revision struct {
	Seq      uint64
	At       time.Time
	Text     string
	Previous *Revision
}

// Message keeps the display identity and seat at send time for game replay.
type Message struct {
	ReplyTo  uint64    `json:"reply_to,omitempty"`
	File     string    `json:"file,omitempty"`
	Image    bool      `json:"image,omitempty"`
	Edit     uint64    `json:"edit,omitempty"`
	Deleted  bool      `json:"-"`
	Revision uint64    `json:"-"`
	EditedAt time.Time `json:"-"`
	Previous *Revision `json:"-"`
	Edited   bool      `json:"-"`
	Name     string    `json:"name,omitempty"`
	Role     string    `json:"role,omitempty"`
	ID       string    `json:"id"`
	Sender   string    `json:"sender"`
	Text     string    `json:"text"`
	Seq      uint64    `json:"-"`
	At       time.Time `json:"-"`
}

// Report identifies a flagged room or message in the moderation queue.
type Report struct{ Room, Message string }

// State is one room's warm projection. Treat the slices as immutable.
type State struct {
	Created uint64
	ID      string
	Version uint64
	Room
	Posts       []Message
	Older       []Message
	EditVersion uint64
	Suspended   bool
}

// Since returns a room-local suffix. A missing cursor requires a fresh window.
func (s State) Since(after uint64, now time.Time) ([]Message, bool) {
	// Rebuild the window on redaction, including after a reconnect with a
	// cursor newer than the hidden message. Never mutate a shared snapshot.
	if len(s.Hidden) > 0 && len(s.Posts) > 0 && slices.Max(s.Hidden) >= s.Posts[0].Seq {
		posts := make([]Message, 0, len(s.Posts))
		for _, p := range s.Posts {
			if !p.At.Add(Retention).After(now) {
				continue
			}
			if slices.Contains(s.Hidden, p.Seq) {
				// Moderation removes a post. An author's deletion leaves its
				// place in the conversation without the body or any revisions.
				if !slices.Contains(s.Deleted, p.Seq) {
					continue
				}
				p = Message{Seq: p.Seq, At: p.At, Sender: p.Sender, Deleted: true}
			}
			posts = append(posts, p)
		}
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

// HistoryWindow returns an immutable snapshot with additional retained pages.
// Games keep the original short window. Edits never extend message lifetime.
func (s State) HistoryWindow() State {
	if len(s.Older) > 0 {
		s.Posts = slices.Concat(s.Older, s.Posts)
		s.Older = nil
	}
	return s
}

// FindVisible resolves a retained post after moderation and expiry.
func (s State) FindVisible(seq uint64) (Message, bool) {
	posts, _ := s.HistoryWindow().Since(0, time.Now())
	for _, p := range posts {
		if p.Seq == seq && !p.Deleted {
			return p, true
		}
	}
	return Message{}, false
}
