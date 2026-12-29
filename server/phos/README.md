# Phos tracing

Phos starts with the app by default. Set `PHOS_ENABLED=false` and restart
to turn it off. A failed tracing connection leaves the application running.
Each instance uses one extra NATS connection. Core NATS delivers live
spans without a JetStream stream or KV bucket.

## Debug dashboard

Open `/debug` for the embedded Phos view or `/dashboard` for the full page.
Both use the Lustre app. A signed-out dashboard link keeps its query during
sign-in. With `phos.view`, Lustre loads the original Phos UI in a frame.
The server checks the session and Scion grant on `/dashboard/frame`, assets,
searches and live streams, strips credentials before proxying and closes
streams at token expiry. Dashboard requests do not create traces.

`PHOS_DASHBOARD` selects the backend. A restart applies changes.

- `managed` runs the pinned Phos CLI from the Docker image on
  `127.0.0.1:9094`. Each Machine subscribes to `phos.spans.*` on its
  tracing connection. It accepts automatic spans tagged with its own
  `FLY_APP_NAME` and passes only span names, IDs, timings, kinds,
  failure flags, service name and HTTP status to Phos. Manual spans stay
  private to NATS. Two temporary SQLite files hold the native input and
  the dashboard archive. Both reset on restart or after 16,384 spans.
  Machines can have different history after a cold start.
- `local` proxies an existing trusted dashboard on the same loopback
  address. Its operator controls the data shown. Use only in development.
- `off` or unset disables the proxy while leaving tracing available.
  `PHOS_ENABLED=false` disables both.

Keep port 9094 private. Phos itself does not authenticate browser requests.
On Linux, run these commands from `server` with port 9094 free to verify
the real backend with isolated traces.

```sh
bin=$(mktemp -d)
go build -o "$bin/phos" github.com/johan-st/phos/cmd/phos
PATH="$bin:$PATH" TEST_PHOS_CLI=1 go test -count=1 ./phos -run TestManagedDashboard
```

## Check a trace

With an authorized NATS context, choose a fresh 32-character lowercase
hexadecimal trace ID. Start a subscriber in one terminal and issue a
read-only request in another, using the same ID in both commands.

```powershell
nats sub phos.spans.207cb2a882cf4aa6b9989ec53370f964
curl.exe -sS -D - -o NUL -H 'traceparent: 00-207cb2a882cf4aa6b9989ec53370f964-1953ae33386820b1-01' 'https://jst.dev/api/url?createdBy=phos-check&limit=1'
```

Look for the same `X-Trace-Id` in the response and three Phos snapshots.
The `GET /api/url` server span parents the `svc.shorturl.urls.list` client
span, which parents the consumer span. Use the IDs to establish order.
Without a valid incoming traceparent the server creates a new trace.
A trace ID confers no permissions.

## Scope and limits

- HTTP spans contain registered patterns and response status. HTTP 5xx
  responses fail the span. NATS spans use fixed endpoint names and mark
  transport or micro service errors. Application payloads, headers other
  than the trace link, path parameters and raw errors stay out of automatic
  spans. Static assets and long-lived WebSockets bypass the wrapper.
- Publication uses a 256-entry queue. Overload and delivery errors drop
  snapshots. Logs summarize drops once a minute and on shutdown.
- Only trusted NATS clients should access `svc.phos.>` and `phos.spans.>`.
  For manual spans, send a JSON `StartRequest` to `svc.phos.start`.
  Send an `EndRequest` with the returned traceparent to the returned
  instance-specific end subject. Names, attributes and error messages
  are caller-supplied. Keep secrets and personal data out of them.
  Each instance limits open manual spans to 4096 for five minutes and
  accepts up to 8192 bytes per request.
- Run `go test ./phos/... ./web -run 'Phos|Export|HTTP'` from `server`
  for local checks with an in-process NATS broker.
