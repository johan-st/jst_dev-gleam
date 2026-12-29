package access

import (
	"context"
	"crypto/ed25519"
	"slices"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access/api"
)

func (t *transaction) grantGameGuests(ctx context.Context, key ed25519.PrivateKey) error {
	if err := t.register(GameGuest, "operator"); err != nil {
		return err
	}
	return t.apply(t.issue(ctx, root, GameGuest, "guest-games", api.Role{Act: gameActions()}, key))
}

// Upgrade expands the original eight-action bootstrap using the offline root.
// Preserve the original grant and any delegation chains. Never widen a role
// already assigned to somebody else or promised in an invitation.
func Upgrade(ctx context.Context, js jetstream.JetStream, key, rootSeed [32]byte, id string) error {
	s, err := Open(ctx, js, key)
	if err != nil {
		return err
	}
	t, err := s.read(ctx)
	if err != nil {
		return err
	}
	signer := ed25519.NewKeyFromSeed(rootSeed[:])
	if key == rootSeed || rootSeed == [32]byte{} || !signer.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(t.Authority.Root.PublicKey)) ||
		t.Members[id] != (assignment{admin, initialGrant}) {
		return api.ErrDenied
	}
	if _, ok := t.Authority.Subjects[GameGuest]; ok {
		if !slices.Equal(t.actions(ctx, GameGuest), gameActions()) || !slices.Equal(t.actions(ctx, id), Catalog()) || !t.mayGrant(ctx, id, presets()[admin]) {
			return api.ErrConflict
		}
		return nil
	}
	old := []string{api.Create, api.Delete, api.Edit, api.Publish, api.ViewPhos, api.ManageRoles, api.Invite, api.ManageUsers}
	if !slices.Equal(t.Roles[admin].Act, old) || !slices.Equal(t.Roles[admin].Delegate, old) {
		return api.ErrConflict
	}
	updated := presets()
	for subject, m := range t.Members {
		if subject != id {
			delete(updated, m.Role)
		}
	}
	for _, i := range t.Invites {
		delete(updated, i.Role)
	}
	if _, ok := updated[admin]; !ok {
		return api.ErrConflict
	}
	for name, role := range updated {
		t.Roles[name] = role
	}
	extra := slices.DeleteFunc(Catalog(), func(p string) bool { return slices.Contains(old, p) })
	if err = t.apply(t.issue(ctx, root, id, "bootstrap-operations", api.Role{Act: extra, Delegate: extra}, signer)); err != nil {
		return err
	}
	if err = t.grantGameGuests(ctx, signer); err != nil {
		return err
	}
	if !slices.Equal(t.actions(ctx, id), Catalog()) || !t.mayGrant(ctx, id, updated[admin]) {
		return api.ErrDenied
	}
	return t.commit(ctx)
}
