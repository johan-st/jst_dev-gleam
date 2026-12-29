package access

import (
	"crypto/ed25519"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"scion"
	"scion/opgrant"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access/api"
)

func TestOperationGrants(t *testing.T) {
	s, js, id := fixture(t)
	ctx := t.Context()
	now := time.Now()
	s.now = func() time.Time { return now }
	p := opgrant.Principal{SubjectID: id, SessionExpiresAt: uint64(now.Unix()) + 600}
	op := opgrant.Operation{Resource: []string{realm, "one"}, Permission: api.Edit, Command: []byte("first")}
	token, err := s.issuer.Issue(ctx, p, op)
	check(t, err)
	check(t, s.verify(token, p, op))
	other := p
	other.SubjectID = uuid.NewString()
	reject := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("invalid operation accepted")
		}
	}
	reject(s.verify("", p, op))
	reject(s.verify(token, other, op))
	for _, change := range []func(*opgrant.Operation){
		func(o *opgrant.Operation) { o.Permission = api.Publish },
		func(o *opgrant.Operation) { o.Resource = []string{realm, "two"} },
		func(o *opgrant.Operation) { o.Command = []byte("second") },
	} {
		copy := op
		change(&copy)
		reject(s.verify(token, p, copy))
	}
	restarted, err := Open(ctx, js, s.key)
	check(t, err)
	reject(restarted.verify(token, p, op))
	reject(s.Authorize(ctx, p, "one", nil))
	reject(s.Authorize(ctx, p, "one", nil, "unknown.action"))
	reject(s.Authorize(ctx, other, "one", nil, api.Edit))
	check(t, s.Authorize(ctx, p, "one", nil, Catalog()...))
	guest := opgrant.Principal{SubjectID: GameGuest, SessionExpiresAt: p.SessionExpiresAt}
	check(t, s.Authorize(ctx, guest, "room", []byte("session"), gameActions()...))
	reject(s.Authorize(ctx, guest, "one", nil, api.Edit))
	reject(s.Assign(ctx, id, 1, GameGuest, "Admin"))
	reject(s.Authorize(ctx, guest, "room", nil, api.ChatRead))
	guest.SubjectID = ChatGuest
	check(t, s.Authorize(ctx, guest, "room", []byte("session"), chatActions()...))
	reject(s.Authorize(ctx, guest, "room", nil, api.ChatRespond))
	reject(s.Authorize(ctx, guest, "room", nil, api.GameLive))
	reject(s.Assign(ctx, id, 1, ChatGuest, "Admin"))
	reject((*Store)(nil).Authorize(ctx, p, "one", nil, api.Edit))
	check(t, s.AddRole(ctx, id, 1, api.Role{Name: "Only delegate", Delegate: []string{api.Edit}}))
	check(t, s.Assign(ctx, id, 2, other.SubjectID, "Only delegate"))
	reject(s.Authorize(ctx, other, "one", nil, api.Edit))
	if err := s.verify(token, p, op); !errors.Is(err, opgrant.ErrStale) {
		t.Fatalf("old revision passed after grant change: %v", err)
	}
	token, err = s.issuer.Issue(ctx, p, op)
	check(t, err)
	expired := p
	expired.SessionExpiresAt = uint64(now.Unix())
	reject(s.verify(token, expired, op))
	reject(s.Authorize(ctx, expired, "one", nil, api.Edit))
	now = now.Add(31 * time.Second)
	if err := s.verify(token, p, op); !errors.Is(err, opgrant.ErrExpired) {
		t.Fatalf("expected expiry: %v", err)
	}
}

func TestOfflineUpgrade(t *testing.T) {
	t.Run("eight actions", func(t *testing.T) { testUpgrade(t, false) })
	t.Run("twenty actions", func(t *testing.T) { testUpgrade(t, true) })
}

func testUpgrade(t *testing.T, games bool) {
	ctx, js := t.Context(), broker(t)
	id := uuid.NewString()
	key, seed := [32]byte{1}, [32]byte{2}
	s := &Store{key: key, now: time.Now}
	var err error
	s.kv, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: bucket})
	check(t, err)
	at, err := s.clock()
	check(t, err)
	old := []string{api.Create, api.Delete, api.Edit, api.Publish, api.ViewPhos, api.ManageRoles, api.Invite, api.ManageUsers}
	if games {
		old = slices.DeleteFunc(Catalog(), func(action string) bool { return strings.HasPrefix(action, "chat.") })
		if len(old) != 20 {
			t.Fatal(old)
		}
	}
	legacy := api.Role{Name: admin, Act: old, Delegate: old}
	tx := &transaction{Store: s, at: at, state: state{
		Roles:   map[string]api.Role{admin: legacy, "Member": {Name: "Member"}},
		Members: map[string]assignment{id: {admin, initialGrant}}, Invites: map[string]invite{},
	}}
	signer := ed25519.NewKeyFromSeed(seed[:])
	trust := scion.RootTrust{RealmID: realm, SubjectID: root, KeyID: root, PublicKey: signer.Public().(ed25519.PublicKey), Epoch: 1}
	check(t, tx.apply(scion.Bootstrap(trust, "operator", id)))
	check(t, tx.enroll(id))
	check(t, tx.apply(tx.issue(ctx, root, id, initialGrant, legacy, signer)))
	if games {
		check(t, tx.grantGameGuests(ctx, signer))
	}
	check(t, tx.commit(ctx))
	live, err := Open(ctx, js, key)
	check(t, err)
	if err := Upgrade(ctx, js, key, [32]byte{3}, id); !errors.Is(err, api.ErrDenied) {
		t.Fatal("wrong root", err)
	}
	if err := Upgrade(ctx, js, key, seed, uuid.NewString()); !errors.Is(err, api.ErrDenied) {
		t.Fatal("wrong bootstrap identity", err)
	}
	got, err := live.Permissions(ctx, id)
	check(t, err)
	if !slices.Equal(got, old) {
		t.Fatal("startup expanded grants")
	}
	member := uuid.NewString()
	check(t, live.Assign(ctx, id, 1, member, "Member"))
	check(t, Upgrade(ctx, js, key, seed, id))
	check(t, Upgrade(ctx, js, key, seed, id))
	d, err := live.ActionDirectory(ctx, id)
	check(t, err)
	if d.Revision != 3 || d.Admin != id || !slices.Equal(d.Actions, Catalog()) || !slices.Equal(d.Delegations, Catalog()) ||
		!slices.Equal(d.GameGuests, gameActions()) || !slices.Equal(d.ChatGuests, chatActions()) || len(d.Roles["Member"].Act) != 0 || len(d.Effective[member].Act) != 0 {
		t.Fatal("upgrade lost authority, widened another role, or wrote twice")
	}
}
