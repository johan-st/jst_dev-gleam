package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"

	rights "jst_dev/server/access/api"
	"jst_dev/server/articles"
)

func articlePath(art articles.Article) []string {
	owner := art.Owner
	if owner == "" {
		owner = "legacy"
	}
	return []string{"article", owner, art.Id.String()}
}

// Check collection scopes once, before the store builds a snapshot. The
// caller cannot choose the owner of the audience or widen it via a cursor.
func (check authorize) articleAudience(r *http.Request) articles.Audience {
	id := userIDFromRequest(r)
	if check != nil && id != "" {
		cmd := []byte("read article catalog")
		if check(r, []string{"article"}, cmd, rights.ArticleRead) == nil {
			return articles.Audience{AllDrafts: true}
		}
		if check(r, []string{"article", id}, cmd, rights.ArticleRead) == nil {
			return articles.Audience{DraftOwner: id}
		}
	}
	return articles.Audience{}
}

func articleRoutes(mux *http.ServeMux, repo *articles.Store, check authorize) {
	mux.HandleFunc("GET /api/article", func(w http.ResponseWriter, r *http.Request) {
		privateDataHeaders(w)
		items, err := repo.List(r.Context(), check.articleAudience(r))
		if err != nil {
			articleError(w, err)
			return
		}
		respJson(w, map[string][]articles.Article{"articles": items}, http.StatusOK)
	})
	type handler func(http.ResponseWriter, *http.Request, string)
	route := func(pattern string, h handler) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			privateDataHeaders(w)
			id, err := uuid.Parse(r.PathValue("id"))
			if err != nil {
				http.Error(w, "Invalid article ID", http.StatusBadRequest)
				return
			}
			h(w, r, id.String())
		})
	}
	route("GET /api/article/{id}", func(w http.ResponseWriter, r *http.Request, key string) {
		a, err := repo.Focus(r.Context(), check.articleAudience(r), key)
		if err != nil {
			articleError(w, err)
			return
		}
		if a.Id == uuid.Nil {
			http.NotFound(w, r)
			return
		}
		respJson(w, a, http.StatusOK)
	})
	revisions := func(w http.ResponseWriter, r *http.Request, key string) {
		if userIDFromRequest(r) == "" {
			http.Error(w, "Sign in required.", http.StatusUnauthorized)
			return
		}
		current, err := repo.Current(r.Context(), key)
		if err != nil {
			articleError(w, err)
			return
		}
		if current.Id == uuid.Nil {
			http.NotFound(w, r)
			return
		}
		if !check.require(w, r, articlePath(current), []byte(r.URL.RequestURI()), rights.ArticleRead) {
			return
		}
		items, err := repo.Revisions(r.Context(), key)
		if err != nil {
			articleError(w, err)
			return
		}
		items = slices.DeleteFunc(items, func(a articles.Article) bool {
			return a.Id != current.Id || a.Owner != current.Owner
		})
		raw := r.PathValue("revision")
		if raw == "" {
			respJson(w, items, http.StatusOK)
			return
		}
		seq, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			http.Error(w, "Invalid revision", http.StatusBadRequest)
			return
		}
		for _, a := range items {
			if a.Rev == seq {
				respJson(w, a, http.StatusOK)
				return
			}
		}
		http.NotFound(w, r)
	}
	route("GET /api/article/{id}/revisions", revisions)
	route("GET /api/article/{id}/revisions/{revision}", revisions)
	mutate := func(w http.ResponseWriter, r *http.Request, key string) {
		ctx := r.Context()
		if userIDFromRequest(r) == "" {
			http.Error(w, "Sign in required.", http.StatusUnauthorized)
			return
		}
		before, err := repo.Current(ctx, key)
		if err != nil {
			articleError(w, err)
			return
		}
		if r.Method == http.MethodDelete {
			if !check.require(w, r, articlePath(before), []byte(key), rights.Delete) {
				return
			}
			if before.Id == uuid.Nil {
				http.NotFound(w, r)
				return
			}
			if err := repo.Remove(ctx, key, before.Rev); err != nil {
				articleError(w, err)
				return
			}
			respJson(w, "deleted", http.StatusOK)
			return
		}
		if before.Id == uuid.Nil {
			http.NotFound(w, r)
			return
		}
		a := before
		a.Tags = slices.Clone(before.Tags)
		if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
			http.Error(w, "Invalid article", http.StatusBadRequest)
			return
		}
		if a.PublishedAt < 0 {
			http.Error(w, "Invalid publication date", http.StatusBadRequest)
			return
		}
		stale := a.Rev != before.Rev
		a.Rev = before.Rev
		a.Id, a.StructVersion = before.Id, 1
		a.Owner, a.CreatedBy = before.Owner, before.CreatedBy
		if !check.require(w, r, articlePath(before), a.Bytes(), articleActions(before, a)...) {
			return
		}
		if stale {
			articleError(w, articles.ErrConflict)
			return
		}
		saved, err := repo.Save(ctx, a)
		if err != nil {
			articleError(w, err)
			return
		}
		if saved.PublishedAt == 0 && check(r, articlePath(saved), []byte(key), rights.ArticleRead) != nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		respJson(w, saved, http.StatusOK)
	}
	route("PUT /api/article/{id}", mutate)
	route("DELETE /api/article/{id}", mutate)
}

func articleError(w http.ResponseWriter, err error) {
	if errors.Is(err, articles.ErrConflict) {
		http.Error(w, "Article changed. Reload and try again.", http.StatusConflict)
		return
	}
	http.Error(w, "Article unavailable", http.StatusServiceUnavailable)
}
