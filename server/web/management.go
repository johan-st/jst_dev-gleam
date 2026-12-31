package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	whoAPI "jst_dev/server/who/api"
)

// The private Lustre model contains only the rows this viewer may read.
// Only the data and live endpoints can return directory rows.
type managementPage struct {
	Subject, Tab, Notice, Problem, Link           string
	IssuedInvitationID                            string `json:",omitempty"`
	Revision                                      string
	CanManage, CanInvite, CanDefine               bool
	CanAssign, CanRevoke, CanDelete, CanReadRoles bool
	Services                                      []access.Service
	PeopleCount, InviteCount, RoleCount           int
	Available, Catalog, Delegations               []string
	People                                        []personRow
	Invites                                       []inviteRow
	Roles                                         []roleRow
	Holders                                       []holderRow
}

type personRow struct {
	ID, Username, Email, Role     string
	FirstName, LastName, Birthday string
	InvitationID                  string `json:",omitempty"`
	Admin, Inactive, Individual   bool
}

type inviteRow struct{ ID, InvitationID, Email, Role, Expires string }

type roleRow struct {
	Name                string
	Act, Delegate, Wide []string
	Custom              bool
}

type holderRow struct {
	Name                string
	Act, Delegate, Wide []string
}

// The site router owns all document URLs, including /admin/users and /join.
func (m Management) routes(mux *http.ServeMux, nc *nats.Conn) {
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /admin/users/live", m.live(nc, func(r *http.Request) (any, error) {
		p := managementPage{Subject: userIDFromRequest(r), Tab: r.URL.Query().Get("tab")}
		err := m.directory(r, &p)
		return p, err
	}))
	mux.HandleFunc("GET /admin/users/data", m.serve)
	mux.Handle("POST /admin/users/data", protect.Handler(http.HandlerFunc(m.serve)))
	mux.Handle("POST /join/accept", protect.Handler(http.HandlerFunc(m.serve)))
}

func accessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rights.ErrDenied):
		http.Error(w, "Access denied.", http.StatusForbidden)
	case errors.Is(err, rights.ErrInvalid), errors.Is(err, rights.ErrConflict), errors.Is(err, rights.ErrInvite):
		http.Error(w, "Access has changed. Reload and try again.", http.StatusConflict)
	default:
		http.Error(w, "Access is temporarily unavailable.", http.StatusServiceUnavailable)
	}
}

func writeAccess(w http.ResponseWriter, status int, p managementPage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}

func privateAccess(w http.ResponseWriter) {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Del("Access-Control-Allow-Credentials")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; script-src 'self'; style-src 'self'; frame-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (m Management) serve(w http.ResponseWriter, r *http.Request) {
	privateAccess(w)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid form.", 400)
			return
		}
	}
	if r.URL.Path == "/join/accept" {
		m.join(ctx, w, r)
		return
	}
	actor := userIDFromRequest(r)
	if actor == "" {
		http.Error(w, "Sign in to manage access.", 401)
		return
	}
	if m.Grants == nil || m.Users == nil {
		accessError(w, rights.ErrDenied)
		return
	}
	r = r.WithContext(ctx)
	p := managementPage{Subject: actor, Tab: r.URL.Query().Get("tab")}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		token, err := m.change(ctx, actor, r)
		switch {
		case errors.Is(err, rights.ErrConflict):
			status, p.Problem = 409, "Access changed while you were editing. Review the current settings and try again."
		case errors.Is(err, rights.ErrInvitationID):
			status, p.Problem = 400, "Enter an invitation ID of 1 to 64 printable characters."
		case errors.Is(err, rights.ErrInvitationIDTaken):
			status, p.Problem = 400, "This invitation ID is already in use. Choose another ID."
		case errors.Is(err, rights.ErrInvalid):
			status, p.Problem = 400, "Check the name and permissions. Duplicate entries and changes to roles in use are blocked."
		case err != nil:
			accessError(w, err)
			return
		case token != "":
			p.Link = "/join#" + token
			p.IssuedInvitationID = strings.TrimSpace(r.PostForm.Get("invitation_id"))
			p.Tab = "invites"
		default:
			p.Notice = "Changes saved."
		}
	}
	if err := m.directory(r, &p); err != nil {
		accessError(w, err)
		return
	}
	writeAccess(w, status, p)
}

func (m Management) checkDirectory(r *http.Request, p *managementPage, actions []string) error {
	p.CanManage = slices.Contains(actions, rights.UserRead)
	p.CanAssign = slices.Contains(actions, rights.ManageUsers)
	p.CanRevoke = slices.Contains(actions, rights.RevokeInvite)
	p.CanDefine = slices.Contains(actions, rights.ManageRoles)
	p.CanDelete = slices.Contains(actions, rights.RoleDelete)
	p.CanInvite = slices.Contains(actions, rights.Invite)
	p.CanReadRoles = slices.Contains(actions, rights.RoleRead)
	allowed := false
	for _, action := range []string{rights.UserRead, rights.ManageUsers, rights.Invite, rights.RevokeInvite, rights.RoleRead, rights.ManageRoles, rights.RoleDelete} {
		if slices.Contains(actions, action) {
			if err := m.authorize(r, []string{strings.SplitN(action, ".", 2)[0]}, []byte(r.URL.RequestURI()), action); err != nil {
				return err
			}
			allowed = true
		}
	}
	if !allowed {
		return rights.ErrDenied
	}
	p.Tab = safeTab(p.Tab)
	if p.Tab == "people" && !p.CanManage {
		p.Tab = "invites"
	}
	if p.Tab == "invites" && !p.CanRevoke && !p.CanInvite {
		p.Tab = "roles"
	}
	return nil
}

// Populate all authorized tabs from one Scion revision. Verify the operation
// grant on every refresh, including those triggered by NATS.
func (m Management) directory(r *http.Request, p *managementPage) error {
	ctx := r.Context()
	d, err := m.Grants.ActionDirectory(ctx, p.Subject)
	if err != nil {
		return err
	}
	if err := m.checkDirectory(r, p, d.Actions); err != nil {
		return err
	}
	p.Revision = strconv.FormatUint(d.Revision, 10)
	p.RoleCount, p.InviteCount = len(d.Roles), len(d.Invitations)
	p.Catalog = access.Catalog()
	p.Services = access.Services()
	p.Delegations = d.Delegations
	p.Holders = append(p.Holders, holderRow{Act: d.Actions, Delegate: d.Delegations, Wide: d.Wide})
	if len(d.GameGuests) > 0 {
		p.Holders = append(p.Holders, holderRow{Name: "Guest game sessions", Act: d.GameGuests})
	}
	if len(d.ChatGuests) > 0 {
		p.Holders = append(p.Holders, holderRow{Name: "Guest chat sessions", Act: d.ChatGuests})
	}
	for _, name := range slices.Sorted(maps.Keys(d.Roles)) {
		role := d.Roles[name]
		if grantable(role, d.Delegations) {
			p.Available = append(p.Available, name)
		}
		p.Roles = append(p.Roles, roleRow{name, role.Act, role.Delegate, role.Wide, d.Custom[name]})
	}
	if p.CanManage {
		accounts, err := m.Users.Accounts(ctx)
		if err != nil {
			return err
		}
		p.PeopleCount = len(accounts)
		for _, u := range accounts {
			name, assigned := d.Members[u.ID]
			p.People = append(p.People, personRow{
				ID: u.ID, Username: u.Username, Email: u.Email, Role: name, InvitationID: d.InvitationIDs[u.ID],
				FirstName: u.FirstName, LastName: u.LastName, Birthday: u.Birthday,
				Admin: u.ID == d.Admin, Inactive: d.Inactive[u.ID], Individual: assigned && name == "" && u.ID != d.Admin,
			})
			grants := d.Effective[u.ID]
			if len(grants.Act)+len(grants.Delegate) > 0 {
				p.Holders = append(p.Holders, holderRow{u.Username, grants.Act, grants.Delegate, grants.Wide})
			}
		}
	}
	if p.CanRevoke || p.CanInvite {
		for _, id := range slices.Sorted(maps.Keys(d.Invitations)) {
			i := d.Invitations[id]
			p.Invites = append(p.Invites, inviteRow{
				ID: id, InvitationID: i.Reference, Email: i.Email, Role: i.Role,
				Expires: time.Unix(i.Expires, 0).UTC().Format("2 Jan, 15:04 UTC"),
			})
		}
	}
	return ctx.Err()
}

// Share only invalidation signals. Each stream still reads its own Scion-filtered directory.
type directoryChanges struct {
	mu        sync.Mutex
	listeners map[chan struct{}]struct{}
	subs      []*nats.Subscription
}

func (d *directoryChanges) notify(*nats.Msg) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for ch := range d.listeners {
		select {
		case ch <- struct{}{}:
		default: // A pending refresh already covers this change.
		}
	}
}

// stop releases the broker subscriptions with the last listener, under d.mu.
func (d *directoryChanges) stop() {
	for _, sub := range d.subs {
		_ = sub.Unsubscribe()
	}
	d.subs = nil
}

func (d *directoryChanges) listen(nc *nats.Conn) (<-chan struct{}, func(), error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.listeners) == 0 {
		js, err := nc.JetStream()
		if err != nil {
			return nil, nil, err
		}
		d.listeners = make(map[chan struct{}]struct{})
		// A Core subscription to $KV sees attempted writes before the CAS
		// commits. Only committed changes are safe to use as refresh signals.
		for _, source := range []struct{ bucket, key string }{{"jst_access", "authority"}, {"who_users", "*"}} {
			sub, err := js.Subscribe("$KV."+source.bucket+"."+source.key, d.notify,
				nats.BindStream("KV_"+source.bucket), nats.OrderedConsumer(), nats.DeliverNew(), nats.HeadersOnly())
			if err != nil {
				d.stop()
				return nil, nil, err
			}
			d.subs = append(d.subs, sub)
		}
	}
	ch := make(chan struct{}, 1)
	d.listeners[ch] = struct{}{}
	ch <- struct{}{} // Open with a fresh snapshot after subscribing.
	return ch, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.listeners, ch)
		if len(d.listeners) == 0 {
			d.stop()
		}
	}, nil
}

// The site socket is public. This private stream sends only the same filtered
// view as a normal directory read. KV messages are invalidations, never data.
func (m Management) live(nc *nats.Conn, snapshot func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateAccess(w)
		actor := userIDFromRequest(r)
		expiry, ok := r.Context().Value(sessionExpiryKey{}).(int64)
		if actor == "" || !ok {
			http.Error(w, "Sign in required.", http.StatusUnauthorized)
			return
		}
		if m.Users == nil || m.Grants == nil || m.changes == nil {
			accessError(w, rights.ErrDenied)
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), time.Unix(expiry, 0))
		defer cancel()
		reconnects := nc.Stats().Reconnects
		changed, leave, err := m.changes.listen(nc)
		if err != nil {
			accessError(w, err)
			return
		}
		defer leave()
		var previous []byte
		keepalive := time.NewTicker(25 * time.Second)
		defer keepalive.Stop()
		ctl := http.NewResponseController(w)
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			select {
			case <-ctx.Done():
				return
			case <-keepalive.C:
				if !nc.IsConnected() || nc.Stats().Reconnects != reconnects {
					return // Reopen with a fresh snapshot after a broker gap.
				}
				if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
					return
				}
			case <-changed:
				read, stop := context.WithTimeout(ctx, 8*time.Second)
				p, err := snapshot(r.WithContext(read))
				stop()
				if err != nil && previous == nil {
					accessError(w, err)
					return
				}
				if errors.Is(err, rights.ErrDenied) {
					_, _ = io.WriteString(w, "event: denied\ndata: denied\n\n")
					return
				}
				if err != nil || ctx.Err() != nil {
					return
				}
				data, err := json.Marshal(p)
				if err != nil {
					return
				}
				if bytes.Equal(data, previous) {
					continue
				}
				previous = data
				if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
					return
				}
			}
			if err := ctl.Flush(); err != nil {
				return
			}
		}
	}
}

func safeTab(value string) string {
	if value == "roles" || value == "invites" || value == "actions" {
		return value
	}
	return "people"
}

func grantable(role rights.Role, permissions []string) bool {
	for _, set := range [][]string{role.Act, role.Delegate} {
		for _, p := range set {
			if !slices.Contains(permissions, p) {
				return false
			}
		}
	}
	return true
}

func (m Management) change(ctx context.Context, actor string, r *http.Request) (string, error) {
	f := r.PostForm
	revision, err := strconv.ParseUint(f.Get("revision"), 10, 64)
	if err != nil {
		return "", rights.ErrInvalid
	}
	role := f.Get("role")
	// An operation grant gates the HTTP request. Scion still checks actual
	// delegation, revocation and ownership in the CAS transaction.
	check := func(action string) error {
		resource := []string{strings.SplitN(action, ".", 2)[0]}
		switch action {
		case rights.ManageUsers, rights.RevokeInvite:
			resource = append(resource, f.Get("id"))
		case rights.RoleDelete:
			resource = append(resource, role)
		}
		return m.authorize(r, resource, []byte(f.Encode()), action)
	}
	switch f.Get("op") {
	case "assign":
		if err := check(rights.ManageUsers); err != nil {
			return "", err
		}
		id := f.Get("id")
		if !m.Users.Active(ctx, id) {
			return "", rights.ErrInvalid
		}
		return "", m.Grants.Assign(ctx, actor, revision, id, role)
	case "role":
		if err := check(rights.ManageRoles); err != nil {
			return "", err
		}
		return "", m.Grants.AddRole(ctx, actor, revision, rights.Role{Name: role, Act: f["act"], Delegate: f["delegate"], Wide: f["wide"]})
	case "remove":
		if err := check(rights.RoleDelete); err != nil {
			return "", err
		}
		return "", m.Grants.RemoveRole(ctx, actor, revision, role)
	case "invite":
		if err := check(rights.Invite); err != nil {
			return "", err
		}
		return m.Grants.Invite(ctx, actor, revision, f.Get("invitation_id"), role)
	case "cancel":
		err := check(rights.RevokeInvite)
		if err != nil {
			return "", err
		}
		return "", m.Grants.Cancel(ctx, actor, revision, f.Get("id"))
	}
	return "", rights.ErrInvalid
}

func (m Management) join(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	p := managementPage{Tab: "join"}
	status := http.StatusOK
	f := r.PostForm
	email := strings.ToLower(strings.TrimSpace(f.Get("email")))
	err := m.Grants.Accept(ctx, f.Get("token"), email, func(id, issuer string) (func() error, error) {
		if !m.Users.Active(ctx, issuer) {
			return nil, rights.ErrInvite
		}
		return m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{
			Username: f.Get("username"), Email: email, Password: f.Get("password"),
			FirstName: f.Get("first_name"), LastName: f.Get("last_name"), Birthday: f.Get("birthday"),
		})
	})
	switch {
	case err == nil:
		p.Notice = "Account created. You can now sign in."
	case errors.Is(err, whoAPI.ErrRegistration):
		status, p.Problem = 400, "Check your details. Your username and any email address you enter must be available. Reopen your invitation to try again."
	case errors.Is(err, rights.ErrConflict):
		status, p.Problem = 409, "Access changed. Reopen your invitation and try again."
	case errors.Is(err, rights.ErrInvite):
		status, p.Problem = 400, "This link is invalid, expired or already used. If you received an invitation for a specific email address, use that address."
	default:
		accessError(w, err)
		return
	}
	writeAccess(w, status, p)
}
