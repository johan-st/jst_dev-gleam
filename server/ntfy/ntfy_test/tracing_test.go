package ntfy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/johan-st/phos"

	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/talk"
)

func TestNtfyTracing(t *testing.T) {
	t.Chdir(t.TempDir())
	traces := phos.NewInMemExportImporter()
	ctx, cancel := context.WithCancel(tracing.WithExporter(t.Context(), traces))
	defer cancel()
	log := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	nc, broker, err := talk.EmbeddedServer(ctx, talk.Conf{ServerName: "test-ntfy"}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Shutdown()
	defer nc.Close()
	log.Connect(nc)
	// Keep notifications local while exercising the real HTTP client.
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.URL.Path != "/jst_dev-test" || string(data) != "Test message" {
			t.Error("unexpected notification")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer sink.Close()
	service, err := ntfy.NewWithConfig(ctx, nc, log, sink.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- service.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !broker.GlobalAccount().SubscriptionInterest(ntfy.SubjectNotification) {
		if time.Now().After(deadline) {
			t.Fatal("notification service not ready")
		}
		time.Sleep(time.Millisecond)
	}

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

	req, err := json.Marshal(notification)
	if err != nil {
		t.Fatalf("Failed to marshal notification: %v", err)
	}
	response, err := tracing.Request(ctx, nc, ntfy.SubjectNotification, req, 5*time.Second)
	if err != nil {
		t.Fatalf("Failed to send notification: %v", err)
	}

	if string(response.Data) != "success" {
		t.Fatal("notification was not delivered")
	}
	deadline = time.Now().Add(time.Second)
	for len(traces.Spans()) < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	spans := traces.Spans()
	if len(spans) != 2 {
		t.Fatal("missing notification spans")
	}
	var handler phos.Snapshot
	for _, span := range spans {
		if span.Failed || span.Name != ntfy.SubjectNotification {
			t.Fatal("incorrect notification span")
		}
		if span.Kind == phos.Server {
			handler = span
		}
	}
	client, ok := spans[handler.ParentID]
	if !ok || client.Kind != phos.Client || client.TraceID != handler.TraceID {
		t.Fatal("expected a notification server span linked to its client")
	}
	raw, err := json.Marshal(spans)
	if err != nil || bytes.Contains(raw, []byte(notification.Message)) || bytes.Contains(raw, []byte(notification.NtfyTopic)) {
		t.Fatal("notification data in trace")
	}
}
