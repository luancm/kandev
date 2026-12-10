package errands

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"go.uber.org/zap"
)

// ErrNotAllocated identifies a launch rejected before the runtime attempted instance creation.
var ErrNotAllocated = errors.New("instance allocation was never attempted")

type Runtime interface {
	WriterControl
	AllocateErrand(context.Context, Work) (Boundary, error)
	PromptErrand(context.Context, Work, func(context.Context) error) error
}

// StartWorkers joins all service-owned launch and stop operations on shutdown.
// A slow provider initialization cannot block cancellation of another worker.
func (s *Store) StartWorkers(parent context.Context, runtime Runtime, log *logger.Logger) func() error {
	ctx, cancel := context.WithCancel(parent)
	var group sync.WaitGroup
	var busy sync.Map
	group.Go(func() {
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		s.recoverBeforeLaunch(ctx, runtime, log, timer.C, &group)
		for ctx.Err() == nil {
			list, err := s.pendingOperations(ctx)
			if err != nil && ctx.Err() == nil {
				log.Warn("read pending errand operations", zap.Error(err))
			}
			for _, op := range list {
				key := op.ID + ":" + op.Operation
				if _, loaded := busy.LoadOrStore(key, true); loaded {
					continue
				}
				group.Go(func() {
					defer busy.Delete(key)
					if err := s.runOperation(ctx, runtime, op, log); err != nil && ctx.Err() == nil && !errors.Is(err, ErrConflict) {
						log.Warn("errand operation pending", zap.String("attempt_id", op.ID), zap.String("operation", op.Operation), zap.Error(err))
					}
				})
			}
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	})
	return func() error { cancel(); group.Wait(); return nil }
}

func (s *Store) recoverBeforeLaunch(ctx context.Context, runtime Runtime, log *logger.Logger, tick <-chan time.Time, group *sync.WaitGroup) {
	after := ""
	for ctx.Err() == nil {
		visit := func(a Attempt) { group.Go(func() { s.retryRecovery(ctx, runtime, a, log) }) }
		if err := s.visitRetained(ctx, &after, visit); err == nil {
			return
		} else if ctx.Err() == nil {
			log.Warn("read retained errand attempts", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
	}
}

type operation struct {
	Attempt
	Operation string
}

const launchCandidate = "phase='reserved'"
const stopCandidate = "boundary<>'' AND (stop_receipt='' OR phase='settled')"
const recoveryCandidate = "phase IN ('allocating','bound','starting') AND stop_receipt=''"

const pendingOperationsQuery = `SELECT id,errand_id,execution_id,token,operation FROM (
 SELECT a.id,a.errand_id,a.execution_id,a.token,'launch' AS operation,e.created_at
 FROM errand_attempts a JOIN errands e ON e.id=a.errand_id WHERE ` + launchCandidate + ` AND e.intent=''
 UNION ALL
 SELECT a.id,a.errand_id,a.execution_id,a.token,'stop' AS operation,e.created_at
 FROM errand_attempts a JOIN errands e ON e.id=a.errand_id WHERE ` + stopCandidate + ` AND e.intent<>''
 ) pending ORDER BY created_at,id`

func (s *Store) pendingOperations(ctx context.Context) ([]operation, error) {
	var list []operation
	err := s.pool.Reader().SelectContext(ctx, &list, pendingOperationsQuery)
	return list, err
}

func (s *Store) runOperation(ctx context.Context, rt Runtime, op operation, log *logger.Logger) error {
	if op.Operation == "stop" {
		return s.StopWriter(ctx, op.Attempt, rt)
	}
	if err := s.BeginAllocation(ctx, op.Attempt); err != nil {
		return err
	}
	w, err := s.LaunchWork(ctx, op.Attempt)
	if err != nil {
		return errors.Join(err, s.finishUnallocated(ctx, op.Attempt))
	}
	b, launchErr := rt.AllocateErrand(ctx, w)
	if !b.Valid() {
		if errors.Is(launchErr, ErrNotAllocated) {
			return errors.Join(launchErr, s.finishUnallocated(ctx, w.Attempt))
		}
		s.retryRecovery(ctx, rt, w.Attempt, log)
		return launchErr
	}
	if err := s.Bind(ctx, w.Attempt, b); err != nil {
		s.retryRecovery(ctx, rt, w.Attempt, log)
		return err
	}
	if launchErr != nil {
		return errors.Join(launchErr, s.failWork(ctx, w.Attempt, ""))
	}
	// The runtime invokes the SQL gate at its last prompt admission point.
	if err := rt.PromptErrand(ctx, w, func(admitCtx context.Context) error { return s.Start(admitCtx, w.Attempt) }); err != nil {
		return errors.Join(err, s.failWork(ctx, w.Attempt, ""))
	}
	return nil
}

func (s *Store) failWork(ctx context.Context, a Attempt, reason string) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Receipt != "" {
			return nil
		}
		state := stateStopUnconfirmed
		if reason == "" {
			state = "stopping"
		}
		r.stopChanges.transition(r.State, state)
		if r.Intent != "" {
			_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,recovery_reason=? WHERE id=?"), state, reason, a.ErrandID)
			return err
		}
		report := types.ErrandReport{Outcome: "failed", Summary: "The worker could not finish its assigned prompt. See the retained worker output."}
		body, err := json.Marshal(report)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,recovery_reason=?,intent='failed',report=? WHERE id=?"), state, reason, string(body), a.ErrandID)
		return err
	})
}
