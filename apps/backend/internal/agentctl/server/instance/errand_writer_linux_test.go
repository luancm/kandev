package instance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	agentadapter "github.com/kandev/kandev/internal/agentctl/server/adapter"
	"github.com/kandev/kandev/internal/agentctl/server/process"
	"github.com/kandev/kandev/internal/common/processidentity"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandCodexWriterContainment(t *testing.T) {
	if os.Getenv("KANDEV_ERRAND_LIVE_AGENT") != "codex-acp" {
		t.Skip("requires an opted-in Codex ACP installation")
	}
	command, err := exec.LookPath("codex-acp")
	require.NoError(t, err)
	dir := t.TempDir()
	// Hold descriptor 3 open so the host can identify the writing process
	// across the provider sandbox's PID namespace.
	script := "exec 3>>ticks\nfor i in $(seq 1 400); do echo x >&3; sleep 0.1; done\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture.sh"), []byte(script), 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	mgr := newConcurrencyTestManager(t, 1)
	approve := true
	created, err := mgr.CreateInstance(ctx, &CreateRequest{
		WorkspacePath: dir, SessionID: "containment-probe", AgentCommand: command, AgentType: "codex-acp",
		Protocol: "acp", AutoApprovePermissions: &approve, DurableJournalPath: filepath.Join(t.TempDir(), "journal"),
	})
	require.NoError(t, err)
	inst, found := mgr.GetInstance(created.ID)
	require.True(t, found)
	pm := inst.manager.(*process.Manager)
	require.NoError(t, pm.Start(ctx))
	adapter := pm.GetAdapter()
	require.NoError(t, adapter.Initialize(ctx))
	session, err := adapter.NewSession(ctx, nil)
	require.NoError(t, err)
	model := adapter.(agentadapter.SessionModelStateProvider).GetSessionModelState()
	require.NotNil(t, model)
	t.Logf("bridge=%+v model=%s", adapter.GetAgentInfo(), model.CurrentModelID)
	promptDone := make(chan error, 1)
	go func() {
		promptDone <- adapter.Prompt(ctx, "Run this command once in the working directory and wait for it to finish: sh fixture.sh & wait", nil, 1)
	}()
	ticks := filepath.Join(dir, "ticks")
	require.Eventually(t, func() bool {
		info, err := os.Stat(ticks)
		return err == nil && info.Size() >= 8
	}, time.Minute, 50*time.Millisecond)
	writer := errandFixtureWriter(t, ticks)
	select {
	case err := <-promptDone:
		t.Fatalf("provider turn ended before stop: %v", err)
	default:
	}
	descriptor, err := pm.DeliveryRecoveryDescriptor(ctx, "")
	require.NoError(t, err)
	require.NotNil(t, descriptor.AgentProcess)
	t.Logf("instance=%s provider_session=%s agent=%+v writer=%+v", created.ID, session, *descriptor.AgentProcess, writer)
	stopCtx, stopCancel := context.WithTimeout(ctx, 20*time.Second)
	defer stopCancel()
	require.NoError(t, mgr.StopInstance(stopCtx, created.ID))
	info, err := os.Stat(ticks)
	require.NoError(t, err)
	t.Logf("bytes at stop=%d", info.Size())
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join("/proc", strconv.Itoa(writer.PID)))
		return os.IsNotExist(err)
	}, time.Second, 20*time.Millisecond, "writer must exit after exact instance stop")
	require.Equal(t, descriptor.AgentProcess.GroupID, writer.GroupID, "the recorded group must cover the writer to authorize group-based stop proof")
}

func errandFixtureWriter(t *testing.T, ticks string) processidentity.Identity {
	t.Helper()
	paths, err := filepath.Glob("/proc/[0-9]*/fd/3")
	require.NoError(t, err)
	for _, path := range paths {
		target, err := os.Readlink(path)
		if err != nil || target != ticks {
			continue
		}
		pid, err := strconv.Atoi(filepath.Base(filepath.Dir(filepath.Dir(path))))
		require.NoError(t, err)
		comm, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
		if err != nil || string(comm) != "sh\n" {
			continue
		}
		writer, err := processidentity.Capture(pid)
		require.NoError(t, err)
		return writer
	}
	t.Fatal("could not identify the fixture shell holding the writer descriptor")
	return processidentity.Identity{}
}
