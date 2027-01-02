package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	"jst_dev/server/articles"
	"jst_dev/server/jst_log"
	"jst_dev/server/talk"
	"jst_dev/server/urlShort"
	links "jst_dev/server/urlShort/api"
	"jst_dev/server/who"
)

func sample() seed {
	const prefix = "https://example.test/a?x="
	return seed{Username: "tester", Password: "sample+1",
		Articles: []articles.Article{
			{Id: uuid.New(), Slug: "public", Title: "Public", PublishedAt: 12345, Content: "Hello", Rev: 12, Owner: "old"},
			{Id: uuid.New(), Slug: "draft", Title: "Draft", Content: "Private", CreatedBy: "old"},
		},
		Links: []links.ShortUrl{
			{ShortCode: "Example", TargetURL: prefix + strings.Repeat("x", 8000-len(prefix)), IsActive: true, AccessCount: 75, CreatedBy: "old"},
			{ShortCode: "off", TargetURL: "https://example.test/disabled"},
			{ShortCode: "held", TargetURL: "https://example.test/held", IsActive: true, Suspended: true},
		},
	}
}

func TestBootstrapReopens(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "site")
	in := sample()
	if err := initialize(ctx, dir, 18410, in); err != nil {
		t.Fatal(err)
	}
	env, err := godotenv.Read(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if env["FLY_REGION"] != "local" || env["NTFY_DISABLED"] != "true" || env["PORT"] != "18410" || env["SCION_ROOT_KEY"] != "" || env["JST_SEED_PASSWORD"] != "" {
		t.Fatal("unexpected instance configuration")
	}
	if err := initialize(ctx, dir, 18411, sample()); !errors.Is(err, os.ErrExist) {
		t.Fatalf("refusing to overwrite an existing site: %v", err)
	}
	key, err := access.Key(env["SCION_KEY"])
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(filepath.Join(dir, "scion-root.key"))
	if err != nil {
		t.Fatal(err)
	}
	if offline, err := access.Key(string(root)); err != nil || offline == key {
		t.Fatal("expected a separate offline root")
	}
	log := jst_log.NewLogger("test", jst_log.DefaultSubjects())
	nc, ns, err := talk.EmbeddedServer(ctx, talk.Conf{ServerName: "jst", StoreDir: filepath.Join(dir, "data")}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { nc.Close(); ns.Shutdown(); ns.WaitForShutdown() }()
	log.Connect(nc)
	users, err := who.New(ctx, &who.Conf{NatsConn: nc, Logger: log, JwtSecret: []byte(env["JWT_SECRET"]), Pepper: env["PASSWORD_PEPPER_V1"]})
	if err != nil {
		t.Fatal(err)
	}
	people, err := users.Accounts(ctx)
	if err != nil || len(people) != 1 || people[0].Username != in.Username || uuid.Validate(people[0].ID) != nil {
		t.Fatal("missing seed account", err)
	}
	id := people[0].ID
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	grants, err := access.Open(ctx, js, key)
	if err != nil {
		t.Fatal(err)
	}
	actions, _, err := grants.Hints(ctx, id)
	if err != nil || len(actions) != len(access.Catalog()) {
		t.Fatal("missing operator permissions", err)
	}
	blog, err := articles.OpenStore(ctx, nc)
	if err != nil {
		t.Fatal(err)
	}
	defer blog.Close()
	posts, err := blog.List(ctx, articles.Audience{})
	if err != nil || len(posts) != 1 || posts[0].PublishedAt != 12345 || posts[0].Id != in.Articles[0].Id {
		t.Fatal("public article list changed", err)
	}
	draft, err := blog.Focus(ctx, articles.Audience{DraftOwner: id}, in.Articles[1].Id.String())
	if err != nil || draft.Content != "Private" || draft.Owner != id || draft.CreatedBy != id {
		t.Fatal("draft missing or misattributed", err)
	}
	urls, err := urlShort.New(ctx, &urlShort.Conf{NatsConn: nc, Logger: log, Store: "kv"})
	if err != nil {
		t.Fatal(err)
	}
	defer urls.Close()
	for _, want := range sample().Links {
		link, err := urls.Resolve(want.ShortCode)
		if err != nil || link.CreatedBy != id || link.IssuedBy != id || link.TargetURL != want.TargetURL ||
			link.AccessCount != 0 || link.IsActive != want.IsActive || link.Suspended != want.Suspended {
			t.Fatal("redirect or owner changed", err)
		}
	}
}

func TestBootstrapValidatesBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*seed){
		"bad password":      func(s *seed) { s.Password = "password" },
		"duplicate article": func(s *seed) { s.Articles[1].Id = s.Articles[0].Id },
		"duplicate slug":    func(s *seed) { s.Articles[1].Slug = s.Articles[0].Slug },
		"duplicate code":    func(s *seed) { s.Links[1].ShortCode = " example " },
		"invalid URL":       func(s *seed) { s.Links[1].TargetURL = "file:///tmp/test" },
		"oversized URL":     func(s *seed) { s.Links[0].TargetURL += "x" },
	} {
		t.Run(name, func(t *testing.T) {
			s := sample()
			change(&s)
			dir := filepath.Join(t.TempDir(), "site")
			if initialize(t.Context(), dir, 18410, s) == nil {
				t.Fatal("accepted invalid seed")
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("created a partial instance")
			}
		})
	}
}
