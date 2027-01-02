package web

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/nats-io/nats.go"

	"jst_dev/server/games/grid"
	"jst_dev/server/games/grid/api"
	"jst_dev/server/games/grid/rules"
)

const gridPath = "/api/games/grid/"

// Grid is a public prototype. Match access is private to the two identities
// or a spectator capability. A guest cookie never overrides a login.
func (b gameBoundary) gridRoutes(ctx context.Context, mux *http.ServeMux) error {
	if err := grid.Register(ctx, b.nc, b.roomStorage(b.nc)); err != nil {
		return err
	}
	limits := &chatLimits{}
	mux.HandleFunc("POST "+gridPath+"session", b.post("session"))
	mux.HandleFunc("GET "+gridPath+"live", func(w http.ResponseWriter, r *http.Request) {
		b.gridSocket(w, r, limits)
	})
	return nil
}

type gridHello struct{ Mode, ID, Token string }
type gridOrder struct {
	Round int
	rules.Command
}

func (b gameBoundary) gridOpen(ctx context.Context, principal string, h gridHello) (api.Reply, error) {
	req := api.Request{Op: h.Mode, Principal: principal, ID: h.ID}
	switch h.Mode {
	case "solo", "host":
		return api.Call(ctx, b.nc, api.Create, req)
	case "resume", "join", "watch":
		if !api.ValidID(h.ID) {
			return api.Reply{Err: "Invalid room link."}, nil
		}
		if h.Mode != "resume" && !hmac.Equal([]byte(h.Token), []byte(linkToken(b.secret, h.ID, "grid/"+h.Mode))) {
			return api.Reply{Err: "Invalid room link."}, nil
		}
		out, err := api.Call(ctx, b.nc, api.Owner(h.ID), req)
		if errors.Is(err, nats.ErrNoResponders) && h.Mode == "resume" {
			req.Op = "restore"
			return api.Call(ctx, b.nc, api.Create, req)
		}
		return out, err
	default:
		return api.Reply{Err: "Select a game mode."}, nil
	}
}

func (b gameBoundary) gridSocket(w http.ResponseWriter, r *http.Request, limits *chatLimits) {
	v := resolveVisitor(r)
	check := func(ctx context.Context) error {
		if v.invalid || v.account == "" && v.guest == "" {
			return errors.New("missing identity")
		}
		if v.account != "" && (b.Users == nil || !b.Users.Active(ctx, v.account)) {
			return errors.New("account inactive")
		}
		return nil
	}
	if check(r.Context()) != nil {
		http.Error(w, "Session required", http.StatusUnauthorized)
		return
	}
	if !limits.allow("connect/"+clientHost(r), 60, time.Second, time.Now()) {
		http.Error(w, "Retry later", http.StatusTooManyRequests)
		return
	}
	principal := digest("grid/" + v.chatID())
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	var h gridHello
	if conn.ReadJSON(&h) != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	write := func(v any) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
		return conn.WriteJSON(v) == nil
	}
	fail := func(reason string) { write(map[string]string{"Fatal": reason}) }
	if (h.Mode == "host" || h.Mode == "solo") && (!limits.allow("start/"+principal, 8, 10*time.Second, time.Now()) || !limits.allow("start-ip/"+clientHost(r), 36, 2*time.Second, time.Now())) {
		fail("Please wait a moment before starting another game.")
		return
	}
	ctx, stop := streamContext(r, check)
	defer stop()
	open, done := context.WithTimeout(ctx, 6*time.Second)
	out, err := b.gridOpen(open, principal, h)
	done()
	if err != nil {
		fail("The Grid worker is unavailable. Try again.")
		return
	}
	if out.Err != "" {
		fail(out.Err)
		return
	}
	frames := make(chan json.RawMessage, 1)
	sub, err := b.nc.Subscribe(api.Updates(out.ID), func(m *nats.Msg) {
		select {
		case <-frames:
		default:
		}
		frames <- json.RawMessage(m.Data)
	})
	if err != nil {
		return
	}
	defer sub.Unsubscribe()
	welcome := struct {
		api.Reply
		Join, Watch string
	}{Reply: out}
	if out.Side == 0 {
		if !out.Frame.Computer {
			welcome.Join = linkToken(b.secret, out.ID, "grid/join")
		}
		welcome.Watch = linkToken(b.secret, out.ID, "grid/watch")
	}
	if !write(welcome) {
		return
	}
	orders := make(chan gridOrder, 8)
	go func() {
		defer stop()
		for {
			var c gridOrder
			if err := conn.ReadJSON(&c); err != nil {
				return
			}
			select {
			case orders <- c:
			case <-ctx.Done():
				return
			}
		}
	}()
	// Keep an attended match alive even if nobody is issuing orders.
	presence, err := json.Marshal(api.Request{Op: "present", Principal: principal})
	if err != nil {
		return
	}
	heartbeat := time.NewTicker(30 * time.Second)
	defer heartbeat.Stop()
	silence := time.NewTimer(7 * time.Second)
	defer silence.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if err := b.nc.Publish(api.Owner(out.ID), presence); err != nil {
				return
			}
		case <-silence.C:
			return
		case data := <-frames:
			silence.Reset(7 * time.Second)
			if !write(struct{ Frame json.RawMessage }{data}) {
				return
			}
		case c := <-orders:
			if out.Side == 2 {
				fail("Spectators cannot issue orders.")
				return
			}
			if !limits.allow("order/"+principal, 16, 150*time.Millisecond, time.Now()) {
				if !write(map[string]string{"Err": "Wait a moment between orders."}) {
					return
				}
				continue
			}
			if check(ctx) != nil {
				return
			}
			timeout, cancel := context.WithTimeout(ctx, 3*time.Second)
			reply, err := api.Call(timeout, b.nc, api.Owner(out.ID), api.Request{Op: "order", Principal: principal, Round: c.Round, Order: c.Command})
			cancel()
			if err != nil {
				return
			}
			if reply.Err != "" && !write(map[string]string{"Err": reply.Err}) {
				return
			}
		}
	}
}
