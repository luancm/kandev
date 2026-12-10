package errands

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
)

// FenceTaskCleanup is called after task cleanup intent is durable and before
// filesystem reclamation. The cleanup job retries after exact worker stop.
func (s *Store) FenceTaskCleanup(ctx context.Context, task string) error {
	// A completed deletion may have already removed the task row. Its durable
	// cleanup intent excludes new reservations before this hook is called.
	var attached bool
	reader := s.pool.Reader()
	err := reader.GetContext(ctx, &attached, reader.Rebind("SELECT EXISTS(SELECT 1 FROM errand_attempts WHERE owner_id=? AND attached_environment IS NOT NULL)"), task)
	if err != nil || !attached {
		return err
	}
	var outstanding bool
	err = s.transaction(ctx, task, func(tx *sqlx.Tx) error {
		var records []record
		err := tx.SelectContext(ctx, &records, tx.Rebind(ownedRecord+" WHERE a.owner_id=? AND a.attached_environment IS NOT NULL ORDER BY a.id"), task)
		if err != nil {
			return err
		}
		for _, r := range records {
			if err := cancelAttempt(ctx, tx, &r); err != nil {
				return err
			}
			outstanding = outstanding || r.Receipt == ""
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err = s.barrier.Await(ctx); err != nil {
		return err
	}
	s.signalReturn()
	if outstanding {
		return errors.New("task cleanup awaits confirmed errand writer stop")
	}
	return nil
}
