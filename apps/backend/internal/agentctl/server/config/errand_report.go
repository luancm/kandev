package config

import (
	"errors"

	"github.com/kandev/kandev/internal/agentctl/types"
)

// ErrandReportServer returns the worker's one local MCP capability. Its
// credential is independent of the instance control credential.
func (cfg *InstanceConfig) ErrandReportServer() (types.McpServer, error) {
	b := cfg.ErrandAttempt
	if b == nil || b.ErrandID == "" || b.AttemptID == "" || b.AllocationToken == "" || b.SubmissionID == "" || cfg.errandReportToken == "" || cfg.InstanceID == "" || !cfg.ScopedMCPRoutes || cfg.Port <= 0 {
		return types.McpServer{}, errors.New("errand report capability is unbound")
	}
	endpoint, err := MCPServerURLForInstance("127.0.0.1", cfg.Port, cfg.InstanceID, true, "/mcp")
	if err != nil {
		return types.McpServer{}, err
	}
	return types.McpServer{Name: "errand_report", URL: endpoint, Type: "http", Headers: map[string]string{"Authorization": "Bearer " + cfg.errandReportToken}}, nil
}
