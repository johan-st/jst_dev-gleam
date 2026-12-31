// Package sitekv owns the private buckets shared by application services.
// Only the chat read prefix is consumed as a live feed.
package sitekv

import (
	"context"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo/api"
)

// Bucket and key names form the persisted schema used by the migration tool.
const (
	Chat           = "CHAT_DATA"
	Internal       = "INTERNAL_STATE"
	ReadPrefix     = "read."
	FilePrefix     = "file."
	SnapshotPrefix = "snapshot."
	SettingsPrefix = "settings."
	Contact        = SettingsPrefix + "contact"
	FileBudget     = 32 << 20
	FileLimit      = 512 << 10
	SnapshotBudget = 64 << 20
)

// Open validates an existing store and provisions a missing one on first use.
// Per-message TTL is fixed at creation. Enable it without generating delete
// markers that would otherwise enter the numeric read-cursor feed.
func Open(ctx context.Context, js jetstream.JetStream, name string) (jetstream.KeyValue, error) {
	cfg := jetstream.KeyValueConfig{Bucket: name, History: 1, Storage: jetstream.FileStorage}
	switch name {
	case Chat:
		cfg.MaxBytes = FileBudget + (4 << 20)
		cfg.MaxValueSize = FileLimit + 1024 // Include JetStream headers for a full-size file.
		cfg.TTL = api.Retention
	case Internal:
		cfg.MaxBytes = SnapshotBudget + (64 << 10)
		cfg.Compression = true
	default:
		return nil, errors.New("unknown private bucket")
	}
	stream, err := js.Stream(ctx, "KV_"+name)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		if name == Internal {
			return js.CreateKeyValue(ctx, cfg)
		}
		stream, err = js.CreateStream(ctx, jetstream.StreamConfig{
			Name: "KV_" + name, Subjects: []string{"$KV." + name + ".>"}, Storage: cfg.Storage,
			MaxAge: cfg.TTL, MaxBytes: cfg.MaxBytes, MaxMsgSize: cfg.MaxValueSize,
			MaxMsgsPerSubject: 1, Discard: jetstream.DiscardNew,
			AllowMsgTTL: true, AllowRollup: true, AllowDirect: true, DenyDelete: true,
		})
	}
	if err != nil {
		return nil, err
	}
	c := stream.CachedInfo().Config
	if c.Storage != cfg.Storage || c.MaxAge != cfg.TTL || c.MaxMsgsPerSubject != 1 || c.Discard != jetstream.DiscardNew || c.MaxBytes != cfg.MaxBytes ||
		c.MaxMsgs > 0 || c.Retention != jetstream.LimitsPolicy || len(c.Subjects) != 1 || c.Subjects[0] != "$KV."+name+".>" ||
		(name == Chat && (c.MaxMsgSize != cfg.MaxValueSize || !c.AllowMsgTTL || c.SubjectDeleteMarkerTTL != 0)) || (name == Internal && c.Compression != jetstream.S2Compression) {
		return nil, fmt.Errorf("incompatible %s storage policy", name)
	}
	return js.KeyValue(ctx, name)
}

// RoomFor limits bulk writes so small settings and cursor writes retain headroom.
func RoomFor(ctx context.Context, kv jetstream.KeyValue, budget uint64, size int) (bool, error) {
	status, err := kv.Status(ctx)
	if err != nil {
		return false, err
	}
	return status.Bytes()+uint64(size)+1024 <= budget, nil
}
