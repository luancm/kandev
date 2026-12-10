package handlers

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/mcp/profile"
	"github.com/kandev/kandev/internal/mcp/scope"
	ws "github.com/kandev/kandev/pkg/websocket"
)

func errandError(msg *ws.Message, err error) (*ws.Message, error) {
	switch {
	case errors.Is(err, errands.ErrUnavailable):
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeForbidden, "Errand unavailable", nil)
	case errors.Is(err, errands.ErrConflict):
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeConflict, "Errand request conflicts with its recorded state", nil)
	default:
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeInternalError, "Errand storage unavailable", nil)
	}
}

func (h *Handlers) parentErrand(ctx context.Context, msg *ws.Message) (*ws.Message, error) {
	p, ok := scope.PrincipalFromContext(ctx)
	if !ok || p.Surface != profile.SurfaceKanbanTask || p.WorkspaceID == "" || h.errands == nil {
		return errandError(msg, errands.ErrUnavailable)
	}
	o := errands.Origin{WorkspaceID: p.WorkspaceID, TaskID: p.CallerTaskID, SessionID: p.CallerSessionID}
	if msg.Action == ws.ActionMCPStartErrand {
		return h.admitErrand(ctx, msg, o)
	}
	var req struct {
		ID     string `json:"errand_id"`
		After  int64  `json:"after"`
		Cursor string `json:"cursor"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(msg.Payload, &req); err != nil || (req.ID == "" && msg.Action != ws.ActionMCPListErrands) {
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeBadRequest, "Invalid errand request", nil)
	}
	if msg.Action == ws.ActionMCPListErrands {
		page, err := h.errands.List(ctx, o, req.Cursor, req.Limit)
		if err != nil {
			return errandError(msg, err)
		}
		return ws.NewResponse(msg.ID, msg.Action, page)
	}
	if msg.Action == ws.ActionMCPCancelErrand {
		detail, err := h.errands.Cancel(ctx, o, req.ID)
		if err != nil {
			return errandError(msg, err)
		}
		return ws.NewResponse(msg.ID, msg.Action, detail)
	}
	page, err := h.errands.ReadPosition(ctx, o, req.ID, req.After, req.Cursor, req.Limit)
	if err != nil {
		return errandError(msg, err)
	}
	return ws.NewResponse(msg.ID, msg.Action, page)
}

func (h *Handlers) admitErrand(ctx context.Context, msg *ws.Message, o errands.Origin) (*ws.Message, error) {
	var brief errands.Brief
	if err := json.Unmarshal(msg.Payload, &brief); err != nil {
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeBadRequest, "Invalid errand brief", nil)
	}
	admission, err := h.errands.Admit(ctx, o, brief, h.errandQualifier)
	if err != nil {
		return errandError(msg, err)
	}
	return ws.NewResponse(msg.ID, msg.Action, admission)
}

func (h *Handlers) completeErrand(ctx context.Context, msg *ws.Message) (*ws.Message, error) {
	p, ok := scope.ErrandPrincipalFromContext(ctx)
	if !ok || h.errands == nil {
		return errandError(msg, errands.ErrUnavailable)
	}
	var req struct {
		ID         string             `json:"errand_id"`
		Attempt    string             `json:"attempt_id"`
		Execution  string             `json:"execution_id"`
		Submission string             `json:"submission_id"`
		Report     types.ErrandReport `json:"report"`
	}
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeBadRequest, "Invalid report", nil)
	}
	if req.ID != p.ErrandID || req.Attempt != p.AttemptID || req.Execution != p.ExecutionID || req.Submission != p.SubmissionID {
		return errandError(msg, errands.ErrUnavailable)
	}
	if err := req.Report.Validate(); err != nil {
		return ws.NewError(msg.ID, msg.Action, ws.ErrorCodeValidation, err.Error(), nil)
	}
	if err := h.errands.RecordReport(ctx, p, req.Report); err != nil {
		return errandError(msg, err)
	}
	return ws.NewResponse(msg.ID, msg.Action, map[string]bool{"recorded": true})
}

func (h *Handlers) SetErrands(store *errands.Store) { h.errands = store }

func (h *Handlers) SetErrandQualification(qualify errands.QualifyFunc) { h.errandQualifier = qualify }
