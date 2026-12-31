package who

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/who/api"
)

// Accounts returns account metadata for server-side filtering, including unlisted users.
func (w *Who) Accounts(ctx context.Context) ([]api.UserFullResponse, error) {
	watch, err := w.userRepo.kv.WatchAll(ctx, jetstream.IgnoreDeletes())
	if err != nil {
		return nil, err
	}
	defer watch.Stop()
	var users []api.UserFullResponse
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case item, ok := <-watch.Updates():
			if !ok {
				return nil, errors.New("incomplete directory")
			}
			if item == nil {
				slices.SortFunc(users, func(a, b api.UserFullResponse) int { return cmp.Compare(a.Username, b.Username) })
				return users, nil
			}
			var u api.UserFullResponse
			if json.Unmarshal(item.Value(), &u) != nil || u.ID != item.Key() {
				return nil, errors.New("invalid account")
			}
			u.Permissions = nil
			users = append(users, u)
		}
	}
}

// InviteeID rechecks the exact username and visibility on the current account.
// Treat an unlisted player the same as an unknown name, even for stale selections.
func (w *Who) InviteeID(ctx context.Context, name string) (string, error) {
	id := w.userRepo.lookupID("", name)
	if id == "" {
		return "", nil
	}
	user, err := w.userRepo.get(ctx, id)
	if err != nil {
		return "", err
	}
	if user.Unlisted || user.Username != name || user.ID != id {
		return "", nil
	}
	return id, nil
}

// Username reads the current public handle for a verified account.
func (w *Who) Username(ctx context.Context, id string) (string, error) {
	user, err := w.userRepo.get(ctx, id)
	if err != nil {
		return "", err
	}
	return user.Username, nil
}

// Active checks a subject against Who rather than relying on an old login.
func (w *Who) Active(ctx context.Context, id string) bool {
	if id == "" {
		return false
	}
	entry, err := w.userRepo.kv.Get(ctx, id)
	if err != nil {
		return false
	}
	var u struct{ ID string }
	return json.Unmarshal(entry.Value(), &u) == nil && u.ID == id
}

// Check the shared directory, including unlisted accounts. Empty addresses
// belong to no one and may be omitted on any number of accounts.
func (w *Who) checkIdentity(ctx context.Context, exceptID, username, email string) error {
	users, err := w.Accounts(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.ID == exceptID {
			continue
		}
		if (email != "" && strings.EqualFold(u.Email, email)) || (username != "" && strings.EqualFold(u.Username, username)) {
			return api.ErrRegistration
		}
	}
	return nil
}

// PrepareRegistration validates and hashes without creating a login. The new
// ID comes from the invitation transaction, never the submitted form.
func (w *Who) PrepareRegistration(ctx context.Context, id string, req api.UserCreateRequest) (func() error, error) {
	req.Normalize()
	if req.Validate() != nil || len(req.Password) < 12 || len(req.Password) > 256 {
		return nil, api.ErrRegistration
	}
	if err := w.checkIdentity(ctx, "", req.Username, req.Email); err != nil {
		return nil, err
	}
	user, err := w.prepareUser(id, req)
	if err != nil {
		return nil, err
	}
	return func() error { return w.userRepo.Put(id, user) }, nil
}
