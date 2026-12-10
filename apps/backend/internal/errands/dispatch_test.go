package errands_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/handlers"
	"github.com/kandev/kandev/internal/mcp/profile"
	"github.com/kandev/kandev/internal/mcp/scope"
	ws "github.com/kandev/kandev/pkg/websocket"
	"github.com/stretchr/testify/require"
)

func TestErrandAuthenticatedDispatch(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		h := handlers.NewHandlers(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, logger.Default())
		h.SetErrands(f.store)
		d := ws.NewDispatcher()
		h.RegisterHandlers(d)
		call := func(ctx context.Context, action string, payload any) *ws.Message {
			data, err := json.Marshal(payload)
			require.NoError(t, err)
			resp, err := d.Dispatch(ctx, &ws.Message{ID: "request", Action: action, Payload: data})
			require.NoError(t, err)
			return resp
		}
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		principal := scope.Principal{WorkspaceID: f.origin.WorkspaceID, CallerTaskID: f.origin.TaskID, CallerSessionID: f.origin.SessionID, Surface: profile.SurfaceKanbanTask}
		pctx := scope.WithPrincipal(ctx, principal)
		start := ws.ActionMCPStartErrand
		require.Contains(t, string(call(ctx, start, f.brief).Payload), ws.ErrorCodeForbidden)
		retry := call(pctx, start, f.brief)
		require.Contains(t, string(retry.Payload), a.ErrandID)
		require.Contains(t, string(retry.Payload), `"replayed":true`)
		require.NotContains(t, string(retry.Payload), a.Token)
		sibling := principal
		sibling.CallerSessionID = "sibling"
		req := map[string]any{"errand_id": a.ErrandID}
		for _, action := range []string{ws.ActionMCPGetErrand, ws.ActionMCPCancelErrand} {
			require.Contains(t, string(call(ctx, action, req).Payload), ws.ErrorCodeForbidden)
			require.Contains(t, string(call(scope.WithPrincipal(ctx, sibling), action, req).Payload), ws.ErrorCodeForbidden)
		}
		require.NoError(t, f.store.BeginAllocation(ctx, a))
		require.NoError(t, f.store.Bind(ctx, a, errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}))
		require.NoError(t, f.store.Start(ctx, a))
		require.NoError(t, f.store.RecordFrame(ctx, a, outputEvent(a, 1, "fixture write")))
		got := call(pctx, ws.ActionMCPGetErrand, req)
		require.Contains(t, string(got.Payload), "fixture write")
		require.NotContains(t, string(got.Payload), a.Token)
		worker := scope.WithErrandPrincipal(ctx, scope.ErrandPrincipal{ErrandID: a.ErrandID, AttemptID: a.ID, ExecutionID: a.ExecutionID, SubmissionID: a.SubmissionID, AllocationToken: a.Token})
		report := map[string]any{"errand_id": a.ErrandID, "attempt_id": a.ID, "execution_id": a.ExecutionID, "submission_id": "foreign", "report": types.ErrandReport{Outcome: "succeeded", Summary: "fixture"}}
		require.Contains(t, string(call(worker, ws.ActionMCPCompleteErrand, report).Payload), ws.ErrorCodeForbidden)
		report["submission_id"] = a.SubmissionID
		require.Contains(t, string(call(pctx, ws.ActionMCPCompleteErrand, report).Payload), ws.ErrorCodeForbidden)
		require.NotContains(t, string(call(worker, ws.ActionMCPCompleteErrand, report).Payload), `"recorded":true`)
		report["report"] = types.ErrandReport{Outcome: "succeeded", Summary: "fixture", Evidence: []string{"fixture write"}}
		require.Contains(t, string(call(worker, ws.ActionMCPCompleteErrand, report).Payload), `"recorded":true`)
		got = call(pctx, ws.ActionMCPCancelErrand, req)
		require.Contains(t, string(got.Payload), "stopping")
		require.NotContains(t, string(got.Payload), a.Token)
	})
}
