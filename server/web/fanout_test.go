package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"

	art "jst_dev/server/articles"
	"jst_dev/server/jst_log"
	"jst_dev/server/urlShort"
)

func siteSocket(t *testing.T, srv *httptest.Server, requests ...clientMsg) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", http.Header{"Origin": {srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	for _, req := range requests {
		if err := c.WriteJSON(req); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func readSite(t *testing.T, c *websocket.Conn) serverMsg {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	var msg serverMsg
	if err := c.ReadJSON(&msg); err != nil {
		t.Fatal(err)
	}
	return msg
}

func readKV(t *testing.T, c *websocket.Conn, bucket, op, key string) serverKvMsg {
	t.Helper()
	msg := readSite(t, c)
	var update serverKvMsg
	if msg.Op != "kv_msg" || msg.Target != bucket || json.Unmarshal(msg.Data, &update) != nil || update.Op != op || update.Key != key {
		t.Fatalf("want %s %s %q, got %s %s %s", bucket, op, key, msg.Op, msg.Target, msg.Data)
	}
	return update
}

func waitForSubscriptions(t *testing.T, nc *nats.Conn, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for nc.NumSubscriptions() != want {
		if time.Now().After(deadline) {
			t.Fatalf("got %d NATS subscriptions, want %d", nc.NumSubscriptions(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Use the same connection for the game services, HTTP gateway and every site tab.
func TestRealtimeSubscriptionsSharedWithGame(t *testing.T) {
	const limit = 64
	_, nc := gameServerWithLimit(t, t.TempDir(), limit)
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	requests := []clientMsg{
		{Op: "sub", Target: "time.seconds"},
		// The public bridge must ignore legacy chat, private room events and typing.
		{Op: "sub", Target: "convo_message.*"}, {Op: "kv_sub", Target: "convo_room"},
		{Op: "sub", Target: "chat.*"}, {Op: "sub", Target: "chat.*.meta"}, {Op: "sub", Target: "chat.*.typing"},
		{Op: "js_sub", Target: "CHAT", Data: json.RawMessage(`{"filter":"chat.>"}`)},
	}
	var articles nats.KeyValue
	for _, bucket := range []string{"article", "url_short"} {
		kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: bucket, Storage: nats.MemoryStorage})
		if err != nil {
			t.Fatal(err)
		}
		if bucket == "article" {
			articles = kv
		}
		requests = append(requests, clientMsg{Op: "kv_sub", Target: bucket})
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store, err := art.OpenStore(ctx, nc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	urls, err := urlShort.New(ctx, &urlShort.Conf{NatsConn: nc, Store: "kv"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(urls.Close)
	web, err := New(ctx, nc, dashboardTestSecret, jst_log.NewLogger("web", jst_log.DefaultSubjects()), store, urls, false, 0, "8080", nil, testGameManagement(t, nc))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(web.handler)
	t.Cleanup(srv.Close)
	base := nc.NumSubscriptions()
	var tabs []*websocket.Conn
	for range limit + 1 {
		tab := siteSocket(t, srv, requests...)
		tabs = append(tabs, tab)
		seen := map[string]bool{}
		for range 2 {
			msg := readSite(t, tab)
			var update serverKvMsg
			if msg.Op != "kv_msg" || json.Unmarshal(msg.Data, &update) != nil || update.Op != "in_sync" || seen[msg.Target] {
				t.Fatalf("unexpected initial event: %s %s", msg.Target, msg.Data)
			}
			seen[msg.Target] = true
		}
	}
	// Keep all the public sockets open while a private room exceeds the broker limit.
	request, _ := testBrowser(t, web)
	cookie := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	id := uuid.NewString()
	request("POST", chatPath+"request", cookie, `{"name":"Sam","id":"`+id+`"}`, 200)
	chatURL := "ws" + strings.TrimPrefix(srv.URL, "http") + chatPath + "live?room=" + id
	var chats []*websocket.Conn
	for range len(tabs) {
		c, _, err := websocket.DefaultDialer.Dial(chatURL, http.Header{"Origin": {srv.URL}, "Cookie": {cookie.String()}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		var f chatFrame
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if err := c.ReadJSON(&f); err != nil || f.Kind != "ready" || !f.CanSend {
			t.Fatalf("room not ready: %+v, %v", f, err)
		}
		chats = append(chats, c)
	}
	if err := chats[0].WriteJSON(chatCommand{Kind: "send", ID: uuid.NewString(), Text: "private"}); err != nil {
		t.Fatal(err)
	}
	for i, c := range chats {
		var f chatFrame
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if i == 0 {
			if err := c.ReadJSON(&f); err != nil || f.Kind != "ack" {
				t.Fatalf("missing ack: %+v, %v", f, err)
			}
		}
		if err := c.ReadJSON(&f); err != nil || f.Kind != "update" || len(f.Messages) != 1 || f.Messages[0].Text != "private" {
			t.Fatalf("missing message: %+v, %v", f, err)
		}
	}
	waitForSubscriptions(t, nc, base+2)
	t.Logf("%d site sockets and %d chat sockets: %d baseline subscriptions, %d active", len(tabs), len(chats), base, nc.NumSubscriptions())
	post := art.Article{Id: uuid.New(), PublishedAt: 1, Title: "hello"}
	if _, err := articles.Put(post.Id.String(), post.Bytes()); err != nil {
		t.Fatal(err)
	}
	for _, tab := range tabs {
		if !strings.Contains(readKV(t, tab, "article", "put", post.Id.String()).Value, "hello") {
			t.Fatal("missing shared update")
		}
	}
	if err := nc.Publish("time.seconds", []byte("42")); err != nil {
		t.Fatal(err)
	}
	for _, tab := range tabs {
		if got := readSite(t, tab); got.Target != "time.seconds" || string(got.Data) != "42" {
			t.Fatal("missing shared clock update")
		}
	}
	host, other := gameHost(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	game := host.connect(t, room.ID)
	invite := readGame(t, game).Invite
	other.post(t, room.ID+"/join", `{"token":"`+invite+`"}`, 200)
	if !readGame(t, game).Ready {
		t.Fatal("game did not start")
	}
	host.post(t, room.ID+"/move", `{"round":1,"from":"E3","to":"D3","command_id":"first","expected_move":0}`, 200)
	if len(readGame(t, game).History) != 2 {
		t.Fatal("move missing")
	}
	for _, tab := range tabs {
		tab.Close()
	}
	waitForSubscriptions(t, nc, base)
}

func publishedArticle(id string) []byte {
	return art.Article{Id: uuid.MustParse(id), PublishedAt: 1, Title: "hello"}.Bytes()
}

func TestFilteredReplayAndUnsubscribe(t *testing.T) {
	_, nc := gameServerWithLimit(t, t.TempDir(), 0)
	bridge, err := newRealtime(context.Background(), nc, jst_log.NewLogger("web", jst_log.DefaultSubjects()), 0)
	if err != nil {
		t.Fatal(err)
	}
	kv, err := bridge.js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "article", Storage: nats.MemoryStorage})
	if err != nil {
		t.Fatal(err)
	}
	bridge.articles, err = art.OpenStore(t.Context(), nc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bridge.articles.Close)
	srv := httptest.NewServer(bridge)
	t.Cleanup(srv.Close)
	base := nc.NumSubscriptions()
	a := siteSocket(t, srv, clientMsg{Op: "sub", Target: "time.seconds"}, clientMsg{Op: "kv_sub", Target: "article"})
	readKV(t, a, "article", "in_sync", "")
	other, one, two := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, key := range []string{other, one, two, one} {
		if _, err := kv.Put(key, publishedArticle(key)); err != nil {
			t.Fatal(err)
		}
		readKV(t, a, "article", "put", key)
	}
	if err := kv.Delete(two); err != nil {
		t.Fatal(err)
	}
	readKV(t, a, "article", "delete", two)

	sub := clientMsg{Op: "sub", Target: "time.seconds"}
	b := siteSocket(t, srv, sub, sub, clientMsg{Op: "sub", Target: "sync.game.hnefatafl.*"},
		clientMsg{Op: "kv_sub", Target: "article", Filter: one})
	readKV(t, b, "article", "put", one)
	// A new listener must not learn about previously deleted private rows.
	readKV(t, b, "article", "in_sync", "")
	waitForSubscriptions(t, nc, base+1)
	if err := nc.Publish(sub.Target, []byte("42")); err != nil {
		t.Fatal(err)
	}
	for _, tab := range []*websocket.Conn{a, b} {
		if got := readSite(t, tab); got.Target != sub.Target || string(got.Data) != "42" {
			t.Fatal("missing shared update")
		}
	}
	if err := b.WriteJSON(clientMsg{Op: "unsub", Target: sub.Target}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	waitForSubscriptions(t, nc, base)
	for _, key := range []string{other, one} {
		if _, err := kv.Put(key, publishedArticle(key)); err != nil {
			t.Fatal(err)
		}
	}
	readKV(t, b, "article", "put", one)
	if err := b.WriteJSON(clientMsg{Op: "kv_unsub", Target: "article"}); err != nil {
		t.Fatal(err)
	}
	waitForSubscriptions(t, nc, base)
}

func queuedClient(t *testing.T, id string) *rtClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &rtClient{id: id, ctx: ctx, cancel: cancel, sendCh: make(chan []serverMsg, 1)}
}

// Exercise a wildcard grant without exposing a wildcard feed on public sockets.
func TestFanoutSubjectFilter(t *testing.T) {
	f := &feed{bridge: &realtime{}, listeners: make(map[*listener]struct{})}
	all, mine := queuedClient(t, "a"), queuedClient(t, "b")
	f.listeners[&listener{client: all, feed: f, pattern: "updates.*"}] = struct{}{}
	f.listeners[&listener{client: mine, feed: f, pattern: "updates.mine"}] = struct{}{}
	for _, subject := range []string{"updates.other", "updates.mine"} {
		f.publishSubject(&nats.Msg{Subject: subject, Data: []byte(strconv.Quote(subject))})
		if len(all.sendCh) != 1 || (<-all.sendCh)[0].Target != "updates.*" {
			t.Fatal("missing wildcard update")
		}
	}
	if mine.ctx.Err() != nil || len(mine.sendCh) != 1 || string((<-mine.sendCh)[0].Data) != strconv.Quote("updates.mine") {
		t.Fatal("unexpected filtered update")
	}
}

func TestFanoutLargeSnapshotAndSlowListener(t *testing.T) {
	f := &feed{bridge: &realtime{}, key: feedKey{kind: "kv", name: "article"}, listeners: make(map[*listener]struct{})}
	fast, slow := queuedClient(t, "fast"), queuedClient(t, "slow")
	for _, c := range []*rtClient{fast, slow} {
		f.listeners[&listener{client: c, feed: f, pattern: ">"}] = struct{}{}
	}
	for rev := 1; rev <= 300; rev++ {
		key := strconv.Itoa(rev)
		f.publishKV(kvRecord{key: key, rev: uint64(rev), msg: serverMsg{Target: key}})
	}
	f.finishSnapshot()
	if len(fast.sendCh) != 1 || len(slow.sendCh) != 1 {
		t.Fatal("snapshot must occupy one queue slot regardless of size")
	}
	initial := <-fast.sendCh
	if len(initial) != 301 || initial[0].Target != "1" || initial[299].Target != "300" || !strings.Contains(string(initial[300].Data), "in_sync") {
		t.Fatal("snapshot out of order or missing sync marker")
	}
	f.publishKV(kvRecord{key: "1", rev: 301, msg: serverMsg{Target: "updated"}})
	if slow.ctx.Err() == nil || fast.ctx.Err() != nil || len(fast.sendCh) != 1 || (<-fast.sendCh)[0].Target != "updated" {
		t.Fatal("backpressure must disconnect only the slow listener")
	}
	late := queuedClient(t, "late")
	f.replay(&listener{client: late, feed: f, pattern: ">"})
	if len(late.sendCh) != 1 || (<-late.sendCh)[299].Target != "updated" {
		t.Fatal("late listener got a stale cached snapshot")
	}
}

func TestFanoutPrivateCapabilities(t *testing.T) {
	f := &feed{bridge: &realtime{}, key: feedKey{kind: "auth"}, listeners: make(map[*listener]struct{})}
	a, b := queuedClient(t, "a"), queuedClient(t, "b")
	for _, c := range []*rtClient{a, b} {
		f.listeners[&listener{client: c, feed: f, pattern: c.id}] = struct{}{}
	}
	f.publishKV(kvRecord{key: "a", rev: 1, msg: serverMsg{Target: "a"}})
	f.finishSnapshot()
	f.publishKV(kvRecord{key: "b", rev: 2, msg: serverMsg{Target: "b"}})
	for _, c := range []*rtClient{a, b} {
		if c.ctx.Err() != nil || len(c.sendCh) != 1 || (<-c.sendCh)[0].Target != c.id {
			t.Fatal("capability update crossed user boundary")
		}
	}
}

func TestFanoutDurableCursorPerUser(t *testing.T) {
	_, nc := gameServerWithLimit(t, t.TempDir(), 0)
	b, err := newRealtime(context.Background(), nc, jst_log.NewLogger("web", jst_log.DefaultSubjects()), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.js.AddStream(&nats.StreamConfig{Name: "events", Subjects: []string{"events.*"}, Storage: nats.MemoryStorage}); err != nil {
		t.Fatal(err)
	}
	base := nc.NumSubscriptions()
	tabs := []*rtClient{queuedClient(t, "a"), queuedClient(t, "a"), queuedClient(t, "b")}
	for _, tab := range tabs {
		tab.srv = b
		tab.listeners = make(map[clientKey]*listener)
		tab.caps.Streams = map[string][]string{"events": {"events.*"}}
		tab.handleJSSub("events", 0, 10, "events.one")
		t.Cleanup(tab.unsubscribeAll)
	}
	waitForSubscriptions(t, nc, base+2)
	if _, err := b.js.Publish("events.one", []byte("42")); err != nil {
		t.Fatal(err)
	}
	for _, tab := range tabs {
		select {
		case batch := <-tab.sendCh:
			if len(batch) != 1 || batch[0].Op != "js_msg" || batch[0].Target != "events" {
				t.Fatal("unexpected durable event")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("a tab missed the shared durable event")
		}
		tab.handleUnsub("events")
	}
	waitForSubscriptions(t, nc, base)
}
