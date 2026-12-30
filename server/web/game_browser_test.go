package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestGameBrowser exercises the built SPA against isolated Who, Scion, game,
// chat and JetStream services. The browser only gets the site's loopback URL.
func TestGameBrowser(t *testing.T) {
	assets := os.Getenv("JST_GAME_E2E")
	if assets == "" {
		t.Skip("set JST_GAME_E2E to the built frontend directory")
	}
	site, _, _ := accessSite(t)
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
	cmd := exec.CommandContext(t.Context(), "node", "../../jst_lustre/e2e/game_access.cjs", srv.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
