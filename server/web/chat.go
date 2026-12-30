package web

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/convo"
	"jst_dev/server/convo/api"
	gameapi "jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/ntfy"
	tracing "jst_dev/server/phos/api"
)

const chatPath = "/api/chat/"

type chatBoundary struct {
	Management
	store   *convo.Store
	nc      *nats.Conn
	updates *gameUpdates
}

func (m Management) chatRoutes(ctx context.Context, mux *http.ServeMux, nc *nats.Conn, updates *gameUpdates) error {
	store, err := convo.Open(ctx, nc)
	if err != nil {
		return err
	}
	b := chatBoundary{m, store, nc, updates}
	mux.HandleFunc("POST "+chatPath+"session", b.post)
	mux.HandleFunc("POST "+chatPath+"request", b.post)
	mux.HandleFunc("GET "+chatPath+"live", b.live)
	mux.HandleFunc("GET "+chatPath+"reports", b.reports)
	for _, op := range []string{"report", "hide", "close"} {
		mux.HandleFunc("POST "+chatPath+"{room}/"+op, b.control(op))
	}
	return nil
}

func chatIdentity(r *http.Request) string { return resolveVisitor(r).chatID() }

type chatCommand struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
}

func (b chatBoundary) check(r *http.Request, room string, c chatCommand, actions ...string) error {
	user := chatIdentity(r)
	if user == "" {
		return rights.ErrDenied
	}
	data, err := json.Marshal(struct {
		User    string
		Command chatCommand
	}{user, c})
	if err != nil {
		return err
	}
	subject := userIDFromRequest(r)
	guest := subject == ""
	if guest {
		subject = access.ChatGuest
	}
	for _, action := range actions {
		path := []string{"chat", "room"}
		if action == rights.ChatRequest {
			path = []string{"chat", "request", subject}
		}
		if action == rights.ChatClose {
			path = append(path, subject)
		}
		if room != "" {
			path = append(path, room)
		}
		if guest {
			err = b.authorizeGuest(r, subject, path, data, action)
		} else {
			err = b.authorize(r, path, data, action)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (b chatBoundary) post(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		http.Error(w, "Invalid origin or content type", 403)
		return
	}
	if r.URL.Path == chatPath+"session" {
		ensureVisitor(w, r)
		return
	}
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	if err := b.check(r, req.ID, chatCommand{Kind: "request", ID: req.ID, Text: req.Name}, rights.ChatRead, rights.ChatRequest); err != nil {
		accessError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	created, err := b.store.Request(ctx, req.ID, chatIdentity(r), req.Name)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, api.ErrInvalid) {
			status = http.StatusBadRequest
		}
		if errors.Is(err, api.ErrConflict) {
			status = http.StatusConflict
		}
		http.Error(w, "Unable to open chat", status)
		return
	}
	// A failed push must not orphan the request or create another room on retry.
	notified := false
	if created {
		data, _ := json.Marshal(ntfy.Notification{ID: req.ID, UserID: guestNotificationID, Title: "New Chat Request",
			Message: "New chat request: https://jst.dev/chat/" + req.ID, Category: "jst.dev", Priority: ntfy.PriorityHigh, NtfyTopic: "jst",
			Data: map[string]any{"room_id": req.ID}, CreatedAt: time.Now()})
		reply, err := tracing.Request(ctx, b.nc, ntfy.SubjectNotification, data, 4*time.Second)
		notified = err == nil && reply.Header.Get(micro.ErrorHeader) == ""
	}
	respJson(w, map[string]any{"room_id": req.ID, "notified": notified}, http.StatusOK)
}

func (b chatBoundary) reports(w http.ResponseWriter, r *http.Request) {
	privateAccess(w)
	path := []string{"chat", "room", "reported"}
	closeRoom := b.authorize(r, path, []byte("reports"), rights.ChatClose) == nil
	hide := b.authorize(r, path, []byte("reports"), rights.ChatHide) == nil
	if !hide && !closeRoom {
		accessError(w, rights.ErrDenied)
		return
	}
	reports, err := b.store.Reports(r.Context(), closeRoom, hide)
	if err != nil {
		accessError(w, err)
		return
	}
	respJson(w, reports, http.StatusOK)
}

func (b chatBoundary) control(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateAccess(w)
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
			accessError(w, rights.ErrDenied)
			return
		}
		room, post := r.PathValue("room"), r.URL.Query().Get("message")
		var seq uint64
		var err error
		if post != "" {
			seq, err = strconv.ParseUint(post, 10, 64)
			if err != nil || seq == 0 || strconv.FormatUint(seq, 10) != post {
				http.Error(w, "Invalid post", 400)
				return
			}
		}
		if op == "report" {
			err = b.check(r, room, chatCommand{Kind: op, ID: post}, rights.ChatRead)
			if err == nil {
				user := chatIdentity(r)
				if old := resolveVisitor(r).oldChatID(); old != "" {
					if state, e := b.store.Read(r.Context(), room); e == nil && state.Member(old) {
						user = old
					}
				}
				err = b.store.Report(r.Context(), room, user, seq)
			}
		} else {
			if (op == "hide") != (seq != 0) {
				http.Error(w, "Invalid target", 400)
				return
			}
			path := []string{"chat", "room", "reported", room}
			action := rights.ChatClose
			if op == "hide" {
				path = append(path, "message", post)
				action = rights.ChatHide
			}
			err = b.authorize(r, path, []byte(r.URL.RequestURI()), action)
			if err == nil {
				err = b.store.Moderate(r.Context(), room, seq)
			}
		}
		if errors.Is(err, api.ErrDenied) {
			err = rights.ErrDenied
		}
		if errors.Is(err, api.ErrConflict) {
			err = rights.ErrConflict
		}
		if err != nil {
			accessError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type chatRoom struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type chatPost struct {
	Name string `json:"name,omitempty"`
	Role string `json:"role,omitempty"`
	Seq  string `json:"seq"`
	Text string `json:"text"`
	Mine bool   `json:"mine"`
	At   int64  `json:"at"`
}

type chatFrame struct {
	Kind       string     `json:"kind"`
	Rooms      []chatRoom `json:"rooms,omitempty"`
	Messages   []chatPost `json:"messages,omitempty"`
	Cutoff     int64      `json:"cutoff,omitempty"`
	Reset      bool       `json:"reset,omitempty"`
	CanRequest bool       `json:"can_request,omitempty"`
	CanSend    bool       `json:"can_send,omitempty"`
	CanClose   bool       `json:"can_close,omitempty"`
	Error      string     `json:"error,omitempty"`
	ID         string     `json:"id,omitempty"`
}

type chatSession struct {
	chatBoundary
	r                *http.Request
	conn             *websocket.Conn
	user, room, game string
	legacy           string
	actions          []string
	after            uint64
	visible          map[string]uint64
}

func (s *chatSession) can(action string) bool { return slices.Contains(s.actions, action) }

func (s *chatSession) write(f chatFrame) bool {
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return s.conn.WriteJSON(f) == nil
}

func (s *chatSession) participant(r api.State) string {
	if r.Member(s.legacy) && !r.Member(s.user) {
		return s.legacy
	}
	return s.user
}

func (s *chatSession) roomView(r api.State) (chatRoom, bool) {
	v := chatRoom{ID: r.ID, Name: r.Name, Status: "open"}
	switch {
	case s.game != "":
		return v, r.ID == s.room
	case !r.Readable(s.participant(r)):
		if !r.Waiting() || !s.can(rights.ChatRespond) {
			return v, false
		}
		v.Status = "request"
	case r.Closed:
		v.Status = "closed"
	case r.Waiting():
		v.Status = "waiting"
	}
	return v, true
}

// Read the current seat through the game service, including on reconnect.
// A chat subscription is never proof of a player's or spectator's access.
func (b chatBoundary) gameRole(r *http.Request, id string) (string, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	req := gameRequest(r)
	req.ID, req.RoleOnly = id, true
	path := []string{"game", "hnefatafl", id}
	data, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	if err = b.authorizeGame(r.WithContext(ctx), path, data, rights.GameLive); err != nil {
		return "", err
	}
	result, err := gameapi.Call(ctx, b.nc, gameapi.Get, req)
	if err != nil {
		return "", err
	}
	if result.Error != "" || result.View == nil || result.View.Role == "" {
		return "", rights.ErrDenied
	}
	if result.View.Role == "spectator" {
		if err = b.authorizeGame(r.WithContext(ctx), path, data, rights.GameWatch); err != nil {
			return "", err
		}
	}
	return result.View.Role, nil
}

func (s *chatSession) sendGame(ctx context.Context, c chatCommand) error {
	name := "Guest " + strings.ToUpper(digest(s.room + "/" + s.user)[:5])
	if id := userIDFromRequest(s.r); id != "" {
		username, err := s.Users.Username(ctx, id)
		if err != nil {
			return err
		}
		name = username
	}
	role, err := s.gameRole(s.r.WithContext(ctx), s.game)
	if err != nil {
		return err
	}
	return s.store.PostGame(ctx, s.room, api.Message{ID: c.ID, Sender: s.user, Name: name, Role: role, Text: c.Text})
}

// Send only the selected room's suffix. A responder sees request metadata
// before joining, never the requester's history or typing.
func (s *chatSession) update(rows []api.State, initial bool) bool {
	if s.game != "" {
		if !initial && s.check(s.r, s.room, chatCommand{Kind: "watch"}, rights.ChatRead) != nil {
			return s.denied()
		}
		if _, err := s.gameRole(s.r, s.game); err != nil {
			return s.denied()
		}
	}
	f := chatFrame{Kind: "ready", CanRequest: s.game == "" && s.can(rights.ChatRequest)}
	if !initial {
		f.Kind = "update"
	}
	if s.room != "" && len(rows) == 0 {
		return s.denied()
	}
	for _, r := range rows {
		v, ok := s.roomView(r)
		if !ok {
			if s.room != "" {
				return s.denied()
			}
			if s.visible[r.ID] != 0 {
				delete(s.visible, r.ID)
				return s.write(chatFrame{Kind: "remove", ID: r.ID})
			}
			continue
		}
		// A waiting responder should not learn when a private message arrives.
		if v.Status == "request" && s.visible[r.ID] != 0 {
			continue
		}
		s.visible[r.ID] = r.Version
		f.Rooms = append(f.Rooms, v)
		if s.room == "" || v.Status == "request" {
			continue
		}
		s.user = s.participant(r)
		f.CanSend = !r.Closed && s.can(rights.ChatSend)
		f.CanClose = !r.Closed && r.Member(s.user) && s.can(rights.ChatClose)
		now := time.Now()
		f.Cutoff = now.Add(-api.Retention).UnixMilli()
		posts, reset := r.Since(s.after, now)
		f.Reset = reset
		for _, p := range posts {
			s.after = p.Seq
			f.Messages = append(f.Messages, chatPost{Seq: strconv.FormatUint(p.Seq, 10), Text: p.Text, Mine: p.Sender == s.user, At: p.At.UnixMilli(), Name: p.Name, Role: p.Role})
		}
	}
	// Hidden metadata changes should generate no traffic for an unrelated directory.
	if !initial && len(f.Rooms) == 0 {
		return true
	}
	return s.write(f)
}

func (s *chatSession) denied() bool {
	s.write(chatFrame{Kind: "denied", Error: "This chat is unavailable."})
	return false
}

func (s *chatSession) command(c chatCommand) bool {
	ctx, cancel := context.WithTimeout(s.r.Context(), 5*time.Second)
	defer cancel()
	action := map[string]string{"respond": rights.ChatRespond, "close": rights.ChatClose, "send": rights.ChatSend, "typing": rights.ChatSend}[c.Kind]
	if s.room == "" || action == "" || s.game != "" && c.Kind != "send" {
		return s.denied()
	}
	if err := s.check(s.r.WithContext(ctx), s.room, c, rights.ChatRead, action); err != nil {
		return s.denied()
	}
	var err error
	switch c.Kind {
	case "respond":
		err = s.store.Respond(ctx, s.room, s.user)
	case "close":
		err = s.store.Close(ctx, s.room, s.user)
	case "send":
		if s.game != "" {
			err = s.sendGame(ctx, c)
		} else {
			err = s.store.Post(ctx, s.room, api.Message{ID: c.ID, Sender: s.user, Text: c.Text})
		}
	case "typing":
		return s.store.Typing(ctx, s.room, s.user) == nil
	}
	if err != nil {
		if errors.Is(err, api.ErrDenied) || errors.Is(err, rights.ErrDenied) {
			return s.denied()
		}
		return s.write(chatFrame{Kind: "error", ID: c.ID, Error: "Unable to save. Check the conversation and retry."})
	}
	return s.write(chatFrame{Kind: "ack", ID: c.ID})
}

func (b chatBoundary) live(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	id := r.URL.Query().Get("room")
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	s := chatSession{chatBoundary: b, r: r, conn: conn, user: chatIdentity(r), legacy: resolveVisitor(r).oldChatID(), room: id, game: api.GameID(id), after: after}
	s.visible = map[string]uint64{}
	subject := userIDFromRequest(r)
	if subject == "" {
		subject = access.ChatGuest
	}
	s.actions, err = b.Grants.Permissions(r.Context(), subject)
	if err != nil || s.user == "" || !s.can(rights.ChatRead) {
		s.denied()
		return
	}
	var positions <-chan gameapi.Update
	if s.game != "" {
		listener, stop := b.updates.listen(s.game, true)
		defer stop()
		positions = listener.positions
	}
	actions := []string{rights.ChatRead}
	if s.game == "" && s.can(rights.ChatRespond) {
		actions = append(actions, rights.ChatRespond)
	}
	check := func(ctx context.Context) error {
		if err := b.check(r.WithContext(ctx), id, chatCommand{Kind: "watch"}, actions...); err != nil {
			return err
		}
		if s.game != "" {
			_, err := b.gameRole(r.WithContext(ctx), s.game)
			return err
		}
		return nil
	}
	// update checks the game seat immediately before delivering the initial window.
	if b.check(r, id, chatCommand{Kind: "watch"}, actions...) != nil {
		s.denied()
		return
	}
	ctx, cancel := streamContext(r, check)
	defer cancel()
	s.r = r.WithContext(ctx)
	rows, changes, err := b.store.Watch(ctx, id)
	if err != nil || !s.update(rows, true) {
		return
	}
	var pulses <-chan string
	if id != "" && s.game == "" {
		pulses = b.store.ListenTyping(ctx, id)
	}
	commands := make(chan chatCommand)
	conn.SetReadLimit(16 << 10)
	go func() {
		defer cancel()
		for {
			var cmd chatCommand
			if conn.ReadJSON(&cmd) != nil {
				return
			}
			select {
			case commands <- cmd:
			case <-ctx.Done():
				return
			}
		}
	}()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	var lastTyping time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.write(chatFrame{Kind: "ping", Cutoff: time.Now().Add(-api.Retention).UnixMilli()}) {
				return
			}
		case <-positions:
			if _, err := b.gameRole(s.r, s.game); err != nil {
				s.denied()
				return
			}
		case state, ok := <-changes:
			if !ok || !s.update([]api.State{state}, false) {
				return
			}
		case sender := <-pulses:
			if sender == s.user {
				continue
			}
			state, err := b.store.Read(ctx, id)
			if err == nil && !state.Closed && state.Readable(s.user) && state.Readable(sender) && !s.write(chatFrame{Kind: "typing"}) {
				return
			}
		case c := <-commands:
			if c.Kind == "typing" {
				if time.Since(lastTyping) < time.Second {
					continue
				}
				lastTyping = time.Now()
			}
			if !s.command(c) {
				return
			}
		}
	}
}
