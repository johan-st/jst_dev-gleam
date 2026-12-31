package access

import (
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"slices"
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
	op := opgrant.Operation{Resource: []string{"article", id, "one"}, Permission: api.Edit, Command: []byte("first")}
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
		func(o *opgrant.Operation) { o.Resource = []string{"article", id, "two"} },
		func(o *opgrant.Operation) { o.Command = []byte("second") },
	} {
		copy := op
		change(&copy)
		reject(s.verify(token, p, copy))
	}
	restarted, err := Open(ctx, js, s.key)
	check(t, err)
	reject(restarted.verify(token, p, op))
	reject(s.Authorize(ctx, p, op.Resource, nil))
	reject(s.Authorize(ctx, p, op.Resource, nil, "unknown.action"))
	reject(s.Authorize(ctx, other, op.Resource, nil, api.Edit))
	for _, key := range Catalog() {
		check(t, s.Authorize(ctx, p, scopeFor(choices[key].acting(false), id).Path, nil, key))
	}
	guest := opgrant.Principal{SubjectID: GameGuest, SessionExpiresAt: p.SessionExpiresAt}
	check(t, s.Authorize(ctx, guest, []string{"game", "hnefatafl", "room"}, []byte("session"), gameActions()...))
	reject(s.Authorize(ctx, guest, []string{"game", "hnefatafl", "room"}, nil, api.GameCreate))
	reject(s.Authorize(ctx, guest, op.Resource, nil, api.Edit))
	reject(s.Assign(ctx, id, 1, GameGuest, "User"))
	room := []string{"chat", "room", "one"}
	reject(s.Authorize(ctx, guest, room, nil, api.ChatRead))
	guest.SubjectID = ChatGuest
	check(t, s.Authorize(ctx, guest, room, []byte("session"), api.ChatRead, api.ChatSend))
	check(t, s.Authorize(ctx, guest, []string{"chat", "request", ChatGuest, "one"}, nil, api.ChatRequest))
	check(t, s.Authorize(ctx, guest, []string{"chat", "room", ChatGuest, "one"}, nil, api.ChatClose))
	reject(s.Authorize(ctx, guest, []string{"chat", "room", "reported", "one"}, nil, api.ChatClose))
	reject(s.Authorize(ctx, guest, room, nil, api.ChatRespond))
	reject(s.Authorize(ctx, guest, room, nil, api.ChatHide))
	reject(s.Authorize(ctx, guest, []string{"game", "hnefatafl", "room"}, nil, api.GameLive))
	reject(s.Assign(ctx, id, 1, ChatGuest, "User"))
	reject((*Store)(nil).Authorize(ctx, p, op.Resource, nil, api.Edit))
	check(t, s.AddRole(ctx, id, 1, api.Role{Name: "Only delegate", Delegate: []string{api.Edit}}))
	check(t, s.Assign(ctx, id, 2, other.SubjectID, "Only delegate"))
	reject(s.Authorize(ctx, other, op.Resource, nil, api.Edit))
	if err := s.verify(token, p, op); !errors.Is(err, opgrant.ErrStale) {
		t.Fatalf("old revision passed after grant change: %v", err)
	}
	token, err = s.issuer.Issue(ctx, p, op)
	check(t, err)
	expired := p
	expired.SessionExpiresAt = uint64(now.Unix())
	reject(s.verify(token, expired, op))
	reject(s.Authorize(ctx, expired, op.Resource, nil, api.Edit))
	now = now.Add(31 * time.Second)
	if err := s.verify(token, p, op); !errors.Is(err, opgrant.ErrExpired) {
		t.Fatalf("expected expiry: %v", err)
	}
}

func TestUpgradePreservesArticleReadBoundary(t *testing.T) {
	for _, old := range []string{"articles.create", "articles.edit", "articles.publish"} {
		t.Run(old, func(t *testing.T) {
			got, err := migrateRole(api.Role{Act: []string{old}, Delegate: []string{old}})
			check(t, err)
			wantRead := old != "articles.create"
			if slices.Contains(got.Act, api.ArticleRead) != wantRead ||
				slices.Contains(got.Wide, api.ArticleRead) != wantRead ||
				slices.Contains(got.Delegate, api.ArticleRead) != wantRead {
				t.Fatalf("changed draft access during upgrade: %+v", got)
			}
			if !wantRead && (!slices.Equal(got.Act, []string{api.Create}) || !slices.Equal(got.Delegate, []string{api.Create})) {
				t.Fatalf("changed create-only scope: %+v", got)
			}
		})
	}
}

func TestOfflineUpgrade(t *testing.T) {
	t.Run("original", func(t *testing.T) { checkOfflineUpgrade(t, false, false) })
	t.Run("with game guests and links", func(t *testing.T) { checkOfflineUpgrade(t, true, false) })
	t.Run("with private chat", func(t *testing.T) { checkOfflineUpgrade(t, true, true) })
}

func checkOfflineUpgrade(t *testing.T, withGuests, withChat bool) {
	ctx, js := t.Context(), broker(t)
	id := uuid.NewString()
	key, seed := [32]byte{1}, [32]byte{2}
	s := &Store{key: key, now: time.Now}
	var err error
	s.kv, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: bucket})
	check(t, err)
	at, err := s.clock()
	check(t, err)
	old := []string{"articles.create", "articles.delete", "articles.edit", "articles.publish", "phos.view", "roles.manage", "users.invite", "users.manage"}
	if withGuests {
		old = append(old, api.GameCreate)
		old = append(old, gameActions()...)
		if withChat {
			old = append(old, chatActions()...)
			old = append(old, api.ChatRespond)
		}
		old = append(old, api.ProfileEdit, api.ProfileRead, api.ProfilePassword, "urls.create", "urls.delete", "urls.edit")
		slices.Sort(old)
	}
	const admin = "Admin"
	legacy := api.Role{Name: admin, Act: old, Delegate: old}
	tx := &transaction{Store: s, at: at, state: state{
		Roles:   map[string]api.Role{admin: legacy, "Member": {Name: "Member"}},
		Members: map[string]assignment{id: {Role: admin, Grant: initialGrant}}, Invites: map[string]invite{},
	}}
	signer := ed25519.NewKeyFromSeed(seed[:])
	trust := scion.RootTrust{RealmID: realm, SubjectID: root, KeyID: root, PublicKey: signer.Public().(ed25519.PublicKey), Epoch: 1}
	check(t, tx.apply(scion.Bootstrap(trust, "operator", id)))
	check(t, tx.enroll(id))
	check(t, tx.apply(tx.issue(ctx, root, id, initialGrant, grantPart{scope: scion.Scope{Path: []string{}, Subtree: true}, act: old, delegate: old}, signer)))
	legacyScope := scion.Scope{Path: []string{}, Subtree: true}
	if withGuests {
		check(t, tx.register(GameGuest, "operator"))
		check(t, tx.apply(tx.issue(ctx, root, GameGuest, "guest-games", grantPart{scope: legacyScope, act: append([]string{api.GameCreate}, gameActions()...)}, signer)))
	}
	if withChat {
		check(t, tx.register(ChatGuest, "operator"))
		check(t, tx.apply(tx.issue(ctx, root, ChatGuest, "guest-chat", grantPart{scope: legacyScope, act: chatActions()}, signer)))
	}
	member, writer := uuid.NewString(), uuid.NewString()
	check(t, tx.enroll(member))
	check(t, tx.enroll(writer))
	tx.Members[member] = assignment{Role: "Member"}
	if withGuests {
		act := []string{api.ProfileRead, "urls.edit"}
		if withChat {
			act = append(chatActions(), act...)
		}
		tx.Roles["Member"] = api.Role{Name: "Member", Act: act}
		tx.Members[member] = assignment{Role: "Member", Grant: "old-member"}
		check(t, tx.apply(tx.issue(ctx, id, member, "old-member", grantPart{scope: legacyScope, act: act}, tx.signer(id))))
	}
	const secret = "invited before upgrade"
	invitation := api.Invitation{ID: uuid.NewString(), Role: "Member", Issuer: id, Email: "pending@example.test", Expires: time.Now().Unix() + 3600}
	tx.Invites[invitation.ID] = invite{Invitation: invitation, Digest: sha256.Sum256([]byte(secret)), Grant: initialGrant}
	previous := []string{"articles.create", "articles.edit"}
	tx.Roles["Author"] = api.Role{Name: "Author", Act: previous}
	tx.Members[writer] = assignment{Role: "Author", Grant: "old-writer"}
	check(t, tx.apply(tx.issue(ctx, id, writer, "old-writer", grantPart{scope: scion.Scope{Path: []string{}, Subtree: true}, act: previous}, tx.signer(id))))
	check(t, tx.commit(ctx))
	if _, err = Open(ctx, js, key); err == nil {
		t.Fatal("unmigrated authority in use")
	}
	if err := Upgrade(ctx, js, key, [32]byte{3}, id); !errors.Is(err, api.ErrDenied) {
		t.Fatal("wrong root", err)
	}
	if err := Upgrade(ctx, js, key, seed, uuid.NewString()); !errors.Is(err, api.ErrDenied) {
		t.Fatal("wrong bootstrap identity", err)
	}
	check(t, Upgrade(ctx, js, key, seed, id))
	check(t, Upgrade(ctx, js, key, seed, id))
	live, err := Open(ctx, js, key)
	check(t, err)
	d, err := live.ActionDirectory(ctx, id)
	check(t, err)
	var expected []string
	if withGuests {
		expected = []string{api.ProfileRead, api.URLDisable, api.URLEdit, api.URLRead, api.URLRestore}
		if withChat {
			expected = append(chatActions(), expected...)
		}
	}
	if d.Members[writer] != "" || d.Members[member] != "" || !slices.Equal(d.Effective[member].Act, expected) || len(d.Effective[member].Wide) != 0 ||
		!slices.Equal(d.Effective[writer].Act, []string{api.Create, api.Edit, api.ArticleRead}) || !slices.Equal(d.Effective[writer].Wide, []string{api.Edit, api.ArticleRead}) {
		t.Fatalf("unexpected migrated roles %v %v", d.Members, d.Effective)
	}
	current, err := live.read(ctx)
	check(t, err)
	if current.Authority.Grants["old-writer"].Terminal == nil || current.Authority.Grants[initialGrant].Terminal == nil {
		t.Fatal("old unscoped grants still active")
	}
	if d.Revision != 2 || d.Admin != id || !slices.Equal(d.Actions, Catalog()) || !slices.Equal(d.Delegations, Catalog()) ||
		!slices.Equal(d.ChatGuests, chatActions()) || !slices.Equal(d.GameGuests, gameActions()) || len(d.Roles) != 1 || len(d.Roles["User"].Act) != 23 || current.Members[writer].Individual == nil || current.Invites[invitation.ID].Individual == nil {
		t.Fatal("upgrade lost authority, widened another role, or wrote twice")
	}

	if err := live.Accept(ctx, secret, "different@example.test", nil); !errors.Is(err, api.InviteEmailMismatch) {
		t.Fatal("legacy link accepted a different email", err)
	}
	var redeemed string
	check(t, live.Accept(ctx, secret, invitation.Email, func(subject, issuer string) (func() error, error) {
		redeemed = subject
		return func() error { return nil }, nil
	}))
	permissions, err := live.Permissions(ctx, redeemed)
	check(t, err)
	if !slices.Equal(permissions, expected) {
		t.Fatal("invitation gained new defaults", permissions)
	}
}

func TestRetireScopedTemplates(t *testing.T) {
	ctx, js := t.Context(), broker(t)
	key, seed := [32]byte{3}, [32]byte{4}
	id, member, staff := uuid.NewString(), uuid.NewString(), uuid.NewString()
	check(t, Bootstrap(ctx, js, key, seed, id))
	s, err := Open(ctx, js, key)
	check(t, err)
	// A previous realm can have a custom "User" with different rights.
	// Both a current assignment and a pending invitation refer to it.
	custom := api.Role{Name: "Old custom", Act: []string{api.URLDisable}, Wide: []string{api.URLDisable}, Delegate: []string{api.Create}}
	check(t, s.AddRole(ctx, id, 1, custom))
	check(t, s.Assign(ctx, id, 2, staff, custom.Name))
	check(t, s.Assign(ctx, id, 3, member, "User"))
	token, err := s.Invite(ctx, id, 4, "existing-01", custom.Name)
	check(t, err)
	tx, err := s.read(ctx)
	check(t, err)
	tx.Schema = 2
	ordinary := tx.Roles["User"]
	ordinary.Name = "Member"
	custom.Name = "User"
	tx.Roles = map[string]api.Role{"Member": ordinary, "User": custom, "Admin": {Name: "Admin", Act: Catalog()}, "Unused": {Name: "Unused", Act: []string{api.Delete}}}
	tx.Members[id] = assignment{Role: "Admin", Grant: initialGrant}
	for subject, name := range map[string]string{staff: "User", member: "Member"} {
		m := tx.Members[subject]
		m.Role = name
		tx.Members[subject] = m
	}
	for k, i := range tx.Invites {
		i.Role = "User"
		tx.Invites[k] = i
	}
	check(t, tx.commit(ctx))
	check(t, Upgrade(ctx, js, key, seed, id))
	check(t, Upgrade(ctx, js, key, seed, id))
	after, err := s.read(ctx)
	check(t, err)
	if after.Revision != tx.Revision+1 || after.Authority.Revision != tx.Authority.Revision || after.Members[staff].Grant != tx.Members[staff].Grant || after.Members[staff].Individual == nil || after.Members[member].Role != "User" {
		t.Fatal("upgrade changed signed grants or retained wrong assignment")
	}
	var recipient string
	check(t, s.Accept(ctx, token, "existing@example.test", func(subject, issuer string) (func() error, error) {
		recipient = subject
		return func() error { return nil }, nil
	}))
	d, err := s.ActionDirectory(ctx, id)
	check(t, err)
	if len(d.Roles) != 1 || !slices.Equal(d.Roles["User"].Act, ordinary.Act) || d.Members[id] != "" {
		t.Fatal("old templates remain or bootstrap is assignable")
	}
	for _, subject := range []string{staff, recipient} {
		role := d.Effective[subject]
		if !slices.Equal(role.Act, custom.Act) || !slices.Equal(role.Wide, custom.Wide) || !slices.Equal(role.Delegate, custom.Delegate) {
			t.Fatal("renaming changed granted access", role)
		}
	}
	check(t, s.Assign(ctx, id, d.Revision, staff, "User"))
	check(t, s.Assign(ctx, id, d.Revision+1, recipient, ""))
	d, err = s.ActionDirectory(ctx, id)
	check(t, err)
	if !slices.Equal(d.Effective[staff].Act, ordinary.Act) || len(d.Effective[staff].Wide)+len(d.Effective[staff].Delegate) != 0 || len(d.Effective[recipient].Act) != 0 {
		t.Fatal("individual grants survived replacement")
	}
}
