// Package hnefatafl provides the server-authoritative game service.
package hnefatafl

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	ntfy "jst_dev/server/ntfy/api"
	tracing "jst_dev/server/phos/api"
)

// Service owns the private event stream and the NATS command handlers.
type Service struct {
	nc     *nats.Conn
	js     jetstream.JetStream
	stream jetstream.Stream
}

// New opens durable storage. Refuse new writes at capacity instead of evicting
// earlier positions needed for game recovery and repetition detection.
func New(ctx context.Context, nc *nats.Conn) (*Service, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      "GAMES_HNEFATAFL",
		Subjects:  []string{subject + "*"},
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
		Discard:   jetstream.DiscardNew,
		MaxBytes:  128 << 20,
	})
	if err != nil {
		return nil, err
	}
	return &Service{nc: nc, js: js, stream: stream}, nil
}

// Name implements core.Service.
func (s *Service) Name() string { return "hnefatafl" }

// Run registers queue-group endpoints until shutdown.
func (s *Service) Run(ctx context.Context) error {
	svc, err := micro.AddService(s.nc, micro.Config{Name: s.Name(), Version: "1.0.0"})
	if err != nil {
		return err
	}
	defer svc.Stop()
	group := svc.AddGroup(api.Group, micro.WithGroupQueueGroup(api.Group))
	for _, op := range []string{api.Create, api.Join, api.Move, api.Rematch, api.Get} {
		handler := micro.HandlerFunc(func(msg micro.Request) {
			requestCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			var req api.Request
			if err := json.Unmarshal(msg.Data(), &req); err != nil {
				_ = msg.RespondJSON(api.Response{Error: "invalid request"})
				return
			}
			result, err := s.execute(requestCtx, op, req)
			if err != nil {
				log.Printf("hnefatafl %s: %v", op, err)
				result = api.Response{Error: "service unavailable"}
			}
			if err := msg.RespondJSON(result); err != nil {
				log.Printf("hnefatafl response: %v", err)
			}
		})
		if err := group.AddEndpoint(op, tracing.Handler(ctx, handler), micro.WithEndpointSubject(op)); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}

func (r room) role(player string, round int) rules.Side {
	if player == "" || (player != r.creation.Player && player != r.opponent) {
		return ""
	}
	// The host plays the original side in odd rounds and swaps in even ones.
	if (player == r.creation.Player) == (round%2 == 1) {
		return r.creation.Side
	}
	if r.creation.Side == rules.Defenders {
		return rules.Attackers
	}
	return rules.Defenders
}

func matches(hash, other string) bool {
	return hash != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(other)) == 1
}

func (r room) view(req api.Request) api.Response {
	round := req.Round
	if round == 0 {
		round = r.round()
	}
	role := r.role(req.Principal, round)
	if role == "" && !matches(r.creation.WatchHash, req.WatchHash) {
		return api.Response{Error: "private game"}
	}
	if round < 1 || round > r.round() {
		return api.Response{Error: "invalid round"}
	}
	view := &api.View{
		Round:        round,
		CurrentRound: r.round(),
		Host:         r.creation.Player == req.Principal,
		Role:         string(role),
		Ready:        r.opponent != "",
		History:      r.history,
		Legal:        []rules.Move{},
	}
	if role == "" {
		view.Role = "spectator"
	}
	// Only send the selected game's history, even after many rematches.
	if round != r.round() {
		view.History = r.finished[round-1]
		return api.Response{View: view, Sequence: r.last}
	}
	if role != "" {
		view.RematchVersion = r.rematchVersion
		switch {
		case r.offeredBy == req.Principal:
			view.Rematch = "sent"
		case r.offeredBy != "":
			view.Rematch = "received"
		case r.declinedFor == req.Principal:
			view.Rematch = "declined"
		}
	}
	last := r.history[len(r.history)-1]
	if view.Ready && role == last.Turn {
		view.Legal = last.LegalMoves()
	}
	return api.Response{View: view, Sequence: r.last}
}

func (r room) canRematch(player string) bool {
	return r.opponent != "" && r.role(player, r.round()) != "" &&
		len(r.history) > 0 && r.history[len(r.history)-1].End != ""
}

func (r room) rematch(req api.Request) (event, string) {
	if !r.canRematch(req.Principal) || req.Round != r.round() {
		return event{}, "rematch unavailable"
	}
	// Two crossed offers express mutual consent. Retrying the same player's
	// offer never supplies the second vote.
	if req.Action == "offer" && r.offeredBy != "" && req.RematchVersion == r.rematchVersion-1 {
		if req.Principal == r.offeredBy {
			return event{}, ""
		}
		req.Action = "accept"
		req.RematchVersion = r.rematchVersion
	}
	if req.RematchVersion != r.rematchVersion {
		return event{}, "stale rematch"
	}
	e := event{Previous: r.last, Player: req.Principal}
	switch {
	case req.Action == "offer" && r.offeredBy == "":
		e.Kind = offered
	case req.Action == "cancel" && r.offeredBy == req.Principal,
		req.Action == "decline" && r.offeredBy != "" && r.offeredBy != req.Principal:
		e.Kind = closed
	case req.Action == "accept" && r.offeredBy != "" && r.offeredBy != req.Principal:
		g := rules.New()
		e.Kind, e.Frame = restarted, &g.Frame
	default:
		return event{}, "invalid rematch action"
	}
	return e, ""
}

func (r room) decide(op string, req api.Request) (event, string) {
	if op == api.Create {
		if req.Side != rules.Attackers && req.Side != rules.Defenders || req.InviteHash == "" || req.WatchHash == "" {
			return event{}, "invalid setup"
		}
		g := rules.New()
		return event{
			Kind:       created,
			Player:     req.Principal,
			Side:       req.Side,
			Frame:      &g.Frame,
			InviteHash: req.InviteHash,
			WatchHash:  req.WatchHash,
		}, ""
	}
	if op == api.Join {
		if !matches(r.creation.InviteHash, req.InviteHash) {
			return event{}, "private game"
		}
		if req.Principal == r.creation.Player {
			return event{}, "already host"
		}
		if req.Principal == r.opponent {
			return event{}, ""
		}
		if r.opponent != "" {
			return event{}, "seat taken"
		}
		return event{Kind: joined, Player: req.Principal, Previous: r.last}, ""
	}
	role := r.role(req.Principal, r.round())
	if role == "" {
		return event{}, "private game"
	}
	if op == api.Rematch {
		return r.rematch(req)
	}
	if op != api.Move || req.CommandID == "" || len(req.CommandID) > 64 || req.ExpectedMove == nil {
		return event{}, "invalid move request"
	}
	// Clients opened before rematches shipped can finish their first game.
	if req.Round != r.round() && !(req.Round == 0 && r.round() == 1) {
		return event{}, "stale round"
	}
	if r.opponent == "" {
		return event{}, "waiting for opponent"
	}
	if prior, ok := r.commands[req.CommandID]; ok {
		if prior == *req.ExpectedMove && r.history[prior].Turn == role && r.history[prior+1].Move == req.Move {
			return event{}, ""
		}
		return event{}, "duplicate command"
	}
	if *req.ExpectedMove != len(r.history)-1 {
		return event{}, "stale move"
	}
	g := rules.Restore(r.history)
	if role != g.Turn {
		return event{}, "wrong turn"
	}
	next, err := g.Apply(req.Move)
	if err != nil {
		return event{}, err.Error()
	}
	return event{Kind: moved, Player: req.Principal, Previous: r.last, Frame: &next.Frame, CommandID: req.CommandID}, ""
}

func (s *Service) execute(ctx context.Context, op string, req api.Request) (api.Response, error) {
	if !api.ValidID(req.ID) || req.Principal == "" {
		return api.Response{Error: "invalid request"}, nil
	}
	// Idle connections only need a heartbeat. Avoid creating a consumer and
	// replaying the game until the stream has a newer event for this room.
	if op == api.Get && req.KnownSequence != 0 {
		last, err := s.stream.GetLastMsgForSubject(ctx, subject+req.ID)
		if err != nil {
			return api.Response{}, err
		}
		if last.Sequence == req.KnownSequence {
			return api.Response{Sequence: last.Sequence}, nil
		}
	}
	for range 2 {
		var r room
		if op != api.Create {
			var err error
			r, err = s.load(ctx, req.ID)
			if err != nil {
				return api.Response{}, err
			}
			if r.last == 0 {
				return api.Response{Error: "private game"}, nil
			}
		}
		if op == api.Get {
			return r.view(req), nil
		}
		e, reason := r.decide(op, req)
		if e.Kind == "" {
			return api.Response{Error: reason}, nil
		}
		// A guest seat can opt in on its first signed-in command, including
		// in an existing match. Another login cannot redirect its alerts.
		if r.notifyUsers[e.Player] == "" {
			e.NotifyUserID = req.UserID
		}
		sequence, err := s.append(ctx, req.ID, e)
		var apiErr *jetstream.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence {
			if op == api.Create {
				return api.Response{Error: "room exists"}, nil
			}
			continue // Re-evaluate the same request against the winning command.
		}
		if err != nil {
			return api.Response{}, err
		}
		// Only JetStream-acknowledged moves can advance a live projection.
		// Joins and rematches still require fresh per-seat authorization.
		var update []byte
		if e.Kind == moved {
			update, err = json.Marshal(api.Update{
				Round: r.round(), Ply: len(r.history), Frame: e.Frame,
				Previous: e.Previous, Sequence: sequence,
			})
			if err != nil {
				log.Printf("hnefatafl update encoding: %v", err)
			}
		}
		if err := s.nc.Publish(api.Updates(req.ID), update); err != nil {
			log.Printf("hnefatafl update: %v", err)
		}
		if err := s.notifyTurn(req.ID, r, e, sequence); err != nil {
			log.Printf("hnefatafl turn notification: %v", err)
		}
		return api.Response{}, nil
	}
	return api.Response{Error: "stale move"}, nil
}

// Only the winning append can start a turn. Apply it locally so joins and
// side swaps use the same seat and turn rules as a reconnecting player.
func (s *Service) notifyTurn(id string, r room, e event, sequence uint64) error {
	if e.Kind != joined && e.Kind != moved && e.Kind != restarted {
		return nil
	}
	if err := r.replay(e, sequence); err != nil {
		return err
	}
	frame := r.history[len(r.history)-1]
	if frame.End != "" {
		return nil
	}
	player := r.opponent
	if r.role(r.creation.Player, r.round()) == frame.Turn {
		player = r.creation.Player
	}
	userID := r.notifyUsers[player]
	if userID == "" {
		return nil
	}
	data, err := json.Marshal(ntfy.Notification{
		ID: fmt.Sprintf("hnefatafl-%d", sequence), UserID: userID,
		Title: "Hnefatafl", Category: "game",
		Message:   fmt.Sprintf("It’s your turn as the %s in game %s.", frame.Turn, id),
		Click:     "https://jst.dev/games/hnefatafl/" + id,
		CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	// Best effort. Gameplay never waits for a network call to ntfy.sh.
	return s.nc.Publish(ntfy.SubjectUserNotification, data)
}
