package acp

import (
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/coder/acp-go-sdk"
	acpclient "github.com/kandev/kandev/internal/agentctl/server/acp"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.1
func TestErrandReceiverDeniesHostTools(t *testing.T) {
	dir := t.TempDir()
	const marker = "assigned fixture"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture"), []byte(marker), 0600))
	a := newTestAdapterForAgent("codex-acp")
	t.Cleanup(func() { _ = a.Close() })
	a.acpClient = acpclient.NewClient(acpclient.WithWorkspaceRoot(dir))
	request := sdk.ReadTextFileRequest{Path: "fixture"}
	read, err := a.sessionClient().ReadTextFile(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, marker, read.Content)
	a.cfg.DenyHostTools = true
	receiver := a.sessionClient()
	_, err = receiver.ReadTextFile(t.Context(), request)
	require.Error(t, err)
	_, err = receiver.WriteTextFile(t.Context(), sdk.WriteTextFileRequest{Path: "fixture", Content: "unused"})
	require.Error(t, err)
	_, err = receiver.CreateTerminal(t.Context(), sdk.CreateTerminalRequest{})
	require.Error(t, err)
	_, err = receiver.ReleaseTerminal(t.Context(), sdk.ReleaseTerminalRequest{})
	require.Error(t, err)
	unchanged, err := os.ReadFile(filepath.Join(dir, "fixture"))
	require.NoError(t, err)
	require.Equal(t, marker, string(unchanged))
}
