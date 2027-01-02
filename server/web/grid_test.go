package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"jst_dev/server/games/grid/api"
)

type gridMessage struct {
	api.Reply
	Join, Watch, Fatal string
}

func TestGridPrivateRoom(t *testing.T) {
	site, _, _ := accessSite(t)
	request, _ := testBrowser(t, site)
	cookie := func() *http.Cookie {
		return request("POST", gridPath+"session", nil, "{}", 204).Result().Cookies()[0]
	}
	host, guest, viewer := cookie(), cookie(), cookie()
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	path := "ws" + strings.TrimPrefix(srv.URL, "http") + gridPath + "live"
	origin := http.Header{"Origin": {srv.URL}}
	if c, res, err := websocket.DefaultDialer.Dial(path, origin); err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
		if c != nil {
			c.Close()
		}
		t.Fatal("missing session accepted or unexpected status")
	}
	send := func(c *websocket.Conn, order any) {
		t.Helper()
		if err := c.WriteJSON(order); err != nil {
			t.Fatal(err)
		}
	}
	read := func(c *websocket.Conn, accept func(gridMessage) bool) gridMessage {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
		for {
			var f gridMessage
			if err := c.ReadJSON(&f); err != nil {
				t.Fatal(err)
			}
			if accept(f) {
				return f
			}
			if f.Fatal != "" || f.Err != "" {
				t.Fatal("unexpected error", f.Fatal, f.Err)
			}
		}
	}
	open := func(cookie *http.Cookie, hello gridHello) (*websocket.Conn, gridMessage) {
		t.Helper()
		h := origin.Clone()
		h.Set("Cookie", cookie.String())
		c, _, err := websocket.DefaultDialer.Dial(path, h)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		send(c, hello)
		return c, read(c, func(gridMessage) bool { return true })
	}
	a, lobby := open(host, gridHello{Mode: "host"})
	if lobby.Frame == nil || lobby.Frame.Ready || lobby.Frame.Tick != 0 || lobby.Side != 0 || !api.ValidID(lobby.ID) || lobby.Join == "" || lobby.Watch == "" {
		t.Fatal("expected a paused private room", lobby.Fatal)
	}
	id := lobby.ID
	for _, hello := range []gridHello{{Mode: "resume", ID: id}, {Mode: "join", ID: id, Token: lobby.Watch}, {Mode: "watch", ID: id, Token: lobby.Join}} {
		if _, denied := open(viewer, hello); denied.Fatal == "" || denied.Frame != nil {
			t.Fatal("room data leaked")
		}
	}
	b, second := open(guest, gridHello{"join", id, lobby.Join})
	if second.Frame == nil || !second.Frame.Ready || second.Side != 1 || second.Join != "" || second.Watch != "" {
		t.Fatal("invalid second seat")
	}
	if _, denied := open(viewer, gridHello{"join", id, lobby.Join}); denied.Fatal == "" {
		t.Fatal("third player accepted")
	}
	watcher, obs := open(viewer, gridHello{"watch", id, lobby.Watch})
	if obs.Frame == nil || obs.Side != 2 {
		t.Fatal("no spectator")
	}
	order := map[string]any{"action": "build", "seq": 1, "round": 1, "from": 0, "to": -1, "x": 290, "y": 330, "side": 0, "tick": 3000, "winner": 0}
	send(watcher, order)
	read(watcher, func(f gridMessage) bool { return f.Fatal != "" })
	send(b, order)
	read(b, func(f gridMessage) bool { return f.Err != "" })
	send(a, order)
	placed := func(f gridMessage) bool { return f.Frame != nil && len(f.Frame.Nodes) == 3 && f.Frame.Tick > 0 }
	first := read(b, placed)
	if first.Frame.Winner != -1 || first.Frame.Nodes[2].Side != 0 || first.Frame.Last != [2]int{1, 0} {
		t.Fatal("invalid authoritative state")
	}
	order["y"] = 580
	send(a, order)
	read(a, func(f gridMessage) bool { return f.Err != "" })
	a.Close()
	_, resumed := open(host, gridHello{Mode: "resume", ID: id})
	if resumed.Frame == nil || resumed.Side != 0 || resumed.Frame.Tick < first.Frame.Tick || len(resumed.Frame.Nodes) != 3 || resumed.Frame.Last[0] != 1 {
		t.Fatal("lost seat or replayed a duplicate")
	}
	send(b, map[string]any{"action": "resign", "seq": 2, "round": 1})
	read(b, func(f gridMessage) bool { return f.Frame != nil && f.Frame.Winner == 0 })
}
