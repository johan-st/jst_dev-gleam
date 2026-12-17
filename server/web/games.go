package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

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

// One NATS subscription per gateway. Only a wake-up signal is shared locally.
// Each browser still gets a separately authorized projection from the service.
type gameUpdates struct {
	mu        sync.Mutex
	listeners map[string]map[chan struct{}]struct{}
}

func (u *gameUpdates) notify(msg *nats.Msg) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for wake := range u.listeners[msg.Subject] {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (u *gameUpdates) listen(id string) (<-chan struct{}, func()) {
	subject := api.Updates(id)
	wake := make(chan struct{}, 1)
	u.mu.Lock()
	if u.listeners[subject] == nil {
		u.listeners[subject] = make(map[chan struct{}]struct{})
	}
	u.listeners[subject][wake] = struct{}{}
	u.mu.Unlock()
	return wake, func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		delete(u.listeners[subject], wake)
		if len(u.listeners[subject]) == 0 {
			delete(u.listeners, subject)
		}
	}
}

func gameRoutes(mux *http.ServeMux, nc *nats.Conn) error {
	updates := &gameUpdates{listeners: make(map[string]map[chan struct{}]struct{})}
	if _, err := nc.Subscribe(api.Updates("*"), updates.notify); err != nil {
		return err
	}
	mux.HandleFunc("POST "+gamePath+"session", gamePost(nc, "session"))
	mux.HandleFunc("POST "+gamePath+"create", gamePost(nc, api.Create))
	mux.HandleFunc("POST "+gamePath+"{id}/join", gamePost(nc, api.Join))
	mux.HandleFunc("POST "+gamePath+"{id}/watch", gamePost(nc, "watch"))
	mux.HandleFunc("POST "+gamePath+"{id}/move", gamePost(nc, api.Move))
	mux.HandleFunc("POST "+gamePath+"{id}/rematch", gamePost(nc, api.Rematch))
	mux.HandleFunc("GET "+gamePath+"{id}/live", func(w http.ResponseWriter, r *http.Request) {
		gameSocket(w, r, nc, updates)
	})
	return nil
}

func gamePost(nc *nats.Conn, op string) http.HandlerFunc {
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
		if session == "" {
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
		req := api.Request{ID: r.PathValue("id"), Principal: digest(session)}
		result, err := callGame(ctx, nc, op, session, &req, input)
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
func callGame(ctx context.Context, nc *nats.Conn, op, session string, req *api.Request, input gameCommand) (api.Response, error) {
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
			response, err := api.Call(ctx, nc, op, *req)
			if err != nil || response.Error != "room exists" {
				return response, err
			}
		}
		return api.Response{Error: "service unavailable"}, nil
	case api.Join:
		req.InviteHash = digest(input.Token)
	case "watch":
		op = api.Get
		req.WatchHash = digest(input.Token)
	case api.Move:
		req.Round = input.Round
		req.CommandID, req.ExpectedMove, req.Move = input.CommandID, input.ExpectedMove, input.Move
	case api.Rematch:
		req.Round, req.Action, req.RematchVersion = input.Round, input.Action, input.RematchVersion
	}
	return api.Call(ctx, nc, op, *req)
}

type gameSnapshot struct {
	*api.View
	Invite string `json:"invite"`
	Watch  string `json:"watch"`
}

// Subscribe before reading the initial snapshot so a concurrent commit is
// either included or queued. Reconcile periodically after missed NATS signals.
func gameSocket(w http.ResponseWriter, r *http.Request, nc *nats.Conn, updates *gameUpdates) {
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
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(512)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	req := api.Request{ID: id, Round: round, Principal: digest(session), WatchHash: digest(sessionValue(r, "jst_watch"))}
	wake, unlisten := updates.listen(id)
	defer unlisten()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		timeout, stop := context.WithTimeout(ctx, 5*time.Second)
		result, err := api.Call(timeout, nc, api.Get, req)
		stop()
		if err != nil || result.Error == "service unavailable" {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if req.KnownSequence != 0 && result.Sequence == req.KnownSequence {
			if err := conn.WriteJSON(map[string]bool{"unchanged": true}); err != nil {
				return
			}
		} else if result.View == nil {
			_ = conn.WriteJSON(map[string]string{"error": result.Error})
			return
		} else {
			req.KnownSequence = result.Sequence
			snapshot := gameSnapshot{View: result.View}
			if snapshot.Host {
				if !snapshot.Ready {
					snapshot.Invite = linkToken(session, id, "join")
				}
				snapshot.Watch = linkToken(session, id, "watch")
			}
			if err := conn.WriteJSON(snapshot); err != nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-tick.C:
		}
	}
}
