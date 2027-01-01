package jst_log

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"

	"github.com/nats-io/nats.go"
)

// Events writes each structured event on the originating machine only.
// The shared NATS log subjects would print it once on every running machine.
var Events = eventLogger(os.Stdout)

func eventLogger(out io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(out, nil)).With(
		"app", os.Getenv("FLY_APP_NAME"), "region", os.Getenv("FLY_REGION"), "machine", os.Getenv("FLY_MACHINE_ID"),
		"deploy_version", Version(),
	)
}

// ErrorCode classifies failures without formatting text supplied by a client,
// remote service or transport. Error strings can contain credentials and URLs.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, nats.ErrTimeout):
		return "timeout"
	case errors.Is(err, nats.ErrNoResponders):
		return "no_responders"
	case errors.Is(err, nats.ErrDisconnected), errors.Is(err, nats.ErrConnectionClosed):
		return "disconnected"
	case errors.Is(err, nats.ErrSlowConsumer):
		return "slow_consumer"
	case errors.Is(err, nats.ErrMaxPayload):
		return "payload_too_large"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	case errors.Is(err, net.ErrClosed):
		return "closed"
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return "timeout"
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "invalid_json"
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return "invalid_type"
	}
	for errors.Unwrap(err) != nil {
		err = errors.Unwrap(err)
	}
	return fmt.Sprintf("%T", err)
}
