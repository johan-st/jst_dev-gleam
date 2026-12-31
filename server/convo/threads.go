package convo

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/google/uuid"

	"jst_dev/server/convo/api"
)

// Thread invites a fixed set of accounts. One direct conversation per pair
// stays active. Two gateways starting the same pair race on the same subject.
func (s *Store) Thread(ctx context.Context, id, owner, name string, invited map[string]string) (string, bool, error) {
	if !validID(id) || owner == "" || strings.HasPrefix(owner, "guest-") || name == "" || len(invited) < 1 || len(invited) >= api.MaxMembers {
		return "", false, api.ErrInvalid
	}
	ids := []string{owner}
	for user, label := range invited {
		if user == "" || strings.HasPrefix(user, "guest-") || user == owner || label == "" {
			return "", false, api.ErrInvalid
		}
		for _, other := range ids {
			if s.Blocked(ctx, user, other) {
				return "", false, api.ErrDenied
			}
		}
		ids = append(ids, user)
	}
	r := api.Room{Kind: api.Group, Name: name, Members: []string{owner}, Names: map[string]string{owner: name}, Invited: invited}
	if len(invited) == 1 {
		r.Kind = api.Direct
		peers := pair(owner, ids[1])
		r.DirectKey = uuid.NewSHA1(uuid.NameSpaceURL, []byte("chat/direct/"+peers[0]+"/"+peers[1])).String()
		var previous api.State
		err := s.rooms.Read(ctx, 0, func(d directory, _ uint64) {
			for _, room := range d.rooms {
				if room.Kind == api.Direct && room.DirectKey == r.DirectKey && room.Created > previous.Created {
					previous = room
				}
			}
		})
		if err != nil {
			return "", false, err
		}
		if previous.ID != "" && !previous.Closed {
			if !previous.Member(owner) {
				return "", false, api.ErrConflict
			}
			return previous.ID, false, nil
		}
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.DirectKey+"/"+previous.ID)).String()
	}
	err := s.metadata(ctx, id, r, 0)
	if errors.Is(err, api.ErrConflict) {
		old, e := s.Read(ctx, id)
		if e == nil && old.Kind == r.Kind && !old.Closed && old.Member(owner) {
			return id, false, nil
		}
	}
	return id, err == nil, err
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
		if accept {
			if !s.canJoin(ctx, *r, user) {
				return api.ErrDenied
			}
			addMember(r, user, name)
		} else {
			activity(r, name, "declined")

			if len(r.Invited) == 0 && len(r.Members) == 1 {
				r.Closed = true
			}
		}
		return nil
	})
}
