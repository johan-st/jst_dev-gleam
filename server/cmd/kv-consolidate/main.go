// Command kv-consolidate copies the two pairs of private, single-version KV
// stores. It never writes to the chat or game journals. Stop old writers before
// copying. The default mode only inspects the source configuration.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/convo/api"
	"jst_dev/server/internal/sitekv"
)

type source struct {
	name, prefix string
	info         *jetstream.StreamInfo
}

type group struct {
	target  string
	age     time.Duration
	sources []source
}

func selection(name string) (group, error) {
	switch name {
	case "chat":
		return group{sitekv.Chat, api.Retention, []source{
			{name: "CHAT_FILES", prefix: sitekv.FilePrefix},
			{name: "CHAT_READ", prefix: sitekv.ReadPrefix},
		}}, nil
	case "internal":
		return group{sitekv.Internal, 0, []source{
			{name: "jst_inbox", prefix: sitekv.SettingsPrefix},
			{name: "PROJECTION_SNAPSHOTS", prefix: sitekv.SnapshotPrefix},
		}}, nil
	}
	return group{}, errors.New("use -group chat or internal")
}

func main() {
	server := flag.String("server", "", "explicit NATS URL")
	creds := flag.String("creds", "", "operator credential file")
	name := flag.String("group", "", "chat or internal")
	mode := flag.String("mode", "plan", "plan, release-empty-inbox, copy, verify, or retire")
	flag.Parse()
	g, err := selection(*name)
	if err != nil {
		log.Fatal(err)
	}
	if *server == "" || *creds == "" {
		log.Fatal("supply -server and -creds")
	}
	nc, err := nats.Connect(*server, nats.UserCredentials(*creds), nats.NoReconnect(), nats.Name("operator-kv-consolidate"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := g.run(ctx, js, *mode); err != nil {
		log.Fatal(err)
	}
}

func (g group) inspect(ctx context.Context, js jetstream.JetStream) error {
	for i, s := range g.sources {
		stream, err := js.Stream(ctx, "KV_"+s.name)
		if errors.Is(err, jetstream.ErrStreamNotFound) {
			fmt.Printf("%s absent\n", s.name)
			g.sources[i].info = nil
			continue
		}
		if err != nil {
			return err
		}
		info, err := stream.Info(ctx, jetstream.WithSubjectFilter("$KV."+s.name+".>"))
		if err != nil {
			return err
		}
		c := info.Config
		if len(c.Subjects) != 1 || c.Subjects[0] != "$KV."+s.name+".>" || c.MaxAge != g.age || c.MaxMsgsPerSubject != 1 || c.Storage != jetstream.FileStorage || c.Mirror != nil || len(c.Sources) > 0 || info.State.Msgs != uint64(len(info.State.Subjects)) {
			return fmt.Errorf("unexpected source configuration or key count in %s", s.name)
		}
		g.sources[i].info = info
		fmt.Printf("%s keys=%d bytes=%d revision=%d\n", s.name, info.State.Msgs, info.State.Bytes, info.State.LastSeq)
	}
	return nil
}

func (g group) run(ctx context.Context, js jetstream.JetStream, mode string) error {
	switch mode {
	case "plan", "release-empty-inbox", "copy", "verify", "retire":
	default:
		return errors.New("unknown mode")
	}
	if err := g.inspect(ctx, js); err != nil {
		return err
	}
	if mode == "plan" {
		return nil
	}
	if mode == "release-empty-inbox" {
		// At the hard slot limit, only the unused inbox can be removed before
		// creating its replacement. Refuse even a previously deleted setting.
		s := g.sources[0]
		if g.target != sitekv.Internal || s.name != "jst_inbox" || s.info == nil || s.info.State.LastSeq != 0 || s.info.State.Msgs != 0 {
			return errors.New("expected an unused inbox")
		}
		if err := s.stable(ctx, js, true); err != nil {
			return err
		}
		return js.DeleteKeyValue(ctx, s.name)
	}
	if mode != "copy" {
		if _, err := js.Stream(ctx, "KV_"+g.target); err != nil {
			return err
		}
	}
	dest, err := sitekv.Open(ctx, js, g.target)
	if err != nil {
		return err
	}
	stream, err := js.Stream(ctx, "KV_"+g.target)
	if err != nil {
		return err
	}
	n := 0
	for _, s := range g.sources {
		if s.info == nil {
			continue
		}
		src, err := js.Stream(ctx, "KV_"+s.name)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(s.info.State.Subjects))
		for subj := range s.info.State.Subjects {
			keys = append(keys, subj)
		}
		sort.Strings(keys)
		for _, subj := range keys {
			msg, err := src.GetLastMsgForSubject(ctx, subj)
			if err != nil {
				return err
			}
			if msg.Header.Get("KV-Operation") != "" || msg.Header.Get(jetstream.MsgTTLHeader) != "" {
				return fmt.Errorf("unexpected tombstone or per-key lifetime in %s", s.name)
			}
			suffix, ok := strings.CutPrefix(subj, "$KV."+s.name+".")
			if !ok || suffix == "" {
				return fmt.Errorf("invalid subject in %s", s.name)
			}
			if err := transfer(ctx, stream, dest, s.prefix+suffix, msg, g.age, mode == "copy"); err != nil {
				return fmt.Errorf("%s revision %d: %w", s.name, msg.Sequence, err)
			}
			n++
		}
	}
	for _, s := range g.sources {
		if err := s.stable(ctx, js, mode == "retire"); err != nil {
			return err
		}
	}
	fmt.Printf("%s verified %d records by key, bytes and expiry\n", g.target, n)
	if mode == "retire" {
		for _, s := range g.sources {
			if s.info == nil {
				continue
			}
			if err := s.stable(ctx, js, true); err != nil {
				return err
			}
			if err := js.DeleteKeyValue(ctx, s.name); err != nil {
				return err
			}
			fmt.Printf("Retired %s\n", s.name)
		}
	}
	return nil
}

func (s source) stable(ctx context.Context, js jetstream.JetStream, retire bool) error {
	st, err := js.Stream(ctx, "KV_"+s.name)
	if s.info == nil && errors.Is(err, jetstream.ErrStreamNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := st.CachedInfo()
	if s.info == nil || !now.Created.Equal(s.info.Created) || now.State.LastSeq != s.info.State.LastSeq || now.State.Msgs != s.info.State.Msgs || now.State.Bytes != s.info.State.Bytes {
		return fmt.Errorf("%s changed during migration", s.name)
	}
	if retire && now.State.Consumers > 0 {
		return fmt.Errorf("%s still has consumers", s.name)
	}
	return nil
}

// Transfer is create-only, including on retries. Calculate remaining life on
// the broker clock. Round down and leave one second for network transit.
func transfer(ctx context.Context, st jetstream.Stream, kv jetstream.KeyValue, key string, src *jetstream.RawStreamMsg, age time.Duration, copyValue bool) error {
	subject := "$KV." + kv.Bucket() + "." + key
	dst, err := st.GetLastMsgForSubject(ctx, subject)
	if copyValue && errors.Is(err, jetstream.ErrMsgNotFound) {
		var opts []jetstream.KVCreateOpt
		if age > 0 {
			info, e := st.Info(ctx)
			if e != nil {
				return e
			}
			ttl := src.Time.Add(age).Sub(info.TimeStamp).Truncate(time.Second) - time.Second
			if info.TimeStamp.IsZero() || ttl <= 0 || ttl > age {
				return errors.New("invalid or expiring key lifetime")
			}
			opts = append(opts, jetstream.KeyTTL(ttl))
		}
		if _, e := kv.Create(ctx, key, src.Data, opts...); e != nil {
			return e
		}
		dst, err = st.GetLastMsgForSubject(ctx, subject)
	}
	if err != nil {
		return err
	}
	if dst.Subject != subject || dst.Header.Get("KV-Operation") != "" || !bytes.Equal(src.Data, dst.Data) {
		return errors.New("conflicting destination")
	}
	ttl := dst.Header.Get(jetstream.MsgTTLHeader)
	if age == 0 {
		if ttl != "" {
			return errors.New("unexpected expiring permanent record")
		}
		return nil
	}
	remaining, err := time.ParseDuration(ttl)
	if err != nil || remaining <= 0 {
		return errors.New("missing or invalid migrated expiry")
	}
	delta := src.Time.Add(age).Sub(dst.Time.Add(remaining))
	if delta < 0 || delta > 3*time.Second {
		return fmt.Errorf("incorrect expiry difference %s", delta)
	}
	return nil
}
