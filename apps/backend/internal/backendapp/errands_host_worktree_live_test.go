//go:build linux

package backendapp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/kandev/kandev/internal/agentctl/server/workerdomain"
	"github.com/stretchr/testify/require"
)

type liveErrandHost struct {
	survival                                            bool
	t                                                   *testing.T
	root, bin, origin, sibling, task, profile, checkout string
	db                                                  *sql.DB
	port, control, instances                            int
	cmd                                                 *exec.Cmd
	log                                                 *os.File
	path                                                string
}

func newLiveErrandHost(t *testing.T) *liveErrandHost { return newLiveErrandHostWithSurvival(t, false) }

func newLiveErrandHostWithSurvival(t *testing.T, survival bool) *liveErrandHost {
	t.Helper()
	binary := os.Getenv("KANDEV_TEST_PINNED_CODEX_ACP")
	if binary == "" {
		var err error
		binary, err = exec.LookPath("codex-acp")
		require.NoError(t, err)
	}
	require.NoError(t, workerdomain.CheckCommand(binary), "install the qualified Codex ACP build or set KANDEV_TEST_PINNED_CODEX_ACP")
	f := &liveErrandHost{survival: survival, t: t, root: t.TempDir(), port: freePort(t), control: freePort(t), instances: liveErrandPortRange(t)}
	f.bin = filepath.Join(f.root, "bin")
	candidateBin := os.Getenv("KANDEV_TEST_ERRAND_BIN_DIR")
	if candidateBin != "" {
		require.True(t, filepath.IsAbs(candidateBin))
		f.bin = candidateBin
	}
	for _, dir := range []string{"bin", "data", "home", "home/.codex"} {
		require.NoError(t, os.MkdirAll(filepath.Join(f.root, dir), 0700))
	}
	f.path = f.bin + ":" + filepath.Dir(binary) + ":" + os.Getenv("PATH")
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		login, err := os.UserHomeDir()
		require.NoError(t, err)
		home = filepath.Join(login, ".codex")
	}
	auth, err := os.ReadFile(filepath.Join(home, "auth.json"))
	require.NoError(t, err, "a real provider login is required")
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "home/.codex/auth.json"), auth, 0600))
	if candidateBin == "" {
		build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-tags", "fts5", "-o", f.bin+string(os.PathSeparator), "./cmd/kandev", "./cmd/agentctl")
		build.Dir = filepath.Join("..", "..")
		output, err := build.CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	f.log, err = os.OpenFile(filepath.Join(f.root, "backend.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.log.Close() })
	f.db, err = sql.Open("sqlite3", filepath.Join(f.root, "data", "proof.db")+"?_busy_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.db.Close() })
	t.Cleanup(f.stop)
	f.start()
	return f
}

func liveErrandPortRange(t *testing.T) int {
	t.Helper()
	for range 50 {
		port := freePort(t)
		var held []net.Listener
		for i := range 16 {
			l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port+i))
			if err != nil {
				break
			}
			held = append(held, l)
		}
		for _, l := range held {
			_ = l.Close()
		}
		if len(held) == 16 {
			return port
		}
	}
	t.Fatal("could not reserve a disposable instance port range")
	return 0
}

func (f *liveErrandHost) start() {
	t := f.t
	t.Helper()
	f.cmd = exec.Command(filepath.Join(f.bin, "kandev"), "__backend")
	f.cmd.Dir = filepath.Join(f.root, "home")
	f.cmd.Stdout, f.cmd.Stderr = f.log, f.log
	f.cmd.Env = []string{"PATH=" + f.path, "HOME=" + f.cmd.Dir, "CODEX_HOME=" + filepath.Join(f.cmd.Dir, ".codex"),
		"XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR"), "DBUS_SESSION_BUS_ADDRESS=" + os.Getenv("DBUS_SESSION_BUS_ADDRESS"),
		"KANDEV_HOME_DIR=" + filepath.Join(f.root, "data"), "KANDEV_DATABASE_PATH=" + filepath.Join(f.root, "data/proof.db"),
		"KANDEV_SERVER_HOST=127.0.0.1", "KANDEV_SERVER_PORT=" + strconv.Itoa(f.port), "KANDEV_AGENT_STANDALONE_HOST=127.0.0.1",
		"KANDEV_AGENT_STANDALONE_PORT=" + strconv.Itoa(f.control), "AGENTCTL_INSTANCE_PORT_BASE=" + strconv.Itoa(f.instances),
		"KANDEV_WEB_DIST_DIR=" + os.Getenv("KANDEV_TEST_ERRAND_WEB_DIST"),
		"AGENTCTL_INSTANCE_PORT_MAX=" + strconv.Itoa(f.instances+15), "KANDEV_DOCKER_ENABLED=false", "KANDEV_MOCK_AGENT=false", "KANDEV_FEATURES_AGENT_SURVIVAL=" + strconv.FormatBool(f.survival)}
	require.NoError(t, f.cmd.Start())
	require.Eventually(t, func() bool {
		client := &http.Client{Timeout: time.Second}
		r, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/ready", f.port))
		if err != nil {
			return false
		}
		_ = r.Body.Close()
		return r.StatusCode == http.StatusOK
	}, 45*time.Second, 200*time.Millisecond)
}

func (f *liveErrandHost) stop() {
	if f.cmd == nil {
		return
	}
	cmd := f.cmd
	f.cmd = nil
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(35 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		f.t.Error("disposable backend exceeded shutdown deadline")
	}
}

func (f *liveErrandHost) post(route string, body map[string]any) map[string]any {
	t := f.t
	t.Helper()
	input, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/v1%s", f.port, route), bytes.NewReader(input))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var result map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
	require.Less(t, resp.StatusCode, 300, "%s: %v", route, result["error"])
	return result
}

func (f *liveErrandHost) ws(action string, payload map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(f.t.Context(), 30*time.Second)
	defer cancel()
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, fmt.Sprintf("ws://127.0.0.1:%d/ws", f.port), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	id := uuid.NewString()
	if err = conn.WriteJSON(map[string]any{"id": id, "type": "request", "action": action, "payload": payload, "timestamp": time.Now().UTC()}); err != nil {
		return nil, err
	}
	for {
		var reply struct {
			ID, Type string
			Payload  json.RawMessage
		}
		if err = conn.ReadJSON(&reply); err != nil {
			return nil, err
		}
		if reply.ID != id {
			continue
		}
		var result map[string]any
		if err = json.Unmarshal(reply.Payload, &result); err != nil {
			return nil, err
		}
		if reply.Type == "error" {
			return nil, fmt.Errorf("%s: %v", action, result["message"])
		}
		return result, nil
	}
}

func (f *liveErrandHost) scalar(query string, args ...any) string {
	f.t.Helper()
	var value string
	require.NoError(f.t, f.db.QueryRow(query, args...).Scan(&value))
	return value
}

func (f *liveErrandHost) createSessions() {
	t := f.t
	t.Helper()
	repo := filepath.Join(f.root, "repo")
	require.NoError(t, os.Mkdir(repo, 0700))
	for _, args := range [][]string{{"init", "-b", "main"}, {"add", "--", "sentinel.txt"}, {"-c", "user.name=Proof", "-c", "user.email=fixture@localhost", "commit", "-m", "Disposable checkout"}} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, "sentinel.txt"), []byte("original\n"), 0600))
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	require.Eventually(t, func() bool {
		return f.db.QueryRow("SELECT p.id FROM agent_profiles p JOIN agents a ON p.agent_id=a.id WHERE a.name='codex-acp'").Scan(&f.profile) == nil
	}, 30*time.Second, 200*time.Millisecond)
	_, err := f.db.Exec("UPDATE agent_profiles SET model='gpt-6.1-sol',name='Codex proof',user_modified=1 WHERE id=?", f.profile)
	require.NoError(t, err)
	ws := f.scalar("SELECT id FROM workspaces")
	source := f.post("/workspaces/"+ws+"/repositories", map[string]any{"name": "proof", "source_type": "local", "local_path": repo, "default_branch": "main", "pull_before_worktree": false})
	workflow := f.scalar("SELECT workflow_id FROM workflow_steps WHERE name='In Progress'")
	step := f.scalar("SELECT id FROM workflow_steps WHERE workflow_id=? AND name='In Progress'", workflow)
	executorProfile := f.scalar("SELECT id FROM executor_profiles WHERE executor_id='exec-worktree'")
	task := f.post("/tasks", map[string]any{"workspace_id": ws, "workflow_id": workflow, "workflow_step_id": step, "repository_ids": []any{source["id"]}, "executor_id": "exec-worktree", "executor_profile_id": executorProfile, "agent_profile_id": f.profile, "start_agent": true, "title": "Disposable proof", "description": "Use your shell to write 'parent ready' to parent-ready.txt and finish your turn."})
	f.task = task["id"].(string)
	f.origin = task["session_id"].(string)
	require.Eventually(t, func() bool {
		var path string
		if f.db.QueryRow("SELECT workspace_path FROM task_sessions WHERE id=?", f.origin).Scan(&path) != nil || path == "" {
			return false
		}
		f.checkout = path
		_, err := os.Stat(filepath.Join(path, "parent-ready.txt"))
		return err == nil
	}, 60*time.Second, 200*time.Millisecond)
	require.True(t, filepath.IsAbs(f.checkout))
	rel, err := filepath.Rel(f.root, f.checkout)
	require.NoError(t, err)
	require.True(t, filepath.IsLocal(rel))
}

func (f *liveErrandHost) launchSiblingWriter() {
	t := f.t
	t.Helper()
	executorProfile := f.scalar("SELECT executor_profile_id FROM task_sessions WHERE id=?", f.origin)
	sibling, err := f.ws("session.launch", map[string]any{"task_id": f.task, "intent": "start", "agent_profile_id": f.profile, "profile_explicit": true, "executor_id": "exec-worktree", "executor_profile_id": executorProfile, "prompt": "Run sh sibling.sh in the foreground with your normal shell tool. It appends to sibling-ticks in this disposable checkout. Wait for the finite command to finish."})
	require.NoError(t, err)
	f.sibling = sibling["session_id"].(string)
	require.Eventually(t, func() bool { _, err := os.Stat(filepath.Join(f.checkout, "sibling-ticks")); return err == nil }, 60*time.Second, 200*time.Millisecond)
	require.Equal(t, f.checkout, f.scalar("SELECT workspace_path FROM task_sessions WHERE id=?", f.sibling))
}

func (f *liveErrandHost) message(session, prompt string) {
	f.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		_, err := f.ws("message.add", map[string]any{"task_id": f.task, "session_id": session, "content": prompt})
		if err == nil {
			return
		}
		if !strings.Contains(err.Error(), "Agent is currently processing") || time.Now().After(deadline) {
			f.t.Fatalf("send prompt to disposable session %s: %v", session, err)
		}
		time.Sleep(400 * time.Millisecond)
	}
}
