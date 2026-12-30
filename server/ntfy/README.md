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

Who stores an optional private `notifications` field on the account in `who_users`. The first profile visit initializes a disabled topic with an account revision check. The preference revision protects against stale tabs and advances only on a preference write. Delivery only reads settings. Ordinary profile, directory and JWT responses omit them.

Use [who/api](../who/api/api.go) for settings and [ntfy/api](api/api.go) for delivery.

| Subject | Payload | Behavior |
| --- | --- | --- |
| `svc.who.users.notifications` | `NotificationRequest` | Read or replace the account's private settings. LookupOnly never creates defaults. |
| `ntfy.user.notification` | `Notification` with `UserID` and no explicit topic | Resolve the enabled topic at delivery time. Missing or disabled settings suppress the send. |
| `ntfy.notification` | `Notification` | Existing site sends with an explicit destination. |

[Hnefatafl](../games/hnefatafl/README.md#turn-notifications) publishes one-way turn alerts. For interactive tests the gateway uses NATS request/reply and checks service errors. Personal sends go to public topics without credentials. The optional `NTFY_TOKEN` applies only to explicit site destinations. Keep private data, invite tokens and login links out of messages.

## Migrating older installations

From `server`, run `go run ./cmd/notifications-migrate -server <url> -creds <path>` for a read-only plan. Pause legacy preference writes, then use `-mode apply` to copy settings. The command keeps the original topic, opt-in and acknowledged revision. It refuses to overwrite different settings or create missing accounts.

After all workers use Who, run `-mode verify`. This checks the old bucket, account records and live read-only delivery lookup. Retire the old bucket only after successful verification. An older worker can recreate the bucket or drop the new account field on a profile update.

## Verification

Run `go test ./cmd/notifications-migrate ./who/... ./ntfy/... ./web` from `server` and `gleam test` from `jst_lustre`. The notification tests use a local HTTP stand-in for ntfy.sh.
