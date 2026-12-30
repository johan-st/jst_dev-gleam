package access

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"slices"
	"time"

	"scion"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access/api"
)

// Translate legacy keys explicitly so the new User defaults cannot expand
// a prior assignment or an invitation waiting for redemption.
func migrateRole(old api.Role) (api.Role, error) {
	role := api.Role{Name: old.Name}
	for k, set := range [][]string{old.Act, old.Delegate} {
		var result []string
		for _, p := range set {
			switch p {
			case "articles.create":
				result = append(result, api.Create)
			case "articles.edit":
				result = append(result, api.Edit, api.ArticleRead)
				if k == 0 {
					role.Wide = append(role.Wide, api.Edit, api.ArticleRead)
				}
			case "articles.publish":
				result = append(result, api.Publish, api.ArticleRead)
				if k == 0 {
					role.Wide = append(role.Wide, api.ArticleRead)
				}
			case "articles.delete":
				result = append(result, api.Delete)
			case "urls.create":
				result = append(result, api.URLCreate, api.URLRead)
			case "urls.edit":
				result = append(result, api.URLEdit, api.URLRead, api.URLDisable, api.URLRestore)
			case "urls.delete":
				result = append(result, api.URLDelete, api.URLRead)
			case "users.invite":
				result = append(result, api.Invite)
			case "users.manage":
				result = append(result, api.UserRead, api.ManageUsers, api.RevokeInvite, api.RoleRead)
			case "roles.manage":
				result = append(result, api.RoleRead, api.ManageRoles, api.RoleDelete)
			case api.ChatClose, api.ChatRead, api.ChatRequest, api.ChatRespond, api.ChatSend,
				api.ProfileRead, api.ProfilePassword, api.ProfileEdit, api.ViewPhos,
				api.GameCreate, api.GameJoin, api.GameWatch, api.GameMove, api.GameLive, api.GameRematch:
				result = append(result, p)
			default:
				return api.Role{}, api.ErrInvalid
			}
		}
		slices.Sort(result)
		if k == 0 {
			role.Act = slices.Compact(result)
		} else {
			role.Delegate = slices.Compact(result)
		}
	}
	slices.Sort(role.Wide)
	role.Wide = slices.Compact(role.Wide)
	return role, nil
}

// Keep only User assignable. Snapshot different permissions on the specific
// person or invitation so a later role with the same name cannot change them.
func (t *transaction) retireTemplates(id string) error {
	roles := presets()
	user := roles[defaultRole]
	resolve := func(name string) (string, *api.Role, error) {
		r, ok := t.Roles[name]
		if !ok {
			return "", nil, api.ErrConflict
		}
		if len(r.Delegate) == 0 && len(r.Wide) == 0 && slices.Equal(r.Act, user.Act) {
			return defaultRole, nil, nil
		}
		r.Name = ""
		return "", &r, nil
	}
	t.Members[id] = assignment{Grant: initialGrant}
	for subject, m := range t.Members {
		if subject == id {
			continue
		}
		name, individual, err := resolve(m.Role)
		if err != nil {
			return err
		}
		if m.Grant == "" {
			if individual == nil || len(individual.Act)+len(individual.Delegate) != 0 {
				return api.ErrConflict
			}
			delete(t.Members, subject)
			continue
		}
		m.Role, m.Individual = name, individual
		t.Members[subject] = m
	}
	for key, i := range t.Invites {
		if !t.active(i) {
			delete(t.Invites, key)
			continue
		}
		name, individual, err := resolve(i.Role)
		if err != nil {
			return err
		}
		i.Role, i.Individual = name, individual
		t.Invites[key] = i
	}
	t.Roles = roles
	t.Schema = currentSchema
	return nil
}

// Upgrade retires old templates in one offline, root-authorized commit.
// Existing scoped grants keep their original signatures and issuers.
func Upgrade(ctx context.Context, js jetstream.JetStream, key, rootSeed [32]byte, id string) error {
	kv, err := js.KeyValue(ctx, bucket)
	s := &Store{key: key, kv: kv, now: time.Now}
	if err != nil {
		return err
	}
	t, err := s.readStored(ctx)
	if err != nil {
		return err
	}
	signer := ed25519.NewKeyFromSeed(rootSeed[:])
	if key == [32]byte{} || key == rootSeed || rootSeed == [32]byte{} || !signer.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(t.Authority.Root.PublicKey)) || t.Members[id].Grant != initialGrant {
		return api.ErrDenied
	}
	if t.Schema == currentSchema {
		return nil
	}
	if t.Members[id].Role != "Admin" {
		return api.ErrConflict
	}
	switch t.Schema {
	case 2:
		if t.Issued == nil {
			return api.ErrInvalid
		}
	case 0:
		if err = t.upgradeGrants(ctx, id, signer); err != nil {
			return err
		}
	default:
		return api.ErrInvalid
	}
	if err = t.retireTemplates(id); err != nil {
		return err
	}
	return t.commit(ctx)
}

// Rebuild realm-wide delegation chains using their original issuers. Never
// reactivate an inactive assignment just because it has a matching role name.
func (t *transaction) upgradeGrants(ctx context.Context, id string, signer ed25519.PrivateKey) error {
	roles := make(map[string]api.Role, len(t.Roles))
	for name, old := range t.Roles {
		converted, err := migrateRole(old)
		if err != nil {
			return fmt.Errorf("legacy role %s: %w", name, err)
		}
		roles[name] = converted
	}
	pending := map[string]string{}
	for subject, m := range t.Members {
		if subject == id {
			continue
		}
		original, ok := t.Roles[m.Role]
		if !ok {
			return api.ErrConflict
		}
		if m.Grant == "" {
			if len(original.Act)+len(original.Delegate) != 0 {
				return api.ErrConflict
			}
			continue
		}
		old, ok := t.Authority.Grants[m.Grant]
		if !ok || old.Terminal != nil || old.Envelope.Payload.SubjectID != subject {
			return api.ErrConflict
		}
		// Do not reactivate an unsupported, narrower, stale or expired grant
		// by signing a fresh equivalent based only on the name in Members.
		payload := old.Envelope.Payload
		if payload.RootEpoch != t.Authority.Root.Epoch || payload.NotBefore > t.at.Earliest || payload.ExpiresAt != scion.MaxInteger ||
			!payload.Scope.Subtree || len(payload.Scope.Path) != 0 || !slices.Equal(payload.Permissions, original.Act) ||
			!slices.Equal(payload.DelegatePermissions, original.Delegate) {
			return api.ErrConflict
		}
		for _, action := range original.Act {
			if !t.on(ctx, subject, action, []string{realm}) {
				return api.ErrConflict
			}
		}
		if len(original.Delegate) > 0 {
			_, err := t.issue(ctx, subject, subject, uuid.NewString(), grantPart{scope: payload.Scope, delegate: original.Delegate}, t.signer(subject))
			if err != nil {
				return api.ErrConflict
			}
		}
		pending[subject] = payload.IssuerSubjectID
	}
	t.Roles = roles
	for grant, g := range t.Authority.Grants {
		if g.Terminal == nil && g.Envelope.Payload.RootEpoch == t.Authority.Root.Epoch {
			if err := t.apply(t.command(ctx, root, scion.Command{Kind: "revoke", TargetGrantID: grant})); err != nil {
				return err
			}
		}
	}
	if err := t.provision(ctx, id, signer); err != nil {
		return err
	}
	for len(pending) > 0 {
		n := len(pending)
		for subject, issuer := range pending {
			if _, waiting := pending[issuer]; waiting {
				continue
			}
			m := t.Members[subject]
			if err := t.issueSet(ctx, issuer, subject, m.Grant, roles[m.Role], t.signer(issuer)); err != nil {
				return fmt.Errorf("review legacy assignment %s: %w", subject, err)
			}
			delete(pending, subject)
		}
		if n == len(pending) {
			return api.ErrConflict
		}
	}
	return nil
}
