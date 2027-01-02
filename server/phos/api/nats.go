package api

import (
	"context"
	"errors"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"
)

type observerKey struct{}

// ObserveRequests measures gateway calls even when the Phos exporter is off.
// Only fixed service subjects, timings and failure flags reach the observer.
func ObserveRequests(ctx context.Context, observe func(string, time.Duration, error, bool)) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

func observe(ctx context.Context, subject string) func(*nats.Msg, error) {
	record, _ := ctx.Value(observerKey{}).(func(string, time.Duration, error, bool))
	if record == nil {
		return nil
	}
	start := time.Now()
	return func(reply *nats.Msg, err error) {
		record(subject, time.Since(start), err, reply != nil && reply.Header.Get(micro.ErrorCodeHeader) != "")
	}
}

// Publish passes the current trace to a one-way consumer without waiting for a reply.
func Publish(ctx context.Context, nc *nats.Conn, subject string, data []byte) error {
	if exporter(ctx) == nil {
		return nc.Publish(subject, data)
	}
	msg := nats.NewMsg(subject)
	msg.Data = data
	msg.Header.Set(phos.TraceParentHeader, traceparent(ctx))
	return nc.PublishMsg(msg)
}

// Request propagates the trace on an existing request with a fixed timeout.
// Subjects passed to tracing must be service constants, never resource IDs.
func Request(ctx context.Context, nc *nats.Conn, subject string, data []byte, timeout time.Duration) (reply *nats.Msg, err error) {
	if record := observe(ctx, subject); record != nil {
		defer func() { record(reply, err) }()
	}
	if exporter(ctx) == nil {
		return nc.Request(subject, data, timeout)
	}
	return request(ctx, subject, data, func(msg *nats.Msg) (*nats.Msg, error) {
		return nc.RequestMsg(msg, timeout)
	})
}

// RequestWithContext preserves the caller's cancellation and deadline.
func RequestWithContext(ctx context.Context, nc *nats.Conn, subject string, data []byte) (reply *nats.Msg, err error) {
	if record := observe(ctx, subject); record != nil {
		defer func() { record(reply, err) }()
	}
	if exporter(ctx) == nil {
		return nc.RequestWithContext(ctx, subject, data)
	}
	return request(ctx, subject, data, func(msg *nats.Msg) (*nats.Msg, error) {
		return nc.RequestMsgWithContext(ctx, msg)
	})
}

func request(ctx context.Context, subject string, data []byte, send func(*nats.Msg) (*nats.Msg, error)) (*nats.Msg, error) {
	ctx, span := newSpan(ctx, subject, phos.Client)
	msg := nats.NewMsg(subject)
	msg.Data = data
	msg.Header.Set(phos.TraceParentHeader, traceparent(ctx))
	reply, err := send(msg)
	finish(span, err != nil || reply.Header.Get(micro.ErrorCodeHeader) != "")
	return reply, err
}

func finish(span *phos.Span, failed bool) {
	if failed {
		span.Fail(errors.New("NATS request failed"))
	} else {
		span.End()
	}
}

// Handler continues a trace on a fixed service endpoint.
func Handler(ctx context.Context, next micro.Handler) micro.Handler {
	if exporter(ctx) == nil {
		return next
	}
	return ContextHandler(ctx, func(_ context.Context, req micro.Request) { next.Handle(req) })
}

// ContextHandler passes the receiving span to downstream calls, retaining the
// service's cancellation and deadline even when the incoming message is untraced.
func ContextHandler(ctx context.Context, next func(context.Context, micro.Request)) micro.Handler {
	if exporter(ctx) == nil {
		return micro.ContextHandler(ctx, next)
	}
	return micro.HandlerFunc(func(req micro.Request) {
		parent := req.Headers().Get(phos.TraceParentHeader)
		if !validParent(parent) {
			next(ctx, req)
			return
		}
		// A request needs a successful reply. A one-way delivery succeeds on
		// normal return unless the consumer explicitly rejects it.
		kind := phos.Server
		if req.Reply() == "" {
			kind = phos.Consumer
		}
		child, span := newSpan(remote(ctx, parent), req.Subject(), kind)
		traced := &tracedRequest{Request: req, ctx: child, success: kind == phos.Consumer}
		completed := false
		defer func() { finish(span, !completed || !traced.success) }()
		next(child, traced)
		completed = true
	})
}

// MarkDeliveryFailed flags a rejected one-way delivery without sending a
// reply or exposing service error details in the trace.
func MarkDeliveryFailed(req micro.Request) {
	if traced, ok := req.(*tracedRequest); ok {
		traced.success = false
	}
}

type tracedRequest struct {
	micro.Request
	ctx     context.Context
	success bool
}

func (r *tracedRequest) Respond(data []byte, opts ...micro.RespondOpt) error {
	err := r.Request.Respond(data, opts...)
	r.success = err == nil
	return err
}

func (r *tracedRequest) RespondJSON(data any, opts ...micro.RespondOpt) error {
	err := r.Request.RespondJSON(data, opts...)
	r.success = err == nil
	return err
}

// Context carries the service's span to downstream NATS requests.
func Context(req micro.Request) context.Context {
	if traced, ok := req.(*tracedRequest); ok {
		return traced.ctx
	}
	return context.Background()
}
