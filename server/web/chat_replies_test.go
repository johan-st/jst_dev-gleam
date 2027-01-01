package web

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"jst_dev/server/convo"
	"jst_dev/server/convo/api"
)

func TestChatUnreadAndLinkedReplies(t *testing.T) {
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
	if _, err := store.Request(ctx, room, "sam", "Sam"); err != nil {
		t.Fatal(err)
	}
	if err := store.Respond(ctx, room, account); err != nil {
		t.Fatal(err)
	}
	// 51 unread interspersed with 50 of our own posts, spanning three pages.
	for i := range 2*api.Window + 1 {
		sender := "sam"
		if i%2 == 1 {
			sender = account
		}
		if err := store.Post(ctx, room, api.Message{ID: uuid.NewString(), Sender: sender, Text: "note\n" + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	client := signedInGameBrowser(t, srv, cookie)
	socket := client.chatSocket(t, room)
	ready := chatRead(t, socket, "ready")
	if len(ready.Messages) != 101 || ready.More || ready.Limit != 150 || ready.Rooms[0].Unread != 51 || ready.Rooms[0].First != ready.Messages[0].Seq {
		t.Fatal("first unread missing from initial window")
	}
	first := ready.Messages[0]
	if err := socket.WriteJSON(chatCommand{Kind: "read", Text: ready.Rooms[0].Latest}); err != nil {
		t.Fatal(err)
	}
	if f := chatRead(t, socket, "update"); f.Rooms[0].Unread != 0 {
		t.Fatal("read did not advance")
	}
	socket.Close()
	socket = client.chatSocket(t, room)
	if f := chatRead(t, socket, "ready"); len(f.Messages) != api.Window || !f.More {
		t.Fatal("unexpected page after reading")
	}
	send := func(kind, target string) {
		t.Helper()
		if err := socket.WriteJSON(chatCommand{Kind: kind, Text: "Answer", Target: target, ID: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	send("send", first.Seq)
	chatRead(t, socket, "ack")
	f := chatRead(t, socket, "update")
	if len(f.Messages) != 1 {
		t.Fatal("missing reply")
	}
	reply := f.Messages[0]
	if reply.ReplyTo != first.Seq || reply.ReplyName != first.Name || reply.ReplyText != "note 0" || reply.ReplyAt != first.At || reply.Text != "Answer" {
		t.Fatal("wrong preview", reply)
	}
	send("older", first.Seq)
	page := chatRead(t, socket, "update")
	if !page.Reset || len(page.Messages) != 102 || page.Messages[0].Seq != first.Seq {
		t.Fatal("targeted history did not jump directly to the source")
	}
	chatRead(t, socket, "ack")
	send("older", "0")
	if f := chatRead(t, socket, "error"); f.Target != "0" || !strings.Contains(f.Error, "expired or been removed") {
		t.Fatal("missing explanation for unavailable original", f)
	}
	seq, _ := strconv.ParseUint(first.Seq, 10, 64)
	if err := store.Change(ctx, room, "sam", "edit", seq, uuid.NewString(), "Revised"); err != nil {
		t.Fatal(err)
	}
	if f := chatRead(t, socket, "update"); !f.Reset || f.Messages[len(f.Messages)-1].ReplyText != "Revised" {
		t.Fatal("stale preview after edit")
	}
	if err := store.Change(ctx, room, "sam", "delete", seq, uuid.NewString(), ""); err != nil {
		t.Fatal(err)
	}
	deleted := chatRead(t, socket, "update")
	reply = deleted.Messages[len(deleted.Messages)-1]
	if !deleted.Reset || !reply.ReplyDeleted || reply.ReplyText != "" || reply.ReplyName != "" || reply.ReplyTo != first.Seq {
		t.Fatal("deleted preview still visible", reply)
	}
	for _, target := range []string{"0", "bogus", first.Seq} {
		send("send", target)
		if f := chatRead(t, socket, "error"); f.Target != target || f.ID == "" || !strings.Contains(f.Error, "as a new message") {
			t.Fatal("missing failed reply or recovery instructions", f)
		}
	}
}

func TestChatReplyEvictionAndExpiry(t *testing.T) {
	now := time.Now()
	s := chatSession{room: "game-ABCD2345", limit: api.Window, expiry: map[string]time.Time{}}
	r := api.State{ID: s.room, Posts: []api.Message{
		{Seq: 1, Name: "Guest A", Text: "parent", At: now.Add(-api.Retention + time.Minute)},
		{Seq: 8, Name: "Guest B", Text: "reply", At: now, ReplyTo: 1},
	}}
	source := s.replySources(r.Posts, true)[1]
	p := chatPost{}
	p.setReply(r, 1, source)
	if p.ReplyName != "Guest A" || p.ReplyText != "parent" || !s.expiry[s.room].Equal(now.Add(time.Minute)) {
		t.Fatal("incorrect game preview or expiration")
	}
	s.after = 8
	remaining, _ := r.Since(0, now.Add(2*time.Minute))
	if s.replySources(remaining, false)[1] != nil || s.after != 0 || len(s.expiry) != 0 {
		t.Fatal("expiration did not invalidate the cached preview")
	}
	s.replySources(r.Posts, false)
	s.after = 8
	if s.replySources(r.Posts[1:], false)[1] != nil || s.after != 0 {
		t.Fatal("window eviction did not invalidate the cached preview")
	}
	s.after = 8
	s.replySources(remaining, true)
	if s.after != 0 {
		t.Fatal("reconnect could serve stale previews")
	}
}
