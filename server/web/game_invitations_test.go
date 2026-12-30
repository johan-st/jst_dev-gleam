package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/games/hnefatafl/api"
	whoAPI "jst_dev/server/who/api"
)

func (b browser) games(t *testing.T) (*websocket.Conn, []hnefatafl.Summary) {
	t.Helper()
	target, _ := url.Parse(b.server.URL + gamePath + "mine")
	socket := b.socket(t, target)
	_ = socket.SetReadDeadline(time.Now().Add(4 * time.Second))
	var rows []hnefatafl.Summary
	if err := socket.ReadJSON(&rows); err != nil || rows == nil {
		t.Fatalf("missing list: %v", err)
	}
	return socket, rows
}

func (b browser) expectGamesDenied(t *testing.T, status int) {
	t.Helper()
	dialer := websocket.Dialer{Jar: b.client.Jar, HandshakeTimeout: 4 * time.Second}
	target := "ws" + strings.TrimPrefix(b.server.URL, "http") + gamePath + "mine"
	conn, resp, err := dialer.Dial(target, http.Header{"Origin": {b.server.URL}})
	if conn != nil {
		conn.Close()
		t.Fatal("unauthorized game directory upgrade")
	}
	if resp == nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("game directory: got %d, want %d", resp.StatusCode, status)
	}
}

func TestMemberGameInvitations(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, actor := login("johan-st")
	srv := httptest.NewServer(site.handler)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	signedIn := func(cookie *http.Cookie) browser {
		return signedInGameBrowser(t, srv, cookie)
	}
	user := func(name string, revision uint64) (*http.Cookie, string) {
		t.Helper()
		id := uuid.NewString()
		create, err := m.Users.PrepareRegistration(t.Context(), id, whoAPI.UserCreateRequest{Username: name, Email: name + "@example.test", Password: samplePassword})
		if err != nil {
			t.Fatal(err)
		}
		if err = create(); err != nil {
			t.Fatal(err)
		}
		if err = m.Grants.Assign(t.Context(), actor, revision, id, "User"); err != nil {
			t.Fatal(err)
		}
		return login(name)
	}
	alice, _ := user("alice", 1)
	bob, bobID := user("bob", 2)
	host, other, outsider := signedIn(alice), signedIn(bob), signedIn(admin)
	request("GET", gamePath+"members", nil, "", 401)
	request("GET", gamePath+"mine", nil, "", 401)
	getChoices := func() []gameMember {
		t.Helper()
		w := request("GET", gamePath+"members", alice, "", 200)
		var choices []gameMember
		decoder := json.NewDecoder(w.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&choices); err != nil || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("expected private username and selection key only", err)
		}
		return choices
	}
	choices := getChoices()
	if len(choices) != 2 || choices[0].Username != "bob" || choices[1].Username != "johan-st" || choices[0].Key == "" {
		t.Fatal("wrong invite choices")
	}
	host.post(t, "create", `{"side":"attackers","username":"bob","member_key":"`+choices[1].Key+`"}`, 409)
	visitor := guest(t, srv)
	visitor.post(t, "create", `{"side":"attackers","username":"bob"}`, 403)
	host.post(t, "create", `{"side":"attackers","username":"alice"}`, 409)
	host.post(t, "create", `{"side":"attackers","username":"unknown"}`, 409)
	mine, rows := host.games(t)
	inbox, invites := other.games(t)
	if len(rows)+len(invites) != 0 {
		t.Fatal("failed invite created a room")
	}
	var room struct{ ID string }
	body := host.post(t, "create", `{"side":"attackers"}`, 200)
	if err := json.Unmarshal([]byte(body), &room); err != nil || !api.ValidID(room.ID) {
		t.Fatal(body)
	}
	id := room.ID
	next := func(s *websocket.Conn, status string) hnefatafl.Summary {
		t.Helper()
		_ = s.SetReadDeadline(time.Now().Add(4 * time.Second))
		var row hnefatafl.Summary
		_, data, err := s.ReadMessage()
		if err != nil || json.Unmarshal(data, &row) != nil || row.ID != id || row.Status != status {
			t.Fatalf("want %s, got %s: %v", status, data, err)
		}
		if strings.Contains(string(data), "member/") || strings.Contains(string(data), "@") || strings.Contains(string(data), "hash") {
			t.Fatal("private details in list")
		}
		return row
	}
	next(mine, "waiting")
	board := host.connect(t, id)
	open := readGame(t, board)
	if open.Invite == "" {
		t.Fatal("no share link")
	}
	link := `{"token":"` + open.Invite + `"}`
	target := `{"username":"bob","member_key":"` + choices[0].Key + `"}`
	const first = `{"invite_version":1}`
	const second = `{"invite_version":2}`
	// The live picker must send the same minimal data as a fresh read.
	stream := gamePath + "members/live"
	request("GET", stream, nil, "", http.StatusUnauthorized)
	liveCtx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(liveCtx, http.MethodGet, srv.URL+stream, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(alice)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	updates := bufio.NewScanner(resp.Body)
	checkPicker := func() {
		t.Helper()
		want, err := json.Marshal(getChoices())
		if err != nil {
			t.Fatal(err)
		}
		for updates.Scan() {
			if data, ok := strings.CutPrefix(updates.Text(), "data: "); ok {
				if data != string(want) {
					t.Fatal("live choices differ from the filtered list")
				}
				return
			}
		}
		t.Fatal("missing member choices", updates.Err())
	}
	checkPicker()
	// A choice already loaded in another browser must not bypass an opt-out.
	profile := "/api/users/" + bobID
	setVisibility := func(unlisted bool) {
		t.Helper()
		field := fmt.Sprintf(`"unlisted":%t`, unlisted)
		request("PUT", profile, bob, "{"+field+"}", 200)
		checkPicker()
		if !strings.Contains(request("GET", profile, bob, "", 200).Body.String(), field) {
			t.Fatal("profile visibility did not persist")
		}
	}
	setVisibility(true)
	request("PUT", profile, bob, `{"email":"new@example.test"}`, 200)
	if remaining := getChoices(); len(remaining) != 1 || remaining[0].Username != "johan-st" {
		t.Fatal("private member still listed after unrelated edit")
	}
	host.post(t, "create", `{"side":"attackers","username":"bob","member_key":"`+choices[0].Key+`"}`, 409)
	host.post(t, id+"/invite", target, 409)
	host.post(t, id+"/invite", `{"username":"bob"}`, 409)
	setVisibility(false)
	if restored := getChoices(); len(restored) != 2 || restored[0] != choices[0] {
		t.Fatal("member did not return to the invitation list")
	}
	outsider.post(t, id+"/invite", target, 403)
	host.post(t, id+"/invite", target, 200)
	if got := readGame(t, board); got.Invite != "" || got.Invited != "bob" || got.InviteVersion != 1 {
		t.Fatal("seat not reserved")
	}
	next(mine, "sent")
	if row := next(inbox, "invitation"); row.Other != "alice" || row.Role != "defenders" || row.InviteVersion != 1 {
		t.Fatal(row)
	}
	if _, rows := outsider.games(t); len(rows) != 0 {
		t.Fatal("admin saw another player's game")
	}
	var denied api.Response
	if err := other.connect(t, id).ReadJSON(&denied); err != nil || denied.Error != "private game" {
		t.Fatal("invite alone granted board access")
	}
	visitor.post(t, id+"/join", link, 403)
	visitor.post(t, id+"/accept", first, 403)
	outsider.post(t, id+"/accept", first, 403)
	host.post(t, id+"/accept", first, 403)
	other.post(t, id+"/withdraw", first, 403)
	other.post(t, id+"/decline", first, 200)
	next(inbox, "removed")
	next(mine, "waiting")
	host.post(t, id+"/invite", target, 200)
	next(mine, "sent")
	next(inbox, "invitation")
	other.post(t, id+"/accept", first, 409)
	host.post(t, id+"/withdraw", first, 409)
	// Existing reservations and seats are independent of discoverability.
	setVisibility(true)
	other.post(t, id+"/accept", second, 200)
	if row := next(inbox, "turn"); row.Other != "alice" || row.Role != "defenders" {
		t.Fatal(row)
	}
	if row := next(mine, "playing"); row.Other != "bob" {
		t.Fatal(row)
	}
	host.post(t, id+"/invite", target, 409)
	other.post(t, id+"/accept", second, 409)
	// A second browser needs only the account. Logging out of it loses the seat.
	device := signedIn(bob)
	if got := readGame(t, device.connect(t, id)); !got.Ready || got.Role != "defenders" || len(got.Legal) == 0 {
		t.Fatal("account did not resume")
	}
	device.post(t, id+"/move", `{"round":1,"expected_move":0,"command_id":"move","from":"E3","to":"D3"}`, 200)
	next(mine, "turn")
	next(inbox, "playing")
	device.client.Jar.SetCookies(base, []*http.Cookie{{Name: cookieAuth, Path: "/", MaxAge: -1}})
	device.expectGamesDenied(t, http.StatusUnauthorized)
	if err := device.connect(t, id).ReadJSON(&denied); err != nil || denied.Error != "private game" {
		t.Fatal("guest inherited member seat")
	}
	// A fresh projection must reconstruct the accepted invitation and the turn.
	dir, err := hnefatafl.OpenDirectory(t.Context(), site.nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	replayed, _, err := dir.Subscribe(ctx, bobID)
	if err != nil || len(replayed) != 1 || replayed[0].Status != "playing" {
		t.Fatal("recovery", replayed, err)
	}

	// A live account losing its role must not receive another chat or game row.
	playerBoard := other.connect(t, id)
	readGame(t, playerBoard)
	playerChat := other.chatSocket(t, "game-"+id)
	chatRead(t, playerChat, "ready")
	hostChat := host.chatSocket(t, "game-"+id)
	chatRead(t, hostChat, "ready")
	setVisibility(false)
	if err = m.Grants.Assign(ctx, actor, 3, bobID, ""); err != nil {
		t.Fatal(err)
	}
	if remaining := getChoices(); len(remaining) != 1 || remaining[0].Username != "johan-st" {
		t.Fatal("revoked player still eligible")
	}
	host.post(t, "create", `{"side":"attackers","username":"bob","member_key":"`+choices[0].Key+`"}`, 409)
	other.post(t, "create", `{"side":"attackers"}`, 403)
	request("GET", gamePath+"members", bob, "", 403)
	request("GET", stream, bob, "", 403)
	checkPicker()
	other.expectGamesDenied(t, http.StatusForbidden)
	if got := chatSend(t, hostChat, "still here", "attackers"); got.Name != "alice" {
		t.Fatal(got)
	}
	chatRead(t, playerChat, "denied")
	chatRead(t, other.chatSocket(t, "game-"+id), "denied")
	host.post(t, id+"/move", `{"round":1,"expected_move":1,"command_id":"next","from":"E2","to":"E3"}`, 200)
	for name, socket := range map[string]*websocket.Conn{"directory": inbox, "board": playerBoard} {
		_ = socket.SetReadDeadline(time.Now().Add(4 * time.Second))
		if _, _, err = socket.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
			t.Fatalf("revoked %s stayed open: %v", name, err)
		}
	}
}

func TestCreateWithInvitationAndRevoke(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, actor := login("johan-st")
	id := uuid.NewString()
	create, err := m.Users.PrepareRegistration(t.Context(), id, whoAPI.UserCreateRequest{Username: "player", Email: "player@example.test", Password: samplePassword})
	if err != nil {
		t.Fatal(err)
	}
	if err = create(); err != nil {
		t.Fatal(err)
	}
	if err = m.Grants.Assign(t.Context(), actor, 1, id, "User"); err != nil {
		t.Fatal(err)
	}
	member, _ := login("player")
	request("POST", gamePath+"session", nil, "{}", 204)
	w := request("POST", gamePath+"create", admin, `{"side":"defenders","username":"player"}`, 200)
	var game struct{ ID string }
	if err = json.Unmarshal(w.Body.Bytes(), &game); err != nil {
		t.Fatal(err)
	}
	path := gamePath + game.ID + "/"
	request("POST", path+"withdraw", admin, `{"invite_version":1}`, 200)
	request("POST", path+"accept", member, `{"invite_version":1}`, 409)
	request("POST", path+"invite", admin, `{"username":"player"}`, 200)
	request("POST", path+"revoke_links", admin, "{}", 200)
	request("POST", path+"accept", member, `{"invite_version":2}`, 409)
	request("POST", path+"invite", admin, `{"username":"player"}`, 403)
}

// Two service replicas may handle a copied player link and a member invite
// concurrently. Only one can acquire the same empty seat.
func TestMemberInviteRacesPlayerLink(t *testing.T) {
	_, nc := gameServerWithLimit(t, t.TempDir(), 0)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for i := range 8 {
		id := fmt.Sprintf("AAAAAAA%c", 'A'+i)
		host := api.Request{ID: id, Principal: api.Member("alice"), UserID: "alice", Name: "Alice", Side: "defenders", InviteHash: "link", WatchHash: "watch"}
		if res, err := api.Call(ctx, nc, api.Create, host); err != nil || res.Error != "" {
			t.Fatal(res.Error, err)
		}
		reserve := host
		reserve.Action = api.Invite
		reserve.Invitation = &api.Invitation{ID: "bob", Name: "Bob", SenderID: "alice", From: "Alice"}
		guest := api.Request{ID: id, Principal: "guest", InviteHash: "link"}
		done := make(chan string, 2)
		for _, req := range []api.Request{guest, reserve} {
			go func() {
				res, err := api.Call(ctx, nc, api.Join, req)
				if err != nil {
					done <- err.Error()
					return
				}
				done <- res.Error
			}()
		}
		a, b := <-done, <-done
		if (a == "") == (b == "") || (a+b != "seat taken" && a+b != "private game") {
			t.Fatalf("expected one winner, got %q and %q", a, b)
		}
		got, err := api.Call(ctx, nc, api.Get, host)
		if err != nil || got.View == nil || got.View.Ready == (got.View.Invited == "Bob") {
			t.Fatalf("inconsistent seat after race: %v %v", got.View, err)
		}
	}
}
