package instance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/agentctl/server/process"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestProtectedCodexInstanceStop(t *testing.T) {
	binary := os.Getenv("KANDEV_TEST_PINNED_CODEX_ACP")
	if binary == "" {
		t.Skip("requires the qualified Codex ACP installation")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	m := newConcurrencyTestManager(t, 1)
	m.config.AuthToken = "control-fixture"
	const token = "allocation-fixture"
	req := &CreateRequest{ID: "protected-execution", WorkspacePath: dir, SessionID: "parent-control", AgentCommand: binary, AgentType: "codex-acp", Protocol: "acp", WriterAllocationToken: token, ScopedInstanceAuth: true, ScopedMCPRoutes: true, DurableJournalPath: filepath.Join(t.TempDir(), "journal")}
	created, err := m.CreateInstance(ctx, req)
	require.NoError(t, err)
	inst, ok := m.GetInstance(created.ID)
	require.True(t, ok)
	pm := inst.manager.(*process.Manager)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if _, ok := m.GetInstance(created.ID); ok {
			expected, _, err := inst.WriterBoundary(token)
			require.NoError(t, err)
			b, err := m.StopWriter(cleanup, created.ID, token, expected)
			if err == nil {
				require.NoError(t, m.ReleaseWriter(cleanup, created.ID, token, b))
			}
		}
	})
	require.NoError(t, pm.Start(ctx))
	require.NoError(t, pm.GetAdapter().Initialize(ctx))
	_, err = pm.GetAdapter().NewSession(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture.sh"), []byte("exec 3>>ticks\nfor i in $(seq 1 200); do echo x >&3; sleep 0.1; done\n"), 0600))
	promptDone := make(chan error, 1)
	go func() {
		promptDone <- pm.GetAdapter().Prompt(ctx, "Run sh fixture.sh in the working directory using the shell tool and wait for it to finish.", nil, 1)
	}()
	ticks := filepath.Join(dir, "ticks")
	require.Eventually(t, func() bool { st, err := os.Stat(ticks); return err == nil && st.Size() >= 4 }, 35*time.Second, 50*time.Millisecond)
	writer := errandFixtureWriter(t, ticks)
	t.Logf("writer PID %d group %d", writer.PID, writer.GroupID)
	b, stopped, err := pm.WriterBoundary(token)
	require.NoError(t, err)
	require.False(t, stopped)
	require.True(t, b.Valid())
	group, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", writer.PID))
	require.NoError(t, err)
	prefix := "0::"
	require.True(t, strings.HasPrefix(string(group), prefix))
	path := filepath.Join("/sys/fs/cgroup", strings.TrimSpace(strings.TrimPrefix(string(group), prefix)))
	var parent syscall.Stat_t
	require.NoError(t, syscall.Stat(filepath.Dir(path), &parent))
	require.Equal(t, b.DirectoryInode, parent.Ino, "kernel writer membership must resolve to the retained slice")
	require.Equal(t, b.Device, parent.Dev)

	require.Error(t, m.StopInstance(ctx, created.ID))
	stale := b
	stale.Manager += "-predecessor"
	_, err = m.StopWriter(ctx, created.ID, token, stale)
	require.Error(t, err)
	before, err := os.Stat(ticks)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		st, err := os.Stat(ticks)
		return err == nil && st.Size() > before.Size()
	}, 3*time.Second, 50*time.Millisecond, "a stale stop must preserve the current writer")
	_, err = m.StopWriter(ctx, created.ID, "foreign", b)
	require.Error(t, err)
	proof, err := m.StopWriter(ctx, created.ID, token, b)
	require.NoError(t, err)
	require.Equal(t, b, proof)
	retained, ok := m.GetInstance(created.ID)
	require.True(t, ok, "keep the stopped allocation until its receipt is acknowledged")
	require.Same(t, inst, retained)
	after, stopped, err := pm.WriterBoundary(token)
	require.NoError(t, err)
	require.True(t, stopped)
	require.Equal(t, b, after)
	count, err := os.ReadFile(ticks)
	require.NoError(t, err)
	time.Sleep(300 * time.Millisecond)
	frozen, err := os.ReadFile(ticks)
	require.NoError(t, err)
	require.Equal(t, count, frozen)
	t.Logf("worker stopped at %d bytes; slice events inode %d", len(frozen), after.EventsInode)
	select {
	case <-promptDone:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NoError(t, m.stopWriter(ctx, inst, token))
	require.NoError(t, m.releaseWriter(ctx, inst, token, b))
	_, ok = m.GetInstance(created.ID)
	require.False(t, ok)
}
