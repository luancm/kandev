package errands

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
)

type originBinding struct {
	Incarnation string
	Generation  int64
	Profile
}

// loadOriginBinding reads the running session's projection. A route is inherited
// only when the concrete profile, model, and durable routing owner agree.
func loadOriginBinding(ctx context.Context, tx *sqlx.Tx, o Origin) (originBinding, error) {
	var v originBinding
	var concrete, snapshot string
	err := tx.QueryRowContext(ctx, tx.Rebind(`SELECT s.queue_incarnation_id,COALESCE(s.agent_profile_id,''),COALESCE(s.execution_profile_id,''),COALESCE(s.route_generation,0),COALESCE(s.agent_profile_snapshot,'{}')
 FROM task_sessions s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND s.task_id=? AND t.workspace_id=? AND t.archived_at IS NULL AND s.state IN ('RUNNING','WAITING_FOR_INPUT','IDLE')`), o.SessionID, o.TaskID, o.WorkspaceID).Scan(&v.Incarnation, &v.Logical, &concrete, &v.Generation, &snapshot)
	if err != nil {
		return v, err
	}
	var pinned struct{ ID, Model string }
	if json.Unmarshal([]byte(snapshot), &pinned) != nil || pinned.Model == "" || v.Logical == "" {
		return v, nil
	}
	if concrete == "" {
		concrete = v.Logical
	}
	if concrete != pinned.ID {
		return v, nil
	}
	if concrete != v.Logical {
		if v.Generation <= 0 {
			return v, nil
		}
		var n int
		err = tx.GetContext(ctx, &n, tx.Rebind(`SELECT 1 FROM dynamic_route_states WHERE session_id=? AND logical_profile_id=? AND execution_profile_id=? AND route_generation=? AND state='active'`), o.SessionID, v.Logical, concrete, v.Generation)
		if errors.Is(err, sql.ErrNoRows) {
			return v, nil
		}
		if err != nil {
			return v, err
		}
	}
	v.ID, v.Model = concrete, pinned.Model
	return v, nil
}

// Qualification happens outside the task lock. Recheck the origin and any
// inherited selection in the transaction which creates the reservation.
func (v *originBinding) verify(ctx context.Context, tx *sqlx.Tx, o Origin, b Brief, p Profile) error {
	if v == nil {
		return nil
	}
	current, err := loadOriginBinding(ctx, tx, o)
	if err != nil {
		return err
	}
	inherits := p.Logical != p.ID || b.AgentProfile == ""
	if current.Incarnation != v.Incarnation || (inherits && current != *v) {
		return ErrConflict
	}
	return nil
}

// Select returns the concrete ID to qualify and the logical identity to record.
// The selector is the exact ID resolved from the visible catalog, or empty for inheritance.
func (p Profile) Select(selector string) (Profile, error) {
	if selector != "" && (p.ID == "" || selector != p.Logical || selector == p.ID) {
		return Profile{ID: selector, Logical: selector}, nil
	}
	if p.ID == "" || p.Logical == "" || p.Model == "" {
		return Profile{}, ErrUnavailable
	}
	return p, nil
}
