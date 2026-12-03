package lifecycle

import (
	"testing"

	"github.com/kandev/kandev/internal/agent/executor"
)

// @covers AC-TASKS-ERRANDS-002.3
func TestErrandJournalOwner(t *testing.T) {
	mgr := newTestManager(t)
	backend := &createInstanceExecutor{MockExecutor: MockExecutor{name: executor.NameStandalone}}
	mgr.executorRegistry = NewExecutorRegistry(mgr.logger)
	mgr.executorRegistry.Register(backend)
	for _, attempt := range []string{"attempt-one", "attempt-two"} {
		owner := ExecutionOwner{Kind: ExecutionOwnerErrand, ErrandID: "reader", AttemptID: attempt}
		want := "errand:reader:" + attempt
		req := &LaunchRequest{Owner: owner, TaskEnvironmentID: "shared-checkout", ExecutorType: "local_pc", EnvironmentFinalized: true}
		created, _, _, err := mgr.launchBuildExecutorRequest(t.Context(), attempt, req, &testAgent{id: "agent"}, nil, "", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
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
