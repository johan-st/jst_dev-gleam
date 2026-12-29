// Package access authorizes jst.dev operations with Scion. Who owns identities.
package access

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"slices"

	"scion"

	"github.com/google/uuid"

	"jst_dev/server/access/api"
)

const realm = "jst.dev"
const root = "scion-root"
const admin = "Admin"
const initialGrant = "bootstrap-admin"

// GameGuest is a non-account subject. Only the game session boundary uses it.
const GameGuest = "hnefatafl-guest"

// ChatGuest is only valid for a server-issued, room-bound guest identity.
const ChatGuest = "chat-guest"

func chatActions() []string {
	return []string{api.ChatClose, api.ChatRead, api.ChatRequest, api.ChatSend}
}

func gameActions() []string {
	return []string{api.GameCreate, api.GameJoin, api.GameLive, api.GameMove, api.GameRematch, api.GameWatch}
}

// Catalog lists every permission in Scion's canonical order.
func Catalog() []string {
	return slices.Concat(
		[]string{api.Create, api.Delete, api.Edit, api.Publish,
			api.ChatClose, api.ChatRead, api.ChatRequest, api.ChatRespond, api.ChatSend}, gameActions(),
		[]string{api.ViewPhos, api.ProfileEdit, api.ProfilePassword, api.ProfileRead,
			api.ManageRoles, api.URLCreate, api.URLDelete, api.URLEdit, api.Invite, api.ManageUsers})
}

func presets() map[string]api.Role {
	member := func(name string, extra ...string) api.Role {
		act := append(gameActions(), api.ProfileEdit, api.ProfilePassword, api.ProfileRead, api.URLCreate, api.URLDelete, api.URLEdit)
		act = append(act, chatActions()...)
		act = append(act, extra...)
		slices.Sort(act)
		return api.Role{Name: name, Act: act}
	}
	return map[string]api.Role{
		admin:      {Name: admin, Act: Catalog(), Delegate: Catalog()},
		"Editor":   member("Editor", api.Create, api.Delete, api.Edit, api.Publish),
		"Author":   member("Author", api.Create, api.Edit),
		"Observer": member("Observer", api.ViewPhos),
		"Member":   member("Member"),
	}
}

type assignment struct{ Role, Grant string }

type state struct {
	Authority scion.StateData
	Roles     map[string]api.Role
	Members   map[string]assignment
	Invites   map[string]invite
	Revision  uint64
}

// A transaction is private to one request. Publish only after all steps pass.
type transaction struct {
	*Store
	state
	snap        *scion.Snapshot
	at          scion.TimeBounds
	transitions []*scion.Transition
}

func (s *Store) mac(domain string, data []byte) []byte {
	h := hmac.New(sha256.New, s.key[:])
	h.Write([]byte(realm + "\x00" + domain + "\x00"))
	h.Write(data)
	return h.Sum(nil)
}

// The server holds issuer keys on behalf of authenticated Who subjects.
// The root key is supplied only to the offline bootstrap command.
func (s *Store) signer(id string) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(s.mac("issuer", []byte(id)))
}

func (t *transaction) apply(tr *scion.Transition, err error) error {
	if err != nil {
		return err
	}
	if tr == nil {
		return scion.ErrInvalidInput
	}
	t.Authority = tr.State()
	t.transitions = append(t.transitions, tr)
	t.snap, err = scion.NewSnapshot(t.Authority)
	return err
}

func (t *transaction) enroll(id string) error {
	if u, err := uuid.Parse(id); err != nil || u.String() != id || u == uuid.Nil {
		return api.ErrInvalid
	}
	if _, ok := t.Authority.Subjects[id]; ok {
		return nil
	}
	return t.register(id, "who")
}

func (t *transaction) register(id, authorizer string) error {
	return t.apply(scion.ChangeTrust(t.snap, scion.TrustChange{
		Kind: "register_subject", SubjectID: id, KeyID: id, PublicKey: t.signer(id).Public().(ed25519.PublicKey),
		Authorizer: authorizer, Reference: id,
	}))
}

func (t *transaction) can(ctx context.Context, id, permission string) bool {
	return scion.Evaluate(ctx, scion.View{Snapshot: t.snap, Mode: scion.Current}, id, permission, []string{realm}, t.at, scion.StandardPolicy()).Allowed()
}

func (t *transaction) command(ctx context.Context, actor string, cmd scion.Command) (*scion.Transition, error) {
	cmd.Version, cmd.RealmID, cmd.RootEpoch = 1, realm, t.Authority.Root.Epoch
	cmd.ExpectedRevision, cmd.RequestID = t.Authority.Revision, uuid.NewString()
	tr, _, err := scion.CheckMutation(ctx, t.snap, actor, cmd, t.at, scion.StandardPolicy())
	if errors.Is(err, scion.Code("insufficient_delegation")) {
		return nil, api.ErrDenied
	}
	return tr, err
}

func (t *transaction) issue(ctx context.Context, actor, target, grant string, role api.Role, key ed25519.PrivateKey) (*scion.Transition, error) {
	env, err := scion.Sign(scion.Payload{
		Version: 1, RealmID: realm, RootEpoch: t.Authority.Root.Epoch,
		GrantID: grant, IssuerSubjectID: actor, IssuerKeyID: actor, SubjectID: target,
		Permissions: append([]string{}, role.Act...), DelegatePermissions: append([]string{}, role.Delegate...),
		Scope:    scion.Scope{Path: []string{}, Subtree: true},
		IssuedAt: t.at.Latest, NotBefore: t.at.Latest, ExpiresAt: scion.MaxInteger,
	}, key)
	if err != nil {
		return nil, err
	}
	return t.command(ctx, actor, scion.Command{Kind: "issue", Grant: &env})
}

// Probe admission without applying the transition. Acting never implies delegation.
func (t *transaction) mayGrant(ctx context.Context, actor string, role api.Role) bool {
	if len(role.Act)+len(role.Delegate) == 0 {
		return true
	}
	_, err := t.issue(ctx, actor, actor, uuid.NewString(), role, t.signer(actor))
	return err == nil
}

func (t *transaction) assign(ctx context.Context, actor, id, name string) error {
	if actor == id || t.Members[id].Grant == initialGrant {
		return api.ErrDenied
	}
	role, ok := t.Roles[name]
	if !ok && name != "" {
		return api.ErrInvalid
	}
	if err := t.enroll(id); err != nil {
		return err
	}
	if old := t.Members[id]; old.Grant != "" {
		if err := t.apply(t.command(ctx, actor, scion.Command{Kind: "revoke", TargetGrantID: old.Grant})); err != nil {
			return err
		}
	}
	delete(t.Members, id)
	if name == "" {
		return nil
	}
	member := assignment{Role: name}
	if len(role.Act)+len(role.Delegate) > 0 {
		member.Grant = uuid.NewString()
		if err := t.apply(t.issue(ctx, actor, id, member.Grant, role, t.signer(actor))); err != nil {
			return err
		}
	}
	t.Members[id] = member
	return nil
}

// Permissions returns current UI hints. Protected operations verify grants separately.
func (s *Store) Permissions(ctx context.Context, id string) ([]string, error) {
	t, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	return t.actions(ctx, id), nil
}

func (t *transaction) actions(ctx context.Context, id string) []string {
	return slices.DeleteFunc(Catalog(), func(p string) bool { return !t.can(ctx, id, p) })
}

func (s *Store) clock() (scion.TimeBounds, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().Unix()
	if now < s.lastTime || now <= 0 || uint64(now) > scion.MaxInteger {
		return scion.TimeBounds{}, scion.Code("time_untrusted")
	}
	s.lastTime = now
	return scion.TimeBounds{Earliest: uint64(now), Latest: uint64(now)}, nil
}
