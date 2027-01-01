package web

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"
)

// Untrusted browser reports have no arbitrary strings, identifiers, stack
// traces, URLs or content. Authentication comes only from the verified cookie.
type browserEvent struct {
	Event   string `json:"event"`
	Page    string `json:"page"`
	Source  string `json:"source,omitempty"`
	Failure string `json:"failure,omitempty"`
	Elapsed int    `json:"elapsed_ms"`
	Retries int    `json:"retries"`
	Online  bool   `json:"online"`
	Hidden  bool   `json:"hidden"`
}

func (b browserEvent) valid() bool {
	switch b.Event {
	case "script_error", "unhandled_rejection", "visitor_lock_timeout", "visitor_session_failed",
		"accept_unconfirmed", "accept_check_timeout", "game_admission_failed", "game_socket_failed", "game_socket_timeout",
		"game_socket_closed", "game_decode_failed", "game_ready", "game_directory_offline",
		"chat_socket_timeout", "chat_socket_closed", "chat_admission_failed", "chat_command_timeout",
		"access_feed_failed", "member_feed_failed", "game_move_unconfirmed", "http_network_failed",
		"site_decode_failed", "site_unknown_frame", "site_socket_closed":
	default:
		return false
	}
	switch b.Source {
	case "", "game", "chat", "inbox", "room", "member", "link", "watch", "direct",
		"auth", "article", "users", "url", "notifications", "site":
	default:
		return false
	}
	switch b.Failure {
	case "", "type", "reference", "range", "syntax", "dom", "unknown":
	default:
		return false
	}
	return b.Page == pageName(b.Page) && b.Elapsed >= 0 && b.Elapsed <= 600000 && b.Retries >= 0 && b.Retries <= 100
}

// Keep the coarse SPA section only. The rest of the path can be private.
func pageName(segment string) string {
	switch segment {
	case "games", "chat", "join", "profile", "admin", "article", "articles", "url",
		"push-me", "dashboard", "debug", "about", "ui-components", "djot-demo":
		return segment
	default:
		return "site"
	}
}

func diagnostics() http.HandlerFunc {
	limits := &chatLimits{}
	return func(w http.ResponseWriter, r *http.Request) {
		privateAccess(w)
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if site := r.Header.Get("Sec-Fetch-Site"); media != "application/json" || site != "" && site != "same-origin" || !upgrader.CheckOrigin(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !limits.allow(clientHost(r), 60, time.Second, time.Now()) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var b browserEvent
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		d.DisallowUnknownFields()
		if d.Decode(&b) != nil || d.Decode(new(any)) != io.EOF || !b.valid() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if e := eventFor(r.Context()); e != nil {
			e.browser = &b
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
