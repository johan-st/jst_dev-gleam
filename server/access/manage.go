package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"scion/opgrant"

	"github.com/google/uuid"

	"jst_dev/server/access/api"
)

type invite struct {
	api.Invitation
	Digest     [32]byte
	Grant      string
	Individual *api.Role `json:",omitempty"`
}

// Keep a bounded diagnostic history, separate from redeemable invitations.
// No private references, addresses or account IDs survive here.
type retiredInvite struct {
	Digest []byte
	Reason api.InviteFailure
}

func (t *transaction) retire(id string, reason api.InviteFailure) {
	i := t.Invites[id]
	delete(t.Invites, id)
	const limit = 128
	t.RetiredInvites = append(t.RetiredInvites, retiredInvite{i.Digest[:], reason})
	if len(t.RetiredInvites) > limit {
		t.RetiredInvites = t.RetiredInvites[len(t.RetiredInvites)-limit:]
	}
}

// Directory lists grants and active invitations without credentials or link secrets.
func (s *Store) Directory(ctx context.Context, actor string) (api.Directory, error) {
	return s.directory(ctx, actor, false)
}

// ActionDirectory evaluates the viewer and, for user managers, each assigned
// subject against the same snapshot. A role template alone is not proof.
func (s *Store) ActionDirectory(ctx context.Context, actor string) (api.Directory, error) {
	return s.directory(ctx, actor, true)
}

func (s *Store) directory(ctx context.Context, actor string, actions bool) (api.Directory, error) {
	var d api.Directory
	t, err := s.read(ctx)
	if err != nil {
		return d, err
	}
	d.Actions = t.actions(ctx, actor)
	manage := slices.Contains(d.Actions, api.UserRead)
	revoke := slices.Contains(d.Actions, api.RevokeInvite)
	viewRoles := slices.Contains(d.Actions, api.RoleRead)
	if !manage && !revoke && !viewRoles && !slices.Contains(d.Actions, api.ManageUsers) && !slices.Contains(d.Actions, api.RoleDelete) && !slices.Contains(d.Actions, api.Invite) && !slices.Contains(d.Actions, api.ManageRoles) {
		return d, api.ErrDenied
	}
	d.Revision = t.Revision
	d.Wide = t.wide(ctx, actor)
	d.Roles = make(map[string]api.Role)
	for name, role := range t.Roles {
		if viewRoles {
			d.Roles[name] = role
		} else if (slices.Contains(d.Actions, api.Invite) || slices.Contains(d.Actions, api.ManageUsers)) && t.mayGrant(ctx, actor, role) {
			d.Roles[name] = api.Role{Name: name}
		}
	}
	d.Delegations = t.delegations(ctx, actor, Catalog())
	if actions {
		d.GameGuests = t.actions(ctx, GameGuest)
		d.ChatGuests = t.actions(ctx, ChatGuest)
	}
	d.Members = map[string]string{}
	d.Custom = map[string]bool{}
	d.Inactive = map[string]bool{}
	for name := range t.Roles {
		d.Custom[name] = name != defaultRole
	}
	if manage {
		d.InvitationIDs = make(map[string]string, len(t.InvitationIDs))
		for id, reference := range t.InvitationIDs {
			if id != actor {
				d.InvitationIDs[id] = reference
			}
		}
		if actions {
			d.Effective = make(map[string]api.Role, len(t.Members))
		}
		for id, m := range t.Members {
			if m.Grant == initialGrant {
				d.Admin = id
			}
			d.Members[id] = m.Role
			role := t.assigned(m)
			if actions {
				if err := ctx.Err(); err != nil {
					return api.Directory{}, err
				}
				if id != actor {
					d.Effective[id] = api.Role{
						Name: m.Role, Act: t.actions(ctx, id),
						Delegate: t.delegations(ctx, id, role.Delegate), Wide: t.wide(ctx, id),
					}
				}
			}
			for _, p := range role.Act {
				if !t.on(ctx, id, p, scopeFor(choices[p].acting(slices.Contains(role.Wide, p)), id).Path) {
					d.Inactive[id] = true
				}
			}
			if len(role.Delegate) > 0 && !t.mayGrant(ctx, id, api.Role{Delegate: role.Delegate}) {
				d.Inactive[id] = true
			}
		}
	}
	d.Invitations = map[string]api.Invitation{}
	for id, i := range t.Invites {
		if (revoke || i.Issuer == actor && slices.Contains(d.Actions, api.Invite)) && t.active(i) {
			d.Invitations[id] = i.Invitation
		}
	}
	return d, ctx.Err()
}

func (t *transaction) delegations(ctx context.Context, id string, keys []string) []string {
	var allowed []string
	for _, key := range keys {
		if t.mayGrant(ctx, id, api.Role{Act: []string{key}}) {
			allowed = append(allowed, key)
		}
	}
	return allowed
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
		if reason := t.inactiveReason(i); reason != "" {
			t.retire(id, reason)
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
	if !validRole(r) {
		return api.ErrInvalid
	}
	if !t.mayGrant(ctx, actor, r) {
		return api.ErrDenied
	}
	t.Roles[r.Name] = r
	return t.commit(ctx)
}

// RemoveRole deletes only unused custom templates.
func (s *Store) RemoveRole(ctx context.Context, actor string, revision uint64, name string) error {
	t, err := s.begin(ctx, actor, api.RoleDelete, revision)
	if err != nil {
		return err
	}
	r, ok := t.Roles[name]
	if !ok || name == defaultRole {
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
	return t.inactiveReason(i) == ""
}

func (t *transaction) inactiveReason(i invite) api.InviteFailure {
	if i.Expires <= int64(t.at.Latest) {
		return api.InviteExpired
	}
	if i.Grant == "" || i.Grant != t.Members[i.Issuer].Grant {
		return api.InviteGrantChanged
	}
	return ""
}

func validInvitationID(id string) bool {
	if id == "" || !utf8.ValidString(id) || utf8.RuneCountInString(id) > 64 {
		return false
	}
	for _, r := range id {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// Invite reserves the inviter's private reference and returns the only copy
// of the one-use bearer secret. The recipient supplies their email at signup.
func (s *Store) Invite(ctx context.Context, actor string, revision uint64, reference, name string) (string, error) {
	t, err := s.begin(ctx, actor, api.Invite, revision)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = defaultRole
	}
	role, ok := t.Roles[name]
	if !ok {
		return "", api.ErrInvalid
	}
	if !t.mayGrant(ctx, actor, role) {
		return "", api.ErrDenied
	}
	reference = strings.TrimSpace(reference)
	if !validInvitationID(reference) {
		return "", api.ErrInvitationID
	}
	// begin removed inactive links. Both sets are checked against the exact
	// revision that commit will replace, including concurrent redemptions.
	for _, i := range t.Invites {
		if strings.EqualFold(i.Reference, reference) {
			return "", api.ErrInvitationIDTaken
		}
	}
	for _, used := range t.InvitationIDs {
		if strings.EqualFold(used, reference) {
			return "", api.ErrInvitationIDTaken
		}
	}
	id, token := uuid.NewString(), rand.Text()
	t.Invites[id] = invite{
		Invitation: api.Invitation{ID: id, Reference: reference, Role: name, Issuer: actor, Expires: int64(t.at.Latest) + int64(24*time.Hour/time.Second)},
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
	if !t.on(ctx, actor, api.RevokeInvite, []string{"invitation", id}) {
		return api.ErrDenied
	}
	if revision != t.Revision {
		return api.ErrConflict
	}
	if _, ok := t.Invites[id]; !ok {
		return api.ErrInvite
	}
	t.retire(id, api.InviteRevoked)
	return t.commit(ctx)
}

// Accept authorizes the invitation again at redemption. Prepare may hash a
// password but must not persist it. Only the CAS winner can create the new ID.
func (s *Store) Accept(ctx context.Context, token, email string, prepare func(id, issuer string) (save func() error, err error)) error {
	if token == "" {
		return api.InviteMissing
	}
	t, err := s.read(ctx)
	if err != nil {
		return errors.Join(api.ErrInviteRead, err)
	}
	digest := sha256.Sum256([]byte(token))
	for key, i := range t.Invites {
		if subtle.ConstantTimeCompare(digest[:], i.Digest[:]) != 1 {
			continue
		}
		if reason := t.inactiveReason(i); reason != "" {
			return reason
		}
		if !t.can(ctx, i.Issuer, api.Invite) {
			return api.InvitePermissionLost
		}
		// Only older links require a particular address. Who validates any
		// supplied email and the other account fields before we commit.
		if i.Email != "" && email != i.Email {
			return api.InviteEmailMismatch
		}
		if i.Email == "" && i.Reference == "" {
			return api.InviteIncomplete
		}
		id := uuid.NewString()
		// The single-use link authenticates this invitation. Its issuer must
		// still be able to invite and delegate the exact role at redemption.
		issuer := opgrant.Principal{SubjectID: i.Issuer, SessionExpiresAt: uint64(i.Expires)}
		if err = s.Authorize(ctx, issuer, []string{"invitation", i.ID}, []byte(i.ID), api.Invite); err != nil {
			if errors.Is(err, api.ErrDenied) {
				return api.InvitePermissionLost
			}
			return errors.Join(api.ErrInviteAuthorize, err)
		}
		role, ok := t.Roles[i.Role]
		if i.Individual != nil {
			role = *i.Individual
		} else if !ok {
			return api.InviteRoleMissing
		}
		if err = t.replace(ctx, i.Issuer, id, role); err != nil {
			if errors.Is(err, api.ErrDenied) {
				return api.InviteRoleDenied
			}
			return errors.Join(api.ErrInviteGrant, err)
		}
		save, err := prepare(id, i.Issuer)
		if err != nil {
			return errors.Join(api.ErrInvitePrepare, err)
		}
		at, err := t.clock()
		if err != nil {
			return errors.Join(api.ErrInviteClock, err)
		}
		if int64(at.Latest) >= i.Expires {
			return api.InviteExpired
		}
		t.retire(key, api.InviteUsed)
		if i.Reference != "" {
			if t.InvitationIDs == nil {
				t.InvitationIDs = make(map[string]string)
			}
			t.InvitationIDs[id] = i.Reference
		}
		if err = t.commit(ctx); err != nil {
			return errors.Join(api.ErrInviteCommit, err)
		}
		if err = save(); err != nil {
			err = errors.Join(api.ErrInviteSave, err)
			// An ambiguous Who write leaves the link and reference spent.
			// Withdraw only this grant, leaving subsequent changes alone.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			current, readErr := s.read(cleanup)
			if readErr != nil {
				return errors.Join(err, api.ErrInviteCleanup, readErr)
			}
			if current.Members[id].Grant != t.Members[id].Grant {
				return err
			}
			if revokeErr := current.assign(cleanup, i.Issuer, id, ""); revokeErr != nil {
				return errors.Join(err, api.ErrInviteCleanup, revokeErr)
			}
			if cleanupErr := current.commit(cleanup); cleanupErr != nil {
				return errors.Join(err, api.ErrInviteCleanup, cleanupErr)
			}
			return err
		}
		return nil
	}
	for _, retired := range t.RetiredInvites {
		if subtle.ConstantTimeCompare(digest[:], retired.Digest) == 1 {
			return retired.Reason
		}
	}
	return api.InviteUnknown
}
