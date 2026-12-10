package mcp

import (
	"context"
	"encoding/json"

	ws "github.com/kandev/kandev/pkg/websocket"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func (s *Server) registerErrandTools() {
	const list = "list_errands_kandev"
	s.mcpServer.AddTool(mcp.NewTool(list,
		mcp.WithDescription("List summaries of errands started by this session."),
		mcp.WithString("cursor", mcp.Description("Resume after the previous page's next_cursor.")),
		mcp.WithNumber("limit", mcp.Description("Maximum summaries (1 to 200, default 50).")),
		mcp.WithReadOnlyHintAnnotation(true)), s.wrapHandler(list, s.forwardErrand(ws.ActionMCPListErrands)))
	const name = "start_errand_kandev"
	s.mcpServer.AddTool(mcp.NewTool(name,
		mcp.WithDescription("Start an errand in this session's existing Host Worktree. Repeat the same request ID and brief to retrieve its admission."),
		mcp.WithString("request_id", mcp.Required()), mcp.WithString("name", mcp.Required()), mcp.WithString("prompt", mcp.Required()),
		mcp.WithString("agent_profile"), mcp.WithArray("assigned_paths", mcp.Items(map[string]any{"type": "string"})),
		mcp.WithIdempotentHintAnnotation(true)), s.wrapSensitiveHandler(name, s.forwardErrand(ws.ActionMCPStartErrand)))
	for _, tool := range []struct{ name, action, description string }{
		{"get_errand_kandev", ws.ActionMCPGetErrand, "Read this session's errand, terminal report and a bounded page of worker output. Join frame fragments by sequence and byte offset."},
		{"cancel_errand_kandev", ws.ActionMCPCancelErrand, "Request scoped cancellation of this session's errand. Partial edits may remain."},
	} {
		opts := []mcp.ToolOption{mcp.WithDescription(tool.description), mcp.WithString("errand_id", mcp.Required()), mcp.WithIdempotentHintAnnotation(true)}
		if tool.action == ws.ActionMCPGetErrand {
			opts = append(opts, mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithNumber("after", mcp.Description("Exclusive output sequence from next_cursor")),
				mcp.WithString("cursor", mcp.Description("Resume an incomplete frame with next_chunk_cursor instead of after")),
				mcp.WithNumber("limit", mcp.Description("Maximum frames (1 to 200)")))
		}
		s.mcpServer.AddTool(mcp.NewTool(tool.name, opts...), s.wrapHandler(tool.name, s.errandHandler(tool.action)))
	}
}

func (s *Server) errandHandler(action string) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := req.RequireString("errand_id")
		if err != nil {
			return mcp.NewToolResultError("errand_id is required"), nil
		}
		payload := map[string]any{"errand_id": id}
		if action == ws.ActionMCPGetErrand {
			payload["after"] = req.GetInt("after", 0)
			payload["cursor"] = req.GetString("cursor", "")
			payload["limit"] = req.GetInt("limit", 0)
		}
		var result json.RawMessage
		if err = s.backend.RequestPayload(ctx, action, payload, &result); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(result)), nil
	}
}

func (s *Server) forwardErrand(action string) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var result json.RawMessage
		if err := s.backend.RequestPayload(ctx, action, req.GetArguments(), &result); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(result)), nil
	}
}
