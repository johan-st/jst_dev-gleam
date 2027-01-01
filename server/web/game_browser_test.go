package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	"jst_dev/server/ntfy"
	whoAPI "jst_dev/server/who/api"
)

// TestGameBrowser exercises the built SPA against isolated Who, Scion, game,
// chat and JetStream services. The browser only gets the site's loopback URL.
func TestGameBrowser(t *testing.T) {
	runBrowser(t, "JST_GAME_E2E", "game_access.cjs")
}

// TestSessionBrowser checks session renewal, reload and explicit sign-out.
func TestSessionBrowser(t *testing.T) {
	runBrowser(t, "JST_GAME_E2E", "session.cjs")
}

func TestChatBrowser(t *testing.T) {
	runBrowser(t, "JST_CHAT_E2E", "chat.cjs")
}

func TestThreadBrowser(t *testing.T) {
	runBrowser(t, "JST_CHAT_E2E", "threads.cjs")
}

func runBrowser(t *testing.T, setting, script string) {
	assets := os.Getenv(setting)
	if assets == "" {
		t.Skip("set " + setting + " to the built frontend directory")
	}
	site, m, _ := accessSite(t)
	if script == "threads.cjs" {
		ctx := t.Context()
		_, login := testBrowser(t, site)
		_, owner := login("johan-st")
		for i, name := range []string{"alice", "bob"} {
			id := uuid.NewString()
			save, err := m.Users.PrepareRegistration(ctx, id, whoAPI.UserCreateRequest{Username: name, Email: name + "@example.test", Password: samplePassword})
			if err != nil {
				t.Fatal(err)
			}
			if err = save(); err != nil {
				t.Fatal(err)
			}
			if err = m.Grants.Assign(ctx, owner, uint64(i+1), id, "User"); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Only the isolated, loopback browser fixture exposes the latest mock click.
	var mu sync.Mutex
	var click string
	_, err := site.nc.Subscribe(ntfy.SubjectNotification, func(m *nats.Msg) {
		var alert ntfy.Notification
		if json.Unmarshal(m.Data, &alert) != nil {
			t.Error("invalid contact message")
		}
		mu.Lock()
		click = alert.Click
		mu.Unlock()
		_ = m.Respond(nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = site.nc.Flush(); err != nil {
		t.Fatal(err)
	}
	site.mux.HandleFunc("GET /_test/click", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write([]byte(click))
	})
	for _, name := range []string{"jst_lustre.min.css", "jst_lustre.min.mjs"} {
		file := filepath.Join(assets, name)
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
		site.mux.HandleFunc("GET /static/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, file)
		})
	}
	srv := httptest.NewServer(site.handler)
	defer srv.Close()
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join("../../jst_lustre/e2e", script), srv.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
