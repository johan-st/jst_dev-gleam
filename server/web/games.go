package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
)

const gamePath = "/api/games/hnefatafl/"
const gameCookie = "jst_hnefatafl"

// No raw credentials are put on NATS. A host can recover both links on reload
// from their HttpOnly session, even after the server restarts.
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

func sessionValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil || len(cookie.Value) != 43 {
		return ""
	}
	return cookie.Value
}

func setGameCookie(w http.ResponseWriter, r *http.Request, name, value, path string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: 365 * 24 * 60 * 60})
}

type gameCommand struct {
	Side           rules.Side `json:"side"`
	Token          string     `json:"token"`
	CommandID      string     `json:"command_id"`
	ExpectedMove   *int       `json:"expected_move"`
	Round          int        `json:"round"`
	Action         string     `json:"action"`
	RematchVersion int        `json:"rematch_version"`
	rules.Move
}

// One NATS subscription per gateway. A delivery receipt must never displace
// a queued position, even on a slow browser connection.
type gameUpdates struct {
	mu        sync.Mutex
	listeners map[string]map[*gameListener]struct{}
}

type gameListener struct {
	positions chan api.Update
	receipts  chan api.Update
}

func (u *gameUpdates) notify(msg *nats.Msg) {
	var update api.Update
	if len(msg.Data) > 0 && json.Unmarshal(msg.Data, &update) != nil {
		update = api.Update{} // Recover from the stream on an unknown format.
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for listener := range u.listeners[msg.Subject] {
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

func (u *gameUpdates) listen(id string) (*gameListener, func()) {
	subject := api.Updates(id)
	listener := &gameListener{positions: make(chan api.Update, 1), receipts: make(chan api.Update, 1)}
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
	if sessionValue(r, gameCookie) == "" && !managementGameAction(actions) {
		return rights.ErrDenied
	}
	if userIDFromRequest(r) != "" {
		return m.authorize(r, id, data, actions...)
	}
	return m.authorizeGuest(r, access.GameGuest, id, data, actions...)
}

func managementGameAction(actions []string) bool {
	return len(actions) == 1 && (actions[0] == rights.GameClose || actions[0] == rights.GameRevoke)
}

func gameRoutes(mux *http.ServeMux, nc *nats.Conn, check authorize) error {
	updates := &gameUpdates{listeners: make(map[string]map[*gameListener]struct{})}
	if _, err := nc.Subscribe(api.Updates("*"), updates.notify); err != nil {
		return err
	}
	mux.HandleFunc("POST "+gamePath+"session", gamePost(nc, "session", check))
	mux.HandleFunc("POST "+gamePath+"create", gamePost(nc, api.Create, check))
	for _, op := range []string{api.Close, api.Report, api.RevokeLinks} {
		mux.HandleFunc("POST "+gamePath+"{id}/"+op, gamePost(nc, op, check))
	}
	mux.HandleFunc("POST "+gamePath+"{id}/join", gamePost(nc, api.Join, check))
	mux.HandleFunc("POST "+gamePath+"{id}/watch", gamePost(nc, "watch", check))
	mux.HandleFunc("POST "+gamePath+"{id}/move", gamePost(nc, api.Move, check))
	mux.HandleFunc("POST "+gamePath+"{id}/rematch", gamePost(nc, api.Rematch, check))
	mux.HandleFunc("GET "+gamePath+"{id}/live", func(w http.ResponseWriter, r *http.Request) {
		gameSocket(w, r, nc, updates, check)
	})
	return nil
}

func gamePost(nc *nats.Conn, op string, check authorize) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r)) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		session := sessionValue(r, gameCookie)
		if op == "session" {
			if session == "" {
				token := make([]byte, 32)
				if _, err := rand.Read(token); err != nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				setGameCookie(w, r, gameCookie, base64.RawURLEncoding.EncodeToString(token), gamePath)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if session == "" && op != api.Close && op != api.RevokeLinks {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		var input gameCommand
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		req := api.Request{ID: r.PathValue("id"), Principal: digest(session), UserID: userIDFromRequest(r)}
		if op == api.Close || op == api.RevokeLinks {
			req.Principal = digest("moderator/" + req.UserID)
		}
		result, err := callGame(r.WithContext(ctx), nc, op, session, &req, input, check)
		if errors.Is(err, rights.ErrDenied) {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(api.Response{Error: "access denied"})
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if result.Error != "" {
			status := http.StatusConflict
			switch result.Error {
			case "private game":
				status = http.StatusForbidden
			case "service unavailable":
				status = http.StatusServiceUnavailable
			case "invalid request", "invalid setup", "invalid move request":
				status = http.StatusBadRequest
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		if op == "watch" && result.View != nil && result.View.Role == "spectator" {
			setGameCookie(w, r, "jst_watch", input.Token, gamePath+req.ID+"/")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": req.ID})
	}
}

// Check the seat and watch token separately. A player invitation can never be
// used to watch an occupied game, even if somebody saved the original link.
func callGame(r *http.Request, nc *nats.Conn, op, session string, req *api.Request, input gameCommand, check authorize) (api.Response, error) {
	dispatch := func(action string) (api.Response, error) {
		data, err := json.Marshal(req)
		if err != nil {
			return api.Response{}, err
		}
		if err := check(r, []string{"game", "hnefatafl", req.ID}, data, action); err != nil {
			return api.Response{}, err
		}
		return api.Call(r.Context(), nc, op, *req)
	}
	switch op {
	case api.Create:
		req.Side = input.Side
		for range 3 {
			var id [5]byte
			if _, err := rand.Read(id[:]); err != nil {
				return api.Response{}, err
			}
			req.ID = base32.StdEncoding.EncodeToString(id[:])
			req.InviteHash = digest(linkToken(session, req.ID, "join"))
			req.WatchHash = digest(linkToken(session, req.ID, "watch"))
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
		req.InviteHash = digest(input.Token)
		return dispatch(rights.GameJoin)
	case "watch":
		op = api.Get
		req.WatchHash = digest(input.Token)
		return dispatch(rights.GameWatch)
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
	return s.View != nil && s.Round == s.CurrentRound && s.Round == receipt.Round &&
		receipt.Ply > 0 && receipt.Ply == len(s.History)-1 &&
		(s.Role == string(rules.Attackers) || s.Role == string(rules.Defenders)) &&
		(s.Role == string(s.History[receipt.Ply-1].Turn)) == mover
}

// A feed owns one socket's authorized view. All writes run on the same goroutine.
type gameFeed struct {
	conn     *websocket.Conn
	nc       *nats.Conn
	req      api.Request
	session  string
	snapshot gameSnapshot
}

func (f *gameFeed) write(data any) error {
	_ = f.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return f.conn.WriteJSON(data)
}

func (f *gameFeed) refresh(ctx context.Context) bool {
	timeout, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	result, err := api.Call(timeout, f.nc, api.Get, f.req)
	if err != nil || result.Error == "service unavailable" {
		return false
	}
	if f.req.KnownSequence != 0 && result.Sequence == f.req.KnownSequence {
		return f.write(map[string]bool{"unchanged": true}) == nil
	}
	if result.View == nil {
		_ = f.write(map[string]string{"error": result.Error})
		return false
	}
	f.req.KnownSequence = result.Sequence
	f.snapshot = gameSnapshot{View: result.View}
	if f.snapshot.Host && !f.snapshot.LinksRevoked {
		if !f.snapshot.Ready {
			f.snapshot.Invite = linkToken(f.session, f.req.ID, "join")
		}
		f.snapshot.Watch = linkToken(f.session, f.req.ID, "watch")
	}
	return f.write(f.snapshot) == nil
}

// Subscribe before reading the initial snapshot so a concurrent commit is
// either included or queued. Reconcile periodically after missed NATS signals.
func gameSocket(w http.ResponseWriter, r *http.Request, nc *nats.Conn, updates *gameUpdates, check authorize) {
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
	session := sessionValue(r, gameCookie)
	if !api.ValidID(id) || session == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	req := api.Request{ID: id, Round: round, Principal: digest(session), WatchHash: digest(sessionValue(r, "jst_watch"))}
	data, err := json.Marshal(req)
	if err != nil {
		accessError(w, err)
		return
	}
	operation := func(ctx context.Context) error {
		return check(r.WithContext(ctx), []string{"game", "hnefatafl", id}, data, rights.GameLive)
	}
	if err := operation(r.Context()); err != nil {
		accessError(w, err)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(512)
	ctx, cancel := streamContext(r, operation)
	defer cancel()
	received := make(chan gameReceipt)
	go func() {
		defer cancel()
		for {
			var receipt gameReceipt
			if err := conn.ReadJSON(&receipt); err != nil {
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
		conn: conn, nc: nc, session: session,
		req: req,
	}
	listener, unlisten := updates.listen(id)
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
				if err := f.write(f.snapshot); err != nil {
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
			if err := f.write(map[string]any{
				"unchanged": true, "delivered": true, "round": pending.Round, "ply": pending.Ply,
			}); err != nil {
				return
			}
			delivered = pending
		}
	}
}
