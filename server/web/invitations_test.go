package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	rights "jst_dev/server/access/api"
)

func TestInvitationDiagnostics(t *testing.T) {
	site, m, _ := accessSite(t)
	request, login := testBrowser(t, site)
	_, owner := login("johan-st")
	token, err := m.Grants.Invite(t.Context(), owner, 1, "private-label", "User")
	if err != nil {
		t.Fatal(err)
	}
	logs, err := site.nc.SubscribeSync("log.local-test.warn")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Unsubscribe()
	refPattern := regexp.MustCompile(`Reference ([A-Z2-7]{10})\.$`)
	seen := map[string]bool{}
	check := func(body, reason, message string, retry bool) {
		t.Helper()
		w := request("POST", "/join/accept", nil, body, 400)
		var page managementPage
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		match := refPattern.FindStringSubmatch(page.Problem)
		if len(match) != 2 || seen[match[1]] || page.Tab != "join" || page.RetryJoin != retry || !strings.Contains(page.Problem, message) {
			t.Fatalf("incorrect response for %s: %q, retry=%t", reason, page.Problem, page.RetryJoin)
		}
		seen[match[1]] = true
		msg, err := logs.NextMsg(2 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		want := "invitation_failed operation=accept status=400 reason=" + reason + " ref=" + match[1]
		if string(msg.Data) != want {
			t.Errorf("expected only the safe failure fields for %s", reason)
		}
		for _, private := range []string{token, "private-label", samplePassword, "private-user", "@example.test", "PrivateName", "1990-04-03"} {
			if strings.Contains(w.Body.String(), private) {
				t.Fatal("response contains private data")
			}
		}
	}
	check("bad=%ZZ", "form_invalid", "read the form", false)
	check("username="+strings.Repeat("x", 8192), "form_too_large", "too large", false)
	form := func() url.Values {
		return url.Values{"token": {token}, "username": {"private-user"}, "password": {samplePassword},
			"first_name": {"PrivateName"}, "birthday": {"1990-04-03"}, "email": {"private@example.test"}}
	}
	for _, tc := range []struct{ field, value, reason, message string }{
		{"token", "", "token_missing", "missing"},
		{"token", "bogus", "token_unknown", "original link"},
		{"username", " ", "username_required", "Enter a username"},
		{"username", "_invalid", "username_invalid", "2–40"},
		{"username", "JOHAN-ST", "username_taken", "username is taken"},
		{"password", "", "password_required", "Enter a password"},
		{"password", "short", "password_too_short", "too short"},
		{"password", "ååååå1!", "password_too_short", "too short"},
		{"password", "abcdefgh", "password_missing_number_and_special", "number and a special"},
		{"password", "abcdefg!", "password_missing_number", "one number"},
		{"password", "abcdefg1", "password_missing_special", "one special character"},
		{"password", strings.Repeat("x", 257), "password_too_long", "too long"},
		{"email", "bad", "email_invalid", "valid email"},
		{"email", "JOHAN-ST@example.test", "email_taken", "another address"},
		{"first_name", "a\x00b", "first_name_invalid", "first name"},
		{"last_name", strings.Repeat("x", 101), "last_name_invalid", "last name"},
		{"birthday", "1999-02-29", "birthday_invalid", "valid birthday"},
		{"birthday", "2999-01-01", "birthday_future", "future"},
	} {
		f := form()
		f.Set(tc.field, tc.value)
		check(f.Encode(), tc.reason, tc.message, tc.field != "token")
	}
	request("POST", "/join/accept", nil, form().Encode(), 200)
	check(form().Encode(), "already_used", "already been used", false)
}

func TestJoinServiceFailures(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		reason string
		retry  bool
	}{
		{rights.InviteEmailMismatch, 400, "legacy_email_mismatch", true},
		{rights.InviteRevoked, 400, "revoked", false},
		{rights.InviteExpired, 400, "expired", false},
		{errors.Join(rights.ErrInviteCommit, rights.ErrConflict), 409, "revision_conflict", true},
		{errors.Join(rights.ErrInviteRead, context.DeadlineExceeded), 503, "invitation_read_timeout", true},
		{errors.Join(rights.ErrInviteSave, context.DeadlineExceeded), 503, "account_save", false},
		{errors.Join(rights.ErrInviteSave, rights.ErrInviteCleanup, rights.ErrConflict), 503, "account_save_and_grant_cleanup", false},
	} {
		got := explainJoin(errors.Join(tc.err, errors.New("private-value")))
		if got.status != tc.status || got.reason != tc.reason || got.retry != tc.retry || strings.Contains(got.message, "private-value") {
			t.Errorf("%s: %+v", tc.reason, got)
		}
	}
}
