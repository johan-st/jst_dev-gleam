package who

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	ntfy "jst_dev/server/ntfy/api"
	"jst_dev/server/who/api"
)

func (w *Who) handleNotifications(ctx context.Context, req micro.Request) {
	var input api.NotificationRequest
	if json.Unmarshal(req.Data(), &input) != nil || input.UserID == "" || (input.LookupOnly && input.Set != nil) {
		_ = req.Error("400", "invalid preferences request", nil)
		return
	}
	if input.Set != nil && !ntfy.ValidTopic(input.Set.Topic) {
		_ = req.Error("400", "invalid ntfy topic", nil)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	prefs, err := w.notifications(ctx, input)
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound):
		_ = req.Error("404", "account not found", nil)
	case errors.Is(err, jetstream.ErrKeyExists):
		_ = req.Error("409", "preferences changed", nil)
	case err != nil:
		_ = req.Error("500", "notification preferences unavailable", nil)
	default:
		if err := req.RespondJSON(prefs); err != nil {
			w.l.Error("failed to reply with notification preferences: %v", err)
		}
	}
}

// Fence browser edits on the preference revision and broker writes on the
// account revision. Retry unrelated profile changes using the latest account.
func (w *Who) notifications(ctx context.Context, input api.NotificationRequest) (api.NotificationPreferences, error) {
	var zero api.NotificationPreferences
	for range 3 {
		user, err := w.userRepo.get(ctx, input.UserID)
		if err != nil {
			return zero, err
		}
		if user.ID != input.UserID {
			return zero, jetstream.ErrKeyNotFound
		}
		var next api.NotificationPreferences
		if input.Set == nil {
			if user.Notifications != nil {
				return *user.Notifications, nil
			}
			if input.LookupOnly {
				return zero, nil
			}
			next = api.NotificationPreferences{Topic: "jst-" + uuid.NewString(), Revision: 1}
		} else {
			if user.Notifications == nil || input.Set.Revision != user.Notifications.Revision {
				return zero, jetstream.ErrKeyExists
			}
			next = *input.Set
			next.Revision++
		}
		user.Notifications = &next
		err = w.userRepo.put(ctx, user.ID, user)
		if errors.Is(err, jetstream.ErrKeyExists) {
			continue
		}
		if err != nil {
			return zero, err
		}
		return next, nil
	}
	return zero, jetstream.ErrKeyExists
}
