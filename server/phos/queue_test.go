package phos

import (
	"testing"
	"time"

	"github.com/johan-st/phos"
)

func TestExportDropsWhenFull(t *testing.T) {
	s := &Service{pending: make(chan phos.Snapshot, 1)}
	s.Export(phos.Snapshot{ID: "first"})
	done := make(chan struct{})
	go func() { s.Export(phos.Snapshot{ID: "second"}); close(done) }()
	select {
	case <-done:
		if s.dropped.Load() != 1 || (<-s.pending).ID != "first" {
			t.Fatal("expected to drop only the new span")
		}
	case <-time.After(time.Second):
		t.Fatal("full export queue blocked request")
	}
}
