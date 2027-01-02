// Package hnefatafl provides the server-authoritative game service.
package hnefatafl

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"jst_dev/server/jst_log"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	ntfy "jst_dev/server/ntfy/api"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/projection"
)

// Service owns the private event stream and the NATS command handlers.
type Service struct {
	nc, storage *nats.Conn
	rooms       *projection.Runner[room, event]
}

// New opens durable storage. Refuse new writes at capacity instead of evicting
// earlier positions needed for game recovery and repetition detection.
func New(ctx context.Context, nc *nats.Conn) (*Service, error) {
	return NewWithStorage(ctx, nc, nc)
}

// NewWithStorage separates the game journal from the bus carrying commands,
// updates and notifications when preview shares a production account.
func NewWithStorage(ctx context.Context, nc, storage *nats.Conn) (*Service, error) {
	rooms, err := projection.Open(ctx, storage, projection.Model[room, event]{
		Stream: stream, Prefix: subject, Schema: 4,
		JournalBytes: 128 << 20, CacheBytes: 8 << 20, CheckpointEvery: 12,
		Size: roomBytes, Apply: apply,
	})
	if err != nil {
		return nil, err
	}
	return &Service{nc: nc, storage: storage, rooms: rooms}, nil
}

// Name implements core.Service.
func (s *Service) Name() string { return "hnefatafl" }

// Run registers queue-group endpoints until shutdown.
func (s *Service) Run(ctx context.Context) error {
	ctx = tracing.WithComponent(ctx, s.Name())
	defer s.rooms.Close()
	svc, err := micro.AddService(s.nc, micro.Config{Name: s.Name(), Version: "1.0.0"})
	if err != nil {
		return err
	}
	defer svc.Stop()
	group := svc.AddGroup(api.Group, micro.WithGroupQueueGroup(api.Group))
	for _, op := range []string{api.Create, api.Join, api.Move, api.Rematch, api.Get, api.Report, api.Close, api.RevokeLinks} {
		handler := tracing.ContextHandler(ctx, func(ctx context.Context, msg micro.Request) {
			requestCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			var req api.Request
			if err := json.Unmarshal(msg.Data(), &req); err != nil {
				_ = msg.RespondJSON(api.Response{Error: "invalid request"})
				return
			}
			result, err := s.execute(requestCtx, op, req)
			if err != nil {
				jst_log.Events.Error("game_command", "operation", op, "error", jst_log.ErrorCode(err))
				result = api.Response{Error: "service unavailable"}
			}
			if err := msg.RespondJSON(result); err != nil {
				jst_log.Events.Error("game_response", "error", jst_log.ErrorCode(err))
			}
		})
		if err := group.AddEndpoint(op, handler, micro.WithEndpointSubject(op)); err != nil {
			return err
		}
	}
	return s.runComputer(ctx)
}

func (r seats) role(player string, round int) rules.Side {
	if player == "" || (player != r.Creation.Player && player != r.Opponent) {
		return ""
	}
	// Multiplayer rounds alternate sides. A computer branch keeps its source sides.
	swapped := round%2 == 0
	if round >= 1 && round <= len(r.Lines) {
		swapped = r.Lines[round-1].Swapped
	}
	if (player == r.Creation.Player) != swapped {
		return r.Creation.Side
	}
	if r.Creation.Side == rules.Defenders {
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
	req.Principal = r.player(req)
	role := r.role(req.Principal, round)
	if req.UserID == "" && !r.Creation.GuestHost && req.Principal == r.Creation.Player || role == "" && !r.Spectators[req.Principal] {
		return api.Response{Error: "private game"}
	}
	if r.Terminated {
		return api.Response{Error: "room closed"}
	}
	if req.RoleOnly {
		if role == "" {
			return api.Response{View: &api.View{Role: "spectator"}}
		}
		return api.Response{View: &api.View{Role: string(role)}}
	}
	if round < 1 || round > r.round() {
		return api.Response{Error: "invalid round"}
	}
	view := &api.View{
		Challenge:    r.Creation.Challenge,
		Round:        round,
		CurrentRound: r.round(),
		LinksRevoked: r.Creation.WatchHash == "",
		Host:         r.Creation.Player == req.Principal,
		Role:         string(role),
		Ready:        r.Opponent != "",
		Computer:     r.Creation.Computer,
		History:      r.History,
		Lines:        r.Lines,
		Legal:        []rules.Move{},
	}
	if role == "" {
		view.Role = "spectator"
	} else {
		view.Opponent = r.opponent(req.Principal)
		if view.Host {
			view.MemberHost = req.Principal == api.Member(req.UserID)
			view.LegacyHost = req.Principal == req.Legacy
			if r.Invitation != nil {
				view.InviteVersion = r.InviteVersion
				if r.Invitation.SenderID == req.UserID {
					view.Invited = r.Invitation.Name
				}
			}
		}
	}
	if view.Computer && view.Host {
		view.Settings = &r.Settings
		view.SettingsVersion = r.SettingsVersion
	}
	// Only send the selected game's history, even after many rematches.
	if round != r.round() {
		view.History = nil // Loaded after authorization.
		return api.Response{View: view}
	}
	view.Reports = r.Reports
	if role != "" {
		view.RematchVersion = r.RematchVersion
		switch {
		case r.OfferedBy == req.Principal:
			view.Rematch = "sent"
		case r.OfferedBy != "":
			view.Rematch = "received"
		case r.DeclinedFor == req.Principal:
			view.Rematch = "declined"
		}
	}
	last := r.History[len(r.History)-1]
	if view.Ready && role == last.Turn {
		view.Legal = last.LegalMoves()
	}
	return api.Response{View: view}
}

func (r room) canRematch(player string) bool {
	return r.Opponent != "" && r.role(player, r.round()) != "" &&
		len(r.History) > 0 && r.History[len(r.History)-1].End != ""
}

func (r room) rematch(req api.Request) (event, string) {
	if !r.canRematch(req.Principal) || req.Round != r.round() {
		return event{}, "rematch unavailable"
	}
	// Two crossed offers express mutual consent. Retrying the same player's
	// offer never supplies the second vote.
	if req.Action == "offer" && r.OfferedBy != "" && req.RematchVersion == r.RematchVersion-1 {
		if req.Principal == r.OfferedBy {
			return event{}, ""
		}
		req.Action = "accept"
		req.RematchVersion = r.RematchVersion
	}
	if req.RematchVersion != r.RematchVersion {
		return event{}, "stale rematch"
	}
	e := event{Player: req.Principal}
	switch {
	case req.Action == "offer" && r.OfferedBy == "":
		e.Kind = offered
	case req.Action == "cancel" && r.OfferedBy == req.Principal,
		req.Action == "decline" && r.OfferedBy != "" && r.OfferedBy != req.Principal:
		e.Kind = closed
	case req.Action == "accept" && r.OfferedBy != "" && r.OfferedBy != req.Principal:
		g := rules.New()
		e.Kind, e.Frame = restarted, &g.Frame
	default:
		return event{}, "invalid rematch action"
	}
	return e, ""
}

// All changes to the second seat use the join command and the same room CAS.
// An empty action is the original one-use player link.
func (r room) seat(req api.Request) (event, string) {
	switch req.Action {
	case api.Watch:
		if !matches(r.Creation.WatchHash, req.WatchHash) {
			return event{}, "private game"
		}
		if r.Spectators[req.Principal] || r.role(req.Principal, r.round()) != "" {
			return event{}, ""
		}
		return event{Kind: watched, Player: req.Principal}, ""
	case api.Invite:
		if r.Creation.Challenge || r.Creation.GuestHost || req.Principal != r.Creation.Player || r.Creation.InviteHash == "" {
			return event{}, "private game"
		}
		if r.Opponent != "" || r.Invitation != nil {
			return event{}, "seat taken"
		}
		return event{Kind: invited, Player: req.Principal, Invitation: req.Invitation}, ""
	case api.Withdraw, api.Accept, api.Decline:
		if req.UserID == "" || r.Invitation == nil || r.InviteVersion != req.InviteVersion {
			return event{}, "invitation unavailable"
		}
		if req.Action == api.Withdraw {
			if req.Principal != r.Creation.Player || req.UserID != r.Invitation.SenderID {
				return event{}, "private game"
			}
		} else if req.UserID != r.Invitation.ID || req.Principal != api.Member(req.UserID) {
			return event{}, "private game"
		}
		if req.Action == api.Accept {
			return event{Kind: joined, Player: req.Principal, Name: req.Name}, ""
		}
		return event{Kind: dismissed, Player: req.Principal}, ""
	case "":
		if r.Invitation != nil || !matches(r.Creation.InviteHash, req.InviteHash) || r.Creation.Challenge && (req.UserID == "" || req.Principal != api.Member(req.UserID)) {
			return event{}, "private game"
		}
		if req.Principal == r.Creation.Player {
			return event{}, "already host"
		}
		if req.Principal == r.Opponent {
			return event{}, ""
		}
		if r.Opponent != "" {
			return event{}, "seat taken"
		}
		return event{Kind: joined, Player: req.Principal, Name: req.Name}, ""
	}

	return event{}, "invalid request"
}

func (r room) decide(op string, req api.Request) (event, string) {
	if req.Settings != nil && (op != api.Configure && !(op == api.Create && req.Computer) || !req.Settings.Valid()) {
		return event{}, "invalid computer settings"
	}
	if op == api.Create {
		guest := req.UserID == "" && req.GuestHost && len(req.Principal) == 43 && req.Invitation == nil && !req.Computer
		account := req.UserID != "" && !req.GuestHost && req.Principal == api.Member(req.UserID)
		if !guest && !account || req.Challenge && req.Invitation != nil {
			return event{}, "private game"
		}
	}
	if req.UserID == "" && (op == api.Close || op == api.RevokeLinks) {
		return event{}, "private game"
	}
	if op == api.Join && req.Action == api.Invite || op == api.Create && req.Invitation != nil {
		if req.UserID == "" || req.Invitation == nil || req.Invitation.ID == "" ||
			req.Invitation.ID == req.UserID || req.Invitation.SenderID != req.UserID || req.Invitation.Name == "" {
			return event{}, "invalid invitation"
		}
	}
	if op == api.Create {
		if req.Side != rules.Attackers && req.Side != rules.Defenders || req.WatchHash == "" {
			return event{}, "invalid setup"
		}
		if req.Computer && (req.Challenge || req.Invitation != nil || req.InviteHash != "") || !req.Computer && req.InviteHash == "" {
			return event{}, "invalid setup"
		}
		g := rules.New()
		return event{
			Kind:       created,
			GuestHost:  req.GuestHost,
			Challenge:  req.Challenge,
			Computer:   req.Computer,
			Settings:   req.Settings,
			Name:       req.Name,
			Invitation: req.Invitation,
			Player:     req.Principal,
			Side:       req.Side,
			Frame:      &g.Frame,
			InviteHash: req.InviteHash,
			WatchHash:  req.WatchHash,
		}, ""
	}
	req.Principal = r.player(req)
	// Legacy browser hosts must sign in before resuming their rooms.
	if req.UserID == "" && !r.Creation.GuestHost && req.Principal == r.Creation.Player {
		return event{}, "private game"
	}
	if r.Terminated {
		return event{}, "room closed"
	}
	switch op {
	case api.Configure, api.Branch:
		if !r.Creation.Computer || req.UserID == "" || req.Principal != r.Creation.Player || req.Principal != api.Member(req.UserID) {
			return event{}, "private game"
		}
		if req.Round != r.round() {
			return event{}, "stale round"
		}
		if req.SettingsVersion != r.SettingsVersion {
			return event{}, "stale settings"
		}
		if op == api.Branch {
			if req.SourceRound < 1 || req.SourceRound > r.round() || req.ExpectedMove == nil || *req.ExpectedMove < 0 {
				return event{}, "invalid branch"
			}
			return event{Kind: branched, Player: req.Principal}, ""
		}
		if req.Settings == nil {
			return event{}, "invalid computer settings"
		}
		if r.Settings == *req.Settings {
			return event{}, ""
		}
		return event{Kind: configured, Player: req.Principal, Settings: req.Settings}, ""
	case api.Join:
		return r.seat(req)
	case api.Report:
		if req.Principal != r.Creation.Player && req.Principal != r.Opponent {
			return event{}, "private game"
		}
		if r.Reported {
			return event{}, ""
		}
		return event{Kind: reported, Player: req.Principal}, ""
	case api.Close:
		if !r.Reported {
			return event{}, "not reported"
		}
		return event{Kind: terminated, Player: req.Principal}, ""
	case api.RevokeLinks:
		return event{Kind: linksRevoked, Player: req.Principal}, ""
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
	if r.Opponent == "" {
		return event{}, "waiting for opponent"
	}
	if prior, ok := r.Commands[req.CommandID]; ok {
		if prior == *req.ExpectedMove && r.History[prior].Turn == role && r.History[prior+1].Move == req.Move {
			return event{}, ""
		}
		return event{}, "duplicate command"
	}
	if *req.ExpectedMove != len(r.History)-1 {
		return event{}, "stale move"
	}
	g := rules.Restore(r.History)
	if role != g.Turn {
		return event{}, "wrong turn"
	}
	next, err := g.Apply(req.Move)
	if err != nil {
		return event{}, err.Error()
	}
	return event{Kind: moved, Player: req.Principal, Frame: &next.Frame, CommandID: req.CommandID, Report: req.Report}, ""
}

func (s *Service) get(ctx context.Context, req api.Request) (api.Response, error) {
	// New sockets and explicit refreshes can follow a write on another instance.
	// Periodic heartbeats normally use just the warm view.
	var item projection.Item[room]
	var err error
	if req.KnownSequence != 0 {
		item, err = s.rooms.Read(ctx, req.ID)
		if err != nil {
			return api.Response{}, err
		}
		if item.Version == req.KnownSequence {
			return api.Response{Sequence: item.Version}, nil
		}
	}
	if item.Version < req.KnownSequence || req.KnownSequence == 0 {
		item, err = s.rooms.Current(ctx, req.ID)
		if err != nil {
			return api.Response{}, err
		}
	}
	response := item.State.view(req)
	if response.View == nil {
		return response, nil
	}
	response.Sequence = item.Version
	if response.View.Round != response.View.CurrentRound {
		i := req.Round - 1
		var after uint64
		if i > 0 {
			after = item.State.Finished[i-1]
		}
		err = s.rooms.Visit(ctx, req.ID, after, item.State.Finished[i], func(_ uint64, e event) error {
			if e.Fork != nil {
				response.View.History = e.Fork.History
				response.View.Reports = e.Fork.Reports
			}
			if e.Report != nil {
				response.View.Reports = append(response.View.Reports, *e.Report)
			}
			if e.Frame != nil {
				response.View.History = append(response.View.History, *e.Frame)
			}
			return nil
		})
	}
	return response, err
}

func (s *Service) execute(ctx context.Context, op string, req api.Request) (api.Response, error) {
	// Only the local worker may act for the computer or reserve its command IDs.
	if !api.ValidID(req.ID) || req.Principal == "" || req.Principal == computer || req.Report != nil ||
		req.Browser == computer || req.Legacy == computer || req.Computer && op != api.Create ||
		strings.HasPrefix(req.CommandID, computer+"/") {
		return api.Response{Error: "invalid request"}, nil
	}
	if op == api.Move && (req.Action == api.Configure || req.Action == api.Branch) {
		op = req.Action
	}
	if op == api.Get {
		return s.get(ctx, req)
	}
	return s.write(ctx, op, req)
}

// Resolve a branch through the authorized replay path, outside the write
// lock. Round IDs and committed prefixes are immutable. Recheck the live
// round, settings revision and seat under the lock before switching lines.
func (s *Service) branch(ctx context.Context, req api.Request) (*fork, string, error) {
	if req.SourceRound < 1 || req.ExpectedMove == nil || *req.ExpectedMove < 0 {
		return nil, "invalid branch", nil
	}
	res, err := s.get(ctx, api.Request{ID: req.ID, Principal: req.Principal, UserID: req.UserID, Round: req.SourceRound})
	if err != nil {
		return nil, "", err
	}
	if res.View == nil {
		return nil, res.Error, nil
	}
	v := res.View
	if !v.Computer || !v.Host {
		return nil, "private game", nil
	}
	if v.CurrentRound != req.Round {
		return nil, "stale round", nil
	}
	ply := *req.ExpectedMove
	if ply >= len(v.History) || v.History[ply].End != "" {
		return nil, "invalid branch", nil
	}
	reports := v.Reports
	for len(reports) > 0 && reports[len(reports)-1].Ply > ply {
		reports = reports[:len(reports)-1]
	}
	return &fork{Source: req.SourceRound, History: v.History[:ply+1], Reports: reports}, "", nil
}

func (s *Service) write(ctx context.Context, op string, req api.Request) (api.Response, error) {
	var source *fork
	if op == api.Branch {
		var reason string
		var err error
		source, reason, err = s.branch(ctx, req)
		if err != nil || reason != "" {
			return api.Response{Error: reason}, err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		var e event
		var reason string
		item, err := s.rooms.Update(ctx, req.ID, func(current projection.Item[room]) (*event, error) {
			if op == api.Create && current.Version != 0 {
				reason = "room exists"
				return nil, nil
			}
			if op != api.Create && current.Version == 0 {
				reason = "private game"
				return nil, nil
			}
			e, reason = current.State.decide(op, req)
			if e.Kind == "" {
				return nil, nil
			}
			e.Fork = source
			// Every computer room event can be the latest event when the
			// worker recovers, including a spectator admission.
			if current.State.Creation.Computer {
				e.Computer = true
			}
			// Bind a guest seat only on its first signed-in command.
			if !e.Computer && (e.Kind == created || e.Kind == joined || op == api.Move || op == api.Rematch) && current.State.NotifyUsers[e.Player] == "" {
				e.NotifyUserID = req.UserID
			}
			e.Previous = current.Version
			return &e, nil
		})
		if errors.Is(err, projection.ErrConflict) {
			continue
		}
		if err != nil {
			return api.Response{}, err
		}
		if e.Kind == "" {
			// A valid request can overtake a remote commit on the live feed.
			if reason != "" && attempt == 0 && op != api.Create {
				head, err := s.rooms.Current(ctx, req.ID)
				if err != nil {
					return api.Response{}, err
				}
				if head.Version != item.Version {
					continue
				}
			}
			return api.Response{Error: reason}, nil
		}
		// Admission only affects the newly connected viewer.
		if e.Kind == watched {
			return api.Response{}, nil
		}
		// Only the writer sends the public notification, after PubAck. The
		// gateway still reauthorizes seats for joins and rematches.
		var update []byte
		if e.Kind == moved {
			update, err = json.Marshal(api.Update{
				Round: item.State.round(), Ply: len(item.State.History) - 1, Frame: e.Frame, Report: e.Report,
				Previous: e.Previous, Sequence: item.Version,
			})
			if err != nil {
				jst_log.Events.Error("game_update_encoding", "error", jst_log.ErrorCode(err))
			}
		}
		if err := s.nc.Publish(api.Updates(req.ID), update); err != nil {
			jst_log.Events.Error("game_update", "error", jst_log.ErrorCode(err))
		}
		if err := s.notifyPlayers(req.ID, item.State, e, item.Version); err != nil {
			jst_log.Events.Error("game_turn_notification", "error", jst_log.ErrorCode(err))
		}
		return api.Response{}, nil
	}
	return api.Response{Error: "stale move"}, nil
}

// Use the committed projection, including any rematch side swap.
func (s *Service) notifyPlayers(id string, r room, e event, sequence uint64) error {
	if r.Creation.Computer {
		return nil
	}
	if e.Invitation != nil {
		return s.notify(e.Invitation.ID, sequence, "You have a new Hnefatafl invitation.", "/games")
	}
	if e.Kind != joined && e.Kind != moved && e.Kind != restarted {
		return nil
	}
	frame := r.History[len(r.History)-1]
	if frame.End != "" {
		return nil
	}
	player := r.Opponent
	if r.role(r.Creation.Player, r.round()) == frame.Turn {
		player = r.Creation.Player
	}
	userID := r.NotifyUsers[player]
	if userID == "" {
		return nil
	}
	return s.notify(userID, sequence, fmt.Sprintf("Itâ€™s your turn as the %s in game %s.", frame.Turn, id), "/games/hnefatafl/"+id)
}

func (s *Service) notify(userID string, sequence uint64, message, path string) error {
	data, err := json.Marshal(ntfy.Notification{
		ID: fmt.Sprintf("hnefatafl-%d", sequence), UserID: userID,
		Title: "Hnefatafl", Category: "game",
		Message:   message,
		Click:     "https://jst.dev" + path,
		CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	// Best effort. Gameplay never waits for a network call to ntfy.sh.
	return s.nc.Publish(ntfy.SubjectUserNotification, data)
}
