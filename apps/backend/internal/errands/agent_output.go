package errands

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/kandev/kandev/internal/agentctl/types/deliverylimits"
)

const (
	rawOutputCursorPrefix = "raw."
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
	tx, err := s.pool.Reader().BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	r, err := getParentRecord(ctx, tx, o, id)
	if err != nil {
		return page, err
	}
	page.Detail, err = r.detail(ctx, tx)
	if err != nil {
		return page, err
	}
	page.Output = []Frame{}
	if after == math.MaxInt64 {
		return page, nil
	}
	cursor, err := rawOutputCursor(r.ID, after, resume)
	if err != nil {
		return page, err
	}
	window, err := readOutputWindow(ctx, tx, rawOutputChunks, r.StreamID, cursor, limit)
	if err != nil {
		return page, err
	}
	err = appendRawOutput(&page, window, cursor.Attempt)
	return page, err
}

func rawOutputCursor(attempt string, after int64, resume string) (outputCursor, error) {
	if resume == "" {
		return outputCursor{Attempt: attempt, Sequence: after + 1}, nil
	}
	raw, ok := strings.CutPrefix(resume, rawOutputCursorPrefix)
	if !ok || raw == "" {
		return outputCursor{}, ErrConflict
	}
	cursor, err := decodeOutputCursor(raw, attempt)
	if err != nil || cursor.Offset < 1 || int64(cursor.Offset) >= deliverylimits.MaxEventBytes {
		return outputCursor{}, ErrConflict
	}
	return cursor, nil
}

func appendRawOutput(page *Page, window outputWindow, attempt string) error {
	body, err := json.Marshal(page)
	if err != nil {
		return err
	}
	budget := errandPageCap - len(body) - rawOutputCursorBytes
	if budget < rawOutputFrameBytes+6*utf8.UTFMax {
		return ErrConflict
	}
	var last int64
	for _, frame := range window.frames {
		size := min(outputChunkBytes, (budget-rawOutputFrameBytes)/6)
		if size < utf8.UTFMax || len(frame.Data) == 0 {
			page.Next = last
			return nil
		}
		text, err := outputFragment(frame.Data, size, frame.TotalBytes-frame.Offset)
		if err != nil {
			return err
		}
		out := Frame{Sequence: frame.Sequence, Offset: frame.Offset, Frame: text}
		encoded, err := json.Marshal(out)
		if err != nil {
			return err
		}
		page.Output = append(page.Output, out)
		budget -= len(encoded) + 1
		if end := frame.Offset + len(text); end < frame.TotalBytes {
			page.NextChunkCursor = rawOutputCursorPrefix + (outputCursor{attempt, frame.Sequence, end}).encode()
			return nil
		}
		last = frame.Sequence
	}
	if window.next != 0 {
		page.Next = last
	}
	return nil
}
