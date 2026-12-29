package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
	convoApi "jst_dev/server/convo/api"
	"jst_dev/server/core"
	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	tracing "jst_dev/server/phos/api"
	shortUrlApi "jst_dev/server/urlShort/api"
	"jst_dev/server/who"
	whoApi "jst_dev/server/who/api"
)

const (
	cookieAuth = "jst_dev_who"
	audience   = "jst_dev.who"
)

func routes(
	mux *http.ServeMux,
	l *jst_log.Logger,
	repo core.Repo[articles.Article],
	nc *nats.Conn,
	embeddedFS fs.FS,
	jwtSecret string,
	dev bool,
	slow time.Duration,
	lookup permissionLookup,
	check authorize,
) {
	// Add routes with their respective handlers
	mux.Handle("GET /api/article", handleArticleList(l, repo))
	mux.Handle("POST /api/article", handleArticleNew(l, repo, nc, check))
	mux.Handle("GET /api/article/{id}", handleArticle(l, repo))
	mux.Handle("PUT /api/article/{id}", handleArticleUpdate(l, repo, check))
	mux.Handle("DELETE /api/article/{id}", handleArticleDelete(l, repo, check))
	mux.Handle("GET /api/article/{id}/revisions", handleArticleRevisions(l, repo))
	mux.Handle("GET /api/article/{id}/revisions/{revision}", handleArticleRevision(l, repo))

	// auth
	mux.Handle("POST /api/auth", handleAuth(l, nc, jwtSecret, lookup))
	mux.Handle("POST /api/auth/refresh", handleAuthRefresh(l, nc, jwtSecret, lookup))
	mux.Handle("GET /api/auth/logout", handleAuthLogout(l, nc))
	mux.Handle("GET /api/auth", lookup.current(handleAuthCheck(l, nc, jwtSecret)))

	// Profile rights apply only to the authenticated subject.
	mux.Handle("GET /api/users/{id}", lookup.current(handleUserGetByID(l, nc, check)))
	mux.Handle("PUT /api/users/{id}", handleUserUpdateByID(l, nc, check))

	// short urls
	mux.Handle("GET /api/url", handleShortUrlList(l, nc))
	mux.Handle("POST /api/url", handleShortUrlCreate(l, nc, check))
	mux.Handle("GET /api/url/{id}", handleShortUrlGet(nc))
	mux.Handle("PUT /api/url/{id}", handleShortUrlUpdate(l, nc, check))
	mux.Handle("DELETE /api/url/{id}", handleShortUrlDelete(l, nc, check))
	mux.Handle("GET /u/{shortCode}", handleShortUrlRedirect(l, nc))
	mux.Handle("GET u.jst.dev/{shortCode}", handleShortUrlRedirect(l, nc))
	mux.Handle("GET url.jst.dev/{shortCode}", handleShortUrlRedirect(l, nc))

	// notifications
	mux.Handle("POST /api/notifications", handleNotificationSend(l, nc))

	// chat request
	mux.Handle("POST /api/chat/request", handleChatRequest(l, nc))

	// realtime websocket bridge
	mux.Handle("GET /ws", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		HandleRealtimeWebSocket(l.WithBreadcrumb("ws"), nc, slow, w, r)
	}))

	var frontend http.Handler
	if dev {
		frontend = handleProxy(l.WithBreadcrumb("proxy_frontend"), "http://127.0.0.1:1234")

		// convo
		mux.Handle("POST /convo/room", handleConvoRoom(l, nc))
		mux.Handle("POST /convo/room/{room_id}", handleConvoMessage(l, nc))
	} else {
		frontend = handleStaticFsFile(l, embeddedFS, "index.html")
		mux.Handle("GET /static/", handleStaticFs(l, embeddedFS))
	}
	mux.Handle("GET /favicon.ico", handleStaticFsFile(l, embeddedFS, "favicon.ico"))
	pages := spa(frontend)
	mux.Handle("GET /", pages)
	// Reserve the page itself from the Phos proxy under /dashboard/.
	mux.Handle("GET /dashboard", pages)
	mux.Handle("GET /dashboard/{$}", pages)
}

// Every page uses the same SPA, even before sign-in. Keep privacy headers
// on sensitive links without gating the document.
func spa(frontend http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimSuffix(r.URL.Path, "/") {
		case "/admin/users", "/join", "/join/accept", "/dashboard":
			privateAccess(w)
		}
		frontend.ServeHTTP(w, r)
	})
}

// --- MIDDLEWARE ---

func logger(l *jst_log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if ok {
			l.Debug("%s %s (%s)", r.Method, r.URL.Path, user.ID)
		} else {
			l.Debug("%s %s (no_user)", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

func cors(_ *jst_log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowedOrigins := AllowedOrigins()
		for _, allowed := range allowedOrigins {
			if origin == allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				break
			}
		}
		// If no origin matched, don't set CORS headers (browser will block)

		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Credentials", "true") // Required for cookies
		next.ServeHTTP(w, r)
	})
}

// authJwt middleware validates JWT tokens from cookies and sets user context
//
// get user with:
//
//	user, ok := r.Context().Value(who.UserKey).(whoApi.User)
func authJwt(jwtSecret string, next http.Handler) http.Handler {
	if jwtSecret == "" {
		panic("no jwt secret specified")
	}
	if next == nil {
		panic("next handler is nil")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwtCookie, err := r.Cookie(cookieAuth)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		if jwtCookie == nil {
			next.ServeHTTP(w, r)
			return
		}
		if jwtCookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		claims, err := whoApi.VerifyClaims(jwtSecret, audience, jwtCookie.Value)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), who.ContextKey, whoApi.User{
			ID: claims.Subject,
		})
		ctx = context.WithValue(ctx, sessionExpiryKey{}, claims.ExpiresAt)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// --- HANDLERS ---

// handleProxy proxies requests to the target URL
//
// NOTE: this handler uses the the logger that is passed without adding any breadcrumbs
func handleProxy(l *jst_log.Logger, targetUrl string) http.Handler {
	proxyUrl, err := url.Parse(targetUrl)
	if err != nil {
		l.Error("handleProxy: error parsing target URL: %s\n", err)
		panic(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(proxyUrl)
	proxy.Rewrite = func(r *httputil.ProxyRequest) {
		r.SetXForwarded()
		r.SetURL(proxyUrl)
		r.Out.Host = r.In.Host
	}
	proxy.Director = nil

	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		l.Error("error proxying request: %s\n", err)
		http.Error(w, "error proxying request", http.StatusBadGateway)
	}

	l.Debug("ready (%s)", targetUrl)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.Debug("proxying request %s %s to %s\n", r.Method, r.URL.Path, targetUrl)
		proxy.ServeHTTP(w, r)
	})
}

// - auth

func handleAuth(l *jst_log.Logger, nc *nats.Conn, jwtSecret string, lookup permissionLookup) http.Handler {
	type Req struct {
		Email    string `json:"email,omitempty"`
		Username string `json:"username,omitempty"`
		Password string `json:"password,omitempty"`
	}
	type Resp struct {
		Subject     string              `json:"subject"`
		ExpiresAt   int64               `json:"expiresAt"`
		Permissions []whoApi.Permission `json:"permissions"`
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			err      error
			req      Req
			resp     Resp
			whoReq   whoApi.AuthRequest
			whoBytes []byte
			whoMsg   *nats.Msg
			whoResp  whoApi.AuthResponse
			cookie   *http.Cookie
		)

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			l.Warn("Failed to decode request", "error", err)
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		whoReq = whoApi.AuthRequest{
			Username: req.Username,
			Email:    req.Email,
			Password: req.Password,
		}
		whoBytes, err = json.Marshal(whoReq)
		if err != nil {
			l.Debug("error marshalling request: %s\n", err)
			http.Error(w, "error marshalling request", http.StatusInternalServerError)
			return
		}
		subject := whoApi.Subj.AuthGroup + "." + whoApi.Subj.AuthLogin
		whoMsg, err = tracing.Request(r.Context(), nc, subject, whoBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				l.Error("error requesting auth (subject: %s): timeout\n", subject)
				http.Error(w, "gateway timeout while requesting auth", http.StatusGatewayTimeout)
				return
			}
			l.Error("error requesting auth (subject: %s): %s\n", subject, err)
			http.Error(w, "error requesting auth", http.StatusInternalServerError)
			return
		}
		if whoMsg.Header.Get(micro.ErrorHeader) != "" {
			switch whoMsg.Header.Get(micro.ErrorCodeHeader) {
			case "INVALID_REQUEST":
				http.Error(w, "username or email and password required", http.StatusBadRequest)
			case "NOT_FOUND", "UNAUTHORIZED":
				http.Error(w, "invalid credentials", http.StatusUnauthorized)
			default:
				http.Error(w, "authentication failed", http.StatusBadGateway)
			}
			return
		}
		err = json.Unmarshal(whoMsg.Data, &whoResp)
		if err != nil {
			l.Error("error unmarshalling auth response (subject: %s): %s\n", subject, err)
			http.Error(w, "error unmarshalling auth response", http.StatusInternalServerError)
			return
		}

		subject, _, err = whoApi.JwtVerify(jwtSecret, audience, whoResp.Token)
		if err != nil {
			l.Error("error verifying jwt (subject: %s): %s\n", subject, err)
			http.Error(w, "error verifying jwt", http.StatusInternalServerError)
			return
		}
		l.Debug("subject: %s\n", subject)
		permissions, err := lookup(r.Context(), subject)
		if err != nil {
			http.Error(w, "permissions unavailable", http.StatusServiceUnavailable)
			return
		}

		cookie = &http.Cookie{
			Name:     cookieAuth,
			Value:    whoResp.Token,
			MaxAge:   30 * 60,
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteStrictMode,
		}
		err = cookie.Valid()
		if err != nil {
			l.Error("error validating cookie: %s\n", err)
			http.Error(w, "error validating cookie", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, cookie)

		resp.Subject = subject
		resp.Permissions = permissions
		resp.ExpiresAt = time.Now().Add(30 * time.Minute).Unix()

		respJson(w, resp, http.StatusOK)
	})
}

// handleAuthRefresh refreshes JWT using the current auth cookie.
// It verifies the existing token, then asks who service to mint a fresh one for the same subject.
func handleAuthRefresh(l *jst_log.Logger, nc *nats.Conn, jwtSecret string, lookup permissionLookup) http.Handler {
	type Resp struct {
		Subject     string              `json:"subject"`
		ExpiresAt   int64               `json:"expiresAt"`
		Permissions []whoApi.Permission `json:"permissions"`
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			err      error
			cookie   *http.Cookie
			whoReq   whoApi.AuthRefreshRequest
			whoBytes []byte
			whoMsg   *nats.Msg
			whoResp  whoApi.AuthResponse
			resp     Resp
		)

		// Validate current cookie
		jwtCookie, err := r.Cookie(cookieAuth)
		if err != nil || jwtCookie == nil || jwtCookie.Value == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		subject, _, err := whoApi.JwtVerify(jwtSecret, audience, jwtCookie.Value)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// Request refreshed token from who
		whoReq = whoApi.AuthRefreshRequest{Subject: subject}
		whoBytes, err = json.Marshal(whoReq)
		if err != nil {
			l.Error("error marshalling request: %s\n", err)
			http.Error(w, "error marshalling request", http.StatusInternalServerError)
			return
		}
		whoMsg, err = tracing.Request(r.Context(), nc, fmt.Sprintf("%s.%s", whoApi.Subj.AuthGroup, whoApi.Subj.AuthRefresh), whoBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				l.Error("error requesting auth refresh: timeout\n")
				http.Error(w, "gateway timeout while refreshing auth", http.StatusGatewayTimeout)
				return
			}
			l.Error("error requesting auth refresh: %s\n", err)
			http.Error(w, "error requesting auth refresh", http.StatusInternalServerError)
			return
		}
		if whoMsg.Header.Get("Nats-Service-Error") != "" {
			l.Error("error requesting auth refresh: %s\n", string(whoMsg.Data))
			http.Error(w, string(whoMsg.Data), http.StatusBadGateway)
			return
		}
		if err := json.Unmarshal(whoMsg.Data, &whoResp); err != nil {
			l.Error("error unmarshalling refresh response: %s\n", err)
			http.Error(w, "error unmarshalling refresh response", http.StatusInternalServerError)
			return
		}

		// Verify refreshed token and set cookie
		subject2, _, err := whoApi.JwtVerify(jwtSecret, audience, whoResp.Token)
		if err != nil {
			l.Error("error verifying jwt: %s\n", err)
			http.Error(w, "error verifying jwt", http.StatusInternalServerError)
			return
		}
		permissions2, err := lookup(r.Context(), subject2)
		if err != nil || subject2 != subject {
			http.Error(w, "permissions unavailable", http.StatusServiceUnavailable)
			return
		}

		cookie = &http.Cookie{
			Name:     cookieAuth,
			Value:    whoResp.Token,
			MaxAge:   30 * 60,
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteStrictMode,
		}
		if err := cookie.Valid(); err != nil {
			l.Error("error validating cookie: %s\n", err)
			http.Error(w, "error validating cookie", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, cookie)

		resp.Subject = subject2
		resp.Permissions = permissions2
		resp.ExpiresAt = time.Now().Add(30 * time.Minute).Unix()
		respJson(w, resp, http.StatusOK)
	})
}

func handleAuthLogout(_ *jst_log.Logger, _ *nats.Conn) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: cookieAuth, MaxAge: -1, Path: "/"})
	})
}

func handleAuthCheck(l *jst_log.Logger, _ *nats.Conn, _ string) http.Handler {
	type Resp struct {
		Subject     string              `json:"subject"`
		ExpiresAt   int64               `json:"expiresAt"`
		Permissions []whoApi.Permission `json:"permissions"`
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok {
			respJson(w, Resp{
				Subject:     "",
				ExpiresAt:   0,
				Permissions: nil,
			}, http.StatusUnauthorized)
			return
		}
		l.Debug("user: %+v\n", user)

		respJson(w, Resp{
			Subject:     user.ID,
			ExpiresAt:   time.Now().Add(30 * time.Minute).Unix(), // Unix seconds
			Permissions: user.Permissions,
		}, http.StatusOK)
	})
}

// - user (me)

func handleUserGetByID(l *jst_log.Logger, nc *nats.Conn, check authorize) http.Handler {
	type Resp whoApi.UserFullResponse

	logger := l.WithBreadcrumb("user").WithBreadcrumb("get")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			msg    *nats.Msg
			err    error
			whoReq whoApi.UserGetRequest
			whoRes Resp
		)

		authUser, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok || authUser.ID == "" {
			l.Info("user not found in context\n")
			http.Error(w, "not authorized", http.StatusUnauthorized)
			return
		}
		id := r.PathValue("id")
		if id == "" {
			l.Warn("invalid id\n")
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if authUser.ID != id {
			l.Info("forbidden\n")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		whoReq = whoApi.UserGetRequest{ID: id}
		reqBytes, err := json.Marshal(whoReq)
		if err != nil {
			logger.Error("failed to marshal who request: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}

		if !check.require(w, r, id, reqBytes, rights.ProfileRead) {
			return
		}
		msg, err = tracing.Request(r.Context(), nc, whoApi.Subj.UserGroup+"."+whoApi.Subj.UserGet, reqBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to request who: timeout")
				http.Error(w, "gateway timeout while requesting who", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to request who: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		if err := json.Unmarshal(msg.Data, &whoRes); err != nil {
			logger.Error("failed to unmarshal who response: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}

		whoRes.Permissions = authUser.Permissions
		respJson(w, whoRes, http.StatusOK)
	})
}

func handleUserUpdateByID(l *jst_log.Logger, nc *nats.Conn, check authorize) http.Handler {
	type Req struct {
		Username    string `json:"username,omitempty"`
		Email       string `json:"email,omitempty"`
		Password    string `json:"password,omitempty"`
		OldPassword string `json:"oldPassword,omitempty"`
	}
	type Resp whoApi.UserUpdateResponse

	logger := l.WithBreadcrumb("user").WithBreadcrumb("update")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			req    Req
			err    error
			msg    *nats.Msg
			whoReq whoApi.UserUpdateRequest
			whoRes Resp
		)

		authUser, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok || authUser.ID == "" {
			http.Error(w, "not authorized", http.StatusUnauthorized)
			return
		}
		id := r.PathValue("id")
		if id == "" {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if authUser.ID != id {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.Warn("failed to decode request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}

		whoReq = whoApi.UserUpdateRequest{
			ID:          id,
			Username:    req.Username,
			Email:       req.Email,
			Password:    req.Password,
			OldPassword: req.OldPassword,
		}
		reqBytes, err := json.Marshal(whoReq)
		if err != nil {
			logger.Error("failed to marshal who request: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}

		var actions []string
		if req.Username != "" || req.Email != "" {
			actions = append(actions, rights.ProfileEdit)
		}
		if req.Password != "" || req.OldPassword != "" {
			if req.Password == "" || req.OldPassword == "" {
				http.Error(w, "Both passwords are required.", http.StatusBadRequest)
				return
			}
			actions = append(actions, rights.ProfilePassword)
		}
		if len(actions) == 0 {
			http.Error(w, "No changes supplied.", http.StatusBadRequest)
			return
		}
		if !check.require(w, r, id, reqBytes, actions...) {
			return
		}
		msg, err = tracing.Request(r.Context(), nc, whoApi.Subj.UserGroup+"."+whoApi.Subj.UserUpdate, reqBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to request who: timeout")
				http.Error(w, "gateway timeout while requesting who", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to request who: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		if msg.Header.Get("Nats-Service-Error") != "" {
			http.Error(w, "Account update rejected.", http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(msg.Data, &whoRes); err != nil {
			logger.Error("failed to unmarshal who response: %v", err)
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		// A write-only grant must not implicitly read unchanged profile fields.
		if req.Username == "" {
			whoRes.Username = ""
		}
		if req.Email == "" {
			whoRes.Email = ""
		}
		respJson(w, whoRes, http.StatusOK)
	})
}

// - articles

// handleArticleList creates a handler for listing all articles
func handleArticleList(l *jst_log.Logger, repo core.Repo[articles.Article]) http.Handler {
	type Resp struct {
		Articles []articles.Article `json:"articles"`
	}

	logger := l.WithBreadcrumb("articles").WithBreadcrumb("list")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")
		keysChan, err := repo.Keys()
		if err != nil {
			logger.Error("failed to get all articles: %s", err.Error())
			http.Error(w, "failed to get all articles", http.StatusInternalServerError)
			return
		}
		articles := []articles.Article{}
		for key := range keysChan {
			article, err := repo.Get(key)
			if err != nil {
				logger.Error("failed to get article: %s", err.Error())
				continue
			}
			articles = append(articles, article)
		}
		logger.Debug("articles count: %d", len(articles))
		respJson(w, Resp{Articles: articles}, http.StatusOK)
	})
}

// handleArticle creates a handler for getting a single article by slug
func handleArticle(l *jst_log.Logger, repo core.Repo[articles.Article]) http.Handler {
	logger := l.WithBreadcrumb("article").WithBreadcrumb("get")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var art articles.Article
		logger.Debug("called")
		id := r.PathValue("id")
		idUuid, err := uuid.Parse(id)
		if err != nil {
			logger.Error("failed to parse id: %s", err.Error())
			http.Error(w, "failed to parse id", http.StatusBadRequest)
			return
		}
		logger.Debug("idUuid: %s", idUuid)
		art, err = repo.Get(idUuid.String())
		if err != nil {
			logger.Error("failed to get article: %s", err.Error())
			http.Error(w, "failed to get article", http.StatusInternalServerError)
			return
		}
		if art.Id == uuid.Nil {
			logger.Info("not found, article \"%s\"", id)
			http.NotFound(w, r)
			return
		}
		logger.Debug("article: %s (rev: %d)", art.Slug, art.Rev)
		respJson(w, art, http.StatusOK)
	})
}

// handleArticleNew creates a handler for creating a new article
// We do not use any information from the Post request body when
// creating the new article.
func handleArticleNew(l *jst_log.Logger, repo core.Repo[articles.Article], nc *nats.Conn, check authorize) http.Handler {
	logger := l.WithBreadcrumb("article").WithBreadcrumb("new")
	logger.Debug("ready")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var art articles.Article
		logger.Debug("called")

		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok {
			logger.Warn("user not found in context")
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}

		// get full user
		whoReq, err := json.Marshal(whoApi.UserGetRequest{
			ID: user.ID,
		})
		if err != nil {
			logger.Error("failed to marshal user request: %v", err)
			http.Error(w, "failed to marshal user request", http.StatusInternalServerError)
			return
		}
		msg, err := tracing.Request(r.Context(), nc,
			whoApi.Subj.UserGroup+"."+whoApi.Subj.UserGet,
			whoReq,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to get user data: timeout")
				http.Error(w, "gateway timeout while getting user data", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to get user data: %w", err)
			http.Error(w, "failed to get user data", http.StatusInternalServerError)
			return
		}
		err = json.Unmarshal(msg.Data, &user)
		if err != nil {
			logger.Error("failed to unmarshal user data: %v", err)
			http.Error(w, "failed to unmarshal user data", http.StatusInternalServerError)
			return
		}

		// build article and save it in repo
		art.Id = uuid.New()
		art.Slug = art.Id.String()
		art.Author = user.Username
		art.Tags = []string{"new"}
		art.Content = "no content yet"
		art.Title = "new article"
		art.Subtitle = ""
		art.Leading = "One paragraph summary/ eyecatching synopsis."
		data, err := json.Marshal(art)
		if err != nil {
			accessError(w, err)
			return
		}
		if !check.require(w, r, art.Id.String(), data, rights.Create) {
			return
		}
		err = repo.Put(art.Id.String(), art)
		if err != nil {
			logger.Error("failed to Create new article in repo: %v", err)
			http.Error(w, "failed to Create new article in repo", http.StatusInternalServerError)
			return
		}
		if art.Id == uuid.Nil {
			logger.Error("article was nil")
			http.Error(w, "article was nil", http.StatusInternalServerError)
			return
		}

		// log and respond
		logger.Debug("created article with slug: %s", art.Slug)
		respJson(w, art, http.StatusOK)
	})
}

// handleArticleUpdate creates a handler for updating an existing article
func handleArticleUpdate(l *jst_log.Logger, repo core.Repo[articles.Article], check authorize) http.Handler {
	logger := l.WithBreadcrumb("article").WithBreadcrumb("save")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var art articles.Article
		logger.Debug("called")
		id := r.PathValue("id")
		idUuid, err := uuid.Parse(id)
		if err != nil {
			logger.Error("failed to parse id: %s", err.Error())
			http.Error(w, "failed to parse id", http.StatusBadRequest)
			return
		}
		logger.Debug("idUuid: %s", idUuid)
		if userIDFromRequest(r) == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// The publication state used for authorization must still hold at Put.
		art, err = repo.Get(idUuid.String())
		if err != nil {
			logger.Error("failed to get current article: %s", err.Error())
			http.Error(w, "failed to get current article", http.StatusInternalServerError)
			return
		}
		if art.Id == uuid.Nil {
			logger.Error("article not found: %s", id)
			http.Error(w, "article not found", http.StatusNotFound)
			return
		}

		before := art
		art.Tags = slices.Clone(art.Tags)
		if err := json.NewDecoder(r.Body).Decode(&art); err != nil {
			logger.Warn("Failed to decode request", "error", err)
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		// Bind the normalized article. Its storage revision comes only from Get.
		art.Id, art.StructVersion = idUuid, 1
		data, err := json.Marshal(art)
		if err != nil {
			accessError(w, err)
			return
		}
		if !check.require(w, r, idUuid.String(), data, articleActions(before, art)...) {
			return
		}
		err = repo.Put(idUuid.String(), art)
		if errors.Is(err, articles.ErrConflict) {
			http.Error(w, "Article changed. Reload and try again.", http.StatusConflict)
			return
		}
		if err != nil {
			logger.Error("failed to save article in repo: %v", err)
			http.Error(w, fmt.Sprintf("failed to save article in repo: %s", err.Error()), http.StatusInternalServerError)
			return
		}

		logger.Debug("updated article with slug: %s", art.Slug)
		respJson(w, art, http.StatusOK)
	})
}

// handleArticleDelete creates a handler for deleting an article
func handleArticleDelete(l *jst_log.Logger, repo core.Repo[articles.Article], check authorize) http.Handler {
	logger := l.WithBreadcrumb("article").WithBreadcrumb("delete")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")
		id := r.PathValue("id")
		idUuid, err := uuid.Parse(id)
		if err != nil {
			logger.Error("failed to parse id: %s", err.Error())
			http.Error(w, "failed to parse id", http.StatusBadRequest)
			return
		}
		logger.Debug("idUuid: %s", idUuid)
		if !check.require(w, r, idUuid.String(), nil, rights.Delete) {
			return
		}
		err = repo.Delete(idUuid.String())
		if err != nil {
			logger.Error("failed to delete article: %s", err.Error())
			http.Error(w, "failed to delete article", http.StatusInternalServerError)
			return
		}

		logger.Debug("deleted article: %s", id)
		respJson(w, "deleted", http.StatusOK)
	})
}

// handleArticleRevisions creates a handler for getting all revisions of an article
func handleArticleRevisions(l *jst_log.Logger, repo core.Repo[articles.Article]) http.Handler {
	logger := l.WithBreadcrumb("article_revisions").WithBreadcrumb("list")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")
		id := r.PathValue("id")
		idUuid, err := uuid.Parse(id)
		if err != nil {
			logger.Error("failed to parse id: %s", err.Error())
			http.Error(w, "failed to parse id", http.StatusBadRequest)
			return
		}
		logger.Debug("idUuid: %s", idUuid)
		revisions, err := repo.History(idUuid.String())
		if err != nil {
			logger.Error("failed to get article revisions: %s", err.Error())
			http.Error(w, "failed to get article revisions", http.StatusInternalServerError)
			return
		}

		logger.Debug("found %d revisions for article: %s", len(revisions), id)
		respJson(w, revisions, http.StatusOK)
	})
}

// handleArticleRevision creates a handler for getting a specific revision of an article
func handleArticleRevision(l *jst_log.Logger, repo core.Repo[articles.Article]) http.Handler {
	logger := l.WithBreadcrumb("article_revisions").WithBreadcrumb("get")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var art articles.Article
		id := r.PathValue("id")
		revision := r.PathValue("revision")

		logger.Debug("called with id: %s and revision: %s", id, revision)

		idUuid, err := uuid.Parse(id)
		if err != nil {
			logger.Error("failed to parse id: %s", err.Error())
			http.Error(w, "failed to parse id", http.StatusBadRequest)
			return
		}

		// Parse revision as uint64
		var rev uint64
		if _, err := fmt.Sscanf(revision, "%d", &rev); err != nil {
			logger.Error("failed to parse revision: %s", err.Error())
			http.Error(w, "failed to parse revision", http.StatusBadRequest)
			return
		}

		art, err = repo.Get(idUuid.String())
		if err != nil {
			logger.Error("failed to get article revision: %s", err.Error())
			http.Error(w, "failed to get article revision", http.StatusInternalServerError)
			return
		}
		if art.Id == uuid.Nil {
			logger.Info("not found, article \"%s\" revision %d", id, rev)
			http.NotFound(w, r)
			return
		}

		logger.Debug("article: %s (rev: %d)", art.Slug, art.Rev)
		respJson(w, art, http.StatusOK)
	})
}

func handleStaticFsFile(l *jst_log.Logger, embeddedFSs fs.FS, filename string) http.Handler {
	logger := l.WithBreadcrumb("static").WithBreadcrumb(filename)

	// Check if file exists and log size, panic if not found
	info, err := fs.Stat(embeddedFSs, filename)
	if err != nil {
		logger.Error("static file not found: %s", filename)
		panic(fmt.Sprintf("static file not found: %s", filename))
	}
	logger.Debug("ready - file size: %d bytes", info.Size())

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")
		http.ServeFileFS(w, r, embeddedFSs, filename)
	})
}

func handleStaticFs(l *jst_log.Logger, embeddedFS fs.FS) http.Handler {
	logger := l.WithBreadcrumb("static")

	err := fs.WalkDir(embeddedFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				logger.Warn("failed to get info for file %s: %v", path, err)
				return nil
			}
			logger.Debug("found file: %s (size: %d bytes)", path, info.Size())
		}
		return nil
	})
	if err != nil {
		logger.Error("failed to walk directory: %v", err)
		panic(fmt.Sprintf("failed to walk directory: %v", err))
	}
	logger.Debug("ready")

	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")
		http.ServeFileFS(w, r, embeddedFS, "/"+r.URL.Path)
	}))
}

// - short urls

// handleShortUrlList creates a handler for listing short URLs
func handleShortUrlList(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	logger := l.WithBreadcrumb("shorturls").WithBreadcrumb("list")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// Get user from context
		// user, ok := r.Context().Value(who.UserKey).(whoApi.User)
		// if !ok {
		// 	logger.Warn("user not found in context")
		// 	http.Error(w, "unauthorized", http.StatusUnauthorized)
		// 	return
		// }

		// Parse query parameters
		createdBy := r.URL.Query().Get("createdBy")
		limit := 50
		offset := 0
		if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
			if l, err := fmt.Sscanf(limitStr, "%d", &limit); err != nil || l != 1 {
				http.Error(w, "invalid limit parameter", http.StatusBadRequest)
				return
			}
		}
		if offsetStr := r.URL.Query().Get("offset"); offsetStr != "" {
			if o, err := fmt.Sscanf(offsetStr, "%d", &offset); err != nil || o != 1 {
				http.Error(w, "invalid offset parameter", http.StatusBadRequest)
				return
			}
		}

		// If no createdBy specified, use current user
		// if createdBy == "" {
		// 	createdBy = user.ID
		// }

		// Create request
		req := shortUrlApi.ShortUrlListRequest{
			CreatedBy: createdBy,
			Limit:     limit,
			Offset:    offset,
		}

		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// Send request to short URL service
		msg, err := tracing.Request(r.Context(), nc,
			shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlList,
			reqBytes,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to request short urls: timeout")
				http.Error(w, "gateway timeout while requesting short urls", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to request short urls: %v", err)
			http.Error(w, "failed to get short urls", http.StatusInternalServerError)
			return
		}

		// Parse response
		var resp shortUrlApi.ShortUrlListResponse
		if err := json.Unmarshal(msg.Data, &resp); err != nil {
			logger.Error("failed to unmarshal response: %v", err)
			http.Error(w, "failed to parse response", http.StatusInternalServerError)
			return
		}

		logger.Debug("found %d short urls", len(resp.ShortUrls))
		respJson(w, resp, http.StatusOK)
	})
}

// handleShortUrlCreate creates a handler for creating new short URLs
func handleShortUrlCreate(l *jst_log.Logger, nc *nats.Conn, check authorize) http.Handler {
	logger := l.WithBreadcrumb("shorturls").WithBreadcrumb("create")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// Parse request body
		var req shortUrlApi.ShortUrlCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.Warn("failed to decode request: %v", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		// An anonymous request must never claim a Who identity.
		req.CreatedBy = userIDFromRequest(r)

		// Validate required fields
		if req.TargetURL == "" {
			http.Error(w, "target URL is required", http.StatusBadRequest)
			return
		}

		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		if req.CreatedBy != "" && !check.require(w, r, req.CreatedBy, reqBytes, rights.URLCreate) {
			return
		}
		msg, err := tracing.Request(r.Context(), nc,
			shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlCreate,
			reqBytes,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to create short url: timeout")
				http.Error(w, "gateway timeout while creating short url", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to create short url: %v", err)
			http.Error(w, "failed to create short url", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			errorMsg := string(msg.Data)
			logger.Error("service error: %s - %s", errorCode, errorMsg)

			switch errorCode {
			case "SHORT_CODE_TAKEN":
				http.Error(w, "short code already exists", http.StatusConflict)
			case "INVALID_REQUEST":
				http.Error(w, errorMsg, http.StatusBadRequest)
			default:
				http.Error(w, "service error", http.StatusInternalServerError)
			}
			return
		}

		// Parse response
		var resp shortUrlApi.ShortUrl
		if err := json.Unmarshal(msg.Data, &resp); err != nil {
			logger.Error("failed to unmarshal response: %v", err)
			http.Error(w, "failed to parse response", http.StatusInternalServerError)
			return
		}

		logger.Debug("created short url: %s", resp.ShortCode)
		respJson(w, resp, http.StatusCreated)
	})
}

func getShortURL(w http.ResponseWriter, r *http.Request, nc *nats.Conn, id string) (shortUrlApi.ShortUrl, bool) {
	var resp shortUrlApi.ShortUrl
	if id == "" {
		http.Error(w, "id is required", http.StatusBadRequest)
		return resp, false
	}

	reqBytes, err := json.Marshal(shortUrlApi.ShortUrlGetRequest{ID: id})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return resp, false
	}

	msg, err := tracing.Request(r.Context(), nc,
		shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlGet,
		reqBytes,
		4*time.Second,
	)
	if err != nil {
		if err == nats.ErrTimeout {
			http.Error(w, "gateway timeout while fetching short url", http.StatusGatewayTimeout)
			return resp, false
		}

		http.Error(w, "failed to get short url", http.StatusInternalServerError)
		return resp, false
	}

	if msg.Header.Get("Nats-Service-Error") != "" {
		errorCode := msg.Header.Get("Nats-Service-Error-Code")
		if errorCode == "NOT_FOUND" {
			http.NotFound(w, r)
			return resp, false
		}
		http.Error(w, "service error", http.StatusInternalServerError)
		return resp, false
	}

	if err := json.Unmarshal(msg.Data, &resp); err != nil || resp.ID != id {
		http.Error(w, "failed to parse response", http.StatusInternalServerError)
		return resp, false
	}

	return resp, true
}

func handleShortUrlGet(nc *nats.Conn) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if link, ok := getShortURL(w, r, nc, r.PathValue("id")); ok {
			respJson(w, link, http.StatusOK)
		}
	})
}

// CreatedBy is immutable. No role, including Admin, transfers ownership.
func ownsShortURL(w http.ResponseWriter, r *http.Request, nc *nats.Conn, id string) bool {
	link, ok := getShortURL(w, r, nc, id)
	if !ok {
		return false
	}
	if link.CreatedBy == "" || link.CreatedBy != userIDFromRequest(r) {
		accessError(w, rights.ErrDenied)
		return false
	}
	return true
}

// handleShortUrlUpdate creates a handler for updating short URLs
func handleShortUrlUpdate(l *jst_log.Logger, nc *nats.Conn, check authorize) http.Handler {
	logger := l.WithBreadcrumb("shorturls").WithBreadcrumb("update")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// Get user from context
		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok || user.ID == "" {
			logger.Warn("user not found in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		id := r.PathValue("id")
		if id == "" {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}

		// Parse request body
		var req shortUrlApi.ShortUrlUpdateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.Warn("failed to decode request: %v", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		req.ID = id

		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		if !check.require(w, r, id, reqBytes, rights.URLEdit) || !ownsShortURL(w, r, nc, id) {
			return
		}
		msg, err := tracing.Request(r.Context(), nc,
			shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlUpdate,
			reqBytes,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to update short url: timeout")
				http.Error(w, "gateway timeout while updating short url", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to update short url: %v", err)
			http.Error(w, "failed to update short url", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			errorMsg := string(msg.Data)
			logger.Error("service error: %s - %s", errorCode, errorMsg)

			switch errorCode {
			case "NOT_FOUND":
				http.NotFound(w, r)
			case "SHORT_CODE_TAKEN":
				http.Error(w, "short code already exists", http.StatusConflict)
			case "INVALID_REQUEST":
				http.Error(w, errorMsg, http.StatusBadRequest)
			default:
				http.Error(w, "service error", http.StatusInternalServerError)
			}
			return
		}

		// Parse response
		var resp shortUrlApi.ShortUrl
		if err := json.Unmarshal(msg.Data, &resp); err != nil {
			logger.Error("failed to unmarshal response: %v", err)
			http.Error(w, "failed to parse response", http.StatusInternalServerError)
			return
		}

		logger.Debug("updated short url: %s", resp.ShortCode)
		respJson(w, resp, http.StatusOK)
	})
}

// handleShortUrlDelete creates a handler for deleting short URLs
func handleShortUrlDelete(l *jst_log.Logger, nc *nats.Conn, check authorize) http.Handler {
	logger := l.WithBreadcrumb("shorturls").WithBreadcrumb("delete")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// Get user from context
		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok || user.ID == "" {
			logger.Warn("user not found in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		id := r.PathValue("id")
		if id == "" {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}

		// Create request
		req := shortUrlApi.ShortUrlDeleteRequest{
			ID: id,
		}

		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		if !check.require(w, r, id, reqBytes, rights.URLDelete) || !ownsShortURL(w, r, nc, id) {
			return
		}
		msg, err := tracing.Request(r.Context(), nc,
			shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlDelete,
			reqBytes,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to delete short url: timeout")
				http.Error(w, "gateway timeout while deleting short url", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to delete short url: %v", err)
			http.Error(w, "failed to delete short url", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			if errorCode == "NOT_FOUND" {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "service error", http.StatusInternalServerError)
			return
		}

		// Parse response
		var resp shortUrlApi.ShortUrlDeleteResponse
		if err := json.Unmarshal(msg.Data, &resp); err != nil {
			logger.Error("failed to unmarshal response: %v", err)
			http.Error(w, "failed to parse response", http.StatusInternalServerError)
			return
		}

		logger.Debug("deleted short url: %s", resp.IDDeleted)
		respJson(w, resp, http.StatusOK)
	})
}

// handleShortUrlRedirect creates a handler for redirecting short URLs
func handleShortUrlRedirect(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	logger := l.WithBreadcrumb("shorturls").WithBreadcrumb("redirect")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		shortCode := r.PathValue("shortCode")
		if shortCode == "" {
			http.NotFound(w, r)
			return
		}

		// Create request
		req := shortUrlApi.ShortUrlGetRequest{
			ShortCode: shortCode,
		}

		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// Send request to short URL service
		msg, err := tracing.Request(r.Context(), nc,
			shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlGet,
			reqBytes,
			4*time.Second,
		)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to get short url: timeout")
				http.Error(w, "gateway timeout while fetching short url", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to get short url: %v", err)
			http.Error(w, "failed to get short url", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			if errorCode == "NOT_FOUND" {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "service error", http.StatusInternalServerError)
			return
		}

		// Parse response
		var shortUrl shortUrlApi.ShortUrl
		if err := json.Unmarshal(msg.Data, &shortUrl); err != nil {
			logger.Error("failed to unmarshal response: %v", err)
			http.Error(w, "failed to parse response", http.StatusInternalServerError)
			return
		}

		// Check if short URL is active
		if !shortUrl.IsActive {
			http.Error(w, "short URL is inactive", http.StatusGone)
			return
		}

		// Increment access count
		traceCtx := tracing.Detach(r.Context())
		go func() {
			accessReq := shortUrlApi.ShortUrlAccessRequest{
				ShortCode: shortCode,
			}
			accessReqBytes, err := json.Marshal(accessReq)
			if err != nil {
				logger.Error("failed to marshal access request: %v", err)
				return
			}

			// Call the access endpoint to track the redirect
			accessMsg, err := tracing.Request(traceCtx, nc,
				shortUrlApi.Subj.ShortUrlGroup+"."+shortUrlApi.Subj.ShortUrlAccess,
				accessReqBytes,
				4*time.Second,
			)
			if err != nil {
				if err == nats.ErrTimeout {
					logger.Error("failed to track access: timeout")
					return
				}
				logger.Error("failed to track access: %v", err)
				return
			}

			// Check for service errors
			if accessMsg.Header.Get("Nats-Service-Error") != "" {
				logger.Error("access tracking failed: %s", string(accessMsg.Data))
				return
			}
		}()

		logger.Debug("redirecting %s to %s", shortCode, shortUrl.TargetURL)
		http.Redirect(w, r, shortUrl.TargetURL, http.StatusMovedPermanently)
	})
}

// --- NOTIFICATION HANDLERS ---

const guestNotificationID = "-"

func handleNotificationSend(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	type Req struct {
		Message string `json:"message"`
	}
	type Resp struct {
		Status  string `json:"status"`
		Message string `json:"message"`
		ID      string `json:"id"`
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			user whoApi.User
			req  Req
		)
		logger := l.WithBreadcrumb("handleNotificationSend")

		// Get user from context
		user, ok := r.Context().Value(who.ContextKey).(whoApi.User)
		if !ok {
			user = whoApi.User{
				ID:       guestNotificationID,
				Username: "guest",
			}
		} else {
			whoReq := whoApi.UserGetRequest{
				ID: user.ID,
			}
			whoReqBytes, err := json.Marshal(whoReq)
			if err != nil {
				logger.Error("failed to marshal who request: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			msg, err := tracing.Request(r.Context(), nc, whoApi.Subj.UserGroup+"."+whoApi.Subj.UserGet, whoReqBytes, 4*time.Second)
			if err != nil {
				if err == nats.ErrTimeout {
					logger.Error("failed to get user: timeout")
					http.Error(w, "gateway timeout while getting user", http.StatusGatewayTimeout)
					return
				}
				logger.Error("failed to get user: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			if err := json.Unmarshal(msg.Data, &user); err != nil {
				logger.Error("failed to unmarshal user: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
		}

		// Parse request body
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.Error("failed to decode request: %v", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		if req.Message == "" {
			http.Error(w, "message is required", http.StatusBadRequest)
			return
		}

		// Create notification
		notification := ntfy.Notification{
			ID:        uuid.New().String(),
			UserID:    user.ID,
			Title:     user.Username + "@jst.dev",
			Message:   req.Message,
			Category:  "jst.dev",
			Priority:  ntfy.PriorityNormal,
			NtfyTopic: "jst",
			Data:      map[string]interface{}{},
			CreatedAt: time.Now(),
		}

		// Set default priority if not provided
		if notification.Priority == "" {
			notification.Priority = ntfy.PriorityNormal
		}

		// Marshal notification
		notificationBytes, err := json.Marshal(notification)
		if err != nil {
			logger.Error("failed to marshal notification: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// Send notification via NATS
		msg, err := tracing.Request(r.Context(), nc, ntfy.SubjectNotification, notificationBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to send notification: timeout")
				http.Error(w, "gateway timeout while sending notification", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to send notification: %v", err)
			http.Error(w, "failed to send notification", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			if errorCode == "400" {
				http.Error(w, string(msg.Data), http.StatusBadRequest)
				return
			}
			http.Error(w, "notification service error", http.StatusInternalServerError)
			return
		}

		// Return success response
		respJson(w, Resp{
			Status:  "success",
			Message: "Notification sent successfully",
			ID:      notification.ID,
		}, http.StatusOK)
	})
}

func handleConvoRoom(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	logger := l.WithBreadcrumb("convo_room")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// Get user from context
		// user, ok := r.Context().Value(who.UserKey).(whoApi.User)
		// if !ok {
		// 	logger.Warn("user not found in context")
		// 	http.Error(w, "unauthorized", http.StatusUnauthorized)
		// 	return
		// }

		// Create request
		req := convoApi.RoomCreateRequest{
			Name:   "new-room",
			Public: true,
			Users:  []string{"3f179150-0463-4f3c-8ce3-a18f71d28102"},
		}
		reqBytes, err := json.Marshal(req)
		if err != nil {
			logger.Error("failed to marshal request: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// Send request to convo service
		msg, err := tracing.Request(r.Context(), nc, convoApi.SubjConvoGroup+"."+convoApi.SubjRoomCreate, reqBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to create room: timeout")
				http.Error(w, "gateway timeout while creating room", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to create room: %v", err)
			http.Error(w, "failed to create room", http.StatusInternalServerError)
			return
		}

		// Check for service errors
		if msg.Header.Get("Nats-Service-Error") != "" {
			errorCode := msg.Header.Get("Nats-Service-Error-Code")
			if errorCode == "400" {
				http.Error(w, string(msg.Data), http.StatusBadRequest)
				return
			}
			return
		}
	})
}
func handleConvoMessage(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	type Req struct {
		Message string `json:"message"`
		User    string `json:"user"`
	}

	logger := l.WithBreadcrumb("convo_message")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			req      Req
			user     whoApi.User
			convoMsg convoApi.Message
		)
		logger.Debug("called")

		roomId := r.PathValue("room_id")
		if roomId == "" {
			http.Error(w, "room id is required", http.StatusBadRequest)
			return
		}
		logger.Debug("room id: %s", roomId)

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.Error("failed to decode request: %v", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		logger.Debug("message: %v", req)

		if req.Message == "" {
			http.Error(w, "message is required", http.StatusBadRequest)
			return
		}
		// user, ok := r.Context().Value(who.UserKey).(whoApi.User)
		// if !ok {
		// 	http.Error(w, "user not found", http.StatusUnauthorized)
		// 	return
		// }
		if user.ID == "" {
			// http.Error(w, "user id is required", http.StatusBadRequest)
			user.ID = "no_user"
			return
		}

		convoMsg = convoApi.Message{
			User:        user.ID,
			Content:     req.Message,
			Room:        roomId,
			TimestampMs: (int)(time.Now().UnixMilli()),
		}

		logger.Debug("convo msg: %v", convoMsg)
		err := convoApi.MessagePub(nc, convoMsg)
		if err != nil {
			logger.Error("failed to publish message: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		respJson(w, "message sent", http.StatusOK)
		logger.Debug("message sent: %v", convoMsg)
	})
}

func handleChatRequest(l *jst_log.Logger, nc *nats.Conn) http.Handler {
	type Resp struct {
		RoomID string `json:"room_id"`
	}

	logger := l.WithBreadcrumb("chat_request")
	logger.Debug("ready")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("called")

		// 1. Generate room_id
		roomID := uuid.New().String()
		logger.Debug("generated room_id: %s", roomID)

		// 2. Create room metadata
		room := convoApi.Room{
			Id:     roomID,
			Name:   "Chat Request",
			Public: true,
			Users:  []string{},
		}

		// 3. Store in KV
		roomBytes, err := json.Marshal(room)
		if err != nil {
			logger.Error("failed to marshal room: %v", err)
			http.Error(w, "failed to create room", http.StatusInternalServerError)
			return
		}

		js, err := nc.JetStream()
		if err != nil {
			logger.Error("failed to get JetStream: %v", err)
			http.Error(w, "failed to create room", http.StatusInternalServerError)
			return
		}

		kv, err := js.KeyValue("convo_room")
		if err != nil {
			logger.Error("failed to get convo_room KV: %v", err)
			http.Error(w, "failed to create room", http.StatusInternalServerError)
			return
		}

		revision, err := kv.Put(roomID, roomBytes)
		if err != nil {
			logger.Error("failed to store room in KV: %v", err)
			http.Error(w, "failed to create room", http.StatusInternalServerError)
			return
		}

		// 4. Send ntfy notification via ntfy service
		notification := ntfy.Notification{
			ID:        uuid.New().String(),
			UserID:    guestNotificationID,
			Title:     "New Chat Request",
			Message:   fmt.Sprintf("New chat request: https://jst.dev/chat/%s", roomID),
			Category:  "jst.dev",
			Priority:  ntfy.PriorityHigh,
			NtfyTopic: "jst",
			Data:      map[string]interface{}{"room_id": roomID},
			CreatedAt: time.Now(),
		}

		notificationBytes, err := json.Marshal(notification)
		if err != nil {
			logger.Error("failed to marshal notification: %v", err)
			http.Error(w, "failed to marshal notification", http.StatusInternalServerError)
			return
		}
		reply, err := tracing.Request(r.Context(), nc, ntfy.SubjectNotification, notificationBytes, 4*time.Second)
		if err != nil {
			if err == nats.ErrTimeout {
				logger.Error("failed to send notification: timeout")
				http.Error(w, "gateway timeout while sending notification", http.StatusGatewayTimeout)
				return
			}
			logger.Error("failed to send notification: %v", err)
			http.Error(w, "failed to send notification", http.StatusInternalServerError)
			return
		}
		if reply.Header.Get(micro.ErrorHeader) != "" {
			// Remove only the untouched room when delivery was explicitly rejected.
			if err := kv.Delete(roomID, nats.LastRevision(revision)); err != nil {
				logger.Error("failed to remove unannounced room: %v", err)
			}
			http.Error(w, "notification service error", http.StatusBadGateway)
			return
		}
		logger.Debug("notification sent successfully")
		// 5. Return response
		logger.Debug("chat request created successfully: %s", roomID)
		respJson(w, Resp{RoomID: roomID}, http.StatusOK)
	})
}

// --- HELPERS ---

// respJson builds and writes a JSON response
func respJson(w http.ResponseWriter, content any, code int) {
	respBytes, err := json.Marshal(content)
	if err != nil {
		http.Error(w, "failed to marshal json", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if _, err := w.Write(respBytes); err != nil {
		http.Error(w, "failed to write response", http.StatusInternalServerError)
		return
	}
}
