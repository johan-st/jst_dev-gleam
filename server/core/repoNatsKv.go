package core

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"jst_dev/server/jst_log"

	"github.com/nats-io/nats.go/jetstream"
)

// RepoUpdate is an update from a repository.
type RepoUpdate[V RepoValue[V]] struct {
	operation Operation
	key       string
	value     V
}

type Operation string

const (
	OperationAdd     Operation = "add"
	OperationUpdate  Operation = "update"
	OperationDelete  Operation = "delete"
	OperationUnknown Operation = "unknown"
)

func (u *RepoUpdate[V]) IsPut() bool {
	return u.operation == OperationAdd
}

func (u *RepoUpdate[V]) IsUpdate() bool {
	return u.operation == OperationUpdate
}

func (u *RepoUpdate[V]) IsDelete() bool {
	return u.operation == OperationDelete
}

func (u *RepoUpdate[V]) Key() string {
	return u.key
}

func (u *RepoUpdate[V]) Value() V {
	return u.value
}

// --- REPO KV ---

// repoKv is a standard repository that uses a key-value store to store values.
// In memory cache is used to store values. It is updated when the key-value store is updated.
// TODO: make the cache an LRU cache.
// TODO: add a size limit to the cache.
type repoKv[V RepoValue[V]] struct {
	l            *jst_log.Logger
	kv           jetstream.KeyValue
	ctx          context.Context
	indexes      []func(key string, previous, current V)
	cache        map[string]V
	cacheMu      sync.RWMutex
	kvWatcher    jetstream.KeyWatcher
	watchers     []chan RepoUpdate[V]
	watchersMu   sync.RWMutex
	closeOnce    sync.Once
	closed       atomic.Bool
	lastRevision uint64
	inSyncWg     sync.WaitGroup
}

// NewRepoKv creates a new RepoKv instance with the provided context and key-value store.
// Optional index functions receive the initial snapshot before return and then each live change.
// They run under the cache lock and must not call back into the repository.
func NewRepoKv[V RepoValue[V]](
	ctx context.Context,
	l *jst_log.Logger,
	kv jetstream.KeyValue,
	indexes ...func(key string, previous, current V),
) (Repo[V], error) {
	r := &repoKv[V]{
		l:            l,
		kv:           kv,
		indexes:      indexes,
		ctx:          ctx,
		cache:        make(map[string]V),
		cacheMu:      sync.RWMutex{},
		kvWatcher:    nil,
		watchers:     make([]chan RepoUpdate[V], 0),
		watchersMu:   sync.RWMutex{},
		closeOnce:    sync.Once{},
		closed:       atomic.Bool{},
		lastRevision: 0,
		inSyncWg:     sync.WaitGroup{},
	}

	// Start watching the KeyValue store for changes
	watcher, err := kv.WatchAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create kv watcher: %w", err)
	}
	r.kvWatcher = watcher
	r.inSyncWg.Add(1)
	go func(r *repoKv[V]) {
		defer r.inSyncWg.Done()
		for {
			select {
			case <-r.ctx.Done():
				r.Close()
				return
			case entry, ok := <-watcher.Updates():
				if !ok {
					r.Close()
					return
				}
				if entry == nil {
					return
				}
				r.cacheMu.Lock()
				r.lastRevision = entry.Revision()
				r.handleUpdateNoLock(entry)
				r.cacheMu.Unlock()
			}
		}
	}(r)
	if len(indexes) != 0 {
		// Callers can query their own indexes immediately, before any repo method
		// waits for sync. For example, login looks up a user ID by email or username.
		r.inSyncWg.Wait()
		if r.closed.Load() {
			return nil, fmt.Errorf("KV watcher closed before initial snapshot")
		}
	}
	go r.broadcastLoop()
	return r, nil
}

func (r *repoKv[V]) Keys() (<-chan string, error) {
	r.inSyncWg.Wait()
	keys, err := r.kv.ListKeys(r.ctx)
	if err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	return keys.Keys(), nil
}

func (r *repoKv[V]) Get(key string) (V, error) {
	r.inSyncWg.Wait()
	var value V
	entry, err := r.kv.Get(r.ctx, key)
	if err != nil {
		return value, fmt.Errorf("get: %w", err)
	}
	bytes := entry.Value()
	value, err = value.FromBytes(bytes)
	if err != nil {
		return value, fmt.Errorf("value from bytes: %w", err)
	}
	return value, nil
}

func (r *repoKv[V]) History(key string) ([]V, error) {
	r.inSyncWg.Wait()
	var (
		entries []V
	)

	kvEntries, err := r.kv.History(r.ctx, key)
	if err != nil {
		return entries, fmt.Errorf("get: %w", err)
	}

	for _, entry := range kvEntries {
		var value V
		value, err = value.FromBytes(entry.Value())
		if err != nil {
			return entries, fmt.Errorf("value from bytes: %w", err)
		}
		entries = append(entries, value)
	}
	return entries, nil
}

func (r *repoKv[V]) Put(key string, value V) error {
	r.inSyncWg.Wait()
	_, err := r.kv.Put(r.ctx, key, value.Bytes())
	if err != nil {
		return fmt.Errorf("put: %w", err)
	}
	return nil
}

func (r *repoKv[V]) Delete(key string) error {
	r.inSyncWg.Wait()
	err := r.kv.Delete(r.ctx, key)
	if err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

func (r *repoKv[V]) Watch() (<-chan RepoUpdate[V], error) {
	r.inSyncWg.Wait()
	// Create a new channel for this watcher
	watcherChan := make(chan RepoUpdate[V])

	// Register the watcher
	r.watchersMu.Lock()
	if r.closed.Load() {
		r.watchersMu.Unlock()
		return nil, fmt.Errorf("repo closed")
	}
	r.watchers = append(r.watchers, watcherChan)
	r.watchersMu.Unlock()

	// Return the channel
	return watcherChan, nil
}

func (r *repoKv[V]) Close() error {
	if !r.closed.CompareAndSwap(false, true) {
		r.l.Debug("repo already closed")
		return fmt.Errorf("repo already closed")
	}
	// Stop the KV watcher
	if r.kvWatcher != nil {
		_ = r.kvWatcher.Stop()
	}

	// Close all watcher channels
	r.watchersMu.Lock()
	for _, watcherChan := range r.watchers {
		close(watcherChan)
	}
	r.watchers = make([]chan RepoUpdate[V], 0)
	r.watchersMu.Unlock()

	// Close the main updates channel
	// The original code had a `r.updates` field, but it's not defined in the provided file.
	// Assuming it's a placeholder for a channel that would be used for updates.
	// For now, removing it as it's not part of the provided file.

	return nil
}

// entryToUpdate converts a NATS KeyValue entry to a RepoUpdate
func (r *repoKv[V]) entryToUpdate(entry jetstream.KeyValueEntry) RepoUpdate[V] {
	key := entry.Key()

	// Determine operation type
	var operation Operation
	switch entry.Operation() {
	case jetstream.KeyValuePut:
		operation = OperationAdd
	case jetstream.KeyValueDelete:
		operation = OperationDelete
	case jetstream.KeyValuePurge:
		operation = OperationDelete
	default:
		r.l.Error("unknown operation: " + entry.Operation().String())
		operation = OperationUnknown
	}

	// For delete operations, we don't need to deserialize the value
	if operation == OperationDelete {
		return RepoUpdate[V]{
			operation: operation,
			key:       key,
		}
	}

	// For put operations, deserialize the value
	var value V
	value, err := value.FromBytes(entry.Value())
	if err != nil {
		// Log error but don't fail the update
		r.l.Error("value from bytes: " + err.Error())
		return RepoUpdate[V]{
			operation: operation,
			key:       key,
		}
	}

	return RepoUpdate[V]{
		operation: operation,
		key:       key,
		value:     value,
	}
}

// broadcastUpdate sends an update to all registered watchers
func (r *repoKv[V]) broadcastUpdate(update RepoUpdate[V]) {
	r.watchersMu.RLock()
	defer r.watchersMu.RUnlock()

	for _, watcherChan := range r.watchers {
		select {
		case watcherChan <- update:
		case <-r.ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
			r.l.Error("watcher channel full, skipping update")
		}
	}
}

func (r *repoKv[V]) broadcastLoop() {
	r.inSyncWg.Wait()
	watcher := r.kvWatcher
	for {
		select {
		case <-r.ctx.Done():
			r.Close()
			return
		case entry, ok := <-watcher.Updates():
			if !ok {
				return
			}
			if entry == nil {
				r.l.Debug("broadcastLoop received nil entry, continuing")
				continue
			}
			r.handleUpdate(entry)
			r.broadcastUpdate(r.entryToUpdate(entry))
		}
	}
}

func (r *repoKv[V]) handleUpdate(entry jetstream.KeyValueEntry) {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	r.handleUpdateNoLock(entry)
}

func (r *repoKv[V]) handleUpdateNoLock(entry jetstream.KeyValueEntry) {
	update := r.entryToUpdate(entry)
	for _, index := range r.indexes {
		index(update.Key(), r.cache[update.Key()], update.Value())
	}
	switch {
	case update.IsPut():
		r.cache[update.Key()] = update.Value()
	case update.IsUpdate():
		r.cache[update.Key()] = update.Value()
	case update.IsDelete():
		delete(r.cache, update.Key())
	}
}
