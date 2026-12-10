package errands

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/agentctl/types/streams"
)

const (
	outputPageBytes      = 63 << 10 // Reserve space for the response envelope and cursor.
	outputChunkBytes     = 8 << 10
	outputPageRows       = 200
	outputSourceRowBytes = 32 // Size column and the longest rendered event kind.
)

const outputSequenceKeys = "SELECT sequence FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>=? ORDER BY sequence LIMIT ?"
const taskDisplayChunk = "SELECT kind, total_bytes, substr(data,?,?) AS text FROM errand_display_chunks WHERE attempt_id=? AND stream_id=? AND sequence=? AND byte_offset=?"

type OutputItem struct {
	Sequence int64  `json:"sequence"`
	Offset   int    `json:"offset"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
}

type TaskOutput struct {
	Items []OutputItem `json:"items"`
	Next  string       `json:"next_cursor,omitempty"`
}

type outputCursor struct {
	Attempt  string `json:"a"`
	Sequence int64  `json:"s"`
	Offset   int    `json:"o"`
}

func decodeOutputCursor(raw, attempt string) (outputCursor, error) {
	c := outputCursor{Attempt: attempt, Sequence: 1}
	if raw == "" {
		return c, nil
	}
	if len(raw) > 256 {
		return c, ErrConflict
	}
	body, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(body, &c) != nil || c.Attempt != attempt || c.Sequence < 1 || c.Offset < 0 {
		return c, ErrConflict
	}
	return c, nil
}

func (c outputCursor) encode() string {
	body, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(body)
}

func (s *Store) ReadTaskOutput(ctx context.Context, scope TaskScope, id, after string, limit int) (TaskOutput, error) {
	page := TaskOutput{Items: []OutputItem{}}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > outputPageRows {
		return page, ErrConflict
	}
	tx, err := s.pool.Reader().BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	r, err := getTaskRecord(ctx, tx, scope, id)
	if err != nil {
		return page, err
	}
	cursor, err := decodeOutputCursor(after, r.ID)
	if err != nil {
		return page, err
	}
	var sequences []int64
	if err := tx.SelectContext(ctx, &sequences, tx.Rebind(outputSequenceKeys), r.ID, r.StreamID, cursor.Sequence, limit+1); err != nil {
		return page, err
	}
	if cursor.Offset > 0 && (len(sequences) == 0 || sequences[0] != cursor.Sequence) {
		return page, ErrConflict
	}
	return buildTaskOutput(ctx, tx, r.StreamID, sequences, cursor, limit)
}

type outputBudget struct {
	source, encoded int
}

func buildTaskOutput(ctx context.Context, tx *sqlx.Tx, stream string, sequences []int64, cursor outputCursor, limit int) (TaskOutput, error) {
	page := TaskOutput{Items: []OutputItem{}}
	budget := outputBudget{source: errandPageCap - len(sequences)*8, encoded: outputPageBytes}
	for i, sequence := range sequences {
		offset := 0
		if sequence == cursor.Sequence {
			offset = cursor.Offset
		}
		if i == limit {
			page.Next = (outputCursor{cursor.Attempt, sequence, offset}).encode()
			return page, nil
		}
		pos := outputCursor{cursor.Attempt, sequence, offset}
		next, err := appendTaskDisplay(ctx, tx, stream, pos, &page, limit, &budget)
		if err != nil {
			return page, err
		}
		if next >= 0 {
			pos.Offset = next
			page.Next = pos.encode()
			return page, nil
		}
	}
	return page, nil
}

func appendTaskDisplay(ctx context.Context, tx *sqlx.Tx, stream string, pos outputCursor, page *TaskOutput, limit int, budget *outputBudget) (int, error) {
	for len(page.Items) < limit {
		size := min(outputChunkBytes, budget.source-2*outputSourceRowBytes-1)
		if size < utf8.UTFMax {
			break
		}
		item, more, err := readTaskDisplayChunk(ctx, tx, stream, pos, size, budget)
		if err != nil {
			return -1, err
		}
		if item.Text == "" {
			return -1, nil
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			return -1, err
		}
		if len(encoded)+1 > budget.encoded {
			break
		}
		page.Items = append(page.Items, item)
		budget.encoded -= len(encoded) + 1
		if !more {
			return -1, nil
		}
		pos.Offset += len(item.Text)
	}
	return pos.Offset, nil
}

func readTaskDisplayChunk(ctx context.Context, tx *sqlx.Tx, stream string, pos outputCursor, size int, budget *outputBudget) (OutputItem, bool, error) {
	item := OutputItem{Sequence: pos.Sequence, Offset: pos.Offset}
	if pos.Offset >= math.MaxInt32 {
		return item, false, ErrConflict
	}
	first, err := selectDisplayChunk(ctx, tx, stream, pos, size+1, budget)
	if errors.Is(err, sql.ErrNoRows) && pos.Offset == 0 {
		return item, false, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return item, false, ErrConflict
	}
	if err != nil {
		return item, false, err
	}
	if pos.Offset > first.TotalBytes {
		return item, false, ErrConflict
	}
	data := first.Text
	if remaining := min(size+1, first.TotalBytes-pos.Offset) - len(data); remaining > 0 {
		pos.Offset += len(data)
		next, err := selectDisplayChunk(ctx, tx, stream, pos, remaining, budget)
		if err != nil {
			return item, false, err
		}
		data = append(data, next.Text...)
	}
	more := len(data) > size
	if more {
		for size > 0 && !utf8.RuneStart(data[size]) {
			size--
		}
		data = data[:size]
	}
	if !utf8.Valid(data) {
		return item, false, ErrConflict
	}
	item.Kind, item.Text = first.Kind, string(data)
	return item, more, nil
}

type displayChunk struct {
	Kind       string
	TotalBytes int `db:"total_bytes"`
	Text       []byte
}

func selectDisplayChunk(ctx context.Context, tx *sqlx.Tx, stream string, pos outputCursor, limit int, budget *outputBudget) (displayChunk, error) {
	var chunk displayChunk
	relative := pos.Offset % outputChunkBytes
	err := tx.GetContext(ctx, &chunk, tx.Rebind(taskDisplayChunk), relative+1, limit, pos.Attempt, stream, pos.Sequence, pos.Offset-relative)
	if len(chunk.Text) > limit || len(chunk.Kind)+8 > outputSourceRowBytes {
		return chunk, fmt.Errorf("errand display source exceeded the %d-byte chunk bound", limit)
	}
	budget.source -= len(chunk.Text) + outputSourceRowBytes
	return chunk, err
}

func displayFrame(raw string) (string, string, error) {
	var frame streams.AgentEvent
	if err := json.Unmarshal([]byte(raw), &frame); err != nil {
		return "", "", fmt.Errorf("decode errand output: %w", err)
	}
	switch frame.Type {
	case streams.EventTypeMessageChunk, streams.EventTypeError:
		return frame.Type, frame.Text, nil
	case streams.EventTypePermissionRequest:
		if frame.PermissionTitle != "" {
			return frame.Type, frame.PermissionTitle, nil
		}
		return frame.Type, frame.ActionType, nil
	case streams.EventTypeToolCall, streams.EventTypeToolUpdate:
		var b strings.Builder
		b.WriteString(frame.ToolTitle)
		if frame.ToolTitle == "" {
			b.WriteString(frame.ToolName)
		}
		if frame.ToolStatus != "" {
			fmt.Fprintf(&b, " (%s)", frame.ToolStatus)
		}
		for _, content := range frame.ToolCallContents {
			if content.Content != nil && content.Content.Text != "" {
				fmt.Fprintln(&b)
				b.WriteString(content.Content.Text)
			}
		}
		if frame.NormalizedPayload != nil {
			raw, err := json.MarshalIndent(frame.NormalizedPayload, "", "  ")
			if err != nil {
				return "", "", err
			}
			fmt.Fprintf(&b, "\n%s", raw)
		}
		return frame.Type, b.String(), nil
	}
	return "", "", nil
}
