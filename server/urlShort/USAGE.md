# Short URL Service Usage Guide

The short URL service is now integrated into the web server and provides RESTful endpoints for managing short URLs.

## RESTful Endpoints

### Create Short URL

Destinations may contain up to 8,000 UTF-8 bytes. The same limit applies to edits.

```http
POST /api/url
Content-Type: application/json

{
  "shortCode": "my-link",
  "targetUrl": "https://example.com/very-long-url"
}
```

**Response:**
```json
{
  "id": "uuid",
  "shortCode": "my-link",
  "targetUrl": "https://example.com/very-long-url",
  "createdBy": "user-id",
  "createdAt": "2024-01-01T00:00:00Z",
  "updatedAt": "2024-01-01T00:00:00Z",
  "accessCount": 0,
  "isActive": true
}
```

### List Short URLs

Long links may reduce the number of records that fit in a NATS reply. Advance by the returned `limit` until the offset reaches `total`.

```http
GET /api/url?limit=10&offset=0&createdBy=user-id
```

**Response:**
```json
{
  "shortUrls": [...],
  "total": 25,
  "limit": 10,
  "offset": 0
}
```

### Get Short URL
```http
GET /api/url/{id}
```

### Update Short URL
```http
PUT /api/url/{id}
Content-Type: application/json

{
  "shortCode": "new-code",
  "targetUrl": "https://new-url.com",
  "isActive": false
}
```

### Delete Short URL
```http
DELETE /api/url/{id}
```

### Redirect (Public)
```http
GET /u/{shortCode}
GET https://u.jst.dev/{shortCode}
GET https://url.jst.dev/{shortCode}
```

The server sends a 302 to the destination, then logs the visit and queues the access count update.

## Authentication

Redirects are public. Anonymous callers can create guest links. Reading or modifying links requires a signed-in account with the appropriate permissions.

## Examples

### Create a short URL
```bash
curl -X POST http://localhost:8080/api/url \
  -H "Content-Type: application/json" \
  -H "Cookie: jst_dev_who=your-jwt-token" \
  -d '{
    "shortCode": "docs",
    "targetUrl": "https://docs.example.com"
  }'
```

### Access a short URL
```bash
curl -L http://localhost:8080/u/docs
```

### List your short URLs
```bash
curl http://localhost:8080/api/url \
  -H "Cookie: jst_dev_who=your-jwt-token"
```

## Features

- ✅ Create, read, update, delete short URLs
- ✅ Track access counts
- ✅ Case-insensitive short codes
- ✅ Pagination support
- ✅ User-based filtering
- ✅ Active/inactive status
- ✅ Automatic redirects
- ✅ NATS-based persistence
- ✅ Real-time updates

## Error Handling

The service returns appropriate HTTP status codes:

- `200` - Success
- `201` - Created
- `400` - Bad Request (validation errors)
- `401` - Unauthorized
- `404` - Not Found
- `409` - Conflict (short code already exists)
- `410` - Gone (inactive or suspended short URL)
- `413` - Destination exceeds 8,000 bytes or the complete record exceeds the storage limit
- `500` - Internal Server Error
- `503` - Short URL directory unavailable
