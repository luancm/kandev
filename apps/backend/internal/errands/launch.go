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
	Effective string `json:"effective_profile"`
	Model     string `json:"model"`
	Replayed  bool   `json:"replayed"`
}

type QualifyFunc func(context.Context, string, string) (Profile, error)

func (s *Store) Admit(ctx context.Context, o Origin, b Brief, qualify QualifyFunc) (Admission, error) {
	body, err := json.Marshal(b)
	if err != nil || !b.valid(len(body)) {
		return Admission{}, ErrConflict
	}
	var prior Admission
	var parentProfile string
	err = s.transaction(ctx, o.TaskID, func(tx *sqlx.Tx) error {
		var incarnation string
		err := tx.QueryRowContext(ctx, tx.Rebind(`SELECT s.queue_incarnation_id,COALESCE(s.agent_profile_id,'') FROM task_sessions s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND s.task_id=? AND t.workspace_id=? AND t.archived_at IS NULL AND s.state IN ('RUNNING','WAITING_FOR_INPUT','IDLE')`), o.SessionID, o.TaskID, o.WorkspaceID).Scan(&incarnation, &parentProfile)
		if err != nil {
			return err
		}
		var fingerprint string
		err = tx.QueryRowContext(ctx, tx.Rebind(`SELECT id,state,profile_id,model,fingerprint FROM errands WHERE session_id=? AND incarnation_id=? AND request_id=? AND workspace_id=? AND task_id=?`), o.SessionID, incarnation, b.RequestID, o.WorkspaceID, o.TaskID).Scan(&prior.ID, &prior.State, &prior.Effective, &prior.Model, &fingerprint)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if fingerprint != digest(string(body)) {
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
		return prior, s.barrier.Await(ctx)
	}
	if qualify == nil {
		return Admission{}, ErrUnavailable
	}
	selector := b.AgentProfile
	if selector == "" {
		selector = parentProfile
	}
	p, err := qualify(ctx, o.WorkspaceID, selector)
	if err != nil {
		return Admission{}, err
	}
	a, replay, err := s.Reserve(ctx, o, b, p)
	if err != nil {
		return Admission{}, err
	}
	d, err := s.Get(ctx, o, a.ErrandID)
	return Admission{ID: a.ErrandID, State: d.State, Requested: b.AgentProfile, Effective: d.Profile, Model: d.Model, Replayed: replay}, err
}
