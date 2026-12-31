package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	nserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/jst_log"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

const gameHostID = "9a04e722-fd41-47df-aa8f-a83523e39933"

func testGameServer(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	srv, _ := gameServerWithLimit(t, dir, 0)
	return srv
}

func gameServerWithLimit(t *testing.T, dir string, maxSubs int) (*httptest.Server, *nats.Conn) {
	t.Helper()
	t.Setenv("FLY_REGION", "local")
	ns, err := nserver.NewServer(&nserver.Options{DontListen: true, JetStream: true, StoreDir: dir, NoSigs: true, MaxSubs: maxSubs})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS startup")
	}
	t.Cleanup(func() { ns.Shutdown(); ns.WaitForShutdown() })
	nc, err := nats.Connect(ns.ClientURL(), nats.InProcessServer(ns))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	var services []chan error
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		for _, stopped := range services {
			if err := <-stopped; err != nil {
				t.Error(err)
			}
		}
	})
	for range 2 {
		svc, err := hnefatafl.New(ctx, nc)
		if err != nil {
			t.Fatal(err)
		}
		stopped := make(chan error, 1)
		services = append(services, stopped)
		go func() { stopped <- svc.Run(ctx) }()
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		check, stop := context.WithDeadline(ctx, deadline)
		_, err := api.Call(check, nc, api.Get, api.Request{})
		stop()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond * 5)
	}
	return testGameGateway(t, nc), nc
}

func testGameManagement(t *testing.T, nc *nats.Conn) Management {
	t.Helper()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	key := [32]byte{1}
	store, err := access.Open(t.Context(), js, key)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		if err = access.Bootstrap(t.Context(), js, key, [32]byte{2}, gameHostID); err != nil {
			t.Fatal(err)
		}
		store, err = access.Open(t.Context(), js, key)
	}
	if err != nil {
		t.Fatal(err)
	}
	users, err := who.New(t.Context(), &who.Conf{
		NatsConn: nc, Logger: jst_log.NewLogger("test", jst_log.DefaultSubjects()),
		JwtSecret: []byte(dashboardTestSecret), Pepper: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !users.Active(t.Context(), gameHostID) {
		registerGameHost(t, users)
	}
	return Management{Grants: store, Users: users}
}

func registerGameHost(t *testing.T, users *who.Who) {
	t.Helper()
	create, err := users.PrepareRegistration(t.Context(), gameHostID, whoAPI.UserCreateRequest{
		Username: "game-host", Email: "game-host@example.test", Password: samplePassword,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := create(); err != nil {
		t.Fatal(err)
	}
}

func signedInGameBrowser(t *testing.T, srv *httptest.Server, cookie *http.Cookie) browser {
	t.Helper()
	b := guest(t, srv)
	base, _ := url.Parse(srv.URL)
	b.client.Jar.SetCookies(base, []*http.Cookie{{Name: cookie.Name, Value: cookie.Value, Path: "/"}})
	return b
}

func gameHost(t *testing.T, srv *httptest.Server) browser {
	t.Helper()
	return signedInGameBrowser(t, srv, dashboardCookie(t, gameHostID, audience, time.Now().Add(time.Hour).Unix()))
}

func testGameGateway(t *testing.T, nc *nats.Conn) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	if err := (gameBoundary{testGameManagement(t, nc), nc, "test-secret"}).routes(t.Context(), mux, newGameUpdates()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(authJwt(dashboardTestSecret, mux))
	t.Cleanup(srv.Close)
	return srv
}

// Two service instances share a constrained connection. More open tabs than
// subscription slots must still leave capacity for JetStream to read real events.
func TestGameSocketSubscriptionLimit(t *testing.T) {
	const limit = 40 + 2 // One fixed pull subscription per game service.
	srv, nc := gameServerWithLimit(t, t.TempDir(), limit)
	host, other := gameHost(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	var tabs []*websocket.Conn
	var invite string
	var subscriptions int
	for range limit + 1 {
		tab := host.connect(t, room.ID)
		tabs = append(tabs, tab)
		v := readGame(t, tab)
		if !v.Host || v.Invite == "" || len(v.History) != 1 {
			t.Fatal("could not load the opening")
		}
		invite = v.Invite
		if len(tabs) == 1 {
			subscriptions = nc.NumSubscriptions()
		}
	}
	if got := nc.NumSubscriptions(); got > subscriptions {
		t.Fatalf("opening extra tabs increased subscriptions from %d to %d", subscriptions, got)
	}
	other.post(t, room.ID+"/join", `{"token":"`+invite+`"}`, 200)
	for _, tab := range tabs {
		if v := readGame(t, tab); !v.Ready || len(v.Legal) == 0 {
			t.Fatal("missing opponent update")
		}
	}
	host.post(t, room.ID+"/move", `{"round":1,"from":"E3","to":"D3","command_id":"first","expected_move":0}`, 200)
	for _, tab := range tabs {
		if v := readGame(t, tab); len(v.History) != 2 || v.History[1].To != "D3" {
			t.Fatal("missing confirmed move")
		}
	}
}

func TestGameMoveDeliveryAcrossGateways(t *testing.T) {
	first, nc := gameServerWithLimit(t, t.TempDir(), 0)
	second := testGameGateway(t, nc)
	host, other := gameHost(t, first), guest(t, second)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	h := host.connect(t, room.ID)
	start := readGame(t, h)
	other.post(t, room.ID+"/join", `{"token":"`+start.Invite+`"}`, 200)
	if !readGame(t, h).Ready {
		t.Fatal("join not received")
	}
	o := other.connect(t, room.ID)
	readGame(t, o)
	// Observe the request subject without joining the service's queue group.
	reads, err := nc.SubscribeSync(api.Group + "." + api.Get)
	if err != nil {
		t.Fatal(err)
	}
	defer reads.Unsubscribe()
	host.post(t, room.ID+"/move", `{"round":1,"from":"E3","to":"D3","command_id":"first","expected_move":0}`, 200)
	ours, theirs := readGame(t, h), readGame(t, o)
	if len(ours.History) != 2 || len(theirs.History) != 2 || ours.History[1].Board != theirs.History[1].Board ||
		len(ours.Legal) != 0 || len(theirs.Legal) == 0 || ours.Watch != start.Watch || theirs.Watch != "" {
		t.Fatal("move did not preserve the two authorized projections")
	}
	if err := o.WriteJSON(gameReceipt{Round: 1, Ply: 1}); err != nil {
		t.Fatal(err)
	}
	var notification api.Update
	if err := h.ReadJSON(&notification); err != nil || !notification.Delivered || notification.Ply != 1 || notification.Round != 1 {
		t.Fatalf("missing delivery receipt: %+v, %v", notification, err)
	}
	if count, _, err := reads.Pending(); err != nil || count != 0 {
		t.Fatalf("move and receipt should not replay history: %d reads, %v", count, err)
	}
}

func TestGameMoveSequenceAndReceipts(t *testing.T) {
	g := rules.New()
	next, err := g.Apply(rules.Move{From: "E3", To: "D3"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := gameSnapshot{View: &api.View{
		Ready: true, Round: 2, CurrentRound: 2, Role: "attackers", History: []rules.Frame{g.Frame},
	}}
	update := api.Update{Round: 2, Ply: 1, Frame: &next.Frame, Previous: 10, Sequence: 14}
	if snapshot.advance(update, 9) || snapshot.advance(api.Update{}, 10) {
		t.Fatal("a gap or empty signal must reload the stream")
	}
	snapshot.CurrentRound++
	if snapshot.advance(update, 10) {
		t.Fatal("an archived board cannot advance")
	}
	snapshot.CurrentRound--
	if !snapshot.advance(update, 10) || snapshot.advance(update, 14) || len(snapshot.History) != 2 {
		t.Fatal("a committed frame must be appended exactly once")
	}
	receipt := gameReceipt{Round: 2, Ply: 1}
	if !snapshot.matchesReceipt(receipt, false) || snapshot.matchesReceipt(receipt, true) ||
		snapshot.matchesReceipt(gameReceipt{Round: 1, Ply: 1}, false) ||
		snapshot.matchesReceipt(gameReceipt{Round: 2, Ply: 2}, false) {
		t.Fatal("only the current opponent can acknowledge this position")
	}
	snapshot.Role = "defenders"
	if snapshot.matchesReceipt(receipt, false) || !snapshot.matchesReceipt(receipt, true) {
		t.Fatal("the mover cannot confirm their own delivery")
	}
	snapshot.Role = "spectator"
	if snapshot.matchesReceipt(receipt, false) || snapshot.matchesReceipt(receipt, true) {
		t.Fatal("spectators cannot confirm or receive receipts")
	}
}

type browser struct {
	client *http.Client
	server *httptest.Server
}

func guest(t *testing.T, s *httptest.Server) browser {
	jar, _ := cookiejar.New(nil)
	b := browser{&http.Client{Jar: jar, Timeout: 6 * time.Second}, s}
	b.post(t, "session", "{}", 204)
	return b
}

func (b browser) post(t *testing.T, endpoint, body string, want int) string {
	t.Helper()
	resp, err := b.client.Post(b.server.URL+gamePath+endpoint, "application/json", strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return ""
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if want != 0 && resp.StatusCode != want {
		t.Errorf("%s: %d want %d: %s", endpoint, resp.StatusCode, want, data)
	}
	return string(data)
}

func (b browser) connect(t *testing.T, id string) *websocket.Conn {
	t.Helper()
	return b.connectRound(t, id, 0)
}

func (b browser) connectRound(t *testing.T, id string, round int) *websocket.Conn {
	t.Helper()
	target, _ := url.Parse(b.server.URL + gamePath + id + "/live")
	if round > 0 {
		target.RawQuery = fmt.Sprintf("round=%d", round)
	}
	return b.socket(t, target)
}

func (b browser) socket(t *testing.T, target *url.URL) *websocket.Conn {
	t.Helper()
	req := &http.Request{Header: make(http.Header)}
	for _, c := range b.client.Jar.Cookies(target) {
		req.AddCookie(c)
	}
	req.Header.Set("Origin", b.server.URL)
	target.Scheme = "ws"
	conn, _, err := websocket.DefaultDialer.Dial(target.String(), req.Header)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func readGame(t *testing.T, c *websocket.Conn) gameSnapshot {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	var view gameSnapshot
	if err := c.ReadJSON(&view); err != nil || view.View == nil {
		t.Fatalf("missing view %v", err)
	}
	return view
}

func TestGuestGameEndpoints(t *testing.T) {
	srv, nc := gameServerWithLimit(t, t.TempDir(), 0)
	host, visitor := gameHost(t, srv), guest(t, srv)
	const setup = `{"side":"attackers"}`
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", setup, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	start := readGame(t, host.connect(t, id))
	player := `{"token":"` + start.Invite + `"}`
	watch := `{"token":"` + start.Watch + `"}`
	noCookie := browser{srv.Client(), srv}
	noCookie.post(t, "create", setup, 401)
	noCookie.post(t, id+"/join", player, 401)
	noCookie.post(t, id+"/watch", watch, 401)
	visitor.expectGamesDenied(t, http.StatusUnauthorized)
	resp, err := visitor.client.Get(srv.URL + gamePath + "members")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatal("guest member directory", resp.StatusCode)
	}
	denied := func(b browser) {
		t.Helper()
		b.post(t, "create", setup, 403)
		for _, action := range []string{"invite", "withdraw", "accept", "decline", "close", "revoke_links"} {
			b.post(t, id+"/"+action, "{}", 403)
		}
	}
	denied(visitor)
	for _, action := range []string{"join", "watch", "move", "report", "rematch"} {
		visitor.post(t, id+"/"+action, "{}", 403)
	}
	var result api.Response
	if err := visitor.connectRound(t, id, 1).ReadJSON(&result); err != nil || result.Error != "private game" {
		t.Fatal("uninvited guest replay", err)
	}
	visitor.post(t, id+"/watch", player, 403)
	visitor.post(t, id+"/join", watch, 403)
	visitor.post(t, id+"/watch", watch, 200)
	denied(visitor)
	for _, action := range []string{"move", "report", "rematch"} {
		visitor.post(t, id+"/"+action, "{}", 403)
	}
	visitor.post(t, id+"/join", player, 200)
	denied(visitor)
	if got := readGame(t, visitor.connect(t, id)); got.Role != "defenders" || got.Host || got.Watch != "" || got.Invite != "" {
		t.Fatal("unexpected linked player privileges")
	}
	// The service must reject browser-hosted creation even on an older gateway.
	req := api.Request{ID: "ABCD2345", Principal: "guest", Side: rules.Attackers, InviteHash: "invite", WatchHash: "watch"}
	if res, err := api.Call(t.Context(), nc, api.Create, req); err != nil || res.Error != "private game" {
		t.Fatal("guest creation reached journal", res.Error, err)
	}
}

func TestPrivateGame(t *testing.T) {
	dir := t.TempDir()
	var host browser
	var id string
	t.Run("play", func(t *testing.T) {
		srv := testGameServer(t, dir)
		host = gameHost(t, srv)
		other, watcher := guest(t, srv), guest(t, srv)
		var result struct{ ID string }
		data := host.post(t, "create", `{"side":"defenders"}`, 200)
		if err := json.Unmarshal([]byte(data), &result); err != nil || !api.ValidID(result.ID) {
			t.Fatal(data)
		}
		id = result.ID
		socket := host.connect(t, id)
		start := readGame(t, socket)
		if start.Ready || !start.Host || start.Invite == "" || start.Watch == "" || start.Watch == start.Invite {
			t.Fatal("invalid links")
		}
		var denied api.Response
		if err := watcher.connect(t, id).ReadJSON(&denied); err != nil || denied.Error != "private game" {
			t.Fatal("unauthorized", err)
		}
		join := `{"token":"` + start.Invite + `"}`
		watch := `{"token":"` + start.Watch + `"}`
		watcher.post(t, id+"/join", watch, 403)
		watcher.post(t, id+"/watch", watch, 200)
		viewer := watcher.connect(t, id)
		if v := readGame(t, viewer); v.Role != "spectator" || v.Invite != "" || v.Watch != "" {
			t.Fatal("spectator leak")
		}
		move := `{"from":"E3","to":"D3","command_id":"a","expected_move":0}`
		host.post(t, id+"/move", move, 409)
		host.post(t, id+"/join", join, 409)
		other.post(t, id+"/join", join, 200)
		other.post(t, id+"/join", join, 200)
		watcher.post(t, id+"/join", join, 409)
		if v := readGame(t, socket); !v.Ready || v.Invite != "" || len(v.Legal) == 0 {
			t.Fatal("missing opponent")
		}
		if !readGame(t, viewer).Ready {
			t.Fatal("spectator didn't update")
		}
		other.post(t, id+"/move", move, 409)
		watcher.post(t, id+"/move", move, 403)
		host.post(t, id+"/move", strings.Replace(move, "D3", "D2", 1), 409)
		done := make(chan string, 2)
		for range 2 {
			go func() { done <- host.post(t, id+"/move", move, 200) }()
		}
		<-done
		<-done
		if v := readGame(t, viewer); len(v.History) != 2 || len(v.Legal) != 0 || v.History[1].To != "D3" {
			t.Fatal(v)
		}
		other.post(t, id+"/move", `{"from":"E2","to":"E3","command_id":"b","expected_move":0}`, 409)
		other.post(t, id+"/move", `{"from":"E2","to":"E3","command_id":"b","expected_move":1}`, 200)
		if v := readGame(t, host.connect(t, id)); len(v.History) != 3 || v.History[2].Turn != "defenders" {
			t.Fatal(v)
		}
	})
	if t.Failed() {
		return
	}
	t.Run("cold restart", func(t *testing.T) {
		host.server = testGameServer(t, dir)
		if v := readGame(t, host.connect(t, id)); len(v.History) != 3 || v.Role != "defenders" || v.Watch == "" {
			t.Fatal(v)
		}
	})
}

func TestSeatRace(t *testing.T) {
	srv := testGameServer(t, t.TempDir())
	host := gameHost(t, srv)
	var result struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"attackers"}`, 200)), &result); err != nil {
		t.Fatal(err)
	}
	socket := host.connect(t, result.ID)
	link := readGame(t, socket).Invite
	results := make(chan string, 2)
	for _, b := range []browser{guest(t, srv), guest(t, srv)} {
		go func() { results <- b.post(t, result.ID+"/join", `{"token":"`+link+`"}`, 0) }()
	}
	if data := <-results + <-results; strings.Count(data, "seat taken") != 1 || strings.Count(data, result.ID) != 1 {
		t.Fatal(data)
	}
}

func TestCompetingMoves(t *testing.T) {
	srv := testGameServer(t, t.TempDir())
	host, other := gameHost(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	first := readGame(t, host.connect(t, id))
	other.post(t, id+"/join", `{"token":"`+first.Invite+`"}`, 200)
	socket := other.connect(t, id)
	readGame(t, socket)
	results := make(chan string, 2)
	for _, dest := range []string{"D3", "F3"} {
		go func() {
			payload := fmt.Sprintf(`{"from":"E3","to":%q,"command_id":%q,"expected_move":0}`, dest, dest)
			results <- host.post(t, id+"/move", payload, 0)
		}()
	}
	if data := <-results + <-results; strings.Count(data, "stale move") != 1 || strings.Count(data, id) != 1 {
		t.Fatal(data)
	}
	v := readGame(t, socket)
	if len(v.History) != 2 || v.History[1].Turn != rules.Attackers || len(v.Legal) == 0 {
		t.Fatal("expected exactly one committed move")
	}
}

func playDraw(t *testing.T, id string, round int, defender, attacker browser) []string {
	t.Helper()
	// Once the attacker has left its camp, repeat the same four moves twice.
	moves := []string{"E3D3", "E2C2", "D3E3", "C2B2", "E3D3", "B2C2", "D3E3", "C2B2", "E3D3", "B2C2"}
	for i, move := range moves {
		player := []browser{defender, attacker}[i%2]
		data, err := json.Marshal(gameCommand{Round: round, CommandID: fmt.Sprint(i), ExpectedMove: &i, Move: rules.Move{From: move[:2], To: move[2:]}})
		if err != nil {
			t.Fatal(err)
		}
		player.post(t, id+"/move", string(data), 200)
	}
	return moves
}

func TestFinishedGameReplay(t *testing.T) {
	srv := testGameServer(t, t.TempDir())
	host, other, spectator := gameHost(t, srv), guest(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"attackers"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	start := readGame(t, host.connect(t, id))
	other.post(t, id+"/join", `{"token":"`+start.Invite+`"}`, 200)
	moves := playDraw(t, id, 1, other, host)
	other.post(t, id+"/move", `{"from":"D3","to":"E3","command_id":"last","expected_move":10}`, 409)
	spectator.post(t, id+"/watch", `{"token":"`+start.Watch+`"}`, 200)
	v := readGame(t, spectator.connect(t, id))
	if len(v.History) != 11 || v.History[10].End != "repetition" || len(v.Legal) != 0 {
		t.Fatal("missing final draw", v.History)
	}
	for i, move := range moves {
		frame := v.History[i+1]
		if frame.From+frame.To != move {
			t.Fatalf("move %d was not replayed", i+1)
		}
	}
}

func TestRematch(t *testing.T) {
	dir := t.TempDir()
	var host, other, viewer browser
	var room struct{ ID string }
	t.Run("offers and swapped seats", func(t *testing.T) {
		srv := testGameServer(t, dir)
		host, other, viewer = gameHost(t, srv), guest(t, srv), guest(t, srv)
		if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
			t.Fatal(err)
		}
		id := room.ID
		start := readGame(t, host.connect(t, id))
		other.post(t, id+"/join", `{"token":"`+start.Invite+`"}`, 200)
		viewer.post(t, id+"/watch", `{"token":"`+start.Watch+`"}`, 200)
		request := func(b browser, action string, revision, want int) {
			t.Helper()
			b.post(t, id+"/rematch", fmt.Sprintf(`{"round":1,"action":%q,"rematch_version":%d}`, action, revision), want)
		}
		request(host, "offer", 0, 409)
		playDraw(t, id, 1, host, other)
		request(viewer, "offer", 0, 403)
		request(other, "accept", 0, 409)
		request(host, "offer", 0, 200)
		request(host, "offer", 0, 200)
		request(host, "accept", 1, 409)
		request(viewer, "accept", 1, 403)
		request(other, "cancel", 1, 409)
		request(host, "cancel", 1, 200)
		request(host, "offer", 2, 200)
		request(other, "accept", 1, 409)
		request(other, "decline", 3, 200)
		h, o := host.connect(t, id), other.connect(t, id)
		if readGame(t, h).Rematch != "declined" || readGame(t, o).Rematch != "" {
			t.Fatal("decline not reflected")
		}
		request(other, "offer", 4, 200)
		if v := readGame(t, h); v.Rematch != "received" || v.RematchVersion != 5 || len(v.History) != 11 {
			t.Fatal("missing rematch offer")
		}
		if readGame(t, o).Rematch != "sent" {
			t.Fatal("missing pending confirmation")
		}
		request(host, "accept", 5, 200)
		request(host, "accept", 5, 409)
		if v := readGame(t, h); v.Round != 2 || !v.Ready || v.Role != "attackers" || v.Watch != start.Watch || v.Invite != "" || len(v.Legal) != 0 || len(v.History) != 1 {
			t.Fatal("incorrect host state after rematch")
		}
		if v := readGame(t, o); v.Role != "defenders" || len(v.Legal) == 0 || v.Rematch != "" || v.History[0].Board != rules.New().Board {
			t.Fatal("incorrect opponent state after rematch")
		}
		other.post(t, id+"/move", `{"round":1,"from":"E3","to":"D3","command_id":"stale","expected_move":0}`, 409)
		other.post(t, id+"/move", `{"from":"E3","to":"D3","command_id":"stale","expected_move":0}`, 409)
		// Reuse command IDs and the same positions. Repetition and deduplication
		// must be scoped to a single game.
		playDraw(t, id, 2, other, host)
		done := make(chan struct{}, 2)
		for _, player := range []browser{host, other} {
			go func() {
				player.post(t, id+"/rematch", `{"round":2,"action":"offer","rematch_version":0}`, 200)
				done <- struct{}{}
			}()
		}
		<-done
		<-done
	})
	if t.Failed() {
		return
	}
	t.Run("preserved through restart", func(t *testing.T) {
		srv := testGameServer(t, dir)
		host.server, other.server, viewer.server = srv, srv, srv
		v := readGame(t, host.connect(t, room.ID))
		if v.Round != 3 || v.Role != "defenders" || len(v.History) != 1 || len(v.Legal) == 0 {
			t.Fatal("live game not recovered")
		}
		for i := 1; i <= 2; i++ {
			archive := readGame(t, viewer.connectRound(t, room.ID, i))
			if archive.CurrentRound != 3 || archive.Round != i || archive.Role != "spectator" || len(archive.History) != 11 || archive.History[10].End != "repetition" || len(archive.Legal) > 0 {
				t.Fatal("bad archived game", i)
			}
		}
		if v := readGame(t, other.connectRound(t, room.ID, 2)); v.Role != "defenders" || len(v.Legal) != 0 {
			t.Fatal("archive did not preserve the side for round 2")
		}
	})
}
