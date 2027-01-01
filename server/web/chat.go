package web

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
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
	notify "jst_dev/server/ntfy/api"
	tracing "jst_dev/server/phos/api"
)

const chatPath = "/api/chat/"

type chatBoundary struct {
	storage *nats.Conn
	Management
	store   *convo.Store
	nc      *nats.Conn
	updates *gameUpdates
	limits  *chatLimits
	secret  string
}

func (m Management) chatRoutes(ctx context.Context, mux *http.ServeMux, nc *nats.Conn, updates *gameUpdates, secret string) error {
	storage := m.roomStorage(nc)
	store, err := convo.Open(ctx, storage)
	if err != nil {
		return err
	}
	b := chatBoundary{storage: storage, Management: m, store: store, nc: nc, updates: updates, limits: &chatLimits{}, secret: secret}
	mux.HandleFunc("GET "+chatPath+"members", b.members)
	mux.HandleFunc("POST "+chatPath+"threads", b.threads)
	mux.HandleFunc("POST "+chatPath+"{room}/invite", b.threads)
	mux.HandleFunc("POST "+chatPath+"{room}/retry-notification", b.post)
	mux.HandleFunc("POST "+chatPath+"{room}/accept", b.membership)
	mux.HandleFunc("POST "+chatPath+"{room}/decline", b.membership)
	mux.HandleFunc("POST "+chatPath+"session", b.post)
	mux.HandleFunc("POST "+chatPath+"request", b.post)
	mux.HandleFunc("POST "+chatPath+"{room}/join", b.membership)
	mux.HandleFunc("POST "+chatPath+"{room}/leave", b.membership)
	mux.HandleFunc("GET "+chatPath+"live", b.live)
	mux.HandleFunc("GET "+chatPath+"reports", b.reports)
	mux.HandleFunc("POST "+chatPath+"{room}/file", b.upload)
	mux.HandleFunc("GET "+chatPath+"{room}/file/{message}", b.download)
	for _, op := range []string{"report", "hide", "close"} {
		mux.HandleFunc("POST "+chatPath+"{room}/"+op, b.control(op))
	}
	return nil
}

func chatIdentity(r *http.Request) string { return resolveVisitor(r).chatID() }

type chatCommand struct {
	Target string `json:"target,omitempty"`
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Text   string `json:"text,omitempty"`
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
	id := r.PathValue("room")
	retry := id != ""
	reopen := false
	actions := []string{rights.ChatRead, rights.ChatRequest}
	if retry {
		state, err := b.store.Read(r.Context(), id)
		if err != nil || state.Kind != api.Contact || state.Members[0] != chatIdentity(r) {
			accessError(w, rights.ErrDenied)
			return
		}
		if state.Closed {
			reopen = true
			actions = append(actions, rights.ChatClose)
		}
	} else {
		id = req.ID
	}
	if err := b.check(r, id, chatCommand{Kind: "request", ID: req.ID, Text: req.Name}, actions...); err != nil {
		accessError(w, err)
		return
	}
	if !b.allowed(r, "request") {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many requests", http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	token := uuid.NewString()
	var created bool
	var err error
	if retry {
		created, err = b.store.RetryNotification(ctx, id, chatIdentity(r), req.ID, digest(token), reopen)
	} else {
		created, err = b.store.Contact(ctx, id, chatIdentity(r), req.Name, digest(token))
	}
	if err != nil {
		if errors.Is(err, api.ErrTooSoon) {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Wait a minute before retrying.", http.StatusTooManyRequests)
			return
		}
		if errors.Is(err, api.ErrDenied) {
			accessError(w, rights.ErrDenied)
			return
		}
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
	// A repeated request returns the current status without sending another push.
	if created {
		data, _ := json.Marshal(ntfy.Notification{ID: req.ID, UserID: guestNotificationID, Title: "New Chat Request",
			Message: "Open to join the conversation.", Click: chatLink(id) + "#join=" + token, Category: "jst.dev", Priority: ntfy.PriorityHigh, NtfyTopic: "jst",
			Data: map[string]any{"room_id": id}, CreatedAt: time.Now()})
		reply, err := tracing.Request(ctx, b.nc, ntfy.SubjectNotification, data, 4*time.Second)
		published := err == nil && reply.Header.Get(micro.ErrorHeader) == ""
		finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		if err := b.store.FinishNotification(finish, id, req.ID, published); err != nil {
			http.Error(w, "Could not confirm notification", http.StatusServiceUnavailable)
			return
		}
	}
	room, err := b.store.Read(ctx, id)
	if err != nil {
		http.Error(w, "Could not read notification status", http.StatusServiceUnavailable)
		return
	}
	respJson(w, map[string]any{"room_id": id, "notified": room.Notification == "published"}, http.StatusOK)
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
				if game := api.GameID(room); game != "" {
					_, err = b.gameRole(r, game)
					if err == nil {
						err = b.store.GameReport(r.Context(), room, seq, false)
					}
				} else {
					err = b.store.Report(r.Context(), room, user, seq)
				}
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
				if api.GameID(room) != "" && op == "hide" {
					err = b.store.GameReport(r.Context(), room, seq, true)
				} else {
					err = b.store.Moderate(r.Context(), room, seq)
				}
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

func siteLink(path string) string {
	if os.Getenv("ENVIRONMENT") == "preview" {
		return "https://jst-dev-preview.fly.dev" + path
	}
	return "https://jst.dev" + path
}
func chatLink(id string) string { return siteLink("/chat/" + id) }

type chatRoom struct {
	Kind         string         `json:"kind,omitempty"`
	Participants []string       `json:"participants,omitempty"`
	Actors       []string       `json:"actors,omitempty"`
	InviteSlots  int            `json:"invite_slots,omitempty"`
	Notification string         `json:"notification,omitempty"`
	CanNotify    bool           `json:"can_notify,omitempty"`
	DraftScope   string         `json:"draft_scope,omitempty"`
	Activity     []api.Activity `json:"activity,omitempty"`
	CanLeave     bool           `json:"can_leave,omitempty"`
	CanBlock     bool           `json:"can_block,omitempty"`
	Transfer     string         `json:"transfer,omitempty"`
	Muted        bool           `json:"muted,omitempty"`
	Archived     bool           `json:"archived,omitempty"`
	Blocked      bool           `json:"blocked,omitempty"`
	Reopen       bool           `json:"reopen,omitempty"`
	First        string         `json:"first,omitempty"`
	Peer         string         `json:"peer,omitempty"`
	Seen         string         `json:"seen,omitempty"`
	Preview      string         `json:"preview,omitempty"`
	At           int64          `json:"at,omitempty"`
	Unread       int            `json:"unread,omitempty"`
	Latest       string         `json:"latest,omitempty"`

	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type chatRevision struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type chatReaction struct {
	Actor string `json:"actor"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
	Mine  bool   `json:"mine"`
}

type chatPost struct {
	Actor        string         `json:"actor,omitempty"`
	Reactions    []chatReaction `json:"reactions,omitempty"`
	ReplyTo      string         `json:"reply_to,omitempty"`
	ReplyAt      int64          `json:"reply_at,omitempty"`
	ReplyName    string         `json:"reply_name,omitempty"`
	ReplyText    string         `json:"reply_text,omitempty"`
	ReplyDeleted bool           `json:"reply_deleted,omitempty"`
	Deleted      bool           `json:"deleted,omitempty"`
	Revision     string         `json:"revision,omitempty"`
	EditedAt     int64          `json:"edited_at,omitempty"`
	Edited       bool           `json:"edited,omitempty"`
	Reaction     string         `json:"reaction,omitempty"`
	Other        string         `json:"other,omitempty"`
	File         bool           `json:"file,omitempty"`
	Image        bool           `json:"image,omitempty"`
	ID           string         `json:"id,omitempty"`
	Name         string         `json:"name,omitempty"`
	Role         string         `json:"role,omitempty"`
	Seq          string         `json:"seq"`
	Text         string         `json:"text"`
	Mine         bool           `json:"mine"`
	At           int64          `json:"at"`
}

type chatFrame struct {
	Actor      string         `json:"actor,omitempty"`
	Name       string         `json:"name,omitempty"`
	Target     string         `json:"target,omitempty"`
	Revision   string         `json:"revision,omitempty"`
	Versions   []chatRevision `json:"versions,omitempty"`
	Next       string         `json:"next,omitempty"`
	More       bool           `json:"more,omitempty"`
	Limit      int            `json:"limit,omitempty"`
	Kind       string         `json:"kind"`
	Rooms      []chatRoom     `json:"rooms,omitempty"`
	Messages   []chatPost     `json:"messages,omitempty"`
	Cutoff     int64          `json:"cutoff,omitempty"`
	Reset      bool           `json:"reset,omitempty"`
	CanInvite  bool           `json:"can_invite,omitempty"`
	CanRequest bool           `json:"can_request,omitempty"`
	CanSend    bool           `json:"can_send,omitempty"`
	CanClose   bool           `json:"can_close,omitempty"`
	Error      string         `json:"error,omitempty"`
	ID         string         `json:"id,omitempty"`
}

type chatSession struct {
	chatBoundary
	r                *http.Request
	conn             *websocket.Conn
	user, room, game string
	legacy           string
	actions          []string
	after            uint64
	limit            int
	editVersion      uint64
	replyFloor       uint64
	expiry           map[string]time.Time
	visible          map[string]uint64
}

func (s *chatSession) can(action string) bool { return slices.Contains(s.actions, action) }

func (s *chatSession) write(f chatFrame) bool {
	if f.Kind == "error" {
		frameError(s.r.Context())
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return socketWrite(s.r.Context(), s.conn.WriteJSON(f)) == nil
}

func (s *chatSession) participant(r api.State) string {
	if r.Member(s.legacy) && !r.Member(s.user) {
		return s.legacy
	}
	return s.user
}

// Offer a handoff only on the exact guest deep link. Never expose a list
// of guest chats to an account on a shared browser.
func (s *chatSession) claimable(r api.State) string {
	if s.room != r.ID || !s.can(rights.ChatRequest) || len(r.Members) == 0 || r.Member(s.user) || r.Former[s.user] != "" {
		return ""
	}
	v := resolveVisitor(s.r)
	if v.account == "" || v.invalid {
		return ""
	}
	for _, token := range []string{v.guest, v.oldChat} {
		if token != "" && r.Members[0] == "guest-"+digest(token) {
			return r.Members[0]
		}
	}
	return ""
}

func (s *chatSession) roomView(r api.State) (chatRoom, bool) {
	v := chatRoom{ID: r.ID, Name: r.Name, Status: "open", Kind: r.Kind}
	switch {
	case s.game != "":
		return v, r.ID == s.room
	case s.claimable(r) != "":
		return chatRoom{ID: r.ID, Status: "claim"}, true
	case r.Former[s.user] != "":
		return v, false
	case s.room == "" && r.Invited[s.user] != "" && !r.Closed && s.can(rights.ChatSend):
		v.Status = "invited"
		if name := r.Inviters[s.user]; name != "" {
			v.Name = name
		}
	case !r.Readable(s.participant(r)):
		if !r.Waiting() || !s.can(rights.ChatRespond) || s.store.Blocked(s.r.Context(), s.user, r.Members[0]) {
			return v, false
		}
		v.Status = "request"
		v.Name = chatDisplayName(r, r.Members[0])
	case r.Closed || r.Suspended:
		v.Status = "closed"
	case len(r.Invited) > 0 && len(r.Members) == 1:
		v.Status = "pending"
	case r.Waiting() || r.Kind == api.Contact && len(r.Members) == 1 && r.JoinHash != "":
		v.Status = "waiting"
	case !r.CanSend():
		v.Status = "inactive"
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

func (s *chatSession) sendGame(ctx context.Context, c chatCommand, replyTo uint64) error {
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
	return s.store.PostGame(ctx, s.room, api.Message{ID: c.ID, Sender: s.user, Name: name, Role: role, Text: c.Text, ReplyTo: replyTo})
}

func chatResponder(r api.State) string {
	if r.Responder == "" {
		return "Support"
	}
	return r.Responder
}

// Do not expose a site-wide account or cookie identifier to other participants.
func (b chatBoundary) chatActor(room, user string) string {
	return linkToken(b.secret, user, "chat-actor/"+room)
}

// The requester's free-form alias remains unverified even after a guest claim.
func chatDisplayName(r api.State, user string) string {
	if (r.Kind == api.Contact || r.Kind == "") && len(r.Members) > 0 && user == r.Members[0] {
		label := "Requester"
		if strings.HasPrefix(user, "guest-") {
			label = "Guest"
		}
		if r.Name == "Guest" || r.Name == "" {
			return label
		}
		return label + " · " + r.Name
	}
	if r.Kind != "" {
		return r.Names[user]
	}
	if prior := r.Former[user]; prior != "" {
		return prior + " (previous)"
	}
	return chatResponder(r)
}

// Only members receive previews, timestamps and unread counts.
func (s *chatSession) summary(r api.State, v *chatRoom) error {
	user := s.participant(r)
	seat := slices.Index(r.Members, user)
	if seat < 0 {
		return nil
	}
	if s.room != "" {
		v.DraftScope = linkToken(s.secret, user, "chat-draft/"+r.ID)
		for _, member := range r.Members {
			v.Actors = append(v.Actors, s.chatActor(r.ID, member))
		}
		if s.can(rights.ChatSend) && s.can(rights.ChatRequest) {
			v.InviteSlots = r.InviteSlots(user)
		}
	}
	if r.Kind == api.Contact || r.Kind == "" {
		v.Name = chatDisplayName(r, r.Members[0])
	}
	if r.Kind != "" {
		var others []string
		for _, id := range r.Members {
			name := chatDisplayName(r, id)
			v.Participants = append(v.Participants, name)
			if id != user {
				others = append(others, name)
			}
		}
		if len(r.Invited) > 0 {
			var pending []string
			for _, name := range r.Invited {
				pending = append(pending, name+" (invited)")
			}
			slices.Sort(pending)
			others = append(others, pending...)
		}
		if len(others) == 0 && r.Kind != api.Contact {
			others = []string{"No other participants"}
		}
		v.Peer = strings.Join(others, ", ")
		v.CanLeave = r.Kind == api.Contact && seat != 0 || r.Kind == api.Group
		if s.room != "" {
			for _, event := range r.Activity {
				if time.UnixMilli(event.At).Add(api.Retention).After(time.Now()) {
					v.Activity = append(v.Activity, event)
				}
			}
		}
	} else if len(r.Members) == 2 {
		v.Peer = v.Name
		if seat == 0 {
			v.Peer = chatResponder(r)
		}
	}
	v.CanBlock = (r.Kind == "" || r.Kind == api.Direct) && len(r.Members) == 2
	if r.Kind == "" && !r.Closed && !r.Suspended && !r.Reported && len(r.Members) == 2 {
		if r.Transfer {
			v.Transfer = "offered"
			if seat == 0 {
				v.Transfer = "approve"
			}
		} else if seat == 1 && s.can(rights.ChatRespond) && len(r.Former) < 8 {
			v.Transfer = "available"
		}
	}
	cursors, err := s.store.Positions(s.r.Context(), r)
	if err != nil {
		return err
	}
	if len(r.Members) == 2 && cursors[1-seat] > 0 {
		v.Seen = strconv.FormatUint(cursors[1-seat], 10)
	}
	v.Muted = r.Muted[seat]
	v.Archived = r.Archived[seat]
	v.Blocked = r.Blocked[seat]
	v.Reopen = r.Kind != api.Direct && !r.Suspended && r.Closed && r.ClosedBy == user && !r.Reported && s.can(rights.ChatClose)
	if r.Kind == api.Contact && seat == 0 && len(r.Members) == 1 {
		now := time.Now()
		v.CanNotify = r.CanNotify(user, now) && s.can(rights.ChatRequest) && (!r.Closed || v.Reopen)
		v.Reopen = false
		if !r.Closed && !r.Suspended {
			v.Notification = r.NotificationStatus(now)
		}
	}
	posts, _ := r.HistoryWindow().Since(0, time.Now())
	for _, p := range posts {
		if !p.Deleted && p.Sender != user && p.Seq > cursors[seat] {
			v.Unread++
			v.Latest = strconv.FormatUint(p.Seq, 10)
			if v.First == "" {
				v.First = v.Latest
			}
		}
	}
	if s.room == "" {
		delete(s.expiry, r.ID)
		if len(posts) > 0 {
			s.expiry[r.ID] = posts[0].At.Add(api.Retention)
		}
	}
	if len(posts) > 0 {
		last := posts[len(posts)-1]
		v.At = last.At.UnixMilli()
		text := strings.Join(strings.Fields(last.Text), " ")
		if runes := []rune(text); len(runes) > 100 {
			text = string(runes[:100]) + "…"
		}
		if last.Deleted {
			text = "Message deleted"
		} else if last.Sender == user {
			text = "You · " + text
		}
		v.Preview = text
	}
	return nil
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
	f := chatFrame{Kind: "ready", CanInvite: s.room == "" && userIDFromRequest(s.r) != "" && s.can(rights.ChatSend) && s.can(rights.ChatRequest), CanRequest: s.game == "" && s.can(rights.ChatRequest)}
	if !initial {
		f.Kind = "update"
	}
	if s.room != "" && len(rows) == 0 {
		return s.denied()
	}
	for _, r := range rows {
		if s.game != "" {
			var err error
			r, err = s.store.GameFlags(s.r.Context(), r)
			if err != nil {
				return false
			}
		}
		v, ok := s.roomView(r)
		if !ok {
			if s.room != "" {
				return s.denied()
			}
			if s.visible[r.ID] != 0 {
				delete(s.visible, r.ID)
				delete(s.expiry, r.ID)
				return s.write(chatFrame{Kind: "remove", ID: r.ID})
			}
			continue
		}
		// A waiting responder should not learn when a private message arrives.
		if (v.Status == "request" || v.Status == "claim" || v.Status == "invited") && s.visible[r.ID] != 0 {
			continue
		}
		if v.Status != "request" && v.Status != "claim" && v.Status != "invited" && s.game == "" {
			if err := s.summary(r, &v); err != nil {
				return false
			}
		}
		previous := s.visible[r.ID]
		s.visible[r.ID] = r.Version
		f.Rooms = append(f.Rooms, v)
		if s.room == "" || v.Status == "request" || v.Status == "claim" || v.Status == "invited" {
			continue
		}
		s.user = s.participant(r)
		f.CanSend = r.CanSend() && s.can(rights.ChatSend)
		f.CanClose = !r.Closed && !r.Suspended && r.Member(s.user) && s.can(rights.ChatClose) && r.Kind != api.Group && (r.Kind != api.Contact || s.user == r.Members[0])
		now := time.Now()
		f.Cutoff = now.Add(-api.Retention).UnixMilli()
		if s.game == "" {
			r = r.HistoryWindow()
		}
		all, _ := r.Since(0, now)
		if s.game == "" {
			if limit := chatPageThrough(all, v.First); limit > s.limit {
				s.limit = limit
				s.after = 0
			}
			f.More = len(all) > s.limit
			f.Limit = s.limit
			// Rebuild on message mutations, including a reconnect to an edited thread.
			if s.editVersion != r.EditVersion || previous != r.Version && (previous != 0 || len(r.Reactions) > 0) || initial && s.limit > api.Window {
				s.after = 0
			}
			s.editVersion = r.EditVersion
		}
		sources := s.replySources(all, initial)
		if v.Notification == "publishing" {
			s.scheduleRefresh(time.UnixMilli(r.NotifyAt).Add(15 * time.Second))
		}
		posts, reset := r.Since(s.after, now)
		if len(posts) > s.limit {
			posts = posts[len(posts)-s.limit:]
			reset = true
		}
		f.Reset = reset
		for _, p := range posts {
			s.after = p.Seq
			ownID := ""
			if p.Sender == s.user {
				ownID = p.ID
			}
			if s.game == "" {
				p.Name = chatDisplayName(r, p.Sender)
			}
			post := chatPost{
				Actor:   s.chatActor(r.ID, p.Sender),
				Deleted: p.Deleted, Edited: p.Edited, File: p.File != "", Image: p.Image,
				ID: ownID, Seq: strconv.FormatUint(p.Seq, 10), Text: p.Text,
				Mine: p.Sender == s.user, At: p.At.UnixMilli(), Name: p.Name, Role: p.Role,
			}
			if pair, ok := r.Reactions[p.Seq]; ok && !p.Deleted {
				var other []string
				for i, member := range r.Members {
					if pair[i] == "" {
						continue
					}
					mine := member == s.user
					post.Reactions = append(post.Reactions, chatReaction{
						Actor: s.chatActor(r.ID, member), Name: chatDisplayName(r, member), Emoji: pair[i], Mine: mine,
					})
					if mine {
						post.Reaction = pair[i]
					} else {
						other = append(other, pair[i])
					}
				}
				post.Other = strings.Join(other, " ")
			}
			if !p.Deleted && p.ReplyTo != 0 {
				post.setReply(r, p.ReplyTo, sources[p.ReplyTo])
			}
			if p.Edited {
				post.EditedAt = p.EditedAt.UnixMilli()
				post.Revision = strconv.FormatUint(p.Revision, 10)
			}
			f.Messages = append(f.Messages, post)
		}
	}
	// Hidden metadata changes should generate no traffic for an unrelated directory.
	if !initial && len(f.Rooms) == 0 {
		return true
	}
	return s.write(f)
}

func (s *chatSession) denied() bool {
	eventFor(s.r.Context()).fail("chat_denied")
	s.write(chatFrame{Kind: "denied", Error: "This chat is unavailable."})
	return false
}

// Describe the attempted action without exposing storage errors or why a
// particular message or participant is unavailable.
func chatActionError(kind string, err error) string {
	if errors.Is(err, api.ErrConflict) {
		return "The chat changed. Check the latest updates and try again."
	}
	switch kind {
	case "send":
		if errors.Is(err, api.ErrInvalid) {
			return "Enter a message of up to 4096 bytes."
		}
		return "Could not confirm delivery. Check the chat before choosing Retry."
	case "edit":
		if errors.Is(err, api.ErrInvalid) {
			return "Enter different text of up to 4096 bytes to save your edit."
		}
		return "Could not save your edit. Check that your message is still available to edit."
	case "delete":
		return "Could not delete this message. You can only delete your own messages in an open chat."
	case "react":
		if errors.Is(err, api.ErrInvalid) {
			return "Choose a reaction from the message menu."
		}
		return "Could not update your reaction. Check that the message is still available and try again."
	case "respond":
		return "Could not join this chat. Check your chat list and try again."
	case "close":
		return "Could not close this chat. If it is still open, try again."
	case "reopen":
		return "Could not reopen this chat. Check your chat list and try again."
	case "transfer", "accept", "cancel":
		return "Could not update the transfer. Check the latest transfer request and try again."
	case "mute", "unmute":
		return "Could not change notifications for this chat. Try again in a moment."
	case "archive", "restore":
		return "Could not move this chat. Check your chat list and try again."
	case "block", "unblock":
		return "Could not update the block. Check the chat options and try again."
	default:
		return "Could not save your changes. Try again in a moment."
	}
}

func (s *chatSession) command(c chatCommand) bool {
	ctx, cancel := context.WithTimeout(s.r.Context(), 5*time.Second)
	defer cancel()
	switch c.Kind {
	case "typing", "read":
		if !s.allowed(s.r, c.Kind) {
			return true
		}
	default:
		if !s.allowed(s.r, "send") {
			return s.write(chatFrame{Kind: "error", ID: c.ID, Error: "Too many requests at once. Wait a few seconds and try again."})
		}
	}
	if c.Kind == "read" && s.room != "" && s.game == "" {
		if s.check(s.r.WithContext(ctx), s.room, c, rights.ChatRead) != nil {
			return s.denied()
		}
		seq, err := strconv.ParseUint(c.Text, 10, 64)
		if err != nil || seq == 0 {
			return false
		}
		err = s.store.MarkRead(ctx, s.room, s.user, seq)
		return err == nil || errors.Is(err, api.ErrDenied)
	}
	if s.game == "" && s.room != "" {
		switch c.Kind {
		case "claim", "transfer", "accept", "cancel", "older", "history", "mute", "unmute", "archive", "restore", "block", "unblock", "reopen", "edit", "delete", "react":
			return s.change(ctx, c)
		}
	}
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
		var name string
		name, err = s.Users.Username(ctx, s.user)
		if err == nil {
			err = s.store.RespondAs(ctx, s.room, s.user, name)
		}
	case "close":
		err = s.store.Close(ctx, s.room, s.user)
	case "send":
		var replyTo uint64
		if c.Target != "" {
			replyTo, err = strconv.ParseUint(c.Target, 10, 64)
			if err != nil || replyTo == 0 {
				err = api.ErrReply
				break
			}
		}
		if s.game != "" {
			err = s.sendGame(ctx, c, replyTo)
		} else {
			var recipients []string
			recipients, err = s.store.Send(ctx, s.room, api.Message{ID: c.ID, Sender: s.user, Text: c.Text, ReplyTo: replyTo})
			if err == nil {
				s.notifyReply(s.room, c.ID, recipients)
			}
		}
	case "typing":
		return s.store.Typing(ctx, s.room, s.user) == nil
	}
	if err != nil {
		if errors.Is(err, api.ErrReply) {
			return s.write(chatFrame{Kind: "error", ID: c.ID, Target: c.Target, Error: "The original message is unavailable. Send your reply as a new message."})
		}
		if errors.Is(err, api.ErrDenied) || errors.Is(err, rights.ErrDenied) {
			return s.denied()
		}
		return s.write(chatFrame{Kind: "error", ID: c.ID, Error: chatActionError(c.Kind, err)})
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
	if e := eventFor(r.Context()); e != nil {
		switch {
		case id == "":
			e.mode = "inbox"
		case s.game != "":
			e.mode = "game"
		default:
			e.mode = "room"
		}
	}
	s.visible = map[string]uint64{}
	s.expiry = map[string]time.Time{}
	s.limit = api.Window
	if id != "" && s.game == "" {
		n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		s.limit = max(api.Window, min(n, api.History))
	}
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
	reads, err := b.store.WatchReads(ctx, id)
	if err != nil {
		return
	}
	rows, changes, err := b.store.Watch(ctx, id)
	if err != nil || !s.update(rows, true) {
		return
	}
	var pulses, presence <-chan string
	if id != "" && s.game == "" {
		pulses = b.store.ListenTyping(ctx, id)
		presence = b.store.ListenPresence(ctx, id)
	}
	commands := make(chan chatCommand)
	conn.SetReadLimit(16 << 10)
	go func() {
		defer cancel()
		for {
			var cmd chatCommand
			err := conn.ReadJSON(&cmd)
			socketRead(ctx, err)
			if err != nil {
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
	var lastTyping, lastPulse, lastActive time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			for room, expiry := range s.expiry {
				if now.Before(expiry) {
					continue
				}
				r, err := b.store.Read(ctx, room)
				if err != nil || !s.update([]api.State{r}, false) {
					return
				}
			}
			if !s.write(chatFrame{Kind: "ping", Cutoff: time.Now().Add(-api.Retention).UnixMilli()}) {
				return
			}
		case <-positions:
			if _, err := b.gameRole(s.r, s.game); err != nil {
				s.denied()
				return
			}
		case room, ok := <-reads:
			if !ok {
				return
			}
			if s.visible[room] == 0 && room != s.room {
				continue
			}
			r, err := b.store.Read(ctx, room)
			if err != nil || !s.update([]api.State{r}, false) {
				return
			}
		case state, ok := <-changes:
			if !ok || !s.update([]api.State{state}, false) {
				return
			}
		case pulse := <-presence:
			state, sender, ok := strings.Cut(pulse, ":")
			if !ok || sender == s.user {
				continue
			}
			r, err := b.store.Read(ctx, id)
			if err != nil || r.Closed || r.Suspended || len(r.Members) != 2 || !r.Member(sender) || !r.Member(s.user) {
				continue
			}
			// A background tab should not override an active one.
			if state == "online" {
				lastActive = time.Now()
			} else if state != "away" || time.Since(lastActive) < 13*time.Second {
				continue
			}
			if !s.write(chatFrame{Kind: state}) {
				return
			}
		case sender := <-pulses:
			if sender == s.user {
				continue
			}
			state, err := b.store.Read(ctx, id)
			if err == nil && state.CanSend() && state.Member(s.user) && state.Member(sender) && !s.write(chatFrame{Kind: "typing", Actor: s.chatActor(id, sender), Name: chatDisplayName(state, sender)}) {
				return
			}
		case c := <-commands:
			if c.Kind == "presence" {
				if presence == nil || time.Since(lastPulse) < time.Second || c.Text != "online" && c.Text != "away" {
					continue
				}
				lastPulse = time.Now()
				r, err := b.store.Read(ctx, id)
				if err == nil && !r.Closed && !r.Suspended && len(r.Members) == 2 && r.Member(s.user) {
					_ = b.storage.Publish(api.Prefix+id+".presence", []byte(c.Text+":"+s.user))
				}
				continue
			}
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

func (s *chatSession) change(ctx context.Context, c chatCommand) bool {
	actions := []string{rights.ChatRead}
	switch c.Kind {
	case "claim":
		actions = append(actions, rights.ChatRequest)
	case "transfer":
		actions = append(actions, rights.ChatRespond)
	case "edit", "delete", "react":
		actions = append(actions, rights.ChatSend)
	case "block", "unblock", "reopen":
		actions = append(actions, rights.ChatClose)
	}
	if s.check(s.r.WithContext(ctx), s.room, c, actions...) != nil {
		return s.denied()
	}
	if c.Kind == "claim" {
		r, err := s.store.Read(ctx, s.room)
		if err != nil {
			return s.denied()
		}
		guest := s.claimable(r)
		if guest == "" || s.store.Claim(ctx, s.room, guest, s.user) != nil {
			return s.denied()
		}
	} else if c.Kind == "older" || c.Kind == "history" {
		r, err := s.store.Read(ctx, s.room)
		if err != nil || !r.Member(s.user) {
			return s.denied()
		}
		if c.Kind == "history" {
			return s.history(r, c)
		}
		if c.Target == "" {
			s.limit = min(api.History, s.limit+api.Window)
		} else {
			posts, _ := r.HistoryWindow().Since(0, time.Now())
			limit := chatPageThrough(posts, c.Target)
			if limit == 0 {
				return s.write(chatFrame{Kind: "error", ID: c.ID, Target: c.Target, Error: "The original message is unavailable. It may have expired or been removed."})
			}
			s.limit = max(s.limit, limit)
		}
		s.after = 0
		if !s.update([]api.State{r}, false) {
			return false
		}
	} else {
		seq, _ := strconv.ParseUint(c.Target, 10, 64)
		if err := s.store.Change(ctx, s.room, s.user, c.Kind, seq, c.ID, c.Text); err != nil {
			return s.write(chatFrame{Kind: "error", ID: c.ID, Error: chatActionError(c.Kind, err)})
		}
	}
	return s.write(chatFrame{Kind: "ack", ID: c.ID})
}

func (b chatBoundary) notifyReply(room, id string, recipients []string) {
	for _, recipient := range recipients {
		if recipient != "" && !strings.HasPrefix(recipient, "guest-") {
			// Personal delivery honors the recipient's saved opt-in. Never include chat text.
			data, e := json.Marshal(notify.Notification{ID: "chat-" + id + "-" + digest(recipient), UserID: recipient, Category: "chat", Title: "Chat", Message: "You have a new message.", Click: chatLink(room), CreatedAt: time.Now()})
			if e == nil {
				_ = b.nc.Publish(notify.SubjectUserNotification, data)
			}
		}
	}
}

// Send earlier text only to a current member explicitly inspecting this post.
// The next cursor is a revision number, so new edits cannot shift a page.
func (s *chatSession) history(r api.State, c chatCommand) bool {
	seq, _ := strconv.ParseUint(c.Target, 10, 64)
	p, ok := r.FindVisible(seq)
	unavailable := chatFrame{Kind: "error", ID: c.ID, Error: "No edit history is available. The message may have expired or been removed."}
	if !ok || p.Previous == nil {
		return s.write(unavailable)
	}
	version := p.Previous
	if c.Text != "" {
		cursor, _ := strconv.ParseUint(c.Text, 10, 64)
		for version != nil && version.Seq != cursor {
			version = version.Previous
		}
		if version == nil {
			return s.write(unavailable)
		}
	}
	f := chatFrame{Kind: "history", ID: c.ID, Target: c.Target, Revision: strconv.FormatUint(p.Revision, 10)}
	for ; version != nil; version = version.Previous {
		if len(f.Versions) == api.Window {
			f.Next = strconv.FormatUint(version.Seq, 10)
			break
		}
		f.Versions = append(f.Versions, chatRevision{Text: version.Text, At: version.At.UnixMilli()})
	}
	return s.write(f)
}
