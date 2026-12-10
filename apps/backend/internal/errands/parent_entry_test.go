package errands_test

import (
	"testing"
	"time"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-006.1
// @covers AC-TASKS-ERRANDS-006.4
func TestErrandParentEntry(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		first, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		replayed, replay, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.True(t, replay)
		require.Equal(t, first, replayed)
		require.NoError(t, f.pool.Reader().GetContext(ctx, new(string), f.pool.Reader().Rebind("SELECT id FROM task_session_messages WHERE id=? AND task_session_id=? AND type='errand_ref' AND content=?"), first.ErrandID, f.origin.SessionID, f.brief.Name))

		now := time.Now().UTC()
		_, err = f.pool.Writer().ExecContext(ctx, f.pool.Writer().Rebind("INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES ('sibling-turn','sibling','task',?,?,?)"), now, now, now)
		require.NoError(t, err)
		sibling := errands.Origin{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID, SessionID: "sibling"}
		second, _, err := f.store.Reserve(ctx, sibling, f.brief, f.profile)
		require.NoError(t, err)
		require.NotEqual(t, first.ErrandID, second.ErrandID)
		_, err = f.store.Cancel(ctx, f.origin, first.ErrandID)
		require.NoError(t, err)
		var total int
		require.NoError(t, f.pool.Reader().GetContext(ctx, &total, "SELECT errand_count FROM tasks WHERE id='task'"))
		require.Equal(t, 2, total)
	})
}
