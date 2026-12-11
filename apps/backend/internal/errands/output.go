package errands

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/agentctl/types/deliverylimits"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
)

type Frame struct {
	Sequence int64  `json:"sequence"`
	Frame    string `json:"frame"`
}

type Page struct {
	Detail
	Output []Frame `json:"output"`
	Next   int64   `json:"next_cursor,omitempty"`
}

func (s *Store) Read(ctx context.Context, o Origin, id string, after int64, limit int) (Page, error) {
	var p Page
	if limit == 0 {
		limit = 20
	}
	if after < 0 || limit < 1 || limit > 50 {
		return p, ErrConflict
	}
	err := s.parent(ctx, o, id, func(tx *sqlx.Tx, r record) error {
		var err error
		p.Detail, err = r.detail(ctx, tx)
		if err != nil {
			return err
		}
		p.Output = []Frame{}
		if err = tx.SelectContext(ctx, &p.Output, tx.Rebind("SELECT sequence,frame FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>? ORDER BY sequence LIMIT ?"), r.ID, r.StreamID, after, limit+1); err != nil {
			return err
		}
		if len(p.Output) > limit {
			p.Output = p.Output[:limit]
			p.Next = p.Output[limit-1].Sequence
		}
		return nil
	})
	return p, err
}

func (s *Store) RecordFrame(ctx context.Context, a Attempt, event streams.AgentEvent) error {
	if event.DeliverySequence == 0 || event.DeliverySequence > math.MaxInt64 || event.DeliveryStreamID != a.StreamID || (event.DeliverySubmissionID != a.SubmissionID && !attemptSetupFrame(event)) {
		return ErrConflict
	}
	seq := int64(event.DeliverySequence)
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	frame := string(data)
	if int64(len(frame)) > deliverylimits.MaxEventBytes {
		return ErrConflict
	}
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		return appendOwnedFrame(ctx, tx, r, a, seq, frame, event)
	})
}

func appendOwnedFrame(ctx context.Context, tx *sqlx.Tx, r record, a Attempt, seq int64, frame string, event streams.AgentEvent) error {
	last, err := ownedFrameCursor(ctx, tx, r, a)
	if err != nil {
		return err
	}
	if seq <= last {
		var prior string
		if err := tx.GetContext(ctx, &prior, tx.Rebind("SELECT frame FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence=?"), a.ID, a.StreamID, seq); err != nil {
			return err
		}
		if prior != frame {
			return ErrConflict
		}
		return nil
	}
	setup := attemptSetupFrame(event) && (r.Phase == phaseAllocating || r.Phase == phaseBound)
	if seq != last+1 || (r.Phase != phaseStarting && !setup) {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)"), a.ID, a.StreamID, seq, frame)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET cursor_seq=? WHERE id=?"), seq, a.ID)
	if err != nil || r.Intent != "" {
		return err
	}
	return recordTerminalFrame(ctx, tx, r, event.Type, seq)
}

func recordTerminalFrame(ctx context.Context, tx *sqlx.Tx, r record, kind string, seq int64) error {
	switch kind {
	case streams.EventTypePermissionRequest:
		return recordReportCandidate(ctx, tx, r, types.ErrandReport{
			Outcome: "blocked", Summary: "The worker requested permission.",
			Evidence:       []string{fmt.Sprintf("See output frame %d for the permission request.", seq)},
			DecisionNeeded: "Review the requested action before starting another errand.",
		})
	case streams.EventTypeComplete, streams.EventTypeError:
		return recordReportCandidate(ctx, tx, r, types.ErrandReport{
			Outcome: "failed", Summary: "The worker ended its prompt without submitting a report.",
			Evidence: []string{fmt.Sprintf("See terminal output frame %d.", seq)},
		})
	}
	return nil
}

func ownedFrameCursor(ctx context.Context, tx *sqlx.Tx, r record, a Attempt) (int64, error) {
	if r.StreamID != a.StreamID || r.SubmissionID != a.SubmissionID || r.Generation != a.Generation || r.EnvironmentID != a.EnvironmentID {
		return 0, ErrUnavailable
	}
	var last int64
	err := tx.GetContext(ctx, &last, tx.Rebind("SELECT cursor_seq FROM errand_attempts WHERE id=?"), a.ID)
	return last, err
}

// FrameCursor verifies attempt ownership and waits for durability before reconnect can release journal data.
func (s *Store) FrameCursor(ctx context.Context, a Attempt) (uint64, error) {
	var cursor int64
	err := s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		var err error
		cursor, err = ownedFrameCursor(ctx, tx, r, a)
		return err
	})
	if err != nil {
		return 0, err
	}
	return uint64(cursor), nil
}

// Session setup is journaled before ACP has a prompt submission. Only these
// control frames may use the attempt identity without a submission identity.
func attemptSetupFrame(event streams.AgentEvent) bool {
	if event.DeliverySubmissionID != "" || event.PromptGeneration != 0 {
		return false
	}
	switch event.Type {
	case streams.EventTypeMCPAttachment, streams.EventTypeSessionStatus, streams.EventTypeSessionMode, streams.EventTypeSessionModels, streams.EventTypeAgentCapabilities, streams.EventTypeAvailableCommands, streams.EventTypeContextWindow, streams.EventTypeSessionInfo:
		return true
	}
	return false
}
