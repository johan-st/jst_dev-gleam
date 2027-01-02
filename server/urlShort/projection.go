package urlShort

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/projection"
	"jst_dev/server/urlShort/api"
)

const linkStream = "SHORT_URL_EVENTS"
const linkPrefix = "url.events."

var (
	errDestinationTooLong = errors.New("short URL destination too long")
	errHeld               = errors.New("release the moderation hold first")
	errTaken              = errors.New("short code already exists")
	errMissing            = errors.New("short URL not found")
	errInactive           = errors.New("short URL is inactive")
	errInvalid            = errors.New("invalid short URL")
)

func canonical(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

type linkEvent struct {
	Kind     string
	Previous uint64
	Value    api.ShortUrl
}

func (e linkEvent) Base() uint64 { return e.Previous }

func applyLink(r projection.Item[api.ShortUrl], e linkEvent) (api.ShortUrl, error) {
	old, next := r.State, e.Value
	switch e.Kind {
	case "Created.v1":
		if r.Version != 0 || next.AccessCount != 0 || !next.IsActive || next.Suspended {
			return old, errInvalid
		}
	case "Edited.v1", "Accessed.v1":
		if old.ID == "" || next.CreatedAt != old.CreatedAt || next.CreatedBy != old.CreatedBy || next.IssuedBy != old.IssuedBy {
			return old, errInvalid
		}
		if e.Kind == "Accessed.v1" {
			old.AccessCount++
			old.UpdatedAt = next.UpdatedAt
			if !old.IsActive || old.Suspended || next != old {
				return old, errInvalid
			}
		} else if next.AccessCount != old.AccessCount {
			return old, errInvalid
		}
	case "Deleted.v1":
		if old.ID == "" || next != (api.ShortUrl{}) {
			return old, errInvalid
		}
		return next, nil
	default:
		return old, errInvalid
	}
	if next.ID != r.Key || next.ShortCode == "" || canonical(next.ShortCode) != next.ShortCode || next.TargetURL == "" {
		return old, errInvalid
	}
	return next, nil
}

// The decision to rename a link needs an index of the entire directory.
// Keep per-link event chains, and fence only name claims at the observed
// stream head. Counts and destination edits use per-ID concurrency.
type directory struct {
	links map[string]projection.Item[api.ShortUrl]
	codes map[string]map[string]struct{}
	last  projection.Item[api.ShortUrl]
}

func newDirectory() directory {
	return directory{links: make(map[string]projection.Item[api.ShortUrl]), codes: make(map[string]map[string]struct{})}
}

// Legacy edits could leave duplicate aliases. Keep both records manageable
// by ID, but never guess a redirect target while the alias is ambiguous.
func (d directory) resolve(code string) string {
	ids := d.codes[code]
	if len(ids) == 1 {
		for id := range ids {
			return id
		}
	}
	return ""
}

func (d directory) taken(code, id string) bool {
	ids := d.codes[code]
	_, own := ids[id]
	return len(ids) > 1 || len(ids) == 1 && !own
}

func (d *directory) change(m jetstream.Msg, seq uint64) error {
	var link api.ShortUrl
	key, legacy := strings.CutPrefix(m.Subject(), "$KV.url_short.")
	if legacy {
		if m.Headers().Get("KV-Operation") == "" {
			if err := json.Unmarshal(m.Data(), &link); err != nil {
				return err
			}
			link.ShortCode = canonical(link.ShortCode)
			if link.ID != key {
				return errInvalid
			}
		}
	} else {
		key = strings.TrimPrefix(m.Subject(), linkPrefix)
		prior := d.links[key]
		prior.Key = key
		var event linkEvent
		if err := json.Unmarshal(m.Data(), &event); err != nil {
			return err
		}
		if event.Base() != prior.Version {
			return projection.ErrGap
		}
		var err error
		link, err = applyLink(prior, event)
		if err != nil {
			return err
		}
	}
	if !legacy && d.taken(link.ShortCode, key) {
		return errTaken
	}
	old := d.links[key].State.ShortCode
	delete(d.codes[old], key)
	if len(d.codes[old]) == 0 {
		delete(d.codes, old)
	}
	d.last = projection.Item[api.ShortUrl]{Key: key, Version: seq, State: link}
	if link.ID == "" {
		delete(d.links, key)
	} else {
		d.links[key] = d.last
		if code := link.ShortCode; code != "" {
			if d.codes[code] == nil {
				d.codes[code] = make(map[string]struct{})
			}
			d.codes[code][key] = struct{}{}
		}
	}
	return nil
}

func (s *ShortUrlService) open(mode string) error {
	journal, err := projection.UseJournal(s.ctx, s.nc, mode, linkStream, "url_short")
	if err != nil {
		return err
	}
	source := projection.Source[directory]{Stream: linkStream, Filter: linkPrefix + "*", Contiguous: journal, Empty: newDirectory, Apply: (*directory).change}
	if journal {
		s.runner, err = projection.Open(s.ctx, s.nc, projection.Model[api.ShortUrl, linkEvent]{
			Stream: linkStream, Prefix: linkPrefix, Schema: 1, CacheBytes: 4 << 20, JournalBytes: 64 << 20, CheckpointEvery: 16,
			Apply: applyLink, Size: func(u api.ShortUrl) int {
				return 128 + len(u.ID) + len(u.ShortCode) + len(u.CreatedBy) + len(u.IssuedBy) + len(u.TargetURL)
			},
		})
	} else {
		if _, err = setupShortUrlKV(s.ctx, s.nc); err == nil {
			s.kv, err = jetstream.New(s.nc)
		}
		source.Stream, source.Filter, source.Latest = "KV_url_short", "$KV.url_short.>", true
	}
	if err != nil {
		return err
	}
	s.view, err = projection.Follow(s.ctx, s.nc, source)
	if err != nil && s.runner != nil {
		s.runner.Close()
	}
	return err
}

// Close releases both the materialized index and the per-link writer.
func (s *ShortUrlService) Close() {
	s.view.Close()
	if s.runner != nil {
		s.runner.Close()
	}
}

// Watch returns one coherent link snapshot and a committed, ordered tail.
// A deleted row has an empty state and retains its key and sequence.
func (s *ShortUrlService) Watch(ctx context.Context) ([]projection.Item[api.ShortUrl], <-chan projection.Item[api.ShortUrl], error) {
	return projection.Subscribe(ctx, s.view, func(d directory) []projection.Item[api.ShortUrl] {
		rows := make([]projection.Item[api.ShortUrl], 0, len(d.links))
		for _, link := range d.links {
			rows = append(rows, link)
		}
		return rows
	}, func(d directory) (projection.Item[api.ShortUrl], bool) { return d.last, true })
}

func (s *ShortUrlService) lookup(id, code string) (api.ShortUrl, error) {
	var link api.ShortUrl
	err := s.view.Read(s.ctx, 0, func(d directory, _ uint64) {
		if id == "" {
			id = d.resolve(canonical(code))
		}
		link = d.links[id].State
	})
	if err == nil && link.ID == "" {
		err = errMissing
	}
	return link, err
}

// Resolve reads the local directory for a redirect. An empty ID means absent.
func (s *ShortUrlService) Resolve(code string) (api.ShortUrl, error) {
	u, err := s.lookup("", code)
	if errors.Is(err, errMissing) {
		return api.ShortUrl{}, nil
	}
	return u, err
}

func (s *ShortUrlService) list(by string) ([]api.ShortUrl, error) {
	rows := []api.ShortUrl{}
	err := s.view.Read(s.ctx, 0, func(d directory, _ uint64) {
		for _, r := range d.links {
			if by == "" || r.State.CreatedBy == by {
				rows = append(rows, r.State)
			}
		}
	})
	slices.SortFunc(rows, func(a, b api.ShortUrl) int { return strings.Compare(a.ID, b.ID) })
	return rows, err
}

func (s *ShortUrlService) create(code, target, creator string) (api.ShortUrl, error) {
	return s.issue(api.ShortUrlCreateRequest{ShortCode: code, TargetURL: target, CreatedBy: creator, IssuedBy: creator})
}
func (s *ShortUrlService) issue(req api.ShortUrlCreateRequest) (api.ShortUrl, error) {
	if len(req.TargetURL) > api.MaxDestinationBytes {
		return api.ShortUrl{}, errDestinationTooLong
	}
	code := req.ShortCode
	if code == "" {
		var err error
		code, err = s.generateUniqueShortCode()
		if err != nil {
			return api.ShortUrl{}, err
		}
	}
	now := time.Now().Unix()
	u := api.ShortUrl{ID: uuid.NewString(), ShortCode: canonical(code), TargetURL: req.TargetURL, CreatedBy: req.CreatedBy, IssuedBy: req.IssuedBy, CreatedAt: now, UpdatedAt: now, IsActive: true}
	return s.change("Created.v1", u.ID, "", func(api.ShortUrl) api.ShortUrl { return u })
}

func (s *ShortUrlService) edit(req api.ShortUrlUpdateRequest) (api.ShortUrl, error) {
	if len(req.TargetURL) > api.MaxDestinationBytes {
		return api.ShortUrl{}, errDestinationTooLong
	}
	return s.change("Edited.v1", req.ID, "", func(u api.ShortUrl) api.ShortUrl {
		if req.ShortCode != "" {
			u.ShortCode = canonical(req.ShortCode)
		}
		if req.TargetURL != "" {
			u.TargetURL = req.TargetURL
		}
		if req.IsActive != nil {
			if req.Moderation {
				u.Suspended = !*req.IsActive
			} else {
				u.IsActive = *req.IsActive
			}
		}
		u.UpdatedAt = time.Now().Unix()
		return u
	})
}

func (s *ShortUrlService) access(id, code string) (api.ShortUrl, error) {
	return s.change("Accessed.v1", id, canonical(code), func(u api.ShortUrl) api.ShortUrl {
		u.AccessCount++
		u.UpdatedAt = time.Now().Unix()
		return u
	})
}

// IncrementAccessCount records a committed access on an active link.
func (s *ShortUrlService) IncrementAccessCount(code string) error {
	_, err := s.access("", code)
	return err
}

func (s *ShortUrlService) change(kind, id, code string, decide func(api.ShortUrl) api.ShortUrl) (api.ShortUrl, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	var zero api.ShortUrl
	for attempt := 0; attempt < 32; attempt++ {
		var before projection.Item[api.ShortUrl]
		var event linkEvent
		var head uint64
		var taken bool
		err := s.view.Read(ctx, 0, func(d directory, through uint64) {
			key := id
			if key == "" && code != "" {
				key = d.resolve(code)
			}
			before = d.links[key]
			before.Key = key
			head = through
			event = linkEvent{Kind: kind, Previous: before.Version, Value: decide(before.State)}
			taken = d.taken(event.Value.ShortCode, key)
		})
		if err != nil {
			return zero, err
		}
		if before.Version == 0 && kind != "Created.v1" {
			return zero, errMissing
		}
		if before.State.Suspended && (kind == "Deleted.v1" || kind == "Edited.v1" && (event.Value.Suspended || event.Value.ShortCode != before.State.ShortCode || event.Value.TargetURL != before.State.TargetURL)) {
			return zero, errHeld
		}
		if kind == "Accessed.v1" && (!before.State.IsActive || before.State.Suspended) {
			return zero, errInactive
		}
		if taken {
			return zero, errTaken
		}
		if _, err := applyLink(before, event); err != nil {
			return zero, err
		}
		claims := event.Value.ID != "" && event.Value.ShortCode != before.State.ShortCode
		var seq uint64
		if s.runner != nil {
			appendEvent := func(r projection.Item[api.ShortUrl]) (*linkEvent, error) {
				if r.Version != before.Version {
					return nil, projection.ErrConflict
				}
				return &event, nil
			}
			var result projection.Item[api.ShortUrl]
			if claims {
				result, err = s.runner.UpdateAt(ctx, before.Key, head, appendEvent)
			} else {
				result, err = s.runner.Update(ctx, before.Key, appendEvent)
			}
			if errors.Is(err, projection.ErrConflict) && result.Key != "" && result.Version < before.Version {
				// The secondary index can lead this worker's per-key consumer.
				if _, err = s.runner.Current(ctx, before.Key); err != nil {
					return zero, err
				}
				continue
			}
			seq = result.Version
		} else {
			var data []byte
			if kind != "Deleted.v1" {
				data = ShortUrlRepoValue{ShortUrl: event.Value}.Bytes()
			}
			var claimAt *uint64
			if claims {
				claimAt = &head
			}
			seq, err = projection.CommitKV(ctx, s.kv, "url_short", before.Key, data, before.Version, claimAt)
		}
		if errors.Is(err, projection.ErrConflict) || errors.Is(err, jetstream.ErrKeyExists) {
			// A concurrent writer won. Wait for the committed change before deciding again.
			if err = s.view.Read(ctx, head+1, func(directory, uint64) {}); err != nil {
				return zero, err
			}
			continue
		}
		if err != nil {
			return zero, fmt.Errorf("commit link: %w", err)
		}
		if err = s.view.Read(ctx, seq, func(directory, uint64) {}); err != nil {
			return zero, err
		}
		return event.Value, nil
	}
	return zero, projection.ErrConflict
}
