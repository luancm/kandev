package lifecycle

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kandev/kandev/internal/agent/settings/models"
	"github.com/kandev/kandev/internal/errands"
)

func visibleErrandProfile(p *models.AgentProfile, workspace string) bool {
	return p != nil && p.Enabled && p.DeletedAt == nil && (p.WorkspaceID == "" || p.WorkspaceID == workspace)
}

// IDs take precedence over names. A name resolves only once in the caller's
// visible catalog, before the launch pins and rechecks the concrete profile ID.
func (r *StoreProfileResolver) errandProfileID(ctx context.Context, workspace, selector string) (string, error) {
	p, err := r.store.GetAgentProfile(ctx, selector)
	if err == nil {
		if !visibleErrandProfile(p, workspace) {
			return "", errands.ErrUnavailable
		}
		return p.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	agents, err := r.store.ListAgents(ctx)
	if err != nil {
		return "", err
	}
	found := ""
	for _, agent := range agents {
		if agent.WorkspaceID != nil && *agent.WorkspaceID != workspace {
			continue
		}
		profiles, err := r.store.ListAgentProfiles(ctx, agent.ID)
		if err != nil {
			return "", err
		}
		for _, p := range profiles {
			if p.Name != selector || !visibleErrandProfile(p, workspace) {
				continue
			}
			if found != "" {
				return "", errands.ErrConflict
			}
			found = p.ID
		}
	}
	if found == "" {
		return "", errands.ErrUnavailable
	}
	return found, nil
}
