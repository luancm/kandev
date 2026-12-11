package storeconformance

import (
	"errors"
	"fmt"
	"time"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/persistence/requiredstores"
	suite "github.com/kandev/kandev/internal/testutil/storeconformance"
)

// The attachment's lifecycle ends with release. Attempt and receipt history survive it.
func errandScenarios() suite.Scenarios {
	return suite.Scenarios{CRUD: errandScenario("release"), Capabilities: []suite.CapabilityScenario{
		{Capability: requiredstores.CapabilityConflict, Run: errandScenario("conflict")},
		{Capability: requiredstores.CapabilityTransaction, Run: errandScenario("transaction")},
	}}
}

func errandScenario(kind string) suite.Scenario {
	return func(s suite.ScenarioContext) error {
		id := behaviorID(s, "attachment-"+kind)
		origin, err := seedErrandCheckout(s, id)
		if err != nil {
			return err
		}
		owner, err := errands.NewStore(db.NewPool(s.DB, s.DB))
		if err != nil {
			return err
		}
		brief := errands.Brief{RequestID: id, Name: "fixture", Prompt: "fixture"}
		profile := errands.Profile{ID: "fixture", Model: "fixture"}
		a, _, err := owner.Reserve(s.Context, origin, brief, profile)
		if err != nil {
			return err
		}
		if kind == "conflict" {
			brief.Prompt = "changed"
			_, _, err = owner.Reserve(s.Context, origin, brief, profile)
			if !errors.Is(err, errands.ErrConflict) {
				return fmt.Errorf("changed reservation returned %v", err)
			}
		}
		if kind == "transaction" {
			if _, err = s.DB.ExecContext(s.Context, s.DB.Rebind("UPDATE task_environments SET ownership_generation=2 WHERE id=?"), id); err == nil {
				return fmt.Errorf("active attachment admitted generation change")
			}
		}
		_, err = owner.Cancel(s.Context, origin, a.ErrandID)
		if err != nil {
			return err
		}
		d, err := owner.Get(s.Context, origin, a.ErrandID)
		if err != nil {
			return err
		}
		if d.State != "cancelled" || d.Stop == nil || d.Stop.Class != "no_allocation" {
			return fmt.Errorf("reserved attempt did not settle with no allocation")
		}
		_, err = s.DB.ExecContext(s.Context, s.DB.Rebind("UPDATE task_environments SET ownership_generation=2 WHERE id=?"), id)
		return err
	}
}

func seedErrandCheckout(s suite.ScenarioContext, id string) (errands.Origin, error) {
	task, session, err := ensureConformanceTaskAndSession(s, id)
	if err != nil {
		return errands.Origin{}, err
	}
	workspace, err := conformanceWorkspaceID(s)
	if err != nil {
		return errands.Origin{}, err
	}
	now := time.Now().UTC()
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO task_environments(id,task_id,ownership_generation,executor_type,status,workspace_path,created_at,updated_at) VALUES(?,?,1,'worktree','ready','/fixture',?,?)", []any{id, task, now, now}},
		{"UPDATE task_sessions SET state='RUNNING',task_environment_id=?,queue_incarnation_id=? WHERE id=?", []any{id, id, session}},
		{"INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES(?,?,?,?,?,?)", []any{id, session, task, now, now, now}},
		{"INSERT INTO task_environment_repos(id,task_environment_id,repository_id,worktree_id,worktree_path,worktree_branch,created_at,updated_at) VALUES(?,?,?,?,'/fixture','fixture',?,?)", []any{id, id, id, id, now, now}},
	} {
		if _, err = s.DB.ExecContext(s.Context, s.DB.Rebind(stmt.query), stmt.args...); err != nil {
			return errands.Origin{}, err
		}
	}
	return errands.Origin{WorkspaceID: workspace, TaskID: task, SessionID: session}, nil
}
