// Package api defines the access rights shared by jst.dev services.
package api

import "errors"

const (
	Create      = "articles.create"
	Edit        = "articles.edit"
	Publish     = "articles.publish"
	Delete      = "articles.delete"
	ViewPhos    = "phos.view"
	ManageRoles = "roles.manage"
	Invite      = "users.invite"
	ManageUsers = "users.manage"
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
	Revision             uint64
	Admin                string
	Roles                map[string]Role
	Members              map[string]string
	Inactive, Custom     map[string]bool
	Invitations          map[string]Invitation
	Actions, Delegations []string
}
