package config

import "github.com/kandev/kandev/pkg/agent"

func (c *InstanceConfig) QualifiedCodexReceiver() bool {
	return c.Protocol == agent.ProtocolACP && c.AgentType == "codex-acp" && !c.ShellEnabled && c.ScopedInstanceAuth && c.ScopedMCPRoutes && c.LaunchWrapper.IsZero() && len(c.ContinueArgs) == 0 && c.ProviderGatewayAuth == nil && c.AuthPolicy == nil
}
