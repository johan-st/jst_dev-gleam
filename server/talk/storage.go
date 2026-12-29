package talk

import (
	"context"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Storage applies the same replication policy to every stream and KV bucket.
type Storage struct {
	JS       jetstream.JetStream
	replicas int
}

// NewStorage shares the application's NATS connection across repositories.
func NewStorage(nc *nats.Conn, replicas int) (*Storage, error) {
	if replicas != 1 && replicas != 3 {
		return nil, fmt.Errorf("expected 1 or 3 JetStream replicas, got %d", replicas)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	return &Storage{JS: js, replicas: replicas}, nil
}

// Never downgrade a restored stream if the replica setting is omitted or lowered.
func (s *Storage) replicaCount(ctx context.Context, name string) (int, error) {
	stream, err := s.JS.Stream(ctx, name)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		return s.replicas, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect stream %s: %w", name, err)
	}
	info := stream.CachedInfo()
	// Older standalone servers can accept an R3 update without creating peers.
	if s.replicas > 1 && (info.Cluster == nil || info.Cluster.Name == "") {
		return 0, fmt.Errorf("stream %s requires a JetStream cluster for %d replicas", name, s.replicas)
	}
	return max(s.replicas, info.Config.Replicas), nil
}

// EnsureStream creates or updates a stream with at least the configured replicas.
func (s *Storage) EnsureStream(ctx context.Context, cfg jetstream.StreamConfig) (jetstream.Stream, error) {
	replicas, err := s.replicaCount(ctx, cfg.Name)
	if err != nil {
		return nil, err
	}
	cfg.Replicas = replicas
	return s.JS.CreateOrUpdateStream(ctx, cfg)
}

// EnsureBucket applies the replication policy to a KV bucket's backing stream.
func (s *Storage) EnsureBucket(ctx context.Context, cfg jetstream.KeyValueConfig) (jetstream.KeyValue, error) {
	replicas, err := s.replicaCount(ctx, "KV_"+cfg.Bucket)
	if err != nil {
		return nil, err
	}
	cfg.Replicas = replicas
	return s.JS.CreateOrUpdateKeyValue(ctx, cfg)
}
