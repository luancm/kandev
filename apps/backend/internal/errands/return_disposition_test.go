package errands_test

import (
	"testing"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-004.3
func TestErrandReturnUserRemoval(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 10, logger.Default())
		id := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		for _, action := range []string{"remove", "clear"} {
			a := settleReport(t, f, action)
			got, err := q.AdmitErrandReturn(ctx, id, a.ErrandID)
			require.NoError(t, err)
			if action == "clear" {
				_, err = repo.DeleteAllBySessionForIdentity(ctx, id)
			} else {
				_, err = repo.DeleteByIDForSession(ctx, id, got.ID)
			}
			require.NoError(t, err)
			reopened, err := errands.NewStore(f.reopen())
			require.NoError(t, err)
			d, err := reopened.Get(ctx, f.origin, a.ErrandID)
			require.NoError(t, err)
			require.Equal(t, "unavailable", d.ReturnState, action)
			require.Equal(t, got.ID, d.ReceiptID)
			require.NotNil(t, d.Report)
			receipt, err := q.ManagedInputStorage().GetManagedInput(ctx, id, got.ID)
			require.NoError(t, err)
			require.Equal(t, messagequeue.ManagedInputStateCancelled, receipt.State)
			require.Equal(t, "user_removed", receipt.Outcome)
			again, err := q.AdmitErrandReturn(ctx, id, a.ErrandID)
			require.NoError(t, err)
			require.Equal(t, got.ID, again.ID)
			require.Nil(t, again.Conversation)
			rows, _, err := q.SnapshotSessionForIdentity(ctx, id)
			require.NoError(t, err)
			require.Empty(t, rows)
		}
	})
}
