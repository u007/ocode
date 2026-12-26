package mcp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/mcplog"
)

// setHomeTree points HOME and every XDG/Windows equivalent at ONE temp tree, so
// the MCP traffic log lands in the same place on darwin and Linux. A bare
// t.Setenv("HOME", …) is not enough: paths.GlobalDataDir() ignores
// XDG_DATA_HOME on darwin, and the package TestMain pins XDG_DATA_HOME.
func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

// useTestMCPLog gives the test its own empty log. Background MCP work from an
// earlier test can still append, so counts are read from this store only.
func useTestMCPLog(t *testing.T) {
	t.Helper()
	s, err := mcplog.Open(filepath.Join(t.TempDir(), "mcp-logs.db"), func() (int, error) { return 5, nil })
	if err != nil {
		t.Fatalf("mcplog.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	t.Cleanup(mcplog.UseStoreForTest(s))
}

// TestMCPLogOutboundStatusComesFromResultAndError: a tool failure is a result
// with isError set and a nil Go error, so the status must be read from the result.
// Arguments and result text are never stored.
func TestMCPLogOutboundStatusComesFromResultAndError(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	c := &MCPClient{name: "srv", isLocal: true}
	start := time.Now()
	args := map[string]interface{}{"name": "echo", "arguments": json.RawMessage(`{"secret":"hush"}`)}

	c.logOutbound("tools/call", args, start,
		json.RawMessage(`{"content":[{"type":"text","text":"tool text"}],"isError":true}`), nil)
	c.logOutbound("tools/call", args, start,
		json.RawMessage(`{"content":[{"type":"text","text":"fine"}],"isError":false}`), nil)
	c.logOutbound("tools/list", map[string]interface{}{}, start,
		json.RawMessage(`{"tools":[{"name":"a"},{"name":"b"}]}`), nil)
	c.logOutbound("tools/call", args, start, nil, errors.New("connection refused"))

	store, err := mcplog.Default()
	if err != nil {
		t.Fatalf("mcplog.Default: %v", err)
	}
	page, err := store.Search("", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 4 {
		t.Fatalf("rows = %d, want 4", page.Total)
	}
	// Newest first: transport error, tools/list, ok call, isError call.
	transportErr, list, okCall, isErrCall := page.Entries[0], page.Entries[1], page.Entries[2], page.Entries[3]
	if transportErr.Status != mcplog.StatusError || transportErr.Error != "connection refused" {
		t.Fatalf("transport error row = %+v", transportErr)
	}
	if list.Method != "tools/list" || list.Detail != "2 tools" || list.Transport != mcplog.TransportOutboundStdio || list.Peer != "srv" {
		t.Fatalf("tools/list row = %+v, want detail \"2 tools\" on outbound-stdio", list)
	}
	if okCall.Status != mcplog.StatusOK || okCall.Tool != "echo" {
		t.Fatalf("ok call row = %+v, want ok for echo", okCall)
	}
	if isErrCall.Status != mcplog.StatusError || isErrCall.Tool != "echo" || isErrCall.Error != "" ||
		isErrCall.Detail != "tool reported an error" {
		t.Fatalf("isError call row = %+v, want error with no stored result text", isErrCall)
	}
	for _, e := range page.Entries {
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), "hush") || strings.Contains(string(raw), "tool text") {
			t.Fatalf("row stores arguments or result text: %s", raw)
		}
	}
}
