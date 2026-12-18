package web

import (
	"context"
	"net/http"
	"slices"
	"time"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

// Management ties authentication to a separate, current Scion authority.
type Management struct {
	Users  *who.Who
	Grants *access.Store
}

type permissionLookup func(context.Context, string) (whoAPI.Permissions, error)

func (m Management) permissions(ctx context.Context, id string) (whoAPI.Permissions, error) {
	if m.Grants == nil {
		return whoAPI.Permissions{}, nil
	}
	if !m.Users.Active(ctx, id) {
		return nil, rights.ErrDenied
	}
	actions, err := m.Grants.Permissions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make(whoAPI.Permissions, len(actions))
	for i, p := range actions {
		out[i] = whoAPI.Permission(p)
	}
	return out, nil
}

// Discard embedded JWT permissions even for sessions minted before Scion.
func (lookup permissionLookup) current(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := r.Context().Value(who.ContextKey).(whoAPI.User)
		if ok {
			permissions, err := lookup(r.Context(), u.ID)
			if err != nil {
				accessError(w, err)
				return
			}
			u.Permissions = permissions
			r = r.WithContext(context.WithValue(r.Context(), who.ContextKey, u))
		}
		next.ServeHTTP(w, r)
	})
}

// A publisher may change the publication timestamp alone. Changing live copy
// also requires editing rights, and an author cannot edit already-live content.
func canUpdateArticle(p whoAPI.Permissions, old, next articles.Article) bool {
	edit := slices.Contains(p, rights.Edit)
	publish := slices.Contains(p, rights.Publish)
	if !publish && (old.PublishedAt != 0 || next.PublishedAt != 0) {
		return false
	}
	if edit {
		return true
	}
	return publish && old.PublishedAt != next.PublishedAt && old.Title == next.Title &&
		old.Slug == next.Slug && old.Author == next.Author && old.Subtitle == next.Subtitle &&
		old.Leading == next.Leading && old.Content == next.Content && slices.Equal(old.Tags, next.Tags)
}

// Keep long-running Phos streams tied to the live grant as well as JWT expiry.
func recheckPhos(ctx context.Context, cancel context.CancelFunc, lookup permissionLookup, id string, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p, err := lookup(ctx, id)
			if err != nil || !slices.Contains(p, rights.ViewPhos) {
				cancel()
				return
			}
		}
	}
}
