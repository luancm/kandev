package lifecycle

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/persistence"

	agentctl "github.com/kandev/kandev/internal/agent/runtime/agentctl"
	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/stretchr/testify/require"
)

func TestErrandStreamCannotFallBackToSession(t *testing.T) {
	sm := &StreamManager{}
	e := &AgentExecution{ID: "worker", Owner: ExecutionOwner{Kind: ExecutionOwnerErrand}}
	_, err := sm.prepareAgentEvent(t.Context(), e, nil, nil, agentctl.AgentEvent{Type: "message"})
	require.Error(t, err, "an errand frame without durable ownership must never reach ordinary session callbacks")
}

func TestErrandFrameCommitAndReplay(t *testing.T) {
	ctx := t.Context()
	repo, conn := openRetentionLifecycleRepository(t, filepath.Join(t.TempDir(), "events.db"))
	require.NoError(t, persistence.EnsureMetaTable(conn))
	seedProjectionResumeOwner(t, repo)
	store, err := errands.NewStore(db.NewPool(conn, conn))
	require.NoError(t, err)
	// A reserved and launched attempt is fixture input to the live stream adapter.
	_, err = conn.Exec(`INSERT INTO errands(id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,state,created_at)
 VALUES('errand','workspace','task','session','incarnation','turn','request','fixture','{}','profile','model','running',CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	_, err = conn.Exec(`INSERT INTO errand_attempts(id,errand_id,token,phase,environment_id,owner_id,generation,workspace_path,selection,execution_id,submission_id,stream_id)
 VALUES('attempt','errand','token','starting','env','task',7,'/fixture','[]','worker','submit','stream')`)
	require.NoError(t, err)
	m := newTestManager(t)
	m.SetErrandFrameStore(store)
	e := &AgentExecution{ID: "worker", TaskEnvironmentID: "env", DeliveryMode: DurableDeliveryV1, DeliveryStreamID: "stream", DeliveryIncarnationID: "inc", DeliveryHarnessGeneration: 1, Owner: ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "errand", AttemptID: "attempt", AllocationToken: "token", CheckoutGeneration: 7}}
	e.setDeliverySubmissionID("submit")
	setup := agentctl.AgentEvent{Type: "mcp_attachment", DeliveryStreamID: "stream", DeliveryIncarnationID: "inc", DeliveryHarnessGeneration: 1, DeliverySequence: 1}
	t.Run("setup before prompt admission", func(t *testing.T) {
		_, err := conn.Exec("UPDATE errand_attempts SET phase='allocating' WHERE id='attempt'")
		require.NoError(t, err)
		tx, err := m.streamManager.prepareErrandFrame(ctx, e, setup, nil)
		require.NoError(t, err)
		require.True(t, tx.errandHandled)
		_, err = conn.Exec("DELETE FROM errand_events WHERE attempt_id='attempt'")
		require.NoError(t, err)
		_, err = conn.Exec("UPDATE errand_attempts SET phase='starting',cursor_seq=0 WHERE id='attempt'")
		require.NoError(t, err)
	})
	frame := agentctl.AgentEvent{Type: "message", DeliveryStreamID: "stream", DeliveryIncarnationID: "inc", DeliveryHarnessGeneration: 1, DeliverySequence: 1, DeliverySubmissionID: "submit"}
	sm := m.streamManager
	sm.callbacks.OnAgentEventWithGeneration = func(*AgentExecution, agentctl.AgentEvent, uint64) { t.Fatal("ordinary callback received worker frame") }
	require.NoError(t, sm.processAgentEvent(ctx, e, nil, repo, frame, 0))
	frame.Recovered = true
	require.NoError(t, sm.processAgentEvent(ctx, e, nil, repo, frame, 0))
	frame.DeliverySequence = 3
	require.ErrorIs(t, sm.processAgentEvent(ctx, e, nil, repo, frame, 0), errands.ErrConflict)
	frame.DeliverySubmissionID = "foreign"
	require.ErrorIs(t, sm.processAgentEvent(ctx, e, nil, repo, frame, 0), ErrDurableAdoptionIdentityMismatch)
	stream := journal.Stream{SessionID: executionInventorySessionID(e), StreamID: "stream", IncarnationID: "inc", HarnessGeneration: 1, HighWater: 2, FirstRetained: 1}
	status := agentctl.DeliveryStatus{StorageCapability: journal.StorageCapability{Durable: true, Version: journal.CurrentProtocolVersion}, SessionID: stream.SessionID, StreamID: "stream", IncarnationID: "inc", HarnessGeneration: 1, Stream: &stream}
	acked := make(chan uint64, 2)
	peer := ackTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			if err := json.NewEncoder(w).Encode(status); err != nil {
				t.Error(err)
			}
			return
		}
		var payload struct {
			Sequence uint64 `json:"sequence"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		acked <- payload.Sequence
		w.WriteHeader(http.StatusNoContent)
	})
	e.agentctl = peer
	sm.isExecutionCurrent = func(owner *AgentExecution) bool { return owner == e }
	t.Cleanup(sm.Wait)
	cursor, err := sm.initialDeliveryReplayCursor(ctx, e, repo, peer, "stream")
	require.NoError(t, err)
	require.Equal(t, uint64(1), cursor)

	frame.DeliverySubmissionID = "submit"
	frame.DeliverySequence = 2
	frame.Type = "permission_request"
	require.NoError(t, sm.processAgentEvent(ctx, e, peer, repo, frame, 0))
	require.NoError(t, sm.processAgentEvent(ctx, e, peer, repo, frame, 0))
	select {
	case seq := <-acked:
		require.Equal(t, uint64(2), seq)
	case <-time.After(5 * time.Second):
		t.Fatal("peer did not receive committed permission frame ACK")
	}
	var state, intent, report string
	require.NoError(t, conn.QueryRow("SELECT state,intent,report FROM errands WHERE id='errand'").Scan(&state, &intent, &report))
	require.Equal(t, "stopping", state)
	require.Equal(t, "blocked", intent)
	require.Contains(t, report, "output frame 2")

	for table, want := range map[string]int{"errand_returns": 0, "errand_events": 2, "task_sessions": 1, "task_session_messages": 0, "agent_delivery_inbox": 0} {
		var count int
		require.NoError(t, conn.Get(&count, "SELECT COUNT(*) FROM "+table))
		require.Equal(t, want, count, table)
	}
}

func TestErrandAcknowledgementRequiresAttemptJournal(t *testing.T) {
	e := &AgentExecution{DeliveryStreamID: "stream", DeliveryIncarnationID: "inc", DeliveryHarnessGeneration: 1, Owner: ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "errand", AttemptID: "one"}}
	retained := journal.Stream{SessionID: "errand:errand:one", StreamID: "stream", IncarnationID: "inc", HarnessGeneration: 1, HighWater: 2}
	status := agentctl.DeliveryStatus{StorageCapability: journal.StorageCapability{Durable: true, Version: journal.CurrentProtocolVersion}, Stream: &retained, SessionID: retained.SessionID, StreamID: "stream", IncarnationID: "inc", HarnessGeneration: 1}
	require.True(t, deliveryAckDescriptorMatches(&status, e, "stream"))
	require.NoError(t, validateRecoveredReplayStream(retained, e, "stream", 2))
	status.SessionID = "errand:errand:two"
	retained.SessionID = status.SessionID
	require.False(t, deliveryAckDescriptorMatches(&status, e, "stream"))
	require.Error(t, validateRecoveredReplayStream(retained, e, "stream", 2))
}

func TestErrandFreshStreamBeforeACPNegotiation(t *testing.T) {
	e := &AgentExecution{Owner: ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "e", AttemptID: "a"}, DeliveryStreamID: "stream", DeliveryIncarnationID: "a", DeliveryHarnessGeneration: 1}
	e.deliveryBootstrap.Store(true)
	status := &agentctl.DeliveryStatus{StorageCapability: journal.StorageCapability{Durable: true, Version: journal.CurrentProtocolVersion}, SessionID: "errand:e:a", StreamID: "stream", IncarnationID: "a", HarnessGeneration: 1}
	require.NoError(t, validateErrandReplayRange(e, status, 0))
	status.Unresolved = true
	require.Error(t, validateErrandReplayRange(e, status, 0))
}
