// Package testnats provides isolated JetStream servers for integration tests.
package testnats

import (
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// Start runs a private, in-process server with a fresh store for this test.
func Start(t *testing.T) (*server.Server, *nats.Conn) {
	t.Helper()
	s, err := server.NewServer(&server.Options{
		DontListen: true, JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	t.Cleanup(func() { s.Shutdown(); s.WaitForShutdown() })
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS startup")
	}
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(s))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	return s, nc
}

// WaitForSubject waits for a service without sending a probe to its handler.
func WaitForSubject(t *testing.T, s *server.Server, subject string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !s.GlobalAccount().SubscriptionInterest(subject) {
		if time.Now().After(deadline) {
			t.Fatalf("no subscriber for %s", subject)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
