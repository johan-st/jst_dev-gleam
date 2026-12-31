package web

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	rights "jst_dev/server/access/api"
	"jst_dev/server/convo/api"
	"jst_dev/server/internal/sitekv"
)

const maxChatFile = sitekv.FileLimit

// The receipt service opens the shared chat data bucket at startup.
func (b chatBoundary) files(ctx context.Context) (jetstream.KeyValue, error) {
	js, err := jetstream.New(b.storage)
	if err != nil {
		return nil, err
	}
	return js.KeyValue(ctx, sitekv.Chat)
}

func (b chatBoundary) fileRoom(r *http.Request, write bool) (api.State, string, error) {
	room := r.PathValue("room")
	actions := []string{rights.ChatRead}
	if write {
		actions = append(actions, rights.ChatSend)
	}
	if err := b.check(r, room, chatCommand{Kind: "file"}, actions...); err != nil {
		return api.State{}, "", err
	}
	state, err := b.store.Read(r.Context(), room)
	if err != nil {
		return api.State{}, "", err
	}
	user := chatIdentity(r)
	if old := resolveVisitor(r).oldChatID(); old != "" && state.Member(old) {
		user = old
	}
	if !state.Member(user) || write && (state.Closed || state.Suspended) {
		return api.State{}, "", rights.ErrDenied
	}
	return state, user, nil
}

func allowedFile(name string, data []byte) (bool, bool) {
	if name == "" || len(name) > 160 || !utf8.ValidString(name) || strings.ContainsAny(name, "/\\:") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 || len(data) == 0 {
		return false, false
	}
	kind := http.DetectContentType(data)
	switch strings.ToLower(path.Ext(name)) {
	case ".txt":
		return false, utf8.Valid(data) && strings.HasPrefix(kind, "text/plain")
	case ".pdf":
		return false, kind == "application/pdf"
	case ".jpeg", ".jpg", ".png":
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		return true, err == nil && (format == "png" || format == "jpeg") && cfg.Height > 0 && cfg.Width > 0 && cfg.Height <= 4096 && cfg.Width <= 4096
	}
	return false, false
}

func (b chatBoundary) upload(w http.ResponseWriter, r *http.Request) {
	privateDataHeaders(w)
	if r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		accessError(w, rights.ErrDenied)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	state, user, err := b.fileRoom(r.WithContext(ctx), true)
	if err != nil {
		accessError(w, err)
		return
	}
	if !b.allowed(r, "file") {
		http.Error(w, "Slow down", 429)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChatFile))
	if err != nil {
		http.Error(w, "File too large", 413)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	img, ok := allowedFile(name, data)
	id := r.URL.Query().Get("id")
	u, e := uuid.Parse(id)
	if !ok || e != nil || u == uuid.Nil || u.String() != id {
		http.Error(w, "Unsupported file", 400)
		return
	}
	kv, err := b.files(ctx)
	if err != nil {
		http.Error(w, "Attachments unavailable", 503)
		return
	}
	// A lost HTTP acknowledgement must not overwrite previously committed bytes.
	key := digest(state.ID + "/" + user + "/" + id)
	if !saveFile(ctx, kv, sitekv.FilePrefix+key, data) {
		http.Error(w, "Cannot save file", 503)
		return
	}
	recipients, err := b.store.Send(ctx, state.ID, api.Message{ID: id, Sender: user, Text: name, File: key, Image: img})
	if err != nil {
		http.Error(w, "Cannot send file", 409)
		return
	}
	b.notifyReply(state.ID, id, recipients)
	w.WriteHeader(http.StatusNoContent)
}

func saveFile(ctx context.Context, kv jetstream.KeyValue, key string, data []byte) bool {
	ok, err := sitekv.RoomFor(ctx, kv, sitekv.FileBudget, len(data))
	if err != nil {
		return false
	}
	if ok {
		if _, err := kv.Create(ctx, key, data); err == nil {
			return true
		}
	}
	existing, err := kv.Get(ctx, key)
	return err == nil && bytes.Equal(existing.Value(), data)
}

func (b chatBoundary) download(w http.ResponseWriter, r *http.Request) {
	privateDataHeaders(w)
	state, _, err := b.fileRoom(r, false)
	if err != nil {
		accessError(w, err)
		return
	}
	seq, err := strconv.ParseUint(r.PathValue("message"), 10, 64)
	p, ok := state.FindVisible(seq)
	if err != nil || !ok || p.File == "" {
		http.NotFound(w, r)
		return
	}
	kv, err := b.files(r.Context())
	if err != nil {
		http.Error(w, "Unavailable", 503)
		return
	}
	entry, err := kv.Get(r.Context(), sitekv.FilePrefix+p.File)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	disposition, content := "attachment", "application/octet-stream"
	if p.Image && r.URL.Query().Get("inline") == "1" {
		disposition, content = "inline", http.DetectContentType(entry.Value())
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": p.Text}))
	_, _ = w.Write(entry.Value())
}
