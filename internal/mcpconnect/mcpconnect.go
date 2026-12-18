// Package mcpconnect wires ocode's stdio MCP server (`ocode mcp serve`) into
// desktop AI apps a user already has: Claude Desktop, the Codex surface of
// ChatGPT Desktop, and the Gemini Mac app.
//
// Claude Desktop and ChatGPT Desktop read a config file we can merge into.
// The Gemini Mac app exposes local MCP only through its own UI, so Connect
// creates a small executable launcher and returns its path to paste there.
package mcpconnect

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/secretfile"
)

const (
	ClientClaude  = "claude"
	ClientChatGPT = "chatgpt"
	ClientGemini  = "gemini"
)

var ErrUnknownClient = errors.New("unknown MCP client")

// ClientStatus describes one desktop app on the machine running ocode. Detail
// is a user-facing one-liner shown under the client name.
type ClientStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Connected bool   `json:"connected"`
	Detail    string `json:"detail"`
}

// ConnectResult is returned after writing an app's configuration. Command is
// set only for clients that need the user to paste a path into their own UI.
type ConnectResult struct {
	Client  ClientStatus `json:"client"`
	Message string       `json:"message"`
	Command string       `json:"command,omitempty"`
}

// OcodeCommand resolves an executable that understands `ocode mcp serve`.
// A running `ocode` process is already that binary; the packaged desktop app
// bundles a matching CLI copy; an installed CLI is the fallback.
func OcodeCommand() (string, error) {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		if isOcodeBinary(exe) {
			return exe, nil
		}
	}
	if path, err := bundledOcode(); err == nil && path != "" {
		return path, nil
	}
	if path, err := lookPath("ocode"); err == nil {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	for _, candidate := range commonInstallPaths(home) {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}
	return "", errors.New("no ocode executable found; install the ocode CLI or use the packaged desktop app")
}

var (
	bundledOcode = func() (string, error) {
		return remote.BundledArtifactPath("ocode", runtime.GOOS, runtime.GOARCH)
	}
	lookPath = exec.LookPath
)

func commonInstallPaths(home string) []string {
	name := "ocode"
	if runtime.GOOS == "windows" {
		name = "ocode.exe"
	}
	paths := []string{}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".local", "bin", name))
	}
	if runtime.GOOS != "windows" {
		paths = append(paths, "/usr/local/bin/"+name, "/opt/homebrew/bin/"+name)
	}
	return paths
}

func isOcodeBinary(path string) bool {
	base := strings.TrimSuffix(filepath.Base(path), ".exe")
	return base == "ocode"
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// List reports each supported desktop client. command is the resolved ocode
// path used to decide whether the stored entry is current.
func List(command string) []ClientStatus {
	return []ClientStatus{
		claudeStatus(command),
		chatgptStatus(command),
		geminiStatus(command),
	}
}

// Connect writes the app's configuration (or creates the Gemini launcher).
// command must be a resolved ocode executable.
func Connect(clientID, command string) (ConnectResult, error) {
	if command == "" {
		return ConnectResult{}, errors.New("no ocode executable was resolved")
	}
	switch clientID {
	case ClientClaude:
		status := claudeStatus(command)
		if !status.Available {
			return ConnectResult{}, errors.New(status.Detail)
		}
		if err := writeClaudeConfig(command); err != nil {
			return ConnectResult{}, err
		}
		return ConnectResult{
			Client:  claudeStatus(command),
			Message: "Added ocode to Claude Desktop. Quit and reopen Claude Desktop to load it.",
		}, nil
	case ClientChatGPT:
		status := chatgptStatus(command)
		if !status.Available {
			return ConnectResult{}, errors.New(status.Detail)
		}
		if err := writeCodexConfig(command); err != nil {
			return ConnectResult{}, err
		}
		return ConnectResult{
			Client:  chatgptStatus(command),
			Message: "Added ocode to ChatGPT Desktop. Restart ChatGPT Desktop to load it.",
		}, nil
	case ClientGemini:
		status := geminiStatus(command)
		if !status.Available {
			return ConnectResult{}, errors.New(status.Detail)
		}
		launcher, err := writeGeminiLauncher(command)
		if err != nil {
			return ConnectResult{}, err
		}
		return ConnectResult{
			Client:  geminiStatus(command),
			Message: "Launcher ready. In Gemini: Customize → Connectors → Custom → Local MCP, choose Command, and paste the path below.",
			Command: launcher,
		}, nil
	default:
		return ConnectResult{}, fmt.Errorf("%w: %q", ErrUnknownClient, clientID)
	}
}

// appBundleRoots is a variable so tests can isolate app detection from the
// developer's own /Applications directory.
var appBundleRoots = func() []string {
	roots := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	return roots
}

func appInstalled(name string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, root := range appBundleRoots() {
		if dirExists(filepath.Join(root, name+".app")) {
			return true
		}
	}
	return false
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func claudeConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude"), nil
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "Claude"), nil
		}
		return filepath.Join(home, "AppData", "Roaming", "Claude"), nil
	default:
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			return filepath.Join(xdg, "Claude"), nil
		}
		return filepath.Join(home, ".config", "Claude"), nil
	}
}

func claudeConfigPath() (string, error) {
	dir, err := claudeConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "claude_desktop_config.json"), nil
}

func codexConfigPath() (string, error) {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return filepath.Join(home, "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex", "config.toml"), nil
}

func geminiSupportDir() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Application Support", "com.google.GeminiMacOS"), nil
}

func geminiLauncherPath() (string, error) {
	dir, err := paths.OcodeGlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mcp", "gemini-ocode-mcp.sh"), nil
}

func claudeStatus(command string) ClientStatus {
	st := ClientStatus{ID: ClientClaude, Name: "Claude Desktop"}
	dir, err := claudeConfigDir()
	if err != nil {
		st.Detail = err.Error()
		return st
	}
	st.Available = dirExists(dir) || appInstalled("Claude")
	if !st.Available {
		st.Detail = "Claude Desktop was not found on this machine."
		return st
	}
	path := filepath.Join(dir, "claude_desktop_config.json")
	st.Connected = claudeConfigured(path, command)
	if st.Connected {
		st.Detail = "Connected to Claude Desktop (restart it if it was open)."
	} else {
		st.Detail = "Adds ocode as a local MCP server in claude_desktop_config.json."
	}
	return st
}

func chatgptStatus(command string) ClientStatus {
	st := ClientStatus{ID: ClientChatGPT, Name: "ChatGPT Desktop"}
	path, err := codexConfigPath()
	if err != nil {
		st.Detail = err.Error()
		return st
	}
	st.Available = dirExists(filepath.Dir(path)) || appInstalled("ChatGPT") || appInstalled("Codex")
	if !st.Available {
		st.Detail = "ChatGPT Desktop was not found on this machine."
		return st
	}
	st.Connected = codexConfigured(path, command)
	if st.Connected {
		st.Detail = "Connected through ChatGPT Desktop's shared Codex config (restart it if it was open)."
	} else {
		st.Detail = "Adds ocode to ChatGPT Desktop's Codex MCP settings (~/.codex/config.toml)."
	}
	return st
}

func geminiStatus(command string) ClientStatus {
	st := ClientStatus{ID: ClientGemini, Name: "Gemini Desktop"}
	if runtime.GOOS != "darwin" {
		st.Detail = "Local MCP in the Gemini desktop app is macOS only."
		return st
	}
	dir, err := geminiSupportDir()
	if err != nil {
		st.Detail = err.Error()
		return st
	}
	st.Available = dirExists(dir) || appInstalled("Gemini")
	if !st.Available {
		st.Detail = "Gemini desktop app was not found on this machine."
		return st
	}
	if launcher, err := geminiLauncherPath(); err == nil {
		st.Connected = launcherMatchesCommand(launcher, command)
	}
	if st.Connected {
		st.Detail = "Launcher ready. Add it in Gemini: Customize → Connectors → Custom → Local MCP."
	} else {
		st.Detail = "Prepares a launcher path for Gemini: Customize → Connectors → Custom → Local MCP."
	}
	return st
}

func claudeConfigured(path, command string) bool {
	if command == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false
	}
	srv, ok := doc.MCPServers["ocode"]
	if !ok || srv.Command != command {
		return false
	}
	return len(srv.Args) == 2 && srv.Args[0] == "mcp" && srv.Args[1] == "serve"
}

func readConfigFile(path string) ([]byte, os.FileMode, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0o600, nil
	}
	if err != nil {
		return nil, 0, err
	}
	mode := os.FileMode(0o600)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	}
	return data, mode, nil
}

func writeClaudeConfig(command string) error {
	path, err := claudeConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	existing, mode, err := readConfigFile(path)
	if err != nil {
		return err
	}
	doc := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &doc); err != nil {
			return fmt.Errorf("refusing to overwrite %s: invalid JSON: %w", path, err)
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := doc["mcpServers"]; ok && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return fmt.Errorf("refusing to overwrite %s: mcpServers is not an object: %w", path, err)
		}
	}
	entry, err := json.Marshal(struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}{Command: command, Args: []string{"mcp", "serve"}})
	if err != nil {
		return err
	}
	servers["ocode"] = entry
	rawServers, err := json.Marshal(servers)
	if err != nil {
		return err
	}
	doc["mcpServers"] = rawServers
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return secretfile.WriteFileAtomic(path, out, mode)
}

const codexServerHeader = "[mcp_servers.ocode]"

func codexBlock(command string) string {
	return codexServerHeader + "\ncommand = " + tomlQuote(command) + "\nargs = [\"mcp\", \"serve\"]\n"
}

func tomlQuote(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
	)
	return `"` + replacer.Replace(value) + `"`
}

func tomlUnquote(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
		return ""
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return ""
}

func isCodexOcodeHeader(line string) bool {
	t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	return t == "[mcp_servers.ocode]" || t == `[mcp_servers."ocode"]` || t == `[mcp_servers.'ocode']`
}

func isOcodeSubtableHeader(t string) bool {
	return strings.HasPrefix(t, "[mcp_servers.ocode.") ||
		strings.HasPrefix(t, `[mcp_servers."ocode".`) ||
		strings.HasPrefix(t, `[mcp_servers.'ocode'.`)
}

// mergeCodexServer adds or replaces the [mcp_servers.ocode] table in a Codex
// config without touching any other table.
func mergeCodexServer(existing, command string) string {
	block := codexBlock(command)
	lines := strings.Split(existing, "\n")
	header := -1
	for i, line := range lines {
		if isCodexOcodeHeader(line) {
			header = i
			break
		}
	}
	if header < 0 {
		trimmed := strings.TrimRight(existing, "\r\n")
		if trimmed == "" {
			return block
		}
		return trimmed + "\n\n" + block
	}
	end := len(lines)
	for i := header + 1; i < len(lines); i++ {
		t := strings.TrimSpace(strings.TrimSuffix(lines[i], "\r"))
		if strings.HasPrefix(t, "[") && !isOcodeSubtableHeader(t) {
			end = i
			break
		}
	}
	var out strings.Builder
	if header > 0 {
		out.WriteString(strings.Join(lines[:header], "\n"))
		out.WriteString("\n")
	}
	out.WriteString(block)
	if end < len(lines) {
		out.WriteString(strings.Join(lines[end:], "\n"))
	}
	return out.String()
}

func parseTomlStringList(value string) []string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil
	}
	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		unquoted := tomlUnquote(item)
		if unquoted == "" && item != `""` && item != `''` {
			return nil
		}
		out = append(out, unquoted)
	}
	return out
}

func codexConfigured(path, command string) bool {
	if command == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	header := -1
	for i, line := range lines {
		if isCodexOcodeHeader(line) {
			header = i
			break
		}
	}
	if header < 0 {
		return false
	}
	var cmd string
	var args []string
	for i := header + 1; i < len(lines); i++ {
		t := strings.TrimSpace(strings.TrimSuffix(lines[i], "\r"))
		if strings.HasPrefix(t, "[") {
			break
		}
		key, value, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "command":
			cmd = tomlUnquote(strings.TrimSpace(value))
		case "args":
			args = parseTomlStringList(value)
		}
	}
	return cmd == command && len(args) == 2 && args[0] == "mcp" && args[1] == "serve"
}

func writeCodexConfig(command string) error {
	path, err := codexConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	existing, mode, err := readConfigFile(path)
	if err != nil {
		return err
	}
	updated := mergeCodexServer(string(existing), command)
	return secretfile.WriteFileAtomic(path, []byte(updated), mode)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func geminiLauncherContent(command string) string {
	return "#!/bin/sh\n" +
		"# Generated by ocode Settings so the Gemini desktop app can start ocode's MCP server.\n" +
		"exec " + shellQuote(command) + " mcp serve \"$@\"\n"
}

func launcherMatchesCommand(launcher, command string) bool {
	if command == "" {
		return false
	}
	data, err := os.ReadFile(launcher)
	if err != nil {
		return false
	}
	return string(data) == geminiLauncherContent(command)
}

func writeGeminiLauncher(command string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("local MCP in the Gemini desktop app is macOS only")
	}
	launcher, err := geminiLauncherPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(launcher), 0o700); err != nil {
		return "", err
	}
	if err := secretfile.WriteFileAtomic(launcher, []byte(geminiLauncherContent(command)), 0o755); err != nil {
		return "", err
	}
	return launcher, nil
}
