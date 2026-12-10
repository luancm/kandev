package instance

import (
	"context"
	"testing"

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
