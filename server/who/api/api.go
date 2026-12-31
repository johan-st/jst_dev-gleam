package api

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Birthday    string `json:"birthday,omitempty"`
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
	FirstName   string      `json:"firstName,omitempty"`
	LastName    string      `json:"lastName,omitempty"`
	Birthday    string      `json:"birthday,omitempty"`
	Unlisted    bool        `json:"unlisted"`
	Permissions Permissions `json:"permissions"`
}

// ErrRegistration covers invalid or already registered account details.
var ErrRegistration = errors.New("invalid or unavailable registration details")

// RegistrationError identifies a rejected field without including its value.
type RegistrationError string

const (
	UsernameRequired     RegistrationError = "username_required"
	UsernameInvalid      RegistrationError = "username_invalid"
	UsernameTaken        RegistrationError = "username_taken"
	PasswordRequired     RegistrationError = "password_required"
	PasswordShort        RegistrationError = "password_too_short"
	PasswordLong         RegistrationError = "password_too_long"
	PasswordNeedsNumber  RegistrationError = "password_missing_number"
	PasswordNeedsSpecial RegistrationError = "password_missing_special"
	PasswordNeedsBoth    RegistrationError = "password_missing_number_and_special"
	EmailInvalid         RegistrationError = "email_invalid"
	EmailTaken           RegistrationError = "email_taken"
	FirstNameInvalid     RegistrationError = "first_name_invalid"
	LastNameInvalid      RegistrationError = "last_name_invalid"
	BirthdayInvalid      RegistrationError = "birthday_invalid"
	BirthdayFuture       RegistrationError = "birthday_future"
)

func (e RegistrationError) Error() string { return string(e) }
func (e RegistrationError) Unwrap() error { return ErrRegistration }

type UserCreateRequest struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
	Birthday  string `json:"birthday,omitempty"`
	Password  string `json:"password"`
}

var usernamePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{1,39}$")

// Normalize keeps the same account values for invitation and service signups.
func (u *UserCreateRequest) Normalize() {
	u.Username = strings.TrimSpace(u.Username)
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.FirstName = strings.TrimSpace(u.FirstName)
	u.LastName = strings.TrimSpace(u.LastName)
	u.Birthday = strings.TrimSpace(u.Birthday)
}

func validateDetails(email, firstName, lastName, birthday string) error {
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || len(email) > 254 || addr.Address != email {
			return EmailInvalid
		}
	}
	invalidName := func(name string) bool {
		return utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0
	}
	if invalidName(firstName) {
		return FirstNameInvalid
	}
	if invalidName(lastName) {
		return LastNameInvalid
	}
	if birthday != "" {
		date, err := time.Parse(time.DateOnly, birthday)
		if err != nil || date.Year() < 1 {
			return BirthdayInvalid
		}
		if date.After(time.Now()) {
			return BirthdayFuture
		}
	}
	return nil
}

// ValidateNewPassword applies to new credentials only. Existing passwords are
// verified as supplied, including ones set under an earlier policy.
func ValidateNewPassword(password string) error {
	switch {
	case password == "":
		return PasswordRequired
	case len(password) > 256:
		return PasswordLong
	case utf8.RuneCountInString(password) < 8:
		return PasswordShort
	}
	var digit, special bool
	for _, r := range password {
		digit = digit || unicode.IsDigit(r)
		special = special || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}
	switch {
	case !digit && !special:
		return PasswordNeedsBoth
	case !digit:
		return PasswordNeedsNumber
	case !special:
		return PasswordNeedsSpecial
	}
	return nil
}

// Validate requires login credentials even when all personal details are blank.
func (u UserCreateRequest) Validate() error {
	if u.Username == "" {
		return UsernameRequired
	}
	if !usernamePattern.MatchString(u.Username) {
		return UsernameInvalid
	}
	if err := ValidateNewPassword(u.Password); err != nil {
		return err
	}
	return validateDetails(u.Email, u.FirstName, u.LastName, u.Birthday)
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

// ProfileChanges distinguishes omitted fields from explicit clears. A username
// may be changed but never cleared. Invitation IDs are outside this API.
type ProfileChanges struct {
	Username  *string `json:"username,omitempty"`
	Email     *string `json:"email,omitempty"`
	FirstName *string `json:"firstName,omitempty"`
	LastName  *string `json:"lastName,omitempty"`
	Birthday  *string `json:"birthday,omitempty"`
	Unlisted  *bool   `json:"unlisted,omitempty"`
}

// Normalize only touches fields present in the request.
func (p ProfileChanges) Normalize() {
	for _, field := range []*string{p.Username, p.Email, p.FirstName, p.LastName, p.Birthday} {
		if field != nil {
			*field = strings.TrimSpace(*field)
		}
	}
	if p.Email != nil {
		*p.Email = strings.ToLower(*p.Email)
	}
}

type UserUpdateRequest struct {
	ProfileChanges
	ID          string `json:"id"`
	Revision    uint64 `json:"revision,omitempty"`
	Password    string `json:"password,omitempty"`
	OldPassword string `json:"oldPassword,omitempty"`
}

func (u UserUpdateRequest) Validate() error {
	if u.ID == "" {
		return fmt.Errorf("id is required")
	}
	if u.ProfileChanges == (ProfileChanges{}) && u.Password == "" && u.OldPassword == "" {
		return fmt.Errorf("nothing to update")
	}
	if u.Password != "" && u.OldPassword == "" {
		return fmt.Errorf("old password is required when password is provided")
	}
	if u.Password != "" || u.OldPassword != "" {
		if err := ValidateNewPassword(u.Password); err != nil {
			return err
		}
	}
	if u.Username != nil && !usernamePattern.MatchString(*u.Username) {
		return errors.New("invalid username")
	}
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	return validateDetails(value(u.Email), value(u.FirstName), value(u.LastName), value(u.Birthday))
}

type UserUpdateResponse struct {
	ProfileChanges
	ID              string `json:"id"`
	Revision        uint64 `json:"revision"`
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
