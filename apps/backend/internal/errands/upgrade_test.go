package errands_test

import (
	"testing"
	"time"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.3 AC-TASKS-ERRANDS-007.3
func TestErrandUpgrade(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.NoError(t, f.store.BeginAllocation(ctx, active))
		boundary := errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}
		require.NoError(t, f.store.Bind(ctx, active, boundary))
		require.NoError(t, f.store.Start(ctx, active))
		require.NoError(t, f.store.RecordFrame(ctx, active, outputEvent(active, 1, "kept after restart")))
		_, err = f.store.Cancel(ctx, f.origin, active.ErrandID)
		require.NoError(t, err)

		pendingBrief := f.brief
		pendingBrief.RequestID = "legacy-pending-return"
		pending, _, err := f.store.Reserve(ctx, f.origin, pendingBrief, f.profile)
		require.NoError(t, err)
		_, err = f.store.Cancel(ctx, f.origin, pending.ErrandID)
		require.NoError(t, err)

		legacy := f.pool.Writer()
		var inputID string
		require.NoError(t, legacy.Get(&inputID, legacy.Rebind("SELECT input_id FROM errand_returns WHERE errand_id=?"), pending.ErrandID))
		legacy.MustExec("ALTER TABLE errands DROP COLUMN recovery_reason")
		legacy.MustExec(legacy.Rebind("UPDATE errands SET state='stop_unconfirmed' WHERE id=?"), active.ErrandID)
		legacy.MustExec("DELETE FROM kandev_meta WHERE key='errands.parent_entry_v1'")
		legacy.MustExec("DELETE FROM task_session_messages WHERE type='errand_ref'")
		legacy.MustExec("UPDATE tasks SET errand_count=0 WHERE id='task'")
		now := time.Now().UTC()
		legacy.MustExec(legacy.Rebind(`INSERT INTO task_session_turns
			(id,task_session_id,task_id,started_at,created_at,updated_at)
			VALUES ('ordinary-turn','sibling','task',?,?,?)`), now, now, now)
		legacy.MustExec(legacy.Rebind(`INSERT INTO task_session_messages
			(id,task_session_id,task_id,turn_id,author_type,content,type,created_at,updated_at)
			VALUES ('ordinary-message','sibling','task','ordinary-turn','user','original prompt','message',?,?)`), now, now)

		for range 2 {
			checkUpgradedErrands(t, f, active, pending, inputID)
		}
	})
}

func checkUpgradedErrands(t *testing.T, f *fixture, active, pending errands.Attempt, inputID string) {
	t.Helper()
	ctx := t.Context()
	pool := f.reopen()
	store, err := errands.NewStore(pool)
	require.NoError(t, err)
	detail, err := store.Get(ctx, f.origin, active.ErrandID)
	require.NoError(t, err)
	require.Equal(t, "writer_stop_unverified", detail.RecoveryReason)
	require.Nil(t, detail.Stop)
	require.ErrorContains(t, store.FenceTaskCleanup(ctx, f.origin.TaskID), "confirmed errand writer stop")
	frames, err := store.Read(ctx, f.origin, active.ErrandID, 0, 1)
	require.NoError(t, err)
	require.Len(t, frames.Output, 1)
	require.Contains(t, frames.Output[0].Frame, "kept after restart")

	detail, err = store.Get(ctx, f.origin, pending.ErrandID)
	require.NoError(t, err)
	require.Equal(t, "pending", detail.ReturnState)
	require.NotNil(t, detail.Stop)

	reader := pool.Reader()
	var gotInput string
	require.NoError(t, reader.Get(&gotInput, reader.Rebind("SELECT input_id FROM errand_returns WHERE errand_id=?"), pending.ErrandID))
	require.Equal(t, inputID, gotInput)
	var sessions, anchors []string
	require.NoError(t, reader.Select(&sessions, "SELECT id FROM task_sessions ORDER BY id"))
	require.Equal(t, []string{"parent", "sibling"}, sessions)
	require.NoError(t, reader.Select(&anchors, "SELECT id FROM task_session_messages WHERE task_session_id='parent' AND type='errand_ref'"))
	require.ElementsMatch(t, []string{active.ErrandID, pending.ErrandID}, anchors)
	var count int
	require.NoError(t, reader.Get(&count, "SELECT errand_count FROM tasks WHERE id='task'"))
	require.Equal(t, 2, count)
	var prompt string
	require.NoError(t, reader.Get(&prompt, "SELECT content FROM task_session_messages WHERE id='ordinary-message' AND task_session_id='sibling'"))
	require.Equal(t, "original prompt", prompt)
}
