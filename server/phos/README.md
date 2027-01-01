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
  `FLY_APP_NAME` and passes span names, IDs, timings, kinds, failure flags
  and the reviewed attributes below to Phos. Manual spans stay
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
Match `parent_id` to `id` to follow the request. The two NATS spans share
a subject and describe the two sides of one call.

| Span name | Kind | `service.name` | Duration covers |
| --- | --- | --- | --- |
| `GET /api/url` | server | web | HTTP request |
| `svc.shorturl.urls.list` | client | web | NATS round trip |
| `svc.shorturl.urls.list` | server | shorturl | Handler execution |

Without a valid incoming traceparent the server creates a new trace.
The example supplies an external parent. Phos can show an incomplete
trace with unknown root status when that parent is absent. Check the HTTP
span's status directly. A trace ID confers no permissions.

## Services and span kinds

Automatic spans carry `service.namespace=jst` and a separate `service.name`
for the emitter. The allowed names are `web`, `shorturl`, `who`, `ntfy` and
`hnefatafl`. For example, when `ntfy` looks up preferences in `who`, the
client span belongs to `ntfy` and the server span belongs to `who`. Each
service sets its name locally with `api.WithComponent`. Use `api.ContextHandler`
for handlers that make downstream calls.

Phos v0.3.0 shows the qualified service beside the span kind. To find game
handlers, filter by namespace `jst` and service `hnefatafl`. A join trace
starts in `web`, so its root service remains `jst.web` even when the handler
matched the filter.

The `Jst-Phos-App` header still isolates each Fly application's feed. The
dashboard uses the fixed namespace and validates the service name. During
rolling upgrades it accepts a legacy `jst.component` if there is no valid
`service.name`. Spans without a recognized emitter keep their original
kind and version and omit the service identity.

The top-level `kind` field follows the [OpenTelemetry request/reply roles](https://opentelemetry.io/docs/specs/semconv/rpc/rpc-spans/).
A traced NATS request with a reply subject uses a client and a server span.
A traced one-way delivery uses a consumer span. The dashboard also accepts
older consumer spans on request/reply calls. NATS attributes are limited to
`service.namespace`, `service.name` and `service.version`.
See the [Phos handover](PHOS_HANDOVER.md) for a reproducible join trace.

## Reading HTTP spans

Compare `service.version` with `deploy_version` in the [application logs](../jst_log/README.md).
Each span records the emitting application version. During a rolling release
a handler and its caller may run different versions. Match the trace ID or
`request_id` for one HTTP exchange and `attempt` across browser retries.

- Use `http.request.method`, `http.route`, `http.response.status_code`,
  `network.protocol.version`, span duration and `first_byte_ms` to identify
  the operation and its latency. Routes use registered templates.
- Body sizes are in bytes. The request size uses the declared length when
  known. The response size counts bytes written by the handler, with zero
  for HEAD and bodyless responses. Content types omit arbitrary parameters.
- `actor` reflects the incoming session. `account_id` comes from verified
  authentication, including a successful login. `outcome` and `reason`
  describe the application result. A successful diagnostics submission
  can report a browser failure. Check `client.event` and the retry count.
- For a game join, check `session.action`, game counters, access checks
  and NATS totals. A 503 with `nats_failure=no_responders` means no service
  was listening. A `timeout` in `nats_failure` or `access_failure` identifies
  which call timed out. Check `access_denied` for policy decisions.
  Access and NATS time can overlap. Follow child spans for service timings.

## Scope and limits

- HTTP 5xx responses fail the span and set `error.type` to the status code.
  NATS spans use fixed endpoint names and mark transport or service errors.
  Automatic spans exclude raw bodies, cookies, headers, full URLs, path
  parameters, query strings and error text. Static assets and long-lived
  WebSockets bypass the wrapper.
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
