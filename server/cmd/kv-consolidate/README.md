# Consolidate private KV buckets

Use the operator tool from the server directory with the site NATS credentials.
The default mode inspects source metadata only. It prints counts and revisions.
The command neither prints payloads nor persists a local copy.

| Group | Source KV | Destination KV | Key prefix |
|---|---|---|---|
| internal | jst_inbox | INTERNAL_STATE | settings. |
| internal | PROJECTION_SNAPSHOTS | INTERNAL_STATE | snapshot. |
| chat | CHAT_READ | CHAT_DATA | read. |
| chat | CHAT_FILES | CHAT_DATA | file. |

1. Run `go run ./cmd/kv-consolidate -server <url> -creds <file> -group internal -mode plan`. Repeat for `-group chat`. Record counts, take any required backups and prepare the new binary before stopping legacy writers.
2. Quiesce old instances and verify the source revisions. At the hard stream limit, `-group internal -mode release-empty-inbox` frees the first slot only when the old inbox has never been written. A configured inbox requires a free slot first.
3. For `internal`, run `-mode copy` then `-mode verify`. Check the counts against the plan. Copy uses create-only writes and rejects conflicting values. The contact setting keeps its previous pause or resume value. An absent setting retains the default enabled behavior.
4. When a slot is needed, run `-group internal -mode retire`. This rechecks all keys, values, expiry, generation, revisions and consumers before removing the old buckets. Run copy and verify for `chat`. Migrated entries retain their remaining lifetime rounded down by up to three seconds. The command refuses to reset or extend an expiry.
5. Start the new release and verify the guest inbox and game service. Retire each remaining group after verification. If a value has changed, compare revisions before continuing. The tool refuses to overwrite a newer destination. Check both new buckets and the final stream count.
6. Keep a compatible image for rollback. An old binary would recreate separate stores and miss writes made after migration.

To clean up checkpoints, target individual `snapshot.` keys only. Keep the `settings.` namespace intact. The chat and game journals stay in place.
