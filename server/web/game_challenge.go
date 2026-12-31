package web

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/ntfy"
	tracing "jst_dev/server/phos/api"
)

func (b gameBoundary) hostKey(r *http.Request, account string) string {
	if account != "" {
		return b.memberKey(account)
	}
	return resolveVisitor(r).guest
}

// Announce only a committed public challenge. Admission still requires a
// signed-in player and the service checks the seat on the winning append.
func (b gameBoundary) challenge(r *http.Request, req api.Request) bool {
	token := linkToken(b.hostKey(r, req.UserID), req.ID, "join")
	alert := ntfy.Notification{
		ID: "challenge-" + req.ID, UserID: guestNotificationID, Title: "Hnefatafl challenge",
		Message: "Sign in to take the open seat.", Category: "jst.dev", NtfyTopic: "jst",
		Click: siteLink("/games/hnefatafl/" + req.ID + "#challenge=" + token), CreatedAt: time.Now(),
	}
	data, err := json.Marshal(alert)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	reply, err := tracing.Request(ctx, b.nc, ntfy.SubjectNotification, data, 3*time.Second)
	return err == nil && reply.Header.Get(micro.ErrorHeader) == ""
}
