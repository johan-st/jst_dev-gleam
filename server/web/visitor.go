package web

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
)

const (
	guestCookie    = "jst_guest"
	oldGameCookie  = "jst_hnefatafl"
	oldChatCookie  = "jst_chat"
	oldWatchCookie = "jst_watch"
)

// Account grants take precedence over guest grants. A failed sign-in
// cookie is never a guest session. Legacy proofs only match old resources.
type visitor struct {
	account, guest   string
	oldGame, oldChat string
	invalid          bool
}

func proof(value string) string {
	if len(value) != 43 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != 32 {
		return ""
	}
	return value
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return proof(c.Value)
}

func resolveVisitor(r *http.Request) visitor {
	v := visitor{account: userIDFromRequest(r)}
	_, loginErr := r.Cookie(cookieAuth)
	v.invalid = v.account == "" && loginErr == nil
	if c, err := r.Cookie(guestCookie); err == nil {
		parts := strings.Split(c.Value, ".")
		if len(parts) == 1 || len(parts) == 3 {
			v.guest = proof(parts[0])
		}
		if v.guest != "" && len(parts) == 3 {
			v.oldGame, v.oldChat = proof(parts[1]), proof(parts[2])
		}
	}
	return v
}

func (v visitor) chatID() string {
	if v.invalid {
		return ""
	}
	if v.account != "" {
		return v.account
	}
	if v.guest == "" {
		return ""
	}
	return "guest-" + digest(v.guest)
}

func (v visitor) oldChatID() string {
	if v.invalid || v.account != "" || v.oldChat == "" {
		return ""
	}
	return "guest-" + digest(v.oldChat)
}

func visitorCookie(r *http.Request, name, value, path string, age int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: path, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: age}
}

// Old path cookies arrive separately. Adopt the first proof. If the second
// differs, keep it in the same HttpOnly cookie solely for proving past seats
// or conversations. New resources always use the one primary guest identity.
func ensureVisitor(w http.ResponseWriter, r *http.Request) {
	v := resolveVisitor(r)
	previous := v
	for _, old := range []struct {
		name  string
		alias *string
	}{
		{oldGameCookie, &v.oldGame}, {oldChatCookie, &v.oldChat},
	} {
		token := cookieValue(r, old.name)
		if token == "" {
			continue
		}
		if v.guest == "" {
			v.guest = token
		}
		if token != v.guest {
			*old.alias = token
		}
	}
	action := "reused"
	if v.guest == "" {
		var token [32]byte
		if _, err := rand.Read(token[:]); err != nil {
			eventFor(r.Context()).fail("session_unavailable")
			http.Error(w, "Session unavailable", http.StatusServiceUnavailable)
			return
		}
		v.guest = base64.RawURLEncoding.EncodeToString(token[:])
		action = "issued"
	} else if previous != v {
		action = "migrated"
	}
	if e := eventFor(r.Context()); e != nil {
		e.sessionAction = action
	}
	if previous != v {
		value := v.guest
		if v.oldGame != "" || v.oldChat != "" {
			value += "." + v.oldGame + "." + v.oldChat
		}
		http.SetCookie(w, visitorCookie(r, guestCookie, value, "/", 365*24*60*60))
	}
	for name, path := range map[string]string{oldGameCookie: gamePath, oldChatCookie: chatPath} {
		if _, err := r.Cookie(name); err == nil {
			http.SetCookie(w, visitorCookie(r, name, "", path, -1))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
