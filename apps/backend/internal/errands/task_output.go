package errands

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/kandev/kandev/internal/agentctl/types/streams"
)

const (
	outputPageBytes      = 63 << 10 // Reserve space for the response envelope and cursor.
	outputChunkBytes     = 8 << 10
	outputPageRows       = 200
	outputSourceRowBytes = 40 // Sequence, size and the longest rendered event kind.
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
	window, err := readOutputWindow(ctx, tx, displayOutputChunks, r.StreamID, cursor, limit)
	if err != nil {
		return page, err
	}
	return buildTaskOutput(window, cursor.Attempt, limit)
}

func buildTaskOutput(window outputWindow, attempt string, limit int) (TaskOutput, error) {
	page := TaskOutput{Items: []OutputItem{}}
	remaining := outputPageBytes
	for _, frame := range window.frames {
		offset, err := appendTaskFrame(&page, frame, limit, &remaining)
		if err != nil {
			return page, err
		}
		if offset < frame.TotalBytes {
			page.Next = (outputCursor{attempt, frame.Sequence, offset}).encode()
			return page, nil
		}
	}
	if window.next != 0 {
		page.Next = (outputCursor{Attempt: attempt, Sequence: window.next}).encode()
	}
	return page, nil
}

func appendTaskFrame(page *TaskOutput, frame outputFrame, limit int, remaining *int) (int, error) {
	offset, data := frame.Offset, frame.Data
	for len(data) > 0 && len(page.Items) < limit {
		unread := frame.TotalBytes - offset
		if len(data) < unread && !utf8.FullRune(data) {
			break
		}
		text, err := outputFragment(data, outputChunkBytes, unread)
		if err != nil {
			return offset, err
		}
		item := OutputItem{Sequence: frame.Sequence, Offset: offset, Kind: frame.Kind, Text: text}
		encoded, err := json.Marshal(item)
		if err != nil {
			return offset, err
		}
		if len(encoded)+1 > *remaining {
			break
		}
		page.Items = append(page.Items, item)
		*remaining -= len(encoded) + 1
		offset += len(text)
		data = data[len(text):]
	}
	return offset, nil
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
