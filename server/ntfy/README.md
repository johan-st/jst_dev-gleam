# Notifications with ntfy.sh

## Set up a device

1. Sign in to jst.dev and open **Profile → Notifications**. The first visit generates and saves a random topic. You can also enter your own topic name.
2. Copy the topic into the [ntfy app](https://docs.ntfy.sh/subscribe/phone/) and subscribe on ntfy.sh. Repeat on each device that should receive alerts.
3. Select **Enable notifications**, then **Send test**. Success means ntfy.sh accepted the message. Check the app to confirm receipt.

**Turn off** stops future personal alerts and keeps the saved topic. If you change the topic, subscribe to the new name on your devices. Changing the setting in jst.dev does not manage subscriptions in the ntfy app.

The signed-in owner needs both `profile.read` and `profile.edit` for every settings endpoint. On ntfy.sh, anyone who knows a public topic can read or publish messages. Keep the generated name secret. [Topic names](https://docs.ntfy.sh/publish/#picking-a-topic) are case-sensitive and use 1–64 ASCII letters, digits, hyphens or underscores. The service rejects reserved routes.

## HTTP API

All three endpoints require a session whose subject matches `{id}`. Responses use `Cache-Control: no-store`. Use `Content-Type: application/json` for writes.

| Method | Path | Action |
| --- | --- | --- |
| GET | `/api/users/{id}/notifications` | Read the topic and opt-in. The initial setting is off. |
| PUT | `/api/users/{id}/notifications` | Send the topic, enabled flag and revision from the last read. A stale revision returns 409. Reload before saving again. |
| POST | `/api/users/{id}/notifications/test` | Send a fixed message to the saved topic. Returns 204 on acceptance or 409 when disabled. |

The public `POST /api/notifications` form still contacts the site owner.

## NATS service

The existing `ntfy` service owns the file-backed JetStream KV bucket `ntfy`, keyed by account ID. The bucket is private to the server. First reads use an atomic create so concurrent workers agree on the default topic. Sending never creates a preference.

Use the types in [ntfy/api](api/api.go).

| Subject | Payload | Behavior |
| --- | --- | --- |
| `ntfy.user.preferences` | `PreferencesRequest` | Read or replace the account's `Preferences`. |
| `ntfy.user.notification` | `Notification` with `UserID` and no explicit topic | Resolve the enabled topic at delivery time. Missing or disabled settings suppress the send. |
| `ntfy.notification` | `Notification` | Existing site sends with an explicit destination. |

[Hnefatafl](../games/hnefatafl/README.md#turn-notifications) publishes one-way turn alerts. For interactive tests the gateway uses NATS request/reply and checks service errors. Personal sends go to public topics without credentials. The optional `NTFY_TOKEN` applies only to explicit site destinations. Keep private data, invite tokens and login links out of messages.

## Verification

Run `go test ./ntfy/... ./web` from `server` and `gleam test` from `jst_lustre`. The notification tests use a local HTTP stand-in for ntfy.sh.
