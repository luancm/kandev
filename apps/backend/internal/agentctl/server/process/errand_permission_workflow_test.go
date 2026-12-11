package process_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/server/process"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/handlers"
	"github.com/kandev/kandev/internal/mcp/profile"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/persistence"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/kandev/kandev/internal/task/repository/sqlite"
	ws "github.com/kandev/kandev/pkg/websocket"
	"github.com/stretchr/testify/require"
)

func permissionCheckout(t *testing.T, root string) (*sqlx.DB, *errands.Store) {
	t.Helper()
	raw, err := db.OpenSQLite(filepath.Join(t.TempDir(), "proof.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	conn := sqlx.NewDb(raw, "sqlite3")
	require.NoError(t, persistence.EnsureMetaTable(conn))
	repo, err := sqlite.NewWithDB(conn, conn, logger.Default())
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, repo.CreateWorkspace(ctx, &models.Workspace{ID: "ws", Name: "fixture"}))
	require.NoError(t, repo.CreateTask(ctx, &models.Task{ID: "task", WorkspaceID: "ws", Title: "fixture"}))
	require.NoError(t, repo.CreateTaskSession(ctx, &models.TaskSession{ID: "parent", TaskID: "task", QueueIncarnationID: "inc-parent", State: models.TaskSessionStateRunning, TaskEnvironmentID: "checkout"}))
	now := time.Now().UTC()
	_, err = conn.Exec("INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES ('origin','parent','task',?,?,?)", now, now, now)
	require.NoError(t, err)
	_, err = conn.Exec("INSERT INTO task_environments(id,task_id,ownership_generation,executor_type,status,workspace_path,created_at,updated_at) VALUES ('checkout','task',1,'worktree','ready',?,?,?)", root, now, now)
	require.NoError(t, err)
	_, err = conn.Exec("INSERT INTO task_environment_repos(id,task_environment_id,repository_id,worktree_id,worktree_path,worktree_branch,created_at,updated_at) VALUES ('row','checkout','repo','worktree',?,'feature',?,?)", root, now, now)
	require.NoError(t, err)
	store, err := errands.NewStore(db.NewPool(conn, conn))
	require.NoError(t, err)
	return conn, store
}

type permissionRuntime struct {
	manager  *process.Manager
	store    *errands.Store
	attempt  errands.Attempt
	boundary types.WriterBoundary
	done     chan error
}

func (r *permissionRuntime) AllocateErrand(context.Context, errands.Work) (types.WriterBoundary, error) {
	return r.boundary, nil
}
func (r *permissionRuntime) PromptErrand(ctx context.Context, w errands.Work, admit func(context.Context) error) error {
	if err := admit(ctx); err != nil {
		return err
	}
	go func() { r.done <- r.manager.GetAdapter().Prompt(ctx, w.Brief.Prompt, nil, 1) }()
	select {
	case event := <-r.manager.GetUpdates():
		if event.Type != streams.EventTypePermissionRequest {
			return fmt.Errorf("unexpected worker event %q", event.Type)
		}
		event.DeliverySequence, event.DeliveryStreamID, event.DeliverySubmissionID = 1, w.StreamID, w.SubmissionID
		return r.store.RecordFrame(ctx, w.Attempt, event)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *permissionRuntime) StopWriter(ctx context.Context, id, token string, expected types.WriterBoundary) (types.WriterStatus, error) {
	if id != r.attempt.ExecutionID || token != r.attempt.Token || expected != r.boundary {
		return types.WriterStatus{}, errands.ErrConflict
	}
	if err := r.manager.StopForTeardown(ctx); err != nil {
		return types.WriterStatus{}, err
	}
	select {
	case <-r.done: // Closing the ACP transport can interrupt the prompt.
	case <-ctx.Done():
		return types.WriterStatus{}, ctx.Err()
	}
	return types.WriterStatus{Stopped: true, PlacementClosed: true, StartsDrained: true, Empty: true, ExecutionID: id, AllocationToken: token, AttemptID: r.attempt.ID, Boundary: r.boundary}, nil
}
func (r *permissionRuntime) ReleaseWriter(_ context.Context, a errands.Attempt, expected types.WriterBoundary) error {
	if a.ID != r.attempt.ID || a.ExecutionID != r.attempt.ExecutionID || a.Token != r.attempt.Token || expected != r.boundary {
		return errands.ErrConflict
	}
	return nil
}

// @covers AC-TASKS-ERRANDS-003.2
func TestErrandHostWorktreePermissionWorkflow(t *testing.T) {
	root := t.TempDir()
	sentinel := filepath.Join(root, "protected.txt")
	original := []byte("original dirty bytes\n")
	require.NoError(t, os.WriteFile(sentinel, original, 0600))
	conn, store := permissionCheckout(t, root)
	log := logger.Default()
	ctx := t.Context()
	configured := errands.Profile{ID: "fixture", Model: "fixture"}
	call := permissionParentDispatcher(t, store, configured)
	brief := errands.Brief{RequestID: "permission", Name: "protected edit", Prompt: "Request approval to replace protected.txt."}
	var admitted errands.Admission
	call(ws.ActionMCPStartErrand, brief, &admitted)
	require.NotEmpty(t, admitted.ID)
	attempt, replayed, err := store.Reserve(ctx, errands.Origin{WorkspaceID: "ws", TaskID: "task", SessionID: "parent"}, brief, configured)
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, admitted.ID, attempt.ErrandID)
	manager := process.NewErrandPermissionFixture(t, types.ErrandAttempt{ErrandID: attempt.ErrandID, AttemptID: attempt.ID, AllocationToken: attempt.Token, SubmissionID: attempt.SubmissionID}, sentinel)
	rt := &permissionRuntime{manager: manager, store: store, attempt: attempt, done: make(chan error, 1), boundary: types.WriterBoundary{Boot: "test", Manager: "fixture", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}}
	stopWorkers := store.StartWorkers(ctx, rt, log)
	t.Cleanup(func() { require.NoError(t, stopWorkers()) })
	queue, err := messagequeue.NewSQLiteRepository(conn, conn)
	require.NoError(t, err)
	wakes := make(chan string, 1)
	stopReturns := store.StartReturns(ctx, messagequeue.NewService(queue, 10, log), func(_ context.Context, id messagequeue.QueueSessionIdentity) {
		wakes <- id.TaskID + "/" + id.SessionID + "/" + id.SessionIncarnationID
	}, log)
	t.Cleanup(func() { require.NoError(t, stopReturns()) })
	select {
	case who := <-wakes:
		require.Equal(t, "task/parent/inc-parent", who)
	case <-time.After(10 * time.Second):
		t.Fatal("no blocked return")
	}
	var page errands.Page
	call(ws.ActionMCPGetErrand, map[string]string{"errand_id": admitted.ID}, &page)
	require.Equal(t, "blocked", page.State)
	require.NotNil(t, page.Report)
	require.NotEmpty(t, page.Report.DecisionNeeded)
	require.Contains(t, page.Report.Evidence, "See output frame 1 for the permission request.")
	require.Len(t, page.Output, 1)
	var event streams.AgentEvent
	require.NoError(t, json.Unmarshal([]byte(page.Output[0].Frame), &event))
	require.Equal(t, fmt.Sprintf("Replace protected.txt (read %d existing bytes)", len(original)), event.PermissionTitle)
	require.NotEmpty(t, event.RequestID)
	require.Empty(t, manager.ListPendingPermissions())
	_, err = manager.ResolvePermission(event.RequestID, event.PendingID, "allow-once")
	require.Error(t, err)
	data, err := os.ReadFile(sentinel)
	require.NoError(t, err)
	require.Equal(t, original, data)
	var n int
	require.NoError(t, conn.Get(&n, `SELECT COUNT(*) FROM task_session_messages m JOIN errand_returns r ON r.message_id=m.id JOIN queue_admission_receipts q ON q.accepted_queue_id=r.receipt_id WHERE r.errand_id=? AND m.task_session_id='parent' AND m.turn_id='origin' AND q.session_incarnation_id='inc-parent' AND m.content=r.payload`, admitted.ID))
	require.Equal(t, 1, n)
}

func permissionParentDispatcher(t *testing.T, store *errands.Store, configured errands.Profile) func(string, any, any) {
	t.Helper()
	log := logger.Default()
	h := handlers.NewHandlers(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, log)
	h.SetErrands(store)

	h.SetErrandQualification(func(context.Context, string, string, errands.Profile) (errands.Profile, error) {
		return configured, nil
	})
	dispatcher := ws.NewDispatcher()
	h.RegisterHandlers(dispatcher)
	ctx := scope.WithPrincipal(t.Context(), scope.Principal{WorkspaceID: "ws", CallerTaskID: "task", CallerSessionID: "parent", Surface: profile.SurfaceKanbanTask})
	return func(action string, body, result any) {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		reply, err := dispatcher.Dispatch(ctx, &ws.Message{ID: "call", Action: action, Payload: payload})
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(reply.Payload, result))
	}
}

func (r *permissionRuntime) ReadStoppedJournal(_ context.Context, a errands.Attempt, _ errands.Boundary, _ uint64) (journal.ReplayPage, error) {
	return journal.ReplayPage{Stream: journal.Stream{SessionID: "errand:" + a.ErrandID + ":" + a.ID, IncarnationID: a.ID, HarnessGeneration: 1, StreamID: a.StreamID, HighWater: 1}}, nil
}
