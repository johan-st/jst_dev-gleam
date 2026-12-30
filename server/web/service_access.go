package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	rights "jst_dev/server/access/api"
	links "jst_dev/server/urlShort/api"
	whoAPI "jst_dev/server/who/api"
)

// A shared browser must not reuse protected data after a change of identity.
func privateDataHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
}

func hasLoginCookie(r *http.Request) bool {
	c, err := r.Cookie(cookieAuth)
	return err == nil && c.Value != ""
}

func inboxStore(nc *nats.Conn) (nats.KeyValue, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue("jst_inbox")
	if errors.Is(err, nats.ErrBucketNotFound) {
		return js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "jst_inbox"})
	}
	return kv, err
}

func acceptingNotifications(nc *nats.Conn) bool {
	kv, err := inboxStore(nc)
	if err != nil {
		return false
	}
	entry, err := kv.Get("contact")
	return errors.Is(err, nats.ErrKeyNotFound) || err == nil && string(entry.Value()) == "resume"
}

func configureInbox(nc *nats.Conn, check authorize) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mode := r.PathValue("mode")
		if mode != "pause" && mode != "resume" {
			http.NotFound(w, r)
			return
		}
		if !check.require(w, r, []string{"notification", "contact"}, []byte(mode), rights.ConfigureNotifications) {
			return
		}
		kv, err := inboxStore(nc)
		if err == nil {
			_, err = kv.Put("contact", []byte(mode))
		}
		if err != nil {
			accessError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// Filter at the sole socket writer, including queued messages. Remember
// visible keys so losing access to an item removes the previous projection.
func (c *rtClient) projectURL(msg *serverMsg) bool {
	if msg.Op != "kv_msg" || msg.Target != "url_short" {
		return true
	}
	var item serverKvMsg
	if json.Unmarshal(msg.Data, &item) != nil {
		return false
	}
	if item.Op == "in_sync" {
		return true
	}
	if item.Op == "put" && c.visibleURL(&item) {
		c.visible[item.Key] = true
		return true
	}
	if !c.visible[item.Key] {
		return false
	}
	delete(c.visible, item.Key)
	item.Op, item.Value = "delete", ""
	data, err := json.Marshal(item)
	msg.Data = data
	return err == nil
}

func (c *rtClient) visibleURL(item *serverKvMsg) bool {
	var link links.ShortUrl
	return c.id != "" && json.Unmarshal([]byte(item.Value), &link) == nil && link.ID == item.Key &&
		c.check(c.request, linkPath(link), []byte(item.Key), rights.URLRead) == nil
}

// Check after subscribing, on committed changes and periodically in case a
// broker reconnect missed a change. A narrower scope can keep every action.
func (c *rtClient) watchSession(before whoAPI.Permissions, wide []string) {
	changed, leave, err := c.srv.changes.listen(c.srv.nc)
	if err != nil {
		c.revoke()
		return
	}
	defer leave()
	validate := func(ctx context.Context) error {
		actions, next, err := c.srv.management.permissions(ctx, c.id)
		if err != nil {
			return err
		}
		if !slices.Equal(actions, before) || !slices.Equal(wide, next) {
			return rights.ErrDenied
		}
		return nil
	}
	protected, stop := streamContext(c.request, validate)
	defer stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-protected.Done():
		case <-changed:
			if validate(protected) == nil {
				continue
			}
		}
		c.revoke()
		return
	}
}

// A separate, explicit target is required to create on another account. Ignore
// ownership fields in the JSON body. Check access before looking up that ID.
func (m Management) createOwner(w http.ResponseWriter, r *http.Request, check authorize, namespace, action string) (string, bool) {
	actor := userIDFromRequest(r)
	target := r.URL.Query().Get("owner")
	if actor == "" && (target != "" || hasLoginCookie(r) || namespace != "url") {
		accessError(w, rights.ErrDenied)
		return "", false
	}
	if target == "" || target == actor {
		return actor, true
	}
	u, err := uuid.Parse(target)
	if err != nil || u.String() != target || u == uuid.Nil {
		http.Error(w, "Choose an existing owner ID.", http.StatusBadRequest)
		return "", false
	}
	if !check.require(w, r, []string{namespace, target}, []byte(target), action) {
		return "", false
	}
	if m.Users == nil || !m.Users.Active(r.Context(), target) {
		http.Error(w, "Choose an existing owner ID.", http.StatusBadRequest)
		return "", false
	}
	return target, true
}
