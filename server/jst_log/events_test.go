package jst_log

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
)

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
