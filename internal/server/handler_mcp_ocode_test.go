package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// isolateOcodeServerConfig points HOME/XDG at a temp tree and moves the process
// into a temp working directory so config reads/writes stay out of the repo.
func isolateOcodeServerConfig(t *testing.T) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
}

func TestOcodeMCPPRETIsLocalAndEnabled(t *testing.T) {
	preset, err := ocodeMCPPRET()
	if err != nil {
		t.Fatalf("ocodeMCPPRET: %v", err)
	}
	if preset.Type != "local" {
		t.Errorf("Type = %q, want local", preset.Type)
	}
	if !preset.Enabled {
		t.Error("preset should be enabled")
	}
	if len(preset.Command) != 3 || preset.Command[1] != "mcp" || preset.Command[2] != "serve" {
		t.Errorf("Command = %v, want [<ocode binary>, mcp, serve]", preset.Command)
	}
	if strings.TrimSpace(preset.Command[0]) == "" {
		t.Error("Command[0] must be a resolved ocode binary")
	}
}

func TestInstallOcodeMCPWritesAndEnables(t *testing.T) {
	isolateOcodeServerConfig(t)

	h := testHandlerWithConfig(t)
	preset, err := h.installOcodeMCP()
	if err != nil {
		t.Fatalf("installOcodeMCP: %v", err)
	}
	if !preset.Enabled || preset.Type != "local" {
		t.Fatalf("installed = %+v", preset)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got, ok := cfg.MCP["ocode"]
	if !ok {
		t.Fatal("ocode was not persisted")
	}
	if got.Type != "local" || !got.Enabled {
		t.Errorf("persisted = %+v", got)
	}
	if len(got.Command) != 3 || got.Command[1] != "mcp" || got.Command[2] != "serve" {
		t.Errorf("persisted command = %v", got.Command)
	}

	// A second install stays canonical.
	again, err := h.installOcodeMCP()
	if err != nil {
		t.Fatalf("second install: %v", err)
	}
	if !again.Enabled || again.Type != "local" {
		t.Errorf("second install = %+v", again)
	}
}

func TestInstallOcodeMCPReplacesPlaceholderEntry(t *testing.T) {
	isolateOcodeServerConfig(t)

	h := testHandlerWithConfig(t)
	h.mu.Lock()
	h.cfg.MCP = map[string]config.MCPConfig{
		"ocode": {
			Type:    "remote",
			URL:     "https://example.invalid/mcp",
			Enabled: false,
		},
	}
	h.mu.Unlock()

	got, err := h.installOcodeMCP()
	if err != nil {
		t.Fatalf("installOcodeMCP: %v", err)
	}
	if got.Type != "local" || len(got.Command) != 3 || got.Command[1] != "mcp" || got.Command[2] != "serve" {
		t.Errorf("placeholder transport survived: %+v", got)
	}
	if !got.Enabled {
		t.Error("connect did not enable the entry")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if persisted := cfg.MCP["ocode"]; persisted.Type != "local" || !persisted.Enabled {
		t.Errorf("persisted entry = %+v", persisted)
	}
}

func TestHandleConnectOcodeMCPRefusesWhenAccessOff(t *testing.T) {
	isolateOcodeServerConfig(t)

	h := testHandlerWithConfig(t)
	// Turn MCP access off.
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatalf("SaveMCPAccessEnabled: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/mcp/ocode/connect", nil)
	w := httptest.NewRecorder()
	h.HandleConnectOcodeMCP(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("HandleConnectOcodeMCP status = %d, want 409 (access off)", w.Code)
	}
	// Nothing may be persisted while access is off.
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := cfg.MCP["ocode"]; ok {
		t.Error("ocode entry persisted despite MCP access being off")
	}
}

func TestHandleConnectOcodeMCP(t *testing.T) {
	isolateOcodeServerConfig(t)

	h := testHandlerWithConfig(t)
	req := httptest.NewRequest(http.MethodPost, "/api/mcp/ocode/connect", nil)
	w := httptest.NewRecorder()
	h.HandleConnectOcodeMCP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("HandleConnectOcodeMCP status = %d, want 200", w.Code)
	}
	var body struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Name != "ocode" {
		t.Errorf("name = %q, want ocode", body.Name)
	}
	if body.Type != "local" {
		t.Errorf("type = %q, want local", body.Type)
	}
	if !body.Enabled {
		t.Error("enabled should be true")
	}
}
