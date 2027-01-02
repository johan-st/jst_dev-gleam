package web

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/games/hnefatafl/ai"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
)

const gamePath = "/api/games/hnefatafl/"

// Raw link credentials stay off NATS. New rooms use an account-specific key.
func linkToken(session, id, kind string) string {
	h := hmac.New(sha256.New, []byte(session))
	h.Write([]byte(kind + "/" + id))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func digest(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type gameCommand struct {
	Mode            string       `json:"mode"`
	MemberKey       string       `json:"member_key"`
	Username        string       `json:"username"`
	InviteVersion   int          `json:"invite_version"`
	Side            rules.Side   `json:"side"`
	Computer        bool         `json:"computer,omitempty"`
	Settings        *ai.Settings `json:"settings,omitempty"`
	SettingsVersion int          `json:"settings_version,omitempty"`
	SourceRound     int          `json:"source_round,omitempty"`
	Token           string       `json:"token"`
	CommandID       string       `json:"command_id"`
	ExpectedMove    *int         `json:"expected_move"`
	Round           int          `json:"round"`
	Action          string       `json:"action"`
	RematchVersion  int          `json:"rematch_version"`
	rules.Move
}

// Record only the optimistic concurrency counters relevant to this operation.
// In particular, never attach the command, a link token or a member selector.
func (input gameCommand) counters(op string) []slog.Attr {
	var fields []slog.Attr
	add := func(key string, value int) {
		if value >= 0 && value <= 1_000_000 {
			fields = append(fields, slog.Int(key, value))
		}
	}
	switch op {
	case api.Accept, api.Decline, api.Withdraw, api.Invite:
		add("game.invite_version", input.InviteVersion)
	case api.Move:
		add("game.round", input.Round)
		if input.ExpectedMove != nil {
			add("game.expected_move", *input.ExpectedMove)
		}
	case api.Rematch:
		add("game.round", input.Round)
		add("game.rematch_version", input.RematchVersion)
	}
	return fields
}

// One NATS subscription per gateway. A delivery receipt must never displace
// a queued position, even on a slow browser connection.
type gameUpdates struct {
	mu        sync.Mutex
	listeners map[string]map[*gameListener]struct{}
}

type gameListener struct {
	accessOnly bool
	positions  chan api.Update
	receipts   chan api.Update
}

func (u *gameUpdates) notify(msg *nats.Msg) {
	var update api.Update
	if len(msg.Data) > 0 && json.Unmarshal(msg.Data, &update) != nil {
		update = api.Update{} // Recover from the stream on an unknown format.
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for listener := range u.listeners[msg.Subject] {
		// A move or receipt must never displace a queued access change.
		if listener.accessOnly && (update.Frame != nil || update.Delivered) {
			continue
		}
		queue := listener.positions
		if update.Delivered {
			queue = listener.receipts
		}
		// Keep the newest notification. Any gap forces an authorized refresh.
		select {
		case <-queue:
		default:
		}
		queue <- update
	}
}

func (u *gameUpdates) listen(id string, accessOnly bool) (*gameListener, func()) {
	subject := api.Updates(id)
	listener := &gameListener{accessOnly: accessOnly, positions: make(chan api.Update, 1), receipts: make(chan api.Update, 1)}
	u.mu.Lock()
	if u.listeners[subject] == nil {
		u.listeners[subject] = make(map[*gameListener]struct{})
	}
	u.listeners[subject][listener] = struct{}{}
	u.mu.Unlock()
	return listener, func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		delete(u.listeners[subject], listener)
		if len(u.listeners[subject]) == 0 {
			delete(u.listeners, subject)
		}
	}
}

// A signed-in account must use its own grants. For guests, the command binds
// the server-derived game session hash. The game still owns seats and rules.
func (m Management) authorizeGame(r *http.Request, id []string, data []byte, actions ...string) error {
	v := resolveVisitor(r)
	if v.invalid || v.account == "" && v.guest == "" {
		return rights.ErrDenied
	}
	if v.account != "" {
		return m.authorize(r, id, data, actions...)
	}
	return m.authorizeGuest(r, access.GameGuest, id, data, actions...)
}

type gameBoundary struct {
	Management
	nc     *nats.Conn
	secret string
}

func newGameUpdates() *gameUpdates {
	return &gameUpdates{listeners: make(map[string]map[*gameListener]struct{})}
}

func (b gameBoundary) routes(ctx context.Context, mux *http.ServeMux, updates *gameUpdates) error {
	if _, err := b.nc.Subscribe(api.Updates("*"), updates.notify); err != nil {
		return err
	}
	mux.HandleFunc("GET "+gamePath+"members", b.members)
	mux.HandleFunc("GET "+gamePath+"members/live", b.live(b.nc, func(r *http.Request) (any, error) {
		return b.memberChoices(r)
	}))
	mux.HandleFunc("POST "+gamePath+"session", b.post("session"))
	mux.HandleFunc("POST "+gamePath+"create", b.post(api.Create))
	for _, op := range []string{api.Close, api.Report, api.RevokeLinks, api.Join, api.Watch, api.Move, api.Rematch, api.Configure, api.Branch,
		api.Invite, api.Withdraw, api.Accept, api.Decline} {
		mux.HandleFunc("POST "+gamePath+"{id}/"+op, b.post(op))
	}
	mux.HandleFunc("GET "+gamePath+"{id}/live", func(w http.ResponseWriter, r *http.Request) {
		b.socket(w, r, updates)
	})
	if b.Grants != nil {
		games, err := hnefatafl.OpenDirectory(ctx, b.roomStorage(b.nc))
		if err != nil {
			return err
		}
		mux.HandleFunc("GET "+gamePath+"mine", func(w http.ResponseWriter, r *http.Request) {
			b.mine(w, r, games)
		})
	}
	return nil
}

// The signed-in seat survives changing browsers. The original cookie remains
// proof of a guest or pre-account seat, never of another account's seat.
func gameRequest(r *http.Request) api.Request {
	v := resolveVisitor(r)
	req := api.Request{ID: r.PathValue("id")}
	if !v.invalid {
		// Browser proofs establish seat ownership only. The account must
		// independently pass Scion for every requested action.
		req.Legacy = digest(v.oldGame)
		if v.account != "" {
			req.Browser = digest(v.guest)
			req.UserID = v.account
			req.Principal = api.Member(v.account)
		} else {
			req.Principal = digest(v.guest)
		}
	}
	return req
}

// Member links must be reproducible on a second device without putting any
// link secret or JWT signing key on NATS.
func (b gameBoundary) memberKey(id string) string {
	return linkToken(b.secret, id, "hnefatafl/member")
}

type gameMember struct {
	Username string `json:"username"`
	Key      string `json:"key"`
}

// The picker never needs an account ID, email or role. The opaque key also
// protects a stale selection if a username moves to a different account.
func (b gameBoundary) memberChoice(id, username string) string {
	return linkToken(b.secret, id, "game-choice/"+username)
}

func (b gameBoundary) members(w http.ResponseWriter, r *http.Request) {
	privateAccess(w)
	if userIDFromRequest(r) == "" {
		http.Error(w, "Sign in required.", http.StatusUnauthorized)
		return
	}
	options, err := b.memberChoices(r)
	if err != nil {
		accessError(w, err)
		return
	}
	respJson(w, options, http.StatusOK)
}

func (b gameBoundary) memberChoices(r *http.Request) ([]gameMember, error) {
	if err := b.authorize(r, []string{"game", "hnefatafl", "members"}, []byte("invite"), rights.GameCreate, rights.GameLive); err != nil {
		return nil, err
	}
	accounts, err := b.Users.Accounts(r.Context())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(accounts))
	for _, user := range accounts {
		if !user.Unlisted && user.ID != userIDFromRequest(r) {
			ids = append(ids, user.ID)
		}
	}
	allowed, err := b.Grants.EligiblePlayers(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	options := []gameMember{}
	for _, user := range accounts {
		if allowed[user.ID] {
			options = append(options, gameMember{user.Username, b.memberChoice(user.ID, user.Username)})
		}
	}
	slices.SortFunc(options, func(a, b gameMember) int {
		return cmp.Compare(strings.ToLower(a.Username), strings.ToLower(b.Username))
	})
	return options, nil
}

func (b gameBoundary) post(op string) http.HandlerFunc {
	limits := chatBoundary{limits: &chatLimits{}}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r)) {
			eventFor(r.Context()).fail("invalid_origin_or_media")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if op == "session" {
			ensureVisitor(w, r)
			return
		}
		v := resolveVisitor(r)
		if v.invalid {
			eventFor(r.Context()).fail("invalid_session")
			accessError(w, rights.ErrDenied)
			return
		}
		if v.guest == "" && v.account == "" {
			eventFor(r.Context()).fail("session_missing")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		var input gameCommand
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			eventFor(r.Context()).fail("invalid_body")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		event := eventFor(r.Context())
		if event != nil {
			event.command = input.counters(op)
		}
		if event != nil && op == api.Create {
			switch {
			case input.Computer:
				event.mode = "computer"
			case input.Username != "" || input.MemberKey != "":
				event.mode = "member"
			case input.Mode == "challenge":
				event.mode = "challenge"
			default:
				event.mode = "link"
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		req := gameRequest(r)
		if op == api.Create && (req.UserID == "" || input.Mode == "challenge") && !limits.allowed(r, "request") {
			event.fail("rate_limited")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(api.Response{Error: "rate limited"})
			return
		}
		if op == api.Close || op == api.RevokeLinks {
			req.Principal = digest("moderator/" + req.UserID)
		}
		result, err := b.call(r.WithContext(ctx), op, &req, input)
		if errors.Is(err, rights.ErrDenied) {
			event.fail("access_denied")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(api.Response{Error: "access denied"})
			return
		}
		if err != nil {
			event.fail("game_service_failed")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if result.Error != "" {
			event.reject(result.Error)
			status := http.StatusConflict
			switch result.Error {
			case "private game":
				status = http.StatusForbidden
			case "service unavailable":
				status = http.StatusServiceUnavailable
			case "invalid request", "invalid setup", "invalid move request", "invalid computer settings", "invalid branch":
				status = http.StatusBadRequest
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		response := map[string]any{"id": req.ID}
		if op == api.Create && req.Challenge {
			response["notified"] = b.challenge(r, req)
		}
		_ = json.NewEncoder(w).Encode(response)
	}
}

// Keep player links, watch admissions and member reservations distinct.
func (b gameBoundary) call(r *http.Request, op string, req *api.Request, input gameCommand) (api.Response, error) {
	memberOnly := op == api.Invite || op == api.Accept || op == api.Decline || op == api.Withdraw
	username := strings.TrimSpace(input.Username)
	if req.UserID == "" {
		switch op {
		case api.Create:
			if input.Computer || input.Mode != "link" && input.Mode != "challenge" || username != "" || input.MemberKey != "" || req.Principal == "" {
				return api.Response{}, rights.ErrDenied
			}
			req.GuestHost = true
		case api.Join, api.Watch, api.Move, api.Rematch, api.Report:
			if username != "" || input.MemberKey != "" {
				return api.Response{}, rights.ErrDenied
			}
		default:
			return api.Response{}, rights.ErrDenied
		}
	}
	if memberOnly && !api.ValidID(req.ID) {
		return api.Response{Error: "invalid request"}, nil
	}
	if input.Computer && (op != api.Create || input.Mode != "" || username != "" || input.MemberKey != "" || input.Token != "") {
		return api.Response{Error: "invalid setup"}, nil
	}
	if input.Settings != nil && op != api.Configure && !(op == api.Create && input.Computer) {
		return api.Response{Error: "invalid request"}, nil
	}
	req.InviteVersion = input.InviteVersion
	if req.UserID != "" && (op == api.Create || op == api.Join || op == api.Accept || op == api.Invite) {
		if b.Users == nil {
			return api.Response{}, rights.ErrDenied
		}
		name, err := b.Users.Username(r.Context(), req.UserID)
		if err != nil {
			return api.Response{}, err
		}
		req.Name = name
	}

	// Select the join subcommand here. The client cannot supply an action
	// to change a link claim into a member invitation.
	if memberOnly {
		req.Action, op = op, api.Join
	}
	dispatch := func(action string) (api.Response, error) {
		path := []string{"game", "hnefatafl", req.ID}
		if op == api.Join && req.Action == api.Invite || op == api.Create && username != "" {
			// Protect the exact-name lookup as well as the resolved command.
			if err := b.authorizeGame(r, path, []byte(username), rights.GameCreate, rights.GameLive); err != nil {
				return api.Response{}, err
			}
			id, err := b.Users.InviteeID(r.Context(), username)
			if err != nil {
				return api.Response{}, err
			}
			if id == "" || id == req.UserID || input.MemberKey != "" && input.MemberKey != b.memberChoice(id, username) {
				return api.Response{Error: "invalid invitation"}, nil
			}
			eligible, err := b.Grants.EligiblePlayers(r.Context(), []string{id})
			if err != nil {
				return api.Response{}, err
			}
			if !eligible[id] {
				return api.Response{Error: "invalid invitation"}, nil
			}
			req.Invitation = &api.Invitation{ID: id, Name: username, From: req.Name, SenderID: req.UserID}
		}
		data, err := json.Marshal(req)
		if err != nil {
			return api.Response{}, err
		}
		actions := []string{action}
		if op == api.Create && req.GuestHost {
			// A guest may open a seat to play. No member lookup, reservation,
			// directory, or account creation grant is exposed to the guest.
			actions = []string{rights.GameJoin, rights.GameLive, rights.GameMove}
		}
		if err := b.authorizeGame(r, path, data, actions...); err != nil {
			return api.Response{}, err
		}
		return api.Call(r.Context(), b.nc, op, *req)
	}
	switch op {
	case api.Create:
		req.Side = input.Side
		req.Computer = input.Computer
		req.Settings = input.Settings
		req.Challenge = input.Mode == "challenge"
		if input.Mode != "" && (input.Mode != "link" && !req.Challenge || username != "" || input.MemberKey != "") {
			return api.Response{Error: "invalid setup"}, nil
		}
		key := b.hostKey(r, req.UserID)
		for range 3 {
			var id [5]byte
			if _, err := rand.Read(id[:]); err != nil {
				return api.Response{}, err
			}
			req.ID = base32.StdEncoding.EncodeToString(id[:])
			if !req.Computer {
				req.InviteHash = digest(linkToken(key, req.ID, "join"))
			}
			req.WatchHash = digest(linkToken(key, req.ID, "watch"))
			response, err := dispatch(rights.GameCreate)
			if err != nil || response.Error != "room exists" {
				return response, err
			}
		}
		return api.Response{Error: "service unavailable"}, nil
	case api.Report:
		return dispatch(rights.GameLive)
	case api.Close:
		return dispatch(rights.GameClose)
	case api.RevokeLinks:
		return dispatch(rights.GameRevoke)
	case api.Join:
		switch req.Action {
		case api.Invite, api.Withdraw:
			return dispatch(rights.GameCreate)
		case "":
			req.InviteHash = digest(input.Token)
		}
		return dispatch(rights.GameJoin)
	case api.Watch:
		op, req.Action = api.Join, api.Watch
		req.WatchHash = digest(input.Token)
		return dispatch(rights.GameWatch)
	case api.Configure, api.Branch:
		req.Round, req.SettingsVersion = input.Round, input.SettingsVersion
		req.Settings, req.SourceRound, req.ExpectedMove = input.Settings, input.SourceRound, input.ExpectedMove
		return dispatch(rights.GameMove)
	case api.Move:
		req.Round = input.Round
		req.CommandID, req.ExpectedMove, req.Move = input.CommandID, input.ExpectedMove, input.Move
		return dispatch(rights.GameMove)
	case api.Rematch:
		req.Round, req.Action, req.RematchVersion = input.Round, input.Action, input.RematchVersion
		return dispatch(rights.GameRematch)
	}
	return api.Response{}, rights.ErrDenied
}

type gameSnapshot struct {
	*api.View
	Invite string `json:"invite"`
	Watch  string `json:"watch"`
}

// Only extend a previously authorized view by its exact successor. The stream
// sequence is global, so moves in other rooms may fall between these events.
func (s gameSnapshot) advance(update api.Update, known uint64) bool {
	if s.View == nil || !s.Ready || s.Round != s.CurrentRound || update.Round != s.Round ||
		update.Frame == nil || update.Ply != len(s.History) || update.Previous != known || update.Sequence <= known {
		return false
	}
	s.History = append(s.History, *update.Frame)
	if update.Report != nil {
		s.Reports = append(s.Reports, *update.Report)
	}
	s.Legal = []rules.Move{}
	if s.Role == string(update.Frame.Turn) {
		s.Legal = update.Frame.LegalMoves()
	}
	return true
}

type gameReceipt struct {
	Round int `json:"round"`
	Ply   int `json:"ply"`
}

// Use the previous position's turn, including for game-ending moves where
// the turn may not change. Never trust a browser to identify its own seat.
func (s gameSnapshot) matchesReceipt(receipt gameReceipt, mover bool) bool {
	return s.View != nil && !s.Computer && s.Round == s.CurrentRound && s.Round == receipt.Round &&
		receipt.Ply > 0 && receipt.Ply == len(s.History)-1 &&
		(s.Role == string(rules.Attackers) || s.Role == string(rules.Defenders)) &&
		(s.Role == string(s.History[receipt.Ply-1].Turn)) == mover
}

// A feed owns one socket's authorized view. All writes run on the same goroutine.
type gameFeed struct {
	conn      *websocket.Conn
	nc        *nats.Conn
	req       api.Request
	session   string
	memberKey string
	oldKey    string
	snapshot  gameSnapshot
	watching  *atomic.Bool
	watch     func(context.Context) error
	authorize func(context.Context) error
}

func (f *gameFeed) write(ctx context.Context, data any) error {
	if err := f.authorize(ctx); err != nil {
		return err
	}
	_ = f.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return socketWrite(ctx, f.conn.WriteJSON(data))
}

func (f *gameFeed) refresh(ctx context.Context) bool {
	timeout, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	result, err := api.Call(timeout, f.nc, api.Get, f.req)
	if err != nil || result.Error == "service unavailable" {
		eventFor(ctx).fail("snapshot_unavailable")
		return false
	}
	if f.req.KnownSequence != 0 && result.Sequence == f.req.KnownSequence {
		return f.write(ctx, map[string]bool{"unchanged": true}) == nil
	}
	if result.View == nil {
		eventFor(ctx).reject(result.Error)
		_ = f.write(ctx, map[string]string{"error": result.Error})
		return false
	}
	if result.View.Role == "spectator" {
		if err := f.watch(ctx); err != nil {
			eventFor(ctx).fail("watch_access_denied")
			if errors.Is(err, rights.ErrDenied) {
				_ = f.write(ctx, map[string]string{"error": "private game"})
			}
			return false
		}
	}
	f.watching.Store(result.View.Role == "spectator")
	// Describe the initial view without copying the room, names, links or moves.
	if e := eventFor(ctx); e != nil {
		e.mu.Lock()
		if e.sent == 0 {
			view := result.View
			switch {
			case view.Role == "spectator":
				e.mode = "spectator"
			case view.Computer:
				e.mode = "computer"
			case view.Host:
				e.mode = "host"
			default:
				e.mode = "player"
			}
			e.log = e.log.With("initial_round", view.Round, "initial_ply", max(0, len(view.History)-1), "opponent_ready", view.Ready)
		}
		e.mu.Unlock()
	}
	f.req.KnownSequence = result.Sequence
	f.snapshot = gameSnapshot{View: result.View}
	if f.snapshot.Host && !f.snapshot.LinksRevoked {
		key := f.session
		if f.snapshot.LegacyHost {
			key = f.oldKey
		}
		if f.snapshot.MemberHost {
			key = f.memberKey
		}
		if !f.snapshot.Ready && f.snapshot.InviteVersion == 0 {
			f.snapshot.Invite = linkToken(key, f.req.ID, "join")
		}
		f.snapshot.Watch = linkToken(key, f.req.ID, "watch")
	}
	return f.write(ctx, f.snapshot) == nil
}

// Subscribe before reading the initial snapshot so a concurrent commit is
// either included or queued. Reconcile periodically after missed NATS signals.
func (b gameBoundary) socket(w http.ResponseWriter, r *http.Request, updates *gameUpdates) {
	check := b.authorizeGame
	id := r.PathValue("id")
	round := 0
	if value := r.URL.Query().Get("round"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		round = n
	}
	v := resolveVisitor(r)
	session := v.guest
	if !api.ValidID(id) || v.invalid || session == "" && v.account == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	req := gameRequest(r)
	req.Round = round

	data, err := json.Marshal(req)
	if err != nil {
		accessError(w, err)
		return
	}
	path := []string{"game", "hnefatafl", id}
	var watching atomic.Bool
	watch := func(ctx context.Context) error { return check(r.WithContext(ctx), path, data, rights.GameWatch) }
	operation := func(ctx context.Context) error {
		if watching.Load() {
			return check(r.WithContext(ctx), path, data, rights.GameLive, rights.GameWatch)
		}
		return check(r.WithContext(ctx), path, data, rights.GameLive)
	}
	if err := operation(r.Context()); err != nil {
		eventFor(r.Context()).fail("live_access_denied")
		accessError(w, err)
		return
	}
	// A legacy watch cookie is scoped to this room. Redeem it once only
	// on a same-origin WebSocket request, then retire it on the upgrade.
	header := http.Header{}
	if token := cookieValue(r, oldWatchCookie); token != "" && websocket.IsWebSocketUpgrade(r) && upgrader.CheckOrigin(r) {
		timeout, stop := context.WithTimeout(r.Context(), 5*time.Second)
		legacy := req
		result, err := b.call(r.WithContext(timeout), api.Watch, &legacy, gameCommand{Token: token})
		stop()
		if err == nil && (result.Error == "" || result.Error == "private game") {
			header.Add("Set-Cookie", visitorCookie(r, oldWatchCookie, "", gamePath+id+"/", -1).String())
		}
	}
	conn, err := upgrader.Upgrade(w, r, header)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(512)
	authorizeFeed := gameAccess(conn, operation)
	ctx, cancel := streamContext(r, authorizeFeed)
	defer cancel()
	received := make(chan gameReceipt)
	go func() {
		defer cancel()
		for {
			var receipt gameReceipt
			err := conn.ReadJSON(&receipt)
			socketRead(ctx, err)
			if err != nil {
				return
			}
			select {
			case received <- receipt:
			case <-ctx.Done():
				return
			}
		}
	}()
	feed := gameFeed{
		watching: &watching, watch: watch, authorize: authorizeFeed,
		conn: conn, nc: b.nc, session: session, memberKey: b.hostKey(r, req.UserID), oldKey: v.oldGame,
		req: req,
	}
	listener, unlisten := updates.listen(id, false)
	defer unlisten()
	verifyReceipt := func(receipt gameReceipt) error {
		command, err := json.Marshal(struct {
			Room    api.Request
			Receipt gameReceipt
		}{req, receipt})
		if err != nil {
			return err
		}
		return check(r.WithContext(ctx), []string{"game", "hnefatafl", id}, command, rights.GameLive)
	}
	feed.run(ctx, listener, received, verifyReceipt)
}

func (f *gameFeed) run(ctx context.Context, listener *gameListener, received <-chan gameReceipt, verifyReceipt func(gameReceipt) error) {
	if !f.refresh(ctx) {
		return
	}
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	var acknowledged, delivered, pending gameReceipt
	for {
		select {
		case <-ctx.Done():
			return
		case receipt := <-received:
			if receipt == acknowledged || !f.snapshot.matchesReceipt(receipt, false) {
				continue
			}
			if err := verifyReceipt(receipt); err != nil {
				return
			}
			update := api.Update{Round: receipt.Round, Ply: receipt.Ply, Delivered: true}
			data, err := json.Marshal(update)
			if err != nil || f.nc.Publish(api.Updates(f.req.ID), data) != nil {
				return
			}
			acknowledged = receipt
		case update := <-listener.receipts:
			// A receipt from a different gateway can beat the position here.
			pending = gameReceipt{Round: update.Round, Ply: update.Ply}
		case update := <-listener.positions:
			if f.snapshot.advance(update, f.req.KnownSequence) {
				f.req.KnownSequence = update.Sequence
				if err := f.write(ctx, f.snapshot); err != nil {
					return
				}
			} else {
				// A notification can beat the next service's journal consumer.
				f.req.KnownSequence = 0
				if !f.refresh(ctx) {
					return
				}
			}
		case <-tick.C:
			if !f.refresh(ctx) {
				return
			}
		}
		if pending != delivered && f.snapshot.matchesReceipt(pending, true) {
			// Older clients treat this as a heartbeat.
			if err := f.write(ctx, map[string]any{
				"unchanged": true, "delivered": true, "round": pending.Round, "ply": pending.Ply,
			}); err != nil {
				return
			}
			delivered = pending
		}
	}
}

// A revoked grant retires the private Lustre model. Transport failures
// reconnect normally, but a policy close requires a fresh session check.
func gameAccess(conn *websocket.Conn, check func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		err := check(ctx)
		if errors.Is(err, rights.ErrDenied) {
			eventFor(ctx).fail("session_changed")
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "Session changed"), time.Now().Add(time.Second))
		}
		return err
	}
}

// One initial snapshot and one row per relevant change. The directory
// subscription is local, regardless of the number of tabs or rooms.
func (b gameBoundary) mine(w http.ResponseWriter, r *http.Request, games *hnefatafl.Directory) {
	privateAccess(w)
	userID := userIDFromRequest(r)
	if userID == "" {
		http.Error(w, "Sign in required.", http.StatusUnauthorized)
		return
	}
	principal := []byte(api.Member(userID))
	check := func(ctx context.Context) error {
		return b.authorize(r.WithContext(ctx), []string{"game", "hnefatafl", "mine"}, principal, rights.GameLive)
	}
	if err := check(r.Context()); err != nil {
		accessError(w, err)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	check = gameAccess(conn, check)
	ctx, cancel := streamContext(r, check)
	defer cancel()
	rows, tail, err := games.Subscribe(ctx, userID)
	if err != nil {
		return
	}
	conn.SetReadLimit(128)
	_ = conn.SetReadDeadline(time.Now().Add(time.Minute))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(time.Minute))
	})
	go func() {
		defer cancel()
		_, _, err := conn.ReadMessage()
		socketRead(ctx, err)
	}()
	write := func(data any) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return socketWrite(ctx, conn.WriteJSON(data))
	}
	if check(ctx) != nil || write(rows) != nil {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case row, ok := <-tail:
			if !ok || check(ctx) != nil || write(row) != nil {
				return
			}
		case <-ticker.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		}
	}
}
