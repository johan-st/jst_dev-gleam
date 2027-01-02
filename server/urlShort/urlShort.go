// Package urlShort owns short codes, redirects and their usage counts.
package urlShort

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/projection"
	"jst_dev/server/urlShort/api"
)

// ShortUrlService owns one local index and one authoritative writer.
type ShortUrlService struct {
	runner *projection.Runner[api.ShortUrl, linkEvent]
	view   *projection.View[directory]
	kv     jetstream.JetStream
	nc     *nats.Conn
	ctx    context.Context
}

// Conf selects automatic, journal or existing KV storage.
type Conf struct {
	NatsConn *nats.Conn
	Logger   *jst_log.Logger
	Store    string
}

// New opens the writer and waits for a consistent initial directory.
func New(ctx context.Context, c *Conf) (*ShortUrlService, error) {
	s := &ShortUrlService{nc: c.NatsConn, ctx: ctx}
	if err := s.open(c.Store); err != nil {
		return nil, err
	}
	return s, nil
}

// Name implements core.Service.
func (s *ShortUrlService) Name() string { return "shorturl" }

// Run serves the existing NATS API until cancellation.
func (s *ShortUrlService) Run(ctx context.Context) error {
	ctx = tracing.WithComponent(ctx, s.Name())
	defer s.Close()
	svc, err := micro.AddService(s.nc, micro.Config{Name: s.Name(), Version: "1.0.0", Description: "short url service"})
	if err != nil {
		return err
	}
	defer svc.Stop()
	g := svc.AddGroup(api.Subj.ShortUrlGroup, micro.WithGroupQueueGroup(api.Subj.ShortUrlGroup))
	for name, handler := range map[string]micro.HandlerFunc{
		api.Subj.ShortUrlCreate: handle(func(r api.ShortUrlCreateRequest) (any, error) { return s.issue(r) }),
		api.Subj.ShortUrlGet: handle(func(r api.ShortUrlGetRequest) (any, error) {
			if r.ID == "" && r.ShortCode == "" {
				return nil, errInvalid
			}
			return s.lookup(r.ID, r.ShortCode)
		}),
		api.Subj.ShortUrlUpdate: handle(func(r api.ShortUrlUpdateRequest) (any, error) { return s.edit(r) }),
		api.Subj.ShortUrlDelete: handle(func(r api.ShortUrlDeleteRequest) (any, error) {
			_, err := s.change("Deleted.v1", r.ID, "", func(api.ShortUrl) api.ShortUrl { return api.ShortUrl{} })
			return api.ShortUrlDeleteResponse{IDDeleted: r.ID}, err
		}),
		api.Subj.ShortUrlList: handle(func(r api.ShortUrlListRequest) (any, error) {
			rows, err := s.list(r.CreatedBy)
			if err != nil {
				return nil, err
			}
			if r.Limit <= 0 {
				r.Limit = 50
			}
			r.Offset = max(r.Offset, 0)
			start := min(len(rows), r.Offset)
			end := start + min(len(rows)-start, r.Limit)
			page := api.ShortUrlListResponse{ShortUrls: rows[start:end], Total: len(rows), Limit: r.Limit, Offset: r.Offset}
			return fitPage(page, s.nc.MaxPayload())
		}),
		api.Subj.ShortUrlAccess: handle(func(r api.ShortUrlAccessRequest) (any, error) {
			if r.ShortCode == "" {
				return nil, errInvalid
			}
			u, err := s.access(r.ID, r.ShortCode)
			return api.ShortUrlAccessResponse{TargetURL: u.TargetURL, Redirect: true}, err
		}),
	} {
		if err := g.AddEndpoint("shorturl_"+name, tracing.Handler(ctx, handler), micro.WithEndpointSubject(name)); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}

// A page of long destinations can exceed a single broker reply. Return the
// effective limit so callers can advance their offset without skipping rows.
func fitPage(page api.ShortUrlListResponse, maxPayload int64) (api.ShortUrlListResponse, error) {
	remaining := maxPayload - 128 // JSON envelope and three integers
	for i, link := range page.ShortUrls {
		data, err := json.Marshal(link)
		if err != nil {
			return api.ShortUrlListResponse{}, err
		}
		remaining -= int64(len(data)) + 1
		if remaining < 0 {
			if i == 0 {
				return api.ShortUrlListResponse{}, nats.ErrMaxPayload
			}
			page.ShortUrls, page.Limit = page.ShortUrls[:i], i
			break
		}
	}
	return page, nil
}

func handle[T any](call func(T) (any, error)) micro.HandlerFunc {
	return func(req micro.Request) {
		// Redirects publish one-way to the same queue as access requests.
		// Keep the request/reply API for callers that need confirmation.
		reject := func(code, message string, data []byte) {
			if req.Reply() == "" {
				tracing.MarkDeliveryFailed(req)
				jst_log.Events.Warn("short_url_event_failed", "code", code)
				return
			}
			_ = req.Error(code, message, data)
		}
		var input T
		if err := json.Unmarshal(req.Data(), &input); err != nil {
			reject("INVALID_REQUEST", "invalid request", nil)
			return
		}
		answer, err := call(input)
		if err == nil {
			if req.Reply() != "" {
				_ = req.RespondJSON(answer)
			}
			return
		}
		code := "SERVER_ERROR"
		var apiErr *jetstream.APIError
		const messageExceedsMaximum = 10054 // JetStream JSStreamMessageExceedsMaximumErr
		switch {
		case errors.Is(err, errDestinationTooLong), errors.As(err, &apiErr) && apiErr.ErrorCode == messageExceedsMaximum:
			code = "LINK_TOO_LARGE"
		case errors.Is(err, errTaken):
			code = "SHORT_CODE_TAKEN"
		case errors.Is(err, errMissing):
			code = "NOT_FOUND"
		case errors.Is(err, errHeld):
			code = "HELD"
		case errors.Is(err, errInactive):
			code = "GONE"
		case errors.Is(err, errInvalid):
			code = "INVALID_REQUEST"
		}
		reject(code, err.Error(), []byte(code))
	}
}

// generateUniqueShortCode generates a unique short code, starting with 4 chars and increasing length if needed
func (s *ShortUrlService) generateUniqueShortCode() (string, error) {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	maxTotalAttempts := 10000
	totalAttempts := 0

	// Start with 4 characters
	length := 4

	for totalAttempts < maxTotalAttempts {
		// Try up to 100 attempts at current length
		for i := 0; i < 100 && totalAttempts < maxTotalAttempts; i++ {
			totalAttempts++

			// Generate random code at current length
			bytes := make([]byte, length)
			if _, err := rand.Read(bytes); err != nil {
				return "", fmt.Errorf("failed to generate random bytes: %w", err)
			}

			result := make([]byte, length)
			for j := range result {
				result[j] = charset[bytes[j]%byte(len(charset))]
			}

			shortCode := string(result)
			if _, err := s.lookup("", shortCode); errors.Is(err, errMissing) {
				return shortCode, nil
			} else if err != nil {
				return "", err
			}
		}

		// If we hit 100 attempts at current length, try one character longer
		length++
	}
	return "", fmt.Errorf("failed to generate unique short code after %d attempts", maxTotalAttempts)
}
