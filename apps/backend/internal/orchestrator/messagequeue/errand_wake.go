package messagequeue

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/task/repository/turnsql"
)

// The queue rechecks the immutable origin and its current input authority at
// reservation and again at the external-dispatch marker.
func errandWakeReady(ctx context.Context, tx *sqlx.Tx, msg *QueuedMessage, identity *QueueSessionIdentity, dispatch bool) (bool, error) {
	if !msg.IsErrandReturn() {
		return true, nil
	}
	if identity == nil {
		return false, nil
	}
	var eligible int
	err := tx.GetContext(ctx, &eligible, tx.Rebind(`SELECT count(*) FROM errand_returns o JOIN errands e ON e.id=o.errand_id
 JOIN task_sessions s ON s.id=e.session_id AND s.task_id=e.task_id AND s.queue_incarnation_id=e.incarnation_id
 JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id AND t.archived_at IS NULL
 WHERE o.state='queued' AND o.receipt_id=? AND e.task_id=? AND e.session_id=? AND e.incarnation_id=?
 AND (s.state IN ('IDLE','WAITING_FOR_INPUT') OR (? AND s.state='RUNNING'))
 AND NOT EXISTS(SELECT 1 FROM pending_moves m WHERE m.session_id=s.id)`), msg.ID, identity.TaskID, identity.SessionID, identity.SessionIncarnationID, dispatch)
	if err != nil || eligible != 1 {
		return false, err
	}
	var pending int
	err = tx.GetContext(ctx, &pending, tx.Rebind("SELECT count(*) FROM ("+turnsql.PendingActionsBySession(tx.DriverName(), []string{"?"})+") pending_actions"), identity.SessionID)
	return pending == 0, err
}
