package who

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/testbroker"
	"jst_dev/server/jst_log"
	"jst_dev/server/who/api"
)

func TestAccountNotifications(t *testing.T) {
	ctx, connect := t.Context(), testbroker.Start(t)
	worker := func() *Who {
		repo, err := NewUserRepo(ctx, connect(), jst_log.NewLogger("notifications", jst_log.DefaultSubjects()))
		if err != nil {
			t.Fatal(err)
		}
		return &Who{userRepo: repo}
	}
	a, b := worker(), worker()
	id := uuid.NewString()
	user := UserRepoValue{User: api.User{ID: id, Username: "reader", Email: "reader@example.test"}, PasswordHash: "before"}
	if err := a.userRepo.Put(id, user); err != nil {
		t.Fatal(err)
	}
	lookup := api.NotificationRequest{UserID: id, LookupOnly: true}
	if got, err := a.notifications(ctx, lookup); err != nil || got != (api.NotificationPreferences{}) {
		t.Fatal("delivery generated a preference", err)
	}
	prior, err := a.userRepo.Get(id)
	if err != nil || prior.Notifications != nil {
		t.Fatal("lookup changed the account", err)
	}

	// Concurrent first visits must agree on one saved topic.
	read := api.NotificationRequest{UserID: id}
	type response struct {
		prefs api.NotificationPreferences
		err   error
	}
	results := make(chan response, 2)
	for _, w := range []*Who{a, b} {
		go func() { p, err := w.notifications(ctx, read); results <- response{p, err} }()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.prefs != second.prefs || first.prefs.Revision != 1 || first.prefs.Topic == "" || first.prefs.Enabled {
		t.Fatal("inconsistent defaults", first.err, second.err)
	}
	prior.PasswordHash = "stale"
	if err := a.userRepo.Put(id, prior); !errors.Is(err, jetstream.ErrKeyExists) {
		t.Fatal("stale profile overwrote settings", err)
	}
	account, err := b.userRepo.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	account.PasswordHash = "after"
	if err = b.userRepo.Put(id, account); err != nil {
		t.Fatal(err)
	}
	edit := first.prefs
	edit.Enabled = true
	change := api.NotificationRequest{UserID: id, Set: &edit}
	saved, err := a.notifications(ctx, change)
	if err != nil || saved.Revision != 2 || !saved.Enabled {
		t.Fatal("unrelated account edit invalidated settings", err)
	}
	if _, err := b.notifications(ctx, change); !errors.Is(err, jetstream.ErrKeyExists) {
		t.Fatal("stale preference accepted", err)
	}
	account, err = b.userRepo.Get(id)
	if err != nil || account.PasswordHash != "after" || account.Notifications == nil || *account.Notifications != saved {
		t.Fatal("incorrect account state", err)
	}
	users, err := b.Accounts(ctx)
	if err != nil || len(users) != 1 {
		t.Fatal("directory", err)
	}
	data, err := json.Marshal(users)
	if err != nil || strings.Contains(string(data), saved.Topic) || strings.Contains(string(data), "notifications") {
		t.Fatal("preferences leaked into directory")
	}
	if err := b.userRepo.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.notifications(ctx, lookup); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatal("deleted account still receives notifications", err)
	}
}
