package backendapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/auth/authn"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/stretchr/testify/require"
)

const errandWorkspaceID = "errand-workspace"
const errandTaskID = "errand-task"
const errandSessionID = "errand-parent"
const errandForeignTaskID = "errand-foreign-task"

func seedErrandHTTP(t *testing.T, h bootStateTestHarness) (*errands.Store, errands.Attempt) {
	t.Helper()
	ctx := t.Context()
	repo := h.taskRepo
	require.NoError(t, repo.CreateWorkspace(ctx, &models.Workspace{ID: errandWorkspaceID, Name: "Errands", OwnerID: "owner"}))
	for _, id := range []string{errandTaskID, errandForeignTaskID} {
		require.NoError(t, repo.CreateTask(ctx, &models.Task{ID: id, WorkspaceID: errandWorkspaceID, Title: id}))
	}
	require.NoError(t, repo.UpsertWorkspaceMember(ctx, &models.WorkspaceMember{WorkspaceID: errandWorkspaceID, UserID: "viewer", Role: "viewer", AddedBy: "owner"}))
	require.NoError(t, repo.CreateTaskSession(ctx, &models.TaskSession{ID: errandSessionID, TaskID: errandTaskID, TaskEnvironmentID: "checkout", QueueIncarnationID: "origin-incarnation", State: models.TaskSessionStateRunning}))
	now := time.Now().UTC()
	h.db.MustExec("INSERT INTO task_session_turns(id,task_session_id,task_id,started_at,created_at,updated_at) VALUES ('origin-turn',?,?,?,?,?)", errandSessionID, errandTaskID, now, now, now)
	h.db.MustExec("INSERT INTO task_environments(id,task_id,ownership_generation,executor_type,status,workspace_path,created_at,updated_at) VALUES ('checkout',?,1,'worktree','ready','/fixture/checkout',?,?)", errandTaskID, now, now)
	h.db.MustExec("INSERT INTO task_environment_repos(id,task_environment_id,repository_id,worktree_id,worktree_path,worktree_branch,created_at,updated_at) VALUES ('repo-row','checkout','repo','worktree','/fixture/checkout','feature',?,?)", now, now)
	store, err := errands.NewStore(db.NewPool(h.db, h.db))
	require.NoError(t, err)
	origin := errands.Origin{WorkspaceID: errandWorkspaceID, TaskID: errandTaskID, SessionID: errandSessionID}
	attempt, _, err := store.Reserve(ctx, origin, errands.Brief{RequestID: "request", Name: "Trace retry", Prompt: "Find the first failure."}, errands.Profile{ID: "codex", Model: "gpt"})
	require.NoError(t, err)
	return store, attempt
}

// @covers AC-TASKS-ERRANDS-007.1
func TestErrandUserAPI(t *testing.T) {
	h := newBootStateTestHarness(t)
	store, attempt := seedErrandHTTP(t, h)
	router := gin.New()
	registerErrandRoutes(router, h.taskSvc, store)
	request := func(user, method, task, suffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/tasks/"+task+"/errands/"+attempt.ErrandID+suffix, nil)
		if user != "" {
			req = req.WithContext(authn.WithIdentity(req.Context(), authn.Identity{UserID: user, Role: authn.RoleMember}))
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	read := request("viewer", http.MethodGet, errandTaskID, "")
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	var detail errands.Detail
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &detail))
	require.Equal(t, "Trace retry", detail.Brief.Name)
	require.Equal(t, "gpt", detail.Model)
	require.Equal(t, "starting", detail.State)
	for _, user := range []string{"outsider", ""} {
		require.Equal(t, http.StatusNotFound, request(user, http.MethodGet, errandTaskID, "").Code)
		require.Equal(t, http.StatusNotFound, request(user, http.MethodGet, errandTaskID, "/output").Code)
		require.Equal(t, http.StatusNotFound, request(user, http.MethodPost, errandTaskID, "/cancel").Code)
	}
	require.Equal(t, http.StatusNotFound, request("owner", http.MethodGet, errandForeignTaskID, "").Code)
	require.Equal(t, http.StatusNotFound, request("owner", http.MethodPost, errandForeignTaskID, "/cancel").Code)
	require.Equal(t, http.StatusNotFound, request("viewer", http.MethodPost, errandTaskID, "/cancel").Code)
	cancel := request("owner", http.MethodPost, errandTaskID, "/cancel")
	require.Equal(t, http.StatusOK, cancel.Code, cancel.Body.String())
	require.NoError(t, json.Unmarshal(cancel.Body.Bytes(), &detail))
	require.Equal(t, "cancelled", detail.State)
	require.Equal(t, "pending", detail.ReturnState)
	sibling := errands.Origin{WorkspaceID: errandWorkspaceID, TaskID: errandTaskID, SessionID: "sibling"}
	_, err := store.Read(t.Context(), sibling, attempt.ErrandID, 0, 1)
	require.ErrorIs(t, err, errands.ErrUnavailable)
	_, err = store.Cancel(t.Context(), sibling, attempt.ErrandID)
	require.ErrorIs(t, err, errands.ErrUnavailable)
}

// @covers AC-TASKS-ERRANDS-007.1
func TestErrandUserAPIDeniesAccessDuringWorkspaceCleanup(t *testing.T) {
	h := newBootStateTestHarness(t)
	store, attempt := seedErrandHTTP(t, h)
	require.NoError(t, h.taskRepo.DeleteWorkspace(t.Context(), errandWorkspaceID))
	router := gin.New()
	registerErrandRoutes(router, h.taskSvc, store)
	base := "/api/v1/tasks/" + errandTaskID + "/errands/" + attempt.ErrandID
	for _, endpoint := range []struct{ method, suffix string }{
		{http.MethodGet, ""},
		{http.MethodGet, "/output"},
		{http.MethodPost, "/cancel"},
	} {
		req := httptest.NewRequest(endpoint.method, base+endpoint.suffix, nil)
		req = req.WithContext(authn.WithIdentity(req.Context(), authn.Identity{UserID: "outsider", Role: authn.RoleMember}))
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equal(t, http.StatusNotFound, resp.Code, "%s %s", endpoint.method, endpoint.suffix)
	}
	var state string
	require.NoError(t, h.db.Get(&state, "SELECT state FROM errands WHERE id=?", attempt.ErrandID))
	require.Equal(t, "starting", state)
}

// @covers AC-TASKS-ERRANDS-006.1
func TestErrandPaging(t *testing.T) {
	h := newBootStateTestHarness(t)
	store, attempt := seedErrandHTTP(t, h)
	router := gin.New()
	registerErrandRoutes(router, h.taskSvc, store)
	request := func(query string) *httptest.ResponseRecorder {
		path := "/api/v1/tasks/" + errandTaskID + "/errands/" + attempt.ErrandID + "/output?" + query
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(authn.WithIdentity(req.Context(), authn.Identity{UserID: "owner", Role: authn.RoleMember}))
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	ctx := t.Context()
	require.NoError(t, store.BeginAllocation(ctx, attempt))
	require.NoError(t, store.Bind(ctx, attempt, errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}))
	require.NoError(t, store.Start(ctx, attempt))
	appendFrame := func(sequence uint64, event streams.AgentEvent) {
		event.DeliveryStreamID = attempt.StreamID
		event.DeliverySubmissionID = attempt.SubmissionID
		event.DeliverySequence = sequence
		require.NoError(t, store.RecordFrame(ctx, attempt, event))
	}
	appendFrame(1, streams.AgentEvent{Type: streams.EventTypeMCPAttachment, Text: "private launch envelope"})
	appendFrame(2, streams.AgentEvent{Type: streams.EventTypeMessageChunk, Text: "first observation"})
	appendFrame(3, streams.AgentEvent{Type: streams.EventTypeToolUpdate, ToolTitle: "Read retry.log", ToolCallContents: []streams.ToolCallContentItem{
		{Type: "content", Content: &streams.ContentBlock{Type: "text", Text: "retry exhausted"}},
	}})
	appendFrame(4, streams.AgentEvent{Type: streams.EventTypePermissionRequest, PermissionTitle: "Read retry.log", ActionType: "file_read"})
	first := request("limit=1")
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	require.Equal(t, "no-store", first.Header().Get("Cache-Control"))
	var page errands.TaskOutput
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &page))
	require.Empty(t, page.Items)
	require.NotEmpty(t, page.Next)
	observation := request("limit=1&after=" + page.Next)
	require.Equal(t, http.StatusOK, observation.Code, observation.Body.String())
	page = errands.TaskOutput{}
	require.NoError(t, json.Unmarshal(observation.Body.Bytes(), &page))
	require.Equal(t, []errands.OutputItem{{Sequence: 2, Kind: "message_chunk", Text: "first observation"}}, page.Items)
	require.NotEmpty(t, page.Next)
	second := request("limit=1&after=" + page.Next)
	require.Equal(t, http.StatusOK, second.Code, second.Body.String())
	page = errands.TaskOutput{}
	require.NoError(t, json.Unmarshal(second.Body.Bytes(), &page))
	require.Equal(t, []errands.OutputItem{{Sequence: 3, Kind: "tool_update", Text: "Read retry.log\nretry exhausted"}}, page.Items)
	require.NotEmpty(t, page.Next)
	permission := request("limit=1&after=" + page.Next)
	require.Equal(t, http.StatusOK, permission.Code)
	page = errands.TaskOutput{}
	require.NoError(t, json.Unmarshal(permission.Body.Bytes(), &page))
	require.Equal(t, []errands.OutputItem{{Sequence: 4, Kind: "permission_request", Text: "Read retry.log"}}, page.Items)
	require.Empty(t, page.Next)
	require.Equal(t, http.StatusBadRequest, request("after=invalid").Code)

	longText := strings.Repeat("<aλ\x00\u2028", 10000)
	appendFrame(5, streams.AgentEvent{Type: streams.EventTypeMessageChunk, Text: longText})
	readLargeErrandFrame(t, request, longText)
}

func readLargeErrandFrame(t *testing.T, request func(string) *httptest.ResponseRecorder, want string) {
	t.Helper()
	var chunks strings.Builder
	var after string
	for range 10 {
		got := request("after=" + after)
		require.Equal(t, http.StatusOK, got.Code, got.Body.String())
		require.LessOrEqual(t, got.Body.Len(), 64<<10)
		var page errands.TaskOutput
		require.NoError(t, json.Unmarshal(got.Body.Bytes(), &page))
		for _, item := range page.Items {
			if item.Sequence == 5 {
				chunks.WriteString(item.Text)
			}
		}
		if page.Next == "" {
			require.NotEmpty(t, after)
			require.Equal(t, want, chunks.String())
			return
		}
		require.NotEqual(t, after, page.Next)
		after = page.Next
	}
	t.Fatal("output cursor did not reach the end of the frame")
}
