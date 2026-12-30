package web

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	rights "jst_dev/server/access/api"
	ntfy "jst_dev/server/ntfy/api"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/who/api"
)

// Keep personal destinations separate from the public contact form. The
// authenticated account determines both the preference key and test recipient.
func handleProfileNotifications(nc *nats.Conn, check authorize) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		userID := userIDFromRequest(r)
		if userID == "" {
			http.Error(w, "sign in required", http.StatusUnauthorized)
			return
		}
		if userID != r.PathValue("id") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPut || r.Method == http.MethodPost {
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "expected same-site JSON", http.StatusForbidden)
				return
			}
		}

		var prefs api.NotificationPreferences
		subject := api.Subj.UserGroup + "." + api.Subj.UserNotifications
		var request any = api.NotificationRequest{UserID: userID}
		switch r.Method {
		case http.MethodPut:
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&prefs); err != nil || decoder.Decode(new(any)) != io.EOF {
				http.Error(w, "invalid preferences", http.StatusBadRequest)
				return
			}
			request = api.NotificationRequest{UserID: userID, Set: &prefs}
		case http.MethodPost:
			subject = ntfy.SubjectUserNotification
			request = ntfy.Notification{
				ID: uuid.NewString(), UserID: userID, Title: "jst.dev",
				Message: "This is a test notification from jst.dev.", Category: "test",
			}
		}

		data, err := json.Marshal(request)
		if err != nil {
			http.Error(w, "invalid notification request", http.StatusInternalServerError)
			return
		}
		if !check.require(w, r, []string{"profile", userID}, data, rights.ProfileRead, rights.ProfileEdit) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		reply, err := tracing.RequestWithContext(ctx, nc, subject, data)
		if err != nil {
			http.Error(w, "notification service unavailable", http.StatusServiceUnavailable)
			return
		}
		if reply.Header.Get(micro.ErrorHeader) != "" {
			switch reply.Header.Get(micro.ErrorCodeHeader) {
			case "400":
				http.Error(w, "invalid ntfy topic", http.StatusBadRequest)
			case "409":
				if r.Method == http.MethodPut {
					http.Error(w, "settings changed", http.StatusConflict)
				} else {
					http.Error(w, "notifications are disabled", http.StatusConflict)
				}
			default:
				http.Error(w, "notification service error", http.StatusBadGateway)
			}
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := json.Unmarshal(reply.Data, &prefs); err != nil {
			http.Error(w, "invalid preferences response", http.StatusBadGateway)
			return
		}
		respJson(w, prefs, http.StatusOK)
	}
}
