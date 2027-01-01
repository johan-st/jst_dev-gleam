package phos

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/johan-st/phos"
	"github.com/nats-io/nats.go"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos/api"
	"jst_dev/server/talk"
)

func TestDashboardStderrHidesPrivatePaths(t *testing.T) {
	var out bytes.Buffer
	writer := dashboardLog{slog.New(slog.NewJSONHandler(&out, nil))}
	for _, line := range []string{"start dashboard: invalid uri authority: /private/file.db", "private query string"} {
		n, err := writer.Write([]byte(line))
		if err != nil || n != len(line) {
			t.Fatal("incomplete diagnostic write")
		}
	}
	if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "invalid_database_path") || !strings.Contains(out.String(), "diagnostic") {
		t.Fatal("unclassified or unsafe diagnostic")
	}
}

func TestDashboardSpanIsScoped(t *testing.T) {
	ctx, span := sdk.NewSpan(t.Context(), "GET /api/url", sdk.WithKind(sdk.Server), sdk.WithAttrs(
		slog.Int("http.response.status_code", 200), slog.String("token", "private"),
		slog.String("service.namespace", "private"), slog.String("service.name", "private"),
		slog.String("jst.component", "private"),
		slog.String("service.version", "private"), slog.String("reason", "private"),
		slog.String("nats_failure", "private"), slog.String("access_failure", "private"),
		slog.String("http.request.method", "private"), slog.String("http.route", "/api/url/private"),
		slog.String("http.request.content_type", "application/json; private"), slog.String("account_id", "private"),
		slog.String("http.request.body.size", "42"), slog.Int("http.response.body.size", -1),
		slog.String("client.event", "private"), slog.String("client.hidden", "true"),
		slog.String("http.response.body", "private"), slog.Int("http.response.status_code", 500),
	))
	sdk.Event(ctx, "private")
	span.End()
	raw, err := json.Marshal(span.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	msg := nats.NewMsg(api.SpanPrefix + span.Snapshot().TraceID)
	msg.Data = raw
	msg.Header.Set(appHeader, "jst-dev")
	if _, ok := dashboardSpan(msg, "jst-dev-preview"); ok {
		t.Fatal("cross-application leak")
	}
	native, ok := dashboardSpan(msg, "jst-dev")
	if !ok || native.Name != "GET /api/url" || len(native.Attrs) != 1 || native.Attrs[0].Value != 200 {
		t.Fatalf("invalid projection: %+v", native)
	}
	out, err := json.Marshal(native)
	if err != nil || strings.Contains(string(out), "private") {
		t.Fatal("unexpected attribute or event exposed")
	}
	_, manual := sdk.NewSpan(t.Context(), "private")
	manual.End()
	msg.Subject = api.SpanPrefix + manual.Snapshot().TraceID
	msg.Data, _ = json.Marshal(manual.Snapshot())
	if _, ok := dashboardSpan(msg, "jst-dev"); ok {
		t.Fatal("manual span exposed")
	}
}

func TestDashboardNATSComponents(t *testing.T) {
	for _, tc := range []struct {
		kind      sdk.SpanKind
		component string
	}{
		{sdk.Client, "web"}, {sdk.Server, "hnefatafl"}, {sdk.Server, "shorturl"},
		{sdk.Client, "ntfy"}, {sdk.Server, "who"}, {sdk.Consumer, "ntfy"},
	} {
		_, span := sdk.NewSpan(t.Context(), "svc.game.hnefatafl.join", sdk.WithKind(tc.kind), sdk.WithAttrs(
			slog.String("service.version", "v123"), slog.String("service.namespace", "jst"),
			slog.String("service.name", tc.component), slog.String("service.name", "who"),
			slog.String("service.namespace", "other"), slog.String("actor", "member"),
			slog.String("account_id", "d13a8bb5-f378-4149-ad93-d4102108d99a"), slog.Int("http.response.status_code", 200),
		))
		span.End()
		msg := nats.NewMsg(api.SpanPrefix + span.Snapshot().TraceID)
		msg.Header.Set(appHeader, "test")
		msg.Data, _ = json.Marshal(span.Snapshot())
		got, ok := dashboardSpan(msg, "test")
		if !ok || got.Kind != int(tc.kind) || len(got.Attrs) != 3 ||
			got.Attrs[0] != (nativeAttr{"service.version", "string", "v123"}) ||
			got.Attrs[1] != (nativeAttr{"service.namespace", "string", "jst"}) ||
			got.Attrs[2] != (nativeAttr{"service.name", "string", tc.component}) {
			t.Errorf("%s %s projection: %+v", tc.kind, tc.component, got)
		}
	}
}

func TestDashboardLegacyServiceNames(t *testing.T) {
	legacy := slog.String("jst.component", "ntfy")
	standard := slog.String("service.name", "who")
	for _, tc := range []struct {
		attrs []slog.Attr
		want  string
	}{
		{[]slog.Attr{legacy}, "ntfy"},
		{[]slog.Attr{legacy, standard}, "who"},
		{[]slog.Attr{standard, legacy}, "who"},
		{[]slog.Attr{slog.String("service.namespace", "private"), slog.Int("service.name", 1), legacy}, "ntfy"},
	} {
		_, span := sdk.NewSpan(t.Context(), "ntfy.user.notification", sdk.WithKind(sdk.Consumer), sdk.WithAttrs(tc.attrs...))
		span.End()
		msg := nats.NewMsg(api.SpanPrefix + span.Snapshot().TraceID)
		msg.Header.Set(appHeader, "jst-dev-preview")
		msg.Data, _ = json.Marshal(span.Snapshot())
		got, ok := dashboardSpan(msg, "jst-dev-preview")
		if !ok || got.Kind != int(sdk.Consumer) || len(got.Attrs) != 2 ||
			got.Attrs[0] != (nativeAttr{"service.namespace", "string", "jst"}) ||
			got.Attrs[1] != (nativeAttr{"service.name", "string", tc.want}) {
			t.Errorf("service name for %v: %+v", tc.attrs, got)
		}
	}
}

func TestDashboardFailureClassifications(t *testing.T) {
	for _, key := range []string{"nats_failure", "access_failure"} {
		for _, code := range []string{"timeout", "no_responders", "service_rejected", "disconnected"} {
			raw, _ := json.Marshal(code)
			attr, ok := dashboardAttribute("POST /api/games/hnefatafl/{id}/join", key, raw)
			if !ok || attr != (nativeAttr{key, "string", code}) {
				t.Errorf("missing dashboard classification %s=%s", key, code)
			}
		}
	}
}

func TestDashboardUsesEmittingRelease(t *testing.T) {
	for _, kind := range []sdk.SpanKind{sdk.Client, sdk.Consumer, sdk.Server} {
		_, span := sdk.NewSpan(t.Context(), "POST /api/game/{id}/accept", sdk.WithKind(kind), sdk.WithAttrs(
			slog.String("service.version", "v12345"), slog.String("http.route", "/api/game/{id}/accept"),
			slog.String("reason", "private_game"), slog.String("account_id", "d13a8bb5-f378-4149-ad93-d4102108d99a"),
			slog.Int("game.invite_version", 5), slog.Bool("client.hidden", false),
		))
		span.End()
		msg := nats.NewMsg(api.SpanPrefix + span.Snapshot().TraceID)
		msg.Header.Set(appHeader, "test")
		msg.Data, _ = json.Marshal(span.Snapshot())
		projected, ok := dashboardSpan(msg, "test")
		if !ok || len(projected.Attrs) < 1 || projected.Attrs[0] != (nativeAttr{"service.version", "string", "v12345"}) {
			t.Fatalf("lost release on %v: %+v", kind, projected)
		}
		if kind == sdk.Server {
			if len(projected.Attrs) != 6 || projected.Attrs[5] != (nativeAttr{"client.hidden", "bool", false}) {
				t.Fatalf("missing typed request fields: %+v", projected)
			}
		} else if len(projected.Attrs) != 1 {
			t.Fatal("HTTP attributes forwarded on a NATS span")
		}
	}
}

// Exercise the exact executable built by the production Dockerfile on a
// private loopback port with no cloud credentials or external messaging.
func TestManagedDashboard(t *testing.T) {
	if os.Getenv("TEST_PHOS_CLI") != "1" {
		t.Skip("requires the packaged Phos executable")
	}
	t.Chdir(t.TempDir())
	log := jst_log.NewLogger("local-test", jst_log.DefaultSubjects())
	nc, broker, err := talk.EmbeddedServer(t.Context(), talk.Conf{ServerName: "dashboard-test"}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Shutdown()
	defer nc.Close()
	log.Connect(nc)
	svc, err := New(nc, log, "jst-dev")
	if err != nil {
		t.Fatal(err)
	}
	target, stop, err := svc.OpenDashboard(t.Context(), "managed")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	stopTracing, err := svc.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer stopTracing()
	const session = "/api/games/hnefatafl/session"
	const join = "/api/games/hnefatafl/{id}/join"
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+session, func(w http.ResponseWriter, r *http.Request) {
		api.HTTPAttrs(r.Context(), slog.String("session.action", "issued"), slog.String("actor", "anonymous"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST "+join, func(w http.ResponseWriter, r *http.Request) {
		api.HTTPAttrs(r.Context(), slog.String("nats_failure", "no_responders"), slog.String("access_failure", "timeout"))
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	h := api.HTTP(api.WithExporter(t.Context(), svc), mux, mux)
	request := func(path string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", path+"?token=private", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		h.ServeHTTP(w, r)
		return target.String() + "/dashboard/trace?trace_id=" + w.Header().Get("X-Trace-Id")
	}
	checkDashboardSpan(t, request(session), session, "HTTP 204", map[string]string{
		"http.response.status_code": "204", "session.action": "issued", "actor": "anonymous",
	})
	// Phos summarizes failed roots as "error" and keeps the status in the attributes.
	checkDashboardSpan(t, request("/api/games/hnefatafl/ABCD2345/join"), join, "error", map[string]string{
		"http.response.status_code": "503", "nats_failure": "no_responders", "access_failure": "timeout",
	})
}

func checkDashboardSpan(t *testing.T, url, route, root string, want map[string]string) {
	t.Helper()
	want["service.version"] = jst_log.Version()
	want["service.namespace"] = "jst"
	want["service.name"] = "web"
	want["http.request.method"] = "POST"
	want["http.route"] = route
	want["http.request.content_type"] = "application/json"
	want["http.request.body.size"] = "2"
	want["http.response.body.size"] = "0"
	client := http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			var v struct {
				Summary struct {
					Name, Service string
					Namespace     string `json:"service_namespace"`
					Root          string `json:"root_status"`
				}
				Spans []struct{ Attrs []struct{ Key, Value string } }
			}
			err = json.NewDecoder(resp.Body).Decode(&v)
			resp.Body.Close()
			if err == nil && v.Summary.Name == "POST "+route && len(v.Spans) == 1 {
				if v.Summary.Namespace != "jst" || v.Summary.Service != "web" {
					t.Errorf("dashboard service = %s.%s, want jst.web", v.Summary.Namespace, v.Summary.Service)
				}
				if v.Summary.Root != root {
					t.Errorf("dashboard root = %q, want %q", v.Summary.Root, root)
				}
				fields := map[string]string{}
				for _, field := range v.Spans[0].Attrs {
					fields[field.Key] = field.Value
				}
				for key, value := range want {
					if fields[key] != value {
						t.Errorf("dashboard %s = %q, want %q", key, fields[key], value)
					}
				}
				t.Logf("dashboard span: %v", fields)
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("native dashboard never returned the test trace")
}
