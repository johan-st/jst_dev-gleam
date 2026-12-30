// Command notifications-migrate copies legacy ntfy preferences to Who.
// It defaults to a read-only plan and never deletes the source bucket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"

	ntfy "jst_dev/server/ntfy/api"
	"jst_dev/server/who"
	"jst_dev/server/who/api"
)

func main() {
	server := flag.String("server", "", "explicit NATS URL")
	creds := flag.String("creds", "", "path to operator credentials")
	mode := flag.String("mode", "plan", "plan, apply, or verify (including live Who lookup)")
	flag.Parse()
	if *server == "" || *creds == "" || (*mode != "plan" && *mode != "apply" && *mode != "verify") {
		log.Fatal("supply -server, -creds and a valid -mode")
	}
	nc, err := nats.Connect(*server, nats.UserCredentials(*creds), nats.NoReconnect(), nats.Name("operator-who-notifications"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, nc, *mode); err != nil {
		log.Fatal(err)
	}
}

type change struct {
	key      string
	previous uint64
	data     []byte
	prefs    api.NotificationPreferences
}

func migrate(ctx context.Context, nc *nats.Conn, mode string) error {
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	legacy, err := js.KeyValue(ctx, "ntfy")
	if err != nil {
		return err
	}
	users, err := js.KeyValue(ctx, "who_users")
	if err != nil {
		return err
	}
	stream, err := js.Stream(ctx, "KV_ntfy")
	if err != nil {
		return err
	}
	start := stream.CachedInfo()
	keys, err := legacy.Keys(ctx)
	if err != nil {
		return err
	}
	if len(keys) == 0 || uint64(len(keys)) != start.State.Msgs {
		return errors.New("expected exactly one current preference per source key")
	}
	// Check the whole source before committing anything. A changed or missing
	// account must be resolved explicitly, never created by this command.
	changes := make([]change, 0, len(keys))
	pending := 0
	for _, id := range keys {
		c, err := prepare(ctx, legacy, users, id)
		if err != nil {
			return err
		}
		if c.data != nil {
			pending++
		}
		changes = append(changes, c)
	}
	for _, c := range changes {
		if mode == "plan" {
			continue
		}
		if c.data != nil {
			if mode != "apply" {
				return errors.New("missing settings on account")
			}
			if _, err := users.Update(ctx, c.key, c.data, c.previous); err != nil {
				return err
			}
		}
		current, err := prepare(ctx, legacy, users, c.key)
		if err != nil {
			return err
		}
		if current.data != nil || c.prefs != current.prefs {
			return errors.New("preference verification failed")
		}
		if mode == "verify" {
			if err := verifyWho(ctx, nc, c); err != nil {
				return err
			}
		}
	}
	end, err := stream.Info(ctx)
	if err != nil {
		return err
	}
	if !start.Created.Equal(end.Created) || start.State.LastSeq != end.State.LastSeq || start.State.Msgs != end.State.Msgs {
		return errors.New("source changed, repeat verification before retirement")
	}
	fmt.Printf("mode=%s accounts=%d already_matched=%d to_copy=%d source_sequence=%d\n", mode, len(keys), len(keys)-pending, pending, end.State.LastSeq)
	return nil
}

func prepare(ctx context.Context, legacy, users jetstream.KeyValue, id string) (change, error) {
	var c change
	if uuid.Validate(id) != nil {
		return c, errors.New("invalid preference key")
	}
	old, err := legacy.Get(ctx, id)
	if err != nil {
		return c, err
	}
	var raw struct {
		Topic   string
		Enabled *bool
	}
	if json.Unmarshal(old.Value(), &raw) != nil || raw.Enabled == nil || !ntfy.ValidTopic(raw.Topic) {
		return c, errors.New("invalid legacy preferences")
	}
	// The old JSON contains the prior revision. Browsers received the KV ack.
	c.key = id
	c.prefs = api.NotificationPreferences{Topic: raw.Topic, Enabled: *raw.Enabled, Revision: old.Revision()}
	entry, err := users.Get(ctx, id)
	if err != nil {
		return c, fmt.Errorf("read existing account: %w", err)
	}
	user, err := (who.UserRepoValue{}).FromBytes(entry.Value())
	if err != nil || user.ID != id {
		return c, errors.New("invalid account or identity mismatch")
	}
	if user.Notifications != nil {
		if *user.Notifications != c.prefs {
			return c, errors.New("conflicting account settings, refusing to overwrite")
		}
		return c, nil
	}
	// Patch just this field. Preserve even account fields unknown to this build.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(entry.Value(), &fields); err != nil {
		return c, err
	}
	fields["notifications"], err = json.Marshal(c.prefs)
	if err != nil {
		return c, err
	}
	c.previous = entry.Revision()
	c.data, err = json.Marshal(fields)
	return c, err
}

func verifyWho(ctx context.Context, nc *nats.Conn, c change) error {
	data, err := json.Marshal(api.NotificationRequest{UserID: c.key, LookupOnly: true})
	if err != nil {
		return err
	}
	msg, err := nc.RequestWithContext(ctx, api.Subj.UserGroup+"."+api.Subj.UserNotifications, data)
	if err != nil {
		return err
	}
	var prefs api.NotificationPreferences
	if msg.Header.Get(micro.ErrorCodeHeader) != "" || json.Unmarshal(msg.Data, &prefs) != nil || prefs != c.prefs {
		return errors.New("live Who preferences differ from original")
	}
	return nil
}
