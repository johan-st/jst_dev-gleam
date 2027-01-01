package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	ntfyAPI "jst_dev/server/ntfy/api"
	"jst_dev/server/who/api"
)

type publication struct{ topic, title, body, click string }

func startNotificationService(t *testing.T, site *httpServer) <-chan publication {
	t.Helper()
	nc := site.nc
	sent := make(chan publication, 32)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "" {
			t.Error("expected an unprivileged publish")
		}
		if r.URL.Path == "/reject" {
			http.Error(w, "rejected private topic", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent <- publication{r.URL.Path[1:], r.Header.Get("Title"), string(body), r.Header.Get("Click")}
	}))
	t.Cleanup(provider.Close)
	ctx, cancel := context.WithCancel(site.ctx)
	logger := jst_log.NewLogger("notifications", jst_log.DefaultSubjects())
	service, err := ntfy.NewWithConfig(ctx, nc, logger, provider.URL, "site-token")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := nc.Request(ntfyAPI.SubjectUserNotification, []byte("{}"), time.Second)
		if err == nil {
			break
		}
		if !errors.Is(err, nats.ErrNoResponders) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return sent
}

// Use the real HTTP gateway, game workers, notification service and JetStream.
// Only the external ntfy.sh endpoint is replaced.
func notificationSite(t *testing.T) (*httptest.Server, <-chan publication, string, string, func(browser, string)) {
	t.Helper()
	site, _, _ := accessSite(t)
	sent := startNotificationService(t, site)
	srv := httptest.NewServer(site.handler)
	t.Cleanup(srv.Close)
	request, login := testBrowser(t, site)
	admin, alice := login("johan-st")
	w := request("POST", "/admin/users/data?tab=invites", admin, "op=invite&revision=1&role=User&invitation_id=bob-01", 200)
	match := regexp.MustCompile("/join#([A-Z2-7]+)").FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal("no invitation")
	}
	join := url.Values{"token": {match[1]}, "email": {"bob@example.test"}, "username": {"bob"}, "password": {samplePassword}}
	request("POST", "/join/accept", nil, join.Encode(), 200)
	member, bob := login("bob")
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(b browser, id string) {
		cookie := admin
		if id == bob {
			cookie = member
		}
		b.client.Jar.SetCookies(target, []*http.Cookie{{Name: cookieAuth, Value: cookie.Value, Path: "/"}})
	}
	return srv, sent, alice, bob, signIn
}

func (b browser) notifications(t *testing.T, id, method, body string, want int) api.NotificationPreferences {
	t.Helper()
	if method == "PUT" && want == 200 {
		current := b.notifications(t, id, "GET", "", 200)
		body = fmt.Sprintf("{\"revision\":%d,%s", current.Revision, body[1:])
	}
	path := b.server.URL + "/api/users/" + id + "/notifications"
	if method == "POST" {
		path += "/test"
	}
	req, err := http.NewRequest(method, path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != want || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s notifications for %s returned %d, want %d and no-store", method, id, resp.StatusCode, want)
	}
	var result api.NotificationPreferences
	if want == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func nextPublication(t *testing.T, sent <-chan publication, topic, title string) publication {
	t.Helper()
	select {
	case p := <-sent:
		if p.topic != topic || p.title != title {
			t.Fatalf("unexpected destination or title: %+v", p)
		}
		return p
	case <-time.After(4 * time.Second):
		t.Fatal("notification never reached the local publisher")
		return publication{}
	}
}

func TestProfileNotifications(t *testing.T) {
	srv, sent, alice, bob, signIn := notificationSite(t)
	a, b := guest(t, srv), guest(t, srv)
	signIn(a, alice)
	for _, method := range []string{"GET", "PUT", "POST"} {
		b.notifications(t, alice, method, "{}", 401)
		a.notifications(t, bob, method, "{}", 403)
	}
	signIn(b, bob)
	first := a.notifications(t, alice, "GET", "", 200)
	second := b.notifications(t, bob, "GET", "", 200)
	if _, err := uuid.Parse(strings.TrimPrefix(first.Topic, "jst-")); err != nil || first.Topic == second.Topic || first.Enabled {
		t.Fatal("expected a random, distinct, opt-in topic")
	}
	if a.notifications(t, alice, "GET", "", 200) != first {
		t.Fatal("topic changed on reload")
	}
	a.notifications(t, alice, "POST", "{}", 409)
	for _, invalid := range []string{"", "static", "a,b", "a/b", "foo?email=bar", "a b", "https://ntfy.sh/x", strings.Repeat("a", 65)} {
		a.notifications(t, alice, "PUT", fmt.Sprintf(`{"topic":%q,"enabled":true}`, invalid), 400)
	}
	a.notifications(t, alice, "PUT", `{"topic":"x","user_id":"bob","enabled":true}`, 400)
	if a.notifications(t, alice, "GET", "", 200) != first {
		t.Fatal("invalid update changed the topic")
	}
	prefs := a.notifications(t, alice, "PUT", `{"topic":"A_1-topic","enabled":true}`, 200)
	if !prefs.Enabled || prefs.Topic != "A_1-topic" || a.notifications(t, alice, "GET", "", 200) != prefs {
		t.Fatal("preferences not saved")
	}
	a.notifications(t, alice, "POST", `{"user_id":"bob","topic":"redirect","message":"override"}`, 204)
	p := nextPublication(t, sent, prefs.Topic, "jst.dev")
	if strings.Contains(p.body, "override") || b.notifications(t, bob, "GET", "", 200) != second {
		t.Fatal("test used client data or changed another account")
	}
	a.notifications(t, alice, "PUT", `{"topic":"reject","enabled":true}`, 200)
	a.notifications(t, alice, "POST", "{}", 502)
	a.notifications(t, alice, "PUT", `{"topic":"off","enabled":false}`, 200)
	stale, err := json.Marshal(prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.notifications(t, alice, "PUT", string(stale), 409)
	if a.notifications(t, alice, "GET", "", 200).Enabled {
		t.Fatal("stale tab reversed opt-out")
	}
	a.notifications(t, alice, "POST", "{}", 409)
	if len(sent) != 0 {
		t.Fatal("disabled notifications must not be published")
	}
}

func TestHnefataflTurnNotifications(t *testing.T) {
	srv, sent, alice, bob, signIn := notificationSite(t)
	host, other := guest(t, srv), guest(t, srv)
	signIn(host, alice)
	signIn(other, bob)
	host.notifications(t, alice, "PUT", `{"topic":"defence","enabled":true}`, 200)
	other.notifications(t, bob, "PUT", `{"topic":"attack","enabled":true}`, 200)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	start := readGame(t, host.connect(t, id))
	join := `{"token":"` + start.Invite + `"}`
	other.post(t, id+"/join", join, 200)
	other.post(t, id+"/join", join, 200)
	first := nextPublication(t, sent, "defence", "Hnefatafl")
	if first.click != "https://jst.dev/games/hnefatafl/"+id || strings.Contains(first.body, start.Invite) || !strings.Contains(first.body, "defenders") {
		t.Fatalf("bad opening alert: %+v", first)
	}
	// No turn on a rejected move. playDraw retries the first accepted move.
	move := `{"round":1,"from":"E3","to":"D3","command_id":"0","expected_move":0}`
	other.post(t, id+"/move", move, 409)
	host.post(t, id+"/move", move, 200)
	nextPublication(t, sent, "attack", "Hnefatafl")
	host.notifications(t, alice, "PUT", `{"topic":"new-topic","enabled":true}`, 200)
	playDraw(t, id, 1, host, other)
	// Moves 2 through 9 each start a turn. Move 10 finishes the match.
	for range 4 {
		nextPublication(t, sent, "new-topic", "Hnefatafl")
		nextPublication(t, sent, "attack", "Hnefatafl")
	}
	host.post(t, id+"/rematch", `{"round":1,"action":"offer","rematch_version":0}`, 200)
	other.post(t, id+"/rematch", `{"round":1,"action":"accept","rematch_version":1}`, 200)
	nextPublication(t, sent, "attack", "Hnefatafl")
	host.notifications(t, alice, "PUT", `{"topic":"new-topic","enabled":false}`, 200)
	other.post(t, id+"/move", strings.Replace(move, `"round":1`, `"round":2`, 1), 200)
	// A synchronous send fences earlier publishes through the same endpoint.
	other.notifications(t, bob, "POST", "{}", 204)
	nextPublication(t, sent, "attack", "jst.dev")
}

func TestHnefataflGuestSeatNotifications(t *testing.T) {
	srv, sent, alice, bob, signIn := notificationSite(t)
	host, other, account := guest(t, srv), guest(t, srv), guest(t, srv)
	signIn(host, bob)
	signIn(account, alice)
	account.notifications(t, alice, "PUT", `{"topic":"alice-topic","enabled":true}`, 200)
	host.post(t, "create", `{"side":"defenders","user_id":"alice"}`, 400)
	var room struct{ ID string }
	if err := json.Unmarshal([]byte(host.post(t, "create", `{"side":"attackers"}`, 200)), &room); err != nil {
		t.Fatal(err)
	}
	id := room.ID
	start := readGame(t, host.connect(t, id))
	other.post(t, id+"/join", `{"token":"`+start.Invite+`"}`, 200)
	signIn(other, alice)
	// A signed-in move can link an old guest seat, but a second browser
	// signed into the same account still has no right to move.
	move := `{"from":"E3","to":"D3","command_id":"1","expected_move":0}`
	account.post(t, id+"/move", move, 403)
	other.post(t, id+"/move", move, 200)
	account.notifications(t, alice, "POST", "{}", 204)
	nextPublication(t, sent, "alice-topic", "jst.dev")
	host.post(t, id+"/move", `{"from":"E2","to":"C2","command_id":"2","expected_move":1}`, 200)
	nextPublication(t, sent, "alice-topic", "Hnefatafl")
}
