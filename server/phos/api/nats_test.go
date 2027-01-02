package api

import (
	"context"
	"testing"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go/micro"
)

type testDelivery struct {
	micro.Request
	reply, parent string
}

func (r testDelivery) Subject() string { return "ntfy.user.notification" }
func (r testDelivery) Reply() string   { return r.reply }
func (r testDelivery) Headers() micro.Headers {
	return micro.Headers{
		phos.TraceParentHeader: {r.parent},
		"service.namespace":    {"other"},
		"service.name":         {"web"},
		"jst.component":        {"who"},
	}
}

func TestNATSReplyAndOneWayDelivery(t *testing.T) {
	const parent = "00-0123456789abcdef0123456789abcdef-1234567890abcdef-01"
	var spans recorder
	ctx := WithComponent(WithExporter(t.Context(), &spans), "ntfy")
	handler := ContextHandler(ctx, func(child context.Context, req micro.Request) {
		if child != Context(req) || component(child) != "ntfy" {
			t.Error("handler did not receive the local service context")
		}
		// Deliberately return without replying.
	})
	handler.Handle(testDelivery{parent: parent})
	handler.Handle(testDelivery{parent: parent, reply: "_INBOX.example"})
	Handler(ctx, micro.HandlerFunc(MarkDeliveryFailed)).Handle(testDelivery{parent: parent})
	if len(spans) != 3 || spans[0].Kind != phos.Consumer || spans[0].Failed ||
		spans[1].Kind != phos.Server || !spans[1].Failed ||
		spans[2].Kind != phos.Consumer || !spans[2].Failed {
		t.Fatalf("incorrect delivery outcomes: %+v", spans)
	}
	for _, span := range spans {
		checkService(t, span, "ntfy")
		if span.ParentID != "1234567890abcdef" || span.TraceID != "0123456789abcdef0123456789abcdef" {
			t.Fatal("lost the remote parent")
		}
	}
}

func TestNATSUntracedContext(t *testing.T) {
	var spans recorder
	ctx, cancel := context.WithCancel(WithComponent(WithExporter(t.Context(), &spans), "who"))
	cancel()
	calls := 0
	handler := ContextHandler(ctx, func(child context.Context, req micro.Request) {
		calls++
		MarkDeliveryFailed(req)
		if child != ctx || child.Err() != context.Canceled {
			t.Error("untraced message lost the service context")
		}
	})
	handler.Handle(testDelivery{})
	handler.Handle(testDelivery{parent: "private"})
	if calls != 2 || len(spans) != 0 {
		t.Fatal("missing or invalid parent must leave delivery untraced")
	}
}

func TestUnknownComponentIsOmitted(t *testing.T) {
	var spans recorder
	ctx := WithComponent(WithExporter(t.Context(), &spans), "web")
	_, span := newSpan(WithComponent(ctx, "private"), "svc.who.auth.login", phos.Client)
	span.End()
	checkService(t, spans[0], "")
}
