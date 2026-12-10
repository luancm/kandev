package lifecycle

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kandev/kandev/internal/agent/settings/models"
	"github.com/kandev/kandev/internal/errands"

	"github.com/kandev/kandev/internal/agent/executor"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-002.3
func TestErrandJournalOwner(t *testing.T) {
	mgr := newTestManager(t)
	backend := &createInstanceExecutor{MockExecutor: MockExecutor{name: executor.NameStandalone}}
	mgr.executorRegistry = NewExecutorRegistry(mgr.logger)
	mgr.executorRegistry.Register(backend)
	for _, attempt := range []string{"attempt-one", "attempt-two"} {
		owner := ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "reader", AttemptID: attempt, AllocationToken: "allocation-" + attempt}
		want := "errand:reader:" + attempt
		req := &LaunchRequest{Owner: owner, TaskEnvironmentID: "shared-checkout", ExecutorType: "local_pc", EnvironmentFinalized: true}
		created, _, _, err := mgr.launchBuildExecutorRequest(t.Context(), attempt, req, &testAgent{id: "agent"}, nil, "", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		control := buildStandaloneCreateInstanceRequest(created, nil, "codex-acp", true, false, true, false, nil)
		require.Equal(t, ExecutionOwnerErrand, executionOwnerKind(&AgentExecution{Owner: owner}))
		require.True(t, control.ScopedInstanceAuth)
		require.NotNil(t, control.ErrandAttempt)
		require.Equal(t, owner.ErrandID, control.ErrandAttempt.ErrandID)
		require.Equal(t, owner.AttemptID, control.ErrandAttempt.AttemptID)
		require.Equal(t, owner.AllocationToken, control.ErrandAttempt.AllocationToken)
		if created.DurableJournalOwnerID != want {
			t.Fatalf("journal owner = %q, want %q", created.DurableJournalOwnerID, want)
		}
		if got := created.SessionID; got != want {
			t.Fatalf("launch inventory identity = %q, want %q", got, want)
		}
		if got := executionInventorySessionID(&AgentExecution{Owner: owner}); got != want {
			t.Fatalf("bound inventory identity = %q, want %q", got, want)
		}
	}
}

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandLaunchRequiresWriterContainment(t *testing.T) {
	mgr := newTestManager(t)
	backend := &createInstanceExecutor{MockExecutor: MockExecutor{name: executor.NameStandalone}}
	mgr.executorRegistry = NewExecutorRegistry(mgr.logger)
	mgr.executorRegistry.Register(backend)
	mgr.SetOwnerAdmission(allowRunOwner{})
	req := &LaunchRequest{
		WorkspaceID: "ws", WorkspacePath: t.TempDir(), EnvironmentFinalized: true,
		TaskEnvironmentID: "existing", ExecutorType: "local_pc", AgentProfileID: "profile-1",
		Owner: ExecutionOwner{Kind: ExecutionOwnerErrand, WorkspaceID: "ws", ErrandID: "assigned", AttemptID: "first"},
	}
	for _, admission := range []OwnerAdmission{nil, allowRunOwner{}} {
		req.OwnerAdmission = admission
		_, err := mgr.Launch(t.Context(), req)
		require.ErrorIs(t, err, errands.ErrNotAllocated)
		require.ErrorContains(t, err, "errand writer containment is unavailable")
		require.Zero(t, backend.createCount.Load())
	}
	req.Owner = ExecutionOwner{Kind: ExecutionOwnerTask}
	req.OwnerAdmission = nil
	_, err := mgr.Launch(t.Context(), req)
	require.NoError(t, err)
	require.EqualValues(t, 1, backend.createCount.Load())
}

func TestErrandProfileRefusesAlternateMode(t *testing.T) {
	p := &AgentProfileInfo{ProfileID: "eligible", AgentName: "codex-acp", Model: "gpt-6.1-sol"}
	require.True(t, errandProfileEligible(p))
	p.ConfigOptions = map[string]string{"custom": "unqualified"}
	require.False(t, errandProfileEligible(p))
}

func TestErrandResolvesOnlyUniqueVisibleProfileName(t *testing.T) {
	profiles := []*models.AgentProfile{{ID: "visible", Name: "selected", Enabled: true, WorkspaceID: "here"}, {ID: "foreign", Name: "selected", Enabled: true, WorkspaceID: "away"}}
	r := &StoreProfileResolver{store: &MockRepository{
		GetAgentProfileFn:   func(context.Context, string) (*models.AgentProfile, error) { return nil, sql.ErrNoRows },
		ListAgentsFn:        func(context.Context) ([]*models.Agent, error) { return []*models.Agent{{ID: "agent"}}, nil },
		ListAgentProfilesFn: func(context.Context, string) ([]*models.AgentProfile, error) { return profiles, nil },
	}}
	id, err := r.errandProfileID(t.Context(), "here", "selected")
	require.NoError(t, err)
	require.Equal(t, "visible", id)
	profiles[1].WorkspaceID = ""
	_, err = r.errandProfileID(t.Context(), "here", "selected")
	require.ErrorIs(t, err, errands.ErrConflict)
	profiles[0].Enabled = false
	profiles[1].Enabled = false
	_, err = r.errandProfileID(t.Context(), "here", "selected")
	require.ErrorIs(t, err, errands.ErrUnavailable)
}
