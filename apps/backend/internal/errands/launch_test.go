package errands_test

import (
	"strings"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/types/streams"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-001.2
func TestErrandStartReturnsOriginalAdmission(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		defer checkOutcome(t, "errand_start_total", "start", 1)()
		defer checkOutcome(t, "errand_start_total", "replay", 1)()
		defer checkOutcome(t, "errand_start_total", "conflict", 1)()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		got, err := f.store.Admit(ctx, f.origin, f.brief, nil)
		require.NoError(t, err, "a lost start reply must be readable even if the provider is offline")
		require.Equal(t, a.ErrandID, got.ID)
		require.True(t, got.Replayed)
		changed := f.brief
		changed.Prompt += " different"
		_, err = f.store.Admit(ctx, f.origin, changed, nil)
		require.ErrorIs(t, err, errands.ErrConflict)
	})
}

// @covers AC-TASKS-ERRANDS-001.2
func TestErrandLaunchWorkFencedByCancellation(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.store.LaunchWork(ctx, a)
		require.ErrorIs(t, err, errands.ErrConflict)
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		work, err := f.store.LaunchWork(ctx, a)
		require.NoError(t, err)
		require.Equal(t, f.profile, work.Profile)
		require.Equal(t, "/fixture/checkout", work.Path)
		require.Equal(t, f.origin, work.Origin)
		_, err = f.store.Cancel(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		_, err = f.store.LaunchWork(ctx, a)
		require.ErrorIs(t, err, errands.ErrConflict)
	})
}

func TestErrandCleanupWithNoRemainingTask(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		require.NoError(t, f.store.FenceTaskCleanup(t.Context(), "deleted-task"))
	})
}

func TestErrandTurnWithoutReportRequiresStop(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		require.NoError(t, f.store.Bind(ctx, a, errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}))
		require.NoError(t, f.store.Start(ctx, a))
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, strings.Repeat("x", 70<<10))))
		event := outputEvent(a, 2, "finished")
		event.Type = streams.EventTypeComplete
		require.NoError(t, f.store.RecordFrame(ctx, a, event))
		d, err := f.store.Get(ctx, f.origin, a.ErrandID)
		require.NoError(t, err)
		require.Equal(t, "stopping", d.State)
		require.Nil(t, d.Stop)
		require.Nil(t, d.Report)
	})
}
