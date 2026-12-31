package roomspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// Open uses the shared connection in production. A single preview machine
// keeps all room data local, conserving stream slots on the shared account.
func Open(ctx context.Context, shared *nats.Conn) (*nats.Conn, error) {
	if os.Getenv("ENVIRONMENT") != "preview" {
		return shared, nil
	}
	broker, err := server.NewServer(&server.Options{
		JetStream: true, StoreDir: filepath.Join(os.TempDir(), "jst-preview-chat"), DontListen: true, NoSigs: true, NoLog: true,
	})
	if err != nil {
		return nil, err
	}
	go broker.Start()
	if !broker.ReadyForConnections(5 * time.Second) {
		broker.Shutdown()
		return nil, errors.New("preview room storage not ready")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(broker))
	if err != nil {
		broker.Shutdown()
		return nil, err
	}
	context.AfterFunc(ctx, func() { nc.Close(); broker.Shutdown() })
	return nc, nil
}
