package errands_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/stretchr/testify/require"
)

func settleReport(t *testing.T, f *fixture, name string) errands.Attempt {
	t.Helper()
	ctx := t.Context()
	brief := f.brief
	brief.RequestID = name
	a, _, err := f.store.Reserve(ctx, f.origin, brief, f.profile)
	require.NoError(t, err)
	b := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: "slice-" + name, ServiceInvocation: "service-" + name, Device: 3, DirectoryInode: 21, EventsInode: 22}
	require.NoError(t, f.store.BeginAllocation(ctx, a))
	require.NoError(t, f.store.Bind(ctx, a, b))
	require.NoError(t, f.store.Start(ctx, a))
	require.NoError(t, f.store.RecordReport(ctx, scope.ErrandPrincipal{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, SubmissionID: a.SubmissionID, AllocationToken: a.Token}, types.ErrandReport{Outcome: "succeeded", Summary: name, Evidence: []string{name}}))
	require.NoError(t, f.store.ConfirmStop(ctx, errands.StopReceipt{Class: "linux_cgroup_v2", ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, Token: a.Token, Boundary: b, Reason: "report", PlacementClosed: true, StartsDrained: true, Empty: true}))
	return a
}

// @covers AC-TASKS-ERRANDS-003.3
// @covers AC-TASKS-ERRANDS-004.2
func TestErrandReturnImmutableFIFO(t *testing.T) {
	for _, merge := range []bool{false, true} {
		t.Run(fmt.Sprintf("auto_merge_%t", merge), func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				ctx := t.Context()
				identity := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
				repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
				require.NoError(t, err)
				q := messagequeue.NewService(repo, 3, logger.Default())
				q.SetAutoMergeEnabled(merge)
				a := settleReport(t, f, "A")
				first, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
				require.NoError(t, err)
				user, err := q.QueueMessage(ctx, identity.SessionID, identity.TaskID, "between", "", "user", false, nil)
				require.NoError(t, err)
				b := settleReport(t, f, "B")
				second, err := q.AdmitErrandReturn(ctx, identity, b.ErrandID)
				require.NoError(t, err)
				require.NotEqual(t, first.PayloadDigest, second.PayloadDigest)
				var ids []string
				require.NoError(t, f.pool.Reader().Select(&ids, "SELECT id FROM queued_messages ORDER BY position,id"))
				require.Equal(t, []string{first.ID, user.ID, second.ID}, ids)
				full := settleReport(t, f, "full")
				_, err = q.AdmitErrandReturn(ctx, identity, full.ErrandID)
				require.ErrorIs(t, err, messagequeue.ErrQueueFull)
				pool := f.reopen()
				repo, err = messagequeue.NewSQLiteRepository(pool.Writer(), pool.Reader())
				require.NoError(t, err)
				reopened := messagequeue.NewService(repo, 3, logger.Default())
				reopened.SetAutoMergeEnabled(merge)
				again, err := reopened.AdmitErrandReturn(ctx, identity, a.ErrandID)
				require.NoError(t, err)
				require.Equal(t, first.ID, again.ID)
				require.Equal(t, first.PayloadDigest, again.PayloadDigest)
				require.Equal(t, first.Payload, again.Payload)
				require.Nil(t, again.Conversation)
				var count int
				require.NoError(t, pool.Reader().Get(&count, `SELECT COUNT(*) FROM errand_returns o JOIN task_session_messages m ON m.id=o.message_id AND m.content=o.payload JOIN managed_input_receipts r ON r.input_id=o.receipt_id AND r.payload_digest=o.digest AND r.payload=o.payload WHERE m.task_session_id='parent'`))
				require.Equal(t, 2, count)
				require.NoError(t, reopened.WithSessionAdmission(ctx, identity.SessionID, func(_ context.Context) error {
					wait, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
					defer cancel()
					_, err := reopened.AdmitErrandReturn(wait, identity, full.ErrandID)
					require.ErrorIs(t, err, context.DeadlineExceeded)
					return nil
				}))
			})
		})
	}
}
