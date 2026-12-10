package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

type retainedRuntime struct {
	heldErrandLaunch
	recovered chan errands.Work
}

func (r *retainedRuntime) RecoverErrand(_ context.Context, w errands.Work, b errands.Boundary) (errands.Boundary, error) {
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
		stop := reopened.StartWorkers(ctx, rt, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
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
		case <-time.After(3 * time.Second):
			t.Fatal("reopened service did not reattach the original attempt")
		}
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
	available bool
}

func (rt *allocationRecovery) RecoverErrand(_ context.Context, _ errands.Work, _ errands.Boundary) (errands.Boundary, error) {
	if !rt.available {
		return errands.Boundary{}, errands.ErrUnavailable
	}
	return rt.boundary, nil
}

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryBeforePrompt(t *testing.T) {
	for _, stage := range []string{"unknown-allocation", "retained-allocation", "bound"} {
		t.Run(stage, func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				ctx := t.Context()
				brief := f.brief
				brief.RequestID = stage
				a, _, err := f.store.Reserve(ctx, f.origin, brief, f.profile)
				require.NoError(t, err)
				require.NoError(t, f.store.BeginAllocation(ctx, a))
				b := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: stage, ServiceInvocation: stage, Device: 3, DirectoryInode: 21, EventsInode: 22}
				if stage == "bound" {
					require.NoError(t, f.store.Bind(ctx, a, b))
				}
				rt := &allocationRecovery{heldErrandLaunch: heldErrandLaunch{last: errands.Work{Attempt: a}, work: make(chan errands.Work, 1), prompt: make(chan struct{}), boundary: b}, available: stage != "unknown-allocation"}
				reopened, err := errands.NewStore(f.reopen())
				require.NoError(t, err)
				stop := reopened.StartWorkers(ctx, rt, logger.Default())
				t.Cleanup(func() { require.NoError(t, stop()) })
				require.Eventually(t, func() bool {
					d, err := reopened.Get(ctx, f.origin, a.ErrandID)
					if err != nil {
						return false
					}
					if stage == "unknown-allocation" {
						return d.State == "stop_unconfirmed" && d.Stop == nil
					}
					return d.State == "failed" && d.Stop != nil && d.Stop.AttemptID == a.ID && d.Stop.Boundary == b
				}, 5*time.Second, 30*time.Millisecond)
				require.Empty(t, rt.work)
				select {
				case <-rt.prompt:
					t.Fatal("recovery replayed a prompt")
				default:
				}
			})
		})
	}
}
