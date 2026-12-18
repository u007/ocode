package mcpconnect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testCommand = "/opt/test/bin/ocode"

func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("CODEX_HOME", "")
}

// isolate removes real host state from resolution: no /Applications bundles and
// no bundled or PATH ocode binary.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	setHomeTree(t, home)
	origRoots := appBundleRoots
	appBundleRoots = func() []string { return nil }
	t.Cleanup(func() { appBundleRoots = origRoots })
	origBundled := bundledOcode
	bundledOcode = func() (string, error) { return "", nil }
	t.Cleanup(func() { bundledOcode = origBundled })
	origLookPath := lookPath
	lookPath = func(string) (string, error) { return "", filepath.ErrBadPattern }
	t.Cleanup(func() { lookPath = origLookPath })
	return home
}

func claudeDir(t *testing.T, home string) string {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude")
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "Claude")
	default:
		return filepath.Join(home, ".config", "Claude")
	}
}

func geminiDir(t *testing.T, home string) string {
	t.Helper()
	return filepath.Join(home, "Library", "Application Support", "com.google.GeminiMacOS")
}

func statusByID(t *testing.T, clients []ClientStatus, id string) ClientStatus {
	t.Helper()
	for _, c := range clients {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("client %q missing from list", id)
	return ClientStatus{}
}

func TestConnectClaudeMergesConfigAndPreservesOtherKeys(t *testing.T) {
	home := isolate(t)
	dir := claudeDir(t, home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "claude_desktop_config.json")
	existing := `{
  "mcpServers": {
    "atlas": { "command": "/Applications/Atlas.app/Contents/MacOS/atlas", "args": ["mcp"] }
  },
  "preferences": { "coworkBrowserToolsEnabled": true }
}`
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Connect(ClientClaude, testCommand)
	if err != nil {
		t.Fatalf("Connect(claude): %v", err)
	}
	if !res.Client.Connected {
		t.Fatalf("claude status after connect = %+v, want connected", res.Client)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
		Preferences map[string]any `json:"preferences"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("written config is invalid JSON: %v\n%s", err, data)
	}
	if got := doc.MCPServers["atlas"].Command; got == "" {
		t.Fatalf("existing atlas server lost: %s", data)
	}
	ocode := doc.MCPServers["ocode"]
	if ocode.Command != testCommand || len(ocode.Args) != 2 || ocode.Args[0] != "mcp" || ocode.Args[1] != "serve" {
		t.Fatalf("ocode entry = %+v, want command %q args [mcp serve]", ocode, testCommand)
	}
	if doc.Preferences["coworkBrowserToolsEnabled"] != true {
		t.Fatalf("unrelated preferences lost: %s", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}

	// Reconnecting with a newer binary path updates the entry instead of adding a second one.
	newCommand := "/opt/test/v2/ocode"
	if _, err := Connect(ClientClaude, newCommand); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	data, _ = os.ReadFile(path)
	if strings.Count(string(data), `"ocode"`) != 1 {
		t.Fatalf("expected one ocode entry after reconnect:\n%s", data)
	}
	if !claudeConfigured(path, newCommand) {
		t.Fatalf("claudeConfigured did not see the updated command:\n%s", data)
	}
}

func TestConnectClaudeRefusesInvalidJSON(t *testing.T) {
	home := isolate(t)
	dir := claudeDir(t, home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "claude_desktop_config.json")
	bad := `{"mcpServers": {`
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Connect(ClientClaude, testCommand); err == nil {
		t.Fatal("Connect(claude) on invalid JSON must fail")
	}
	got, _ := os.ReadFile(path)
	if string(got) != bad {
		t.Fatalf("invalid config must be left untouched, got %q", got)
	}
}

func TestConnectChatGPTAppendsAndReplacesCodexTable(t *testing.T) {
	home := isolate(t)
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	existing := `model = "gpt-5"

[mcp_servers.claude-context]
command = "npx"
args = ["@zilliz/claude-context-mcp@latest"]

[projects."/tmp/app"]
trust_level = "trusted"

[desktop]
conversationDetailMode = "STEPS_PROSE"
`
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Connect(ClientChatGPT, testCommand)
	if err != nil {
		t.Fatalf("Connect(chatgpt): %v", err)
	}
	if !res.Client.Connected {
		t.Fatalf("chatgpt status after connect = %+v, want connected", res.Client)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, existing) {
		t.Fatalf("existing config content was modified:\n%s", text)
	}
	if !strings.Contains(text, codexServerHeader) {
		t.Fatalf("missing [mcp_servers.ocode] table:\n%s", text)
	}
	if !codexConfigured(path, testCommand) {
		t.Fatalf("codexConfigured did not see the appended entry:\n%s", text)
	}
	if strings.Count(text, codexServerHeader) != 1 {
		t.Fatalf("expected one ocode table after append:\n%s", text)
	}

	// Reconnect with a new binary path: replaces the table, keeps everything else.
	newCommand := "/opt/test/v2/codex ocode"
	if _, err := Connect(ClientChatGPT, newCommand); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	data, _ = os.ReadFile(path)
	text = string(data)
	if strings.Count(text, codexServerHeader) != 1 {
		t.Fatalf("expected one ocode table after reconnect:\n%s", text)
	}
	if !codexConfigured(path, newCommand) || codexConfigured(path, testCommand) {
		t.Fatalf("expected ocode entry to point at %q:\n%s", newCommand, text)
	}
	if !strings.Contains(text, "[mcp_servers.claude-context]") || !strings.Contains(text, `conversationDetailMode = "STEPS_PROSE"`) {
		t.Fatalf("unrelated tables lost after reconnect:\n%s", text)
	}
}

func TestMergeCodexServerReplacesTableWithSubtables(t *testing.T) {
	existing := `[mcp_servers.ocode]
command = "/old/ocode"
args = ["mcp", "serve"]

[mcp_servers.ocode.env]
FOO = "bar"

[mcp_servers.other]
command = "other"
`
	merged := mergeCodexServer(existing, "/new/ocode")
	if strings.Count(merged, codexServerHeader) != 1 {
		t.Fatalf("want one ocode table:\n%s", merged)
	}
	if strings.Contains(merged, `FOO = "bar"`) {
		t.Fatalf("stale ocode subtable should be replaced:\n%s", merged)
	}
	if !strings.Contains(merged, "[mcp_servers.other]") || !strings.Contains(merged, `command = "other"`) {
		t.Fatalf("following table must be preserved:\n%s", merged)
	}
	if !strings.Contains(merged, `command = "/new/ocode"`) {
		t.Fatalf("new command missing:\n%s", merged)
	}
}

func TestConnectGeminiLauncher(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Gemini desktop local MCP is macOS only")
	}
	home := isolate(t)
	if err := os.MkdirAll(geminiDir(t, home), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := Connect(ClientGemini, testCommand)
	if err != nil {
		t.Fatalf("Connect(gemini): %v", err)
	}
	if res.Command == "" {
		t.Fatal("gemini connect must return the launcher path")
	}
	if !res.Client.Connected {
		t.Fatalf("gemini status after connect = %+v, want ready", res.Client)
	}
	info, err := os.Stat(res.Command)
	if err != nil {
		t.Fatalf("launcher missing: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("launcher mode = %o, want executable", info.Mode().Perm())
	}
	data, err := os.ReadFile(res.Command)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "exec '"+testCommand+"' mcp serve") {
		t.Fatalf("launcher content:\n%s", content)
	}
	if !strings.HasPrefix(content, "#!/bin/sh\n") {
		t.Fatalf("launcher needs a /bin/sh shebang:\n%s", content)
	}

	// A changed binary path rewrites the launcher.
	other := "/opt/new path/ocode'x"
	res2, err := Connect(ClientGemini, other)
	if err != nil {
		t.Fatalf("Connect(gemini) second: %v", err)
	}
	if res2.Command != res.Command {
		t.Fatalf("launcher path changed: %q -> %q", res.Command, res2.Command)
	}
	data, _ = os.ReadFile(res.Command)
	if !launcherMatchesCommand(res.Command, other) {
		t.Fatalf("launcher was not updated for %q:\n%s", other, data)
	}
}

func TestConnectRejectsUnknownAndUnavailable(t *testing.T) {
	isolate(t)
	if _, err := Connect("nope", testCommand); err == nil || !strings.Contains(err.Error(), "unknown MCP client") {
		t.Fatalf("Connect(unknown) err = %v, want unknown client", err)
	}
	if _, err := Connect(ClientClaude, testCommand); err == nil {
		t.Fatal("Connect(claude) without the app installed must fail")
	}
	if _, err := Connect(ClientChatGPT, testCommand); err == nil {
		t.Fatal("Connect(chatgpt) without the app installed must fail")
	}
}

func TestListAvailabilityAndConnectedState(t *testing.T) {
	home := isolate(t)
	claude := statusByID(t, List(testCommand), ClientClaude)
	if claude.Available || claude.Connected {
		t.Fatalf("claude without app/dir = %+v, want unavailable", claude)
	}
	chatgpt := statusByID(t, List(testCommand), ClientChatGPT)
	if chatgpt.Available || chatgpt.Connected {
		t.Fatalf("chatgpt without app/dir = %+v, want unavailable", chatgpt)
	}

	if err := os.MkdirAll(claudeDir(t, home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	clients := List(testCommand)
	if !statusByID(t, clients, ClientClaude).Available {
		t.Fatal("claude should be available once its config dir exists")
	}
	if !statusByID(t, clients, ClientChatGPT).Available {
		t.Fatal("chatgpt should be available once ~/.codex exists")
	}
	if statusByID(t, clients, ClientClaude).Connected {
		t.Fatal("claude must not report connected before its config entry exists")
	}

	if _, err := Connect(ClientClaude, testCommand); err != nil {
		t.Fatal(err)
	}
	if !statusByID(t, List(testCommand), ClientClaude).Connected {
		t.Fatal("claude should report connected after Connect")
	}
	if statusByID(t, List("/different/ocode"), ClientClaude).Connected {
		t.Fatal("a stale command path must not report connected")
	}
}

func TestOcodeCommandResolvesFromPath(t *testing.T) {
	home := isolate(t)
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "ocode"
	if runtime.GOOS == "windows" {
		name = "ocode.exe"
	}
	fake := filepath.Join(bin, name)
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	origLookPath := lookPath
	lookPath = func(file string) (string, error) {
		if file == "ocode" {
			return fake, nil
		}
		return "", filepath.ErrBadPattern
	}
	t.Cleanup(func() { lookPath = origLookPath })
	got, err := OcodeCommand()
	if err != nil {
		t.Fatalf("OcodeCommand: %v", err)
	}
	if got != fake {
		t.Fatalf("OcodeCommand = %q, want %q", got, fake)
	}
}

func TestOcodeCommandFallsBackToCommonInstallPath(t *testing.T) {
	home := isolate(t)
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
	got, err := OcodeCommand()
	if err != nil {
		t.Fatalf("OcodeCommand: %v", err)
	}
	if got != fake {
		t.Fatalf("OcodeCommand = %q, want %q", got, fake)
	}
	if _, err := Connect(ClientClaude, ""); err == nil {
		t.Fatal("Connect with empty command must fail")
	}
}
