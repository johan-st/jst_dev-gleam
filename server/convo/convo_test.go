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
