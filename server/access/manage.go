package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"jst_dev/server/access/api"
)

type invite struct {
	api.Invitation
	Digest [32]byte
	Grant  string
}

// Directory lists grants and active invitations without credentials or link secrets.
func (s *Store) Directory(ctx context.Context, actor string) (api.Directory, error) {
	var d api.Directory
	t, err := s.read(ctx)
	if err != nil {
		return d, err
	}
	d.Actions = t.actions(ctx, actor)
	manage := slices.Contains(d.Actions, api.ManageUsers)
	if !manage && !slices.Contains(d.Actions, api.Invite) && !slices.Contains(d.Actions, api.ManageRoles) {
		return d, api.ErrDenied
	}
	d.Revision, d.Roles = t.Revision, t.Roles
	d.Members = map[string]string{}
	d.Custom = map[string]bool{}
	d.Inactive = map[string]bool{}
	builtins := presets()
	for name := range t.Roles {
		d.Custom[name] = builtins[name].Name == ""
	}
	if manage {
		for id, m := range t.Members {
			if m.Grant == initialGrant {
				d.Admin = id
			}
			d.Members[id] = m.Role
			role := t.Roles[m.Role]
			if len(role.Act) > 0 {
				d.Inactive[id] = !t.can(ctx, id, role.Act[0])
			} else if len(role.Delegate) > 0 {
				d.Inactive[id] = !t.mayGrant(ctx, id, role)
			}
		}
	}
	d.Invitations = map[string]api.Invitation{}
	for id, i := range t.Invites {
		if (manage || i.Issuer == actor) && t.active(i) {
			d.Invitations[id] = i.Invitation
		}
	}
	for _, p := range Catalog() {
		if t.mayGrant(ctx, actor, api.Role{Act: []string{p}}) {
			d.Delegations = append(d.Delegations, p)
		}
	}
	return d, nil
}

func (s *Store) begin(ctx context.Context, actor, action string, revision uint64) (*transaction, error) {
	t, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	if !t.can(ctx, actor, action) {
		return nil, api.ErrDenied
	}
	if t.Revision != revision {
		return nil, api.ErrConflict
	}
	for id, i := range t.Invites {
		if !t.active(i) {
			delete(t.Invites, id)
		}
	}
	return t, nil
}

// Assign replaces one role, or revokes the grant when name is empty.
// The host verifies that the target ID belongs to an existing Who account.
func (s *Store) Assign(ctx context.Context, actor string, revision uint64, id, name string) error {
	t, err := s.begin(ctx, actor, api.ManageUsers, revision)
	if err != nil {
		return err
	}
	if err = t.assign(ctx, actor, id, name); err != nil {
		return err
	}
	return t.commit(ctx)
}

var roleName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9 _-]{0,39}$")

// AddRole records a reusable permission set, never a live reference that can
// silently expand an existing assignment or an outstanding invitation.
func (s *Store) AddRole(ctx context.Context, actor string, revision uint64, r api.Role) error {
	t, err := s.begin(ctx, actor, api.ManageRoles, revision)
	if err != nil {
		return err
	}
	r.Name = strings.TrimSpace(r.Name)
	if !roleName.MatchString(r.Name) || len(r.Act)+len(r.Delegate) == 0 {
		return api.ErrInvalid
	}
	for n := range t.Roles {
		if strings.EqualFold(r.Name, n) {
			return api.ErrInvalid
		}
	}
	for _, set := range [][]string{r.Act, r.Delegate} {
		slices.Sort(set)
		for i, p := range set {
			if !slices.Contains(Catalog(), p) || i > 0 && set[i-1] == p {
				return api.ErrInvalid
			}
		}
	}
	if !t.mayGrant(ctx, actor, r) {
		return api.ErrDenied
	}
	t.Roles[r.Name] = r
	return t.commit(ctx)
}

// RemoveRole deletes only unused custom templates.
func (s *Store) RemoveRole(ctx context.Context, actor string, revision uint64, name string) error {
	t, err := s.begin(ctx, actor, api.ManageRoles, revision)
	if err != nil {
		return err
	}
	r, ok := t.Roles[name]
	if !ok || presets()[name].Name != "" {
		return api.ErrInvalid
	}
	if !t.mayGrant(ctx, actor, r) {
		return api.ErrDenied
	}
	for _, m := range t.Members {
		if m.Role == name {
			return api.ErrInvalid
		}
	}
	for _, i := range t.Invites {
		if i.Role == name {
			return api.ErrInvalid
		}
	}
	delete(t.Roles, name)
	return t.commit(ctx)
}

func (t *transaction) active(i invite) bool {
	return i.Expires > int64(t.at.Latest) && i.Grant != "" && i.Grant == t.Members[i.Issuer].Grant
}

// Invite returns the only copy of a one-use, email-bound bearer secret.
func (s *Store) Invite(ctx context.Context, actor string, revision uint64, email, name string) (string, error) {
	t, err := s.begin(ctx, actor, api.Invite, revision)
	if err != nil {
		return "", err
	}
	role, ok := t.Roles[name]
	email = strings.ToLower(strings.TrimSpace(email))
	addr, err := mail.ParseAddress(email)
	if err != nil || len(email) > 254 || addr.Address != email || !ok {
		return "", api.ErrInvalid
	}
	if !t.mayGrant(ctx, actor, role) {
		return "", api.ErrDenied
	}
	for _, i := range t.Invites {
		if i.Email == email {
			return "", api.ErrInvalid
		}
	}
	id, token := uuid.NewString(), rand.Text()
	t.Invites[id] = invite{
		Invitation: api.Invitation{ID: id, Email: email, Role: name, Issuer: actor, Expires: int64(t.at.Latest) + int64(24*time.Hour/time.Second)},
		Digest:     sha256.Sum256([]byte(token)), Grant: t.Members[actor].Grant,
	}
	if err = t.commit(ctx); err != nil {
		return "", err
	}
	return token, nil
}

// Cancel invalidates an invitation without creating an account.
func (s *Store) Cancel(ctx context.Context, actor string, revision uint64, id string) error {
	t, err := s.read(ctx)
	if err != nil {
		return err
	}
	if !t.can(ctx, actor, api.ManageUsers) && !(t.Invites[id].Issuer == actor && t.can(ctx, actor, api.Invite)) {
		return api.ErrDenied
	}
	if revision != t.Revision {
		return api.ErrConflict
	}
	if _, ok := t.Invites[id]; !ok {
		return api.ErrInvite
	}
	delete(t.Invites, id)
	return t.commit(ctx)
}

// Accept authorizes the invitation again at redemption. Prepare may hash a
// password but must not persist it. Only the CAS winner can create the new ID.
func (s *Store) Accept(ctx context.Context, token, email string, prepare func(id, issuer string) (save func() error, err error)) error {
	t, err := s.read(ctx)
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(token))
	for key, i := range t.Invites {
		if subtle.ConstantTimeCompare(digest[:], i.Digest[:]) != 1 {
			continue
		}
		if email != i.Email || !t.active(i) || !t.can(ctx, i.Issuer, api.Invite) {
			return api.ErrInvite
		}
		id := uuid.NewString()
		if err = t.assign(ctx, i.Issuer, id, i.Role); err != nil {
			return api.ErrInvite
		}
		save, err := prepare(id, i.Issuer)
		if err != nil {
			return err
		}
		at, err := t.clock()
		if err != nil || int64(at.Latest) >= i.Expires {
			return api.ErrInvite
		}
		delete(t.Invites, key)
		if err = t.commit(ctx); err != nil {
			return err
		}
		if err = save(); err != nil {
			// The account and Scion live in separate buckets. Don't reuse a
			// consumed link after an ambiguous Who write. Withdraw only this
			// grant, leaving unrelated or subsequently changed roles alone.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			current, readErr := s.read(cleanup)
			if readErr != nil {
				return errors.Join(err, readErr)
			}
			if current.Members[id] != t.Members[id] {
				return err
			}
			if revokeErr := current.assign(cleanup, i.Issuer, id, ""); revokeErr != nil {
				return errors.Join(err, revokeErr)
			}
			return errors.Join(err, current.commit(cleanup))
		}
		return nil
	}
	return api.ErrInvite
}
