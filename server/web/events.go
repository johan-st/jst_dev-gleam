package web

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	rights "jst_dev/server/access/api"
	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
)

type eventKey struct{}

// Connection readers, writers and access checks may run concurrently. Keep
// bounded totals, never individual frames, request objects or arbitrary fields.
type requestEvent struct {
	mu                                     sync.Mutex
	log                                    *slog.Logger
	start                                  time.Time
	account, reason, mode, reference       string
	sessionAction                          string
	command                                []slog.Attr
	browser                                *browserEvent
	calls, failures, checks, denials       int
	checksCanceled, checkErrors            int
	checkFailure                           string
	callTime, checkTime                    time.Duration
	slowest                                time.Duration
	service, serviceFailure                string
	sent, received, frameErrors, closeCode int
	firstFrame                             time.Duration
}

func eventFor(ctx context.Context) *requestEvent {
	e, _ := ctx.Value(eventKey{}).(*requestEvent)
	return e
}

// Only a flushed short URL redirect records client details. Keep them on
// the local JSON logger, separate from the attributes shared with Phos.
func (e *requestEvent) shortURLRedirect(r *http.Request, id string, lookup time.Duration) {
	if e == nil {
		return
	}
	elapsed := time.Since(e.start)
	const maxAgentBytes = 512
	agent := r.UserAgent()
	agent = strings.ToValidUTF8(agent[:min(len(agent), maxAgentBytes)], "")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.log = e.log.With("short_url_id", id, "client_ip", clientHost(r), "user_agent", agent,
		"lookup_ns", lookup.Nanoseconds(), "redirect_ns", elapsed.Nanoseconds())
}

// reason must be a fixed application code. Preserve the earliest failure.
func (e *requestEvent) fail(reason string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reason == "" {
		e.reason = reason
	}
}

// Never pass a service response through verbatim. These are domain errors
// emitted by the game and short link handlers, including stale UI actions.
func (e *requestEvent) reject(code string) {
	switch code {
	case "private game", "room closed", "invalid round", "rematch unavailable",
		"invalid branch", "invalid computer settings", "stale settings",
		"stale rematch", "invalid rematch action", "seat taken", "invitation unavailable",
		"already host", "invalid request", "invalid invitation", "invalid setup", "not reported",
		"invalid move request", "stale round", "waiting for opponent", "duplicate command",
		"stale move", "wrong turn", "service unavailable", "illegal move",
		"LINK_TOO_LARGE", "SHORT_CODE_TAKEN", "INVALID_REQUEST", "NOT_FOUND", "HELD":
		e.fail(strings.ReplaceAll(strings.ToLower(code), " ", "_"))
	default:
		e.fail("service_rejected")
	}
}

func frameError(ctx context.Context) {
	if e := eventFor(ctx); e != nil {
		e.mu.Lock()
		e.frameErrors++
		e.mu.Unlock()
	}
}

func (e *requestEvent) call(subject string, elapsed time.Duration, err error, rejected bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	e.callTime += elapsed
	if e.calls == 1 || elapsed > e.slowest {
		e.slowest, e.service = elapsed, subject
	}
	if err != nil || rejected {
		e.failures++
		e.serviceFailure = jst_log.ErrorCode(err)
		if err == nil {
			e.serviceFailure = "service_rejected"
		}
	}
}

func accessTiming(ctx context.Context, start time.Time, err error) {
	if e := eventFor(ctx); e != nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.checks++
		e.checkTime += time.Since(start)
		// Refreshing a board cancels its old socket, sometimes during a
		// receipt check. Keep those cancellations separate from policy
		// decisions and failures of the authorization service.
		switch {
		case errors.Is(err, context.Canceled):
			e.checksCanceled++
		case errors.Is(err, rights.ErrDenied):
			e.denials++
		case err != nil:
			e.checkErrors++
			e.checkFailure = jst_log.ErrorCode(err)
		}
	}
}

func socketRead(ctx context.Context, err error) {
	e := eventFor(ctx)
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil {
		e.received++
		return
	}
	if closeErr, ok := errors.AsType[*websocket.CloseError](err); ok {
		e.closeCode = closeErr.Code
		if closeErr.Code == websocket.CloseNormalClosure || closeErr.Code == websocket.CloseGoingAway {
			return
		}
	}
	if e.reason == "" {
		e.reason = "socket_read_failed"
	}
}

func socketWrite(ctx context.Context, err error) error {
	e := eventFor(ctx)
	if e == nil {
		return err
	}
	if err != nil {
		e.fail("socket_write_failed")
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sent++
	if e.sent == 1 {
		e.firstFrame = time.Since(e.start)
		// The close summary may be hours away. Record first delivery now.
		e.emit(ctx, "socket_first_frame", 101, 0, e.firstFrame)
	}
	return nil
}

// emit runs with the event locked. Browser failures are separate from the
// HTTP status of the report itself.
func (e *requestEvent) emit(ctx context.Context, name string, status int, bytes int64, first time.Duration) {
	level, outcome := slog.LevelInfo, "ok"
	switch {
	case status >= 500 || e.reason == "panic":
		level, outcome = slog.LevelError, "failed"
	case status >= 400:
		level, outcome = slog.LevelWarn, "rejected"
	case e.browser != nil && e.browser.Event != "game_ready":
		level, outcome = slog.LevelWarn, "reported_issue"
	case e.reason != "" || e.frameErrors > 0:
		level, outcome = slog.LevelWarn, "interrupted"
	}
	// Shared fields are fixed codes, timings, counts or verified identifiers.
	fields := []slog.Attr{slog.String("outcome", outcome)}
	if e.account != "" {
		fields = append(fields, slog.String("account_id", e.account))
	}
	if e.reason != "" {
		fields = append(fields, slog.String("reason", e.reason))
	}
	if e.mode != "" {
		fields = append(fields, slog.String("mode", e.mode))
	}
	if e.sessionAction != "" {
		fields = append(fields, slog.String("session.action", e.sessionAction))
	}
	if e.reference != "" {
		fields = append(fields, slog.String("ref", e.reference))
	}
	fields = append(fields, e.command...)
	if e.checks > 0 {
		fields = append(fields, slog.Int("access_checks", e.checks), slog.Int64("access_ms", e.checkTime.Milliseconds()),
			slog.Int("access_canceled", e.checksCanceled), slog.Int("access_denied", e.denials), slog.Int("access_errors", e.checkErrors))
		if e.checkFailure != "" {
			fields = append(fields, slog.String("access_failure", e.checkFailure))
		}
	}
	if e.calls > 0 {
		fields = append(fields, slog.Int("nats_calls", e.calls), slog.Int("nats_errors", e.failures), slog.Int64("nats_ms", e.callTime.Milliseconds()))
		if e.serviceFailure != "" {
			fields = append(fields, slog.String("nats_failure", e.serviceFailure))
		}
	}
	if status != http.StatusSwitchingProtocols {
		fields = append(fields, slog.Int64("first_byte_ms", first.Milliseconds()))
		tracing.HTTPAttrs(ctx, fields...)
	}
	fields = append(fields, slog.Int("status", status), slog.Int64("duration_ms", time.Since(e.start).Milliseconds()))
	if b := e.browser; b != nil {
		name = "browser"
		fields = append(fields, slog.Any("client", b))
		tracing.HTTPAttrs(ctx, slog.String("client.event", b.Event), slog.String("client.source", b.Source),
			slog.Int("client.elapsed_ms", b.Elapsed), slog.Int("client.retries", b.Retries),
			slog.Bool("client.online", b.Online), slog.Bool("client.hidden", b.Hidden))
	}
	if status == http.StatusSwitchingProtocols {
		fields = append(fields, slog.Int("frames_out", e.sent), slog.Int("frames_in", e.received),
			slog.Int("frame_errors", e.frameErrors), slog.Int("close_code", e.closeCode))
		if e.sent > 0 {
			fields = append(fields, slog.Int64("first_frame_ms", e.firstFrame.Milliseconds()))
		}
	} else {
		fields = append(fields, slog.Int64("response_bytes", bytes))
	}
	if e.calls > 0 {
		fields = append(fields, slog.String("slowest_service", e.service), slog.Int64("slowest_ms", e.slowest.Milliseconds()))
	}
	e.log.LogAttrs(ctx, level, name, fields...)
}

func requestEvents(log *slog.Logger, mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		e := newRequestEvent(log, w, r, pattern)
		ctx := tracing.ObserveRequests(context.WithValue(r.Context(), eventKey{}, e), e.call)
		out := &eventWriter{ResponseWriter: w, start: e.start, method: r.Method}
		// Suppress the hot health probe, static assets and dashboard polls
		// on success, while retaining failures for those routes.
		quiet := pattern == "GET /" && r.URL.Path == "/" || pattern == "GET /static/" ||
			pattern == "GET /favicon.ico" || pattern == "GET /dashboard/"
		defer e.finish(ctx, out, quiet)
		next.ServeHTTP(out, r.WithContext(ctx))
	})
}

// Use the registered ServeMux pattern only. Redirects can instead return a
// path constructed from the input URL, which must never enter a log.
func newRequestEvent(log *slog.Logger, w http.ResponseWriter, r *http.Request, pattern string) *requestEvent {
	start := time.Now()
	_, route, ok := strings.Cut(pattern, " ")
	if !ok || strings.HasPrefix(pattern, "/") {
		route = "unmatched"
	}
	actor := "anonymous"
	v := resolveVisitor(r)
	switch {
	case v.invalid:
		actor = "invalid_session"
	case v.account != "":
		actor = "member"
	case v.guest != "":
		actor = "guest"
	}
	requestID := rand.Text()[:16]
	tracing.HTTPAttrs(r.Context(), slog.String("request_id", requestID), slog.String("actor", actor))
	requestLog := log.With("request_id", requestID, "method", tracing.HTTPMethod(r.Method), "route", route, "actor", actor)
	if protocol := tracing.HTTPProtocol(r.Proto); protocol != "" {
		requestLog = requestLog.With("protocol_version", protocol)
	}
	if r.ContentLength >= 0 {
		requestLog = requestLog.With("request_bytes", r.ContentLength)
	}
	if media := tracing.HTTPMediaType(r.Header.Get("Content-Type")); media != "" {
		requestLog = requestLog.With("request_content_type", media)
	}
	if route == "/" {
		segment, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		requestLog = requestLog.With("page", pageName(segment))
	}
	if id := w.Header().Get("X-Trace-Id"); len(id) == 32 {
		if _, err := hex.DecodeString(id); err == nil {
			requestLog = requestLog.With("trace_id", id)
		}
	}
	attempt := r.Header.Get("X-Jst-Attempt")
	if websocket.IsWebSocketUpgrade(r) {
		attempt = r.URL.Query().Get("attempt")
	}
	if id, err := uuid.Parse(attempt); err == nil && id.Version() == 4 && id.Variant() == uuid.RFC4122 && attempt == id.String() {
		requestLog = requestLog.With("attempt", id.String())
		tracing.HTTPAttrs(r.Context(), slog.String("attempt", id.String()))
	}
	return &requestEvent{start: start, log: requestLog, account: v.account}
}

func (e *requestEvent) finish(ctx context.Context, out *eventWriter, quiet bool) {
	failure := recover()
	if quiet && failure == nil && out.status < 400 && !out.failed && ctx.Err() == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if failure != nil {
		// net/http otherwise logs panic values, arguments and the peer's
		// address. Keep the failing function and abort the response as usual.
		e.reason = "aborted"
		if failure != http.ErrAbortHandler {
			e.reason = "panic"
			if pc, _, line, ok := runtime.Caller(2); ok {
				e.log = e.log.With("function", runtime.FuncForPC(pc).Name(), "line", line)
			}
		}
		if out.status == 0 {
			out.status = http.StatusInternalServerError
		}
	}
	if out.status == 0 {
		out.status = http.StatusOK
		out.first = time.Since(e.start)
	}
	name := "http_request"
	if out.status == http.StatusSwitchingProtocols {
		name = "socket_closed"
	}
	if e.reason == "" {
		switch {
		case out.failed:
			e.reason = "write_failed"
		case name == "socket_closed" && e.sent == 0:
			e.reason = "no_frame"
		case name == "http_request" && ctx.Err() != nil:
			e.reason = "canceled"
		}
	}
	if name == "http_request" {
		if media := tracing.HTTPMediaType(out.Header().Get("Content-Type")); media != "" {
			e.log = e.log.With("response_content_type", media)
		}
	}
	e.emit(ctx, name, out.status, tracing.HTTPResponseSize(out.method, out.status, out.bytes), out.first)
	if failure != nil {
		panic(http.ErrAbortHandler)
	}
}

type eventWriter struct {
	http.ResponseWriter
	start  time.Time
	first  time.Duration
	method string
	status int
	bytes  int64
	failed bool
}

func (w *eventWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *eventWriter) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status, w.first = status, time.Since(w.start)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *eventWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status, w.first = http.StatusOK, time.Since(w.start)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += int64(n)
	w.failed = w.failed || err != nil
	return n, err
}

func (w *eventWriter) FlushError() error {
	if w.status == 0 {
		w.status, w.first = http.StatusOK, time.Since(w.start)
	}
	err := http.NewResponseController(w.ResponseWriter).Flush()
	w.failed = w.failed || err != nil
	return err
}

func (w *eventWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.status, w.first = http.StatusSwitchingProtocols, time.Since(w.start)
	}
	return conn, rw, err
}
