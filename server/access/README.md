# Users and roles

## Try it locally

Run `.\review-access.ps1` from the repository root with Go 1.26+, Gleam,
Node and access to the private Scion module. Add `-Rebuild` after changing Gleam.
On first setup, include `github.com/johan-st/scion` in `GOPRIVATE`.

1. Open [the local app](http://127.0.0.1:18409/) and sign in with `johan-st` and `local-sample-only`.
2. Select **Users & roles** in the account menu. Expand Admin under Roles to see both columns.
3. Create a role with **Act** on Invite people and **Delegate** on Create articles and Edit articles.
4. Invite a test email with that role. Open the link in a private window, register and sign in there.
   This person can invite an Author. They cannot edit articles or invite an Admin.
5. Assign **No role** to the new user. Their next protected request is denied.
   A previously issued invitation also stops working.

The review runs a temporary in-process JetStream server, Who and the actual web handlers.
It keeps no production credentials or data. It has no Phos upstream. Stop with Ctrl+C
or let it exit after two hours. Each run starts with only the local administrator.
For a quick repeatable check from `server`, run `go test ./access ./web -run 'Test(Bootstrap|RolesAndRevocation|UserManagement|SingleUse)'`.
The complete suite is `go test ./...`. Run `gleam test` from `jst_lustre`.

## How it works

Who authenticates the account. Each user has one named role. A role is a template for
a signed Scion grant. Act permits an operation. Delegate permits granting the operation
to someone else, including its delegation. Assigning a role also requires `users.manage`.
Creating an invitation requires `users.invite`. Defining templates requires `roles.manage`.

| Preset | Actions | Delegation |
| --- | --- | --- |
| Admin | All eight catalog permissions | All eight |
| Editor | Create, edit, publish and delete articles | None |
| Author | Create and edit drafts | None |
| Observer | View Phos | None |
| Member | Ordinary signed-in access | None |

Creating a new role and assigning it explicitly prevents silent changes to existing
assignments. Unused custom roles can be removed. No one can edit their own role or
the bootstrap assignment through the website. Scion checks the grant chain again
on the next operation. Open Phos streams recheck every 10 seconds. UI hints refresh
on session refresh or reload. The JWT and older Who permissions are never authoritative.
Public feeds, ownership checks and game access are unchanged.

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
grant explicitly contains both lists. Adding a permission to the catalog requires a
deliberate new grant for an existing realm.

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
