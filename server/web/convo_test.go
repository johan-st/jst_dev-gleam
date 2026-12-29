package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jst_dev/server/convo"
	convoAPI "jst_dev/server/convo/api"
	"jst_dev/server/internal/testnats"
	"jst_dev/server/jst_log"
	"jst_dev/server/talk"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

func TestChatStorageAcknowledgement(t *testing.T) {
	_, nc := testnats.Start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store, err := talk.NewStorage(nc, 1)
	if err != nil {
		t.Fatal(err)
	}
	logger := jst_log.NewLogger("chat-test", jst_log.DefaultSubjects())
	logger.Connect(nc)
	handler := handleConvoMessage(logger, nc)
	send := func(user string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/convo/room/abc",
			strings.NewReader(`{"message":"hi","user":"forged"}`))
		req.SetPathValue("room_id", "abc")
		if user != "" {
			req = req.WithContext(context.WithValue(ctx, who.ContextKey, whoAPI.User{ID: user}))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got HTTP %d, want %d", w.Code, want)
		}
	}
	send("", http.StatusUnauthorized)
	send("alice", http.StatusServiceUnavailable) // Core publish would succeed without a stream.
	if _, err := convo.New(ctx, &convo.Conf{Storage: store, Logger: logger}); err != nil {
		t.Fatal(err)
	}
	send("alice", http.StatusOK)
	stream, err := store.JS.Stream(ctx, convoAPI.MessageStream)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := stream.GetMsg(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	var msg convoAPI.Message
	if err := json.Unmarshal(raw.Data, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Id == "" || msg.Room != "abc" || msg.User != "alice" || msg.Content != "hi" || msg.TimestampMs == 0 {
		t.Fatalf("unexpected stored message: %+v", msg)
	}
	if err := convoAPI.MessagePub(ctx, nc, msg); err != nil {
		t.Fatal(err)
	}
	info, err := stream.Info(ctx)
	if err != nil || info.State.Msgs != 1 {
		t.Fatalf("retry must keep a single stored message: %v", err)
	}
}
