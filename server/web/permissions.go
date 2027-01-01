package web

import (
	"context"
	"net/http"
	"slices"
	"time"

	"scion/opgrant"

	"github.com/nats-io/nats.go"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	"jst_dev/server/jst_log"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

// Management ties authentication to a separate, current Scion authority.
type Management struct {
	Users       *who.Who
	Grants      *access.Store
	RoomStorage *nats.Conn
	changes     *directoryChanges
	inviteLog   *jst_log.Logger
}

func (m Management) roomStorage(shared *nats.Conn) *nats.Conn {
	if m.RoomStorage != nil {
		return m.RoomStorage
	}
	return shared
}

type permissionLookup func(context.Context, string) (whoAPI.Permissions, []string, error)

// Each adapter supplies the resource and the actual command it will dispatch.
// Neither the browser nor the JWT supplies action names or proof material.
type authorize func(r *http.Request, resource []string, command []byte, actions ...string) error

func (m Management) authorize(r *http.Request, resource []string, command []byte, actions ...string) (err error) {
	start := time.Now()
	defer func() { accessTiming(r.Context(), start, err) }()
	id := userIDFromRequest(r)
	exp, _ := r.Context().Value(sessionExpiryKey{}).(int64)
	if id == "" || id == access.GameGuest || id == access.ChatGuest || exp <= time.Now().Unix() || m.Users == nil || !m.Users.Active(r.Context(), id) {
		return rights.ErrDenied
	}
	caller := opgrant.Principal{SubjectID: id, SessionExpiresAt: uint64(exp)}
	return m.Grants.Authorize(r.Context(), caller, resource, command, actions...)
}

// Only game and chat session handlers can select a guest subject. An
// authenticated or expired login must never acquire fallback permissions.
func (m Management) authorizeGuest(r *http.Request, subject string, path []string, data []byte, actions ...string) (err error) {
	start := time.Now()
	defer func() { accessTiming(r.Context(), start, err) }()
	now := time.Now().Unix()
	if now <= 0 || (subject != access.GameGuest && subject != access.ChatGuest) || userIDFromRequest(r) != "" || hasLoginCookie(r) {
		return rights.ErrDenied
	}
	guest := opgrant.Principal{SubjectID: subject, SessionExpiresAt: uint64(now) + opgrant.MaxAgeSeconds}
	return m.Grants.Authorize(r.Context(), guest, path, data, actions...)
}

func (check authorize) require(w http.ResponseWriter, r *http.Request, resource []string, command []byte, actions ...string) bool {
	if userIDFromRequest(r) == "" {
		http.Error(w, "Sign in required.", http.StatusUnauthorized)
		return false
	}
	if err := check(r, resource, command, actions...); err != nil {
		accessError(w, err)
		return false
	}
	return true
}

func (m Management) permissions(ctx context.Context, id string) (whoAPI.Permissions, []string, error) {
	if m.Grants == nil {
		return whoAPI.Permissions{}, nil, nil
	}
	if m.Users == nil || id == access.GameGuest || id == access.ChatGuest || !m.Users.Active(ctx, id) {
		return nil, nil, rights.ErrDenied
	}
	actions, wide, err := m.Grants.Hints(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	out := make(whoAPI.Permissions, len(actions))
	for i, p := range actions {
		out[i] = whoAPI.Permission(p)
	}
	return out, wide, nil
}

// Discard embedded JWT permissions even for sessions minted before Scion.
func (lookup permissionLookup) current(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateDataHeaders(w)
		u, ok := r.Context().Value(who.ContextKey).(whoAPI.User)
		if ok {
			permissions, wide, err := lookup(r.Context(), u.ID)
			if err != nil {
				accessError(w, err)
				return
			}
			u.Permissions = permissions
			u.Wide = wide
			r = r.WithContext(context.WithValue(r.Context(), who.ContextKey, u))
		}
		next.ServeHTTP(w, r)
	})
}

// Only a publication timestamp change can be made with Publish alone.
func articleActions(old, next articles.Article) []string {
	if old.PublishedAt == 0 && next.PublishedAt == 0 {
		return []string{rights.Edit}
	}
	if old.PublishedAt != next.PublishedAt && old.Title == next.Title &&
		old.Slug == next.Slug && old.Author == next.Author && old.Subtitle == next.Subtitle &&
		old.Leading == next.Leading && old.Content == next.Content && slices.Equal(old.Tags, next.Tags) {
		return []string{rights.Publish}
	}
	return []string{rights.Edit, rights.Publish}
}

// Bound protected streams to session expiry and current acting authority.
func streamContext(r *http.Request, check func(context.Context) error) (context.Context, context.CancelFunc) {
	ctx := r.Context()
	var cancel context.CancelFunc
	if expiry, ok := ctx.Value(sessionExpiryKey{}).(int64); ok {
		ctx, cancel = context.WithDeadline(ctx, time.Unix(expiry, 0))
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	go recheckStream(ctx, cancel, check, 10*time.Second)
	return ctx, cancel
}

func recheckStream(ctx context.Context, cancel context.CancelFunc, check func(context.Context) error, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := check(ctx); err != nil {
				cancel()
				return
			}
		}
	}
}
