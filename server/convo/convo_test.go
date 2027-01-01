package convo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo/api"
	"jst_dev/server/internal/testbroker"
)

func TestCommittedRoom(t *testing.T) {
	connect := testbroker.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	nc := connect()
	a, err := Open(ctx, nc)
	if err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id, other := uuid.NewString(), uuid.NewString()
	for _, key := range []string{id, other} {
		created, err := a.Request(ctx, key, "guest", "Visitor")
		check(err)
		if !created {
			t.Fatal("missing request")
		}
	}
	if created, err := a.Request(ctx, id, "guest", "Visitor"); err != nil || created {
		t.Fatal("duplicate request", err)
	}
	p := api.Message{ID: uuid.NewString(), Sender: "guest", Text: "one"}
	if !errors.Is(a.Post(ctx, id, api.Message{ID: p.ID, Sender: "outsider", Text: "no"}), api.ErrDenied) {
		t.Fatal("outsider")
	}
	check(a.Post(ctx, id, p))
	check(a.Post(ctx, id, p))
	quiet, err := a.Read(ctx, id)
	check(err)
	if len(quiet.Posts) != 1 {
		t.Fatal("duplicate message")
	}
	for i := 0; i < api.Window+1; i++ {
		check(a.Post(ctx, other, api.Message{ID: uuid.NewString(), Sender: "guest", Text: "busy room"}))
	}
	check(a.Respond(ctx, id, "host"))
	if a.Respond(ctx, id, "other") == nil {
		t.Fatal("claimed twice")
	}
	if err := a.appendPost(ctx, quiet, api.Message{ID: uuid.NewString(), Sender: "guest", Text: "stale"}); !errors.Is(err, api.ErrConflict) {
		t.Fatal("expected metadata conflict", err)
	}
	check(a.Post(ctx, id, api.Message{ID: uuid.NewString(), Sender: "host", Text: "two"}))
	b, err := Open(ctx, connect())
	check(err)
	room, err := b.Read(ctx, id)
	check(err)
	posts, reset := room.Since(quiet.Posts[0].Seq, time.Now())
	if reset || len(posts) != 1 || posts[0].Text != "two" || !room.Member("host") {
		t.Fatal("wrong suffix", posts)
	}
	if posts, reset := room.Since(9999, time.Now()); !reset || len(posts) != 2 {
		t.Fatal("wrong reset")
	}
	if posts, _ := room.Since(0, time.Now().Add(api.Retention)); len(posts) != 0 {
		t.Fatal("expired post")
	}
	busy, err := b.Read(ctx, other)
	check(err)
	if len(busy.Posts) != api.Window {
		t.Fatal("history window")
	}
	typing := b.ListenTyping(ctx, id)
	check(a.Typing(ctx, id, "guest"))
	select {
	case who := <-typing:
		if who != "guest" {
			t.Fatal(who)
		}
	case <-time.After(time.Second):
		t.Fatal("typing lost")
	}
	st, err := a.js.Stream(ctx, api.Stream)
	check(err)
	if _, err := st.GetLastMsgForSubject(ctx, "chat."+id+".typing"); !errors.Is(err, jetstream.ErrMsgNotFound) {
		t.Fatal("typing stored", err)
	}
	raw, err := st.GetLastMsgForSubject(ctx, "chat."+id)
	check(err)
	if raw.Header.Get(jetstream.MsgTTLHeader) == "" {
		t.Fatal("missing post TTL")
	}
	check(a.Close(ctx, id, "host"))
	if a.Typing(ctx, id, "guest") == nil || a.Post(ctx, id, p) == nil {
		t.Fatal("closed room accepted a command")
	}
}

// Two separate server instances can read the same request before either answers.
func TestCommittedRoomSingleResponder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connect := testbroker.Start(t)
	a, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err := a.Request(ctx, id, "guest", "Sam"); err != nil {
		t.Fatal(err)
	}
	b, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() { results <- a.Respond(ctx, id, "first") }()
	go func() { results <- b.Respond(ctx, id, "second") }()
	one, two := <-results, <-results
	if one == nil {
		one, two = two, one
	}
	if two != nil || !(errors.Is(one, api.ErrConflict) || errors.Is(one, api.ErrDenied)) {
		t.Fatalf("expected exactly one responder, got %v and %v", one, two)
	}
	st, err := a.js.Stream(ctx, api.Stream)
	if err != nil {
		t.Fatal(err)
	}
	info, err := st.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.State.Msgs != 2 {
		t.Fatalf("expected create and claim, got %d events", info.State.Msgs)
	}
	last, err := st.GetLastMsgForSubject(ctx, "chat."+id+".meta")
	if err != nil {
		t.Fatal(err)
	}
	if last.Header.Get(jetstream.MsgTTLHeader) != "" {
		t.Fatal("room metadata must not expire")
	}
}

func TestChatHistoryAndActions(t *testing.T) {
	ctx := t.Context()
	connect := testbroker.Start(t)
	s, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err = s.Request(ctx, id, "sam", "Sam"); err != nil {
		t.Fatal(err)
	}
	if err = s.Respond(ctx, id, "lee"); err != nil {
		t.Fatal(err)
	}
	for range api.Window + 2 {
		if err = s.Post(ctx, id, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "before"}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Read(ctx, id)
	if err != nil || len(r.Older) != 2 {
		t.Fatal(err)
	}
	seq := r.Older[0].Seq
	change := func(who, kind, text string) error { return s.Change(ctx, id, who, kind, seq, uuid.NewString(), text) }
	if change("lee", "edit", "stolen") == nil || change("sam", "edit", "after") != nil {
		t.Fatal("edit ownership")
	}
	r, _ = s.Read(ctx, id)
	if p, ok := r.FindVisible(seq); !ok || p.Text != "after" || !p.Edited {
		t.Fatal(p)
	}
	if err := change("sam", "edit", "again"); err != nil {
		t.Fatal(err)
	}
	replayed, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	read, err := replayed.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := read.FindVisible(seq)
	if !ok || p.Text != "again" || p.Previous == nil || p.Previous.Text != "after" || p.Previous.Previous == nil || p.Previous.Previous.Text != "before" || !p.Previous.Previous.At.Equal(p.At) || p.EditedAt.Before(p.Previous.At) {
		t.Fatal("previous revisions were lost on replay")
	}
	if r.Older[0].Text != "after" || r.Older[0].Previous.Previous != nil {
		t.Fatal("mutated earlier snapshot")
	}
	if change("lee", "react", "👍") != nil || change("lee", "mute", "") != nil {
		t.Fatal("member controls")
	}
	if dest, err := s.Send(ctx, id, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "quiet"}); err != nil || len(dest) != 0 {
		t.Fatal("mute failed")
	}
	if change("lee", "delete", "") == nil || change("sam", "delete", "") != nil {
		t.Fatal("delete ownership")
	}
	r, _ = s.Read(ctx, id)
	if _, ok := r.FindVisible(seq); ok {
		t.Fatal("removed message returned")
	}
	posts, _ := r.HistoryWindow().Since(0, time.Now())
	if len(posts) == 0 || posts[0] != (api.Message{Seq: seq, At: p.At, Sender: "sam", Deleted: true}) {
		t.Fatal("deletion must keep only position, time and author")
	}
	if change("sam", "edit", "restore") == nil || change("lee", "react", "👍") == nil || s.MarkRead(ctx, id, "lee", seq) == nil {
		t.Fatal("tombstone still interactive")
	}
	if change("lee", "block", "") != nil || change("sam", "reopen", "") == nil || change("lee", "unblock", "") != nil || change("lee", "reopen", "") != nil {
		t.Fatal("room block")
	}
}

func TestChatGameFlags(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	id := "game-ABCD2345"
	if err = s.PostGame(ctx, id, api.Message{ID: uuid.NewString(), Sender: "sam", Name: "Sam", Role: "spectator", Text: "test"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	seq := r.Posts[0].Seq
	reply := api.Message{ID: uuid.NewString(), Sender: "lee", Name: "Lee", Role: "spectator", Text: "reply", ReplyTo: seq}
	if err := s.PostGame(ctx, "game-ABCD2346", reply); !errors.Is(err, api.ErrReply) {
		t.Fatal("cross-game reply", err)
	}
	if err := s.PostGame(ctx, id, reply); err != nil {
		t.Fatal(err)
	}
	if s.GameReport(ctx, id, seq, true) == nil || s.GameReport(ctx, id, seq, false) != nil {
		t.Fatal("flag required")
	}
	reports, err := s.Reports(ctx, false, true)
	if err != nil || len(reports) != 1 || reports[0].Room != id {
		t.Fatal("missing game report")
	}
	if s.GameReport(ctx, id, seq, true) != nil {
		t.Fatal("failed to hide")
	}
	reply.ID = uuid.NewString()
	if err := s.PostGame(ctx, id, reply); !errors.Is(err, api.ErrReply) {
		t.Fatal("replied to hidden post", err)
	}
	r, err = s.GameFlags(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.FindVisible(seq); ok {
		t.Fatal("redacted game message visible")
	}
}

func TestChatConsentedTransferAndClaim(t *testing.T) {
	ctx := t.Context()
	connect := testbroker.Start(t)
	s, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err = s.Request(ctx, id, "guest-one", "Sam"); err != nil {
		t.Fatal(err)
	}
	if err = s.Post(ctx, id, api.Message{ID: uuid.NewString(), Sender: "guest-one", Text: "private"}); err != nil {
		t.Fatal(err)
	}
	if err = s.RespondAs(ctx, id, "lee", "Lee"); err != nil {
		t.Fatal(err)
	}
	if s.Claim(ctx, id, "guest-two", "sam") == nil || s.Claim(ctx, id, "guest-one", "lee") == nil {
		t.Fatal("unproved link")
	}
	if err = s.Claim(ctx, id, "guest-one", "sam"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Read(ctx, id)
	if r.Member("guest-one") || r.Posts[0].Sender != "sam" {
		t.Fatal("guest access survived")
	}
	if err = s.MarkRead(ctx, id, "lee", r.Posts[0].Seq); err != nil {
		t.Fatal(err)
	}
	change := func(who, kind string) error { return s.Change(ctx, id, who, kind, 0, uuid.NewString(), "") }
	if change("sam", "accept") == nil || change("sam", "transfer") == nil || change("lee", "transfer") != nil || change("lee", "accept") == nil {
		t.Fatal("consent")
	}
	if err = change("sam", "accept"); err != nil {
		t.Fatal(err)
	}
	if s.Respond(ctx, id, "lee") == nil || s.Respond(ctx, id, "max") != nil {
		t.Fatal("transfer")
	}
	other, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	r, err = other.Read(ctx, id)
	if err != nil || r.Readable("lee") || !r.Member("max") || r.Posts[0].Sender != "sam" || r.Former["lee"] != "Lee" {
		t.Fatal("transfer replay failed")
	}
	cursors, err := other.Positions(ctx, r)
	if err != nil || cursors[1] != 0 {
		t.Fatal("new responder inherited read cursor")
	}
}

func TestChatBlockedPairs(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{a, b, c} {
		if _, err := s.Request(ctx, id, "sam", "Sam"); err != nil {
			t.Fatal(err)
		}
		if id != c {
			if err := s.Respond(ctx, id, "lee"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = s.Change(ctx, a, "lee", "block", 0, "", ""); err != nil {
		t.Fatal(err)
	}
	if s.Respond(ctx, c, "lee") == nil || s.Post(ctx, b, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "test"}) == nil || s.Typing(ctx, b, "sam") == nil {
		t.Fatal("blocked pair could interact")
	}
	if err = s.Change(ctx, a, "lee", "unblock", 0, "", ""); err != nil {
		t.Fatal(err)
	}
	if err = s.Respond(ctx, c, "lee"); err != nil {
		t.Fatal(err)
	}
}
