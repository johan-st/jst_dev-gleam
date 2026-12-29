// Package api defines the internal NATS contract for the notification service.
package api

import "time"

const (
	SubjectNotification = "ntfy.notification"
	SubjectPreferences  = "ntfy.user.preferences"
	// Older workers on ntfy.notification guess a public topic from the user ID.
	// Keep personal sends away from them during a rolling update.
	SubjectUserNotification = "ntfy.user.notification"
)

// Preferences holds one account's ntfy.sh destination and opt-in.
type Preferences struct {
	Revision uint64 `json:"revision"`
	Topic    string `json:"topic"`
	Enabled  bool   `json:"enabled"`
}

// PreferencesRequest reads the account's preferences unless Set is supplied.
type PreferencesRequest struct {
	UserID string       `json:"user_id"`
	Set    *Preferences `json:"set,omitempty"`
}

// Notification targets a user by ID. Only site-owned destinations specify
// NtfyTopic explicitly. Clients must never supply a destination for a send.
type Notification struct {
	ID        string         `json:"id"`
	UserID    string         `json:"user_id"`
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	Category  string         `json:"category"`
	Priority  Priority       `json:"priority"`
	Click     string         `json:"click,omitempty"`
	NtfyTopic string         `json:"ntfy_topic,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// Priority controls the urgency of an ntfy notification.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityNormal Priority = "normal"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)
