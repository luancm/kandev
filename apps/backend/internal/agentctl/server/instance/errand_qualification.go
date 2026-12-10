package instance

import (
	"errors"
	"strings"

	"github.com/kandev/kandev/internal/agentctl/server/workerdomain"
)

// validateWriterCreate checks the fixed standalone receiver before reserving an instance ID or port.
func validateWriterCreate(req *CreateRequest) error {
	if req.ErrandAttempt == nil && req.WriterAllocationToken == "" {
		return nil
	}
	if req.ErrandAttempt != nil {
		a := req.ErrandAttempt
		if !a.Valid() || req.SessionID != "errand:"+a.ErrandID+":"+a.AttemptID || req.TaskID != "" {
			return errors.New("errand writer containment is unavailable: incomplete owner binding")
		}
	}
	if req.ID == "" || req.AutoStart || req.Protocol != "acp" || req.AgentType != "codex-acp" || !req.ScopedInstanceAuth || !req.ScopedMCPRoutes {
		return errors.New("protected writer requires authenticated scoped control and a qualified profile")
	}
	if strings.TrimSpace(req.AgentCommand) == "" {
		return workerdomain.ErrProfile
	}
	return workerdomain.CheckCommand(req.AgentCommand)
}
