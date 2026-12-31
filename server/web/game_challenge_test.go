package web

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"

	"jst_dev/server/ntfy"
)

func TestGuestGameHosting(t *testing.T) {
	srv, nc := gameServerWithLimit(t, t.TempDir(), 0)
	host, opponent := guest(t, srv), guest(t, srv)
	alerts := make(chan ntfy.Notification, 2)
	_, err := nc.Subscribe(ntfy.SubjectNotification, func(msg *nats.Msg) {
		var alert ntfy.Notification
		if json.Unmarshal(msg.Data, &alert) != nil {
			t.Error("bad notification")
		}
		alerts <- alert
		_ = msg.Respond(nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = nc.Flush(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		ID       string
		Notified bool
	}
	host.post(t, "create", `{"side":"attackers","mode":"link","username":"someone"}`, 403)
	if err = json.Unmarshal([]byte(host.post(t, "create", `{"side":"defenders","mode":"link"}`, 200)), &result); err != nil {
		t.Fatal(err)
	}
	id := result.ID
	game := readGame(t, host.connect(t, id))
	if !game.Host || game.MemberHost || game.Invite == "" || game.Invite == game.Watch || len(alerts) != 0 {
		t.Fatal("bad guest links")
	}
	opponent.post(t, id+"/join", `{"token":"`+game.Invite+`"}`, 200)
	host.post(t, id+"/move", `{"from":"E3","to":"D3","command_id":"a","expected_move":0}`, 200)
	if fresh := readGame(t, host.connect(t, id)); !fresh.Ready || len(fresh.History) != 2 || !fresh.Host {
		t.Fatal("guest host lost seat")
	}
	if err = json.Unmarshal([]byte(host.post(t, "create", `{"side":"attackers","mode":"challenge"}`, 200)), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Notified || len(alerts) != 1 {
		t.Fatal("challenge not delivered")
	}
	alert := <-alerts
	token, ok := strings.CutPrefix(alert.Click, siteLink("/games/hnefatafl/"+result.ID+"#challenge="))
	if !ok || token == "" || alert.NtfyTopic != "jst" {
		t.Fatal("bad challenge")
	}
	body := `{"token":"` + token + `"}`
	opponent.post(t, result.ID+"/join", body, 403)
	gameHost(t, srv).post(t, result.ID+"/join", body, 200)
	if fresh := readGame(t, host.connect(t, result.ID)); !fresh.Ready || !fresh.Challenge || fresh.Invite != "" {
		t.Fatal("public challenge was not claimed")
	}
}
