package web

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"jst_dev/server/access"
	rights "jst_dev/server/access/api"
	whoAPI "jst_dev/server/who/api"
)

//go:embed management/*
var managementFiles embed.FS

var managementHTML = template.Must(template.New("access").Funcs(template.FuncMap{
	"has":     slices.Contains[[]string, string],
	"expires": func(t int64) string { return time.Unix(t, 0).UTC().Format("2 Jan, 15:04 UTC") },
	"permission": func(p string) string {
		return map[string]string{
			rights.Create: "Create articles", rights.Edit: "Edit articles", rights.Delete: "Delete articles", rights.Publish: "Publish and unpublish",
			rights.ViewPhos: "View Phos traces", rights.ManageRoles: "Manage role templates", rights.Invite: "Invite people", rights.ManageUsers: "View users and assign roles",
		}[p]
	},
}).ParseFS(managementFiles, "management/*.html"))

type managementPage struct {
	rights.Directory
	Accounts                             []whoAPI.UserFullResponse
	Subject, Tab, Notice, Problem, Token string
	CanManage, CanInvite, CanDefine      bool
	Catalog                              []string
	Available                            []string
}

func (m Management) routes(mux *http.ServeMux) {
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /admin/users", m.serve)
	mux.Handle("POST /admin/users", protect.Handler(http.HandlerFunc(m.serve)))
	mux.HandleFunc("GET /join", m.serve)
	mux.Handle("POST /join/accept", protect.Handler(http.HandlerFunc(m.serve)))
	for _, file := range []string{"access.css", "access.js"} {
		mux.HandleFunc("GET /management/"+file, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, managementFiles, "management/"+file)
		})
	}
}

func accessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rights.ErrDenied):
		http.Error(w, "Access denied.", http.StatusForbidden)
	case errors.Is(err, rights.ErrInvalid), errors.Is(err, rights.ErrConflict), errors.Is(err, rights.ErrInvite):
		http.Error(w, "Access has changed. Reload and try again.", http.StatusConflict)
	default:
		http.Error(w, "Access is temporarily unavailable.", http.StatusServiceUnavailable)
	}
}

func renderAccess(w http.ResponseWriter, status int, name string, p managementPage) {
	var body strings.Builder
	if err := managementHTML.ExecuteTemplate(&body, name, &p); err != nil {
		http.Error(w, "Unable to load this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body.String()))
}

func (m Management) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Del("Access-Control-Allow-Credentials")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid form.", 400)
			return
		}
	}
	if r.URL.Path == "/join" || r.URL.Path == "/join/accept" {
		m.join(ctx, w, r)
		return
	}
	actor := userIDFromRequest(r)
	if actor == "" {
		http.Error(w, "Sign in to manage access.", 401)
		return
	}
	if m.Grants == nil || !m.Users.Active(ctx, actor) {
		accessError(w, rights.ErrDenied)
		return
	}
	p := managementPage{Subject: actor, Tab: r.URL.Query().Get("tab"), Catalog: access.Catalog()}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		var err error
		p.Token, err = m.change(ctx, actor, r)
		switch {
		case errors.Is(err, rights.ErrConflict):
			status, p.Problem = 409, "Access changed while you were editing. Review the current settings and try again."
		case errors.Is(err, rights.ErrInvalid):
			status, p.Problem = 400, "Check the name, permissions or email. Duplicate entries and changes to roles in use are blocked."
		case err != nil:
			accessError(w, err)
			return
		case p.Token != "":
			p.Tab = "invites"
		default:
			http.Redirect(w, r, "/admin/users?tab="+safeTab(p.Tab)+"&saved=1", http.StatusSeeOther)
			return
		}
	} else if r.URL.Query().Get("saved") == "1" {
		p.Notice = "Changes saved."
	}
	var err error
	p.Directory, err = m.Grants.Directory(ctx, actor)
	if err != nil {
		accessError(w, err)
		return
	}
	p.CanManage = slices.Contains(p.Actions, rights.ManageUsers)
	p.CanDefine = slices.Contains(p.Actions, rights.ManageRoles)
	p.CanInvite = slices.Contains(p.Actions, rights.Invite)
	if p.CanManage {
		p.Accounts, err = m.Users.Accounts(ctx)
		if err != nil {
			accessError(w, err)
			return
		}
	}
	p.Tab = safeTab(p.Tab)
	if p.Tab == "people" && !p.CanManage {
		p.Tab = "invites"
	}
	if p.Tab == "invites" && !p.CanManage && !p.CanInvite {
		p.Tab = "roles"
	}
	for name, role := range p.Roles {
		if grantable(role, p.Delegations) {
			p.Available = append(p.Available, name)
		}
	}
	slices.Sort(p.Available)
	renderAccess(w, status, "users", p)
}

func safeTab(value string) string {
	if value == "roles" || value == "invites" {
		return value
	}
	return "people"
}

func grantable(role rights.Role, permissions []string) bool {
	for _, set := range [][]string{role.Act, role.Delegate} {
		for _, p := range set {
			if !slices.Contains(permissions, p) {
				return false
			}
		}
	}
	return true
}

func (m Management) change(ctx context.Context, actor string, r *http.Request) (string, error) {
	f := r.PostForm
	revision, err := strconv.ParseUint(f.Get("revision"), 10, 64)
	if err != nil {
		return "", rights.ErrInvalid
	}
	role := f.Get("role")
	switch f.Get("op") {
	case "assign":
		id := f.Get("id")
		if !m.Users.Active(ctx, id) {
			return "", rights.ErrInvalid
		}
		return "", m.Grants.Assign(ctx, actor, revision, id, role)
	case "role":
		return "", m.Grants.AddRole(ctx, actor, revision, rights.Role{Name: role, Act: f["act"], Delegate: f["delegate"]})
	case "remove":
		return "", m.Grants.RemoveRole(ctx, actor, revision, role)
	case "invite":
		d, err := m.Grants.Directory(ctx, actor)
		if err != nil {
			return "", err
		}
		if !slices.Contains(d.Actions, rights.Invite) {
			return "", rights.ErrDenied
		}
		users, err := m.Users.Accounts(ctx)
		if err != nil {
			return "", err
		}
		for _, u := range users {
			if strings.EqualFold(u.Email, strings.TrimSpace(f.Get("email"))) {
				return "", rights.ErrInvalid
			}
		}
		return m.Grants.Invite(ctx, actor, revision, f.Get("email"), role)
	case "cancel":
		return "", m.Grants.Cancel(ctx, actor, revision, f.Get("id"))
	}
	return "", rights.ErrInvalid
}

func (m Management) join(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	p := managementPage{}
	status := 200
	if r.Method == http.MethodPost {
		f := r.PostForm
		email := strings.ToLower(strings.TrimSpace(f.Get("email")))
		err := m.Grants.Accept(ctx, f.Get("token"), email, func(id, issuer string) (func() error, error) {
			if !m.Users.Active(ctx, issuer) {
				return nil, rights.ErrInvite
			}
			return m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{Username: strings.TrimSpace(f.Get("username")), Email: email, Password: f.Get("password")})
		})
		switch {
		case err == nil:
			p.Notice = "Account created. You can now sign in."
		case errors.Is(err, whoAPI.ErrRegistration):
			status, p.Problem = 400, "Check your details or try another username. Reopen your invitation to try again."
		case errors.Is(err, rights.ErrConflict):
			status, p.Problem = 409, "Access changed. Reopen your invitation and try again."
		case errors.Is(err, rights.ErrInvite):
			status, p.Problem = 400, "This link is invalid, expired, already used or intended for a different email address."
		default:
			accessError(w, err)
			return
		}
	}
	renderAccess(w, status, "join", p)
}
