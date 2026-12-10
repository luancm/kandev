package errands_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type retainedRuntime struct {
	heldErrandLaunch
	recovered chan errands.Work
	failOnce  atomic.Bool
}

func (r *retainedRuntime) RecoverErrand(_ context.Context, w errands.Work, b errands.Boundary) (errands.Boundary, error) {
	if r.failOnce.Swap(false) {
		return errands.Boundary{}, errands.ErrUnavailable
	}
	r.recovered <- w
	return b, nil
}

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryOriginalAttempt(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		boundary := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
		require.NoError(t, f.store.Bind(ctx, a, boundary))
		require.NoError(t, f.store.Start(ctx, a))
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "original")))
		reopened, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		rt := &retainedRuntime{heldErrandLaunch: heldErrandLaunch{work: make(chan errands.Work, 1), prompt: make(chan struct{})}, recovered: make(chan errands.Work, 1)}
		rt.failOnce.Store(true)
		core, logs := observer.New(zap.WarnLevel)
		log, err := logger.NewFromZap(zap.New(core))
		require.NoError(t, err)
		db := f.pool.Writer()
		var selection string
		require.NoError(t, db.Get(&selection, "SELECT selection FROM errand_attempts"))
		db.MustExec("UPDATE errand_attempts SET selection='invalid'")
		stop := reopened.StartWorkers(ctx, rt, log)
		t.Cleanup(func() { require.NoError(t, stop()) })
		require.Eventually(t, func() bool { return logs.Len() > 0 }, 3*time.Second, 10*time.Millisecond)
		db.MustExec(db.Rebind("UPDATE errand_attempts SET selection=?"), selection)
		require.Eventually(t, func() bool {
			d, err := reopened.Get(ctx, f.origin, a.ErrandID)
			return err == nil && d.State == "stop_unconfirmed" && d.RecoveryReason == "writer_unavailable"
		}, 4*time.Second, 10*time.Millisecond)
		select {
		case w := <-rt.recovered:
			require.Equal(t, a.ID, w.ID)
			require.Equal(t, a.StreamID, w.StreamID)
			require.Equal(t, a.SubmissionID, w.SubmissionID)
			require.Equal(t, a.ExecutionID, w.ExecutionID)
			require.Equal(t, a.Generation, w.Generation)
			require.NoError(t, reopened.RecordFrame(ctx, w.Attempt, outputEvent(a, 1, "original")))
			require.NoError(t, reopened.RecordFrame(ctx, w.Attempt, outputEvent(a, 2, "continued")))
			page, err := reopened.Read(ctx, f.origin, a.ErrandID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Output, 2)
		case <-time.After(7 * time.Second):
			t.Fatal("reopened service did not reattach the original attempt")
		}
		require.Eventually(t, func() bool {
			d, err := reopened.Get(ctx, f.origin, a.ErrandID)
			return err == nil && d.State == "running" && d.RecoveryReason == ""
		}, 2*time.Second, 10*time.Millisecond)
		require.Empty(t, rt.work)
		select {
		case <-rt.prompt:
			t.Fatal("recovery dispatched a new prompt")
		default:
		}
	})
}

type allocationRecovery struct {
	heldErrandLaunch
	available atomic.Bool
	statusErr error
}

// A lost create reply leaves a real allocation without a SQL boundary.
func (rt *allocationRecovery) AllocateErrand(ctx context.Context, w errands.Work) (errands.Boundary, error) {
	_, err := rt.heldErrandLaunch.AllocateErrand(ctx, w)
	return errands.Boundary{}, err
}

func (rt *allocationRecovery) RecoverErrand(_ context.Context, _ errands.Work, _ errands.Boundary) (errands.Boundary, error) {
	if !rt.available.Load() {
		return errands.Boundary{}, rt.statusErr
	}
	return rt.boundary, nil
}

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryBeforePrompt(t *testing.T) {
	for _, stage := range []string{"unknown-allocation", "lost-create-reply", "retained-allocation", "bound"} {
		t.Run(stage, func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				ctx := t.Context()
				brief := f.brief
				brief.RequestID = stage
				a, _, err := f.store.Reserve(ctx, f.origin, brief, f.profile)
				require.NoError(t, err)
				if stage != "lost-create-reply" {
					require.NoError(t, f.store.BeginAllocation(ctx, a))
				}
				b := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: stage, ServiceInvocation: stage, Device: 3, DirectoryInode: 21, EventsInode: 22}
				if stage == "bound" {
					require.NoError(t, f.store.Bind(ctx, a, b))
				}
				rt := &allocationRecovery{statusErr: errands.ErrUnavailable, heldErrandLaunch: heldErrandLaunch{last: errands.Work{Attempt: a}, work: make(chan errands.Work, 1), prompt: make(chan struct{}), boundary: b}}
				unknown := stage == "unknown-allocation" || stage == "lost-create-reply"
				rt.available.Store(!unknown)
				wantReason := "writer_unavailable"
				if stage == "lost-create-reply" {
					rt.resume = make(chan struct{})
					close(rt.resume)
					rt.reject = errands.ErrUnavailable
					rt.statusErr = types.ErrWriterIdentityUnverified
					wantReason = "writer_identity_unverified"
				}
				reopened, err := errands.NewStore(f.reopen())
				require.NoError(t, err)
				stop := reopened.StartWorkers(ctx, rt, logger.Default())
				t.Cleanup(func() { require.NoError(t, stop()) })
				require.Eventually(t, func() bool {
					d, err := reopened.Get(ctx, f.origin, a.ErrandID)
					if err != nil {
						return false
					}
					if unknown {
						return d.State == "stop_unconfirmed" && d.Stop == nil && d.RecoveryReason == wantReason
					}
					return d.State == "failed" && d.Stop != nil && d.Stop.AttemptID == a.ID && d.Stop.Boundary == b
				}, 5*time.Second, 30*time.Millisecond)
				if unknown {
					summaries, err := f.store.ReadTaskSummaries(ctx, errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}, []string{a.ErrandID})
					require.NoError(t, err)
					require.Len(t, summaries, 1)
					require.Equal(t, wantReason, summaries[0].RecoveryReason)
					rt.available.Store(true)
					require.Eventually(t, func() bool {
						d, err := reopened.Get(ctx, f.origin, a.ErrandID)
						return err == nil && d.RecoveryReason == "" && d.Stop != nil && d.Stop.AttemptID == a.ID && d.Stop.Boundary == b
					}, 5*time.Second, 30*time.Millisecond)
				}
				if stage == "lost-create-reply" {
					require.Len(t, rt.work, 1)
					require.Equal(t, a.ID, (<-rt.work).ID)
				} else {
					require.Empty(t, rt.work)
				}
				select {
				case <-rt.prompt:
					t.Fatal("recovery replayed a prompt")
				default:
				}
			})
		})
	}
}

func TestErrandUpgradeBackfillsRecoveryReason(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		db := f.pool.Writer()
		db.MustExec("ALTER TABLE errands DROP COLUMN recovery_reason")
		db.MustExec(db.Rebind("UPDATE errands SET state='stop_unconfirmed' WHERE id=?"), a.ErrandID)
		for range 2 {
			store, err := errands.NewStore(f.reopen())
			require.NoError(t, err)
			d, err := store.Get(ctx, f.origin, a.ErrandID)
			require.NoError(t, err)
			require.Equal(t, "writer_stop_unverified", d.RecoveryReason)
		}
	})
}
