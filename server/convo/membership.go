package convo

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"jst_dev/server/convo/api"
)

func validRoom(r api.Room) bool {
	switch r.Kind {
	case "":
		return len(r.Members) <= 2 && len(r.Invited) == 0 && (r.Public || len(r.Members) > 0)
	case api.Direct:
		if len(r.Members)+len(r.Invited) > 2 || r.DirectKey == "" {
			return false
		}
	case api.Contact:
		if len(r.Invited) > 0 {
			return false
		}
	case api.Group:
		if r.Closed && len(r.Members) == 0 {
			return !r.Public && len(r.Invited) == 0
		}
	default:
		return false
	}
	if r.Public || len(r.Members) == 0 || len(r.Members)+len(r.Invited) > api.MaxMembers {
		return false
	}
	for i, user := range r.Members {
		if user == "" || r.Names[user] == "" || r.Invited[user] != "" || slices.Contains(r.Members[:i], user) {
			return false
		}
	}
	return true
}

// Contact starts a conversation whose additional members need a signed-in
// account and the notification link. Only the token digest is stored.
func (s *Store) Contact(ctx context.Context, id, user, name, hash string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Guest"
	}
	if hash == "" || len(name) > 120 || strings.ContainsAny(name, "\r\n") || !validID(id) || user == "" {
		return false, api.ErrInvalid
	}
	r := api.Room{Kind: api.Contact, Name: name, JoinHash: hash, Members: []string{user}, Names: map[string]string{user: name},
		NotifyID: id, NotifyAt: time.Now().UnixMilli(), Notification: "publishing"}
	err := s.metadata(ctx, id, r, 0)
	if errors.Is(err, api.ErrConflict) {
		old, e := s.Read(ctx, id)
		if e == nil && old.Kind == api.Contact && old.Members[0] == user && old.Name == name {
			return false, nil
		}
	}
	return err == nil, err
}

// RetryNotification claims one publication attempt and revokes older links.
// The first manual retry is immediate. Later attempts share a per-room cooldown.
func (s *Store) RetryNotification(ctx context.Context, id, owner, attempt, hash string, reopen bool) (bool, error) {
	if !validID(attempt) || attempt == id || hash == "" {
		return false, api.ErrInvalid
	}
	created := false
	err := s.changeMembership(ctx, id, func(r *api.State) error {
		created = false
		now := time.Now()
		if r.NotifyID == attempt && r.Kind == api.Contact && r.Members[0] == owner {
			return errAlreadyJoined
		}
		if !r.CanNotify(owner, now) || r.Closed != reopen {
			return api.ErrDenied
		}
		if r.NotifyID != "" && r.NotifyID != id && now.Sub(time.UnixMilli(r.NotifyAt)) < time.Minute {
			return api.ErrTooSoon
		}
		r.Closed, r.ClosedBy, r.JoinHash = false, "", hash
		r.NotifyID, r.NotifyAt, r.Notification = attempt, now.UnixMilli(), "publishing"
		created = true
		return nil
	})
	return created && err == nil, err
}

// FinishNotification never revives a closed chat or overwrites a newer attempt.
func (s *Store) FinishNotification(ctx context.Context, id, attempt string, published bool) error {
	return s.changeMembership(ctx, id, func(r *api.State) error {
		if r.Kind != api.Contact || r.NotifyID != attempt || r.Closed || r.Notification != "publishing" {
			return errAlreadyJoined
		}
		r.Notification = "unconfirmed"
		if published {
			r.Notification = "published"
		}
		return nil
	})
}

func (s *Store) canJoin(ctx context.Context, r api.State, user string) bool {
	if r.Closed || r.Suspended || r.Member(user) || len(r.Members) >= api.MaxMembers || user == "" || strings.HasPrefix(user, "guest-") {
		return false
	}
	for _, member := range r.Members {
		if s.Blocked(ctx, user, member) {
			return false
		}
	}
	return true
}

func activity(r *api.State, name, action string) {
	changes := r.Activity
	if len(changes) >= 16 {
		changes = changes[1:]
	}
	r.Activity = append(slices.Clone(changes), api.Activity{Name: name, Action: action, At: time.Now().UnixMilli()})
}

func addMember(r *api.State, user, name string) {
	r.Members = append(slices.Clone(r.Members), user)
	r.Names = maps.Clone(r.Names)
	r.Names[user] = name
	activity(r, name, "joined")
}

// JoinContact retries only membership conflicts. Concurrent responders can
// each join, and closing the room permanently invalidates the original link.
func (s *Store) JoinContact(ctx context.Context, id, user, name, hash string) error {
	return s.changeMembership(ctx, id, func(r *api.State) error {
		if r.Kind != api.Contact || hash == "" || r.JoinHash != hash || name == "" {
			return api.ErrDenied
		}
		if r.Member(user) {
			return errAlreadyJoined
		}
		if !s.canJoin(ctx, *r, user) {
			return api.ErrJoinRestricted
		}
		addMember(r, user, name)
		return nil
	})
}

var errAlreadyJoined = errors.New("already joined")

func (s *Store) changeMembership(ctx context.Context, id string, change func(*api.State) error) error {
	for range api.MaxMembers {
		r, err := s.Read(ctx, id)
		if err != nil {
			return err
		}
		if err = change(&r); errors.Is(err, errAlreadyJoined) {
			return nil
		}
		if err != nil {
			return err
		}
		err = s.metadata(ctx, id, r.Room, r.Version)
		if !errors.Is(err, api.ErrConflict) {
			return err
		}
	}
	return api.ErrConflict
}

func exclude[T any](items [api.MaxMembers]T, i int) [api.MaxMembers]T {
	copy(items[i:], items[i+1:])
	var zero T
	items[api.MaxMembers-1] = zero
	return items
}

// Leave revokes the departing participant's membership and drops only their
// settings. Keep their display name for retained posts.
func (s *Store) Leave(ctx context.Context, id, user string) error {
	return s.changeMembership(ctx, id, func(r *api.State) error {
		i := slices.Index(r.Members, user)
		if i < 0 || r.Kind != api.Group && (r.Kind != api.Contact || i == 0) {
			return api.ErrDenied
		}
		r.Members = slices.Delete(slices.Clone(r.Members), i, i+1)
		if len(r.Members) == 0 {
			r.Invited = nil
			r.Inviters = nil
			r.Closed = true
		}
		r.Muted = exclude(r.Muted, i)
		r.Archived = exclude(r.Archived, i)
		r.Reactions = maps.Clone(r.Reactions)
		for seq, values := range r.Reactions {
			r.Reactions[seq] = exclude(values, i)
		}
		activity(r, r.Names[user], "left")
		return nil
	})
}
