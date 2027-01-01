package hnefatafl

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/internal/testbroker"
)

// Model a worker disappearing on either side of the write. Keep the two
// temporary JetStream servers running throughout each trial.
func TestArticleRedelivery(t *testing.T) {
	for _, cut := range []string{"before_save", "after_save"} {
		t.Run(cut, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			bus, store := testbroker.Start(t), testbroker.Start(t)
			const id = "ABCD2345"
			open := func() *Service {
				s, err := NewWithStorage(ctx, bus(), store())
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			s := open()
			host := api.Request{ID: id, Principal: api.Member("host"), UserID: "host"}
			write := func(op string, req api.Request) {
				if r, err := s.write(ctx, op, req); err != nil || r.Error != "" {
					t.Fatal(err, r.Error)
				}
			}
			create := host
			create.Side, create.Computer, create.WatchHash = rules.Defenders, true, "watch"
			write(api.Create, create)
			zero := 0
			host.Round, host.ExpectedMove, host.CommandID = 1, &zero, "first"
			host.Move = rules.Move{From: "E3", To: "D3"}
			write(api.Move, host)
			reader := func(s *Service) jetstream.MessagesContext {
				js, err := jetstream.New(s.storage)
				if err != nil {
					t.Fatal(err)
				}
				consumer, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
					Durable: "HNEFATAFL_COMPUTER", FilterSubject: subject + "*",
					DeliverPolicy: jetstream.DeliverLastPerSubjectPolicy,
					AckPolicy:     jetstream.AckExplicitPolicy, AckWait: 6 * time.Second,
				})
				if err != nil {
					t.Fatal(err)
				}
				batch, err := consumer.Messages(jetstream.PullMaxMessages(1))
				if err != nil {
					t.Fatal(err)
				}
				return batch
			}
			receive := func(reader jetstream.MessagesContext) (jetstream.Msg, *jetstream.MsgMetadata) {
				msg, err := reader.Next(jetstream.NextContext(ctx))
				if err != nil {
					t.Fatal(err)
				}
				meta, err := msg.Metadata()
				if err != nil {
					t.Fatal(err)
				}
				return msg, meta
			}
			a := reader(s)
			msg, meta := receive(a)
			if meta.NumDelivered != 1 || meta.Sequence.Stream != 2 {
				t.Fatalf("first delivery %v", meta)
			}
			start := time.Now()
			if cut == "after_save" {
				if err := s.computerTurn(ctx, msg, meta.Sequence.Stream); err != nil {
					t.Fatal(err)
				}
			}
			// Deliberately omit the acknowledgement. Reopen on new connections.
			a.Stop()
			s.rooms.Close()
			s.storage.Close()
			s.nc.Close()
			replacement := open()
			defer replacement.rooms.Close()
			b := reader(replacement)
			defer b.Stop()
			for {
				retry, info := receive(b)
				elapsed := time.Since(start)
				if err := replacement.computerTurn(ctx, retry, info.Sequence.Stream); err != nil {
					t.Fatal(err)
				}
				if err := retry.DoubleAck(ctx); err != nil {
					t.Fatal(err)
				}
				if info.Sequence.Stream != meta.Sequence.Stream {
					continue
				}
				if info.NumDelivered != 2 {
					t.Fatalf("unexpected delivery %v", info)
				}
				r, err := replacement.rooms.Current(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if r.Version != 3 || len(r.State.History) != 3 || len(r.State.Commands) != 2 || r.State.History[2].Turn != rules.Defenders {
					t.Fatalf("unexpected room version %d, frames %d", r.Version, len(r.State.History))
				}
				t.Logf("cut=%s redelivery=%s deliveries=%d final_sequence=%d frames=%d", cut, elapsed.Round(time.Millisecond), info.NumDelivered, r.Version, len(r.State.History))
				break
			}
		})
	}
}
