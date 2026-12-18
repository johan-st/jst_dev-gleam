package api

import (
	"fmt"
	"net/mail"
	"strings"

	"github.com/golang-jwt/jwt"
)

// the NATS subject used by this package
var Subj = struct {
	// users
	UserGroup  string
	UserCreate string
	UserGet    string
	UserUpdate string
	UserDelete string
	// permissions
	PermissionsGroup  string
	PermissionsList   string
	PermissionsGrant  string
	PermissionsRevoke string
	PermissionsCheck  string
	// auth
	AuthGroup   string
	AuthLogin   string
	AuthRefresh string
}{
	// users
	UserGroup:  "svc.who.users",
	UserCreate: "create",
	UserGet:    "get",
	UserUpdate: "update",
	UserDelete: "delete",
	// permissions
	PermissionsGroup:  "svc.who.permissions",
	PermissionsList:   "list",
	PermissionsGrant:  "grant",
	PermissionsRevoke: "revoke",
	PermissionsCheck:  "check",
	// auth
	AuthGroup:   "svc.who.auth",
	AuthLogin:   "login",
	AuthRefresh: "refresh",
}

// USER
type User struct {
	Version     int
	ID          string
	Revision    uint64
	Username    string
	Email       string
	Permissions Permissions
}

type UserFullResponse struct {
	ID          string      `json:"id"`
	Revision    uint64      `json:"revision"`
	Username    string      `json:"username"`
	Email       string      `json:"email"`
	Permissions Permissions `json:"permissions"`
}

type UserCreateRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (u UserCreateRequest) Validate() error {
	if u.Username == "" {
		return fmt.Errorf("username is required")
	}
	if u.Email == "" {
		return fmt.Errorf("email is required")
	}
	if u.Password == "" {
		return fmt.Errorf("password is required")
	}

	email := strings.TrimSpace(u.Email)
	_, err := mail.ParseAddress(email)
	if err != nil {
		return fmt.Errorf("invalid email format: %v", err)
	}

	return nil
}

type UserGetRequest struct {
	ID       string `json:"id,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
}

func (u UserGetRequest) Validate() error {
	if u.ID == "" && u.Username == "" && u.Email == "" {
		return fmt.Errorf("id, username or email is required")
	}
	return nil
}

type UserUpdateRequest struct {
	ID          string `json:"id"`
	Revision    uint64 `json:"revision,omitempty"`
	Username    string `json:"username,omitempty"`
	Email       string `json:"email,omitempty"`
	Password    string `json:"password,omitempty"`
	OldPassword string `json:"oldPassword,omitempty"`
}

func (u UserUpdateRequest) Validate() error {
	if u.ID == "" {
		return fmt.Errorf("id is required")
	}
	if u.Username == "" && u.Email == "" && u.Password == "" {
		return fmt.Errorf("nothing to update")
	}
	if u.Password != "" && u.OldPassword == "" {
		return fmt.Errorf("old password is required when password is provided")
	}
	return nil
}

type UserUpdateResponse struct {
	ID              string `json:"id"`
	Revision        uint64 `json:"revision"`
	Username        string `json:"username"`
	Email           string `json:"email"`
	PasswordChanged bool   `json:"passwordChanged"`
}

type UserDeleteRequest struct {
	ID string `json:"id"`
}

func (u UserDeleteRequest) Validate() error {
	if u.ID == "" {
		return fmt.Errorf("id is required")
	}
	return nil
}

type UserDeleteResponse struct {
	IdDeleted string `json:"deleted_id"`
}

// Permission represents actions that are allowed for the resource.
type Permission string
type Permissions []Permission

const (
	// post
	PermissionPostEditAny Permission = "post_edit_any"
	// PermissionPostViewAny   Permission = "post_view_any"
	// PermissionPostDeleteAny Permission = "post_delete_any"

	// // user
	// PermissionUserViewAny    Permission = "user_view_any"
	// PermissionUserBlockAny   Permission = "user_block_any"
	// PermissionUserUnblockAny Permission = "user_unblock_any"
	// PermissionUserGrantAny   Permission = "user_grant_any"
	// PermissionUserRevokeAny  Permission = "user_revoke_any"
)

// Includes checks if all provided permissions are in the given permission
func (ps Permissions) Includes(perm1 Permission, perms ...Permission) bool {
	needed := append([]Permission{perm1}, perms...)
	for _, p := range needed {
		found := false
		for _, existing := range ps {
			if existing == p {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type PermissionsListResponse struct {
	Permissions Permissions `json:"permissions"`
}

type PermissionsGrantRequest struct {
	ID          string      `json:"id"`
	Permissions Permissions `json:"permissions"`
}

func (p PermissionsGrantRequest) Validate() error {
	if p.ID == "" {
		return fmt.Errorf("id is required")
	}
	if len(p.Permissions) == 0 {
		return fmt.Errorf("permissions are required")
	}
	return nil
}

type PermissionsGrantResponse struct {
	ID      string      `json:"id"`
	Added   Permissions `json:"added"`
	Existed Permissions `json:"existed"`
}

type PermissionsRevokeRequest struct {
	ID          string      `json:"id"`
	Permissions Permissions `json:"permissions"`
}

func (p PermissionsRevokeRequest) Validate() error {
	if p.ID == "" {
		return fmt.Errorf("id is required")
	}
	if len(p.Permissions) == 0 {
		return fmt.Errorf("permissions are required")
	}
	return nil
}

type PermissionsRevokeResponse struct {
	ID      string      `json:"id"`
	Removed Permissions `json:"removed"`
	Missing Permissions `json:"missing"`
}

type PermissionsCheckRequest struct {
	ID          string      `json:"id"`
	Permissions Permissions `json:"permissions"`
}

func (p PermissionsCheckRequest) Validate() error {
	if p.ID == "" {
		return fmt.Errorf("id is required")
	}
	if len(p.Permissions) == 0 {
		return fmt.Errorf("permissions are required")
	}
	return nil
}

type PermissionsCheckResponse struct {
	ID          string      `json:"id"`
	Permissions Permissions `json:"permissions"`
	AllGranted  bool        `json:"allGranted"`
	Granted     Permissions `json:"granted"`
	Missing     Permissions `json:"missing"`
}

// AUTH
type AuthRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a AuthRequest) Validate() error {
	if a.Username == "" && a.Email == "" {
		return fmt.Errorf("username or email is required")
	}
	if a.Password == "" {
		return fmt.Errorf("password is required")
	}
	return nil
}

type AuthResponse struct {
	Subject     string      `json:"subject"`
	Token       string      `json:"token"`
	ExpiresAt   int64       `json:"expiresAt"`
	Permissions Permissions `json:"permissions"`
}

// AuthRefreshRequest is used to request a refreshed JWT for a given subject (user id)
type AuthRefreshRequest struct {
	Subject string `json:"subject"`
}

func (a AuthRefreshRequest) Validate() error {
	if a.Subject == "" {
		return fmt.Errorf("subject is required")
	}
	return nil
}

// JwtClaims is the claims for the JWT token.
//
// This is ment to be imported and used inside of the who service but also needs to be available in the api package.
type JwtClaims struct {
	Permissions Permissions `json:"perm"`
	jwt.StandardClaims
}

// JwtVerify verifies a JWT token signed by the Who service.
//
// This is ment to be imported and used outside of the who service.
//
// JwtVerify verifies a JWT token using the provided secret and returns the subject and associated permissions.
// Returns an error if the token is invalid or the claims cannot be parsed.
func JwtVerify(secret, audienceName, tokenStr string) (string, Permissions, error) {
	claims, err := VerifyClaims(secret, audienceName, tokenStr)
	if err != nil {
		return "", nil, err
	}
	return claims.Subject, claims.Permissions, nil
}

// VerifyClaims validates the signed session and exposes the expiry to long-lived handlers.
func VerifyClaims(secret, audienceName, tokenStr string) (*JwtClaims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &JwtClaims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	claims, ok := token.Claims.(*JwtClaims)
	if !ok {
		return nil, fmt.Errorf("invalid custom claims token")
	}
	err = claims.Valid()
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	// Who signs a comma-separated audience list. Require a whole entry.
	for entry := range strings.SplitSeq(claims.Audience, ",") {
		if strings.TrimSpace(entry) == audienceName {
			return claims, nil
		}
	}
	return nil, fmt.Errorf("invalid audience: %s", claims.Audience)
}
