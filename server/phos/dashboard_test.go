package phos

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/johan-st/phos"
	"github.com/nats-io/nats.go"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos/api"
	"jst_dev/server/talk"
)

func TestDashboardSpanIsScoped(t *testing.T) {
	ctx, span := sdk.NewSpan(t.Context(), "GET /api/url", sdk.WithKind(sdk.Server), sdk.WithAttrs(slog.Int("http.response.status_code", 200), slog.String("token", "private")))
	sdk.Event(ctx, "private")
	span.End()
	raw, err := json.Marshal(span.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	msg := nats.NewMsg(api.SpanPrefix + span.Snapshot().TraceID)
	msg.Data = raw
	msg.Header.Set(appHeader, "jst-dev")
	if _, ok := dashboardSpan(msg, "jst-dev-preview"); ok {
		t.Fatal("cross-application leak")
	}
	native, ok := dashboardSpan(msg, "jst-dev")
	if !ok || native.Name != "GET /api/url" || len(native.Attrs) != 2 || native.Attrs[1].Value != 200 {
		t.Fatalf("invalid projection: %+v", native)
	}
	out, err := json.Marshal(native)
	if err != nil || strings.Contains(string(out), "private") {
		t.Fatal("unexpected attribute or event exposed")
	}
	_, manual := sdk.NewSpan(t.Context(), "private")
	manual.End()
	msg.Subject = api.SpanPrefix + manual.Snapshot().TraceID
	msg.Data, _ = json.Marshal(manual.Snapshot())
	if _, ok := dashboardSpan(msg, "jst-dev"); ok {
		t.Fatal("manual span exposed")
	}
}

// Exercise the exact executable built by the production Dockerfile on a
// private loopback port with no cloud credentials or external messaging.
func TestManagedDashboard(t *testing.T) {
	if os.Getenv("TEST_PHOS_CLI") != "1" {
		t.Skip("requires the packaged Linux Phos executable")
	}
	t.Chdir(t.TempDir())
	log := jst_log.NewLogger("local-test", jst_log.DefaultSubjects())
	nc, broker, err := talk.EmbeddedServer(t.Context(), talk.Conf{ServerName: "dashboard-test"}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Shutdown()
	defer nc.Close()
	log.Connect(nc)
	svc, err := New(nc, log, "jst-dev")
	if err != nil {
		t.Fatal(err)
	}
	target, stop, err := svc.OpenDashboard(t.Context(), "managed")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	ctx := sdk.WithExporter(context.Background(), &sdk.NoopExporter{})
	_, span := sdk.NewSpan(ctx, "GET /api/url", sdk.WithKind(sdk.Server), sdk.WithAttrs(slog.Int("http.response.status_code", 200)))
	span.End()
	svc.publish(span.Snapshot())
	id := span.Snapshot().TraceID
	client := http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(target.String() + "/dashboard/trace?trace_id=" + id)
		if err == nil {
			var v struct {
				Summary struct {
					Name, Service string
					Root          string `json:"root_status"`
				}
			}
			err = json.NewDecoder(resp.Body).Decode(&v)
			resp.Body.Close()
			if err == nil && v.Summary.Name == "GET /api/url" && v.Summary.Service == "jst-dev" && v.Summary.Root == "HTTP 200" {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("native dashboard never returned the test trace")
}
