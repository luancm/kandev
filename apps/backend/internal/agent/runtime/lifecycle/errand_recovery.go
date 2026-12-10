package lifecycle

import (
	"context"
	"errors"

	agentctl "github.com/kandev/kandev/internal/agent/runtime/agentctl"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/task/models"
)

// RecoverErrand authenticates the retained writer and attaches only its journal.
// Reattachment does not initialize ACP or submit a prompt.
func (m *Manager) RecoverErrand(ctx context.Context, w errands.Work, expected errands.Boundary) (errands.Boundary, error) {
	rt, err := m.errandStandalone()
	if err != nil {
		return errands.Boundary{}, err
	}
	control, controlCtx, release, lease, err := rt.acquireControl(ctx)
	if err != nil {
		return errands.Boundary{}, err
	}
	defer release()
	status, err := control.WriterStatus(controlCtx, w.ExecutionID, w.Token)
	if err != nil {
		return errands.Boundary{}, err
	}
	if status.AttemptID != w.ID || !status.Boundary.Valid() || (expected.Valid() && expected != status.Boundary) {
		return errands.Boundary{}, errands.ErrUnconfirmed
	}
	// A crash during allocation precedes the durable prompt-admission gate.
	if !expected.Valid() {
		return status.Boundary, nil
	}
	if status.Stopped {
		return errands.Boundary{}, errands.ErrUnconfirmed
	}
	info, err := control.GetInstance(controlCtx, w.ExecutionID)
	if err != nil {
		return errands.Boundary{}, err
	}
	session := errandExecutionOwner(w).inventoryID("")
	if !matchesRetainedErrand(info, w, session) {
		return errands.Boundary{}, errands.ErrUnconfirmed
	}
	client := rt.errandInstanceClient(info, lease, session)
	return expected, m.attachRecoveredErrand(controlCtx, rt, w, expected, info, client)
}

func matchesRetainedErrand(info *agentctl.InstanceInfo, w errands.Work, session string) bool {
	return info != nil && info.ID == w.ExecutionID && info.SessionID == session &&
		info.WorkspacePath == w.Path && info.ScopedInstanceAuth && info.ScopedMCPRoutes
}

func (rt *StandaloneExecutor) errandInstanceClient(info *agentctl.InstanceInfo, lease *agentctl.RuntimeLease, session string) *agentctl.Client {
	opts := []agentctl.ClientOption{agentctl.WithExecutionID(info.ID), agentctl.WithSessionID(session), agentctl.WithScopedInstanceAuth(true), agentctl.WithBuiltinMCPScopedRoutes(true), agentctl.WithACPProtocolVersion(info.ACPProtocolVersion)}
	var client *agentctl.Client
	if lease != nil {
		client = lease.NewBoundInstanceClient(info.Port, rt.logger, opts...)
	} else {
		client = agentctl.NewClient(rt.host, info.Port, rt.logger, append(opts, agentctl.WithAuthToken(rt.authToken))...)
	}
	return client
}

func (m *Manager) attachRecoveredErrand(ctx context.Context, rt *StandaloneExecutor, w errands.Work, expected errands.Boundary, info *agentctl.InstanceInfo, client *agentctl.Client) error {
	e := recoveredErrandExecution(rt, w, info, client)
	descriptor, err := client.GetDeliveryStatus(ctx, w.StreamID)
	if err == nil {
		err = m.validateErrandRecovery(ctx, e, descriptor, w)
	}
	if err != nil {
		client.Close()
		if errors.Is(err, ErrDurableAdoptionIdentityMismatch) || errors.Is(err, ErrDeliveryRecoveryBlocked) {
			return errors.Join(errands.ErrUnconfirmed, err)
		}
		return err
	}
	registered := false
	if err = m.streamManager.errandFrames.AdmitRecovery(ctx, w.Attempt, expected, func() error {
		if prior, ok := m.executionStore.Get(w.ExecutionID); ok {
			if prior.Owner != e.Owner || prior.DeliveryStreamID != w.StreamID || prior.deliverySubmissionIDSnapshot() != w.SubmissionID {
				return errands.ErrUnconfirmed
			}
			e = prior
			return nil
		}
		err := m.executionStore.Add(e)
		registered = err == nil
		return err
	}); err != nil {
		if !registered {
			client.Close()
		}
		return err
	}
	if !registered {
		client.Close()
	}
	return m.streamManager.ConnectAllAndWait(ctx, e)
}

func recoveredErrandExecution(rt *StandaloneExecutor, w errands.Work, info *agentctl.InstanceInfo, client *agentctl.Client) *AgentExecution {
	instance := ExecutorInstance{InstanceID: info.ID, RuntimeName: rt.Name(), Client: client, StandaloneInstanceID: info.ID, StandalonePort: info.Port, ProviderSessionID: info.ProviderSessionID}
	req := ExecutorCreateRequest{InstanceID: info.ID, WorkspaceID: w.Origin.WorkspaceID, WorkspacePath: w.Path, TaskEnvironmentID: w.EnvironmentID, AgentProfileID: w.Profile.ID, Protocol: "acp", ExecutorType: string(models.ExecutorTypeWorktree), DeliveryStreamID: w.StreamID, DeliveryIncarnationID: w.ID, DeliveryHarnessGeneration: 1, Metadata: map[string]interface{}{initialDeliverySubmissionIDMetadataKey: w.SubmissionID}}
	e := instance.ToAgentExecution(&req)
	e.Owner = errandExecutionOwner(w)
	e.ExecutionProfileID = w.Profile.ID
	e.DeliveryMode = DurableDeliveryV1
	e.setDeliverySubmissionID(w.SubmissionID)
	e.suppressBootStatusMessage = true
	return e
}

func (m *Manager) validateErrandRecovery(ctx context.Context, e *AgentExecution, d *agentctl.DeliveryStatus, w errands.Work) error {
	cursor, err := m.streamManager.errandFrames.FrameCursor(ctx, w.Attempt)
	if err != nil {
		return err
	}
	if d == nil || d.SubmissionCount != 1 || !errandSubmissionsMatch(e, d) {
		return ErrDurableAdoptionIdentityMismatch
	}
	if err := validateErrandReplayRange(e, d, cursor); err != nil {
		return err
	}
	e.DeliveryReplayCursor = cursor
	e.DeliveryDescriptor = cloneDeliveryStatus(d)
	return nil
}
