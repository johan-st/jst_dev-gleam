package web

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"

	rights "jst_dev/server/access/api"
	whoAPI "jst_dev/server/who/api"
)

type joinProblem struct {
	status  int
	reason  string
	message string
	retry   bool
}

// Only these fixed codes and messages may leave the handler. In particular,
// never log a form, link, invitation ID, submitted identity or raw error.
var registrationMessages = map[whoAPI.RegistrationError]string{
	whoAPI.UsernameRequired:     "Enter a username.",
	whoAPI.UsernameInvalid:      "Use 2–40 characters for your username. Start with a letter (A–Z) or number. You can also use dots, hyphens and underscores after the first character.",
	whoAPI.UsernameTaken:        "That username is taken. Choose another username.",
	whoAPI.PasswordRequired:     "Enter a password with at least 8 characters, a number and a special character.",
	whoAPI.PasswordShort:        "Your password is too short. Use at least 8 characters, including a number and a special character.",
	whoAPI.PasswordNeedsNumber:  "Include at least one number in your password.",
	whoAPI.PasswordNeedsSpecial: "Include at least one special character such as !, # or + in your password.",
	whoAPI.PasswordNeedsBoth:    "Include a number and a special character such as !, # or + in your password.",
	whoAPI.PasswordLong:         "Your password is too long. Use fewer characters.",
	whoAPI.EmailInvalid:         "Enter a valid email address or leave it blank.",
	whoAPI.EmailTaken:           "That email address is unavailable. Use another address or leave it blank.",
	whoAPI.FirstNameInvalid:     "Use up to 100 printable characters for your first name or leave it blank.",
	whoAPI.LastNameInvalid:      "Use up to 100 printable characters for your last name or leave it blank.",
	whoAPI.BirthdayInvalid:      "Enter a valid birthday or leave it blank.",
	whoAPI.BirthdayFuture:       "Your birthday cannot be in the future. Correct it or leave it blank.",
}

var invitationMessages = map[rights.InviteFailure]string{
	rights.InviteMissing:        "The invitation code is missing. Open the full link you received.",
	rights.InviteUnknown:        "We don't recognize this invitation. Open the original link or ask for a new one.",
	rights.InviteUsed:           "This invitation has already been used. Sign in if you created an account, or contact the person who invited you.",
	rights.InviteRevoked:        "This invitation was revoked. Ask for a new link.",
	rights.InviteExpired:        "This invitation has expired. Ask for a new link.",
	rights.InviteGrantChanged:   "The sender's permissions have changed. Ask for a new invitation.",
	rights.InvitePermissionLost: "The sender can no longer issue this invitation. Ask for a new link.",
	rights.InviteIssuerInactive: "The sender's account is no longer active. Contact the site administrator.",
	rights.InviteEmailMismatch:  "This invitation requires the email address it was issued for. Enter that address.",
	rights.InviteIncomplete:     "This invitation is incomplete. Ask for a new link.",
	rights.InviteRoleMissing:    "The invited role no longer exists. Ask for a new invitation.",
	rights.InviteRoleDenied:     "The sender can no longer assign this role. Ask for a new invitation.",
}

var errIssuerLookup = errors.New("issuer_lookup")

func explainJoin(err error) joinProblem {
	// Once the link is spent a failed write can be ambiguous, even on timeout.
	if errors.Is(err, rights.ErrInviteSave) {
		reason := "account_save"
		if errors.Is(err, rights.ErrInviteCleanup) {
			reason = "account_save_and_grant_cleanup"
		}
		return joinProblem{503, reason, "We couldn't confirm account creation. Contact the person who invited you before trying again.", false}
	}
	if field, ok := errors.AsType[whoAPI.RegistrationError](err); ok {
		if message, known := registrationMessages[field]; known {
			return joinProblem{400, string(field), message, true}
		}
	}
	if link, ok := errors.AsType[rights.InviteFailure](err); ok {
		if message, known := invitationMessages[link]; known {
			return joinProblem{400, string(link), message, link == rights.InviteEmailMismatch}
		}
	}
	if errors.Is(err, rights.ErrConflict) {
		return joinProblem{409, "revision_conflict", "Access changed while you were signing up. Try submitting again.", true}
	}
	reason := "unexpected"
	for _, stage := range []error{errIssuerLookup, rights.ErrInviteRead, rights.ErrInviteAuthorize, rights.ErrInviteGrant, rights.ErrInvitePrepare, rights.ErrInviteClock, rights.ErrInviteCommit} {
		if errors.Is(err, stage) {
			reason = stage.Error()
			break
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		reason += "_timeout"
	} else if errors.Is(err, context.Canceled) {
		reason += "_canceled"
	}
	return joinProblem{503, reason, "We couldn't finish checking your invitation. Wait a moment and try again.", true}
}

func (m Management) rejectJoin(w http.ResponseWriter, r *http.Request, problem joinProblem) {
	ref := rand.Text()[:10]
	if e := eventFor(r.Context()); e != nil {
		e.reference, e.reason = ref, problem.reason
	}
	log := m.inviteLog.Warn
	if problem.status >= 500 {
		log = m.inviteLog.Error
	}
	log("invitation_failed operation=accept status=%d reason=%s ref=%s", problem.status, problem.reason, ref)
	writeAccess(w, problem.status, managementPage{Tab: "join", RetryJoin: problem.retry, Problem: problem.message + " Reference " + ref + "."})
}

func (m Management) logIssueFailure(r *http.Request, err error) {
	reason := "unavailable"
	switch {
	case errors.Is(err, rights.ErrInvitationID):
		reason = "invalid_id"
	case errors.Is(err, rights.ErrInvitationIDTaken):
		reason = "id_taken"
	case errors.Is(err, rights.ErrConflict):
		reason = "revision_conflict"
	case errors.Is(err, rights.ErrDenied):
		reason = "permission_denied"
	case errors.Is(err, rights.ErrInvalid):
		reason = "invalid_request"
	}
	eventFor(r.Context()).fail(reason)
	m.inviteLog.Warn("invitation_failed operation=create reason=%s", reason)
}

func (m Management) join(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	f := r.PostForm
	email := strings.ToLower(strings.TrimSpace(f.Get("email")))
	err := m.Grants.Accept(ctx, f.Get("token"), email, func(id, issuer string) (func() error, error) {
		active, err := m.Users.AccountActive(ctx, issuer)
		if err != nil {
			return nil, errors.Join(errIssuerLookup, err)
		}
		if !active {
			return nil, rights.InviteIssuerInactive
		}
		return m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{
			Username: f.Get("username"), Email: email, Password: f.Get("password"),
			FirstName: f.Get("first_name"), LastName: f.Get("last_name"), Birthday: f.Get("birthday"),
		})
	})
	if err != nil {
		m.rejectJoin(w, r, explainJoin(err))
		return
	}
	writeAccess(w, http.StatusOK, managementPage{Tab: "join", Notice: "Account created. You can now sign in."})
}
