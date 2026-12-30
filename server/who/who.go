package who

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"jst_dev/server/jst_log"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/who/api"
)

const jwtExpiresAfterTime = time.Hour * 12

type contextKeyType struct{}

var ContextKey = contextKeyType{}

type Who struct {
	l        *jst_log.Logger
	nc       *nats.Conn
	ctx      context.Context
	hasher   *passwordHasher
	secret   []byte
	userRepo *userRepo
}

type Conf struct {
	Pepper    string
	JwtSecret []byte
	NatsConn  *nats.Conn
	Logger    *jst_log.Logger
}

// New creates a new Who service instance with the provided configuration.
// It validates the JWT secret and shared password pepper before opening the user repository.
// Returns the initialized Who instance or an error if configuration is invalid.
func New(ctx context.Context, c *Conf) (*Who, error) {
	var (
		err    error
		hasher *passwordHasher
		who    *Who
		l      = c.Logger.WithBreadcrumb("new")
	)
	l.Debug("New Who service instance with the provided configuration.")

	if len(c.JwtSecret) < 12 {
		l.Error("jwt secret must be at least 12 characters")
		return nil, fmt.Errorf("jwt secret must be at least 12 characters")
	}

	hasher, err = newPasswordHasher(c.Pepper)
	if err != nil {
		return nil, err
	}

	l.Debug("creating user repo from who")
	// Initialize user repository
	userRepo, err := NewUserRepo(ctx, c.NatsConn, c.Logger)
	if err != nil {
		l.Error("failed to create user repo: %v", err)
		return nil, fmt.Errorf("failed to create user repo: %w", err)
	}

	l.Debug("creating who")
	who = &Who{
		userRepo: userRepo,
		l:        c.Logger,
		nc:       c.NatsConn,
		ctx:      ctx,
		hasher:   hasher,
		secret:   c.JwtSecret,
	}

	return who, nil
}

// Run implements the service.Service interface
// The service runs until the context is cancelled, then performs cleanup
func (w *Who) Run(ctx context.Context) error {
	if w.nc.Status() != nats.CONNECTED {
		return fmt.Errorf("nats connection not connected: %s", w.nc.Status())
	}

	// User repository is already initialized in New()

	svcMetadata := map[string]string{}
	svcMetadata["location"] = "unknown"
	svcMetadata["environment"] = "development"
	whoSvc, err := micro.AddService(w.nc, micro.Config{
		Name:        "who",
		Version:     "1.0.0",
		Description: "auth n auth, user management",
		Metadata:    svcMetadata,
	})
	if err != nil {
		return fmt.Errorf("add service: %w", err)
	}

	// ----------- Users -----------
	userSvcGroup := whoSvc.AddGroup(api.Subj.UserGroup, micro.WithGroupQueueGroup(api.Subj.UserGroup))
	if err = userSvcGroup.AddEndpoint("user_create", tracing.Handler(ctx, w.handleUserCreate()), micro.WithEndpointSubject(api.Subj.UserCreate)); err != nil {
		return fmt.Errorf("add users endpoint (user_create): %w", err)
	}
	if err = userSvcGroup.AddEndpoint("user_get", tracing.Handler(ctx, w.handleUserGet()), micro.WithEndpointSubject(api.Subj.UserGet)); err != nil {
		return fmt.Errorf("add users endpoint (user_get): %w", err)
	}
	if err = userSvcGroup.AddEndpoint("user_update", tracing.Handler(ctx, w.handleUserUpdate()), micro.WithEndpointSubject(api.Subj.UserUpdate)); err != nil {
		return fmt.Errorf("add users endpoint (user_update): %w", err)
	}
	if err = userSvcGroup.AddEndpoint("user_delete", tracing.Handler(ctx, w.handleUserDelete()), micro.WithEndpointSubject(api.Subj.UserDelete)); err != nil {
		return fmt.Errorf("add users endpoint (user_delete): %w", err)
	}

	if err = userSvcGroup.AddEndpoint("notification_preferences", tracing.Handler(ctx, micro.ContextHandler(ctx, w.handleNotifications)), micro.WithEndpointSubject(api.Subj.UserNotifications)); err != nil {
		return fmt.Errorf("add notification preferences endpoint: %w", err)
	}

	// ----------- Auth -----------
	authSvcGroup := whoSvc.AddGroup(api.Subj.AuthGroup, micro.WithGroupQueueGroup(api.Subj.AuthGroup))
	if err = authSvcGroup.AddEndpoint("auth_login", tracing.Handler(ctx, w.handleAuth()), micro.WithEndpointSubject(api.Subj.AuthLogin)); err != nil {
		return fmt.Errorf("add auth endpoint (auth_login): %w", err)
	}
	if err = authSvcGroup.AddEndpoint("auth_refresh", tracing.Handler(ctx, w.handleAuthRefresh()), micro.WithEndpointSubject(api.Subj.AuthRefresh)); err != nil {
		return fmt.Errorf("add auth endpoint (auth_refresh): %w", err)
	}

	w.l.Info("who service started")

	// Wait for context cancellation
	<-ctx.Done()

	// Cleanup
	w.l.Info("who service stopping...")
	if err := whoSvc.Stop(); err != nil {
		w.l.Error("failed to stop who service: %v", err)
	}

	w.l.Info("who service stopped")
	return nil
}

// Name returns the service name for identification
func (w *Who) Name() string {
	return "who"
}

// Start is deprecated - use Run instead
func (w *Who) Start(ctx context.Context) error {
	return w.Run(ctx)
}

// ----------- WATCHERS -----------

// userWatcher removed - repository handles watching automatically

// ----------- HANDLERS -----------
// - Users

func (w *Who) handleUserCreate() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("user_create")
	return func(req micro.Request) {
		var (
			err      error
			user     UserRepoValue
			reqData  api.UserCreateRequest
			respData api.UserFullResponse
		)

		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal user create request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user create request: %v", err)
			}
			return
		}
		if err := reqData.Validate(); err != nil {
			l.Warn(fmt.Sprintf("invalid user create request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user create request: %v", err)
			}
			return
		}
		if w.userRepo.lookupID(reqData.Email, "") != "" {
			l.Warn("user already exists")
			if err := req.Error("EMAIL_TAKEN", "a user with this email already exists", []byte(reqData.Email)); err != nil {
				l.Error("failed to respond to user create request: %v", err)
			}
			return
		}
		if w.userRepo.lookupID("", reqData.Username) != "" {
			l.Warn("user already exists")
			if err := req.Error("USERNAME_TAKEN", "a user with this username already exists", []byte(reqData.Username)); err != nil {
				l.Error("failed to respond to user create request: %v", err)
			}
			return
		}

		// TODO: This is dependent on timings. There are scenarios where two users could register with the same name at the same time.
		//       Maybe a kv for locking could be used to prevent this?

		user, err = w.userCreate(reqData.Username, reqData.Email, reqData.Password)
		if err != nil {
			l.Error(fmt.Sprintf("failed to create user: %s", err.Error()))
			if err := req.Error("SERVER_ERROR", "server error", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user create request: %v", err)
			}
			return
		}

		// User is already stored in the repository
		respData = api.UserFullResponse{
			ID:          user.ID,
			Username:    user.Username,
			Email:       user.Email,
			Unlisted:    user.Unlisted,
			Permissions: api.Permissions{},
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to user create request: %v", err)
		}
	}
}

func (w *Who) handleUserGet() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("user_get")

	return func(req micro.Request) {
		var (
			reqData  api.UserGetRequest
			respData api.UserFullResponse
			err      error
			user     UserRepoValue
		)
		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal user get request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user get request: %v", err)
			}
			return
		}
		if err := reqData.Validate(); err != nil {
			l.Warn(fmt.Sprintf("invalid user get request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user get request: %v", err)
			}
			return
		}
		if reqData.ID != "" {
			user, err = w.userRepo.Get(reqData.ID)
			if err != nil {
				l.Warn(fmt.Sprintf("error getting user with id: %s", reqData.ID))
				if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with id: "+reqData.ID)); err != nil {
					l.Error("failed to respond to user get request: %v", err)
				}
				return
			}
			if user.ID == "" {
				l.Info(fmt.Sprintf("user not found with id: %s", reqData.ID))
				if err := req.Error("USER_NOT_FOUND", "user not found", []byte("user not found with id: "+reqData.ID)); err != nil {
					l.Error("failed to send error response: %v", err)
				}
				return
			}
		} else if reqData.Email != "" {
			user, err = w.userRepo.GetByEmail(reqData.Email)
			if err != nil {
				l.Warn(fmt.Sprintf("error getting user with email: %s", reqData.Email))
				if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with email: "+reqData.Email)); err != nil {
					l.Error("failed to respond to user get request: %v", err)
				}
				return
			}
			if user.ID == "" {
				l.Info(fmt.Sprintf("user not found with email: %s", reqData.Email))
				if err := req.Error("USER_NOT_FOUND", "user not found", []byte("user not found with email: "+reqData.Email)); err != nil {
					l.Error("failed to respond to user get request: %v", err)
				}
				return
			}
		}
		respData = api.UserFullResponse{
			ID:          user.ID,
			Username:    user.Username,
			Email:       user.Email,
			Unlisted:    user.Unlisted,
			Permissions: api.Permissions{},
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to user get request: %v", err)
		}
	}
}

func (w *Who) handleUserUpdate() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("user_update")
	return func(req micro.Request) {
		var (
			err             error
			user            UserRepoValue
			reqData         api.UserUpdateRequest
			respData        api.UserUpdateResponse
			passwordChanged bool
			rev             uint64
		)

		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal user update request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		if err := reqData.Validate(); err != nil {
			l.Warn(fmt.Sprintf("invalid user update request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		user, err = w.userRepo.Get(reqData.ID)
		if err != nil {
			l.Warn(fmt.Sprintf("error getting user with id: %s", reqData.ID))
			if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with id: "+reqData.ID)); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		if user.ID == "" {
			l.Warn(fmt.Sprintf("user not found: %s", reqData.ID))
			if err := req.Error("NOT_FOUND", "user not found", []byte(reqData.ID)); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		if reqData.Username != "" {
			_, err = w.userRepo.GetByUsername(reqData.Username)
			if err == nil {
				l.Warn("username already exists")
				if err := req.Error("USERNAME_TAKEN", "a user with this username already exists", []byte(reqData.Username)); err != nil {
					l.Error("failed to respond to user update request: %v", err)
				}
				return
			}
			user.Username = reqData.Username
		}
		if reqData.Email != "" {
			_, err = w.userRepo.GetByEmail(reqData.Email)
			if err == nil {
				l.Warn("email already exists")
				if err := req.Error("EMAIL_TAKEN", "a user with this email already exists", []byte(reqData.Email)); err != nil {
					l.Error("failed to respond to user update request: %v", err)
				}
				return
			}
			user.Email = reqData.Email
		}

		if reqData.Unlisted != nil {
			user.Unlisted = *reqData.Unlisted
		}
		if reqData.Password != "" && reqData.OldPassword != "" {
			if !w.hasher.verify(reqData.OldPassword, user.PasswordHash) {
				l.Warn("password update denied: old password mismatch")
				if err := req.Error("FORBIDDEN", "old password incorrect", nil); err != nil {
					l.Error("failed to respond to user update request: %v", err)
				}
				return
			}
			user.PasswordHash, err = w.hasher.hash(reqData.Password)
			if err != nil {
				if err := req.Error("SERVER_ERROR", "password update failed", nil); err != nil {
					l.Error("failed to respond to password update: %v", err)
				}
				return
			}
			passwordChanged = true
		}

		err = w.userUpdate(user)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to update user: %s", err.Error()))
			if err := req.Error("SERVER_ERROR", "server error while updating user", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		// Get updated user to get the new revision.
		// TODO: we should not need to do this.
		//       The nats kv returns the rev on put.
		//       We should not handle revisions here?
		updatedUser, err := w.userRepo.Get(user.ID)
		if err != nil {
			l.Warn(fmt.Sprintf("error getting user with id: %s", user.ID))
			if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with id: "+user.ID)); err != nil {
				l.Error("failed to respond to user update request: %v", err)
			}
			return
		}
		if updatedUser.ID != "" {
			rev = updatedUser.Revision
		}
		respData = api.UserUpdateResponse{
			ID:              user.ID,
			Revision:        rev,
			Username:        user.Username,
			Email:           user.Email,
			Unlisted:        reqData.Unlisted,
			PasswordChanged: passwordChanged,
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to user update request: %v", err)
		}
	}
}

func (w *Who) handleUserDelete() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("user_delete")
	return func(req micro.Request) {
		var (
			err      error
			user     UserRepoValue
			reqData  api.UserDeleteRequest
			respData api.UserDeleteResponse
		)
		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal user delete request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user delete request: %v", err)
			}
			return
		}
		if err := reqData.Validate(); err != nil {
			l.Warn(fmt.Sprintf("invalid user delete request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user delete request: %v", err)
			}
			return
		}
		user, err = w.userRepo.Get(reqData.ID)
		if err != nil {
			l.Warn(fmt.Sprintf("error getting user with id: %s", reqData.ID))
			if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with id: "+reqData.ID)); err != nil {
				l.Error("failed to respond to user delete request: %v", err)
			}
			return
		}
		if user.ID == "" {
			l.Warn(fmt.Sprintf("user not found: %s", reqData.ID))
			if err := req.Error("NOT_FOUND", "user not found and could thus not be deleted", []byte(reqData.ID)); err != nil {
				l.Error("failed to respond to user delete request: %v", err)
			}
			return
		}
		err = w.userRepo.Delete(user.ID)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to delete user: %s", err.Error()))
			if err := req.Error("SERVER_ERROR", "server error while deleting user", []byte(err.Error())); err != nil {
				l.Error("failed to respond to user delete request: %v", err)
			}
			return
		}
		respData = api.UserDeleteResponse{
			IdDeleted: user.ID,
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to user delete request: %v", err)
		}
	}
}

// - Auth

func (w *Who) handleAuth() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("auth_login")
	return func(req micro.Request) {
		var (
			err      error
			user     UserRepoValue
			token    string
			reqData  api.AuthRequest
			respData api.AuthResponse
		)
		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal auth request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to auth request: %v", err)
			}
			return
		}
		if reqData.Username == "" && reqData.Email == "" {
			l.Warn("username and email are empty")
			if err := req.Error("INVALID_REQUEST", "username and email are empty", []byte("username and email are empty")); err != nil {
				l.Error("failed to respond to auth request: %v", err)
			}
			return
		}
		l.Debug("got username or email")
		if reqData.Password == "" {
			l.Warn("password empty for user %s", reqData.Username)
			if err := req.Error("INVALID_REQUEST", "password required", nil); err != nil {
				l.Error("failed to respond to auth request: %v", err)
			}
			return
		}
		id := w.userRepo.lookupID(reqData.Email, reqData.Username)
		if id != "" {
			user, err = w.userRepo.Get(id)
			if err != nil {
				if err := req.Error("SERVER_ERROR", "error getting user", nil); err != nil {
					l.Error("failed to respond to auth request: %v", err)
				}
				return
			}
		}

		matches := id != "" && user.ID == id &&
			((reqData.Username != "" && user.Username == reqData.Username) ||
				(reqData.Email != "" && user.Email == reqData.Email))
		if !matches {
			// Keep unknown users on the same expensive path as a V1 password mismatch.
			w.hasher.derive(reqData.Password, make([]byte, 16))
		}
		if !matches || !w.hasher.verify(reqData.Password, user.PasswordHash) {
			if err := req.Error("UNAUTHORIZED", "invalid credentials", nil); err != nil {
				l.Error("failed to respond to auth request: %v", err)
			}
			return
		}

		token, err = w.userJwt(user)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to create token: %s", err.Error()))
			if err := req.Error("OPERATION_FAILED", "the operation failed to complete", []byte(err.Error())); err != nil {
				l.Error("failed to respond to auth request: %v", err)
			}
			return
		}
		respData = api.AuthResponse{
			Subject:     user.ID,
			Token:       token,
			ExpiresAt:   time.Now().Add(jwtExpiresAfterTime).Unix(),
			Permissions: api.Permissions{},
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to auth request: %v", err)
		}
	}
}

// handleAuthRefresh refreshes a JWT for an already authenticated subject (user ID).
// It does not change permissions, only re-signs a new token with updated expiry.
func (w *Who) handleAuthRefresh() micro.HandlerFunc {
	l := w.l.WithBreadcrumb("auth_refresh_token")
	return func(req micro.Request) {
		var (
			err      error
			user     UserRepoValue
			token    string
			reqData  api.AuthRefreshRequest
			respData api.AuthResponse
		)
		l.Debug("got request")
		err = json.Unmarshal(req.Data(), &reqData)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to unmarshal auth refresh request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to auth refresh request: %v", err)
			}
			return
		}
		if err := reqData.Validate(); err != nil {
			l.Warn(fmt.Sprintf("invalid auth refresh request: %s", err.Error()))
			if err := req.Error("INVALID_REQUEST", "invalid request", []byte(err.Error())); err != nil {
				l.Error("failed to respond to auth refresh request: %v", err)
			}
			return
		}

		user, err = w.userRepo.Get(reqData.Subject)
		if err != nil {
			l.Warn(fmt.Sprintf("error getting user with id: %s", reqData.Subject))
			if err := req.Error("SERVER_ERROR", "server error while getting user", []byte("error getting user with id: "+reqData.Subject)); err != nil {
				l.Error("failed to respond to auth refresh request: %v", err)
			}
			return
		}
		if user.ID == "" {
			l.Warn(fmt.Sprintf("user not found: %s", reqData.Subject))
			if err := req.Error("NOT_FOUND", "user not found", []byte(reqData.Subject)); err != nil {
				l.Error("failed to respond to auth refresh request: %v", err)
			}
			return
		}

		token, err = w.userJwt(user)
		if err != nil {
			l.Warn(fmt.Sprintf("failed to create token: %s", err.Error()))
			if err := req.Error("OPERATION_FAILED", "the operation failed to complete", []byte(err.Error())); err != nil {
				l.Error("failed to respond to auth refresh request: %v", err)
			}
			return
		}
		respData = api.AuthResponse{
			Token:       token,
			ExpiresAt:   time.Now().Add(jwtExpiresAfterTime).Unix(),
			Permissions: api.Permissions{},
		}
		if err := req.RespondJSON(respData); err != nil {
			l.Error("failed to respond to auth refresh request: %v", err)
		}
	}
}

// ----------- Helper Functions -----------

func (w *Who) userCreate(username, email, password string) (UserRepoValue, error) {
	if username == "" || email == "" || password == "" {
		return UserRepoValue{}, fmt.Errorf("username, email and password are required")
	}

	user, err := w.prepareUser(uuid.NewString(), username, email, password)
	if err != nil {
		return UserRepoValue{}, err
	}
	if err = w.userRepo.Put(user.ID, user); err != nil {
		return UserRepoValue{}, fmt.Errorf("save new user: %w", err)
	}
	return user, nil
}

func (w *Who) prepareUser(id, username, email, password string) (UserRepoValue, error) {
	passwordHash, err := w.hasher.hash(password)
	if err != nil {
		return UserRepoValue{}, err
	}
	userRepoValue := UserRepoValue{
		User: api.User{
			Version:     1,
			ID:          id,
			Username:    username,
			Email:       email,
			Permissions: []api.Permission{},
		},
		PasswordHash: passwordHash,
		Revision:     0,
	}

	return userRepoValue, nil
}

func (w *Who) userUpdate(user UserRepoValue) error {
	if user.ID == "" {
		return fmt.Errorf("user id is empty")
	}
	if user.Email == "" {
		return fmt.Errorf("user email is empty")
	}
	if user.Username == "" {
		return fmt.Errorf("user username is empty")
	}
	if user.PasswordHash == "" {
		return fmt.Errorf("user password hash is empty")
	}
	err := w.userRepo.Put(user.ID, user)
	if err != nil {
		return fmt.Errorf("failed to put user in repo: %w", err)
	}
	w.l.Debug("user updated %s", user.Email)
	return nil
}

// ----------- JWT -----------

func (w *Who) userJwt(user UserRepoValue) (string, error) {
	var (
		err          error
		token        *jwt.Token
		signedSecret string
		claims       api.JwtClaims
	)
	// Create the Claims
	claims = api.JwtClaims{
		Permissions: api.Permissions{},
		StandardClaims: jwt.StandardClaims{
			Audience:  "jst_dev.who, jst_dev.blog, jst_dev.web",
			ExpiresAt: time.Now().Add(jwtExpiresAfterTime).Unix(),
			Issuer:    "jst_dev.who",
			Subject:   user.ID,
			IssuedAt:  time.Now().Unix(),
		},
	}

	// TODO: Consider signingmethod with a public/private key pair
	token = jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	signedSecret, err = token.SignedString(w.secret)
	if err != nil {
		return "", err
	}
	return signedSecret, nil
}
