package errands_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/stretchr/testify/require"
)

type lostRelease struct {
	writerControl
	stops, releases int
}

func (c *lostRelease) StopWriter(ctx context.Context, id, token string, expected types.WriterBoundary) (types.WriterStatus, error) {
	c.stops++
	return c.writerControl.StopWriter(ctx, id, token, expected)
}

func (c *lostRelease) ReleaseWriter(context.Context, errands.Attempt, types.WriterBoundary) error {
	c.releases++
	if c.releases == 1 {
		return errors.New("release reply lost")
	}
	return nil
}

// @covers AC-TASKS-ERRANDS-005.2
func TestErrandTerminalRaceAndLostStopAcknowledgment(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		b := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		require.NoError(t, f.store.Bind(ctx, a, b))
		require.NoError(t, f.store.Start(ctx, a))
		peer, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		gate := make(chan struct{})
		cancelDone := make(chan error, 1)
		reportDone := make(chan error, 1)
		go func() { <-gate; _, err := f.store.Cancel(ctx, f.origin, a.ErrandID); cancelDone <- err }()
		go func() {
			<-gate
			reportDone <- peer.RecordReport(ctx, scope.ErrandPrincipal{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, SubmissionID: a.SubmissionID, AllocationToken: a.Token}, types.ErrandReport{Outcome: "succeeded", Summary: "finished", Evidence: []string{"checked"}})
		}()
		close(gate)
		require.NoError(t, <-cancelDone)
		result := <-reportDone
		if result != nil {
			require.ErrorIs(t, result, errands.ErrConflict)
		}
		control := &lostRelease{writerControl: writerControl{status: types.WriterStatus{ExecutionID: a.ExecutionID, AttemptID: a.ID, AllocationToken: a.Token, Boundary: b, PlacementClosed: true, StartsDrained: true, Empty: true, Stopped: true}}}
		require.EqualError(t, peer.StopWriter(ctx, a, control), "release reply lost")
		reopened, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		before, err := reopened.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		if result == nil {
			require.Equal(t, "succeeded", before.State)
		} else {
			require.Equal(t, "cancelled", before.State)
		}
		require.NoError(t, reopened.StopWriter(ctx, a, control))
		require.Equal(t, 1, control.stops)
		require.Equal(t, 2, control.releases)
		after, err := reopened.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, before.Stop, after.Stop)
		require.Equal(t, before.Report, after.Report)
		var count int
		require.NoError(t, f.pool.Reader().Get(&count, "SELECT COUNT(*) FROM errand_returns"))
		require.Equal(t, 1, count)
	})
}
