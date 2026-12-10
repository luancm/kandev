package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	taskrepo "github.com/kandev/kandev/internal/task/repository/sqlite"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-007.3
func TestErrandReleasesOutputAfterDeletedOrigin(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		writer := f.pool.Writer()
		writer.MustExec(writer.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)"), a.ID, a.StreamID, 1, "{}")
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		queue, err := messagequeue.NewSQLiteRepository(writer, f.pool.Reader())
		require.NoError(t, err)
		tasks, err := taskrepo.NewWithDB(writer, f.pool.Reader(), logger.Default())
		require.NoError(t, err)
		require.NoError(t, tasks.DeleteTask(ctx, f.origin.TaskID))
		require.NoError(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID))
		var state string
		require.NoError(t, writer.Get(&state, writer.Rebind("SELECT state FROM errand_returns WHERE errand_id=?"), a.ErrandID))
		require.Equal(t, "pending", state)
		reopened, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		wakes := make(chan messagequeue.QueueSessionIdentity, 1)
		stop := reopened.StartReturns(ctx, messagequeue.NewService(queue, 10, logger.Default()), func(_ context.Context, id messagequeue.QueueSessionIdentity) { wakes <- id }, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		require.Eventually(t, func() bool {
			var state string
			err := writer.Get(&state, writer.Rebind("SELECT state FROM errand_returns WHERE errand_id=?"), a.ErrandID)
			return state == "unavailable" || err != nil
		}, 8*time.Second, 25*time.Millisecond)
		require.Empty(t, wakes)
		var frames int
		require.NoError(t, writer.Get(&frames, writer.Rebind("SELECT COUNT(*) FROM errand_events WHERE attempt_id=?"), a.ID))
		require.Zero(t, frames, "output survives completed task deletion, writer fence and return retirement")
		var attempts, returns int
		require.NoError(t, writer.Get(&attempts, writer.Rebind("SELECT COUNT(*) FROM errand_attempts WHERE id=?"), a.ID))
		require.NoError(t, writer.Get(&returns, writer.Rebind("SELECT COUNT(*) FROM errand_returns WHERE errand_id=?"), a.ErrandID))
		require.Zero(t, attempts)
		require.Zero(t, returns)
	})
}

// @covers AC-TASKS-ERRANDS-007.3
func TestErrandCleanupRetainsUncertainWake(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		writer := f.pool.Writer()
		repo, err := messagequeue.NewSQLiteRepository(writer, f.pool.Reader())
		require.NoError(t, err)
		queue := messagequeue.NewService(repo, 10, logger.Default())
		identity := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		cancelled, cancelledReceipt := admitUnallocatedReport(t, f, queue, identity, "retired")
		_, err = repo.DeleteByIDForSession(ctx, identity, cancelledReceipt)
		require.NoError(t, err)

		accepted, acceptedReceipt := admitUnallocatedReport(t, f, queue, identity, "accepted")
		inputs := queue.ManagedInputStorage()
		_, _, err = inputs.MarkManagedInputRunning(ctx, identity, acceptedReceipt, "delivered-turn", "parent-execution")
		require.NoError(t, err)
		_, _, err = inputs.SettleManagedInput(ctx, identity, acceptedReceipt, "delivered-turn", "parent-execution", messagequeue.ManagedInputStateCompleted, "turn_completed")
		require.NoError(t, err)

		uncertain, uncertainReceipt := admitUnallocatedReport(t, f, queue, identity, "uncertain")
		_, _, err = inputs.SettleManagedInput(ctx, identity, uncertainReceipt, "", "", messagequeue.ManagedInputStateUncertain, "dispatch_attempted_without_receipt")
		require.NoError(t, err)

		writer.MustExec(writer.Rebind("UPDATE tasks SET archived_at=? WHERE id=?"), time.Now().UTC(), f.origin.TaskID)
		require.NoError(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID))
		requireErrandRows(t, f, cancelled, 1)
		requireErrandRows(t, f, accepted, 1)
		requireErrandRows(t, f, uncertain, 1)

		tasks, err := taskrepo.NewWithDB(writer, f.pool.Reader(), logger.Default())
		require.NoError(t, err)
		require.NoError(t, tasks.DeleteTask(ctx, f.origin.TaskID))
		reopened, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		require.NoError(t, reopened.FenceTaskCleanup(ctx, f.origin.TaskID))
		requireErrandRows(t, f, cancelled, 0)
		requireErrandRows(t, f, accepted, 0)
		requireErrandRows(t, f, uncertain, 1)
	})
}

func admitUnallocatedReport(t *testing.T, f *fixture, queue *messagequeue.Service, identity messagequeue.QueueSessionIdentity, requestID string) (errands.Attempt, string) {
	t.Helper()
	brief := f.brief
	brief.RequestID = requestID
	a, _, err := f.store.Reserve(t.Context(), f.origin, brief, f.profile)
	require.NoError(t, err)
	_, err = f.store.Cancel(t.Context(), f.origin, a.ErrandID)
	require.NoError(t, err)
	receipt, err := queue.AdmitErrandReturn(t.Context(), identity, a.ErrandID)
	require.NoError(t, err)
	return a, receipt.ID
}

func requireErrandRows(t *testing.T, f *fixture, attempt errands.Attempt, expected int) {
	t.Helper()
	reader := f.pool.Reader()
	var got int
	require.NoError(t, reader.Get(&got, reader.Rebind("SELECT COUNT(*) FROM errands WHERE id=?"), attempt.ErrandID))
	require.Equal(t, expected, got)
}

func TestErrandCleanupWaitsForRuntimeRelease(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		b := types.WriterBoundary{Boot: "boot", Manager: "manager", ServiceInvocation: "service", SliceInvocation: "slice", Device: 3, DirectoryInode: 21, EventsInode: 22}
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		require.NoError(t, f.store.Bind(ctx, a, b))
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.NoError(t, f.store.ConfirmStop(ctx, errands.StopReceipt{
			Class: "linux_cgroup_v2", ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, Token: a.Token,
			Reason: "cancel", Boundary: b, PlacementClosed: true, StartsDrained: true, Empty: true,
		}))
		require.ErrorContains(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID), "stop and release")
		released := false
		require.NoError(t, f.store.StopWriter(ctx, a, writerControl{release: func() { released = true }}))
		require.True(t, released)
		require.NoError(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID))
		requireErrandRows(t, f, a, 1)
	})
}
