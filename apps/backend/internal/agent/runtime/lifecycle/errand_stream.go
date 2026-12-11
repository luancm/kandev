package lifecycle

import (
	"context"
	"math"

	agentctl "github.com/kandev/kandev/internal/agent/runtime/agentctl"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/errands/metrics"
)

func deliveryJournalSessionID(e *AgentExecution) string {
	if e.Owner.Kind == ExecutionOwnerErrand {
		return executionInventorySessionID(e)
	}
	return e.SessionID
}

// SetErrandFrameStore installs the attempt-owned journal destination during bootstrap.
func (m *Manager) SetErrandFrameStore(store *errands.Store) {
	m.streamManager.errandFrames = store
}

func (sm *StreamManager) prepareErrandFrame(ctx context.Context, e *AgentExecution, event agentctl.AgentEvent, startup *deliveryStartupAttempt) (preparedAgentEvent, error) {
	handled := preparedAgentEvent{event: event, errandHandled: true}
	if connectionScopedStartupControlEvent(event) && event.Type == streams.EventTypeAgentCapabilities {
		return handled, nil
	}
	if err := startup.awaitNegotiation(ctx); err != nil {
		return preparedAgentEvent{}, err
	}
	if !durableAgentEventIdentityMatches(e, event) || event.DeliverySequence == 0 || event.DeliverySequence > math.MaxInt64 || (event.DeliverySubmissionID != "" && event.DeliverySubmissionID != e.deliverySubmissionIDSnapshot()) {
		return preparedAgentEvent{}, ErrDurableAdoptionIdentityMismatch
	}
	if sm.errandFrames == nil {
		return preparedAgentEvent{}, ErrDeliveryRecoveryBlocked
	}
	if err := sm.errandFrames.RecordFrame(ctx, e.errandAttempt(e.deliverySubmissionIDSnapshot()), event); err != nil {
		return preparedAgentEvent{}, err
	}
	return handled, nil
}

func (e *AgentExecution) errandAttempt(submission string) errands.Attempt {
	return errands.Attempt{
		ErrandID: e.Owner.ErrandID, ID: e.Owner.AttemptID, Token: e.Owner.AllocationToken,
		ExecutionID: e.ID, EnvironmentID: e.TaskEnvironmentID, Generation: e.Owner.CheckoutGeneration,
		StreamID: e.DeliveryStreamID, SubmissionID: submission,
	}
}

func (sm *StreamManager) errandReplayCursor(ctx context.Context, e *AgentExecution, client agentDeliveryStatusReader, streamID string) (uint64, error) {
	if sm.errandFrames == nil || client == nil || streamID == "" || streamID != e.DeliveryStreamID {
		return 0, ErrDeliveryRecoveryBlocked
	}
	cursor, err := sm.errandFrames.FrameCursor(ctx, e.errandAttempt(e.deliverySubmissionIDSnapshot()))
	if err != nil {
		return 0, err
	}
	status, err := client.GetDeliveryStatus(ctx, streamID)
	if err != nil {
		return 0, err
	}
	if err := validateErrandReplayRange(e, status, cursor); err != nil {
		return 0, err
	}
	return cursor, nil
}

func validateErrandReplayRange(e *AgentExecution, status *agentctl.DeliveryStatus, cursor uint64) error {
	if err := validateAuthenticatedDeliveryDescriptor(e, status); err != nil {
		return err
	}
	// The authenticated descriptor is available before ACP initialize negotiates delivery.
	if !errandDescriptorReady(e, status, cursor) {
		return ErrDurableAdoptionIdentityMismatch
	}
	if err := validateRecoveredStream(status); err != nil {
		return err
	}
	if status.Stream == nil {
		if cursor == 0 {
			return nil
		}
		return ErrDeliveryRecoveryBlocked
	}
	gapErr := validateRecoveredCursor(cursor, status.Stream)
	if gapErr != nil {
		metrics.ProjectionGap()
	}
	if status.Stream.HighWater > math.MaxInt64 || cursor > status.Stream.HighWater || status.Stream.Acknowledged > cursor {
		return ErrDeliveryRecoveryBlocked
	}
	return gapErr
}

func errandDescriptorReady(e *AgentExecution, status *agentctl.DeliveryStatus, cursor uint64) bool {
	fresh := e.DeliveryMode == "" && e.deliveryBootstrap.Load() && cursor == 0 && status.SubmissionCount == 0 && status.Stream == nil
	return (fresh || e.DeliveryMode == DurableDeliveryV1) && e.DeliveryIncarnationID != "" && e.DeliveryHarnessGeneration != 0 && ((!status.Unresolved && status.SubmissionCount == 0) || errandSubmissionsMatch(e, status))
}

func errandSubmissionsMatch(e *AgentExecution, d *agentctl.DeliveryStatus) bool {
	if d.SubmissionsTruncated || d.SubmissionCount != 1 || len(d.Submissions) != 1 {
		return false
	}
	s := d.Submissions[0]
	return s.ID != "" && s.ID == e.deliverySubmissionIDSnapshot() && s.SessionID == d.SessionID && s.StreamID == d.StreamID && s.IncarnationID == d.IncarnationID && s.HarnessGeneration == d.HarnessGeneration
}
