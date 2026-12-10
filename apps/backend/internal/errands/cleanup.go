package errands

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
)

const unreleasedAttempt = `a.attached_environment IS NOT NULL OR (a.phase='settled' AND a.boundary<>'')`

// FenceTaskCleanup is called after task cleanup intent is durable and before
// filesystem reclamation. The cleanup job retries after exact worker stop.
func (s *Store) FenceTaskCleanup(ctx context.Context, task string) error {
	// A completed deletion may have already removed the task row. Its durable
	// cleanup intent excludes new reservations before this hook is called.
	var outstanding bool
	reader := s.pool.Reader()
	err := reader.GetContext(ctx, &outstanding, reader.Rebind("SELECT EXISTS(SELECT 1 FROM errand_attempts a WHERE a.owner_id=? AND ("+unreleasedAttempt+"))"), task)
	if err != nil {
		return err
	}
	if outstanding {
		blocked, err := s.stopTaskErrands(ctx, task)
		if err != nil {
			return err
		}
		if blocked {
			return errors.New("task cleanup awaits confirmed errand writer stop and release")
		}
	}
	return s.pruneDeletedTaskErrands(ctx, task)
}

func (s *Store) stopTaskErrands(ctx context.Context, task string) (bool, error) {
	var blocked bool
	var changes stopChanges
	err := s.transaction(ctx, task, func(tx *sqlx.Tx) error {
		var records []record
		if err := tx.SelectContext(ctx, &records, tx.Rebind(ownedRecord+" WHERE a.owner_id=? AND ("+unreleasedAttempt+") ORDER BY a.id"), task); err != nil {
			return err
		}
		for _, r := range records {
			r.stopChanges = &changes
			if err := cancelAttempt(ctx, tx, &r); err != nil {
				return err
			}
			blocked = blocked || r.Receipt == "" || r.Boundary != ""
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	changes.publish()
	if err = s.barrier.Await(ctx); err != nil {
		return false, err
	}
	s.signalReturn()
	return blocked, nil
}

const deletableErrands = `SELECT e.id FROM errand_attempts a JOIN errands e ON e.id=a.errand_id AND e.task_id=a.owner_id
 JOIN errand_returns o ON o.errand_id=e.id
 WHERE a.attached_environment IS NULL AND a.stop_receipt<>''
 AND (a.phase='released' OR (a.phase='settled' AND a.boundary=''))
 AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id=e.task_id)`

const retiredOrAcceptedReturn = `(o.state='unavailable' OR (o.state='queued' AND EXISTS (
 SELECT 1 FROM managed_input_receipts r WHERE ` + messagequeue.ErrandReceiptIdentity + `
 AND (r.state='cancelled' OR ` + messagequeue.ErrandWakeAccepted + `))))`

func (s *Store) pruneDeletedTaskErrands(ctx context.Context, task string) error {
	writer := s.pool.Writer()
	var deletedOwner bool
	if err := writer.GetContext(ctx, &deletedOwner, writer.Rebind(`SELECT EXISTS(
 SELECT 1 FROM errand_attempts a WHERE a.attached_environment IS NULL AND a.owner_id=?
 AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id=a.owner_id))`), task); err != nil || !deletedOwner {
		return err
	}
	s.signalReturn()
	for {
		result, err := writer.ExecContext(ctx, writer.Rebind("DELETE FROM errands WHERE id IN ("+
			deletableErrands+" AND a.owner_id=? AND "+retiredOrAcceptedReturn+" ORDER BY e.id LIMIT ?)"), task, returnBatch)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n < returnBatch {
			return err
		}
	}
}
