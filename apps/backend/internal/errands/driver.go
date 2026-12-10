package errands

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
)

type WriterControl interface {
	ReadStoppedJournal(context.Context, Attempt, Boundary, uint64) (journal.ReplayPage, error)
	StopWriter(context.Context, string, string, types.WriterBoundary) (types.WriterStatus, error)
	ReleaseWriter(context.Context, string, string, types.WriterBoundary) error
}

// StopWriter uses the durable attempt to select the runtime target. Release of
// the retained handle follows successful commit and durability acknowledgment.
func (s *Store) StopWriter(ctx context.Context, a Attempt, c WriterControl) error {
	var saved StopReceipt
	var expected Boundary
	var released bool
	reason := "report"
	err := s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(_ *sqlx.Tx, r record) error {
		a = r.Attempt
		if r.Receipt != "" {
			released = r.Phase == "released"
			return json.Unmarshal([]byte(r.Receipt), &saved)
		}
		if r.Intent == "" || r.Boundary == "" {
			return ErrConflict
		}
		if r.Intent == outcomeCancelled {
			reason = "cancel"
		}
		return json.Unmarshal([]byte(r.Boundary), &expected)
	})
	if err != nil {
		return err
	}
	if released || saved.Class == "no_allocation" {
		return nil
	}
	if saved.confirmedEmpty() {
		return s.releaseStopped(ctx, a, c, saved.Boundary)
	}

	status, stopErr := c.StopWriter(ctx, a.ExecutionID, a.Token, expected)
	receipt := StopReceipt{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, Token: a.Token, Reason: reason}
	if stopErr == nil {
		receipt.acceptStatus(status, expected)
	}

	if receipt.confirmedEmpty() {
		receipt.FinalCursor, stopErr = s.projectStoppedJournal(ctx, c, a, expected)
		if stopErr != nil {
			return errors.Join(stopErr, s.failWork(ctx, a, false))
		}
	}
	if err := s.ConfirmStop(ctx, receipt); err != nil {
		return errors.Join(stopErr, err)
	}
	return s.releaseStopped(ctx, a, c, receipt.Boundary)
}

func (receipt *StopReceipt) acceptStatus(status types.WriterStatus, expected Boundary) {
	if status.Boundary != expected || !status.Stopped || status.AttemptID != receipt.AttemptID || status.ExecutionID != receipt.ExecutionID || status.AllocationToken != receipt.Token {
		return
	}
	receipt.Class = "linux_cgroup_v2"
	receipt.Boundary = status.Boundary
	receipt.PlacementClosed = status.PlacementClosed
	receipt.StartsDrained = status.StartsDrained
	receipt.Empty = status.Empty
}

func (s *Store) releaseStopped(ctx context.Context, a Attempt, c WriterControl, boundary Boundary) error {
	if err := c.ReleaseWriter(ctx, a.ExecutionID, a.Token, boundary); err != nil {
		return err
	}
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Receipt == "" {
			return ErrUnconfirmed
		}
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase='released' WHERE id=? AND phase='settled'"), a.ID)
		return err
	})
}
