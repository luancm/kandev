package errands_test

import (
	"testing"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-004.2
func TestErrandReturnDispatchUncertainty(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a := settleReport(t, f, "dispatch")
		id := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 5, logger.Default())
		first, err := q.AdmitErrandReturn(ctx, id, a.ErrandID)
		require.NoError(t, err)
		f.pool.Writer().MustExec("UPDATE task_sessions SET state='IDLE' WHERE id='parent'")
		require.NoError(t, q.SetAutoRunForSession(ctx, id, true))
		msg, _, _, err := q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, msg)
		protocol, submission, _ := msg.DeliverySubmission()
		require.Equal(t, messagequeue.DeliveryProtocolPending, protocol)
		require.NotEmpty(t, submission)
		require.NoError(t, q.MarkDeliveryAttemptedForSession(ctx, id, []messagequeue.QueuedMessage{*msg}))
		pool := f.reopen()
		repo, err = messagequeue.NewSQLiteRepository(pool.Writer(), pool.Reader())
		require.NoError(t, err)
		q = messagequeue.NewService(repo, 5, logger.Default())
		msg, _, _, err = q.ReserveQueuedWithAutoRunForSession(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, msg)
		require.True(t, msg.IsDeliveryAttempted())
		_, same, _ := msg.DeliverySubmission()
		require.Equal(t, submission, same)
		storage := q.ManagedInputStorage()
		_, _, err = storage.SettleManagedInput(ctx, id, first.ID, "", "", messagequeue.ManagedInputStateUncertain, "dispatch_attempted_without_receipt")
		require.NoError(t, err)
		store, err := errands.NewStore(pool)
		require.NoError(t, err)
		d, err := store.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "uncertain", d.WakeDisposition.State)
		require.Equal(t, "dispatch_attempted_without_receipt", d.Reason)
		// A later terminal checkpoint is evidence even if the managed callback was lost.
		conn := pool.Writer()
		conn.MustExec(conn.Rebind(`INSERT INTO agent_delivery_submissions(id,session_id,incarnation_id,harness_generation,owner_generation,dispatch_attempt_id,payload_hash,payload,state,terminal_stream_id,terminal_sequence,terminal_turn_id,created_at,updated_at)
 VALUES(?,'parent','another-incarnation',1,1,?,'fixture',?,'completed','stream',3,'turn',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`), submission, submission, []byte("fixture"))
		d, err = store.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "uncertain", d.WakeDisposition.State)
		conn.MustExec(conn.Rebind("UPDATE agent_delivery_submissions SET incarnation_id='inc-parent' WHERE id=?"), submission)
		d, err = store.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "accepted", d.WakeDisposition.State)
		again, err := q.AdmitErrandReturn(ctx, id, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, first.ID, again.ID)
	})
}
