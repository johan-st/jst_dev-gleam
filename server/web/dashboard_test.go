package web

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
	"github.com/johan-st/phos"

	rights "jst_dev/server/access/api"
	tracing "jst_dev/server/phos/api"
	whoAPI "jst_dev/server/who/api"
)

const dashboardTestSecret = "local-test-key"

func dashboardCookie(t *testing.T, sub, aud string, exp int64) *http.Cookie {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, whoAPI.JwtClaims{StandardClaims: jwt.StandardClaims{
		Audience: aud, Subject: sub, ExpiresAt: exp,
	}})
	raw, err := token.SignedString([]byte(dashboardTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: cookieAuth, Value: raw}
}

func dashboardTestHandler(t *testing.T, upstream *httptest.Server) http.Handler {
	t.Helper()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	dashboardRoutes(mux, target, func(r *http.Request, resource []string, data []byte, actions ...string) error {
		if userIDFromRequest(r) == "viewer" && len(resource) >= 2 && resource[0] == "phos" && string(data) == r.URL.RequestURI() && len(actions) == 1 && actions[0] == rights.ViewPhos {
			return nil
		}
		return rights.ErrDenied
	})
	ctx := tracing.WithExporter(t.Context(), &phos.NoopExporter{})
	return tracing.HTTP(ctx, mux, cors(nil, authJwt(dashboardTestSecret, mux)))
}

func TestDashboardRequiresLogin(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Forwarded-For") != "" {
			t.Error("private headers forwarded")
		}
		w.Header().Set("Set-Cookie", "unexpected=1")
		w.Header().Set("Cache-Control", "public")
		io.WriteString(w, r.URL.RequestURI())
	}))
	defer upstream.Close()
	h := dashboardTestHandler(t, upstream)
	exp := time.Now().Add(time.Hour).Unix()
	valid := dashboardCookie(t, "viewer", "jst_dev.web, "+audience, exp)
	invalid := []*http.Cookie{
		nil,
		{Name: cookieAuth, Value: valid.Value + "x"},
		dashboardCookie(t, "viewer", "other", exp),
		dashboardCookie(t, "viewer", audience+".other", exp),
		dashboardCookie(t, "", audience, exp),
		dashboardCookie(t, "viewer", audience, time.Now().Unix()-10),
	}
	paths := []string{"/dashboard/frame", "/dashboard/frame?trace_id=abc", "/dashboard/assets/dashboard.js", "/dashboard/assets/dashboard.css", "/dashboard/search?window=60000", "/dashboard/metadata", "/dashboard/stream", "/dashboard/trace?trace_id=abc", "/dashboard/live", "/dashboard/live/close?connection_id=test", "/dashboard/spans"}
	request := func(path string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		r.Header.Set("Authorization", "Bearer private")
		r.Header.Set("Origin", "https://jst-dev-preview.fly.dev")
		r.Header.Set("X-Forwarded-For", "10.0.0.1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Set-Cookie") != "" || w.Header().Get("X-Trace-Id") != "" {
			t.Fatalf("unsafe dashboard headers: %v", w.Header())
		}
		return w
	}
	for _, p := range paths {
		for _, c := range invalid {
			if w := request(p, c); w.Code != 401 {
				t.Fatalf("%s without login returned %d", p, w.Code)
			}
		}
	}
	for _, p := range paths {
		if w := request(p, dashboardCookie(t, "member", audience, exp)); w.Code != 403 {
			t.Fatalf("%s without a grant returned %d", p, w.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unauthenticated requests reached Phos")
	}
	for _, p := range paths {
		want := strings.Replace(p, "/dashboard/frame", "/dashboard", 1)
		if w := request(p, valid); w.Code != 200 || w.Body.String() != want {
			t.Fatalf("%s returned %d %q", p, w.Code, w.Body.String())
		}
	}
}

func TestDashboardStreamExpires(t *testing.T) {
	closed := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: hello\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	site := httptest.NewServer(dashboardTestHandler(t, upstream))
	defer site.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", site.URL+"/dashboard/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(dashboardCookie(t, "viewer", audience, time.Now().Add(2*time.Second).Unix()))
	resp, err := site.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || !strings.Contains(line, "hello") {
		t.Fatalf("SSE did not flush: %q, %v", line, err)
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("session expiry did not terminate the stream")
	}
}
