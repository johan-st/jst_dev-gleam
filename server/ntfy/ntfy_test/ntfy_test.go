package ntfy_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"jst_dev/server/internal/testnats"
	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
)

func TestNtfy(t *testing.T) {
	s, nc := testnats.Start(t)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/jst_dev-test" {
			t.Errorf("unexpected notification: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer endpoint.Close()
	service, err := ntfy.NewWithConfig(context.Background(), nc, jst_log.NewLogger("test-ntfy", jst_log.DefaultSubjects()), endpoint.URL, "")
	if err != nil {
		t.Fatalf("Failed to setup ntfy service: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	testnats.WaitForSubject(t, s, ntfy.SubjectNotification)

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

	req, err := json.Marshal(notification)
	if err != nil {
		t.Fatalf("Failed to marshal notification: %v", err)
	}
	response, err := nc.Request(ntfy.SubjectNotification, req, 5*time.Second)
	if err != nil {
		t.Fatalf("Failed to send notification: %v", err)
	}

	if string(response.Data) != "success" {
		t.Fatalf("unexpected notification response: %s", response.Data)
	}
}
