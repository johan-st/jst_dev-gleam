package convo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo/api"
	"jst_dev/server/internal/sitekv"
	"jst_dev/server/projection"
)

// One cursor per room seat. Keep reads out of the membership CAS and the
// permanent metadata journal. A receipt expires after its messages do.
const readSubject = "$KV." + sitekv.Chat + "." + sitekv.ReadPrefix

type receipts struct {
	positions map[string]uint64
	flags     map[string]map[uint64]uint64
	changed   string
}

func (s *Store) openReceipts(ctx context.Context) error {
	kv, err := sitekv.Open(ctx, s.js, sitekv.Chat)
	if err != nil {
		return err
	}
	s.receipts = kv
	s.reads, err = projection.Follow(ctx, s.nc, projection.Source[receipts]{
		Stream: "KV_" + sitekv.Chat, Filter: readSubject + ">", Latest: true,
		Empty: func() receipts {
			return receipts{positions: make(map[string]uint64), flags: make(map[string]map[uint64]uint64)}
		},
		Apply: func(r *receipts, m jetstream.Msg, _ uint64) error {
			key := strings.TrimPrefix(m.Subject(), readSubject)
			seq, err := strconv.ParseUint(string(m.Data()), 10, 64)
			if err != nil {
				return err
			}
			room, target, _ := strings.Cut(key, ".")
			if api.GameID(room) != "" {
				post, err := strconv.ParseUint(target, 10, 64)
				if err != nil {
					return err
				}
				if r.flags[room] == nil {
					r.flags[room] = map[uint64]uint64{}
				}
				r.flags[room][post] = seq
			} else {
				r.positions[key] = seq
			}
			r.changed = room
			return nil
		},
	})
	return err
}

// WatchReads signals changes. The caller must recheck membership before delivery.
func (s *Store) WatchReads(ctx context.Context, room string) (<-chan string, error) {
	_, ch, err := projection.Subscribe(ctx, s.reads, func(receipts) []string { return nil }, func(r receipts) (string, bool) {
		return r.changed, room == "" || room == r.changed
	})
	return ch, err
}

func receiptKey(state api.State, seat int) string {
	if state.Kind != "" && (seat != 0 || state.Kind != api.Contact) {
		return fmt.Sprintf("%s.%x", state.ID, sha256.Sum256([]byte(state.Members[seat])))
	}
	if seat == 1 {
		seat += len(state.Former)
	}
	return state.ID + "." + strconv.Itoa(seat)
}

// Positions returns independent read cursors in active member order.
func (s *Store) Positions(ctx context.Context, state api.State) ([api.MaxMembers]uint64, error) {
	var out [api.MaxMembers]uint64
	err := s.reads.Read(ctx, 0, func(r receipts, _ uint64) {
		for i := range state.Members {
			out[i] = r.positions[receiptKey(state, i)]
		}
	})
	return out, err
}

// MarkRead advances only to an actual visible message in this member's room.
func (s *Store) MarkRead(ctx context.Context, room, user string, seq uint64) error {
	r, err := s.Read(ctx, room)
	if err != nil {
		return err
	}
	seat := slices.Index(r.Members, user)
	posts, _ := r.HistoryWindow().Since(0, time.Now())
	if seat < 0 || !slices.ContainsFunc(posts, func(p api.Message) bool { return !p.Deleted && p.Seq == seq && p.Sender != user }) {
		return api.ErrDenied
	}
	key := sitekv.ReadPrefix + receiptKey(r, seat)
	for range 3 {
		var rev uint64
		old, err := s.receipts.Get(ctx, key)
		if err == nil {
			n, err := strconv.ParseUint(string(old.Value()), 10, 64)
			if err != nil {
				return err
			}
			if n >= seq {
				return nil
			}
			rev = old.Revision()
		} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
			return err
		}
		revision, err := s.receipts.Update(ctx, key, []byte(strconv.FormatUint(seq, 10)), rev)
		if errors.Is(err, jetstream.ErrKeyExists) {
			continue
		}
		if err != nil {
			return err
		}
		return s.reads.Read(ctx, revision, func(receipts, uint64) {})
	}
	return api.ErrConflict
}

// GameFlags overlays moderation on the game timeline without creating a
// private membership record. Only sequence numbers and status codes are kept.
func (s *Store) GameFlags(ctx context.Context, r api.State) (api.State, error) {
	err := s.reads.Read(ctx, 0, func(index receipts, _ uint64) {
		flags := index.flags[r.ID]
		for _, p := range r.Posts {
			switch flags[p.Seq] {
			case 1:
				r.Flagged = append(r.Flagged, p.Seq)
			case 2:
				r.Hidden = append(r.Hidden, p.Seq)
			}
		}
	})
	return r, err
}

// GameReport requires a live game role at the web boundary or the hide grant.
func (s *Store) GameReport(ctx context.Context, room string, seq uint64, hide bool) error {
	if api.GameID(room) == "" || seq == 0 {
		return api.ErrInvalid
	}
	r, err := s.Read(ctx, room)
	if err != nil {
		return err
	}
	if _, ok := r.FindVisible(seq); !ok {
		return api.ErrDenied
	}
	key := sitekv.ReadPrefix + fmt.Sprintf("%s.%d", room, seq)
	var rev uint64
	if hide {
		entry, e := s.receipts.Get(ctx, key)
		if e != nil || string(entry.Value()) != "1" {
			return api.ErrDenied
		}
		rev, err = s.receipts.Update(ctx, key, []byte("2"), entry.Revision())
	} else {
		rev, err = s.receipts.Create(ctx, key, []byte("1"))
		if errors.Is(err, jetstream.ErrKeyExists) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return s.reads.Read(ctx, rev, func(receipts, uint64) {})
}
