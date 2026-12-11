//go:build linux

package backendapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.3
func TestErrandRecoveryRetainedCodex(t *testing.T) {
	runRetainedCodex(t, false)
}

// @covers AC-TASKS-ERRANDS-004.2
func TestErrandReturnLostProviderReceipt(t *testing.T) {
	runRetainedCodex(t, true)
}

func runRetainedCodex(t *testing.T, loseReceipt bool) {
	t.Helper()
	if os.Getenv("KANDEV_ERRAND_LIVE_AGENT") == "" {
		t.Skip("requires the qualified Codex ACP installation")
	}
	require.Equal(t, "codex-acp", os.Getenv("KANDEV_ERRAND_LIVE_AGENT"))
	f := newLiveErrandHostWithSurvival(t, true)
	retainTestRuntimeHandle(t, f)
	t.Cleanup(func() {
		if t.Failed() {
			logRecoveryFixture(t, f)
		}
	})
	f.createSessions()
	observe := observeErrandConversation(f)
	f.write("observe.sh", []byte("echo started >> starts.txt\nfor i in $(seq 1 200); do if test -f resume.txt; then cat resume.txt; exit 0; fi; sleep 1; done; exit 1\n"))
	f.message(f.origin, "Use start_errand_kandev once with request_id retained-1, name Retained worker and prompt: Run sh observe.sh once in the checkout, wait for its result, and submit it as evidence with complete_errand_kandev. Do not run that script yourself, poll, or call get_errand_kandev. Finish your own turn immediately after admission.")
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(f.checkout, "starts.txt"))
		var state string
		return err == nil && f.db.QueryRow("SELECT state FROM task_sessions WHERE id=?", f.origin).Scan(&state) == nil && state == "WAITING_FOR_INPUT"
	}, 90*time.Second, 250*time.Millisecond)
	const identity = "SELECT a.id||'/'||a.execution_id||'/'||a.submission_id||'/'||a.stream_id FROM errand_attempts a JOIN errands e ON e.id=a.errand_id WHERE e.request_id='retained-1'"
	observe("entry")
	before := f.scalar(identity)
	predecessor := f.cmd
	require.NoError(t, predecessor.Process.Kill())
	require.Error(t, predecessor.Wait())
	f.cmd = nil
	f.start()
	if loseReceipt {
		holdOriginTurn(t, f)
		_, err := f.db.Exec(`CREATE TRIGGER lose_managed_accept BEFORE UPDATE OF turn_id ON managed_input_receipts
		WHEN OLD.origin='errand' AND NEW.turn_id<>'' BEGIN SELECT RAISE(FAIL,'simulated lost managed receipt'); END`)
		require.NoError(t, err)
	}
	f.write("resume.txt", []byte("retained result 476\n"))
	id := f.awaitReturn("retained-1", "succeeded")
	require.Contains(t, f.scalar("SELECT payload FROM errand_returns WHERE errand_id=?", id), "476")
	require.Equal(t, "1", f.scalar(`SELECT count(*) FROM errand_attempts a WHERE a.errand_id=? AND a.cursor_seq>0 AND a.cursor_seq=json_extract(a.stop_receipt,'$.FinalCursor') AND a.cursor_seq=(SELECT count(*) FROM errand_events WHERE attempt_id=a.id)`, id))
	observe("report")
	if loseReceipt {
		require.Equal(t, "RUNNING", f.scalar("SELECT state FROM task_sessions WHERE id=?", f.origin))
		require.Equal(t, "0", f.scalar("SELECT count(*) FROM agent_delivery_submissions WHERE id LIKE 'prompt:errand-return:%'"))
		f.write("finish-parent.txt", []byte("done"))
	}
	awaitRetainedWake(t, f, id, loseReceipt)
	require.Equal(t, before, f.scalar(identity))
	require.Equal(t, "started\n", string(f.read("starts.txt")))
	t.Logf("original attempt/execution/submission/stream %s, receipt %s", before, f.scalar("SELECT receipt_id FROM errand_returns WHERE errand_id=?", id))
}

func holdOriginTurn(t *testing.T, f *liveErrandHost) {
	t.Helper()
	f.write("busy.sh", []byte("echo busy > parent-busy.txt\nfor i in $(seq 1 180); do if test -f finish-parent.txt; then exit 0; fi; sleep 1; done; exit 1\n"))
	f.message(f.origin, "Run sh busy.sh in the foreground with your normal shell tool. Wait for the process to finish, then end this turn. Do not start another errand.")
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(f.checkout, "parent-busy.txt"))
		return err == nil && f.scalar("SELECT state FROM task_sessions WHERE id=?", f.origin) == "RUNNING"
	}, 55*time.Second, 200*time.Millisecond)
}

func logRecoveryFixture(t *testing.T, f *liveErrandHost) {
	t.Helper()
	for _, query := range []string{
		"SELECT e.state||'/'||a.phase FROM errands e JOIN errand_attempts a ON a.errand_id=e.id LIMIT 1",
		"SELECT state||'/'||outcome FROM managed_input_receipts WHERE origin='errand' LIMIT 1",
		"SELECT state FROM agent_delivery_submissions WHERE id LIKE 'prompt:errand-return:%' LIMIT 1",
		"SELECT state||'/'||COALESCE(agent_profile_id,'')||'/'||COALESCE(json_extract(agent_profile_snapshot,'$.model'),'') FROM task_sessions LIMIT 1",
	} {
		var value string
		if err := f.db.QueryRow(query).Scan(&value); err == nil {
			t.Log(query, value)
		}
	}
	data, _ := os.ReadFile(f.log.Name())
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, "recover retained errand attempt") || strings.Contains(line, "read retained errand attempts") || strings.Contains(line, "failed to record accepted managed input") {
			t.Log(line)
		}
	}
}

func awaitRetainedWake(t *testing.T, f *liveErrandHost, id string, loseReceipt bool) {
	t.Helper()
	query := `SELECT count(*) FROM errand_returns o JOIN managed_input_receipts r ON r.input_id=o.receipt_id
	JOIN agent_delivery_submissions d ON d.id='prompt:errand-return:' || r.input_id AND d.dispatch_attempt_id=d.id
	WHERE o.errand_id=? AND d.session_id=r.session_id AND d.incarnation_id=r.session_incarnation_id `
	if loseReceipt {
		query += "AND r.state='uncertain' AND d.state='completed' AND d.terminal_sequence>0"
	} else {
		query += "AND r.turn_id<>'' AND r.execution_id<>''"
	}
	require.Eventually(t, func() bool {
		var n int
		return f.db.QueryRow(query, id).Scan(&n) == nil && n == 1
	}, 90*time.Second, 250*time.Millisecond, "identified report was not accepted by its original parent")
	if loseReceipt {
		turns := f.scalar("SELECT count(*) FROM task_session_turns WHERE task_session_id=?", f.origin)
		f.stop()
		f.start()
		require.Never(t, func() bool {
			return f.scalar("SELECT count(*) FROM task_session_turns WHERE task_session_id=?", f.origin) != turns
		}, 6*time.Second, 300*time.Millisecond)
		require.Equal(t, "0", f.scalar("SELECT count(*) FROM queued_messages WHERE session_id=?", f.origin))
	}
}

// Keep an OS handle to the exact child before killing its backend parent.
func retainTestRuntimeHandle(t *testing.T, f *liveErrandHost) {
	t.Helper()
	var runtime *os.Process
	require.Eventually(t, func() bool {
		files, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", f.cmd.Process.Pid))
		for _, file := range files {
			children, _ := os.ReadFile(file)
			for _, child := range strings.Fields(string(children)) {
				pid, err := strconv.Atoi(child)
				if err != nil {
					continue
				}
				process, err := os.FindProcess(pid)
				if err != nil {
					continue
				}
				exe, err := os.Readlink("/proc/" + child + "/exe")
				if err == nil && exe == filepath.Join(f.bin, "agentctl") {
					runtime = process
					return true
				}
				_ = process.Release()
			}
		}
		return false
	}, 15*time.Second, 200*time.Millisecond)
	t.Cleanup(func() {
		f.stop()
		err := runtime.Signal(syscall.SIGTERM)
		if !errors.Is(err, os.ErrProcessDone) {
			require.NoError(t, err)
		}
		require.Eventually(t, func() bool {
			if errors.Is(runtime.Signal(syscall.Signal(0)), os.ErrProcessDone) {
				return true
			}
			status, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/stat", runtime.Pid))
			return os.IsNotExist(readErr) || strings.Contains(string(status), ") Z ")
		}, 30*time.Second, 100*time.Millisecond)
		_ = runtime.Release()
	})
}
