package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/ntfy"
)

func TestChatRequestNotification(t *testing.T) {
	site, _, _ := accessSite(t)
	request, _ := testBrowser(t, site)
	js, err := site.nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	rooms, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "convo_room"})
	if err != nil {
		t.Fatal(err)
	}
	// NATS delivers requests serially to this subscription.
	reject := false
	_, err = site.nc.Subscribe(ntfy.SubjectNotification, func(msg *nats.Msg) {
		var notification ntfy.Notification
		if err := json.Unmarshal(msg.Data, &notification); err != nil {
			t.Error(err)
		}
		reply := nats.NewMsg(msg.Reply)
		if notification.UserID == "" || notification.Data["room_id"] == nil {
			t.Error("chat notification missing sender or room")
		}
		if reject {
			reply.Header.Set(micro.ErrorHeader, "rejected")
		}
		reject = true
		if err := site.nc.PublishMsg(reply); err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	response := request("POST", "/api/chat/request", nil, "", http.StatusOK)
	request("POST", "/api/chat/request", nil, "", http.StatusBadGateway)
	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	keys, err := rooms.Keys()
	if err != nil || len(keys) != 1 || keys[0] != created.RoomID {
		t.Fatalf("expected only the successfully announced room, got %v, %v", keys, err)
	}
}
