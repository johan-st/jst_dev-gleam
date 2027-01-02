// Package grid runs one fixed-step simulation per active room. Only creation
// is load balanced. Commands and reconnects always address the room owner.
package grid

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/grid/api"
	"jst_dev/server/games/grid/rules"
	"jst_dev/server/internal/roomspace"
)

const step = rules.StepMillis * time.Millisecond

type service struct {
	ctx         context.Context
	nc, storage *nats.Conn
	slots       chan struct{}
	mu          sync.Mutex
	kv          jetstream.KeyValue
}

type event struct {
	Tick, Side int
	Order      rules.Command
}
type checkpoint struct {
	State       rules.State
	Players     [2]string
	Computer    bool
	Round, Seed int
	Last        [2]int
	Rematch     [2]bool
	History     []event
	Saved       time.Time
}
type match struct {
	checkpoint
	id     string
	rev    uint64
	server *service
	inbox  chan *nats.Msg
}

func (m *match) ready() bool { return m.Computer || m.Players[1] != "" }
func (m *match) frame() *api.Frame {
	return &api.Frame{
		Snapshot: m.State.Snapshot(), StepMillis: rules.StepMillis, CycleTicks: rules.Cycle,
		Ready: m.ready(), Computer: m.Computer, Last: m.Last, Round: m.Round, Rematch: m.Rematch,
	}
}

func respond(msg *nats.Msg, out api.Reply) {
	data, err := json.Marshal(out)
	if err == nil {
		_ = msg.Respond(data)
	}
}

// Register starts accepting new rooms. The local preview journal is isolated
// from production by using the same scoped storage as other games.
func Register(ctx context.Context, nc, storage *nats.Conn) error {
	s := &service{ctx: ctx, nc: nc, storage: storage, slots: make(chan struct{}, 64)}
	sub, err := nc.QueueSubscribe(api.Create, api.Create, s.open)
	if err != nil {
		return err
	}
	context.AfterFunc(ctx, func() { _ = sub.Unsubscribe() })
	return nil
}

func (s *service) journal() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kv != nil {
		return nil
	}
	js, err := jetstream.New(s.storage)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	s.kv, err = js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket: roomspace.Name("GRID_LIVE"), TTL: 24 * time.Hour, History: 1,
		MaxBytes: 32 << 20, MaxValueSize: 512 << 10, Storage: jetstream.FileStorage,
	})
	return err
}

func (s *service) open(msg *nats.Msg) {
	var req api.Request
	if json.Unmarshal(msg.Data, &req) != nil || req.Principal == "" {
		respond(msg, api.Reply{Err: "Invalid session."})
		return
	}
	select {
	case s.slots <- struct{}{}:
	default:
		respond(msg, api.Reply{Err: "All matches are busy. Try again shortly."})
		return
	}
	started := false
	defer func() {
		if !started {
			<-s.slots
		}
	}()
	if err := s.journal(); err != nil {
		respond(msg, api.Reply{Err: "Match storage unavailable."})
		return
	}
	m := &match{server: s, inbox: make(chan *nats.Msg, 64)}
	switch req.Op {
	case "solo", "host":
		m.id = rand.Text()
		m.State = rules.New()
		m.Players[0] = req.Principal
		m.Computer = req.Op == "solo"
		m.Seed = int(m.id[0])*31 + int(m.id[1])
		m.Round = 1
	case "restore":
		if !api.ValidID(req.ID) {
			respond(msg, api.Reply{Err: "Unknown room."})
			return
		}
		m.id = req.ID
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
		defer cancel()
		// Two tabs may both see no responders before either restore lands.
		// Reuse a worker that was started while this request was queued.
		req.Op = "resume"
		current, err := api.Call(ctx, s.nc, api.Owner(m.id), req)
		if !errors.Is(err, nats.ErrNoResponders) {
			if err != nil {
				current = api.Reply{Err: "Could not reach the match owner."}
			}
			respond(msg, current)
			return
		}
		entry, err := s.kv.Get(ctx, m.id)
		if err != nil || json.Unmarshal(entry.Value(), &m.checkpoint) != nil || (req.Principal != m.Players[0] && req.Principal != m.Players[1]) {
			respond(msg, api.Reply{Err: "This match is unavailable."})
			return
		}
		m.State.RestoreCapabilities()
		m.rev = entry.Revision()
		if m.ready() {
			// Bound catch-up work after an outage without ending a long game.
			m.advance(min(int(10*time.Minute/step), int(time.Since(m.Saved)/step)))
		}
	default:
		respond(msg, api.Reply{Err: "Unknown room type."})
		return
	}
	if err := m.save(); err != nil {
		respond(msg, api.Reply{Err: "Could not start match."})
		return
	}
	sub, err := s.nc.ChanSubscribe(api.Owner(m.id), m.inbox)
	if err != nil {
		respond(msg, api.Reply{Err: "Could not start worker."})
		return
	}
	started = true
	side := 0
	if req.Principal == m.Players[1] {
		side = 1
	}
	frame := m.frame()
	go m.run(sub)
	respond(msg, api.Reply{ID: m.id, Side: side, Frame: frame})
}

// The revision fences late writes from a superseded owner. The checkpoint
// and accepted intentions (including bot decisions) are one atomic value.
func (m *match) save() error {
	m.Saved = time.Now()
	data, err := json.Marshal(m.checkpoint)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(m.server.ctx, 2*time.Second)
	defer cancel()
	var rev uint64
	if m.rev == 0 {
		rev, err = m.server.kv.Create(ctx, m.id, data)
	} else {
		rev, err = m.server.kv.Update(ctx, m.id, data, m.rev)
	}
	if err != nil {
		return err
	}
	m.rev = rev
	return nil
}

func (m *match) archive() error {
	data, err := json.Marshal(m.checkpoint)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(m.server.ctx, 2*time.Second)
	defer cancel()
	_, err = m.server.kv.Put(ctx, m.id+"."+strconv.Itoa(m.Round), data)
	return err
}

func (m *match) publish() {
	data, err := json.Marshal(m.frame())
	if err == nil {
		_ = m.server.nc.Publish(api.Updates(m.id), data)
	}
}

func (m *match) apply(side int, c rules.Command) error {
	if len(m.History) >= 2400 && c.Action != "resign" {
		return errors.New("Order limit reached.")
	}
	if err := m.State.Apply(side, c); err != nil {
		return err
	}
	m.History = append(m.History, event{m.State.Tick, side, c})
	return nil
}

func (m *match) advance(ticks int) {
	for i := 0; i < ticks && m.State.Winner == rules.Playing; i++ {
		if m.Computer {
			if c, ok := m.State.Bot(1, m.Seed); ok {
				_ = m.apply(1, c)
			}
		}
		m.State.Step()
	}
}

func (m *match) handle(req api.Request) (api.Reply, bool) {
	out := api.Reply{ID: m.id, Side: -1}
	if req.Principal == "" {
		return api.Reply{Err: "Missing identity."}, false
	}
	for i, p := range m.Players {
		if p == req.Principal {
			out.Side = i
		}
	}
	changed := false
	if req.Op == "join" && !m.ready() && out.Side < 0 {
		m.Players[1] = req.Principal
		out.Side = 1
		changed = true
	}
	if req.Op == "watch" {
		out.Side = 2
	} else if out.Side < 0 {
		return api.Reply{Err: "This seat is private."}, false
	}
	switch req.Op {
	case "watch", "resume", "join":
		out.Frame = m.frame()
	case "order":
		if !m.ready() {
			return api.Reply{Err: "Waiting for the other player."}, false
		}
		side := out.Side
		c := req.Order
		if req.Round != m.Round || c.Seq <= m.Last[side] || c.Seq > m.Last[side]+128 {
			return api.Reply{Err: "Order expired. Try again.", Frame: m.frame()}, false
		}
		if c.Action == "rematch" {
			if m.State.Winner == rules.Playing {
				return api.Reply{Err: "Match still running."}, false
			}
			m.Rematch[side] = true
			m.Last[side] = c.Seq
			if m.Computer || m.Rematch[1-side] {
				// Preserve the completed round when the live checkpoint is reused.
				if err := m.archive(); err != nil {
					return api.Reply{Err: "Could not save result."}, false
				}
				m.State = rules.New()
				m.History = nil
				m.Round++
				m.Seed++
				m.Rematch = [2]bool{}
				m.Last = [2]int{}
			}
		} else {
			if err := m.apply(side, c); err != nil {
				return api.Reply{Err: err.Error()}, false
			}
			m.Last[side] = c.Seq
		}
		changed = true
	default:
		return api.Reply{Err: "Unknown request."}, false
	}
	return out, changed
}

func (m *match) run(sub *nats.Subscription) {
	defer func() { _ = sub.Unsubscribe(); <-m.server.slots }()
	timer := time.NewTicker(step)
	defer timer.Stop()
	boundary := time.Now()
	lastClient := boundary
	for {
		select {
		case <-m.server.ctx.Done():
			return
		case msg := <-m.inbox:
			if msg == nil {
				return
			}
			var req api.Request
			if json.Unmarshal(msg.Data, &req) != nil {
				respond(msg, api.Reply{Err: "Invalid order."})
				continue
			}
			if req.Op == "present" {
				lastClient = time.Now()
				continue
			}
			ready, round := m.ready(), m.Round
			out, changed := m.handle(req)
			if out.Err == "" {
				lastClient = time.Now()
			}
			if changed {
				if !ready || round != m.Round {
					boundary = time.Now()
				}
				if err := m.save(); err != nil {
					respond(msg, api.Reply{Err: "Match storage interrupted."})
					return
				}
				m.publish()
			}
			respond(msg, out)
		case now := <-timer.C:
			// With no game deadline, retire unattended workers independently of
			// the result. A returning player can restore the latest checkpoint.
			if now.Sub(lastClient) > 3*time.Minute {
				return
			}
			if !m.ready() || m.State.Winner != rules.Playing {
				if now.Sub(boundary) >= time.Second {
					m.publish()
					boundary = now
				}
				continue
			}
			steps := int(now.Sub(boundary) / step)
			if steps < 1 {
				continue
			}
			boundary = boundary.Add(time.Duration(steps) * step)
			prev := m.State.Tick
			m.advance(steps)
			if m.State.Winner != rules.Playing || prev/rules.Cycle != m.State.Tick/rules.Cycle {
				if err := m.save(); err != nil {
					return
				}
			}
			m.publish()
		}
	}
}
