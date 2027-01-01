package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	"jst_dev/server/who"
	"jst_dev/server/who/api"
)

func TestLocalOrigins(t *testing.T) {
	t.Setenv("PORT", "8081")
	for _, region := range []string{"local", "arn", ""} {
		t.Setenv("FLY_REGION", region)
		origins := AllowedOrigins()
		if !slices.Contains(origins, "https://jst.dev") {
			t.Fatalf("missing production origin in region %q", region)
		}
		for _, host := range []string{"localhost", "127.0.0.1"} {
			// A game socket on a dynamically assigned port can match the request host.
			r := httptest.NewRequest(http.MethodGet, "http://"+host+":43210/live", nil)
			r.Header.Set("Origin", "http://"+r.Host)
			if upgrader.CheckOrigin(r) != (region == "local") {
				t.Errorf("unexpected socket access for %s in region %q", r.Host, region)
			}
			for _, port := range []string{"1234", "8080", "8081"} {
				origin := "http://" + host + ":" + port
				if slices.Contains(origins, origin) != (region == "local") {
					t.Errorf("unexpected access for %s in region %q", origin, region)
				}
			}
		}
	}
}

func TestPreviewOrigins(t *testing.T) {
	t.Setenv("FLY_REGION", "arn")
	const original = "https://jst-dev-preview.fly.dev"
	const second = "https://jst-dev-preview-2.fly.dev"
	for _, test := range []struct{ env, app, origin, link string }{
		{"preview", "jst-dev-preview", original, original},
		{"preview", "jst-dev-preview-2", second, second},
		{"preview", "jst-dev-preview-12", "https://jst-dev-preview-12.fly.dev", "https://jst-dev-preview-12.fly.dev"},
		{"preview", "jst-dev-preview-2.other", original, original},
		{"production", "jst-dev-preview-2", original, "https://jst.dev"},
	} {
		t.Setenv("ENVIRONMENT", test.env)
		t.Setenv("FLY_APP_NAME", test.app)
		if got := siteLink("/games"); got != test.link+"/games" {
			t.Errorf("%s %s generated link %q", test.env, test.app, got)
		}
		for _, origin := range []string{original, second, "https://jst-dev-preview-12.fly.dev", "https://jst-dev-preview-2.other.fly.dev"} {
			r := httptest.NewRequest(http.MethodGet, test.link+"/ws", nil)
			r.Header.Set("Origin", origin)
			if upgrader.CheckOrigin(r) != (origin == test.origin) {
				t.Errorf("%s %s unexpected socket access for %s", test.env, test.app, origin)
			}
		}
	}
}

func TestAuthCookieLifetime(t *testing.T) {
	site, _, secret := accessSite(t)
	request, _ := testBrowser(t, site)
	var cookie *http.Cookie
	for _, step := range []struct{ path, body string }{
		{"/api/auth", `{"username":"johan-st","password":"` + samplePassword + `"}`},
		{"/api/auth/refresh", ""},
	} {
		before := time.Now().Unix()
		w := request("POST", step.path, cookie, step.body, http.StatusOK)
		after := time.Now().Unix()
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != cookieAuth {
			t.Fatalf("%s: expected one login cookie", step.path)
		}
		cookie = cookies[0]
		if cookie.Path != "/" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
			t.Errorf("%s: missing login cookie protections", step.path)
		}
		claims, err := api.VerifyClaims(secret, audience, cookie.Value)
		if err != nil {
			t.Fatal(err)
		}
		var session api.AuthResponse
		if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil {
			t.Fatal(err)
		}
		if session.ExpiresAt != claims.ExpiresAt || cookie.Expires.Unix() != claims.ExpiresAt {
			t.Errorf("%s: response and cookie must match the signed expiry", step.path)
		}
		if age := int64(cookie.MaxAge); age < claims.ExpiresAt-after || age > claims.ExpiresAt-before {
			t.Errorf("%s: cookie lasts %ds, signed session has %ds left", step.path, age, claims.ExpiresAt-after)
		}
	}
}

func TestAuthCookieRejectsExpiredSession(t *testing.T) {
	w := httptest.NewRecorder()
	if err := setAuthCookie(w, "expired", time.Now().Unix()); err == nil {
		t.Fatal("accepted a session at its expiry deadline")
	}
	if w.Header().Get("Set-Cookie") != "" {
		t.Fatal("sent a cookie for an expired session")
	}
}

func TestLoginHTTP(t *testing.T) {
	s, err := ns.NewServer(&ns.Options{
		DontListen: true, JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	defer func() {
		s.Shutdown()
		s.WaitForShutdown()
	}()
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS did not start")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(s))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	logs, err := nc.SubscribeSync("log.test.>")
	if err != nil {
		t.Fatal(err)
	}
	l := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	l.Connect(nc)
	const secret = "test-only-signing-key"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service, err := who.New(ctx, &who.Conf{
		Logger: l, NatsConn: nc, JwtSecret: []byte(secret),
		Pepper: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !s.GlobalAccount().SubscriptionInterest("svc.who.auth.login") {
		if time.Now().After(deadline) {
			t.Fatal("who service not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	request := func(subject string, data any, wantCode string) {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := nc.Request("svc.who.users."+subject, body, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if code := reply.Header.Get(micro.ErrorCodeHeader); code != wantCode {
			t.Fatalf("%s returned %q, want %q", subject, code, wantCode)
		}
	}
	handler := handleAuth(l, nc, secret, Management{}.permissions)
	login := func(password string, want int) string {
		t.Helper()
		data, err := json.Marshal(api.AuthRequest{Username: "test", Password: password})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(data)))
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
		if want == http.StatusOK {
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Value == "" {
				t.Fatal("expected a session cookie")
			}
			return cookies[0].Value
		}
		return ""
	}
	create := api.UserCreateRequest{Username: "test", Email: "test@example.com", Password: "sample-one"}
	request("create", create, "INVALID_REQUEST")
	create.Password = "sample-1"
	request("create", create, "")
	// A second worker joining the same KV must see the account immediately.
	reader, err := who.NewUserRepo(ctx, nc, l)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := reader.GetByUsername(create.Username)
	if err != nil || !strings.HasPrefix(stale.PasswordHash, "argon2id$") {
		t.Fatal("missing peppered account on second worker")
	}
	login("", http.StatusBadRequest)
	token := login(create.Password, http.StatusOK)
	check := authJwt(secret, handleAuthCheck(l, nc, secret))
	for value, want := range map[string]int{token: http.StatusOK, token + "x": http.StatusUnauthorized} {
		r := httptest.NewRequest(http.MethodGet, "/api/auth", nil)
		r.AddCookie(&http.Cookie{Name: cookieAuth, Value: value})
		w := httptest.NewRecorder()
		check.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("session check returned %d, want %d", w.Code, want)
		}
	}
	change := api.UserUpdateRequest{ID: stale.ID, OldPassword: "wrong", Password: "sample-two"}
	request("update", change, "INVALID_REQUEST")
	change.Password = "sample-2"
	request("update", change, "FORBIDDEN")
	change.OldPassword = create.Password
	request("update", change, "")
	if err := reader.Put(stale.ID, stale); err == nil {
		t.Fatal("stale worker overwrote a password change")
	}
	login(create.Password, http.StatusUnauthorized)
	login(change.Password, http.StatusOK)
	request("delete", api.UserDeleteRequest{ID: stale.ID}, "")
	create.Password = "replacement-1"
	request("create", create, "")
	login(change.Password, http.StatusUnauthorized)
	login(create.Password, http.StatusOK)
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	count, _, err := logs.Pending()
	if err != nil || count == 0 {
		t.Fatal("expected authentication logs")
	}
	for range count {
		msg, err := logs.NextMsg(time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for _, sensitive := range []string{create.Password, change.OldPassword, change.Password, token, "argon2id$"} {
			if strings.Contains(string(msg.Data), sensitive) {
				t.Fatal("authentication material published to logs")
			}
		}
	}
}
