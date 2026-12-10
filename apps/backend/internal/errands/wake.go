package errands

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
)

// WakeDisposition separates provider acceptance from durable FIFO admission.
type WakeDisposition struct {
	State  string `json:"wake_state,omitempty" db:"wake_state"`
	Reason string `json:"wake_reason,omitempty" db:"wake_reason"`
}

type wakeRecord struct {
	ID string
	WakeDisposition
}

func readWakeReceipts(ctx context.Context, db sqlx.ExtContext, ids []string) (map[string]WakeDisposition, error) {
	const wakeAccepted = messagequeue.ErrandWakeAccepted
	query, args, err := sqlx.In(`SELECT e.id,
 CASE WHEN `+wakeAccepted+` THEN 'accepted'
 WHEN r.state='uncertain' THEN 'uncertain' WHEN r.state='cancelled' OR s.id IS NULL THEN 'unavailable'
 WHEN q.id IS NULL THEN 'uncertain' ELSE 'queued' END AS wake_state,
 CASE WHEN `+wakeAccepted+` THEN '' WHEN r.state IN ('uncertain','cancelled') THEN r.outcome
 WHEN s.id IS NULL THEN 'origin_unavailable' WHEN q.id IS NULL THEN 'wake_evidence_missing' ELSE '' END AS wake_reason
 FROM errands e JOIN errand_returns o ON o.errand_id=e.id
 JOIN managed_input_receipts r ON `+messagequeue.ErrandReceiptIdentity+`
 LEFT JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id AND t.archived_at IS NULL
 LEFT JOIN task_sessions s ON s.id=e.session_id AND s.task_id=t.id AND s.queue_incarnation_id=e.incarnation_id AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT','STARTING')
 LEFT JOIN queued_messages q ON q.id=r.input_id AND q.task_id=e.task_id AND q.session_id=e.session_id
 WHERE e.id IN (?)`, ids)
	if err != nil {
		return nil, err
	}
	var rows []wakeRecord
	if err := sqlx.SelectContext(ctx, db, &rows, db.Rebind(query), args...); err != nil {
		return nil, err
	}
	result := make(map[string]WakeDisposition, len(rows))
	for _, r := range rows {
		result[r.ID] = r.WakeDisposition
	}
	return result, nil
}

func visibleReturn(state string, w WakeDisposition) string {
	if w.State == returnUnavailable {
		return w.State
	}
	return state
}

const returnUnavailable = "unavailable"

func unavailableOrigin() WakeDisposition {
	return WakeDisposition{State: returnUnavailable, Reason: "origin_unavailable"}
}
