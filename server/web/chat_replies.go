package web

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"jst_dev/server/convo/api"
)

// Sequence numbers span the entire journal. Count rows in this room's
// visible suffix, including own messages and tombstones, to find the page.
func chatPageThrough(posts []api.Message, target string) int {
	seq, err := strconv.ParseUint(target, 10, 64)
	if err != nil || seq == 0 {
		return 0
	}
	i := slices.IndexFunc(posts, func(p api.Message) bool { return p.Seq == seq })
	if i < 0 {
		return 0
	}
	return min(api.History, ((len(posts)-i+api.Window-1)/api.Window)*api.Window)
}

// Resolve one level of previews from this authorized snapshot only. An
// unloaded parent can be previewed, but an expired or hidden one cannot.
// Track the earliest source so expiry or eviction refreshes cached previews
// even when the reply itself is still present in the client's window.
func (s *chatSession) replySources(posts []api.Message, initial bool) map[uint64]*api.Message {
	var sources map[uint64]*api.Message
	for _, post := range posts[max(0, len(posts)-s.limit):] {
		if post.ReplyTo != 0 {
			if sources == nil {
				sources = make(map[uint64]*api.Message)
			}
			sources[post.ReplyTo] = nil
		}
	}
	delete(s.expiry, s.room)
	var first uint64
	if len(sources) > 0 {
		for i := range posts {
			p := &posts[i]
			if _, ok := sources[p.Seq]; ok {
				sources[p.Seq] = p
				if first == 0 {
					first = p.Seq
					s.scheduleRefresh(p.At.Add(api.Retention))
				}
			}
		}
	}
	// On reconnect we cannot trust the previous connection's preview state.
	if initial && len(sources) > 0 || s.replyFloor != 0 && sources[s.replyFloor] == nil {
		s.after = 0
	}
	s.replyFloor = first
	return sources
}

// Delivery recovery and reply expiry share one timer per subscription.
func (s *chatSession) scheduleRefresh(when time.Time) {
	if scheduled, ok := s.expiry[s.room]; !ok || when.Before(scheduled) {
		s.expiry[s.room] = when
	}
}

func (p *chatPost) setReply(r api.State, seq uint64, source *api.Message) {
	p.ReplyTo = strconv.FormatUint(seq, 10)
	if source == nil {
		return
	}
	p.ReplyAt = source.At.UnixMilli()
	if source.Deleted {
		p.ReplyDeleted = true
		return
	}
	if api.GameID(r.ID) != "" {
		p.ReplyName = source.Name
	} else {
		p.ReplyName = chatDisplayName(r, source.Sender)
	}
	p.ReplyText = strings.Join(strings.Fields(source.Text), " ")
	if runes := []rune(p.ReplyText); len(runes) > 120 {
		p.ReplyText = string(runes[:119]) + "…"
	}
}
