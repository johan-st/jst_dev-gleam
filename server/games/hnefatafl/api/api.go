// Package api defines the internal NATS contract for Hnefatafl.
package api

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/nats-io/nats.go"

	"jst_dev/server/games/hnefatafl/rules"
)

const (
	Group   = "svc.game.hnefatafl"
	Create  = "create"
	Join    = "join"
	Move    = "move"
	Rematch = "rematch"
	Get     = "get"
)

var roomPattern = regexp.MustCompile("^[A-Z2-7]{8}$")

// ValidID accepts exactly one base32 subject token.
func ValidID(id string) bool { return roomPattern.MatchString(id) }

// Updates is a wake-up signal only. Never broadcast session data or tentative moves.
func Updates(id string) string { return "sync.game.hnefatafl." + id }

// Request contains only server-derived credential hashes. The HTTP client never
// chooses Principal. ExpectedMove is required for move requests, including zero.
type Request struct {
	ID           string
	Principal    string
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
	msg, err := nc.RequestWithContext(ctx, Group+"."+op, data)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(msg.Data, &result)
	return result, err
}
