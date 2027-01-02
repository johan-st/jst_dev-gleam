// Package api defines the internal NATS contract for Hnefatafl.
package api

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/nats-io/nats.go"

	"jst_dev/server/games/hnefatafl/ai"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/internal/roomspace"
	tracing "jst_dev/server/phos/api"
)

var Group = roomspace.Subject("svc.game.hnefatafl")
var updates = roomspace.Subject("sync.game.hnefatafl.")

const (
	Create      = "create"
	Report      = "report"
	Close       = "close"
	RevokeLinks = "revoke_links"
	Join        = "join"
	Watch       = "watch"
	Invite      = "invite"
	Withdraw    = "withdraw"
	Accept      = "accept"
	Decline     = "decline"
	Move        = "move"
	Rematch     = "rematch"
	Configure   = "computer"
	Branch      = "branch"
	Get         = "get"
)

var roomPattern = regexp.MustCompile("^[A-Z2-7]{8}$")

// ValidID accepts exactly one base32 subject token.
func ValidID(id string) bool { return roomPattern.MatchString(id) }

// Updates carries committed positions, browser receipts and empty refresh signals.
func Updates(id string) string { return updates + id }

// Update is shared by the room's gateways. Never include a seat, command ID,
// invitation or session. A receipt refers to a move within one specific round.
type Update struct {
	Round     int          `json:"round"`
	Ply       int          `json:"ply"`
	Previous  uint64       `json:"previous,omitempty"`
	Sequence  uint64       `json:"sequence,omitempty"`
	Frame     *rules.Frame `json:"frame,omitempty"`
	Report    *ai.Report   `json:"report,omitempty"`
	Delivered bool         `json:"delivered,omitempty"`
}

// Member distinguishes account seats from browser hashes, including legacy seats.
// Notification bindings alone never grant a seat.
func Member(id string) string {
	if id == "" {
		return ""
	}
	return "member/" + id
}

// Invitation is private journal data. Only the addressed account can reply.
type Invitation struct {
	ID       string
	Name     string
	From     string
	SenderID string
}

// Request carries the authenticated principal plus the original browser hash
// for games started as a guest. Both come exclusively from the gateway.
type Request struct {
	GuestHost       bool
	Challenge       bool
	ID              string
	Principal       string
	Browser         string
	Legacy          string `json:",omitempty"`
	Name            string
	Invitation      *Invitation `json:",omitempty"`
	InviteVersion   int
	UserID          string `json:",omitempty"`
	Side            rules.Side
	Computer        bool         `json:",omitempty"`
	Settings        *ai.Settings `json:",omitempty"`
	SettingsVersion int          `json:",omitempty"`
	SourceRound     int          `json:",omitempty"`
	// Only the local worker may supply a report.
	Report       *ai.Report `json:"-"`
	InviteHash   string
	WatchHash    string
	RoleOnly     bool
	CommandID    string
	ExpectedMove *int
	// Get uses zero for the live game. Commands address one specific round.
	Round          int
	Action         string
	RematchVersion int
	// KnownSequence belongs to a previously authorized socket, never the client.
	KnownSequence uint64
	rules.Move
}

// Line describes one entry in the computer room picker. Its one-based
// index is the immutable round ID used for commands. Only rematches
// increment Number. Branches retain their parent's seats.
type Line struct {
	Number  int  `json:"number"`
	Branch  int  `json:"branch"`
	Parent  int  `json:"parent"`
	Ply     int  `json:"ply"`
	Swapped bool `json:"swapped"`
}

// View is the authorized projection of the event log.
type View struct {
	Challenge       bool          `json:"challenge,omitempty"`
	Round           int           `json:"round"`
	CurrentRound    int           `json:"current_round"`
	Rematch         string        `json:"rematch"`
	RematchVersion  int           `json:"rematch_version"`
	Role            string        `json:"role"`
	LinksRevoked    bool          `json:"links_revoked,omitempty"`
	LegacyHost      bool          `json:"legacy_host,omitempty"`
	MemberHost      bool          `json:"member_host,omitempty"`
	Invited         string        `json:"invited,omitempty"`
	InviteVersion   int           `json:"invite_version,omitempty"`
	Opponent        string        `json:"opponent,omitempty"`
	Computer        bool          `json:"computer,omitempty"`
	Settings        *ai.Settings  `json:"settings,omitempty"`
	SettingsVersion int           `json:"settings_version,omitempty"`
	Reports         []ai.Report   `json:"reports,omitempty"`
	Lines           []Line        `json:"lines,omitempty"`
	Host            bool          `json:"host"`
	Ready           bool          `json:"ready"`
	History         []rules.Frame `json:"history"`
	Legal           []rules.Move  `json:"legal"`
}

// Response acknowledges commands or supplies a read-only projection.
type Response struct {
	Error    string `json:"error,omitempty"`
	View     *View  `json:"view,omitempty"`
	Sequence uint64 `json:"sequence,omitempty"`
}

// Call sends one bounded request to an available game service instance.
func Call(ctx context.Context, nc *nats.Conn, op string, req Request) (Response, error) {
	var result Response
	// Computer commands share the move grant and queue subscription.
	if op == Configure || op == Branch {
		req.Action, op = op, Move
	}
	data, err := json.Marshal(req)
	if err != nil {
		return result, err
	}
	msg, err := tracing.RequestWithContext(ctx, nc, Group+"."+op, data)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(msg.Data, &result)
	return result, err
}
