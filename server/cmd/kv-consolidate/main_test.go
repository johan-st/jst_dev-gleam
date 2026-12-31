package main

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo"
	"jst_dev/server/convo/api"
	"jst_dev/server/internal/sitekv"
	"jst_dev/server/internal/testbroker"
)

func sourceKV(t *testing.T, js jetstream.JetStream, g group, i int, key string, b []byte) jetstream.KeyValue {
	t.Helper()
	kv, err := js.CreateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: g.sources[i].name, TTL: g.age, MaxBytes: 1 << 20, Storage: jetstream.FileStorage, History: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = kv.Put(t.Context(), key, b); err != nil {
		t.Fatal(err)
	}
	return kv
}

func TestConsolidation(t *testing.T) {
	connect := testbroker.Start(t)
	js, err := jetstream.New(connect())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	chat, _ := selection("chat")
	internal, _ := selection("internal")
	room := uuid.NewString()
	file := bytes.Repeat([]byte{0xf2, 0, 0x33, 0x44}, 512)
	sourceKV(t, js, chat, 0, "sample", file)
	sourceKV(t, js, chat, 1, room+".0", []byte("41"))
	sourceKV(t, js, internal, 0, "contact", []byte("pause"))
	sourceKV(t, js, internal, 1, "board.checkpoint", []byte("payload"))
	if err := internal.run(ctx, js, "release-empty-inbox"); err == nil {
		t.Fatal("removed a configured inbox")
	}
	for _, g := range []group{internal, chat} {
		if err := g.run(ctx, js, "plan"); err != nil {
			t.Fatal(err)
		}
		if _, err := js.Stream(ctx, "KV_"+g.target); !errors.Is(err, jetstream.ErrStreamNotFound) {
			t.Fatal("plan created a bucket", err)
		}
		for _, mode := range []string{"copy", "copy", "verify", "retire"} {
			if err := g.run(ctx, js, mode); err != nil {
				t.Fatal(err)
			}
		}
		for _, s := range g.sources {
			if _, err := js.Stream(ctx, "KV_"+s.name); !errors.Is(err, jetstream.ErrStreamNotFound) {
				t.Fatal("old bucket remains", err)
			}
		}
	}
	state, err := sitekv.Open(ctx, js, sitekv.Internal)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.Purge(ctx, sitekv.SnapshotPrefix+"board.checkpoint"); err != nil {
		t.Fatal(err)
	}
	entry, err := state.Get(ctx, sitekv.Contact)
	if err != nil || string(entry.Value()) != "pause" {
		t.Fatal("snapshot purge affected setting", err)
	}
	data, err := sitekv.Open(ctx, js, sitekv.Chat)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := data.Get(ctx, sitekv.FilePrefix+"sample")
	if err != nil || !bytes.Equal(file, saved.Value()) {
		t.Fatal("file changed", err)
	}
	store, err := convo.Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = data.Put(ctx, sitekv.FilePrefix+"another", file); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Request(ctx, room, "user", "Member"); err != nil {
		t.Fatal(err)
	}
	r, err := store.Read(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := store.Positions(ctx, r)
	if err != nil || cursor[0] != 41 {
		t.Fatal("lost read cursor", err)
	}
	if _, err = store.Send(ctx, room, api.Message{ID: uuid.NewString(), Sender: "user", Text: "test"}); err != nil {
		t.Fatal(err)
	}
}

func TestFullAccountSequence(t *testing.T) {
	ctx := t.Context()
	js, err := jetstream.New(testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	g, _ := selection("internal")
	if _, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "jst_inbox", History: 1, Storage: jetstream.FileStorage, MaxBytes: 64 << 10}); err != nil {
		t.Fatal(err)
	}
	sourceKV(t, js, g, 1, "board.checkpoint", []byte("saved"))
	for _, mode := range []string{"release-empty-inbox", "copy", "verify", "retire"} {
		if err := g.run(ctx, js, mode); err != nil {
			t.Fatal(mode, err)
		}
	}
	data, err := sitekv.Open(ctx, js, sitekv.Chat)
	if err != nil {
		t.Fatal(err)
	}
	st, err := js.Stream(ctx, "KV_"+sitekv.Chat)
	if err != nil {
		t.Fatal(err)
	}
	src := &jetstream.RawStreamMsg{Time: time.Now().Add(-6 * 24 * time.Hour), Data: []byte("existing")}
	if err := transfer(ctx, st, data, "file.old", src, api.Retention, true); err != nil {
		t.Fatal(err)
	}
	if err := transfer(ctx, st, data, "file.old", src, api.Retention, false); err != nil {
		t.Fatal(err)
	}
	src.Time = src.Time.Add(-time.Hour)
	if err := transfer(ctx, st, data, "file.old", src, api.Retention, false); err == nil {
		t.Fatal("extended expiry went undetected")
	}
}

func TestConflictPreservesSources(t *testing.T) {
	js, err := jetstream.New(testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	g, _ := selection("internal")
	kv := sourceKV(t, js, g, 0, "contact", []byte("pause"))
	sourceKV(t, js, g, 1, "board.checkpoint", []byte("data"))
	if err = g.run(ctx, js, "copy"); err != nil {
		t.Fatal(err)
	}
	if _, err = kv.Put(ctx, "contact", []byte("resume")); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"copy", "verify", "retire"} {
		if err = g.run(ctx, js, mode); err == nil {
			t.Fatal("missed conflict", mode)
		}
	}
	for _, s := range g.sources {
		if _, err := js.Stream(ctx, "KV_"+s.name); err != nil {
			t.Fatal("deleted conflicting source", err)
		}
	}
}
