package process

import (
	"testing"

	"github.com/kandev/kandev/internal/agentctl/server/config"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/pkg/agent"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandInstancePolicy(t *testing.T) {
	binding := types.ErrandAttempt{ErrandID: "errand", AttemptID: "one", AllocationToken: "allocation", SubmissionID: "submission"}
	cfg, err := (&config.Config{}).NewInstanceConfig(43210, &config.InstanceOverrides{InstanceID: "execution", ScopedMCPRoutes: true, ErrandAttempt: &binding, AgentType: "codex-acp", Protocol: agent.ProtocolACP})
	require.NoError(t, err)
	require.Equal(t, binding, *cfg.ErrandAttempt)
	binding.AttemptID = "later"
	require.Equal(t, "one", cfg.ErrandAttempt.AttemptID)
	cfg.WorkDir = t.TempDir()
	cfg.AutoApprovePermissions = true
	cfg.PreferACPV2 = true
	m := &Manager{cfg: cfg, logger: newTestLogger(t)}
	require.Zero(t, m.requestedACPProtocolVersion())
	require.False(t, m.adapterAutoApprove())
	servers, err := m.MCPServersForSession([]types.McpServer{{Name: "ordinary"}})
	require.NoError(t, err)
	require.Len(t, servers, 1)
	require.Equal(t, "errand_report", servers[0].Name)
	configured, err := m.adapterMCPServers()
	require.NoError(t, err)
	require.Len(t, configured, 1)
	require.Equal(t, servers[0].URL, configured[0].URL)
	require.Equal(t, servers[0].Headers, configured[0].Headers)
}

// A receiver binding alone cannot authorize an ordinary process launch.
func TestErrandStartRequiresProtectedLaunch(t *testing.T) {
	cfg, err := (&config.Config{}).NewInstanceConfig(43210, &config.InstanceOverrides{
		InstanceID: "execution", ScopedMCPRoutes: true, AgentType: "codex-acp", Protocol: agent.ProtocolACP,
		ErrandAttempt: &types.ErrandAttempt{ErrandID: "errand", AttemptID: "attempt", SubmissionID: "submission", AllocationToken: "allocation"},
	})
	require.NoError(t, err)
	cfg.AgentArgs = fixtureArgs()
	cfg.WorkDir = t.TempDir()
	mgr := NewManager(cfg, newTestLogger(t))
	t.Cleanup(func() { _ = mgr.StopForTeardown(t.Context()) })
	require.ErrorContains(t, mgr.Start(t.Context()), "protected launch")
	require.Zero(t, mgr.ProcessGeneration())
}
