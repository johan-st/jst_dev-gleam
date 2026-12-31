package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	links "jst_dev/server/urlShort/api"
	whoAPI "jst_dev/server/who/api"
)

// Keep one browser session alive while a manager repeatedly changes its role.
// Every request runs through the real HTTP boundary and local services.
func TestServiceBoundaries(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, owner := login("johan-st")
	ctx, id := t.Context(), uuid.NewString()
	save, err := m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{
		Username: "visitor", Email: "visitor@example.test", Password: samplePassword,
		FirstName: "Private", LastName: "Metadata", Birthday: "2000-01-03",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	user, subject := login("visitor")
	if subject != id {
		t.Fatal("wrong test identity")
	}
	revision := uint64(1)
	set := func(name string, actions ...string) {
		t.Helper()
		if len(actions) > 0 {
			if err := m.Grants.AddRole(ctx, owner, revision, rights.Role{Name: name, Act: actions}); err != nil {
				t.Fatal(err)
			}
			revision++
		}
		if err := m.Grants.Assign(ctx, owner, revision, id, name); err != nil {
			t.Fatal(err)
		}
		revision++
	}

	profile := "/api/users/" + id
	request("GET", profile, nil, "", 401)
	request("PUT", profile, nil, `{"unlisted":true}`, 401)
	request("GET", profile, admin, "", 403)
	request("PUT", profile, admin, `{"unlisted":true}`, 403)
	request("GET", profile, user, "", 403)
	request("PUT", profile, admin, `{"username":"no"}`, 403)
	set("Reader", rights.ProfileRead)
	request("GET", profile, user, "", 200)
	request("PUT", profile, user, `{"unlisted":true}`, 403)
	request("PUT", profile, user, `{"username":"updated"}`, 403)
	request("PUT", profile, user, `{"birthday":""}`, 403)
	set("Editor of own profile", rights.ProfileEdit)
	request("GET", profile, user, "", 403)
	private := request("PUT", profile, user, `{"unlisted":true}`, 200)
	if !strings.Contains(private.Body.String(), `"unlisted":true`) || strings.Contains(private.Body.String(), "visitor") ||
		strings.Contains(private.Body.String(), "Private") || strings.Contains(private.Body.String(), "Metadata") || strings.Contains(private.Body.String(), "2000-01-03") {
		t.Fatal("expected only the submitted preference")
	}
	password := `"oldPassword":"` + samplePassword + `","password":"replacement-password1"`
	request("PUT", profile, user, `{"username":"updated",`+password+`}`, 403)
	w := request("PUT", profile, user, `{"username":"updated"}`, 200)
	if strings.Contains(w.Body.String(), "visitor@example.test") || strings.Contains(w.Body.String(), "unlisted") {
		t.Fatal("write leaked unchanged profile fields")
	}
	set("Password", rights.ProfilePassword)
	request("PUT", profile, user, `{"unlisted":false,`+password+`}`, 403)
	request("PUT", profile, user, `{"email":"changed@example.test",`+password+`}`, 403)
	request("PUT", profile, user, `{"firstName":"New",`+password+`}`, 403)
	request("PUT", profile, user, `{"oldPassword":"incorrect","password":"other-password1"}`, 400)
	for candidate, hint := range map[string]string{"small1!": "too short", "abcdefgh!": "one number", "abcdefg1": "one special character"} {
		w = request("PUT", profile, user, `{"oldPassword":"`+samplePassword+`","password":"`+candidate+`"}`, 400)
		if !strings.Contains(w.Body.String(), hint) || strings.Contains(w.Body.String(), candidate) {
			t.Fatal("expected a safe, specific password error")
		}
	}
	w = request("PUT", profile, user, "{"+password+"}", 200)
	if !strings.Contains(w.Body.String(), `"passwordChanged":true`) || strings.Contains(w.Body.String(), "updated") {
		t.Fatal("password response")
	}

	create := func(cookie *http.Cookie, code string, status int) links.ShortUrl {
		t.Helper()
		body := `{"targetUrl":"https://example.test","shortCode":"` + code + `","createdBy":"` + owner + `"}`
		w := request("POST", "/api/url", cookie, body, status)
		var link links.ShortUrl
		if status == 201 && (json.Unmarshal(w.Body.Bytes(), &link) != nil || link.ID == "") {
			t.Fatal("missing short link")
		}
		return link
	}
	guest := create(nil, "anon", 201)
	if guest.CreatedBy != "" {
		t.Fatal("guest forged the owner")
	}
	request("DELETE", "/api/url/"+guest.ID, admin, "", 200)
	create(user, "mine", 403)
	set("Link creator", rights.URLCreate)
	link := create(user, "mine", 201)
	if link.CreatedBy != id {
		t.Fatal("incorrect link owner")
	}
	url := "/api/url/" + link.ID
	toggle := `{"isActive":false}`
	request("PUT", url, nil, toggle, 401)
	request("GET", url, nil, "", 401)
	request("GET", url, user, "", 403)
	request("PUT", url, admin, toggle, 200)
	request("GET", "/u/mine", nil, "", 410)
	request("PUT", url, admin, `{"isActive":true}`, 200)
	request("PUT", url, user, toggle, 403)
	set("Link editor", rights.URLEdit)
	request("PUT", url, user, toggle, 403)
	request("PUT", url, user, `{"targetUrl":"https://other.example.test"}`, 204)
	set("Link disabler", rights.URLDisable, rights.URLRead)
	request("PUT", url, user, `{"isActive":false,"targetUrl":"https://other.example.test"}`, 403)
	request("PUT", url, user, toggle, 200)
	request("DELETE", url, user, "", 403)
	set("Link remover", rights.URLDelete)
	request("PUT", url, user, toggle, 403)
	request("DELETE", url, user, "", 200)

	w = request("POST", "/api/article", admin, "", 200)
	var draft articles.Article
	if json.Unmarshal(w.Body.Bytes(), &draft) != nil || draft.Id == uuid.Nil {
		t.Fatal("missing article")
	}
	article := "/api/article/" + draft.Id.String()
	request("GET", article, nil, "", 404)
	oldVersion := article + "/revisions/" + strconv.FormatUint(draft.Rev, 10)
	if draft.Rev == 0 {
		t.Fatal("zero create revision")
	}
	for _, viewer := range []*http.Cookie{nil, user} {
		page := request("GET", "/api/article", viewer, "", 200)
		if strings.Contains(page.Body.String(), draft.Id.String()) || page.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("draft in public catalog or cacheable response")
		}
	}
	request("GET", oldVersion, nil, "", 401)
	request("GET", oldVersion, user, "", 403)
	request("GET", article+"/revisions", nil, "", 401)
	request("GET", article+"/revisions", user, "", 403)
	request("GET", article, user, "", 404)
	request("PUT", article, user, `{"title":"blocked"}`, 403)
	set("Publisher", rights.Publish)
	request("GET", article, user, "", 404)
	request("GET", article+"/revisions", user, "", 403)
	request("PUT", article, user, `{"title":"changed","published_at":1}`, 403)
	stale, err := site.articleRepo.Current(t.Context(), draft.Id.String())
	if err != nil {
		t.Fatal(err)
	}
	request("PUT", article, user, `{"published_at":1}`, 200)
	request("GET", article, nil, "", 200)
	if err := site.articleRepo.Remove(ctx, draft.Id.String(), draft.Rev); !errors.Is(err, articles.ErrConflict) {
		t.Fatal("stale delete", err)
	}
	request("GET", article+"/revisions", nil, "", 401)
	stale.Title = "old draft"
	if _, err := site.articleRepo.Save(t.Context(), stale); !errors.Is(err, articles.ErrConflict) {
		t.Fatal("stale draft could overwrite a concurrent publication", err)
	}
	set("Draft editor", rights.Edit)
	request("GET", oldVersion, user, "", 403)
	request("PUT", article, user, `{"title":"changed"}`, 403)
	request("DELETE", article, user, "", 403)
	if err := m.Grants.AddRole(ctx, owner, revision, rights.Role{Name: "Publisher and player", Act: []string{rights.ArticleRead, rights.Edit, rights.Publish, rights.Delete, rights.GameCreate}, Wide: []string{rights.ArticleRead, rights.Edit}}); err != nil {
		t.Fatal(err)
	}
	revision++
	set("Publisher and player")
	var previous articles.Article
	if err := json.Unmarshal(request("GET", oldVersion, user, "", 200).Body.Bytes(), &previous); err != nil || previous.PublishedAt != 0 || previous.Rev != draft.Rev {
		t.Fatal("incorrect history", err)
	}
	request("GET", article+"/revisions/999999", user, "", 404)
	request("PUT", article, user, string(stale.Bytes()), 409)
	request("PUT", article, user, `{"title":"changed"}`, 200)
	request("DELETE", article, user, "", 200)

	// A game session survives a role change. A signed-in user can never
	// fall back to the guest grant when their account lacks an action.
	request("POST", gamePath+"session", nil, "{}", 204)
	w = request("POST", gamePath+"create", user, `{"side":"defenders"}`, 200)
	var game struct{ ID string }
	if json.Unmarshal(w.Body.Bytes(), &game) != nil || game.ID == "" {
		t.Fatal("missing game")
	}
	set("")
	request("POST", gamePath+"create", user, `{"side":"defenders"}`, 403)
	for _, action := range []string{"join", "watch", "move", "rematch", "invite", "accept", "decline", "withdraw", "report", "close", "revoke_links"} {
		request("POST", gamePath+game.ID+"/"+action, user, "{}", 403)
	}
	request("GET", gamePath+game.ID+"/live", user, "", 403)
	request("GET", gamePath+"mine", user, "", 403)
	request("GET", gamePath+"members", user, "", 403)
	request("POST", gamePath+"create", nil, `{"side":"defenders"}`, 403)
	request("POST", gamePath+"create", &http.Cookie{Name: cookieAuth, Value: "invalid"}, `{"side":"defenders"}`, 403)
}
