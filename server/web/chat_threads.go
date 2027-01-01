package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	rights "jst_dev/server/access/api"
	"jst_dev/server/convo/api"
	notify "jst_dev/server/ntfy/api"
)

// Rebuild the eligible set for both the picker and its submission. A rename,
// opt-out or role change invalidates a stale choice before invitations go out.
func (b chatBoundary) choices(r *http.Request, room string) (map[string]string, []gameMember, error) {
	self := userIDFromRequest(r)
	if self == "" {
		return nil, nil, rights.ErrDenied
	}
	if err := b.check(r, room, chatCommand{Kind: "threads"}, rights.ChatRead, rights.ChatSend, rights.ChatRequest); err != nil {
		return nil, nil, err
	}
	var state api.State
	if room != "" {
		var err error
		state, err = b.store.Read(r.Context(), room)
		if err != nil || !state.Member(self) || state.Kind != api.Group && state.Kind != api.Direct {
			return nil, nil, rights.ErrDenied
		}
	}
	accounts, err := b.Users.Accounts(r.Context())
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for _, a := range accounts {
		if !a.Unlisted && a.ID != self && !state.Member(a.ID) && state.Invited[a.ID] == "" {
			ids = append(ids, a.ID)
		}
	}
	eligible, err := b.Grants.EligibleChatters(r.Context(), ids)
	if err != nil {
		return nil, nil, err
	}
	keys := map[string]string{}
	members := []gameMember{}
	for _, a := range accounts {
		if !eligible[a.ID] || b.store.Blocked(r.Context(), self, a.ID) {
			continue
		}
		key := linkToken(b.secret, a.ID, "chat-choice/"+self+"/"+a.Username)
		keys[key] = a.ID
		members = append(members, gameMember{Username: a.Username, Key: key})
	}
	slices.SortFunc(members, func(a, b gameMember) int {
		return cmp.Compare(strings.ToLower(a.Username), strings.ToLower(b.Username))
	})
	return keys, members, nil
}

func (b chatBoundary) members(w http.ResponseWriter, r *http.Request) {
	privateDataHeaders(w)
	_, options, err := b.choices(r, r.URL.Query().Get("room"))
	if err != nil {
		accessError(w, err)
		return
	}
	respJson(w, options, http.StatusOK)
}

func (b chatBoundary) threads(w http.ResponseWriter, r *http.Request) {
	privateDataHeaders(w)
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || userIDFromRequest(r) == "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		accessError(w, rights.ErrDenied)
		return
	}
	var input struct {
		ID   string
		Keys []string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || len(input.Keys) == 0 || len(input.Keys) >= api.MaxMembers {
		http.Error(w, "Invalid selection", 400)
		return
	}
	if !b.allowed(r, "request") {
		http.Error(w, "Slow down", 429)
		return
	}
	room := r.PathValue("room")
	// Revalidate the public directory here. The store checks the current
	// room roster atomically so a retried submission can still succeed.
	keys, options, err := b.choices(r, "")
	if err != nil {
		accessError(w, err)
		return
	}
	invited := map[string]string{}
	for _, m := range options {
		if slices.Contains(input.Keys, m.Key) {
			invited[keys[m.Key]] = m.Username
		}
	}
	if len(invited) != len(input.Keys) {
		accessError(w, rights.ErrConflict)
		return
	}
	ctx := r.Context()
	self := userIDFromRequest(r)
	var created bool
	if room != "" {
		if err := b.check(r, room, chatCommand{Kind: "invite"}, rights.ChatRead, rights.ChatSend, rights.ChatRequest); err != nil {
			accessError(w, err)
			return
		}
		created, err = b.store.Invite(ctx, room, self, input.ID, invited)
	} else {
		name, e := b.Users.Username(ctx, self)
		if e != nil {
			accessError(w, e)
			return
		}
		room, created, err = b.store.Thread(ctx, input.ID, self, name, invited)
	}
	if err != nil {
		if errors.Is(err, api.ErrInvalid) {
			http.Error(w, "Invalid selection", 400)
			return
		}
		if errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrConflict) {
			err = rights.ErrConflict
		}
		accessError(w, err)
		return
	}
	if created {
		for recipient := range invited {
			payload, _ := json.Marshal(notify.Notification{ID: "invite-" + room + "-" + digest(recipient), UserID: recipient, Category: "chat", Title: "Chat invitation", Message: "Open Chat to accept or decline.", Click: siteLink("/chat"), CreatedAt: time.Now()})
			_ = b.nc.Publish(notify.SubjectUserNotification, payload)
		}
	}
	respJson(w, map[string]string{"room_id": room}, http.StatusOK)
}
