package errands_test

import (
	"context"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

type writerControl struct {
	status  types.WriterStatus
	release func()
}

func (w writerControl) StopWriter(context.Context, string, string, types.WriterBoundary) (types.WriterStatus, error) {
	return w.status, nil
}
func (w writerControl) ReleaseWriter(context.Context, errands.Attempt, types.WriterBoundary) error {
	w.release()
	return nil
}

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandAttemptContainment(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		b := types.WriterBoundary{Boot: "boot", Manager: "manager", ServiceInvocation: "service", SliceInvocation: "slice", Device: 3, DirectoryInode: 21, EventsInode: 22}
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.NoError(t, f.store.Bind(ctx, a, b))
		status := types.WriterStatus{ExecutionID: a.ExecutionID, AttemptID: a.ID, AllocationToken: a.Token, Boundary: b, PlacementClosed: true, StartsDrained: true, Empty: true, Stopped: true}
		control := writerControl{status: status, release: func() { t.Fatal("unconfirmed stop released the runtime") }}
		control.status.AttemptID = "foreign"
		require.ErrorIs(t, f.store.StopWriter(ctx, a, control), errands.ErrUnconfirmed)
		d, err := f.store.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "stop_unconfirmed", d.State)
		require.Nil(t, d.Stop)
		control.status = status
		released := 0
		control.release = func() {
			other, err := errands.NewStore(f.reopen())
			require.NoError(t, err)
			got, err := other.Get(ctx, f.origin, a.ErrandID)
			require.NoError(t, err)
			require.Equal(t, "cancelled", got.State)
			require.NotNil(t, got.Stop)
			require.Equal(t, b, got.Stop.Boundary)
			released++
		}
		require.NoError(t, f.store.StopWriter(ctx, a, control))
		require.NoError(t, f.store.StopWriter(ctx, a, control))
		require.Equal(t, 1, released, "committed release acknowledgement survives stop replay")
	})
}

func (w writerControl) ReadStoppedJournal(_ context.Context, a errands.Attempt, _ errands.Boundary, _ uint64) (journal.ReplayPage, error) {
	return journal.ReplayPage{Stream: journal.Stream{SessionID: "errand:" + a.ErrandID + ":" + a.ID, IncarnationID: a.ID, HarnessGeneration: 1, StreamID: a.StreamID, HighWater: 0}}, nil
}
