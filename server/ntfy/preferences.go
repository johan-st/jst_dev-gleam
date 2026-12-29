package ntfy

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/ntfy/api"
)

var topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validTopic(topic string) bool {
	// ntfy reserves these names for its own routes.
	switch topic {
	case "docs", "static", "file", "app", "metrics", "account", "settings", "signup", "login", "v1":
		return false
	}
	return topicPattern.MatchString(topic)
}

func (n *Ntfy) handlePreferences(ctx context.Context, req micro.Request) {
	var input api.PreferencesRequest
	if err := json.Unmarshal(req.Data(), &input); err != nil || input.UserID == "" {
		_ = req.Error("400", "invalid preferences request", nil)
		return
	}
	if input.Set != nil && !validTopic(input.Set.Topic) {
		_ = req.Error("400", "invalid ntfy topic", nil)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	prefs, err := n.preferences(ctx, input)
	if errors.Is(err, jetstream.ErrKeyExists) {
		_ = req.Error("409", "preferences changed", nil)
		return
	}
	if err != nil {
		n.l.Error("failed to access notification preferences: %v", err)
		_ = req.Error("500", "notification preferences unavailable", nil)
		return
	}
	if err := req.RespondJSON(prefs); err != nil {
		n.l.Error("failed to reply with notification preferences: %v", err)
	}
}

func (n *Ntfy) preferences(ctx context.Context, input api.PreferencesRequest) (api.Preferences, error) {
	if input.Set != nil {
		data, err := json.Marshal(input.Set)
		if err != nil {
			return api.Preferences{}, err
		}
		input.Set.Revision, err = n.topics.Update(ctx, input.UserID, data, input.Set.Revision)
		return *input.Set, err
	}
	prefs, err := n.lookup(ctx, input.UserID)
	if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return prefs, err
	}

	// First profile visit. Create prevents a second tab or worker from
	// replacing a topic the user has already seen or edited.
	prefs = api.Preferences{Topic: "jst-" + uuid.NewString()}
	data, err := json.Marshal(prefs)
	if err != nil {
		return api.Preferences{}, err
	}
	prefs.Revision, err = n.topics.Create(ctx, input.UserID, data)
	if errors.Is(err, jetstream.ErrKeyExists) {
		return n.lookup(ctx, input.UserID)
	}
	return prefs, err
}

// Delivery only reads existing preferences. It never enrolls an account.
func (n *Ntfy) lookup(ctx context.Context, userID string) (api.Preferences, error) {
	entry, err := n.topics.Get(ctx, userID)
	if err != nil {
		return api.Preferences{}, err
	}
	var prefs api.Preferences
	err = json.Unmarshal(entry.Value(), &prefs)
	prefs.Revision = entry.Revision()
	return prefs, err
}
