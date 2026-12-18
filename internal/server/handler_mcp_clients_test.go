package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcpconnect"
)

func writeFakeOcode(t *testing.T, home string) string {
	t.Helper()
	name := "ocode"
	if runtime.GOOS == "windows" {
		name = "ocode.exe"
	}
	fake := filepath.Join(home, ".local", "bin", name)
	if err := os.MkdirAll(filepath.Dir(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(home, "empty-path")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", empty)
	return fake
}

func testClaudeDir(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude")
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "Claude")
	default:
		return filepath.Join(home, ".config", "Claude")
	}
}

func doListMCPClients(t *testing.T, h *Handler) (int, []mcpconnect.ClientStatus) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleListMCPClients(rec, httptest.NewRequest(http.MethodGet, "/api/config/ocode/mcp-clients", nil))
	var body struct {
		Clients []mcpconnect.ClientStatus `json:"clients"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Clients
}

func doConnectMCPClient(t *testing.T, h *Handler, client string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/config/ocode/mcp-clients/"+client+"/connect", nil)
	req.SetPathValue("client", client)
	rec := httptest.NewRecorder()
	h.HandleConnectMCPClient(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func clientStatusFor(t *testing.T, clients []mcpconnect.ClientStatus, id string) mcpconnect.ClientStatus {
	t.Helper()
	for _, c := range clients {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("client %q missing", id)
	return mcpconnect.ClientStatus{}
}

func TestMCPClientsListAndConnectClaude(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	fake := writeFakeOcode(t, home)
	dir := testClaudeDir(home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "claude_desktop_config.json")
	if err := os.WriteFile(configPath, []byte(`{"mcpServers":{"atlas":{"command":"atlas"}},"other":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &Handler{}

	code, clients := doListMCPClients(t, h)
	if code != http.StatusOK {
		t.Fatalf("GET list = %d", code)
	}
	if len(clients) != 3 {
		t.Fatalf("GET list returned %d clients, want 3: %+v", len(clients), clients)
	}
	claude := clientStatusFor(t, clients, mcpconnect.ClientClaude)
	if !claude.Available || claude.Connected {
		t.Fatalf("claude before connect = %+v, want available and not connected", claude)
	}

	code, body := doConnectMCPClient(t, h, mcpconnect.ClientClaude)
	if code != http.StatusOK {
		t.Fatalf("POST connect claude = %d %s", code, body)
	}
	var res mcpconnect.ConnectResult
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("connect response: %v %s", err, body)
	}
	if !res.Client.Connected || res.Message == "" {
		t.Fatalf("connect response = %+v, want connected with a message", res)
	}
	got, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
		Other int `json:"other"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatalf("config invalid: %v\n%s", err, got)
	}
	if doc.MCPServers["atlas"].Command != "atlas" || doc.Other != 1 {
		t.Fatalf("existing config lost: %s", got)
	}
	if doc.MCPServers["ocode"].Command != fake {
		t.Fatalf("ocode command = %q, want %q", doc.MCPServers["ocode"].Command, fake)
	}
	if strings.Join(doc.MCPServers["ocode"].Args, " ") != "mcp serve" {
		t.Fatalf("ocode args = %v", doc.MCPServers["ocode"].Args)
	}

	_, clients = doListMCPClients(t, h)
	if !clientStatusFor(t, clients, mcpconnect.ClientClaude).Connected {
		t.Fatal("claude should report connected after connect")
	}
}

func TestMCPClientsConnectRefusedWhenAccessOff(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	writeFakeOcode(t, home)
	dir := testClaudeDir(home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	h := &Handler{}
	code, body := doConnectMCPClient(t, h, mcpconnect.ClientClaude)
	if code != http.StatusConflict {
		t.Fatalf("connect with access off = %d %s, want 409", code, body)
	}
	if !strings.Contains(string(body), config.MCPAccessOffMessage) {
		t.Fatalf("refusal body = %s", body)
	}
	if _, err := os.Stat(filepath.Join(dir, "claude_desktop_config.json")); !os.IsNotExist(err) {
		t.Fatalf("config must not be written while access is off (stat err = %v)", err)
	}
}

func TestMCPClientsConnectUnknownClientIs400(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	writeFakeOcode(t, home)
	h := &Handler{}
	code, body := doConnectMCPClient(t, h, "nope")
	if code != http.StatusBadRequest {
		t.Fatalf("unknown client = %d %s, want 400", code, body)
	}
}

func TestMCPClientsConnectChatGPT(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	fake := writeFakeOcode(t, home)
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	h := &Handler{}
	code, body := doConnectMCPClient(t, h, mcpconnect.ClientChatGPT)
	if code != http.StatusOK {
		t.Fatalf("connect chatgpt = %d %s", code, body)
	}
	data, err := os.ReadFile(filepath.Join(codexDir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "[mcp_servers.ocode]") || !strings.Contains(text, `command = `+tomlTestQuote(fake)) {
		t.Fatalf("config.toml missing ocode entry:\n%s", text)
	}
}

func tomlTestQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func TestMCPClientsConnectGemini(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Gemini desktop local MCP is macOS only")
	}
	home := t.TempDir()
	setHomeTree(t, home)
	fake := writeFakeOcode(t, home)
	if err := os.MkdirAll(filepath.Join(home, "Library", "Application Support", "com.google.GeminiMacOS"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &Handler{}
	code, body := doConnectMCPClient(t, h, mcpconnect.ClientGemini)
	if code != http.StatusOK {
		t.Fatalf("connect gemini = %d %s", code, body)
	}
	var res mcpconnect.ConnectResult
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.Command == "" {
		t.Fatal("gemini connect must return the launcher path")
	}
	data, err := os.ReadFile(res.Command)
	if err != nil {
		t.Fatalf("launcher missing: %v", err)
	}
	if !strings.Contains(string(data), fake) {
		t.Fatalf("launcher does not reference %q:\n%s", fake, data)
	}
}

func TestMCPClientsRemoteModeRefused(t *testing.T) {
	s := &Server{remoteMode: true}
	rec := httptest.NewRecorder()
	s.handleListMCPClients(rec, httptest.NewRequest(http.MethodGet, "/api/config/ocode/mcp-clients", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("remote GET list = %d, want 409", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/config/ocode/mcp-clients/claude/connect", nil)
	req.SetPathValue("client", mcpconnect.ClientClaude)
	rec = httptest.NewRecorder()
	s.handleConnectMCPClient(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("remote POST connect = %d, want 409", rec.Code)
	}
}
