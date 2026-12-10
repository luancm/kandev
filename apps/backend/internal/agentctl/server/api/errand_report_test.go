package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/server/config"
	"github.com/kandev/kandev/internal/agentctl/server/process"
	"github.com/kandev/kandev/internal/agentctl/types"
	mcpserver "github.com/kandev/kandev/internal/mcp/server"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-003.1
func TestErrandReportSurface(t *testing.T) {
	serverFor := func(id string) *Server {
		log := newTestLogger()
		cfg, err := (&config.Config{}).NewInstanceConfig(31000, &config.InstanceOverrides{InstanceID: id, ScopedMCPRoutes: true, ErrandAttempt: &types.ErrandAttempt{ErrandID: "errand", AttemptID: id, AllocationToken: "allocation-" + id, SubmissionID: "submission-" + id}})
		require.NoError(t, err)
		cfg.WorkDir = t.TempDir()
		backend := mcpserver.NewChannelBackendClient(log)
		t.Cleanup(backend.Close)
		ordinary := mcpserver.New(backend, "", "", cfg.Port, log, "", false, mcpserver.ModeTask)
		return NewServer(cfg, process.NewManager(cfg, log), ordinary, backend, log)
	}
	one, two := serverFor("one"), serverFor("two")
	supplied := []types.McpServer{{Name: "parent"}}
	servers, err := one.sessionMCPServers(supplied)
	require.NoError(t, err)
	require.Len(t, servers, 1)
	report := servers[0]
	require.Equal(t, "errand_report", report.Name)
	require.NotEmpty(t, report.Headers["Authorization"])
	endpoint, err := url.Parse(report.URL)
	require.NoError(t, err)
	list := func(server *Server, path, authorization string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", authorization)
		w := httptest.NewRecorder()
		server.Router().ServeHTTP(w, r)
		return w
	}
	require.Equal(t, http.StatusUnauthorized, list(one, endpoint.Path, "").Code)
	other, err := two.sessionMCPServers(nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, list(one, endpoint.Path, other[0].Headers["Authorization"]).Code)
	w := list(one, endpoint.Path, report.Headers["Authorization"])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result struct {
		Result struct{ Tools []struct{ Name string } }
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.Len(t, result.Result.Tools, 1)
	require.Equal(t, "complete_errand_kandev", result.Result.Tools[0].Name)
}
