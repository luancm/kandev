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
	"github.com/kandev/kandev/internal/errands/metrics"
)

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
	if seq != last+1 {
		metrics.ProjectionGap()
		return ErrConflict
	}
	if r.Phase != phaseStarting && !setup {
		return ErrConflict
	}
	if err := persistOutputFrame(ctx, tx, a, seq, frame); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET cursor_seq=? WHERE id=?"), seq, a.ID)
	if err != nil || r.Intent != "" {
		return err
	}
	return recordTerminalFrame(ctx, tx, r, event.Type, seq)
}

func persistOutputFrame(ctx context.Context, tx *sqlx.Tx, a Attempt, seq int64, frame string) error {
	kind, value, err := displayFrame(frame)
	if err != nil {
		return err
	}
	const insert = "INSERT INTO errand_events(attempt_id,stream_id,sequence,frame,raw_projected) VALUES(?,?,?,?,1)"
	_, err = tx.ExecContext(ctx, tx.Rebind(insert), a.ID, a.StreamID, seq, frame)
	if err != nil {
		return err
	}
	if err := writeOutputChunks(ctx, tx, displayOutputChunks, a.ID, a.StreamID, seq, kind, value); err != nil {
		return err
	}
	return writeOutputChunks(ctx, tx, rawOutputChunks, a.ID, a.StreamID, seq, "", frame)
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
