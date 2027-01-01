package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/urlShort"
)

func TestPhosHTTPToNATS(t *testing.T) {
	t.Setenv("FLY_REGION", "local")
	broker, err := ns.NewServer(&ns.Options{DontListen: true, JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true})
	if err != nil {
		t.Fatal(err)
	}
	go broker.Start()
	defer broker.Shutdown()
	if !broker.ReadyForConnections(3 * time.Second) {
		t.Fatal("NATS startup timeout")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(broker))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	logs := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	logs.Connect(nc)
	traceNC, err := nc.Opts.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer traceNC.Close()
	svc, err := phos.New(traceNC, logs, "test")
	if err != nil {
		t.Fatal(err)
	}
	stop, err := svc.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	ctx, cancel := context.WithCancel(tracing.WithExporter(t.Context(), svc))
	defer cancel()
	urls, err := urlShort.New(ctx, &urlShort.Conf{NatsConn: nc, Logger: logs})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- urls.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !broker.GlobalAccount().SubscriptionInterest("svc.shorturl.urls.list") {
		if time.Now().After(deadline) {
			t.Fatal("service not ready")
		}
		time.Sleep(time.Millisecond)
	}
	app, err := New(ctx, nc, "test", logs, nil, false, 0, "0", nil, Management{})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := nc.SubscribeSync(tracing.SpanPrefix + "*")
	if err != nil {
		t.Fatal(err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	const traceID = "0123456789abcdef0123456789abcdef"
	const parentID = "1234567890abcdef"
	for _, tc := range []struct {
		path, header, pattern, op string
		status                    int
	}{
		{"/api/url", "00-" + traceID + "-" + parentID + "-01", "POST /api/url", "create", 201},
		{"/api/url/private", "private", "GET /api/url/{id}", "get", 404},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.op == "create" {
			r = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"shortCode":"trace","targetUrl":"https://private.example"}`))
		}
		r.Header.Set("traceparent", tc.header)
		r.Header.Set("tracestate", "vendor=private")
		r.Header.Set("Cookie", "token=private")
		r.Header.Set("Authorization", "Bearer private")
		app.handler.ServeHTTP(w, r)
		id := w.Header().Get("X-Trace-Id")
		if w.Code != tc.status || len(id) != 32 {
			t.Fatalf("%s: status=%d id=%q", tc.path, w.Code, id)
		}
		type span struct {
			Name, ID, Kind string
			ParentID       string `json:"parent_id"`
			TraceID        string `json:"trace_id"`
			Failed         bool
			Attrs          []struct {
				Key   string
				Value any
			}
		}
		got := map[string]span{}
		for range 3 {
			m, err := sub.NextMsg(2 * time.Second)
			if err != nil {
				t.Fatalf("incomplete trace %v: %v", got, err)
			}
			var s span
			if err := json.Unmarshal(m.Data, &s); err != nil {
				t.Fatal(err)
			}
			if m.Subject != tracing.SpanPrefix+id || s.TraceID != id || bytes.Contains(m.Data, []byte("private")) {
				t.Fatalf("incorrect trace or private data: %s", m.Data)
			}
			got[s.Kind] = s
		}
		root, client, consumer := got["server"], got["client"], got["consumer"]
		subject := "svc.shorturl.urls." + tc.op
		if root.Name != tc.pattern || client.Name != subject || consumer.Name != subject || root.ID != client.ParentID || client.ID != consumer.ParentID {
			t.Fatalf("broken trace chain: %+v", got)
		}
		attrs := map[string]any{}
		for kind, s := range got {
			fields := map[string]any{}
			for _, a := range s.Attrs {
				fields[a.Key] = a.Value
			}
			if fields["service.version"] != jst_log.Version() {
				t.Fatalf("missing release on %s span: %+v", kind, fields)
			}
			if kind == "server" {
				attrs = fields
			}
		}
		_, route, _ := strings.Cut(tc.pattern, " ")
		for key, want := range map[string]any{
			"http.request.method": r.Method, "http.route": route, "http.response.status_code": float64(tc.status),
			"http.request.body.size": float64(r.ContentLength), "http.response.body.size": float64(w.Body.Len()),
			"actor": "anonymous", "account_id": nil, "nats_calls": 1.0, "network.protocol.version": "1.1",
		} {
			if attrs[key] != want {
				t.Errorf("%s = %v, want %v", key, attrs[key], want)
			}
		}
		if tc.status == 201 {
			if id != traceID || root.ParentID != parentID || root.Failed || client.Failed || consumer.Failed {
				t.Fatalf("unexpected success trace: %+v", got)
			}
		} else if id == traceID || root.ParentID != "" || !client.Failed || !consumer.Failed {
			t.Fatalf("unexpected failed trace: %+v", got)
		}
	}

	host := httptest.NewServer(app.handler)
	defer host.Close()
	socket, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(host.URL, "http")+"/ws", http.Header{"Origin": {host.URL}})
	if err != nil {
		t.Fatalf("websocket upgrade: %v", err)
	}
	socket.Close()
}
