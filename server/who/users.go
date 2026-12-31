package who

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/core"
	"jst_dev/server/jst_log"
	"jst_dev/server/who/api"
)

// --- USER VALUE ---

type UserRepoValue struct {
	api.User
	// Opt out of game invitation lists. Missing on older accounts means listed.
	Unlisted      bool                         `json:"unlisted,omitempty"`
	PasswordHash  string                       `json:"passwordHash"`
	Revision      uint64                       `json:"revision"`
	Notifications *api.NotificationPreferences `json:"notifications,omitempty"`
	kvRevision    uint64
}

func (u UserRepoValue) Bytes() []byte {
	data, err := json.Marshal(u)
	if err != nil {
		panic("UserRepoValue.Bytes") // TODO: evaluate this. Do I need another interface for the repo?
	}
	return data
}

func (u UserRepoValue) FromBytes(value []byte) (UserRepoValue, error) {
	err := json.Unmarshal(value, &u)
	if err != nil {
		return UserRepoValue{}, err
	}
	return u, nil
}

// --- REPO ---
type userRepo struct {
	core.Repo[UserRepoValue]
	ctx           context.Context
	kv            jetstream.KeyValue
	emailToKey    map[string]string
	usernameToKey map[string]string
	mu            sync.RWMutex
}

// NewUserRepo initializes and returns a UserRepo backed by a JetStream key-value store.
// Returns an error if the key-value store cannot be set up.
func NewUserRepo(ctx context.Context, nc *nats.Conn, l *jst_log.Logger) (*userRepo, error) {
	l = l.WithBreadcrumb("new")
	l.Debug("creating user repo kv")
	kv, err := setupUserKV(ctx, nc)
	if err != nil {
		return nil, fmt.Errorf("repo setup: %w", err)
	}
	ur := &userRepo{
		ctx:           ctx,
		kv:            kv,
		emailToKey:    make(map[string]string),
		usernameToKey: make(map[string]string),
	}
	ur.Repo, err = core.NewRepoKv(ctx, l, kv, ur.indexChange)
	if err != nil {
		return nil, fmt.Errorf("create repo: %w", err)
	}
	l.Debug("user repo created")
	return ur, nil
}

func (ur *userRepo) Keys() (<-chan string, error) {
	return ur.Repo.Keys()
}

func (ur *userRepo) Get(key string) (UserRepoValue, error) {
	return ur.get(ur.ctx, key)
}

func (ur *userRepo) get(ctx context.Context, key string) (UserRepoValue, error) {
	entry, err := ur.kv.Get(ctx, key)
	if err != nil {
		return UserRepoValue{}, fmt.Errorf("get user: %w", err)
	}
	user, err := (UserRepoValue{}).FromBytes(entry.Value())
	if err != nil {
		return UserRepoValue{}, err
	}
	user.kvRevision = entry.Revision()
	return user, nil
}

func (ur *userRepo) History(key string) ([]UserRepoValue, error) {
	return ur.Repo.History(key)
}
func (ur *userRepo) Put(key string, value UserRepoValue) error {
	return ur.put(ur.ctx, key, value)
}

func (ur *userRepo) put(ctx context.Context, key string, value UserRepoValue) error {
	// A stale login, profile edit or permission update must never undo a
	// password change made by another worker on the shared NATS account.
	var err error
	if value.kvRevision == 0 {
		_, err = ur.kv.Create(ctx, key, value.Bytes())
	} else {
		_, err = ur.kv.Update(ctx, key, value.Bytes(), value.kvRevision)
	}
	if err != nil {
		return fmt.Errorf("save user: %w", err)
	}
	ur.mu.Lock()
	if value.Email != "" {
		ur.emailToKey[value.Email] = key
	}
	ur.usernameToKey[value.Username] = key
	ur.mu.Unlock()
	return nil
}

func (ur *userRepo) Delete(key string) error {
	// Get the value first to update caches
	value, err := ur.Get(key)
	if err != nil {
		return ur.Repo.Delete(key) // Still try to delete even if Get fails
	}
	if err := ur.Repo.Delete(key); err != nil {
		return err
	}
	ur.mu.Lock()
	delete(ur.emailToKey, value.Email)
	delete(ur.usernameToKey, value.Username)
	ur.mu.Unlock()
	return nil
}

func (ur *userRepo) Watch() (<-chan core.RepoUpdate[UserRepoValue], error) {
	return ur.Repo.Watch()
}

func (ur *userRepo) indexChange(key string, previous, current UserRepoValue) {
	ur.mu.Lock()
	defer ur.mu.Unlock()
	if ur.emailToKey[previous.Email] == key {
		delete(ur.emailToKey, previous.Email)
	}
	if ur.usernameToKey[previous.Username] == key {
		delete(ur.usernameToKey, previous.Username)
	}
	if current.ID != "" {
		if current.Email != "" {
			ur.emailToKey[current.Email] = key
		}
		ur.usernameToKey[current.Username] = key
	}
}

func (ur *userRepo) lookupID(email, username string) string {
	ur.mu.RLock()
	defer ur.mu.RUnlock()
	if id := ur.emailToKey[email]; email != "" && id != "" {
		return id
	}
	return ur.usernameToKey[username]
}

func (ur *userRepo) GetByEmail(email string) (UserRepoValue, error) {
	ur.mu.RLock()
	key, ok := ur.emailToKey[email]
	ur.mu.RUnlock()
	if !ok {
		return UserRepoValue{}, fmt.Errorf("email not found")
	}
	return ur.Get(key)
}

func (ur *userRepo) GetByUsername(username string) (UserRepoValue, error) {
	ur.mu.RLock()
	key, ok := ur.usernameToKey[username]
	ur.mu.RUnlock()
	if !ok {
		return UserRepoValue{}, fmt.Errorf("username not found")
	}
	return ur.Get(key)
}

// --- SETUP ---

// setupUserKV initializes and returns a JetStream key-value store bucket named "who_users" for storing users in JSON format.
// The bucket is configured with a 1MB maximum value size, 64 history entries, and file storage.
// Returns the created key-value store or an error if initialization fails.
func setupUserKV(ctx context.Context, nc *nats.Conn) (jetstream.KeyValue, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("jetstream new: %w", err)
	}
	kv, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:       "who_users",
		Description:  "who users by id",
		MaxValueSize: 1024 * 1024 * 1,  // 1 MB
		MaxBytes:     1024 * 1024 * 50, // 50 MB,
		History:      64,
		Storage:      jetstream.FileStorage,
		Compression:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("kv create: %w", err)
	}
	return kv, nil
}
