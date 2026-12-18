package web

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	"jst_dev/server/core"
	"jst_dev/server/jst_log"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

const samplePassword = "local-sample-only"

func accessSite(t *testing.T) (*httpServer, Management, string) {
	t.Helper()
	t.Setenv("FLY_REGION", "local")
	t.Setenv("PORT", "18409")
	broker, err := ns.NewServer(&ns.Options{JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true, DontListen: true})
	if err != nil {
		t.Fatal(err)
	}
	go broker.Start()
	t.Cleanup(func() { broker.Shutdown(); broker.WaitForShutdown() })
	if !broker.ReadyForConnections(4 * time.Second) {
		t.Fatal("local NATS timeout")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(broker))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	ctx, cancel := context.WithCancel(t.Context())
	logger := jst_log.NewLogger("local-test", jst_log.DefaultSubjects())
	logger.Connect(nc)
	secret := rand.Text()
	users, err := who.New(ctx, &who.Conf{NatsConn: nc, Logger: logger, JwtSecret: []byte(secret), Pepper: base64.StdEncoding.EncodeToString(make([]byte, 32))})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- users.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(4 * time.Second)
	for !broker.GlobalAccount().SubscriptionInterest("svc.who.auth.login") {
		if time.Now().After(deadline) {
			t.Fatal("Who timeout")
		}
		time.Sleep(time.Millisecond)
	}
	body, _ := json.Marshal(whoAPI.UserCreateRequest{Username: "johan-st", Email: "johan-st@example.test", Password: samplePassword})
	reply, err := nc.Request("svc.who.users.create", body, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var u whoAPI.UserFullResponse
	if json.Unmarshal(reply.Data, &u) != nil || u.Username != "johan-st" || u.Email != "johan-st@example.test" {
		t.Fatal("test account missing")
	}
	var key, seed [32]byte
	rand.Read(key[:])
	rand.Read(seed[:])
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	if err = access.Bootstrap(ctx, js, key, seed, u.ID); err != nil {
		t.Fatal(err)
	}
	store, err := access.Open(ctx, js, key)
	if err != nil {
		t.Fatal(err)
	}
	management := Management{Users: users, Grants: store}
	site, err := New(ctx, nc, nc, secret, logger, core.NewRepoInMem[articles.Article](), false, 0, "18409", nil, management)
	if err != nil {
		t.Fatal(err)
	}
	return site, management, secret
}

func TestUserManagement(t *testing.T) {
	site, m, secret := accessSite(t)
	request := func(method, path string, cookie *http.Cookie, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		site.handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, want)
		}
		return w
	}
	login := func(name string) (*http.Cookie, string) {
		t.Helper()
		w := request("POST", "/api/auth", nil, `{"username":"`+name+`","password":"`+samplePassword+`"}`, 200)
		var s struct {
			Subject     string
			Permissions []string
		}
		if json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Subject == "" {
			t.Fatal("login failed")
		}
		if name == "johan-st" && !slices.Equal(s.Permissions, access.Catalog()) {
			t.Fatal(s.Permissions)
		}
		return w.Result().Cookies()[0], s.Subject
	}
	admin, id := login("johan-st")
	const path = "/admin/users"
	request("GET", path, nil, "", 401)
	w := request("GET", path, admin, "", 200)
	if !strings.Contains(w.Body.String(), "johan-st") || strings.Contains(w.Body.String(), "argon2id") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("wrong directory")
	}
	r := httptest.NewRequest("POST", path, strings.NewReader("op=assign"))
	r.AddCookie(admin)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	site.handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross-origin write returned %d", w.Code)
	}
	request("GET", path+"?tab=roles", admin, "", 200)
	request("POST", path+"?tab=roles", admin, "op=role&revision=1&role=Writer&act=articles.create&delegate=phos.view", 303)
	request("POST", path, admin, "op=assign&revision=2&id="+id+"&role=Member", 403)
	w = request("POST", path+"?tab=invites", admin, "op=invite&revision=2&role=Writer&email=writer%40example.test", 200)
	match := regexp.MustCompile(`/join#([A-Z2-7]+)`).FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal("new invitation missing")
	}
	w = request("GET", path+"?tab=invites", admin, "", 200)
	if strings.Contains(w.Body.String(), match[1]) {
		t.Fatal("secret shown twice")
	}
	join := url.Values{"token": {match[1]}, "email": {"writer@example.test"}, "username": {"writer"}, "password": {samplePassword}}
	request("POST", "/join/accept", nil, join.Encode(), 200)
	request("POST", "/join/accept", nil, join.Encode(), 400)
	writer, writerID := login("writer")
	request("GET", path, writer, "", 403)
	request("GET", "/dashboard/stream", writer, "", 403)
	request("POST", path, writer, "op=assign&revision=4&id="+writerID+"&role=Admin", 403)
	request("POST", "/api/article", writer, "", 200)
	request("POST", path, admin, "op=assign&revision=4&id="+writerID+"&role=", 303)
	request("POST", "/api/article", writer, "", 403)
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, whoAPI.JwtClaims{
		Permissions:    whoAPI.Permissions{"post_edit_any", "articles.create", "users.manage", "phos.view"},
		StandardClaims: jwt.StandardClaims{Audience: audience, Subject: writerID, ExpiresAt: time.Now().Add(time.Hour).Unix()},
	})
	raw, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	stale := &http.Cookie{Name: cookieAuth, Value: raw}
	request("GET", path, stale, "", 403)
	request("POST", "/api/article", stale, "", 403)
	request("GET", "/dashboard", stale, "", 403)
	for _, method := range []string{"GET", "POST"} {
		endpoint := "/api/auth"
		if method == "POST" {
			endpoint += "/refresh"
		}
		w = request(method, endpoint, stale, "", 200)
		if !strings.Contains(w.Body.String(), `"permissions":[]`) {
			t.Fatal("stale grants returned")
		}
	}
	d, err := m.Grants.Directory(t.Context(), id)
	if err != nil || len(d.Members) != 1 || len(d.Invitations) != 0 {
		t.Fatal("unexpected final grants", err)
	}
	request("POST", path+"?tab=roles", admin, "op=remove&revision="+strconv.FormatUint(d.Revision, 10)+"&role=Writer", 303)
}

func TestArticleAuthority(t *testing.T) {
	draft := articles.Article{Title: "draft"}
	published := draft
	published.PublishedAt = 123
	changed := published
	changed.Title = "changed"
	edit, publish := whoAPI.Permissions{rights.Edit}, whoAPI.Permissions{rights.Publish}
	if canUpdateArticle(edit, draft, published) || canUpdateArticle(edit, published, changed) || canUpdateArticle(publish, draft, changed) ||
		!canUpdateArticle(publish, draft, published) || !canUpdateArticle(append(edit, rights.Publish), published, changed) {
		t.Fatal("edit/publish separation")
	}
	c := rtClient{caps: publicFeeds()}
	for _, bucket := range []string{"jst_access", "who_users"} {
		if c.isAllowedKV(bucket, ">") {
			t.Fatal("private feed")
		}
	}
}

func TestPhosRevocation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go recheckPhos(ctx, cancel, func(context.Context, string) (whoAPI.Permissions, error) { return whoAPI.Permissions{}, nil }, "viewer", time.Millisecond)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("revocation left stream open")
	}
}

// TestAccessReview is opt-in. It serves the fixture and local frontend assets
// on loopback only. No Fly, shared NATS credentials, or real user records.
func TestAccessReview(t *testing.T) {
	assets := os.Getenv("JST_ACCESS_REVIEW")
	if assets == "" {
		t.Skip("set JST_ACCESS_REVIEW to the local frontend build directory")
	}
	site, _, _ := accessSite(t)
	for _, name := range []string{"jst_lustre.min.css", "jst_lustre.min.mjs"} {
		file := filepath.Join(assets, name)
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
		site.mux.HandleFunc("GET /static/"+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, file) })
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:18409")
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: site.handler, ReadHeaderTimeout: 4 * time.Second}
	defer app.Close()
	go app.Serve(listener)
	t.Log("Review at http://127.0.0.1:18409/")
	for end := time.Now().Add(2 * time.Hour); time.Now().Before(end); {
		if _, err := os.Stat(filepath.Join(assets, "done")); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}
