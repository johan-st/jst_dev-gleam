package articles

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/projection"
)

// Current reads the authoritative value used to authorize a mutation.
func (c *Store) Current(ctx context.Context, key string) (Article, error) {
	entry, err := c.kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Article{}, nil
	}
	if err != nil {
		return Article{}, err
	}
	a, err := (Article{}).FromBytes(entry.Value())
	if err != nil {
		return Article{}, err
	}
	if a.Id.String() != key {
		return Article{}, projection.ErrGap
	}
	a.Rev = entry.Revision()
	return a, nil
}

// Save writes only if the authorized revision is still current. Zero creates.
func (c *Store) Save(ctx context.Context, a Article) (Article, error) {
	if a.Id == uuid.Nil {
		return Article{}, ErrConflict
	}
	base := a.Rev
	a.Rev = 0
	seq, err := c.commit(ctx, a.Id.String(), a.Bytes(), base)
	if err != nil {
		return Article{}, err
	}
	a.Rev = seq
	return a, nil
}

// Remove tombstones the revision read before the delete was authorized.
func (c *Store) Remove(ctx context.Context, key string, base uint64) error {
	if base == 0 {
		return ErrConflict
	}
	_, err := c.commit(ctx, key, nil, base)
	return err
}

func (c *Store) commit(ctx context.Context, key string, data []byte, base uint64) (uint64, error) {
	seq, err := projection.CommitKV(ctx, c.js, "article", key, data, base, nil)
	if errors.Is(err, jetstream.ErrKeyExists) {
		return 0, ErrConflict
	}
	if err == nil {
		c.record(seq)
	}
	return seq, err
}

// Revisions lists retained article versions by their actual KV sequence.
func (c *Store) Revisions(ctx context.Context, key string) ([]Article, error) {
	entries, err := c.kv.History(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return []Article{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Article, 0, len(entries))
	for _, entry := range entries {
		if entry.Operation() != jetstream.KeyValuePut {
			continue
		}
		a, err := (Article{}).FromBytes(entry.Value())
		if err != nil {
			return nil, err
		}
		a.Rev = entry.Revision()
		out = append(out, a)
	}
	return out, nil
}
