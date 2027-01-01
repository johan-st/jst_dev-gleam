package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	rights "jst_dev/server/access/api"
	"jst_dev/server/convo"
	"jst_dev/server/convo/api"
	"jst_dev/server/ntfy"
	alerts "jst_dev/server/ntfy/api"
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
		reject = !reject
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
	request("POST", chatPath+"request", guest, `{"name":"a\nb"}`, 400)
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
		if !want {
			srv := httptest.NewServer(site.handler)
			defer srv.Close()
			client := signedInGameBrowser(t, srv, guest)
			conn := client.chatSocket(t, id)
			ready := chatRead(t, conn, "ready")
			if len(ready.Rooms) != 1 || !ready.Rooms[0].CanNotify || ready.Rooms[0].Notification != "unconfirmed" {
				t.Fatal("notification failure was lost on reload")
			}
			other := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
			retry := chatPath + id + "/retry-notification"
			request("POST", retry, other, "{}", 403)
			result.Notified = false
			w = request("POST", retry, guest, `{"id":"`+uuid.NewString()+`"}`, 200)
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Room != id || !result.Notified {
				t.Fatal("could not retry in same room", w.Body.String())
			}
			if f := chatRead(t, conn, "update"); f.Rooms[0].Notification != "publishing" {
				t.Fatal(f)
			}
			if f := chatRead(t, conn, "update"); f.Rooms[0].Notification != "published" || f.Rooms[0].CanNotify {
				t.Fatal(f)
			}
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
	// Seed the original two-seat format to exercise pre-upgrade rooms.
	legacy, err := convo.Open(t.Context(), site.nc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Request(t.Context(), id, "guest-"+digest(guest.Value), "Sam"); err != nil {
		t.Fatal(err)
	}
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
	if f := read(list, "update"); len(f.Rooms) != 1 || f.Rooms[0].Unread != 1 || f.Rooms[0].Preview != "first" || len(f.Messages) != 0 {
		t.Fatal("missing member preview", f)
	}
	if f := read(b, "update"); len(f.Messages) != 1 || f.Messages[0].Text != "first" || f.Messages[0].Mine {
		t.Fatal(f)
	}
	read(a, "update")
	write(b, "read", first.Messages[0].Seq)
	read(a, "update")
	read(b, "update")
	if f := read(list, "update"); f.Rooms[0].Unread != 0 {
		t.Fatal("read cursor not applied", f)
	}
	if f := read(open(admin, ""), "ready"); f.Rooms[0].Unread != 0 {
		t.Fatal("read cursor lost", f)
	}
	write(b, "presence", "online")
	read(a, "online")
	write(b, "typing", "")
	if f := read(a, "typing"); f.Actor == "" || f.Name != "johan-st" {
		t.Fatal("typing lacks member identity", f)
	}
	a.Close()
	write(b, "send", "reply")
	read(b, "ack")
	read(b, "update")
	a = open(guest, query+"&after="+first.Messages[0].Seq)
	if f := read(a, "ready"); len(f.Messages) != 1 || f.Messages[0].Text != "reply" || f.Messages[0].Name != "johan-st" || f.Rooms[0].Seen != first.Messages[0].Seq || f.Reset {
		t.Fatal(f)
	}
	alertsSub, err := site.nc.SubscribeSync(alerts.SubjectUserNotification)
	if err != nil {
		t.Fatal(err)
	}
	write(a, "send", "private reply text")
	read(a, "ack")
	read(a, "update")
	read(b, "update")
	alert, err := alertsSub.NextMsg(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var payload alerts.Notification
	if json.Unmarshal(alert.Data, &payload) != nil || payload.UserID != owner || payload.NtfyTopic != "" || strings.Contains(string(alert.Data), "private reply text") || !strings.HasSuffix(payload.Click, id) {
		t.Fatal("unexpected personal notification")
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
	if err := m.Grants.Assign(ctx, owner, 1, account, "User"); err != nil {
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

func TestChatRateLimit(t *testing.T) {
	var l chatLimits
	now := time.Now()
	for i := range 5 {
		if l.allow("request/a", 4, time.Minute, now) != (i < 4) {
			t.Fatal("incorrect burst", i)
		}
	}
	if !l.allow("request/b", 4, time.Minute, now) || l.allow("request/a", 4, time.Minute, now.Add(time.Second)) || !l.allow("request/a", 4, time.Minute, now.Add(time.Minute)) {
		t.Fatal("incorrect isolation or refill")
	}
}

func TestChatPages(t *testing.T) {
	site, _, _ := accessSite(t)
	_, login := testBrowser(t, site)
	cookie, account := login("johan-st")
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	ctx := t.Context()
	store, err := convo.Open(ctx, site.nc)
	if err != nil {
		t.Fatal(err)
	}
	room := uuid.NewString()
	if _, err = store.Request(ctx, room, account, "Page"); err != nil {
		t.Fatal(err)
	}
	for i := range api.Window + 1 {
		text := "recent"
		if i == 0 {
			text = "oldest"
		}
		if err = store.Post(ctx, room, api.Message{ID: uuid.NewString(), Sender: account, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	client := signedInGameBrowser(t, srv, cookie)
	socket := client.chatSocket(t, room)
	ready := chatRead(t, socket, "ready")
	if !ready.More || len(ready.Messages) != api.Window || ready.Messages[0].Text != "recent" {
		t.Fatal("wrong first page")
	}
	if err = socket.WriteJSON(chatCommand{Kind: "older", ID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	page := chatRead(t, socket, "update")
	if page.More || !page.Reset || len(page.Messages) != api.Window+1 || page.Messages[0].Text != "oldest" {
		t.Fatal("wrong history")
	}
	chatRead(t, socket, "ack")
	if err = store.Change(ctx, room, account, "delete", 1, "", ""); err == nil {
		t.Fatal("metadata deletion")
	}
	if err = socket.WriteJSON(chatCommand{Kind: "delete", Target: page.Messages[0].Seq, ID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	chatRead(t, socket, "ack")
	update := chatRead(t, socket, "update")
	first := page.Messages[0]
	want := chatPost{Seq: first.Seq, At: first.At, Mine: true, Name: first.Name, Actor: first.Actor, Deleted: true}
	if !update.Reset || len(update.Messages) != api.Window+1 || !reflect.DeepEqual(update.Messages[0], want) {
		t.Fatal("expected a tombstone in the original position", update.Messages)
	}
	// A stale action on the deleted message must not disclose its content
	// or revisions. Also check invalid input on a message still in the chat.
	current := page.Messages[1]
	for _, tc := range []struct{ kind, target, text, hint string }{
		{"history", first.Seq, "", "edit history"},
		{"edit", first.Seq, "new text", "save your edit"},
		{"delete", first.Seq, "", "delete your own messages"},
		{"react", first.Seq, "👍", "update your reaction"},
		{"edit", current.Seq, current.Text, "different text"},
		{"react", current.Seq, "unsupported", "message menu"},
		{"send", "", strings.Repeat("x", 4097), "4096 bytes"},
	} {
		cmd := chatCommand{Kind: tc.kind, Target: tc.target, Text: tc.text, ID: uuid.NewString()}
		if err = socket.WriteJSON(cmd); err != nil {
			t.Fatal(err)
		}
		f := chatRead(t, socket, "error")
		if f.ID != cmd.ID || !strings.Contains(f.Error, tc.hint) || strings.Contains(f.Error, first.Text) || len(f.Messages) != 0 || len(f.Versions) != 0 {
			t.Fatalf("unexpected %s error: %+v", tc.kind, f)
		}
	}
}

func TestChatEditHistoryAccessAndPaging(t *testing.T) {
	site, _, _ := accessSite(t)
	_, login := testBrowser(t, site)
	cookie, account := login("johan-st")
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	ctx := t.Context()
	store, err := convo.Open(ctx, site.nc)
	if err != nil {
		t.Fatal(err)
	}
	room := uuid.NewString()
	if _, err = store.Request(ctx, room, "sam", "Sam"); err != nil {
		t.Fatal(err)
	}
	if err = store.Post(ctx, room, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "original"}); err != nil {
		t.Fatal(err)
	}
	r, err := store.Read(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	seq := r.Posts[0].Seq
	target := strconv.FormatUint(seq, 10)
	for i := 1; i <= api.Window+1; i++ {
		if err = store.Change(ctx, room, "sam", "edit", seq, uuid.NewString(), strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	client := signedInGameBrowser(t, srv, cookie)
	inspect := func(socket *websocket.Conn, cursor string) {
		t.Helper()
		if err := socket.WriteJSON(chatCommand{Kind: "history", Target: target, Text: cursor, ID: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	waiting := client.chatSocket(t, room)
	ready := chatRead(t, waiting, "ready")
	if len(ready.Messages) != 0 || len(ready.Versions) != 0 {
		t.Fatal("private message in request")
	}
	inspect(waiting, "")
	chatRead(t, waiting, "denied")
	if err = store.Respond(ctx, room, account); err != nil {
		t.Fatal(err)
	}
	member := client.chatSocket(t, room)
	ready = chatRead(t, member, "ready")
	if len(ready.Messages) != 1 || len(ready.Versions) != 0 || ready.Messages[0].Text != strconv.Itoa(api.Window+1) {
		t.Fatal("only latest body belongs in room snapshot")
	}
	inspect(member, "")
	first := chatRead(t, member, "history")
	if first.Revision != ready.Messages[0].Revision || first.Target != target || len(first.Versions) != api.Window || first.Next == "" {
		t.Fatal("wrong history page")
	}
	for i, v := range first.Versions {
		if v.Text != strconv.Itoa(api.Window-i) || v.At == 0 {
			t.Fatal("wrong revision order", i, v)
		}
	}
	inspect(member, first.Next)
	last := chatRead(t, member, "history")
	if len(last.Versions) != 1 || last.Versions[0].Text != "original" || last.Next != "" {
		t.Fatal("missing original")
	}
	if err = store.Change(ctx, room, "sam", "delete", seq, uuid.NewString(), ""); err != nil {
		t.Fatal(err)
	}
	removed := chatRead(t, member, "update")
	if len(removed.Messages) != 1 || !removed.Messages[0].Deleted || removed.Rooms[0].Preview != "Message deleted" || removed.Rooms[0].Unread != 0 || removed.Rooms[0].Latest != "" {
		t.Fatal("deleted content in preview or unread count")
	}
	inspect(member, first.Next)
	if f := chatRead(t, member, "error"); len(f.Versions) != 0 {
		t.Fatal("could read deleted history")
	}
}
