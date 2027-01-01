package projection

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"jst_dev/server/jst_log"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/sitekv"
)

// Keys enumerates journal subjects, including keys with a deletion event.
// Use for small catalogs, never as an authorization decision.
func (p *Runner[S, E]) Keys(ctx context.Context) ([]string, error) {
	s := p.active.Load()
	if !p.ready(s) {
		return nil, ErrUnavailable
	}
	info, err := p.stream.Info(ctx, jetstream.WithSubjectFilter(p.model.Prefix+"*"))
	if err != nil {
		return nil, err
	}
	if !p.ready(s) || info.Created.UTC().Format(time.RFC3339Nano) != p.generation {
		return nil, ErrUnavailable
	}
	keys := make([]string, 0, len(info.State.Subjects))
	for subject := range info.State.Subjects {
		keys = append(keys, strings.TrimPrefix(subject, p.model.Prefix))
	}
	return keys, nil
}

// Capture a fixed head after the live consumer is installed. While the key
// lock is held, any later commit waits and an earlier delivery is a duplicate.
func (p *Runner[S, E]) recover(ctx context.Context, key string, r record[S]) (record[S], error) {
	subject := p.model.Prefix + key
	head, err := p.stream.GetLastMsgForSubject(ctx, subject)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		if r.Version != 0 {
			return r, ErrGap
		}
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if head.Sequence < r.Version {
		return r, ErrGap
	}
	if r.Version == 0 {
		if entry, err := p.kv.Get(ctx, p.snapshotKey(key)); err == nil {
			if item, ok := p.decode(key, entry.Value()); ok && item.Version <= head.Sequence {
				r.Item = item
			}
		}
	}
	if r.Version == head.Sequence {
		return r, nil
	}
	var last E
	if err := json.Unmarshal(head.Data, &last); err != nil {
		return r, err
	}
	if last.Base() == r.Version {
		// A forged or malformed predecessor must not let a later event
		// silently skip another event on this subject.
		if head.Sequence > r.Version+1 {
			next, err := p.stream.GetMsg(ctx, r.Version+1, jetstream.WithGetMsgSubject(subject))
			if err != nil {
				return r, err
			}
			if next.Sequence != head.Sequence {
				return r, ErrGap
			}
		}
		err = p.apply(&r, head.Sequence, last)
		return r, err
	}
	err = p.Visit(ctx, key, r.Version, head.Sequence, func(seq uint64, event E) error {
		return p.apply(&r, seq, event)
	})
	return r, err
}

// Visit walks the contiguous history of a key in (after, through]. Use it for
// cold recovery and explicit history requests. Concurrent appends cannot
// extend the captured range. The visitor must not modify the journal.
func (p *Runner[S, E]) Visit(ctx context.Context, key string, after, through uint64, visit func(uint64, E) error) error {
	if !token.MatchString(key) || through <= after {
		return ErrGap
	}
	s := p.active.Load()
	if !p.ready(s) {
		return ErrUnavailable
	}
	subject := p.model.Prefix + key
	c, err := p.stream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		FilterSubject: subject, DeliverPolicy: jetstream.DeliverByStartSequencePolicy,
		OptStartSeq: after + 1, AckPolicy: jetstream.AckNonePolicy, InactiveThreshold: 30 * time.Second,
	})
	if err != nil {
		return err
	}
	defer p.stream.DeleteConsumer(ctx, c.CachedInfo().Name)
	for after < through {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !p.ready(s) {
			return ErrUnavailable
		}
		batch, err := c.FetchNoWait(16)
		if err != nil {
			return err
		}
		before := after
		for msg := range batch.Messages() {
			if after == through {
				continue
			}
			meta, err := msg.Metadata()
			if err != nil {
				return err
			}
			seq := meta.Sequence.Stream
			var event E
			if err := json.Unmarshal(msg.Data(), &event); err != nil {
				return err
			}
			if seq <= after || seq > through || event.Base() != after || msg.Subject() != subject {
				return ErrGap
			}
			if err := visit(seq, event); err != nil {
				return fmt.Errorf("replay %s at %d: %w", subject, seq, err)
			}
			after = seq
		}
		if err := batch.Error(); err != nil {
			return err
		}
		if before == after {
			return ErrGap
		}
	}
	return nil
}

// Namespace by journal creation and schema so old processes cannot overwrite
// a checkpoint after a stream replacement or during a rolling upgrade.
func (p *Runner[S, E]) snapshotKey(key string) string {
	return sitekv.SnapshotPrefix + fmt.Sprintf("%s.%x.%d.%s", p.model.Stream, sha256.Sum256([]byte(p.generation)), p.model.Schema, key)
}

// The digest catches accidental corruption and misplaced values. Only trusted
// service credentials may write to the checkpoint bucket.
type checkpoint struct {
	Data   json.RawMessage
	Digest [sha256.Size]byte
}

func (p *Runner[S, E]) digest(key string, data []byte) [sha256.Size]byte {
	// The storage prefix is separate from the original checkpoint identity.
	identity := strings.TrimPrefix(p.snapshotKey(key), sitekv.SnapshotPrefix)
	return sha256.Sum256(append([]byte(identity+"\n"), data...))
}

func (p *Runner[S, E]) decode(key string, data []byte) (Item[S], bool) {
	var c checkpoint
	var item Item[S]
	ok := json.Unmarshal(data, &c) == nil && c.Digest == p.digest(key, c.Data) &&
		json.Unmarshal(c.Data, &item) == nil && item.Key == key && item.Version > 0
	return item, ok
}

func (p *Runner[S, E]) checkpointLoop() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			return
		case item := <-p.snapshots:
			ctx, cancel := context.WithTimeout(p.ctx, 2*time.Second)
			err := p.save(ctx, item)
			cancel()
			if err != nil && p.ctx.Err() == nil && !errors.Is(err, jetstream.ErrKeyExists) {
				jst_log.Events.Error("projection_checkpoint", "stream", p.model.Stream, "sequence", item.Version, "error", jst_log.ErrorCode(err))
			}
		}
	}
}

func (p *Runner[S, E]) save(ctx context.Context, item Item[S]) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	data, err := json.Marshal(checkpoint{Data: raw, Digest: p.digest(item.Key, raw)})
	if err != nil {
		return err
	}
	if int64(len(data))+512 > p.js.Conn().MaxPayload() {
		return nil
	}
	ok, err := sitekv.RoomFor(ctx, p.kv, sitekv.SnapshotBudget, len(data))
	if err != nil || !ok {
		return err
	}
	key := p.snapshotKey(item.Key)
	entry, err := p.kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		_, err = p.kv.Create(ctx, key, data)
		return err
	}
	if err != nil {
		return err
	}
	if current, ok := p.decode(item.Key, entry.Value()); ok && current.Version >= item.Version {
		if current.Version == item.Version {
			return nil
		}
		// A stale writer must leave newer checkpoints alone. A checkpoint
		// ahead of the actual journal can, however, be repaired.
		head, err := p.stream.GetLastMsgForSubject(ctx, p.model.Prefix+item.Key)
		if err != nil {
			return err
		}
		if current.Version <= head.Sequence {
			return nil
		}
	}
	_, err = p.kv.Update(ctx, key, data, entry.Revision())
	return err
}
