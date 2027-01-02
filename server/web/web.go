package web

import (
	"context"
	"embed"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"jst_dev/server/articles"
	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
	links "jst_dev/server/urlShort/api"
)

type httpServer struct {
	nc          *nats.Conn
	l           *jst_log.Logger
	ctx         context.Context
	articleRepo *articles.Store
	mux         *http.ServeMux // For defining routes
	handler     http.Handler   // Final wrapped handler for serving requests
	embedFs     fs.FS
	listenAddr  string
}

//go:embed static
var embedded embed.FS

// New serves embedded files and reads the article and short URL projections opened at startup.
func New(ctx context.Context, nc *nats.Conn, jwtSecret string, l *jst_log.Logger, articleRepo *articles.Store, shortURLs links.Directory, dev bool, slow time.Duration, port string, dashboard *url.URL, management Management) (*httpServer, error) {
	fs, err := fs.Sub(embedded, "static")
	if err != nil {
		return nil, err
	}

	s := &httpServer{
		nc:          nc,
		ctx:         ctx,
		l:           l,
		embedFs:     fs,
		articleRepo: articleRepo,
		mux:         http.NewServeMux(),
	}

	// Set up routes on the mux
	host := ""
	if dev || os.Getenv("FLY_REGION") == "local" {
		host = "127.0.0.1"
	}
	s.listenAddr = net.JoinHostPort(host, port)
	bridge, err := newRealtime(ctx, nc, l.WithBreadcrumb("ws"), slow)
	if err != nil {
		return nil, err
	}
	// Session checks, admin tabs and open invitation pickers share two KV watchers.
	management.changes = &bridge.changes
	management.inviteLog = l.WithBreadcrumb("invitation")
	bridge.articles, bridge.management = articleRepo, management
	updates := newGameUpdates()
	if err := (gameBoundary{management, nc, jwtSecret}).gridRoutes(ctx, s.mux); err != nil {
		return nil, err
	}
	if err := (gameBoundary{management, nc, jwtSecret}).routes(ctx, s.mux, updates); err != nil {
		return nil, err
	}
	if management.Grants != nil {
		if err := management.chatRoutes(ctx, s.mux, nc, updates, jwtSecret); err != nil {
			return nil, err
		}
	}
	management.routes(s.mux, nc)
	s.mux.HandleFunc("POST /api/diagnostics", diagnostics())
	dashboardRoutes(s.mux, dashboard, management.authorize)
	routes(s.mux, l.WithBreadcrumb("route"), s.articleRepo, shortURLs, nc, s.embedFs, jwtSecret, dev, bridge, management.permissions, management.authorize, management)

	// Apply global middleware to create the final handler
	// note: last added is first called
	var handler http.Handler = s.mux
	handler = requestEvents(jst_log.Events, s.mux, handler)
	handler = authJwt(jwtSecret, handler)
	// handler = authJwtDummy(jwtSecret, handler)
	handler = cors(l.WithBreadcrumb("cors"), handler)
	s.handler = tracing.HTTP(ctx, s.mux, handler)

	return s, nil
}

// GetMux returns the underlying mux for adding additional routes
func (s *httpServer) GetMux() *http.ServeMux {
	return s.mux
}

// Run implements the service.Service interface
// The service runs until the context is cancelled, then performs cleanup
// Only returns after the server stops
func (s *httpServer) Run(ctx context.Context) error {
	var (
		fatalChan  = make(chan error)
		httpServer = &http.Server{
			Addr:              s.listenAddr,
			Handler:           s.handler,
			ReadHeaderTimeout: 20 * time.Second,
		}
	)

	// Start server in background
	go func(killChan <-chan error) {
		s.l.Info("listening on %s", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			s.l.Error("error listening and serving: %s", err)
			fatalChan <- err
		}
	}(fatalChan)

	// Wait for context cancellation or fatal error
	select {
	case err := <-fatalChan:
		s.l.Fatal("error listening and serving: %s", err)
		return err
	case <-ctx.Done():
		s.l.Info("http server stopping...")
		//TODO: we should consider moving the timeout to a stop method on this struct.
		//      That way we can control the timeout from the orchestrating main func

		shutdownCtx := context.Background()
		shutdownCtx, cancel := context.WithTimeout(shutdownCtx, 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			s.l.Error("error shutting down http server: %s\n", err)
		}
		s.l.Info("http server stopped")
		return nil
	}
}

// Name returns the service name for identification
func (s *httpServer) Name() string {
	return "web"
}

// RunWithWaitGroup is the legacy method for backward compatibility
// Use Run(ctx) instead for the service interface
func (s *httpServer) RunWithWaitGroup(cleanShutdown *sync.WaitGroup, port string) {
	cleanShutdown.Add(1)

	httpServer := &http.Server{
		Addr:              net.JoinHostPort("0.0.0.0", "8080"),
		Handler:           s.handler, // Use the wrapped handler instead of s.mux
		ReadHeaderTimeout: 20 * time.Second,
	}
	go func() {
		s.l.Info("listening on %s", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			s.l.Error("error listening and serving: %s", err)
		}
	}()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-s.ctx.Done()
		shutdownCtx := context.Background()
		shutdownCtx, cancel := context.WithTimeout(shutdownCtx, 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			s.l.Error("error shutting down http server: %s\n", err)
		}
	}()
	wg.Wait()
	cleanShutdown.Done()
}

var numberedPreview = regexp.MustCompile("^jst-dev-preview-[1-9][0-9]*$")

// Use the deployed app name, never a request header, for links and socket origins.
func previewOrigin() string {
	if app := os.Getenv("FLY_APP_NAME"); os.Getenv("ENVIRONMENT") == "preview" && numberedPreview.MatchString(app) {
		return "https://" + app + ".fly.dev"
	}
	return "https://jst-dev-preview.fly.dev"
}

// AllowedOrigins permits loopback origins only in local development.
func AllowedOrigins() []string {
	origins := []string{
		"https://jst.dev",
		"https://jst-dev.fly.dev",
		previewOrigin(),
		"https://server-small-dream-1266.fly.dev",
	}
	if os.Getenv("FLY_REGION") != "local" {
		return origins
	}
	origins = append(origins,
		"http://localhost:8080",
		"http://127.0.0.1:8080",
		"http://localhost:1234",
		"http://127.0.0.1:1234",
	)
	if port := os.Getenv("PORT"); port != "" && port != "8080" && port != "1234" {
		origins = append(origins, "http://localhost:"+port, "http://127.0.0.1:"+port)
	}
	return origins
}
