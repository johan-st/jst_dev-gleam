package articles

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"jst_dev/server/internal/testbroker"
)

func TestWarmKVRecovery(t *testing.T) {
	ctx := t.Context()
	nc := testbroker.Start(t)()
	open := func() *Store {
		t.Helper()
		s, err := OpenStore(ctx, nc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	s := open()
	save := func(a Article) Article {
		t.Helper()
		next, err := s.Save(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	draft := save(Article{Id: uuid.New(), Content: "draft"})
	if _, err := s.Save(ctx, Article{Id: draft.Id}); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate create", err)
	}
	deleted := save(Article{Id: uuid.New(), PublishedAt: 1})
	if err := s.Remove(ctx, deleted.Id.String(), deleted.Rev); err != nil {
		t.Fatal(err)
	}

	// The last document exceeds the aggregate body budget. Its exact revision
	// must still be readable after a cold start against the same broker.
	body := strings.Repeat("x", 900<<10)
	var last Article
	for range 10 {
		last = save(Article{Id: uuid.New(), Content: body, PublishedAt: 1})
	}
	check := func(s *Store) {
		t.Helper()
		public, err := s.List(ctx, Audience{})
		if err != nil || len(public) != 10 {
			t.Fatal("incorrect public snapshot", len(public), err)
		}
		all, err := s.List(ctx, Audience{AllDrafts: true})
		if err != nil || len(all) != 11 {
			t.Fatal("incorrect private snapshot", len(all), err)
		}
		a, err := s.Focus(ctx, Audience{}, last.Id.String())
		if err != nil || a.Rev != last.Rev || a.Content != body {
			t.Fatal("lost overflow revision", err)
		}
		if a, err = s.Focus(ctx, Audience{}, draft.Id.String()); err != nil || a.Id != uuid.Nil {
			t.Fatal("draft in public focus", err)
		}
	}
	check(s)
	s.Close()
	check(open())
}
