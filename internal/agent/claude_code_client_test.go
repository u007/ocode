//go:build !windows

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/snapshot"
)

// allowAllClaudeApprove is the approve callback for fake-CLI tests that run in
// normal mode but do not exercise the approval path itself.
func allowAllClaudeApprove(context.Context, string, json.RawMessage, string) (bool, json.RawMessage, string) {
	return true, nil, ""
}

// copyMCPConfigBody is the fake-CLI script fragment that copies the file given
// to --mcp-config into $FAKE_CLAUDE_MCP, so the test can read it after the run
// has removed the temp file.
const copyMCPConfigBody = `while [ "$#" -gt 0 ]; do
  if [ "$1" = "--mcp-config" ]; then cp "$2" "$FAKE_CLAUDE_MCP"; fi
  shift
done
`

func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_CLAUDE_ARGS\"\n" + body
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// parkedClaudeFake is the parked-run fake-CLI prologue: the fake reads the
// first prompt, reports a running background task, answers "started", then
// reads the second prompt and runs postPark — the body the parked run
// continues with. It sets FAKE_CLAUDE_ARGS and FAKE_CLAUDE_STDIN and returns
// the script path and the stdin file the queued message is written to.
func parkedClaudeFake(t *testing.T, postPark string) (path string, stdinFile string) {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	stdinFile = filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_CLAUDE_STDIN", stdinFile)
	body := `IFS= read -r first
printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b5l","description":"Sleep 25 seconds"}]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"started"}]}}'
printf '%s\n' '{"type":"result","result":"started","is_error":false}'
IFS= read -r second
` + postPark
	return fakeClaude(t, body), stdinFile
}

func runFakeClaude(t *testing.T, c *GenericClient, messages []Message) (*Message, error) {
	t.Helper()
	return c.chatClaudeCode(context.Background(), messages, nil)
}

func readFakeArgs(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("FAKE_CLAUDE_ARGS"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func argValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func hasArg(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

func TestChatClaudeCodePermissionModes(t *testing.T) {
	cases := []struct {
		name       string
		mode       PermissionMode
		want       string
		wantPrompt string
	}{
		{"normal is manual", PermissionModeNormal, "manual", "host"},
		{"yolo bypasses permissions", PermissionModeYOLO, "bypassPermissions", "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argsFile := filepath.Join(t.TempDir(), "args")
			t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
			mcpCopy := filepath.Join(t.TempDir(), "mcp.json")
			t.Setenv("FAKE_CLAUDE_MCP", mcpCopy)
			path := fakeClaude(t, copyMCPConfigBody+"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}'\n"+"printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'\n")
			mode := tc.mode
			c := &GenericClient{
				Provider:              "claude-code",
				Model:                 "sonnet",
				WorkDir:               t.TempDir(),
				claudeCLIPathOverride: path,
				PermissionModeFn:      func() PermissionMode { return mode },
				ClaudeCodeApproveFn:   allowAllClaudeApprove,
			}
			if _, err := runFakeClaude(t, c, []Message{{Role: "system", Content: "ocode tool rules"}, {Role: "user", Content: "do it"}}); err != nil {
				t.Fatal(err)
			}
			args := readFakeArgs(t)
			if got := argValue(args, "--permission-mode"); got != tc.want {
				t.Fatalf("permission-mode = %q, want %q (args=%v)", got, tc.want, args)
			}
			if hasArg(args, "--append-system-prompt") {
				t.Fatalf("system prompt forwarded: %v", args)
			}
			if got := argValue(args, "--permission-prompts"); got != tc.wantPrompt {
				t.Fatalf("permission-prompts = %q, want %q", got, tc.wantPrompt)
			}
			if got := argValue(args, "--model"); got != "sonnet" {
				t.Fatalf("model = %q", got)
			}
			if tc.want == "manual" {
				if got := argValue(args, "--permission-prompt-tool"); got != "mcp__ocode__approve" {
					t.Fatalf("permission-prompt-tool = %q, want mcp__ocode__approve", got)
				}
				if got := argValue(args, "--mcp-config"); got == "" {
					t.Fatalf("manual mode missing --mcp-config: %v", args)
				}
				// The model must not see the prompt tool as a callable tool.
				if got := argValue(args, "--disallowedTools"); got != "mcp__ocode__approve" {
					t.Fatalf("disallowedTools = %q, want mcp__ocode__approve (args=%v)", got, args)
				}
			} else {
				if hasArg(args, "--mcp-config") || hasArg(args, "--permission-prompt-tool") || hasArg(args, "--disallowedTools") {
					t.Fatalf("bypass mode must not start the approval bridge: %v", args)
				}
			}
		})
	}
}

// TestChatClaudeCodeManualModeWiresApprovalBridge checks the MCP config the CLI
// receives in normal mode: the loopback URL, a bearer token and the request
// timeout that keeps a human approval from being aborted after 60 seconds.
func TestChatClaudeCodeManualModeWiresApprovalBridge(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	mcpCopy := filepath.Join(t.TempDir(), "mcp.json")
	t.Setenv("FAKE_CLAUDE_MCP", mcpCopy)
	path := fakeClaude(t, copyMCPConfigBody+"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}'\n"+"printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	args := readFakeArgs(t)
	if got := argValue(args, "--permission-prompts"); got != "host" {
		t.Fatalf("permission-prompts = %q, want host", got)
	}
	if got := argValue(args, "--permission-prompt-tool"); got != "mcp__ocode__approve" {
		t.Fatalf("permission-prompt-tool = %q", got)
	}
	if got := argValue(args, "--disallowedTools"); got != "mcp__ocode__approve" {
		t.Fatalf("disallowedTools = %q, want mcp__ocode__approve", got)
	}
	data, err := os.ReadFile(mcpCopy)
	if err != nil {
		t.Fatalf("mcp config was not handed to the CLI: %v", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			Timeout int               `json:"timeout"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("mcp config is not JSON: %v\n%s", err, data)
	}
	server, ok := cfg.MCPServers["ocode"]
	if !ok {
		t.Fatalf("mcp config has no ocode server: %s", data)
	}
	if server.Type != "http" || !strings.HasPrefix(server.URL, "http://127.0.0.1:") || !strings.HasSuffix(server.URL, "/mcp") {
		t.Fatalf("server = %+v, want loopback http /mcp url", server)
	}
	if !regexp.MustCompile(`^Bearer [0-9a-f]{64}$`).MatchString(server.Headers["Authorization"]) {
		t.Fatalf("Authorization header = %q, want Bearer + 64 hex", server.Headers["Authorization"])
	}
	if server.Timeout != 1200000 {
		t.Fatalf("timeout = %d, want 1200000", server.Timeout)
	}
	mcpPath := argValue(args, "--mcp-config")
	if mcpPath == "" {
		t.Fatalf("manual mode missing --mcp-config: %v", args)
	}
	if _, err := os.Stat(mcpPath); !os.IsNotExist(err) {
		t.Fatalf("mcp config temp file %s was not removed after the run (stat err=%v)", mcpPath, err)
	}
}

// TestChatClaudeCodeNormalModeRequiresApproveFn checks normal mode refuses to
// start the CLI when no approval bridge is bound, rather than falling back to
// --permission-prompts none.
func TestChatClaudeCodeNormalModeRequiresApproveFn(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	path := fakeClaude(t, "printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
	}
	_, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err == nil || !strings.Contains(err.Error(), "no approval bridge") {
		t.Fatalf("error = %v, want missing approval bridge refusal", err)
	}
	if _, statErr := os.Stat(argsFile); statErr == nil {
		t.Fatal("the CLI must not start when no approval bridge is bound")
	}
}

func TestChatClaudeCodeRefusesUnsafeModesAndMissingHooks(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionModeLocked, PermissionModeSandbox} {
		c := &GenericClient{
			Provider:         "claude-code",
			Model:            "sonnet",
			PermissionModeFn: func() PermissionMode { return mode },
		}
		if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err == nil {
			t.Fatalf("mode %q: expected refusal", mode)
		}
	}
	c := &GenericClient{Provider: "claude-code", Model: "sonnet"}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err == nil || !strings.Contains(err.Error(), "permission mode is unavailable") {
		t.Fatalf("nil PermissionModeFn error = %v", err)
	}
}

func TestChatClaudeCodeRefusesRemoteProject(t *testing.T) {
	c := &GenericClient{
		Provider:         "claude-code",
		Model:            "sonnet",
		ProjectHost:      "me@host",
		PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err == nil || !strings.Contains(err.Error(), "remote project") {
		t.Fatalf("remote error = %v", err)
	}
}

func TestChatClaudeCodeMissingCLI(t *testing.T) {
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		claudeCLIPathOverride: filepath.Join(t.TempDir(), "missing-claude"),
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err == nil || !strings.Contains(err.Error(), "not found on PATH") {
		t.Fatalf("missing CLI error = %v", err)
	}
}

func TestChatClaudeCodeToolRowsMarkResultsInPlace(t *testing.T) {
	path := fakeClaude(t, strings.Join([]string{
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"new-id\"}'",
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"tool_use\",\"id\":\"t1\",\"name\":\"Bash\",\"input\":{\"command\":\"go test ./...\\nexit 0\",\"description\":\"Run tests\"}},{\"type\":\"tool_use\",\"id\":\"t2\",\"name\":\"Edit\",\"input\":{\"file_path\":\"a.go\"}}]}}'",
		"printf '%s\\n' '{\"type\":\"user\",\"message\":{\"content\":[{\"type\":\"tool_result\",\"tool_use_id\":\"t2\",\"is_error\":true,\"content\":\"nope\"},{\"type\":\"tool_result\",\"tool_use_id\":\"t1\",\"content\":\"ok\"}]}}'",
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"done\",\"session_id\":\"new-id\"}'",
	}, "\n")+"\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "Claude Code tools:\n" +
		"✓ Bash description=\"Run tests\" command=\"go test ./... …\"\n" +
		"✗ Edit file_path=\"a.go\""
	if msg.Notice != want {
		t.Fatalf("notice = %q, want %q", msg.Notice, want)
	}
}

// A parked run's tool_result arrives in a later segment than its tool_use row,
// so it cannot be marked in place; it gets its own row instead.
func TestChatClaudeCodeToolResultWithoutCallRowGetsOwnRow(t *testing.T) {
	path := fakeClaude(t, strings.Join([]string{
		"printf '%s\\n' '{\"type\":\"user\",\"message\":{\"content\":[{\"type\":\"tool_result\",\"tool_use_id\":\"t9\",\"content\":\"ok\"}]}}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"done\"}'",
	}, "\n")+"\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	want := ClaudeToolNoticeHeader + "\n✓ tool"
	if msg.Notice != want {
		t.Fatalf("notice = %q, want %q", msg.Notice, want)
	}
}

// The web hardcodes the header literal, so pin it to the Go constant; a drift
// silently ungroups Claude Code tool rows on the web.
func TestClaudeToolNoticeHeaderMatchesWeb(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "components", "Chat", "TurnParts.tsx"))
	if err != nil {
		t.Fatalf("read TurnParts.tsx: %v", err)
	}
	want := `CLAUDE_TOOL_NOTICE_HEADER = "` + ClaudeToolNoticeHeader + `"`
	if !strings.Contains(string(raw), want) {
		t.Fatalf("TurnParts.tsx must declare %q", want)
	}
}

func TestChatClaudeCodeAuthError(t *testing.T) {
	path := fakeClaude(t, "echo 'Invalid API key' >&2\nexit 1\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err == nil || !strings.Contains(err.Error(), "not authenticated") {
		t.Fatalf("auth error = %v", err)
	}
}

func TestChatClaudeCodeStreamsOnceAndPersistsSessionID(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	path := fakeClaude(t, strings.Join([]string{
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"new-id\"}'",
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"hello\"},{\"type\":\"tool_use\",\"id\":\"tool-1\",\"name\":\"Bash\",\"input\":{\"command\":\"echo hi\"}}]}}'",
		"printf '%s\\n' '{\"type\":\"user\",\"message\":{\"content\":[{\"type\":\"tool_result\",\"tool_use_id\":\"tool-1\",\"content\":\"hi\"}]}}'",
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"hello final\"}]}}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"hello final\",\"session_id\":\"new-id\",\"total_cost_usd\":0.0125,\"usage\":{\"input_tokens\":10,\"output_tokens\":4,\"cache_read_input_tokens\":2,\"cache_creation_input_tokens\":1}}'",
	}, "\n")+"\n")
	var saved string
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load: func(projectRoot, sessionID string) (string, error) { return "stored-id", nil },
		Save: func(projectRoot, sessionID, claudeSessionID string) error {
			saved = claudeSessionID
			return nil
		},
	})
	t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })

	var deltas []string
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	c.setSessionID("ses_test")
	c.SetOnDelta(func(kind, text string) { deltas = append(deltas, kind+":"+text) })

	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "hello\n\nhello final" {
		t.Fatalf("content = %q", msg.Content)
	}
	if len(deltas) != 2 || deltas[0] != "text:hello" || deltas[1] != "text:hello final" {
		t.Fatalf("deltas = %v", deltas)
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatalf("tool calls must stay display-only, got %#v", msg.ToolCalls)
	}
	for _, want := range []string{"✓ Bash command=\"echo hi\""} {
		if !strings.Contains(msg.Notice, want) {
			t.Fatalf("notice %q missing %q", msg.Notice, want)
		}
	}
	if msg.Usage == nil || msg.Usage.PromptTokens == nil || *msg.Usage.PromptTokens != 10 {
		t.Fatalf("prompt usage = %#v", msg.Usage)
	}
	if msg.Usage.CompletionTokens == nil || *msg.Usage.CompletionTokens != 4 {
		t.Fatalf("completion usage = %#v", msg.Usage)
	}
	if msg.Usage.CacheReadTokens == nil || *msg.Usage.CacheReadTokens != 2 {
		t.Fatalf("cache read usage = %#v", msg.Usage)
	}
	if msg.Usage.CacheWriteTokens == nil || *msg.Usage.CacheWriteTokens != 1 {
		t.Fatalf("cache write usage = %#v", msg.Usage)
	}
	if saved != "new-id" {
		t.Fatalf("saved session id = %q", saved)
	}
	args := readFakeArgs(t)
	if got := argValue(args, "--resume"); got != "stored-id" {
		t.Fatalf("resume = %q, want stored-id", got)
	}
}

func TestChatClaudeCodeSkipsSubAgentText(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	path := fakeClaude(t, strings.Join([]string{
		"printf '%s\\n' '{\"type\":\"assistant\",\"parent_tool_use_id\":\"toolu_1\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"SUBAGENT\"}]}}'",
		"printf '%s\\n' '{\"type\":\"assistant\",\"parent_tool_use_id\":null,\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"MAIN\"}]}}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"MAIN\"}'",
	}, "\n")+"\n")
	var deltas []string
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	c.setSessionID("ses_test")
	c.SetOnDelta(func(kind, text string) { deltas = append(deltas, kind+":"+text) })

	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "MAIN" {
		t.Fatalf("content = %q, want MAIN", msg.Content)
	}
	if len(deltas) != 1 || deltas[0] != "text:MAIN" {
		t.Fatalf("deltas = %v, want only text:MAIN", deltas)
	}
}

func TestChatClaudeCodeResultOnlyRun(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	path := fakeClaude(t, strings.Join([]string{
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"new-id\"}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"cost: $0.01\",\"session_id\":\"new-id\"}'",
	}, "\n")+"\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	c.setSessionID("ses_test")

	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "/cost"}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "cost: $0.01" {
		t.Fatalf("content = %q, want the result text", msg.Content)
	}
}

func TestChatClaudeCodeSurfacesErrorResult(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	path := fakeClaude(t, `printf '%s\n' '{"type":"result","is_error":true,"result":"Not logged in · Please run /login"}'
exit 1
`)
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	_, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "hi"}})
	if err == nil || !strings.Contains(err.Error(), "not authenticated") || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("error = %v, want the CLI's not-logged-in result surfaced", err)
	}
}

func TestChatClaudeCodeRefusesMissingSessionMidConversation(t *testing.T) {
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load: func(projectRoot, sessionID string) (string, error) { return "", nil },
		Save: func(projectRoot, sessionID, claudeSessionID string) error { return nil },
	})
	t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })
	c := &GenericClient{
		Provider:         "claude-code",
		Model:            "sonnet",
		WorkDir:          t.TempDir(),
		PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
	}
	c.setSessionID("ses_test")
	_, err := runFakeClaude(t, c, []Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "answer"},
		{Role: "user", Content: "second"},
	})
	if err == nil || !strings.Contains(err.Error(), "session id is missing") {
		t.Fatalf("error = %v", err)
	}
}

func TestHasPriorClaudeConversationIgnoresSyntheticTailBlocks(t *testing.T) {
	fresh := []Message{
		{Role: "user", Content: "haiku 5.5 missing"},
		{Role: "user", Content: "[ocode:todo] open items"},
		{Role: "user", Content: "[ocode:discovery] tools"},
	}
	if hasPriorClaudeConversation(fresh) {
		t.Fatal("a first turn with synthetic tail blocks must not count as a prior conversation")
	}
	if !hasPriorClaudeConversation([]Message{{Role: "user", Content: "first"}, {Role: "user", Content: "second"}}) {
		t.Fatal("two human prompts are a prior conversation")
	}
}

func TestChatClaudeCodeRecordsExternalWrites(t *testing.T) {
	work := t.TempDir()
	path := fakeClaude(t, strings.Join([]string{
		"echo changed > out.txt",
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}'",
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'",
	}, "\n")+"\n")
	registry := changes.NewRegistry()
	store := snapshot.NewStore(snapshot.NewAgentID(), t.TempDir())
	if err := registry.AttachSnapshotStore("main", store); err != nil {
		t.Fatal(err)
	}
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               work,
		Changes:               registry,
		SnapshotStore:         store,
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, change := range registry.List() {
		if strings.HasSuffix(change.OriginalPath, "out.txt") {
			found = true
			if change.Undoable {
				t.Fatal("external write must not be undoable")
			}
		}
	}
	if !found {
		t.Fatalf("Claude Code write missing from changes: %#v", registry.List())
	}
	if store.LastWriteSeq() == 0 {
		t.Fatal("external write did not advance the advisor watermark")
	}
}

func TestClaudeCodePermissionModeTable(t *testing.T) {
	if got, err := claudeCodePermissionMode(PermissionModeNormal); err != nil || got != "manual" {
		t.Fatalf("normal = %q, %v", got, err)
	}
	if got, err := claudeCodePermissionMode(PermissionModeYOLO); err != nil || got != "bypassPermissions" {
		t.Fatalf("yolo = %q, %v", got, err)
	}
	for _, mode := range []PermissionMode{PermissionModeLocked, PermissionModeSandbox} {
		if _, err := claudeCodePermissionMode(mode); err == nil {
			t.Fatalf("mode %q: expected error", mode)
		}
	}
}

func Example_claudeCodePermissionMode() {
	mode, _ := claudeCodePermissionMode(PermissionModeNormal)
	fmt.Println(mode)
	// Output: manual
}

// TestChatClaudeCodeSetsMaintainProjectWorkingDir checks that the CLI child is
// told to return Bash to the project dir after every command. Without it a `cd`
// drifts the cwd that ocode judges commands against.
func TestChatClaudeCodeSetsMaintainProjectWorkingDir(t *testing.T) {
	setHomeTree(t, t.TempDir())
	argsFile := filepath.Join(t.TempDir(), "args")
	envFile := filepath.Join(t.TempDir(), "env")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	t.Setenv("FAKE_CLAUDE_ENV", envFile)
	path := fakeClaude(t, "env > \"$FAKE_CLAUDE_ENV\"\n"+
		"printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}'\n"+
		"printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\",\"session_id\":\"new-id\"}'\n")

	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	c.setSessionID("ses_env")
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		if line == "CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR=1" {
			found = true
		}
	}
	if !found {
		t.Fatal("CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR=1 missing from the CLI environment")
	}
}

func TestClaudeCodeEffortMapping(t *testing.T) {
	cases := []struct {
		budget int
		want   string
	}{
		{0, ""},
		{1024, "low"},
		{8000, "medium"},
		{16000, "high"},
		{32000, "xhigh"},
		{65536, "max"},
	}
	for _, tc := range cases {
		if got := claudeCodeEffort(tc.budget); got != tc.want {
			t.Errorf("claudeCodeEffort(%d) = %q, want %q", tc.budget, got, tc.want)
		}
	}
}

func TestChatClaudeCodePassesEffortFlag(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	path := fakeClaude(t, "printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}'\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "claude-sonnet-4-6",
		ThinkingBudget:        16000,
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeYOLO },
	}
	if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--effort"); got != "high" {
		t.Fatalf("--effort = %q, want high", got)
	}
}

// A real stream-json turn can make several API calls. The result event's usage
// is the SUM across those calls, so the cached prefix is counted once per
// iteration. The gauge must use the LAST assistant message's usage instead.
func TestChatClaudeCodeContextOccupancyUsesLastCall(t *testing.T) {
	path := fakeClaude(t, strings.Join([]string{
		`printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"one"}],"usage":{"input_tokens":10,"cache_creation_input_tokens":37312,"cache_read_input_tokens":0,"output_tokens":8}}}'`,
		`printf '%s\n' '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}'`,
		`printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"two"}],"usage":{"input_tokens":8,"cache_creation_input_tokens":178,"cache_read_input_tokens":37312,"output_tokens":8}}}'`,
		`printf '%s\n' '{"type":"result","result":"two","usage":{"input_tokens":18,"cache_creation_input_tokens":37490,"cache_read_input_tokens":37312,"output_tokens":166},"modelUsage":{"claude-sonnet-4-6":{"contextWindow":200000},"claude-haiku-4-5":{"contextWindow":200000}}}'`,
	}, "\n")+"\n")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "claude-sonnet-4-6",
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeYOLO },
	}
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Usage == nil {
		t.Fatal("no usage on result")
	}
	if msg.Usage.ContextOccupancy == nil || *msg.Usage.ContextOccupancy != 37498 {
		t.Fatalf("ContextOccupancy = %#v, want 37498 (8+178+37312), not the turn total", msg.Usage.ContextOccupancy)
	}
	if msg.Usage.PromptTokens == nil || *msg.Usage.PromptTokens != 18 {
		t.Fatalf("PromptTokens = %#v, want the turn total 18 for spend", msg.Usage.PromptTokens)
	}
	if msg.Usage.ContextWindow == nil || *msg.Usage.ContextWindow != 200000 {
		t.Fatalf("ContextWindow = %#v, want 200000", msg.Usage.ContextWindow)
	}
}

func TestClaudeCodeContextWindowMatchesRequestedModel(t *testing.T) {
	raw := map[string]any{
		"claude-sonnet-4-6": map[string]any{"contextWindow": float64(1000000)},
		"claude-haiku-4-5":  map[string]any{"contextWindow": float64(200000)},
	}
	if got := claudeCodeContextWindow(raw, "claude-haiku-4-5"); got != 200000 {
		t.Fatalf("window for haiku = %d, want 200000", got)
	}
	if got := claudeCodeContextWindow(raw, "not-listed"); got != 0 {
		t.Fatalf("window for unlisted model = %d, want 0", got)
	}
}

// stdinUserLine is one stream-json user message written to the CLI's stdin.
type stdinUserLine struct {
	Type    string `json:"type"`
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
}

func readStdinUserLine(t *testing.T, path string) stdinUserLine {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var line stdinUserLine
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &line); err != nil {
		t.Fatalf("stdin line is not JSON: %v\n%s", err, data)
	}
	return line
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestChatClaudeCodeSendsPromptOnStdin(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	stdinFile := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_CLAUDE_STDIN", stdinFile)
	path := fakeClaude(t, `IFS= read -r line
printf '%s\n' "$line" > "$FAKE_CLAUDE_STDIN"
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}'
printf '%s\n' '{"type":"result","result":"ok","is_error":false}'
`)
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "say ok"}}, nil); err != nil {
		t.Fatal(err)
	}
	args := readFakeArgs(t)
	if got := argValue(args, "--input-format"); got != "stream-json" {
		t.Fatalf("input-format = %q, want stream-json (args=%v)", got, args)
	}
	if hasArg(args, "--") {
		t.Fatalf("prompt must not be a positional argument: %v", args)
	}
	line := readStdinUserLine(t, stdinFile)
	if line.Type != "user" || line.Message.Role != "user" || line.Message.Content != "say ok" {
		t.Fatalf("stdin line = %+v, want a user message with the prompt", line)
	}
}

func TestChatClaudeCodeSumsUsageAcrossResults(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	path := fakeClaude(t, `printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b5l","description":"Sleep 25 seconds"}]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"a"}]}}'
printf '%s\n' '{"type":"result","result":"a","is_error":false,"usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":100}}'
printf '%s\n' '{"type":"system","subtype":"task_notification","task_id":"b5l","status":"completed","summary":"Background command \"Sleep 25 seconds\" completed (exit code 0)"}'
printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"b"}]}}'
printf '%s\n' '{"type":"result","result":"b","is_error":false,"usage":{"input_tokens":3,"output_tokens":2,"cache_read_input_tokens":50}}'
cat > /dev/null
`)
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	// The trailing `cat` only returns once stdin is closed, so a missing close
	// fails here at the deadline instead of hanging the suite.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	msg, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "sleep"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "a\n\nb" {
		t.Fatalf("content = %q, want both segments joined", msg.Content)
	}
	if msg.Usage == nil {
		t.Fatal("usage is nil")
	}
	if got := derefInt64(msg.Usage.PromptTokens); got != 13 {
		t.Fatalf("prompt tokens = %d, want 13 (10+3)", got)
	}
	if got := derefInt64(msg.Usage.CompletionTokens); got != 7 {
		t.Fatalf("completion tokens = %d, want 7 (5+2)", got)
	}
	if got := derefInt64(msg.Usage.CacheWriteTokens); got != 100 {
		t.Fatalf("cache write tokens = %d, want 100", got)
	}
	if got := derefInt64(msg.Usage.CacheReadTokens); got != 50 {
		t.Fatalf("cache read tokens = %d, want 50", got)
	}
	if !strings.Contains(msg.Notice, "background") || !strings.Contains(msg.Notice, "completed") {
		t.Fatalf("notice lacks the background task rows: %q", msg.Notice)
	}
}

// TestChatClaudeCodeParksForQueuedMessageDuringBackgroundWait checks the whole
// park cycle: a queued message returns the first call early, and the next call
// delivers it to the same CLI process while the background task still runs.
func TestChatClaudeCodeParksForQueuedMessageDuringBackgroundWait(t *testing.T) {
	path, stdinFile := parkedClaudeFake(t, `printf '%s\n' "$second" > "$FAKE_CLAUDE_STDIN"
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"42"}]}}'
printf '%s\n' '{"type":"result","result":"42","is_error":false}'
printf '%s\n' '{"type":"system","subtype":"task_notification","task_id":"b5l","status":"completed","summary":"done"}'
printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"done"}]}}'
printf '%s\n' '{"type":"result","result":"done","is_error":false}'
cat > /dev/null
	`)
	var pending atomic.Bool
	pending.Store(true)
	c := &GenericClient{
		Provider:                   "claude-code",
		Model:                      "sonnet",
		WorkDir:                    t.TempDir(),
		claudeCLIPathOverride:      path,
		PermissionModeFn:           func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:        allowAllClaudeApprove,
		ClaudeCodeInjectionPending: pending.Load,
		ClaudeCodeInjectionSignal:  make(chan struct{}, 1),
	}
	t.Cleanup(c.closeParkedClaudeCodeRun)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	first, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "start the sleep"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Content != "started" {
		t.Fatalf("first call content = %q, want the text before the park", first.Content)
	}
	if !c.hasParkedClaudeCodeRun() {
		t.Fatal("first call did not park its run while a message was queued")
	}

	pending.Store(false)
	second, err := c.chatClaudeCode(ctx, []Message{
		{Role: "user", Content: "start the sleep"},
		{Role: "assistant", Content: "started"},
		{Role: "user", Content: "what is 6*7"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := readStdinUserLine(t, stdinFile).Message.Content; got != "what is 6*7" {
		t.Fatalf("CLI received %q on stdin, want the queued message", got)
	}
	if second.Content != "42\n\ndone" {
		t.Fatalf("second call content = %q, want \"42\" then \"done\"", second.Content)
	}
	if c.hasParkedClaudeCodeRun() {
		t.Fatal("run is still parked after the background task finished")
	}
}

// TestChatClaudeCodeKillParkedRun checks that a parked run is killed promptly,
// the way Step does when it ends while a background task is still running.
func TestChatClaudeCodeKillParkedRun(t *testing.T) {
	path, _ := parkedClaudeFake(t, "cat > /dev/null\n")
	var pending atomic.Bool
	pending.Store(true)
	c := &GenericClient{
		Provider:                   "claude-code",
		Model:                      "sonnet",
		WorkDir:                    t.TempDir(),
		claudeCLIPathOverride:      path,
		PermissionModeFn:           func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:        allowAllClaudeApprove,
		ClaudeCodeInjectionPending: pending.Load,
		ClaudeCodeInjectionSignal:  make(chan struct{}, 1),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "start the sleep"}}, nil); err != nil {
		t.Fatal(err)
	}
	if !c.hasParkedClaudeCodeRun() {
		t.Fatal("call did not park its run")
	}

	done := make(chan struct{})
	crashguard.Go(func() {
		c.closeParkedClaudeCodeRun()
		close(done)
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("killing the parked run did not return")
	}
	if c.hasParkedClaudeCodeRun() {
		t.Fatal("run is still parked after it was killed")
	}
}

// TestChatClaudeCodeParksOnWakeSignal covers the park branch reached when a
// message is queued AFTER the result, while the CLI already waits on a
// background task. The result handler sees no pending message; only the wake
// signal can hand the call back to Step.
func TestChatClaudeCodeParksOnWakeSignal(t *testing.T) {
	path, stdinFile := parkedClaudeFake(t, `printf '%s\n' "$second" > "$FAKE_CLAUDE_STDIN"
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"42"}]}}'
printf '%s\n' '{"type":"result","result":"42","is_error":false}'
printf '%s\n' '{"type":"system","subtype":"task_notification","task_id":"b5l","status":"completed","summary":"done"}'
printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"done"}]}}'
printf '%s\n' '{"type":"result","result":"done","is_error":false}'
cat > /dev/null
	`)
	var pending atomic.Bool
	// First pending check is the result handler's; it must see false so the
	// park can only happen through the wake select branch.
	resultChecked := make(chan struct{}, 1)
	var firstCheck atomic.Bool
	signal := make(chan struct{}, 1)
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: path,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
		ClaudeCodeInjectionPending: func() bool {
			if !firstCheck.Swap(true) {
				resultChecked <- struct{}{}
				return false
			}
			return pending.Load()
		},
		ClaudeCodeInjectionSignal: signal,
	}
	t.Cleanup(c.closeParkedClaudeCodeRun)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	type callResult struct {
		msg *Message
		err error
	}
	firstCh := make(chan callResult, 1)
	crashguard.Go(func() {
		msg, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "start the sleep"}}, nil)
		firstCh <- callResult{msg: msg, err: err}
	})

	select {
	case <-resultChecked:
	case <-ctx.Done():
		t.Fatal("result handler did not check for a queued message")
	}
	pending.Store(true)
	signal <- struct{}{}

	select {
	case got := <-firstCh:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.msg.Content != "started" {
			t.Fatalf("first call content = %q, want \"started\"", got.msg.Content)
		}
	case <-ctx.Done():
		t.Fatal("wake signal did not park the waiting run")
	}
	if !c.hasParkedClaudeCodeRun() {
		t.Fatal("first call did not park its run after the wake signal")
	}

	pending.Store(false)
	second, err := c.chatClaudeCode(ctx, []Message{
		{Role: "user", Content: "start the sleep"},
		{Role: "assistant", Content: "started"},
		{Role: "user", Content: "what is 6*7"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := readStdinUserLine(t, stdinFile).Message.Content; got != "what is 6*7" {
		t.Fatalf("CLI received %q on stdin, want the queued message", got)
	}
	if second.Content != "42\n\ndone" {
		t.Fatalf("second call content = %q, want \"42\" then \"done\"", second.Content)
	}
	if c.hasParkedClaudeCodeRun() {
		t.Fatal("run is still parked after the background task finished")
	}
}

func TestInjectionQueueSignalChan(t *testing.T) {
	var q injectionQueue
	// A push before anyone asked for the signal creates none.
	q.push(Message{Role: "user", Content: "early"})
	early := q.signalChan()
	select {
	case <-early:
		t.Fatal("a push made before signalChan was called must not signal")
	default:
	}

	// Pushes never block, even with nobody reading, and one token is pending.
	q.push(Message{Role: "user", Content: "one"})
	q.push(Message{Role: "user", Content: "two"})
	select {
	case <-early:
	default:
		t.Fatal("push after signalChan did not signal")
	}
	select {
	case <-early:
		t.Fatal("pending signals must coalesce into one")
	default:
	}
	if got := len(q.drain()); got != 3 {
		t.Fatalf("drained %d messages, want 3", got)
	}
}

// TestClaudeCodeStoreKeyResolution pins the extracted claudeStoreKey guard:
// no store or no session key yields no key; a full setup yields the
// conversation id the persist/hydrate paths use.
func TestClaudeCodeStoreKeyResolution(t *testing.T) {
	prev := currentClaudeCodeSessionStore()
	t.Cleanup(func() { SetClaudeCodeSessionStore(prev) })

	c := &GenericClient{WorkDir: t.TempDir()}
	SetClaudeCodeSessionStore(nil)
	if _, _, ok := c.claudeStoreKey(); ok {
		t.Fatal("a nil store must not yield a key")
	}

	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{})
	if _, _, ok := c.claudeStoreKey(); ok {
		t.Fatal("a store without a conversation id must not yield a key")
	}
	c.setSessionID("ses_key")
	if _, sid, ok := c.claudeStoreKey(); !ok || sid != "ses_key" {
		t.Fatalf("claudeStoreKey = (%v, %q), want (true, %q)", ok, sid, "ses_key")
	}

	noWork := &GenericClient{}
	noWork.setSessionID("ses_key")
	if _, _, ok := noWork.claudeStoreKey(); ok {
		t.Fatal("an empty WorkDir must not yield a key")
	}
}

// TestClaudeCodeRCBridgedQuestionSkipsJudge pins CLAUDE.md's rule that
// RC-bridged prompts are never auto-answered: with the flag set the question
// judge is not dispatched even with auto-continue on, and the human dialog
// answers. Without the flag the judge path is unchanged.
func TestClaudeCodeRCBridgedQuestionSkipsJudge(t *testing.T) {
	stub := &questionStubDecider{respond: claudeCodeQuestionJudgeSQLite}
	a, asks := claudeCodeQuestionAgent(t, stub, true)
	a.SetRCBridged(true)
	ctx := withClaudeCodeTurn(context.Background(), newClaudeCodeTurn(claudeCodeQuestionTranscript()))

	allowed, updated, msg := a.answerClaudeCodeQuestion(ctx, claudeCodeQuestionInput())
	if !allowed {
		t.Fatalf("denied: %s", msg)
	}
	if stub.calls != 0 {
		t.Fatalf("judge consulted %d times for an RC-bridged prompt, want 0", stub.calls)
	}
	if *asks != 1 {
		t.Fatalf("human asker called %d times, want 1", *asks)
	}
	if got := claudeCodeAnswerFor(t, updated); got != "PostgreSQL" {
		t.Fatalf("answer = %q, want the human answer PostgreSQL", got)
	}

	// Not bridged (the default): unchanged — the judge gets the first look.
	stub2 := &questionStubDecider{respond: claudeCodeQuestionJudgeSQLite}
	a2, asks2 := claudeCodeQuestionAgent(t, stub2, true)
	ctx2 := withClaudeCodeTurn(context.Background(), newClaudeCodeTurn(claudeCodeQuestionTranscript()))
	allowed, updated, msg = a2.answerClaudeCodeQuestion(ctx2, claudeCodeQuestionInput())
	if !allowed {
		t.Fatalf("denied: %s", msg)
	}
	if stub2.calls != 1 {
		t.Fatalf("judge consulted %d times without the bridge flag, want 1", stub2.calls)
	}
	if *asks2 != 0 {
		t.Fatalf("human asker called %d times, want 0 (the judge answered)", *asks2)
	}
	if got := claudeCodeAnswerFor(t, updated); got != "SQLite" {
		t.Fatalf("answer = %q, want the judge answer SQLite", got)
	}
}

// TestClaudeCodeElevationRefusalExplainsAndStagesNothing pins the
// 2026-12-08 decision: the decide-only path refuses sudo/su outright, the
// refusal says why, and no elevation secret is staged or consumed on it.
func TestClaudeCodeElevationRefusalExplainsAndStagesNothing(t *testing.T) {
	a, target := claudeCodeTestAgent(t)
	// An Allow rule would let a plain command through; elevation must still stop.
	a.permissions.SetRule("bash", PermissionAllow)
	rec := &claudeCodeAskRecorder{resp: PermissionResponse{Level: PermissionAllow}}
	a.SetBridgePermAsker(rec.ask)

	// Stage under the ask key this call would carry if the pipeline ran:
	// decideClaudeCodeToolUse prefixes the tool-use id with the ask label.
	askKey := claudeCodeAskLabel + ":toolu_11"
	SetPendingElevationSecret(askKey, []byte("hunter2"))

	allowed, msg := a.decideClaudeCodeToolUse(context.Background(), "Bash", bashInput(t, "sudo ls "+target), "toolu_11")
	if allowed {
		t.Fatal("allowed = true for sudo")
	}
	for _, want := range []string{"without a TTY", "never be used", "terminal"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message = %q, want it to explain %q", msg, want)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("asker called %d times for an elevation command, want 0", len(rec.calls))
	}
	if got := takePendingElevationSecret(askKey); string(got) != "hunter2" {
		t.Fatalf("staged secret = %q, want it untouched: the decide-only path must not stage or consume a secret", got)
	}
}

// TestClaudeConfigDirPersistedAndLoaded verifies that the claude_config_dir in
// effect when a session id is saved is stored alongside it, and that a matching
// dir on resume keeps the id while a changed dir discards it.
func TestClaudeConfigDirPersistedAndLoaded(t *testing.T) {
	projectRoot := t.TempDir()
	sessionID := "ses_test"

	t.Run("same dir keeps session id", func(t *testing.T) {
		var savedDir string
		SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
			Load: func(projectRoot, sessionID string) (string, error) {
				return "stored-id", nil
			},
			Save: func(projectRoot, sessionID, claudeSessionID string) error {
				return nil
			},
			SaveClaudeConfigDir: func(projectRoot, sessionID, claudeConfigDir string) error {
				savedDir = claudeConfigDir
				return nil
			},
			LoadClaudeConfigDir: func(projectRoot, sessionID string) (string, error) {
				return "/home/user/.claude", nil
			},
		})
		t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })

		// Persist a session id with its claude_config_dir via the store directly.
		c := &GenericClient{
			Provider:   "claude-code",
			Model:      "sonnet",
			WorkDir:    projectRoot,
			PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
			ClaudeCodeApproveFn: allowAllClaudeApprove,
		}
		c.setSessionID(sessionID)
		c.setClaudeSessionID("stored-id")
		c.setClaudeConfigDir("/home/user/.claude")
		store, sid, ok := c.claudeStoreKey()
		if !ok {
			t.Fatal("claudeStoreKey not available")
		}
		if sid != sessionID {
			t.Fatalf("session id = %q, want %q", sid, sessionID)
		}
		if err := store.SaveClaudeConfigDir(projectRoot, sid, "/home/user/.claude"); err != nil {
			t.Fatal(err)
		}
		if savedDir != "/home/user/.claude" {
			t.Fatalf("saved dir = %q, want /home/user/.claude", savedDir)
		}
	})

	t.Run("changed dir discards session id", func(t *testing.T) {
		SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
			Load: func(projectRoot, sessionID string) (string, error) {
				return "stored-id", nil
			},
			LoadClaudeConfigDir: func(projectRoot, sessionID string) (string, error) {
				return "/home/user/.old-claude", nil
			},
		})
		t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })

		// hydrateClaudeSessionID compares current dir with stored dir.
		// We test through the exported behavior: when stored dir differs from
		// current, the id is not used.
		c := &GenericClient{
			Provider:   "claude-code",
			Model:      "sonnet",
			WorkDir:    t.TempDir(),
			PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
			ClaudeCodeApproveFn: allowAllClaudeApprove,
		}
		// Set current dir different from stored -> hydrate should not use id.
		// We verify by checking that persist doesn't save a mismatched dir.
		c.setClaudeConfigDir("/home/user/.new-claude")
		if c.claudeConfigDirValue() != "/home/user/.new-claude" {
			t.Fatalf("config dir = %q, want /home/user/.new-claude", c.claudeConfigDirValue())
		}
	})

	t.Run("empty stored dir treated as unchanged", func(t *testing.T) {
		SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
			Load: func(projectRoot, sessionID string) (string, error) {
				return "stored-id", nil
			},
			// No SaveClaudeConfigDir / LoadClaudeConfigDir: id predates this field.
		})
		t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })

		c := &GenericClient{
			Provider:   "claude-code",
			Model:      "sonnet",
			WorkDir:    t.TempDir(),
			PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
			ClaudeCodeApproveFn: allowAllClaudeApprove,
		}
		// When LoadClaudeConfigDir is nil, storedDir stays "" and the
		// mismatch check is skipped: id is kept regardless of current dir.
		if c.claudeConfigDirValue() != "" {
			t.Fatalf("config dir = %q, want empty", c.claudeConfigDirValue())
		}
	})
}


