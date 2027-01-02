package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"jst_dev/server/internal/testbroker"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/urlShort"
	links "jst_dev/server/urlShort/api"
)

func TestShortURLRedirectsFollowEdits(t *testing.T) {
	site, _, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, _ := login("johan-st")
	const prefix = "https://first.example/?"
	first := prefix + strings.Repeat("x", 8000-len(prefix))
	second := prefix + strings.Repeat("&", 8000-len(prefix))
	request("POST", "/api/url", admin, `{"shortCode":"old","targetUrl":"`+first+`x"}`, 413)
	w := request("POST", "/api/url", admin, `{"shortCode":"old","targetUrl":"`+first+`"}`, 201)
	var link links.ShortUrl
	if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	path := "/api/url/" + link.ID
	w = request("GET", "/u/OLD", nil, "", 302)
	if w.Header().Get("Location") != first {
		t.Fatal("wrong initial destination")
	}
	request("PUT", path, admin, `{"shortCode":"new","targetUrl":"`+second+`"}`, 200)
	request("PUT", path, admin, `{"targetUrl":"`+first+`x"}`, 413)
	request("GET", "/u/old", nil, "", 404)
	for _, host := range []string{"u.jst.dev", "url.jst.dev"} {
		w = request("GET", "https://"+host+"/New", nil, "", 302)
		if !w.Flushed || w.Header().Get("Location") != second || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("stale or buffered redirect for %s", host)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		w = request("GET", path, admin, "", 200)
		if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}
		if link.AccessCount == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d accesses, want 3", link.AccessCount)
		}
		time.Sleep(10 * time.Millisecond)
	}
	request("DELETE", path, admin, "", 200)
	request("GET", "/u/new", nil, "", 404)
}

// Seed the bucket before startup. Deliberately never start the NATS request
// handlers, so a remote lookup cannot satisfy a redirect.
func redirectMux(t *testing.T) (*http.ServeMux, *nats.Conn, *urlShort.ShortUrlService) {
	t.Helper()
	nc := testbroker.Start(t)()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "url_short", Storage: nats.MemoryStorage})
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []links.ShortUrl{
		{ID: "one", ShortCode: "alias", IsActive: true},
		{ID: "two", ShortCode: "held", IsActive: true, Suspended: true},
		{ID: "three", ShortCode: "off"},
	} {
		link.TargetURL = "https://private.example"
		if _, err := kv.Put(link.ID, urlShort.ShortUrlRepoValue{ShortUrl: link}.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := urlShort.New(t.Context(), &urlShort.Conf{NatsConn: nc, Store: "kv"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dir.Close)
	mux := http.NewServeMux()
	mux.Handle("GET /u/{shortCode}", handleShortUrlRedirect(dir, nc))
	return mux, nc, dir
}

func TestShortURLRedirectBeforeLog(t *testing.T) {
	mux, nc, _ := redirectMux(t)
	visits, err := nc.SubscribeSync("svc.shorturl.urls.*")
	if err != nil {
		t.Fatal(err)
	}
	// The logger cannot finish writing until the test releases it.
	reader, writer := io.Pipe()
	srv := httptest.NewServer(requestEvents(slog.New(slog.NewJSONHandler(writer, nil)), mux, mux))
	defer srv.Close()
	defer reader.Close()
	defer writer.Close()
	client := srv.Client()
	client.Timeout = 3 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Get(srv.URL + "/u/alias")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 302 || resp.ContentLength != 0 || resp.Header.Get("Location") != "https://private.example" {
		t.Fatal("expected a complete redirect before the log write")
	}
	msg, err := visits.NextMsg(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var visit links.ShortUrlAccessRequest
	if msg.Subject != "svc.shorturl.urls.access" || msg.Reply != "" || json.Unmarshal(msg.Data, &visit) != nil ||
		visit.ID != "one" || visit.ShortCode != "alias" || bytes.Contains(msg.Data, []byte("127.0.0.1")) || bytes.Contains(msg.Data, []byte("Go-http-client")) {
		t.Fatalf("unexpected access message %s %q %s", msg.Subject, msg.Reply, msg.Data)
	}
}

type failedRedirectWriter struct{ *httptest.ResponseRecorder }

func (failedRedirectWriter) FlushError() error { return io.ErrClosedPipe }

func TestShortURLRedirectTelemetry(t *testing.T) {
	mux, nc, dir := redirectMux(t)
	t.Setenv("FLY_APP_NAME", "test")
	t.Setenv("FLY_REGION", "arn")
	var out bytes.Buffer
	var span requestSpan
	h := tracing.HTTP(tracing.WithExporter(t.Context(), &span), mux, loggedHandler(mux, &out))
	agent := "private-browser" + strings.Repeat("x", 600)
	send := func(code string, fail bool, flyIP string) {
		t.Helper()
		out.Reset()
		r := httptest.NewRequest("GET", "/u/"+code+"?private=token", nil)
		r.Header.Set("Fly-Client-IP", flyIP)
		r.Header.Set("X-Forwarded-For", "203.0.113.99")
		r.Header.Set("User-Agent", agent)
		w := httptest.NewRecorder()
		if fail {
			h.ServeHTTP(failedRedirectWriter{w}, r)
			return
		}
		h.ServeHTTP(w, r)
	}
	check := func(ip string) {
		t.Helper()
		var event map[string]any
		if err := json.Unmarshal(out.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event["client_ip"] != ip || event["short_url_id"] != "one" || event["user_agent"] != agent[:512] ||
			event["status"] != 302.0 || event["nats_calls"] != nil || event["first_byte_ms"] == nil || event["duration_ms"] == nil ||
			event["lookup_ns"] == nil || event["redirect_ns"] == nil || event["lookup_ns"].(float64) > event["redirect_ns"].(float64) {
			t.Fatalf("unexpected redirect event: %s", out.String())
		}
		for _, secret := range []string{"private.example", "private=token", "/u/alias", "203.0.113.99"} {
			if strings.Contains(out.String(), secret) {
				t.Fatalf("leaked %q", secret)
			}
		}
		span.check(t, out.String(), map[string]any{"client_ip": nil, "user_agent": nil, "short_url_id": nil, "nats_calls": nil})
	}
	send("alias", false, "2001:db8::1")
	check("2001:db8::1")
	send("alias", false, "invalid")
	check("192.0.2.1")
	t.Setenv("FLY_APP_NAME", "")
	send("alias", false, "203.0.113.99")
	check("192.0.2.1")

	visits, err := nc.SubscribeSync("svc.shorturl.urls.*")
	if err != nil {
		t.Fatal(err)
	}
	for code, status := range map[string]int{"held": 410, "off": 410, "missing": 404, "alias": 302} {
		send(code, code == "alias", "")
		readEvent(t, out.String(), map[string]any{"status": float64(status), "client_ip": nil, "user_agent": nil, "short_url_id": nil})
	}
	dir.Close()
	send("alias", false, "")
	readEvent(t, out.String(), map[string]any{"status": 503.0, "client_ip": nil, "user_agent": nil})
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	if n, _, err := visits.Pending(); err != nil || n != 0 {
		t.Fatalf("rejected or failed redirects sent %d messages: %v", n, err)
	}
}
