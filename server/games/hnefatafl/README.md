# Hnefatafl

Open [Games](http://127.0.0.1:8081/games) and choose a side. The host can copy a one-seat player invitation and a separate read-only link. For a local match use another browser profile or private window on the same computer. Two tabs in one profile share the same seat. Bookmark the room to revisit the game. Clearing the browser's game cookie loses the seat.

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
$env:WEB_HASH_SALT = [guid]::NewGuid().ToString()
air -c .air.local.windows.toml
```

The existing config loader expects the NATS variables even in local mode. The local Air profile passes `-local`, which uses in-process NATS and persists JetStream files under `server/data`. Air restarts preserve matches.

## Data flow

- HTTP commands go to `svc.game.hnefatafl.{create,join,move,rematch,get}` via the Go gateway. Guest cookies and invite secrets stay out of the event log. The host can recover links from the same browser session.
- The service appends one event at a time to `game.hnefatafl.<id>` in `GAMES_HNEFATAFL`. Each append checks the previous sequence on that subject. The 128 MiB stream rejects writes at capacity to preserve replay. Monitor capacity before hosting public matches.
- The game service and gateway share a dedicated NATS connection. One subscription to `sync.game.hnefatafl.*` wakes the local sockets for the affected room. Each socket requests its own authorized view, checks for missed changes every 20 seconds, and sends only the selected game's history on connection or change. The default socket follows the current game. Use `?round=1` to pin the first game. No game subjects are granted through the general WebSocket bridge.
- Moves carry the round number. Rematch commands carry both the round and the offer version. A single accepted rematch event starts the next game with fresh move counters, command IDs and repetition tracking.
- The starting position is move 0. Joining leaves the counter unchanged. A viewer can review earlier frames while the server advances. The live move number and command ID guard against stale and duplicate moves.

## Checks

From `server`, run `go test ./games/... ./web`. Integration tests use temporary storage, in-process NATS, and loopback HTTP. From `jst_lustre`, run `gleam check` and `gleam test`.
