package lifecycle

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agent/executor"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/executors/policy"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/persistence"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/kandev/kandev/internal/task/repository/sqlite"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandRecoveryPolicyDrain(t *testing.T) {
	for _, mode := range []string{"active", "recovered", "unreachable", "candidate", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			repo, conn := openRetentionLifecycleRepository(t, filepath.Join(t.TempDir(), "policy.db"))
			require.NoError(t, persistence.EnsureMetaTable(conn))
			seedProjectionResumeOwner(t, repo)
			require.NoError(t, repo.CreateWorkspace(ctx, &models.Workspace{ID: "workspace", Name: "policy"}))
			conn.MustExec("UPDATE tasks SET workspace_id='workspace' WHERE id='task'")
			conn.MustExec(`INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES('turn','session','task',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`)
			conn.MustExec(`INSERT INTO task_environments(id,task_id,ownership_generation,executor_type,status,workspace_path,created_at,updated_at) VALUES('env','task',7,'worktree','ready','/fixture',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`)
			store, err := errands.NewStore(db.NewPool(conn, conn))
			require.NoError(t, err)
			b := types.WriterBoundary{Boot: "boot", Manager: "manager", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
			boundary, err := json.Marshal(b)
			require.NoError(t, err)
			conn.MustExec(`INSERT INTO errands(id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,state,created_at)
VALUES('errand','workspace','task','session','incarnation','turn','request','fixture','{}','profile','model','running',CURRENT_TIMESTAMP)`)
			conn.MustExec(`INSERT INTO errand_attempts(id,errand_id,token,phase,environment_id,owner_id,generation,attached_environment,workspace_path,selection,execution_id,submission_id,stream_id,boundary) VALUES('attempt','errand','token','starting','env','task',7,'env','/fixture','[]','worker','submit','stream',?)`, string(boundary))
			m := newTestManager(t)
			m.SetErrandFrameStore(store)
			m.SetExecutionPolicy(policy.New(nil, policy.Settings{Disabled: []string{"worktree"}}))
			owner := ExecutionOwner{Kind: ExecutionOwnerErrand, TaskID: "task", WorkspaceID: "workspace", AgentProfileID: "profile", ErrandID: "errand", AttemptID: "attempt", AllocationToken: "token", CheckoutGeneration: 7}
			row := &models.ExecutorRunning{SessionID: owner.inventoryID(""), AgentExecutionID: "worker", Runtime: executor.NameStandalone, Metadata: map[string]any{runExecutionOwnerMetadataKey: owner, MetadataKeyExecutorType: "worktree"}}
			m.SetExecutorRunningWriter(&restartKubernetesInventoryStore{rows: []*models.ExecutorRunning{row}})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "unreachable" || r.Header.Get(types.WriterAllocationHeader) != "token" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				switch r.URL.Path {
				case "/api/v1/instances/worker/writer/stop-boundary":
					var expected types.WriterBoundary
					if json.NewDecoder(r.Body).Decode(&expected) != nil || expected != b {
						w.WriteHeader(http.StatusConflict)
						return
					}
					_ = json.NewEncoder(w).Encode(types.WriterStatus{ExecutionID: "worker", AttemptID: "attempt", AllocationToken: "token", Stopped: true, PlacementClosed: true, StartsDrained: true, Empty: true, Boundary: b})
				case "/api/v1/instances/worker/writer/stopped-journal":
					_, _ = w.Write([]byte(`{"stream":{"stream_id":"stream","session_id":"errand:errand:attempt","incarnation_id":"attempt","harness_generation":1,"high_water":1},"events":[{"session_id":"errand:errand:attempt","incarnation_id":"attempt","harness_generation":1,"stream_id":"stream","sequence":1,"submission_id":"submit","type":"message","payload":"eyJ0eXBlIjoibWVzc2FnZSJ9"}]}`))
				case "/api/v1/instances/worker/writer/release":
					_, _ = w.Write([]byte("{}"))
				default:
					w.WriteHeader(http.StatusConflict)
				}
			}))
			defer srv.Close()
			m.executorRegistry = NewExecutorRegistry(m.logger)
			m.executorRegistry.Register(newStandaloneReconnectExecutor(t, srv))
			if mode == "active" {
				require.NoError(t, m.executionStore.Add(&AgentExecution{ID: "worker", Owner: owner, RuntimeName: executor.NameStandalone, ExecutorType: "worktree"}))
			}
			if mode == "candidate" || mode == "receipt" {
				verifyErrandRestartInventory(t, repo, store, m, row, mode, b)
				return
			}
			drainErr := m.DrainExecutionPolicy(ctx)
			var state, receipt string
			require.NoError(t, conn.QueryRow("SELECT e.state,a.stop_receipt FROM errands e JOIN errand_attempts a ON a.errand_id=e.id").Scan(&state, &receipt))
			if mode == "unreachable" {
				require.Equal(t, "stop_unconfirmed", state)
				require.Empty(t, receipt)
				require.Error(t, drainErr)
				_, err = conn.Exec("UPDATE task_environments SET ownership_generation=8 WHERE id='env'")
				require.Error(t, err, "unconfirmed writer must retain its checkout")
				return
			}
			var projected int
			require.NoError(t, conn.Get(&projected, "SELECT cursor_seq FROM errand_attempts WHERE id='attempt'"))
			require.Equal(t, 1, projected, "shutdown frame must precede settlement")
			require.Equal(t, "cancelled", state)
			require.NoError(t, drainErr)
			var saved errands.StopReceipt
			require.NoError(t, json.Unmarshal([]byte(receipt), &saved))
			require.Equal(t, b, saved.Boundary)
			require.Equal(t, "attempt", saved.AttemptID)
			var n int
			require.NoError(t, conn.Get(&n, "SELECT count(*) FROM errand_returns WHERE errand_id='errand' AND state='pending'"))
			require.Equal(t, 1, n)
			queueRepo, err := messagequeue.NewSQLiteRepository(conn, conn)
			require.NoError(t, err)
			ready := make(chan messagequeue.QueueSessionIdentity, 1)
			stop := store.StartReturns(ctx, messagequeue.NewService(queueRepo, 10, m.logger), func(_ context.Context, id messagequeue.QueueSessionIdentity) { ready <- id }, m.logger)
			t.Cleanup(func() { require.NoError(t, stop()) })
			select {
			case id := <-ready:
				require.Equal(t, messagequeue.QueueSessionIdentity{TaskID: "task", SessionID: "session", SessionIncarnationID: "incarnation"}, id)
			case <-time.After(4 * time.Second):
				t.Fatal("cancelled policy return did not reach the origin")
			}
			require.NoError(t, conn.Get(&n, `SELECT COUNT(*) FROM errand_returns o JOIN managed_input_receipts r ON r.input_id=o.receipt_id JOIN task_session_messages m ON m.id=o.message_id WHERE o.state='queued' AND r.payload_digest=o.digest AND m.content=o.payload`))
			require.Equal(t, 1, n)
		})
	}
}

func verifyErrandRestartInventory(t *testing.T, repo *sqlite.Repository, store *errands.Store, m *Manager, row *models.ExecutorRunning, mode string, b types.WriterBoundary) {
	t.Helper()
	ctx := t.Context()
	row.Status = models.ExecutorRunningStatusRunning
	require.NoError(t, repo.UpsertExecutorRunning(ctx, row))
	m.SetExecutorRunningWriter(repo)
	principal := scope.ErrandPrincipal{ErrandID: "errand", AttemptID: "attempt", ExecutionID: "worker", SubmissionID: "submit", AllocationToken: "token"}
	require.NoError(t, store.RecordReport(ctx, principal, types.ErrandReport{Outcome: "succeeded", Summary: "done", Evidence: []string{"checked"}}))
	if mode == "receipt" {
		require.NoError(t, store.ConfirmStop(ctx, errands.StopReceipt{Class: "linux_cgroup_v2", ErrandID: "errand", AttemptID: "attempt", ExecutionID: "worker", Token: "token", Reason: "report", Boundary: b, PlacementClosed: true, StartsDrained: true, Empty: true}))
	}
	stop := store.StartWorkers(ctx, m, m.logger)
	t.Cleanup(func() { require.NoError(t, stop()) })
	require.Eventually(t, func() bool {
		current, err := repo.GetExecutorRunningBySessionID(ctx, row.SessionID)
		return err == nil && current.Status == models.ExecutorRunningStatusStopped
	}, 4*time.Second, 20*time.Millisecond)
}
