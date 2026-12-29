package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	rights "jst_dev/server/access/api"
	"jst_dev/server/ntfy"
	whoAPI "jst_dev/server/who/api"
)

func TestChatRequestNotification(t *testing.T) {
	site, _, _ := accessSite(t)
	request, _ := testBrowser(t, site)
	guest := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	reject := false
	_, err := site.nc.Subscribe(ntfy.SubjectNotification, func(m *nats.Msg) {
		var notification ntfy.Notification
		if json.Unmarshal(m.Data, &notification) != nil || notification.UserID == "" || notification.Data["room_id"] == nil {
			t.Error("missing sender or room")
		}
		reply := nats.NewMsg(m.Reply)
		if reject {
			reply.Header.Set(micro.ErrorHeader, "rejected")
		}
		reject = true
		if err := site.nc.PublishMsg(reply); err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := site.nc.Flush(); err != nil {
		t.Fatal(err)
	}
	request("POST", chatPath+"request", nil, `{"name":"Sam"}`, 403)
	request("POST", chatPath+"request", guest, `{"name":" "}`, 400)
	for _, want := range []bool{true, false} {
		id := uuid.NewString()
		w := request("POST", chatPath+"request", guest, `{"name":"Sam","id":"`+id+`"}`, 200)
		var result struct {
			Room     string `json:"room_id"`
			Notified bool   `json:"notified"`
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Room != id || result.Notified != want {
			t.Fatal(w.Body.String())
		}
	}
	c := rtClient{caps: publicFeeds()}
	if c.isAllowedKV("convo_room", ">") || containsPattern(c.caps.Subjects, "convo_message.any") || containsPattern(c.caps.Subjects, "chat.any") || c.isAllowedStream("CHAT", "chat.any") {
		t.Fatal("public chat feed")
	}
}

func TestChatConversation(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, owner := login("johan-st")
	guest := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	other := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	open := func(cookie *http.Cookie, query string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+chatPath+"live"+query, http.Header{"Cookie": {cookie.String()}, "Origin": {srv.URL}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	read := func(c *websocket.Conn, kind string) chatFrame {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
		var f chatFrame
		if err := c.ReadJSON(&f); err != nil || f.Kind != kind {
			t.Fatalf("expected %s, got %+v: %v", kind, f, err)
		}
		return f
	}
	write := func(c *websocket.Conn, kind, text string) {
		t.Helper()
		if err := c.WriteJSON(chatCommand{Kind: kind, Text: text, ID: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	list := open(admin, "")
	read(list, "ready")
	id := uuid.NewString()
	query := "?room=" + id
	request("POST", chatPath+"request", guest, `{"name":"Sam","id":"`+id+`"}`, 200)
	if f := read(list, "update"); len(f.Rooms) != 1 || f.Rooms[0].Status != "request" {
		t.Fatal(f)
	}
	read(open(other, query), "denied")
	unrelated := open(other, "")
	if f := read(unrelated, "ready"); len(f.Rooms) != 0 {
		t.Fatal("private room listed")
	}
	a := open(guest, query)
	if f := read(a, "ready"); !f.CanSend || len(f.Messages) != 0 {
		t.Fatal(f)
	}
	b := open(admin, query)
	if f := read(b, "ready"); len(f.Messages) != 0 || f.CanSend || f.Rooms[0].Status != "request" {
		t.Fatal("history before join", f)
	}
	write(a, "typing", "")
	write(a, "send", "first")
	read(a, "ack")
	first := read(a, "update")
	if len(first.Messages) != 1 || !first.Messages[0].Mine {
		t.Fatal(first)
	}
	// Any pre-join typing or message frame would arrive ahead of the acknowledgement.
	write(b, "respond", "")
	read(b, "ack")
	if f := read(b, "update"); len(f.Messages) != 1 || f.Messages[0].Text != "first" || f.Messages[0].Mine {
		t.Fatal(f)
	}
	read(a, "update")
	write(b, "typing", "")
	read(a, "typing")
	a.Close()
	write(b, "send", "reply")
	read(b, "ack")
	read(b, "update")
	a = open(guest, query+"&after="+first.Messages[0].Seq)
	if f := read(a, "ready"); len(f.Messages) != 1 || f.Messages[0].Text != "reply" || f.Reset {
		t.Fatal(f)
	}
	write(b, "close", "")
	read(b, "ack")
	if f := read(a, "update"); f.CanSend || f.Rooms[0].Status != "closed" {
		t.Fatal(f)
	}
	write(a, "send", "late")
	read(a, "denied")

	// The first update for this directory must be its own request. The other
	// conversation's claim and closure must not generate even empty frames.
	otherID := uuid.NewString()
	request("POST", chatPath+"request", other, `{"name":"Pat","id":"`+otherID+`"}`, 200)
	if f := read(unrelated, "update"); len(f.Rooms) != 1 || f.Rooms[0].ID != otherID {
		t.Fatal(f)
	}

	// Losing read access also blocks a send through a previously authorized socket.
	ctx, account := t.Context(), uuid.NewString()
	save, err := m.Users.PrepareRegistration(ctx, account, whoAPI.UserCreateRequest{
		Username: "visitor", Email: "visitor@example.test", Password: samplePassword,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	user, _ := login("visitor")
	request("POST", chatPath+"request", user, `{"name":"Sam"}`, 403)
	if err := m.Grants.Assign(ctx, owner, 1, account, "Member"); err != nil {
		t.Fatal(err)
	}
	id = uuid.NewString()
	request("POST", chatPath+"request", user, `{"name":"Sam","id":"`+id+`"}`, 200)
	accountRoom := open(user, "?room="+id)
	if f := read(accountRoom, "ready"); !f.CanSend {
		t.Fatal(f)
	}
	if err := m.Grants.AddRole(ctx, owner, 2, rights.Role{Name: "Send only", Act: []string{rights.ChatSend}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Grants.Assign(ctx, owner, 3, account, "Send only"); err != nil {
		t.Fatal(err)
	}
	write(accountRoom, "send", "revoked")
	read(accountRoom, "denied")
	read(open(user, "?room="+id), "denied")
	request("POST", chatPath+"request", user, `{"name":"Sam"}`, 403)
}
