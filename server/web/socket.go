package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"jst_dev/server/articles"
	"jst_dev/server/who"
	whoApi "jst_dev/server/who/api"
)

// protocol messages

type clientMsg struct {
	Op     string          `json:"op"`
	Target string          `json:"target"`
	Filter string          `json:"filter,omitempty"`
	Inbox  string          `json:"inbox,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type serverMsg struct {
	private bool
	Op      string          `json:"op"`
	Target  string          `json:"target"`
	Inbox   string          `json:"inbox,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type serverKvMsg struct {
	Cursor string `json:"cursor,omitempty"`
	Op     string `json:"op"`
	Rev    uint64 `json:"rev"`
	Key    string `json:"key"`
	Value  string `json:"value"`
}

// Capabilities (authorization)
type capabilities struct {
	Subjects []string            `json:"subjects"`
	Buckets  map[string][]string `json:"buckets"` // bucket pattern -> allowed key patterns
	Commands []string            `json:"commands"`
	Streams  map[string][]string `json:"streams"` // stream pattern -> allowed filter subject patterns
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		// Configure allowed origins based on environment
		allowedOrigins := AllowedOrigins()
		origin := r.Header.Get("Origin")
		if os.Getenv("FLY_REGION") == "local" && origin == "http://"+r.Host &&
			(strings.HasPrefix(r.Host, "127.0.0.1:") || strings.HasPrefix(r.Host, "localhost:")) {
			return true
		}
		for _, allowed := range allowedOrigins {
			if origin == allowed {
				return true
			}
		}
		return false
	},
}

func (b *realtime) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		b.log.Error("ws upgrade: %v", err)
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	c := &rtClient{
		id:        userIDFromRequest(r),
		caps:      publicFeeds(),
		request:   r,
		visible:   make(map[string]bool),
		check:     b.management.authorize,
		conn:      conn,
		srv:       b,
		listeners: make(map[clientKey]*listener),
		sendCh:    make(chan []serverMsg, 256),
		ctx:       ctx,
		cancel:    cancel,
	}
	if c.id != "" {
		// Establish the baseline before any subscriptions can deliver data.
		// The watcher reads again as soon as its subscriptions are ready.
		actions, wide, err := b.management.permissions(r.Context(), c.id)
		if err != nil {
			c.revoke()
			return
		}
		c.audience = c.check.articleAudience(r)
		go c.watchSession(actions, wide)
	}
	defer c.unsubscribeAll()
	go c.writeLoop()
	c.readLoop()
}

func userIDFromRequest(r *http.Request) string {
	if u, ok := r.Context().Value(who.ContextKey).(whoApi.User); ok {
		if u.ID != "" {
			return u.ID
		}
	}
	return ""
}

// The article feed is filtered by audience. Never subscribe
// clients to the identity or Scion buckets, even for an administrator.
func publicFeeds() capabilities {
	return capabilities{
		Subjects: []string{
			"time.seconds",
		},
		Buckets: map[string][]string{
			"article":   {">"},
			"url_short": {">"},
		},
		Commands: []string{},
		Streams:  map[string][]string{},
	}
}

type rtClient struct {
	resume, focus string
	audience      articles.Audience
	id            string
	caps          capabilities
	conn          *websocket.Conn
	srv           *realtime
	request       *http.Request
	check         authorize
	visible       map[string]bool
	// Only the socket reader changes this client's subscriptions.
	listeners map[clientKey]*listener
	sendCh    chan []serverMsg
	ctx       context.Context
	cancel    context.CancelFunc
}

// Ask Lustre to forget its private model immediately on loss of authority.
func (c *rtClient) revoke() {
	eventFor(c.request.Context()).fail("session_changed")
	_ = c.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "Session changed"), time.Now().Add(time.Second))
	c.cancel()
}

func (c *rtClient) writeLoop() {
	defer c.cancel()
	for {
		select {
		case <-c.ctx.Done():
			return
		case batch := <-c.sendCh:
			checked := false
			for _, msg := range batch {
				if c.srv.slow > 0 {
					select {
					case <-c.ctx.Done():
						return
					case <-time.After(c.srv.slow):
					}
				}
				// Revalidate outside the fanout lock, including queued snapshots.
				if msg.private && (!checked || c.srv.slow > 0) {
					if c.audience == (articles.Audience{}) || c.check.articleAudience(c.request) != c.audience {
						c.revoke()
						return
					}
					checked = true
				}
				if !c.projectURL(&msg) {
					continue
				}
				_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if err := socketWrite(c.request.Context(), c.conn.WriteJSON(msg)); err != nil {
					return
				}
			}
		}
	}
}

// A full queue disconnects only this socket. A reconnect gets a fresh snapshot.
func (c *rtClient) send(batch ...serverMsg) bool {
	if c.ctx.Err() != nil {
		return false
	}
	select {
	case c.sendCh <- batch:
		return true
	default:
		c.cancel()
		return false
	}
}

func (c *rtClient) readLoop() {
	for {
		var m clientMsg
		_, data, err := c.conn.ReadMessage()
		socketRead(c.request.Context(), err)
		if err != nil {
			return
		}
		if err := json.Unmarshal(data, &m); err != nil {
			frameError(c.request.Context())
			c.send(serverMsg{Op: "error", Data: json.RawMessage(`{"reason": "bad json"}`)})
			continue
		}
		switch m.Op {
		case "sub":
			c.handleSub(m.Target)
		case "unsub", "kv_unsub", "js_unsub":
			c.handleUnsub(m.Target)
		case "article_watch", "article_focus":
			c.handleIndex(m)
		case "kv_sub":
			opts := struct {
				Pattern string `json:"pattern"`
			}{Pattern: m.Filter}
			if len(m.Data) > 0 && json.Unmarshal(m.Data, &opts) != nil {
				continue
			}
			c.handleKVSub(m.Target, opts.Pattern)
		case "js_sub":
			var opts struct {
				StartSeq uint64 `json:"start_seq"`
				Batch    int    `json:"batch"`
				Filter   string `json:"filter"`
			}
			if json.Unmarshal(m.Data, &opts) == nil {
				c.handleJSSub(m.Target, opts.StartSeq, opts.Batch, opts.Filter)
			}
		default:
			frameError(c.request.Context())
		}
	}
}

// ---- Capability checks

// subjectMatch implements NATS-like matching with '*' (single token) and '>' (tail)
func subjectMatch(pattern, subject string) bool {
	if pattern == ">" || pattern == subject {
		return true
	}
	pp := strings.Split(pattern, ".")
	su := strings.Split(subject, ".")
	for i, pi := range pp {
		if pi == ">" {
			return i == len(pp)-1 && i < len(su)
		}
		if i >= len(su) {
			return false
		}
		si := su[i]
		if pi == "*" && si != ">" {
			continue
		}
		if pi != si {
			return false
		}
	}
	return len(su) == len(pp)
}

func containsPattern(patterns []string, subject string) bool {
	for _, p := range patterns {
		if subjectMatch(p, subject) {
			return true
		}
	}
	return false
}

func (c *rtClient) isAllowedKV(bucket, keyPattern string) bool {
	for bucketPattern, allowedKeys := range c.caps.Buckets {
		if subjectMatch(bucketPattern, bucket) {
			if keyPattern == "" {
				return containsPattern(allowedKeys, ">")
			}
			return containsPattern(allowedKeys, keyPattern)
		}
	}
	return false
}

func (c *rtClient) isAllowedStream(stream, filter string) bool {
	for streamPattern, allowedFilters := range c.caps.Streams {
		if subjectMatch(streamPattern, stream) {
			if filter == "" {
				return containsPattern(allowedFilters, ">")
			}
			return containsPattern(allowedFilters, filter)
		}
	}
	return false
}

// ---- Handlers
func (c *rtClient) handleSub(subject string) {
	// Subscribe once to the authorized pattern and route narrower requests locally.
	for _, allowed := range c.caps.Subjects {
		if subjectMatch(allowed, subject) {
			c.listen(feedKey{kind: "sub", name: allowed}, subject, 0, 0)
			return
		}
	}
}

func (c *rtClient) handleKVSub(bucket, pattern string) {
	if pattern == "" {
		pattern = ">"
	}
	if c.isAllowedKV(bucket, pattern) {
		if bucket == "article" && c.srv.articles == nil {
			return
		}
		key := feedKey{kind: "kv", name: bucket}
		if bucket == "article" {
			key.audience = c.audience
		}
		c.listen(key, pattern, 0, 0)
	}
}

func (c *rtClient) handleJSSub(stream string, startSeq uint64, batch int, filter string) {
	if filter == "" || !c.isAllowedStream(stream, filter) {
		return
	}
	if batch <= 0 {
		batch = 50
	}
	// A durable cursor belongs to a single user, stream and filter across tabs.
	key := feedKey{kind: "js", name: stream, user: c.id, filter: filter}
	c.listen(key, filter, startSeq, batch)
}

// func (c *rtClient) handleCommand(target string, data json.RawMessage, inbox string) {
// 	if !containsPattern(c.caps.Commands, target) {
// 		return
// 	}
// 	go func() {
// 		ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
// 		defer cancel()
// 		msg, err := c.srv.nc.RequestWithContext(ctx, target, data)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Target: target, Inbox: inbox, Data: map[string]string{"error": err.Error()}})
// 			return
// 		}
// 		var payload interface{}
// 		if err := json.Unmarshal(msg.Data, &payload); err != nil {
// 			payload = string(msg.Data)
// 		}
// 		c.send(serverMsg{Op: "reply", Target: target, Inbox: inbox, Data: payload})
// 	}()
// }

// ---- Article Handlers ----

// func (c *rtClient) handleArticleList(inbox string) {
// 	if !c.isAllowedKV("article", ">") {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		keys, err := kv.ListKeys()
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to list articles"}})
// 			return
// 		}

// 		var articles []articleResponse
// 		for key := range keys.Keys() {
// 			entry, err := kv.Get(key)
// 			if err != nil {
// 				continue // Skip articles we can't read
// 			}

// 			var art struct {
// 				ID            string   `json:"id"`
// 				Slug          string   `json:"slug"`
// 				Title         string   `json:"title"`
// 				Subtitle      string   `json:"subtitle"`
// 				Leading       string   `json:"leading"`
// 				Author        string   `json:"author"`
// 				PublishedAt   int      `json:"published_at"`
// 				Tags          []string `json:"tags"`
// 				StructVersion int      `json:"struct_version"`
// 			}

// 			if err := json.Unmarshal(entry.Value(), &art); err != nil {
// 				continue
// 			}

// 			articles = append(articles, articleResponse{
// 				ID:            art.ID,
// 				Slug:          art.Slug,
// 				Title:         art.Title,
// 				Subtitle:      art.Subtitle,
// 				Leading:       art.Leading,
// 				Author:        art.Author,
// 				PublishedAt:   art.PublishedAt,
// 				Tags:          art.Tags,
// 				Revision:      entry.Revision(),
// 				StructVersion: art.StructVersion,
// 			})
// 		}

// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: articleListResponse{Articles: articles}})
// 	}()
// }

// func (c *rtClient) handleArticleGet(id string, inbox string) {
// 	if !c.isAllowedKV("article", id) {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		entry, err := kv.Get(id)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "article not found"}})
// 			return
// 		}

// 		var art articleResponse
// 		if err := json.Unmarshal(entry.Value(), &art); err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to parse article"}})
// 			return
// 		}

// 		art.Revision = entry.Revision()
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: art})
// 	}()
// }

// func (c *rtClient) handleArticleCreate(req articleCreateRequest, inbox string) {
// 	if !c.isAllowedKV("article", ">") {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		// Generate new UUID for the article
// 		id := uuid.New().String()

// 		article := articleResponse{
// 			ID:            id,
// 			Slug:          id, // Use ID as slug initially
// 			Title:         req.Title,
// 			Subtitle:      req.Subtitle,
// 			Leading:       req.Leading,
// 			Content:       req.Content,
// 			Author:        c.id, // Use current user ID
// 			PublishedAt:   req.PublishedAt,
// 			Tags:          req.Tags,
// 			StructVersion: 1,
// 			Revision:      1,
// 		}

// 		data, err := json.Marshal(article)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to marshal article"}})
// 			return
// 		}

// 		rev, err := kv.Create(id, data)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to create article"}})
// 			return
// 		}

// 		article.Revision = rev
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: article})
// 	}()
// }

// func (c *rtClient) handleArticleUpdate(id string, req articleUpdateRequest, inbox string) {
// 	if !c.isAllowedKV("article", id) {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		// Get existing article
// 		entry, err := kv.Get(id)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "article not found"}})
// 			return
// 		}

// 		var existing articleResponse
// 		if err := json.Unmarshal(entry.Value(), &existing); err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to parse existing article"}})
// 			return
// 		}

// 		// Update fields if provided
// 		if req.Title != "" {
// 			existing.Title = req.Title
// 		}
// 		if req.Subtitle != "" {
// 			existing.Subtitle = req.Subtitle
// 		}
// 		if req.Leading != "" {
// 			existing.Leading = req.Leading
// 		}
// 		if req.Content != "" {
// 			existing.Content = req.Content
// 		}
// 		if req.Tags != nil {
// 			existing.Tags = req.Tags
// 		}
// 		if req.PublishedAt != 0 {
// 			existing.PublishedAt = req.PublishedAt
// 		}

// 		existing.Revision++

// 		data, err := json.Marshal(existing)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to marshal updated article"}})
// 			return
// 		}

// 		rev, err := kv.Put(id, data)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to update article"}})
// 			return
// 		}

// 		existing.Revision = rev
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: existing})
// 	}()
// }

// func (c *rtClient) handleArticleDelete(id string, inbox string) {
// 	if !c.isAllowedKV("article", id) {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		err = kv.Delete(id)
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to delete article"}})
// 			return
// 		}

// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"status": "deleted"}})
// 	}()
// }

// func (c *rtClient) handleArticleRevision(id string, revision uint64, inbox string) {
// 	if !c.isAllowedKV("article", id) {
// 		c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "insufficient permissions"}})
// 		return
// 	}

// 	go func() {
// 		kv, err := c.srv.js.KeyValue("article")
// 		if err != nil {
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to access article bucket"}})
// 			return
// 		}

// 		if revision == 0 {
// 			// Get history
// 			history, err := kv.History(id)
// 			if err != nil {
// 				c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to get article history"}})
// 				return
// 			}

// 			var revisions []articleResponse
// 			for _, entry := range history {
// 				if entry.Operation() == nats.KeyValuePut {
// 					var art articleResponse
// 					if err := json.Unmarshal(entry.Value(), &art); err != nil {
// 						continue
// 					}
// 					art.Revision = entry.Revision()
// 					revisions = append(revisions, art)
// 				}
// 			}

// 			// Reverse to show newest first
// 			for i, j := 0, len(revisions)-1; i < j; i, j = i+1, j-1 {
// 				revisions[i], revisions[j] = revisions[j], revisions[i]
// 			}

// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: articleHistoryResponse{Revisions: revisions}})
// 		} else {
// 			// Get specific revision
// 			entry, err := kv.GetRevision(id, revision)
// 			if err != nil {
// 				c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "revision not found"}})
// 				return
// 			}

// 			var art articleResponse
// 			if err := json.Unmarshal(entry.Value(), &art); err != nil {
// 				c.send(serverMsg{Op: "reply", Inbox: inbox, Data: map[string]string{"error": "failed to parse article revision"}})
// 				return
// 			}

// 			art.Revision = entry.Revision()
// 			c.send(serverMsg{Op: "reply", Inbox: inbox, Data: art})
// 		}
// 	}()
// }

func durableName(userID, stream, filter string) string {
	// Create a unique, stable hash to avoid collisions between sanitized inputs
	h := sha256.New()
	_, _ = h.Write([]byte(fmt.Sprintf("%s:%s:%s", userID, stream, filter)))
	hash := hex.EncodeToString(h.Sum(nil))[:16] // first 16 chars is plenty of entropy

	shorten := func(s string, n int) string {
		if len(s) > n {
			return s[:n]
		}
		return s
	}

	userPart := shorten(sanitizeName(userID), 20)
	streamPart := shorten(sanitizeName(stream), 20)

	name := fmt.Sprintf("ws_%s_%s_%s", userPart, streamPart, hash)
	if len(name) > 200 { // keep well under typical JetStream durable limits
		name = name[:200]
	}
	return name
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}
