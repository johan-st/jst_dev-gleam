package urlShort

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/internal/testbroker"
	"jst_dev/server/urlShort/api"
)

func linksForTest(t *testing.T, nc *nats.Conn, mode string) *ShortUrlService {
	t.Helper()
	service, err := New(context.Background(), &Conf{NatsConn: nc, Store: mode})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return service
}

func TestDestinationLimit(t *testing.T) {
	for _, mode := range []string{"kv", "journal"} {
		t.Run(mode, func(t *testing.T) {
			s := linksForTest(t, testbroker.Start(t)(), mode)
			const prefix = "https://example.test/?"
			target := prefix + strings.Repeat("&", 8000-len(prefix))
			if _, err := s.create("big", target+"x", "owner"); !errors.Is(err, errDestinationTooLong) {
				t.Fatal("oversized create", err)
			}
			link, err := s.create("big", target, "owner")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.edit(api.ShortUrlUpdateRequest{ID: link.ID, TargetURL: target[:7999] + "é"}); !errors.Is(err, errDestinationTooLong) {
				t.Fatal("oversized edit", err)
			}
			if err := s.IncrementAccessCount("big"); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Resolve("big"); err != nil || got.TargetURL != target || got.AccessCount != 1 {
				t.Fatal("destination or count changed", err)
			}
		})
	}
}

func TestLongDestinationPages(t *testing.T) {
	const maxPayload = 1 << 20
	const prefix = "https://example.test/?"
	target := prefix + strings.Repeat("&", 8000-len(prefix))
	rows := make([]api.ShortUrl, 50)
	for i := range rows {
		rows[i] = api.ShortUrl{ID: fmt.Sprint(i), TargetURL: target}
	}
	for offset := 0; offset < len(rows); {
		page, err := fitPage(api.ShortUrlListResponse{ShortUrls: rows[offset:], Total: len(rows), Limit: 50, Offset: offset}, maxPayload)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(page)
		if err != nil || len(data) > maxPayload || page.Limit <= 0 || len(page.ShortUrls) != min(page.Limit, len(rows)-offset) {
			t.Fatalf("invalid page at %d: %d bytes, limit %d, %v", offset, len(data), page.Limit, err)
		}
		offset += page.Limit
	}
}

func TestShortURLBucketUpgrade(t *testing.T) {
	nc := testbroker.Start(t)()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.CreateKeyValue(t.Context(), jetstream.KeyValueConfig{
		Bucket: "url_short", MaxValueSize: 1024, History: 2, MaxBytes: 2 << 20, Storage: jetstream.MemoryStorage,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := ShortUrlRepoValue{ShortUrl: api.ShortUrl{ID: "one", ShortCode: "old", IsActive: true, TargetURL: "https://example.test/"}}
	old.TargetURL += strings.Repeat("x", 1000-len(old.Bytes()))
	if _, err := kv.Put(t.Context(), old.ID, old.Bytes()); err != nil {
		t.Fatal(err)
	}
	s := linksForTest(t, nc, "kv")
	status, err := kv.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cfg := status.Config(); cfg.MaxValueSize != 16<<10 || cfg.History != 2 || cfg.MaxBytes != 2<<20 || cfg.Storage != jetstream.MemoryStorage {
		t.Fatalf("unexpected bucket settings: %+v", cfg)
	}
	if err := s.IncrementAccessCount("old"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Resolve("old"); err != nil || got.TargetURL != old.TargetURL || got.AccessCount != 1 {
		t.Fatal("lost legacy link or count", err)
	}
}

func TestShortUrlService(t *testing.T) {
	service := linksForTest(t, testbroker.Start(t)(), "")
	// Test creating a short URL
	shortCode := "test123"
	targetURL := "https://example.com"
	createdBy := "testuser"

	// Test short URL creation
	shortUrl, err := service.create(shortCode, targetURL, createdBy)
	if err != nil {
		t.Fatalf("Failed to create short URL: %v", err)
	}

	if shortUrl.ShortCode != shortCode {
		t.Errorf("Expected short code %s, got %s", shortCode, shortUrl.ShortCode)
	}

	if shortUrl.TargetURL != targetURL {
		t.Errorf("Expected target URL %s, got %s", targetURL, shortUrl.TargetURL)
	}

	if shortUrl.CreatedBy != createdBy {
		t.Errorf("Expected created by %s, got %s", createdBy, shortUrl.CreatedBy)
	}

	if !shortUrl.IsActive {
		t.Error("Expected short URL to be active")
	}

	// Test getting short URL by short code
	found, err := service.lookup("", shortCode)
	if err != nil {
		t.Fatal("Failed to find short URL by short code")
	}

	if found.ID != shortUrl.ID {
		t.Errorf("Expected ID %s, got %s", shortUrl.ID, found.ID)
	}

	// Test getting short URL by ID
	foundByID, err := service.lookup(shortUrl.ID, "")
	if err != nil {
		t.Fatal("Failed to find short URL by ID")
	}

	if foundByID.ShortCode != shortCode {
		t.Errorf("Expected short code %s, got %s", shortCode, foundByID.ShortCode)
	}

	// Test incrementing access count
	err = service.IncrementAccessCount(shortCode)
	if err != nil {
		t.Fatalf("Failed to increment access count: %v", err)
	}

	// Verify access count was incremented
	updated, err := service.lookup("", shortCode)
	if err != nil {
		t.Fatal(err)
	}
	if updated.AccessCount != 1 {
		t.Errorf("Expected access count 1, got %d", updated.AccessCount)
	}

	// Test filtering short URLs
	filtered, err := service.list(createdBy)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 {
		t.Errorf("Expected 1 short URL, got %d", len(filtered))
	}

	// Test filtering by non-existent user
	filtered, err = service.list("nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 0 {
		t.Errorf("Expected 0 short URLs, got %d", len(filtered))
	}

	// Test case insensitive short code lookup
	found, err = service.lookup("", "TEST123")
	if err != nil {
		t.Error("Failed to find short URL with uppercase short code")
	}

	// Test duplicate short code creation
	_, err = service.create(shortCode, "https://another.com", "anotheruser")
	if err == nil {
		t.Error("Expected error when creating duplicate short code")
	}
}

func TestShortUrlValidation(t *testing.T) {
	service := linksForTest(t, testbroker.Start(t)(), "")
	// Test auto-generation of short code
	shortUrl, err := service.create("", "https://example.com", "user")
	if err != nil {
		t.Errorf("Expected no error for auto-generated short code: %v", err)
	}
	if len(shortUrl.ShortCode) != 4 {
		t.Errorf("Expected 4-character short code, got %d characters: %s", len(shortUrl.ShortCode), shortUrl.ShortCode)
	}

	// Test that generated short code is unique
	shortUrl2, err := service.create("", "https://example2.com", "user")
	if err != nil {
		t.Errorf("Expected no error for second auto-generated short code: %v", err)
	}
	if shortUrl.ShortCode == shortUrl2.ShortCode {
		t.Errorf("Expected different short codes, got same: %s", shortUrl.ShortCode)
	}

	// Test empty target URL
	_, err = service.create("test", "", "user")
	if err == nil {
		t.Error("Expected error for empty target URL")
	}

	// Test empty created by (now allowed)
	shortUrl, err = service.create("test", "https://example.com", "")
	if err != nil {
		t.Errorf("Expected no error for empty created by: %v", err)
	}
	if shortUrl.CreatedBy != "" {
		t.Errorf("Expected empty created by, got: %s", shortUrl.CreatedBy)
	}
}

func TestShortUrlAPIStructs(t *testing.T) {
	// Test JSON marshaling/unmarshaling of API structs
	nowUnix := time.Now().Unix()
	shortUrl := api.ShortUrl{
		ID:          "test-id",
		ShortCode:   "test",
		TargetURL:   "https://example.com",
		CreatedBy:   "user",
		CreatedAt:   nowUnix,
		UpdatedAt:   nowUnix,
		AccessCount: 5,
		IsActive:    true,
	}

	data, err := json.Marshal(shortUrl)
	if err != nil {
		t.Fatalf("Failed to marshal short URL: %v", err)
	}

	var unmarshaled api.ShortUrl
	err = json.Unmarshal(data, &unmarshaled)
	if err != nil {
		t.Fatalf("Failed to unmarshal short URL: %v", err)
	}

	if unmarshaled.ID != shortUrl.ID {
		t.Errorf("Expected ID %s, got %s", shortUrl.ID, unmarshaled.ID)
	}

	if unmarshaled.ShortCode != shortUrl.ShortCode {
		t.Errorf("Expected short code %s, got %s", shortUrl.ShortCode, unmarshaled.ShortCode)
	}
}

func TestShortCodeGeneration(t *testing.T) {
	s := linksForTest(t, testbroker.Start(t)(), "")
	for i := range 36 {
		if _, err := s.create(fmt.Sprintf("a%03d", i), "https://example.com", ""); err != nil {
			t.Fatal(err)
		}
	}
	for range 100 {
		code, err := s.generateUniqueShortCode()
		if err != nil || len(code) < 4 {
			t.Fatal(code, err)
		}
		if _, err = s.lookup("", code); !errors.Is(err, errMissing) {
			t.Fatal("collision", code, err)
		}
	}
}

func TestShortUrlAuthentication(t *testing.T) {
	s := linksForTest(t, testbroker.Start(t)(), "")
	for i, owner := range []string{"user123", ""} {
		if _, err := s.create(fmt.Sprint(i), "https://example.com", owner); err != nil {
			t.Fatal(err)
		}
	}
	for owner, n := range map[string]int{"user123": 1, "": 2, "nonexistent": 0} {
		if rows, err := s.list(owner); err != nil || len(rows) != n {
			t.Fatal(owner, rows, err)
		}
	}
}

func TestCompetingDirectoryWriters(t *testing.T) {
	for _, mode := range []string{"journal", "kv"} {
		t.Run(mode, func(t *testing.T) {
			connect := testbroker.Start(t)
			a, b := linksForTest(t, connect(), mode), linksForTest(t, connect(), mode)
			start := make(chan struct{})
			result := make(chan error, 2)
			for _, writer := range []*ShortUrlService{a, b} {
				go func() { <-start; _, err := writer.create(" Same ", "https://first.example", "writer"); result <- err }()
			}
			close(start)
			err, other := <-result, <-result
			if err != nil {
				err, other = other, err
			}
			if err != nil || !errors.Is(other, errTaken) {
				t.Fatalf("expected one winner: %v, %v", err, other)
			}
			waitLink(t, a, "same", 0)
			first := waitLink(t, b, "same", 0)
			for _, writer := range []*ShortUrlService{a, b} {
				go func() {
					for range 10 {
						if err := writer.IncrementAccessCount("same"); err != nil {
							result <- err
							return
						}
					}
					result <- nil
				}()
			}
			for range 2 {
				if err := <-result; err != nil {
					t.Fatal(err)
				}
			}
			waitLink(t, a, "same", 20)
			if _, err := a.edit(api.ShortUrlUpdateRequest{ID: first.ID, ShortCode: "NEW"}); err != nil {
				t.Fatal(err)
			}
			waitLink(t, b, "new", 20)
			if _, err := b.lookup("", "same"); !errors.Is(err, errMissing) {
				t.Fatal("stale alias", err)
			}
			if _, err := b.create("same", "https://second.example", ""); err != nil {
				t.Fatal(err)
			}
			fresh := linksForTest(t, connect(), "")
			waitLink(t, fresh, "new", 20)
			if _, err := fresh.access(first.ID, "same"); err != nil {
				t.Fatal(err)
			}
			waitLink(t, fresh, "same", 0)
			waitLink(t, fresh, "new", 21)
			if _, err := fresh.change("Deleted.v1", first.ID, "", func(api.ShortUrl) api.ShortUrl { return api.ShortUrl{} }); err != nil {
				t.Fatal(err)
			}
			if _, err := fresh.lookup("", "new"); !errors.Is(err, errMissing) {
				t.Fatal("deleted URL", err)
			}
		})
	}
}

func waitLink(t *testing.T, s *ShortUrlService, code string, n int64) api.ShortUrl {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		link, err := s.lookup("", code)
		if err == nil && link.AccessCount == n {
			return link
		}
		if time.Now().After(deadline) {
			t.Fatal(code, n, link, err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLegacyAliasRepair(t *testing.T) {
	nc := testbroker.Start(t)()
	kv, err := setupShortUrlKV(t.Context(), nc)
	if err != nil {
		t.Fatal(err)
	}
	for id, code := range map[string]string{"a": "Example", "b": " example ", "c": "  ", "d": "safe"} {
		value := ShortUrlRepoValue{ShortUrl: api.ShortUrl{ID: id, ShortCode: code, CreatedBy: id, TargetURL: "https://example.test/" + id, IsActive: true}}
		if _, err := kv.Put(t.Context(), id, value.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	s := linksForTest(t, nc, "kv")
	for _, code := range []string{"example", " "} {
		if link, err := s.Resolve(code); err != nil || link.ID != "" {
			t.Fatal("resolved invalid alias", link.ID, err)
		}
	}
	if row, err := s.Resolve("safe"); err != nil || row.ID != "d" {
		t.Fatal("unaffected link lost", err)
	}
	if _, err := s.create("example", "https://example.test", "other"); !errors.Is(err, errTaken) {
		t.Fatal("ambiguous alias claimed", err)
	}
	for _, id := range []string{"a", "c"} {
		row, err := s.edit(api.ShortUrlUpdateRequest{ID: id, ShortCode: "fixed-" + id})
		if err != nil || row.CreatedBy != id {
			t.Fatal("owner repair failed", err)
		}
	}
	if row, err := s.Resolve("example"); err != nil || row.ID != "b" {
		t.Fatal("remaining code not restored", err)
	}
}
