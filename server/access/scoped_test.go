package access

import (
	"errors"
	"slices"
	"testing"
	"time"

	"scion/opgrant"

	"github.com/google/uuid"

	"jst_dev/server/access/api"
)

func TestMemberScopesAndIndependentManagement(t *testing.T) {
	s, _, operator := fixture(t)
	ctx := t.Context()
	var id string
	token, err := s.Invite(ctx, operator, 1, "new@example.test", "")
	check(t, err)
	check(t, s.Accept(ctx, token, "new@example.test", func(subject, issuer string) (func() error, error) {
		id = subject
		return func() error { return nil }, nil
	}))
	tx, err := s.read(ctx)
	check(t, err)
	m := tx.Members[id]
	if m.Role != "User" || len(tx.Issued[m.Grant]) != 8 || len(tx.actions(ctx, id)) != 23 || len(tx.wide(ctx, id)) != 0 {
		t.Fatalf("unexpected default %#v / %v", m, tx.actions(ctx, id))
	}
	principal := opgrant.Principal{SubjectID: id, SessionExpiresAt: uint64(time.Now().Unix()) + 600}
	verify := func(allowed bool, action string, path ...string) {
		t.Helper()
		err := s.Authorize(ctx, principal, path, []byte("operation"), action)
		if allowed && err != nil || !allowed && !errors.Is(err, api.ErrDenied) {
			t.Fatalf("%s %v allowed=%t err=%v", action, path, allowed, err)
		}
	}
	for _, service := range Services() {
		for _, c := range service.Choices {
			if c.User != "" {
				verify(true, c.Action, scopeFor(c.User, id).Path...)
			}
			if c.Admin != "" {
				verify(false, c.Action, scopeFor(c.Admin, id).Path...)
			}
			if tx.mayGrant(ctx, id, api.Role{Act: []string{c.Action}}) {
				t.Fatal("implicit delegation", c.Action)
			}
		}
	}
	verify(true, api.URLDisable, "url", id, "abc")
	verify(false, api.URLDisable, "url", operator, "abc")
	verify(false, api.URLDisable, "url", id+"-other", "abc")
	verify(false, api.URLDisable, "url", id, "*")
	verify(false, api.ProfileRead, "profile", id, "subpath")
	verify(false, api.ProfileRead, "profile", operator)
	verify(false, api.GameMove, "game", "other", "abc")
	verify(false, api.Notify, "notification", "other")
	verify(false, api.ChatRequest, "chat", "request", operator, "abc")

	for _, bad := range []api.Role{
		{Name: "Orphan", Act: []string{api.URLRead}, Wide: []string{api.URLDisable}},
		{Name: "Profile", Act: []string{api.ProfileRead}, Wide: []string{api.ProfileRead}},
		{Name: "Unknown", Act: []string{"url.disable_any"}},
	} {
		if err = s.AddRole(ctx, operator, 3, bad); !errors.Is(err, api.ErrInvalid) {
			t.Fatal("invalid scope accepted", err)
		}
	}
	check(t, s.AddRole(ctx, operator, 3, api.Role{Name: "Moderator", Act: []string{api.URLDisable}, Wide: []string{api.URLDisable}, Delegate: []string{api.GameLive}}))
	check(t, s.Assign(ctx, operator, 4, id, "Moderator"))
	verify(true, api.URLDisable, "url", operator, "abc")
	verify(false, api.URLRestore, "url", id, "abc")
	verify(false, api.URLEdit, "url", operator, "abc")
	verify(false, api.GameLive, "game", "hnefatafl", "abc")
	current, err := s.read(ctx)
	check(t, err)
	if !current.mayGrant(ctx, id, api.Role{Act: []string{api.GameLive}}) || current.mayGrant(ctx, id, api.Role{Act: []string{api.URLDisable}}) {
		t.Fatal("delegation crossed scopes")
	}
	for _, g := range tx.Issued[m.Grant] {
		if current.Authority.Grants[g].Terminal == nil {
			t.Fatal("old member grant still live", g)
		}
	}
	management := bootstrapGrants()
	management.Name = "All actions"
	management.Delegate = nil
	check(t, s.AddRole(ctx, operator, 5, management))
	check(t, s.Assign(ctx, operator, 6, id, management.Name))
	verify(true, api.ConfigureNotifications, "notification", "contact")
	verify(true, api.ViewPhos, "phos", "dashboard")
	verify(false, api.ProfileEdit, "profile", operator)
	if _, err = s.Invite(ctx, id, 7, "second@example.test", "User"); !errors.Is(err, api.ErrDenied) {
		t.Fatal("Admin implicitly delegated", err)
	}
	if err = s.Assign(ctx, id, 7, uuid.NewString(), "User"); !errors.Is(err, api.ErrDenied) {
		t.Fatal("Admin implicitly assigned", err)
	}
	check(t, s.Assign(ctx, operator, 7, id, ""))
	got, err := s.Permissions(ctx, id)
	check(t, err)
	if len(got) != 0 {
		t.Fatal("grants survived removal", got)
	}
}

func TestCatalogCoversEachCheckboxOnce(t *testing.T) {
	seen := map[string]bool{}
	cells := 0
	for _, service := range Services() {
		for _, choice := range service.Choices {
			if seen[choice.Action] || choice.Delegate == "" || choice.User == "" && choice.Admin == "" {
				t.Fatal("invalid choice", choice)
			}
			seen[choice.Action] = true
			for _, p := range []string{choice.User, choice.Admin, choice.Delegate} {
				if p != "" {
					cells++
				}
			}
			if slices.Contains(presets()["User"].Act, choice.Action) != (choice.User != "") {
				t.Fatal("inconsistent User", choice.Action)
			}
		}
	}
	if len(Services()) != 7 || len(seen) != 38 || cells != 86 {
		t.Fatal(len(seen), cells)
	}
}

func TestPartialAssignmentRollsBack(t *testing.T) {
	s, _, operator := fixture(t)
	ctx := t.Context()
	lead, member := uuid.NewString(), uuid.NewString()
	check(t, s.AddRole(ctx, operator, 1, api.Role{Name: "Lead", Act: []string{api.ManageUsers}, Delegate: []string{api.Create}}))
	check(t, s.AddRole(ctx, operator, 2, api.Role{Name: "Writer", Act: []string{api.Create}}))
	check(t, s.AddRole(ctx, operator, 3, api.Role{Name: "Writer and links", Act: []string{api.Create, api.URLRead}}))
	check(t, s.Assign(ctx, operator, 4, lead, "Lead"))
	check(t, s.Assign(ctx, lead, 5, member, "Writer"))
	before, err := s.read(ctx)
	check(t, err)
	// The issuer can revoke the Writer grant and issue the new article
	// grant, but lacks delegation for the second resource.
	if err = s.Assign(ctx, lead, 6, member, "Writer and links"); !errors.Is(err, api.ErrDenied) {
		t.Fatal("expected second scope to fail", err)
	}
	after, err := s.read(ctx)
	check(t, err)
	if after.Revision != before.Revision || after.Members[member] != before.Members[member] ||
		after.Authority.Revision != before.Authority.Revision || !slices.Equal(after.actions(ctx, member), []string{api.Create}) {
		t.Fatal("partial reassignment survived failed issuance")
	}
}
