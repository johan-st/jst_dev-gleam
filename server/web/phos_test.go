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
	sdk "github.com/johan-st/phos"
	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/urlShort"
	links "jst_dev/server/urlShort/api"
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
	app, err := New(ctx, nc, "test", logs, nil, urls, false, 0, "0", nil, Management{})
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
		subject := "svc.shorturl.urls." + tc.op
		got := map[string]span{}
		var handler span
		for range 3 {
			m, err := sub.NextMsg(2 * time.Second)
			if err != nil {
				t.Fatalf("incomplete trace %v: %v", got, err)
			}
			var s span
			if err := json.Unmarshal(m.Data, &s); err != nil {
				t.Fatal(err)
			}
			if m.Header.Get("Jst-Phos-App") != "test" || m.Subject != tracing.SpanPrefix+id || s.TraceID != id || bytes.Contains(m.Data, []byte("private")) {
				t.Fatalf("incorrect trace or private data: %s", m.Data)
			}
			got[s.ID] = s
			if s.Kind == "server" && s.Name == subject {
				handler = s
			}
		}
		client := got[handler.ParentID]
		root := got[client.ParentID]
		if len(got) != 3 || root.Name != tc.pattern || root.Kind != "server" || client.Name != subject || client.Kind != "client" {
			t.Fatalf("broken trace chain: %+v", got)
		}
		attrs := map[string]any{}
		for _, s := range got {
			fields := map[string]any{}
			for _, a := range s.Attrs {
				fields[a.Key] = a.Value
			}
			component := "web"
			if s.ID == handler.ID {
				component = "shorturl"
			}
			if fields["service.version"] != jst_log.Version() || fields["service.namespace"] != "jst" ||
				fields["service.name"] != component || fields["jst.component"] != nil {
				t.Fatalf("wrong service identity on %s %s: %+v", s.Kind, s.Name, fields)
			}
			if s.ID == root.ID {
				attrs = fields
			} else if len(s.Attrs) != 3 {
				t.Fatalf("unexpected NATS attributes: %+v", fields)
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
			if id != traceID || root.ParentID != parentID || root.Failed || client.Failed || handler.Failed {
				t.Fatalf("unexpected success trace: %+v", got)
			}
		} else if id == traceID || root.ParentID != "" || !client.Failed || !handler.Failed {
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

func TestPhosComponentChains(t *testing.T) {
	traces := sdk.NewInMemExportImporter()
	site, _, _ := accessSiteWithContext(t, tracing.WithExporter(t.Context(), traces))
	type hop struct {
		kind            sdk.SpanKind
		component, name string
	}
	check := func(w *httptest.ResponseRecorder, want ...hop) []sdk.Snapshot {
		t.Helper()
		id := w.Header().Get("X-Trace-Id")
		// A reply can arrive just before the responder finishes exporting.
		deadline := time.Now().Add(2 * time.Second)
		byParent := map[string]sdk.Snapshot{}
		for {
			for _, s := range traces.Spans() {
				if s.TraceID == id {
					if other, ok := byParent[s.ParentID]; ok && other.ID != s.ID {
						t.Fatalf("unexpected siblings %q and %q", other.Name, s.Name)
					}
					byParent[s.ParentID] = s
				}
			}
			if len(byParent) >= len(want) || time.Now().After(deadline) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if len(byParent) != len(want) {
			t.Fatalf("%s: got %d spans in one trace, want %d", want[0].name, len(byParent), len(want))
		}
		var chain []sdk.Snapshot
		parent := ""
		for _, step := range want {
			s := byParent[parent]
			fields := map[string]string{}
			for _, a := range s.Attrs {
				fields[a.Key] = a.Value.String()
			}
			if s.Name != step.name || s.Kind != step.kind || fields["service.namespace"] != "jst" ||
				fields["service.name"] != step.component || fields["service.version"] != jst_log.Version() {
				t.Errorf("got %s %s.%s %s, want %s jst.%s %s", s.Kind, fields["service.namespace"], fields["service.name"], s.Name, step.kind, step.component, step.name)
			}
			chain = append(chain, s)
			parent = s.ID
		}
		return chain
	}

	request, login := testBrowser(t, site)
	// A legacy record can fit the bucket until the count update adds
	// concurrency headers. Only the consumer should report that failure.
	js, err := jetstream.New(site.nc)
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.KeyValue(t.Context(), "url_short")
	if err != nil {
		t.Fatal(err)
	}
	legacy := urlShort.ShortUrlRepoValue{ShortUrl: links.ShortUrl{
		ID: "legacy", ShortCode: "legacy", TargetURL: "https://private.example/", IsActive: true,
	}}
	legacy.TargetURL += strings.Repeat("x", urlShort.MaxRecordBytes-24-len(legacy.Bytes()))
	if _, err := kv.Put(t.Context(), legacy.ID, legacy.Bytes()); err != nil {
		t.Fatal(err)
	}
	// A subsequent committed create waits for the directory to include both links.
	request("POST", "/api/url", nil, `{"shortCode":"trace","targetUrl":"https://private.example"}`, 201)
	for code, wantFailure := range map[string]bool{"trace": false, "legacy": true} {
		chain := check(request("GET", "/u/"+code, nil, "", 302),
			hop{sdk.Server, "web", "GET /u/{shortCode}"},
			hop{sdk.Consumer, "shorturl", "svc.shorturl.urls.access"},
		)
		if chain[0].Failed || chain[1].Failed != wantFailure {
			t.Errorf("%s: redirect failed=%v, count failed=%v, want false and %v", code, chain[0].Failed, chain[1].Failed, wantFailure)
		}
	}

	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	host := guest(t, srv)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders","mode":"link"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	invite := readGame(t, host.connect(t, room.ID)).Invite
	request("POST", gamePath+"session", nil, "{}", 204)
	join := request("POST", gamePath+room.ID+"/join", nil, `{"token":"`+invite+`"}`, 200)
	check(join,
		hop{sdk.Server, "web", "POST /api/games/hnefatafl/{id}/join"},
		hop{sdk.Client, "web", "svc.game.hnefatafl.join"},
		hop{sdk.Server, "hnefatafl", "svc.game.hnefatafl.join"},
	)

	startNotificationService(t, site)
	cookie, id := login("johan-st")
	// With notifications disabled, the lookup succeeds and the send returns 409.
	send := request("POST", "/api/users/"+id+"/notifications/test", cookie, "{}", 409)
	check(send,
		hop{sdk.Server, "web", "POST /api/users/{id}/notifications/test"},
		hop{sdk.Client, "web", "ntfy.user.notification"},
		hop{sdk.Server, "ntfy", "ntfy.user.notification"},
		hop{sdk.Client, "ntfy", "svc.who.users.notifications"},
		hop{sdk.Server, "who", "svc.who.users.notifications"},
	)
}
