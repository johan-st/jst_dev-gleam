package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johan-st/phos"
)

type recorder []phos.Snapshot

func (r *recorder) Export(span phos.Snapshot) {
	*r = append(*r, span)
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
	_, child := phos.NewSpan(async, "deferred")
	child.End()
	if len(spans) != 2 || spans[1].ParentID != spans[0].ID || spans[1].TraceID != spans[0].TraceID {
		t.Fatal("lost detached trace")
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
