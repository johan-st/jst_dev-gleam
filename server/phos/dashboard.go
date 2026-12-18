package phos

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go"
	_ "modernc.org/sqlite"

	"jst_dev/server/phos/api"
)

const (
	dashboardAddr     = "127.0.0.1:9094"
	appHeader         = "Jst-Phos-App"
	maxDashboardSpans = 16384
)

// OpenDashboard uses an existing local Phos instance or starts the packaged
// Phos CLI. The HTTP server is responsible for authenticating every route.
func (s *Service) OpenDashboard(ctx context.Context, mode string) (*url.URL, func(), error) {
	target := &url.URL{Scheme: "http", Host: dashboardAddr}
	switch mode {
	case "", "off":
		return nil, func() {}, nil
	case "local":
		return target, func() {}, nil
	case "managed":
	default:
		return nil, nil, errors.New("invalid PHOS_DASHBOARD mode")
	}
	bin, err := exec.LookPath("phos")
	if err != nil {
		return nil, nil, err
	}
	if s.app == "" {
		return nil, nil, errors.New("dashboard needs an application name")
	}
	// Each Machine follows the whole application's feed. A reconnecting
	// browser can land on either Machine. No per-viewer NATS connections.
	incoming := make(chan *nats.Msg, 256)
	sub, err := s.nc.ChanSubscribe(api.SpanPrefix+"*", incoming)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if err := s.runDashboard(ctx, bin, incoming); err != nil && ctx.Err() == nil {
				s.log.Warn("Phos dashboard stopped: %v", err)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
			}
		}
	}()
	return target, func() {
		cancel()
		sub.Unsubscribe()
		<-done
	}, nil
}

// The CLI retains imported history even if its native input is pruned.
// Rotate both private, disposable databases together to bound local storage.
func (s *Service) runDashboard(ctx context.Context, bin string, incoming <-chan *nats.Msg) error {
	dir, err := os.MkdirTemp("", "jst-phos-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "spans.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, `PRAGMA journal_mode=WAL;
    PRAGMA synchronous=NORMAL;
    PRAGMA busy_timeout=1000;
    CREATE TABLE spans_v2 (
        seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL, trace_id TEXT NOT NULL,
        start_time_unix_nano INTEGER NOT NULL, snapshot_json TEXT NOT NULL
    );`); err != nil {
		return err
	}

	child, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(child, bin, "serve", "--addr", dashboardAddr, "--trace-db", path, "--db", filepath.Join(dir, "dashboard.db"))
	cmd.Dir = dir
	cmd.Env = []string{"GOMEMLIMIT=64MiB", "TMPDIR=" + dir}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		if err := cmd.Wait(); err != nil && child.Err() == nil {
			s.log.Warn("Phos exited: %v", err)
		}
	}()
	defer func() {
		stop()
		<-exited
	}()
	for written := 0; written < maxDashboardSpans; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			return errors.New("Phos process exited")
		case msg := <-incoming:
			if msg == nil {
				return errors.New("Phos subscription closed")
			}
			span, ok := dashboardSpan(msg, s.app)
			if !ok {
				continue
			}
			raw, err := json.Marshal(span)
			if err != nil {
				return err
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO spans_v2(id,trace_id,start_time_unix_nano,snapshot_json) VALUES(?,?,?,?)", span.ID, span.TraceID, span.Start.UnixNano(), raw); err != nil {
				return fmt.Errorf("record dashboard span: %w", err)
			}
			written++
		}
	}
	return nil
}

// Phos's native spans_v2 input uses numeric kinds and typed attributes.
// Decode only the public fields we need. Never copy caller-provided events,
// attributes, payloads, links or error messages into a shared dashboard.
type nativeSpan struct {
	Schema   int          `json:"schema_version"`
	ID       string       `json:"id"`
	TraceID  string       `json:"trace_id"`
	ParentID string       `json:"parent_id"`
	Name     string       `json:"name"`
	Start    time.Time    `json:"time_start"`
	End      time.Time    `json:"time_end"`
	Kind     int          `json:"kind"`
	Failed   bool         `json:"failed"`
	Attrs    []nativeAttr `json:"attrs"`
}

type nativeAttr struct {
	Key   string `json:"key"`
	Kind  string `json:"kind"`
	Value any    `json:"value"`
}

func dashboardSpan(msg *nats.Msg, app string) (nativeSpan, bool) {
	var span nativeSpan
	if msg.Header.Get(appHeader) != app || app == "" || len(msg.Data) > 8192 {
		return span, false
	}
	wire := struct {
		*nativeSpan
		Kind  string `json:"kind"`
		Attrs []struct {
			Key   string
			Value json.RawMessage
		} `json:"attrs"`
	}{nativeSpan: &span}
	if json.Unmarshal(msg.Data, &wire) != nil || msg.Subject != api.SpanPrefix+span.TraceID || len(span.TraceID) != 32 || len(span.ID) != 16 || span.Start.IsZero() || span.End.Before(span.Start) {
		return span, false
	}
	span.Schema = 2
	span.Attrs = []nativeAttr{{"service.name", "string", app}}
	switch wire.Kind {
	case "server":
		span.Kind = int(phos.Server)
		for _, attr := range wire.Attrs {
			var code int
			if attr.Key == "http.response.status_code" && json.Unmarshal(attr.Value, &code) == nil && code >= 100 && code < 600 {
				span.Attrs = append(span.Attrs, nativeAttr{attr.Key, "int64", code})
				break
			}
		}
	case "client":
		span.Kind = int(phos.Client)
	case "consumer":
		span.Kind = int(phos.Consumer)
	default:
		return span, false
	}
	return span, true
}
