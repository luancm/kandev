package errands

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands/metrics"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"go.uber.org/zap"
)

type pendingReturn struct {
	ID          string
	Task        string
	Session     string
	Incarnation string
	MessageID   string `db:"message_id"`
}

const returnBatch = 32

// StartReturns resumes settled work after restart and joins the worker at shutdown.
func (s *Store) StartReturns(parent context.Context, q *messagequeue.Service, notify func(context.Context, messagequeue.QueueSessionIdentity), log *logger.Logger) func() error {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var after string
		recovering := true
		for ctx.Err() == nil {
			var next string
			var err error
			if recovering {
				next, err = s.resumeQueuedReturns(ctx, notify, after, log)
				if err == nil && next == "" {
					recovering = false
					after = ""
					continue
				}
			} else {
				next, err = s.returnBatch(ctx, q, notify, after, log)
			}
			if err != nil && ctx.Err() == nil {
				log.Warn("read pending errand returns", zap.Error(err))
			}
			after = next
			if after != "" {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-s.returnsReady:
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return func() error { cancel(); <-done; return nil }
}

func (s *Store) signalReturn() {
	select {
	case s.returnsReady <- struct{}{}:
	default:
	}
}

func (s *Store) returnBatch(ctx context.Context, q *messagequeue.Service, notify func(context.Context, messagequeue.QueueSessionIdentity), after string, log *logger.Logger) (string, error) {
	var batch []pendingReturn
	conn := s.pool.Reader()
	err := conn.SelectContext(ctx, &batch, conn.Rebind(`SELECT e.id,e.task_id AS task,e.session_id AS session,e.incarnation_id AS incarnation,o.message_id FROM errand_returns o JOIN errands e ON e.id=o.errand_id WHERE o.state='pending' AND o.errand_id>? ORDER BY o.errand_id LIMIT ?`), after, returnBatch)
	if err != nil {
		return "", err
	}
	for _, r := range batch {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		identity := messagequeue.QueueSessionIdentity{TaskID: r.Task, SessionID: r.Session, SessionIncarnationID: r.Incarnation}
		admitted, err := q.AdmitErrandReturn(ctx, identity, r.ID)
		if err == nil {
			err = s.awaitReturnDurability(ctx, log)
		}
		if err == nil {
			if s.publish != nil && admitted.Conversation != nil {
				s.publish(ctx, admitted.Conversation)
			}
			notify(ctx, identity)
			continue
		}
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, messagequeue.ErrSessionIdentityMismatch) || errors.Is(err, messagequeue.ErrTaskInactive) {
			err = s.retireUnavailable(ctx, r.ID)
		}
		if err != nil && !errors.Is(err, messagequeue.ErrQueueFull) && ctx.Err() == nil {
			log.Warn("could not admit errand return", zap.String("errand_id", r.ID), zap.Error(err))
		}
	}
	if len(batch) == returnBatch {
		return batch[len(batch)-1].ID, nil
	}
	return "", nil
}

// Keep the admitted receipt until its commit is durable enough to publish and wake the origin.
func (s *Store) awaitReturnDurability(ctx context.Context, log *logger.Logger) error {
	for delay := time.Second; ; delay = min(15*time.Second, delay*2) {
		err := s.barrier.Await(ctx)
		if err == nil || ctx.Err() != nil {
			return err
		}
		log.Warn("await errand return durability", zap.Error(err))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (s *Store) retireUnavailable(ctx context.Context, id string) error {
	conn := s.pool.Writer()
	tx, err := conn.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE errand_returns SET state='unavailable' WHERE errand_id=? AND state='pending' AND NOT EXISTS(
 SELECT 1 FROM errands e JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id
 JOIN task_sessions s ON s.id=e.session_id AND s.task_id=t.id AND s.queue_incarnation_id=e.incarnation_id
 JOIN task_session_turns turn ON turn.id=e.origin_turn_id AND turn.task_session_id=s.id AND turn.task_id=t.id
 WHERE e.id=errand_returns.errand_id AND t.archived_at IS NULL AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT','STARTING'))`), id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM errands WHERE id IN ("+deletableErrands+" AND e.id=? AND o.state='unavailable')"), id); err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	metrics.WakeChanges{Unavailable: n}.Publish()
	return nil
}

// Resume only FIFO entries that still exist. Readiness rechecks incarnation,
// barriers and durable dispatch markers under the orchestrator's admission gate.
func (s *Store) resumeQueuedReturns(ctx context.Context, notify func(context.Context, messagequeue.QueueSessionIdentity), after string, log *logger.Logger) (string, error) {
	var batch []pendingReturn
	conn := s.pool.Reader()
	err := conn.SelectContext(ctx, &batch, conn.Rebind(`SELECT q.id, e.task_id AS task, e.session_id AS session, e.incarnation_id AS incarnation
	FROM queued_messages q JOIN errand_returns o ON o.input_id=q.id AND o.receipt_id=q.id
	JOIN errands e ON e.id=o.errand_id AND q.task_id=e.task_id AND q.session_id=e.session_id
	JOIN task_sessions s ON s.id=e.session_id AND s.task_id=e.task_id AND s.queue_incarnation_id=e.incarnation_id
	WHERE o.state='queued' AND q.id>? ORDER BY q.id LIMIT ?`), after, returnBatch)
	if err != nil {
		return "", err
	}
	if len(batch) > 0 {
		if err := s.awaitReturnDurability(ctx, log); err != nil {
			return "", err
		}
	}
	for _, row := range batch {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		notify(ctx, messagequeue.QueueSessionIdentity{TaskID: row.Task, SessionID: row.Session, SessionIncarnationID: row.Incarnation})
	}
	if len(batch) == returnBatch {
		return batch[len(batch)-1].ID, nil
	}
	return "", nil
}
