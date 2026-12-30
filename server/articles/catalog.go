package articles

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/projection"
)

// Store keeps one ordered, preloaded catalog for all HTTP lists and all socket
// audiences. Cache only a bounded amount of content. An older client asking
// for a full replay can fetch an uncached body by its exact commit sequence.
type Store struct {
	view      *projection.View[entries]
	stream    jetstream.Stream
	js        jetstream.JetStream
	kv        jetstream.KeyValue
	committed atomic.Uint64
}

type row struct {
	key     string
	version uint64
	article Article
	omitted bool
}

type entries struct {
	items map[string]row
	bytes int
	last  row
}

// OpenStore warms a single projection from the existing article bucket.
func OpenStore(ctx context.Context, nc *nats.Conn) (*Store, error) {
	kv, err := setup(ctx, nc)
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	stream, err := js.Stream(ctx, "KV_article")
	if err != nil {
		return nil, err
	}
	v, err := projection.Follow(ctx, nc, projection.Source[entries]{
		Stream: "KV_article", Filter: "$KV.article.>", Latest: true,
		Empty: func() entries { return entries{items: map[string]row{}} },
		Apply: (*entries).apply,
	})
	if err != nil {
		return nil, err
	}
	return &Store{kv: kv, js: js, view: v, stream: stream}, nil
}

// Close stops the broker subscription.
func (c *Store) Close() { c.view.Close() }

func (e *entries) apply(m jetstream.Msg, seq uint64) error {
	key := strings.TrimPrefix(m.Subject(), "$KV.article.")
	var a Article
	if m.Headers().Get("KV-Operation") == "" {
		if err := json.Unmarshal(m.Data(), &a); err != nil {
			return err
		}
		if a.Id == uuid.Nil || a.Id.String() != key {
			return fmt.Errorf("invalid article key %q", key)
		}
	}
	e.bytes -= len(e.items[key].article.Content)
	if a.Id != uuid.Nil {
		a.Rev = seq
	}
	e.last = row{key: key, version: seq, article: a}
	if a.Id == uuid.Nil {
		delete(e.items, key)
		return nil
	}
	item := e.last
	if e.bytes+len(a.Content) > 8<<20 {
		item.article.Content = ""
		item.omitted = true
	}
	e.bytes += len(item.article.Content)
	e.items[key] = item
	return nil
}

func (c *Store) record(seq uint64) {
	for old := c.committed.Load(); old < seq; old = c.committed.Load() {
		if c.committed.CompareAndSwap(old, seq) {
			break
		}
	}
}

func (c *Store) materialize(ctx context.Context, r row) (Article, error) {
	a := r.article
	if r.omitted {
		msg, err := c.stream.GetMsg(ctx, r.version)
		if err != nil {
			return Article{}, err
		}
		if err = json.Unmarshal(msg.Data, &a); err != nil {
			return Article{}, err
		}
		if a.Id != r.article.Id || a.PublishedAt != r.article.PublishedAt || a.Owner != r.article.Owner {
			return Article{}, projection.ErrGap
		}
		a.Rev = r.version
	}
	a.Tags = slices.Clone(a.Tags)
	return a, nil
}

// Audience is the verified draft scope for a catalog or feed. Its zero value
// shows only published articles. Unowned legacy drafts require AllDrafts.
type Audience struct {
	DraftOwner string
	AllDrafts  bool
}

func (v Audience) includes(a Article) bool {
	return a.PublishedAt > 0 || v.AllDrafts || v.DraftOwner != "" && a.Owner == v.DraftOwner
}

func (e entries) visible(audience Audience) []row {
	rows := make([]row, 0, len(e.items))
	for _, r := range e.items {
		if audience.includes(r.article) {
			rows = append(rows, r)
		}
	}
	return rows
}

// Focus loads the visible revision for a tab following the live index.
// The body is read by exact sequence only when it exceeded the cache budget.
func (c *Store) Focus(ctx context.Context, audience Audience, key string) (Article, error) {
	var r row
	err := c.view.Read(ctx, c.committed.Load(), func(e entries, _ uint64) { r = e.items[key] })
	if err != nil || r.version == 0 || !audience.includes(r.article) {
		return Article{}, err
	}
	return c.materialize(ctx, r)
}

// List returns the audience's committed documents without checking every
// subject head. A read after a local save waits for the corresponding event.
func (c *Store) List(ctx context.Context, audience Audience) ([]Article, error) {
	var rows []row
	if err := c.view.Read(ctx, c.committed.Load(), func(e entries, _ uint64) { rows = e.visible(audience) }); err != nil {
		return nil, err
	}
	result := make([]Article, 0, len(rows))
	for _, r := range rows {
		a, err := c.materialize(ctx, r)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, nil
}

// Watch supplies one permission-filtered snapshot followed by ordered commits.
func (c *Store) Watch(ctx context.Context, audience Audience, emit func(string, uint64, Article), ready func()) error {
	return c.watch(ctx, audience, false, emit, ready)
}

// WatchIndex omits the body in the initial snapshot. The gateway strips
// unfocused live bodies before sending them to index subscribers.
func (c *Store) WatchIndex(ctx context.Context, audience Audience, emit func(string, uint64, Article), ready func()) error {
	return c.watch(ctx, audience, true, emit, ready)
}

func (c *Store) watch(ctx context.Context, audience Audience, index bool, emit func(string, uint64, Article), ready func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := c.view.Read(ctx, c.committed.Load(), func(entries, uint64) {}); err != nil {
		return err
	}
	rows, tail, err := projection.Subscribe(ctx, c.view, func(e entries) []row { return e.visible(audience) }, func(e entries) (row, bool) { return e.last, true })
	if err != nil {
		return err
	}
	visible := make(map[string]bool, len(rows))
	for _, r := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if index {
			r.article.Content = ""
			r.omitted = false
		}
		a, err := c.materialize(ctx, r)
		if err != nil {
			return err
		}
		visible[r.key] = true
		emit(r.key, r.version, a)
	}
	ready()
	for r := range tail {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a := r.article
		if a.Id == uuid.Nil || !audience.includes(a) {
			if !visible[r.key] {
				continue
			}
			delete(visible, r.key)
			a = Article{}
		} else {
			visible[r.key] = true
			a.Tags = slices.Clone(a.Tags)
		}
		emit(r.key, r.version, a)
	}
	return projection.ErrUnavailable
}
