package convo

import (
	"context"
	"maps"
	"slices"
	"strings"

	"jst_dev/server/convo/api"
)

func edited(posts []api.Message, change api.Message) []api.Message {
	for i, p := range posts {
		if p.Seq != change.Edit || p.Sender != change.Sender || p.File != "" {
			continue
		}
		out := slices.Clone(posts)
		at, seq := p.At, p.Seq
		if p.Edited {
			at, seq = p.EditedAt, p.Revision
		}
		out[i].Previous = &api.Revision{Seq: seq, At: at, Text: p.Text, Previous: p.Previous}
		out[i].Revision = change.Seq
		out[i].EditedAt = change.At
		out[i].Text = change.Text
		out[i].Edited = true
		return out
	}
	return posts
}

// Change applies a member command using the same membership revision as a send.
func (s *Store) Change(ctx context.Context, id, user, kind string, seq uint64, cmdID, text string) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	seat := slices.Index(r.Members, user)
	if seat < 0 || r.Suspended && kind != "unblock" && kind != "archive" && kind != "restore" && kind != "mute" && kind != "unmute" {
		return api.ErrDenied
	}
	switch kind {
	case "transfer", "accept", "cancel":
		if r.Kind != "" || len(r.Members) != 2 || r.Closed || r.Reported {
			return api.ErrDenied
		}
		switch kind {
		case "transfer":
			if seat != 1 || r.Transfer || len(r.Former) >= 8 {
				return api.ErrDenied
			}
			r.Transfer = true
		case "cancel":
			if !r.Transfer {
				return api.ErrDenied
			}
			r.Transfer = false
		case "accept":
			if seat != 0 || !r.Transfer {
				return api.ErrDenied
			}
			former := make(map[string]string)
			maps.Copy(former, r.Former)
			name := r.Responder
			if name == "" {
				name = "Support"
			}
			former[r.Members[1]] = name
			r.Former = former
			r.Responder = ""
			r.Members = slices.Clone(r.Members[:1])
			r.Transfer = false
			r.Muted[1], r.Archived[1] = false, false
			r.Reactions = nil
		}
	case "mute", "unmute":
		r.Muted[seat] = kind == "mute"
	case "archive", "restore":
		r.Archived[seat] = kind == "archive"
	case "block":
		if r.Closed || r.Kind == api.Group || r.Kind == api.Contact || len(r.Members) != 2 {
			return api.ErrDenied
		}
		r.Transfer = false
		r.Blocked[seat] = true
		r.Closed = true
		r.ClosedBy = ""
	case "unblock":
		if seat > 1 || !r.Blocked[seat] {
			return api.ErrDenied
		}
		r.Blocked[seat] = false
		if !r.Blocked[1-seat] {
			r.ClosedBy = user
		}
	case "reopen":
		if r.Kind == api.Direct || r.Kind == api.Contact && len(r.Members) == 1 || !r.Closed || r.ClosedBy != user || r.Reported {
			return api.ErrDenied
		}
		r.Closed = false
		r.ClosedBy = ""
	case "edit", "delete", "react":
		p, ok := r.FindVisible(seq)
		if !ok || r.Closed || kind != "delete" && !r.CanSend() {
			return api.ErrDenied
		}
		if kind == "react" {
			if !slices.Contains([]string{"", "👍", "❤️", "😂", "🎉", "👀", "🙏"}, text) {
				return api.ErrInvalid
			}
			reactions := make(map[uint64][api.MaxMembers]string)
			posts := r.HistoryWindow().Posts
			for key, val := range r.Reactions {
				if retained(posts, key) {
					reactions[key] = val
				}
			}
			pair := reactions[seq]
			pair[seat] = text
			if pair == [api.MaxMembers]string{} {
				delete(reactions, seq)
			} else {
				reactions[seq] = pair
			}
			r.Reactions = reactions
		} else {
			if p.Sender != user || slices.Contains(r.Flagged, seq) {
				return api.ErrDenied
			}
			if kind == "edit" {
				if p.File != "" || strings.TrimSpace(text) == p.Text {
					return api.ErrInvalid
				}
				return s.appendPost(ctx, r, api.Message{ID: cmdID, Sender: user, Text: text, Edit: seq})
			}
			r.Hidden = append(slices.Clone(r.Hidden), seq)
			r.Deleted = append(slices.Clone(r.Deleted), seq)
			if _, ok := r.Reactions[seq]; ok {
				r.Reactions = maps.Clone(r.Reactions)
				delete(r.Reactions, seq)
			}
			return s.saveReports(ctx, r)
		}
	default:
		return api.ErrInvalid
	}
	return s.metadata(ctx, id, r.Room, r.Version)
}

func claimed(posts []api.Message, guest, account string) []api.Message {
	out := slices.Clone(posts)
	for i, p := range out {
		if p.Sender == guest {
			out[i].Sender = account
		}
	}
	return out
}

// Claim moves a single guest seat to a signed-in account after explicit consent.
// The gateway verifies both credentials. No guest grants follow the user.
func (s *Store) Claim(ctx context.Context, id, guest, account string) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if account == "" || strings.HasPrefix(account, "guest-") || !strings.HasPrefix(guest, "guest-") {
		return api.ErrDenied
	}
	if len(r.Members) == 0 || r.Members[0] != guest || r.Member(account) || r.Former[account] != "" || r.Guest != "" || r.Suspended {
		return api.ErrDenied
	}
	for _, member := range r.Members[1:] {
		if s.Blocked(ctx, account, member) {
			return api.ErrDenied
		}
	}
	if r.Names != nil {
		r.Names = maps.Clone(r.Names)
		r.Names[account] = r.Names[guest]
		delete(r.Names, guest)
	}
	r.Guest = guest
	r.Members = slices.Clone(r.Members)
	r.Members[0] = account
	if r.ClosedBy == guest {
		r.ClosedBy = account
	}
	return s.metadata(ctx, id, r.Room, r.Version)
}

func pair(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func blockedPair(r api.Room) [2]string {
	if len(r.Members) == 2 && (r.Blocked[0] || r.Blocked[1]) {
		return pair(r.Members[0], r.Members[1])
	}
	return [2]string{}
}

func (d directory) state(id string) api.State {
	r := d.rooms[id]
	if len(d.blocks) > 0 {
		for i, user := range r.Members {
			for _, other := range r.Members[i+1:] {
				if d.blocks[pair(user, other)] > 0 {
					r.Suspended = true
				}
			}
		}
	}
	return r
}

// Blocked applies a private block in either direction across rooms and requests.
func (s *Store) Blocked(ctx context.Context, a, b string) bool {
	blocked := true
	err := s.rooms.Read(ctx, 0, func(d directory, _ uint64) { blocked = d.blocks[pair(a, b)] > 0 })
	return err != nil || blocked
}
