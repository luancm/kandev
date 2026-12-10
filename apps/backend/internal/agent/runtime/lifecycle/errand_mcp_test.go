package lifecycle

import (
	mcpscope "github.com/kandev/kandev/internal/mcp/scope"
	"github.com/stretchr/testify/require"
	"testing"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandStreamToolPolicy(t *testing.T) {
	inner := &recordingMCPHandler{}
	sm := newMCPStreamManager(t, inner, nil)
	current := true
	sm.isExecutionCurrent = func(*AgentExecution) bool { return current }
	e := &AgentExecution{ID: "worker", Owner: ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "errand", AttemptID: "one", AllocationToken: "allocation"}}
	e.setMetadataValue(initialDeliverySubmissionIDMetadataKey, "submission")
	e.setDeliverySubmissionID("submission")
	h := sm.mcpHandlerFor(e)
	msg := mcpRequest(t, nil)
	_, err := h.Dispatch(t.Context(), msg)
	require.NoError(t, err)
	require.Zero(t, inner.calls)
	msg.Action = "mcp.complete_errand"
	_, err = h.Dispatch(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, 1, inner.calls)
	p, ok := mcpscope.ErrandPrincipalFromContext(inner.gotCtx)
	require.True(t, ok)
	require.Equal(t, mcpscope.ErrandPrincipal{ErrandID: "errand", AttemptID: "one", AllocationToken: "allocation", ExecutionID: "worker", SubmissionID: "submission"}, p)
	e.setDeliverySubmissionID("later")
	_, err = h.Dispatch(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, 1, inner.calls)
	e.setDeliverySubmissionID("submission")
	current = false
	_, err = h.Dispatch(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, 1, inner.calls)
}
