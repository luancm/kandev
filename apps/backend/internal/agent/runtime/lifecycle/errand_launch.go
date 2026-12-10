package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kandev/kandev/internal/agentctl/server/workerdomain"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/subproc"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/task/models"
)

var errWriterContainment = errors.New("errand writer containment is unavailable")

type errandAdmission struct {
	store   *errands.Store
	attempt errands.Attempt
}

func (a *errandAdmission) AdmitExecution(ctx context.Context, owner ExecutionOwner) error {
	w, err := a.store.LaunchWork(ctx, a.attempt)
	if err != nil {
		return err
	}
	if owner != errandExecutionOwner(w) {
		return errands.ErrConflict
	}
	return nil
}

func errandExecutionOwner(w errands.Work) ExecutionOwner {
	return ExecutionOwner{Kind: ExecutionOwnerErrand, WorkspaceID: w.Origin.WorkspaceID, TaskID: w.Origin.TaskID, AgentProfileID: w.Profile.ID, CheckoutGeneration: w.Generation, ErrandID: w.ErrandID, AttemptID: w.ID, AllocationToken: w.Token}
}

func (m *Manager) errandStandalone() (*StandaloneExecutor, error) {
	backend, err := m.getExecutorBackend(legacyExecutorTypeLocalPC)
	if err != nil {
		return nil, err
	}
	standalone, ok := backend.(*StandaloneExecutor)
	if !ok {
		return nil, errWriterContainment
	}
	return standalone, nil
}

// AllocateErrand attaches directly to the pinned checkout. It never enters
// environment preparation or deploys project files into the parent's worktree.
func (m *Manager) AllocateErrand(ctx context.Context, w errands.Work) (types.WriterBoundary, error) {
	standalone, err := m.errandStandalone()
	if err != nil {
		return types.WriterBoundary{}, errors.Join(errands.ErrNotAllocated, err)
	}
	store := m.streamManager.errandFrames
	if store == nil {
		return types.WriterBoundary{}, errors.Join(errands.ErrNotAllocated, errWriterContainment)
	}
	admission := &errandAdmission{store, w.Attempt}
	req := &LaunchRequest{Owner: errandExecutionOwner(w), OwnerAdmission: admission, CandidateExecutionID: w.ExecutionID,
		AgentProfileID: w.Profile.ID, WorkspaceID: w.Origin.WorkspaceID, WorkspacePath: w.Path, TaskEnvironmentID: w.EnvironmentID,
		EnvironmentFinalized: true, ExecutorType: string(models.ExecutorTypeWorktree), InitialDeliverySubmissionID: w.SubmissionID,
		DeliveryStreamID: w.StreamID, DeliveryIncarnationID: w.ID, DeliveryHarnessGeneration: 1, StartAgent: true}
	if _, err = m.Launch(ctx, req); err != nil {
		return types.WriterBoundary{}, err
	}
	startErr := m.StartAgentProcess(ctx, w.ExecutionID)
	control, controlCtx, release, _, err := standalone.acquireControl(ctx)
	if err != nil {
		return types.WriterBoundary{}, errors.Join(startErr, err)
	}
	defer release()
	status, err := control.WriterStatus(controlCtx, w.ExecutionID, w.Token)
	if err != nil || status.AttemptID != w.ID || status.Stopped {
		return types.WriterBoundary{}, errors.Join(startErr, err, errWriterContainment)
	}
	return status.Boundary, startErr
}

func (m *Manager) launchErrand(ctx context.Context, req *LaunchRequest) (*AgentExecution, error) {
	admission, w, err := m.resolveErrandAdmission(ctx, req)
	if err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	if err := m.verifyErrandCheckout(ctx, w); err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	if m.executorAdmission != nil {
		ctx, err = m.executorAdmission(ctx, w.Origin.SessionID, "", "")
		if err != nil {
			return nil, errors.Join(errands.ErrNotAllocated, err)
		}
	}
	info, command, err := m.qualifiedErrandProfile(ctx, w.Origin.WorkspaceID, w.Profile.ID)
	if err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	agentConfig, err := m.resolveLaunchableAgent(info.AgentName)
	if err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	rt, err := m.errandStandalone()
	if err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	execReq := &ExecutorCreateRequest{
		InstanceID: w.ExecutionID, ProtectedCommand: command, ExecutorType: req.ExecutorType,
		AgentConfig: agentConfig, AgentProfileID: info.ProfileID, Protocol: "acp", WorkspaceID: w.Origin.WorkspaceID, WorkspacePath: w.Path,
		TaskEnvironmentID: w.EnvironmentID, SessionID: req.Owner.inventoryID(""), DurableJournalHostRoot: m.dataDir,
		DurableJournalOwnerID: req.Owner.inventoryID(""), DeliveryStreamID: w.StreamID, DeliveryIncarnationID: w.ID, DeliveryHarnessGeneration: 1,
		ErrandAttempt: &types.ErrandAttempt{ErrandID: w.ErrandID, AttemptID: w.ID, AllocationToken: w.Token, SubmissionID: w.SubmissionID},
		Metadata:      map[string]interface{}{initialDeliverySubmissionIDMetadataKey: w.SubmissionID, MetadataKeyExecutorType: req.ExecutorType},
	}
	release, err := m.admitExecutorCreation(ctx, string(models.ExecutorTypeWorktree), "")
	if err != nil {
		return nil, errors.Join(errands.ErrNotAllocated, err)
	}
	defer release()
	inst, err := rt.CreateInstance(ctx, execReq)
	if err != nil {
		return nil, err
	}
	if inst.InstanceID != w.ExecutionID || inst.RuntimeName != rt.Name() {
		return nil, errWriterContainment
	}
	e := inst.ToAgentExecution(execReq)
	e.SessionID = ""
	e.Owner = req.Owner
	e.OwnerAdmission = admission
	e.ExecutionProfileID = w.Profile.ID
	e.AgentCommand = command
	e.AgentArgs = []string{command}
	e.setDeliverySubmissionID(w.SubmissionID)
	e.suppressBootStatusMessage = true
	if err = m.registerAndPublishExecution(ctx, e, rt, inst, ""); err != nil {
		return nil, err
	}
	return e, nil
}

func (m *Manager) qualifiedErrandProfile(ctx context.Context, workspace, selector string) (*AgentProfileInfo, string, error) {
	resolver, ok := m.profileResolver.(*StoreProfileResolver)
	if !ok || workspace == "" || selector == "" {
		return nil, "", errWriterContainment
	}
	id, err := resolver.errandProfileID(ctx, workspace, selector)
	if err != nil {
		return nil, "", err
	}
	p, err := resolver.ResolveProfile(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if !errandProfileEligible(p) {
		return nil, "", fmt.Errorf("%w: unsupported profile", errWriterContainment)
	}
	command, err := workerdomain.InstalledCommand()
	return p, command, err
}

func errandProfileEligible(p *AgentProfileInfo) bool {
	if p == nil || p.ProfileID == "" || p.AgentName != codexACPAgentID || p.Model != "gpt-6.1-sol" {
		return false
	}
	if !errandUsesNativeProfile(p) || p.Mode != "" || len(p.ConfigOptions) != 0 {
		return false
	}
	for _, flag := range p.CLIFlags {
		if flag.Enabled {
			return false
		}
	}
	return len(p.EnvVars) == 0 && len(p.MCPSelectedServers) == 0 && !p.DangerouslySkipPermissions && !p.AutoApprove
}

func (m *Manager) verifyErrandCheckout(ctx context.Context, w errands.Work) error {
	if m.worktreeMgr == nil || len(w.Checkouts) == 0 {
		return errands.ErrUnavailable
	}
	root, err := filepath.EvalSymlinks(w.Path)
	if err != nil || root != w.Path || !filepath.IsAbs(root) {
		return errands.ErrUnavailable
	}
	for _, c := range w.Checkouts {
		if err := m.verifyErrandTree(ctx, w, c, root); err != nil {
			return err
		}
	}
	return nil
}

func errandUsesNativeProfile(p *AgentProfileInfo) bool {
	return !p.CLIPassthrough && p.CommandPrefix == "" && p.ProviderKind == "" && !p.AutoFallback && p.FallbackModel == ""
}

func (m *Manager) resolveErrandAdmission(ctx context.Context, req *LaunchRequest) (*errandAdmission, errands.Work, error) {
	admission, ok := req.OwnerAdmission.(*errandAdmission)
	if !ok || admission == nil || m.streamManager.errandFrames == nil || admission.store != m.streamManager.errandFrames {
		return nil, errands.Work{}, errWriterContainment
	}
	w, err := admission.store.LaunchWork(ctx, admission.attempt)
	if err != nil {
		return nil, errands.Work{}, err
	}
	if req.Owner != errandExecutionOwner(w) || req.CandidateExecutionID != w.ExecutionID || req.WorkspacePath != w.Path || req.TaskEnvironmentID != w.EnvironmentID {
		return nil, errands.Work{}, errWriterContainment
	}
	return admission, w, nil
}

func (m *Manager) verifyErrandTree(ctx context.Context, w errands.Work, c errands.Checkout, root string) error {
	tree, err := m.worktreeMgr.GetByID(ctx, c.Worktree)
	if err != nil {
		return err
	}
	if tree == nil || tree.Path != c.Path || tree.TaskEnvironmentID != w.EnvironmentID || tree.RepositoryID != c.Repository || tree.Branch != c.Branch || tree.TaskID != w.Origin.TaskID {
		return errands.ErrConflict
	}
	return verifyErrandTreePath(ctx, tree.Path, tree.Branch, tree.SourceClonePath, tree.RepositoryPath, root)
}

func verifyErrandTreePath(ctx context.Context, path, branch, repo, fallback, root string) error {
	physical, err := filepath.EvalSymlinks(path)
	if err != nil || physical != path || (physical != root && !strings.HasPrefix(physical, root+string(filepath.Separator))) {
		return errands.ErrUnavailable
	}

	if repo == "" {
		repo = fallback
	}
	if repo == "" {
		return errands.ErrUnavailable
	}
	if err = validateLocalRepositoryWorkspace(ctx, path, repo); err != nil {
		return err
	}
	cmd := subproc.NewGitCommand(ctx, "symbolic-ref", "--short", "HEAD")
	cmd.Dir = path
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != branch {
		return errands.ErrConflict
	}
	return nil
}
