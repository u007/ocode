package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// mcpAccessRoundTrip PUTs body to the mcp-access handler and returns the status.
func mcpAccessPut(t *testing.T, h *Handler, body string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleSetMCPAccessConfig(rec, httptest.NewRequest(http.MethodPut, "/api/config/ocode/mcp-access", strings.NewReader(body)))
	return rec.Code
}

func mcpAccessGet(t *testing.T, h *Handler) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleGetMCPAccessConfig(rec, httptest.NewRequest(http.MethodGet, "/api/config/ocode/mcp-access", nil))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// TestPeerMCPAccessRouteRoundTrip: the GET/PUT pair stores and returns the
// toggle; a PUT without the key is rejected so a malformed body cannot flip it.
func TestPeerMCPAccessRouteRoundTrip(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}

	if code, got := mcpAccessGet(t, h); code != http.StatusOK || got["enabled"] != true {
		t.Fatalf("fresh GET = %d %v, want 200 enabled=true", code, got)
	}
	if code := mcpAccessPut(t, h, `{"enabled": false}`); code != http.StatusOK {
		t.Fatalf("PUT false = %d, want 200", code)
	}
	if code, got := mcpAccessGet(t, h); code != http.StatusOK || got["enabled"] != false {
		t.Fatalf("GET after PUT false = %d %v, want enabled=false", code, got)
	}
	if code := mcpAccessPut(t, h, `{}`); code != http.StatusBadRequest {
		t.Fatalf("PUT without enabled = %d, want 400", code)
	}
	if code, got := mcpAccessGet(t, h); code != http.StatusOK || got["enabled"] != false {
		t.Fatalf("a rejected PUT must not change the stored value, got %d %v", code, got)
	}
	if code := mcpAccessPut(t, h, `{"enabled": true}`); code != http.StatusOK {
		t.Fatalf("PUT true = %d, want 200", code)
	}
	if code, got := mcpAccessGet(t, h); code != http.StatusOK || got["enabled"] != true {
		t.Fatalf("GET after PUT true = %d %v, want enabled=true", code, got)
	}
}

// TestPeerMCPAccessGetFailsClosedOnBadConfig: an unreadable config is a 500 on
// GET, never enabled=true.
func TestPeerMCPAccessGetFailsClosedOnBadConfig(t *testing.T) {
	setHomeTree(t, t.TempDir())
	path, err := config.ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcp_access_enabled": "maybe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, got := mcpAccessGet(t, &Handler{})
	if code != http.StatusInternalServerError {
		t.Fatalf("GET on bad config = %d %v, want 500", code, got)
	}
	if _, ok := got["enabled"]; ok {
		t.Fatalf("GET on bad config must not report enabled: %v", got)
	}
}

// TestPeerCallToolRefusedWhenMCPAccessOff: with the toggle off, CallTool refuses
// every tool, including the server-owned ones, before the allowlist is read.
func TestPeerCallToolRefusedWhenMCPAccessOff(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, _ := peerTarget(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"open_tabs", "session_search", "session_read", "read_logs"} {
		_, err := peerCall(t, h, tool, `{}`)
		if err == nil || err.Error() != config.MCPAccessOffMessage {
			t.Fatalf("CallTool(%s) with MCP access off: err = %v, want %q", tool, err, config.MCPAccessOffMessage)
		}
	}
}

// TestPeerCallToolFailsClosedOnBadConfig: an unreadable config refuses the tool
// call; it does not fall through to the tool.
func TestPeerCallToolFailsClosedOnBadConfig(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, _ := peerTarget(t)
	path, err := config.ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = peerCall(t, h, "open_tabs", `{}`)
	if err == nil || !strings.Contains(err.Error(), "cannot read ocode config") {
		t.Fatalf("CallTool on unreadable config: err = %v, want a fail-closed refusal", err)
	}
}

// TestPeerMCPAccessLeavesSessionOpsUnaffected: with the toggle off, the peer
// session ops (`ocode session`) still answer. Only the tool host is gated.
func TestPeerMCPAccessLeavesSessionOpsUnaffected(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	p := peerHost{h: h}
	sessions, err := p.Sessions()
	if err != nil {
		t.Fatalf("Sessions with MCP access off: %v", err)
	}
	if len(sessions) == 0 {
		t.Fatal("Sessions returned nothing while MCP access is off")
	}
	info, err := p.Info(id)
	if err != nil {
		t.Fatalf("Info with MCP access off: %v", err)
	}
	if info.ID != id {
		t.Fatalf("Info returned %q, want %q", info.ID, id)
	}
}
