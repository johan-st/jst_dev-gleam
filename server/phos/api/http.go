package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/websocket"
	"github.com/johan-st/phos"
)

type exporterKey struct{}

// WithExporter enables tracing only for the services sharing this context.
func WithExporter(ctx context.Context, exp phos.Exporter) context.Context {
	if exp == nil {
		return ctx
	}
	return context.WithValue(phos.WithExporter(ctx, exp), exporterKey{}, exp)
}

func exporter(ctx context.Context) phos.Exporter {
	exp, _ := ctx.Value(exporterKey{}).(phos.Exporter)
	return exp
}

func traceparent(ctx context.Context) string {
	headers := phos.MapCarrier{}
	phos.InjectTraceContext(ctx, headers)
	return headers[phos.TraceParentHeader]
}

// An invalid header must never become a Phos diagnostic containing user data.
func validParent(value string) bool {
	if len(value) != 55 {
		return false
	}
	_, err := phos.ParseTraceParent(value)
	return err == nil
}

func remote(ctx context.Context, value string) context.Context {
	return phos.ExtractTraceContext(ctx, phos.MapCarrier{phos.TraceParentHeader: value})
}

// Detach preserves the trace link and local component for work that outlives its request.
func Detach(ctx context.Context) context.Context {
	if exp := exporter(ctx); exp != nil {
		detached := WithComponent(WithExporter(context.Background(), exp), component(ctx))
		return remote(detached, traceparent(ctx))
	}
	return context.Background()
}

// HTTP traces finite application requests using registered patterns only.
// Static files and upgraded connections keep their original response writer.
func HTTP(ctx context.Context, mux *http.ServeMux, next http.Handler) http.Handler {
	exp := exporter(ctx)
	if exp == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The WebSocket upgrader requires http.Hijacker on the writer itself.
		if r.Method == http.MethodGet && websocket.IsWebSocketUpgrade(r) {
			next.ServeHTTP(w, r)
			return
		}
		_, pattern := mux.Handler(r)
		// A ServeMux redirect may return a path instead of a pattern.
		_, route, ok := strings.Cut(pattern, " ")
		if !ok || strings.HasPrefix(pattern, "/") || strings.HasSuffix(route, "/live") {
			next.ServeHTTP(w, r)
			return
		}
		switch route {
		case "/", "/static/", "/favicon.ico", "/ws", "/dashboard", "/dashboard/":
			next.ServeHTTP(w, r)
			return
		}
		ctx := WithComponent(WithExporter(r.Context(), exp), "web")
		if value := r.Header.Get(phos.TraceParentHeader); validParent(value) {
			ctx = remote(ctx, value)
		}
		ctx, span := newSpan(ctx, pattern, phos.Server)
		span.Attrs(slog.String("http.request.method", HTTPMethod(r.Method)), slog.String("http.route", route))
		if protocol := HTTPProtocol(r.Proto); protocol != "" {
			span.Attrs(slog.String("network.protocol.version", protocol))
		}
		// Never read or buffer the body for tracing. Chunked lengths can be unknown.
		if r.ContentLength >= 0 {
			span.Attrs(slog.Int64("http.request.body.size", r.ContentLength))
		}
		if media := HTTPMediaType(r.Header.Get("Content-Type")); media != "" {
			span.Attrs(slog.String("http.request.content_type", media))
		}
		if parent, err := phos.ParseTraceParent(traceparent(ctx)); err == nil {
			w.Header().Set("X-Trace-Id", parent.TraceID)
		}
		response := &statusWriter{ResponseWriter: w}
		completed := false
		defer func() {
			status := response.status
			if !completed {
				status = http.StatusInternalServerError
			} else if status == 0 {
				status = http.StatusOK
			}
			size := HTTPResponseSize(r.Method, status, response.bytes)
			span.Attrs(slog.Int("http.response.status_code", status), slog.Int64("http.response.body.size", size))
			if media := HTTPMediaType(w.Header().Get("Content-Type")); media != "" {
				span.Attrs(slog.String("http.response.content_type", media))
			}
			if status >= 500 {
				span.Attrs(slog.String("error.type", strconv.Itoa(status)))
				span.Fail(errors.New("HTTP server error"))
			} else {
				span.End()
			}
		}()
		next.ServeHTTP(response, r.WithContext(ctx))
		completed = true
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += int64(n)
	return n, err
}
