package mcpcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/peerctl"
)

// setHomeTree points HOME and every XDG/AppData variable at one temp home, so
// config resolves to the same directory on every platform (the same rule as
// internal/config's helper).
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

// accessTestPeer registers a fake live app with two sessions and a tool host.
func accessTestPeer(t *testing.T) *fakePeer {
	t.Helper()
	host := &fakePeer{
		sessions: []peerctl.SessionInfo{
			{ID: "ses_a", Title: "first", Kind: peerctl.KindServe, PID: 1},
		},
		reply: `{"tabs":[],"total":0}`,
	}
	unregister, err := peerctl.Register(host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)
	return host
}

const (
	accessInit     = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"Cursor IDE"}}}`
	accessPing     = `{"jsonrpc":"2.0","id":2,"method":"ping"}`
	accessToolsLst = `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`
	accessList     = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`
	accessTabs     = `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"open_tabs","arguments":{"limit":5}}}`
	accessUnknown  = `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"no_such_tool","arguments":{}}}`
)

// TestMCPAccessDefaultEnabledServesTools: with no config file the toggle is
// absent, so the server answers tools/call as it did before the toggle existed.
func TestMCPAccessDefaultEnabledServesTools(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	accessTestPeer(t)

	replies := serveLines(t, false, accessInit, accessList)
	text, isErr := toolText(t, resultOf(t, replies, "4"))
	if isErr {
		t.Fatalf("default-enabled list_sessions refused: %s", text)
	}
}

// TestMCPAccessDisabledRefusesEveryToolsCall: with the toggle off, every
// tools/call is refused with the Settings message (including an unknown tool
// name), and no request reaches the peer tool host. initialize, ping and
// tools/list still answer.
func TestMCPAccessDisabledRefusesEveryToolsCall(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}

	replies := serveLines(t, false, accessInit, accessPing, accessToolsLst, accessList, accessTabs, accessUnknown)

	for _, id := range []string{"4", "5", "6"} {
		text, isErr := toolText(t, resultOf(t, replies, id))
		if !isErr {
			t.Fatalf("reply %s: tools/call must be refused while MCP access is off, got %q", id, text)
		}
		if text != config.MCPAccessOffMessage {
			t.Fatalf("reply %s: refusal text = %q, want %q", id, text, config.MCPAccessOffMessage)
		}
	}
	for _, id := range []string{"1", "2", "3"} {
		resultOf(t, replies, id)
	}
	if calls := host.toolCalls(); len(calls) != 0 {
		t.Fatalf("peer tool host was reached while MCP access is off: %v", calls)
	}
}

// TestMCPAccessToggleAppliesWithoutRestart: each serve run reads the toggle
// fresh, so flipping it between two runs changes the outcome with no restart.
func TestMCPAccessToggleAppliesWithoutRestart(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, isErr := toolText(t, resultOf(t, serveLines(t, false, accessInit, accessTabs), "5")); !isErr {
		t.Fatal("disabled: open_tabs must be refused")
	}

	if err := config.SaveMCPAccessEnabled(true); err != nil {
		t.Fatal(err)
	}
	if text, isErr := toolText(t, resultOf(t, serveLines(t, false, accessInit, accessTabs), "5")); isErr {
		t.Fatalf("re-enabled: open_tabs refused: %s", text)
	}
	if calls := host.toolCalls(); len(calls) != 1 || !strings.Contains(calls[0], " open_tabs ") {
		t.Fatalf("re-enabled tool host calls = %v, want one open_tabs call", calls)
	}
}

// TestMCPAccessFailsClosedOnUnreadableConfig: a config that cannot be parsed
// refuses every tools/call. It never reads as enabled.
func TestMCPAccessFailsClosedOnUnreadableConfig(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	path, err := config.ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcp_access_enabled": `), 0o644); err != nil {
		t.Fatal(err)
	}

	replies := serveLines(t, false, accessInit, accessTabs)
	text, isErr := toolText(t, resultOf(t, replies, "5"))
	if !isErr {
		t.Fatalf("unreadable config must refuse tools/call, got %q", text)
	}
	if !strings.Contains(text, "cannot read ocode config") {
		t.Fatalf("refusal should say the config is unreadable, got %q", text)
	}
	if calls := host.toolCalls(); len(calls) != 0 {
		t.Fatalf("peer tool host reached on unreadable config: %v", calls)
	}
}

// TestMCPAccessLeavesSessionOpsUnaffected: `ocode session` uses the peer ops
// (info, queue, ask, ...) rather than OpTool, so the toggle must not stop them.
func TestMCPAccessLeavesSessionOpsUnaffected(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	accessTestPeer(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}

	resp, _, err := peerCall(context.Background(), "ses_a", peerctl.Request{Op: peerctl.OpInfo})
	if err != nil {
		t.Fatalf("session info refused while MCP access is off: %v", err)
	}
	if resp.Session.ID != "ses_a" {
		t.Fatalf("session info returned %q, want ses_a", resp.Session.ID)
	}
}
