package access

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	ns "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access/api"
)

func fixture(t *testing.T) (*Store, jetstream.JetStream, string) {
	t.Helper()
	js := broker(t)
	var key, seed [32]byte
	rand.Read(key[:])
	rand.Read(seed[:])
	id := uuid.NewString()
	check(t, Bootstrap(t.Context(), js, key, seed, id))
	s, err := Open(t.Context(), js, key)
	check(t, err)
	return s, js, id
}

func broker(t *testing.T) jetstream.JetStream {
	t.Helper()
	n, err := ns.NewServer(&ns.Options{JetStream: true, StoreDir: t.TempDir(), DontListen: true, NoSigs: true, NoLog: true})
	check(t, err)
	go n.Start()
	t.Cleanup(func() { n.Shutdown(); n.WaitForShutdown() })
	if !n.ReadyForConnections(5 * time.Second) {
		t.Fatal("broker not ready")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(n))
	check(t, err)
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	check(t, err)
	return js
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestBootstrap(t *testing.T) {
	s, js, id := fixture(t)
	ctx := t.Context()
	d, err := s.Directory(ctx, id)
	check(t, err)
	if d.Revision != 1 || d.Admin != id || d.Members[id] != "" || len(d.Roles) != 1 || d.Roles["User"].Name != "User" || d.Custom["User"] || !slices.Equal(d.Actions, Catalog()) || !slices.Equal(d.Delegations, Catalog()) {
		t.Fatal(d)
	}
	for _, old := range []string{"Member", "Author", "Editor", "Observer", "Admin"} {
		if err := s.Assign(ctx, id, 1, uuid.NewString(), old); !errors.Is(err, api.ErrInvalid) {
			t.Fatal("retired role assignable", old, err)
		}
		if _, err := s.Invite(ctx, id, 1, "new-member", old); !errors.Is(err, api.ErrInvalid) {
			t.Fatal("retired role offered", old, err)
		}
	}
	if err := s.RemoveRole(ctx, id, 1, "User"); !errors.Is(err, api.ErrInvalid) {
		t.Fatal("removed built-in User", err)
	}
	for _, stranger := range []string{"johan-st", root, uuid.NewString()} {
		got, err := s.Permissions(ctx, stranger)
		check(t, err)
		if len(got) != 0 {
			t.Fatal("unexpected rights", stranger, got)
		}
	}
	if err := Bootstrap(ctx, js, s.key, [32]byte{1}, uuid.NewString()); !errors.Is(err, api.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := Open(ctx, js, [32]byte{1}); err == nil {
		t.Fatal("wrong key accepted")
	}
	if err := s.Assign(ctx, id, 1, id, ""); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
}

func TestRolesAndRevocation(t *testing.T) {
	s, js, id := fixture(t)
	ctx := t.Context()
	other, err := Open(ctx, js, s.key)
	check(t, err)
	lead, writer := uuid.NewString(), uuid.NewString()
	ordinary := presets()["User"].Act
	check(t, s.AddRole(ctx, id, 1, api.Role{Name: "Team lead", Act: []string{api.Invite, api.ManageUsers}, Delegate: ordinary}))
	check(t, s.Assign(ctx, id, 2, lead, "Team lead"))
	if err = s.Assign(ctx, id, 2, writer, "Team lead"); !errors.Is(err, api.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	d, err := other.Directory(ctx, lead)
	check(t, err)
	if slices.Contains(d.Actions, api.Edit) || !slices.Contains(d.Delegations, api.Edit) {
		t.Fatal(d)
	}
	if err = s.Assign(ctx, lead, 3, id, ""); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	if err = s.Assign(ctx, lead, 3, writer, "Team lead"); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	check(t, other.Assign(ctx, lead, 3, writer, "User"))
	report, err := s.ActionDirectory(ctx, id)
	check(t, err)
	if report.Revision != 4 || !slices.Equal(report.Effective[writer].Act, ordinary) ||
		slices.Contains(report.Effective[lead].Act, api.Edit) || !slices.Contains(report.Effective[lead].Delegate, api.Edit) {
		t.Fatal("actions and delegations must be evaluated separately", report.Effective)
	}
	if _, err = s.Invite(ctx, lead, 4, "editor-01", "Team lead"); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	if _, err = s.Directory(ctx, writer); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	p, err := s.Permissions(ctx, writer)
	check(t, err)
	if !slices.Equal(p, ordinary) {
		t.Fatal(p)
	}
	link, err := s.Invite(ctx, lead, 4, "writer-01", "User")
	check(t, err)
	check(t, s.Assign(ctx, id, 5, lead, "User"))
	report, err = other.ActionDirectory(ctx, id)
	check(t, err)
	if report.Members[writer] != "User" || len(report.Effective[writer].Act) != 0 ||
		len(report.Effective[lead].Delegate) != 0 {
		t.Fatal("revoked authority shown as effective", report.Effective)
	}
	p, err = other.Permissions(ctx, writer)
	check(t, err)
	if len(p) != 0 {
		t.Fatal("downstream authority survived", p)
	}
	if err = other.Accept(ctx, link, "writer@example.test", nil); !errors.Is(err, api.ErrInvite) {
		t.Fatal(err)
	}
}

func TestActionDirectoryPrivacy(t *testing.T) {
	s, _, admin := fixture(t)
	ctx := t.Context()
	inviter := uuid.NewString()
	check(t, s.AddRole(ctx, admin, 1, api.Role{Name: "Inviter", Act: []string{api.Invite}, Delegate: []string{api.ViewPhos}}))
	check(t, s.Assign(ctx, admin, 2, inviter, "Inviter"))
	report, err := s.ActionDirectory(ctx, inviter)
	check(t, err)
	if len(report.Members) != 0 || len(report.Effective) != 0 || report.Admin != "" ||
		!slices.Equal(report.Actions, []string{api.Invite}) || !slices.Equal(report.Delegations, []string{api.ViewPhos}) {
		t.Fatal("inviter should see only their own effective rights")
	}
	if _, err := s.ActionDirectory(ctx, uuid.NewString()); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("unexpected directory access: %v", err)
	}
}

func TestInvitationID(t *testing.T) {
	s, js, admin := fixture(t)
	ctx := t.Context()
	for _, invalid := range []string{"", "  ", "two\nlines", strings.Repeat("a", 65)} {
		if _, err := s.Invite(ctx, admin, 1, invalid, "User"); !errors.Is(err, api.ErrInvitationID) {
			t.Fatalf("invalid ID %q: %v", invalid, err)
		}
	}
	token, err := s.Invite(ctx, admin, 1, "  Member-042  ", "User")
	check(t, err)
	other, err := Open(ctx, js, s.key)
	check(t, err)
	rejectDuplicate := func(revision uint64) {
		t.Helper()
		if _, err := other.Invite(ctx, admin, revision, "member-042", "User"); !errors.Is(err, api.ErrInvitationIDTaken) {
			t.Fatal("duplicate reference", err)
		}
	}
	rejectDuplicate(2)
	_, err = other.Invite(ctx, admin, 2, "Member-043", "User")
	check(t, err)
	d, err := s.Directory(ctx, admin)
	check(t, err)
	if len(d.Invitations) != 2 || len(d.InvitationIDs) != 0 {
		t.Fatal("expected two pending invitations")
	}
	for id, invitation := range d.Invitations {
		if invitation.Email != "" || invitation.Reference == id || invitation.Reference == "" {
			t.Fatal("incorrect pending invitation", invitation)
		}
	}
	var member string
	check(t, s.Accept(ctx, token, "chosen@example.test", func(id, issuer string) (func() error, error) {
		member = id
		return func() error { return nil }, nil
	}))
	rejectDuplicate(4)
	check(t, other.Assign(ctx, admin, 4, member, ""))
	rejectDuplicate(5)
	d, err = s.ActionDirectory(ctx, admin)
	check(t, err)
	if d.InvitationIDs[member] != "Member-042" || len(d.Invitations) != 1 || d.Members[member] != "" {
		t.Fatal("lost reference after removing role")
	}
	check(t, s.AddRole(ctx, admin, 5, api.Role{Name: "Reader", Act: []string{api.UserRead}}))
	check(t, s.Assign(ctx, admin, 6, member, "Reader"))
	d, err = other.Directory(ctx, member)
	check(t, err)
	if d.InvitationIDs[member] != "" {
		t.Fatal("invitee can see their private reference")
	}
	d, err = other.Directory(ctx, admin)
	check(t, err)
	if d.InvitationIDs[member] != "Member-042" {
		t.Fatal("lost reference after reassignment")
	}
}

func TestSingleUse(t *testing.T) {
	s, js, id := fixture(t)
	ctx := t.Context()
	other, err := Open(ctx, js, s.key)
	check(t, err)
	email := "viewer@example.test"
	token, err := s.Invite(ctx, id, 1, "viewer-01", "User")
	check(t, err)
	var saved atomic.Int32
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	done := make(chan error, 2)
	prepare := func(id, issuer string) (func() error, error) {
		ready <- struct{}{}
		<-start
		return func() error { saved.Add(1); return nil }, nil
	}
	for i, a := range []*Store{s, other} {
		email := []string{"one@example.test", "two@example.test"}[i]
		go func() { done <- a.Accept(ctx, token, email, prepare) }()
	}
	for range 2 {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			close(start)
			t.Fatal("prepare timed out")
		}
	}
	close(start)
	a, b := <-done, <-done
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, api.ErrConflict) || saved.Load() != 1 {
		t.Fatal(a, b, saved.Load())
	}
	if err = s.Accept(ctx, token, email, nil); !errors.Is(err, api.InviteUsed) || !errors.Is(err, api.ErrInvite) {
		t.Fatal(err)
	}
}

func TestExpiredAndCancelled(t *testing.T) {
	s, _, id := fixture(t)
	ctx := context.Background()
	email := "new@example.test"
	link, err := s.Invite(ctx, id, 1, "Fresh-01", "User")
	check(t, err)
	d, err := s.Directory(ctx, id)
	check(t, err)
	for key := range d.Invitations {
		check(t, s.Cancel(ctx, id, 2, key))
	}
	if err = s.Accept(ctx, link, email, nil); !errors.Is(err, api.InviteRevoked) {
		t.Fatal(err)
	}
	link, err = s.Invite(ctx, id, 3, "fresh-01", "User")
	check(t, err)
	now := time.Now().Add(24 * time.Hour)
	s.now = func() time.Time { return now }
	if err = s.Accept(ctx, link, email, nil); !errors.Is(err, api.InviteExpired) {
		t.Fatal(err)
	}
	_, err = s.Invite(ctx, id, 4, "Fresh-01", "User")
	check(t, err)
	if err = s.Accept(ctx, link, email, nil); !errors.Is(err, api.InviteExpired) {
		t.Fatal("lost expiry reason after reissue", err)
	}
	now = now.Add(-time.Hour)
	if _, err = s.Permissions(ctx, id); err == nil {
		t.Fatal("clock rollback accepted")
	}
}

func TestFailedRegistrationDoesNotRetainGrant(t *testing.T) {
	s, _, id := fixture(t)
	ctx := t.Context()
	email := "invite@example.test"
	token, err := s.Invite(ctx, id, 1, "member-failed", "User")
	check(t, err)
	failure := errors.New("Who write failed")
	var account string
	err = s.Accept(ctx, token, email, func(newID, issuer string) (func() error, error) {
		account = newID
		return func() error { return failure }, nil
	})
	if !errors.Is(err, failure) || !errors.Is(err, api.ErrInviteSave) {
		t.Fatal(err)
	}
	p, err := s.Permissions(ctx, account)
	check(t, err)
	if len(p) != 0 {
		t.Fatal("failed registration retained grants")
	}
	if err = s.Accept(ctx, token, email, nil); !errors.Is(err, api.ErrInvite) {
		t.Fatal("replayed failed invitation", err)
	}
}

func TestTemplatesCannotEscalateOrChangeUnderAnInvite(t *testing.T) {
	s, _, id := fixture(t)
	ctx := t.Context()
	for _, r := range []api.Role{
		{Name: "user", Act: []string{api.Edit}},
		{Name: "Unknown", Act: []string{"all.permissions"}},
		{Name: "Broken", Delegate: []string{api.Edit, api.Edit}},
	} {
		if err := s.AddRole(ctx, id, 1, r); !errors.Is(err, api.ErrInvalid) {
			t.Fatal(err)
		}
	}
	check(t, s.AddRole(ctx, id, 1, api.Role{Name: "Manager", Act: []string{api.ManageRoles, api.Invite}, Delegate: []string{api.Edit}}))
	user := uuid.NewString()
	check(t, s.Assign(ctx, id, 2, user, "Manager"))
	if err := s.AddRole(ctx, user, 3, api.Role{Name: "Elevated", Delegate: []string{api.ManageUsers}}); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	check(t, s.AddRole(ctx, user, 3, api.Role{Name: "Copy editor", Act: []string{api.Edit}}))
	_, err := s.Invite(ctx, user, 4, "editor-01", "Copy editor")
	check(t, err)
	if err = s.RemoveRole(ctx, id, 5, "Copy editor"); !errors.Is(err, api.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAlteredAuthorityFailsClosed(t *testing.T) {
	s, _, id := fixture(t)
	ctx := t.Context()
	if _, err := s.kv.Put(ctx, head, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Permissions(ctx, id); err == nil || len(p) != 0 {
		t.Fatal("accepted corrupt authority")
	}
}
