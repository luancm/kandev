package errands

import (
	"context"

	"github.com/jmoiron/sqlx"
)

// StopForExecutorPolicy closes admission through the attempt owner, including
// when only inventory and the durable attachment survive a backend restart.
func (s *Store) StopForExecutorPolicy(ctx context.Context, a Attempt, origin Origin, profile string, runtime WriterControl) error {
	var unbound bool
	err := s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Task != origin.TaskID || r.Workspace != origin.WorkspaceID || r.Generation != a.Generation || r.Profile != profile {
			return ErrUnavailable
		}
		previous := r.State
		if err := cancelAttempt(ctx, tx, &r); err != nil {
			return err
		}
		if r.Receipt != "" || r.Boundary != "" {
			return nil
		}
		unbound = true
		r.stopChanges.transition(previous, stateStopUnconfirmed)
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state='stop_unconfirmed',recovery_reason='writer_stop_unverified' WHERE id=?"), a.ErrandID)
		return err
	})
	if err != nil {
		return err
	}
	if unbound {
		return ErrUnconfirmed
	}
	return s.StopWriter(ctx, a, runtime)
}
