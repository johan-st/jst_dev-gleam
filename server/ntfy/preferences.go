package ntfy

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/nats-io/nats.go/micro"

	tracing "jst_dev/server/phos/api"
	"jst_dev/server/who/api"
)

// Resolve only at delivery time. Missing preferences and deleted accounts
// suppress delivery without creating a topic or changing the account.
func (n *Ntfy) lookup(ctx context.Context, userID string) (api.NotificationPreferences, error) {
	var prefs api.NotificationPreferences
	data, err := json.Marshal(api.NotificationRequest{UserID: userID, LookupOnly: true})
	if err != nil {
		return prefs, err
	}
	msg, err := tracing.RequestWithContext(ctx, n.nc, api.Subj.UserGroup+"."+api.Subj.UserNotifications, data)
	if err != nil {
		return prefs, err
	}
	switch msg.Header.Get(micro.ErrorCodeHeader) {
	case "404":
		return prefs, nil
	case "":
		err = json.Unmarshal(msg.Data, &prefs)
		return prefs, err
	default:
		return prefs, errors.New("Who preference lookup failed")
	}
}
