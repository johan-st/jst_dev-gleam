# Users and roles

## Try it locally

Run `.\review-access.ps1` from the repository root with Go 1.26+, Gleam,
Node and access to the private Scion module. Add `-Rebuild` after changing Gleam.
On first setup, include `github.com/johan-st/scion` in `GOPRIVATE`.

1. Open [the local app](http://127.0.0.1:18409/) and sign in with `johan-st` and `local-sample-only`.
2. Select **Users & roles** in the account menu. Open **Actions** to search by name or permission key. Expand **Role templates** to compare roles. Edit grants under **People** and create templates under **Roles**.
3. Create a role with **Act** on Invite people and **Delegate** on all the actions shown in the Author template.
4. Invite a test email with that role. Open the link in a private window, register and sign in there.
   This person can invite an Author. They cannot edit articles or invite an Admin.
5. Assign **No role** to the new user. Their next protected request is denied.
   A previously issued invitation also stops working.

The review runs a temporary in-process JetStream server, Who, short links, Hnefatafl, [chat](../../CHAT_REQUEST_FEATURE.md) and the actual web handlers.
It keeps no production credentials or data. It has no Phos upstream. Stop with Ctrl+C
or let it exit after two hours. Each run starts with only the local administrator.
For a quick repeatable check from `server`, run `go test ./access ./web -run 'Test(OperationGrants|OfflineUpgrade|ServiceBoundaries|UserManagement|SingleUse)'`.
The complete suite is `go test ./...`. Run `gleam test` from `jst_lustre`.

## How it works

Who authenticates the account. Scion is the only permission authority. Each user can have one named role. A role is a template for
a signed Scion grant. Act permits an operation. Delegate permits granting the operation
to someone else, including its delegation. Assigning a role also requires `users.manage`.
Creating an invitation requires `users.invite`. Defining templates requires `roles.manage`.

| Preset | Actions | Delegation |
| --- | --- | --- |
| Admin | All 25 actions | All 25 actions |
| Editor | Member plus create, edit, publish and delete articles | None |
| Author | Member plus create and edit drafts | None |
| Observer | Member plus view Phos | None |
| Member | Own profile and links, all Hnefatafl actions, request, read, send and close chats | None |

These are the presets for a new realm. A custom role contains exactly the actions
and delegations you select. It does not inherit Member. Selecting **No role**
removes the account's grant.
The bootstrap administrator cannot change someone else's profile, edit their links,
claim a seat without an invitation or play out of turn.

Creating a new role and assigning it explicitly prevents silent changes to existing
assignments. Unused custom roles can be removed. No one can edit their own role or
the bootstrap assignment through the website. Scion checks the grant chain again
on the next operation. Phos, chat and Hnefatafl streams recheck every 10 seconds and
close at account session expiry. UI hints refresh
on session refresh or reload. The JWT and older Who permissions are never authoritative.

## Trust boundary

The HTTP and WebSocket adapters derive the action, target and normalized command.
[Authorize](operations.go) issues and verifies a Scion operation grant for each
required action using the active account and its session deadline. Each check
reads the authenticated JetStream authority twice, as required by Scion for
current snapshot reads. All proofs must pass the latest known Scion revision
and root epoch. Proofs expire within 30 seconds and are discarded after the call.
The process generates its own operation signing key and pins its public key at
startup. No proof, key or authorization decision is accepted from a browser.

Internal service calls are trusted. They carry the normal command over NATS
without another authorization layer. Keep direct access to service subjects
and stores restricted to trusted callers. Ownership, current password checks,
room invitations, seats and legal moves are separate resource constraints.
Article writes compare the JetStream sequence observed when deciding which
permissions are required. A concurrent publication causes a conflict.
Changes to Scion authority still use the current delegation graph and a
compare-and-set on the authority record. Operation grants cannot change that graph.

## What the Actions tab shows

The list comes from [Catalog](scion.go). Each action shows your effective Act
and Delegate rights in the current projection. With `users.manage` you also see the usernames
of current Who accounts that can act or delegate. The server evaluates these
rights against one Scion snapshot. Expanding a role shows the template, which
can still exist after the grant supporting a person's access is revoked.
The table cannot grant access.

`/admin/users` and `/join` serve the same SPA shell as the rest of the site.
The document contains no session or directory data. On a signed-out admin
link, Lustre opens the usual sign-in form on request and keeps the selected
tab in the URL. A signed-in user without management grants sees a permission
message.

People, Invitations, Roles and Actions share one private Lustre model. With
management access, opening Users & roles starts one authenticated event
stream at `/admin/users/live`.
NATS changes to the authority or accounts trigger a fresh Scion check and a
filtered snapshot. The browser never subscribes to either private bucket.
Changing tabs only selects a view. Leaving management or signing out drops
the directory. Reconnecting obtains a fresh snapshot.

Writes submit the displayed revision to `/admin/users/data` and return the
current view, including on revision conflict. The invitation secret appears
only in the response that created it. The public redemption form submits to
`/join/accept` and removes the invitation fragment from the address bar.

| Action | Server enforcement |
| --- | --- |
| `articles.create` | Create a draft. |
| `articles.edit` | Change draft content. Changing published content also requires `articles.publish`. |
| `articles.publish` | Publish or unpublish without changing content. |
| `articles.delete` | Delete a draft or published article. |
| `chat.close` | End an open chat you belong to. |
| `chat.read` | Read your rooms and open a live chat connection. Required for all chat commands. |
| `chat.request` | Request a private chat. |
| `chat.respond` | See a waiting request and claim its single responder seat. Only a member sees the private messages. |
| `chat.send` | Send messages and typing pulses in an open room. |
| `hnefatafl.create` | Create a game using the browser's game session. |
| `hnefatafl.join` | Claim a seat with a player invitation. |
| `hnefatafl.live` | Open the board or replay and acknowledge opposing moves. Each acknowledgement is checked. |
| `hnefatafl.move` | Submit a legal move on the player's turn. |
| `hnefatafl.rematch` | Respond to or offer a rematch as a player. |
| `hnefatafl.watch` | Redeem a spectator invitation. Viewing the board also requires live access. |
| `phos.view` | Open the dashboard and read protected Phos endpoints and streams. |
| `profile.read` | Read your own profile. |
| `profile.edit` | Change your own username or email. Combined with profile.read, view and change your personal notification topic and send tests. |
| `profile.password` | Change your own password with the current password. A mixed update also requires edit. |
| `roles.manage` | Define and remove unused custom templates within the caller's delegation rights. |
| `urls.create` | Create a link owned by your account. |
| `urls.edit` | Update a short link you own. |
| `urls.delete` | Delete a short link you own. |
| `users.invite` | Issue an invitation within the caller's delegation rights and revoke an invitation they issued. Acceptance rechecks the issuer. |
| `users.manage` | List accounts and effective rights, change another eligible user's role and cancel invitations. Role changes also require authority over the affected grants. |

## Public and guest access

- Login, session refresh, logout and chat or game cookie creation establish or end identity.
- Signed-out [Hnefatafl](../web/games.go) sessions use a root-issued guest grant containing only the six game actions. Each command binds the game session hash. The Actions tab lists guest access separately. Signed-in accounts always use their own grants. Removing an account's game rights does not ban that person from playing signed out.
- The public link API still accepts anonymous creation, always with an empty owner. Only the server can set an account owner. Ownerless links cannot be edited or deleted via an account. List, get and redirect stay public.
- Signed-out [chat sessions](../web/chat.go) get a separate Scion guest grant for requesting, reading, sending and closing their conversations. The browser's random session identifies its membership. Only a person with `chat.respond` can answer a request.
- Published articles and the public contact form allow guests. Drafts and article history require `articles.edit` or `articles.publish`. The [WebSocket bridge](../web/socket.go) filters article updates by that same audience. Chat uses a separate socket.
- Personal notification settings and tests require both `profile.read` and `profile.edit` on your own account. Who keeps the topic private.

Invitations are bearer links bound to an email string. Share them privately through a
trusted channel. The app does not send mail or independently verify mailbox ownership.
The token stays in the URL fragment until the page loads and only a digest is stored.
Links expire in 24 hours. A single JetStream compare-and-set consumes a link and records
the grant before Who saves the login. If the account write fails, the link stays spent
and the server attempts to revoke that exact grant. Check the directory before reissuing.

## Provisioning a persistent realm

The operator command requires an existing Who account. Verify its UUID independently.
Only the bootstrap command needs `SCION_ROOT_KEY`. The application uses `SCION_KEY`
to authenticate the snapshot and derive a separate signing key per issuer. Use two
different random 32-byte values in standard base64 and keep the root key offline.
Run from `server` against the intended broker only after review.

```sh
go run ./cmd/scion-bootstrap -server "$NATS_URL" -creds "$NATS_CREDS" -id "$WHO_UUID" -username johan-st
```

The operator command verifies the ID and expected username before initializing
`jst_access`. A second bootstrap refuses to overwrite the bucket. Renaming a user
does not transfer their grant. Scion root may only delegate. The root-signed Admin
grant explicitly contains both lists.

For an existing eight- or twenty-action realm, back up the bucket first and run the same
operator command with `-upgrade` before switching web instances. This requires
the original root, matching Who ID and protected admin assignment. The new
grant adds the missing actions and delegation for that ID, installs missing guest
grants and updates unused presets in one conditional write. A repeat is a no-op.
Assigned or promised presets retain their previous permissions. Review those
roles explicitly. If a second Admin or a pending Admin invitation exists the
upgrade stops without writing. The web server never provisions missing rights.

All web instances need the same `SCION_KEY`. Keep it separate from JWT and password
secrets. The authority is one authenticated record with complete Scion history,
role templates and invitations in JetStream KV. The web server opens existing state
and fails closed on missing or invalid grants. Back up the entire bucket with its
sequence numbers. The 900 KiB record limit targets a small site. Plan a larger
store before that limit. The directory is private and never travels over the
generic WebSocket bridge.

The Docker build accepts a BuildKit `netrc` secret with read access to Scion.
`sh verify-modules.sh` verifies the module cache using the replacement path
because Scion declares the short Go module name `scion`.
