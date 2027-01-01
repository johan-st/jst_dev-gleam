package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	"jst_dev/server/convo"
	"jst_dev/server/ntfy"
	notify "jst_dev/server/ntfy/api"
	whoAPI "jst_dev/server/who/api"
)

func TestContactRequiresAccountAndLink(t *testing.T) {
	site, _, _ := accessSite(t)
	request, login := testBrowser(t, site)
	account, id := login("johan-st")
	guest := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	alerts := make(chan ntfy.Notification, 2)
	_, err := site.nc.Subscribe(ntfy.SubjectNotification, func(m *nats.Msg) {
		var alert ntfy.Notification
		if json.Unmarshal(m.Data, &alert) != nil {
			t.Error("malformed notification")
		}
		alerts <- alert
		_ = m.Respond(nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = site.nc.Flush(); err != nil {
		t.Fatal(err)
	}
	room := uuid.NewString()
	for range 2 {
		request("POST", chatPath+"request", guest, `{"id":"`+room+`","name":"Secret visitor"}`, 200)
	}
	if len(alerts) != 1 {
		t.Fatal("expected one notification")
	}
	alert := <-alerts
	token, ok := strings.CutPrefix(alert.Click, chatLink(room)+"#join=")
	if !ok || token == "" || strings.Contains(alert.Message, "Secret visitor") || alert.NtfyTopic != "jst" {
		t.Fatal("invalid notification")
	}
	url := chatPath + room + "/join"
	body := `{"token":"` + token + `"}`
	if strings.Contains(request("POST", url, guest, body, 403).Body.String(), "invalid_link") {
		t.Fatal("signed-out request classified as an expired invitation")
	}
	invalidLink := func(path, data string) {
		t.Helper()
		if request("POST", path, account, data, 403).Body.String() != `{"code":"invalid_link"}` {
			t.Fatal("expected a uniform, private invalid-link response")
		}
	}
	invalidLink(url, `{"token":"wrong"}`)
	invalidLink(chatPath+uuid.NewString()+"/join", body)
	request("POST", url, account, body, 204)
	request("POST", url, account, body, 204)
	store, err := convo.Open(t.Context(), site.nc)
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.Read(t.Context(), room)
	if err != nil || len(state.Members) != 2 || !state.Member(id) || state.Names[id] != "johan-st" || state.JoinHash == token {
		t.Fatal("bad admission", err)
	}
	request("POST", chatPath+room+"/leave", account, "{}", 204)
	// Close through the same server that committed the departure.
	srv := httptest.NewServer(site.handler)
	t.Cleanup(srv.Close)
	socket := signedInGameBrowser(t, srv, guest).chatSocket(t, room)
	chatRead(t, socket, "ready")
	if err := socket.WriteJSON(chatCommand{Kind: "close", ID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	chatRead(t, socket, "ack")
	invalidLink(url, body)
}

func TestChatPrivateMemberInvitation(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	admin, owner := login("johan-st")
	ctx := t.Context()
	account := uuid.NewString()
	save, err := m.Users.PrepareRegistration(ctx, account, whoAPI.UserCreateRequest{Username: "invitee", Email: "invitee@example.test", Password: samplePassword})
	if err != nil {
		t.Fatal(err)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
	if err = m.Grants.Assign(ctx, owner, 1, account, "User"); err != nil {
		t.Fatal(err)
	}
	user, _ := login("invitee")
	guest := request("POST", chatPath+"session", nil, "{}", 204).Result().Cookies()[0]
	request("GET", chatPath+"members", guest, "", 403)
	request("POST", chatPath+"threads", guest, "{}", 403)
	var members []gameMember
	body := request("GET", chatPath+"members", admin, "", 200).Body.Bytes()
	if json.Unmarshal(body, &members) != nil || len(members) != 1 || members[0].Username != "invitee" || strings.Contains(string(body), account) {
		t.Fatalf("invalid picker %s", body)
	}
	sub, err := site.nc.SubscribeSync(notify.SubjectUserNotification)
	if err != nil {
		t.Fatal(err)
	}
	public, err := site.nc.SubscribeSync(ntfy.SubjectNotification)
	if err != nil {
		t.Fatal(err)
	}
	if err = site.nc.Flush(); err != nil {
		t.Fatal(err)
	}
	attempt := uuid.NewString()
	invite := func(key string, want int) string {
		data, _ := json.Marshal(map[string]any{"id": attempt, "keys": []string{key}})
		w := request("POST", chatPath+"threads", admin, string(data), want)
		var reply map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &reply)
		return reply["room_id"]
	}
	invite("invalid", 409)
	room := invite(members[0].Key, 200)
	alert, err := sub.NextMsg(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var payload notify.Notification
	if json.Unmarshal(alert.Data, &payload) != nil || payload.UserID != account || payload.NtfyTopic != "" || payload.Category != "chat" {
		t.Fatal("invitation misdelivered")
	}
	request("GET", chatPath+room+"/file/1", user, "", 403)
	request("POST", chatPath+room+"/accept", guest, "{}", 403)
	request("POST", chatPath+room+"/accept", user, "{}", 204)
	if room == "" || room != invite(members[0].Key, 200) {
		t.Fatal("a retried request created a second DM")
	}
	if err = site.nc.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []*nats.Subscription{public, sub} {
		if n, _, _ := sub.Pending(); n != 0 {
			t.Fatal("unexpected notification")
		}
	}
}
