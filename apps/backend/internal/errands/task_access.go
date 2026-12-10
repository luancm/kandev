package errands

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/db/dialect"
)

// TaskScope comes from the user's authorized task snapshot. Agent tools use Origin.
type TaskScope struct {
	WorkspaceID string
	TaskID      string
}

const taskRecordScope = ` JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id
 JOIN workspaces w ON w.id=t.workspace_id
 WHERE e.task_id=? AND e.workspace_id=?`

func getTaskRecord(ctx context.Context, tx *sqlx.Tx, scope TaskScope, id string) (record, error) {
	var r record
	err := tx.GetContext(ctx, &r, tx.Rebind(ownedRecord+taskRecordScope+" AND e.id=?"), scope.TaskID, scope.WorkspaceID, id)
	return r, admissionError(err)
}

func (s *Store) ReadTask(ctx context.Context, scope TaskScope, id string) (Detail, error) {
	tx, err := s.pool.Reader().BeginTxx(ctx, nil)
	if err != nil {
		return Detail{}, err
	}
	defer func() { _ = tx.Rollback() }()
	r, err := getTaskRecord(ctx, tx, scope, id)
	if err != nil {
		return Detail{}, err
	}
	return r.detail(ctx, tx)
}

func (s *Store) CancelTask(ctx context.Context, scope TaskScope, id string) (Detail, error) {
	return s.cancel(ctx, func(work func(*sqlx.Tx, record) error) error {
		return s.transaction(ctx, scope.TaskID, func(tx *sqlx.Tx) error {
			r, err := getTaskRecord(ctx, tx, scope, id)
			if err != nil {
				return err
			}
			return work(tx, r)
		})
	})
}

// Summary holds the small fields needed while an entry is visible.
type Summary struct {
	RecoveryReason string `db:"recovery_reason" json:"recovery_reason,omitempty"`
	WakeDisposition
	ID          string `db:"id" json:"errand_id"`
	Profile     string `db:"profile_id" json:"profile_id"`
	Model       string `db:"model" json:"model"`
	State       string `db:"state" json:"state"`
	ReturnState string `db:"return_state" json:"return_state,omitempty"`
	Report      string `db:"report_summary" json:"report_summary,omitempty"`
}

const maxSummaries = 20

func (s *Store) ReadTaskSummaries(ctx context.Context, scope TaskScope, ids []string) ([]Summary, error) {
	out := make([]Summary, 0, len(ids))
	if len(ids) == 0 || len(ids) > maxSummaries {
		return out, ErrConflict
	}
	db := s.pool.Reader()
	reportSummary := "json_extract(e.report, '$.summary')"
	if dialect.IsPostgres(db.DriverName()) {
		reportSummary = "(CAST(e.report AS jsonb)->>'summary')"
	}
	query, args, err := sqlx.In(`SELECT e.id,e.profile_id,e.model,e.state,e.recovery_reason,COALESCE(o.state,'') AS return_state,
	 CASE WHEN a.stop_receipt<>'' AND e.report<>'' THEN COALESCE(substr(`+reportSummary+`,1,320),'') ELSE '' END AS report_summary
	 FROM errands e JOIN errand_attempts a ON a.errand_id=e.id LEFT JOIN errand_returns o ON o.errand_id=e.id `+
		taskRecordScope+" AND e.id IN (?)", scope.TaskID, scope.WorkspaceID, ids)
	if err != nil {
		return nil, err
	}
	err = db.SelectContext(ctx, &out, db.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	var queued []string
	for i, row := range out {
		if row.ReturnState == returnUnavailable {
			out[i].WakeDisposition = unavailableOrigin()
		}
		if row.ReturnState == "queued" {
			queued = append(queued, row.ID)
		}
	}
	if len(queued) == 0 {
		return out, nil
	}
	wakes, err := readWakeReceipts(ctx, db, queued)
	if err != nil {
		return nil, err
	}
	for i := range out {
		wake, ok := wakes[out[i].ID]
		if !ok {
			continue
		}
		out[i].WakeDisposition = wake
		out[i].ReturnState = visibleReturn(out[i].ReturnState, out[i].WakeDisposition)
	}
	return out, nil
}
