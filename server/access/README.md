# Users and roles

## Try it locally

Run `.\review-access.ps1` from the repository root with Go 1.26+, Gleam,
Node and access to the private Scion module. Add `-Rebuild` after changing Gleam.
On first setup, include `github.com/johan-st/scion` in `GOPRIVATE`.

1. Open [the local app](http://127.0.0.1:18409/) and sign in with `johan-st` and `sample+1`.
2. Select **Users & roles** in the account menu. Open **Actions** to search by name or permission key. Expand **Role templates** to compare roles. Edit grants under **People** and create templates under **Roles**.
3. Open **Roles → New role**. Expand **URLs**, select **Manage** for **Disable links**, and open **Review Scion grants**. Only `url.disable` should have the broader `url.*` scope. The other five URL actions stay personal.
4. Save the role. In **Invitations**, enter `member-042` as the **Invitation ID**, select the new role and choose **Create link**. Open the link in a private window and register with a username and password. The user can disable links for any owner and has no delegation. To browse other people's links in the UI they also need **Manage** on **View link details**.
5. Search for `member-042` under **People** and assign **No role**. The account keeps its invitation ID. The next protected request is denied. A previously issued invitation from that user also stops working.

The review runs a temporary in-process JetStream server, Who, short links, Hnefatafl and the actual web handlers.
It acknowledges chat and notification requests locally without contacting the operator.
It keeps no production credentials or data. It has no Phos upstream. Stop with Ctrl+C
or let it exit after two hours. Each run starts with only the local administrator.
For a quick repeatable check from `server`, run `go test ./access ./web -run 'Test(OperationGrants|OfflineUpgrade|ServiceBoundaries|UserManagement|SingleUse)'`.
The complete suite is `go test ./...`. Run `gleam test` from `jst_lustre`.

## How it works

Who supplies the subject. [The service catalog](catalog.go) defines the allowed actions and resource templates. The server sends the same catalog to Lustre and resolves each selected template using the recipient’s immutable Who ID. For example, the action is always `url.disable`. Personal access uses `url.{subject}.*` and cross-owner access uses `url.*`. The operation targets the stored owner's link, such as `["url", "u42", "L7"]`. The suffix `.*` means the path and its descendants. Scion receives separate path segments and a subtree flag.

**User** is the only built-in role and the default for new invitations. It includes all 23 **Use** actions in eight scoped grants. **Manage** and **Delegate** start off. Phos requires an explicit grant. You can create custom roles for other combinations.

| Control | What it grants |
| --- | --- |
| **Use** | Everyday actions, such as disabling your own links. |
| **Manage** | Management actions or a wider scope, such as disabling links for any owner. The service checkbox also selects **Use**. Clearing **Manage** leaves the **Use** selections in place. |
| **Delegate** | Permission to pass on the selected rights, including delegation itself. This is separate from performing the action. |

Expand a service to select individual **Use** and **Manage** scopes. Open **Advanced · Delegate** to choose which rights the role can pass on. Assignments, invitations and role creation also require their respective management actions.

The **bootstrap operator** receives all 38 actions with ten wider scopes and explicit delegation of all 38 actions directly from the offline root. The protected account has no assignable role.

The editor sends selected **Use** and **Manage** actions as `act` keys. When an action offers both scopes, `wide` selects **Manage**. The `delegate` keys are independent. The server rejects unknown or duplicate keys and invalid combinations. Empty assignments explicitly remove access. Each custom template contains only its saved selections.

An assignment has one version and a set of signed grant IDs. Group actions by identical resolved scope. Sign delegations separately. Replacing a role revokes the old set and issues the new set in one conditional write. A failure leaves the old assignment intact. An invitation binds its issuer's assignment version and immutable role. Redemption rechecks authority against the new subject. The website blocks self-assignment and changes to the bootstrap account.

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

The list comes from [Catalog](catalog.go). Each action lists its available **Use**, **Manage** and **Delegate** scopes. The **Access** column labels the effective scope as **Use** or **Manage**. The **Delegate** column shows the scope a person can pass on. With `user.read` you also see the usernames of other accounts with these permissions. The server evaluates these rights against one Scion snapshot. Expanding a role shows the template, which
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

## Scope dictionary

The seven services have **38 distinct Scion actions**. The editor offers **23 Use**, **25 Manage** and **38 Delegate** choices. Ten actions offer both **Use** and **Manage** scopes. Selecting **Manage** for a service includes its **Use** actions. A dash means there is no additional choice in that column.

Read each row as **Who subject → action → resource**. The server replaces `{subject}` with the recipient's ID. A suffix of `.*` includes the named collection and its descendants. Each **Delegate** choice allows passing on that action within its listed scope, independently of **Use** and **Manage**.

| Service | Action | Use | Manage | Delegate |
| --- | --- | --- | --- | --- |
| Blog | `article.create` | `article.{subject}.*` | `article.*` | `article.*` |
| Blog | `article.read` | `article.{subject}.*` | `article.*` | `article.*` |
| Blog | `article.edit` | `article.{subject}.*` | `article.*` | `article.*` |
| Blog | `article.publish` | — | `article.*` | `article.*` |
| Blog | `article.delete` | — | `article.*` | `article.*` |
| Games | `hnefatafl.create` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.join` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.live` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.move` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.rematch` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.watch` | `game.hnefatafl.*` | — | `game.hnefatafl.*` |
| Games | `hnefatafl.close` | — | `game.hnefatafl.*` | `game.hnefatafl.*` |
| Games | `hnefatafl.revoke_links` | — | `game.hnefatafl.*` | `game.hnefatafl.*` |
| URLs | `url.create` | `url.{subject}.*` | `url.*` | `url.*` |
| URLs | `url.read` | `url.{subject}.*` | `url.*` | `url.*` |
| URLs | `url.edit` | `url.{subject}.*` | `url.*` | `url.*` |
| URLs | `url.disable` | `url.{subject}.*` | `url.*` | `url.*` |
| URLs | `url.restore` | `url.{subject}.*` | `url.*` | `url.*` |
| URLs | `url.delete` | `url.{subject}.*` | `url.*` | `url.*` |
| Chat | `chat.request` | `chat.request.{subject}.*` | — | `chat.request.*` |
| Chat | `chat.read` | `chat.room.*` | — | `chat.room.*` |
| Chat | `chat.send` | `chat.room.*` | — | `chat.room.*` |
| Chat | `chat.hide` | — | `chat.room.*` | `chat.room.*` |
| Chat | `chat.respond` | — | `chat.room.*` | `chat.room.*` |
| Chat | `chat.close` | `chat.room.{subject}.*` | `chat.room.*` | `chat.room.*` |
| Account | `profile.read` | `profile.{subject}` | — | `profile.*` |
| Account | `profile.edit` | `profile.{subject}` | — | `profile.*` |
| Account | `profile.password` | `profile.{subject}` | — | `profile.*` |
| Account | `user.read` | — | `user.*` | `user.*` |
| Account | `user.assign` | — | `user.*` | `user.*` |
| Account | `invitation.create` | — | `invitation.*` | `invitation.*` |
| Account | `invitation.revoke` | — | `invitation.*` | `invitation.*` |
| Account | `role.read` | — | `role.*` | `role.*` |
| Account | `role.create` | — | `role.*` | `role.*` |
| Account | `role.delete` | — | `role.*` | `role.*` |
| Notifications | `notification.send` | `notification.contact` | — | `notification.contact` |
| Notifications | `notification.configure` | — | `notification.contact` | `notification.contact` |
| Phos | `phos.view` | — | `phos.*` | `phos.*` |

## Resource checks and public access

- **Blog** uses `article.<owner>.<id>`. Published posts are public. Drafts and history require **article.read**. HTTP lists, focused articles and both WebSocket protocols use the same scope. Live cursors are specific to public readers, a single owner or all owners. An unowned legacy article uses the reserved `legacy` owner. Editing published text requires both edit and publish. Creating a draft checks the owner collection.
- **Games** use `game.hnefatafl.<id>`. Guests can start a private link game or challenge jst with a verified browser seat and join, live and move permissions. The guest principal has no broad creation or member lookup grant. Directory access, account invitations and accepting a public challenge require sign-in. See [endpoint access](../games/hnefatafl/README.md#endpoint-access).
- **URLs** use `url.<owner>.<id>`. The server binds creation to the signed-in actor. For links and articles, a cross-owner creator can specify an active Who ID with `?owner=`. Both IDs are recorded. The public link API still allows anonymous creation in the guest namespace. Redirects require owner activation and no moderator hold. Owners cannot edit, delete or recycle a held link. Lists, details and socket updates require scoped read access.
- **Chat** uses `chat.request.<subject>.<id>` for requests and `chat.room.<id>` for messages. Joining a guest contact chat requires an account, the link token, `chat.read` and `chat.send`. Starting a private thread also requires `chat.request`. Only accepted participants can see retained history. Older requests still require `chat.respond` and keep their original two-person policy. Guests cannot answer requests or moderate.
- **Game chat** requires `chat.read` and `hnefatafl.live` plus a verified seat or spectator admission. Spectators also need `hnefatafl.watch`. Posting requires `chat.send`. Revoking links removes spectators from both feeds. The server stores the current game role with each message. [Shared sessions and replay](../games/hnefatafl/README.md#shared-sessions-and-replay) cover cookie migration and rollout.
- **Chat moderation** lists only reported IDs. Closing a reported conversation checks `chat.close` on `chat.room.reported.<id>`. Hiding a reported post checks `chat.hide` on `chat.room.reported.<id>.message.<sequence>`. Neither action lets a moderator read private messages.
- **Account** profile actions match exactly one subject. Password changes also require the current password. The directory uses `user`, `role` and `invitation` collections, with an additional target segment for assignment, deletion or revocation.
- **Notifications** target the contact inbox. Who stores personal notification settings privately. Settings and test delivery require both `profile.read` and `profile.edit` on `profile.{subject}`. The guest contact policy is separate. Pausing the inbox blocks both signed-in and anonymous contact submissions.
- **Phos** uses dashboard, trace and live stream resources. Phos and game streams recheck authorizations and close at session expiry.

An authenticated denial never falls back to guest privileges. The socket writer filters private records. The browser refreshes session hints when authority changes and clears protected data on a scope change or logout.

## Member invitations

Enter a private **Invitation ID** and choose a role. Share the link privately.
Anyone holding it can create one account within 24 hours using a username and password.
Use at least eight characters with a number and a special character, such as `!` or `+`.
Email, first name, last name and birthday are optional at signup. Members can add,
edit or clear them in **Profile**. People with directory access can see those details
in **People**. The app does not send mail or verify mailbox ownership. Older links
issued for a specific address still require that address to register.

`POST /admin/users/data` with `op=invite` takes `revision`, `role` and `invitation_id`.
The ID accepts 1–64 printable characters after trimming. IDs are unique ignoring case
across pending links and accepted accounts. You can reuse the ID of an expired or
revoked unused link. Search **People** by the original invitation ID even after a
member changes their username, password and every personal detail, or loses their role.
The ID appears on the creation receipt and in the authorized directory. It stays
out of the link and the invitee's signup form, response and own account row.

The browser clears the token from the URL fragment on load. The server stores only
its digest. A single JetStream compare-and-set consumes the link, associates the
private ID with the new account UUID and records the grant before Who saves the login.
If the account write fails, the link and ID stay spent because the write may have
succeeded. The server attempts to revoke that exact grant. Check **People** before
issuing another link.

### Diagnosing a rejected signup

Ask for the reference shown with the error. Search the application logs for
`invitation_failed operation=accept` and that `ref`. The same entry includes
the HTTP status and a reason such as `username_taken`, `legacy_email_mismatch`,
`expired` or `invitation_read_timeout`. Creation failures use `operation=create`.
These events omit submitted values, invitation IDs, link secrets and raw errors.
Browser validation that prevents a request produces no server event.

A correctable rejection keeps the form in memory and clears the password.
An expired, revoked or spent invitation closes the form. To distinguish these
outcomes after removal, the authority keeps the last 128 retired token digests
and their reasons. Older or unrecognized tokens report `token_unknown`.
For `account_save` or `account_save_and_grant_cleanup`, check **People** and the
account's grants before issuing a replacement.

Existing records need no backfill. Finish upgrading all access writers before issuing
the first custom ID. Older writers can discard the new fields when saving a snapshot.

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
does not transfer their grant. The offline root signs separate acting and delegation grants for the bootstrap operator.

### Upgrading an existing realm

Stop old web instances and back up the full `jst_access` bucket with its sequence numbers. Use the same keys, bootstrap ID and username as the original installation. From `server` run

```sh
go run ./cmd/scion-bootstrap -upgrade -server "$NATS_URL" -creds "$NATS_CREDS" -id "$WHO_UUID" -username johan-st
```

[Upgrade](upgrade.go) verifies the root and bootstrap assignment. For older realms with 8, 20 or 25 actions, it translates the action keys, revokes realm-wide grants and reissues scoped sets with their original issuers. Legacy article editors retain broad draft editing. Editors and publishers keep access to all drafts and history. Create-only grants and delegations stay create-only. Link edits become personal edit, disable and restore. For scoped realms on schema 2, the existing signed grants stay intact.

The upgrade to schema 3 removes the previous templates, including custom ones. An assignment or pending invitation with exactly the new default rights maps to **User**. All others retain their permissions as individual grants or an invitation-specific snapshot, including delegation and wider scopes. A role called User with different permissions follows that same rule. Expired and inactive invitations are discarded. People with individual grants can be assigned a new role or have their access removed. Creating new roles after the upgrade remains supported.

The entire upgrade is conditional on one authority revision. Missing templates, unsupported legacy keys or inactive realm-wide assignments stop the upgrade without committing. A second successful run is a no-op. The web server refuses the old schema. Restart with the new service and frontend versions together. Review **People**, **Roles** and **Actions** before reassigning any existing accounts to User.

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
