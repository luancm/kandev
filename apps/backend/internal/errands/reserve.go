package errands

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/task/models"
)

type Origin struct{ WorkspaceID, TaskID, SessionID string }
type Brief struct {
	RequestID     string   `json:"request_id"`
	Name          string   `json:"name"`
	Prompt        string   `json:"prompt"`
	AssignedPaths []string `json:"assigned_paths,omitempty"`
	AgentProfile  string   `json:"agent_profile,omitempty"`
}

type Profile struct{ ID, Model, Logical string }
type Attempt struct {
	ID            string `db:"id"`
	ErrandID      string `db:"errand_id"`
	Token         string `db:"token"`
	Phase         string `db:"phase"`
	EnvironmentID string `db:"environment_id"`
	Generation    int64  `db:"generation"`
	ExecutionID   string `db:"execution_id"`
	SubmissionID  string `db:"submission_id"`
	StreamID      string `db:"stream_id"`
}

const attemptColumns = "id,errand_id,token,phase,environment_id,generation,execution_id,submission_id,stream_id"

type attachment struct {
	Environment string
	Generation  int64
	Path        string
	Selection   string
}

type Checkout struct {
	Repository string
	Worktree   string
	Path       string
	Branch     string
}

func digest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func resolveAttachment(ctx context.Context, tx *sqlx.Tx, o Origin) (attachment, error) {
	var a attachment
	err := tx.QueryRowContext(ctx, tx.Rebind(`SELECT e.id,e.ownership_generation,e.workspace_path FROM task_environments e
 JOIN task_sessions s ON s.task_environment_id=e.id AND s.task_id=e.task_id
 WHERE s.id=? AND e.task_id=? AND e.executor_type='worktree' AND e.status='ready' AND e.retired_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM task_resource_cleanup_jobs j WHERE j.task_id=e.task_id AND j.state NOT IN ('succeeded','cancelled'))`), o.SessionID, o.TaskID).Scan(&a.Environment, &a.Generation, &a.Path)
	if err != nil {
		return a, err
	}
	var repos []Checkout
	err = tx.SelectContext(ctx, &repos, tx.Rebind(`SELECT repository_id AS repository,COALESCE(worktree_id,'') AS worktree,COALESCE(worktree_path,'') AS path,COALESCE(worktree_branch,'') AS branch
 FROM task_environment_repos WHERE task_environment_id=? AND status='active' AND deleted_at IS NULL ORDER BY position,id`), a.Environment)
	if err != nil {
		return a, err
	}
	if a.Path == "" || len(repos) == 0 {
		return a, ErrUnavailable
	}
	for _, r := range repos {
		if r.Worktree == "" || r.Path == "" || r.Branch == "" {
			return a, ErrUnavailable
		}
	}
	serialized, err := json.Marshal(repos)
	a.Selection = string(serialized)
	return a, err
}

func (b Brief) valid(size int) bool {
	return strings.TrimSpace(b.RequestID) != "" && strings.TrimSpace(b.Prompt) != "" && strings.TrimSpace(b.Name) != "" && size <= 16384 && len(b.AssignedPaths) <= 50
}

func (s *Store) Reserve(ctx context.Context, o Origin, b Brief, p Profile) (Attempt, bool, error) {
	return s.reserve(ctx, o, b, p, nil)
}

func (s *Store) reserve(ctx context.Context, o Origin, b Brief, p Profile, origin *originBinding) (Attempt, bool, error) {
	var a Attempt
	body, err := json.Marshal(b)
	if err != nil {
		return a, false, err
	}
	if !b.valid(len(body)) {
		return a, false, ErrConflict
	}
	var replay bool
	var mutation *models.ConversationMutationReceipt
	err = s.transaction(ctx, o.TaskID, func(tx *sqlx.Tx) error {
		var inc string
		err := tx.GetContext(ctx, &inc, tx.Rebind(`SELECT s.queue_incarnation_id FROM task_sessions s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND t.id=? AND t.workspace_id=? AND t.archived_at IS NULL AND s.state IN ('RUNNING','WAITING_FOR_INPUT','IDLE')`), o.SessionID, o.TaskID, o.WorkspaceID)
		if err != nil {
			return err
		}
		if inc == "" {
			return ErrUnavailable
		}
		if origin != nil && origin.Incarnation != inc {
			return ErrConflict
		}
		var id, fingerprint string
		err = tx.QueryRowContext(ctx, tx.Rebind(`SELECT id,fingerprint FROM errands WHERE session_id=? AND incarnation_id=? AND request_id=?`), o.SessionID, inc, b.RequestID).Scan(&id, &fingerprint)
		if err == nil {
			if fingerprint != digest(string(body)) {
				starts.Add("conflict", 1)
				return ErrConflict
			}
			replay = true
			return tx.GetContext(ctx, &a, tx.Rebind("SELECT "+attemptColumns+" FROM errand_attempts WHERE errand_id=?"), id)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := origin.verify(ctx, tx, o, b, p); err != nil {
			return err
		}
		a, mutation, err = createReservation(ctx, tx, o, b, p, inc, body)
		return err
	})
	if err != nil {
		return Attempt{}, false, err
	}
	countReservation(replay)
	if err = s.barrier.Await(ctx); err != nil {
		return Attempt{}, false, err
	}
	if !replay && s.publish != nil {
		s.publish(ctx, mutation)
	}
	return a, replay, nil
}

func createReservation(ctx context.Context, tx *sqlx.Tx, o Origin, b Brief, p Profile, inc string, body []byte) (Attempt, *models.ConversationMutationReceipt, error) {
	if p.ID == "" || p.Model == "" {
		return Attempt{}, nil, ErrUnavailable
	}
	snap, err := resolveAttachment(ctx, tx, o)
	if err != nil {
		return Attempt{}, nil, err
	}
	var turn string
	err = tx.GetContext(ctx, &turn, tx.Rebind(`SELECT id FROM task_session_turns WHERE task_session_id=? AND task_id=? ORDER BY started_at DESC,id DESC LIMIT 1`), o.SessionID, o.TaskID)
	if err != nil {
		return Attempt{}, nil, err
	}
	a := Attempt{ID: uuid.NewString(), ErrandID: uuid.NewString(), Token: uuid.NewString(), Phase: "reserved", EnvironmentID: snap.Environment, Generation: snap.Generation, ExecutionID: uuid.NewString(), SubmissionID: "prompt:" + uuid.NewString(), StreamID: uuid.NewString()}
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO errands(id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,logical_profile_id,state,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'starting',?)`), a.ErrandID, o.WorkspaceID, o.TaskID, o.SessionID, inc, turn, b.RequestID, digest(string(body)), string(body), p.ID, p.Model, p.Logical, time.Now().UTC())
	if err != nil {
		return Attempt{}, nil, err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO errand_attempts(id,errand_id,token,phase,environment_id,owner_id,generation,attached_environment,workspace_path,selection,execution_id,submission_id,stream_id)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`), a.ID, a.ErrandID, a.Token, a.Phase, a.EnvironmentID, o.TaskID, a.Generation, a.EnvironmentID, snap.Path, snap.Selection, a.ExecutionID, a.SubmissionID, a.StreamID)
	if err != nil {
		return Attempt{}, nil, err
	}
	mutation, err := insertParentEntry(ctx, tx, o, a.ErrandID, turn, b.Name)
	return a, mutation, err
}
