package backendapp

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/events"
	"github.com/kandev/kandev/internal/events/bus"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-004.2
func TestErrandReturnLiveConversationReceipts(t *testing.T) {
	for _, state := range []string{"IDLE", "RUNNING"} {
		t.Run(state, func(t *testing.T) {
			ctx := t.Context()
			h := newBootStateTestHarness(t)
			store, _ := seedErrandHTTP(t, h)
			h.db.MustExec("UPDATE task_sessions SET state=? WHERE id=?", state, errandSessionID)
			log := logger.Default()
			wireErrandMessagePublisher(store, h.taskSvc, log)
			got := make(chan *models.ConversationMutationReceipt, 2)
			sub, err := h.eventBus.Subscribe(events.MessageAdded, func(_ context.Context, e *bus.Event) error {
				data := e.Data.(map[string]any)
				receipt, _ := data["conversation_receipt"].(*models.ConversationMutationReceipt)
				got <- receipt
				return nil
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = sub.Unsubscribe() })
			origin := errands.Origin{WorkspaceID: errandWorkspaceID, TaskID: errandTaskID, SessionID: errandSessionID}
			a, _, err := store.Reserve(ctx, origin, errands.Brief{RequestID: "second", Name: "Check status", Prompt: "Inspect fixture"}, errands.Profile{ID: "codex", Model: "fixture"})
			require.NoError(t, err)
			_, err = store.Cancel(ctx, origin, a.ErrandID)
			require.NoError(t, err)
			queue, err := messagequeue.NewSQLiteRepository(h.db, h.db)
			require.NoError(t, err)
			shutdown := store.StartReturns(ctx, messagequeue.NewService(queue, 10, log), func(context.Context, messagequeue.QueueSessionIdentity) {}, log)
			t.Cleanup(func() { require.NoError(t, shutdown()) })
			var revision int64
			for i := range 2 {
				select {
				case receipt := <-got:
					require.NotNil(t, receipt, "live addition missing its source mutation receipt")
					require.True(t, receipt.Complete)
					require.Equal(t, errandSessionID, receipt.SessionID)
					require.Len(t, receipt.Operations, 1)
					if i == 0 {
						require.Equal(t, a.ErrandID, receipt.Operations[0].ID)
					} else {
						require.Equal(t, revision, receipt.BaseRevision)
						require.Contains(t, receipt.Operations[0].Message.Content, "cancelled")
					}
					revision = receipt.Revision
				case <-time.After(3 * time.Second):
					t.Fatal("missing live message")
				}
			}
		})
	}
}
