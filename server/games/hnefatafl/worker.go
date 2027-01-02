package hnefatafl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/games/hnefatafl/ai"
	"jst_dev/server/games/hnefatafl/api"
	"jst_dev/server/games/hnefatafl/rules"
	"jst_dev/server/jst_log"
	"jst_dev/server/projection"
)

// Each instance pulls one turn at a time from the same durable consumer.
// The journal itself is the queue, so a crash after a move cannot lose the
// request for a reply. Recreating the consumer needs only the latest room events.
func (s *Service) runComputer(ctx context.Context) error {
	js, err := jetstream.New(s.storage)
	if err != nil {
		return err
	}
	for ctx.Err() == nil {
		if err := s.consumeTurns(ctx, js); err != nil && ctx.Err() == nil {
			jst_log.Events.Error("computer_consumer", "error", jst_log.ErrorCode(err))
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
	return nil
}

func (s *Service) consumeTurns(ctx context.Context, js jetstream.JetStream) error {
	consumer, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable: "HNEFATAFL_COMPUTER", FilterSubject: subject + "*",
		DeliverPolicy: jetstream.DeliverLastPerSubjectPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy, AckWait: 12 * time.Second,
	})
	if err != nil {
		return err
	}
	messages, err := consumer.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return err
	}
	defer messages.Stop()
	for {
		msg, err := messages.Next(jetstream.NextContext(ctx))
		if err != nil {
			return err
		}
		meta, err := msg.Metadata()
		if err != nil {
			return err
		}
		turn, cancel := context.WithTimeout(ctx, 9*time.Second)
		err = s.computerTurn(turn, msg, meta.Sequence.Stream)
		cancel()
		if err != nil {
			// A full journal can persist. Limit repeat searches while still
			// letting a replacement worker resume promptly after shutdown.
			delay := time.Second
			if ctx.Err() == nil {
				delay <<= min(meta.NumDelivered-1, 6)
				jst_log.Events.Warn("computer_retry", "sequence", meta.Sequence.Stream, "delivery", meta.NumDelivered, "retry_ms", delay.Milliseconds(), "error", jst_log.ErrorCode(err))
			}
			err = msg.NakWithDelay(delay)
		} else {
			err = msg.Ack()
		}
		if err != nil {
			return err
		}
	}
}

func (s *Service) computerTurn(ctx context.Context, msg jetstream.Msg, sequence uint64) error {
	var e event
	if err := json.Unmarshal(msg.Data(), &e); err != nil {
		return err
	}
	if !e.Computer || e.Kind == moved && e.Player == computer || e.Frame != nil && e.Frame.End != "" {
		return nil
	}
	id := strings.TrimPrefix(msg.Subject(), subject)
	// Subscribe before reading the head so a fork cannot slip between the
	// snapshot and the search. This uses the existing local projection feed.
	searchCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	changes, err := s.rooms.Changes(searchCtx)
	if err != nil {
		return err
	}
	item, err := s.rooms.Current(ctx, id)
	if err != nil {
		return err
	}
	r := item.State
	if item.Version != sequence || r.Terminated || !r.Creation.Computer {
		return nil
	}
	req := api.Request{ID: id, Principal: computer, Round: r.round()}
	op := api.Move
	if r.OfferedBy != "" {
		op, req.Action, req.RematchVersion = api.Rematch, "accept", r.RematchVersion
	} else {
		ply := len(r.History) - 1
		last := r.History[ply]
		if last.End != "" || last.Turn != r.role(computer, req.Round) {
			return nil
		}
		// Search an immutable snapshot outside the projection lock. The
		// normal command path checks round, ply, role and legality again.
		req.ExpectedMove = &ply
		req.CommandID = fmt.Sprintf("%s/%d/%d", computer, req.Round, ply)
		var report ai.Report
		go s.watchTurn(searchCtx, changes, item, stop)
		req.Move, report, err = ai.Search(searchCtx, rules.Restore(r.History), r.TurnSettings)
		if err != nil {
			if errors.Is(context.Cause(searchCtx), errSuperseded) {
				return nil // The replacement turn has its own durable event.
			}
			if cause := context.Cause(searchCtx); cause != nil {
				return cause
			}
			return err
		}
		stop(nil)
		report.Ply = ply + 1
		req.Report = &report
	}
	result, err := s.write(ctx, op, req)
	if err != nil {
		return err
	}
	if result.Error != "" {
		// A cancelled offer, closure or racing worker supersedes this job.
		head, err := s.rooms.Current(ctx, id)
		if err != nil {
			return err
		}
		if head.Version == item.Version {
			return fmt.Errorf("%s refused: %s", op, result.Error)
		}
	}
	return nil
}

var errSuperseded = errors.New("computer turn superseded")

// A newer position makes the running search obsolete, even if another
// instance accepted the branch. Settings edits and spectators leave the
// turn intact. Commit-time validation still handles a racing final move.
func (s *Service) watchTurn(ctx context.Context, changes <-chan projection.Change, initial projection.Item[room], stop context.CancelCauseFunc) {
	for {
		select {
		case <-ctx.Done():
			return
		case change, ok := <-changes:
			if !ok {
				stop(projection.ErrUnavailable)
				return
			}
			if change.Key != initial.Key || change.Version <= initial.Version {
				continue
			}
			head, err := s.rooms.Read(ctx, initial.Key)
			if err != nil {
				stop(err)
				return
			}
			r := head.State
			if r.Terminated || r.round() != initial.State.round() || len(r.History) != len(initial.State.History) {
				stop(errSuperseded)
				return
			}
		}
	}
}
