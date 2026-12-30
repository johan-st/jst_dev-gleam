package access

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"scion"
	"scion/opgrant"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access/api"
)

const bucket = "jst_access"
const head = "authority"

// Store shares a single authenticated revision across the jst.dev machines.
// A writer never retries a decision made against an older revision.
type Store struct {
	kv       jetstream.KeyValue
	key      [32]byte
	now      func() time.Time
	mu       sync.Mutex
	lastTime int64
	high     uint64
	cached   *scion.Snapshot
	floor    opgrant.Watermark
	issuer   *opgrant.Issuer
	verifier *opgrant.Verifier
}

type record struct {
	Body json.RawMessage
	MAC  []byte
}

// Key decodes a dedicated 256-bit secret, independent of login credentials.
func Key(encoded string) ([32]byte, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(b) != 32 || [32]byte(b) == [32]byte{} {
		return [32]byte{}, errors.New("expected a 32-byte random key in standard base64")
	}
	return [32]byte(b), nil
}

// Open never creates or repairs authority at server startup.
func Open(ctx context.Context, js jetstream.JetStream, key [32]byte) (*Store, error) {
	if key == [32]byte{} {
		return nil, api.ErrInvalid
	}
	kv, err := js.KeyValue(ctx, bucket)
	if err != nil {
		return nil, err
	}
	s := &Store{kv: kv, key: key, now: time.Now}
	if _, err = s.read(ctx); err != nil {
		return nil, err
	}
	if err = s.configureOperations(); err != nil {
		return nil, err
	}
	return s, nil
}

// Bootstrap is an operator-only, one-shot operation. All Scion transitions
// and the protected admin assignment become visible in one create-only write.
func Bootstrap(ctx context.Context, js jetstream.JetStream, key, rootSeed [32]byte, id string) error {
	if key == rootSeed || key == [32]byte{} || rootSeed == [32]byte{} {
		return api.ErrInvalid
	}
	s := &Store{key: key, now: time.Now}
	at, err := s.clock()
	if err != nil {
		return err
	}
	t := &transaction{Store: s, at: at, state: state{
		Roles: presets(), Members: map[string]assignment{id: {Grant: initialGrant}}, Invites: map[string]invite{},
	}}
	signer := ed25519.NewKeyFromSeed(rootSeed[:])
	trust := scion.RootTrust{RealmID: realm, SubjectID: root, KeyID: root, PublicKey: signer.Public().(ed25519.PublicKey), Epoch: 1}
	if err = t.apply(scion.Bootstrap(trust, "operator", id)); err != nil {
		return err
	}
	if err = t.enroll(id); err != nil {
		return err
	}
	if err = t.provision(ctx, id, signer); err != nil {
		return err
	}
	if !t.mayGrant(ctx, id, bootstrapGrants()) || len(t.actions(ctx, id)) != len(Catalog()) {
		return api.ErrDenied
	}

	// Only a new bucket may be initialized. A missing key in an existing
	// bucket is a recovery incident, never a new installation.
	if _, err = js.KeyValue(ctx, bucket); !errors.Is(err, jetstream.ErrBucketNotFound) {
		if err != nil {
			return err
		}
		return api.ErrConflict
	}
	s.kv, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: bucket, History: 8, Storage: jetstream.FileStorage, MaxBytes: 8 << 20, MaxValueSize: 900 << 10})
	if err != nil {
		return err
	}
	return t.commit(ctx)
}

func (s *Store) read(ctx context.Context) (*transaction, error) {
	t, err := s.readStored(ctx)
	if err != nil {
		return nil, err
	}
	if t.Schema != currentSchema || t.Issued == nil {
		return nil, errors.New("scoped Scion grants required: run scion-bootstrap -upgrade offline")
	}
	return t, nil
}

func (s *Store) readStored(ctx context.Context) (*transaction, error) {
	if s == nil {
		return nil, errors.New("Scion is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	entry, err := s.kv.Get(ctx, head)
	if err != nil {
		return nil, err
	}
	at, err := s.clock()
	if err != nil {
		return nil, err
	}
	t := &transaction{Store: s, at: at}
	var r record
	if json.Unmarshal(entry.Value(), &r) != nil || !hmac.Equal(r.MAC, s.mac("authority", r.Body)) || json.Unmarshal(r.Body, &t.state) != nil ||
		t.Authority.RealmID != realm || t.Revision != entry.Revision() || t.Revision == 0 {
		return nil, scion.ErrStateCorrupt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.Revision() < s.high {
		return nil, scion.ErrStateCorrupt
	}
	if s.cached == nil || entry.Revision() != s.high {
		snap, err := scion.NewSnapshot(t.Authority)
		if err != nil {
			return nil, err
		}
		s.high, s.cached = entry.Revision(), snap
		s.floor = t.watermark()
	}
	t.snap = s.cached
	return t, nil
}

func (t *transaction) commit(ctx context.Context) error {
	prev := t.Revision
	t.Revision++
	body, err := json.Marshal(t.state)
	if err != nil {
		return err
	}
	data, err := json.Marshal(record{body, t.mac("authority", body)})
	if err != nil {
		return err
	}
	now, err := t.clock()
	if err != nil {
		return err
	}
	for _, tr := range t.transitions {
		if err = tr.ValidateCommit(now); err != nil {
			return err
		}
	}
	// KV.Update(...,0) requires no previous message, even a tombstone.
	revision, err := t.kv.Update(ctx, head, data, prev)
	if errors.Is(err, jetstream.ErrKeyExists) {
		return api.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("commit access: %w", err)
	}
	if revision != t.Revision {
		return scion.ErrStateCorrupt
	}
	t.mu.Lock()
	if revision > t.high {
		t.high, t.cached, t.floor = revision, t.snap, t.watermark()
	}
	t.mu.Unlock()
	return nil
}
