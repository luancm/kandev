package workerdomain

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestProtectedWorkerStop(t *testing.T) {
	if os.Getenv("KANDEV_TEST_USER_SYSTEMD") != "1" {
		t.Skip("requires a disposable user service on cgroup v2")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	d, err := reserve(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		for _, unit := range []string{d.service, d.slice} {
			_ = exec.CommandContext(cleanup, "systemctl", "--user", "stop", unit).Run()
		}
		d.closeFiles()
	})
	cmd := d.command([]string{"/bin/sleep", "30"})
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() })
	require.NoError(t, d.bind(ctx))
	before := d.identity
	require.NotZero(t, before.EventsInode)
	require.NotEmpty(t, before.ServiceInvocation)
	require.Error(t, d.stop(ctx, Boundary{}))
	live, err := d.populated()
	require.NoError(t, err)
	require.True(t, live)
	require.NoError(t, d.stop(ctx, before))
	after, err := d.populated()
	require.NoError(t, err)
	require.False(t, after)
	require.Equal(t, before, d.identity)
	require.NoError(t, d.stop(ctx, before))
}

func TestProtectedCheckoutKeepsSystemMountsReadOnly(t *testing.T) {
	credentials := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(credentials, "auth.json"), []byte("{}"), 0600))
	p := CodexProfile{CredentialHome: credentials}
	for _, checkout := range []string{"/usr/share/project", "/etc", "/opt/bridge", "/home/worker", "/run/user"} {
		_, err := p.sandbox(t.TempDir(), t.TempDir(), checkout, "/usr/bin/node")
		require.ErrorIs(t, err, ErrProfile, checkout)
	}
}
