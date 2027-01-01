// Package phos publishes live application traces and manages explicit NATS spans.
package phos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos/api"
)

const (
	maxOpenSpans    = 4096
	maxRequestBytes = 8192
	spanLifetime    = 5 * time.Minute
)

type activeSpan struct {
	span  *phos.Span
	timer *time.Timer
}

// Service owns only the spans started through its NATS endpoints.
type Service struct {
	app     string
	nc      *nats.Conn
	log     *jst_log.Logger
	pending chan phos.Snapshot
	dropped atomic.Uint64

	mu     sync.Mutex
	open   map[string]activeSpan
	closed bool
}

// New prepares a tracing service without changing the global Phos exporter.
func New(nc *nats.Conn, log *jst_log.Logger, app string) (*Service, error) {
	if nc == nil || log == nil {
		return nil, errors.New("NATS connection and logger are required")
	}
	return &Service{nc: nc, log: log, app: app, pending: make(chan phos.Snapshot, 256), open: make(map[string]activeSpan)}, nil
}

// Name identifies the service in NATS discovery.
func (s *Service) Name() string { return "phos" }

// Start registers both endpoints before application traffic is traced.
// Call stop once the application has stopped accepting requests.
func (s *Service) Start(ctx context.Context) (stop func(), err error) {
	svc, err := micro.AddService(s.nc, micro.Config{
		Name: s.Name(), Version: "0.1.0", Description: "Phos tracing",
	})
	if err != nil {
		return nil, fmt.Errorf("register phos: %w", err)
	}

	// A shared start queue can distribute requests across many instances.
	// Only the instance holding the span can close it.
	endSubject := api.EndPrefix + svc.Info().ID
	if err := svc.AddEndpoint("end", micro.HandlerFunc(s.end), micro.WithEndpointSubject(endSubject)); err != nil {
		svc.Stop()
		return nil, fmt.Errorf("register phos end: %w", err)
	}
	start := micro.HandlerFunc(func(req micro.Request) {
		s.start(ctx, req, endSubject)
	})
	if err := svc.AddEndpoint("start", start, micro.WithEndpointSubject(api.StartSubject)); err != nil {
		svc.Stop()
		return nil, fmt.Errorf("register phos start: %w", err)
	}

	if err := s.nc.FlushTimeout(2 * time.Second); err != nil {
		svc.Stop()
		return nil, fmt.Errorf("flush phos subscriptions: %w", err)
	}
	shutdown := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		defer s.reportDrops()
		for {
			select {
			case <-ticker.C:
				s.reportDrops()
			case span := <-s.pending:
				s.publish(span)
			case <-shutdown:
				for n := len(s.pending); n > 0; n-- {
					s.publish(<-s.pending)
				}
				return
			}
		}
	}()
	s.log.Info("Phos tracing started")
	return func() {
		if err := svc.Stop(); err != nil {
			s.log.Warn("stop Phos: %v", err)
		}
		s.closeSpans()
		close(shutdown)
		<-done
		if err := s.nc.FlushTimeout(time.Second); err != nil {
			s.log.Warn("flush Phos: %v", err)
		}
	}, nil
}

func (s *Service) start(ctx context.Context, req micro.Request, endSubject string) {
	var in api.StartRequest
	if req.Reply() == "" {
		return
	}
	if len(req.Data()) > maxRequestBytes || json.Unmarshal(req.Data(), &in) != nil || strings.TrimSpace(in.Name) == "" {
		req.Error("400", "invalid span request", nil)
		return
	}
	if in.Traceparent != "" {
		if _, err := phos.ParseTraceParent(in.Traceparent); err != nil {
			req.Error("400", "invalid traceparent", nil)
			return
		}
		ctx = phos.ExtractTraceContext(ctx, phos.MapCarrier{phos.TraceParentHeader: in.Traceparent})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || ctx.Err() != nil || len(s.open) >= maxOpenSpans {
		req.Error("503", "span capacity unavailable", nil)
		return
	}
	ctx, span := phos.NewSpan(phos.WithExporter(ctx, s), in.Name)
	span.Attrs(slog.String("service.version", jst_log.Version()))
	for key, value := range in.Attrs {
		if key != "service.version" {
			span.Attrs(slog.String(key, value))
		}
	}
	headers := phos.MapCarrier{}
	phos.InjectTraceContext(ctx, headers)
	parent := headers[phos.TraceParentHeader]
	timer := time.AfterFunc(spanLifetime, func() {
		s.finish(parent, "span timed out")
	})
	s.open[parent] = activeSpan{span, timer}
	if err := req.RespondJSON(api.StartResponse{Traceparent: parent, EndSubject: endSubject}); err != nil {
		timer.Stop()
		delete(s.open, parent)
		span.Fail(errors.New("failed to deliver span handle"))
	}
}

func (s *Service) end(req micro.Request) {
	var in api.EndRequest
	if len(req.Data()) > maxRequestBytes || json.Unmarshal(req.Data(), &in) != nil || in.Traceparent == "" {
		req.Error("400", "invalid span request", nil)
		return
	}
	span := s.finish(in.Traceparent, in.Error)
	if span == nil {
		req.Error("404", "span not open", nil)
		return
	}
	if err := req.RespondJSON(span.Snapshot()); err != nil {
		s.log.Error("send completed span: %v", err)
	}
}

func (s *Service) finish(parent, failure string) *phos.Span {
	s.mu.Lock()
	defer s.mu.Unlock()
	active, ok := s.open[parent]
	if !ok {
		return nil
	}
	delete(s.open, parent)
	active.timer.Stop()
	if failure == "" {
		active.span.End()
	} else {
		active.span.Fail(errors.New(failure))
	}
	return active.span
}

func (s *Service) closeSpans() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for parent, active := range s.open {
		active.timer.Stop()
		active.span.Fail(errors.New("tracing service stopped"))
		delete(s.open, parent)
	}
}

// Export never waits for NATS or a slow trace subscriber.
func (s *Service) Export(span phos.Snapshot) {
	select {
	case s.pending <- span:
	default:
		s.dropped.Add(1)
	}
}

func (s *Service) reportDrops() {
	if n := s.dropped.Swap(0); n > 0 {
		s.log.Warn("dropped %d Phos spans", n)
	}
}

func (s *Service) publish(span phos.Snapshot) {
	body, err := json.Marshal(span)
	if err == nil {
		msg := nats.NewMsg(api.SpanPrefix + span.TraceID)
		msg.Data = body
		// Explicit spans may carry caller-provided content. Only automatic
		// server, client and consumer spans belong in the site dashboard.
		if span.Kind == phos.Server || span.Kind == phos.Client || span.Kind == phos.Consumer {
			msg.Header.Set(appHeader, s.app)
		}
		err = s.nc.PublishMsg(msg)
	}
	if err != nil {
		s.dropped.Add(1)
	}
}
