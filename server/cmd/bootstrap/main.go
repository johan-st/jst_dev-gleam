// Command bootstrap initializes a new, offline instance for run-app -local.
// The input on stdin is private. Never echo it or accept a password as a flag.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	"jst_dev/server/articles"
	"jst_dev/server/jst_log"
	"jst_dev/server/talk"
	"jst_dev/server/urlShort"
	links "jst_dev/server/urlShort/api"
	"jst_dev/server/who"
	account "jst_dev/server/who/api"
)

type seed struct {
	Username, Password string
	Articles           []articles.Article
	Links              []links.ShortUrl
}

func main() {
	dir := flag.String("dir", "", "new instance directory")
	port := flag.Int("port", 18410, "loopback HTTP port")
	flag.Parse()
	var in seed
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		log.Fatal("invalid seed input")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := initialize(ctx, *dir, *port, in); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Created one administrator, %d articles and %d short links.\n", len(in.Articles), len(in.Links))
}

// Replace source ownership and broker metadata. The local account gets a fresh
// identity, even when a production account has the same username.
func (s *seed) prepare(owner string) error {
	if len(s.Articles) == 0 {
		return errors.New("no articles supplied")
	}
	slugs, ids := map[string]bool{}, map[uuid.UUID]bool{}
	for i := range s.Articles {
		a := &s.Articles[i]
		if a.Id == uuid.Nil || ids[a.Id] || strings.TrimSpace(a.Slug) == "" || slugs[a.Slug] || a.Title == "" || a.PublishedAt < 0 {
			return fmt.Errorf("invalid or duplicate article at row %d", i+1)
		}
		ids[a.Id], slugs[a.Slug] = true, true
		a.Owner, a.CreatedBy, a.Rev, a.StructVersion = owner, owner, 0, 1
		if a.Tags == nil {
			a.Tags = []string{}
		}
	}
	codes := map[string]bool{}
	now := time.Now().Unix()
	for i := range s.Links {
		link := &s.Links[i]
		link.ShortCode = strings.ToLower(strings.TrimSpace(link.ShortCode))
		u, err := url.Parse(link.TargetURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
			link.ShortCode == "" || strings.ContainsAny(link.ShortCode, "/?#\\ \t\r\n") || codes[link.ShortCode] {
			return fmt.Errorf("invalid or duplicate short link at row %d", i+1)
		}
		codes[link.ShortCode] = true
		link.ID, link.CreatedBy, link.IssuedBy = uuid.NewString(), owner, owner
		link.AccessCount = 0
		link.CreatedAt, link.UpdatedAt = now, now
		if len(link.TargetURL) > links.MaxDestinationBytes || len((urlShort.ShortUrlRepoValue{ShortUrl: *link}).Bytes()) > urlShort.MaxRecordBytes {
			return fmt.Errorf("short link at row %d exceeds the store limit", i+1)
		}
	}
	return nil
}

func initialize(ctx context.Context, dir string, port int, in seed) error {
	if dir == "" || port < 1 || port > 65535 {
		return errors.New("supply a new directory and valid port")
	}
	user := account.UserCreateRequest{Username: in.Username, Password: in.Password}
	user.Normalize()
	if err := user.Validate(); err != nil {
		return fmt.Errorf("invalid seed user: %w", err)
	}
	owner := uuid.NewString()
	if err := in.prepare(owner); err != nil {
		return err
	}
	// Never open, merge into or remove a pre-existing JetStream directory.
	if err := os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("create new instance: %w", err)
	}

	var key, root, pepper [32]byte
	rand.Read(key[:])
	rand.Read(root[:])
	rand.Read(pepper[:])
	encode := base64.StdEncoding.EncodeToString
	secret := rand.Text()
	env := fmt.Sprintf(`FLY_APP_NAME=jst-local
FLY_REGION=local
PRIMARY_REGION=local
PORT=%d
PHOS_ENABLED=false
NTFY_DISABLED=true
JWT_SECRET=%s
PASSWORD_PEPPER_V1=%s
SCION_KEY=%s
`, port, secret, encode(pepper[:]), encode(key[:]))
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0600); err != nil {
		return err
	}
	// The operator's root never goes into the web process environment.
	if err := os.WriteFile(filepath.Join(dir, "scion-root.key"), []byte(encode(root[:])+"\n"), 0600); err != nil {
		return err
	}

	logger := jst_log.NewLogger("bootstrap", jst_log.DefaultSubjects())
	nc, ns, err := talk.EmbeddedServer(ctx, talk.Conf{ServerName: "jst", StoreDir: filepath.Join(dir, "data")}, logger)
	if err != nil {
		return err
	}
	defer func() { nc.Close(); ns.Shutdown(); ns.WaitForShutdown() }()
	logger.Connect(nc)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	users, err := who.New(ctx, &who.Conf{Logger: logger, NatsConn: nc, JwtSecret: []byte(secret), Pepper: encode(pepper[:])})
	if err != nil {
		return err
	}
	save, err := users.PrepareRegistration(ctx, owner, user)
	if err != nil {
		return err
	}
	if err = save(); err != nil {
		return err
	}
	if err = writeContent(ctx, nc, logger, in); err != nil {
		return err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	if err = access.Bootstrap(ctx, js, key, root, owner); err != nil {
		return err
	}
	_, err = access.Open(ctx, js, key)
	return err
}

func writeContent(ctx context.Context, nc *nats.Conn, logger *jst_log.Logger, in seed) error {
	blog, err := articles.OpenStore(ctx, nc)
	if err != nil {
		return err
	}
	defer blog.Close()
	for i, a := range in.Articles {
		if _, err = blog.Save(ctx, a); err != nil {
			return fmt.Errorf("save article %d: %w", i+1, err)
		}
	}
	repo, err := urlShort.NewShortUrlRepo(ctx, nc, logger)
	if err != nil {
		return err
	}
	defer repo.Close()
	for i, link := range in.Links {
		if err = repo.Put(link.ID, urlShort.ShortUrlRepoValue{ShortUrl: link}); err != nil {
			return fmt.Errorf("save link %d: %w", i+1, err)
		}
	}
	return nil
}
