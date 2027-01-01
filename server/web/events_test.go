package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go"

	rights "jst_dev/server/access/api"
	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
)

type requestSpan struct{ phos.Snapshot }

func (s *requestSpan) Export(span phos.Snapshot) {
	if span.Kind == phos.Server && strings.Contains(span.Name, " ") {
		s.Snapshot = span
	}
}

func (s *requestSpan) check(t *testing.T, data string, want map[string]any) {
	t.Helper()
	var event map[string]any
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		t.Fatal(err)
	}
	fields := map[string]any{}
	for _, field := range s.Attrs {
		fields[field.Key] = field.Value.Any()
	}
	if fields["service.namespace"] != "jst" || fields["service.name"] != "web" ||
		event["service.namespace"] != nil || event["service.name"] != nil {
		t.Error("service identity should be limited to the trace")
	}
	if fields["service.version"] != jst_log.Version() || s.TraceID == "" || s.TraceID != event["trace_id"] ||
		fields["request_id"] == nil || fields["request_id"] != event["request_id"] {
		t.Fatal("span missing release or request correlation")
	}
	for key, value := range want {
		if fields[key] != value {
			t.Errorf("span %s = %v, want %v", key, fields[key], value)
		}
	}
	raw, err := json.Marshal(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private", "johan-st", samplePassword, "192.0.2.1", "secret@example.test", "ABCD2345"} {
		if strings.Contains(strings.ReplaceAll(string(raw), "private_game", ""), secret) {
			t.Fatalf("span leaked protected test field %q", secret)
		}
	}
}

func loggedHandler(mux *http.ServeMux, output *bytes.Buffer) http.Handler {
	return requestEvents(slog.New(slog.NewJSONHandler(output, nil)), mux, mux)
}

func readEvent(t *testing.T, data string, want map[string]any) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("expected one JSON event: %v", err)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("field %s: got %v, want %v", key, got[key], value)
		}
	}
	if got["request_id"] == nil || got["duration_ms"] == nil {
		t.Fatal("missing timing or request correlation")
	}
	for _, private := range []string{"private", "johan-st", samplePassword, "192.0.2.1", "secret@example.test", "ABCD2345"} {
		if strings.Contains(strings.ReplaceAll(data, "private_game", ""), private) {
			t.Fatalf("log leaked protected test field %q", private)
		}
	}
}

func TestRequestEventsUseVerifiedAccountAndRegisteredRoute(t *testing.T) {
	site, _, secret := accessSite(t)
	var out bytes.Buffer
	var span requestSpan
	site.handler = tracing.HTTP(tracing.WithExporter(t.Context(), &span), site.mux, authJwt(secret, loggedHandler(site.mux, &out)))
	request, login := testBrowser(t, site)
	cookie, id := login("johan-st")
	// Retain the size of the complete request, without any individual credential fields.
	size := len(`{"username":"johan-st","password":"` + samplePassword + `"}`)
	span.check(t, out.String(), map[string]any{
		"account_id": id, "outcome": "ok", "http.request.body.size": int64(size),
	})
	readEvent(t, out.String(), map[string]any{
		"msg": "http_request", "status": 200.0, "route": "/api/auth", "account_id": id,
		"nats_calls": 1.0, "slowest_service": "svc.who.auth.login", "request_bytes": float64(size),
	})
	out.Reset()
	attempt := uuid.NewString()
	r := httptest.NewRequest("POST", gamePath+"ABCD2345/accept?private=secret@example.test", strings.NewReader(`{"invite_version":1}`))
	r.AddCookie(cookie)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Jst-Attempt", attempt)
	r.Header.Set("X-Account-ID", "private-fake")
	r.Header.Set("User-Agent", "private-browser")
	r.Header.Set("Authorization", "Bearer private")
	r.Header.Set("Referer", "https://private.example/")
	w := httptest.NewRecorder()
	site.handler.ServeHTTP(w, r)
	span.check(t, out.String(), map[string]any{
		"http.route": gamePath + "{id}/accept", "actor": "member", "account_id": id, "attempt": attempt,
		"access_checks": int64(1), "nats_calls": int64(1), "game.invite_version": int64(1),
		"reason": "private_game", "outcome": "rejected", "http.response.status_code": int64(403), "error.type": nil,
	})
	readEvent(t, out.String(), map[string]any{"route": gamePath + "{id}/accept", "attempt": attempt, "actor": "member", "account_id": id, "access_checks": 1.0, "nats_calls": 1.0, "slowest_service": "svc.game.hnefatafl.join", "status": 403.0, "reason": "private_game"})
	if strings.Contains(out.String(), cookie.Value) {
		t.Fatal("session cookie in log")
	}
	out.Reset()
	request("POST", "/api/auth", nil, `{"username":"private","password":"private"}`, 401)
	span.check(t, out.String(), map[string]any{"account_id": nil, "reason": "invalid_credentials"})
	readEvent(t, out.String(), map[string]any{"status": 401.0, "reason": "invalid_credentials", "account_id": nil, "nats_errors": 1.0})
	out.Reset()
	request("POST", "/join/accept", nil, "token=private&username=private&email=secret@example.test", 400)
	span.check(t, out.String(), map[string]any{"account_id": nil, "reason": "token_unknown"})
	readEvent(t, out.String(), map[string]any{"status": 400.0, "reason": "token_unknown"})
	if !strings.Contains(out.String(), `"ref":"`) {
		t.Fatal("missing support reference")
	}
}

func TestHTTPFailureClassificationsReachLogsAndSpans(t *testing.T) {
	for _, tt := range []struct {
		name                 string
		callErr, accessErr   error
		rejected             bool
		natsCode, accessCode any
	}{
		{"missing service", nats.ErrNoResponders, nil, false, "no_responders", nil},
		{"slow service", nats.ErrTimeout, nil, false, "timeout", nil},
		{"service rejection", nil, nil, true, "service_rejected", nil},
		{"authorization timeout", nil, context.DeadlineExceeded, false, nil, "timeout"},
		{"denied", nil, rights.ErrDenied, false, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST "+gamePath+"{id}/join", func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				accessTiming(ctx, time.Now(), tt.accessErr)
				if tt.accessErr == nil {
					eventFor(ctx).call("svc.game.hnefatafl.join", time.Millisecond, tt.callErr, tt.rejected)
				}
				if errors.Is(tt.accessErr, rights.ErrDenied) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			})
			var out bytes.Buffer
			var span requestSpan
			h := tracing.HTTP(tracing.WithExporter(t.Context(), &span), mux, loggedHandler(mux, &out))
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", gamePath+"ABCD2345/join", nil))
			want := map[string]any{"nats_failure": tt.natsCode, "access_failure": tt.accessCode}
			readEvent(t, out.String(), want)
			span.check(t, out.String(), want)
		})
	}
}

func TestGameSessionTelemetry(t *testing.T) {
	t.Setenv("FLY_REGION", "local")
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+gamePath+"session", gameBoundary{}.post("session"))
	var out bytes.Buffer
	var span requestSpan
	handler := tracing.HTTP(tracing.WithExporter(t.Context(), &span), mux, loggedHandler(mux, &out))
	attempt := uuid.NewString()
	for _, step := range []struct{ cookie, actor, action string }{
		{"", "anonymous", "issued"},
		{guestCookie, "guest", "reused"},
		{oldGameCookie, "anonymous", "migrated"},
	} {
		out.Reset()
		r := httptest.NewRequest("POST", gamePath+"session?private=token", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.Header.Set("X-Jst-Attempt", attempt)
		r.Header.Set("X-Account-ID", uuid.NewString())
		if step.cookie != "" {
			r.AddCookie(&http.Cookie{Name: step.cookie, Value: strings.Repeat("X", 43)})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		readEvent(t, out.String(), map[string]any{
			"status": 204.0, "method": "POST", "request_bytes": 2.0, "request_content_type": "application/json",
			"response_bytes": 0.0, "session.action": step.action, "actor": step.actor, "attempt": attempt, "account_id": nil,
		})
		span.check(t, out.String(), map[string]any{
			"http.request.method": "POST", "http.route": gamePath + "session", "http.request.content_type": "application/json",
			"http.request.body.size": int64(2), "http.response.body.size": int64(0), "http.response.status_code": int64(204),
			"session.action": step.action, "actor": step.actor, "attempt": attempt, "account_id": nil, "outcome": "ok",
		})
		raw, _ := json.Marshal(span.Snapshot)
		for _, cookie := range append(r.Cookies(), w.Result().Cookies()...) {
			if cookie.Value != "" && (strings.Contains(out.String(), cookie.Value) || bytes.Contains(raw, []byte(cookie.Value))) {
				t.Fatal("guest proof leaked")
			}
		}
	}
}

func TestBrowserReportsAreBoundedAndNeverLogUserInput(t *testing.T) {
	t.Setenv("FLY_REGION", "local")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/diagnostics", diagnostics())
	var out bytes.Buffer
	var span requestSpan
	h := tracing.HTTP(tracing.WithExporter(t.Context(), &span), mux, loggedHandler(mux, &out))
	const origin = "http://127.0.0.1:8081"
	const good = `{"event":"visitor_lock_timeout","page":"games","elapsed_ms":2500,"retries":1,"online":true,"hidden":false}`
	send := func(source, body string, want int) {
		t.Helper()
		out.Reset()
		r := httptest.NewRequest("POST", origin+"/api/diagnostics", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", source)
		r.Header.Set("X-Jst-Attempt", "private")
		r.Header.Set("X-Account-ID", "private")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
		readEvent(t, out.String(), map[string]any{"status": float64(want), "account_id": nil, "attempt": nil})
		if (want == 204) != strings.Contains(out.String(), `"client":`) {
			t.Fatal("report attached to wrong event")
		}
	}
	send(origin, good, 204)
	span.check(t, out.String(), map[string]any{
		"client.event": "visitor_lock_timeout", "client.elapsed_ms": int64(2500), "client.retries": int64(1),
		"client.hidden": false, "client.online": true, "actor": "anonymous", "outcome": "reported_issue", "attempt": nil,
	})
	if !strings.Contains(out.String(), `"event":"visitor_lock_timeout"`) || !strings.Contains(out.String(), `"outcome":"reported_issue"`) {
		t.Fatal("client timing missing")
	}
	send("https://private.example", good, 403)
	for _, bad := range []string{
		`{"event":"private","page":"games"}`, `{"event":"game_ready","page":"private"}`,
		`{"event":"game_ready","page":"games","account_id":"private"}`,
		`{"event":"game_ready","page":"games","source":"private"}`,
		`{"event":"script_error","page":"games","failure":"private"}`,
		good + `{"private":"injected"}`, good + strings.Repeat(" ", 513),
		strings.Replace(good, "2500", "-1", 1), strings.Replace(good, "2500", "999999", 1),
	} {
		send(origin, bad, 400)
		span.check(t, out.String(), map[string]any{"client.event": nil, "outcome": "rejected"})
	}
	for range 50 {
		send(origin, good, 204)
	}
	send(origin, good, 429)
}

func TestRequestEventsRedactPageAndPanicData(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /broken", func(w http.ResponseWriter, r *http.Request) { panic("private") })
	var out bytes.Buffer
	h := loggedHandler(mux, &out)
	for _, tt := range []struct {
		path, route, page string
	}{
		{"/games/hnefatafl/ABCD2345?private", "/", "games"},
		{"/private/secret@example.test", "/", "site"},
		{"/private%20//secret@example.test", "/", "site"},
	} {
		out.Reset()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
		readEvent(t, out.String(), map[string]any{"route": tt.route, "page": tt.page})
	}
	out.Reset()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("private", "/broken", nil))
	readEvent(t, out.String(), map[string]any{"route": "unmatched", "method": "OTHER", "status": 405.0})
	out.Reset()
	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Fatal("expected a safe HTTP abort")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/broken", nil))
	}()
	readEvent(t, out.String(), map[string]any{"status": 500.0, "reason": "panic", "outcome": "failed"})
	if !strings.Contains(out.String(), "TestRequestEventsRedactPageAndPanicData") {
		t.Fatal("missing failure location")
	}
}

func TestAccessEventsDistinguishRefreshFromDenialAndFailure(t *testing.T) {
	for _, tt := range []struct {
		name                     string
		err                      error
		canceled, denied, failed float64
		code                     any
	}{
		{"refresh", context.Canceled, 1, 0, 0, nil},
		{"denied", rights.ErrDenied, 0, 1, 0, nil},
		{"deadline", context.DeadlineExceeded, 0, 0, 1, "timeout"},
		{"backend", errors.New("private upstream error"), 0, 0, 1, "*errors.errorString"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			mux := http.NewServeMux()
			mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				accessTiming(ctx, time.Now(), nil)
				w.WriteHeader(http.StatusSwitchingProtocols)
				_ = socketWrite(ctx, nil)
				if tt.err == context.Canceled {
					stream, cancel := context.WithCancel(ctx)
					socketRead(stream, &websocket.CloseError{Code: websocket.CloseGoingAway, Text: "private"})
					cancel()
					accessTiming(stream, time.Now(), stream.Err())
					return
				}
				accessTiming(ctx, time.Now(), tt.err)
			})
			loggedHandler(mux, &out).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/live", nil))
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if len(lines) != 2 {
				t.Fatalf("expected first frame and close, got %d", len(lines))
			}
			readEvent(t, lines[0], map[string]any{"access_checks": 1.0, "access_errors": 0.0})
			readEvent(t, lines[1], map[string]any{
				"msg": "socket_closed", "access_checks": 2.0, "access_errors": tt.failed,
				"access_canceled": tt.canceled, "access_denied": tt.denied, "access_failure": tt.code,
			})
			if tt.err == context.Canceled {
				readEvent(t, lines[1], map[string]any{"close_code": 1001.0, "outcome": "ok"})
			}
		})
	}
}

func TestSocketEventsFirstFrameAndClose(t *testing.T) {
	var out bytes.Buffer
	mux := http.NewServeMux()
	mux.HandleFunc("GET /live/{id}", func(w http.ResponseWriter, r *http.Request) {
		var u websocket.Upgrader
		conn, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if err := socketWrite(r.Context(), conn.WriteJSON("private payload")); err != nil {
			t.Error(err)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _, err = conn.ReadMessage()
		socketRead(r.Context(), err)
	})
	h := loggedHandler(mux, &out)
	done := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		h.ServeHTTP(w, r)
	}))
	defer s.Close()
	attempt := uuid.NewString()
	conn, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(s.URL, "http")+"/live/private?attempt="+attempt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1008, "private reason"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	<-done
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected first frame and close, got %d", len(lines))
	}
	readEvent(t, lines[0], map[string]any{"msg": "socket_first_frame", "route": "/live/{id}", "status": 101.0, "frames_out": 1.0, "attempt": attempt})
	readEvent(t, lines[1], map[string]any{"msg": "socket_closed", "close_code": 1008.0, "attempt": attempt})
}

func TestEventWriterPreservesFlushAndRedactsFailures(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /list/live", func(w http.ResponseWriter, r *http.Request) {
		e := eventFor(r.Context())
		e.call("svc.list", time.Millisecond, errors.New("private upstream error"), false)
		e.reject("private response")
		_, _ = w.Write([]byte("private"))
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
	})
	var out bytes.Buffer
	w := httptest.NewRecorder()
	loggedHandler(mux, &out).ServeHTTP(w, httptest.NewRequest("GET", "/list/live?private", nil))
	if !w.Flushed || w.Body.String() != "private" {
		t.Fatal("stream not flushed")
	}
	readEvent(t, out.String(), map[string]any{"response_bytes": 7.0, "reason": "service_rejected", "nats_errors": 1.0, "slowest_ms": 1.0})
}
