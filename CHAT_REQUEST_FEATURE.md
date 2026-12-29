# Chat

Open `/chat` and request a private conversation. The requester can send the first
message immediately. A responder sees the name and a Join chat button. Only
the person who claims the request can read and reply to those messages. Either
member can close the chat. The last 50 messages remain readable for up to seven days.

## Local review

Run `.\review-access.ps1 -Rebuild` at the repository root. The default port is 18409.
Set `$env:JST_REVIEW_PORT` to choose another port. The test server runs for up to
two hours with disposable accounts, an in-process NATS broker and a local
notification subscriber.

1. Visit `http://127.0.0.1:18409/chat` and request a chat. Send a message.
2. Open `http://localhost:18409/chat` in a separate session. Sign in as
   `johan-st` with the local fixture password `local-sample-only`.
3. Check that the request is visible and the first message stays hidden until
   you join. Type in both windows, send a reply and reload.
4. Leave an unsent draft in the responder tab. Open
   `http://localhost:18409/admin/users?tab=roles` in another tab and sign out.
   The responder should lose the messages, draft and composer without a reload.
   The guest on `127.0.0.1` should stay connected.
5. Sign back in on Roles. Check that the responder sees the saved messages
   with an empty composer. Sign out from chat and verify that Roles asks for
   sign-in immediately. Sign back in, close the chat and check both windows.

From `server` run `go test ./convo ./web ./access -run 'Test(Chat|CommittedRoom|OperationGrants|OfflineUpgrade|PrivateAccessStream|RealtimeSubscriptionsSharedWithGame)'`.
From `jst_lustre` run `gleam test`.

## Data and delivery

| Subject | Transport | Payload |
| --- | --- | --- |
| `chat.<uuid>` | JetStream `CHAT`, seven-day TTL per message | `{id,sender,text}` |
| `chat.<uuid>.meta` | JetStream `CHAT`, durable | `{name,members,public,closed}` |
| `chat.<uuid>.typing` | Core NATS | Sender identifier only |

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
- `POST /api/chat/request` commits the request before notifying the responder.
  A failed notification leaves the room usable and shows a warning.
- `GET /api/chat/live` opens the filtered directory. Add `?room=<uuid>&after=<sequence>`
  for one conversation. The server sends an explicit ready frame for empty rooms.
  A missing or expired cursor replaces the window. Sequence gaps between rooms
  are normal. Acknowledgements follow the local projection of a committed write.
- [The client](jst_lustre/src/chat.gleam) preserves the draft until acknowledgement
  and clears the typing indicator after three seconds of silence. Leaving chat
  closes the socket.

## Before production

- Back up the realm and both legacy stores. Use the offline [Scion upgrade](server/access/README.md#provisioning-a-persistent-realm)
  for existing realms. Review previously assigned roles separately.
- Verify per-message TTL and conditional writes against the metadata subject
  on the target broker. `CHAT` uses file storage and rejects new writes at
  50 MiB to protect durable metadata. Monitor capacity.
- The new store starts empty. It leaves `convo_room` and `convo_message` untouched.
  No automatic import runs. Before cutover, stop legacy writers, review old room
  membership and visibility, and migrate any retained data separately. Preserve
  room IDs and remaining message lifetimes. Avoid converting a legacy single-member
  room into an open request without confirming that intent.
