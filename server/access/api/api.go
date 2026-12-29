// Package api defines the access rights shared by jst.dev services.
package api

import "errors"

const (
	Create          = "articles.create"
	Edit            = "articles.edit"
	Publish         = "articles.publish"
	Delete          = "articles.delete"
	ChatClose       = "chat.close"
	ChatRead        = "chat.read"
	ChatRequest     = "chat.request"
	ChatRespond     = "chat.respond"
	ChatSend        = "chat.send"
	GameCreate      = "hnefatafl.create"
	GameJoin        = "hnefatafl.join"
	GameLive        = "hnefatafl.live"
	GameMove        = "hnefatafl.move"
	GameRematch     = "hnefatafl.rematch"
	GameWatch       = "hnefatafl.watch"
	ViewPhos        = "phos.view"
	ProfileEdit     = "profile.edit"
	ProfilePassword = "profile.password"
	ProfileRead     = "profile.read"
	ManageRoles     = "roles.manage"
	URLCreate       = "urls.create"
	URLDelete       = "urls.delete"
	URLEdit         = "urls.edit"
	Invite          = "users.invite"
	ManageUsers     = "users.manage"
)

var (
	ErrDenied   = errors.New("insufficient authority")
	ErrInvalid  = errors.New("invalid or conflicting request")
	ErrInvite   = errors.New("invitation unavailable")
	ErrConflict = errors.New("access changed, reload and retry")
)

// Role is an immutable template. Only a signed Scion grant conveys authority.
type Role struct {
	Name          string
	Act, Delegate []string
}

// Invitation is safe to list. The one-time link is returned separately.
type Invitation struct {
	ID, Email, Role, Issuer string
	Expires                 int64
}

// Directory is the caller's view of assignments and pending invitations.
type Directory struct {
	Revision uint64
	Admin    string
	Roles    map[string]Role
	Members  map[string]string
	// Effective contains current grants by subject only on the actions screen.
	Effective            map[string]Role
	Inactive, Custom     map[string]bool
	Invitations          map[string]Invitation
	Actions, Delegations []string
	GameGuests           []string
	ChatGuests           []string
}
