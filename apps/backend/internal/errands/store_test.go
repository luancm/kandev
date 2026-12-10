package errands_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/persistence"
	"github.com/kandev/kandev/internal/task/models"
	sqlite "github.com/kandev/kandev/internal/task/repository/sqlite"
	"github.com/kandev/kandev/internal/testutil"
	"github.com/stretchr/testify/require"
)

type fixture struct {
	store   *errands.Store
	pool    *db.Pool
	origin  errands.Origin
	brief   errands.Brief
	profile errands.Profile
	reopen  func() *db.Pool
	target  string
}

func withDatabases(t *testing.T, run func(*testing.T, *fixture)) {
	t.Helper()
	t.Run("SQLite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "proof.db")
		raw, err := db.OpenSQLite(path)
		require.NoError(t, err)
		t.Cleanup(func() { _ = raw.Close() })
		f := newFixture(t, sqlx.NewDb(raw, "sqlite3"))
		f.target = path
		f.reopen = func() *db.Pool { r, e := db.OpenSQLite(path); return reopenedPool(t, r, e, "sqlite3") }
		run(t, f)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := os.Getenv("KANDEV_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("requires disposable PostgreSQL")
		}
		conn := testutil.OpenIsolatedPostgres(t, dsn)
		var schema string
		require.NoError(t, conn.Get(&schema, "SELECT current_schema()"))
		scoped := testutil.PostgresDSNWithSearchPath(t, dsn, schema)
		f := newFixture(t, conn)
		f.target = scoped
		f.reopen = func() *db.Pool { r, e := db.OpenPostgres(scoped, 2, 2); return reopenedPool(t, r, e, "pgx") }
		run(t, f)
	})
}

func reopenedPool(t *testing.T, raw *sql.DB, err error, driver string) *db.Pool {
	t.Helper()
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	c := sqlx.NewDb(raw, driver)
	return db.NewPool(c, c)
}

func newFixture(t testing.TB, conn *sqlx.DB) *fixture {
	t.Helper()
	require.NoError(t, persistence.EnsureMetaTable(conn))
	repo, err := sqlite.NewWithDB(conn, conn, logger.Default())
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, repo.CreateWorkspace(ctx, &models.Workspace{ID: "workspace", Name: "fixture"}))
	require.NoError(t, repo.CreateTask(ctx, &models.Task{ID: "task", WorkspaceID: "workspace", Title: "fixture"}))
	for _, id := range []string{"parent", "sibling"} {
		require.NoError(t, repo.CreateTaskSession(ctx, &models.TaskSession{ID: id, TaskID: "task", QueueIncarnationID: "inc-" + id, State: models.TaskSessionStateRunning, TaskEnvironmentID: "checkout"}))
	}
	exec := func(q string, args ...any) { _, e := conn.Exec(conn.Rebind(q), args...); require.NoError(t, e) }
	now := time.Now().UTC()
	exec("INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES ('origin-turn','parent','task',?,?,?)", now, now, now)
	exec("INSERT INTO task_environments(id,task_id,ownership_generation,executor_type,status,workspace_path,created_at,updated_at) VALUES ('checkout','task',7,'worktree','ready','/fixture/checkout',?,?)", now, now)
	exec("INSERT INTO task_environment_repos(id,task_environment_id,repository_id,worktree_id,worktree_path,worktree_branch,created_at,updated_at) VALUES ('repo-row','checkout','repo','worktree','/fixture/checkout','feature',?,?)", now, now)
	pool := db.NewPool(conn, conn)
	store, err := errands.NewStore(pool)
	require.NoError(t, err)
	return &fixture{store: store, pool: pool, origin: errands.Origin{WorkspaceID: "workspace", TaskID: "task", SessionID: "parent"}, brief: errands.Brief{RequestID: "request", Name: "check", Prompt: "edit fixture"}, profile: errands.Profile{ID: "fixture", Model: "fixture-model"}}
}

// @covers AC-TASKS-ERRANDS-001.2
func TestErrandAttachmentFence(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		a, replayed, err := f.store.Reserve(t.Context(), f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.False(t, replayed)
		b, replayed, err := f.store.Reserve(t.Context(), f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.True(t, replayed)
		require.Equal(t, a, b)
		changed := f.brief
		changed.Prompt = "different"
		_, _, err = f.store.Reserve(t.Context(), f.origin, changed, f.profile)
		require.ErrorIs(t, err, errands.ErrConflict)
		require.Equal(t, int64(7), a.Generation)
		require.NotEmpty(t, a.Token)
		_, err = f.pool.Writer().Exec("UPDATE task_environments SET ownership_generation=8 WHERE id='checkout'")
		require.Error(t, err)
		var count int
		require.NoError(t, f.pool.Reader().Get(&count, "SELECT COUNT(*) FROM task_sessions"))
		require.Equal(t, 2, count)
	})
}

// @covers AC-TASKS-ERRANDS-002.2
// @covers AC-TASKS-ERRANDS-003.1
// @covers AC-TASKS-ERRANDS-007.1
func TestErrandOutputIsolation(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		defer checkOutcome(t, "errand_stop_total", "proof", 1)()
		defer checkOutcome(t, "errand_stop_total", "unconfirmed", 1)()
		defer checkOutcome(t, "errand_projection_gaps_total", "", 1)()
		defer checkOutcome(t, "errand_return_total", "pending", 1)()
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		sibling := f.origin
		sibling.SessionID = "sibling"
		_, err = f.store.Cancel(ctx, sibling, a.ErrandID)
		require.ErrorIs(t, err, errands.ErrUnavailable)
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		// The binding and empty-subtree observation below are deterministic runtime fixtures.
		b := errands.Boundary{Manager: "fixture-manager", Boot: "fixture-boot", SliceInvocation: "fixture-slice", ServiceInvocation: "fixture-service", Device: 3, DirectoryInode: 21, EventsInode: 22}
		require.NoError(t, f.store.Bind(ctx, a, b))
		require.NoError(t, f.store.Start(ctx, a))
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "assigned edit")))
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "assigned edit")))
		require.ErrorIs(t, f.store.RecordFrame(ctx, a, outputEvent(a, 3, "gap")), errands.ErrConflict)
		p := scope.ErrandPrincipal{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, SubmissionID: a.SubmissionID, AllocationToken: a.Token}
		report := types.ErrandReport{Outcome: "succeeded", Summary: "fixture edit", Evidence: []string{"fixture only"}}
		foreign := p
		foreign.AllocationToken = "foreign"
		require.ErrorIs(t, f.store.RecordReport(ctx, foreign, report), errands.ErrUnavailable)
		require.NoError(t, f.store.RecordReport(ctx, p, report))
		require.NoError(t, f.store.RecordReport(ctx, p, report))
		changed := report
		changed.Summary = "replacement"
		require.ErrorIs(t, f.store.RecordReport(ctx, p, changed), errands.ErrConflict)
		d, err := f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "stopping", d.State)
		stop := errands.StopReceipt{Class: "linux_cgroup_v2", ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, Token: a.Token, Boundary: b, Reason: "report", FinalCursor: 1, PlacementClosed: true, StartsDrained: true, Empty: true}
		bad := stop
		bad.Boundary.Manager = "different"
		require.ErrorIs(t, f.store.ConfirmStop(ctx, bad), errands.ErrUnconfirmed)
		require.ErrorIs(t, f.store.ConfirmStop(ctx, bad), errands.ErrUnconfirmed)
		require.NoError(t, f.store.ConfirmStop(ctx, stop))
		fresh, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		d, err = fresh.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "succeeded", d.State)
		require.Equal(t, &stop, d.Stop)
		require.Equal(t, &report, d.Report)
		require.NoError(t, fresh.ConfirmStop(ctx, stop))
		require.ErrorIs(t, fresh.ConfirmStop(ctx, bad), errands.ErrUnconfirmed)
		var count int
		for table, want := range map[string]int{"task_sessions": 2, "task_session_messages": 1, "errand_events": 1, "errand_returns": 1} {
			require.NoError(t, f.pool.Reader().Get(&count, "SELECT COUNT(*) FROM "+table))
			require.Equal(t, want, count, table)
		}
		checkSuccessReturn(t, f, a, report)
	})
}

func TestErrandReturnOnceToOrigin(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		defer checkOutcome(t, "errand_return_total", "queued", 1)()
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		detail, err := f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "no_allocation", detail.Stop.Class)
		require.ErrorIs(t, f.store.BeginAllocation(ctx, a), errands.ErrConflict)
		repo, err := messagequeue.NewSQLiteRepository(f.pool.Writer(), f.pool.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 10, logger.Default())
		identity := messagequeue.QueueSessionIdentity{TaskID: "task", SessionID: "parent", SessionIncarnationID: "inc-parent"}
		foreign := identity
		foreign.SessionID = "sibling"
		foreign.SessionIncarnationID = "inc-sibling"
		_, err = q.AdmitErrandReturn(ctx, foreign, a.ErrandID)
		require.Error(t, err)
		var mid string
		require.NoError(t, f.pool.Reader().Get(&mid, "SELECT message_id FROM errand_returns"))
		conn := f.pool.Writer()
		_, err = conn.Exec(conn.Rebind("INSERT INTO task_session_messages(id,task_session_id,task_id,turn_id,content,created_at) VALUES(?,'parent','task','origin-turn','collision',?)"), mid, time.Now().UTC())
		require.NoError(t, err)
		_, err = q.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.Error(t, err)
		var n int
		require.NoError(t, conn.Get(&n, "SELECT COUNT(*) FROM managed_input_receipts"))
		require.Zero(t, n)
		_, err = conn.Exec(conn.Rebind("DELETE FROM task_session_messages WHERE id=?"), mid)
		require.NoError(t, err)
		receipt, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.NoError(t, err)
		again, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, receipt.ID, again.ID)
		for query, want := range map[string]int{"SELECT COUNT(*) FROM task_sessions": 2, "SELECT COUNT(*) FROM task_session_messages WHERE task_session_id='parent' AND turn_id='origin-turn' AND type<>'errand_ref'": 1, "SELECT COUNT(*) FROM task_session_messages WHERE task_session_id='sibling'": 0, "SELECT COUNT(*) FROM managed_input_receipts": 1, "SELECT COUNT(*) FROM queue_admission_receipts": 1, "SELECT COUNT(*) FROM queued_messages": 1} {
			require.NoError(t, conn.Get(&n, query))
			require.Equal(t, want, n, query)
		}
		_, err = conn.Exec(conn.Rebind("UPDATE task_session_messages SET content='changed' WHERE id=?"), mid)
		require.NoError(t, err)
		_, err = q.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.ErrorIs(t, err, messagequeue.ErrQueueIDConflict)
	})
}

func TestErrandCancelDuringAllocation(t *testing.T) {
	if mode := os.Getenv("KANDEV_TEST_ERRAND_RECEIPT_CHILD"); mode != "" {
		runReceiptChild(t, mode)
		return
	}
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		other, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		var attempts [2]errands.Attempt
		var replay [2]bool
		var failures [2]error
		var wg sync.WaitGroup
		for i, store := range []*errands.Store{f.store, other} {
			wg.Go(func() { attempts[i], replay[i], failures[i] = store.Reserve(ctx, f.origin, f.brief, f.profile) })
		}
		wg.Wait()
		require.NoError(t, failures[0])
		require.NoError(t, failures[1])
		require.Equal(t, attempts[0], attempts[1])
		require.NotEqual(t, replay[0], replay[1])
		a := attempts[0]
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		d, err := other.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "stopping", d.State)
		require.Nil(t, d.Stop)
		b := errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}
		foreign := a
		foreign.Token = "foreign"
		require.ErrorIs(t, f.store.Bind(ctx, foreign, b), errands.ErrUnavailable)
		require.NoError(t, f.store.Bind(ctx, a, b))
		require.ErrorIs(t, f.store.Start(ctx, a), errands.ErrConflict)
		conn := f.pool.Writer()
		_, err = conn.Exec("UPDATE task_environments SET ownership_generation=8 WHERE id='checkout'")
		require.Error(t, err)
		stop := errands.StopReceipt{Class: "linux_cgroup_v2", ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, Token: a.Token, Boundary: b, Reason: "cancel", PlacementClosed: true, StartsDrained: true, Empty: true}
		verifyReceiptAcrossProcesses(t, f, stop)
		fresh, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		d, err = fresh.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, &stop, d.Stop)
		require.NoError(t, fresh.ConfirmStop(ctx, stop))
		require.ErrorIs(t, fresh.Start(ctx, a), errands.ErrConflict)
		_, err = conn.Exec("UPDATE task_environments SET ownership_generation=8 WHERE id='checkout'")
		require.NoError(t, err)
	})
}

func TestErrandRestartDeliversPendingReport(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		freshPool := f.reopen()
		fresh, err := errands.NewStore(freshPool)
		require.NoError(t, err)
		repo, err := messagequeue.NewSQLiteRepository(freshPool.Writer(), freshPool.Reader())
		require.NoError(t, err)
		wakes := make(chan string, 2)
		stop := fresh.StartReturns(ctx, messagequeue.NewService(repo, 10, logger.Default()), func(_ context.Context, id messagequeue.QueueSessionIdentity) {
			wakes <- id.TaskID + "/" + id.SessionID + "/" + id.SessionIncarnationID
		}, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		select {
		case who := <-wakes:
			require.Equal(t, "task/parent/inc-parent", who)
		case <-time.After(3 * time.Second):
			t.Fatal("pending return did not wake its origin")
		}
		d, err := fresh.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "queued", d.ReturnState)
		require.NotEmpty(t, d.ReceiptID)
	})
}

func checkSuccessReturn(t *testing.T, f *fixture, a errands.Attempt, report types.ErrandReport) {
	t.Helper()
	ctx := t.Context()
	conn := f.pool.Writer()
	repo, err := messagequeue.NewSQLiteRepository(conn, f.pool.Reader())
	require.NoError(t, err)
	q := messagequeue.NewService(repo, 10, logger.Default())
	identity := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
	receipt, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
	require.NoError(t, err)
	replay, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
	require.NoError(t, err)
	require.Equal(t, receipt.ID, replay.ID)
	var mid, body string
	err = conn.QueryRow(`SELECT m.id,m.content FROM task_session_messages m JOIN errand_returns r ON r.message_id=m.id JOIN queue_admission_receipts q ON q.accepted_queue_id=r.receipt_id WHERE q.task_id=m.task_id AND q.session_id=m.task_session_id AND m.task_session_id='parent' AND m.turn_id='origin-turn' AND q.session_incarnation_id='inc-parent'`).Scan(&mid, &body)
	require.NoError(t, err)
	var got types.ErrandReport
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	require.Equal(t, report, got)
	var n int
	require.NoError(t, conn.Get(&n, "SELECT COUNT(*) FROM task_session_messages"))
	require.Equal(t, 2, n)
	t.Logf("SQL fixture errand=%s canonical=%s receipt=%s origin=task/parent/inc-parent sessions=2 worker_sessions=0 worker_messages=0", a.ErrandID, mid, receipt.ID)
}

func TestErrandIndependentAttemptsOnSameCheckout(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		bbrief := f.brief
		bbrief.RequestID = "second"
		other, _, err := f.store.Reserve(ctx, f.origin, bbrief, f.profile)
		require.NoError(t, err)
		require.Equal(t, a.EnvironmentID, other.EnvironmentID)
		require.NotEqual(t, a.ExecutionID, other.ExecutionID)
		require.NotEqual(t, a.StreamID, other.StreamID)
		require.NotEqual(t, a.SubmissionID, other.SubmissionID)
		for _, x := range []errands.Attempt{a, other} {
			require.NoError(t, f.store.BeginAllocation(ctx, x))
		}
		binding := errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}
		require.NoError(t, f.store.Bind(ctx, a, binding))
		differentService := binding
		differentService.ServiceInvocation = "second"
		require.Error(t, f.store.Bind(ctx, other, differentService))
		require.NoError(t, f.store.Start(ctx, a))
		invalid := a
		invalid.StreamID = other.StreamID
		require.ErrorIs(t, f.store.RecordFrame(ctx, invalid, outputEvent(invalid, 1, "crossed")), errands.ErrUnavailable)
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "first")))
		require.ErrorIs(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "replacement")), errands.ErrConflict)
		p, err := f.store.Read(ctx, f.origin, other.ErrandID, 0, 1)
		require.NoError(t, err)
		require.Empty(t, p.Output)
	})
}

func outputEvent(a errands.Attempt, seq uint64, text string) streams.AgentEvent {
	return streams.AgentEvent{Type: streams.EventTypeMessageChunk, Text: text, DeliveryStreamID: a.StreamID, DeliverySubmissionID: a.SubmissionID, DeliverySequence: seq}
}
