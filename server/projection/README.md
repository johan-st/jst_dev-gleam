# Warm projections

A runner keeps active keys in Go memory. The JetStream journal is authoritative. Each server has an independent live consumer and uses the private `INTERNAL_STATE` KV bucket. Checkpoints use `snapshot.*`. Limit checkpoint removal to that prefix. Clearing the entire bucket would also remove the durable `settings.contact` inbox preference.

## Choosing a projection

- Use [Runner](projection.go) for per-key decisions and recovery. A cache miss checks a single subject. The checkpoints accelerate this path.
- Use [Follow](view.go) for a complete secondary index. It consumes a retained prefix and its live tail in order. KV uses the last value per subject. Permanent journals verify sequence continuity. Chat permits gaps left by expired posts. The index rebuilds from the retained data on start and after consumer loss. Include that work in startup and memory budgets.
- Call `View.Read` with the last acknowledged sequence for read-after-write. A zero minimum gives the latest locally applied state, which can trail another writer. Use `Subscribe` to capture a snapshot and install a local change listener under one lock. A lost consumer invalidates its listeners. A subscriber that fills its 64-entry queue must rebuild from a fresh snapshot. Callbacks run inside the lock and must only copy data.
- Use both when an operation depends on several keys. For example, a short-code claim can use `UpdateAt` with the directory's stream position plus the link's own version. A concurrent change forces a new decision. An ordinary edit or access count only checks the affected link.

## Adding a journal

1. Give the feature a journal name and a subject prefix ending in a dot. The key must be one token. Every event implements `Base() uint64` with the previous committed sequence for that key. Events for other keys can intervene.
2. Open one `projection.Runner` per feature per server. Supply the pure `Apply` function, a size estimate, the checkpoint schema and the storage budgets. State must round-trip through JSON. Treat all returned maps, slices and pointers as immutable.
3. Call `Update(ctx, key, decide)` with a verified actor and typed input. Return a proposed event, an error, or nil for a no-op. The runner validates the encoded candidate with `Apply` and installs it after PubAck. It serializes local decisions in 64 lock stripes. Other servers compete through the expected last sequence on that exact subject.
4. Use `Read` for the local view and `Current` to check the broker head. Call the feature's authorization and view logic before responding. Keep credential hashes, internal events and checkpoint data private.

A conflict requires a domain decision. Games re-evaluate a competing move once. A timeout can follow a successful append. Reconcile against a recorded move ID or the exact saved revision before retrying. Each feature defines its own retry horizon.

## Recovery and live delivery

- The live consumer starts before a cold read captures the subject head. Recovery installs a matching checkpoint and replays the suffix through that head. Long suffixes and explicit history requests use a temporary filtered consumer. A lost session discards the entire in-memory cache. Reads fail while the feed recovers.
- The checkpoint worker has two pending slots. It skips work under pressure and uses KV revision checks to avoid regression. The namespace binds the stream, creation time, schema and key. A digest detects accidental corruption. A missing, incompatible, oversized or corrupt checkpoint can be rebuilt from the retained journal.
- Subscribe with `Changes` before enumerating a view. An update carries only a key and version. Filter the new value and deduplicate versions. A closed channel requires a fresh snapshot.
- Protect journal subjects and `INTERNAL_STATE` with service-only credentials. This runner assumes permanent events. A journal with expiring records needs separate retained-head and durable-version checks before adoption.

## Rollout

The server works with hosted or embedded JetStream. Check stream and consumer quotas, file storage, per-message TTL support for new chat streams and the maximum payload before deployment.

| Feature | Source | Checkpoint interval | Warm cache |
| --- | --- | ---: | ---: |
| [Hnefatafl](../games/hnefatafl/service.go) | Existing `GAMES_HNEFATAFL` | 12 events per room | 8 MiB |
| [Short links](../urlShort/projection.go) | KV_url_short | Latest value per ID | ID and short-code indexes |
| [Chat](../convo/convo.go) | CHAT | Complete room metadata and expiring posts | Latest 50 posts per room |

Hnefatafl uses the existing 128 MiB journal and a shared 64 MiB snapshot bucket. The bucket requires an additional stream. Check storage and subscription quotas before deployment. Who stores private notification preferences on each account. Only account IDs are recorded for seat notifications. Replaying a game never sends a notification.

Short links stay in the existing KV bucket. Check the largest records before deploying. The 1 KiB value limit includes JetStream concurrency headers. Near-limit legacy destinations can still redirect, but edits and access counts can fail until the record is shortened or the bucket limit is raised. Empty or ambiguous aliases cannot redirect. Owners can still repair the records by ID.

See the [chat deployment notes](../../CHAT_REQUEST_FEATURE.md) for private chat migration. The permission directory uses committed-change signals. Short-link WebSockets share one KV watcher per server.

[Articles](../web/WEBSOCKET_ARTICLES.md) use one warm projection per server on the existing KV bucket. Commits compare the previous per-key sequence. A local read waits for the acknowledged sequence. The catalog budgets 8 MiB for retained bodies and reads overflow by exact sequence. KV history remains bounded by bucket retention.

Who already maintains a username index. A future optimization could project just ID, username and email for directory reads to replace repeated `WatchAll` calls. Keep the authoritative active-account read on the authorization path, and keep credential records out of the directory. The old prototype predates invitation and registration checks.

Run `go test ./projection ./articles ./games/hnefatafl/... ./convo/... ./web` from the server directory with a local broker.
