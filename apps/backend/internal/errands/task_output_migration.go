package errands

import (
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/db/dialect"
)

func initializeTaskOutput(tx *sqlx.Tx) error {
	exists, err := db.ColumnExists(tx, "errand_events", "display_text")
	if err != nil || exists {
		return err
	}
	if _, err := tx.Exec("ALTER TABLE errand_events ADD COLUMN display_kind TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	column := "BLOB NOT NULL DEFAULT X''"
	if dialect.IsPostgres(tx.DriverName()) {
		column = "BYTEA NOT NULL DEFAULT ''"
	}
	if _, err := tx.Exec("ALTER TABLE errand_events ADD COLUMN display_text " + column); err != nil {
		return err
	}
	// Schema and projection commit together. A failed initialization leaves the
	// old schema available for the next startup to retry.
	return backfillTaskOutput(tx)
}

func backfillTaskOutput(tx *sqlx.Tx) error {
	type legacyFrame struct {
		Attempt  string `db:"attempt_id"`
		Stream   string `db:"stream_id"`
		Sequence int64
		Frame    string
	}
	const batchSize = 16
	query := tx.Rebind(`SELECT attempt_id,stream_id,sequence,frame FROM errand_events
		WHERE (attempt_id,stream_id,sequence)>(?,?,?)
		ORDER BY attempt_id,stream_id,sequence LIMIT ?`)
	update := tx.Rebind("UPDATE errand_events SET display_kind=?,display_text=? WHERE attempt_id=? AND stream_id=? AND sequence=?")
	var last legacyFrame
	for {
		var frames []legacyFrame
		if err := tx.Select(&frames, query, last.Attempt, last.Stream, last.Sequence, batchSize); err != nil {
			return err
		}
		for _, frame := range frames {
			kind, value, err := displayFrame(frame.Frame)
			if err != nil {
				return fmt.Errorf("project errand frame %d: %w", frame.Sequence, err)
			}
			if _, err = tx.Exec(update, kind, []byte(value), frame.Attempt, frame.Stream, frame.Sequence); err != nil {
				return err
			}
		}
		if len(frames) < batchSize {
			return nil
		}
		last = frames[len(frames)-1]
	}
}
