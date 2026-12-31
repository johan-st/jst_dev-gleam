// Package api defines the access rights shared by jst.dev services.
package api

import "errors"

// Action names are exact Scion permissions. Resource scope is selected separately.
const (
	Create                 = "article.create"
	ArticleRead            = "article.read"
	Edit                   = "article.edit"
	Publish                = "article.publish"
	Delete                 = "article.delete"
	GameCreate             = "hnefatafl.create"
	GameJoin               = "hnefatafl.join"
	GameLive               = "hnefatafl.live"
	GameMove               = "hnefatafl.move"
	GameRematch            = "hnefatafl.rematch"
	GameWatch              = "hnefatafl.watch"
	GameClose              = "hnefatafl.close"
	GameRevoke             = "hnefatafl.revoke_links"
	URLCreate              = "url.create"
	URLRead                = "url.read"
	URLEdit                = "url.edit"
	URLDisable             = "url.disable"
	URLRestore             = "url.restore"
	URLDelete              = "url.delete"
	ChatRespond            = "chat.respond"
	ChatRequest            = "chat.request"
	ChatRead               = "chat.read"
	ChatSend               = "chat.send"
	ChatHide               = "chat.hide"
	ChatClose              = "chat.close"
	ProfileRead            = "profile.read"
	ProfileEdit            = "profile.edit"
	ProfilePassword        = "profile.password"
	UserRead               = "user.read"
	ManageUsers            = "user.assign"
	Invite                 = "invitation.create"
	RevokeInvite           = "invitation.revoke"
	RoleRead               = "role.read"
	ManageRoles            = "role.create"
	RoleDelete             = "role.delete"
	Notify                 = "notification.send"
	ConfigureNotifications = "notification.configure"
	ViewPhos               = "phos.view"
)

var (
	ErrDenied            = errors.New("insufficient authority")
	ErrInvalid           = errors.New("invalid or conflicting request")
	ErrInvite            = errors.New("invitation unavailable")
	ErrInvitationID      = errors.New("invalid invitation ID")
	ErrInvitationIDTaken = errors.New("invitation ID already in use")
	ErrConflict          = errors.New("access changed, reload and retry")
)

// InviteFailure identifies a rejected link without exposing its secret or label.
type InviteFailure string

const (
	InviteMissing        InviteFailure = "token_missing"
	InviteUnknown        InviteFailure = "token_unknown"
	InviteUsed           InviteFailure = "already_used"
	InviteRevoked        InviteFailure = "revoked"
	InviteExpired        InviteFailure = "expired"
	InviteGrantChanged   InviteFailure = "issuer_grant_changed"
	InvitePermissionLost InviteFailure = "issuer_permission_lost"
	InviteIssuerInactive InviteFailure = "issuer_inactive"
	InviteEmailMismatch  InviteFailure = "legacy_email_mismatch"
	InviteIncomplete     InviteFailure = "invitation_incomplete"
	InviteRoleMissing    InviteFailure = "role_missing"
	InviteRoleDenied     InviteFailure = "role_denied"
)

func (e InviteFailure) Error() string { return string(e) }
func (e InviteFailure) Unwrap() error { return ErrInvite }

// These stages distinguish infrastructure failures from invalid links.
var (
	ErrInviteRead      = errors.New("invitation_read")
	ErrInviteAuthorize = errors.New("issuer_authorization")
	ErrInviteGrant     = errors.New("grant_assignment")
	ErrInvitePrepare   = errors.New("account_preparation")
	ErrInviteClock     = errors.New("clock_check")
	ErrInviteCommit    = errors.New("invitation_commit")
	ErrInviteSave      = errors.New("account_save")
	ErrInviteCleanup   = errors.New("grant_cleanup")
)

// Role is an immutable template. Only a signed Scion grant conveys authority.
type Role struct {
	Name          string
	Act, Delegate []string
	// Wide selects the service-wide scope for acting keys that also have a personal scope.
	Wide []string
}

// Invitation is safe to list. The one-time link is returned separately.
type Invitation struct {
	ID, Role, Issuer string
	// Reference is the inviter's private label. ID is the internal revocation key.
	Reference string `json:",omitempty"`
	// Email is set only on outstanding invitations issued before custom IDs.
	Email   string `json:",omitempty"`
	Expires int64
}

// Directory is the caller's view of assignments and pending invitations.
type Directory struct {
	Revision uint64
	Admin    string
	Roles    map[string]Role
	Members  map[string]string
	// Effective contains current grants by subject only on the actions screen.
	Effective        map[string]Role
	Inactive, Custom map[string]bool
	Invitations      map[string]Invitation
	// InvitationIDs maps account IDs to private references for the People view.
	InvitationIDs              map[string]string
	Actions, Delegations, Wide []string
	GameGuests, ChatGuests     []string
}
