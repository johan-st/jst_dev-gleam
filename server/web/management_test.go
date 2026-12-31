package web

import (
	"bufio"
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
	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/internal/roomspace"
	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	"jst_dev/server/urlShort"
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
	urls, err := urlShort.New(ctx, &urlShort.Conf{NatsConn: nc, Logger: logger, Store: "kv"})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	storage, err := roomspace.Open(ctx, nc)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	games, err := hnefatafl.NewWithStorage(ctx, nc, storage)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 3)
	for _, run := range []func(context.Context) error{users.Run, urls.Run, games.Run} {
		go func() { done <- run(ctx) }()
	}
	t.Cleanup(func() {
		cancel()
		for range 3 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	})
	deadline := time.Now().Add(4 * time.Second)
	for _, subject := range []string{"svc.who.auth.login", "svc.shorturl.urls.create", "svc.game.hnefatafl.create"} {
		for !broker.GlobalAccount().SubscriptionInterest(subject) {
			if time.Now().After(deadline) {
				t.Fatal("service timeout", subject)
			}
			time.Sleep(time.Millisecond)
		}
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
	management := Management{Users: users, Grants: store, RoomStorage: storage}
	repo, err := articles.OpenStore(ctx, nc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(repo.Close)
	site, err := New(ctx, nc, secret, logger, repo, false, 0, "18409", nil, management)
	if err != nil {
		t.Fatal(err)
	}
	return site, management, secret
}

type testRequest func(method, path string, cookie *http.Cookie, body string, want int) *httptest.ResponseRecorder

func testBrowser(t *testing.T, site *httpServer) (testRequest, func(string) (*http.Cookie, string)) {
	t.Helper()
	var game *http.Cookie
	request := func(method, path string, cookie *http.Cookie, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/admin/") || strings.HasPrefix(path, "/join") {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if game != nil {
			r.AddCookie(game)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		site.handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, want)
		}
		if path == gamePath+"session" && game == nil {
			game = w.Result().Cookies()[0]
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
	return request, login
}

func TestUserManagement(t *testing.T) {
	site, m, secret := accessSite(t)
	request, login := testBrowser(t, site)
	admin, id := login("johan-st")
	const path = "/admin/users/data"
	request("GET", path, nil, "", http.StatusUnauthorized)
	w := request("GET", path, admin, "", http.StatusOK)
	if !strings.Contains(w.Body.String(), "johan-st") || strings.Contains(w.Body.String(), "argon2id") {
		t.Fatal("expected a filtered directory")
	}
	request("POST", path+"?tab=roles", admin, "op=role&revision=1&role=Writer&act=article.create&delegate=phos.view", http.StatusOK)
	request("POST", path, admin, "op=assign&revision=2&id="+id+"&role=User", 403)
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
	const actions = path + "?tab=actions"
	request("GET", actions, nil, "", 401)
	request("GET", actions, writer, "", 403)
	w = request("GET", actions, admin, "", 200)
	var page managementPage
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Tab != "actions" ||
		!slices.Equal(page.Catalog, access.Catalog()) || len(page.Roles) != page.RoleCount ||
		len(page.Holders) != 4 || !slices.Equal(page.Holders[0].Act, access.Catalog()) ||
		!slices.Equal(page.Holders[0].Delegate, access.Catalog()) || page.Holders[1].Name != "Guest game sessions" ||
		!slices.Contains(page.Holders[1].Act, rights.GameLive) || page.Holders[2].Name != "Guest chat sessions" ||
		!slices.Contains(page.Holders[2].Act, rights.ChatSend) || slices.Contains(page.Holders[2].Act, rights.ChatRespond) ||
		page.Holders[3].Name != "writer" || !slices.Equal(page.Holders[3].Act, []string{rights.Create}) ||
		!slices.Equal(page.Holders[3].Delegate, []string{rights.ViewPhos}) {
		t.Fatal("incomplete or incorrect action directory")
	}
	request("GET", "/admin/users?tab=roles", writer, "", http.StatusOK)
	request("GET", path, writer, "", 403)
	request("GET", "/admin/users/live", writer, "", 403)
	request("GET", "/dashboard/stream", writer, "", 403)
	request("POST", path, writer, "op=assign&revision=4&id="+writerID+"&role=User", 403)
	// A signed-in author without profile permissions cannot use the personal topic.
	settings := "/api/users/" + writerID + "/notifications"
	request("GET", settings, writer, "", 403)
	request("PUT", settings, writer, "{}", 403)
	request("POST", settings+"/test", writer, "{}", 403)
	receipt := request("POST", "/api/article", writer, "", 200)
	var created articles.Article
	if json.Unmarshal(receipt.Body.Bytes(), &created) != nil || created.Rev == 0 || created.Title != "" || created.Content != "" {
		t.Fatal("create-only grant returned draft data")
	}
	request("GET", "/api/article/"+created.Id.String(), writer, "", 404)
	request("POST", path, admin, "op=assign&revision=4&id="+writerID+"&role=", http.StatusOK)
	if strings.Contains(request("GET", actions, admin, "", 200).Body.String(), `"Name":"writer"`) {
		t.Fatal("revoked holder still listed")
	}
	request("POST", "/api/article", writer, "", 403)
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, whoAPI.JwtClaims{
		Permissions:    whoAPI.Permissions{"post_edit_any", "articles.create", "articles.edit", "articles.publish", "users.manage", "phos.view"},
		StandardClaims: jwt.StandardClaims{Audience: audience, Subject: writerID, ExpiresAt: time.Now().Add(time.Hour).Unix()},
	})
	raw, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	stale := &http.Cookie{Name: cookieAuth, Value: raw}
	request("GET", "/admin/users?tab=people", stale, "", http.StatusOK)
	request("GET", path, stale, "", 403)
	request("POST", "/api/article", stale, "", 403)
	request("GET", "/api/article/"+created.Id.String(), stale, "", 404)
	request("GET", "/api/article/"+created.Id.String()+"/revisions", stale, "", 403)
	request("GET", "/dashboard", stale, "", http.StatusOK)
	request("GET", "/dashboard/frame", stale, "", http.StatusForbidden)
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
	request("POST", path+"?tab=roles", admin, "op=remove&revision="+strconv.FormatUint(d.Revision, 10)+"&role=Writer", http.StatusOK)
}

// The in-memory directory is a projection of the current viewer's grants.
// It must be safe to switch tabs without fetching or exposing another scope.
func TestAccessModel(t *testing.T) {
	site, _, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, _ := login("johan-st")
	const path = "/admin/users/data"
	read := func(method string, cookie *http.Cookie, body string, status int) managementPage {
		t.Helper()
		w := request(method, path, cookie, body, status)
		if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("expected a private same-origin snapshot")
		}
		var p managementPage
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(w.Body.String(), "argon2id") || strings.Contains(w.Body.String(), "Digest") {
			t.Fatal("unexpected secret in directory")
		}
		return p
	}
	request("GET", path, nil, "", 401)
	p := read("GET", admin, "", 200)
	if p.Revision != "1" || len(p.People) != 1 || len(p.Roles) != 1 || !slices.Equal(p.Available, []string{"User"}) || p.Roles[0].Name != "User" || p.Roles[0].Custom ||
		len(p.Holders) < 1 || !slices.Equal(p.Holders[0].Act, access.Catalog()) || !slices.Equal(p.Delegations, access.Catalog()) {
		t.Fatal("missing data for one or more tabs")
	}
	r := httptest.NewRequest("POST", path, strings.NewReader("op=role&revision=1&role=No"))
	r.AddCookie(admin)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	site.handler.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("cross-origin write accepted")
	}
	p = read("POST", admin, "op=role&revision=1&role=Recruiter&act=invitation.create", 200)
	if p.Revision != "2" || p.Notice == "" || len(p.Roles) != 2 {
		t.Fatal("write did not return the new snapshot")
	}
	p = read("POST", admin, "op=remove&revision=1&role=Recruiter", 409)
	if p.Problem == "" || p.Revision != "2" || len(p.Roles) != 2 {
		t.Fatal("stale mutation did not return current directory")
	}
	p = read("POST", admin, "op=invite&revision=2&role=Recruiter&email=staff%40example.test", 200)
	token := strings.TrimPrefix(p.Link, "/join#")
	if token == "" || len(p.Invites) != 1 || read("GET", admin, "", 200).Link != "" {
		t.Fatal("receipt missing or reused")
	}
	request("POST", "/join/accept", nil, url.Values{
		"token": {token}, "email": {"staff@example.test"}, "username": {"staff"}, "password": {samplePassword},
	}.Encode(), 200)
	staff, id := login("staff")
	p = read("POST", admin, "op=invite&revision=4&role=User&email=other%40example.test", 200)
	if len(p.Invites) != 1 || len(p.People) != 2 || p.PeopleCount != 2 {
		t.Fatal("incomplete directory")
	}
	p = read("GET", staff, "", 200)
	if p.Subject != id || p.CanManage || !p.CanInvite || p.Tab != "invites" || p.PeopleCount != 0 ||
		len(p.People) != 0 || len(p.Invites) != 0 || len(p.Holders) != 3 || p.Holders[0].Name != "" ||
		p.Holders[1].Name != "Guest game sessions" || p.Holders[2].Name != "Guest chat sessions" {
		t.Fatal("inviter can see other users or their invitations")
	}
	request("POST", path, staff, "op=role&role=Bad&revision=5&act=user.assign", 403)
	read("POST", admin, "op=assign&revision=5&id="+id+"&role=", 200)
	request("GET", path, staff, "", 403)
}

func TestPrivateAccessStream(t *testing.T) {
	site, _, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, id := login("johan-st")
	const path = "/admin/users/live?tab=roles"
	request("GET", path, nil, "", http.StatusUnauthorized)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := httptest.NewServer(site.handler)
	defer s.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(admin)
	base := site.nc.NumSubscriptions()
	response, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "private, no-store" ||
		response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal("expected a private stream")
	}
	next := func(scanner *bufio.Scanner) managementPage {
		t.Helper()
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				var p managementPage
				if err := json.Unmarshal([]byte(data), &p); err != nil {
					t.Fatal(err)
				}
				return p
			}
		}
		t.Fatal("missing snapshot", scanner.Err())
		return managementPage{}
	}
	first := bufio.NewScanner(response.Body)
	if p := next(first); p.Tab != "roles" || p.Revision != "1" || len(p.Roles) != 1 {
		t.Fatal("missing initial roles")
	}
	second, err := s.Client().Do(req.Clone(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Body.Close()
	if second.StatusCode != 200 {
		t.Fatal(second.Status)
	}
	other := bufio.NewScanner(second.Body)
	if p := next(other); p.Revision != "1" || p.RoleCount != 1 {
		t.Fatal("missing second initial snapshot")
	}
	if got := site.nc.NumSubscriptions() - base; got != 2 {
		t.Errorf("two Users & roles tabs added %d NATS subscriptions, want two shared subscriptions", got)
	}
	request("POST", "/admin/users/data", admin, "op=role&revision=1&role=Live&act=profile.read", 200)
	for _, tab := range []*bufio.Scanner{first, other} {
		if p := next(tab); p.Revision != "2" || p.RoleCount != 2 || !slices.Contains(p.Available, "Live") {
			t.Fatal("did not receive the new projection")
		}
	}
	// The remaining tab must still see Who updates at the same Scion revision.
	second.Body.Close()
	request("PUT", "/api/users/"+id, admin, `{"username":"updated"}`, 200)
	if p := next(first); p.Revision != "2" || len(p.People) != 1 || p.People[0].Username != "updated" {
		t.Fatal("remaining tab missed profile update")
	}
	cancel()
	waitForSubscriptions(t, site.nc, base)
}

func TestSPADocumentsAreIndependentOfSession(t *testing.T) {
	site, _, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, _ := login("johan-st")
	shell := request("GET", "/", nil, "", http.StatusOK).Body.String()
	if !strings.Contains(shell, `id="app"`) || !strings.Contains(shell, `src="/static/jst_lustre.min.mjs"`) ||
		strings.Contains(shell, "access-data") || strings.Contains(shell, "johan-st") {
		t.Fatal("expected the public Lustre shell with no embedded private data")
	}
	for _, cookie := range []*http.Cookie{nil, {Name: cookieAuth, Value: "invalid"}, admin} {
		for _, url := range []string{
			"/admin/users", "/admin/users?tab=people", "/admin/users?tab=roles",
			"/admin/users?tab=actions", "/admin/users?tab=invites", "/join", "/join/accept",
			"/dashboard", "/dashboard/", "/dashboard?trace_id=abc",
		} {
			w := request("GET", url, cookie, "", http.StatusOK)
			if w.Body.String() != shell || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("%s bypassed the SPA", url)
			}
			if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatalf("missing privacy headers for %s", url)
			}
		}
	}
	request("GET", "/admin/users/data", nil, "", http.StatusUnauthorized)
	request("POST", "/admin/users/data", nil, "op=role&role=Example", http.StatusUnauthorized)
	request("GET", "/admin/users/live", nil, "", http.StatusUnauthorized)
	request("POST", "/admin/users", admin, "op=role&role=Example", http.StatusMethodNotAllowed)
	reply := request("POST", "/join/accept", nil, "token=invalid", http.StatusBadRequest)
	if reply.Header().Get("Content-Type") != "application/json" || !json.Valid(reply.Body.Bytes()) {
		t.Fatal("invitation errors must be returned to Lustre as JSON")
	}
}

func TestArticleAuthority(t *testing.T) {
	draft := articles.Article{Title: "draft"}
	published := draft
	published.PublishedAt = 123
	changed := published
	changed.Title = "changed"
	if !slices.Equal(articleActions(draft, draft), []string{rights.Edit}) ||
		!slices.Equal(articleActions(draft, published), []string{rights.Publish}) ||
		!slices.Equal(articleActions(published, draft), []string{rights.Publish}) ||
		!slices.Equal(articleActions(published, changed), []string{rights.Edit, rights.Publish}) ||
		!slices.Equal(articleActions(draft, changed), []string{rights.Edit, rights.Publish}) {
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
	go recheckStream(ctx, cancel, func(context.Context) error { return rights.ErrDenied }, time.Millisecond)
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
	// Keep site and personal notification delivery on loopback.
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer sink.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	notifier, err := ntfy.NewWithConfig(ctx, site.nc, jst_log.NewLogger("local-ntfy", jst_log.DefaultSubjects()), sink.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- notifier.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	for _, name := range []string{"jst_lustre.min.css", "jst_lustre.min.mjs"} {
		file := filepath.Join(assets, name)
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
		site.mux.HandleFunc("GET /static/"+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, file) })
	}
	port := os.Getenv("JST_REVIEW_PORT")
	if port == "" {
		port = "18409"
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: site.handler, ReadHeaderTimeout: 4 * time.Second}
	defer app.Close()
	go app.Serve(listener)
	t.Logf("Review at http://%s/", listener.Addr())
	for end := time.Now().Add(2 * time.Hour); time.Now().Before(end); {
		if _, err := os.Stat(filepath.Join(assets, "done")); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}
