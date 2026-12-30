// Package api defines the internal NATS contract for Hnefatafl.
package api

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/nats-io/nats.go"

	"jst_dev/server/games/hnefatafl/rules"
	tracing "jst_dev/server/phos/api"
)

const (
	Group       = "svc.game.hnefatafl"
	Create      = "create"
	Report      = "report"
	Close       = "close"
	RevokeLinks = "revoke_links"
	Join        = "join"
	Move        = "move"
	Rematch     = "rematch"
	Get         = "get"
)

var roomPattern = regexp.MustCompile("^[A-Z2-7]{8}$")

// ValidID accepts exactly one base32 subject token.
func ValidID(id string) bool { return roomPattern.MatchString(id) }

// Updates carries committed positions, browser receipts and empty refresh signals.
func Updates(id string) string { return "sync.game.hnefatafl." + id }

// Update is shared by the room's gateways. Never include a seat, command ID,
// invitation or session. A receipt refers to a move within one specific round.
type Update struct {
	Round     int          `json:"round"`
	Ply       int          `json:"ply"`
	Previous  uint64       `json:"previous,omitempty"`
	Sequence  uint64       `json:"sequence,omitempty"`
	Frame     *rules.Frame `json:"frame,omitempty"`
	Delivered bool         `json:"delivered,omitempty"`
}

// Request uses a server-derived seat hash for authorization. The optional
// signed-in user ID is only for notifications and grants no game access.
type Request struct {
	ID           string
	Principal    string
	UserID       string `json:",omitempty"`
	Side         rules.Side
	InviteHash   string
	WatchHash    string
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

// View is the authorized projection of the event log.
type View struct {
	Round          int           `json:"round"`
	CurrentRound   int           `json:"current_round"`
	Rematch        string        `json:"rematch"`
	RematchVersion int           `json:"rematch_version"`
	Role           string        `json:"role"`
	LinksRevoked   bool          `json:"links_revoked,omitempty"`
	Host           bool          `json:"host"`
	Ready          bool          `json:"ready"`
	History        []rules.Frame `json:"history"`
	Legal          []rules.Move  `json:"legal"`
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
