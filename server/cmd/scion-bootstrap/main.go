// Command scion-bootstrap provisions or upgrades the bootstrap administrator.
// It never creates or edits Who accounts and is not included in the web binary.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	who "jst_dev/server/who/api"
)

func main() {
	server := flag.String("server", "", "explicit NATS URL")
	creds := flag.String("creds", "", "path to operator credentials")
	id := flag.String("id", "", "verified, permanent Who UUID")
	username := flag.String("username", "johan-st", "expected Who username")
	upgrade := flag.Bool("upgrade", false, "upgrade an eight- or twenty-action realm with the offline root")
	flag.Parse()
	if *server == "" || *creds == "" || *username == "" || uuid.Validate(*id) != nil {
		log.Fatal("supply -server, -creds, -id and the expected -username")
	}
	key, err := access.Key(os.Getenv("SCION_KEY"))
	if err != nil {
		log.Fatal("SCION_KEY must be 32 random bytes in standard base64")
	}
	root, err := access.Key(os.Getenv("SCION_ROOT_KEY"))
	if err != nil {
		log.Fatal("SCION_ROOT_KEY must be 32 random bytes in standard base64")
	}
	nc, err := nats.Connect(*server, nats.UserCredentials(*creds), nats.NoReconnect(), nats.Name("operator-scion-bootstrap"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err = provision(ctx, js, key, root, *id, *username, *upgrade); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Scion administrator verified and provisioned for %s (%s)\n", *username, *id)
}

func provision(ctx context.Context, js jetstream.JetStream, key, root [32]byte, id, name string, upgrade bool) error {
	users, err := js.KeyValue(ctx, "who_users")
	if err != nil {
		return err
	}
	entry, err := users.Get(ctx, id)
	if err != nil {
		return err
	}
	var user who.UserFullResponse
	if json.Unmarshal(entry.Value(), &user) != nil || user.ID != id || user.Username != name {
		return errors.New("Who identity mismatch")
	}
	if upgrade {
		return access.Upgrade(ctx, js, key, root, id)
	}
	return access.Bootstrap(ctx, js, key, root, id)
}
