# Hnefatafl

Open [Games](http://127.0.0.1:8081/games) to see your invitations and rooms. Games that need your move or a rematch reply appear first. Sign in before creating or joining to resume on another device. Guest seats and older rooms still require the original browser cookie. A previous notification address never grants a seat.

## Invite a player

Choose a side and enter the member’s exact username. **Create and invite** reserves the other seat in one operation. You can also create a room first and use **Invite member** while waiting. The recipient can **Accept** or **Decline** on Games. Accepting opens the board.

Only one player can hold a reservation. The player link pauses until the invitation is withdrawn or declined. Accepting fills the seat. The separate spectator link remains read-only. To invite a guest, leave the username blank and copy the player link. Use a second browser profile for local guest play.

## Move delivery

The piece slides immediately when you choose a legal destination. Orange squares and **Sending move…** mark the preview. The server confirms captures, escape routes, the outcome and the move history. A rejected or interrupted move returns to the last confirmed board while the game reconnects.

**✓ Saved** means the server stored the move. **✓✓ Delivered to opponent** means the other player's browser also received the position. It can acknowledge a move while the player is reviewing history. Spectators cannot confirm delivery. Receipts are live indicators and aren't stored in the replay.

## Turn notifications

Sign in and open **Profile → Notifications**. Subscribe to the displayed topic on ntfy.sh in the ntfy app, then enable notifications and send a test. Keep the topic secret. [Public topics](https://docs.ntfy.sh/publish/#picking-a-topic) are accessible to anyone who knows their name.

The first signed-in action that changes a seat's game links that seat to the account for alerts. This includes creating or joining a room and making a move in a game started as a guest. A rematch keeps the same accounts and swaps their sides. For a member seat, sign in with the same account. For a guest seat, open the alert in the original browser. The room link carries no invitation or session token.

A member invitation sends an alert linking to Games. The game also publishes an alert for the defender when the second player joins or a rematch begins, and for the next player after each non-final move. Only a committed change can trigger an alert. The [notification service](../../ntfy/README.md) checks the current topic and opt-in each time. Delivery is best effort and independent of browser receipts.

## Rematches

At the end of a game, either player can select **Offer rematch**. The other player can accept or decline, and the sender can cancel. If both players offer at once, the game starts immediately. Players swap sides each game. Defenders move first. The room and spectator link stay the same.

Use the game picker above the timeline to replay earlier games. **Go to live game** returns to the current board. Viewers reviewing a move stay on that position when the next game starts.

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
- The gateway resolves the exact username through Who. Reservations bind to an account ID. The names shown are the handles at the time of the event. The service checks the host or recipient and the invitation version on each reply. A moderator revoking links also clears a pending invitation.
- A shared warm projection follows the same journal. The private WebSocket at `/api/games/hnefatafl/mine` sends an initial list and then one changed or removed row at a time. Spectators receive no listing. A reconnect replaces the list. The board and its links use a separate authorized feed.
- The service appends one event at a time to `game.hnefatafl.<id>` in `GAMES_HNEFATAFL`. Each append checks the previous sequence on that subject. The 128 MiB stream rejects writes at capacity to preserve replay. Monitor capacity before hosting public matches.
- The game service and gateway use the application's NATS connection. One subscription per gateway to `sync.game.hnefatafl.*` carries committed frames, refresh signals and delivery receipts. No game subjects are granted through the general WebSocket bridge.
- Each socket starts with an authorized view. The gateway applies a committed frame only when the round, move number and previous sequence match that view. It refreshes on gaps, joins and rematches, and checks for missed changes every 20 seconds. The default socket follows the current game. Use `?round=1` to pin the first game.
- The receiving browser acknowledges the round and move number after decoding the live position. The gateway checks the seat against the turn before the move and only forwards the receipt to the mover.
- Moves carry the round number. Rematch commands carry both the round and the offer version. A single accepted rematch event starts the next game with fresh move counters, command IDs and repetition tracking.
- The starting position is move 0. Joining leaves the counter unchanged. A viewer can review earlier frames while the server advances. The live move number and command ID guard against stale and duplicate moves.

## Checks

From `server`, run `go test ./games/... ./web`. Integration tests use temporary storage, in-process NATS, and loopback HTTP. From `jst_lustre`, run `gleam check` and `gleam test`.
