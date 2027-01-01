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
	if len(spans) != 2 || spans[0].Kind != phos.Consumer || spans[0].Failed ||
		spans[1].Kind != phos.Server || !spans[1].Failed {
		t.Fatalf("incorrect handling of a missing reply: %+v", spans)
	}
	for _, span := range spans {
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
	handler := ContextHandler(ctx, func(child context.Context, _ micro.Request) {
		calls++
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
	for _, field := range spans[0].Attrs {
		if field.Key == "jst.component" {
			t.Errorf("unknown caller leaked or inherited a component: %v", field)
		}
	}
}
