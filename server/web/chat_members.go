package web

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"path"
	"time"

	rights "jst_dev/server/access/api"
	"jst_dev/server/convo/api"
)

func (b chatBoundary) membership(w http.ResponseWriter, r *http.Request) {
	privateDataHeaders(w)
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	user := userIDFromRequest(r)
	id := r.PathValue("room")
	if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) || user == "" {
		accessError(w, rights.ErrDenied)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	kind := path.Base(r.URL.Path)
	actions := []string{rights.ChatRead}
	if kind != "leave" {
		actions = append(actions, rights.ChatSend)
	}
	if err := b.check(r, id, chatCommand{Kind: kind}, actions...); err != nil {
		accessError(w, err)
		return
	}
	if !b.allowed(r, "membership") {
		http.Error(w, "Slow down", 429)
		return
	}
	var input struct{ Token string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	var err error
	switch kind {
	case "join":
		var name string
		name, err = b.Users.Username(ctx, user)
		if err == nil {
			err = b.store.JoinContact(ctx, id, user, name, digest(input.Token))
			// A wrong link, a revoked one and a nonexistent room look identical.
			// Account and capacity restrictions retain the generic denial below.
			if errors.Is(err, api.ErrDenied) && !errors.Is(err, api.ErrJoinRestricted) {
				respJson(w, map[string]string{"code": "invalid_link"}, http.StatusForbidden)
				return
			}
		}
	case "accept", "decline":
		err = b.store.Answer(ctx, id, user, kind == "accept")
	case "leave":
		err = b.store.Leave(ctx, id, user)
	default:
		err = api.ErrDenied
	}
	if err != nil {
		if errors.Is(err, api.ErrDenied) {
			err = rights.ErrDenied
		}
		if errors.Is(err, api.ErrConflict) {
			err = rights.ErrConflict
		}
		accessError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
