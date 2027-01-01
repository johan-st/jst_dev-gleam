# Chat and Push Me

## Start a conversation

- On `/push-me`, **Chat** opens a guest conversation with an optional name.
  The requester can send immediately. One notification goes to the `jst`
  topic. Its link lets signed-in participants join and read retained history.
  The plain room URL alone grants no access. Closing invalidates the link,
  including if the requester later reopens the conversation. After sign-in,
  a closed request, a replaced link and an invalid invitation show the same
  message. Open the newest notification to join a reopened chat. Account
  restrictions and temporary connection failures are shown separately. Reopening with
  no responders requires a new notification. If publishing is unconfirmed,
  use **Retry notification** to send a fresh link in the same room. The old
  link stops working. A successful publish does not guarantee a device read.
- **One-way message** sends a one-way message on `jst`. Administrators can pause
  or resume the contact inbox from Profile.
- On `/chat`, select **New chat** and choose one to seven public accounts.
  New chat always starts an empty room, even with the same people.
  In an existing signed-in chat, any member can select **Options → Invite people**.
  Adding someone to a direct conversation turns it into a group. Up to eight
  accepted and pending members fit in a room. Recipients accept or decline
  independently. Everyone who joins can read the entire retained history,
  including files and edit history. Pending invitations expose no content. Private alerts use the recipient's personal preferences.
  Leaving a group revokes access. The last departure closes the room.
- Existing two-person requests retain their original responder and transfer
  rules. A transfer requires requester approval and revokes the old responder.

The inbox shows previews, times and unread counts. The navigation badge includes
new requests and unread messages outside muted or archived chats. Signed-in
accounts with notifications enabled also receive a best-effort alert for each
new private reply, unless muted. Alerts omit message content. Archiving only
changes inbox visibility. Guests need the site open to receive live alerts.

Sign in on a guest chat link in the same browser and choose **Move chat to my
account** to transfer that conversation. This ends guest access. Signing in
alone never moves messages. Private text drafts and reply references survive reload in the same tab.
They are restored only after the server authorizes the room and confirms
the participant. Sign-out, permission changes and departure clear drafts.
Files and unconfirmed sends stay in memory.

The conversation scrolls between the header and the composer. Open **Options**
to search loaded messages, insert emoji, mute, archive, report, close or block.
Blocking a direct contact closes that room and stops private communication between those identities.
A new guest browser identity counts as a different participant. The closer can
reopen an unreported chat.

Choose the paperclip to check the file name, size and image preview before
sending. JPEGs and PNGs over 512 KiB or 4096 pixels per side are resized
on this device. Choose a source up to 20 MiB and 24 megapixels. The
confirmation shows the exact prepared image and both sizes. Resizing uses
at most 2048 pixels on the longest edge, honors orientation and keeps PNG
transparency. Files that already fit stay byte-for-byte identical. The file
stays local until you choose **Send file**. Sending or
cancelling restores your text draft. You can retry an interrupted upload.
Select a thumbnail to open the full image. **Download** saves the file
without leaving the chat.

Open a message's menu to copy, reply, react, report, edit or delete. Editing
uses the composer and keeps the unsent draft separate. Press Enter to save,
Shift+Enter for another line or Escape to cancel. **Edited** shows earlier
versions with their timestamps, newest first. Only current members
can request them. Deleting your message leaves **Message deleted** in its place
with the author and original time. It clears access to that message's history,
reactions and file. Moderator removals and deletions made before tombstones were
introduced stay hidden. Choose **Reply** to link to a message. Tap the preview to jump to the
original. Previews follow edits and lose their text after removal or expiry.
If the original disappears while you send a reply, the reply returns to the
composer. If you have already started another draft, choose **Send as new**
on the unsent reply to post it without a link. Your newer draft stays in place.
Existing plain-text quotes keep their original wording.

Private history loads 50 messages at a time, up to 500 within seven days.
Game chat keeps the latest 50 messages within seven days. Either supports
reporting a message. The moderation queue contains IDs only. Hiding or deleting
removes access, including download access. Stored originals and file bytes
expire according to their seven-day TTL. Room metadata remains durable.

## Local review

Run `.\review-access.ps1 -Rebuild` at the repository root. The default port is 18409.
Set `$env:JST_REVIEW_PORT` to choose another port. The test server runs for up to
two hours with disposable accounts, an in-process NATS broker and a local
notification subscriber.

1. Visit /push-me. Switch tabs with the arrow keys, start a chat and send
   a message. Reopen the room in the same browser.
2. In a separate browser sign in with the local account `johan-st` and
   password `sample+1`. The uninvited account cannot read the room.
3. Run the browser tests below to check notification links, group invitations,
   accepting and declining, file access after departure and guest game play.
   The test-only notification subscriber keeps all deliveries on loopback.

For automated browser coverage, set `JST_CHAT_E2E` and `JST_GAME_E2E` to the
absolute path of the built static folder. Install Chrome and make
`playwright-core` available to Node. From `server` run
`go test -count=1 ./web -run "Test(Chat|Game|Thread)Browser"`. The tests use loopback
fixtures with disposable accounts.

From `server` run `go test ./convo ./web ./access -run 'Test(Chat|CommittedRoom|OperationGrants|OfflineUpgrade|PrivateAccessStream|RealtimeSubscriptionsSharedWithGame)'`.
From `jst_lustre` run `gleam test`.

## Data and delivery

| Subject | Transport | Payload |
| --- | --- | --- |
| `chat.<uuid>` | JetStream `CHAT`, seven-day TTL per message | Text, edits, file references and game display roles |
| `chat.<uuid>.meta` | JetStream `CHAT`, durable | Membership, names, preferences, reactions, moderation and room state |
| `chat.<uuid>.typing` | Core NATS | Sender identifier only |
| `chat.<uuid>.presence` | Core NATS | Participant activity while joined |
| `CHAT_DATA` | Private KV, 36 MiB, seven-day TTL | `read.*` holds read positions and game moderation flags. `file.*` holds attachments. |
| `INTERNAL_STATE` | Private KV, 64 MiB + 64 KiB, permanent | `snapshot.*` holds rebuildable checkpoints. `settings.contact` controls the shared inbox. |

[The store](server/convo/convo.go) captures exactly `chat.*` and `chat.*.meta`.
One ordered feed per server builds the room directory and each room's recent
history. A metadata event contains the complete room state. Its stream sequence
is the revision for claiming, closing and admitting posts. Concurrent changes
to that room invalidate a stale write. Retrying a send reuses the room, sender
and message ID within JetStream's duplicate window.

[The web boundary](server/web/chat.go) derives identity from Who or a separate
HttpOnly guest cookie. It verifies [Scion actions](server/access/README.md)
and applies membership checks to history, updates and typing. Guests never
receive the responder grant. The browser receives no membership IDs.

- `POST /api/chat/session` establishes a browser identity.
- `POST /api/chat/request` commits the request before notifying jst.
  A failed notification leaves the room usable and shows a persistent warning.
  The requester can use `POST /api/chat/{room}/retry-notification` with a
  fresh operation ID to notify again. Only the matching attempt can finish.
- `POST /api/chat/{room}/join` redeems the notification fragment after login.
  The server stores its digest and retries concurrent admissions.
- `GET /api/chat/members` lists eligible public names with opaque keys.
  `POST /api/chat/threads` takes an ID and selected keys, revalidating each
  account. Supply the room to `GET /api/chat/members?room=<id>` to filter
  out existing members and pending invites. `POST /api/chat/{room}/invite`
  accepts the same payload as thread creation. Use `POST /api/chat/{room}/accept`, `/decline` or `/leave` for membership.
- `GET /api/chat/live` opens the filtered directory. Add `?room=<uuid>&after=<sequence>`
  for one conversation. The server sends an explicit ready frame for empty rooms.
  A missing or expired cursor replaces the window. Sequence gaps between rooms
  are normal. Acknowledgements follow the local projection of a committed write.
  A member's `history` command sends the target sequence in `target` and an
  optional page cursor in `text`. The response includes up to 50 prior versions,
  the current revision and a `next` cursor when another page exists. History
  expires with the original message. Edits never extend its lifetime.
- `POST /api/chat/{room}/file` accepts JPEG, PNG, PDF and plain text up to
  512 KiB. Images are limited to 4096 pixels per side. The client confirms
  the file before sending. `GET /api/chat/{room}/file/{message}` checks the
  current member and visible message again for every download.
- [The client](jst_lustre/src/chat.gleam) tracks optimistic sends by ID.
  The inbox connection lives for the session. Leaving a thread closes its
  separate connection. Open at the first unread message. Read positions advance through visible
  incoming messages in an active tab. Jumping to latest explicitly catches
  up. Scroll up to load earlier history. A `send` command can include a
  decimal sequence in `target` to reply to a retained message in this room.
  `older` with a target loads through its page. Only the reference is stored. Presence expires after 25 seconds without a pulse.
  Typing clears after three seconds. No presence history is persisted.
- [Rate limits](server/web/chat_limits.go) share per-identity budgets across
  connections to one app instance. Guest traffic also has a per-address cap.
  A multi-instance rollout should account for the per-process limits.

## Deployment

- The single preview machine uses an in-process JetStream broker for chat,
  files, receipts and game journals. These reset when the machine is replaced.
  Preview uses separate game service subjects and the shared contact setting.
- Follow the [KV consolidation runbook](server/cmd/kv-consolidate/README.md)
  before upgrading a deployment with separate legacy buckets. The chat
  read feed subscribes only to `$KV.CHAT_DATA.read.>`. File references in
  existing messages stay unchanged. Uploads check the 32 MiB threshold
  before writing, leaving headroom for receipts and moderation.
- Production uses the existing CHAT journal and KV buckets. Deploy compatible
  readers before enabling multi-user writes, or stop older instances during
  cutover. Older readers reject rooms with more than two members. Keep a
  compatible build for rollback. Existing two-person rooms need no rewrite.
- CHAT uses file storage and rejects new writes at 50 MiB. Check stream
  capacity and the shared chat data bucket before release. The older
  convo_room and convo_message stores are untouched.
