package errands

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"
)

type OriginSummary struct {
	Summary
	Name string `db:"name" json:"name"`
}

type ListPage struct {
	Errands []OriginSummary `json:"errands"`
	Next    string          `json:"next_cursor,omitempty"`
}

const listScope = "e.session_id=? AND e.incarnation_id=? AND e.task_id=? AND e.workspace_id=?"

func (s *Store) List(ctx context.Context, o Origin, cursor string, limit int) (ListPage, error) {
	page := ListPage{Errands: []OriginSummary{}}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 200 || len(cursor) > 64 {
		return ListPage{}, ErrConflict
	}
	err := s.transaction(ctx, o.TaskID, func(tx *sqlx.Tx) error {
		var inc string
		if err := tx.GetContext(ctx, &inc, tx.Rebind(`SELECT s.queue_incarnation_id FROM task_sessions s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND t.id=? AND t.workspace_id=? AND t.archived_at IS NULL AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT')`), o.SessionID, o.TaskID, o.WorkspaceID); err != nil {
			return err
		}
		args := []any{o.SessionID, inc, o.TaskID, o.WorkspaceID}
		query := `SELECT e.id,coalesce(substr(m.content,1,160),'') AS name,
 substr(e.profile_id,1,160) AS profile_id,substr(e.model,1,160) AS model,substr(e.state,1,64) AS state,substr(e.recovery_reason,1,160) AS recovery_reason,coalesce(substr(r.state,1,64),'') AS return_state
 FROM errands e LEFT JOIN task_session_messages m ON m.id=e.id AND m.task_session_id=e.session_id AND m.type='errand_ref'
 LEFT JOIN errand_returns r ON r.errand_id=e.id WHERE ` + listScope
		if cursor != "" {
			var created time.Time
			if err := tx.GetContext(ctx, &created, tx.Rebind("SELECT created_at FROM errands e WHERE "+listScope+" AND e.id=?"), append(args, cursor)...); err != nil {
				return err
			}
			query += " AND (e.created_at,e.id)>(?,?)"
			args = append(args, created, cursor)
		}
		var rows []OriginSummary
		if err := tx.SelectContext(ctx, &rows, tx.Rebind(query+" ORDER BY e.created_at,e.id LIMIT ?"), append(args, limit+1)...); err != nil {
			return err
		}
		size := 128
		for i, row := range rows {
			body, err := json.Marshal(row)
			if err != nil {
				return err
			}
			size += len(body) + 1
			if i == limit || size > errandPageCap {
				page.Next = page.Errands[i-1].ID
				break
			}
			page.Errands = append(page.Errands, row)
		}
		return nil
	})
	return page, err
}
