package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/johan-st/phos"
)

type recorder []phos.Snapshot

func (r *recorder) Export(span phos.Snapshot) {
	*r = append(*r, span)
}

func checkService(t *testing.T, span phos.Snapshot, name string) {
	t.Helper()
	want := map[string]string{}
	if name != "" {
		want["service.namespace"] = "jst"
		want["service.name"] = name
	}
	for _, field := range span.Attrs {
		switch field.Key {
		case "service.namespace", "service.name", "jst.component":
			if value, ok := want[field.Key]; !ok || field.Value.Any() != value {
				t.Errorf("unexpected service field on %s: %v", span.Name, field)
			}
			delete(want, field.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing service fields on %s: %v", span.Name, want)
	}
}

func TestHTTPFailureAndDetach(t *testing.T) {
	var spans recorder
	var async context.Context
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/article/{id}", func(w http.ResponseWriter, r *http.Request) {
		async = Detach(r.Context())
		http.Error(w, "private details", 500)
	})
	w := httptest.NewRecorder()
	h := HTTP(WithExporter(t.Context(), &spans), mux, mux)
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/article/private?x=private", nil))
	if w.Code != 500 || len(spans) != 1 || !spans[0].Failed || spans[0].Name != "GET /api/article/{id}" {
		t.Fatalf("expected a failed HTTP span: %+v", spans)
	}
	data, err := json.Marshal(spans)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal("server error leaked into trace")
	}
	fields := map[string]any{}
	for _, field := range spans[0].Attrs {
		fields[field.Key] = field.Value.Any()
	}
	checkService(t, spans[0], "web")
	if fields["error.type"] != "500" || fields["http.response.content_type"] != "text/plain" || fields["http.response.body.size"] != int64(w.Body.Len()) {
		t.Fatalf("missing server failure details: %v", fields)
	}
	_, child := newSpan(async, "deferred", phos.Client)
	child.End()
	if len(spans) != 2 || spans[1].ParentID != spans[0].ID || spans[1].TraceID != spans[0].TraceID {
		t.Fatal("lost detached trace")
	}
	checkService(t, spans[1], "web")
}

func TestHTTPBodyMetadataWithoutInspectingPayloads(t *testing.T) {
	var spans recorder
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/data/{id}", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "private" {
			t.Fatal("tracing changed the body")
		}
		w.Header().Set("Content-Type", "application/private")
		w.WriteHeader(201)
		_, _ = w.Write([]byte("pri"))
		_, _ = w.Write([]byte("vate"))
	})
	mux.HandleFunc("GET /api/data/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("private"))
	})
	h := HTTP(WithExporter(t.Context(), &spans), mux, mux)
	r := httptest.NewRequest("POST", "/api/data/private?token=private", strings.NewReader("private"))
	r.ContentLength = -1
	r.Proto = "HTTP/2.0"
	r.Header.Set("Content-Type", "multipart/form-data; boundary=private")
	h.ServeHTTP(httptest.NewRecorder(), r)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("HEAD", "/api/data/private", nil))
	raw, err := json.Marshal(spans)
	if err != nil || len(spans) != 2 || strings.Contains(string(raw), "private") {
		t.Fatal("missing spans or leaked input")
	}
	for i, want := range []map[string]any{
		{"http.request.method": "POST", "network.protocol.version": "2", "http.request.content_type": "multipart/form-data",
			"http.request.body.size": nil, "http.response.body.size": int64(7), "http.response.content_type": nil},
		{"http.request.method": "HEAD", "http.route": "/api/data/{id}", "http.response.body.size": int64(0)},
	} {
		fields := map[string]any{}
		for _, field := range spans[i].Attrs {
			fields[field.Key] = field.Value.Any()
		}
		for key, value := range want {
			if fields[key] != value {
				t.Errorf("span %d field %s = %v, want %v", i, key, fields[key], value)
			}
		}
	}
}

func TestHTTPBypass(t *testing.T) {
	var spans recorder
	mux := http.NewServeMux()
	for _, pattern := range []string{"GET /", "GET /static/", "GET /api/article/{id}", "GET /ws", "GET /game/{id}/live"} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	}
	if HTTP(t.Context(), mux, mux) != mux {
		t.Fatal("disabled tracing wrapped the handler")
	}
	h := HTTP(WithExporter(t.Context(), &spans), mux, mux)
	for _, path := range []string{"/", "/static/test", "/ws", "/game/private/live"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Header().Get("X-Trace-Id") != "" || len(spans) > 0 {
			t.Fatalf("unexpected trace for %s", path)
		}
	}
	// ServeMux may report the registered pattern when cleaning a path.
	// A redirect must never export the raw URL.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api//article/private", nil))
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/api/article/private" || len(spans) > 1 || (len(spans) == 1 && spans[0].Name != "GET /api/article/{id}") {
		t.Fatalf("unexpected redirect trace: %+v", spans)
	}
}

func TestHTTPGameDirectoryUpgrade(t *testing.T) {
	var spans recorder
	mux := http.NewServeMux()
	const path = "/api/games/hnefatafl/mine"
	var upgrader websocket.Upgrader
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		if w.Header().Get("X-Trace-Id") != "" {
			t.Error("upgraded connection traced as a finite request")
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		if err := conn.WriteJSON([]string{}); err != nil {
			t.Errorf("snapshot: %v", err)
		}
	})
	server := httptest.NewServer(HTTP(WithExporter(t.Context(), &spans), mux, mux))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var rows []string
	if err := conn.ReadJSON(&rows); err != nil || rows == nil {
		t.Fatalf("expected initial directory: %v", err)
	}
}
