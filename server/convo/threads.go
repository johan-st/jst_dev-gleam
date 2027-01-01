package convo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"

	"jst_dev/server/convo/api"
)

// Tie the idempotency key to the author and exact set of invited accounts.
func invitationKey(owner string, invited map[string]string) string {
	keys := slices.Sorted(maps.Keys(invited))
	sum := sha256.Sum256([]byte(owner + "\x00" + strings.Join(keys, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (s *Store) checkInvitations(ctx context.Context, r api.Room, invited map[string]string) error {
	ids := append(slices.Clone(r.Members), slices.Collect(maps.Keys(r.Invited))...)
	for user, label := range invited {
		if user == "" || strings.HasPrefix(user, "guest-") || label == "" {
			return api.ErrInvalid
		}
		for _, other := range ids {
			if user == other || s.Blocked(ctx, user, other) {
				return api.ErrDenied
			}
		}
		ids = append(ids, user)
	}
	return nil
}

// Thread creates a separate conversation for every new request ID, including
// a pair that already shares a direct chat. A retried request never re-invites.
func (s *Store) Thread(ctx context.Context, id, owner, name string, invited map[string]string) (string, bool, error) {
	if !validID(id) || owner == "" || strings.HasPrefix(owner, "guest-") || name == "" || len(invited) < 1 || len(invited) >= api.MaxMembers {
		return "", false, api.ErrInvalid
	}
	r := api.Room{Kind: api.Group, Name: name, Members: []string{owner}, Names: map[string]string{owner: name}, CreationKey: invitationKey(owner, invited)}
	if len(invited) == 1 {
		// Retain the marker expected by earlier readers of the CHAT stream.
		r.Kind, r.DirectKey = api.Direct, id
	}
	if err := s.checkInvitations(ctx, r, invited); err != nil {
		return "", false, err
	}
	r.Invited = invited
	err := s.metadata(ctx, id, r, 0)
	if errors.Is(err, api.ErrConflict) {
		old, e := s.Read(ctx, id)
		if e == nil && old.CreationKey == r.CreationKey && old.Member(owner) {
			return id, false, nil
		}
	}
	return id, err == nil, err
}

// Invite expands a thread in one metadata commit. Re-evaluate the whole
// selection if another gateway changed the membership at the same time.
func (s *Store) Invite(ctx context.Context, id, user, attempt string, invited map[string]string) (bool, error) {
	if !validID(attempt) || len(invited) < 1 || len(invited) >= api.MaxMembers {
		return false, api.ErrInvalid
	}
	key := invitationKey(user, invited)
	created := false
	err := s.changeMembership(ctx, id, func(r *api.State) error {
		created = false
		if r.InviteID == attempt {
			if r.InviteKey == key && r.Member(user) {
				return errAlreadyJoined
			}
			return api.ErrConflict
		}
		if len(invited) > r.InviteSlots(user) {
			return api.ErrDenied
		}
		if err := s.checkInvitations(ctx, r.Room, invited); err != nil {
			return err
		}
		r.Kind, r.DirectKey = api.Group, ""
		r.InviteID, r.InviteKey = attempt, key
		pending := maps.Clone(invited)
		maps.Copy(pending, r.Invited)
		r.Invited = pending
		authors := make(map[string]string, len(pending))
		maps.Copy(authors, r.Inviters)
		for recipient := range invited {
			authors[recipient] = r.Names[user]
		}
		r.Inviters = authors
		created = true
		return nil
	})
	return created && err == nil, err
}

// Answer only admits the addressed account. Pending invitations expose no
// messages, attachments, read receipts or presence.
func (s *Store) Answer(ctx context.Context, id, user string, accept bool) error {
	return s.changeMembership(ctx, id, func(r *api.State) error {
		if r.Closed || r.Kind != api.Direct && r.Kind != api.Group {
			return api.ErrDenied
		}
		if r.Member(user) && accept {
			return errAlreadyJoined
		}
		name := r.Invited[user]
		if name == "" {
			return api.ErrDenied
		}
		r.Invited = maps.Clone(r.Invited)
		delete(r.Invited, user)
		r.Inviters = maps.Clone(r.Inviters)
		delete(r.Inviters, user)
		if accept {
			if !s.canJoin(ctx, *r, user) {
				return api.ErrDenied
			}
			addMember(r, user, name)
		} else {
			activity(r, name, "declined")

			if r.Kind == api.Direct && len(r.Invited) == 0 && len(r.Members) == 1 {
				r.Closed = true
			}
		}
		return nil
	})
}
