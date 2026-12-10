package lifecycle

import (
	"testing"

	agentctl "github.com/kandev/kandev/internal/agent/runtime/agentctl"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoverySkipsOrdinaryCorrelation(t *testing.T) {
	worker := &agentctl.InstanceInfo{ID: "worker", SessionID: "errand:e:a", ScopedInstanceAuth: true}
	ordinary := &agentctl.InstanceInfo{ID: "ordinary", SessionID: "session"}
	for _, records := range [][]*models.ExecutorRunning{nil, {{SessionID: worker.SessionID, AgentExecutionID: worker.ID}}} {
		result := CorrelateRecoveryInstances(append(records, &models.ExecutorRunning{SessionID: "session", AgentExecutionID: "ordinary"}), []*agentctl.InstanceInfo{worker, ordinary})
		require.Empty(t, result.ToStop)
		require.Equal(t, map[string]*agentctl.InstanceInfo{"session": ordinary}, result.Winners)
	}
}
