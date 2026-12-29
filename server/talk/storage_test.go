package talk_test

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/testnats"
	"jst_dev/server/talk"
)

func TestStorageRequiresConfiguredReplication(t *testing.T) {
	_, nc := testnats.Start(t)
	ctx := context.Background()
	stream := jetstream.StreamConfig{Name: "events", Subjects: []string{"events.*"}}
	bucket := jetstream.KeyValueConfig{Bucket: "users"}
	local, err := talk.NewStorage(nc, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.EnsureStream(ctx, stream); err != nil {
		t.Fatal(err)
	}
	if _, err := local.EnsureBucket(ctx, bucket); err != nil {
		t.Fatal(err)
	}
	// A restored single-replica stream must be upgraded or fail startup.
	cluster, err := talk.NewStorage(nc, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cluster.EnsureStream(ctx, stream); err == nil {
		t.Error("one server cannot satisfy a three-replica stream")
	}
	if _, err := cluster.EnsureBucket(ctx, bucket); err == nil {
		t.Error("one server cannot satisfy a three-replica bucket")
	}
}
