package api

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/golang-jwt/jwt"
)

// the NATS subject used by this package
var Subj = struct {
	// users
	UserGroup         string
	UserCreate        string
	UserGet           string
	UserUpdate        string
	UserDelete        string
	UserNotifications string
	// auth
	AuthGroup   string
	AuthLogin   string
	AuthRefresh string
}{
	// users
	UserGroup:         "svc.who.users",
	UserCreate:        "create",
	UserGet:           "get",
	UserUpdate:        "update",
	UserDelete:        "delete",
	UserNotifications: "notifications",
	// auth
	AuthGroup:   "svc.who.auth",
	AuthLogin:   "login",
	AuthRefresh: "refresh",
}

// USER
type User struct {
	Wide        []string `json:"-"`
	Version     int
	ID          string
	Revision    uint64
	Username    string
	Email       string
	Permissions Permissions
}

// NotificationPreferences is private to the account and notification delivery.
// Its revision advances independently of unrelated profile changes.
type NotificationPreferences struct {
	Revision uint64 `json:"revision"`
	Topic    string `json:"topic"`
	Enabled  bool   `json:"enabled"`
}

// NotificationRequest reads or replaces preferences. LookupOnly forbids
// creating defaults on delivery or during migration checks.
type NotificationRequest struct {
	UserID     string                   `json:"user_id"`
	Set        *NotificationPreferences `json:"set,omitempty"`
	LookupOnly bool                     `json:"lookup_only,omitempty"`
}

type UserFullResponse struct {
	ID          string      `json:"id"`
	Revision    uint64      `json:"revision"`
	Username    string      `json:"username"`
	Email       string      `json:"email"`
	Unlisted    bool        `json:"unlisted"`
	Permissions Permissions `json:"permissions"`
}

// ErrRegistration covers invalid or already registered account details.
var ErrRegistration = errors.New("invalid or unavailable registration details")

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
	Unlisted    *bool  `json:"unlisted,omitempty"`
	Password    string `json:"password,omitempty"`
	OldPassword string `json:"oldPassword,omitempty"`
}

func (u UserUpdateRequest) Validate() error {
	if u.ID == "" {
		return fmt.Errorf("id is required")
	}
	if u.Username == "" && u.Email == "" && u.Unlisted == nil && u.Password == "" {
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
	Unlisted        *bool  `json:"unlisted,omitempty"`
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

// Permissions remains in the legacy wire format. Scion resolves live grants.
type Permission string
type Permissions []Permission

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
