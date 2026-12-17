package web

import (
	"context"
	"encoding/json"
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

	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
)

func testGameServer(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	return gameServerWithLimit(t, dir, 0)
}

func gameServerWithLimit(t *testing.T, dir string, maxSubs int) *httptest.Server {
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
	mux := http.NewServeMux()
	if err := gameRoutes(mux, nc); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// Two service instances share a constrained connection. More open tabs than
// subscription slots must still leave capacity for JetStream to read real events.
func TestGameSocketSubscriptionLimit(t *testing.T) {
	const limit = 40
	srv := gameServerWithLimit(t, t.TempDir(), limit)
	host, other := guest(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	var tabs []*websocket.Conn
	var invite string
	for range limit + 1 {
		tab := host.connect(t, room.ID)
		tabs = append(tabs, tab)
		v := readGame(t, tab)
		if !v.Host || v.Invite == "" || len(v.History) != 1 {
			t.Fatal("could not load the opening")
		}
		invite = v.Invite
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

func TestPrivateGame(t *testing.T) {
	dir := t.TempDir()
	var host browser
	var id string
	t.Run("play", func(t *testing.T) {
		srv := testGameServer(t, dir)
		host = guest(t, srv)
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
	host := guest(t, srv)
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
	host, other := guest(t, srv), guest(t, srv)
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
	host, other, spectator := guest(t, srv), guest(t, srv), guest(t, srv)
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
		host, other, viewer = guest(t, srv), guest(t, srv), guest(t, srv)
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
