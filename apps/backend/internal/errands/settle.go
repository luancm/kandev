package errands

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
)

func (s *Store) Cancel(ctx context.Context, o Origin, id string) (Detail, error) {
	var d Detail
	err := s.parent(ctx, o, id, func(tx *sqlx.Tx, r record) error {
		if err := cancelAttempt(ctx, tx, &r); err != nil {
			return err
		}
		var err error
		d, err = r.detail()
		return err
	})
	if err == nil {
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
	report := types.ErrandReport{Outcome: "cancelled", Summary: "Cancelled. Partial edits may remain in the checkout."}
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	r.Intent, r.Report, r.State = "cancelled", string(body), "stopping"
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=?,intent=?,report=? WHERE id=?"), r.State, r.Intent, r.Report, r.ErrandID)
	if err != nil || r.Phase != "reserved" {
		return err
	}
	proof := StopReceipt{Class: "no_allocation", ErrandID: r.ErrandID, AttemptID: r.ID, ExecutionID: r.ExecutionID, Token: r.Token, Reason: "cancel", PlacementClosed: true, StartsDrained: true}
	return settle(ctx, tx, r, proof)
}

func settle(ctx context.Context, tx *sqlx.Tx, r *record, receipt StopReceipt) error {
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	r.State = r.Intent
	r.Receipt = string(body)
	r.Phase = "settled"
	r.ReturnState = "pending"
	if _, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase=?,stop_receipt=?,attached_environment=NULL WHERE id=?"), r.Phase, r.Receipt, r.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state=? WHERE id=?"), r.State, r.ErrandID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO errand_returns(errand_id,input_id,message_id,occurrence_key,payload,digest) VALUES(?,?,?,?,?,?)`), r.ErrandID, uuid.NewString(), uuid.NewString(), "errand:"+r.ErrandID+":result:v1", r.Report, digest(r.Report))
	return err
}

func (p StopReceipt) confirmedEmpty() bool {
	return p.Class == "linux_cgroup_v2" && p.PlacementClosed && p.StartsDrained && p.Empty && p.Boundary.valid()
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
		if r.Intent == "cancelled" {
			reason = "cancel"
		}
		if !p.confirmedEmpty() || p.Reason != reason || r.Boundary != string(boundary) {
			uncertain = true
			_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state='stop_unconfirmed' WHERE id=?"), r.ErrandID)
			return err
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

func (s *Store) RecordFrame(ctx context.Context, a Attempt, seq int64, frame string) error {
	if seq < 1 || len(frame) > 65536 {
		return ErrConflict
	}
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.StreamID != a.StreamID || r.SubmissionID != a.SubmissionID || r.Generation != a.Generation || r.EnvironmentID != a.EnvironmentID {
			return ErrUnavailable
		}
		var last int64
		if err := tx.GetContext(ctx, &last, tx.Rebind("SELECT cursor_seq FROM errand_attempts WHERE id=?"), a.ID); err != nil {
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
		if seq != last+1 || r.Phase != "starting" {
			return ErrConflict
		}
		_, err := tx.ExecContext(ctx, tx.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)"), a.ID, a.StreamID, seq, frame)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET cursor_seq=? WHERE id=?"), seq, a.ID)
		return err
	})
}
