---
title: Server README
---

## Bootstrap a local instance

Run these commands from the repository root in PowerShell 7.4 or newer. Install
Go 1.26 with access to the private Scion module, Gleam, Erlang and Node. For
the live import, use the NATS CLI with a context that can read the `article`
and `url_short` buckets.

```powershell
./bootstrap.ps1 -SourceContext 'jst.dev web'
./bootstrap.ps1 -Start
```

Open [the local site](http://127.0.0.1:18410) and sign in as `johan-st`. The
first command prompts for a new administrator password. Use at least eight
characters with a digit and a symbol. For automation, supply `JST_SEED_PASSWORD`
through the process environment. No existing passwords or sessions are copied.

The script reads Johan's articles and short links from NATS. It uses the first
series article to identify his account and includes older articles signed
`johan-st` that lack an owner. The new administrator owns the imported content.
Publication dates, draft visibility, short codes, targets and active or suspended
states are preserved. Visit counters start at zero. Opening a short link will
still redirect to the original destination.

### Without a source broker

Run `./bootstrap.ps1` to seed the two published [articles](../preview/articles.json)
and seven [series drafts](../articles/hnefatafl/series.json) from Git alone.
The [two earlier versions](../articles/) are retained for reference. To include
links, use a private file containing a JSON array, for example

```json
[{"shortCode":"example","targetUrl":"https://example.org/","isActive":true,"suspended":false}]
```

```powershell
./bootstrap.ps1 -Name demo -Port 18411 -Username editor -LinksFile ./short-links.private.json
./bootstrap.ps1 -Name demo -Start
```

Each name gets its own binary, embedded JetStream store and keys under
`.instances/<name>/`. Setup refuses to overwrite an existing directory.
Use `-Start` to reopen it. Stop with Ctrl+C. The local server listens on
loopback with external notifications disabled. Keep the instance directory,
its `.env`, the separate `scion-root.key` and any private link files out of
version control. Back up any local changes you need before deleting an instance.

### Verify a disposable instance

With Chrome and `playwright-core` available, set `JST_SEED_PASSWORD` to the
test password in a second shell. From the repository root, run
`node jst_lustre/e2e/bootstrap.cjs 18411 editor 9 1` for the file example.
The arguments are the port, username, total article count and link count.
The check signs in, reloads the profile and checks each redirect without
following it. It increments the local visit counters.

## Local access review

Use [the isolated Scion review](access/README.md) to test roles, invitations
and permissions. It runs its own temporary broker and local Who accounts.

## Local builds with cloud NATS

Run `go run . -proxy` from `server/` with the frontend on port 1234.
Set `FLY_REGION=local` in `.env`. This joins **live** NATS queues unless you add `-local`.
Use the same `JWT_SECRET` and `PASSWORD_PEPPER_V1` (32 random bytes in standard
Base64) as Fly. Back up the pepper separately from NATS.

Passwords use salted Argon2id followed by HMAC-SHA-256. Keep the account UUID when changing a password. Scion grants attach to that UUID.

## WebSocket subscriptions

The site and Hnefatafl use one NATS connection per server process. The site
shares one subscription per allowed subject pattern and one watcher per KV
bucket. Each tab gets its filtered snapshot in revision order, then `in_sync`,
then live changes. The last listener releases the subscription. A full output
queue disconnects only the slow tab. Durable stream consumers are shared only
within the same user, stream and filter.

[Chat](../CHAT_REQUEST_FEATURE.md) shares one JetStream projection and one Core
typing subscription per server. All open Users & roles tabs share two JetStream
subscriptions. They receive a refresh signal only after a Who or Scion write
commits. Each viewer receives a separate Scion-filtered view.

## Development Status

### Current Focus
- [ ] Clean up architecture from superfluous code and logic
- [ ] Implement optimistic updates (with visual feedback in UI)
- [ ] Disconnect local logging from NATS for better development experience

### Completed
- [x] NATS global supercluster integration
- [x] JWT/NKEY authentication (replaced .creds file)

### `v0` - Core Features

- [ ] Fix article editing functionality
- [ ] Clean up and secure API endpoints
- [ ] Implement proper auth and permissions on API endpoints
- [ ] Ensure slug uniqueness validation on updates
- [ ] Handle deleted article history visibility for authenticated users

### `v0.1` - Enhanced Features

- [ ] Preserve draft state during article updates
- [ ] Add comprehensive testing for critical functionality
  - [ ] Create testdata JSON files for NATS CLI testing
  - [ ] Build development data seeding scripts
- [ ] Add "New Article" button to UI
- [ ] Implement publish/unpublish functionality
- [ ] Add article delete button
- [ ] Add article history button
- [ ] Refactor `whoApi`/`who/api` for better intuitiveness


### `later`

- [ ] do not store rev in kv value. It can cause confusion as we should rely on the nats kv revision number.
- [ ] do not store id in kv value. It can cause confusion as we should rely on the nats kv key.
- [ ] revisions increese globally. We should have one per article as well and use the global one to ensure we are not overwritting changes.
- [ ] implement authorization on a per article basis.
- [ ] admin panel
- [ ] json files for cli nats requests **(in progress)**
- [ ] preload data on mobile (not just on hover)
- [ ] one go-routine per connected client
  - [ ] isolate it

### Bug

- [ ] Initial load on a missing article results in the article metadata not being put into the model.. repro: reload on a missing article. go to article listing. It should show "loading...".
- [ ] /static/ does not handle redirects propperly
- [ ] "USER_NOT_FOUND" results in a 500 from http handler. It expects json..

## Bechmarking

```sh
# Benchmarking the talk package (nats basically)
server > go test -benchmem -bench . jst_dev/server/talk
    goos: windows
    goarch: amd64
    pkg: jst_dev/server/talk
    cpu: Intel(R) Core(TM) Ultra 7 155H
    BenchmarkMessagingInProcess-22    42262    24624 ns/op    1649 B/op    29 allocs/op
    BenchmarkMessagingLoopback-22     16885    61609 ns/op    1396 B/op    25 allocs/op
    PASS
    ok      jst_dev/server/talk     3.421s
```
