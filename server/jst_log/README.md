# Investigating a game join

Start with the approximate time and the signed-in player's `account_id`. Each browser connection attempt gets a random `attempt` UUID. Use it to follow one join across machines, HTTP, WebSockets and browser reports. Only the server verifies the account. Treat the attempt and client metrics as diagnostic hints.

In PowerShell, set `$account` to the verified account ID, then set `$attempt` to the UUID from the relevant row. Fly can print one JSON record over multiple lines.

```powershell
$raw = (fly logs -a jst-dev --no-tail --json) -join "`n"
$records = @($raw -split '(?m)(?=^\{)' | Where-Object { $_.Trim() } | ForEach-Object { $_ | ConvertFrom-Json -AsHashtable })
$events = @($records | ForEach-Object {
    if ($_.message -like '{*') {
        $_.message | ConvertFrom-Json -AsHashtable -ErrorAction SilentlyContinue
    }
})
$events | Where-Object account_id -eq $account | Select-Object time, deploy_version, route, attempt, outcome, reason
$events | Where-Object attempt -eq $attempt | Sort-Object time | ConvertTo-Json -Depth 4
```

| Evidence in the same attempt | What it tells you |
| --- | --- |
| `http_request` for `POST /api/games/hnefatafl/session` | `session.action` shows whether the guest session was issued, reused or migrated from a legacy cookie. The browser sends `{}`. A 204 confirms the response. A later `actor=guest` confirms the browser returned the cookie. |
| `http_request` for `POST /api/games/hnefatafl/{id}/accept` | Check the HTTP status, reason, access checks and NATS timing. A 200 confirms the server accepted the player. |
| `browser` with `client.event=accept_unconfirmed` | The browser lost a usable reply. The private Games feed may have already confirmed the seat. The client requests a fresh snapshot if confirmation is still pending. |
| `accept_check_timeout` | The private feed did not confirm the seat in four seconds. Check the matching `/mine` socket for a first frame, close or access denial. |
| `visitor_lock_timeout` | Another tab held the guest session lock for 2.5 seconds. Check `client.source` to distinguish game and chat setup. A confirmed member acceptance opens directly. |
| `socket_first_frame` on `GET /api/games/hnefatafl/{id}/live` | The server wrote a frame. Check `reason` for a denial, `mode` for the viewer, and `first_frame_ms` for startup delay. |
| `game_socket_timeout` or `game_decode_failed` | The browser failed to receive a board within 10 seconds, lost its heartbeat for 45 seconds, or could not read the data. Check `client.retries`, `online` and `hidden`. |
| `game_ready` | Lustre decoded the initial board or a board after reconnecting. `client.elapsed_ms` starts at room connection setup. |
| `socket_closed` | Review frame counts, errors, close code and duration. A zero close code means the server did not observe a close frame. Code 1001 often accompanies a page refresh. |

Compare server acceptances with subsequent `game_ready` events. Investigate sustained gaps alongside lock, admission, socket and decode failures. Reports may arrive out of order. An offline, suspended or closed tab may never report. Each tab sends up to 12 reports per minute. The server validates a 512-byte schema and rate-limits reports in memory.

## Other operations

The production image sets `JST_DEPLOY_VERSION` to its Git release tag. The same value appears as `deploy_version` in JSON events and legacy log lines, and as `service.version` in [Phos](../phos/README.md). Forwarded logs keep the originating version. Untagged images use a short image digest when available. Missing deployment metadata appears as `unknown`, and local builds without Fly metadata show `development`.

The request summary includes `request_bytes` when the declared length is known and `request_content_type` for recognized media types. For game commands, compare `game.invite_version`, `game.round`, `game.expected_move` or `game.rematch_version` with the rejection reason to diagnose stale actions.

The app writes JSON events to the originating machine's stdout. A request summary includes the registered route, method, actor at entry, status, duration, first byte, bytes written and request ID. When available, `trace_id` links to Phos. Access and NATS counts and durations are totals, which can overlap. A service rejection and a transport timeout have different codes. Successful root probes, static assets and dashboard proxy polls are omitted.

Chat and site sockets use the same frame and close summaries. Browser reports cover uncaught errors, rejected promises, live feed failures and chat timeouts. Service events identify NATS outages, notification delivery status, projection failures and computer move retries. Invitation errors include the support reference shown to the person signing up.

From v92, `access_canceled` counts interrupted checks, such as a receipt check during a refresh. `access_denied` counts policy denials. `access_errors` counts other failures, with the most recent classification in `access_failure`. In v91, `access_errors` combined all three outcomes.

## Privacy

Treat logs as sensitive. The verified account ID is the usual identity field. Only a successfully flushed short URL redirect adds `client_ip` and `user_agent` (up to 512 bytes) to its local `http_request` event. On Fly, the server uses a valid `Fly-Client-IP` value. Otherwise it uses the peer address without the port. These fields stay out of Phos, NATS messages and stored links.

The same event includes `short_url_id`, `lookup_ns` for the local lookup and `redirect_ns` from request logging start through the 302 flush. The usual `duration_ms` also covers posting the visit for counting.

Keep IP addresses and headers out of all other logs. Never attach usernames, guest identities, tokens, cookies, raw URLs, query strings, room IDs, form values, request or response bodies, messages or exception text. Use fixed operation names and reviewed domain codes. Pass errors directly to the legacy logger or use `jst_log.ErrorCode` for structured events. Formatting an error into a string first bypasses classification.
