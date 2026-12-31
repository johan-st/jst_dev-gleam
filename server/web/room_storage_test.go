package web

import (
	"errors"
	"testing"

	"github.com/nats-io/nats.go"

	"jst_dev/server/internal/sitekv"
	"jst_dev/server/internal/testbroker"
)

func TestContactInboxLimitAndPause(t *testing.T) {
	nc := testbroker.Start(t)()
	if !acceptingNotifications(t.Context(), nc) {
		t.Fatal("new inbox unavailable")
	}
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	info, err := js.StreamInfo("KV_" + sitekv.Internal)
	if err != nil {
		t.Fatal(err)
	}
	if info.Config.MaxBytes <= 0 || info.Config.Storage != nats.FileStorage {
		t.Fatal("hosted storage requires a finite file bucket")
	}
	kv, err := inboxStore(t.Context(), nc)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"pause", "resume"} {
		if _, err = kv.Put(t.Context(), sitekv.Contact, []byte(mode)); err != nil {
			t.Fatal(err)
		}
		if acceptingNotifications(t.Context(), nc) != (mode == "resume") {
			t.Fatalf("inbox ignored %s", mode)
		}
	}
}

func TestPreviewJournalsStayLocal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	t.Setenv("ENVIRONMENT", "preview")
	site, m, _ := accessSite(t)
	if site.nc == m.RoomStorage {
		t.Fatal("shared room storage in preview")
	}
	request, login := testBrowser(t, site)
	user, _ := login("johan-st")
	request("POST", gamePath+"create", user, `{"side":"attackers"}`, 200)
	shared, err := site.nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range []string{"CHAT", "KV_" + sitekv.Chat, "GAMES_HNEFATAFL", "PREVIEW_GAMES_HNEFATAFL", "KV_" + sitekv.Internal} {
		if _, err = shared.StreamInfo(stream); !errors.Is(err, nats.ErrStreamNotFound) {
			t.Fatalf("shared stream %s: %v", stream, err)
		}
	}
	if !acceptingNotifications(t.Context(), site.nc) {
		t.Fatal("shared inbox unavailable")
	}
}
