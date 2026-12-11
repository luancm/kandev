package errands

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db/dialect"
)

const (
	displayOutputChunks = "errand_display_chunks"
	rawOutputChunks     = "errand_raw_chunks"
	outputSequenceKeys  = "SELECT sequence FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>=? ORDER BY sequence LIMIT ?"
)

// Only PostgreSQL supports a lateral point lookup. SQLite keeps the same
// lookup order with CROSS JOIN.
const outputHeaderBatch = `WITH wanted(sequence) AS (VALUES %s)
 SELECT h.sequence,h.total_bytes,h.kind FROM wanted CROSS JOIN %s h
 WHERE h.attempt_id=? AND h.stream_id=? AND h.sequence=wanted.sequence AND h.byte_offset=0
 ORDER BY wanted.sequence`

const postgresOutputHeaderBatch = `WITH wanted(sequence) AS (VALUES %s)
 SELECT wanted.sequence,h.total_bytes,h.kind FROM wanted CROSS JOIN LATERAL (
 SELECT total_bytes,kind FROM %s WHERE attempt_id=? AND stream_id=?
 AND sequence=wanted.sequence AND byte_offset=0 LIMIT 1
 ) h ORDER BY wanted.sequence`

// The batch selects exact keys so an active stream's length cannot enlarge the query's source.
const outputChunkBatch = `WITH wanted(position,sequence,byte_offset) AS (VALUES %s)
 SELECT position,(SELECT data FROM %s WHERE attempt_id=? AND stream_id=?
 AND sequence=wanted.sequence AND byte_offset=wanted.byte_offset) AS data
 FROM wanted`

type outputFrame struct {
	Sequence   int64
	TotalBytes int `db:"total_bytes"`
	Kind       string
	Offset     int    `db:"-"`
	Data       []byte `db:"-"`
}

type outputWindow struct {
	frames []outputFrame
	next   int64
}

func readOutputWindow(ctx context.Context, tx *sqlx.Tx, table, stream string, cursor outputCursor, limit int) (outputWindow, error) {
	var window outputWindow
	var keys []int64
	if err := tx.SelectContext(ctx, &keys, tx.Rebind(outputSequenceKeys), cursor.Attempt, stream, cursor.Sequence, limit+1); err != nil {
		return window, err
	}
	keyBytes := len(keys) * 8
	if len(keys) > limit {
		window.next, keys = keys[limit], keys[:limit]
	}

	frames, err := outputHeaders(ctx, tx, table, stream, cursor.Attempt, keys)
	if err != nil {
		return window, err
	}
	raw := table == rawOutputChunks
	if raw && len(frames) != len(keys) {
		return window, ErrConflict
	}
	if cursor.Offset > 0 {
		if len(frames) == 0 || frames[0].Sequence != cursor.Sequence || cursor.Offset > frames[0].TotalBytes ||
			(raw && cursor.Offset == frames[0].TotalBytes) {
			return window, ErrConflict
		}
		frames[0].Offset = cursor.Offset
	}
	sourceBudget := errandPageCap - keyBytes - len(frames)*outputSourceRowBytes
	chunks := planOutputChunks(frames, max(2, limit), sourceBudget, raw)
	if err := loadOutputChunks(ctx, tx, table, cursor.Attempt, stream, frames, chunks); err != nil {
		return window, err
	}
	window.frames = frames
	return window, nil
}

func outputHeaders(ctx context.Context, tx *sqlx.Tx, table, stream, attempt string, keys []int64) ([]outputFrame, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	statement := outputHeaderBatch
	if dialect.IsPostgres(tx.DriverName()) {
		statement = postgresOutputHeaderBatch
	}
	values := strings.TrimSuffix(strings.Repeat("(CAST(? AS BIGINT)),", len(keys)), ",")
	args := make([]any, 0, len(keys)+2)
	for _, key := range keys {
		args = append(args, key)
	}
	var frames []outputFrame
	query := tx.Rebind(fmt.Sprintf(statement, values, table))
	err := tx.SelectContext(ctx, &frames, query, append(args, attempt, stream)...)
	return frames, err
}

type outputChunkKey struct {
	frame        int
	offset, size int
}

type outputChunk struct {
	Position int
	Data     []byte
}

func planOutputChunks(frames []outputFrame, rows, bytes int, raw bool) []outputChunkKey {
	keys := make([]outputChunkKey, 0, min(rows, len(frames)))
	for i, frame := range frames {
		if frame.Offset == frame.TotalBytes {
			continue
		}
		end := frame.TotalBytes
		if raw {
			end = min(end, frame.Offset+outputChunkBytes)
		}
		for offset := frame.Offset - frame.Offset%outputChunkBytes; offset < end; offset += outputChunkBytes {
			size := min(outputChunkBytes, frame.TotalBytes-offset)
			cost := size + outputSourceRowBytes
			if len(keys) == rows || cost > bytes {
				return keys
			}
			keys = append(keys, outputChunkKey{i, offset, size})
			bytes -= cost
		}
		if end < frame.TotalBytes {
			return keys
		}
	}
	return keys
}

func loadOutputChunks(ctx context.Context, tx *sqlx.Tx, table, attempt, stream string, frames []outputFrame, keys []outputChunkKey) error {
	if len(keys) == 0 {
		return nil
	}
	values := strings.TrimSuffix(strings.Repeat("(CAST(? AS INTEGER),CAST(? AS BIGINT),CAST(? AS BIGINT)),", len(keys)), ",")
	args := make([]any, 0, 3*len(keys)+2)
	for i, key := range keys {
		args = append(args, i, frames[key.frame].Sequence, key.offset)
	}
	query := tx.Rebind(fmt.Sprintf(outputChunkBatch, values, table))
	var chunks []outputChunk
	if err := tx.SelectContext(ctx, &chunks, query, append(args, attempt, stream)...); err != nil {
		return err
	}
	if len(chunks) != len(keys) {
		return ErrConflict
	}
	// Order the small descriptors after reading so SQL never sorts the payload bytes.
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].Position < chunks[j].Position })
	for i, chunk := range chunks {
		key := keys[i]
		if chunk.Position != i || len(chunk.Data) != key.size {
			return ErrConflict
		}
		frame := &frames[key.frame]
		frame.Data = append(frame.Data, chunk.Data[max(frame.Offset-key.offset, 0):]...)
	}
	return nil
}

func outputFragment(data []byte, size, remaining int) (string, error) {
	size = min(size, len(data))
	for trim := 0; trim < utf8.UTFMax && trim < size; trim++ {
		end := size - trim
		if trim > 0 && size >= remaining {
			break
		}
		if utf8.Valid(data[:end]) {
			return string(data[:end]), nil
		}
	}
	return "", ErrConflict
}
