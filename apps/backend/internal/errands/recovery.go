package errands

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/common/logger"
	"go.uber.org/zap"
)

// recoverAttempts visits only allocations that predate this service's launch loop.
// A prompt may have reached the provider even when the caller lost its response.
func (s *Store) recoverAttempts(ctx context.Context, rt Runtime, log *logger.Logger) error {
	after := ""
	for {
		var page []Attempt
		q := s.pool.Reader()
		err := q.SelectContext(ctx, &page, q.Rebind(`SELECT a.id,a.errand_id,a.execution_id,a.token FROM errand_attempts a
 WHERE a.phase IN ('allocating','bound','starting') AND a.stop_receipt='' AND a.id>? ORDER BY a.id LIMIT 32`), after)
		if err != nil {
			return err
		}
		for _, a := range page {
			after = a.ID
			if err := s.recoverAttempt(ctx, rt, a); err != nil && ctx.Err() == nil && !errors.Is(err, ErrConflict) {
				log.Warn("recover retained errand attempt", zap.String("attempt_id", a.ID), zap.Error(err))
			}
		}
		if len(page) < 32 {
			return nil
		}
	}
}

func (s *Store) recoverAttempt(ctx context.Context, rt Runtime, a Attempt) error {
	var w Work
	var b Boundary
	var intent string
	err := s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(_ *sqlx.Tx, r record) error {
		if r.Receipt != "" {
			return ErrConflict
		}
		intent = r.Intent
		if r.Boundary != "" {
			if err := json.Unmarshal([]byte(r.Boundary), &b); err != nil {
				return err
			}
		}
		var err error
		w, err = r.work()
		return err
	})
	if err != nil {
		return err
	}
	if b.Valid() && (intent != "" || w.Phase == phaseBound) {
		if intent == "" {
			return s.failWork(ctx, a, true)
		}
		return nil
	}
	return s.recoverRetainedWriter(ctx, rt, w, b)
}

func (s *Store) recoverRetainedWriter(ctx context.Context, rt Runtime, w Work, b Boundary) error {
	retained, ok := rt.(interface {
		RecoverErrand(context.Context, Work, Boundary) (Boundary, error)
	})
	if !ok {
		return s.failWork(ctx, w.Attempt, b.Valid())
	}
	recoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	observed, recoverErr := retained.RecoverErrand(recoverCtx, w, b)
	if recoverErr != nil || !observed.Valid() || (b.Valid() && b != observed) {
		return errors.Join(recoverErr, s.failWork(ctx, w.Attempt, false))
	}
	if !b.Valid() {
		if err := s.Bind(ctx, w.Attempt, observed); err != nil {
			return err
		}
		return s.failWork(ctx, w.Attempt, true)
	}
	return nil
}

// AdmitRecovery serializes local registration with cancellation and checkout cleanup.
func (s *Store) AdmitRecovery(ctx context.Context, a Attempt, expected Boundary, register func() error) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(_ *sqlx.Tx, r record) error {
		var b Boundary
		if err := json.Unmarshal([]byte(r.Boundary), &b); err != nil {
			return err
		}
		if r.Phase != phaseStarting || r.Intent != "" || r.Generation != a.Generation || b != expected {
			return ErrConflict
		}
		return register()
	})
}
