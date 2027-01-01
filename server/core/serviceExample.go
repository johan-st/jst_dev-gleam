package core

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"time"

	"jst_dev/server/jst_log"
)

type ExampleService struct {
	name string
}

func New(idx int) (*ExampleService, error) {
	jst_log.Events.Info("example_created", "index", idx)
	return &ExampleService{name: fmt.Sprintf("ExampleService %d", idx)}, nil
}

func (s *ExampleService) Run(ctx context.Context) error {
	jst_log.Events.Info("example_started", "service", s.name)

	// Wait for context cancellation
	<-ctx.Done()
	fail := time.Now().UnixMicro()%3 == 0
	if fail {
		// Int cannot return an error when using rand.Reader.
		randInt, _ := rand.Int(rand.Reader, big.NewInt(10))
		time.Sleep(5 + time.Duration(randInt.Int64())*time.Second)
		return fmt.Errorf("%s stopped: FAIL", s.name)
	}

	jst_log.Events.Info("example_stopped", "service", s.name)
	return nil
}

func (s *ExampleService) Name() string {
	return s.name
}
