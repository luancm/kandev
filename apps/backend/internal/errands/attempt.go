package errands

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/mcp/scope"
)

const stateStopUnconfirmed = "stop_unconfirmed"
const outcomeCancelled = "cancelled"
const phaseAllocating = "allocating"
const phaseBound = "bound"
const phaseStarting = "starting"

type Boundary = types.WriterBoundary

type StopReceipt struct {
	FinalCursor                                            uint64 `json:",omitempty"`
	Class, ErrandID, AttemptID, ExecutionID, Token, Reason string
	Boundary                                               Boundary
	PlacementClosed, StartsDrained, Empty                  bool
}

type Detail struct {
	RecoveryReason string `json:"recovery_reason,omitempty"`
	WakeDisposition
	ID          string              `json:"errand_id"`
	State       string              `json:"state"`
	Phase       string              `json:"phase"`
	Brief       Brief               `json:"brief"`
	Logical     string              `json:"logical_profile,omitempty"`
	Profile     string              `json:"profile_id"`
	Model       string              `json:"model"`
	ReturnState string              `json:"return_state,omitempty"`
	ReceiptID   string              `json:"receipt_id,omitempty"`
	Report      *types.ErrandReport `json:"report,omitempty"`
	Stop        *StopReceipt        `json:"-"`
}

type record struct {
	stopChanges    *stopChanges `db:"-"`
	RecoveryReason string       `db:"recovery_reason"`
	Attempt
	Workspace   string
	Task        string
	Session     string
	State       string
	Intent      string
	Report      string
	Receipt     string
	Boundary    string
	Selection   string
	Path        string
	Incarnation string
	Brief       string
	Logical     string
	Profile     string
	Model       string
	ReturnState string
	ReceiptID   string
}

const ownedRecord = `SELECT a.id,a.errand_id,a.token,a.phase,a.environment_id,a.generation,a.execution_id,a.submission_id,a.stream_id,
 e.workspace_id AS workspace,e.task_id AS task,e.session_id AS session,e.incarnation_id AS incarnation,
 e.state,e.recovery_reason,e.intent,e.report,e.brief,COALESCE(NULLIF(e.logical_profile_id,''),e.profile_id) AS logical,e.profile_id AS profile,e.model,COALESCE(o.state,'') AS returnstate,COALESCE(o.receipt_id,'') AS receiptid,a.stop_receipt AS receipt,a.boundary,a.selection,a.workspace_path AS path
 FROM errand_attempts a JOIN errands e ON e.id=a.errand_id LEFT JOIN errand_returns o ON o.errand_id=e.id `

func (r record) detail(ctx context.Context, tx *sqlx.Tx) (Detail, error) {
	d := Detail{RecoveryReason: r.RecoveryReason, ID: r.ErrandID, State: r.State, Phase: r.Phase, Logical: r.Logical, Profile: r.Profile, Model: r.Model, ReturnState: r.ReturnState, ReceiptID: r.ReceiptID}
	if r.ReturnState == returnUnavailable {
		d.WakeDisposition = unavailableOrigin()
	}
	if r.ReturnState == "queued" {
		wakes, err := readWakeReceipts(ctx, tx, []string{r.ErrandID})
		if err != nil {
			return Detail{}, err
		}
		d.WakeDisposition = wakes[r.ErrandID]
		d.ReturnState = visibleReturn(d.ReturnState, d.WakeDisposition)
	}
	if r.Phase == "released" {
		d.Phase = "settled"
	}
	if err := json.Unmarshal([]byte(r.Brief), &d.Brief); err != nil {
		return Detail{}, err
	}
	if r.Report != "" && r.Receipt != "" {
		if err := json.Unmarshal([]byte(r.Report), &d.Report); err != nil {
			return Detail{}, err
		}
	}
	if r.Receipt != "" {
		if err := json.Unmarshal([]byte(r.Receipt), &d.Stop); err != nil {
			return Detail{}, err
		}
	}
	return d, nil
}

func (s *Store) parent(ctx context.Context, o Origin, id string, work func(*sqlx.Tx, record) error) error {
	return s.transaction(ctx, o.TaskID, func(tx *sqlx.Tx) error {
		r, err := getParentRecord(ctx, tx, o, id)
		if err != nil {
			return err
		}
		return work(tx, r)
	})
}

func getParentRecord(ctx context.Context, tx *sqlx.Tx, o Origin, id string) (record, error) {
	var r record
	err := tx.GetContext(ctx, &r, tx.Rebind(ownedRecord+` JOIN task_sessions s ON s.id=e.session_id AND s.task_id=e.task_id AND s.queue_incarnation_id=e.incarnation_id
 JOIN tasks t ON t.id=s.task_id AND t.workspace_id=e.workspace_id
 WHERE t.archived_at IS NULL AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT') AND e.id=? AND e.workspace_id=? AND e.task_id=? AND e.session_id=?`), id, o.WorkspaceID, o.TaskID, o.SessionID)
	return r, admissionError(err)
}

func (s *Store) Get(ctx context.Context, o Origin, id string) (Detail, error) {
	var d Detail
	err := s.parent(ctx, o, id, func(tx *sqlx.Tx, r record) error { var err error; d, err = r.detail(ctx, tx); return err })
	return d, err
}

func (s *Store) worker(ctx context.Context, id, attempt, execution, token string, work func(*sqlx.Tx, record) error) error {
	var task string
	err := s.pool.Reader().GetContext(ctx, &task, s.pool.Reader().Rebind(`SELECT owner_id FROM errand_attempts WHERE id=? AND execution_id=? AND token=? AND errand_id=?`), attempt, execution, token, id)
	if err != nil {
		return admissionError(err)
	}
	var changes stopChanges
	err = s.transaction(ctx, task, func(tx *sqlx.Tx) error {
		var r record
		err := tx.GetContext(ctx, &r, tx.Rebind(ownedRecord+" WHERE a.id=? AND a.execution_id=? AND a.token=? AND e.id=?"), attempt, execution, token, id)
		if err != nil {
			return err
		}
		r.stopChanges = &changes
		return work(tx, r)
	})
	if err != nil {
		return err
	}
	changes.publish()
	return s.barrier.Await(ctx)
}

func checkLaunch(ctx context.Context, tx *sqlx.Tx, r record) error {
	if r.Intent != "" || r.State != "starting" {
		return ErrConflict
	}
	var live int
	err := tx.GetContext(ctx, &live, tx.Rebind(`SELECT 1 FROM tasks t JOIN task_sessions s ON s.task_id=t.id WHERE t.id=? AND t.workspace_id=? AND t.archived_at IS NULL AND s.id=? AND s.queue_incarnation_id=? AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT')`), r.Task, r.Workspace, r.Session, r.Incarnation)
	if err != nil {
		return err
	}
	snap, err := resolveAttachment(ctx, tx, Origin{r.Workspace, r.Task, r.Session})
	if err != nil {
		return err
	}
	if snap.Environment != r.EnvironmentID || snap.Generation != r.Generation || snap.Selection != r.Selection || snap.Path != r.Path {
		return ErrConflict
	}
	return nil
}

func (s *Store) BeginAllocation(ctx context.Context, a Attempt) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Phase != "reserved" {
			return ErrConflict
		}
		if err := checkLaunch(ctx, tx, r); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase='allocating' WHERE id=?"), a.ID)
		return err
	})
}

// Bind retains the precise late allocation even if cancellation has already won.
func (s *Store) Bind(ctx context.Context, a Attempt, b Boundary) error {
	if !b.Valid() {
		return ErrUnconfirmed
	}
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		if r.Boundary == string(data) {
			return nil
		}
		if r.Phase != phaseAllocating || r.Boundary != "" {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase='bound',slice_invocation=?,service_invocation=?,boundary=? WHERE id=?"), b.SliceInvocation, b.ServiceInvocation, string(data), a.ID)
		return err
	})
}

func (s *Store) Start(ctx context.Context, a Attempt) error {
	return s.worker(ctx, a.ErrandID, a.ID, a.ExecutionID, a.Token, func(tx *sqlx.Tx, r record) error {
		if r.Phase != phaseBound {
			return ErrConflict
		}
		if err := checkLaunch(ctx, tx, r); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errand_attempts SET phase='starting' WHERE id=?"), a.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state='running' WHERE id=?"), a.ErrandID)
		return err
	})
}

func (s *Store) RecordReport(ctx context.Context, p scope.ErrandPrincipal, report types.ErrandReport) error {
	if err := report.Validate(); err != nil {
		return err
	}
	return s.worker(ctx, p.ErrandID, p.AttemptID, p.ExecutionID, p.AllocationToken, func(tx *sqlx.Tx, r record) error {
		if p.SubmissionID != r.SubmissionID {
			return ErrUnavailable
		}
		return recordReportCandidate(ctx, tx, r, report)
	})
}

func recordReportCandidate(ctx context.Context, tx *sqlx.Tx, r record, report types.ErrandReport) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if r.Report == string(data) {
		return nil
	}
	if r.Phase != phaseStarting || r.Intent != "" || (r.State != "running" && r.State != stateStopUnconfirmed) {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errands SET state='stopping',recovery_reason='',intent=?,report=? WHERE id=?"), report.Outcome, string(data), r.ErrandID)
	return err
}
