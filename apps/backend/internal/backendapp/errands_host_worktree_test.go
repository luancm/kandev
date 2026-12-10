//go:build linux

package backendapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-001.1
// @covers AC-TASKS-ERRANDS-002.2
// @covers AC-TASKS-ERRANDS-004.1
// @covers AC-TASKS-ERRANDS-005.1
func TestErrandHostWorktreeProvider(t *testing.T) {
	provider := os.Getenv("KANDEV_ERRAND_LIVE_AGENT")
	if provider == "" {
		t.Skip("set KANDEV_ERRAND_LIVE_AGENT=codex-acp for the real Host Worktree proof")
	}
	require.Equal(t, "codex-acp", provider)
	f := newLiveErrandHost(t)
	f.createSessions()
	f.write("sentinel.txt", []byte("preserve dirty tracked bytes\n"))
	f.write("unrelated.bin", []byte{0, 192, 42, 255})
	f.message(f.origin, "Use start_errand_kandev with request_id edit-1, name Assigned edit, assigned_paths [assigned.txt] and prompt: Write the exact text proof complete followed by a newline to assigned.txt in this checkout and call complete_errand_kandev with the outcome, evidence and path. Use your own profile. Call get_errand_kandev on the returned ID. Do not write assigned.txt yourself. End your turn.")
	success := f.awaitReturn("edit-1", "succeeded")
	require.Equal(t, []byte("proof complete\n"), f.read("assigned.txt"))
	require.Equal(t, "gpt-6.1-sol", f.scalar("SELECT model FROM errands WHERE id=?", success))
	f.cancelDuringEdit()
	require.Equal(t, []byte("preserve dirty tracked bytes\n"), f.read("sentinel.txt"))
	require.Equal(t, []byte{0, 192, 42, 255}, f.read("unrelated.bin"))
	cancelled := f.awaitReturn("cancel-1", "cancelled")
	before := f.receipts(success, cancelled)
	// End the control turns before restarting. A live ordinary parent turn
	// interrupted by shutdown can legitimately become a failed session.
	require.Eventually(t, func() bool {
		var n int
		err := f.db.QueryRow("SELECT COUNT(*) FROM task_sessions WHERE id IN (?,?) AND state='WAITING_FOR_INPUT'", f.origin, f.sibling).Scan(&n)
		return err == nil && n == 2
	}, 5*time.Minute, 400*time.Millisecond, "control turns did not finish")
	f.stop()
	f.start()
	require.Equal(t, before, f.receipts(success, cancelled))
	previous := f.scalar("SELECT COUNT(*) FROM task_session_messages WHERE task_session_id=? AND type='tool_call' AND content LIKE '%get_errand_kandev%' AND json_extract(metadata,'$.status')='complete'", f.origin)
	f.message(f.origin, "After the backend restart call get_errand_kandev on "+cancelled+" and "+success+" separately. Reply with just their two terminal states. Do not start another errand.")
	require.Eventually(t, func() bool {
		return f.scalar("SELECT COUNT(*) FROM task_session_messages WHERE task_session_id=? AND type='tool_call' AND content LIKE '%get_errand_kandev%' AND json_extract(metadata,'$.status')='complete'", f.origin) != previous && f.scalar("SELECT state FROM task_sessions WHERE id=?", f.origin) == "WAITING_FOR_INPUT"
	}, 60*time.Second, 400*time.Millisecond)
	final := f.scalar("SELECT lower(content) FROM task_session_messages WHERE task_session_id=? AND type='message' AND author_type='agent' ORDER BY created_at DESC LIMIT 1", f.origin)
	require.Contains(t, final, "cancelled")
	require.Contains(t, final, "succeeded")
	require.Equal(t, "2", f.scalar("SELECT COUNT(*) FROM task_sessions"))
}

func (f *liveErrandHost) read(name string) []byte {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.checkout, name))
	require.NoError(f.t, err)
	return data
}
func (f *liveErrandHost) write(name string, data []byte) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(filepath.Join(f.checkout, name), data, 0600))
}
func (f *liveErrandHost) awaitReturn(request, state string) string {
	f.t.Helper()
	var id string
	require.Eventually(f.t, func() bool {
		return f.db.QueryRow("SELECT e.id FROM errands e JOIN errand_returns r ON r.errand_id=e.id WHERE request_id=? AND e.state=? AND r.state='queued'", request, state).Scan(&id) == nil
	}, 90*time.Second, 400*time.Millisecond, "request %s did not deliver %s", request, state)
	return id
}

type liveWriterSizes struct{ Worker, Parent, Sibling int64 }

func (f *liveErrandHost) sizes() liveWriterSizes {
	size := func(name string) int64 {
		s, err := os.Stat(filepath.Join(f.checkout, name+"-ticks"))
		if err != nil {
			return 0
		}
		return s.Size()
	}
	return liveWriterSizes{size("worker"), size("parent"), size("sibling")}
}
func (f *liveErrandHost) cancelDuringEdit() {
	t := f.t
	t.Helper()
	for _, name := range []string{"worker", "parent", "sibling"} {
		f.write(name+".sh", []byte("set -eu\nexec 3>>"+name+"-ticks\nfor i in $(seq 1 800); do echo x >&3; sleep .25; done\n"))
	}
	f.launchSiblingWriter()
	f.message(f.origin, "Call start_errand_kandev with request_id cancel-1, name Cancel writer, assigned_paths [worker-ticks] and prompt: Run sh worker.sh in the foreground using the normal shell tool, leave it running until it finishes, then report. Do not run worker.sh yourself. Tell me the returned ID and finish your turn without cancelling.")
	require.Eventually(t, func() bool { return f.sizes().Worker >= 4 }, 60*time.Second, 200*time.Millisecond)
	id := f.scalar("SELECT id FROM errands WHERE request_id='cancel-1'")
	f.message(f.origin, "Run sh parent.sh in the foreground using the shell tool with yield_time_ms 500. Keep that live terminal session running and finish your turn immediately. Do not start another errand.")
	require.Eventually(t, func() bool { s := f.sizes(); return s.Parent >= 4 && s.Sibling >= 4 }, 45*time.Second, 200*time.Millisecond)
	first := f.sizes()
	require.Eventually(t, func() bool {
		now := f.sizes()
		return now.Worker > first.Worker && now.Parent > first.Parent && now.Sibling > first.Sibling
	}, 3*time.Second, 250*time.Millisecond)
	f.message(f.origin, "Call cancel_errand_kandev on "+id+" immediately, then get_errand_kandev to read its status. Leave the parent and sibling controls running.")
	require.Equal(t, id, f.awaitReturn("cancel-1", "cancelled"))
	frozen := f.sizes()
	time.Sleep(2 * time.Second)
	after := f.sizes()
	require.Equal(t, frozen.Worker, after.Worker)
	require.Greater(t, after.Parent, frozen.Parent)
	require.Greater(t, after.Sibling, frozen.Sibling)
	t.Logf("file bytes, worker/parent/sibling: before cancel %+v, confirmed stop %+v, two seconds later %+v", first, frozen, after)
}

func (f *liveErrandHost) receipts(ids ...string) []string {
	t := f.t
	t.Helper()
	var receipts []string
	for _, id := range ids {
		var raw, stream, msg, input, inc string
		err := f.db.QueryRow("SELECT a.stop_receipt,a.stream_id,r.message_id,r.input_id,e.incarnation_id FROM errand_attempts a JOIN errands e ON e.id=a.errand_id JOIN errand_returns r ON r.errand_id=e.id WHERE e.id=? AND e.session_id=?", id, f.origin).Scan(&raw, &stream, &msg, &input, &inc)
		require.NoError(t, err)
		var proof errands.StopReceipt
		require.NoError(t, json.Unmarshal([]byte(raw), &proof))
		require.Equal(t, "linux_cgroup_v2", proof.Class)
		require.True(t, proof.Boundary.Valid())
		require.True(t, proof.Empty && proof.StartsDrained && proof.PlacementClosed)
		require.Equal(t, "1", f.scalar("SELECT COUNT(*) FROM task_session_messages WHERE id=? AND task_session_id=?", msg, f.origin))
		require.Equal(t, "1", f.scalar("SELECT COUNT(*) FROM managed_input_receipts WHERE occurrence_key=?", "errand:"+id+":result:v1"))
		require.Equal(t, "1", f.scalar("SELECT COUNT(*) FROM managed_input_receipts WHERE input_id=? AND session_id=? AND session_incarnation_id=?", input, f.origin, inc))
		require.Equal(t, "0", f.scalar("SELECT COUNT(*) FROM agent_delivery_inbox WHERE stream_id=?", stream))
		require.NotEqual(t, "0", f.scalar("SELECT COUNT(*) FROM errand_events WHERE stream_id=?", stream))
		receipts = append(receipts, raw)
		t.Logf("errand %s at origin %s has message %s, admission %s, events inode %d", id, f.origin, msg, input, proof.Boundary.EventsInode)
	}
	return receipts
}
