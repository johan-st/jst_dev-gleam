package ntfy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy/api"
	tracing "jst_dev/server/phos/api"
)

// Ntfy stores per-account preferences and publishes notifications to ntfy.sh.
type Ntfy struct {
	nc     *nats.Conn
	l      *jst_log.Logger
	topics jetstream.KeyValue

	// ntfy.sh configuration
	ntfyServer string
	ntfyToken  string
	httpClient *http.Client
}

// DefaultNtfyServer is the hosted ntfy service.
const DefaultNtfyServer = "https://ntfy.sh"

// Notification preserves the original type for existing senders.
type Notification = api.Notification

// Priority preserves the original type for existing senders.
type Priority = api.Priority

const (
	SubjectNotification = api.SubjectNotification
	PriorityLow         = api.PriorityLow
	PriorityNormal      = api.PriorityNormal
	PriorityHigh        = api.PriorityHigh
	PriorityUrgent      = api.PriorityUrgent
)

// New connects the notification service to ntfy.sh.
func New(ctx context.Context, nc *nats.Conn, l *jst_log.Logger) (Ntfy, error) {
	return NewWithConfig(ctx, nc, l, DefaultNtfyServer, "")
}

// NewWithConfig opens the shared preference store and configures the publisher.
func NewWithConfig(ctx context.Context, nc *nats.Conn, l *jst_log.Logger, ntfyServer, ntfyToken string) (Ntfy, error) {
	if l == nil {
		return Ntfy{}, fmt.Errorf("logger is required")
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return Ntfy{}, fmt.Errorf("notification jetstream: %w", err)
	}
	topics, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:      "ntfy",
		MaxBytes:    8 << 20,
		Description: "Private notification preferences by user ID",
		Storage:     jetstream.FileStorage,
		History:     1,
	})
	if err != nil {
		return Ntfy{}, fmt.Errorf("notification preferences: %w", err)
	}

	// Create HTTP client with timeout
	httpClient := &http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	l.Debug("ntfy server: %s", ntfyServer)
	l.Debug("ntfy token configured: %t", ntfyToken != "")
	l.Debug("http client timeout: %s", httpClient.Timeout)
	return Ntfy{
		nc:         nc,
		l:          l,
		topics:     topics,
		ntfyServer: ntfyServer,
		ntfyToken:  ntfyToken,
		httpClient: httpClient,
	}, nil
}

// Run implements the service.Service interface
// The service runs until the context is cancelled, then performs cleanup
func (n *Ntfy) Run(ctx context.Context) error {
	svcMetadata := map[string]string{}
	svcMetadata["location"] = "unknown"
	svcMetadata["environment"] = "development"

	ntfySvc, err := micro.AddService(n.nc, micro.Config{
		Name:        "ntfy",
		Version:     "1.0.0",
		Description: "ntfy.sh notification service",
		Metadata:    svcMetadata,
	})
	if err != nil {
		return fmt.Errorf("add service: %w", err)
	}

	defer func() {
		if err := ntfySvc.Stop(); err != nil {
			n.l.Error("failed to stop ntfy service: %v", err)
		}
	}()
	if err = ntfySvc.AddEndpoint("preferences", tracing.Handler(ctx, micro.ContextHandler(ctx, n.handlePreferences)), micro.WithEndpointSubject(api.SubjectPreferences)); err != nil {
		return fmt.Errorf("add notification preferences endpoint: %w", err)
	}
	if err = ntfySvc.AddEndpoint("notify_user", tracing.Handler(ctx, micro.ContextHandler(ctx, n.handleNotification)), micro.WithEndpointSubject(api.SubjectUserNotification)); err != nil {
		return fmt.Errorf("add personal notification endpoint: %w", err)
	}
	if err = ntfySvc.AddEndpoint("send_notification", tracing.Handler(ctx, micro.ContextHandler(ctx, n.handleNotification)), micro.WithEndpointSubject(SubjectNotification)); err != nil {
		return fmt.Errorf("add notification endpoint: %w", err)
	}

	n.l.Info("ntfy service started")

	<-ctx.Done()
	return nil
}

// Name returns the service name for identification
func (n *Ntfy) Name() string {
	return "ntfy"
}

// Game events are one-way publishes. Interactive sends also need a reply.
func (n *Ntfy) handleNotification(ctx context.Context, req micro.Request) {
	fail := func(code, message string) {
		if req.Reply() != "" {
			_ = req.Error(code, message, nil)
		}
	}
	var notification Notification
	if err := json.Unmarshal(req.Data(), &notification); err != nil {
		fail("400", "invalid notification")
		return
	}
	if err := n.validateNotification(&notification); err != nil {
		fail("400", err.Error())
		return
	}
	if req.Subject() == api.SubjectUserNotification && notification.NtfyTopic != "" {
		fail("400", "personal notifications require the saved topic")
		return
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	topic := notification.NtfyTopic
	if topic == "" {
		prefs, err := n.lookup(ctx, notification.UserID)
		if errors.Is(err, jetstream.ErrKeyNotFound) || (err == nil && !prefs.Enabled) {
			fail("409", "notifications are disabled")
			return
		}
		if err != nil {
			n.l.Error("failed to get notification preferences: %v", err)
			fail("500", "notification preferences unavailable")
			return
		}
		topic = prefs.Topic
	}
	if !validTopic(topic) {
		fail("400", "invalid ntfy topic")
		return
	}
	if err := n.sendNtfyNotification(ctx, notification, topic); err != nil {
		n.l.Error("notification %s failed: %v", notification.ID, err)
		fail("502", "failed to publish notification")
		return
	}
	if req.Reply() != "" {
		if err := req.Respond([]byte("success")); err != nil {
			n.l.Error("failed to send success response: %v", err)
		}
	}
}

// Send notification via ntfy.sh
func (n *Ntfy) sendNtfyNotification(ctx context.Context, notification Notification, topic string) error {
	// Build ntfy.sh request
	url := fmt.Sprintf("%s/%s", n.ntfyServer, topic)

	// Create request body
	body := bytes.NewBufferString(notification.Message)

	// Create HTTP request
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return errors.New("failed to create ntfy request")
	}

	// Set headers
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Title", notification.Title)
	req.Header.Set("Priority", n.mapPriorityToNtfy(notification.Priority))
	req.Header.Set("Tags", notification.Category)

	if notification.Click != "" {
		req.Header.Set("Click", notification.Click)
	}
	// Never use the site's publishing privileges for a user-selected topic.
	if notification.NtfyTopic != "" && n.ntfyToken != "" {
		req.Header.Set("Authorization", "Bearer "+n.ntfyToken)
	}

	// Add custom headers for additional data
	if notification.Data != nil {
		if dataJSON, err := json.Marshal(notification.Data); err == nil {
			req.Header.Set("X-Data", string(dataJSON))
		}
	}

	// Send request
	resp, err := n.httpClient.Do(req)
	if err != nil {
		// Transport errors can include the full URL, which contains the topic.
		return errors.New("ntfy request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy request failed with status %d", resp.StatusCode)
	}

	return nil
}

// Map our priority levels to ntfy.sh priority levels
func (n *Ntfy) mapPriorityToNtfy(priority Priority) string {
	switch priority {
	case PriorityLow:
		return "1"
	case PriorityNormal:
		return "3"
	case PriorityHigh:
		return "4"
	case PriorityUrgent:
		return "5"
	default:
		return "3"
	}
}

// Validate notification fields
func (n *Ntfy) validateNotification(notification *Notification) error {
	if notification.ID == "" {
		return fmt.Errorf("notification ID is required")
	}
	if notification.UserID == "" {
		return fmt.Errorf("user ID is required")
	}
	if notification.Title == "" {
		return fmt.Errorf("title is required")
	}
	if notification.Message == "" {
		return fmt.Errorf("message is required")
	}
	if notification.Category == "" {
		return fmt.Errorf("category is required")
	}
	return nil
}
