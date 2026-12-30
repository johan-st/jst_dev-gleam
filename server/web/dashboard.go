package web

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	rights "jst_dev/server/access/api"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

type sessionExpiryKey struct{}

// Only the embedded Phos document, its assets and data go through this proxy.
// The top-level /dashboard link belongs to Lustre.
func dashboardRoutes(mux *http.ServeMux, upstream *url.URL, check authorize) {
	var proxy *httputil.ReverseProxy
	if upstream != nil {
		proxy = &httputil.ReverseProxy{
			Rewrite: func(p *httputil.ProxyRequest) {
				if p.In.URL.Path == "/dashboard/frame" {
					p.Out.URL.Path = "/dashboard"
					p.Out.URL.RawPath = ""
				}
				p.SetURL(upstream)
				// Never pass session cookies, authorization or forwarding headers.
				p.Out.Header = make(http.Header)
				p.Out.Header.Set("Accept", p.In.Header.Get("Accept"))
				p.Out.Header.Set("Accept-Encoding", p.In.Header.Get("Accept-Encoding"))
			},
			ModifyResponse: func(resp *http.Response) error {
				resp.Header.Del("Set-Cookie")
				resp.Header.Del("Cache-Control")
				resp.Header.Del("Access-Control-Allow-Origin")
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				http.Error(w, "Phos dashboard is unavailable.", http.StatusServiceUnavailable)
			},
		}
	}
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Del("Access-Control-Allow-Origin")
		w.Header().Del("Access-Control-Allow-Credentials")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		user, ok := r.Context().Value(who.ContextKey).(whoAPI.User)
		expiry, _ := r.Context().Value(sessionExpiryKey{}).(int64)
		if !ok || user.ID == "" || expiry <= time.Now().Unix() {
			http.Error(w, "Sign in to view Phos.", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		operation := func(ctx context.Context) error {
			return check(r.WithContext(ctx), phosResource(r), []byte(r.URL.RequestURI()), rights.ViewPhos)
		}
		if err := operation(r.Context()); err != nil {
			accessError(w, err)
			return
		}
		if proxy == nil {
			http.Error(w, "Phos dashboard is unavailable.", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := streamContext(r, operation)
		defer cancel()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
	mux.Handle("GET /dashboard/", guard)
}

func phosResource(r *http.Request) []string {
	path := strings.TrimPrefix(r.URL.Path, "/dashboard/")
	if path == "stream" || path == "live" || path == "live/close" {
		id := r.URL.Query().Get("connection_id")
		if id == "" {
			id = "live"
		}
		return []string{"phos", "stream", id}
	}
	if path == "trace" && r.URL.Query().Get("trace_id") != "" {
		return []string{"phos", "trace", r.URL.Query().Get("trace_id")}
	}
	if strings.HasPrefix(path, "traces/") {
		return []string{"phos", "trace", strings.TrimPrefix(path, "traces/")}
	}
	return []string{"phos", "dashboard"}
}
