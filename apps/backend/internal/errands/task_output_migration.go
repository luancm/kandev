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

const displayChunkSchema = `
CREATE TABLE errand_display_chunks (
 attempt_id TEXT NOT NULL, stream_id TEXT NOT NULL, sequence BIGINT NOT NULL,
 byte_offset BIGINT NOT NULL, kind TEXT NOT NULL, total_bytes BIGINT NOT NULL,
 data %s NOT NULL CHECK (length(data)<=%d),
 PRIMARY KEY(attempt_id,stream_id,sequence,byte_offset),
 FOREIGN KEY(attempt_id,stream_id,sequence) REFERENCES errand_events(attempt_id,stream_id,sequence) ON DELETE CASCADE
)`

func initializeTaskOutput(tx *sqlx.Tx) error {
	exists, err := db.TableExists(tx, "errand_display_chunks")
	if err != nil {
		return err
	}
	projected, err := db.ColumnExists(tx, "errand_events", "display_text")
	if err != nil || (exists && !projected) {
		return err
	}
	if exists {
		// An older binary can restore its projection and append new canonical events.
		if _, err := tx.Exec("DELETE FROM errand_display_chunks"); err != nil {
			return err
		}
	} else if _, err := tx.Exec(fmt.Sprintf(displayChunkSchema, dialect.BlobType(tx.DriverName()), outputChunkBytes)); err != nil {
		return err
	}
	if err := backfillTaskOutput(tx); err != nil {
		return err
	}
	// The prior projection stored one unbounded value per event.
	for _, column := range []string{"display_kind", "display_text"} {
		exists, err := db.ColumnExists(tx, "errand_events", column)
		if err != nil {
			return err
		}
		if exists {
			if _, err := tx.Exec("ALTER TABLE errand_events DROP COLUMN " + column); err != nil {
				return err
			}
		}
	}
	return nil
}

func backfillTaskOutput(tx *sqlx.Tx) error {
	type legacyFrame struct {
		Attempt  string `db:"attempt_id"`
		Stream   string `db:"stream_id"`
		Sequence int64
		Frame    string
	}
	query := tx.Rebind(`SELECT attempt_id,stream_id,sequence,frame FROM errand_events
		WHERE (attempt_id,stream_id,sequence)>(?,?,?)
		ORDER BY attempt_id,stream_id,sequence LIMIT 1`)
	var last legacyFrame
	for {
		err := tx.Get(&last, query, last.Attempt, last.Stream, last.Sequence)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		kind, value, err := displayFrame(last.Frame)
		if err != nil {
			return fmt.Errorf("project errand frame %d: %w", last.Sequence, err)
		}
		if err := writeTaskDisplay(context.Background(), tx, last.Attempt, last.Stream, last.Sequence, kind, value); err != nil {
			return err
		}
	}
}

func writeTaskDisplay(ctx context.Context, tx *sqlx.Tx, attempt, stream string, sequence int64, kind, value string) error {
	if len(value) == 0 {
		return nil
	}
	query := tx.Rebind(`INSERT INTO errand_display_chunks(attempt_id,stream_id,sequence,byte_offset,kind,total_bytes,data)
 VALUES(?,?,?,?,?,?,?)`)
	// An empty last chunk represents a cursor at EOF on an exact chunk boundary.
	for offset := 0; offset <= len(value); offset += outputChunkBytes {
		end := min(offset+outputChunkBytes, len(value))
		if _, err := tx.ExecContext(ctx, query, attempt, stream, sequence, offset, kind, len(value), []byte(value[offset:end])); err != nil {
			return err
		}
	}
	return nil
}
