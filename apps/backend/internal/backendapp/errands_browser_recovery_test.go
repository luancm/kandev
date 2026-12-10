//go:build linux

package backendapp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/stretchr/testify/require"
)

// Both pages open before admission. One reconnects after the terminal report commits.
func observeErrandConversation(f *liveErrandHost) func(string) {
	t := f.t
	t.Helper()
	if os.Getenv("KANDEV_TEST_ERRAND_WEB_DIST") == "" {
		return func(string) {}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Minute)
	script, err := filepath.Abs("testdata/errand-reconnect.mjs")
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, "node", script, fmt.Sprintf("http://127.0.0.1:%d/t/%s", f.port, f.task))
	cmd.Dir = filepath.Join("..", "..", "..", "web")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	input, err := cmd.StdinPipe()
	require.NoError(t, err)
	output, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	scan := bufio.NewScanner(output)
	t.Cleanup(func() {
		_ = input.Close()
		err := cmd.Wait()
		cancel()
		if err != nil {
			t.Errorf("browser observation: %v: %s", err, stderr.String())
		}
	})
	require.True(t, scan.Scan(), "browser did not open the originating conversation")
	require.Equal(t, "ready", scan.Text())
	return func(action string) {
		t.Helper()
		_, err := fmt.Fprintln(input, action)
		require.NoError(t, err)
		require.True(t, scan.Scan(), "browser did not observe %s", action)
		require.Equal(t, action, scan.Text())
	}
}
