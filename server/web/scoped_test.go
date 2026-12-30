package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"jst_dev/server/articles"
	convo "jst_dev/server/convo/api"
	links "jst_dev/server/urlShort/api"
	"jst_dev/server/who"
	whoAPI "jst_dev/server/who/api"
)

func TestScopedResourcesAndFeeds(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, operator := login("johan-st")
	ctx, id := t.Context(), uuid.NewString()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save, err := m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{Username: "member", Email: "member@example.test", Password: samplePassword})
	must(err)
	must(save())
	must(m.Grants.Assign(ctx, operator, 1, id, "User"))
	member, _ := login("member")
	request("GET", "/admin/users/data", member, "", 403)
	request("POST", "/api/article?owner="+operator, member, "", 403)
	request("POST", "/api/url?owner="+operator, member, `{"targetUrl":"https://example.test"}`, 403)
	request("POST", "/api/url?owner="+id, nil, `{"targetUrl":"https://example.test"}`, 403)
	request("POST", "/api/article?owner="+uuid.NewString(), admin, "", 400)
	w := request("POST", "/api/article?owner="+id, admin, "", 200)
	var article articles.Article
	must(json.Unmarshal(w.Body.Bytes(), &article))
	if article.Owner != id || article.CreatedBy != operator {
		t.Fatal("creation lost article owner or actor")
	}
	a := "/api/article/" + article.Id.String()
	w = request("PUT", a, member, `{"title":"Updated","owner":"fake","created_by":"fake"}`, 200)
	must(json.Unmarshal(w.Body.Bytes(), &article))
	if article.Owner != id || article.CreatedBy != operator {
		t.Fatal("article ownership changed")
	}
	w = request("GET", a+"/revisions", member, "", 200)
	var history []articles.Article
	must(json.Unmarshal(w.Body.Bytes(), &history))
	if len(history) != 2 {
		t.Fatalf("missing revisions %v", history)
	}
	version := a + "/revisions/" + strconv.FormatUint(history[0].Rev, 10)
	w = request("GET", version, member, "", 200)
	if strings.Contains(w.Body.String(), "Updated") {
		t.Fatal("retrieved current version instead of selected revision")
	}
	request("GET", version, nil, "", 401)
	request("GET", a+"/revisions", nil, "", 401)
	request("PUT", a, member, `{"published_at":1}`, 403)
	request("DELETE", a, member, "", 403)
	w = request("POST", "/api/url?owner="+id, admin, `{"targetUrl":"https://example.test","shortCode":"held"}`, 201)
	var link links.ShortUrl
	must(json.Unmarshal(w.Body.Bytes(), &link))
	if link.CreatedBy != id || link.IssuedBy != operator {
		t.Fatal("creation lost link owner or actor")
	}
	u := "/api/url/" + link.ID
	request("GET", "/api/url?createdBy="+operator, member, "", 403)
	for _, path := range []string{"/api/url", u, "/api/auth", "/api/users/" + id} {
		if got := request("GET", path, member, "", 200).Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("%s allowed caching scoped data: %q", path, got)
		}
	}
	request("PUT", u, admin, `{"isActive":false,"moderation":false}`, 200)
	for _, edit := range []string{`{"isActive":true,"moderation":true}`, `{"targetUrl":"https://new.test"}`, `{"shortCode":"other"}`} {
		request("PUT", u, member, edit, 409)
	}
	request("DELETE", u, member, "", 409)
	request("GET", "/u/held", nil, "", 410)
	request("PUT", u, admin, `{"isActive":true}`, 200)
	request("PUT", u, member, `{"isActive":false,"moderation":true}`, 200)
	request("PUT", u, admin, `{"isActive":true}`, 200)
	request("GET", "/u/held", nil, "", 410)
	request("PUT", u, member, `{"isActive":true}`, 200)

	client := func(subject string) *rtClient {
		r := httptest.NewRequest("GET", "/ws", nil)
		c := context.WithValue(ctx, who.ContextKey, whoAPI.User{ID: subject})
		c = context.WithValue(c, sessionExpiryKey{}, time.Now().Unix()+300)
		return &rtClient{id: subject, request: r.WithContext(c), check: m.authorize, visible: map[string]bool{}}
	}
	viewer, guest := client(id), client("")
	kv := func(c *rtClient, bucket, key string, value any) serverKvMsg {
		data, err := json.Marshal(value)
		must(err)
		body, err := json.Marshal(serverKvMsg{Op: "put", Key: key, Value: string(data)})
		must(err)
		frame := serverMsg{Op: "kv_msg", Target: bucket, Data: body}
		var out serverKvMsg
		if c.projectURL(&frame) {
			must(json.Unmarshal(frame.Data, &out))
		}
		return out
	}
	if kv(guest, "url_short", link.ID, link).Op != "" || kv(viewer, "url_short", link.ID, link).Op != "put" {
		t.Fatal("incorrect private record visibility")
	}
	// Use the live private chat path. The directory shows only identifiers,
	// and a moderation update removes a post already delivered to its sender.
	roomID := uuid.NewString()
	chat := chatPath + roomID
	request("POST", chatPath+"request", member, `{"name":"Private","id":"`+roomID+`"}`, 200)
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+chatPath+"live?room="+roomID, http.Header{"Cookie": {member.String()}, "Origin": {srv.URL}})
	must(err)
	defer conn.Close()
	read := func(kind string) chatFrame {
		t.Helper()
		must(conn.SetReadDeadline(time.Now().Add(4 * time.Second)))
		var frame chatFrame
		must(conn.ReadJSON(&frame))
		if frame.Kind != kind {
			t.Fatalf("expected %s, got %+v", kind, frame)
		}
		return frame
	}
	if !read("ready").CanClose {
		t.Fatal("member cannot close joined room")
	}
	must(conn.WriteJSON(chatCommand{Kind: "send", ID: uuid.NewString(), Text: "hello"}))
	read("ack")
	posts := read("update").Messages
	if len(posts) != 1 || !posts[0].Mine {
		t.Fatal("sender identity missing")
	}
	seq := posts[0].Seq
	query := "?message=" + seq
	request("POST", chat+"/hide"+query, admin, "{}", 403)
	request("POST", chat+"/close", admin, "{}", 403)
	request("POST", chat+"/report"+query, admin, "{}", 403)
	request("POST", chat+"/report"+query, member, "{}", 204)
	read("update")
	request("GET", chatPath+"reports", member, "", 403)
	w = request("GET", chatPath+"reports", admin, "", 200)
	var reports []convo.Report
	must(json.Unmarshal(w.Body.Bytes(), &reports))
	if len(reports) != 1 || reports[0].Room != roomID || reports[0].Message != seq || strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), "hello") {
		t.Fatal("report disclosure")
	}
	request("POST", chat+"/hide"+query, member, "{}", 403)
	request("POST", chat+"/hide"+query, admin, "{}", 204)
	if f := read("update"); !f.Reset || len(f.Messages) != 0 {
		t.Fatal("hidden message retained")
	}
	request("POST", chat+"/report", member, "{}", 204)
	read("update")
	request("POST", chat+"/close", member, "{}", 403)
	request("POST", chat+"/close", admin, "{}", 204)
	if f := read("update"); f.CanSend || f.CanClose || len(f.Rooms) != 1 || f.Rooms[0].Status != "closed" {
		t.Fatal("room still open")
	}

	request("POST", "/api/notifications/pause", member, "", 403)
	request("POST", "/api/notifications/pause", admin, "", 204)
	request("POST", "/api/notifications", member, `{"message":"paused"}`, 503)
	request("POST", "/api/notifications", nil, `{"message":"paused"}`, 503)
	request("POST", "/api/notifications/resume", admin, "", 204)
	must(m.Grants.Assign(ctx, operator, 2, id, ""))
	request("POST", "/api/notifications", member, `{"message":"no guest fallback"}`, 403)
	request("GET", a+"/revisions", member, "", 403)
	if kv(viewer, "url_short", link.ID, link).Op != "delete" {
		t.Fatal("revocation retained private records")
	}
}

func TestReportedGameControls(t *testing.T) {
	site, _, _ := accessSite(t)
	player, _ := testBrowser(t, site)
	moderator, login := testBrowser(t, site)
	admin, _ := login("johan-st")
	player("POST", gamePath+"session", nil, "{}", 204)
	w := moderator("POST", gamePath+"create", admin, `{"side":"defenders"}`, 200)
	var room struct{ ID string }
	if json.Unmarshal(w.Body.Bytes(), &room) != nil || room.ID == "" {
		t.Fatal("no room")
	}
	path := gamePath + room.ID + "/"
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	host := signedInGameBrowser(t, srv, admin)
	invite := readGame(t, host.connect(t, room.ID)).Invite
	player("POST", path+"join", nil, `{"token":"`+invite+`"}`, 200)
	player("POST", path+"close", nil, "{}", 403)
	player("POST", path+"revoke_links", nil, "{}", 403)
	moderator("POST", path+"close", admin, "{}", 409)
	moderator("POST", path+"revoke_links", admin, "{}", 200)
	player("POST", path+"report", nil, "{}", 200)
	moderator("POST", path+"close", admin, "{}", 200)
	player("POST", path+"report", nil, "{}", 409)
}

func TestPhosScopePaths(t *testing.T) {
	for route, want := range map[string][]string{
		"/dashboard/frame":                        {"phos", "dashboard"},
		"/dashboard/trace?trace_id=a.b":           {"phos", "trace", "a.b"},
		"/dashboard/stream":                       {"phos", "stream", "live"},
		"/dashboard/live/close?connection_id=c42": {"phos", "stream", "c42"},
	} {
		if got := phosResource(httptest.NewRequest("GET", route, nil)); !slices.Equal(got, want) {
			t.Fatalf("%s got %v", route, got)
		}
	}
}
