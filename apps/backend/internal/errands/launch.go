package errands

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
)

type Admission struct {
	ID        string `json:"errand_id"`
	State     string `json:"state"`
	Requested string `json:"requested_profile,omitempty"`
	Logical   string `json:"logical_profile,omitempty"`
	Effective string `json:"effective_profile"`
	Model     string `json:"model"`
	Replayed  bool   `json:"replayed"`
}

type QualifyFunc func(context.Context, string, string, Profile) (Profile, error)

func (s *Store) Admit(ctx context.Context, o Origin, b Brief, qualify QualifyFunc) (Admission, error) {
	body, err := json.Marshal(b)
	if err != nil || !b.valid(len(body)) {
		return Admission{}, ErrConflict
	}
	var prior Admission
	var origin originBinding
	err = s.transaction(ctx, o.TaskID, func(tx *sqlx.Tx) error {
		var fingerprint string
		err := tx.QueryRowContext(ctx, tx.Rebind(`SELECT e.id,e.state,COALESCE(NULLIF(e.logical_profile_id,''),e.profile_id),e.profile_id,e.model,e.fingerprint FROM errands e
 JOIN task_sessions s ON s.id=e.session_id AND s.task_id=e.task_id AND s.queue_incarnation_id=e.incarnation_id JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id
 WHERE e.session_id=? AND e.request_id=? AND e.workspace_id=? AND e.task_id=? AND t.archived_at IS NULL AND s.state IN ('RUNNING','WAITING_FOR_INPUT','IDLE')`), o.SessionID, b.RequestID, o.WorkspaceID, o.TaskID).Scan(&prior.ID, &prior.State, &prior.Logical, &prior.Effective, &prior.Model, &fingerprint)
		if errors.Is(err, sql.ErrNoRows) {
			origin, err = loadOriginBinding(ctx, tx, o)
			return err
		}
		if err != nil {
			return err
		}
		if fingerprint != digest(string(body)) {
			starts.Add("conflict", 1)
			return ErrConflict
		}
		prior.Replayed = true
		prior.Requested = b.AgentProfile
		return nil
	})
	if err != nil {
		return Admission{}, err
	}
	if prior.Replayed {
		starts.Add("replay", 1)
		return prior, s.barrier.Await(ctx)
	}
	if qualify == nil {
		return Admission{}, ErrUnavailable
	}
	p, err := qualify(ctx, o.WorkspaceID, b.AgentProfile, origin.Profile)
	if err != nil {
		return Admission{}, err
	}
	a, replay, err := s.reserve(ctx, o, b, p, &origin)
	if err != nil {
		return Admission{}, err
	}
	d, err := s.Get(ctx, o, a.ErrandID)
	return Admission{ID: a.ErrandID, State: d.State, Requested: b.AgentProfile, Logical: d.Logical, Effective: d.Profile, Model: d.Model, Replayed: replay}, err
}
