package urlShort

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/core"
	"jst_dev/server/jst_log"
	"jst_dev/server/urlShort/api"
)

// MaxRecordBytes includes the JSON record and JetStream concurrency headers.
const MaxRecordBytes = 16 << 10

type ShortUrlRepoValue struct {
	api.ShortUrl
	Revision uint64 `json:"revision"`
}

func (s ShortUrlRepoValue) Bytes() []byte {
	// KV stores JSON, not HTML. Keep query separators as single bytes.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func (s ShortUrlRepoValue) FromBytes(value []byte) (ShortUrlRepoValue, error) {
	err := json.Unmarshal(value, &s)
	if err != nil {
		return ShortUrlRepoValue{}, err
	}
	return s, nil
}

// --- REPO ---

// NewShortUrlRepo initializes and returns a ShortUrlRepo backed by a JetStream key-value store.
// Returns an error if the key-value store cannot be set up.
func NewShortUrlRepo(ctx context.Context, nc *nats.Conn, l *jst_log.Logger) (core.Repo[ShortUrlRepoValue], error) {
	kv, err := setupShortUrlKV(ctx, nc)
	if err != nil {
		return nil, fmt.Errorf("repo setup: %w", err)
	}

	repo, err := core.NewRepoKv[ShortUrlRepoValue](ctx, l, kv)
	if err != nil {
		return nil, fmt.Errorf("create repo: %w", err)
	}

	return repo, nil
}

// --- SETUP ---

// Raise only the per-message limit on existing buckets. Preserve stored
// links, history, storage settings and any larger or unlimited size.
func setupShortUrlKV(ctx context.Context, nc *nats.Conn) (jetstream.KeyValue, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("jetstream new: %w", err)
	}
	kv, err := js.KeyValue(ctx, "url_short")
	if err == nil {
		stream, err := js.Stream(ctx, "KV_url_short")
		if err != nil {
			return nil, err
		}
		cfg := stream.CachedInfo().Config
		if cfg.MaxMsgSize > 0 && cfg.MaxMsgSize < MaxRecordBytes {
			cfg.MaxMsgSize = MaxRecordBytes
			if _, err := js.UpdateStream(ctx, cfg); err != nil {
				return nil, fmt.Errorf("raise short URL record limit: %w", err)
			}
		}
		return kv, nil
	}
	if !errors.Is(err, jetstream.ErrBucketNotFound) {
		return nil, err
	}
	kv, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:       "url_short",
		Description:  "short url mappings",
		MaxValueSize: MaxRecordBytes,
		MaxBytes:     50 * 1024 * 1024, // 50 MB
		History:      1,
		Storage:      jetstream.FileStorage,
		Compression:  false,
	})
	if err != nil {
		return nil, fmt.Errorf("kv create: %w", err)
	}
	return kv, nil
}
