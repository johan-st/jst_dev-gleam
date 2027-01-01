package phos_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos"
	phosAPI "jst_dev/server/phos/api"
)

func testBus(t *testing.T) (*nats.Conn, *jst_log.Logger) {
	t.Helper()
	ns, err := server.NewServer(&server.Options{
		DontListen: true, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	t.Cleanup(ns.Shutdown)
	if !ns.ReadyForConnections(3 * time.Second) {
		t.Fatal("NATS startup timeout")
	}
	nc, err := nats.Connect(ns.ClientURL(), nats.InProcessServer(ns))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	log := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	log.Connect(nc)
	return nc, log
}

func call(t *testing.T, nc *nats.Conn, subject string, body any, wantCode string) []byte {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := nc.Request(subject, b, 2*time.Second)
	if err != nil {
		t.Fatalf("%s: %v", subject, err)
	}
	if code := msg.Header.Get(micro.ErrorCodeHeader); code != wantCode {
		t.Fatalf("%s: got code %q, want %q (%s)", subject, code, wantCode, msg.Header.Get(micro.ErrorHeader))
	}
	return msg.Data
}

func TestPhosOverNATS(t *testing.T) {
	nc, log := testBus(t)
	svc, err := tracing.New(nc, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	stop, err := svc.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	start := func(name, parent string) phosAPI.StartResponse {
		t.Helper()
		var result phosAPI.StartResponse
		body := call(t, nc, phosAPI.StartSubject, phosAPI.StartRequest{Name: name, Traceparent: parent, Attrs: map[string]string{"service.version": "spoofed"}}, "")
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	root := start("root", "")
	parent, err := phos.ParseTraceParent(root.Traceparent)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := nc.SubscribeSync(phosAPI.SpanPrefix + parent.TraceID)
	if err != nil {
		t.Fatal(err)
	}
	child := start("child", root.Traceparent)
	end := phosAPI.EndRequest{Traceparent: child.Traceparent, Error: "test failure"}
	reply := call(t, nc, child.EndSubject, end, "")
	msg, err := sub.NextMsg(time.Second)
	if err != nil || !bytes.Equal(msg.Data, reply) {
		t.Fatalf("missing or inconsistent export: %v", err)
	}
	var span struct {
		ParentID string `json:"parent_id"`
		TraceID  string `json:"trace_id"`
		Failed   bool
		Name     string
		Attrs    []struct{ Key, Value string }
	}
	if err := json.Unmarshal(reply, &span); err != nil || !span.Failed || span.Name != "child" ||
		span.ParentID != parent.Parent || span.TraceID != parent.TraceID {
		t.Fatalf("unexpected child: %s (%v)", reply, err)
	}
	if len(span.Attrs) != 1 || span.Attrs[0].Key != "service.version" || span.Attrs[0].Value != jst_log.Version() {
		t.Fatal("manual span version missing or overridden")
	}
	call(t, nc, child.EndSubject, end, "404")
	call(t, nc, phosAPI.StartSubject, phosAPI.StartRequest{Name: "bad", Traceparent: "invalid"}, "400")
	call(t, nc, root.EndSubject, phosAPI.EndRequest{Traceparent: root.Traceparent}, "")
	if msg, err := sub.NextMsg(time.Second); err != nil || !bytes.Contains(msg.Data, []byte(`"failed":false`)) {
		t.Fatalf("missing successful root: %v", err)
	}
	start("abandoned", root.Traceparent)
	stop()
	stop = nil
	if msg, err := sub.NextMsg(time.Second); err != nil || !bytes.Contains(msg.Data, []byte("tracing service stopped")) {
		t.Fatalf("abandoned span not closed: %v", err)
	}
}
