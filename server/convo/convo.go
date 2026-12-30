// Package convo projects one committed chat stream and relays transient typing.
package convo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo/api"
	"jst_dev/server/projection"
)

const prefix = "chat."

type directory struct {
	rooms    map[string]api.State
	changed  string
	metadata bool
}

func (d *directory) apply(m jetstream.Msg, seq uint64) error {
	id, meta := strings.CutSuffix(strings.TrimPrefix(m.Subject(), prefix), ".meta")
	game := !meta && api.GameID(id) != ""
	if !game && !validID(id) {
		return api.ErrInvalid
	}
	s := d.rooms[id]
	if meta {
		var r api.Room
		if json.Unmarshal(m.Data(), &r) != nil || len(r.Members) > 2 || !r.Public && len(r.Members) == 0 || m.Headers().Get(jetstream.MsgTTLHeader) != "" {
			return api.ErrInvalid
		}
		s.ID, s.Version, s.Room = id, seq, r
	} else {
		var p api.Message
		if json.Unmarshal(m.Data(), &p) != nil || !validID(p.ID) || p.Sender == "" || p.Text == "" {
			return api.ErrInvalid
		}
		if game {
			if !validPlayer(p) {
				return api.ErrInvalid
			}
			s.ID = id
		} else if s.Version == 0 || p.Name != "" || p.Role != "" {
			return api.ErrInvalid
		}
		info, err := m.Metadata()
		if err != nil {
			return err
		}
		p.Seq, p.At = seq, info.Timestamp
		// Published snapshots never share a mutable backing array with the next update.
		previous := s.Posts
		if len(previous) == api.Window {
			previous = previous[1:]
		}
		s.Posts = append(slices.Clone(previous), p)
	}
	d.rooms[id] = s
	d.changed, d.metadata = id, meta
	return nil
}

// Store is shared by every socket on this server. The parent context owns its lifetime.
type Store struct {
	js        jetstream.JetStream
	nc        *nats.Conn
	rooms     *projection.View[directory]
	mu        sync.Mutex
	listeners map[chan string]string
}

// Open never modifies a legacy stream or silently changes its retention policy.
func Open(ctx context.Context, nc *nats.Conn) (*Store, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	subjects := []string{"chat.*", "chat.*.meta"}
	stream, err := js.Stream(ctx, api.Stream)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		stream, err = js.CreateStream(ctx, jetstream.StreamConfig{Name: api.Stream, Subjects: subjects, Storage: jetstream.FileStorage,
			MaxBytes: 50 << 20, Discard: jetstream.DiscardNew, AllowMsgTTL: true})
	}
	if err != nil {
		return nil, err
	}
	cfg := stream.CachedInfo().Config
	if !slices.Equal(cfg.Subjects, subjects) || cfg.Retention != jetstream.LimitsPolicy || cfg.Storage != jetstream.FileStorage ||
		cfg.MaxAge != 0 || cfg.MaxMsgs > 0 || cfg.MaxMsgsPerSubject > 0 || cfg.Discard != jetstream.DiscardNew || !cfg.AllowMsgTTL {
		return nil, errors.New("incompatible CHAT stream configuration")
	}
	rooms, err := projection.Follow(ctx, nc, projection.Source[directory]{
		Stream: api.Stream, Filter: "chat.>", Empty: func() directory { return directory{rooms: map[string]api.State{}} }, Apply: (*directory).apply,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{nc: nc, js: js, rooms: rooms, listeners: make(map[chan string]string)}
	sub, err := nc.Subscribe("chat.*.typing", s.relay)
	if err != nil {
		rooms.Close()
		return nil, err
	}
	// Another instance may publish its first pulse as soon as Open returns.
	if err := nc.FlushTimeout(3 * time.Second); err != nil {
		_ = sub.Unsubscribe()
		rooms.Close()
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = sub.Unsubscribe(); rooms.Close() })
	return s, nil
}

func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

// Read returns one immutable room from the current local projection.
func (s *Store) Read(ctx context.Context, id string) (api.State, error) {
	var r api.State
	err := s.rooms.Read(ctx, 0, func(d directory, _ uint64) { r = d.rooms[id] })
	if err == nil && r.ID == "" {
		err = api.ErrDenied
	}
	return r, err
}

// Watch snapshots and follows either one conversation or metadata only for the directory.
func (s *Store) Watch(ctx context.Context, id string) ([]api.State, <-chan api.State, error) {
	return projection.Subscribe(ctx, s.rooms, func(d directory) []api.State {
		if id != "" {
			if r, ok := d.rooms[id]; ok {
				return []api.State{r}
			}
			if api.GameID(id) != "" {
				return []api.State{{ID: id}}
			}
			return nil
		}
		rows := make([]api.State, 0, len(d.rooms))
		for _, r := range d.rooms {
			if r.Version == 0 {
				continue
			}
			r.Posts = nil
			rows = append(rows, r)
		}
		slices.SortFunc(rows, func(a, b api.State) int { return cmp.Compare(a.Version, b.Version) })
		return rows
	}, func(d directory) (api.State, bool) {
		r := d.rooms[d.changed]
		if id == "" {
			r.Posts = nil
			return r, d.metadata
		}
		return r, id == d.changed
	})
}

// Request creates an unclaimed private conversation. A retry preserves the room ID.
func (s *Store) Request(ctx context.Context, id, user, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if !validID(id) || user == "" || name == "" || len(name) > 120 || strings.ContainsAny(name, "\r\n") {
		return false, api.ErrInvalid
	}
	room := api.Room{Name: name, Members: []string{user}}
	err := s.metadata(ctx, id, room, 0)
	if errors.Is(err, api.ErrConflict) {
		r, e := s.Read(ctx, id)
		if e == nil && len(r.Members) > 0 && r.Members[0] == user && r.Name == name {
			return false, nil
		}
	}
	return err == nil, err
}

// Respond claims the single open responder seat using the room revision.
func (s *Store) Respond(ctx context.Context, id, user string) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if user == "" || r.Member(user) || !r.Waiting() {
		return api.ErrDenied
	}
	r.Members = append(slices.Clone(r.Members), user)
	return s.metadata(ctx, id, r.Room, r.Version)
}

// Close ends a conversation without deleting its retained history.
func (s *Store) Close(ctx context.Context, id, user string) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if !r.Member(user) || r.Closed {
		return api.ErrDenied
	}
	r.Closed = true
	return s.metadata(ctx, id, r.Room, r.Version)
}

// Only retained messages in the current window may be reported or hidden.
// Keep report metadata bounded and never write message text to metadata.
func retained(posts []api.Message, seq uint64) bool {
	return slices.ContainsFunc(posts, func(p api.Message) bool { return p.Seq == seq && p.At.Add(api.Retention).After(time.Now()) })
}

// Report flags a room (zero) or one visible post by its server sequence.
func (s *Store) Report(ctx context.Context, id, user string, seq uint64) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if !r.Member(user) {
		return api.ErrDenied
	}
	if seq == 0 {
		if r.Closed {
			return api.ErrDenied
		}
		if r.Reported {
			return nil
		}
		r.Reported = true
	} else {
		if !retained(r.Posts, seq) || slices.Contains(r.Hidden, seq) {
			return api.ErrDenied
		}
		if slices.Contains(r.Flagged, seq) {
			return nil
		}
		r.Flagged = append(slices.Clone(r.Flagged), seq)
	}
	return s.saveReports(ctx, r)
}

// Moderate closes a reported room (zero) or hides one reported post.
// Authorization to use this moderation operation is checked by the gateway.
func (s *Store) Moderate(ctx context.Context, id string, seq uint64) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if seq == 0 {
		if !r.Reported || r.Closed {
			return api.ErrDenied
		}
		r.Closed = true
	} else {
		if !retained(r.Posts, seq) || !slices.Contains(r.Flagged, seq) {
			return api.ErrDenied
		}
		r.Hidden = append(slices.Clone(r.Hidden), seq)
	}
	return s.saveReports(ctx, r)
}

func (s *Store) saveReports(ctx context.Context, r api.State) error {
	r.Hidden = slices.DeleteFunc(slices.Clone(r.Hidden), func(seq uint64) bool { return !retained(r.Posts, seq) })
	r.Flagged = slices.DeleteFunc(slices.Clone(r.Flagged), func(seq uint64) bool { return !retained(r.Posts, seq) || slices.Contains(r.Hidden, seq) })
	return s.metadata(ctx, r.ID, r.Room, r.Version)
}

// Reports returns identifiers only. No private room names, participants,
// or message contents are copied into the moderation queue.
func (s *Store) Reports(ctx context.Context, rooms, messages bool) ([]api.Report, error) {
	reports := []api.Report{}
	err := s.rooms.Read(ctx, 0, func(d directory, _ uint64) {
		for _, r := range d.rooms {
			if rooms && r.Reported && !r.Closed {
				reports = append(reports, api.Report{Room: r.ID})
			}
			if messages {
				for _, seq := range r.Flagged {
					if retained(r.Posts, seq) {
						reports = append(reports, api.Report{Room: r.ID, Message: strconv.FormatUint(seq, 10)})
					}
				}
			}
		}
	})
	return reports, err
}

func (s *Store) metadata(ctx context.Context, id string, r api.Room, prev uint64) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	ack, err := s.js.Publish(ctx, prefix+id+".meta", data, jetstream.WithExpectStream(api.Stream), jetstream.WithExpectLastSequencePerSubject(prev))
	return s.committed(ctx, ack, err)
}

func (s *Store) committed(ctx context.Context, ack *jetstream.PubAck, err error) error {
	if err != nil {
		var e *jetstream.APIError
		if errors.As(err, &e) && e.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence {
			return api.ErrConflict
		}
		return err
	}
	return s.rooms.Read(ctx, ack.Sequence, func(directory, uint64) {})
}

// Post commits against the specific membership revision used to admit the sender.
func (s *Store) Post(ctx context.Context, id string, p api.Message) error {
	if p.Role != "" || p.Name != "" {
		return api.ErrInvalid
	}
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if !r.Readable(p.Sender) || r.Closed {
		return api.ErrDenied
	}
	return s.appendPost(ctx, r, p)
}

func validPlayer(p api.Message) bool {
	return p.Name != "" && p.Sender != "" && (p.Role == "spectator" || p.Role == "attackers" || p.Role == "defenders")
}

// PostGame records a message after the gateway has resolved the current seat.
// A zero expected revision ensures game rooms never have private-chat metadata.
func (s *Store) PostGame(ctx context.Context, id string, p api.Message) error {
	if api.GameID(id) == "" || !validPlayer(p) {
		return api.ErrInvalid
	}
	return s.appendPost(ctx, api.State{ID: id}, p)
}

func (s *Store) appendPost(ctx context.Context, r api.State, p api.Message) error {
	p.Text = strings.TrimSpace(p.Text)
	if !validID(p.ID) || p.Text == "" || len(p.Text) > 4096 {
		return api.ErrInvalid
	}
	m := nats.NewMsg(prefix + r.ID)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	m.Data = data
	m.Header.Set("Nats-Expected-Last-Subject-Sequence-Subject", m.Subject+".meta")
	ack, err := s.js.PublishMsg(ctx, m, jetstream.WithExpectStream(api.Stream), jetstream.WithMsgTTL(api.Retention),
		jetstream.WithMsgID(fmt.Sprintf("%s:%s:%s", r.ID, p.Sender, p.ID)), jetstream.WithExpectLastSequencePerSubject(r.Version))
	return s.committed(ctx, ack, err)
}

// Typing publishes only the server-derived sender. Silence clears the browser indicator.
func (s *Store) Typing(ctx context.Context, id, user string) error {
	r, err := s.Read(ctx, id)
	if err != nil {
		return err
	}
	if !r.Readable(user) || r.Closed {
		return api.ErrDenied
	}
	return s.nc.Publish(prefix+id+".typing", []byte(user))
}

// ListenTyping shares one Core subscription. Losing a pulse is harmless.
func (s *Store) ListenTyping(ctx context.Context, id string) <-chan string {
	ch := make(chan string, 1)
	s.mu.Lock()
	s.listeners[ch] = id
	s.mu.Unlock()
	context.AfterFunc(ctx, func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.listeners, ch) })
	return ch
}

func (s *Store) relay(m *nats.Msg) {
	id := strings.TrimSuffix(strings.TrimPrefix(m.Subject, prefix), ".typing")
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch, room := range s.listeners {
		if room == id {
			select {
			case ch <- string(m.Data):
			default:
			}
		}
	}
}
