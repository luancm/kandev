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
		writer.MustExec(writer.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)"),
			a.ID, a.StreamID, 1, `{"type":"message_chunk","text":"old output"}`)
		seedHistoryDisplay(t, writer, a, 1, "message_chunk", "old output")
		_, err = errands.NewStore(f.reopen())
		require.NoError(t, err)
		var rawChunks int
		const countRawChunks = "SELECT COUNT(*) FROM errand_raw_chunks WHERE attempt_id=?"
		require.NoError(t, writer.Get(&rawChunks, writer.Rebind(countRawChunks), a.ID))
		require.Equal(t, 1, rawChunks)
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
		var chunks int
		require.NoError(t, writer.Get(&chunks, writer.Rebind("SELECT COUNT(*) FROM errand_display_chunks WHERE attempt_id=?"), a.ID))
		require.Zero(t, chunks)
		require.NoError(t, writer.Get(&rawChunks, writer.Rebind(countRawChunks), a.ID))
		require.Zero(t, rawChunks)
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
		defer checkOutcome(t, "errand_return_total", "pending", 3)()
		defer checkOutcome(t, "errand_return_total", "queued", 3)()
		defer checkOutcome(t, "errand_return_total", "accepted", 1)()
		defer checkOutcome(t, "errand_return_total", "unavailable", 1)()
		defer checkOutcome(t, "errand_return_total", "uncertain", 1)()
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

// @covers AC-TASKS-ERRANDS-004.2 AC-TASKS-ERRANDS-007.3
func TestErrandCleanupFencesQueuePurge(t *testing.T) {
	for _, mode := range []string{"delete", "archive-then-delete", "session-then-delete"} {
		t.Run(mode, func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				checkErrandQueuePurge(t, f, mode)
			})
		})
	}
}

func checkErrandQueuePurge(t *testing.T, f *fixture, mode string) {
	t.Helper()
	ctx := t.Context()
	writer := f.pool.Writer()
	repo, err := messagequeue.NewSQLiteRepository(writer, f.pool.Reader())
	require.NoError(t, err)
	q := messagequeue.NewService(repo, 10, logger.Default())
	id := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
	terminal, terminalReceipt := admitUnallocatedReport(t, f, q, id, "terminal")
	attempted, attemptedReceipt := admitUnallocatedReport(t, f, q, id, "attempted")
	queued, queuedReceipt := admitUnallocatedReport(t, f, q, id, "unattempted")
	writer.MustExec("UPDATE task_sessions SET state='IDLE' WHERE id='parent'")
	require.NoError(t, q.SetAutoRunForSession(ctx, id, true))
	terminalSubmission := dispatchErrandForPurge(t, q, id, terminalReceipt)
	writePurgeSubmission(t, f, terminalSubmission, "inc-parent")
	// The provider completed even though the managed callback was lost.
	_, _, err = q.ManagedInputStorage().SettleManagedInput(ctx, id, terminalReceipt, "", "", messagequeue.ManagedInputStateUncertain, "dispatch_attempted_without_receipt")
	require.NoError(t, err)
	attemptedSubmission := dispatchErrandForPurge(t, q, id, attemptedReceipt)
	writePurgeSubmission(t, f, attemptedSubmission, "another-incarnation")
	ordinary, _, err := q.ManagedInputStorage().AdmitManagedInput(ctx, id, messagequeue.ManagedInputRequest{
		ID: "ordinary", OccurrenceKey: "ordinary", PayloadDigest: "ordinary-digest", Payload: "ordinary prompt", Origin: messagequeue.ManagedInputOriginHuman,
	}, 10)
	require.NoError(t, err)

	defer checkOutcome(t, "errand_return_total", "accepted", 1)()
	defer checkOutcome(t, "errand_return_total", "unavailable", 1)()
	defer checkOutcome(t, "errand_return_total", "uncertain", 1)()
	tasks, err := taskrepo.NewWithDB(writer, f.pool.Reader(), logger.Default())
	require.NoError(t, err)
	switch mode {
	case "session-then-delete":
		session, err := tasks.GetTaskSession(ctx, id.SessionID)
		require.NoError(t, err)
		require.NoError(t, tasks.DeleteTaskSession(ctx, session))
	case "archive-then-delete":
		require.NoError(t, tasks.ArchiveTask(ctx, id.TaskID))
		require.NoError(t, f.store.FenceTaskCleanup(ctx, id.TaskID))
		for _, attempt := range []errands.Attempt{terminal, attempted, queued} {
			requireErrandRows(t, f, attempt, 1)
		}
	default:
		require.NoError(t, tasks.DeleteTask(ctx, id.TaskID))
	}
	const stateQuery = "SELECT state FROM managed_input_receipts WHERE input_id=?"
	for _, want := range []struct{ id, state string }{
		{terminalReceipt, "completed"}, {attemptedReceipt, "uncertain"}, {queuedReceipt, "cancelled"}, {ordinary.ID, "accepted"},
	} {
		var got string
		require.NoError(t, writer.Get(&got, writer.Rebind(stateQuery), want.id))
		require.Equal(t, want.state, got, want.id)
	}
	var queuedRows int
	require.NoError(t, writer.Get(&queuedRows, "SELECT COUNT(*) FROM queued_messages"))
	require.Zero(t, queuedRows)
	// Session retirement can remove the terminal row before history cleanup.
	writer.MustExec(writer.Rebind("DELETE FROM agent_delivery_submissions WHERE id=?"), terminalSubmission)
	if mode != "delete" {
		require.NoError(t, tasks.DeleteTask(ctx, id.TaskID))
	}
	reopened, err := errands.NewStore(f.reopen())
	require.NoError(t, err)
	require.NoError(t, reopened.FenceTaskCleanup(ctx, id.TaskID))
	requireErrandRows(t, f, terminal, 0)
	requireErrandRows(t, f, attempted, 1)
	requireErrandRows(t, f, queued, 0)
}

func dispatchErrandForPurge(t *testing.T, q *messagequeue.Service, id messagequeue.QueueSessionIdentity, receipt string) string {
	t.Helper()
	msg, _, _, err := q.ReserveQueuedWithAutoRunForSession(t.Context(), id)
	require.NoError(t, err)
	require.NotNil(t, msg)
	require.Equal(t, receipt, msg.ID)
	require.NoError(t, q.MarkDeliveryAttemptedForSession(t.Context(), id, []messagequeue.QueuedMessage{*msg}))
	_, submission, _ := msg.DeliverySubmission()
	return submission
}

func writePurgeSubmission(t *testing.T, f *fixture, submission, incarnation string) {
	t.Helper()
	writer := f.pool.Writer()
	writer.MustExec(writer.Rebind(`INSERT INTO agent_delivery_submissions
 (id,session_id,incarnation_id,harness_generation,owner_generation,dispatch_attempt_id,payload_hash,payload,state,terminal_stream_id,terminal_sequence,terminal_turn_id,created_at,updated_at)
 VALUES(?,'parent',?,1,1,?,'fixture',?,'completed','stream',3,'turn',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`), submission, incarnation, submission, []byte("fixture"))
}
