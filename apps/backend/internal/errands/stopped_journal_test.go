package errands_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/scope"
	"github.com/stretchr/testify/require"
)

type journalRuntime struct {
	heldErrandLaunch
	fault string
}

func (rt *journalRuntime) ReadStoppedJournal(_ context.Context, a errands.Attempt, _ errands.Boundary, after uint64) (journal.ReplayPage, error) {
	stream := journal.Stream{SessionID: "errand:" + a.ErrandID + ":" + a.ID, IncarnationID: a.ID, HarnessGeneration: 1, StreamID: a.StreamID, HighWater: 2}
	page := journal.ReplayPage{Stream: stream}
	if after >= stream.HighWater {
		return page, nil
	}
	event := outputEvent(a, after+1, "after candidate")
	payload, err := json.Marshal(event)
	if err != nil {
		return page, err
	}
	entry := journal.Event{SessionID: stream.SessionID, IncarnationID: a.ID, HarnessGeneration: 1, StreamID: a.StreamID, Sequence: after + 1, SubmissionID: a.SubmissionID, Type: event.Type, Payload: payload}
	if after == 1 {
		switch rt.fault {
		case "missing tail":
			return page, nil
		case "gap":
			entry.Sequence++
		case "wrong owner":
			entry.IncarnationID = "successor"
		case "wrong submission":
			entry.SubmissionID = "successor"
		}
	}
	page.Events = []journal.Event{entry}
	return page, nil
}

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryCandidatePrecedesJournalTail(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		defer checkOutcome(t, "errand_projection_gaps_total", "", 2)()
		defer checkOutcome(t, "errand_stop_total", "unconfirmed", 1)()
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		b := errands.Boundary{Manager: "manager", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		require.NoError(t, f.store.Bind(ctx, a, b))
		require.NoError(t, f.store.Start(ctx, a))
		require.NoError(t, f.store.RecordReport(ctx, scope.ErrandPrincipal{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, SubmissionID: a.SubmissionID, AllocationToken: a.Token}, types.ErrandReport{Outcome: "succeeded", Summary: "candidate", Evidence: []string{"original"}}))
		rt := &journalRuntime{heldErrandLaunch: heldErrandLaunch{last: errands.Work{Attempt: a}, boundary: b}}
		for _, fault := range []string{"missing tail", "gap", "wrong owner", "wrong submission"} {
			store, err := errands.NewStore(f.reopen())
			require.NoError(t, err)
			rt.fault = fault
			require.Error(t, store.StopWriter(ctx, a, rt))
			detail, err := store.Read(ctx, f.origin, a.ErrandID, 0, 10)
			require.NoError(t, err)
			require.Nil(t, detail.Stop)
			require.Len(t, detail.Output, 1)
			require.Empty(t, detail.ReturnState)
			require.Equal(t, "stop_unconfirmed", detail.State)
		}
		store, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		rt.fault = ""
		stop := store.StartWorkers(ctx, rt, logger.Default())
		t.Cleanup(func() { require.NoError(t, stop()) })
		require.Eventually(t, func() bool {
			d, err := store.Read(ctx, f.origin, a.ErrandID, 0, 10)
			return err == nil && d.State == "succeeded" && d.Stop != nil && d.Stop.FinalCursor == 2 && len(d.Output) == 2 && d.ReturnState == "pending"
		}, 4*time.Second, 20*time.Millisecond)
	})
}
