package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"jst_dev/server/jst_log"
)

// git archive expands the revision before the release is compiled. Prefer it
// over Go's VCS stamp, which can refer to an enclosing checkout during builds.
func buildRevision() string {
	const archived = "$Format:%H$"
	if !strings.HasPrefix(archived, "$") {
		return archived
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" {
				return setting.Value
			}
		}
	}
	return "unknown"
}

// Render once per server so the footer identifies the image that served the
// document, even if a different machine handles subsequent requests.
func handleShell(assets fs.FS) http.Handler {
	shell := template.Must(template.ParseFS(assets, "index.html"))
	var document bytes.Buffer
	if err := shell.Execute(&document, struct{ Build, Version string }{
		Build: buildRevision(), Version: jst_log.Version(),
	}); err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(document.Bytes()))
	})
}
