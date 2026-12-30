package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	whoAPI "jst_dev/server/who/api"
)

// Exercise both protocols through the real JWT and Scion boundary.
func TestArticleAudiences(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, owner := login("johan-st")
	var a articles.Article
	if err := json.Unmarshal(request("POST", "/api/article", admin, "", 200).Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	key := a.Id.String()
	path := "/api/article/" + key
	request("PUT", path, admin, `{"content":"private body"}`, 200)
	id := uuid.NewString()
	save, err := m.Users.PrepareRegistration(t.Context(), id, whoAPI.UserCreateRequest{Username: "viewer", Email: "viewer@example.test", Password: samplePassword})
	if err != nil {
		t.Fatal(err)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
	cookie, _ := login("viewer")
	srv := httptest.NewServer(site.handler)
	t.Cleanup(srv.Close)
	connect := func(cookie *http.Cookie, op, cursor string) *websocket.Conn {
		t.Helper()
		h := http.Header{"Origin": {srv.URL}}
		if cookie != nil {
			h.Set("Cookie", cookie.String())
		}
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", h)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		data, _ := json.Marshal(map[string]any{"cursor": cursor, "editor": true})
		if err = c.WriteJSON(clientMsg{Op: op, Target: "article", Data: data}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	ready := func(c *websocket.Conn) string { return readKV(t, c, "article", "in_sync", "").Cursor }
	public := connect(nil, "article_watch", "")
	publicCursor := ready(public)
	legacy := connect(cookie, "kv_sub", "")
	ready(legacy)
	if err = m.Grants.AddRole(t.Context(), owner, 1, rights.Role{Name: "Publisher", Act: []string{rights.Publish}}); err != nil {
		t.Fatal(err)
	}
	if err = m.Grants.Assign(t.Context(), owner, 2, id, "Publisher"); err != nil {
		t.Fatal(err)
	}
	c := connect(cookie, "article_watch", publicCursor)
	if readSite(t, c).Op != "article_reset" {
		t.Fatal("accepted cross-audience cursor")
	}
	if strings.Contains(readKV(t, c, "article", "put", key).Value, "private body") {
		t.Fatal("body on index")
	}
	editorCursor := ready(c)
	focus := clientMsg{Op: "article_focus", Target: "article", Data: json.RawMessage(`{"key":"` + key + `"}`)}
	if err = c.WriteJSON(focus); err != nil {
		t.Fatal(err)
	}
	if msg := readSite(t, c); msg.Op != "article_body" || !strings.Contains(string(msg.Data), "private body") {
		t.Fatal("missing focus")
	}
	v75 := connect(cookie, "kv_sub", "")
	if !strings.Contains(readKV(t, v75, "article", "put", key).Value, "private body") {
		t.Fatal("editor legacy missing body")
	}
	ready(v75)
	if err = m.Grants.Assign(t.Context(), owner, 3, id, "Member"); err != nil {
		t.Fatal(err)
	}
	request("PUT", path, admin, `{"title":"revoked"}`, 200)
	for _, socket := range []*websocket.Conn{c, v75} {
		socket.SetReadDeadline(time.Now().Add(4 * time.Second))
		_, _, err := socket.ReadMessage()
		if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
			t.Fatalf("expected revocation, got %v", err)
		}
	}
	denied := connect(cookie, "article_watch", editorCursor)
	if readSite(t, denied).Op != "article_reset" {
		t.Fatal("resumed editor cursor after revocation")
	}
	ready(denied)
	if err = denied.WriteJSON(focus); err != nil {
		t.Fatal(err)
	}
	request("PUT", path, admin, `{"content":"now public","published_at":1}`, 200)
	published := readKV(t, public, "article", "put", key)
	if published.Cursor == "" || strings.Contains(published.Value, "now public") {
		t.Fatal("bad public metadata")
	}
	if !strings.Contains(readKV(t, legacy, "article", "put", key).Value, "now public") {
		t.Fatal("legacy leaked draft or missed publication")
	}
	if msg := readSite(t, denied); strings.Contains(string(msg.Data), "private body") {
		t.Fatal("private body leaked")
	}
	request("PUT", path, admin, `{"published_at":0}`, 200)
	readKV(t, legacy, "article", "delete", key)
	readKV(t, public, "article", "delete", key)
	resume := connect(nil, "article_watch", published.Cursor)
	readKV(t, resume, "article", "delete", key)
	token := ready(resume)
	if token == "" || token == published.Cursor {
		t.Fatal("unpublish did not advance cursor")
	}
	ready(connect(nil, "article_watch", token))
}
