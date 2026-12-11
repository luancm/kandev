package errands

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/agentctl/types/streams"
)

const (
	outputPageBytes  = 63 << 10 // Reserve space for the response envelope and cursor.
	outputChunkBytes = 8 << 10
	outputPageRows   = 200
)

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
	tx, err := s.pool.Reader().BeginTxx(ctx, nil)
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
	rows, err := tx.QueryxContext(ctx, tx.Rebind("SELECT sequence,frame FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>=? ORDER BY sequence LIMIT ?"), r.ID, r.StreamID, cursor.Sequence, outputPageRows+1)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	return buildTaskOutput(rows, cursor, limit)
}

func buildTaskOutput(rows *sqlx.Rows, cursor outputCursor, limit int) (TaskOutput, error) {
	page := TaskOutput{Items: []OutputItem{}}
	budget := outputPageBytes
	for i := 0; rows.Next(); i++ {
		var frame Frame
		if err := rows.StructScan(&frame); err != nil {
			return page, err
		}
		offset := 0
		if frame.Sequence == cursor.Sequence {
			offset = cursor.Offset
		}
		if i == outputPageRows {
			page.Next = (outputCursor{cursor.Attempt, frame.Sequence, offset}).encode()
			return page, nil
		}
		nextOffset, err := appendOutputFrame(&page, frame, offset, limit, &budget)
		if err != nil {
			return page, err
		}
		if nextOffset >= 0 {
			page.Next = (outputCursor{cursor.Attempt, frame.Sequence, nextOffset}).encode()
			return page, nil
		}
	}
	return page, rows.Err()
}

func appendOutputFrame(page *TaskOutput, frame Frame, offset, limit int, budget *int) (int, error) {
	kind, value, err := displayFrame(frame.Frame)
	if err != nil {
		return -1, err
	}
	if offset > len(value) || (offset < len(value) && !utf8.RuneStart(value[offset])) {
		return -1, ErrConflict
	}
	for offset < len(value) {
		end := min(offset+outputChunkBytes, len(value))
		for end < len(value) && !utf8.RuneStart(value[end]) {
			end--
		}
		item := OutputItem{frame.Sequence, offset, kind, value[offset:end]}
		encoded, err := json.Marshal(item)
		if err != nil {
			return -1, err
		}
		if len(page.Items) == limit || len(encoded)+1 > *budget {
			return offset, nil
		}
		page.Items = append(page.Items, item)
		*budget -= len(encoded) + 1
		offset = end
	}
	return -1, nil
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
