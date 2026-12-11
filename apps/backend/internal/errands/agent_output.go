package errands

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types/deliverylimits"
	"github.com/kandev/kandev/internal/db/dialect"
)

const (
	rawOutputCursorPrefix = "raw."
	rawOutputChunkBytes   = 8 << 10
	rawOutputFrameBytes   = 128
	rawOutputCursorBytes  = 256
	errandPageCap         = 64 << 10
)

type Frame struct {
	Sequence int64  `json:"sequence"`
	Frame    string `json:"frame"`
	Offset   int    `json:"offset,omitempty" db:"-"`
}

type Page struct {
	Detail
	Output          []Frame `json:"output"`
	Next            int64   `json:"next_cursor,omitempty"`
	NextChunkCursor string  `json:"next_chunk_cursor,omitempty"`
}

func (s *Store) Read(ctx context.Context, o Origin, id string, after int64, limit int) (Page, error) {
	return s.ReadPosition(ctx, o, id, after, "", limit)
}

func (s *Store) ReadPosition(ctx context.Context, o Origin, id string, after int64, resume string, limit int) (Page, error) {
	var page Page
	if limit == 0 {
		limit = 50
	}
	if after < 0 || limit < 1 || limit > outputPageRows || (resume != "" && after != 0) {
		return page, ErrConflict
	}
	err := s.parent(ctx, o, id, func(tx *sqlx.Tx, r record) error {
		detail, err := r.detail(ctx, tx)
		if err != nil {
			return err
		}
		page.Detail = detail
		page.Output = []Frame{}
		if after == math.MaxInt64 {
			return nil
		}
		cursor := outputCursor{Attempt: r.ID, Sequence: after + 1}
		if resume != "" {
			raw, ok := strings.CutPrefix(resume, rawOutputCursorPrefix)
			if !ok || raw == "" {
				return ErrConflict
			}
			cursor, err = decodeOutputCursor(raw, r.ID)
			if err != nil || cursor.Offset < 1 || int64(cursor.Offset) >= deliverylimits.MaxEventBytes {
				return ErrConflict
			}
		}
		return appendRawOutput(ctx, tx, r.StreamID, &page, cursor, limit)
	})
	return page, err
}

func appendRawOutput(ctx context.Context, tx *sqlx.Tx, stream string, page *Page, c outputCursor, limit int) error {
	var sequences []int64
	// Lookahead fetches only keys. A chunk is read only after reserving its
	// maximum encoded size in the remaining response budget.
	const keys = "SELECT sequence FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>=? ORDER BY sequence LIMIT ?"
	if err := tx.SelectContext(ctx, &sequences, tx.Rebind(keys), c.Attempt, stream, c.Sequence, limit+1); err != nil {
		return err
	}
	if c.Offset > 0 && (len(sequences) == 0 || sequences[0] != c.Sequence) {
		return ErrConflict
	}
	body, err := json.Marshal(page)
	if err != nil {
		return err
	}
	budget := errandPageCap - len(body) - rawOutputCursorBytes
	if budget < rawOutputFrameBytes+6*utf8.UTFMax {
		return ErrConflict
	}
	for i, seq := range sequences {
		size := min(rawOutputChunkBytes, (budget-rawOutputFrameBytes)/6)
		if i == limit || size < utf8.UTFMax {
			page.Next = page.Output[len(page.Output)-1].Sequence
			return nil
		}
		offset := 0
		if seq == c.Sequence {
			offset = c.Offset
		}
		frame, more, err := readRawOutputChunk(ctx, tx, c.Attempt, stream, seq, offset, size)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(frame)
		if err != nil {
			return err
		}
		page.Output = append(page.Output, frame)
		budget -= len(encoded) + 1
		if more {
			page.NextChunkCursor = rawOutputCursorPrefix + (outputCursor{c.Attempt, seq, offset + len(frame.Frame)}).encode()
			return nil
		}
	}
	return nil
}

func readRawOutputChunk(ctx context.Context, tx *sqlx.Tx, attempt, stream string, sequence int64, offset, size int) (Frame, bool, error) {
	frame := Frame{Sequence: sequence, Offset: offset}
	value := "CAST(frame AS BLOB)"
	if dialect.IsPostgres(tx.DriverName()) {
		value = "convert_to(frame,'UTF8')"
	}
	query := "SELECT substr(" + value + ",?,?) FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence=?"
	var data []byte
	err := tx.GetContext(ctx, &data, tx.Rebind(query), offset+1, size+1, attempt, stream, sequence)
	if err != nil {
		return frame, false, err
	}
	more := len(data) > size
	if more {
		for size > 0 && !utf8.RuneStart(data[size]) {
			size--
		}
		data = data[:size]
	}
	if len(data) == 0 || !utf8.Valid(data) {
		return frame, false, ErrConflict
	}
	frame.Frame = string(data)
	return frame, more, nil
}
