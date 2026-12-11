//go:build linux

package backendapp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const contributorBrief = "Trace the retry failure"

func TestErrandContributorProvider(t *testing.T) {
	if os.Getenv("KANDEV_TEST_ERRAND_WEB_DIST") == "" {
		t.Skip("set KANDEV_TEST_ERRAND_WEB_DIST to the built candidate web bundle")
	}
	t.Run("trace", func(t *testing.T) {
		f := newLiveErrandHost(t)
		f.createSessions()
		f.traceRetryFailure()
	})
	t.Run("cancel", func(t *testing.T) {
		for _, layout := range []string{"desktop", "phone"} {
			t.Run(layout, func(t *testing.T) {
				f := newLiveErrandHost(t)
				f.createSessions()
				f.cancelFromConversation(layout)
			})
		}
	})
}

func (f *liveErrandHost) traceRetryFailure() {
	t := f.t
	t.Helper()
	f.write("retry.log", []byte("trace=42 attempt=1 status=429 info=throttled\ntrace=42 attempt=2 status=503 error=retry budget exhausted\n"))
	f.write("retry-handler.go", []byte("// Fixture handler: uses the attempt budget from the caller.\n"))
	f.write("trace.sh", []byte("set -eu\ncat -n retry.log\nprintf 'worker reading\n' > trace-window\nfor i in $(seq 1 60); do test ! -s parent-notes.txt || exit 0; sleep 1; done\nexit 1\n"))
	f.write("review.sh", []byte("set -eu\nfor i in $(seq 1 90); do test ! -s trace-window || break; sleep 1; done\ntest -s trace-window\ncat retry-handler.go > parent-notes.txt\n"))
	f.message(f.origin, `Start a single errand with start_errand_kandev, request_id 'retry-trace', name 'Trace the retry failure', assigned_paths ['retry.log','trace.sh','trace-window']. Use the brief: "Run sh trace.sh in the foreground and examine its numbered retry.log output. Find the first terminal retry failure. Call complete_errand_kandev with succeeded, a summary containing 'retry budget exhausted', and evidence identifying the exact log line and HTTP status. Report the finding once." Immediately after start returns, you must run sh review.sh with your shell in the foreground to record your independent parent handler review while the worker is active. Do not call get_errand or run trace.sh yourself. End your turn after review.sh completes.`)
	id := f.awaitReturn("retry-trace", "succeeded")
	require.Contains(t, string(f.read("parent-notes.txt")), "uses the attempt budget from the caller")
	report := f.scalar("SELECT payload FROM errand_returns WHERE errand_id=?", id)
	require.Contains(t, report, "503")
	require.Contains(t, report, "retry budget exhausted")
	require.Contains(t, report, "retry.log")
	f.receipts(id)
	f.browserErrand("inspect", contributorBrief, "")
	decision := f.captureContributorDecision(id)
	t.Logf("Parallel parent review: %q. Worker returned %s. Parent decision: %q", string(f.read("parent-notes.txt")), report, decision)
}

func (f *liveErrandHost) captureContributorDecision(id string) string {
	f.t.Helper()
	f.message(f.origin, "Use get_errand_kandev to read the completed errand "+id+". Combine its report with your handler review and choose the next diagnostic action. Use your shell to write the decision and the exact evidence from the report to parent-decision.txt. Do not reread the log or start another errand.")
	var decision string
	require.EventuallyWithT(f.t, func(c *assert.CollectT) {
		data, err := os.ReadFile(filepath.Join(f.checkout, "parent-decision.txt"))
		require.NoError(c, err)
		decision = strings.TrimSpace(string(data))
		require.Contains(c, decision, "retry.log")
		require.Contains(c, decision, "503")
	}, 90*time.Second, 400*time.Millisecond)
	return decision
}

func (f *liveErrandHost) cancelFromConversation(layout string) {
	t := f.t
	t.Helper()
	f.write("worker.sh", []byte("set -eu\nfor i in $(seq 1 500); do echo x >> worker-ticks; sleep .25; done\n"))
	f.message(f.origin, `Use start_errand_kandev with request_id 'browser-cancel', name 'Observe retry writer', assigned_paths ['worker.sh','worker-ticks']. Brief: "Run sh worker.sh in the foreground until it finishes and report what you observed." Do not run that script yourself, inspect, or cancel the errand. End your turn after you start it.`)
	require.Eventually(t, func() bool { return f.sizes().Worker >= 4 }, time.Minute, 200*time.Millisecond)
	f.browserErrand("cancel", "Observe retry writer", layout)
	id := f.awaitReturn("browser-cancel", "cancelled")
	before := f.sizes().Worker
	time.Sleep(time.Second)
	require.Equal(t, before, f.sizes().Worker)
	f.receipts(id)
	t.Logf("Browser Cancel confirmed writer stop at %d bytes; same byte count one second later.", before)
}

func (f *liveErrandHost) browserErrand(action, name, layout string) {
	t := f.t
	t.Helper()
	dir := os.Getenv("KANDEV_TEST_ERRAND_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	cmd := exec.CommandContext(t.Context(), "node", "e2e/helpers/errand-live.mjs",
		fmt.Sprintf("http://127.0.0.1:%d/t/%s", f.port, f.task), action, name, dir, layout)
	cmd.Dir = filepath.Join("..", "..", "..", "web")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	t.Logf("%s", output)
}
