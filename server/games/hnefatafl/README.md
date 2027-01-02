# Hnefatafl

Open **Games** and choose **Start a game**. Choose a side and an opponent.

- **Share a player link** allows two unregistered guests to play, chat and rematch. Save the game URL in the original browser to resume a guest seat. A spectator link only grants viewing and game chat.
- **Challenge jst** notifies the topic once the room exists. The first signed-in player who accepts the link takes the seat. The challenger can stay anonymous.
- **Computer** lets a signed-in player play either side against the server.
- Signed-in members can reserve a seat for a public account. Account invitations and saved games appear in Games. Guest seats stay private to their original browser.

Games created before guest hosting was enabled retain the original login checks. A notification address never grants a seat.

## Endpoint access

Paths are relative to `/api/games/hnefatafl/`. Permission names below omit the `hnefatafl.` prefix. Signed-in accounts always use their own grants.

| Method and path | Required access |
| --- | --- |
| POST `session` | Establishes or migrates a browser cookie. Grants no room access. |
| GET `mine` | Account with `live`. Only its own seats and incoming invitations. |
| GET `members`, `members/live` | Account with `create` and `live`. Both lists show only eligible opponents whose **Public account** setting is on. |
| POST `create` | Account with `create`, including for computer games. Addressing a member also requires `live`. Guest hosts need a browser seat, join, live and move grants, plus explicit `mode` of `link` or `challenge`. |
| POST `{id}/invite`, `{id}/withdraw` | Signed-in host with `create`. Sending requires `live`. Withdrawal requires the sender and current invitation version. |
| POST `{id}/accept`, `{id}/decline` | Addressed account with `join` and the current invitation version. |
| POST `{id}/join` | `join` and a valid player link. A reservation blocks link claims. |
| POST `{id}/watch` | `watch` and a valid spectator link. |
| GET `{id}/live` including replay | `live` and a player seat, or `live` and `watch` with spectator admission. |
| POST `{id}/move`, `{id}/rematch`, `{id}/report` | Player seat and respectively `move`, `rematch` or `live`. |
| POST `{id}/close`, `{id}/revoke_links` | Account with `close` or `revoke_links` respectively. Closing requires a report. |

Game chat checks the same room access as the live board, plus `chat.read` and, for posting, `chat.send`.

## Play against the computer

Sign in, choose your side, select **Computer** under **Opponent** and press **Play against computer**. Defenders move first. If you choose attackers, the computer opens. Its moves appear automatically, even if you leave the board.

The room stays in Games and supports spectator links, chat and replay. There is no player link, browser delivery receipt or turn notification. The computer accepts rematches automatically and swaps sides with you.

Send `{"side":"attackers","computer":true}` or `{"side":"defenders","computer":true}` to `create`. Omit `mode`, member and link credentials. The authorized snapshot includes `computer: true` for these rooms. Omitting the flag on creation keeps the existing multiplayer behavior.

## Invite a player

Choose a side and select a member under **Opponent**. **Create and invite** reserves the other seat in one operation. You can also create a room first and use **Invite member** while waiting. The recipient can **Accept** or **Decline** on Games. Accepting opens the board.

The acceptance response or a confirmed seat in the account's private Games feed can open the board. If the reply is lost, the browser checks a fresh snapshot for up to four seconds. Leaving Games or changing accounts cancels pending navigation. The client never repeats the acceptance automatically.

Guest setup waits up to 2.5 seconds for another tab to finish updating the shared session. A blocked tab shows **Try again** and retries automatically. See [join diagnostics](../../jst_log/README.md) to trace an attempt.

Only one player can hold a reservation. The player link pauses until the invitation is withdrawn or declined. Accepting fills the seat. Spectators can chat and watch the board. Only players can move. To invite a guest, choose **Share a player link** and copy the link after creating the room. Use a second browser profile for local guest play.

## Game panel

The panel sits beside the board on desktop and below it on mobile. The highlighted player moves next. Each player keeps the same spot in the top row when the turn changes. Rematch decisions appear in that row. Hosts can open **Share** to copy private links and press Escape to close it. Use the arrow keys, Home or End to switch tabs when the tab strip has focus.

**Game log** opens first. While waiting for a player, use this tab to invite a member or withdraw an invitation. Replay controls appear after the first move. Select a move to review it or use the game picker to revisit an earlier round. **Rules** explains the pieces and win conditions. Switching tabs keeps the replay position and chat draft. Live moves and replies leave your chosen tab open.

**Chat** counts new replies while you are on another tab. Players and authorized spectators share the last 50 messages from the past seven days, including earlier rounds. Each message shows the sender’s username or a guest name specific to that room. The **Spectator**, **Defenders** and **Attackers** badges reflect the role when the message was sent.

Opening a spectator link records the current account or guest as a viewer. The URL fragment is removed after admission. Signing out leaves account access behind. Revoking links removes all spectator admissions and pending invitations, including access through previously opened links. Existing players keep their seats and chat access.

## Move delivery

The piece slides immediately when you choose a legal destination. Orange squares mark the preview while the move is in flight. The server confirms captures, escape routes, the outcome and the move history. A rejected or interrupted move returns to the last confirmed board while the game reconnects.

In **Game log**, **✓** beside your latest move means the server stored it. **✓✓** means the other player's browser also received the position. It can acknowledge a move while the player is reviewing history. Spectators cannot confirm delivery. Receipts are live indicators and aren't stored in the replay.

## Turn notifications

Sign in and open **Profile → Notifications**. Subscribe to the displayed topic on ntfy.sh in the ntfy app, then enable notifications and send a test. Keep the topic secret. [Public topics](https://docs.ntfy.sh/publish/#picking-a-topic) are accessible to anyone who knows their name.

The first signed-in action that changes a seat's game links that seat to the account for alerts. This includes creating or joining a room and making a move in a game started as a guest. A rematch keeps the same accounts and swaps their sides. For a member seat, sign in with the same account. For a guest seat, open the alert in the original browser. The room link carries no invitation or session token.

A member invitation sends an alert linking to Games. The game also publishes an alert for the defender when the second player joins or a rematch begins, and for the next player after each non-final move. Only a committed change can trigger an alert. The [notification service](../../ntfy/README.md) checks the current topic and opt-in each time. Delivery is best effort and independent of browser receipts.

## Rematches

At the end of a game, either player can select **Offer rematch**. The other player can accept or decline, and the sender can cancel. If both players offer at once, the game starts immediately. Players swap sides each game. Defenders move first. The room and spectator link stay the same.

Use the game picker above the timeline to replay earlier games. Copy the address while reviewing a move to share that position with someone who has access. **Latest move** goes to the end of the selected game. **Back to current game** returns from an earlier game, and **Go to latest** resumes live play in the current one. Bookmark the room without `round` or `move` to follow future games.

## Local development on Windows

Run these commands from the repository root in separate PowerShell terminals. Use the Go origin on port 8081 for the game. The frontend server on 1234 only supplies the assets.

```powershell
Set-Location jst_lustre
gleam run -m lustre/dev start --tailwind-entry=./src/styles.css
```

```powershell
Set-Location server
$env:PORT = '8081'
$env:FLY_APP_NAME = 'jst-local'
$env:FLY_REGION = 'local'
$env:PRIMARY_REGION = 'local'
$env:NATS_JWT = 'local'
$env:NATS_NKEY = 'local'
$env:JWT_SECRET = [guid]::NewGuid().ToString()
$env:PASSWORD_PEPPER_V1 = [Convert]::ToBase64String([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
air -c .air.local.windows.toml
```

The existing config loader expects the NATS variables even in local mode. The local Air profile passes `-local`, which uses in-process NATS and persists JetStream files under `server/data`. Air restarts preserve matches.

## Data flow

- HTTP commands go to `svc.game.hnefatafl.*` via the Go gateway. Member invitations share the existing `join` command so board reads and moves keep their own subscriptions. Guest cookies and raw links stay off NATS. Member links depend on the configured web signing secret. Rotating that secret changes the links a host can reproduce, while account seats remain valid.
- The invitation picker returns an alphabetical list of eligible usernames and opaque selection keys. The gateway rechecks the exact username, the selected identity and the required Scion grants before reserving an account seat. The names shown are the handles at the time of the event. The service checks the host or recipient and the invitation version on each reply. A moderator revoking links also clears a pending invitation.
- A shared warm projection follows the same journal. The private WebSocket at `/api/games/hnefatafl/mine` sends an initial list and then one changed or removed row at a time. Spectators receive no listing. A reconnect replaces the list. The board and its links use a separate authorized feed.
- The service appends one event at a time to `game.hnefatafl.<id>` in `GAMES_HNEFATAFL`. Each append checks the previous sequence on that subject. The 128 MiB stream rejects writes at capacity to preserve replay. Monitor capacity before hosting public matches.
- The game service and gateway use the application's NATS connection. One subscription per gateway to `sync.game.hnefatafl.*` carries committed frames, refresh signals and delivery receipts. No game subjects are granted through the general WebSocket bridge.
- Each socket starts with an authorized view. The gateway applies a committed frame only when the round, move number and previous sequence match that view. It refreshes on gaps, joins and rematches, and checks for missed changes every 20 seconds. The default socket follows the current game. Use `?round=1` to pin the first game.
- The receiving browser acknowledges the round and move number after decoding the live position. The gateway checks the seat against the turn before the move and only forwards the receipt to the mover.
- Moves carry the round number. Rematch commands carry both the round and the offer version. A single accepted rematch event starts the next game with fresh move counters, command IDs and repetition tracking.
- The starting position is move 0. Joining leaves the counter unchanged. A viewer can review earlier frames while the server advances. The live move number and command ID guard against stale and duplicate moves.

### Computer turns

Each game service runs one worker on the durable JetStream consumer `HNEFATAFL_COMPUTER` shared by all instances serving the same game journal. Allow one additional pull subscription per instance on the room storage connection. In preview this uses the local `PREVIEW_GAMES_HNEFATAFL` stream. Commands and live updates still use the application bus.

The worker checks the latest committed room before acting. A fresh consumer starts at the last event per room, including spectator admissions. Interrupted work is redelivered. No browser connection is needed.

The Go engine restores the current round and searches legal moves with iterative deepening and alpha-beta pruning. It has a 400 ms search budget per turn. Queueing and storage can add latency. The search runs outside the room lock. The service rechecks the move against the round, move number, turn and rules before saving it. Replays use saved moves.

Upgrade all game service instances and gateways together before creating computer rooms. Older readers cannot reconstruct the reserved seat. Existing multiplayer games need no migration.

## Shared sessions and replay

- Chat and games share the HttpOnly guest cookie `jst_guest`. Login uses `jst_dev_who`. A signed-in player can prove an existing guest seat in that browser. Every protected operation still requires the account’s own grants.
- The browser migrates `jst_chat` and `jst_hnefatafl` on first use of their respective paths. If the two secrets differ, the shared cookie retains the second proof for existing seats or conversations. An old `jst_watch` cookie is redeemed and expired when its room opens.
- Spectator admission is a `SpectatorAdmitted` event in the existing game journal. A revocation drops all admissions in the same room transition. The gateway rechecks the live seat or admission before sending chat history, delivering an update and accepting a message.
- The existing `CHAT` projection follows one subject per game room, `chat.game-<id>`. Game chat has no independent membership record. The private chat directory excludes these subjects.
- **Rollout**. Upgrade all readers before allowing new writes, or stop older instances during cutover. Older services do not enforce the signed-in challenge policy or recognize new guest hosts. Keep a compatible reader available for rollback. No stream configuration change or Scion realm upgrade is needed for these additions.

## Checks

From `server`, run `go test ./games/... ./convo/... ./web`. Integration tests use temporary storage, in-process NATS, and loopback HTTP. From `jst_lustre`, run `gleam check` and `gleam test`.

For browser verification with Chrome installed, run the following from the repository root in PowerShell. The test starts an isolated server, creates two accounts through the invitation API and checks private links, play, chat, cross-tab logout, account switching and live revocation. No production credentials or network mocks are used.

The replay test plays two ten-move games through the board. It checks all 81 squares, the move selector, the URL and browser history while players and spectators review earlier positions. It also checks a shared link, a rematch, refresh and return to live play.

```powershell
Set-Location jst_lustre
gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css --outdir=./priv/static
npm install --prefix build/browser-check --ignore-scripts playwright-core@1.66.1
$env:NODE_PATH = (Resolve-Path build/browser-check/node_modules).Path
$env:JST_GAME_E2E = (Resolve-Path priv/static).Path
Set-Location ../server
go test -count=1 -v ./web -run '^TestGameBrowser$'
```
