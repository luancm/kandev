package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/kandev/kandev/internal/agentctl/types"
	ws "github.com/kandev/kandev/pkg/websocket"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// The attempt listener serves only a data submission. The credential grants
// access to this registry and never authenticates an instance control route.
func (s *Server) registerErrandReportRoute() {
	report, err := s.cfg.ErrandReportServer()
	if err != nil || s.mcpBackendClient == nil {
		return
	}
	registry := mcpserver.NewMCPServer("errand_report", "1", mcpserver.WithToolCapabilities(false))
	registry.AddTool(mcp.NewTool("complete_errand_kandev",
		mcp.WithDescription("Submit the outcome of this errand. A successful report requires observed evidence."),
		mcp.WithString("outcome", mcp.Required(), mcp.Enum("succeeded", "blocked", "failed")),
		mcp.WithString("summary", mcp.Required()),
		mcp.WithArray("evidence", mcp.WithStringItems(), mcp.MaxItems(50)),
		mcp.WithArray("touched_paths", mcp.WithStringItems(), mcp.MaxItems(50)),
		mcp.WithString("decision_needed"),
	), s.submitErrandReport)
	path := s.cfg.NativeMCPRoutePrefix + "/mcp"
	handler := mcpserver.NewStreamableHTTPServer(registry, mcpserver.WithEndpointPath(path), mcpserver.WithStateLess(true))
	s.router.POST(path, func(c *gin.Context) {
		if !tokenEqual(report.Headers["Authorization"], c.GetHeader("Authorization")) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		// Allow envelopes and JSON escaping around a bounded decoded report.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8*types.ErrandReportLimit)
		handler.ServeHTTP(c.Writer, c.Request)
	})
}

func (s *Server) submitErrandReport(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var report types.ErrandReport
	payload, err := json.Marshal(req.GetRawArguments())
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&report); err != nil {
		return mcp.NewToolResultError("invalid report fields"), nil
	}
	if err := report.Validate(); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// The backend verifies the authenticated stream and submission and commits
	// the candidate before replying. No caller-supplied target is forwarded.
	var response struct {
		Recorded bool `json:"recorded"`
	}
	bound := s.cfg.ErrandAttempt
	err = s.mcpBackendClient.RequestPayload(ctx, ws.ActionMCPCompleteErrand, map[string]any{
		"errand_id": bound.ErrandID, "attempt_id": bound.AttemptID, "execution_id": s.cfg.InstanceID,
		"submission_id": bound.SubmissionID, "report": report,
	}, &response)
	if err != nil || !response.Recorded {
		return mcp.NewToolResultError("errand report admission is unconfirmed"), nil
	}
	return mcp.NewToolResultText("Report recorded."), nil
}
