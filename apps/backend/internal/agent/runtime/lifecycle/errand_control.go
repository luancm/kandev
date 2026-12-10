package lifecycle

import (
	"context"
	"errors"
	"strings"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/task/models"
	v1 "github.com/kandev/kandev/pkg/api/v1"
)

func (m *Manager) QualifyErrand(ctx context.Context, workspace, selector string, origin errands.Profile) (errands.Profile, error) {
	resolver, ok := m.profileResolver.(*StoreProfileResolver)
	if !ok {
		return errands.Profile{}, errWriterContainment
	}
	var err error
	if selector != "" {
		selector, err = resolver.errandProfileID(ctx, workspace, selector)
		if err != nil {
			return errands.Profile{}, err
		}
	}
	selection, err := origin.Select(selector)
	if err != nil {
		return errands.Profile{}, err
	}
	if selection.Logical != selection.ID {
		if _, err := resolver.errandProfileID(ctx, workspace, selection.Logical); err != nil {
			return errands.Profile{}, err
		}
	}
	p, command, err := m.qualifiedErrandProfile(ctx, workspace, selection.ID)
	if err != nil {
		return errands.Profile{}, err
	}
	if selection.Model != "" && p.Model != selection.Model {
		return errands.Profile{}, errands.ErrUnavailable
	}
	standalone, err := m.errandStandalone()
	if err != nil {
		return errands.Profile{}, err
	}
	control, controlCtx, release, _, err := standalone.acquireControl(ctx)
	if err != nil {
		return errands.Profile{}, err
	}
	defer release()
	if err = control.QualifyWriter(controlCtx, command); err != nil {
		return errands.Profile{}, err
	}
	return errands.Profile{ID: p.ProfileID, Model: p.Model, Logical: selection.Logical}, nil
}

func (m *Manager) PromptErrand(ctx context.Context, w errands.Work, admit func(context.Context) error) error {
	e, ok := m.executionStore.Get(w.ExecutionID)
	if !ok || e.Owner != errandExecutionOwner(w) {
		return errWriterContainment
	}
	prompt := w.Brief.Prompt
	if len(w.Brief.AssignedPaths) > 0 {
		prompt += "\nAssigned paths:\n" + strings.Join(w.Brief.AssignedPaths, "\n")
	}
	prompt += "\nWhen finished, submit your outcome and evidence with complete_errand_kandev."
	_, err := m.PromptAgentWithAdmissionCallbackAndSubmissionID(ctx, e.ID, prompt, nil, true, func(ctx context.Context, _ string, _ []v1.MessageAttachment) error { return admit(ctx) }, nil, w.SubmissionID)
	return err
}

func (m *Manager) StopWriter(ctx context.Context, id, token string, expected types.WriterBoundary) (types.WriterStatus, error) {
	s, err := m.errandStandalone()
	if err != nil {
		return types.WriterStatus{}, err
	}
	control, controlCtx, release, lease, err := s.acquireControl(ctx)
	if err != nil {
		return types.WriterStatus{}, err
	}
	defer release()
	if e, ok := m.executionStore.Get(id); ok && (e.Owner.Kind != ExecutionOwnerErrand || e.Owner.AllocationToken != token || (e.runtimeEpoch != 0 && (lease == nil || !s.runtimeOwner.IsEpochCurrent(e.runtimeEpoch)))) {
		return types.WriterStatus{}, errWriterContainment
	}
	status, err := control.StopWriter(controlCtx, id, token, expected)
	if lease != nil {
		err = errors.Join(err, lease.CheckCurrent())
	}
	return status, err
}

func (m *Manager) ReleaseWriter(ctx context.Context, a errands.Attempt, b types.WriterBoundary) error {
	s, err := m.errandStandalone()
	if err != nil {
		return err
	}
	control, controlCtx, release, _, err := s.acquireControl(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err = control.ReleaseWriter(controlCtx, a.ExecutionID, a.Token, b); err != nil {
		return err
	}
	// The attempt-specific inventory key survives loss of the in-memory execution.
	owner := ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: a.ErrandID, AttemptID: a.ID}
	err = m.retireErrandInventory(ctx, owner, a.ExecutionID)
	if err != nil {
		return err
	}
	if e, ok := m.executionStore.Get(a.ExecutionID); ok && e.Owner.Kind == ExecutionOwnerErrand && e.Owner.AllocationToken == a.Token {
		m.RemoveExecution(a.ExecutionID)
	}
	return nil
}

func (m *Manager) ReadStoppedJournal(ctx context.Context, a errands.Attempt, b types.WriterBoundary, after uint64) (journal.ReplayPage, error) {
	rt, err := m.errandStandalone()
	if err != nil {
		return journal.ReplayPage{}, err
	}
	control, controlCtx, release, lease, err := rt.acquireControl(ctx)
	if err != nil {
		return journal.ReplayPage{}, err
	}
	defer release()
	owner := ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: a.ErrandID, AttemptID: a.ID}
	page, err := control.ReadStoppedJournal(controlCtx, a.Token, types.WriterJournalRequest{ExecutionID: a.ExecutionID, SessionID: owner.inventoryID(""), AttemptID: a.ID, SubmissionID: a.SubmissionID, StreamID: a.StreamID, HarnessGeneration: 1, Boundary: b, After: after})
	if lease != nil {
		err = errors.Join(err, lease.CheckCurrent())
	}
	return page, err
}

func (m *Manager) retireErrandInventory(ctx context.Context, owner ExecutionOwner, executionID string) error {
	// The immutable attempt and execution identify the row across heartbeat updates.
	row := &models.ExecutorRunning{SessionID: owner.inventoryID(""), AgentExecutionID: executionID}
	err := m.repairPersistedStandaloneRow(ctx, row)
	if errors.Is(err, models.ErrExecutorRunningNotFound) {
		return nil
	}
	return err
}
