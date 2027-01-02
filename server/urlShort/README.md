# Short URL Service

A microservice for managing short URLs using NATS JetStream for persistence and NATS Micro for service communication.

## Features

- Create, read, update, delete short URLs
- Track access counts
- Case-insensitive short code lookup
- Pagination support for listing
- NATS KV store persistence
- Real-time updates via NATS watchers

## API Endpoints

The service exposes the following NATS Micro endpoints:

### Create Short URL
- **Subject**: `svc.shorturl.urls.create`
- **Request**: `ShortUrlCreateRequest`
- **Response**: `ShortUrl`

### Get Short URL
- **Subject**: `svc.shorturl.urls.get`
- **Request**: `ShortUrlGetRequest` (ID or ShortCode)
- **Response**: `ShortUrl`

### Update Short URL
- **Subject**: `svc.shorturl.urls.update`
- **Request**: `ShortUrlUpdateRequest`
- **Response**: `ShortUrl`

### Delete Short URL
- **Subject**: `svc.shorturl.urls.delete`
- **Request**: `ShortUrlDeleteRequest`
- **Response**: `ShortUrlDeleteResponse`

### List Short URLs
- **Subject**: `svc.shorturl.urls.list`
- **Request**: `ShortUrlListRequest`
- **Response**: `ShortUrlListResponse`

## Usage

```go
import (
    "context"
    "jst_dev/server/jst_log"
    "jst_dev/server/short_url"
    "github.com/nats-io/nats.go"
)

// Create service
nc, _ := nats.Connect(nats.DefaultURL)
logger := &jst_log.Logger{}
ctx := context.Background()

conf := &shorturl.Conf{
    NatsConn: nc,
    Logger:   logger,
}

service, err := shorturl.New(ctx, conf)
if err != nil {
    log.Fatal(err)
}

// Start service
err = service.Start(ctx)
if err != nil {
    log.Fatal(err)
}
```

## Data Model

```go
type ShortUrl struct {
    ID          string `json:"id"`
    ShortCode   string `json:"shortCode"`
    TargetURL   string `json:"targetUrl"`
    CreatedBy   string `json:"createdBy"`
    CreatedAt   int64  `json:"createdAt"`   // Unix seconds
    UpdatedAt   int64  `json:"updatedAt"`   // Unix seconds
    AccessCount int64  `json:"accessCount"`
    IsActive    bool   `json:"isActive"`
}
```

## Testing

Run tests with:
```bash
go test -v ./urlShort
```

The tests start isolated NATS servers. Run `go test ./web -run TestShortURLRedirect` from `server` to check the HTTP redirects.

## Storage

The service uses NATS JetStream Key-Value store with:
- Bucket: `url_short`
- Storage: File-based
- Destination limit of 8,000 UTF-8 bytes
- Record limit of 16 KiB including JSON and JetStream headers
- Max bucket size: 50MB
- History: 1 entries
- Compression: disabled

On startup the service raises smaller positive record limits in place. The NATS account needs permission to update `KV_url_short` for this upgrade. Larger and unlimited settings are preserved.

## Redirects

Each server loads the committed directory before serving HTTP and follows changes on the same consumer. All three public routes resolve codes in memory. Missing or ambiguous codes return 404, disabled or suspended links return 410, and an unavailable directory returns 503 while it rebuilds.

The server flushes a non-cacheable 302 before [logging the visit](../jst_log/README.md#privacy) and publishing the resolved ID and code to `svc.shorturl.urls.access`. One member of the NATS queue group increments the count by ID, even if the alias changes hands. Delivery is best effort. A missed message or failed update can leave the counter low without affecting the redirect.

## Known limitations with long links

- **Unicode redirects.** The 8,000-byte limit applies to the submitted UTF-8 string. Go percent-encodes non-ASCII bytes in the `Location` header. In a local test, an 8,000-byte URL containing repeated `é` characters produced a 23,956-byte header value. Node's default HTTP client rejected the redirect with `HPE_HEADER_OVERFLOW`.
- **Records close to 16 KiB.** A long alias can leave too little room for JetStream concurrency headers, a growing counter or a change from `true` to `false`. An edit with an 8,050-byte alias and a 7,961-byte destination succeeded locally. Disabling the link and recording its ninth visit both failed with JetStream error `10054`. A near-limit record imported by the bootstrap command can fail on its first visit.
- **Bootstrap verification.** The [browser smoke test](../../jst_lustre/e2e/bootstrap.cjs) reads only the first page of `GET /api/url`. In a local test with 50 query-heavy links, 48 fit in the first reply and two appeared on the next page. The count assertion fails before the test checks the redirects, even when all links were imported. See [list pagination](USAGE.md#list-short-urls).
