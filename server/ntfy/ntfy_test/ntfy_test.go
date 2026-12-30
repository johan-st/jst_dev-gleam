package ntfy_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	"jst_dev/server/ntfy/api"
)

func TestPublisherDoesNotCreatePreferenceStorage(t *testing.T) {
	nc := setup(t, "http://localhost")
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.StreamInfo("KV_ntfy"); !errors.Is(err, nats.ErrStreamNotFound) {
		t.Fatalf("unexpected notification bucket: %v", err)
	}
}

func TestNtfy(t *testing.T) {
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "Test message" || r.Method != http.MethodPost ||
			r.URL.Path != "/jst_dev-test" || r.Header.Get("Title") != "Test title" ||
			r.Header.Get("Priority") != "1" || r.Header.Get("Authorization") != "Bearer site-token" {
			t.Error("unexpected site notification")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	nc := setup(t, server.URL)

	// Send a test notification using request-reply
	notification := ntfy.Notification{
		ID:        "test-notification",
		UserID:    "test-user",
		Title:     "Test title",
		Message:   "Test message",
		Category:  "test-category",
		Priority:  ntfy.PriorityLow,
		NtfyTopic: "jst_dev-test",
		Data:      map[string]interface{}{"test": "data"},
		CreatedAt: time.Now(),
	}

	// This publisher has no Who responder. Fail closed on personal sends.
	for topic, want := range map[string]string{"jst_dev-test": "", "": "500", "../invalid": "400"} {
		notification.NtfyTopic = topic
		req, err := json.Marshal(notification)
		if err != nil {
			t.Fatal(err)
		}
		response, err := nc.Request(ntfy.SubjectNotification, req, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if code := response.Header.Get(micro.ErrorCodeHeader); code != want {
			t.Fatalf("got %q, want %q for %q", code, want, topic)
		}
	}
	// A user-targeted request cannot bypass saved settings by supplying a topic.
	notification.NtfyTopic = "jst_dev-test"
	data, err := json.Marshal(notification)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := nc.Request(api.SubjectUserNotification, data, time.Second)
	if err != nil || msg.Header.Get(micro.ErrorCodeHeader) != "400" {
		t.Fatal("explicit personal destination was not rejected", err)
	}
	if sent.Load() != 1 {
		t.Fatal("only the explicit site notification should have been delivered")
	}
}

func setup(t *testing.T, url string) *nats.Conn {
	t.Helper()
	s, err := ns.NewServer(&ns.Options{
		DontListen: true, JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	t.Cleanup(func() { s.Shutdown(); s.WaitForShutdown() })
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS startup")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(s))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	ctx, cancel := context.WithCancel(context.Background())
	service, err := ntfy.NewWithConfig(ctx, nc, jst_log.NewLogger("test-ntfy", jst_log.DefaultSubjects()), url, "site-token")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for !s.GlobalAccount().SubscriptionInterest(ntfy.SubjectNotification) {
		if time.Now().After(deadline) {
			t.Fatal("notification service not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return nc
}
