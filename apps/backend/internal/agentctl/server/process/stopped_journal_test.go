package process

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/server/config"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryStoppedJournalOwner(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "delivery.bbolt")
	req := types.WriterJournalRequest{ExecutionID: "execution", SessionID: "errand:e:a", AttemptID: "a", SubmissionID: "prompt", StreamID: "stream", HarnessGeneration: 1}
	cfg := &config.InstanceConfig{WriterAllocationToken: "allocation", InstanceID: req.ExecutionID, SessionID: req.SessionID, DeliveryStreamID: req.StreamID, DeliveryIncarnationID: req.AttemptID, DeliveryHarnessGeneration: 1, DurableJournalPath: path, ErrandAttempt: &types.ErrandAttempt{ErrandID: "e", AttemptID: "a", SubmissionID: "prompt", AllocationToken: "allocation"}}
	mgr := NewManager(cfg, newTestLogger(t))
	t.Cleanup(func() { require.NoError(t, mgr.closeDeliveryJournal()) })
	log, err := mgr.DeliveryJournal()
	require.NoError(t, err)
	frame := journal.Event{SessionID: req.SessionID, IncarnationID: req.AttemptID, StreamID: req.StreamID, HarnessGeneration: 1, SubmissionID: "prompt", Type: "message", Payload: []byte(`{"type":"message"}`)}
	_, err = log.Append(ctx, frame)
	require.NoError(t, err)
	require.NoError(t, log.Compact(ctx))
	_, err = mgr.ReadStoppedJournal(ctx, req)
	require.Error(t, err)
	mgr.writer.identity = types.WriterBoundary{Boot: "boot", Manager: "manager", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}
	mgr.writer.stopped = true
	mgr.wg.Add(1)
	deadline, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	stopErr := mgr.StopForTeardown(deadline)
	cancel()
	// The last producer can still commit its tail after a bounded drain expires.
	_, appendErr := log.Append(ctx, frame)
	mgr.wg.Done()
	require.ErrorIs(t, stopErr, context.DeadlineExceeded)
	require.NoError(t, appendErr)
	require.NoError(t, os.Rename(path, path+".temporarily-unavailable"))
	require.Error(t, mgr.StopForTeardown(ctx))
	require.NoError(t, os.WriteFile(path, []byte("replacement"), 0600))
	require.Error(t, mgr.StopForTeardown(ctx), "replacement cannot authenticate the retained journal")
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Rename(path+".temporarily-unavailable", path))
	require.NoError(t, mgr.StopForTeardown(ctx))
	t.Cleanup(func() { require.NoError(t, mgr.stoppedJournal.Close()) })
	page, err := mgr.ReadStoppedJournal(ctx, req)
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Stream.HighWater)
	require.Len(t, page.Events, 1)
	for _, change := range []func(*types.WriterJournalRequest){
		func(r *types.WriterJournalRequest) { r.ExecutionID = "foreign" },
		func(r *types.WriterJournalRequest) { r.AttemptID = "foreign" },
		func(r *types.WriterJournalRequest) { r.StreamID = "foreign" },
		func(r *types.WriterJournalRequest) { r.SessionID = "foreign" },
		func(r *types.WriterJournalRequest) { r.SubmissionID = "foreign" },
		func(r *types.WriterJournalRequest) { r.HarnessGeneration++ },
	} {
		other := req
		change(&other)
		_, err = mgr.ReadStoppedJournal(ctx, other)
		require.ErrorIs(t, err, journal.ErrOwnerMismatch)
	}
	require.NoError(t, os.Rename(path, path+".retired"))
	_, err = mgr.ReadStoppedJournal(ctx, req)
	require.Error(t, err)
}
