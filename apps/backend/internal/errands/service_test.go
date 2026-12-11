package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

type heldErrandLaunch struct {
	work     chan errands.Work
	resume   chan struct{}
	prompt   chan struct{}
	reject   error
	boundary errands.Boundary
	last     errands.Work
}

func (h *heldErrandLaunch) AllocateErrand(ctx context.Context, w errands.Work) (errands.Boundary, error) {
	h.last = w
	select {
	case h.work <- w:
	case <-ctx.Done():
		return errands.Boundary{}, ctx.Err()
	}
	select {
	case <-h.resume:
		return h.boundary, h.reject
	case <-ctx.Done():
		return errands.Boundary{}, ctx.Err()
	}
}
func (h *heldErrandLaunch) PromptErrand(ctx context.Context, _ errands.Work, admit func(context.Context) error) error {
	if err := admit(ctx); err != nil {
		return err
	}
	close(h.prompt)
	return nil
}
func (h *heldErrandLaunch) StopWriter(_ context.Context, id, token string, expected types.WriterBoundary) (types.WriterStatus, error) {
	return types.WriterStatus{ExecutionID: id, AllocationToken: token, AttemptID: h.last.ID, Stopped: true, PlacementClosed: true, StartsDrained: true, Empty: true, Boundary: h.boundary}, nil
}
func (h *heldErrandLaunch) ReleaseWriter(context.Context, errands.Attempt, types.WriterBoundary) error {
	return nil
}

// TestErrandHostWorktree holds an allocated fixture at readiness to exercise
// service-owned cancellation and identical retry with a real SQL generation.
func TestErrandHostWorktree(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		h := &heldErrandLaunch{work: make(chan errands.Work), resume: make(chan struct{}), prompt: make(chan struct{}), boundary: errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}}
		qualify := func(context.Context, string, string, errands.Profile) (errands.Profile, error) { return f.profile, nil }
		first, err := f.store.Admit(ctx, f.origin, f.brief, qualify)
		require.NoError(t, err)
		shutdown := f.store.StartWorkers(ctx, h, logger.Default())
		t.Cleanup(func() { require.NoError(t, shutdown()) })
		var work errands.Work
		select {
		case work = <-h.work:
		case <-time.After(5 * time.Second):
			t.Fatal("worker never reached held allocation")
		}
		replay, err := f.store.Admit(ctx, f.origin, f.brief, nil)
		require.NoError(t, err)
		require.Equal(t, first.ID, replay.ID)
		require.True(t, replay.Replayed)
		d, err := f.store.Cancel(ctx, f.origin, first.ID)
		require.NoError(t, err)
		require.Nil(t, d.Stop)
		close(h.resume)
		require.Eventually(t, func() bool {
			d, err := f.store.Get(ctx, f.origin, first.ID)
			return err == nil && d.Stop != nil && d.Stop.AttemptID == work.ID && d.State == "cancelled"
		}, 8*time.Second, 50*time.Millisecond)
		select {
		case <-h.prompt:
			t.Fatal("late launch admitted a prompt")
		default:
		}
	})
}

func TestErrandCancelBeforeAllocationCall(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		if f.pool.Writer().DriverName() != "sqlite3" {
			t.Skip("SQLite trigger controls the interleaving")
		}
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.pool.Writer().Exec(`CREATE TRIGGER cancel_claimed AFTER UPDATE OF phase ON errand_attempts WHEN NEW.phase='allocating' BEGIN UPDATE errands SET state='stopping',intent='cancelled',report='{"outcome":"cancelled","summary":"Cancelled"}' WHERE id=NEW.errand_id; END`)
		require.NoError(t, err)
		runtime := &heldErrandLaunch{work: make(chan errands.Work, 1)}
		stop := f.store.StartWorkers(ctx, runtime, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		require.Eventually(t, func() bool {
			d, err := f.store.Get(ctx, f.origin, a.ErrandID)
			return err == nil && d.State == "cancelled" && d.Stop != nil && d.Stop.Class == "no_allocation"
		}, 3*time.Second, 30*time.Millisecond)
		require.Empty(t, runtime.work)
		require.NoError(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID))
	})
}

func TestErrandAllocationRefusedBeforeCreate(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		runtime := &heldErrandLaunch{work: make(chan errands.Work, 1), resume: make(chan struct{}), reject: errands.ErrNotAllocated}
		close(runtime.resume)
		stop := f.store.StartWorkers(ctx, runtime, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		require.Eventually(t, func() bool {
			d, err := f.store.Get(ctx, f.origin, a.ErrandID)
			return err == nil && d.State == "failed" && d.Stop != nil && d.Stop.Class == "no_allocation"
		}, 3*time.Second, 30*time.Millisecond)
		require.NoError(t, f.store.FenceTaskCleanup(ctx, f.origin.TaskID))
	})
}

func (h *heldErrandLaunch) ReadStoppedJournal(_ context.Context, a errands.Attempt, _ errands.Boundary, _ uint64) (journal.ReplayPage, error) {
	return journal.ReplayPage{Stream: journal.Stream{SessionID: "errand:" + a.ErrandID + ":" + a.ID, IncarnationID: a.ID, HarnessGeneration: 1, StreamID: a.StreamID, HighWater: 0}}, nil
}
