package errands

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/db/dialect"
)

func initializeRawOutput(tx *sqlx.Tx) error {
	if _, err := tx.Exec(fmt.Sprintf(outputChunkSchema, "IF NOT EXISTS "+rawOutputChunks, dialect.BlobType(tx.DriverName()), outputChunkBytes)); err != nil {
		return err
	}
	exists, err := db.ColumnExists(tx, "errand_events", "raw_projected")
	if err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE errand_events ADD COLUMN raw_projected INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	// Older binaries omit raw_projected. Its partial index also finds their writes after rollback.
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_errand_raw_backfill
	 ON errand_events(attempt_id,stream_id,sequence) WHERE raw_projected=0`); err != nil {
		return err
	}
	return backfillRawOutput(tx)
}

func backfillRawOutput(tx *sqlx.Tx) error {
	next := tx.Rebind(`SELECT attempt_id,stream_id,sequence,frame FROM errand_events
	 WHERE raw_projected=0 AND (attempt_id,stream_id,sequence)>(?,?,?)
	 ORDER BY attempt_id,stream_id,sequence LIMIT 1`)
	update := tx.Rebind("UPDATE errand_events SET raw_projected=1 WHERE attempt_id=? AND stream_id=? AND sequence=?")
	var frame legacyOutputFrame
	for {
		err := tx.Get(&frame, next, frame.Attempt, frame.Stream, frame.Sequence)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = writeOutputChunks(context.Background(), tx, rawOutputChunks, frame.Attempt, frame.Stream, frame.Sequence, "", frame.Frame); err != nil {
			return err
		}
		if _, err = tx.Exec(update, frame.Attempt, frame.Stream, frame.Sequence); err != nil {
			return err
		}
	}
}
