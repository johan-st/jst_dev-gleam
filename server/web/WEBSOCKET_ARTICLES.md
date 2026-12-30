# WebSocket Articles API

Lustre uses HTTP for commands and a focused WebSocket feed for reads. The same article store supports HTTP reads and older WebSocket clients. Each server builds one ordered projection from the latest record per key in `KV_article` and follows new commits. No new stream, copy or migration is needed.

## Live articles

Connect to `/ws` with the usual session cookie. Send the following message to subscribe.

```json
{"op":"article_watch","target":"article","data":{"cursor":""}}
```

The first replay contains metadata in `kv_msg` events, followed by `in_sync` with an opaque cursor. Keep the cursor in the Lustre model only after sync or an applied live change. Send the selected article ID when opening a document. Supply the revision of a cached body, or zero to request the body.

```json
{"op":"article_focus","target":"article","data":{"key":"<uuid>","rev":0}}
```

A focused `article_body` has the same payload as a KV put. A point read carries no cursor. Live commits carry a cursor and send the body only to focused readers. A blank key clears focus. Unpublishing sends a delete to public readers. Keep local edits separate from the server version and submit the original `revision` on PUT. A 409 means the document changed.

On reconnect, send the last applied cursor on `article_watch`. The server coalesces changes by key and retains 256 removals and an idle feed for 30 seconds. A cursor from a different audience, machine, or expired feed causes `article_reset` and a full metadata replay. Reapply focus after sync. Drop the previous model on a change of identity or permissions.

## Visibility

Publication requires `published_at > 0`. Drafts and retained history require **article.read** on the owner’s article. **Use** covers the reader’s own drafts. **Manage** covers all owners, including unowned legacy drafts. Each scope has a separate replay cursor and snapshot. This rule covers HTTP, focused feeds and the older `kv_sub` protocol. Delegation by itself grants no read access. The server checks again before sending private batches, periodically and at session expiry. A 1008 close signals a session change.

## Connection

Connect to the WebSocket endpoint:
```
ws://localhost:8080/ws
```

### Auth and CORS
- WebSocket upgrade runs through the HTTP middleware. If the `jst_dev_who` JWT cookie is present and valid, the user is associated with the connection.
- Origins must be in the allowed list. See server for the exact set.

## Message Envelope

All messages are JSON with this envelope:

```json
{
  "op": "operation_name",
  "target": "subject_or_bucket_or_stream",
  "data": { /* operation-specific data, optional */ }
}
```

Note: `inbox` is currently unused. There is no request/response `reply` flow in the implementation.

## Client Operations

### 1) Subscribe to a NATS subject

Client → Server
```json
{ "op": "sub", "target": "time.seconds" }
```

Server → Client (for each message)
```json
{ "op": "sub_msg", "target": "time.seconds", "data": { /* original payload */ } }
```

Requires capability: `subjects` must include a pattern matching the subject.

### 2) Unsubscribe

Client → Server
```json
{ "op": "unsub", "target": "time.seconds" }
```

Also stops a KV watcher if `target` matches a previously watched bucket.

### 3) Subscribe to a KV bucket (older article clients)

Client → Server
```json
{ "op": "kv_sub", "target": "article", "data": { "pattern": ">" } }
```

Server → Client
```json
{ "op": "kv_msg", "target": "article", "data": { "op": "in_sync", "rev": 0 } }
{ "op": "kv_msg", "target": "article", "data": { "op": "put", "rev": 2, "key": "<id>", "value": "<json>" } }
{ "op": "kv_msg", "target": "article", "data": { "op": "delete", "rev": 3, "key": "<id>", "value": "" } }
{ "op": "kv_msg", "target": "article", "data": { "op": "purge", "rev": 4, "key": "<id>", "value": "" } }
```

Notes:
- Each server shares one watcher per bucket and filters updates locally for each subscriber.
- The server replays the matching snapshot in revision order, sends `in_sync`, then forwards live updates.
- Older article clients receive full visible records and use the same Scion audience as the index.

### 4) Subscribe to JetStream (pull)

Client → Server
```json
{
  "op": "js_sub",
  "target": "<stream>",
  "data": { "filter": "<subject>", "start_seq": 0, "batch": 50 }
}
```

Server → Client (for each fetched message)
```json
{ "op": "js_msg", "target": "<stream>", "data": { "op": "js_msg", "target": "<stream>", "data": <original message bytes> } }
```

Notes:
- `filter` is required to form a concrete subject binding.
- Implementation detail: `js_msg` is currently double-encoded (outer envelope contains a JSON-encoded inner envelope). Parse `data` once more to get the original payload.
- The bridge shares a consumer per user, stream and filter. The current public feed list grants no JetStream access.

## Server Events

- `sub_msg` — forwarded NATS subject payloads
- `kv_msg` — KV watcher events (`in_sync`, `put`, `delete`, `purge`)
- `js_msg` — JetStream messages (see double-encoding note above)
- `error` — fatal issues (e.g., JetStream unavailable, backpressure timeout)

## Capabilities and Authorization

The generic bridge allows `time.seconds` and the `article` and `url_short` KV buckets.
It accepts no write commands. Who, Scion and chat data stay off the public bridge.
[Chat](../../CHAT_REQUEST_FEATURE.md) uses `/api/chat/live` for authorized room views.

Scion checks current action grants on article writes. Creating, editing,
publishing and deleting have independent grants. Editing published content
requires both edit and publish. A publisher may change the publication time
alone. See [access management](../access/README.md).

## Articles CRUD (HTTP)

The API returns actual JetStream revisions. History lookup uses the exact retained revision.

| HTTP Endpoint | Purpose |
|---------------|---------|
| `GET /api/article` | List articles |
| `POST /api/article` | Create article |
| `GET /api/article/{id}` | Get article |
| `PUT /api/article/{id}` | Update article |
| `DELETE /api/article/{id}` | Delete article |
| `GET /api/article/{id}/revisions` | Article history |
| `GET /api/article/{id}/revisions/{revision}` | Specific revision |

## Errors

Server sends error envelopes and may close the connection:

```json
{ "op": "error", "data": { "reason": "jetstream unavailable" } }
{ "op": "error", "data": { "reason": "backpressure timeout" } }
```

Unknown operations are ignored (logged server-side).

## Security Notes

- Auth via cookie (`jst_dev_who`) JWT; the same cookie used by HTTP is used for WebSocket auth context.
- CORS/Origin check is enforced at upgrade time.
- Capability checks are applied to all subscriptions.
