package jst_log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"jst_dev/server/internal/testbroker"
)

func TestDeployVersion(t *testing.T) {
	image := "registry.fly.io/private@sha256:" + strings.Repeat("abcd", 16)
	for _, tt := range []struct{ tag, image, app, want string }{
		{"v123", image, "site", "v123"},
		{"", image, "preview", "sha256:abcdabcdabcd"},
		{"", "", "", "development"},
		{"", "", "site", "unknown"},
		{"v123\nprivate", "private", "site", "unknown"},
	} {
		if got := deployVersion(tt.tag, tt.image, tt.app); got != tt.want || !ValidVersion(got) {
			t.Errorf("version = %q, want %q", got, tt.want)
		}
	}
}

func TestVersionOnStructuredAndForwardedEvents(t *testing.T) {
	var out bytes.Buffer
	eventLogger(&out).With("actor", "guest").Info("http_request")
	var event map[string]any
	if err := json.Unmarshal(out.Bytes(), &event); err != nil || event["deploy_version"] != Version() || !ValidVersion(Version()) {
		t.Fatal("structured log is missing the release")
	}
	nc := testbroker.Start(t)()
	sub, err := nc.SubscribeSync("log.test.*")
	if err != nil {
		t.Fatal(err)
	}
	logger := NewLogger("test", DefaultSubjects())
	child := logger.WithBreadcrumb("handler")
	child.Info("queued")
	logger.Connect(nc)
	child.Warn("live")
	for _, want := range []string{"queued", "live"} {
		m, err := sub.NextMsg(time.Second)
		if err != nil || string(m.Data) != want || m.Header.Get("deploy_version") != Version() {
			t.Fatalf("missing release on %s message: %v", want, err)
		}
		m.Header.Set("deploy_version", "v456")
		if line := logLine("info", m); line != "info [handler] deploy_version=v456 "+want+"\n" {
			t.Fatalf("lost publisher version: %s", line)
		}
		for _, invalid := range []string{"", "v456\nprivate"} {
			m.Header.Set("deploy_version", invalid)
			if line := logLine("info", m); line != "info [handler] deploy_version=unknown "+want+"\n" {
				t.Fatal("invalid or missing publisher version trusted")
			}
		}
	}
}

func TestSafeLogErrorsNeverRenderTransportText(t *testing.T) {
	const secret = "private-user@example.test"
	for _, test := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "timeout"},
		{context.Canceled, "canceled"},
		{nats.ErrNoResponders, "no_responders"},
		{nats.ErrDisconnected, "disconnected"},
		{&json.UnmarshalTypeError{Value: secret}, "invalid_type"},
		{&url.Error{Op: "Post", URL: "https://ntfy.sh/" + secret, Err: errors.New(secret)}, "*errors.errorString"},
	} {
		err := fmt.Errorf("payload %s: %w", secret, test.err)
		if got := ErrorCode(err); got != test.want {
			t.Fatalf("got %q, want %q", got, test.want)
		}
		logger := NewLogger("test", DefaultSubjects())
		args := []any{err, 50}
		logger.Error("publish failed: %v at %d%%", args...)
		if args[0] != err {
			t.Fatal("logger mutated caller arguments")
		}
		if len(logger.queue) != 1 || strings.Contains(logger.queue[0].msg, secret) || logger.queue[0].msg != "publish failed: "+test.want+" at 50%" {
			t.Fatal("unsafe or malformed queued event")
		}
	}
}
