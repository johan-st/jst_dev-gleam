package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"jst_dev/server/convo"
	"jst_dev/server/convo/api"
)

func (b browser) chatSocket(t *testing.T, room string) *websocket.Conn {
	t.Helper()
	target, _ := url.Parse(b.server.URL + chatPath + "live?room=" + room)
	return b.socket(t, target)
}

func chatRead(t *testing.T, c *websocket.Conn, kind string) chatFrame {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	var f chatFrame
	if err := c.ReadJSON(&f); err != nil || f.Kind != kind {
		t.Fatalf("want %q got %+v: %v", kind, f, err)
	}
	return f
}

func chatSend(t *testing.T, c *websocket.Conn, text, role string) chatPost {
	t.Helper()
	// Neither a forged identity nor a forged playing side may reach the stream.
	err := c.WriteJSON(map[string]string{"kind": "send", "id": uuid.NewString(), "role": "defenders", "name": "forged", "text": text})
	if err != nil {
		t.Fatal(err)
	}
	chatRead(t, c, "ack")
	f := chatRead(t, c, "update")
	if len(f.Messages) != 1 || f.Messages[0].Role != role || !f.Messages[0].Mine || f.Messages[0].Text != text || f.Messages[0].Name == "forged" {
		t.Fatal("incorrect sender", f)
	}
	return f.Messages[0]
}

func memberHost(t *testing.T, m Management, srv *httptest.Server, actor string, login func(string) (*http.Cookie, string)) browser {
	t.Helper()
	registerGameHost(t, m.Users)
	if err := m.Grants.Assign(t.Context(), actor, 1, gameHostID, "User"); err != nil {
		t.Fatal(err)
	}
	cookie, _ := login("game-host")
	return signedInGameBrowser(t, srv, cookie)
}

func TestGameChatLiveReplayAndRevoke(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, actor := login("johan-st")
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	host := memberHost(t, m, srv, actor, login)
	other, viewer, outsider := guest(t, srv), guest(t, srv), guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	board := readGame(t, host.connect(t, id))
	other.post(t, id+"/join", `{"token":"`+board.Invite+`"}`, 200)
	chat := "game-" + id
	chatRead(t, outsider.chatSocket(t, chat), "denied")
	chatRead(t, viewer.chatSocket(t, chat), "denied")
	watch := `{"token":"` + board.Watch + `"}`
	viewer.post(t, id+"/watch", watch, 200)
	viewer.post(t, id+"/watch", watch, 200)
	// Account-scoped admissions can travel between devices, but cannot
	// grant a logged-out guest access to the board or chat.
	base, _ := url.Parse(srv.URL)
	asAdmin := func(b browser) {
		b.client.Jar.SetCookies(base, []*http.Cookie{{Name: admin.Name, Value: admin.Value, Path: "/"}})
	}
	asAdmin(outsider)
	chatRead(t, outsider.chatSocket(t, chat), "denied")
	outsider.post(t, id+"/watch", watch, 200)
	outsider.client.Jar.SetCookies(base, []*http.Cookie{{Name: cookieAuth, Path: "/", MaxAge: -1}})
	chatRead(t, outsider.chatSocket(t, chat), "denied")
	device := guest(t, srv)
	asAdmin(device)
	if readGame(t, device.connect(t, id)).Role != "spectator" {
		t.Fatal("missing account admission")
	}
	accountChat := device.chatSocket(t, chat)
	chatRead(t, accountChat, "ready")
	a, b, v := host.chatSocket(t, chat), other.chatSocket(t, chat), viewer.chatSocket(t, chat)
	for _, socket := range []*websocket.Conn{a, b, v} {
		if f := chatRead(t, socket, "ready"); !f.CanSend || f.CanClose || len(f.Messages) != 0 {
			t.Fatal(f)
		}
	}
	first := chatSend(t, v, "spectator speaks", "spectator")
	if !strings.HasPrefix(first.Name, "Guest ") {
		t.Fatal(first)
	}
	for _, socket := range []*websocket.Conn{a, b} {
		f := chatRead(t, socket, "update")
		if len(f.Messages) != 1 || f.Messages[0].Mine || f.Messages[0].Role != "spectator" || f.Messages[0].Name != first.Name {
			t.Fatal(f)
		}
	}
	before := chatSend(t, a, "first round", "defenders")
	chatRead(t, v, "update")
	chatRead(t, b, "update")
	playDraw(t, id, 1, host, other)
	host.post(t, id+"/rematch", `{"round":1,"action":"offer","rematch_version":0}`, 200)
	other.post(t, id+"/rematch", `{"round":1,"action":"accept","rematch_version":1}`, 200)
	after := chatSend(t, a, "second round", "attackers")
	if before.Name != after.Name || before.Name == first.Name {
		t.Fatal("guest identities changed")
	}
	chatRead(t, v, "update")
	chatRead(t, b, "update")
	suffix := chatRead(t, other.chatSocket(t, chat+"&after="+first.Seq), "ready")
	if suffix.Reset || len(suffix.Messages) != 2 || suffix.Messages[0].Role != "defenders" || suffix.Messages[1].Role != "attackers" {
		t.Fatal(suffix)
	}
	history := chatRead(t, viewer.chatSocket(t, chat), "ready")
	if len(history.Messages) != 3 || !reflect.DeepEqual(history.Messages[0], first) {
		t.Fatal(history)
	}
	if f := chatRead(t, viewer.chatSocket(t, ""), "ready"); len(f.Rooms) != 0 {
		t.Fatal("game entered the private-chat directory")
	}
	store, err := convo.Open(t.Context(), site.nc)
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.Read(t.Context(), chat)
	if err != nil || len(state.Posts) != 3 || state.Posts[0].Role != "spectator" || state.Posts[1].Role != "defenders" || state.Posts[2].Role != "attackers" || state.Waiting() || state.Readable(state.Posts[0].Sender) {
		t.Fatal("warm CHAT replay or isolation failed", err)
	}
	if err := store.Respond(t.Context(), chat, "unrelated"); err != api.ErrDenied {
		t.Fatal(err)
	}
	for range 3 {
		chatRead(t, accountChat, "update")
	}
	request("POST", gamePath+id+"/revoke_links", admin, "{}", 200)
	chatRead(t, accountChat, "denied")
	chatRead(t, v, "denied")
	viewer.post(t, id+"/watch", watch, 403)
	chatRead(t, viewer.chatSocket(t, chat), "denied")
	chatSend(t, b, "still playing", "defenders")
	chatRead(t, a, "update")
}

func TestSharedGuestMigration(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, actor := login("johan-st")
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	creator := memberHost(t, m, srv, actor, login)
	base, _ := url.Parse(srv.URL)
	for _, first := range []string{gamePath, chatPath} {
		t.Run(first, func(t *testing.T) {
			host := guest(t, srv)
			jar := host.client.Jar
			gameProof := jar.Cookies(base)[0].Value
			var room struct{ ID string }
			if err := json.Unmarshal([]byte(creator.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
				t.Fatal(err)
			}
			id := room.ID
			original := readGame(t, creator.connect(t, id))
			host.post(t, id+"/join", `{"token":"`+original.Invite+`"}`, 200)
			priv := uuid.NewString()
			chatProof := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
			request("POST", chatPath+"request", chatProof, `{"id":"`+priv+`","name":"Legacy"}`, 200)
			// Simulate a pre-upgrade browser with two distinct, path-only proofs.
			jar.SetCookies(base, []*http.Cookie{
				{Name: guestCookie, Path: "/", MaxAge: -1},
				{Name: oldGameCookie, Value: gameProof, Path: gamePath},
				{Name: oldChatCookie, Value: chatProof.Value, Path: chatPath},
			})
			second := gamePath
			if first == gamePath {
				second = chatPath
			}
			for _, path := range []string{first, second, first} {
				resp, err := host.client.Post(srv.URL+path+"session", "application/json", strings.NewReader("{}"))
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != 204 {
					t.Fatal(resp.StatusCode)
				}
				target, _ := url.Parse(srv.URL + path)
				if cs := jar.Cookies(target); len(cs) != 1 || cs[0].Name != guestCookie {
					t.Fatal("old cookie not retired", path)
				}
			}
			shared := jar.Cookies(base)[0].Value
			if got := readGame(t, host.connect(t, id)); got.Host || got.Role != "attackers" || got.Watch != "" || got.Invite != "" {
				t.Fatal("wrong guest seat after migration")
			}
			host.expectGamesDenied(t, http.StatusUnauthorized)
			if f := chatRead(t, host.chatSocket(t, priv), "ready"); !f.CanSend {
				t.Fatal(f)
			}
			// Invalid login state must not downgrade either protocol to guest grants.
			jar.SetCookies(base, []*http.Cookie{{Name: cookieAuth, Value: "bad", Path: "/"}})
			host.post(t, "create", `{"side":"attackers"}`, 403)
			chatRead(t, host.chatSocket(t, priv), "denied")
			jar.SetCookies(base, []*http.Cookie{{Name: admin.Name, Value: admin.Value, Path: "/"}})
			if got := readGame(t, host.connect(t, id)); got.Role != "attackers" || got.Host {
				t.Fatal("lost ownership proof after login")
			}
			if _, rows := host.games(t); len(rows) != 0 {
				t.Fatal("signed-in directory inherited browser seats")
			}
			jar.SetCookies(base, []*http.Cookie{{Name: cookieAuth, Path: "/", MaxAge: -1}})
			if cs := jar.Cookies(base); len(cs) != 1 || cs[0].Value != shared {
				t.Fatal("logout changed guest")
			}
			chatRead(t, host.chatSocket(t, priv), "ready")
			viewer := guest(t, srv)
			path := gamePath + id + "/"
			target, _ := url.Parse(srv.URL + path + "live")
			viewer.client.Jar.SetCookies(base, []*http.Cookie{{Name: oldWatchCookie, Value: original.Watch, Path: path}})
			d := websocket.Dialer{Jar: viewer.client.Jar}
			c, _, err := d.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+path+"live", http.Header{"Origin": {srv.URL}})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if got := readGame(t, c); got.Role != "spectator" {
				t.Fatal("lost spectator")
			}
			if cs := viewer.client.Jar.Cookies(target); len(cs) != 1 || cs[0].Name != guestCookie {
				t.Fatal("watch cookie not retired")
			}
			if got := readGame(t, viewer.connect(t, id)); got.Role != "spectator" {
				t.Fatal("admission not persisted")
			}
			chatRead(t, viewer.chatSocket(t, "game-"+id), "ready")
		})
	}
}
