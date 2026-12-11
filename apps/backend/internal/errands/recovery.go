package errands

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"go.uber.org/zap"
)

const reasonWriterUnavailable = "writer_unavailable"

// visitRetained visits only allocations that predate this service's launch loop.
// A prompt may have reached the provider even when the caller lost its response.
func (s *Store) visitRetained(ctx context.Context, after *string, visit func(Attempt)) error {
	for {
		var page []Attempt
		q := s.pool.Reader()
		err := q.SelectContext(ctx, &page, q.Rebind(`SELECT a.id,a.errand_id,a.execution_id,a.token FROM errand_attempts a
 WHERE `+recoveryCandidate+` AND a.id>? ORDER BY a.id LIMIT 32`), *after)
		if err != nil {
			return err
		}
		for _, a := range page {
			*after = a.ID
			visit(a)
		}
		if len(page) < 32 {
			return nil
		}
	}
}

func (s *Store) retryRecovery(ctx context.Context, rt Runtime, a Attempt, log *logger.Logger) {
	for delay := time.Second; ctx.Err() == nil; delay = min(15*time.Second, 2*delay) {
		err := s.recoverAttempt(ctx, rt, a)
		if err == nil || errors.Is(err, ErrConflict) || ctx.Err() != nil {
			return
		}
		log.Warn("recover retained errand attempt", zap.String("attempt_id", a.ID), zap.Error(err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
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
			return s.failWork(ctx, a, "")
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
		if b.Valid() {
			return s.failWork(ctx, w.Attempt, "")
		}
		return s.failWork(ctx, w.Attempt, reasonWriterUnavailable)
	}
	recoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	observed, recoverErr := retained.RecoverErrand(recoverCtx, w, b)
	reason := "writer_identity_unverified"
	if recoverErr != nil && !errors.Is(recoverErr, ErrUnconfirmed) {
		if !errors.Is(recoverErr, types.ErrWriterIdentityUnverified) {
			reason = reasonWriterUnavailable
		}
		if b.Valid() {
			return errors.Join(recoverErr, s.markRecoveryState(ctx, w.Attempt, stateStopUnconfirmed, reason))
		}
	}
	if recoverErr != nil || !observed.Valid() || (b.Valid() && b != observed) {
		return errors.Join(ErrUnconfirmed, recoverErr, s.failWork(ctx, w.Attempt, reason))
	}
	if !b.Valid() {
		if err := s.Bind(ctx, w.Attempt, observed); err != nil {
			return err
		}
		return s.failWork(ctx, w.Attempt, "")
	}
	return s.markRecoveryState(ctx, w.Attempt, "running", "")
}

func (s *Store) markRecoveryState(ctx context.Context, a Attempt, state, reason string) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Intent != "" || r.Receipt != "" || (r.State == state && r.RecoveryReason == reason) {
			return nil
		}
		r.stopChanges.transition(r.State, state)
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,recovery_reason=? WHERE id=?"), state, reason, a.ErrandID)
		return err
	})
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
