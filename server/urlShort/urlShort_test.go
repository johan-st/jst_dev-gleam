package urlShort

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/johan-st/phos"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/core"
	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/talk"
	"jst_dev/server/urlShort/api"
)

type spanRecorder chan phos.Snapshot

func (c spanRecorder) Export(s phos.Snapshot) { c <- s }

type createURL func(code, target, owner, wantError string) api.ShortUrl

// Generation and duplicate detection belong to the service endpoint.
func testURLService(t *testing.T) (*ShortUrlService, createURL) {
	t.Helper()
	t.Chdir(t.TempDir())
	spans := make(spanRecorder, 2)
	ctx, cancel := context.WithCancel(tracing.WithExporter(t.Context(), spans))
	t.Cleanup(cancel)
	log := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	nc, broker, err := talk.EmbeddedServer(ctx, talk.Conf{ServerName: "test-url"}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Shutdown)
	t.Cleanup(nc.Close)
	log.Connect(nc)
	service, err := New(ctx, &Conf{NatsConn: nc, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- service.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
	subject := api.Subj.ShortUrlGroup + "." + api.Subj.ShortUrlCreate
	deadline := time.Now().Add(3 * time.Second)
	for !broker.GlobalAccount().SubscriptionInterest(subject) {
		if time.Now().After(deadline) {
			t.Fatal("short URL service not ready")
		}
		time.Sleep(time.Millisecond)
	}
	return service, func(code, target, owner, wantError string) api.ShortUrl {
		t.Helper()
		data, err := json.Marshal(api.ShortUrlCreateRequest{ShortCode: code, TargetURL: target, CreatedBy: owner})
		if err != nil {
			t.Fatal(err)
		}
		reply, err := tracing.Request(ctx, nc, subject, data, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if got := reply.Header.Get(micro.ErrorCodeHeader); got != wantError {
			t.Fatalf("got error code %q, want %q", got, wantError)
		}
		seen := map[phos.SpanKind]phos.Snapshot{}
		for range 2 {
			select {
			case span := <-spans:
				seen[span.Kind] = span
			case <-time.After(time.Second):
				t.Fatal("missing short URL span")
			}
		}
		client, handler := seen[phos.Client], seen[phos.Consumer]
		if client.ID == "" || handler.ParentID != client.ID || handler.TraceID != client.TraceID || client.Failed != (wantError != "") || handler.Failed != client.Failed {
			t.Fatal("incorrect trace for URL creation")
		}
		var result api.ShortUrl
		if wantError == "" {
			if err := json.Unmarshal(reply.Data, &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
}

func TestShortUrlService(t *testing.T) {
	service, create := testURLService(t)
	// Test creating a short URL
	shortCode := "test123"
	targetURL := "https://example.com"
	createdBy := "testuser"

	// Test short URL creation
	shortUrl := create(shortCode, targetURL, createdBy, "")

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
	found := service.shortUrlByShortCode(shortCode)
	if found == nil {
		t.Fatal("Failed to find short URL by short code")
	}

	if found.ID != shortUrl.ID {
		t.Errorf("Expected ID %s, got %s", shortUrl.ID, found.ID)
	}

	// Test getting short URL by ID
	foundByID := service.shortUrlGet(shortUrl.ID)
	if foundByID == nil {
		t.Fatal("Failed to find short URL by ID")
	}

	if foundByID.ShortCode != shortCode {
		t.Errorf("Expected short code %s, got %s", shortCode, foundByID.ShortCode)
	}

	// Test incrementing access count
	err := service.IncrementAccessCount(shortCode)
	if err != nil {
		t.Fatalf("Failed to increment access count: %v", err)
	}

	// Verify access count was incremented
	updated := service.shortUrlByShortCode(shortCode)
	if updated.AccessCount != 1 {
		t.Errorf("Expected access count 1, got %d", updated.AccessCount)
	}

	// Test filtering short URLs
	filtered := service.filterShortUrls(createdBy)
	if len(filtered) != 1 {
		t.Errorf("Expected 1 short URL, got %d", len(filtered))
	}

	// Test filtering by non-existent user
	filtered = service.filterShortUrls("nonexistent")
	if len(filtered) != 0 {
		t.Errorf("Expected 0 short URLs, got %d", len(filtered))
	}

	// Test case insensitive short code lookup
	found = service.shortUrlByShortCode("TEST123")
	if found == nil {
		t.Error("Failed to find short URL with uppercase short code")
	}

	// Test duplicate short code creation
	create(shortCode, "https://another.com", "anotheruser", "SHORT_CODE_TAKEN")
}

func TestShortUrlValidation(t *testing.T) {
	_, create := testURLService(t)
	first := create("", "https://example.com", "user", "")
	second := create("", "https://example2.com", "user", "")
	if len(first.ShortCode) != 4 || len(second.ShortCode) != 4 || first.ShortCode == second.ShortCode {
		t.Fatalf("expected two distinct four-character codes, got %q and %q", first.ShortCode, second.ShortCode)
	}
	create("fixed", "", "user", "INVALID_REQUEST")
	if result := create("fixed", "https://example.com", "", ""); result.CreatedBy != "" {
		t.Errorf("expected empty created by, got %s", result.CreatedBy)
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
	// Create a minimal service for testing generation functions
	repo := core.NewRepoInMem[ShortUrlRepoValue]()
	service := &ShortUrlService{
		shortUrlRepo: repo,
	}

	// Test generateShortCode
	code1, err := service.generateUniqueShortCode()
	if err != nil {
		t.Fatalf("Failed to generate short code: %v", err)
	}
	if len(code1) != 4 {
		t.Errorf("Expected 4-character code, got %d: %s", len(code1), code1)
	}

	code2, err := service.generateUniqueShortCode()
	if err != nil {
		t.Fatalf("Failed to generate short code: %v", err)
	}
	if len(code2) != 4 {
		t.Errorf("Expected 4-character code, got %d: %s", len(code2), code2)
	}

	// Test that codes are different (very unlikely to be same)
	if code1 == code2 {
		t.Logf("Warning: Generated same codes twice: %s", code1)
	}

	// Test generateUniqueShortCode with empty list
	uniqueCode, err := service.generateUniqueShortCode()
	if err != nil {
		t.Fatalf("Failed to generate unique short code: %v", err)
	}
	if len(uniqueCode) != 4 {
		t.Errorf("Expected 4-character unique code, got %d: %s", len(uniqueCode), uniqueCode)
	}
	if uniqueCode == "" {
		t.Error("Expected non-empty unique code")
	}

	// Test generateUniqueShortCode with existing codes
	service.shortUrlRepo.Put("abcd", ShortUrlRepoValue{ShortUrl: api.ShortUrl{ShortCode: "abcd"}})
	service.shortUrlRepo.Put("efgh", ShortUrlRepoValue{ShortUrl: api.ShortUrl{ShortCode: "efgh"}})

	uniqueCode2, err := service.generateUniqueShortCode()
	if err != nil {
		t.Fatalf("Failed to generate unique short code: %v", err)
	}
	if len(uniqueCode2) != 4 {
		t.Errorf("Expected 4-character unique code, got %d: %s", len(uniqueCode2), uniqueCode2)
	}
	if uniqueCode2 == "" {
		t.Error("Expected non-empty unique code")
	}

	// Should not be one of the existing codes
	if uniqueCode2 == "abcd" || uniqueCode2 == "efgh" {
		t.Errorf("Generated code should not match existing codes: %s", uniqueCode2)
	}
}

func TestShortCodeLengthProgression(t *testing.T) {
	// Create a service with many existing codes to force length progression
	repo := core.NewRepoInMem[ShortUrlRepoValue]()
	service := &ShortUrlService{
		shortUrlRepo: repo,
	}

	// Fill up with many 4-character codes to force progression to 5 characters
	charset := "abcdefghijklmnopqrstuvwxyz0123456789"
	for i := 0; i < 1000; i++ { // Add 1000 codes to increase collision probability
		code := fmt.Sprintf("%c%c%c%c",
			charset[i%len(charset)],
			charset[(i+1)%len(charset)],
			charset[(i+2)%len(charset)],
			charset[(i+3)%len(charset)])

		service.shortUrlRepo.Put(code, ShortUrlRepoValue{ShortUrl: api.ShortUrl{ShortCode: code}})
	}

	// Generate a unique code - should be 5 characters due to collisions
	uniqueCode, err := service.generateUniqueShortCode()
	if err != nil {
		t.Fatalf("Failed to generate unique short code: %v", err)
	}
	if uniqueCode == "" {
		t.Error("Expected non-empty unique code even with many collisions")
	}

	// Should be at least 4 characters, but likely 5 due to collisions
	if len(uniqueCode) < 4 {
		t.Errorf("Expected code length >= 4, got %d: %s", len(uniqueCode), uniqueCode)
	}

	// Verify it's unique
	keys, err := service.shortUrlRepo.Keys()
	if err != nil {
		t.Fatalf("Failed to get short URL keys: %v", err)
	}
	for key := range keys {
		existing, err := service.shortUrlRepo.Get(key)
		if err != nil {
			t.Fatalf("Failed to get short URL: %v", err)
		}
		if existing.ShortUrl.ShortCode == uniqueCode {
			t.Errorf("Generated code should be unique: %s", uniqueCode)
		}
	}
}

func TestShortUrlAuthentication(t *testing.T) {
	// Create a minimal service for testing
	service := &ShortUrlService{
		shortUrlRepo: core.NewRepoInMem[ShortUrlRepoValue](),
	}

	// Test creating short URL with createdBy (mock the KV store call)
	nowUnix := time.Now().Unix()
	shortUrl1 := &ShortUrl{
		ShortUrl: api.ShortUrl{
			ID:          "test-id-1",
			ShortCode:   "test1",
			TargetURL:   "https://example.com",
			CreatedBy:   "user123",
			CreatedAt:   nowUnix,
			UpdatedAt:   nowUnix,
			AccessCount: 0,
			IsActive:    true,
		},
	}
	service.shortUrlRepo.Put(shortUrl1.ShortUrl.ID, ShortUrlRepoValue{ShortUrl: shortUrl1.ShortUrl})

	// Test creating short URL without createdBy
	shortUrl2 := &ShortUrl{
		ShortUrl: api.ShortUrl{
			ID:          "test-id-2",
			ShortCode:   "test2",
			TargetURL:   "https://example.com",
			CreatedBy:   "",
			CreatedAt:   nowUnix,
			UpdatedAt:   nowUnix,
			AccessCount: 0,
			IsActive:    true,
		},
	}
	service.shortUrlRepo.Put(shortUrl2.ShortUrl.ID, ShortUrlRepoValue{ShortUrl: shortUrl2.ShortUrl})

	// Test filtering - should work with both
	filtered := service.filterShortUrls("user123")
	if len(filtered) != 1 {
		t.Errorf("Expected 1 short URL for user123, got %d", len(filtered))
	}

	filtered = service.filterShortUrls("")
	if len(filtered) != 2 {
		t.Errorf("Expected 2 short URLs for empty user, got %d", len(filtered))
	}

	filtered = service.filterShortUrls("nonexistent")
	if len(filtered) != 0 {
		t.Errorf("Expected 0 short URLs for nonexistent user, got %d", len(filtered))
	}
}
