package web

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"time"

	rights "jst_dev/server/access/api"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

type sessionExpiryKey struct{}

// The Phos UI uses absolute /dashboard paths for its assets, links and SSE.
// Register the entire subtree outside application tracing to preserve
// http.Flusher and prevent each update from generating its own traces.
func dashboardRoutes(mux *http.ServeMux, upstream *url.URL, lookup permissionLookup) {
	var proxy *httputil.ReverseProxy
	if upstream != nil {
		proxy = &httputil.ReverseProxy{
			Rewrite: func(p *httputil.ProxyRequest) {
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
		permissions, err := lookup(r.Context(), user.ID)
		if err != nil {
			accessError(w, err)
			return
		}
		if !slices.Contains(permissions, rights.ViewPhos) {
			accessError(w, rights.ErrDenied)
			return
		}
		if proxy == nil {
			http.Error(w, "Phos dashboard is unavailable.", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), time.Unix(expiry, 0))
		defer cancel()
		go recheckPhos(ctx, cancel, lookup, user.ID, 10*time.Second)
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
	mux.Handle("GET /dashboard", guard)
	mux.Handle("GET /dashboard/", guard)
}
