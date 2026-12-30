package main

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/testbroker"
	"jst_dev/server/who/api"
)

func fixture(t *testing.T) (*nats.Conn, jetstream.KeyValue, jetstream.KeyValue, string) {
	t.Helper()
	nc := testbroker.Start(t)()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	bucket := func(name string) jetstream.KeyValue {
		kv, err := js.CreateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: name})
		if err != nil {
			t.Fatal(err)
		}
		return kv
	}
	legacy, users, id := bucket("ntfy"), bucket("who_users"), uuid.NewString()
	body, err := json.Marshal(map[string]string{"ID": id, "passwordHash": "existing", "other": "keep"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.Create(t.Context(), id, body); err != nil {
		t.Fatal(err)
	}
	return nc, legacy, users, id
}

func TestMigrateAndVerify(t *testing.T) {
	ctx := t.Context()
	nc, old, users, id := fixture(t)
	pref := api.NotificationPreferences{Topic: "original", Enabled: true}
	write := func() {
		data, err := json.Marshal(pref)
		if err != nil {
			t.Fatal(err)
		}
		pref.Revision, err = old.Put(ctx, id, data)
		if err != nil {
			t.Fatal(err)
		}
	}
	write()
	pref.Topic = "latest"
	pref.Enabled = false
	write()
	account := func() jetstream.KeyValueEntry {
		e, err := users.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if err := migrate(ctx, nc, "plan"); err != nil || account().Revision() != 1 {
		t.Fatal("plan must not write", err)
	}
	if err := migrate(ctx, nc, "apply"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, nc, "apply"); err != nil {
		t.Fatal(err)
	}
	var result struct {
		PasswordHash, Other string
		Notifications       api.NotificationPreferences
	}
	e := account()
	if json.Unmarshal(e.Value(), &result) != nil || e.Revision() != 2 || result.PasswordHash != "existing" || result.Other != "keep" || result.Notifications != pref {
		t.Fatal("account or latest settings changed on import")
	}
	if err := migrate(ctx, nc, "verify"); !errors.Is(err, nats.ErrNoResponders) {
		t.Fatal("verification ignored missing Who responder", err)
	}
	_, err := nc.Subscribe("svc.who.users.notifications", func(msg *nats.Msg) {
		var input api.NotificationRequest
		if json.Unmarshal(msg.Data, &input) != nil || input.UserID != id || !input.LookupOnly || input.Set != nil {
			t.Error("verification attempted a write")
		}
		data, _ := json.Marshal(result.Notifications)
		_ = msg.Respond(data)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, nc, "verify"); err != nil {
		t.Fatal(err)
	}
	pref.Topic = "concurrent-change"
	write()
	if err := migrate(ctx, nc, "apply"); err == nil || account().Revision() != 2 {
		t.Fatal("source drift overwritten")
	}
}

func TestMigrationRejectsOrphansAndStaleAccounts(t *testing.T) {
	ctx := t.Context()
	nc, old, users, id := fixture(t)
	data, _ := json.Marshal(api.NotificationPreferences{Topic: "saved"})
	if _, err := old.Create(ctx, id, data); err != nil {
		t.Fatal(err)
	}
	c, err := prepare(ctx, old, users, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Create(ctx, uuid.NewString(), data); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, nc, "apply"); err == nil {
		t.Fatal("orphaned preference accepted")
	}
	entry, err := users.Get(ctx, id)
	if err != nil || entry.Revision() != 1 {
		t.Fatal("partial import on invalid input", err)
	}
	if _, err := users.Put(ctx, id, entry.Value()); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Update(ctx, id, c.data, c.previous); !errors.Is(err, jetstream.ErrKeyExists) {
		t.Fatal("stale account overwritten", err)
	}
}
