package errands

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
)

func (s *Store) Cancel(ctx context.Context, o Origin, id string) (Detail, error) {
	return s.cancel(ctx, func(work func(*sqlx.Tx, record) error) error {
		return s.parent(ctx, o, id, work)
	})
}

func (s *Store) cancel(ctx context.Context, access func(func(*sqlx.Tx, record) error) error) (Detail, error) {
	var d Detail
	var changes stopChanges
	err := access(func(tx *sqlx.Tx, r record) error {
		r.stopChanges = &changes
		if err := cancelAttempt(ctx, tx, &r); err != nil {
			return err
		}
		var err error
		d, err = r.detail(ctx, tx)
		return err
	})
	if err == nil {
		changes.publish()
		err = s.barrier.Await(ctx)
		if err == nil && d.Stop != nil {
			s.signalReturn()
		}
	}
	return d, err
}

func cancelAttempt(ctx context.Context, tx *sqlx.Tx, r *record) error {
	if r.Intent != "" {
		return nil
	}
	report := types.ErrandReport{Outcome: outcomeCancelled, Summary: "Cancelled. Partial edits may remain in the checkout."}
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	r.Intent, r.Report, r.State = outcomeCancelled, string(body), "stopping"
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,intent=?,report=? WHERE id=?"), r.State, r.Intent, r.Report, r.ErrandID)
	if err != nil || r.Phase != "reserved" {
		return err
	}
	return settleUnallocated(ctx, tx, r, "cancel")
}

func (s *Store) finishUnallocated(ctx context.Context, a Attempt) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Phase != phaseAllocating || r.Boundary != "" {
			return ErrConflict
		}
		if r.Intent == outcomeCancelled {
			return settleUnallocated(ctx, tx, &r, "cancel")
		}
		if r.Intent != "" {
			return ErrConflict
		}
		report, err := json.Marshal(types.ErrandReport{Outcome: "failed", Summary: "The worker could not start."})
		if err != nil {
			return err
		}
		r.Intent, r.Report = "failed", string(report)
		if _, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET intent=?,report=? WHERE id=?"), r.Intent, r.Report, r.ErrandID); err != nil {
			return err
		}
		return settleUnallocated(ctx, tx, &r, "launch")
	})
}

func settleUnallocated(ctx context.Context, tx *sqlx.Tx, r *record, reason string) error {
	proof := StopReceipt{Class: "no_allocation", ErrandID: r.ErrandID, AttemptID: r.ID, ExecutionID: r.ExecutionID, Token: r.Token, Reason: reason, PlacementClosed: true, StartsDrained: true}
	return settle(ctx, tx, r, proof)
}

func settle(ctx context.Context, tx *sqlx.Tx, r *record, receipt StopReceipt) error {
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	r.RecoveryReason = ""
	r.State = r.Intent
	r.Receipt = string(body)
	r.Phase = "settled"
	r.ReturnState = "pending"
	r.stopChanges.proof++
	if _, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase=?,stop_receipt=?,attached_environment=NULL WHERE id=?"), r.Phase, r.Receipt, r.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,recovery_reason='' WHERE id=?"), r.State, r.ErrandID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO errand_returns(errand_id,input_id,message_id,occurrence_key,payload,digest) VALUES(?,?,?,?,?,?)`), r.ErrandID, uuid.NewString(), uuid.NewString(), "errand:"+r.ErrandID+":result:v1", r.Report, digest(r.Report))
	return err
}

func (p StopReceipt) confirmedEmpty() bool {
	return p.Class == "linux_cgroup_v2" && p.PlacementClosed && p.StartsDrained && p.Empty && p.Boundary.Valid()
}

// ConfirmStop accepts evidence only from the internal runtime owner. A worker
// report cannot settle an attempt or release its attachment.
func (s *Store) ConfirmStop(ctx context.Context, p StopReceipt) error {
	var uncertain bool
	err := s.worker(ctx, p.ErrandID, p.AttemptID, p.ExecutionID, p.Token, func(tx *sqlx.Tx, r record) error {
		body, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if r.Receipt != "" {
			if r.Receipt == string(body) {
				return nil
			}
			return ErrUnconfirmed
		}
		if r.Intent == "" {
			return ErrConflict
		}
		boundary, err := json.Marshal(p.Boundary)
		if err != nil {
			return err
		}
		reason := "report"
		if r.Intent == outcomeCancelled {
			reason = "cancel"
		}
		if !p.confirmedEmpty() || p.Reason != reason || r.Boundary != string(boundary) {
			uncertain = true
			r.stopChanges.transition(r.State, stateStopUnconfirmed)
			_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state='stop_unconfirmed',recovery_reason='writer_stop_unverified' WHERE id=?"), r.ErrandID)
			return err
		}
		var projected uint64
		if err := tx.GetContext(ctx, &projected, tx.Rebind("SELECT cursor_seq FROM errand_attempts WHERE id=?"), r.ID); err != nil {
			return err
		}
		if projected != p.FinalCursor {
			return ErrUnconfirmed
		}
		return settle(ctx, tx, &r, p)
	})
	if err != nil {
		return err
	}
	if uncertain {
		return ErrUnconfirmed
	}
	s.signalReturn()
	return nil
}
