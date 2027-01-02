package urlShort

import (
	"context"
	"encoding/json"

	"strings"
	"testing"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/talk"
	"jst_dev/server/urlShort/api"
)

type spanRecorder chan phos.Snapshot

func (c spanRecorder) Export(s phos.Snapshot) { c <- s }

type createURL func(code, target, owner, wantError string) api.ShortUrl

// Generation and duplicate detection belong to the service endpoint.
func testURLService(t *testing.T) (*ShortUrlService, createURL) {
	t.Helper()
	t.Chdir(t.TempDir())
	spans := make(spanRecorder, 2)
	ctx, cancel := context.WithCancel(tracing.WithExporter(t.Context(), spans))
	t.Cleanup(cancel)
	log := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	nc, broker, err := talk.EmbeddedServer(ctx, talk.Conf{ServerName: "test-url"}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Shutdown)
	t.Cleanup(nc.Close)
	log.Connect(nc)
	service, err := New(ctx, &Conf{NatsConn: nc, Logger: log, Store: "kv"})
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- service.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
	subject := api.Subj.ShortUrlGroup + "." + api.Subj.ShortUrlCreate
	deadline := time.Now().Add(3 * time.Second)
	for !broker.GlobalAccount().SubscriptionInterest(subject) {
		if time.Now().After(deadline) {
			t.Fatal("short URL service not ready")
		}
		time.Sleep(time.Millisecond)
	}
	return service, func(code, target, owner, wantError string) api.ShortUrl {
		t.Helper()
		data, err := json.Marshal(api.ShortUrlCreateRequest{ShortCode: code, TargetURL: target, CreatedBy: owner})
		if err != nil {
			t.Fatal(err)
		}
		reply, err := tracing.Request(ctx, nc, subject, data, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if got := reply.Header.Get(micro.ErrorCodeHeader); got != wantError {
			t.Fatalf("got error code %q, want %q", got, wantError)
		}
		seen := map[phos.SpanKind]phos.Snapshot{}
		for range 2 {
			select {
			case span := <-spans:
				seen[span.Kind] = span
			case <-time.After(time.Second):
				t.Fatal("missing short URL span")
			}
		}
		client, handler := seen[phos.Client], seen[phos.Server]
		if client.ID == "" || handler.ParentID != client.ID || handler.TraceID != client.TraceID || client.Failed != (wantError != "") || handler.Failed != client.Failed {
			t.Fatal("incorrect trace for URL creation")
		}
		var result api.ShortUrl
		if wantError == "" {
			if err := json.Unmarshal(reply.Data, &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
}

func TestURLCreationTraces(t *testing.T) {
	_, create := testURLService(t)
	create("fixed", "https://example.com", "owner", "")
	create("fixed", "https://duplicate.example", "owner", "SHORT_CODE_TAKEN")
	create("invalid", "", "owner", "INVALID_REQUEST")
	create("large", "https://example.test/"+strings.Repeat("x", api.MaxDestinationBytes), "owner", "LINK_TOO_LARGE")
}
