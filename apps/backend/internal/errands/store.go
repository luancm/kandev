// Package errands owns attempt and result identities independently of task sessions.
package errands

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/db/dialect"
	"github.com/kandev/kandev/internal/task/models"
)

type Store struct {
	pool         *db.Pool
	returnsReady chan struct{}
	barrier      *db.DurabilityBarrier
	publish      func(context.Context, *models.ConversationMutationReceipt)
}

const schema = `
CREATE UNIQUE INDEX IF NOT EXISTS idx_errand_environment_generation ON task_environments(id,task_id,ownership_generation);
CREATE TABLE IF NOT EXISTS errands (
 id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, task_id TEXT NOT NULL, session_id TEXT NOT NULL,
 incarnation_id TEXT NOT NULL, origin_turn_id TEXT NOT NULL, request_id TEXT NOT NULL, fingerprint TEXT NOT NULL,
 brief TEXT NOT NULL, profile_id TEXT NOT NULL, model TEXT NOT NULL, state TEXT NOT NULL, recovery_reason TEXT NOT NULL DEFAULT '',
 intent TEXT NOT NULL DEFAULT '', report TEXT NOT NULL DEFAULT '', created_at TIMESTAMP NOT NULL,
 UNIQUE(session_id,incarnation_id,request_id)
);
CREATE INDEX IF NOT EXISTS idx_errands_task ON errands(task_id);
CREATE INDEX IF NOT EXISTS idx_errands_origin ON errands(session_id,incarnation_id,created_at,id);
CREATE TABLE IF NOT EXISTS errand_attempts (
 id TEXT PRIMARY KEY, errand_id TEXT UNIQUE NOT NULL REFERENCES errands(id) ON DELETE CASCADE,
 token TEXT UNIQUE NOT NULL, phase TEXT NOT NULL, environment_id TEXT NOT NULL, owner_id TEXT NOT NULL,
 generation BIGINT NOT NULL, attached_environment TEXT, workspace_path TEXT NOT NULL, selection TEXT NOT NULL,
 execution_id TEXT UNIQUE NOT NULL, submission_id TEXT UNIQUE NOT NULL, stream_id TEXT UNIQUE NOT NULL,
 slice_invocation TEXT UNIQUE, service_invocation TEXT UNIQUE, boundary TEXT NOT NULL DEFAULT '', stop_receipt TEXT NOT NULL DEFAULT '', cursor_seq BIGINT NOT NULL DEFAULT 0,
 FOREIGN KEY(attached_environment,owner_id,generation) REFERENCES task_environments(id,task_id,ownership_generation)
);
CREATE INDEX IF NOT EXISTS idx_errand_pending_launch ON errand_attempts(id) WHERE ` + launchCandidate + `;
CREATE INDEX IF NOT EXISTS idx_errand_pending_stop ON errand_attempts(id) WHERE ` + stopCandidate + `;
CREATE INDEX IF NOT EXISTS idx_errand_restart_recovery ON errand_attempts(id) WHERE ` + recoveryCandidate + `;
DROP INDEX IF EXISTS idx_errand_recovery_phase;
CREATE INDEX IF NOT EXISTS idx_errand_attachments ON errand_attempts(attached_environment,owner_id,generation);
CREATE TABLE IF NOT EXISTS errand_events (
 attempt_id TEXT NOT NULL REFERENCES errand_attempts(id) ON DELETE CASCADE, stream_id TEXT NOT NULL,
 sequence BIGINT NOT NULL, frame TEXT NOT NULL, PRIMARY KEY(attempt_id,stream_id,sequence)
);
CREATE TABLE IF NOT EXISTS errand_returns (
 errand_id TEXT PRIMARY KEY REFERENCES errands(id) ON DELETE CASCADE, input_id TEXT UNIQUE NOT NULL,
 message_id TEXT UNIQUE NOT NULL, occurrence_key TEXT UNIQUE NOT NULL, payload TEXT NOT NULL, digest TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending', receipt_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_errand_returns_state ON errand_returns(state,errand_id);
`

func NewStore(pool *db.Pool) (*Store, error) {
	tx, err := pool.Writer().Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(schema); err != nil {
		return nil, fmt.Errorf("initialize errand schema: %w", err)
	}
	exists, err := db.ColumnExists(tx, "errands", "logical_profile_id")
	if err != nil {
		return nil, err
	}
	if !exists {
		if _, err = tx.Exec("ALTER TABLE errands ADD COLUMN logical_profile_id TEXT NOT NULL DEFAULT ''"); err != nil {
			return nil, err
		}
	}
	exists, err = db.ColumnExists(tx, "errands", "recovery_reason")
	if err != nil {
		return nil, err
	}
	if !exists {
		if _, err = tx.Exec("ALTER TABLE errands ADD COLUMN recovery_reason TEXT NOT NULL DEFAULT ''"); err != nil {
			return nil, err
		}
		if _, err = tx.Exec("UPDATE errands SET recovery_reason='writer_stop_unverified' WHERE state='stop_unconfirmed'"); err != nil {
			return nil, err
		}
	}
	if err = initializeParentEntries(tx); err != nil {
		return nil, fmt.Errorf("initialize errand entries: %w", err)
	}
	if err = initializeTaskOutput(tx); err != nil {
		return nil, fmt.Errorf("initialize errand output: %w", err)
	}
	if err = initializeRawOutput(tx); err != nil {
		return nil, fmt.Errorf("initialize canonical errand output: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	store := &Store{pool: pool, returnsReady: make(chan struct{}, 1)}
	if !dialect.IsPostgres(pool.Writer().DriverName()) {
		store.barrier = db.NewDurabilityBarrier(pool.Writer().DB, nil)
	}
	return store, nil
}

var (
	ErrUnavailable = errors.New("errand is unavailable")
	ErrConflict    = errors.New("errand identity or state conflicts with the request")
	ErrUnconfirmed = errors.New("worker stop is unconfirmed")
)

func admissionError(err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, db.ErrTaskRowNotFound) {
		return ErrUnavailable
	}
	return err
}

func (s *Store) transaction(ctx context.Context, task string, work func(*sqlx.Tx) error) error {
	tx, err := s.pool.Writer().BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = db.LockTaskHierarchy(ctx, tx, tx.DriverName(), tx.Rebind, nil, []string{task}); err != nil {
		return admissionError(err)
	}
	if err = db.LockTaskRowInTx(ctx, tx, tx.DriverName(), task); err != nil {
		return admissionError(err)
	}
	if err = work(tx); err != nil {
		return admissionError(err)
	}
	return tx.Commit()
}
