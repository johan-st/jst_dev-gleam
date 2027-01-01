package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/johan-st/phos"

	"jst_dev/server/jst_log"
)

// ServiceNamespace groups the site's emitters independently of the Fly app.
const ServiceNamespace = "jst"

type componentKey struct{}

// ValidComponent limits automatic traces to the application's known components.
func ValidComponent(name string) bool {
	switch name {
	case "web", "who", "shorturl", "hnefatafl", "ntfy":
		return true
	}
	return false
}

// WithComponent sets the local service.name for this handler and its outbound
// calls. The receiver sets its own name, independent of message headers.
func WithComponent(ctx context.Context, name string) context.Context {
	if !ValidComponent(name) {
		name = ""
	}
	return context.WithValue(ctx, componentKey{}, name)
}

func component(ctx context.Context) string {
	name, _ := ctx.Value(componentKey{}).(string)
	return name
}

func newSpan(ctx context.Context, name string, kind phos.SpanKind) (context.Context, *phos.Span) {
	ctx, span := phos.NewSpan(ctx, name, phos.WithKind(kind), phos.WithAttrs(slog.String("service.version", jst_log.Version())))
	if service := component(ctx); service != "" {
		span.Attrs(slog.String("service.namespace", ServiceNamespace), slog.String("service.name", service))
	}
	return ctx, span
}

// HTTPMethod prevents arbitrary method tokens from entering telemetry.
func HTTPMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return method
	default:
		return "OTHER"
	}
}

// HTTPProtocol returns only recognized protocol versions.
func HTTPProtocol(proto string) string {
	switch proto {
	case "HTTP/1.0", "HTTP/1.1":
		return strings.TrimPrefix(proto, "HTTP/")
	case "HTTP/2.0":
		return "2"
	case "HTTP/3.0":
		return "3"
	default:
		return ""
	}
}

// HTTPMediaType drops arbitrary subtypes, multipart boundaries and other parameters.
func HTTPMediaType(header string) string {
	media, _, _ := strings.Cut(header, ";")
	media = strings.ToLower(strings.TrimSpace(media))
	switch media {
	case "application/json", "application/x-www-form-urlencoded", "multipart/form-data",
		"application/octet-stream", "text/plain", "text/html", "text/event-stream":
		return media
	default:
		return ""
	}
}

// HTTPResponseSize excludes responses where net/http suppresses the written body.
func HTTPResponseSize(method string, status int, written int64) int64 {
	if method == http.MethodHead || status == http.StatusNoContent || status == http.StatusNotModified {
		return 0
	}
	return written
}

// HTTPAttrs attaches vetted application fields to the active request only.
func HTTPAttrs(ctx context.Context, attrs ...slog.Attr) {
	if span := phos.SpanFromContext(ctx); span != nil {
		span.Attrs(attrs...)
	}
}
