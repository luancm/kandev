package errands

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
)

type Work struct {
	Checkouts []Checkout

	Attempt
	Origin  Origin
	Profile Profile
	Brief   Brief
	Path    string
}

// LaunchWork resolves the checkout and effective profile under the same task
// lock as cancellation. Callers carry the allocation identity across the
// runtime boundary and obtain each launch input from the durable reservation.
func (s *Store) LaunchWork(ctx context.Context, a Attempt) (Work, error) {
	var w Work
	err := s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Phase != phaseAllocating && r.Phase != phaseBound {
			return ErrConflict
		}
		if err := checkLaunch(ctx, tx, r); err != nil {
			return err
		}
		var err error
		w, err = r.work()
		return err
	})
	return w, err
}

func (r record) work() (Work, error) {
	w := Work{Attempt: r.Attempt, Origin: Origin{r.Workspace, r.Task, r.Session}, Profile: Profile{ID: r.Profile, Model: r.Model}, Path: r.Path}
	if err := json.Unmarshal([]byte(r.Selection), &w.Checkouts); err != nil {
		return Work{}, err
	}
	err := json.Unmarshal([]byte(r.Brief), &w.Brief)
	return w, err
}
