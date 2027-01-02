// Package api defines the private Grid gateway-to-simulation contract.
package api

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/nats-io/nats.go"

	"jst_dev/server/games/grid/rules"
	"jst_dev/server/internal/roomspace"
)

// Create distributes only new rooms. Once created, a match has one owner.
var Create = roomspace.Subject("svc.game.grid.create")

var validID = regexp.MustCompile("^[A-Z2-7]{26}$")

// ValidID checks room IDs before they become subject tokens.
func ValidID(id string) bool { return validID.MatchString(id) }

// Owner addresses exactly the worker that owns a room.
func Owner(id string) string { return roomspace.Subject("svc.game.grid.room.") + id }

// Updates carries public board state and never includes seat credentials.
func Updates(id string) string { return roomspace.Subject("sync.game.grid.") + id }

// Request is constructed at the gateway. Identity never comes from the client.
type Request struct {
	Op, Principal, ID string
	Round             int
	Order             rules.Command
}

// Frame is a complete snapshot, so a slow reader may safely skip frames.
type Frame struct {
	rules.Snapshot
	StepMillis, CycleTicks int
	Ready, Computer        bool
	Last                   [2]int
	Round                  int
	Rematch                [2]bool
}

// Reply contains private information for just the connecting player.
type Reply struct {
	ID    string
	Side  int
	Err   string
	Frame *Frame
}

// Call uses the caller's timeout for an owner request.
func Call(ctx context.Context, nc *nats.Conn, subject string, in Request) (Reply, error) {
	var out Reply
	data, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	m, err := nc.RequestWithContext(ctx, subject, data)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(m.Data, &out)
	return out, err
}
