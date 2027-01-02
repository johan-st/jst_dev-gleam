package roomspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// Open uses the shared connection in production. A single preview machine
// keeps all room data local, conserving stream slots on the shared account.
// Call the returned cleanup to wait for the local journal to finish closing.
func Open(ctx context.Context, shared *nats.Conn) (*nats.Conn, func(), error) {
	if os.Getenv("ENVIRONMENT") != "preview" {
		return shared, func() {}, nil
	}
	broker, err := server.NewServer(&server.Options{
		JetStream: true, StoreDir: filepath.Join(os.TempDir(), "jst-preview-chat"), DontListen: true, NoSigs: true, NoLog: true,
	})
	if err != nil {
		return nil, nil, err
	}
	go broker.Start()
	if !broker.ReadyForConnections(5 * time.Second) {
		broker.Shutdown()
		return nil, nil, errors.New("preview room storage not ready")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(broker))
	if err != nil {
		broker.Shutdown()
		return nil, nil, err
	}
	// Cancellation can race with the caller releasing the storage directory.
	// Both paths must wait for the same shutdown, including JetStream flushes.
	closeStorage := sync.OnceFunc(func() {
		nc.Close()
		broker.Shutdown()
		broker.WaitForShutdown()
	})
	context.AfterFunc(ctx, closeStorage)
	return nc, closeStorage, nil
}
