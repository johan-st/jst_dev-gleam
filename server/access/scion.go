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
const currentSchema = 3
const initialGrant = "bootstrap-admin"

// GameGuest is a non-account subject. Only the game session boundary uses it.
const GameGuest = "hnefatafl-guest"

// ChatGuest is only valid for a server-issued, room-bound guest identity.
const ChatGuest = "chat-guest"

func chatActions() []string {
	return []string{api.ChatClose, api.ChatRead, api.ChatRequest, api.ChatSend}
}

func gameActions() []string {
	return []string{api.GameJoin, api.GameLive, api.GameMove, api.GameRematch, api.GameWatch}
}

// Older realms issued creation rights to guests. Cap those grants at the
// current guest policy both when authorizing and when displaying permissions.
func guestActionAllowed(id, action string) bool {
	return id != GameGuest || slices.Contains(gameActions(), action)
}

type assignment struct {
	Role, Grant string
	// Individual keeps the intent of a retired assignment. Scion alone grants access.
	Individual *api.Role `json:",omitempty"`
}

func (t *transaction) assigned(m assignment) api.Role {
	if m.Grant == initialGrant {
		return bootstrapGrants()
	}
	if m.Individual != nil {
		return *m.Individual
	}
	return t.Roles[m.Role]
}

type state struct {
	Authority      scion.StateData
	Schema         int
	Issued         map[string][]string
	Roles          map[string]api.Role
	Members        map[string]assignment
	Invites        map[string]invite
	RetiredInvites []retiredInvite `json:",omitempty"`
	// Retain the invitation reference even if the account loses its last role.
	InvitationIDs map[string]string `json:",omitempty"`
	Revision      uint64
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
	return guestActionAllowed(id, permission) && t.on(ctx, id, permission, scopeFor(choices[permission].acting(false), id).Path)
}

func (t *transaction) on(ctx context.Context, id, permission string, path []string) bool {
	return scion.Evaluate(ctx, scion.View{Snapshot: t.snap, Mode: scion.Current}, id, permission, path, t.at, scion.StandardPolicy()).Allowed()
}

func (t *transaction) wide(ctx context.Context, id string) []string {
	var result []string
	for _, p := range Catalog() {
		c := choices[p]
		if c.User != "" && c.Admin != "" && t.on(ctx, id, p, scopeFor(c.Admin, id).Path) {
			result = append(result, p)
		}
	}
	return result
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

func (t *transaction) issue(ctx context.Context, actor, target, grant string, part grantPart, key ed25519.PrivateKey) (*scion.Transition, error) {
	env, err := scion.Sign(scion.Payload{
		Version: 1, RealmID: realm, RootEpoch: t.Authority.Root.Epoch,
		GrantID: grant, IssuerSubjectID: actor, IssuerKeyID: actor, SubjectID: target,
		Permissions: append([]string{}, part.act...), DelegatePermissions: append([]string{}, part.delegate...),
		Scope:    part.scope,
		IssuedAt: t.at.Latest, NotBefore: t.at.Latest, ExpiresAt: scion.MaxInteger,
	}, key)
	if err != nil {
		return nil, err
	}
	return t.command(ctx, actor, scion.Command{Kind: "issue", Grant: &env})
}

// An invitation has no recipient yet. Probe the entire delegation scope
// needed to instantiate each template, then recheck on real issuance.
func (t *transaction) mayGrant(ctx context.Context, actor string, role api.Role) bool {
	keys := slices.Concat(role.Act, role.Delegate)
	slices.Sort(keys)
	for _, part := range parts(api.Role{Delegate: slices.Compact(keys)}, actor) {
		if _, err := t.issue(ctx, actor, actor, uuid.NewString(), part, t.signer(actor)); err != nil {
			return false
		}
	}
	return true
}

func (t *transaction) issueSet(ctx context.Context, actor, id, version string, role api.Role, key ed25519.PrivateKey) error {
	for _, part := range parts(role, id) {
		grantID := uuid.NewString()
		if err := t.apply(t.issue(ctx, actor, id, grantID, part, key)); err != nil {
			return err
		}
		t.Issued[version] = append(t.Issued[version], grantID)
	}
	return nil
}

// Only the offline bootstrap receives explicit delegation over the catalog.
func (t *transaction) provision(ctx context.Context, id string, key ed25519.PrivateKey) error {
	t.Schema = currentSchema
	t.Issued = make(map[string][]string)
	operator := bootstrapGrants()
	if err := t.issueSet(ctx, root, id, initialGrant, operator, key); err != nil {
		return err
	}
	if _, ok := t.Authority.Subjects[GameGuest]; !ok {
		if err := t.register(GameGuest, "operator"); err != nil {
			return err
		}
	}
	if err := t.issueSet(ctx, root, GameGuest, "guest-games", api.Role{Act: gameActions()}, key); err != nil {
		return err
	}
	if _, ok := t.Authority.Subjects[ChatGuest]; !ok {
		if err := t.register(ChatGuest, "operator"); err != nil {
			return err
		}
	}
	return t.issueSet(ctx, root, ChatGuest, "guest-chat", api.Role{Act: chatActions()}, key)
}

func (t *transaction) assign(ctx context.Context, actor, id, name string) error {
	role, ok := t.Roles[name]
	if !ok && name != "" {
		return api.ErrInvalid
	}
	return t.replace(ctx, actor, id, role)
}

// replace also accepts an invitation's immutable snapshot after a role is retired.
func (t *transaction) replace(ctx context.Context, actor, id string, role api.Role) error {
	if actor == id || t.Members[id].Grant == initialGrant {
		return api.ErrDenied
	}
	if err := t.enroll(id); err != nil {
		return err
	}
	if version := t.Members[id].Grant; version != "" {
		ids := t.Issued[version]
		if len(ids) == 0 {
			return scion.ErrStateCorrupt
		}
		for _, grant := range ids {
			if err := t.apply(t.command(ctx, actor, scion.Command{Kind: "revoke", TargetGrantID: grant})); err != nil {
				return err
			}
		}
		delete(t.Issued, version)
	}
	delete(t.Members, id)
	if len(role.Act)+len(role.Delegate) == 0 {
		return nil
	}
	member := assignment{Role: role.Name, Grant: uuid.NewString()}
	if role.Name == "" {
		member.Individual = &role
	}
	if err := t.issueSet(ctx, actor, id, member.Grant, role, t.signer(actor)); err != nil {
		return err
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

// Hints projects acting keys and cross-owner scopes from one current snapshot.
func (s *Store) Hints(ctx context.Context, id string) ([]string, []string, error) {
	t, err := s.read(ctx)
	if err != nil {
		return nil, nil, err
	}
	return t.actions(ctx, id), t.wide(ctx, id), ctx.Err()
}

// EligiblePlayers checks the acting grants needed to join, read and play.
// Use one Scion snapshot for an entire list. A role label alone is insufficient.
func (s *Store) EligiblePlayers(ctx context.Context, ids []string) (map[string]bool, error) {
	return s.eligible(ctx, ids, api.GameJoin, api.GameLive, api.GameMove)
}

// EligibleChatters checks the grants needed to accept and participate.
func (s *Store) EligibleChatters(ctx context.Context, ids []string) (map[string]bool, error) {
	return s.eligible(ctx, ids, api.ChatRead, api.ChatSend)
}

func (s *Store) eligible(ctx context.Context, ids []string, actions ...string) (map[string]bool, error) {
	t, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool)
	for _, id := range ids {
		if id != "" && !slices.ContainsFunc(actions, func(action string) bool { return !t.can(ctx, id, action) }) {
			out[id] = true
		}
	}
	return out, ctx.Err()
}
