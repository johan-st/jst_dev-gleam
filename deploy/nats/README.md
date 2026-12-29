# Private JetStream cluster in Stockholm

This directory is a separate Fly app. The web app still defaults to Synadia.
Nothing in the web app build deploys these files or copies any data.

The cluster uses three always-on shared CPUs, 1 GB of RAM and a 10 GB volume
per Machine. Budget about $25–26 per 30 days for compute and volumes at
[Fly's Stockholm rates](https://docs.fly.io/about/pricing), plus any applicable
tax, snapshots and network charges. Each node reserves 7 GB for JetStream.
With three replicas, that is about 7 GB total before overhead.

## Provision later

Only run these commands when ready to create billable resources. Use PowerShell
from this directory. Choose an available cluster app name in the same Fly
organization and private network as the web app. If you change the app name,
update `fly.toml` and the client URLs below. Leave the root Fly files alone.

1. Generate **two separate user NKey pairs** with `nsc generate nkey --user`.
   Keep both private seeds (`SU…`) in a secret manager. Use one pair for the
   web app and one for backup and restore. Put only their public keys (`U…`)
   in the cluster environment. The app key has fewer permissions than the
   admin key, but it can update streams. Treat both as sensitive credentials.
2. Set `NATS_APP_PUBLIC_KEY` and `NATS_ADMIN_PUBLIC_KEY` in your shell.
   Generate a separate random 32-byte hex `NATS_ROUTE_PASSWORD` for the
   cluster peers. Store it securely. Never put secrets in this directory.
3. Validate, create the separate app and stage its settings. Stop on any error.

```powershell
fly config validate
fly apps create jst-dev-nats
@(
  "NATS_APP_PUBLIC_KEY=$env:NATS_APP_PUBLIC_KEY"
  "NATS_ADMIN_PUBLIC_KEY=$env:NATS_ADMIN_PUBLIC_KEY"
  "NATS_ROUTE_PASSWORD=$env:NATS_ROUTE_PASSWORD"
) | fly secrets import --stage -a jst-dev-nats
```

4. Pre-create one encrypted volume per group in different hardware zones.
   Check for three distinct zones in `arn` before deploying. If interrupted,
   list existing volumes and create only the missing ones.

```powershell
foreach ($node in 'n1','n2','n3') {
  fly volumes create "jetstream_$node" -a jst-dev-nats -r arn -s 10 --require-unique-zone --unique-zone-app-wide
  if ($LASTEXITCODE -ne 0) { throw "Volume creation failed for $node" }
}
fly volumes list -a jst-dev-nats
```

5. On the **first, empty deployment only**, start all three peers together.
   One Machine per process group gives each server a stable name and a private
   [DNS address](https://docs.fly.io/networking/private-networking). Keep
   exactly one Machine per group. No public IP or Fly Proxy service is needed.

```powershell
fly deploy -a jst-dev-nats --ha=false --strategy immediate
fly status -a jst-dev-nats
fly checks list -a jst-dev-nats
fly logs -a jst-dev-nats --no-tail
```

Verify all three Machines and mounts. The TCP check only checks the client
port. From the private network or a Fly WireGuard peer, use a NATS CLI context
with the admin seed to check `nats account info`. In an empty rehearsal
environment, test a three-replica stream and inspect `nats stream info` for
one leader and two current followers. Keep the final destination empty until
restore. Use rolling deployments for subsequent updates, check quorum and
replica lag, and maintain tested, independent backups.

## Web app settings for a future cutover

| Variable | Behavior |
| --- | --- |
| `NATS_URL` | Defaults to `tls://connect.ngs.global` with the existing `NATS_JWT` and `NATS_NKEY`. |
| `NATS_USER_SEED` | Standalone app seed for an explicit alternate URL. The Synadia default ignores it. |
| `NATS_REPLICAS` | Minimum of 1 or 3. Defaults to 1 with JWT authentication and 3 with a standalone NKey. Embedded `-local` always uses one. |

After a **separate, verified restore**, the intended private web app settings are

```dotenv
NATS_URL=nats://n1.process.jst-dev-nats.internal:4222,nats://n2.process.jst-dev-nats.internal:4222,nats://n3.process.jst-dev-nats.internal:4222
NATS_REPLICAS=3
```

Install the matching app seed as a web app secret. Keep `JWT_SECRET` and
`PASSWORD_PEPPER_V1` unchanged. The private connections rely on Fly's encrypted
6PN network and NKey authentication. Do not expose these listeners publicly.

Keep the web app disconnected during restore. Startup provisions its streams
and buckets, applies application retention settings and preserves higher replica
counts. Check all restored streams and consumers, including those outside the
app's startup path. Once Fly has accepted writes, returning to Synadia requires
reconciliation.
