package instance

import (
	"context"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/stretchr/testify/require"
)

type retainedWriterProcess struct {
	fakeProcessManager
	b types.WriterBoundary
}

func (p *retainedWriterProcess) WriterBoundary(string) (types.WriterBoundary, bool, error) {
	return p.b, p.stopped, nil
}

func (*retainedWriterProcess) ReleaseWriter(context.Context, string, types.WriterBoundary) error {
	return nil
}

func TestErrandRecoveryRefusesGenericInstanceDeletion(t *testing.T) {
	m := newConcurrencyTestManager(t, 1)
	p := &retainedWriterProcess{}
	inst := &Instance{ID: "worker", Status: "running", writerToken: "token", manager: p, server: &fakeHTTPServer{}}
	m.instances[inst.ID] = inst
	require.ErrorIs(t, m.StopInstance(t.Context(), inst.ID), ErrInstanceBusy)
	require.Zero(t, p.stopCalls)
}

func TestErrandRecoveryChangedManagerPreservesWriter(t *testing.T) {
	m := newConcurrencyTestManager(t, 1)
	b := types.WriterBoundary{Boot: "boot", Manager: "current", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
	p := &retainedWriterProcess{b: b}
	inst := &Instance{ID: "worker", Status: "running", writerToken: "token", manager: p, server: &fakeHTTPServer{}}
	m.instances[inst.ID] = inst
	old := b
	old.Manager = "previous"
	_, err := m.StopWriter(t.Context(), inst.ID, "token", old)
	require.ErrorIs(t, err, ErrWriterUnavailable)
	require.Zero(t, p.stopCalls)
}

func TestErrandRecoveryStoppedJournalBoundary(t *testing.T) {
	m := newConcurrencyTestManager(t, 1)
	b := types.WriterBoundary{Boot: "boot", Manager: "current", SliceInvocation: "slice", ServiceInvocation: "service", Device: 3, DirectoryInode: 21, EventsInode: 22}
	p := &replayWriterProcess{retainedWriterProcess: retainedWriterProcess{b: b}}
	inst := &Instance{ID: "worker", writerToken: "token", manager: p}
	m.instances[inst.ID] = inst
	req := types.WriterJournalRequest{ExecutionID: inst.ID, Boundary: b}
	_, err := m.ReadStoppedJournal(t.Context(), inst.ID, "token", req)
	require.Error(t, err)
	inst.portReleased = true
	_, err = m.ReadStoppedJournal(t.Context(), inst.ID, "token", req)
	require.Error(t, err)
	p.stopped = true
	_, err = m.ReadStoppedJournal(t.Context(), inst.ID, "foreign", req)
	require.Error(t, err)
	other := req
	other.Boundary.Manager = "foreign"
	_, err = m.ReadStoppedJournal(t.Context(), inst.ID, "token", other)
	require.Error(t, err)
	require.Zero(t, p.reads)
	_, err = m.ReadStoppedJournal(t.Context(), inst.ID, "token", req)
	require.NoError(t, err)
	require.Equal(t, 1, p.reads)
}

type replayWriterProcess struct {
	retainedWriterProcess
	reads int
}

func (p *replayWriterProcess) ReadStoppedJournal(context.Context, types.WriterJournalRequest) (journal.ReplayPage, error) {
	p.reads++
	return journal.ReplayPage{}, nil
}
