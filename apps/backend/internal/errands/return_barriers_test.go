package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-004.3
func TestErrandReturnAdmissionBarriers(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		conn := f.pool.Writer()
		a := settleReport(t, f, "barriers")
		id := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		repo, err := messagequeue.NewSQLiteRepository(conn, f.pool.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 5, logger.Default())
		_, err = q.AdmitErrandReturn(ctx, id, a.ErrandID)
		require.NoError(t, err)
		require.NoError(t, q.SetAutoRunForSession(ctx, id, true))
		blocked := func(reason string) {
			t.Helper()
			msg, _, _, err := q.ReserveQueuedWithAutoRunForSession(ctx, id)
			require.NoError(t, err)
			require.Nil(t, msg, reason)
		}
		blocked("busy origin")
		conn.MustExec("UPDATE task_sessions SET state='CANCELLED' WHERE id='parent'")
		blocked("manual stop")
		conn.MustExec("UPDATE task_sessions SET state='IDLE' WHERE id='parent'")
		for _, kind := range []string{"permission_request", "clarification_request"} {
			conn.MustExec(conn.Rebind(`INSERT INTO task_session_messages(id,task_session_id,task_id,turn_id,type,content,metadata,created_at) VALUES('interaction','parent','task','origin-turn',?,'awaiting input','{}',CURRENT_TIMESTAMP)`), kind)
			blocked(kind)
			conn.MustExec("DELETE FROM task_session_messages WHERE id='interaction'")
		}
		msg, _, _, err := q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, msg)
		conn.MustExec("UPDATE task_sessions SET state='CANCELLED' WHERE id='parent'")
		require.Error(t, q.MarkDeliveryAttemptedForSession(ctx, id, []messagequeue.QueuedMessage{*msg}))
		conn.MustExec("UPDATE task_sessions SET state='IDLE',queue_incarnation_id='replacement' WHERE id='parent'")
		id.SessionIncarnationID = "replacement"
		msg, _, _, err = q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.Nil(t, msg)
		var count int
		require.NoError(t, conn.Get(&count, "SELECT COUNT(*) FROM managed_input_receipts WHERE session_incarnation_id='replacement'"))
		require.Zero(t, count)
	})
}

// @covers AC-TASKS-ERRANDS-004.3
func TestErrandReturnRetiresUnavailableOrigin(t *testing.T) {
	for _, change := range []string{"archived", "replacement", "deleted-session"} {
		t.Run(change, func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				ctx := t.Context()
				a := settleReport(t, f, "unavailable")
				conn := f.pool.Writer()
				switch change {
				case "archived":
					conn.MustExec("UPDATE tasks SET archived_at=CURRENT_TIMESTAMP WHERE id='task'")
				case "replacement":
					conn.MustExec("UPDATE task_sessions SET queue_incarnation_id='replacement' WHERE id='parent'")
				case "deleted-session":
					conn.MustExec("DELETE FROM task_sessions WHERE id='parent'")
				}
				pool := f.reopen()
				store, err := errands.NewStore(pool)
				require.NoError(t, err)
				repo, err := messagequeue.NewSQLiteRepository(pool.Writer(), pool.Reader())
				require.NoError(t, err)
				notify := make(chan messagequeue.QueueSessionIdentity, 2)
				stop := store.StartReturns(ctx, messagequeue.NewService(repo, 5, logger.Default()), func(_ context.Context, id messagequeue.QueueSessionIdentity) { notify <- id }, logger.Default())
				t.Cleanup(func() { require.NoError(t, stop()) })
				require.Eventually(t, func() bool {
					d, err := store.ReadTask(ctx, errands.TaskScope{TaskID: f.origin.TaskID, WorkspaceID: f.origin.WorkspaceID}, a.ErrandID)
					return err == nil && d.ReturnState == "unavailable" && d.Report != nil && d.Report.Summary == "unavailable"
				}, 8*time.Second, 50*time.Millisecond)
				detail, err := store.ReadTask(ctx, errands.TaskScope{TaskID: f.origin.TaskID, WorkspaceID: f.origin.WorkspaceID}, a.ErrandID)
				require.NoError(t, err)
				require.Equal(t, "origin_unavailable", detail.Reason)
				require.Empty(t, notify)
				var n int
				require.NoError(t, conn.Get(&n, "SELECT count(*) FROM managed_input_receipts"))
				require.Zero(t, n)
				require.NoError(t, conn.Get(&n, "SELECT count(*) FROM queued_messages"))
				require.Zero(t, n)
			})
		})
	}
}

func TestErrandReturnReplacementFIFO(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		defer checkOutcome(t, "errand_return_total", "unavailable", 2)()
		ctx := t.Context()
		db := f.pool.Writer()
		repo, err := messagequeue.NewSQLiteRepository(db, f.pool.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 5, logger.Default())
		id := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		old := settleReport(t, f, "obsolete")
		_, err = q.AdmitErrandReturn(ctx, id, old.ErrandID)
		require.NoError(t, err)
		db.MustExec("UPDATE task_sessions SET queue_incarnation_id='replacement' WHERE id='parent'")
		id.SessionIncarnationID = "replacement"
		next := settleReport(t, f, "busy")
		_, err = q.AdmitErrandReturn(ctx, id, next.ErrandID)
		require.NoError(t, err)
		user, err := q.QueueMessage(ctx, id.SessionID, id.TaskID, "ordinary", "", "user", false, nil)
		require.NoError(t, err)
		require.NoError(t, q.SetAutoRunForSession(ctx, id, true))
		msg, _, _, err := q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.Nil(t, msg)
		rows, _, err := q.SnapshotSessionForIdentity(ctx, id)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		db.MustExec("UPDATE task_sessions SET state='IDLE',queue_incarnation_id='third' WHERE id='parent'")
		id.SessionIncarnationID = "third"
		msg, _, _, err = q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, msg)
		require.Equal(t, user.ID, msg.ID)
	})
}
