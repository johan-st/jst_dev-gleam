# Phos tracing

Phos starts with the app by default. Set `PHOS_ENABLED=false` and restart
to turn it off. A failed tracing connection leaves the application running.
Each instance uses one extra NATS connection. There is no new stream, KV
bucket or database. Subscribers must be listening before a request begins.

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
