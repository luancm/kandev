package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/task/models"
	sqlite "github.com/kandev/kandev/internal/task/repository/sqlite"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-004.2
func TestErrandReturnRecoveryAfterAdmissionBeforePublication(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
		require.NoError(t, err)
		queue := messagequeue.NewService(repo, 10, logger.Default())
		identity := messagequeue.QueueSessionIdentity{TaskID: "task", SessionID: "parent", SessionIncarnationID: "inc-parent"}
		_, err = queue.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.NoError(t, err)
		var messageID string
		require.NoError(t, f.pool.Reader().Get(&messageID, "SELECT message_id FROM errand_returns WHERE state='queued'"))

		// The predecessor exits after admission commits, before calling its publisher.
		pool := f.reopen()
		store, err := errands.NewStore(pool)
		require.NoError(t, err)
		repo, err = messagequeue.NewSQLiteRepository(pool.Writer(), pool.Reader())
		require.NoError(t, err)
		taskRepo, err := sqlite.NewWithDB(pool.Writer(), pool.Reader(), logger.Default())
		require.NoError(t, err)
		page, err := taskRepo.ReadConversationMessagesPage(ctx, models.ConversationMessagePageRequest{SessionID: identity.SessionID, Limit: 10})
		require.NoError(t, err)
		var ids []string
		for _, message := range page.Messages {
			ids = append(ids, message.ID)
		}
		require.ElementsMatch(t, []string{a.ErrandID, messageID}, ids)

		wakes := make(chan string, 1)
		shutdown := store.StartReturns(ctx, messagequeue.NewService(repo, 10, logger.Default()), func(_ context.Context, id messagequeue.QueueSessionIdentity) {
			wakes <- id.TaskID + "/" + id.SessionID + "/" + id.SessionIncarnationID
		}, logger.Default())
		t.Cleanup(func() { require.NoError(t, shutdown()) })
		select {
		case origin := <-wakes:
			require.Equal(t, "task/parent/inc-parent", origin)
		case <-time.After(2 * time.Second):
			t.Fatal("restart did not check readiness for the admitted FIFO return")
		}
	})
}

// @covers AC-TASKS-ERRANDS-004.1
func TestErrandReturnRetriesDurabilityBeforeNotification(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		if f.pool.Writer().DriverName() != "sqlite3" {
			t.Skip("SQLite FULL durability barrier")
		}
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
		require.NoError(t, err)
		f.pool.Writer().MustExec(`CREATE TRIGGER reject_barrier BEFORE INSERT ON kandev_meta WHEN NEW.key='durability_barrier' BEGIN SELECT RAISE(FAIL,'barrier unavailable'); END`)
		published := make(chan *models.ConversationMutationReceipt, 2)
		wakes := make(chan messagequeue.QueueSessionIdentity, 2)
		f.store.SetMessagePublisher(func(_ context.Context, r *models.ConversationMutationReceipt) { published <- r })
		stop := f.store.StartReturns(ctx, messagequeue.NewService(repo, 10, logger.Default()), func(_ context.Context, id messagequeue.QueueSessionIdentity) { wakes <- id }, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		var messageID string
		require.Eventually(t, func() bool {
			return f.pool.Reader().Get(&messageID, "SELECT message_id FROM errand_returns WHERE state='queued'") == nil
		}, 3*time.Second, 10*time.Millisecond)
		require.Never(t, func() bool { return len(wakes) != 0 || len(published) != 0 }, 250*time.Millisecond, 10*time.Millisecond)
		f.pool.Writer().MustExec("DROP TRIGGER reject_barrier")
		select {
		case id := <-wakes:
			require.Equal(t, messagequeue.QueueSessionIdentity{TaskID: "task", SessionID: "parent", SessionIncarnationID: "inc-parent"}, id)
		case <-time.After(4 * time.Second):
			t.Fatal("idle origin missed its admitted return after durability recovered")
		}
		require.Len(t, published, 1)
		require.Equal(t, messageID, (<-published).Operations[0].ID)
	})
}
