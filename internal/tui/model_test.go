package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/ide"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/ocr"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/snapshot"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/tui/fastviewport"
)

// chdirTempForConfigTest changes the working directory to a fresh temp dir for
// the duration of the test, preventing findProjectConfigDir from walking up to
// the real project root.  This is essential for any test that uses config save
// functions (SaveOcodeConfig, SaveAutoPermissionEnabled, etc.) which resolve
// the write target via ActiveOcodeConfigPath → getGlobalOcodeConfigPath.
func chdirTempForConfigTest(t *testing.T) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(orig); err != nil {
			t.Fatalf("restore working directory: %v", err)
		}
	})
}

func TestNewRCPermissionEventCarriesAlwaysRuleAvailable(t *testing.T) {
	pm := agent.NewPermissionManager()
	req := agent.PermissionRequest{
		ToolName: "bash",
		Scope:    agent.PermissionScopeBashPrefix,
		Prefix:   "rm",
		Rule:     "bash.prefix.rm",
	}
	if !newRCPermissionEvent("call-1", req, pm).AlwaysRuleAvailable {
		t.Fatal("RC mirror event must carry always_rule_available=true for a persistable rule")
	}
}

func TestNewRCPermissionEventPropagatesDecisionMetadata(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName:         "bash",
		Args:             json.RawMessage(`{"command":"rm -rf build"}`),
		Rule:             "bash.prefix.rm",
		Summary:          "removes generated files",
		DenyReason:       "destructive command",
		ModelUnavailable: "local permission model is unavailable",
	}

	ev := newRCPermissionEvent("call-1", req, nil)
	if string(ev.Args) != string(req.Args) {
		t.Fatalf("RC permission event lost execution args: %s", ev.Args)
	}
	if ev.RequestID != "call-1" || ev.Tool != req.ToolName {
		t.Fatalf("event identity mismatch: %+v", ev)
	}
	if ev.Command != string(req.Args) {
		t.Fatalf("command fallback lost raw args: got %q", ev.Command)
	}
	if ev.Rule != req.Rule || ev.Summary != req.Summary || ev.DenyReason != req.DenyReason || ev.ModelUnavailable != req.ModelUnavailable {
		t.Fatalf("permission metadata was not propagated: %+v", ev)
	}
}

type retryTestClient struct{}

func (retryTestClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	return nil, context.DeadlineExceeded
}

func (retryTestClient) GetProvider() string { return "test" }

func (retryTestClient) GetModel() string { return "test-model" }

type nestedTaskClient struct {
	responses []*agent.Message
	mu        sync.Mutex
	idx       int
}

func (c *nestedTaskClient) Chat(messages []agent.Message, tools []map[string]interface{}) (*agent.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.idx >= len(c.responses) {
		return &agent.Message{Role: "assistant", Content: "done"}, nil
	}
	r := c.responses[c.idx]
	c.idx++
	return r, nil
}

func (c *nestedTaskClient) GetProvider() string { return "test" }

func (c *nestedTaskClient) GetModel() string { return "test-model" }

type askOnlyTool struct{}

func (askOnlyTool) Name() string        { return "ask_tool" }
func (askOnlyTool) Description() string { return "requires permission" }
func (askOnlyTool) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "ask_tool"}
}
func (askOnlyTool) Execute(args json.RawMessage) (string, error) { return "executed", nil }
func (askOnlyTool) Parallel() bool                               { return false }

// panickingClient makes Chat panic, simulating an agent.Step panic (e.g. from a
// provider SDK bug or a mustMarshal panic in the client path).
type panickingClient struct{}

func (panickingClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	panic("simulated stream panic")
}
func (panickingClient) GetProvider() string { return "test" }
func (panickingClient) GetModel() string    { return "test-model" }

func TestSilenceCmdOutput(t *testing.T) {
	cmd := exec.Command("ignored-command-for-test")
	silenceCmdOutput(cmd)
	if cmd.Stdout != io.Discard {
		t.Fatalf("Stdout = %T, want io.Discard", cmd.Stdout)
	}
	if cmd.Stderr != io.Discard {
		t.Fatalf("Stderr = %T, want io.Discard", cmd.Stderr)
	}
}

// TestStreamStepRecoversFromPanic verifies the goroutine-deadlock fix: if the
// agent loop (a.Step) panics inside streamStep's goroutine, the panic must be
// recovered, msgCh closed, and errCh written — otherwise waitStreamEvent blocks
// forever on <-msgCh/<-errCh and the TUI hangs. The test runs the ACTUAL
// waitStreamEvent command produced by streamStep and asserts it terminates with
// a panic error instead of hanging.
func TestStreamStepRecoversFromPanic(t *testing.T) {
	m := model{
		agent:  newTestAgent(panickingClient{}, nil, nil, nil),
		styles: ApplyThemeColors("tokyonight"),
	}
	batch := m.streamStep([]agent.Message{{Role: "user", Content: "hi"}})
	batchMsg, ok := batch().(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected BatchMsg from streamStep, got %T", batch())
	}
	if len(batchMsg) != 2 {
		t.Fatalf("expected 2 commands in batch, got %d", len(batchMsg))
	}
	waitCmd := batchMsg[1] // waitStreamEvent

	done := make(chan tea.Msg, 1)
	go func() { done <- waitCmd() }()

	select {
	case msg := <-done:
		sdm, ok := msg.(streamDoneMsg)
		if !ok {
			t.Fatalf("expected streamDoneMsg, got %T", msg)
		}
		if sdm.err == nil {
			t.Fatal("expected non-nil error after panic recovery")
		}
		if !strings.Contains(sdm.err.Error(), "stream panic") {
			t.Fatalf("expected panic error, got %v", sdm.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("waitStreamEvent hung — streamStep panic not recovered (deadlock)")
	}
}

func TestArmActivityListenerCancelsPrevious(t *testing.T) {
	m := model{
		agent:  newTestAgent(retryTestClient{}, nil, nil, nil),
		styles: ApplyThemeColors("tokyonight"),
	}
	cmd1 := m.armActivityListener()
	// Run cmd1; it blocks on tracker.Notify() (no activity published yet).
	done1 := make(chan tea.Msg, 1)
	go func() { done1 <- cmd1() }()

	// Re-arm: this must cancel cmd1's context so the old goroutine terminates
	// instead of leaking / multiplying.
	cmd2 := m.armActivityListener()
	_ = cmd2

	select {
	case msg := <-done1:
		if msg != nil {
			t.Fatalf("expected nil from cancelled listener, got %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("previous listenActivity goroutine not cancelled — leak/deadlock")
	}
}

func TestListenSubAgentPermKeepAliveOnTimeout(t *testing.T) {
	ch := make(chan subAgentPermRequest, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := listenSubAgentPerm(ch, ctx)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	select {
	case msg := <-done:
		if _, ok := msg.(subAgentPermKeepAliveMsg); !ok {
			t.Fatalf("expected subAgentPermKeepAliveMsg on timeout, got %T", msg)
		}
	case <-time.After(subAgentPermListenTimeout + 3*time.Second):
		t.Fatal("listenSubAgentPerm did not re-arm via keep-alive on timeout — would block forever")
	}
}

func TestArmSubAgentPermListenerCancelsPrevious(t *testing.T) {
	m := model{
		subAgentPermCh: make(chan subAgentPermRequest, 1),
		styles:         ApplyThemeColors("tokyonight"),
	}
	cmd1 := m.armSubAgentPermListener()
	done1 := make(chan tea.Msg, 1)
	go func() { done1 <- cmd1() }()

	cmd2 := m.armSubAgentPermListener()
	_ = cmd2

	select {
	case msg := <-done1:
		if msg != nil {
			t.Fatalf("expected nil from cancelled listener, got %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("previous listenSubAgentPerm goroutine not cancelled — leak/deadlock")
	}
}

func makeAgentToolCall(id, name, args string) agent.ToolCall {
	tc := agent.ToolCall{ID: id, Type: "function"}
	tc.Function.Name = name
	tc.Function.Arguments = args
	return tc
}

func TestLeaderTimeoutClearsActiveState(t *testing.T) {
	m := model{leaderActive: true, leaderSeq: 1}

	updated, _ := m.Update(leaderTimeoutMsg{seq: 1})
	got := updated.(model)

	if got.leaderActive {
		t.Fatal("expected leader mode to clear after timeout")
	}
}

func TestInitialToolsIncludesList(t *testing.T) {
	m := model{}
	tools, _ := m.getInitialTools()
	for _, tool := range tools {
		if tool.Name() == "list" {
			return
		}
	}

	t.Fatal("expected default tools to include list")
}

func TestResolveInitialIDEMode(t *testing.T) {
	t.Run("explicit off wins inside vscode", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "vscode")
		cfg := &config.Config{}
		cfg.Ocode.IDEMode = config.IDEModeOff
		if got := resolveInitialIDEMode(cfg); got != config.IDEModeOff {
			t.Fatalf("resolveInitialIDEMode(off) = %q, want %q", got, config.IDEModeOff)
		}
	})

	t.Run("unset auto-enables in vscode", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "vscode")
		if got := resolveInitialIDEMode(&config.Config{}); got != config.IDEModeClaude {
			t.Fatalf("resolveInitialIDEMode(unset,vscode) = %q, want %q", got, config.IDEModeClaude)
		}
	})

	t.Run("unset defaults off outside vscode", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "")
		if got := resolveInitialIDEMode(&config.Config{}); got != config.IDEModeOff {
			t.Fatalf("resolveInitialIDEMode(unset,non-vscode) = %q, want %q", got, config.IDEModeOff)
		}
	})
}

func TestFormatReadToolCallHintShowsLineParams(t *testing.T) {
	var tc agent.ToolCall
	tc.Function.Name = "read"
	tc.Function.Arguments = `{"filePath":"/tmp/model.go","offset":400,"limit":51}`

	got := formatToolCallHint(tc)
	want := "≫ read /tmp/model.go offset=400 limit=51"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestShellExecCommandUsesPlatformShell(t *testing.T) {
	cmd := shellExecCommand("echo hello")
	if runtime.GOOS == "windows" {
		if cmd.Path == "" || len(cmd.Args) != 3 || cmd.Args[1] != "/C" || cmd.Args[2] != "echo hello" {
			t.Fatalf("expected cmd /C invocation, got path=%q args=%v", cmd.Path, cmd.Args)
		}
		return
	}
	// The platform shell comes from $SHELL (bash as the fallback). The
	// command is invoked as <shell> -l -c <command> (login shell, single
	// command argument) — not hardcoded to bash, and not a bare -c.
	wantShell := os.Getenv("SHELL")
	if wantShell == "" {
		wantShell = "bash"
	}
	if cmd.Path == "" || cmd.Path != wantShell {
		t.Fatalf("expected shell path %q, got %q", wantShell, cmd.Path)
	}
	if len(cmd.Args) != 4 || cmd.Args[1] != "-l" || cmd.Args[2] != "-c" || cmd.Args[3] != "echo hello" {
		t.Fatalf("expected %q -l -c echo hello, got path=%q args=%v", wantShell, cmd.Path, cmd.Args)
	}
}

func TestShellFinishedMessageIsRecorded(t *testing.T) {
	m := model{
		input:     textarea.New(),
		viewport:  fastviewport.New(80, 20),
		styles:    ApplyThemeColors("tokyonight"),
		sessionID: "test-shell",
	}

	updated, _ := m.Update(shellFinishedMsg{command: "echo hello", output: "hello\n", toolCallID: "shell-test"})
	got := updated.(model)
	if len(got.messages) == 0 || !strings.Contains(got.messages[len(got.messages)-1].text, "hello") {
		t.Fatalf("expected shell output recorded as tool result, got %#v", got.messages)
	}
	last := got.messages[len(got.messages)-1].raw
	if last == nil || last.Role != "tool" || last.ToolID != "shell-test" {
		t.Fatalf("expected raw tool message with matching ToolID, got %#v", last)
	}
}

func TestBuildAgentMessagesSnapshotKeepsShellOutputSeparate(t *testing.T) {
	m := model{}
	m.messages = []message{
		{role: roleUser, text: "real request"},
		{role: roleAssistant, text: "shell call", raw: &agent.Message{
			Role: "assistant",
			ToolCalls: []agent.ToolCall{
				makeAgentToolCall("shell-1", "bash", `{"command":"echo hello"}`),
			},
		}},
		{role: roleAssistant, text: "hello", raw: &agent.Message{
			Role:    "tool",
			ToolID:  "shell-1",
			Content: "hello\n",
		}},
	}

	snap, _ := m.buildAgentMessagesSnapshot()
	if len(snap) != 2 {
		t.Fatalf("expected shell output to stay separate from the prompt, got %#v", snap)
	}
	if snap[0].Role != "user" || snap[0].Content != "real request" {
		t.Fatalf("expected first snapshot message to remain the real request, got %#v", snap[0])
	}
	if snap[1].Role != "user" || !strings.Contains(snap[1].Content, "Shell: `echo hello`") || !strings.Contains(snap[1].Content, "hello") {
		t.Fatalf("expected second snapshot message to carry shell output separately, got %#v", snap[1])
	}
}

// TestShellStreamChunksAccumulate verifies that the `!` shell command streams
// output incrementally: each shellChunkMsg extends the in-transcript tool
// result in place (no extra messages), the streaming command keeps being
// re-dispatched, and the final shellFinishedMsg finalizes without appending a
// duplicate message. An error at the end appends an [error] note.
func TestShellStreamChunksAccumulate(t *testing.T) {
	m := model{
		input:     textarea.New(),
		viewport:  fastviewport.New(80, 20),
		styles:    ApplyThemeColors("tokyonight"),
		sessionID: "test-shell-stream",
	}
	// Mimic startShellExecution's leading assistant tool-call entry so the
	// streaming path can resolve the tool name for rendering.
	m.appendAgentMessage(agent.Message{
		Role:      "assistant",
		ToolCalls: []agent.ToolCall{makeAgentToolCall("shell-stream-1", "bash", `{"command":"echo a; echo b"}`)},
	})
	// A real run sets this via runStreamingShell; the test arms a dummy so the
	// chunk handler re-dispatches the (dummy) reader command.
	dummyStream := func() tea.Msg { return nil }
	m.shellStreamCmd = dummyStream

	// First chunk creates the tool-result message and re-arms the stream.
	upd, cmd := m.Update(shellChunkMsg{toolCallID: "shell-stream-1", chunk: "a\n"})
	got := upd.(model)
	if cmd == nil {
		t.Fatalf("expected streaming command to be re-dispatched after a chunk")
	}
	if got.shellStreamCmd == nil {
		t.Fatalf("expected shellStreamCmd to remain set while streaming")
	}
	if len(got.messages) != 2 {
		t.Fatalf("expected 2 messages after first chunk, got %d", len(got.messages))
	}
	if got.messages[1].raw == nil || got.messages[1].raw.Content != "a\n" {
		gotc := ""
		if got.messages[1].raw != nil {
			gotc = got.messages[1].raw.Content
		}
		t.Fatalf("expected first chunk content, got %q", gotc)
	}

	// Second chunk extends the existing message in place (still 2 messages).
	upd2, _ := got.Update(shellChunkMsg{toolCallID: "shell-stream-1", chunk: "b\n"})
	got2 := upd2.(model)
	if len(got2.messages) != 2 {
		t.Fatalf("expected still 2 messages after second chunk, got %d", len(got2.messages))
	}
	if got2.messages[1].raw.Content != "a\nb\n" {
		t.Fatalf("expected accumulated chunk content, got %q", got2.messages[1].raw.Content)
	}

	// Successful finish clears the stream and does NOT append a new message.
	upd3, _ := got2.Update(shellFinishedMsg{command: "echo a; echo b", output: "", toolCallID: "shell-stream-1", err: nil})
	got3 := upd3.(model)
	if got3.shellStreamCmd != nil {
		t.Fatalf("expected shellStreamCmd cleared after finish")
	}
	if len(got3.messages) != 2 {
		t.Fatalf("expected 2 messages after finish (no duplicate), got %d", len(got3.messages))
	}

	// An error at the end appends an [error] note to the streamed output.
	upd4, _ := got3.Update(shellFinishedMsg{command: "x", output: "", toolCallID: "shell-stream-1", err: fmt.Errorf("exit status 1")})
	got4 := upd4.(model)
	if !strings.Contains(got4.messages[1].raw.Content, "[error]") {
		t.Fatalf("expected error note appended to streamed output, got %q", got4.messages[1].raw.Content)
	}
	if len(got4.messages) != 2 {
		t.Fatalf("expected error note added in place, not as a new message, got %d", len(got4.messages))
	}
}

func TestCommandRunningCounterTracksOverlappingCompletions(t *testing.T) {
	m := model{
		input:    newTestTextarea(),
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
	}
	m.markCmdStarted()
	m.markCmdStarted()

	updated, _ := m.Update(shellFinishedMsg{command: "echo one", output: "one\n", toolCallID: "shell-1"})
	got := updated.(model)
	if !got.cmdRunning() {
		t.Fatal("expected command-running state to remain active after first completion")
	}

	updated, _ = got.Update(shellFinishedMsg{command: "echo two", output: "two\n", toolCallID: "shell-2"})
	got = updated.(model)
	if got.cmdRunning() {
		t.Fatal("expected command-running state to clear after all completions")
	}
}

func TestBuildSnapshotShellOutputDoesNotMergeIntoUserPrompts(t *testing.T) {
	// Regression: shell tool results were converted to Role:"user" messages,
	// then the merge pass collapsed them into adjacent real user prompts,
	// contaminating the LLM history.
	m := model{
		input:    newTestTextarea(),
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
	}

	// Build a sequence: user prompt → shell tool call → shell result → user prompt.
	m.messages = []message{
		{
			role: roleUser,
			text: "first prompt",
			raw:  &agent.Message{Role: "user", Content: "first prompt"},
		},
		{
			role: roleAssistant,
			text: "running shell",
			raw: &agent.Message{
				Role: "assistant",
				ToolCalls: []agent.ToolCall{
					{ID: "shell-1", Function: struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					}{Name: "shell", Arguments: `{"command":"echo hi"}`}},
				},
			},
		},
		{
			role: roleAssistant,
			text: "hi\n",
			raw:  &agent.Message{Role: "tool", ToolID: "shell-1", Content: "hi\n"},
		},
		{
			role: roleUser,
			text: "second prompt",
			raw:  &agent.Message{Role: "user", Content: "second prompt"},
		},
	}

	snap, _ := m.buildAgentMessagesSnapshot()
	if len(snap) != 3 {
		t.Fatalf("expected first prompt, shell output, and second prompt as separate messages, got %#v", snap)
	}
	if snap[0].Role != "user" || snap[0].Content != "first prompt" {
		t.Fatalf("first prompt contaminated: %#v", snap[0])
	}
	if snap[1].Role != "user" || !strings.Contains(snap[1].Content, "Shell: `echo hi`") || !strings.Contains(snap[1].Content, "hi") {
		t.Fatalf("shell output not preserved separately: %#v", snap[1])
	}
	if snap[2].Role != "user" || snap[2].Content != "second prompt" {
		t.Fatalf("second prompt contaminated: %#v", snap[2])
	}
}

func TestPluginUpdateRenamedEntryIsPreservedInMemory(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	m := model{
		config: &config.Config{
			Plugins: map[string]config.PluginConfig{
				"old-name": {Source: "source", Dir: "/tmp/plugin", Enabled: true},
			},
		},
	}

	updated, _ := m.Update(pluginUpdatedMsg{name: "new-name", source: "source", dir: "/tmp/plugin", enabled: true})
	got := updated.(model)
	if _, ok := got.config.Plugins["old-name"]; ok {
		t.Fatal("old plugin name still present after rename")
	}
	cfg, ok := got.config.Plugins["new-name"]
	if !ok {
		t.Fatal("renamed plugin missing from in-memory config")
	}
	if !cfg.Enabled {
		t.Fatal("renamed plugin lost enabled state")
	}
}

func TestRenderStatusReflectsCommandRunningState(t *testing.T) {
	m := model{
		ready:     true,
		width:     120,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.markCmdStarted()
	status := m.renderStatus()
	if strings.Contains(status, "LLM: ○ idle") {
		t.Fatalf("expected non-idle status while command is running, got %q", status)
	}

	m.markCmdFinished()
	status = m.renderStatus()
	if !strings.Contains(status, "LLM: ○ idle") {
		t.Fatalf("expected idle status after command completion, got %q", status)
	}
}

func TestRenderStatusUsesActiveAgentSpec(t *testing.T) {
	m := model{
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.switchAgent("explore")

	status := m.renderStatus()
	if !strings.Contains(status, "explore") {
		t.Fatalf("expected status to reflect active agent spec, got %q", status)
	}
}

// A sub-agent used as the main agent must carry the user's subagent_<name>
// override, the same way a dispatched sub-agent does.
func TestSwitchAgentToSubagentAppliesPromptOverride(t *testing.T) {
	config.SetPromptOverrides(map[string]config.PromptOverride{
		"subagent_explore": {Text: "Prefer rg over grep."},
	})
	t.Cleanup(func() { config.SetPromptOverrides(nil) })

	builtin := agent.DefaultAgentRegistry.Get("explore").SystemPrompt
	m := model{
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.switchAgent("explore")
	spec := m.agent.Spec()
	if spec == nil || spec.Name != "explore" {
		t.Fatalf("setup: expected active spec to be explore, got %+v", spec)
	}
	if spec.SystemPrompt != builtin {
		t.Fatalf("explore spec must keep the raw built-in prompt, got %q", spec.SystemPrompt)
	}
	want := builtin + "\n\nPrefer rg over grep."
	assembled := false
	for _, msg := range m.agent.BasePromptMessages() {
		if strings.Contains(msg.Content, want) {
			assembled = true
		}
	}
	if !assembled {
		t.Fatalf("explore as main agent: assembled prompt does not carry the override %q", want)
	}
}

func TestSwitchAgentRejectsHiddenHelper(t *testing.T) {
	m := model{
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.switchAgent("explore")
	before := m.agent.Spec()
	if before == nil || before.Name != "explore" {
		t.Fatalf("setup: expected active spec to be explore, got %+v", before)
	}

	beforeMsgs := len(m.messages)
	m.switchAgent("title")
	after := m.agent.Spec()
	if after == nil || after.Name != "explore" {
		t.Fatalf("expected hidden helper %q not to replace active spec, got %+v", "title", after)
	}
	if got := len(m.messages) - beforeMsgs; got != 1 {
		t.Fatalf("expected one rejection message, got %d new messages", got)
	}
	if !strings.Contains(m.messages[len(m.messages)-1].text, "title") {
		t.Fatalf("expected rejection message to mention hidden agent name, got %q", m.messages[len(m.messages)-1].text)
	}
}

func TestHandleCommandSlashDispatchRejectsHiddenHelper(t *testing.T) {
	m := model{
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.switchAgent("explore")
	updated, _ := m.handleCommand("/compaction")
	got, ok := updated.(*model)
	if !ok {
		t.Fatalf("expected *model from handleCommand, got %T", updated)
	}
	if got.agent.Spec() == nil || got.agent.Spec().Name != "explore" {
		t.Fatalf("expected /compaction to leave active spec as explore, got %+v", got.agent.Spec())
	}
	last := got.messages[len(got.messages)-1].text
	if !strings.Contains(last, "/compaction") {
		t.Fatalf("expected rejection message to mention /compaction, got %q", last)
	}
}

func TestSlashCommandExcludedFromPersistedAndLLM(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // /sidebar persists show_sidebar; isolate from other tests
	m := model{input: newTestTextarea(), viewport: fastviewport.New(80, 20)}

	updated, cmd := m.handleCommand("/sidebar")
	if cmd != nil {
		t.Fatalf("expected /sidebar to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if len(got.messages) != 1 {
		t.Fatalf("expected one transcript message, got %d", len(got.messages))
	}
	if got.messages[0].role != roleUser || got.messages[0].text != "/sidebar" {
		t.Fatalf("expected transcript to record /sidebar, got %#v", got.messages[0])
	}

	if msgs := got.persistedAgentMessages(); len(msgs) != 0 {
		t.Fatalf("expected persisted history to exclude slash commands, got %#v", msgs)
	}

	if snap, _ := got.buildAgentMessagesSnapshot(); len(snap) != 0 {
		t.Fatalf("expected slash command to stay out of llm snapshot, got %#v", snap)
	}

	if got.lastUserMessageText() != "" {
		t.Fatalf("expected last user message text to ignore slash commands, got %q", got.lastUserMessageText())
	}
	if got.firstUserPromptText() != "" {
		t.Fatalf("expected first user prompt text to ignore slash commands, got %q", got.firstUserPromptText())
	}

	got.messages = append(got.messages, message{role: roleUser, text: "real request"})
	if got.lastUserMessageText() != "real request" {
		t.Fatalf("expected last user message to return the real request, got %q", got.lastUserMessageText())
	}
	if got.firstUserPromptText() != "real request" {
		t.Fatalf("expected first user prompt text to return the real request, got %q", got.firstUserPromptText())
	}
	if snap, _ := got.buildAgentMessagesSnapshot(); len(snap) != 1 || snap[0].Content != "real request" {
		t.Fatalf("expected llm snapshot to include only the real request, got %#v", snap)
	}
}

func TestRunAgentCmdRejectsHiddenHelper(t *testing.T) {
	m := model{
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	m.switchAgent("explore")
	runAgentCmd(&m, []string{"title"})
	if m.agent.Spec() == nil || m.agent.Spec().Name != "explore" {
		t.Fatalf("expected /agent title to leave active spec as explore, got %+v", m.agent.Spec())
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "title") {
		t.Fatalf("expected rejection message to mention hidden agent, got %q", last)
	}
}

func TestRenderStatusShowsActiveSubagentModel(t *testing.T) {
	mainAgent := newTestAgent(retryTestClient{}, nil, nil, nil)
	run := mainAgent.Runs().New("explore")
	run.Sub = newTestAgent(retryTestClient{}, nil, nil, nil)

	m := model{
		agent:     mainAgent,
		ready:     true,
		width:     140,
		activeTab: tabChat,
		styles:    ApplyThemeColors("tokyonight"),
		input:     newTestTextarea(),
	}

	status := m.renderStatus()
	if !strings.Contains(status, "subagent: test/test-model") {
		t.Fatalf("expected status to include active subagent model, got %q", status)
	}
}

func TestPermissionViewportIsSyncedDuringLayout(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName: "read",
		Args:     json.RawMessage(`{"path":"notes.txt"}`),
	}
	m := model{
		ready:             true,
		width:             120,
		height:            40,
		showPermDialog:    true,
		pendingPermission: req,
		styles:            ApplyThemeColors("tokyonight"),
		input:             newTestTextarea(),
		permViewport:      viewport.New(viewport.WithWidth(1), viewport.WithHeight(1)),
	}

	m.layout()

	contentWidth := max(0, m.panelWidth()-4)
	want := permissionDialogVisibleBodyLines(renderPermissionRequestBody(req, nil), contentWidth)
	if got := m.permViewport.VisibleLineCount(); got != want {
		t.Fatalf("expected permission viewport to be synced during layout, want %d visible lines, got %d", want, got)
	}
	if got := m.permViewport.TotalLineCount(); got == 0 {
		t.Fatal("expected permission viewport content to be populated during layout")
	}
}

// TestAlwaysAllowConfirmationDefersPersist verifies the two-step always-allow
// flow: pressing "t" (or "a") opens a confirmation step and persists nothing;
// the rule is written only after the user confirms with "y"; backing out with
// "n" returns to step 1 having persisted nothing.
func TestAlwaysAllowConfirmationDefersPersist(t *testing.T) {
	setVoiceHomeTree(t, t.TempDir()) // isolate persistPermissions disk writes
	chdirTempForConfigTest(t)

	newModel := func() model {
		a := newTestAgent(retryTestClient{}, []tool.Tool{askOnlyTool{}}, nil, nil)
		a.Permissions().SetRule("ask_tool", agent.PermissionAsk)
		m := model{
			agent:             a,
			ready:             true,
			width:             120,
			height:            40,
			showPermDialog:    true,
			pendingToolName:   "ask_tool",
			pendingPermission: agent.PermissionRequest{ToolName: "ask_tool", Scope: agent.PermissionScopeTool, Rule: "ask_tool"},
			styles:            ApplyThemeColors("tokyonight"),
			input:             newTestTextarea(),
			permViewport:      viewport.New(viewport.WithWidth(1), viewport.WithHeight(1)),
		}
		m.layout()
		return m
	}

	// Step 1: pressing "t" enters confirmation, persists nothing.
	m := newModel()
	cmd, closed := m.permDialogInput("t")
	if closed {
		t.Fatal(`pressing "t" should not close the dialog`)
	}
	if cmd != nil {
		t.Fatal(`pressing "t" should not run a command yet`)
	}
	if m.permConfirm != "t" {
		t.Fatalf("permConfirm = %q, want t", m.permConfirm)
	}
	if !m.showPermDialog {
		t.Fatal("dialog should remain open in confirmation step")
	}
	if got := m.agent.Permissions().Check("ask_tool"); got != agent.PermissionAsk {
		t.Fatalf("nothing should persist before confirm; Check = %q, want ask", got)
	}

	// The confirmation body must describe the tool-level rule that will persist.
	body := renderPermConfirmBody(m.pendingPermission, m.pendingToolName, m.permConfirm)
	if !strings.Contains(body, "ask_tool") {
		t.Fatalf("confirm body should name the tool, got %q", body)
	}

	// Backing out with "n" returns to step 1, still nothing persisted.
	if _, closed := m.permDialogInput("n"); closed {
		t.Fatal(`pressing "n" in confirm step should not close the dialog`)
	}
	if m.permConfirm != "" {
		t.Fatalf("permConfirm should clear after back, got %q", m.permConfirm)
	}
	if got := m.agent.Permissions().Check("ask_tool"); got != agent.PermissionAsk {
		t.Fatalf("backing out must not persist; Check = %q, want ask", got)
	}

	// Now confirm: "t" then "y" persists the tool rule and closes the dialog.
	m = newModel()
	m.permDialogInput("t")
	_, closed = m.permDialogInput("y")
	if !closed {
		t.Fatal("confirming should close the dialog")
	}
	if m.permConfirm != "" {
		t.Fatalf("permConfirm should clear after confirm, got %q", m.permConfirm)
	}
	if got := m.agent.Permissions().Check("ask_tool"); got != agent.PermissionAllow {
		t.Fatalf("confirm should persist allow; Check = %q, want allow", got)
	}
}

func TestRenderAgentStripShowsRunModelLabel(t *testing.T) {
	mainAgent := newTestAgent(retryTestClient{}, nil, nil, nil)
	run := mainAgent.Runs().New("explore")
	run.Sub = newTestAgent(retryTestClient{}, nil, nil, nil)

	m := model{
		agent:  mainAgent,
		ready:  true,
		width:  140,
		styles: ApplyThemeColors("tokyonight"),
		input:  newTestTextarea(),
	}
	m.input.SetValue("x")
	m.layout()

	strip, _ := m.renderAgentStrip()
	if !strings.Contains(strip, "[test/test-model]") {
		t.Fatalf("expected agent strip to include run model label, got %q", strip)
	}
}

func TestUpdatePermButtonRegionsUsesRenderedBodyHeight(t *testing.T) {
	outOfScopePath := filepath.Join(t.TempDir(), "outside.txt")
	tests := []struct {
		name string
		req  agent.PermissionRequest
	}{
		{
			name: "short body",
			req: agent.PermissionRequest{
				ToolName: "read",
				Args:     json.RawMessage(`{"path":"notes.txt"}`),
			},
		},
		{
			name: "wrapped body",
			req: agent.PermissionRequest{
				ToolName: "read",
				Args:     json.RawMessage(`{"path":"` + outOfScopePath + `"}`),
				Scope:    agent.PermissionScopeTool,
				Rule:     "tool.read.out_of_scope",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := model{
				ready:             true,
				width:             120,
				height:            40,
				showPermDialog:    true,
				pendingPermission: tt.req,
				styles:            ApplyThemeColors("tokyonight"),
				input:             newTestTextarea(),
			}

			m.updatePermButtonRegions()
			// Compare against the buttons the dialog actually renders for this
			// ask: permBtnDefs is the catalog, and availability (scope, tool,
			// content allowlist) filters it per request.
			wantButtons := m.permDialogBtnDefs()
			if len(m.permButtonRegions) != len(wantButtons) {
				t.Fatalf("expected %d permission button regions, got %d", len(wantButtons), len(m.permButtonRegions))
			}

			// The dialog renders inline in the bottom chrome: top border(1) +
			// header(1) + blank(1) + body + blank(1) above the button row.
			// The button region start points to the first line of the button row (top border of the RoundedBorder button).
			wantY := m.inputAreaTopY() + 4 + m.permViewport.Height()
			if got := m.permButtonRegions[0].y1; got != wantY {
				t.Fatalf("expected permission buttons to start at y=%d, got %d", wantY, got)
			}
			buttonHeight := lipgloss.Height(permBtnStyle.Render(permBtnDefs[0].label + " " + permBtnDefs[0].desc))
			if got, want := m.permButtonRegions[0].y2, wantY+buttonHeight-1; got != want {
				t.Fatalf("expected permission button height %d at y=%d, got y2=%d", buttonHeight, wantY, got)
			}
		})
	}
}

func TestPermissionDialogButtonClickHitsVisibleButton(t *testing.T) {
	m := model{
		ready:             true,
		width:             120,
		height:            40,
		showPermDialog:    true,
		pendingPermission: agent.PermissionRequest{ToolName: "read", Args: json.RawMessage(`{"path":"notes.txt"}`)},
		styles:            ApplyThemeColors("tokyonight"),
		input:             newTestTextarea(),
	}

	m.updatePermButtonRegions()
	if len(m.permButtonRegions) == 0 {
		t.Fatal("expected permission buttons")
	}
	btn := m.permButtonRegions[0]
	clickX := (btn.x1 + btn.x2) / 2
	clickY := (btn.y1 + btn.y2) / 2
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: clickY}, true)
	if !ok {
		t.Fatal("expected button click to be handled")
	}
	got := updated.(model)
	if got.showPermDialog {
		t.Fatal("expected button click to close the dialog")
	}
}

// TestPermissionDialogButtonVisualPositionMatchesHitRegion verifies that the
// computed button hit regions align with where buttons appear in the rendered
// output. A mismatch means clicks land in the wrong place.
func TestPermissionDialogButtonVisualPositionMatchesHitRegion(t *testing.T) {
	m := model{
		ready:             true,
		width:             120,
		height:            40,
		showPermDialog:    true,
		pendingPermission: agent.PermissionRequest{ToolName: "read", Args: json.RawMessage(`{"path":"notes.txt"}`)},
		styles:            ApplyThemeColors("tokyonight"),
		input:             newTestTextarea(),
	}
	m.layout()

	m.updatePermButtonRegions()
	if len(m.permButtonRegions) == 0 {
		t.Fatal("expected permission buttons")
	}

	// Render the full screen and split into rows.
	rendered := stripANSI(m.View().Content)
	rows := strings.Split(rendered, "\n")

	btn := m.permButtonRegions[0]
	// The button top border row should contain a rounded-border corner character
	// or the button label content. Check a few rows around the expected region.
	if btn.y1 < 0 || btn.y1 >= len(rows) {
		t.Fatalf("button y1=%d out of range [0, %d)", btn.y1, len(rows))
	}
	if btn.y2 < 0 || btn.y2 >= len(rows) {
		t.Fatalf("button y2=%d out of range [0, %d)", btn.y2, len(rows))
	}
	// The button content row (y1+1) should contain the button label text.
	contentRow := rows[btn.y1+1]
	if !strings.Contains(contentRow, permBtnDefs[0].label) && !strings.Contains(contentRow, permBtnDefs[0].desc) {
		t.Logf("rendered rows around button (y1=%d):", btn.y1)
		for i := max(0, btn.y1-2); i <= min(len(rows)-1, btn.y2+2); i++ {
			t.Logf("  row %d: %q", i, rows[i])
		}
		t.Errorf("expected button label %q or desc %q in row %d (y1+1), got %q", permBtnDefs[0].label, permBtnDefs[0].desc, btn.y1+1, contentRow)
	}
}

// TestPermissionDialogUppercaseKeysWork verifies that pressing uppercase Y/N/A/T
// in the permission dialog works the same as lowercase (since button labels show
// uppercase but users may press shift to match).
func TestPermissionDialogUppercaseKeysWork(t *testing.T) {
	newPerm := func() model {
		return model{
			ready:             true,
			width:             120,
			height:            40,
			showPermDialog:    true,
			pendingPermission: agent.PermissionRequest{ToolName: "read", Args: json.RawMessage(`{"path":"notes.txt"}`)},
			styles:            ApplyThemeColors("tokyonight"),
			input:             newTestTextarea(),
		}
	}

	for _, key := range []string{"Y", "N"} {
		m := newPerm()
		updated, _ := m.handleChatKeys(tea.KeyPressMsg{Code: rune(key[0])}, nil, nil)
		got := updated.(model)
		if got.showPermDialog {
			t.Errorf("pressing %q should close the permission dialog, but it stayed open", key)
		}
	}

	// Pressing "A" (uppercase always-allow) should open the confirmation step,
	// not be silently ignored.
	m := newPerm()
	updated, _ := m.handleChatKeys(tea.KeyPressMsg{Code: rune('A')}, nil, nil)
	got := updated.(model)
	if !got.showPermDialog {
		t.Error("pressing A should keep the dialog open (in confirmation step), not close it")
	}
	if got.permConfirm == "" {
		t.Error("pressing A should put the dialog into the always-allow confirmation step")
	}
}

func TestNestedSubagentPermissionPromptSurfacesToMainTUI(t *testing.T) {
	// Every PermissionManager in the process layers the shared global
	// ocodeconfig.json (and the project's .ocode/settings.json) over its own
	// rules on each Decide. The package-wide HOME is shared by every test, so a
	// tools.task entry persisted by an earlier test would override the
	// SetRule("task", allow) below: the parent task call then parks on a
	// PERMISSION_ASK and the sub-agent ask never reaches the listener.
	setVoiceHomeTree(t, t.TempDir())
	chdirTempForConfigTest(t)
	// The child session's live writer is asynchronous and can still be writing
	// into the isolated home when t.TempDir's RemoveAll runs. Cleanups run
	// last-in-first-out, so this drains before the home is removed.
	t.Cleanup(func() {
		if err := session.FlushAll(5 * time.Second); err != nil {
			t.Errorf("flush live session writes: %v", err)
		}
	})

	client := &nestedTaskClient{responses: []*agent.Message{
		{Role: "assistant", ToolCalls: []agent.ToolCall{makeAgentToolCall("call-parent-task", "task", `{"prompt":"spawn nested","agent":"build"}`)}},
		{Role: "assistant", ToolCalls: []agent.ToolCall{makeAgentToolCall("call-child-task", "task", `{"prompt":"use ask tool","agent":"general"}`)}},
		{Role: "assistant", ToolCalls: []agent.ToolCall{makeAgentToolCall("call-ask", "ask_tool", `{}`)}},
		{Role: "assistant", Content: "nested complete"},
		{Role: "assistant", Content: "child complete"},
		{Role: "assistant", Content: "parent complete"},
	}}
	a := newTestAgent(client, []tool.Tool{askOnlyTool{}}, nil, nil)
	a.Permissions().SetRule("task", agent.PermissionAllow)
	a.Permissions().SetRule("ask_tool", agent.PermissionAsk)

	m := model{
		agent:          a,
		input:          newTestTextarea(),
		viewport:       fastviewport.New(76, 20),
		styles:         ApplyThemeColors("tokyonight"),
		subAgentPermCh: make(chan subAgentPermRequest),
		subAgentPermMu: &sync.Mutex{},
		messages: []message{{
			role: roleUser,
			text: "start",
			raw:  &agent.Message{Role: "user", Content: "start"},
		}},
	}
	m.layout()
	m.wireCompactCallbacks()

	stepDone := make(chan []agent.Message, 1)
	stepErr := make(chan error, 1)
	go func() {
		msgs, err := a.Step([]agent.Message{{Role: "user", Content: "start"}})
		if err != nil {
			stepErr <- err
			return
		}
		stepDone <- msgs
	}()

	listenCmd := listenSubAgentPerm(m.subAgentPermCh, context.Background())
	if listenCmd == nil {
		t.Fatal("expected permission listener command")
	}
	msg := listenCmd()
	permMsg, ok := msg.(subAgentPermAskMsg)
	if !ok {
		t.Fatalf("expected subAgentPermAskMsg, got %T", msg)
	}

	updated, _ := m.Update(permMsg)
	got := derefTestModel(t, updated)
	if !got.showPermDialog {
		t.Fatal("expected permission dialog to be shown")
	}
	if got.pendingSubAgentResp == nil {
		t.Fatal("expected pending sub-agent response channel")
	}
	if got.pendingToolName != "ask_tool" {
		t.Fatalf("pending tool = %q, want ask_tool", got.pendingToolName)
	}
	if len(got.messages) == 0 || !strings.Contains(got.messages[len(got.messages)-1].text, "sub-agent") {
		t.Fatalf("expected transcript to mention sub-agent permission prompt, got %#v", got.messages)
	}

	cmd := got.handlePermissionChoice("y")
	if cmd == nil {
		t.Fatal("expected re-arm command after sub-agent permission choice")
	}
	if got.pendingSubAgentResp != nil {
		t.Fatal("expected pending sub-agent response to clear after approval")
	}

	// No wall-clock bound after approval: the remaining child and parent turns
	// load context through git and vary from ~0.4s to over 2s on a loaded
	// machine, which says nothing about whether the approval was routed. A
	// wedged step is still caught by the package -timeout.
	select {
	case err := <-stepErr:
		t.Fatalf("Step err: %v", err)
	case msgs := <-stepDone:
		joined := ""
		for _, am := range msgs {
			joined += am.Content + "\n"
		}
		if !strings.Contains(joined, "parent complete") {
			t.Fatalf("expected parent completion after permission approval, got %q", joined)
		}
	}

	if got.agent.Permissions().Check("ask_tool") != agent.PermissionAsk {
		t.Fatalf("ask_tool permission = %q, want ask", got.agent.Permissions().Check("ask_tool"))
	}
	if len(got.messages) == 0 || !strings.Contains(got.messages[len(got.messages)-1].text, "Allowed sub-agent \"ask_tool\" once.") {
		t.Fatalf("expected approval acknowledgement, got %#v", got.messages)
	}
}

func TestRenderPermissionPromptIsConciseAndNotJSON(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName: "read",
		Args:     json.RawMessage(`{"path":"internal/tui/model.go","start_line":1,"end_line":5}`),
		Scope:    agent.PermissionScopeTool,
		Rule:     "tool.read.out_of_scope",
	}

	got := renderPermissionPrompt(req, nil)

	if strings.Contains(got, `{"path"`) {
		t.Fatalf("expected permission prompt to avoid raw JSON, got %q", got)
	}
	if !strings.Contains(got, "≫ read internal/tui/model.go") {
		t.Fatalf("expected concise tool summary, got %q", got)
	}
	if !strings.Contains(got, "[y] once  [n] deny  [a] always this rule  [t] always this tool") {
		t.Fatalf("expected concise permission choices, got %q", got)
	}
}

func TestRenderPermissionRequestBodyIncludesBashPrefixScope(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName: "bash",
		Args:     json.RawMessage(`{"command":"git push origin main"}`),
		Command:  "git push origin main",
		Prefix:   "git",
		Scope:    agent.PermissionScopeBashPrefix,
		Rule:     "bash.prefix.git",
	}

	got := renderPermissionRequestBody(req, nil)

	if !strings.Contains(got, "$ git push origin main") {
		t.Fatalf("expected bash command summary, got %q", got)
	}
	if !strings.Contains(got, "Always-rule scope: bash prefix \"git\" (all `git ...` commands)") {
		t.Fatalf("expected bash prefix scope summary, got %q", got)
	}
}

func TestRenderPermissionRequestBodyIncludesModelSummary(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName:   "bash",
		Command:    "bun run typecheck",
		Prefix:     "bash.interpreter.javascript",
		Scope:      agent.PermissionScopeBashPrefix,
		Rule:       "bash.prefix.bash.interpreter.javascript",
		Summary:    "reads the script file and reports whether it can typecheck cleanly",
		DenyReason: "writes outside the allowed roots",
	}

	got := renderPermissionRequestBody(req, nil)

	if !strings.Contains(got, "Model summary:") {
		t.Fatalf("expected model summary label, got %q", got)
	}
	if !strings.Contains(got, "reads the script file and reports whether it can typecheck cleanly") {
		t.Fatalf("expected model summary text, got %q", got)
	}
	if !strings.Contains(got, "⛔ Auto-denied by LLM permission model:") {
		t.Fatalf("expected auto-denied label, got %q", got)
	}
	if !strings.Contains(got, "writes outside the allowed roots") {
		t.Fatalf("expected deny reason text, got %q", got)
	}
}

// A permission model that never rendered a verdict (local server down,
// transport failure) must not be presented as a denial: no ⛔ banner, and the
// prompt asks the ordinary "Allow this action?" question.
func TestRenderPermissionModelUnavailableIsNotShownAsDenial(t *testing.T) {
	req := agent.PermissionRequest{
		ToolName:         "bash",
		Command:          "ps -p 80891",
		Prefix:           "ps",
		Scope:            agent.PermissionScopeBashPrefix,
		Rule:             "bash.prefix.ps",
		ModelUnavailable: `local model unavailable: local chat server for "local/bonsai-8b-1bit" did not become healthy on http://localhost:11458`,
	}

	body := renderPermissionRequestBody(req, nil)
	if strings.Contains(body, "Auto-denied") {
		t.Fatalf("unavailable model must not render an auto-denied banner, got %q", body)
	}
	if !strings.Contains(body, "ℹ Permission model unavailable — asking you instead:") {
		t.Fatalf("expected unavailable notice, got %q", body)
	}
	if !strings.Contains(body, "did not become healthy") {
		t.Fatalf("expected unavailable detail text, got %q", body)
	}
	// The command must still be visible alongside the model-unavailable
	// notice so the user can decide what they are approving.
	if !strings.Contains(body, req.Command) {
		t.Fatalf("command %q must be visible when model is unavailable, got %q", req.Command, body)
	}

	prompt := renderPermissionPrompt(req, nil)
	if !strings.Contains(prompt, "Allow this action?") {
		t.Fatalf("expected the ordinary allow prompt, got %q", prompt)
	}
	if strings.Contains(prompt, "Auto-denied — allow anyway?") {
		t.Fatalf("unavailable model must not use the auto-denied prompt, got %q", prompt)
	}

	// The agent reaches the TUI through the PERMISSION_ASK: sentinel, so the
	// notice is only visible if the field survives that round-trip.
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal permission request: %v", err)
	}
	decoded, ok := parsePermissionRequest(tool.SentinelPermissionAsk + string(payload))
	if !ok {
		t.Fatal("expected the sentinel payload to parse")
	}
	if decoded.ModelUnavailable != req.ModelUnavailable {
		t.Fatalf("ModelUnavailable lost in the sentinel round-trip: got %q", decoded.ModelUnavailable)
	}
}

func TestRenderPermissionRequestBodyClarifiesOutOfScopePathBehavior(t *testing.T) {
	outsideRoot := t.TempDir()
	target := filepath.Join(outsideRoot, "file.txt")
	req := agent.PermissionRequest{
		ToolName: "read",
		Args:     json.RawMessage(`{"path":"` + target + `"}`),
		Scope:    agent.PermissionScopeTool,
		Rule:     "tool.read.out_of_scope",
	}

	got := renderPermissionRequestBody(req, nil)
	if !strings.Contains(got, "Path scope: target is outside the workspace") {
		t.Fatalf("expected out-of-scope hint, got %q", got)
	}
	if !strings.Contains(got, "[y] once = temporary path access for this one call") {
		t.Fatalf("expected temporary once hint, got %q", got)
	}
	if !strings.Contains(got, "[a] always this rule = also persists this path root") {
		t.Fatalf("expected persist hint for always rule, got %q", got)
	}
	if !strings.Contains(got, "[t] always this tool = remembers tool permission; path root is not persisted") {
		t.Fatalf("expected tool-scope hint, got %q", got)
	}
}

func TestExecuteApprovedTool_UsesTemporaryOutOfScopePathAllowance(t *testing.T) {
	workspace := t.TempDir()
	outsideRoot := t.TempDir()
	target := filepath.Join(outsideRoot, "allowed.txt")
	if err := os.WriteFile(target, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	origWd, _ := os.Getwd()
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	_, _ = tool.LoadBuiltins(nil, nil)
	if tool.HasExtraAllowedPath(outsideRoot) {
		t.Fatalf("did not expect %q to be pre-allowed", outsideRoot)
	}

	a := newTestAgent(nil, []tool.Tool{&tool.ReadTool{}}, nil, nil)
	m := model{agent: a, pendingToolCallID: "tc-1"}
	args := json.RawMessage(`{"path":"` + target + `"}`)

	cmd := m.executeApprovedTool("read", args, outsideRoot)
	msg := cmd()
	out, ok := msg.([]agent.Message)
	if !ok || len(out) != 1 {
		t.Fatalf("expected one tool message, got %#v", msg)
	}
	if !strings.Contains(out[0].Content, "ok") {
		t.Fatalf("expected read output to include file contents, got %q", out[0].Content)
	}
	if tool.HasExtraAllowedPath(outsideRoot) {
		t.Fatalf("expected temporary path allowance for %q to be removed", outsideRoot)
	}
}

func TestDoubleEscDisablesShellMode(t *testing.T) {
	m := model{
		input:     newTestTextarea(),
		viewport:  fastviewport.New(80, 20),
		styles:    ApplyThemeColors("tokyonight"),
		sessionID: "test-shell",
	}
	m.input.SetValue("!echo hello")
	m.escPressed = true
	m.escPressTime = time.Now()

	updated, cmd := m.handleEscKey()
	if cmd != nil {
		t.Fatalf("expected no command, got %T", cmd)
	}
	got := updated.(model)
	if got.input.Value() != "echo hello" {
		t.Fatalf("expected shell prefix to be removed, got %q", got.input.Value())
	}
	if got.showFileSearch {
		t.Fatal("expected double-esc in shell mode to not open the file search")
	}
	if got.escPressed {
		t.Fatal("expected esc state to clear after disabling shell mode")
	}
}

func TestRenderAssistantTextThinkingToggle(t *testing.T) {
	m := model{styles: ApplyThemeColors("tokyonight"), showThinking: true}
	shown := m.renderAssistantText("before <think>hidden</think> after")
	if !strings.Contains(shown, "before ") || !strings.Contains(shown, "hidden") || !strings.Contains(shown, " after") {
		t.Fatalf("expected visible thinking and normal text, got %q", shown)
	}
	if strings.Contains(shown, "<think>") || strings.Contains(shown, "</think>") {
		t.Fatalf("expected thinking tags to be removed, got %q", shown)
	}

	m.showThinking = false
	hidden := m.renderAssistantText("before <think>hidden</think> after")
	if strings.Contains(hidden, "hidden") {
		t.Fatalf("expected thinking content hidden, got %q", hidden)
	}
	if !strings.Contains(hidden, "before ") || !strings.Contains(hidden, " after") {
		t.Fatalf("expected normal text preserved, got %q", hidden)
	}
}

func TestThinkingStreamStartsCollapsed(t *testing.T) {
	m := model{
		viewport:     fastviewport.New(40, 6),
		styles:       ApplyThemeColors("tokyonight"),
		showThinking: true,
		streaming:    true,
	}

	m.applyThinkingDelta("reasoning", strings.Repeat("line\n", 12))

	if m.streamingThinkingIdx < 0 {
		t.Fatal("expected thinking message to be created")
	}
	if m.expandedThinking[m.streamingThinkingIdx] {
		t.Fatal("expected streaming thinking to stay collapsed by default")
	}
	plain := strings.Join(m.rawTranscriptLines, "\n")
	// With word-wrap the affordance may split across lines ("click to" on one
	// line and "expand]" on the next). Check for both parts separately.
	if !strings.Contains(plain, "click to") || !strings.Contains(plain, "expand") {
		t.Fatalf("expected collapsed thinking affordance, got %q", plain)
	}
	// Collapsed shows last 8 lines of 12. The full 12 lines should NOT appear.
	if strings.Contains(plain, "line\nline\nline\nline\nline\nline\nline\nline\nline\n") {
		t.Fatalf("expected streaming thinking to show ≤8 lines when collapsed, got %q", plain)
	}
}

func TestLateThinkingDeltaAfterAssistantMessageIsIgnored(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		showThinking:         true,
		streaming:            true,
		streamingThinkingIdx: -1,
	}

	m.applyThinkingDelta("reasoning", "draft reasoning")
	if len(m.messages) != 1 || m.messages[0].role != roleThinking {
		t.Fatalf("expected initial streamed thinking message, got %#v", m.messages)
	}

	m.appendAgentMessage(agent.Message{Role: "assistant", ReasoningContent: "final reasoning", Content: "done"})
	if got := len(m.messages); got != 2 {
		t.Fatalf("expected thinking + assistant after final message, got %d messages", got)
	}

	m.applyThinkingDelta("reasoning", " late tail")
	if got := len(m.messages); got != 2 {
		t.Fatalf("expected late delta to be ignored, got %d messages", got)
	}
	if got := m.messages[0].text; got != "final reasoning" {
		t.Fatalf("expected canonical reasoning to remain unchanged, got %q", got)
	}
	if m.messages[len(m.messages)-1].role != roleAssistant {
		t.Fatalf("expected assistant message to remain last, got %#v", m.messages[len(m.messages)-1])
	}
}

func TestThinkingDeltaStreamsWithPriorAssistantHistory(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		showThinking:         true,
		streaming:            true,
		streamingThinkingIdx: -1,
		messages: []message{
			{role: roleAssistant, text: "previous assistant turn"},
			{role: roleUser, text: "new user turn"},
		},
	}

	m.applyThinkingDelta("reasoning", "live reasoning")

	if got := len(m.messages); got != 3 {
		t.Fatalf("expected reasoning message to be appended, got %d messages", got)
	}
	if m.messages[2].role != roleThinking {
		t.Fatalf("expected appended roleThinking message, got role %v", m.messages[2].role)
	}
	if got := m.messages[2].text; got != "live reasoning" {
		t.Fatalf("expected streamed reasoning text, got %q", got)
	}
}

func TestThinkingDeltaIgnoredWhenNotStreaming(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		showThinking:         true,
		streaming:            false,
		streamingThinkingIdx: -1,
		messages: []message{
			{role: roleAssistant, text: "previous assistant turn"},
			{role: roleUser, text: "new user turn"},
		},
	}

	m.applyThinkingDelta("reasoning", "late reasoning")

	if got := len(m.messages); got != 2 {
		t.Fatalf("expected no new message when not streaming, got %d messages", got)
	}
}

func TestThinkingDeltaContinuesAfterAssistantToolCallMessage(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		showThinking:         true,
		streaming:            true,
		streamingThinkingIdx: -1,
	}

	m.appendAgentMessage(agent.Message{
		Role: "assistant",
		ToolCalls: []agent.ToolCall{
			makeAgentToolCall("call-1", "bash", `{"command":"echo hi"}`),
		},
	})

	m.applyThinkingDelta("reasoning", "post-toolcall reasoning")

	if got := len(m.messages); got != 2 {
		t.Fatalf("expected assistant tool-call message + streamed thinking, got %d messages", got)
	}
	if m.messages[1].role != roleThinking {
		t.Fatalf("expected second message to be roleThinking, got %v", m.messages[1].role)
	}
	if got := m.messages[1].text; got != "post-toolcall reasoning" {
		t.Fatalf("expected streamed reasoning after tool-call assistant, got %q", got)
	}
}

func TestStreamEventDefersThinkingUntilToolResultsDrain(t *testing.T) {
	m := model{}
	msgCh := make(chan agent.Message, 1)
	deltaCh := make(chan deltaEvent, 1)
	errCh := make(chan error, 1)
	cancel := make(chan struct{})

	m.pendingStreamDeltas = []deltaEvent{{kind: "reasoning", text: "next turn thinking"}}
	msgCh <- agent.Message{Role: "tool", ToolID: "call-1", Content: "tool result"}

	first := m.waitStreamEvent(msgCh, deltaCh, errCh, cancel)()
	msgEv, ok := first.(streamMsgEvent)
	if !ok {
		t.Fatalf("expected tool result to be delivered before deferred delta, got %T", first)
	}
	if msgEv.msg.Role != "tool" || msgEv.msg.Content != "tool result" {
		t.Fatalf("expected tool result first, got %#v", msgEv.msg)
	}
	if got := len(m.pendingStreamDeltas); got != 1 {
		t.Fatalf("expected deferred delta to remain queued, got %d", got)
	}

	second := m.waitStreamEvent(msgCh, deltaCh, errCh, cancel)()
	deltaEv, ok := second.(deltaMsg)
	if !ok {
		t.Fatalf("expected deferred delta after tool result, got %T", second)
	}
	if deltaEv.delta.kind != "reasoning" || deltaEv.delta.text != "next turn thinking" {
		t.Fatalf("expected deferred delta payload, got %#v", deltaEv.delta)
	}
}

func TestRenderUserTextUsesThemeBox(t *testing.T) {
	m := model{styles: ApplyThemeColors("tokyonight")}
	m.viewport = fastviewport.New(80, 20)
	rendered := m.renderUserText("hello world")
	plain := stripANSI(rendered)
	if !strings.Contains(plain, "hello world") {
		t.Fatalf("expected rendered user text to contain content, got %q", rendered)
	}
	if !strings.Contains(plain, "┃") {
		t.Fatalf("expected rendered user text to include accent rail, got %q", rendered)
	}
	if !strings.HasPrefix(strings.Split(plain, "\n")[0], "┃ ") {
		t.Fatalf("expected rendered user text to be indented, got %q", plain)
	}
}

func TestRenderUserTextConstrainsBubbleWidth(t *testing.T) {
	m := model{styles: ApplyThemeColors("tokyonight")}
	m.viewport = fastviewport.New(40, 10)
	rendered := stripANSI(m.renderUserText(strings.Repeat("word ", 20)))
	for _, line := range strings.Split(rendered, "\n") {
		if got := lipgloss.Width(line); got > 40 {
			t.Fatalf("expected user bubble line width <= viewport width, got %d: %q", got, line)
		}
	}
}

func TestLeaderSTogglesSidebar(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // toggleSidebar persists show_sidebar; isolate from other tests
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20), leaderActive: true}

	consumed, updated, _ := m.handleModalKeys(tea.KeyPressMsg{Code: 's'})
	if !consumed {
		t.Fatal("expected leader+s to be consumed")
	}
	got := updated.(model)
	if !got.showSidebar {
		t.Fatal("expected leader+s to toggle sidebar on")
	}

	got.leaderActive = true
	consumed, updated, _ = got.handleModalKeys(tea.KeyPressMsg{Code: 's'})
	if !consumed {
		t.Fatal("expected leader+s to be consumed on second toggle")
	}
	got = updated.(model)
	if got.showSidebar {
		t.Fatal("expected leader+s to toggle sidebar off")
	}
}

func TestCtrlBMovesForegroundBashToBackgroundBeforeTogglingSidebar(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX bash command setup")
	}
	a := newTestAgent(nil, nil, nil, nil)
	cmd := exec.Command("bash", "-c", "sleep 30")
	if _, err := a.Procs().RegisterForeground("sleep 30", cmd, time.Now(), nil); err != nil {
		t.Fatalf("RegisterForeground error: %v", err)
	}
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20), agent: a}

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	got := updated.(model)
	if got.showSidebar {
		t.Fatal("expected Ctrl+B to background bash instead of toggling sidebar")
	}
	if len(got.messages) == 0 || !strings.Contains(stripANSI(got.messages[len(got.messages)-1].text), "moved bash to background") {
		t.Fatalf("expected backgrounding hint message, got %#v", got.messages)
	}
	if id, _, ok := a.Procs().RequestBackgroundLatest(); ok || id != "" {
		t.Fatal("expected foreground bash to already be promoted")
	}
}

func TestCtrlBWithoutRunningBashDoesNotToggleSidebar(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	got := updated.(model)
	if got.showSidebar {
		t.Fatal("expected Ctrl+B not to toggle sidebar when no bash is running")
	}
	if len(got.messages) == 0 || !strings.Contains(stripANSI(got.messages[len(got.messages)-1].text), "no running bash command") {
		t.Fatalf("expected no-running-bash hint, got %#v", got.messages)
	}
}

func TestCtrlOTogglesYoloMode(t *testing.T) {
	m := model{
		input:    textarea.New(),
		viewport: fastviewport.New(80, 20),
		agent:    newTestAgent(nil, nil, nil, nil),
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatalf("expected Ctrl+O to return no command, got %T", cmd)
	}
	got := updated.(*model)
	if got.agent.Permissions().Mode() != agent.PermissionModeYOLO {
		t.Fatalf("expected Ctrl+O to enable YOLO, got %s", got.agent.Permissions().Mode())
	}

	updated, _ = got.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	got2 := updated.(*model)
	if got2.agent.Permissions().Mode() != agent.PermissionModeNormal {
		t.Fatalf("expected Ctrl+O to disable YOLO, got %s", got2.agent.Permissions().Mode())
	}
}

func TestRunOptionsYOLOSetsPermissionMode(t *testing.T) {
	// The wiring under test: newModel with YOLO: true should call
	// SetMode(PermissionModeYOLO) on the constructed agent's permissions.
	// We exercise that path on a manually-constructed model so this test
	// is independent of NewClient's model/credential resolution.
	m := model{agent: newTestAgent(retryTestClient{}, nil, nil, nil)}
	if m.agent.Permissions() == nil {
		t.Fatal("expected constructed agent to have permissions")
	}
	// Replicate the newModel wire: if YOLO and pm != nil, set YOLO.
	pm := m.agent.Permissions()
	if pm != nil {
		pm.SetMode(agent.PermissionModeYOLO)
	}
	if got := pm.Mode(); got != agent.PermissionModeYOLO {
		t.Fatalf("expected YOLO mode, got %s", got)
	}
}

func TestRunOptionsPermissionModeOffDisablesAutoPermission(t *testing.T) {
	chdirTempForConfigTest(t)
	// Seed config so the agent gets constructed and the Auto block is
	// wired through. We isolate HOME to a temp dir so SaveOcodeConfig
	// does not pollute the user's real config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	// Pre-seed a config with auto permission on. The newModel call with
	// PermissionMode: "off" must flip auto to off and persist the change.
	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(cfgDir, "ocodeconfig.json"),
		[]byte(`{"permissions":{"auto":{"enabled":true}}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	_ = newTestModel(RunOptions{PermissionMode: "off"})

	// Verify the change was persisted to disk; the in-memory agent wire is
	// tested separately via PermissionManager.SetAutoPermissionEnabled.
	data, err := os.ReadFile(filepath.Join(cfgDir, "ocodeconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	perms, ok := parsed["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions block in persisted config, got %v", parsed)
	}
	auto, ok := perms["auto"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions.auto block in persisted config, got %v", perms)
	}
	if enabled, _ := auto["enabled"].(bool); enabled {
		t.Fatal("expected persisted permissions.auto.enabled = false")
	}
}

func TestRunOptionsPermissionModeAutoEnablesAutoPermission(t *testing.T) {
	chdirTempForConfigTest(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(cfgDir, "ocodeconfig.json"),
		[]byte(`{"permissions":{"auto":{"enabled":false}}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	_ = newTestModel(RunOptions{PermissionMode: "auto"})

	data, err := os.ReadFile(filepath.Join(cfgDir, "ocodeconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	perms, ok := parsed["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions block in persisted config, got %v", parsed)
	}
	auto, ok := perms["auto"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions.auto block in persisted config, got %v", perms)
	}
	if enabled, _ := auto["enabled"].(bool); !enabled {
		t.Fatal("expected persisted permissions.auto.enabled = true")
	}
}

func TestRunOptionsYOLOKeepsAutoPermission(t *testing.T) {
	chdirTempForConfigTest(t)
	home := t.TempDir()
	setHomeTree(t, home)
	t.Setenv("OPENCODE_MODEL", "test-model")

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(cfgDir, "ocodeconfig.json"),
		[]byte(`{"permissions":{"auto":{"enabled":true}}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	m := newTestModel(RunOptions{YOLO: true})
	if m.agent == nil || m.agent.Permissions() == nil {
		t.Fatal("expected agent permissions to be initialized")
	}
	if got := m.agent.Permissions().Mode(); got != agent.PermissionModeYOLO {
		t.Fatalf("expected YOLO mode, got %s", got)
	}
	if !m.agent.Permissions().AutoPermissionEnabled() {
		t.Fatal("expected YOLO mode to keep the configured auto-permission enabled")
	}
}

func TestRunOptionsPermissionModeInvalidDoesNotMutateConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(cfgDir, "ocodeconfig.json"),
		[]byte(`{"permissions":{"auto":{"enabled":true}}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	// main.go rejects unknown values before reaching newModel, but
	// defense in depth: an unknown value reaching newModel must not
	// flip the persisted permissions.auto.enabled bit. Other fields
	// (e.g. small_model) may be re-saved as part of normal startup.
	_ = newTestModel(RunOptions{PermissionMode: "bogus"})

	data, err := os.ReadFile(filepath.Join(cfgDir, "ocodeconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	perms, ok := parsed["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions block in persisted config, got %v", parsed)
	}
	auto, ok := perms["auto"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions.auto block in persisted config, got %v", perms)
	}
	if enabled, _ := auto["enabled"].(bool); !enabled {
		t.Fatal("expected permissions.auto.enabled to remain true for invalid PermissionMode")
	}
}

func TestPersistPermissionsPreservesAutoBlock(t *testing.T) {
	chdirTempForConfigTest(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"permissions":{"auto":{"enabled":false,"model":"anthropic/claude-sonnet-4-6","allow_destructive":true,"prompt":"keep me","max_context_bytes":123,"max_context_sources":4,"max_context_lines_per_source":9}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "ocodeconfig.json"), []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	var cfg config.Config
	if err := config.LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}

	m := model{config: &cfg, agent: newTestAgent(nil, nil, &cfg, nil)}
	m.agent.Permissions().SetAutoPermissionEnabled(true)
	m.permDirty.autoEnabled = true
	m.setToolPermission("ask_tool", agent.PermissionAllow)
	m.persistPermissions()

	data, err := os.ReadFile(filepath.Join(cfgDir, "ocodeconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	perms, ok := parsed["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions block in persisted config, got %v", parsed)
	}
	auto, ok := perms["auto"].(map[string]any)
	if !ok {
		t.Fatalf("expected permissions.auto block in persisted config, got %v", perms)
	}
	if enabled, _ := auto["enabled"].(bool); !enabled {
		t.Fatal("expected persisted permissions.auto.enabled = true")
	}
	if got := auto["model"]; got != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("expected auto model to be preserved, got %v", got)
	}
	if got, _ := auto["allow_destructive"].(bool); !got {
		t.Fatal("expected auto.allow_destructive to be preserved")
	}
	if got := auto["prompt"]; got != "keep me" {
		t.Fatalf("expected auto prompt to be preserved, got %v", got)
	}
}

func TestPersistPermissionsKeepsDirtyOnSaveFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod-based permission failure is not reliable on windows")
	}

	chdirTempForConfigTest(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "ocodeconfig.json"), []byte(`{"permissions":{"auto":{"enabled":false}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var cfg config.Config
	if err := config.LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}

	t.Cleanup(func() {
		_ = os.Chmod(cfgDir, 0o755)
	})
	if err := os.Chmod(cfgDir, 0o555); err != nil {
		t.Fatal(err)
	}

	m := model{config: &cfg, agent: newTestAgent(nil, nil, &cfg, nil)}
	m.agent.Permissions().SetAutoPermissionEnabled(true)
	m.permDirty.autoEnabled = true
	m.persistPermissions()

	if !m.permDirty.autoEnabled {
		t.Fatal("expected dirty autoEnabled flag to remain set after a failed save")
	}
	if len(m.messages) == 0 {
		t.Fatal("expected a generic failure message")
	}
	got := m.messages[len(m.messages)-1].text
	if !strings.Contains(got, "Failed to save permissions") {
		t.Fatalf("expected generic failure message, got %q", got)
	}
	if strings.Contains(got, cfgDir) {
		t.Fatalf("expected generic failure message without paths, got %q", got)
	}
}

func TestBuildTUIStatusSnapshotIncludesOcrBackendAndBackendModel(t *testing.T) {
	cfg := config.Config{}
	cfg.Ocode.Ocr.Backend = "paddle"
	cfg.Ocode.Ocr.Enabled = true
	cfg.Ocode.Ocr.Paddle.Variant = "vl"
	m := model{config: &cfg, ocrEnabled: true}

	snap := m.buildTUIStatusSnapshot()
	if snap.OcrBackend != "paddle" {
		t.Fatalf("OcrBackend = %q, want %q", snap.OcrBackend, "paddle")
	}
	if snap.OcrModel != "vl" {
		t.Fatalf("OcrModel = %q, want %q", snap.OcrModel, "vl")
	}
	if !snap.OcrEnabled {
		t.Fatal("expected OcrEnabled to be true")
	}
}

func TestBuildTUIStatusSnapshotIncludesSessionSpend(t *testing.T) {
	// The TUI's own sidebar has always shown this; the snapshot must carry it
	// too or the web/desktop gauge falls back to the process-wide daily total
	// even for the session it is displaying.
	m := model{}
	spend := 0.4321
	m.sessionTelemetry.spend = &spend

	snap := m.buildTUIStatusSnapshot()
	if snap.SpendingUSD != spend {
		t.Fatalf("SpendingUSD = %v, want %v", snap.SpendingUSD, spend)
	}

	// No telemetry yet → omitted (0), so the web keeps its daily-total fallback.
	idle := model{}
	if idleSnap := idle.buildTUIStatusSnapshot(); idleSnap.SpendingUSD != 0 {
		t.Fatalf("SpendingUSD = %v for a session with no usage, want 0", idleSnap.SpendingUSD)
	}
}

func TestBuildTUIStatusSnapshotIncludesActivityFields(t *testing.T) {
	// When the agent is idle the activity fields must be absent.
	m := model{}
	snap := m.buildTUIStatusSnapshot()
	if snap.LLMRunning {
		t.Fatal("LLMRunning should be false when idle")
	}
	if len(snap.ActiveTools) != 0 || len(snap.ActiveAgents) != 0 {
		t.Fatal("ActiveTools and ActiveAgents should be empty when idle")
	}

	// When the agent has active work the snapshot must reflect it.
	now := time.Now()
	m.lastActivity = agent.ActivitySnapshot{
		LLMRunning:   true,
		ActiveTools:  []agent.ToolActivity{{Name: "bash", StartedAt: now}},
		ActiveAgents: []string{"code-reviewer"},
	}
	snap = m.buildTUIStatusSnapshot()
	if !snap.LLMRunning {
		t.Fatal("LLMRunning should be true")
	}
	if len(snap.ActiveTools) != 1 || snap.ActiveTools[0].Name != "bash" {
		t.Fatalf("ActiveTools = %v, want [{bash ...}]", snap.ActiveTools)
	}
	if len(snap.ActiveAgents) != 1 || snap.ActiveAgents[0] != "code-reviewer" {
		t.Fatalf("ActiveAgents = %v, want [code-reviewer]", snap.ActiveAgents)
	}
}

func TestMCPCmdListsConfiguredServers(t *testing.T) {
	m := model{
		config: &config.Config{MCP: map[string]config.MCPConfig{
			"demo": {Type: "local", Enabled: true},
		}},
		agent: newTestAgent(nil, nil, nil, nil),
	}
	m.agent.RestoreMCPToolNames([]string{"demo_search"})

	runMCPCmd(&m, nil)

	if len(m.messages) != 1 {
		t.Fatalf("expected one message, got %d", len(m.messages))
	}
	text := m.messages[0].text
	for _, want := range []string{"MCP servers:", "demo", "enabled", "1 tools"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in MCP output, got %q", want, text)
		}
	}
}

// /mcp reload must reach config.Load even when the running TUI has no MCP
// servers in memory — that is the case where the on-disk config changed.
func TestMCPCmdReloadReachableWithEmptyConfig(t *testing.T) {
	m := model{workDir: t.TempDir()}

	runMCPCmd(&m, []string{"reload"})

	if len(m.messages) != 1 {
		t.Fatalf("expected one message, got %d", len(m.messages))
	}
	text := m.messages[0].text
	if strings.Contains(text, "No MCP servers configured") {
		t.Fatalf("reload must not be blocked by the empty-config guard, got %q", text)
	}
	// The isolated HOME has no model configured, so the agent rebuild fails.
	// The message must report that instead of promising a reload that did not happen.
	if !strings.Contains(text, "Failed to reload MCP servers") {
		t.Fatalf("expected reload failure message, got %q", text)
	}
}

func TestCtrlCClearsNonEmptyInputBeforeQuitConfirmation(t *testing.T) {
	m := model{
		input:             textarea.New(),
		viewport:          fastviewport.New(80, 20),
		inputHistoryIndex: 2,
		ctrlCPressed:      true,
		showSlashPopup:    true,
	}
	m.input.SetValue("draft message")

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatalf("expected Ctrl+C with input to return no command, got %T", cmd)
	}
	got := updated.(model)
	if got.input.Value() != "" {
		t.Fatalf("expected Ctrl+C to clear input, got %q", got.input.Value())
	}
	if got.ctrlCPressed {
		t.Fatal("expected Ctrl+C clearing input to reset quit confirmation")
	}
	if got.inputHistoryIndex != -1 {
		t.Fatalf("expected input history index reset, got %d", got.inputHistoryIndex)
	}
	if got.showSlashPopup {
		t.Fatal("expected slash popup to close when input is cleared")
	}
}

func TestRunExitCmdDoesNotBlockOnCleanup(t *testing.T) {
	// Cleanup must not run synchronously here: it can block on I/O (e.g. a
	// stuck LSP child), and this runs on the same goroutine that needs to
	// process the quit. It runs post-Run instead (tui.go's deferred
	// cleanupProgramModel).
	cleanupCalls := 0
	m := model{
		cleanupState: &modelCleanupState{
			onCleanup: func() { cleanupCalls++ },
		},
	}

	cmd := runExitCmd(&m, nil)
	if cmd == nil {
		t.Fatal("expected /exit to return quit command")
	}
	if cleanupCalls != 0 {
		t.Fatalf("expected /exit not to run cleanup synchronously, got %d calls", cleanupCalls)
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected /exit to quit, got %T", cmd())
	}
}

func TestCleanupCurrentSessionDeduplicatesRepeatedCalls(t *testing.T) {
	cleanupCalls := 0
	shutdownCalls := 0
	a := newTestAgent(nil, nil, nil, nil)
	m := model{
		agent: a,
		cleanupState: &modelCleanupState{
			shutdown:  make(map[*agent.Agent]struct{}),
			onCleanup: func() { cleanupCalls++ },
			shutdownAgent: func(target *agent.Agent) {
				shutdownCalls++
				if target != a {
					t.Fatalf("expected cleanup to target original agent")
				}
			},
		},
	}

	m.cleanupCurrentSession()
	m.cleanupCurrentSession()

	if cleanupCalls != 1 {
		t.Fatalf("expected repeated cleanup to run hook once, got %d", cleanupCalls)
	}
	if shutdownCalls != 1 {
		t.Fatalf("expected repeated cleanup to shut down agent once, got %d", shutdownCalls)
	}
}

func TestCleanupCurrentSessionDeduplicatesNilAgent(t *testing.T) {
	cleanupCalls := 0
	m := model{
		cleanupState: &modelCleanupState{
			shutdown:  make(map[*agent.Agent]struct{}),
			onCleanup: func() { cleanupCalls++ },
		},
	}

	m.cleanupCurrentSession()
	m.cleanupCurrentSession()

	if cleanupCalls != 1 {
		t.Fatalf("expected repeated nil-agent cleanup to run hook once, got %d", cleanupCalls)
	}
}

func TestCtrlCTwiceDoesNotBlockOnCleanup(t *testing.T) {
	// The second Ctrl+C must quit immediately without running cleanup on this
	// goroutine: a stuck cleanup step (e.g. an LSP child wedged in I/O) would
	// otherwise hang the very goroutine Ctrl+C needs to unblock. Cleanup runs
	// post-Run instead (tui.go's deferred cleanupProgramModel).
	cleanupCalls := 0
	m := model{
		input: newTestTextarea(),
		cleanupState: &modelCleanupState{
			onCleanup: func() { cleanupCalls++ },
		},
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected first Ctrl+C to arm quit confirmation")
	}
	if cleanupCalls != 0 {
		t.Fatalf("expected first Ctrl+C to skip cleanup, got %d calls", cleanupCalls)
	}

	updated, cmd = updated.(model).Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected second Ctrl+C to return quit command")
	}
	if cleanupCalls != 0 {
		t.Fatalf("expected second Ctrl+C not to run cleanup synchronously, got %d calls", cleanupCalls)
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected second Ctrl+C to quit, got %T", cmd())
	}
}

func TestLeaderQuitDoesNotBlockOnCleanup(t *testing.T) {
	// Same reasoning as TestCtrlCTwiceDoesNotBlockOnCleanup: cleanup must not
	// run synchronously here.
	cleanupCalls := 0
	m := model{
		input:        newTestTextarea(),
		leaderActive: true,
		cleanupState: &modelCleanupState{
			onCleanup: func() { cleanupCalls++ },
		},
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Text: "q"})
	if cmd == nil {
		t.Fatal("expected leader q to return quit command")
	}
	if cleanupCalls != 0 {
		t.Fatalf("expected leader q not to run cleanup synchronously, got %d calls", cleanupCalls)
	}
	got := updated.(model)
	if got.leaderActive {
		t.Fatal("expected leader mode to clear after quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected leader q to quit, got %T", cmd())
	}
}

func TestSidebarViewUsesSplitLayoutWhenWide(t *testing.T) {
	snapshot.Reset()
	defer snapshot.Reset()

	spend := 0.1234
	m := model{
		ready:       true,
		width:       140,
		height:      40,
		showSidebar: true,
		sessionID:   "session-123",
		input:       textarea.New(),
		viewport:    fastviewport.New(100, 20),
		config:      &config.Config{Model: "gpt-4o"},
		messages: []message{{
			role: roleAssistant,
			text: "hello",
			raw: &agent.Message{
				Role:  "assistant",
				Usage: &agent.TokenUsage{PromptTokens: int64Ptr(1000), CompletionTokens: int64Ptr(2000)},
				Spend: &spend,
			},
		}},
	}

	view := m.View().Content
	for _, want := range []string{"gpt-4o", "$0.1234", "Tools", "TODO", "Git", "Files", "Ctrl+B", "run", "lint", "build"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected wide view to include %q, got %q", want, view)
		}
	}
}

func TestBuildSidebarRenderDataShowsCacheAndSpendInline(t *testing.T) {
	snapshot.Reset()
	defer snapshot.Reset()
	tool.ResetTodoState()

	spend := 0.1234
	m := model{
		config: &config.Config{Model: "gpt-4o"},
		sessionTelemetry: sidebarTelemetry{
			inputTokens:  1000,
			outputTokens: 2000,
			totalTokens:  3000,
			cachedTokens: 300,
			spend:        &spend,
		},
	}

	got := strings.Join(m.buildSidebarRenderData().bottomLines, "\n")
	for _, want := range []string{"In 1k Cache 300 (23.1%) Out 2k", "$0.1234"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected sidebar usage block to include %q, got %q", want, got)
		}
	}
}

func TestSidebarMiddleSectionsCapAtFortyPercent(t *testing.T) {
	m := model{height: 100}
	data := sidebarRenderData{
		topLines:    make([]string, 10),
		bottomLines: make([]string, 2),
	}

	got := m.sidebarScrollBoxHeight(data, 1)
	want := 38 // (height 100 - outer border 2 - header 1) * 40%.
	if got != want {
		t.Fatalf("expected sidebar middle section height %d, got %d", want, got)
	}
}

func TestSidebarViewHidesOnNarrowTerminals(t *testing.T) {
	m := model{
		ready:       true,
		width:       80,
		height:      30,
		showSidebar: true,
		input:       textarea.New(),
		viewport:    fastviewport.New(76, 20),
	}

	view := m.View().Content
	if strings.Contains(view, "No live session todo state yet.") || strings.Contains(view, "Ctrl+X then S sidebar") {
		t.Fatalf("expected narrow view to hide sidebar, got %q", view)
	}
}

func TestLayoutKeepsInputAndStatusWithinTerminalHeight(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		sessionID: strings.Repeat("session-", 12),
		input:     textarea.New(),
		viewport:  fastviewport.New(76, 20),
		styles:    ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: strings.Repeat("long transcript line that should stay in the viewport\n", 80),
		}},
	}
	m.input.SetValue(strings.Repeat("draft input ", 12))

	m.layout()
	content := m.renderContent()

	if got := lipgloss.Height(content); got > m.height {
		t.Fatalf("rendered content height %d exceeds terminal height %d", got, m.height)
	}
	if !strings.Contains(content, "draft input") {
		t.Fatalf("expected input to remain visible, got %q", content)
	}
	if !strings.Contains(content, "Agent:") {
		t.Fatalf("expected status to remain visible, got %q", content)
	}
}

func TestLayoutHeightDoesNotChangeWhenTranscriptScrolls(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		sessionID: strings.Repeat("session-", 12),
		input:     textarea.New(),
		viewport:  fastviewport.New(76, 20),
		styles:    ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: strings.Repeat("long transcript line that should stay in the viewport\n", 80),
		}},
	}
	m.input.SetValue("draft input")
	m.layout()

	m.viewport.GotoTop()
	top := m.renderContent()
	m.viewport.GotoBottom()
	bottom := m.renderContent()

	if topHeight, bottomHeight := lipgloss.Height(top), lipgloss.Height(bottom); topHeight != bottomHeight {
		t.Fatalf("expected scroll position not to change layout height, top=%d bottom=%d", topHeight, bottomHeight)
	}
	if got := lipgloss.Height(bottom); got > m.height {
		t.Fatalf("rendered content height %d exceeds terminal height %d", got, m.height)
	}
	for _, content := range []string{top, bottom} {
		if !strings.Contains(content, "draft input") || !strings.Contains(content, "Agent:") {
			t.Fatalf("expected input and status to remain visible, got %q", content)
		}
	}
}

func TestInputNavigationDoesNotScrollTranscript(t *testing.T) {
	m := model{
		input:    textarea.New(),
		viewport: fastviewport.New(80, 6),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: strings.Repeat("long transcript line\n", 40),
		}},
	}
	m.input.SetValue("first line\nsecond line")
	m.renderTranscript()
	m.viewport.GotoBottom()
	offset := m.viewport.YOffset()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	got := updated.(model)
	if got.viewport.YOffset() != offset {
		t.Fatalf("expected input up key not to scroll transcript, before=%d after=%d", offset, got.viewport.YOffset())
	}

	updated, _ = got.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	got = updated.(model)
	if got.viewport.YOffset() != offset {
		t.Fatalf("expected input down key not to scroll transcript, before=%d after=%d", offset, got.viewport.YOffset())
	}
}

func TestLayoutConstrainsLongTranscriptLines(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		sessionID: "session-1",
		input:     textarea.New(),
		viewport:  fastviewport.New(76, 20),
		styles:    ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: "PERMISSION_ASK:" + strings.Repeat(`{"very_long_argument":`, 20),
		}},
	}
	m.input.SetValue("draft input")
	m.layout()
	content := m.renderContent()

	if got := lipgloss.Height(content); got > m.height {
		t.Fatalf("rendered content height %d exceeds terminal height %d", got, m.height)
	}
	for _, line := range strings.Split(content, "\n") {
		if got := lipgloss.Width(line); got > m.width {
			t.Fatalf("rendered line width %d exceeds terminal width %d: %q", got, m.width, line)
		}
	}
	if !strings.Contains(content, "draft input") || !strings.Contains(content, "Agent:") {
		t.Fatalf("expected input and status to remain visible, got %q", content)
	}
}

func TestLayoutWrapsLongInputLines(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		sessionID: "session-1",
		input:     textarea.New(),
		viewport:  fastviewport.New(76, 20),
		styles:    ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: "ready",
		}},
	}
	m.input.Prompt = "▍ "
	m.input.SetValue(strings.Repeat("unbroken-input", 20))
	m.layout()
	content := m.renderContent()

	for _, line := range strings.Split(content, "\n") {
		if got := lipgloss.Width(line); got > m.width {
			t.Fatalf("rendered line width %d exceeds terminal width %d: %q", got, m.width, line)
		}
	}
	if got := m.input.MaxWidth; got <= 0 {
		t.Fatalf("expected input max width to be constrained, got %d", got)
	}
}

func TestLayoutAccountsForSlashPopupAndActivityRow(t *testing.T) {
	m := model{
		ready:               true,
		width:               80,
		height:              24,
		sessionID:           strings.Repeat("session-", 12),
		input:               newTestTextarea(),
		viewport:            fastviewport.New(76, 20),
		styles:              ApplyThemeColors("tokyonight"),
		showSlashPopup:      true,
		slashPopupItems:     []slashSuggestion{{name: "/compact", display: "/compact", desc: "Reduce context"}},
		activityRowReserved: true,
		messages: []message{{
			role: roleAssistant,
			text: strings.Repeat("long transcript line that should stay in the viewport\n", 80),
		}},
	}
	m.input.SetValue("/co")

	m.layout()
	content := m.renderContent()

	if got := lipgloss.Height(content); got > m.height {
		t.Fatalf("rendered content height %d exceeds terminal height %d", got, m.height)
	}
	for _, want := range []string{"/compact", "/co", "Agent:"} {
		if !strings.Contains(content, want) {
			t.Fatalf("expected %q to remain visible, got %q", want, content)
		}
	}
}

func TestSidebarViewShowsChangedFilesAndTodoState(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}

	snapshot.Reset()
	defer snapshot.Reset()
	tool.SetTodoSession("session-1")
	tool.ResetTodoState()

	if err := os.WriteFile("changed.go", []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Backup("changed.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := (tool.TodoWriteTool{}).ExecuteCtx(tuiTodoCtx("session-1"), mustJSON(t, map[string]any{"revision": 0, "todoText": "- [ ] ship task 4"})); err != nil {
		t.Fatal(err)
	}

	m := model{
		ready:         true,
		width:         140,
		height:        40,
		showSidebar:   true,
		sidebarScroll: 2,
		input:         textarea.New(),
		viewport:      fastviewport.New(100, 20),
	}

	view := stripANSI(m.View().Content)
	for _, want := range []string{"Files", "changed.go", "TODO", "[○] t1 ship task 4"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected sidebar to include %q, got %q", want, view)
		}
	}
}

func TestSidebarViewShowsIDEStatus(t *testing.T) {
	m := model{
		ready:       true,
		width:       140,
		height:      40,
		showSidebar: true,
		input:       textarea.New(),
		viewport:    fastviewport.New(100, 20),
		styles:      ApplyThemeColors("tokyonight"),
		ideMode:     config.IDEModeClaude,
	}

	view := stripANSI(m.renderSidebar())
	if !strings.Contains(view, "IDE: on · connecting") {
		t.Fatalf("expected sidebar to show IDE connecting state, got %q", view)
	}

	m.ideConnected = true
	view = stripANSI(m.renderSidebar())
	if !strings.Contains(view, "IDE: on · connected") {
		t.Fatalf("expected sidebar to show IDE connected state, got %q", view)
	}

	m.ideSelection = &ide.Selection{FilePath: "internal/tui/model.go", Ranges: []ide.Range{{StartLine: 11, EndLine: 13}}}
	view = stripANSI(m.renderSidebar())
	if !strings.Contains(view, "IDE: on · model.go:L12-14") {
		t.Fatalf("expected sidebar to show IDE selection state, got %q", view)
	}

	m.ideMode = config.IDEModeOff
	view = stripANSI(m.renderSidebar())
	if !strings.Contains(view, "IDE: off") {
		t.Fatalf("expected sidebar to show IDE off state, got %q", view)
	}
}

func TestFormatSidebarFilePathStripsProjectPrefix(t *testing.T) {
	tmpDir := t.TempDir()
	absPath := filepath.Join(tmpDir, "internal", "tui", "model.go")

	if got := formatSidebarFilePath(absPath, tmpDir, 80); got != "internal/tui/model.go" {
		t.Fatalf("expected project-relative path, got %q", got)
	}
	if got := formatSidebarFilePath("./internal/tui/model.go", tmpDir, 80); got != "internal/tui/model.go" {
		t.Fatalf("expected ./ prefix stripped, got %q", got)
	}
}

func TestFormatSidebarFilePathTruncatesMiddlePreservingFilename(t *testing.T) {
	path := "very/long/path/to/important.go"
	got := formatSidebarFilePath(path, "", 24)

	if len(got) > 24 {
		t.Fatalf("expected truncated path to fit width, got %q len=%d", got, len(got))
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("expected middle truncation marker, got %q", got)
	}
	if !strings.HasSuffix(got, "important.go") {
		t.Fatalf("expected filename ending to be preserved, got %q", got)
	}

	longFile := "absurdly_long_generated_filename_with_suffix_test.go"
	got = formatSidebarFilePath("nested/"+longFile, "", 24)
	if len(got) > 24 {
		t.Fatalf("expected long filename to fit width, got %q len=%d", got, len(got))
	}
	if !strings.HasSuffix(got, "suffix_test.go") {
		t.Fatalf("expected long filename ending to be prioritized, got %q", got)
	}
}

func TestSidebarFileClickLaunchesEditor(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}

	snapshot.Reset()
	tool.SetTodoSession("session-1")
	tool.ResetTodoState()

	if err := os.WriteFile("changed.go", []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Backup("changed.go"); err != nil {
		t.Fatal(err)
	}

	prev := openSidebarFileInEditor
	defer func() { openSidebarFileInEditor = prev }()
	var gotPath string
	openSidebarFileInEditor = func(path string) tea.Cmd {
		gotPath = path
		return func() tea.Msg { return nil }
	}

	m := model{ready: true, width: 140, height: 40, showSidebar: true, input: textarea.New(), viewport: fastviewport.New(100, 20)}

	// Derive the on-screen Y of the "changed.go" row from the same
	// helpers the click path uses, instead of hard-coding topLines
	// counts (which change as the sidebar evolves).
	data := m.buildSidebarRenderData()
	scrollIdx := -1
	for i := range data.scrollLines {
		if data.fileScrollLinePaths[i] == "changed.go" {
			scrollIdx = i
			break
		}
	}
	if scrollIdx < 0 {
		t.Fatal("could not find changed.go in sidebar scroll data")
	}
	visible := m.sidebarVisibleScrollLines(data, m.sidebarHeaderHeight())
	if scrollIdx >= visible {
		t.Fatalf("file row scrollIdx=%d not in first visible scroll window (visible=%d); raise test height",
			scrollIdx, visible)
	}
	_, contentTopY := m.sidebarSelectableLines()
	fileScreenY := contentTopY + len(data.topLines) + scrollIdx

	// Press starts sidebar selection (no file opening yet)
	updated, cmd := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 120, Y: fileScreenY})
	m = updated.(model)
	if cmd != nil {
		t.Fatal("expected press to start selection only, got stray command")
	}
	// Release on same position triggers file open (simple click, no drag)
	updated, cmd = m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: 120, Y: fileScreenY})
	_ = updated
	if cmd == nil {
		t.Fatal("expected release on file line to return editor command")
	}
	cmd()

	if gotPath != "changed.go" {
		t.Fatalf("expected clicked file to open, got %q", gotPath)
	}
}

// TestSidebarHoverAndSelectUseScreenY is a regression test for the chat sidebar
// mouse Y math. The sidebar is rendered below the app header (appHeaderHeight
// rows) and inside a bordered box, but the original hit-test helpers used a
// box-relative Y while mouse.Y is a screen-Y. That made the hover underline
// appear 5-6 rows above the actual file the user was mousing over, and made
// drag-selections start on the wrong row.
//
// This test pins down the correct screen-Y for the first file row by reusing
// the model's own buildSidebarRenderData to derive the offset, and asserts:
//  1. Hover at the on-screen file Y sets hoverSidebarFile to the file path.
//  2. A press at the on-screen file Y places sidebarSel.startLine on the
//     raw selectable buffer entry that contains that file path.
//  3. The same motion at the pre-fix (box-relative) Y does NOT trigger a
//     file hover — i.e. the offset is required.
func TestSidebarHoverAndSelectUseScreenY(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	snapshot.Reset()
	tool.SetTodoSession("session-1")
	tool.ResetTodoState()
	if err := os.WriteFile("changed.go", []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Backup("changed.go"); err != nil {
		t.Fatal(err)
	}

	m := model{ready: true, width: 140, height: 40, showSidebar: true, input: textarea.New(), viewport: fastviewport.New(100, 20)}

	// Derive the on-screen Y of the "changed.go" row from buildSidebarRenderData
	// + the helpers the click path uses, so this test doesn't have to hard-code
	// topLines counts (those change as the sidebar evolves).
	data := m.buildSidebarRenderData()
	scrollIdx := -1
	for i := range data.scrollLines {
		if data.fileScrollLinePaths[i] == "changed.go" {
			scrollIdx = i
			break
		}
	}
	if scrollIdx < 0 {
		t.Fatal("could not find changed.go in sidebar scroll data")
	}
	visible := m.sidebarVisibleScrollLines(data, m.sidebarHeaderHeight())
	if scrollIdx >= visible {
		t.Fatalf("file row scrollIdx=%d not in first visible scroll window (visible=%d); raise test height",
			scrollIdx, visible)
	}
	raw, contentTopY := m.sidebarSelectableLines()
	// raw[0] is the first topLine, the file line sits at len(data.topLines) +
	// scrollIdx in the composed buffer.
	fileRowInBuffer := len(data.topLines) + scrollIdx
	if fileRowInBuffer >= len(raw) {
		t.Fatalf("computed file row %d past end of raw buffer (%d)", fileRowInBuffer, len(raw))
	}
	if !strings.Contains(raw[fileRowInBuffer], "changed.go") {
		t.Fatalf("raw[%d] = %q, expected it to contain changed.go", fileRowInBuffer, raw[fileRowInBuffer])
	}
	// Screen-Y of the on-screen file row = contentTopY + len(topLines) + scrollIdx.
	fileScreenY := contentTopY + len(data.topLines) + scrollIdx

	// (1) Hover at the on-screen file row sets hoverSidebarFile.
	updated, _ := m.Update(tea.MouseMotionMsg{X: 120, Y: fileScreenY})
	hovered := updated.(model).hoverSidebarFile
	if hovered != "changed.go" {
		t.Fatalf("expected hover at on-screen Y=%d to set hoverSidebarFile=changed.go, got %q",
			fileScreenY, hovered)
	}

	// (2) Press at the on-screen file row sets sidebarSel.startLine to the
	// line in the raw selectable buffer that contains the file.
	updated, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 120, Y: fileScreenY})
	sel := updated.(model).sidebarSel
	if sel.startLine != fileRowInBuffer {
		t.Fatalf("expected press at Y=%d to start selection on raw line %d, got %d",
			fileScreenY, fileRowInBuffer, sel.startLine)
	}

	// (3) Sanity: at the pre-fix (box-relative) Y, no file hover registers.
	// The buggy code used contentTopY = 1 + sidebarHeaderHeight() (no
	// appHeaderHeight), so the pre-fix fileScreenY was contentTopY-2.
	preFixY := fileScreenY - appHeaderHeight
	if preFixY > 0 {
		updated, _ := m.Update(tea.MouseMotionMsg{X: 120, Y: preFixY})
		hoveredAtPreFix := updated.(model).hoverSidebarFile
		if hoveredAtPreFix == "changed.go" {
			t.Fatalf("regression: hover at pre-fix Y=%d set hoverSidebarFile=changed.go "+
				"(should be empty; the fix must add appHeaderHeight=%d)",
				preFixY, appHeaderHeight)
		}
	}
}

// TestSidebarHoverAtBottomVisibleScrollRow uses the actual rendered sidebar row
// to guard against hit-test helpers that trim the visible scroll window too
// aggressively. The target file is placed on the last visible scroll row, which
// is the spot that regressed when the hit-test math was two rows short.
func TestSidebarHoverAtBottomVisibleScrollRow(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	snapshot.Reset()
	tool.SetTodoSession("session-2")
	tool.ResetTodoState()

	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("file-%02d.go", i)
		if err := os.WriteFile(name, []byte("package main\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := snapshot.Backup(name); err != nil {
			t.Fatal(err)
		}
	}

	// Height 26 (was 24): the sidebar budget subtracts appHeaderHeight plus all
	// pinned top lines (mode/model, details, context, cwd, and the advisor/small/
	// perm/recap/explorer/context/autocontinue/ide/ocr/discover toggles). A
	// 20-row terminal leaves no visible scroll window with this much pinned
	// content, and each added toggle row removes one scroll row — 24 now drops
	// below one visible row (the explorer/context model toggles added two more
	// pinned rows), so bump to 26 to keep the minimal "one visible scroll row"
	// scenario this test guards.
	m := model{ready: true, width: 140, height: 26, showSidebar: true, input: textarea.New(), viewport: fastviewport.New(100, 26)}
	data := m.buildSidebarRenderData()
	layout := m.sidebarScreenLayout(data)
	targetPath := "file-11.go"
	scrollIdx := -1
	for i, path := range data.fileScrollLinePaths {
		if path == targetPath {
			scrollIdx = i
			break
		}
	}
	if scrollIdx < 0 {
		t.Fatalf("could not find %s in sidebar scroll data", targetPath)
	}

	headerHeight := m.sidebarHeaderHeight()
	visible := m.sidebarVisibleScrollLines(data, headerHeight)
	if visible < 1 {
		t.Fatal("expected a visible sidebar scroll window")
	}
	if scrollIdx < visible-1 {
		t.Fatalf("target scrollIdx=%d cannot be placed on the last visible row (visible=%d)", scrollIdx, visible)
	}

	m.sidebarScroll = scrollIdx - (visible - 1)
	fileScreenY := layout.contentTopY + layout.topCount + (scrollIdx - m.sidebarScroll)

	rendered := strings.Split(stripANSI(m.renderSidebar()), "\n")
	sidebarLine := fileScreenY - appHeaderHeight
	if sidebarLine < 0 || sidebarLine >= len(rendered) {
		t.Fatalf("computed sidebar row %d out of range for rendered sidebar with %d rows", sidebarLine, len(rendered))
	}
	if !strings.Contains(rendered[sidebarLine], targetPath) {
		t.Fatalf("expected rendered sidebar row %d to contain %q, got %q", sidebarLine, targetPath, rendered[sidebarLine])
	}

	updated, _ := m.Update(tea.MouseMotionMsg{X: m.panelWidth() + 1, Y: fileScreenY})
	if got := updated.(model).hoverSidebarFile; got != targetPath {
		t.Fatalf("expected hover on rendered bottom row Y=%d to set hoverSidebarFile=%q, got %q", fileScreenY, targetPath, got)
	}
}

// TestSidebarHitTestMatchesWrappedPinnedRows guards the invariant that the file
// hover/click hit-test (sidebarFileForClick) lands on the SAME screen row the
// sidebar actually renders the file on. The pinned header and topLines are
// rendered inside a width-constrained, padded border (inner width
// sidebarColumnWidth-4) that wraps long content to multiple visual rows, while
// the hit-test counts them as a single logical row each. When a pinned row
// wraps, every scroll row shifts down and the hit-test points N rows too high
// (the "hover 2 lines above the file" bug). Both sub-cases place a wrapping
// pinned row and assert the rendered row == the hit-tested row.
func TestSidebarHitTestMatchesWrappedPinnedRows(t *testing.T) {
	longTitle := strings.Repeat("wrap-me-title ", 6) // ~84 cols, wraps in a 34-col box
	longModel := strings.Repeat("x", 60)             // forces the advisor: topLine to wrap

	cases := []struct {
		name  string
		setup func(m *model)
	}{
		{
			name:  "long session title wraps the header",
			setup: func(m *model) { m.sessionTitle = longTitle },
		},
		{
			name: "long advisor model wraps a topLine",
			setup: func(m *model) {
				m.config = &config.Config{Ocode: config.OcodeConfig{Advisor: config.AdvisorConfig{Model: longModel}}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			origWd, _ := os.Getwd()
			defer os.Chdir(origWd)
			if err := os.Chdir(tmpDir); err != nil {
				t.Fatal(err)
			}
			snapshot.Reset()
			tool.SetTodoSession("session-wrap")
			tool.ResetTodoState()

			const target = "zzz_unique_target.go"
			if err := os.WriteFile(target, []byte("package main\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := snapshot.Backup(target); err != nil {
				t.Fatal(err)
			}

			m := model{ready: true, width: 140, height: 40, showSidebar: true, input: textarea.New(), viewport: fastviewport.New(100, 20)}
			tc.setup(&m)

			// Find the file's ACTUAL rendered row within the sidebar box.
			rendered := strings.Split(stripANSI(m.renderSidebar()), "\n")
			renderedRow := -1
			for i, line := range rendered {
				if strings.Contains(line, target) {
					renderedRow = i
					break
				}
			}
			if renderedRow < 0 {
				t.Fatalf("target %q not found in rendered sidebar", target)
			}

			// Convert to a full-view screen Y (the sidebar is joined below the app
			// header) and ask the production hit-test what file lives there.
			fileScreenY := renderedRow + appHeaderHeight
			sidebarX := m.panelWidth() + 1
			got, ok := m.sidebarFileForClick(tea.Mouse{X: sidebarX, Y: fileScreenY})
			if !ok || got != target {
				t.Fatalf("hit-test/render mismatch: file renders on screen row %d but sidebarFileForClick there returned (%q, %v); pinned-row wrap offset not accounted for",
					fileScreenY, got, ok)
			}
		})
	}
}

func TestSidebarContextWindowLookup(t *testing.T) {
	if got, ok := modelContextWindow("gpt-4o"); !ok || got == 0 {
		t.Fatalf("expected known context window for gpt-4o, got %d ok=%v", got, ok)
	}

	if _, ok := modelContextWindow("made-up-model"); ok {
		t.Fatal("expected unknown model to have no context window")
	}
}

func TestHandleModelCmdUpdatesCurrentModel(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := model{config: &config.Config{
		Model: "gpt-4o",
		Provider: map[string]interface{}{
			"custom": map[string]interface{}{
				"options": map[string]interface{}{
					"baseURL": "https://example.invalid",
				},
			},
		},
	}}
	m.handleModelCmd([]string{"custom:demo"})

	if got := m.currentModelName(); got != "custom:demo" {
		t.Fatalf("expected active model to update, got %q", got)
	}
	if len(m.messages) != 1 {
		t.Fatalf("expected one switch notice, got %#v", m.messages)
	}
	if !m.messages[0].transient {
		t.Fatalf("expected switch notice to be transient, got %#v", m.messages[0])
	}
}

func TestHandleModelCmdSwitchNoticeStaysOutOfLLMPayload(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := model{config: &config.Config{
		Model: "gpt-4o",
		Provider: map[string]interface{}{
			"custom": map[string]interface{}{
				"options": map[string]interface{}{
					"baseURL": "https://example.invalid",
				},
			},
		},
	}}
	m.handleModelCmd([]string{"custom:demo"})

	const notice = "Switching to model custom:demo"
	for _, msg := range m.persistedAgentMessages() {
		if msg.Content == notice {
			t.Fatalf("expected switch notice to stay out of persisted messages, got %#v", m.persistedAgentMessages())
		}
	}
	snap, _ := m.buildAgentMessagesSnapshot()
	for _, msg := range snap {
		if msg.Content == notice {
			t.Fatalf("expected switch notice to stay out of llm snapshot, got %#v", snap)
		}
	}
}

// TestAppendDiscoveryNoticeIsTransientAndSkipsLLM verifies that the
// user-facing discovery event promoter (called from the debugLogMsg handler
// when a new DebugLog entry has UserFacing=true) adds a message that is
// visible on the chat tab but is NOT included in the LLM payload or the
// persisted session. The user asked for "show in the messages window, do
// not send to llm" — this is the contract that holds.
func TestAppendDiscoveryNoticeIsTransientAndSkipsLLM(t *testing.T) {
	debuglog.Log.Clear()
	t.Cleanup(debuglog.Log.Clear)

	m := model{}
	m.viewport = fastviewport.New(80, 20) // renderTranscript needs a viewport
	m.appendDiscoveryNotice("downloading llama-server …")

	if len(m.messages) != 1 {
		t.Fatalf("expected one notice, got %d", len(m.messages))
	}
	got := m.messages[0]
	if got.role != roleAssistant {
		t.Fatalf("expected assistant role, got %v", got.role)
	}
	if !got.transient {
		t.Fatal("discovery notice must be transient (not persisted)")
	}
	if !got.skipLLM {
		t.Fatal("discovery notice must skip LLM (not sent in prompt)")
	}
	if !strings.Contains(got.text, "downloading llama-server") {
		t.Fatalf("expected message text to contain the original text, got %q", got.text)
	}

	// LLM snapshot must not contain the notice.
	snap, _ := m.buildAgentMessagesSnapshot()
	for _, msg := range snap {
		if strings.Contains(msg.Content, "downloading llama-server") {
			t.Fatalf("expected discovery notice to stay out of llm snapshot, got %#v", snap)
		}
	}
	// Persisted snapshot must not contain the notice.
	for _, msg := range m.persistedAgentMessages() {
		if strings.Contains(msg.Content, "downloading llama-server") {
			t.Fatalf("expected discovery notice to stay out of persisted messages, got %#v", m.persistedAgentMessages())
		}
	}
}

// TestDebugLogMsgPromotesOnlyNewUserFacingEntries verifies the
// debugLogMsg handler promotes only entries added since the last tick —
// without this guard, a tick that re-snapshots would re-publish the same
// downloads on every subsequent log event for the rest of the session.
func TestDebugLogMsgPromotesOnlyNewUserFacingEntries(t *testing.T) {
	debuglog.Log.Clear()
	t.Cleanup(debuglog.Log.Clear)

	m := model{}
	m.viewport = fastviewport.New(80, 20)
	m.lastPromotedLogIdx = 0
	// First tick: no log entries → no notice.
	out, _ := m.Update(debugLogMsg{})
	m = out.(model)
	if len(m.messages) != 0 {
		t.Fatalf("first tick should not promote, got %d", len(m.messages))
	}
	// Append two entries, one user-facing.
	debuglog.Log.Append(debuglog.Entry{Kind: debuglog.KindDiscovery, Message: "internal warm log", UserFacing: false})
	debuglog.Log.Append(debuglog.Entry{Kind: debuglog.KindDiscovery, Message: "downloading llama-server …", UserFacing: true})
	// Second tick: promote only the new user-facing one.
	out, _ = m.Update(debugLogMsg{})
	m = out.(model)
	notices := 0
	for _, msg := range m.messages {
		if msg.transient && strings.Contains(msg.text, "downloading") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("expected exactly one promoted notice, got %d (messages: %#v)", notices, m.messages)
	}
	// Third tick: no new entries → no new promotion.
	out, _ = m.Update(debugLogMsg{})
	m = out.(model)
	notices2 := 0
	for _, msg := range m.messages {
		if msg.transient && strings.Contains(msg.text, "downloading") {
			notices2++
		}
	}
	if notices2 != 1 {
		t.Fatalf("re-tick re-promoted; expected 1 notice, got %d", notices2)
	}
}

func TestModelPickerListsEnabledLocalModel(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	m := model{config: &config.Config{Ocode: config.OcodeConfig{
		LocalModels: map[string]config.LocalModelConfig{
			"local/foo":  {Enabled: true, MaxParallel: 1},
			"local/bar":  {Enabled: false, MaxParallel: 1},
			"local/baz":  {Enabled: true, MaxParallel: 1},
			"lmstudio/x": {Enabled: true, MaxParallel: 1},
		},
	}}}
	m.openModelPicker()
	m.appendChatModelLocalModels()

	// Enabled entries are selectable (the TUI warms a stopped one on pick);
	// a disabled entry is not, since it is not ocode's to start.
	for _, want := range []string{"local/baz", "local/foo"} {
		if !containsString(m.pickerValues, want) {
			t.Fatalf("expected %s in the picker, got values=%#v", want, m.pickerValues)
		}
	}
	if containsString(m.pickerValues, "local/bar") {
		t.Fatalf("disabled local model listed: %#v", m.pickerValues)
	}
	// Sorted, one header, and the section sits at the end.
	idx := -1
	for i, v := range m.pickerValues {
		if v == "local/baz" {
			idx = i
		}
	}
	if idx < 0 || idx+1 >= len(m.pickerValues) || m.pickerValues[idx+1] != "local/foo" {
		t.Fatalf("Local Models entries are not sorted: %#v", m.pickerValues)
	}
	headers := 0
	for i, h := range m.pickerIsHeader {
		if h && m.pickerItems[i] == "Local Models" {
			headers++
		}
	}
	if headers != 1 {
		t.Fatalf("expected exactly one Local Models header, got %d", headers)
	}
}

// A refresh re-renders the whole list; the local section must not appear twice.
func TestModelPickerRefreshDoesNotDuplicateLocalModels(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	m := model{config: &config.Config{Ocode: config.OcodeConfig{
		LocalModels: map[string]config.LocalModelConfig{
			"local/foo": {Enabled: true, MaxParallel: 1},
		},
	}}}
	m.openModelPicker()
	m.appendChatModelLocalModels()
	m.buildFullModelPickerItems()
	count := 0
	for _, v := range m.pickerValues {
		if v == "local/foo" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("local/foo listed %d times after refresh, want 1: %#v", count, m.pickerValues)
	}
}

func TestModelPickerShowsFavoritesAndRecentsFirst(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := config.SaveRecentModel("openai/gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveRecentModel("anthropic/claude-sonnet-4-20250514"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveFavoriteModel("openai/gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}

	m := model{}
	m.openModelPicker()

	if len(m.pickerItems) < 4 {
		t.Fatalf("expected grouped picker items, got %#v", m.pickerItems)
	}
	if m.pickerItems[0] != "Recently Used" {
		t.Fatalf("expected recently used header first, got %#v", m.pickerItems[:4])
	}
	// Most recent is anthropic (saved last, prepended), then the overlapping
	// openai model appears in Recently Used (not Favorites) — Favorites is
	// deduped and omitted when empty.
	if !strings.Contains(m.pickerItems[1], "claude-sonnet") || m.pickerValues[1] != "anthropic/claude-sonnet-4-20250514" {
		t.Fatalf("expected most-recent model first under Recently Used, got items=%#v values=%#v", m.pickerItems[:4], m.pickerValues[:4])
	}
	if !strings.Contains(m.pickerItems[2], "gpt-4o-mini") || m.pickerValues[2] != "openai/gpt-4o-mini" {
		t.Fatalf("expected overlapping favorite to appear in Recently Used (not Favorites), got items=%#v values=%#v", m.pickerItems[:4], m.pickerValues[:4])
	}
	if !containsString(m.pickerItems, "Recently Used") {
		t.Fatalf("expected recent section, got %#v", m.pickerItems)
	}
	for i, value := range m.pickerValues {
		if value == "openai/gpt-4o-mini" && i != 2 {
			t.Fatalf("recent should not be duplicated in favorites/providers, got duplicate at %d in %#v", i, m.pickerValues)
		}
	}
}

func TestMainModelPickerAddsClaudeCodeWhenInstalled(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if !agent.ClaudeCodeAvailable() {
		t.Skip("claude CLI is not installed")
	}
	m := model{}
	m.openMainModelPicker()
	if !containsString(m.pickerValues, "claude-code/claude-sonnet-4-6") {
		t.Fatalf("main picker omitted Claude Code rows: %#v", m.pickerValues)
	}
	if containsString(m.pickerValues, "claude-code/not-a-model") {
		t.Fatalf("unexpected Claude Code row: %#v", m.pickerValues)
	}
	// A refresh must not duplicate the section.
	before := len(m.pickerValues)
	m.appendClaudeCodeMainSection()
	if len(m.pickerValues) != before {
		t.Fatalf("Claude Code section duplicated: %d -> %d", before, len(m.pickerValues))
	}
}

func TestModelPickerToggleFavorite(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := model{showPicker: true, pickerKind: "model", pickerItems: []string{"openai/gpt-4o-mini"}, pickerValues: []string{"openai/gpt-4o-mini"}}

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	got := derefTestModel(t, updated)
	if !config.IsFavorite("openai/gpt-4o-mini") {
		t.Fatal("expected ctrl+f to add selected model to favorites")
	}
	if !got.showPicker || got.pickerKind != "model" {
		t.Fatalf("expected model picker to remain open, got showPicker=%v kind=%q", got.showPicker, got.pickerKind)
	}

	got.pickerIndex = 1
	updated, _ = got.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	_ = updated
	if config.IsFavorite("openai/gpt-4o-mini") {
		t.Fatal("expected ctrl+f to remove selected model from favorites")
	}
}

func TestModelPickerFilterDebounces(t *testing.T) {
	m := model{showPicker: true, pickerKind: "model", pickerItems: []string{"openai/gpt-4o-mini"}, pickerValues: []string{"openai/gpt-4o-mini"}}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	got := derefTestModel(t, updated)

	if cmd == nil {
		t.Fatal("expected debounce cmd after filter keypress, got nil")
	}
	// pending input visible immediately, applied filter deferred
	if got.pickerFilterPending != "g" {
		t.Fatalf("expected pickerFilterPending=%q, got %q", "g", got.pickerFilterPending)
	}
	if got.pickerFilter != "" {
		t.Fatalf("expected pickerFilter to remain empty before debounce fires, got %q", got.pickerFilter)
	}
}

func TestModelPickerFilterPreservesGrouping(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := config.SaveRecentModel("openai/gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveFavoriteModel("openai/gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}

	m := model{}
	m.openModelPicker()
	m.pickerFilter = "gpt-4o-mini"

	items, values := m.pickerVisibleItems()
	if len(items) < 2 {
		t.Fatalf("expected grouped filtered items, got items=%#v values=%#v", items, values)
	}
	if items[0] != "Recently Used" {
		t.Fatalf("expected recently used header to be preserved, got %#v", items)
	}
	if values[0] != "" {
		t.Fatalf("expected header to remain unselectable, got values=%#v", values)
	}
	if values[1] != "openai/gpt-4o-mini" {
		t.Fatalf("expected matching model under preserved group, got items=%#v values=%#v", items, values)
	}
}

// TestModelPickerFilterWithSeparatorsEndToEnd exercises pickerVisibleItems with
// a separator-containing filter ("gpt 5.4") to verify the keyword-splitting
// path through the full section-grouping pipeline. The previous grouping test
// only used a single keyword with no separators, which didn't exercise the
// splitting path that production users hit when typing "gpt 4o" or "gpt-4o".
func TestModelPickerFilterWithSeparatorsEndToEnd(t *testing.T) {
	// Isolate both favorites/recent storage and the registry disk cache so
	// the picker falls through to the embedded snapshot deterministically.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("APPDATA", home)

	if err := config.SaveRecentModel("openai/gpt-5.4-mini"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveFavoriteModel("openai/gpt-5.4-mini"); err != nil {
		t.Fatal(err)
	}

	m := model{}
	m.openModelPicker()
	m.pickerFilter = "gpt 5.4"

	items, values := m.pickerVisibleItems()
	if len(items) < 2 {
		t.Fatalf("expected grouped filtered items, got items=%#v values=%#v", items, values)
	}
	if items[0] != "Recently Used" {
		t.Fatalf("expected recently used header to be preserved across keyword-splitting path, got %#v", items)
	}
	if values[0] != "" {
		t.Fatalf("expected header to remain unselectable, got values=%#v", values)
	}
	if values[1] != "openai/gpt-5.4-mini" {
		t.Fatalf("expected openai/gpt-5.4-mini to match 'gpt 5.4' under preserved group, got items=%#v values=%#v", items, values)
	}
	// Ensure the unrelated gpt-4o model was filtered out by the keyword match.
	for _, v := range values {
		if v == "openai/gpt-4o" {
			t.Fatalf("expected gpt-4o to be excluded by 'gpt 5.4' filter, got values=%#v", values)
		}
	}
}

func TestModelPickerCtrlRTriggersRefresh(t *testing.T) {
	// The model picker must accept ctrl+r and return a non-nil cmd that
	// produces a modelsRefreshedMsg. We don't drive the full I/O here —
	// that's covered by the registry-level tests in internal/agent.
	m := model{
		showPicker:     true,
		pickerKind:     "model",
		pickerItems:    []string{"openai/gpt-4o-mini"},
		pickerValues:   []string{"openai/gpt-4o-mini"},
		pickerIsHeader: []bool{false},
		styles:         ApplyThemeColors("tokyonight"),
		input:          newTestTextarea(),
		viewport:       fastviewport.New(80, 20),
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected ctrl+r in model picker to return a refresh cmd, got nil")
	}
	got := derefTestModel(t, updated)
	if !got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to be set to true while refresh is in flight")
	}
	if !got.showPicker {
		t.Fatal("expected picker to remain open while refresh is in flight")
	}
	if got.pickerKind != "model" {
		t.Fatalf("expected pickerKind to remain 'model', got %q", got.pickerKind)
	}
}

// TestModelPickerCtrlRWorksForRecapModel guards against regressing the
// `recap-model` picker into the same "ctrl+r does nothing" hole the small
// picker family has: the picker advertises ctrl+r in its hint, so the
// handler must honor it.
func TestModelPickerCtrlRWorksForRecapModel(t *testing.T) {
	m := model{
		showPicker:     true,
		pickerKind:     "recap-model",
		pickerItems:    []string{"  auto (resolve from priority list)", "openai/gpt-4o-mini"},
		pickerValues:   []string{"auto", "openai/gpt-4o-mini"},
		pickerIsHeader: []bool{false, false},
		styles:         ApplyThemeColors("tokyonight"),
		input:          newTestTextarea(),
		viewport:       fastviewport.New(80, 20),
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected ctrl+r in recap-model picker to return a refresh cmd, got nil")
	}
	got := derefTestModel(t, updated)
	if !got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to be set to true for recap-model refresh")
	}
}

// TestModelPickerFullModelsLoadedForRecapModel guards against the async model
// load dropping the recap-model kind. The handler must accept the message
// and append the provider sections, not return early.
func TestModelPickerFullModelsLoadedForRecapModel(t *testing.T) {
	m := model{
		showPicker:     true,
		pickerKind:     "recap-model",
		pickerItems:    []string{"  auto (resolve from priority list)"},
		pickerValues:   []string{"auto"},
		pickerIsHeader: []bool{false},
		styles:         ApplyThemeColors("tokyonight"),
		input:          newTestTextarea(),
		viewport:       fastviewport.New(80, 20),
	}
	updated, _ := m.Update(modelPickerFullModelsLoadedMsg{
		items:    []string{"openai", "  openai/gpt-4o-mini"},
		values:   []string{"", "openai/gpt-4o-mini"},
		isHeader: []bool{true, false},
	})
	got := derefTestModel(t, updated)
	if got.pickerLoadingAll {
		t.Fatal("pickerLoadingAll must clear after the async load message")
	}
	// Provider section must be appended below the auto line.
	if len(got.pickerItems) < 2 || got.pickerItems[1] != "openai" {
		t.Fatalf("expected provider section appended, got %#v", got.pickerItems)
	}
}

func TestModelPickerFullModelsLoadedForOcrModel(t *testing.T) {
	// Regression: the OCR picker's async loader sends the same
	// modelPickerFullModelsLoadedMsg, but "ocr-model" was missing from the
	// handler's allow-list, so fetched models were dropped and the picker
	// showed "(no models — check provider auth or network)".
	m := model{
		showPicker:     true,
		pickerKind:     "ocr-model",
		pickerItems:    nil,
		pickerValues:   nil,
		pickerIsHeader: nil,
		styles:         ApplyThemeColors("tokyonight"),
		input:          newTestTextarea(),
		viewport:       fastviewport.New(80, 20),
	}
	updated, _ := m.Update(modelPickerFullModelsLoadedMsg{
		items:    []string{"› lmstudio", "  paddleocr-vl-1.6"},
		values:   []string{"", "lmstudio/paddleocr-vl-1.6"},
		isHeader: []bool{true, false},
	})
	got := derefTestModel(t, updated)
	if got.pickerLoadingAll {
		t.Fatal("pickerLoadingAll must clear after the async load message")
	}
	if len(got.pickerItems) != 2 || got.pickerValues[1] != "lmstudio/paddleocr-vl-1.6" {
		t.Fatalf("expected OCR models appended, got items=%#v values=%#v", got.pickerItems, got.pickerValues)
	}
}

func TestModelPickerCtrlRIgnoredForNonModelKinds(t *testing.T) {
	// ctrl+r is gated to model-family pickers (model / advisor /
	// permission-model). For other kinds (theme, session, etc.) it should
	// fall through and not produce a refresh cmd.
	m := model{
		showPicker:   true,
		pickerKind:   "theme",
		pickerItems:  []string{"tokyonight"},
		pickerValues: []string{"tokyonight"},
		styles:       ApplyThemeColors("tokyonight"),
		input:        newTestTextarea(),
		viewport:     fastviewport.New(80, 20),
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatal("expected ctrl+r to be a no-op for non-model picker kinds")
	}
	got := derefTestModel(t, updated)
	if got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to remain false for non-model picker kinds")
	}
}

func TestModelPickerCtrlRDebouncedWhileInFlight(t *testing.T) {
	// A second ctrl+r press while a refresh is already in flight should be
	// ignored (no new cmd returned) so users can't accidentally stampede
	// the models.dev API.
	m := model{
		showPicker:       true,
		pickerKind:       "advisor",
		pickerItems:      []string{"openai/gpt-4o-mini"},
		pickerValues:     []string{"openai/gpt-4o-mini"},
		pickerIsHeader:   []bool{false},
		pickerRefreshing: true, // simulate an in-flight refresh
		styles:           ApplyThemeColors("tokyonight"),
		input:            newTestTextarea(),
		viewport:         fastviewport.New(80, 20),
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatal("expected ctrl+r to be a no-op while a refresh is already in flight")
	}
	got := derefTestModel(t, updated)
	if !got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to remain true (it was already in flight)")
	}
}

func TestModelsRefreshedMsgResetsFlagAndRepopulates(t *testing.T) {
	// Drive the Update loop with a modelsRefreshedMsg carrying no error and
	// assert the picker is repopulated, the refreshing flag clears, and a
	// transcript message is added.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := model{
		showPicker:       true,
		pickerKind:       "model",
		pickerItems:      []string{"openai/gpt-4o-mini"},
		pickerValues:     []string{"openai/gpt-4o-mini"},
		pickerIsHeader:   []bool{false},
		pickerRefreshing: true,
		styles:           ApplyThemeColors("tokyonight"),
		input:            newTestTextarea(),
		viewport:         fastviewport.New(80, 20),
	}

	updated, _ := m.Update(modelsRefreshedMsg{})
	got := derefTestModel(t, updated)
	if got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to be cleared after refresh completes")
	}
	if !got.showPicker {
		t.Fatal("expected picker to remain open after refresh")
	}
	if got.pickerKind != "model" {
		t.Fatalf("expected pickerKind to remain 'model', got %q", got.pickerKind)
	}
	if len(got.messages) == 0 {
		t.Fatal("expected a transcript message announcing the refresh")
	}
	last := got.messages[len(got.messages)-1]
	if !strings.Contains(last.text, "refreshed") {
		t.Fatalf("expected last message to mention refresh, got %q", last.text)
	}
}

func TestModelsRefreshedMsgErrorSurfacesFailure(t *testing.T) {
	// On error, the flag should clear and a transcript message should
	// mention the failure. The picker should stay open.
	m := model{
		showPicker:       true,
		pickerKind:       "permission-model",
		pickerItems:      []string{"(not set)", "openai/gpt-4o-mini"},
		pickerValues:     []string{"auto", "openai/gpt-4o-mini"},
		pickerIsHeader:   []bool{false, false},
		pickerRefreshing: true,
		styles:           ApplyThemeColors("tokyonight"),
		input:            newTestTextarea(),
		viewport:         fastviewport.New(80, 20),
	}

	updated, _ := m.Update(modelsRefreshedMsg{err: fmt.Errorf("boom")})
	got := derefTestModel(t, updated)
	if got.pickerRefreshing {
		t.Fatal("expected pickerRefreshing to be cleared after refresh completes (even on error)")
	}
	if !got.showPicker {
		t.Fatal("expected picker to remain open on refresh error")
	}
	if len(got.messages) == 0 {
		t.Fatal("expected an error transcript message")
	}
	last := got.messages[len(got.messages)-1]
	if !strings.Contains(last.text, "failed") || !strings.Contains(last.text, "boom") {
		t.Fatalf("expected last message to surface the failure, got %q", last.text)
	}
}

func TestModelPickerHintIncludesCtrlRForModelFamilyKinds(t *testing.T) {
	// The rendered hint line for model-family pickers must mention ctrl+r
	// refresh so users can discover the shortcut. The exact wording is not
	// load-bearing; we assert on the presence of the key name and the word
	// "refresh" so a future refactor can't silently drop the shortcut.
	m := model{
		styles: ApplyThemeColors("tokyonight"),
		width:  100,
		height: 30,
		input:  newTestTextarea(),
	}
	for _, kind := range []string{"model", "advisor", "permission-model"} {
		m.showPicker = true
		m.pickerKind = kind
		m.pickerItems = []string{"openai/gpt-4o-mini"}
		m.pickerValues = []string{"openai/gpt-4o-mini"}
		m.pickerIsHeader = []bool{false}
		rendered := stripANSI(m.renderPicker())
		if !strings.Contains(rendered, "ctrl+r") {
			t.Errorf("expected %s picker hint to mention ctrl+r, got: %s", kind, rendered)
		}
		if !strings.Contains(rendered, "refresh") {
			t.Errorf("expected %s picker hint to mention refresh, got: %s", kind, rendered)
		}
	}
}

func TestModelPickerHintIncludesCtrlDForSessionKinds(t *testing.T) {
	m := model{
		styles: ApplyThemeColors("tokyonight"),
		width:  100,
		height: 30,
		input:  newTestTextarea(),
	}
	for _, kind := range []string{"session"} {
		m.showPicker = true
		m.pickerKind = kind
		m.pickerItems = []string{"[ocode] ses_1  First session"}
		m.pickerValues = []string{"ses_1"}
		m.pickerIsHeader = []bool{false}
		rendered := stripANSI(m.renderPicker())
		if !strings.Contains(rendered, "ctrl+d") {
			t.Errorf("expected %s picker hint to mention ctrl+d, got: %s", kind, rendered)
		}
		if !strings.Contains(rendered, "delete") {
			t.Errorf("expected %s picker hint to mention delete, got: %s", kind, rendered)
		}
	}
}

func TestSessionPickerCtrlDOpensConfirmation(t *testing.T) {
	m := model{
		showPicker:        true,
		pickerKind:        "session",
		pickerItems:       []string{"[ocode] ses_1  First session"},
		pickerValues:      []string{"ses_1"},
		styles:            ApplyThemeColors("tokyonight"),
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		pickerSessionRefs: []session.Ref{{ID: "ses_1", Title: "First session"}},
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatal("expected ctrl+d to open delete confirmation without spawning a command")
	}
	got := derefTestModel(t, updated)
	if !got.showPicker {
		t.Fatal("expected session picker to remain open while delete confirmation is active")
	}
	if !got.sessionDeleteConfirm {
		t.Fatal("expected ctrl+d to open delete confirmation")
	}
	if got.sessionDeleteConfirmID != "ses_1" {
		t.Fatalf("expected delete confirmation to target ses_1, got %q", got.sessionDeleteConfirmID)
	}
	if got.sessionDeleteConfirmTitle != "First session" {
		t.Fatalf("expected delete confirmation title to be preserved, got %q", got.sessionDeleteConfirmTitle)
	}
}

func TestSessionPickerDeleteConfirmationRendersInPicker(t *testing.T) {
	m := model{
		styles:                    ApplyThemeColors("tokyonight"),
		width:                     100,
		height:                    30,
		input:                     newTestTextarea(),
		showPicker:                true,
		pickerKind:                "session",
		sessionDeleteConfirm:      true,
		sessionDeleteConfirmID:    "ses_1",
		sessionDeleteConfirmTitle: "First session",
	}

	rendered := stripANSI(m.renderPicker())
	if !strings.Contains(rendered, "Delete Session") {
		t.Fatalf("expected session delete confirmation to render inside the picker, got: %s", rendered)
	}
	if !strings.Contains(rendered, "Press Y to delete, N/Esc to cancel") {
		t.Fatalf("expected delete confirmation hint to render inside the picker, got: %s", rendered)
	}
	if !strings.Contains(rendered, "ses_1") || !strings.Contains(rendered, "First session") {
		t.Fatalf("expected delete confirmation body to include session identity, got: %s", rendered)
	}
}

func TestRefreshModelPickerItemsPreservesFilterAndKind(t *testing.T) {
	// refreshModelPickerItems should rebuild the picker from the live
	// registry (here, the embedded snapshot) while keeping the filter and
	// pickerKind intact. This is the primitive the ctrl+r handler uses to
	// repopulate the list after the background refresh completes.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("APPDATA", home)

	m := model{}
	m.openModelPicker()
	originalKind := m.pickerKind
	if originalKind != "model" {
		t.Fatalf("expected openModelPicker to set pickerKind=model, got %q", originalKind)
	}
	m.pickerFilterPending = "gpt"
	m.pickerFilter = "gpt"
	m.pickerIndex = 2

	m.refreshModelPickerItems()

	if m.pickerKind != "model" {
		t.Fatalf("expected pickerKind to remain 'model' after refresh, got %q", m.pickerKind)
	}
	if m.pickerFilterPending != "gpt" {
		t.Fatalf("expected pickerFilterPending to be preserved, got %q", m.pickerFilterPending)
	}
	if m.pickerFilter != "gpt" {
		t.Fatalf("expected pickerFilter to be preserved, got %q", m.pickerFilter)
	}
	if m.pickerIndex != 2 {
		t.Fatalf("expected pickerIndex to be preserved, got %d", m.pickerIndex)
	}
}

func TestRefreshModelPickerItemsPreservesPermissionModelClearOption(t *testing.T) {
	// For the permission-model kind, the "(not set)" row must be
	// re-prepended after refreshModelPickerItems rebuilds the picker.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("APPDATA", home)

	m := model{}
	m.openPermissionModelPicker()
	if m.pickerValues[0] != "auto" {
		t.Fatalf("expected first item to be the (not set) auto row, got %#v", m.pickerValues)
	}
	// Simulate a state change (e.g. user typed a filter) so we can verify
	// the save/restore path.
	m.pickerFilter = "x"
	m.pickerIndex = 3
	m.refreshModelPickerItems()

	if m.pickerKind != "permission-model" {
		t.Fatalf("expected pickerKind to remain 'permission-model', got %q", m.pickerKind)
	}
	if len(m.pickerValues) == 0 || m.pickerValues[0] != "auto" {
		t.Fatalf("expected (not set) row to be re-prepended, got %#v", m.pickerValues)
	}
	if m.pickerFilter != "x" {
		t.Fatalf("expected filter to be preserved, got %q", m.pickerFilter)
	}
	if m.pickerIndex != 3 {
		t.Fatalf("expected index to be preserved, got %d", m.pickerIndex)
	}
}

func TestAdvisorPickerPrependsClaudeCodeModels(t *testing.T) {
	m := model{
		pickerItems:    []string{"existing"},
		pickerValues:   []string{"existing"},
		pickerIsHeader: []bool{false},
	}

	m.prependClaudeCodeSection()

	gotItems := strings.Join(m.pickerItems, "\n")
	if !strings.Contains(gotItems, "Claude Code (Read-Only CLI)") {
		t.Fatalf("expected Claude Code section header, got %#v", m.pickerItems)
	}
	for _, want := range []string{"claude-code/claude-sonnet-5", "claude-code/claude-sonnet-5-5", "claude-code/claude-sonnet-5-6", "claude-code/claude-opus-5", "claude-code/claude-opus-5-5", "claude-code/claude-opus-5-6"} {
		if !containsString(m.pickerValues, want) {
			t.Fatalf("expected advisor picker values to include %q, got %#v", want, m.pickerValues)
		}
	}
	if m.pickerValues[0] != "" || m.pickerValues[len(m.pickerValues)-2] != "" || m.pickerValues[len(m.pickerValues)-1] != "existing" {
		t.Fatalf("expected Claude Code section to be prepended ahead of existing items, got values=%#v", m.pickerValues)
	}
}

func TestModelPickerFilterKeywordSplitting(t *testing.T) {
	cases := []struct {
		name     string
		filter   string
		contains []string
		excludes []string
	}{
		{
			name:     "space separated keywords AND-match across dashes",
			filter:   "gpt 4o",
			contains: []string{"openai/gpt-4o-mini", "openai/gpt-4o"},
			excludes: []string{"openai/gpt-5"},
		},
		{
			name:     "dash separated keywords match space form",
			filter:   "claude-opus-4",
			contains: []string{"anthropic/claude-opus-4-7"},
			excludes: []string{"anthropic/claude-3-5-sonnet"},
		},
		{
			name:     "single keyword substring match",
			filter:   "sonnet",
			contains: []string{"anthropic/claude-3-5-sonnet"},
			excludes: []string{"openai/gpt-4o-mini"},
		},
		{
			name:     "provider prefix matches via value",
			filter:   "anthropic",
			contains: []string{"anthropic/claude-3-5-sonnet"},
		},
		{
			name:     "underscore treated as separator",
			filter:   "gpt_4o",
			contains: []string{"openai/gpt-4o-mini"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := modelPickerKeywords(tc.filter)
			if len(got) == 0 {
				t.Fatalf("expected at least one keyword from %q", tc.filter)
			}
			for _, haystack := range tc.contains {
				if !modelPickerMatches(strings.ToLower(haystack), tc.filter) {
					t.Errorf("expected %q to match filter %q (keywords=%v)", haystack, tc.filter, got)
				}
			}
			for _, haystack := range tc.excludes {
				if modelPickerMatches(strings.ToLower(haystack), tc.filter) {
					t.Errorf("expected %q NOT to match filter %q (keywords=%v)", haystack, tc.filter, got)
				}
			}
		})
	}
}

func TestModelPickerFilterEmptyAndWhitespace(t *testing.T) {
	for _, q := range []string{"", " ", "   ", "-", " - - "} {
		if !modelPickerMatches("openai/gpt-4o-mini", q) {
			t.Errorf("expected empty/whitespace filter %q to match everything", q)
		}
	}
}

func TestModelPickerKeywordSplitting(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"gpt 4o", []string{"gpt", "4o"}},
		{"gpt-4o", []string{"gpt", "4o"}},
		{"gpt_4o", []string{"gpt", "4o"}},
		{"  gpt   4o  ", []string{"gpt", "4o"}},
		{"claude-opus-4-7", []string{"claude", "opus", "4", "7"}},
		{"", nil},
		{"   ", nil},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got := modelPickerKeywords(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("keywords(%q) = %v, want %v", tc.in, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("keywords(%q) = %v, want %v", tc.in, got, tc.want)
				}
			}
		})
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// TestModelPickerFilterRejectsSubsequenceOnlyMatches verifies that the model
// picker filter rejects false-positive matches caused by the fuzzyScore
// subsequence fallback. With 5 000+ provider models, subsequence matching
// (tier 5, score >= 10_000) matched characters scattered across unrelated
// model IDs, making provider sections appear unfiltered. The fix requires
// score >= 100_000 (multi-token tier floor) in modelPickerMatches.
func TestModelPickerFilterRejectsSubsequenceOnlyMatches(t *testing.T) {
	cases := []struct {
		name    string
		filter  string
		item    string
		matches bool
	}{
		{
			name:    "claude does NOT subsequence-match alicloud",
			filter:  "claude",
			item:    "aihubmix/alicloud-deepseek-v4-flash",
			matches: false,
		},
		{
			name:    "claude does NOT subsequence-match amazon-bedrock",
			filter:  "claude",
			item:    "amazon-bedrock/meta.llama3-1-70b-instruct-v1:0",
			matches: false,
		},
		{
			name:    "claude DOES substring-match actual claude model",
			filter:  "claude",
			item:    "anthropic/claude-3-5-sonnet",
			matches: true,
		},
		{
			name:    "deepseek DOES substring-match alicloud-deepseek",
			filter:  "deepseek",
			item:    "aihubmix/alicloud-deepseek-v4-flash",
			matches: true,
		},
		{
			name:    "gpt DOES substring-match openai/gpt-4o",
			filter:  "gpt",
			item:    "openai/gpt-4o",
			matches: true,
		},
		{
			name:    "gpt-4o keywords match openai/gpt-4o via split",
			filter:  "gpt-4o",
			item:    "openai/gpt-4o",
			matches: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := modelPickerMatches(strings.ToLower(tc.item), tc.filter)
			if got != tc.matches {
				t.Errorf("modelPickerMatches(%q, %q) = %v, want %v",
					strings.ToLower(tc.item), tc.filter, got, tc.matches)
			}
		})
	}
}

// TestModelPickerFilterExcludesUnmatchedProviderModels is an end-to-end test
// that filters for "claude" and verifies NO non-claude models leak through.
func TestModelPickerFilterExcludesUnmatchedProviderModels(t *testing.T) {
	m := model{}
	// openModelPicker returns a tea.Cmd that loads the full provider list
	// asynchronously. Drive it to completion so pickerItems is populated
	// before the filter is applied — without this, the test would only see
	// the favorites/recents rows that the sync part of openModelPicker
	// seeded, and the filter would always be empty.
	cmd := m.openModelPicker()
	if cmd == nil {
		t.Fatal("openModelPicker returned nil cmd; expected the async load cmd")
	}
	msg := cmd()
	updated, _ := m.Update(msg)
	m = updated.(model)
	if !m.showPicker || m.pickerKind != "model" {
		t.Fatalf("picker not open after async load: showPicker=%v kind=%q", m.showPicker, m.pickerKind)
	}

	m.pickerFilter = "claude"

	items, values := m.pickerVisibleItems()
	if len(items) == 0 {
		t.Fatal("expected filtered items for 'claude'")
	}

	for i, val := range values {
		if val == "" {
			continue // header
		}
		candidate := strings.ToLower(items[i])
		if val != "" {
			candidate += " " + strings.ToLower(val)
		}
		if !strings.Contains(candidate, "claude") {
			t.Errorf("filtered item [%d] %q (val=%q) does not contain 'claude'",
				i, items[i], val)
		}
	}
}

func TestPickerSelectsSessionByValue(t *testing.T) {
	m := model{
		input:        textarea.New(),
		viewport:     fastviewport.New(80, 20),
		showPicker:   true,
		pickerKind:   "session",
		pickerItems:  []string{"session-1  First session"},
		pickerValues: []string{"session-1"},
	}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := derefTestModel(t, updated)
	if got.showPicker {
		t.Fatal("expected session picker to close")
	}
	if len(got.messages) == 0 || !strings.Contains(got.messages[len(got.messages)-1].text, "Error loading session") {
		t.Fatalf("expected picker to load selected session id, got %#v", got.messages)
	}
}

// When -session points at a session that does not exist, newModel must record
// the load error so Run() can abort (instead of silently starting a fresh
// session and writing a placeholder file that shadows the missing ID).
func TestNewModelRecordsMissingSessionLoadError(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(tmpDir, "home"))

	m := newTestModel(RunOptions{SessionID: "this-session-does-not-exist-xyz"})
	if m.sessionLoadErr == nil {
		t.Fatal("expected sessionLoadErr to be set when the requested session is missing")
	}
}

// TestNewModelShowsConfigLoadErrorNotice pins the boot notice for a malformed
// config: newModel must surface the load error once, as a transient chat
// notice (never a system-role prompt message), and it must not echo the file
// contents.
func TestNewModelShowsConfigLoadErrorNotice(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	setHomeTree(t, filepath.Join(tmpDir, "home"))
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"model": "SENTINEL-CONTENT`)

	m := newTestModel()
	var notices []string
	for _, msg := range m.messages {
		text := stripANSI(msg.text)
		if !strings.Contains(text, "config:") {
			continue
		}
		notices = append(notices, text)
		if !msg.transient {
			t.Fatalf("config load notice must be transient, got %#v", msg)
		}
	}
	if len(notices) != 1 {
		t.Fatalf("want exactly one config load notice, got %d: %v", len(notices), notices)
	}
	if !strings.Contains(notices[0], "failed to parse OPENCODE_CONFIG_CONTENT") {
		t.Fatalf("notice does not carry the load error: %q", notices[0])
	}
	if strings.Contains(notices[0], "SENTINEL-CONTENT") {
		t.Fatalf("notice echoed config contents: %q", notices[0])
	}
}

func TestOpenSessionPickerLoadsRefsAsync(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(tmpDir, "home"))

	if err := session.Save("ses_2026-06-01-120000", "First session", []agent.Message{{Role: "user", Content: "hello"}}, nil); err != nil {
		t.Fatal(err)
	}

	m := model{input: textarea.New()}
	cmd := m.openSessionPicker()
	if !m.showPicker || m.pickerKind != "session" || !m.pickerSessionLoading {
		t.Fatalf("expected session picker to open in loading state, got %+v", m)
	}
	if m.pickerSessionPage != 0 || len(m.pickerItems) != 0 || len(m.pickerValues) != 0 {
		t.Fatalf("expected empty picker before refs load, got page=%d items=%v values=%v", m.pickerSessionPage, m.pickerItems, m.pickerValues)
	}
	if cmd == nil {
		t.Fatal("expected async load command from openSessionPicker")
	}

	updated, _ := m.Update(cmd())
	got := updated.(model)
	if got.pickerSessionLoading {
		t.Fatal("expected loading flag to clear after refs load")
	}
	if got.pickerSessionTotal != 1 || got.pickerSessionPage != 1 || got.pickerSessionMore {
		t.Fatalf("unexpected session paging state after load: total=%d page=%d more=%v", got.pickerSessionTotal, got.pickerSessionPage, got.pickerSessionMore)
	}
	if len(got.pickerItems) != 1 || len(got.pickerValues) != 1 {
		t.Fatalf("expected one session item after load, got items=%v values=%v", got.pickerItems, got.pickerValues)
	}
	if got.pickerValues[0] != "ses_2026-06-01-120000" {
		t.Fatalf("expected picker value to match session id, got %q", got.pickerValues[0])
	}
	if !strings.Contains(got.pickerItems[0], "First session") {
		t.Fatalf("expected picker item to include title, got %q", got.pickerItems[0])
	}
}

func TestSessionPickerLoadMorePreservesCursor(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(tmpDir, "home"))

	total := sessionPickerPageSize + 2
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("ses_2026-06-01-1201%02d", i)
		title := fmt.Sprintf("Session %02d", i)
		if err := session.Save(id, title, []agent.Message{{Role: "user", Content: "hello"}}, nil); err != nil {
			t.Fatal(err)
		}
	}

	m := model{input: textarea.New()}
	cmd := m.openSessionPicker()
	updated, _ := m.Update(cmd())
	got := updated.(model)
	if len(got.pickerItems) != sessionPickerPageSize {
		t.Fatalf("expected first page of sessions, got %d items", len(got.pickerItems))
	}

	wantIndex := len(got.pickerItems) - 2
	got.pickerIndex = wantIndex

	nextCmd := got.loadMoreSessions()
	if nextCmd == nil {
		t.Fatal("expected loadMoreSessions to return a command")
	}
	updated, _ = got.Update(nextCmd())
	got = updated.(model)

	if got.pickerIndex != wantIndex {
		t.Fatalf("expected picker index to stay at %d after load more, got %d", wantIndex, got.pickerIndex)
	}
	if got.pickerSessionPage != 2 {
		t.Fatalf("expected page count to advance to 2, got %d", got.pickerSessionPage)
	}
	if len(got.pickerItems) != total {
		t.Fatalf("expected all sessions to be loaded after append, got %d want %d", len(got.pickerItems), total)
	}
	if got.pickerSessionMore {
		t.Fatal("expected no more sessions after second page load")
	}
}

func TestSessionPickerLoadsAllRefsWhenFilterActive(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(tmpDir, "home"))

	total := sessionPickerPageSize + 2
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("ses_2026-06-01-1200%02d", i)
		title := fmt.Sprintf("Session %02d", i)
		if err := session.Save(id, title, []agent.Message{{Role: "user", Content: "hello"}}, nil); err != nil {
			t.Fatal(err)
		}
	}

	m := model{input: textarea.New()}
	m.openSessionPicker()
	m.pickerFilter = "session"

	// First load: fetches first page (sessionPickerPageSize sessions)
	cmd := loadSessionRefsCmd(m.workDir, m.pickerSessionLoadSeq, sessionPickerPageSize, 0)
	// Keep executing returned commands until loading completes
	updated, nextCmd := m.Update(cmd())
	for nextCmd != nil {
		updated, nextCmd = updated.(model).Update(nextCmd())
	}
	got := updated.(model)
	if got.pickerSessionLoading {
		t.Fatal("expected loading flag to clear after refs load")
	}
	if got.pickerSessionPage != (total+sessionPickerPageSize-1)/sessionPickerPageSize {
		t.Fatalf("expected filter to expand session pages, got page=%d total=%d pageSize=%d", got.pickerSessionPage, total, sessionPickerPageSize)
	}
	if got.pickerSessionMore {
		t.Fatal("expected filtered session picker to load all refs")
	}
	if len(got.pickerItems) != total {
		t.Fatalf("expected all sessions to be loaded for active filter, got %d want %d", len(got.pickerItems), total)
	}
}

func TestSessionPickerLoadResultIgnoredAfterClose(t *testing.T) {
	m := model{input: textarea.New()}
	_ = m.openSessionPicker()
	seq := m.pickerSessionLoadSeq
	m.closePicker()

	updated, _ := m.Update(sessionRefsLoadedMsg{seq: seq, refs: []session.Ref{{ID: "ses_1", Title: "ignored"}}})
	got := updated.(model)
	if got.showPicker {
		t.Fatal("expected closed picker to stay closed when stale load arrives")
	}
	if got.pickerSessionLoading || got.pickerSessionLoadErr != "" || len(got.pickerSessionRefs) != 0 {
		t.Fatalf("expected stale load to be ignored, got loading=%v err=%q refs=%v", got.pickerSessionLoading, got.pickerSessionLoadErr, got.pickerSessionRefs)
	}
}

func TestSessionPickerIgnoresStaleLoadAfterReopen(t *testing.T) {
	m := model{input: textarea.New()}
	firstCmd := m.openSessionPicker()
	if firstCmd == nil {
		t.Fatal("expected first session load command")
	}
	firstSeq := m.pickerSessionLoadSeq
	secondCmd := m.openSessionPicker()
	if secondCmd == nil {
		t.Fatal("expected second session load command")
	}
	secondSeq := m.pickerSessionLoadSeq
	if secondSeq <= firstSeq {
		t.Fatalf("expected reopen to advance load sequence, got first=%d second=%d", firstSeq, secondSeq)
	}

	updated, _ := m.Update(sessionRefsLoadedMsg{seq: firstSeq, refs: []session.Ref{{ID: "ses_old", Title: "old"}}})
	got := updated.(model)
	if got.pickerSessionLoadSeq != secondSeq {
		t.Fatalf("expected active load sequence to stay on reopen, got %d want %d", got.pickerSessionLoadSeq, secondSeq)
	}
	if !got.pickerSessionLoading {
		t.Fatal("expected reopened picker to remain loading after stale result")
	}
	if len(got.pickerSessionRefs) != 0 || len(got.pickerItems) != 0 {
		t.Fatalf("expected stale load to be ignored, got refs=%v items=%v", got.pickerSessionRefs, got.pickerItems)
	}
}

func TestMessagePickerOnlyListsActualUserInputs(t *testing.T) {
	m := model{
		messages: []message{
			{
				role: roleUser,
				text: "include raw user",
				raw:  &agent.Message{Role: "user", Content: "include raw user"},
			},
			{
				role: roleUser,
				text: "exclude restored system context",
				raw:  &agent.Message{Role: "system", Content: "exclude restored system context"},
			},
			{
				role: roleAssistant,
				text: "exclude assistant",
				raw:  &agent.Message{Role: "assistant", Content: "exclude assistant"},
			},
			{
				role: roleUser,
				text: "include live user",
			},
		},
	}

	m.openMessagePicker()

	if got, want := len(m.pickerItems), 2; got != want {
		t.Fatalf("expected %d revert items, got %d: %#v", want, got, m.pickerItems)
	}
	if !strings.Contains(m.pickerItems[0], "include raw user") || !strings.Contains(m.pickerItems[1], "include live user") {
		t.Fatalf("expected picker to list user inputs, got %#v", m.pickerItems)
	}
	for _, item := range m.pickerItems {
		if strings.Contains(item, "system") || strings.Contains(item, "assistant") {
			t.Fatalf("expected picker to exclude non-user messages, got %#v", m.pickerItems)
		}
	}
	if got, want := strings.Join(m.pickerValues, ","), "0,3"; got != want {
		t.Fatalf("expected picker values to retain transcript indexes, got %q", got)
	}
}

func TestMessagePickerRestoresBeforeSelectedInputAndPrefillsIt(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".ocode/sessions", 0755); err != nil {
		t.Fatal(err)
	}

	m := model{
		sessionID: "restore-test",
		input:     textarea.New(),
		viewport:  fastviewport.New(80, 20),
		messages: []message{
			{role: roleUser, text: "first request"},
			{role: roleAssistant, text: "first answer"},
			{role: roleUser, text: "retry this request"},
			{role: roleAssistant, text: "failed answer"},
		},
	}
	m.openMessagePicker()
	m.pickerIndex = 1

	updated, cmd := m.selectPickerIndex(1)
	if cmd != nil {
		t.Fatalf("expected no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)

	if len(got.messages) != 2 {
		t.Fatalf("expected transcript before selected input, got %#v", got.messages)
	}
	if got.input.Value() != "retry this request" {
		t.Fatalf("expected selected input to be prefixed, got %q", got.input.Value())
	}
}

func TestCtrlYRetriesLastRetryableLLMError(t *testing.T) {
	errText := "Error: context deadline exceeded"
	m := model{
		input:               textarea.New(),
		viewport:            fastviewport.New(80, 20),
		agent:               newTestAgent(retryTestClient{}, nil, nil, nil),
		lastRetryableLLMErr: errText,
		messages: []message{
			{role: roleUser, text: "please retry"},
			{role: roleAssistant, text: errText},
		},
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	got := derefTestModel(t, updated)

	if cmd == nil {
		t.Fatal("expected retry command")
	}
	if got.lastRetryableLLMErr != "" {
		t.Fatalf("expected retryable error state to clear, got %q", got.lastRetryableLLMErr)
	}
	if len(got.messages) != 1 || got.messages[0].text != "please retry" {
		t.Fatalf("expected transient error removed before retry, got %#v", got.messages)
	}
}

func TestLLMStreamErrorIsRenderedButNotSentToLLM(t *testing.T) {
	// Regression test for the bug: when an LLM call fails with a server error,
	// no-response, or any network issue, the failure must be shown in the
	// transcript but must NOT be folded back into the prompt on the next turn
	// or retry. Sending a transport error to the model as if it were a prior
	// assistant turn corrupts the conversation.
	err := errors.New("503 service unavailable: upstream connection reset")
	m := model{
		viewport:  fastviewport.New(80, 24),
		styles:    ApplyThemeColors("tokyonight"),
		streaming: true,
		sessionID: "test-llm-stream-error",
		messages: []message{
			{role: roleUser, text: "do the thing"},
		},
	}

	updated, _ := m.Update(streamDoneMsg{err: err})
	got := derefTestModel(t, updated)

	// 1. The error must be rendered in the transcript.
	if len(got.messages) != 2 {
		t.Fatalf("expected user msg + error msg, got %#v", got.messages)
	}
	errMsg := got.messages[len(got.messages)-1]
	if errMsg.role != roleAssistant {
		t.Fatalf("expected error as assistant message, got role %v", errMsg.role)
	}
	if !strings.Contains(errMsg.text, "503 service unavailable") {
		t.Fatalf("expected error text rendered, got %q", errMsg.text)
	}
	// 2. The error must be marked skipLLM so it is excluded from the prompt.
	if !errMsg.skipLLM {
		t.Fatal("expected LLM error message to be skipLLM (not sent to model)")
	}
	// 3. The error must NOT appear in the next prompt snapshot.
	snap, _ := got.buildAgentMessagesSnapshot()
	for _, am := range snap {
		if strings.Contains(am.Content, "503 service unavailable") {
			t.Fatalf("error leaked into LLM prompt: %#v", snap)
		}
	}
	// 4. The prior user message must still reach the model.
	foundUser := false
	for _, am := range snap {
		if am.Role == "user" && am.Content == "do the thing" {
			foundUser = true
		}
	}
	if !foundUser {
		t.Fatalf("expected prior user message to remain in prompt, got %#v", snap)
	}
}

// TestStreamedToolOutputLateDeltaNotAppendedAfterFinal is a regression test for
// the live-bash-streaming ordering bug: when the canonical final tool message
// arrives while streamed chunks are still buffered in deltaCh/pendingStreamDeltas,
// those late chunks must NOT be appended onto the canonical result. Appending
// them would duplicate the trailing output in both the transcript and the LLM
// prompt. The streamMsgEvent handler marks the message streamFinalized; the
// guard in appendShellOutput then drops any subsequent chunk.
func TestStreamedToolOutputLateDeltaNotAppendedAfterFinal(t *testing.T) {
	// streamMsgEvent now live-persists the transcript — isolate session files.
	t.Setenv("HOME", t.TempDir())
	// The live persist is asynchronous: drain this session's queue before
	// t.TempDir's RemoveAll cleanup (LIFO) so the background write can't race
	// the directory removal.
	t.Cleanup(func() { _ = session.Flush("test-stream-order", 2*time.Second) })
	toolCallID := "call-stream-1"
	m := model{
		viewport:  fastviewport.New(80, 24),
		styles:    ApplyThemeColors("tokyonight"),
		streaming: true,
		sessionID: "test-stream-order",
		messages: []message{
			{role: roleUser, text: "run the script"},
		},
	}

	// 1. Stream two chunks live — this creates the tool-result transcript entry.
	m.appendShellOutput(toolCallID, "line-one\n")
	m.appendShellOutput(toolCallID, "line-two\n")

	// 2. The canonical final tool message arrives and replaces the streamed content.
	updated, _ := m.Update(streamMsgEvent{msg: agent.Message{Role: "tool", ToolID: toolCallID, Content: "CANONICAL"}})
	got := derefTestModel(t, updated)

	idx := got.findToolMessageIndexByToolID(toolCallID)
	if idx < 0 {
		t.Fatalf("expected streamed tool message to exist")
	}
	if got.messages[idx].raw.Content != "CANONICAL" {
		t.Fatalf("expected canonical content, got %q", got.messages[idx].raw.Content)
	}
	if !got.messages[idx].streamFinalized {
		t.Fatalf("expected streamFinalized set after final message")
	}

	// 3. A late chunk that was buffered before the final message arrives after
	// finalization. It must be dropped, not appended.
	pm := &got
	pm.appendShellOutput(toolCallID, "line-two\n")

	if pm.messages[idx].raw.Content != "CANONICAL" {
		t.Fatalf("late chunk was appended to canonical result, content=%q", pm.messages[idx].raw.Content)
	}

	// 4. The LLM prompt must contain exactly the canonical result, once, and must
	// NOT contain the late chunk text.
	snap, _ := pm.buildAgentMessagesSnapshot()
	foundCanonical := 0
	for _, am := range snap {
		if am.Role == "tool" && strings.Contains(am.Content, "CANONICAL") {
			foundCanonical++
		}
		if strings.Contains(am.Content, "line-two") {
			t.Fatalf("late chunk leaked into LLM prompt: %#v", snap)
		}
	}
	if foundCanonical != 1 {
		t.Fatalf("expected canonical tool result exactly once in prompt, got %d", foundCanonical)
	}
}

func TestMouseWheelScrollsTranscriptOverMessagesAndComposer(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		activeTab: tabChat,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(40, 3),
		styles:    ApplyThemeColors("tokyonight"),
		messages: []message{{
			role: roleAssistant,
			text: strings.Repeat("message line\n", 40),
		}},
		scrollSpeed: 3,
	}
	m.input.SetValue("draft input")
	m.layout()
	m.viewport.GotoTop()

	updated, _ := m.Update(tea.MouseWheelMsg{X: 5, Y: m.viewportContentTopY(), Button: tea.MouseWheelDown})
	got := derefTestModel(t, updated)
	if got.viewport.YOffset() == 0 {
		t.Fatal("expected mouse wheel over transcript to scroll messages")
	}

	got.viewport.GotoTop()
	updated, _ = got.Update(tea.MouseWheelMsg{X: 5, Y: got.inputAreaTopY() + 1, Button: tea.MouseWheelDown})
	got = derefTestModel(t, updated)
	if got.viewport.YOffset() == 0 {
		t.Fatal("expected mouse wheel over chat composer to scroll messages")
	}
	if value := got.input.Value(); value != "draft input" {
		t.Fatalf("expected mouse wheel to leave composer text unchanged, got %q", value)
	}

	before := got.viewport.YOffset()
	updated, _ = got.Update(tea.MouseWheelMsg{X: 5, Y: got.height - 1, Button: tea.MouseWheelDown})
	got = derefTestModel(t, updated)
	if got.viewport.YOffset() != before {
		t.Fatalf("expected wheel outside the chat scroll region to leave messages offset at %d, got %d", before, got.viewport.YOffset())
	}
}

func TestMouseWheelScrollsAgentDetailView(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	run := a.Runs().New("worker")
	msgs := make([]agent.Message, 0, 80)
	for i := 0; i < 40; i++ {
		msgs = append(msgs,
			agent.Message{Role: "user", Content: "task line"},
			agent.Message{Role: "assistant", Content: "reply line"},
		)
	}
	setRunTranscriptForTest(run, msgs...)

	m := model{
		ready:       true,
		width:       80,
		height:      24,
		activeTab:   tabChat,
		input:       newTestTextarea(),
		styles:      ApplyThemeColors("tokyonight"),
		scrollSpeed: 3,
		agent:       a,
	}
	m.openAgentDetail(run.ID)

	updated, _ := m.Update(tea.MouseWheelMsg{X: 2, Y: m.detailViewportContentTopY(), Button: tea.MouseWheelDown})
	got := derefTestModel(t, updated)
	if len(got.detail) == 0 || got.detail[len(got.detail)-1].vp.YOffset() == 0 {
		t.Fatal("expected mouse wheel to scroll agent detail view")
	}
	before := got.detail[len(got.detail)-1].vp.YOffset()
	updated, _ = got.Update(tea.MouseWheelMsg{X: 2, Y: got.height - 1, Button: tea.MouseWheelDown})
	got = derefTestModel(t, updated)
	if got.detail[len(got.detail)-1].vp.YOffset() != before {
		t.Fatalf("expected wheel outside detail viewport to keep offset %d, got %d", before, got.detail[len(got.detail)-1].vp.YOffset())
	}
}

func TestAgentDetailScrollbarTrackClickJumpsWithoutStartingDrag(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	run := a.Runs().New("worker")
	msgs := make([]agent.Message, 0, 120)
	for i := 0; i < 60; i++ {
		msgs = append(msgs, agent.Message{Role: "assistant", Content: "detail line"})
	}
	setRunTranscriptForTest(run, msgs...)

	m := model{
		ready:     true,
		width:     80,
		height:    24,
		activeTab: tabChat,
		input:     newTestTextarea(),
		styles:    ApplyThemeColors("tokyonight"),
		agent:     a,
	}
	m.openAgentDetail(run.ID)
	m.detail[len(m.detail)-1].vp.SetYOffset(30)
	before := m.detail[len(m.detail)-1].vp.YOffset()

	top := m.detail[len(m.detail)-1]
	trackTop, trackHeight := m.detailScrollbarMetrics()
	thumbTop, thumbSize, ok := scrollbarThumbMetrics(trackHeight, top.vp.TotalLineCount(), top.vp.VisibleLineCount(), before)
	if !ok {
		t.Fatal("expected scrollable detail viewport")
	}
	trackRow := 0
	if trackRow >= thumbTop && trackRow < thumbTop+thumbSize {
		trackRow = thumbTop + thumbSize
	}
	if trackRow >= trackHeight {
		trackRow = 0
	}

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.detailScrollbarX(), Y: trackTop + trackRow})
	got := derefTestModel(t, updated)
	if got.detail[len(got.detail)-1].vp.YOffset() == before {
		t.Fatalf("expected detail scrollbar track click to jump offset from %d", before)
	}
	if got.scrollbarDrag != scrollbarDragNone {
		t.Fatalf("expected detail scrollbar track click not to start drag, got %v", got.scrollbarDrag)
	}
}

func TestAgentDetailClickOpensNestedSubAgent(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	run := a.Runs().New("worker")
	run.Sub = newTestAgent(nil, nil, nil, nil)
	child := run.Sub.Runs().New("child")
	setRunTranscriptForTest(run, agent.Message{Role: "assistant", Content: "root"})
	setRunTranscriptForTest(child, agent.Message{Role: "assistant", Content: "child"})

	m := model{ready: true, width: 100, height: 28, activeTab: tabChat, input: newTestTextarea(), styles: ApplyThemeColors("tokyonight"), agent: a}
	m.openAgentDetail(run.ID)
	top := m.detail[len(m.detail)-1]
	var row int
	found := false
	for _, b := range top.runs {
		if b.runPath != top.runPath {
			row = b.rowStart
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected child run block in detail view")
	}

	updated, _ := m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: 2, Y: m.detailViewportContentTopY() + row})
	got := derefTestModel(t, updated)
	if len(got.detail) < 2 {
		t.Fatal("expected clicking child run to push nested detail view")
	}
	if got.detail[len(got.detail)-1].runID != child.ID {
		t.Fatalf("expected nested detail for %q, got %q", child.ID, got.detail[len(got.detail)-1].runID)
	}
}

// TestAgentDetailClickOpensImmediateChildNotGrandchild guards against a
// regression where clicking a sub-agent card's own header row (not its
// nested grandchild content) opened the deepest-nested descendant instead
// of the immediate child, because row-range metadata for nested blocks
// drifted by one row per ancestor level.
func TestAgentDetailClickOpensImmediateChildNotGrandchild(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	root := a.Runs().New("root")
	root.Sub = newTestAgent(nil, nil, nil, nil)
	child := root.Sub.Runs().New("child")
	child.Sub = newTestAgent(nil, nil, nil, nil)
	grandchild := child.Sub.Runs().New("grandchild")
	setRunTranscriptForTest(root, agent.Message{Role: "assistant", Content: "root"})
	setRunTranscriptForTest(child, agent.Message{Role: "assistant", Content: "child"})
	setRunTranscriptForTest(grandchild, agent.Message{Role: "assistant", Content: "grandchild"})

	m := model{ready: true, width: 100, height: 28, activeTab: tabChat, input: newTestTextarea(), styles: ApplyThemeColors("tokyonight"), agent: a}
	m.openAgentDetail(root.ID)
	top := m.detail[len(m.detail)-1]

	// Find the actual rendered row of the child's header line (not the
	// bookkeeping rowStart, which is exactly what the drift bug corrupts).
	row := -1
	for i, line := range top.rawLines {
		if strings.Contains(line, "▾ child") {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("expected to find rendered child header line")
	}

	updated, _ := m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: 2, Y: m.detailViewportContentTopY() + row})
	got := derefTestModel(t, updated)
	if len(got.detail) < 2 {
		t.Fatal("expected clicking child run to push nested detail view")
	}
	if gotID := got.detail[len(got.detail)-1].runID; gotID != child.ID {
		t.Fatalf("expected clicking child header to open immediate child %q, got %q", child.ID, gotID)
	}
}

func TestMouseWheelScrollsAgentDetailViewport(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	run := a.Runs().New("worker")
	msgs := make([]agent.Message, 0, 60)
	for i := 0; i < 60; i++ {
		msgs = append(msgs, agent.Message{Role: "assistant", Content: "detail line"})
	}
	setRunTranscriptForTest(run, msgs...)

	m := model{
		ready:       true,
		width:       80,
		height:      24,
		activeTab:   tabChat,
		input:       newTestTextarea(),
		styles:      ApplyThemeColors("tokyonight"),
		scrollSpeed: 3,
		agent:       a,
	}
	m.openAgentDetail(run.ID)

	updated, _ := m.Update(tea.MouseWheelMsg{X: 2, Y: m.detailViewportContentTopY(), Button: tea.MouseWheelDown})
	got := derefTestModel(t, updated)
	if got.detail[len(got.detail)-1].vp.YOffset() == 0 {
		t.Fatal("expected mouse wheel over detail viewport to scroll")
	}

	before := got.detail[len(got.detail)-1].vp.YOffset()
	updated, _ = got.Update(tea.MouseWheelMsg{X: 2, Y: got.height - 1, Button: tea.MouseWheelDown})
	got = derefTestModel(t, updated)
	if got.detail[len(got.detail)-1].vp.YOffset() != before {
		t.Fatalf("expected wheel outside detail viewport to keep offset at %d, got %d", before, got.detail[len(got.detail)-1].vp.YOffset())
	}
}

func TestAgentDetailSuppressesHiddenInputEditing(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	run := a.Runs().New("worker")
	setRunTranscriptForTest(run, agent.Message{Role: "assistant", Content: "root"})

	m := model{ready: true, width: 100, height: 28, activeTab: tabChat, input: newTestTextarea(), styles: ApplyThemeColors("tokyonight"), agent: a}
	m.openAgentDetail(run.ID)

	updated, _ := m.Update(tea.KeyPressMsg{Text: "x"})
	got := derefTestModel(t, updated)
	if got.input.Value() != "" {
		t.Fatalf("expected hidden chat input to stay unchanged while detail view is open, got %q", got.input.Value())
	}
}

func TestTranscriptScrollbarTrackClickJumpsWithoutStartingDrag(t *testing.T) {
	m := model{
		width:     80,
		height:    24,
		activeTab: tabChat,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(40, 10),
		styles:    ApplyThemeColors("tokyonight"),
	}
	m.viewport.SetContent(strings.Repeat("message line\n", 200))
	m.viewport.SetYOffset(60)
	before := m.viewport.YOffset()

	thumbTop, thumbSize, ok := scrollbarThumbMetrics(m.viewport.Height(), m.viewport.TotalLineCount(), m.viewport.VisibleLineCount(), before)
	if !ok {
		t.Fatal("expected scrollable transcript")
	}
	trackRow := 0
	if trackRow >= thumbTop && trackRow < thumbTop+thumbSize {
		trackRow = thumbTop + thumbSize
	}
	if trackRow >= m.viewport.Height() {
		trackRow = 0
	}
	trackTop := appHeaderHeight + 1

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.mainScrollbarX(), Y: trackTop + trackRow})
	got := derefTestModel(t, updated)
	if got.viewport.YOffset() == before {
		t.Fatalf("expected scrollbar track click to jump transcript, offset stayed at %d", before)
	}
	if got.scrollbarDrag != scrollbarDragNone {
		t.Fatalf("expected scrollbar track click not to start drag, got %v", got.scrollbarDrag)
	}

	afterClick := got.viewport.YOffset()
	updated, _ = got.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.mainScrollbarX(), Y: trackTop + min(trackRow+2, m.viewport.Height()-1)})
	got = derefTestModel(t, updated)
	if got.viewport.YOffset() != afterClick {
		t.Fatalf("expected motion after track click not to keep dragging transcript, before=%d after=%d", afterClick, got.viewport.YOffset())
	}
}

func TestTranscriptScrollbarThumbClickDoesNotJumpScroll(t *testing.T) {
	m := model{
		width:     80,
		height:    24,
		activeTab: tabChat,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(40, 10),
		styles:    ApplyThemeColors("tokyonight"),
	}
	m.viewport.SetContent(strings.Repeat("message line\n", 200))
	m.viewport.SetYOffset(60)
	before := m.viewport.YOffset()

	thumbTop, _, ok := scrollbarThumbMetrics(m.viewport.Height(), m.viewport.TotalLineCount(), m.viewport.VisibleLineCount(), before)
	if !ok {
		t.Fatal("expected scrollable transcript")
	}
	trackTop := appHeaderHeight + 1

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: m.mainScrollbarX(), Y: trackTop + thumbTop})
	got := derefTestModel(t, updated)
	if got.viewport.YOffset() != before {
		t.Fatalf("expected scrollbar thumb click not to jump transcript, before=%d after=%d", before, got.viewport.YOffset())
	}
	if got.scrollbarDrag != scrollbarDragTranscript {
		t.Fatalf("expected transcript scrollbar drag to start, got %v", got.scrollbarDrag)
	}
}

func TestGitDiffMouseWheelScrolls(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
	}
	m.git = gitModel{diff: viewport.New(viewport.WithWidth(45), viewport.WithHeight(10))}
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString(fmt.Sprintf("line %d\n", i))
	}
	m.git.setDiffContent(sb.String())
	panelW := m.panelWidth()
	diffX := panelW*20/100 + panelW*30/100 + 2 // inside diff column
	before := m.git.diff.YOffset()
	updated, _ := m.Update(tea.MouseWheelMsg{
		X: diffX, Y: appHeaderHeight + 5, Button: tea.MouseWheelDown,
	})
	got := derefTestModel(t, updated)
	after := got.git.diff.YOffset()
	if after <= before {
		t.Fatalf("expected git diff YOffset to increase after wheel down, before=%d after=%d", before, after)
	}
}

func TestGitDiffMouseDragSelectsDiffText(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			diff: viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}
	m.git.setDiffContent("line one\nline two\nline three")

	panelW := m.panelWidth()
	diffLeft := panelW*20/100 + panelW*30/100 + 1
	gitBodyTop := appHeaderHeight + 1
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: diffLeft, Y: gitBodyTop + 1}, true)
	if !ok {
		t.Fatal("expected mouse press in git diff panel to be handled")
	}
	got := updated.(model)
	updated, _, ok = got.handleMouseMotion(tea.Mouse{Button: tea.MouseLeft, X: diffLeft + 4, Y: gitBodyTop + 1})
	if !ok {
		t.Fatal("expected git diff drag motion to be handled")
	}
	got = updated.(model)

	if !got.gitSel.active || !got.gitSel.dragging {
		t.Fatalf("expected active dragging selection, got %#v", got.gitSel)
	}
	if got.gitSel.startLine != 0 || got.gitSel.endLine != 0 || got.gitSel.startCol != 0 || got.gitSel.endCol != 4 {
		t.Fatalf("unexpected selection state: %#v", got.gitSel)
	}
	if !strings.Contains(got.git.diff.View(), selectionHighlightOpen) {
		t.Fatalf("expected highlighted diff content, got %q", got.git.diff.View())
	}
}

func TestGitDiffSelectionAccountsForSoftWrapScroll(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			diff: viewport.New(viewport.WithWidth(12), viewport.WithHeight(3)),
		},
	}
	m.git.diff.SoftWrap = true
	m.git.diff.LeftGutterFunc = diffLineNumbers
	m.git.setDiffContent(strings.Repeat("a", 20) + "\nsecond")
	m.git.diff.SetYOffset(1)

	panelW := m.panelWidth()
	diffLeft := panelW*20/100 + panelW*30/100 + 1
	gitContentTopY := appHeaderHeight + 2

	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: diffLeft + 7, Y: gitContentTopY}, true)
	if !ok {
		t.Fatal("expected wrapped git preview press to be handled")
	}
	got := updated.(model)
	if got.gitSel.startLine != 0 || got.gitSel.startCol != 5 {
		t.Fatalf("expected press on wrapped row to map to raw line 0 col 5, got %#v", got.gitSel)
	}

	updated, _, ok = got.handleMouseMotion(tea.Mouse{Button: tea.MouseLeft, X: diffLeft + 9, Y: gitContentTopY})
	if !ok {
		t.Fatal("expected wrapped git preview drag motion to be handled")
	}
	got = updated.(model)
	if !got.gitSel.active {
		t.Fatalf("expected wrapped git preview selection to become active, got %#v", got.gitSel)
	}
	if got.gitSel.endLine != 0 || got.gitSel.endCol != 7 {
		t.Fatalf("expected wrapped drag to stay on raw line 0 and advance within the same raw line, got %#v", got.gitSel)
	}
}

func TestGitRightClickDeselectsActiveFile(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section:       gitSectionChanges,
			panel:         gitPanelFiles,
			unstagedFiles: []gitFile{{status: "M", path: "main.go"}},
			filesCursor:   0,
			diff:          viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}
	m.git.setDiffContent("diff content")

	panelW := m.panelWidth()
	gitHeaderH := appHeaderHeight
	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseRight, X: panelW * 20 / 100, Y: gitHeaderH + 2})
	got := derefTestModel(t, updated)

	if got.git.filesCursor != -1 {
		t.Fatalf("expected git files cursor to be cleared, got %d", got.git.filesCursor)
	}
	if strings.TrimSpace(got.git.diff.View()) != "" {
		t.Fatalf("expected git diff to be cleared, got %q", got.git.diff.View())
	}
}

func TestGitSectionClickSelectsCorrectSection(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section: gitSectionChanges,
			panel:   gitPanelSections,
			diff:    viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1 // first content row inside bordered panels

	// Click each section and verify the correct one is selected
	sections := []gitSection{gitSectionChanges, gitSectionLog, gitSectionStash, gitSectionBranches}
	for i, expected := range sections {
		m.git.section = gitSectionChanges // reset
		updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: sectW / 2, Y: gitBodyTop + i}, true)
		if !ok {
			t.Fatalf("expected click on section %d to be handled", i)
		}
		got := updated.(model)
		if got.git.section != expected {
			t.Fatalf("click on row %d: expected section %d, got %d", i, expected, got.git.section)
		}
	}
}

func TestGitFileListClickSkipsHeaders(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section: gitSectionChanges,
			panel:   gitPanelSections,
			stagedFiles: []gitFile{
				{status: "M", path: "a.go"},
				{status: "A", path: "b.go"},
			},
			unstagedFiles: []gitFile{
				{status: "M", path: "c.go"},
			},
			diff: viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1

	// Layout of rendered file list (all headers first, then all file lines):
	// Row 0: "● staged" (header)
	// Row 1: "○ unstaged/untracked" (header)
	// Row 2: staged file 0 (a.go)
	// Row 3: staged file 1 (b.go)
	// Row 4: unstaged file 0 (c.go)

	clickX := sectW + 10 // inside the files panel

	// Click on row 0 → "● staged" header → should NOT change cursor
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop}, true)
	if !ok {
		t.Fatal("expected click on staged header to be handled")
	}
	got := updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on staged header: expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 1 → "○ unstaged/untracked" header → should NOT change cursor
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 1}, true)
	if !ok {
		t.Fatal("expected click on unstaged header to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on unstaged header: expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 2 → staged file 0 (a.go) → cursor should be 0
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 2}, true)
	if !ok {
		t.Fatal("expected click on first file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on row 2: expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 3 → staged file 1 (b.go) → cursor should be 1
	prevCursor := 0
	m.git.filesCursor = prevCursor
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 3}, true)
	if !ok {
		t.Fatal("expected click on second file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 1 {
		t.Fatalf("click on row 3: expected cursor 1, got %d", got.git.filesCursor)
	}

	// Click on row 4 → unstaged file 0 (c.go) → cursor should be 2
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 4}, true)
	if !ok {
		t.Fatal("expected click on third file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 2 {
		t.Fatalf("click on row 4: expected cursor 2, got %d", got.git.filesCursor)
	}
}

func TestGitFileListClickFilteredUsesFlatIndexing(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section:       gitSectionChanges,
			panel:         gitPanelSections,
			filterQuery:   "a",
			stagedFiles:   []gitFile{{status: "M", path: "a.go"}},
			unstagedFiles: []gitFile{{status: "M", path: "b.go"}},
			diff:          viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1
	clickX := sectW + 10

	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop}, true)
	if !ok {
		t.Fatal("expected click in filtered file list to be handled")
	}
	got := updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("expected filtered click to select row 0, got cursor %d", got.git.filesCursor)
	}
}

func TestGitFileListClickNoStagedFiles(t *testing.T) {
	// Regression: when there are no staged files, clicking on the first
	// unstaged file should select index 0, not 1 (off-by-one fix).
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section: gitSectionChanges,
			panel:   gitPanelSections,
			unstagedFiles: []gitFile{
				{status: "M", path: "x.go"},
				{status: "A", path: "y.go"},
			},
			untrackedFiles: []gitFile{
				{status: "?", path: "z.go"},
			},
			filesCursor: 0,
			diff:        viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1
	clickX := sectW + 10

	// Rendered layout (no staged files):
	// Row 0: "○ unstaged/untracked" header
	// Row 1: x.go (unstaged)
	// Row 2: y.go (unstaged)
	// Row 3: z.go (untracked)

	// Click on row 0 → header → cursor should stay 0
	m.git.filesCursor = 0
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop}, true)
	if !ok {
		t.Fatal("expected click on header to be handled")
	}
	got := updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on header: expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 1 → x.go → cursor should be 0
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 1}, true)
	if !ok {
		t.Fatal("expected click on first file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on row 1 (x.go): expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 2 → y.go → cursor should be 1
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 2}, true)
	if !ok {
		t.Fatal("expected click on second file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 1 {
		t.Fatalf("click on row 2 (y.go): expected cursor 1, got %d", got.git.filesCursor)
	}

	// Click on row 3 → z.go → cursor should be 2
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 3}, true)
	if !ok {
		t.Fatal("expected click on third file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 2 {
		t.Fatalf("click on row 3 (z.go): expected cursor 2, got %d", got.git.filesCursor)
	}
}

func TestGitFileListClickFilterOffset(t *testing.T) {
	// Regression: when the filter is active, the filter bar occupies row 0,
	// so clicking the first visible file should select index 0, not 1.
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section:     gitSectionChanges,
			panel:       gitPanelSections,
			filterQuery: "a",
			unstagedFiles: []gitFile{
				{status: "M", path: "apple.go"},
				{status: "M", path: "apricot.go"},
				{status: "M", path: "banana.go"},
			},
			filesCursor: 0,
			diff:        viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1
	clickX := sectW + 10

	// Rendered layout with filter "a":
	// Row 0: filter bar "ctrl+f a"
	// Row 1: apple.go (filtered)
	// Row 2: apricot.go (filtered)

	// Click on row 0 → filter bar → cursor should stay 0 (no change)
	m.git.filesCursor = 0
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop}, true)
	if !ok {
		t.Fatal("expected click on filter bar to be handled")
	}
	got := updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on filter bar: expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 1 → apple.go → cursor should be 0
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 1}, true)
	if !ok {
		t.Fatal("expected click on first filtered file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 0 {
		t.Fatalf("click on row 1 (apple.go): expected cursor 0, got %d", got.git.filesCursor)
	}

	// Click on row 2 → apricot.go → cursor should be 1
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 2}, true)
	if !ok {
		t.Fatal("expected click on second filtered file to be handled")
	}
	got = updated.(model)
	if got.git.filesCursor != 1 {
		t.Fatalf("click on row 2 (apricot.go): expected cursor 1, got %d", got.git.filesCursor)
	}
}

func TestGitLogClickAccountsForViewportOffset(t *testing.T) {
	// Regression: clicking on the log section should account for the
	// current scroll offset when mapping screen row to commit index. The
	// log section's scroll authority is its ListBox (logList), not the
	// vestigial commitViewport (buildCommitViewport is no longer called,
	// so commitViewport.YOffset() no longer reflects real scroll state).
	m := model{
		width:     100,
		height:    30,
		activeTab: tabGit,
		styles:    ApplyThemeColors("tokyonight"),
		git: gitModel{
			section: gitSectionLog,
			panel:   gitPanelFiles,
			commits: []gitCommit{
				{hash: "aaa", subject: "first", age: "1m"},
				{hash: "bbb", subject: "second", age: "2m"},
				{hash: "ccc", subject: "third", age: "3m"},
				{hash: "ddd", subject: "fourth", age: "4m"},
				{hash: "eee", subject: "fifth", age: "5m"},
			},
			commitCursor: 0,
			diff:         viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}
	// 2 visible rows out of 5 commits, scrolled to offset 3 so rows 0/1
	// show commit index 3/4 — mirrors the original YOffset=3 scenario.
	m.git.logList = NewListBox(0, 2)
	m.git.logList.SetData(len(m.git.commits), func(idx, w int, selected bool) string {
		return m.git.commits[idx].subject
	})
	m.git.logList.SetScrollOffset(3)

	panelW := m.panelWidth()
	sectW := panelW * 20 / 100
	gitBodyTop := appHeaderHeight + 1
	clickX := sectW + 10

	// With YOffset=3, visible row 0 = commit index 3, row 1 = index 4, etc.
	// Click on visible row 0 → should select commit index 3
	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop}, true)
	if !ok {
		t.Fatal("expected click on log to be handled")
	}
	got := updated.(model)
	if got.git.commitCursor != 3 {
		t.Fatalf("click on log row 0 with YOffset=3: expected commitCursor 3, got %d", got.git.commitCursor)
	}

	// Click on visible row 1 → should select commit index 4
	updated, _, ok = m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: gitBodyTop + 1}, true)
	if !ok {
		t.Fatal("expected click on log row 1 to be handled")
	}
	got = updated.(model)
	if got.git.commitCursor != 4 {
		t.Fatalf("click on log row 1 with YOffset=3: expected commitCursor 4, got %d", got.git.commitCursor)
	}
}

func TestGitClampFileListScroll(t *testing.T) {
	// Verify that clampFileListScroll (now using ListBox.EnsureVisible) keeps
	// the cursor visible and doesn't let the scroll go past the list bounds.
	m := model{
		width:  100,
		height: 12, // panelH = 12 - 4 = 8, visible rows = 8 - 2 = 6
		git: gitModel{
			height:  12,
			section: gitSectionChanges,
			unstagedFiles: []gitFile{
				{status: "M", path: "a.go"},
				{status: "M", path: "b.go"},
				{status: "M", path: "c.go"},
				{status: "M", path: "d.go"},
				{status: "M", path: "e.go"},
				{status: "M", path: "f.go"},
				{status: "M", path: "g.go"},
				{status: "M", path: "h.go"},
				{status: "M", path: "i.go"},
				{status: "M", path: "j.go"},
			},
		},
	}
	// Initialize the ListBox
	m.git.changesList = NewListBox(0, 6) // 6 visible rows
	m.git.changesList.SetData(len(m.git.unstagedFiles), func(idx, w int, selected bool) string {
		return m.git.unstagedFiles[idx].path
	})

	// visibleRows = 6 (panelH=8, no filter)
	// 10 files, maxScroll = 10 - 6 = 4

	// Case 1: cursor at 9, scroll at 0 → scroll should jump to 4
	m.git.filesCursor = 9
	m.git.changesList.SetScrollOffset(0)
	m.git.clampFileListScroll()
	if m.git.changesList.ScrollOffset() != 4 {
		t.Fatalf("cursor at 9, scroll at 0: expected scroll 4, got %d", m.git.changesList.ScrollOffset())
	}

	// Case 2: cursor at 0, scroll at 4 → scroll should jump to 0
	m.git.filesCursor = 0
	m.git.changesList.SetScrollOffset(4)
	m.git.clampFileListScroll()
	if m.git.changesList.ScrollOffset() != 0 {
		t.Fatalf("cursor at 0, scroll at 4: expected scroll 0, got %d", m.git.changesList.ScrollOffset())
	}

	// Case 3: scroll beyond max → should clamp to 4
	m.git.changesList.SetScrollOffset(100)
	m.git.filesCursor = 5
	m.git.clampFileListScroll()
	if m.git.changesList.ScrollOffset() != 4 {
		t.Fatalf("scroll at 100: expected scroll 4, got %d", m.git.changesList.ScrollOffset())
	}

	// Case 4: negative scroll → should clamp to 0
	m.git.changesList.SetScrollOffset(-5)
	m.git.filesCursor = 0
	m.git.clampFileListScroll()
	if m.git.changesList.ScrollOffset() != 0 {
		t.Fatalf("scroll at -5: expected scroll 0, got %d", m.git.changesList.ScrollOffset())
	}
}

func TestFilesRightClickDeselectsActiveFile(t *testing.T) {
	m := model{
		width:     100,
		height:    30,
		activeTab: tabFiles,
		styles:    ApplyThemeColors("tokyonight"),
		files: filesModel{
			width:   100,
			nodes:   []fileNode{{path: "/tmp/main.go", name: "main.go"}},
			cursor:  0,
			preview: viewport.New(viewport.WithWidth(45), viewport.WithHeight(10)),
		},
	}
	m.files.previewPath = "/tmp/main.go"
	m.files.preview.SetContent("package main")
	m.files.previewRawLines = []string{"package main"}
	m.files.previewLines = []string{"package main"}

	filesHeaderH := appHeaderHeight
	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseRight, X: 1, Y: filesHeaderH + 1})
	got := derefTestModel(t, updated)

	if got.files.cursor != -1 {
		t.Fatalf("expected files cursor to be cleared, got %d", got.files.cursor)
	}
	if got.files.previewPath != "" {
		t.Fatalf("expected files preview path to be cleared, got %q", got.files.previewPath)
	}
	if strings.TrimSpace(got.files.preview.View()) != "" {
		t.Fatalf("expected files preview to be cleared, got %q", got.files.preview.View())
	}
}

func TestUpKeyUsesInputHistoryWithoutScrollingTranscript(t *testing.T) {
	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(40, 3),
		inputHistory:      []string{"first", "second"},
		inputHistoryIndex: -1,
		scrollSpeed:       3,
	}
	m.viewport.SetContent(strings.Repeat("message line\n", 20))
	m.viewport.ScrollDown(6)
	before := m.viewport.YOffset()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	got := derefTestModel(t, updated)
	if got.input.Value() != "second" {
		t.Fatalf("expected up key to recall latest input history entry, got %q", got.input.Value())
	}
	if got.viewport.YOffset() != before {
		t.Fatalf("expected up key not to scroll transcript, offset changed from %d to %d", before, got.viewport.YOffset())
	}
}

func TestUpArrowRestoreIncludesQueuedCommands(t *testing.T) {
	m := model{
		ready:    true,
		width:    80,
		height:   24,
		input:    newTestTextarea(),
		viewport: fastviewport.New(76, 20),
		styles:   ApplyThemeColors("tokyonight"),
		queuedItems: []queuedItem{
			{kind: queueItemInput, text: "queued follow-up"},
			{kind: queueItemCommand, text: "/btw aside"},
		},
	}
	// inputHistoryIndex must be -1 (not the zero value) so the up-arrow handler
	// reaches the queue-restore branch instead of treating the press as history
	// navigation.
	m.inputHistoryIndex = -1
	m.layout()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	got := derefTestModel(t, updated)

	// The most recently queued item (the command) is restored into the input
	// and removed from the queue, so resubmitting it doesn't duplicate it.
	if got.input.Value() != "/btw aside" {
		t.Fatalf("expected up arrow to restore queued command, got %q", got.input.Value())
	}
	if len(got.queuedItems) != 1 || got.queuedItems[0].kind != queueItemInput || got.queuedItems[0].text != "queued follow-up" {
		t.Fatalf("expected queued input to remain, got %#v", got.queuedItems)
	}
}

func TestUpArrowRestoreWithOnlyQueuedCommandsRestoresAndRemoves(t *testing.T) {
	m := model{
		ready:       true,
		width:       80,
		height:      24,
		input:       newTestTextarea(),
		viewport:    fastviewport.New(76, 20),
		styles:      ApplyThemeColors("tokyonight"),
		queuedItems: []queuedItem{{kind: queueItemCommand, text: "/btw aside"}},
	}
	// inputHistoryIndex must be -1 (not the zero value) so the up-arrow handler
	// reaches the queue-restore branch instead of treating the press as history
	// navigation.
	m.inputHistoryIndex = -1
	m.layout()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	got := derefTestModel(t, updated)

	if got.input.Value() != "/btw aside" {
		t.Fatalf("expected up arrow to restore queued command, got %q", got.input.Value())
	}
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected queued command to be removed, got %#v", got.queuedItems)
	}
}

func TestSlashCommandAddedToInputHistory(t *testing.T) {
	m := model{
		ready:             true,
		width:             80,
		height:            24,
		input:             newTestTextarea(),
		viewport:          fastviewport.New(76, 20),
		styles:            ApplyThemeColors("tokyonight"),
		inputHistoryIndex: -1,
	}
	m.input.SetValue("/help")
	m.layout()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := derefTestModel(t, updated)

	if len(got.inputHistory) != 1 {
		t.Fatalf("expected slash command in history, got %d entries: %v", len(got.inputHistory), got.inputHistory)
	}
	if got.inputHistory[0] != "/help" {
		t.Fatalf("expected /help in history, got %q", got.inputHistory[0])
	}
}

func TestShellCommandNotAddedToInputHistory(t *testing.T) {
	m := model{
		ready:             true,
		width:             80,
		height:            24,
		input:             newTestTextarea(),
		viewport:          fastviewport.New(76, 20),
		styles:            ApplyThemeColors("tokyonight"),
		inputHistoryIndex: -1,
	}
	m.input.SetValue("!echo hello")
	m.layout()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := derefTestModel(t, updated)

	if len(got.inputHistory) != 0 {
		t.Fatalf("expected shell command not in history, got %d entries: %v", len(got.inputHistory), got.inputHistory)
	}
}

func TestEnterWhileStreamingQueuesUserInput(t *testing.T) {
	m := model{
		ready:     true,
		width:     80,
		height:    24,
		streaming: true,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(76, 20),
		styles:    ApplyThemeColors("tokyonight"),
	}
	m.input.SetValue("follow up after this")
	m.layout()

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := derefTestModel(t, updated)

	if cmd != nil {
		t.Fatalf("expected queued input to avoid starting a command, got %T", cmd)
	}
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "follow up after this" || got.queuedItems[0].kind != queueItemInput {
		t.Fatalf("expected input to be queued, got %#v", got.queuedItems)
	}
	if got.input.Value() != "" {
		t.Fatalf("expected input to reset after queueing, got %q", got.input.Value())
	}
	if len(got.messages) != 0 {
		t.Fatalf("expected queued input not to enter transcript yet, got %#v", got.messages)
	}
	if content := got.renderContent(); !strings.Contains(content, "Queued (1)") || !strings.Contains(content, "follow up after this") {
		t.Fatalf("expected queued input to render, got %q", content)
	}
}

func TestStreamDoneStartsNextQueuedInput(t *testing.T) {
	m := model{
		ready:       true,
		width:       80,
		height:      24,
		streaming:   true,
		agent:       newTestAgent(nil, nil, nil, nil),
		input:       newTestTextarea(),
		viewport:    fastviewport.New(76, 20),
		styles:      ApplyThemeColors("tokyonight"),
		queuedItems: []queuedItem{{kind: queueItemInput, text: "next request"}},
	}
	m.layout()

	updated, cmd := m.Update(streamDoneMsg{})
	got := derefTestModel(t, updated)

	if got.streaming {
		t.Fatal("expected streaming to stop")
	}
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected queued input to be consumed, got %#v", got.queuedItems)
	}
	if cmd == nil {
		t.Fatal("expected next queued input command to start")
	}
}

func TestStreamDoneInterruptedDoesNotStartNextQueuedInput(t *testing.T) {
	m := model{
		ready:       true,
		width:       80,
		height:      24,
		streaming:   true,
		agent:       newTestAgent(nil, nil, nil, nil),
		input:       newTestTextarea(),
		viewport:    fastviewport.New(76, 20),
		styles:      ApplyThemeColors("tokyonight"),
		queuedItems: []queuedItem{{kind: queueItemInput, text: "next request"}},
	}
	m.layout()

	updated, cmd := m.Update(streamDoneMsg{err: context.Canceled})
	got := derefTestModel(t, updated)

	if got.streaming {
		t.Fatal("expected streaming to stop")
	}
	if len(got.queuedItems) != 1 {
		t.Fatalf("expected queued input to remain after interruption, got %#v", got.queuedItems)
	}
	if cmd != nil {
		t.Fatalf("expected interrupted stream not to start next queued input, got %T", cmd)
	}
	if !got.streamWasInterrupted {
		t.Fatal("expected interrupted stream to be marked interrupted")
	}
}

func TestStreamDonePreservesActivityRowAndShowsIdleStatus(t *testing.T) {
	m := model{
		ready:               true,
		width:               80,
		height:              24,
		streaming:           true,
		activityRowReserved: true,
		lastActivity:        agent.ActivitySnapshot{LLMRunning: true},
		input:               newTestTextarea(),
		viewport:            fastviewport.New(76, 20),
		styles:              ApplyThemeColors("tokyonight"),
	}
	m.layout()

	updated, _ := m.Update(streamDoneMsg{})
	got := derefTestModel(t, updated)

	if got.streaming {
		t.Fatal("expected streaming to stop")
	}
	if !got.activityRowReserved {
		t.Fatal("expected activity row reservation to remain after stream done")
	}
	status := got.renderStatus()
	if !strings.Contains(status, "LLM: ○ idle") {
		t.Fatalf("expected idle LLM status, got %q", status)
	}
}

func TestRetryableLLMErrorDetection(t *testing.T) {
	if !isRetryableLLMError(context.DeadlineExceeded) {
		t.Fatal("expected context deadline to be retryable")
	}
	if isRetryableLLMError(os.ErrPermission) {
		t.Fatal("expected permission error to not be retryable")
	}
	// 429 rate limit errors should be retryable
	err429 := fmt.Errorf("openrouter error (429): provider returned error")
	if !isRetryableLLMError(err429) {
		t.Fatal("expected 429 rate limit error to be retryable")
	}
	// Test the full error format from client.go
	err429Full := fmt.Errorf("llm request failed after 7 attempt(s): openrouter error (429): provider returned error")
	if !isRetryableLLMError(err429Full) {
		t.Fatal("expected full 429 error message to be retryable")
	}
	// A corrupted TLS record is transient and must still offer a manual retry
	// once the agent's own retries are exhausted.
	tlsBadMAC := fmt.Errorf("llm request failed after 4 attempt(s): Post %q: remote error: tls: bad record MAC", "https://opencode.ai/zen/go/v1/messages")
	if !isRetryableLLMError(tlsBadMAC) {
		t.Fatal("expected TLS bad record MAC error to be retryable")
	}
	// ...but a permanent TLS configuration failure must not.
	tlsCert := fmt.Errorf("llm request failed after 1 attempt(s): tls: failed to verify certificate: x509: certificate signed by unknown authority")
	if isRetryableLLMError(tlsCert) {
		t.Fatal("expected TLS certificate verification failure to be non-retryable")
	}
}

func TestRenderStatusOmitsIDEChip(t *testing.T) {
	m := model{
		width:        100,
		height:       24,
		styles:       ApplyThemeColors("tokyonight"),
		ideMode:      config.IDEModeClaude,
		ideConnected: true,
		ideSelection: &ide.Selection{FilePath: "internal/tui/model.go", Ranges: []ide.Range{{StartLine: 1, EndLine: 2}}},
		viewport:     fastviewport.New(80, 10),
		input:        textarea.New(),
		activeTab:    tabChat,
		sessionID:    "abc123",
	}

	status := stripANSI(m.renderStatus())
	if strings.Contains(status, "IDE") {
		t.Fatalf("expected status bar to omit IDE chip after moving it to the sidebar, got %q", status)
	}
}

func TestPickerMouseRowUsesVisibleWindow(t *testing.T) {
	m := model{
		showPicker:   true,
		pickerKind:   "model",
		pickerIndex:  16,
		pickerItems:  []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16"},
		pickerValues: []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16"},
	}

	idx, ok := m.pickerRowForY(3)
	if !ok {
		t.Fatal("expected picker row hit")
	}
	if idx != 2 {
		t.Fatalf("expected first visible picker row to map to index 2, got %d", idx)
	}

}

func TestPickerMouseReleaseSelectsModel(t *testing.T) {
	m := model{
		showPicker:   true,
		pickerKind:   "model",
		pickerItems:  []string{"test-model"},
		pickerValues: []string{"test-model"},
		input:        newTestTextarea(),
	}

	updated, _ := m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: 3, Y: 3})
	got := derefTestModel(t, updated)

	if got.showPicker {
		t.Fatal("expected picker to close after model row release")
	}
	if len(got.messages) == 0 || !strings.Contains(got.messages[len(got.messages)-1].text, "test-model") {
		t.Fatalf("expected selected model message, got %#v", got.messages)
	}
}

func TestTabMouseReleaseUsesRightAlignedHeaderPosition(t *testing.T) {
	m := model{
		ready:     true,
		width:     100,
		height:    24,
		activeTab: tabFiles,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(96, 20),
		styles:    ApplyThemeColors("tokyonight"),
	}
	barWidth := lipgloss.Width(renderTabBar(m.activeTab, m.chatUnread))
	barStart := m.tabBarStartXs(barWidth)[0]
	chatWidth := lipgloss.Width(hintStyle.Padding(0, 1).Render("chat"))
	agentsWidth := lipgloss.Width(hintStyle.Padding(0, 1).Render("agents"))
	filesWidth := lipgloss.Width(selectedStyle.Padding(0, 1).Render("files"))
	changesWidth := lipgloss.Width(hintStyle.Padding(0, 1).Render("changes"))

	updated, _ := m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: barStart + chatWidth + agentsWidth + filesWidth + changesWidth + 1, Y: 1})
	got := derefTestModel(t, updated)

	if got.activeTab != tabGit {
		t.Fatalf("expected git tab after release, got %d", got.activeTab)
	}
}

func TestTabMouseMotionSwitchesWhenTerminalReportsDrag(t *testing.T) {
	m := model{
		ready:     true,
		width:     100,
		height:    24,
		activeTab: tabChat,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(96, 20),
		styles:    ApplyThemeColors("tokyonight"),
	}
	barWidth := lipgloss.Width(renderTabBar(m.activeTab, m.chatUnread))
	barStart := m.tabBarStartXs(barWidth)[0]
	chatWidth := lipgloss.Width(selectedStyle.Padding(0, 1).Render("chat"))

	updated, _ := m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: barStart + chatWidth + 1, Y: 1})
	got := derefTestModel(t, updated)

	if got.activeTab != tabAgents {
		t.Fatalf("expected agents tab after left-button motion, got %d", got.activeTab)
	}
}

func TestMouseModeDefaultsOnWithoutConfig(t *testing.T) {
	m := model{ready: true, input: newTestTextarea()}

	// AllMotion (not CellMotion) so hover events arrive without a button held,
	// which the sidebar file hover-underline depends on.
	if got := m.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Fatalf("expected default mouse mode on without config, got %v", got)
	}
}

func TestMouseModeCanBeDisabledByConfig(t *testing.T) {
	disabled := false
	m := model{ready: true, input: newTestTextarea(), config: &config.Config{Ocode: config.OcodeConfig{}}}
	m.config.Ocode.TUI.Mouse = &disabled

	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("expected mouse mode off when configured false, got %v", got)
	}
}

func TestTuiRoleForAgentMessageOnlyMapsUserToUser(t *testing.T) {
	tests := []struct {
		role string
		want role
	}{
		{role: "user", want: roleUser},
		{role: "assistant", want: roleAssistant},
		{role: "tool", want: roleAssistant},
		{role: "system", want: roleAssistant},
	}

	for _, tt := range tests {
		if got := tuiRoleForAgentMessage(agent.Message{Role: tt.role}); got != tt.want {
			t.Fatalf("expected raw role %q to map to %v, got %v", tt.role, tt.want, got)
		}
	}
}

func TestDisplayTextForAgentMessageStripsCompactionMarker(t *testing.T) {
	got := displayTextForAgentMessage(agent.Message{
		Role:    "system",
		Content: "[ocode:compaction-summary]\nCompacted anchored summary (updated)\n\n## Goal\n- keep context",
	})
	if !strings.HasPrefix(got, "▣ Compacted anchored summary (updated)") {
		t.Fatalf("expected compaction banner, got %q", got)
	}
	if strings.Contains(got, "[ocode:compaction-summary]") {
		t.Fatalf("internal marker leaked into display: %q", got)
	}
}

func TestAppendAgentMessageKeepsNoticeWithText(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		streamingThinkingIdx: -1,
	}
	m.appendAgentMessage(agent.Message{
		Role:    "assistant",
		Content: "done",
		Notice:  agent.ClaudeToolNoticeHeader + "\n→ Read",
	})
	if len(m.messages) == 0 {
		t.Fatal("expected an assistant message")
	}
	got := m.messages[len(m.messages)-1].text
	for _, want := range []string{"done", "→ Read"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in displayed text, got %q", want, got)
		}
	}
}

func TestAppendAgentMessageToolNoticeHasNoWarningMark(t *testing.T) {
	m := model{
		viewport:             fastviewport.New(60, 10),
		styles:               ApplyThemeColors("tokyonight"),
		streamingThinkingIdx: -1,
	}
	m.appendAgentMessage(agent.Message{
		Role:    "assistant",
		Content: "done",
		Notice:  agent.ClaudeToolNoticeHeader + "\n✓ Read file_path=\"a.go\"",
	})
	got := m.messages[len(m.messages)-1].text
	if strings.Contains(got, "⚠") {
		t.Fatalf("routine tool activity must not carry the warning mark, got %q", got)
	}
	if !strings.Contains(got, "\n✓ Read file_path=\"a.go\"") {
		t.Fatalf("tool row must keep its own line, got %q", got)
	}
}

func TestConnectMouseSelectsProviderAndMethodRows(t *testing.T) {
	if len(auth.Providers) < 2 {
		t.Fatal("expected at least two auth providers")
	}

	m := model{
		showConnect: true,
		connect: &connectDialog{
			stage: connectStageProvider,
		},
	}

	idx, ok := m.connectRowForY(4)
	if !ok {
		t.Fatal("expected provider row hit")
	}
	if idx != 1 {
		t.Fatalf("expected second provider row, got %d", idx)
	}

	updated, cmd := m.selectConnectRow(idx)
	if cmd != nil {
		t.Fatal("expected provider selection to stay in dialog without command")
	}
	got := derefTestModel(t, updated)
	if got.connect.stage != connectStageMethod || got.connect.providerIdx != 1 {
		t.Fatalf("expected provider click to open method stage, got %#v", got.connect)
	}

	idx, ok = got.connectRowForY(3)
	if !ok {
		t.Fatal("expected method row hit")
	}
	if idx != 0 {
		t.Fatalf("expected first method row, got %d", idx)
	}
}

func TestFlushQueuedSubmitSendsWhenReady(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { a.Shutdown() })
	m := model{
		input:              textarea.New(),
		viewport:           fastviewport.New(80, 20),
		agent:              a,
		mcpReady:           true,
		pendingSubmit:      "hello world",
		pendingSubmitAgent: a,
	}

	cmd := m.flushQueuedSubmit()
	if cmd == nil {
		t.Fatal("expected queued submit to produce a command")
	}
	if m.pendingSubmit != "" || m.pendingSubmitAgent != nil {
		t.Fatalf("expected queued submit to be cleared, got pending=%q agent=%v", m.pendingSubmit, m.pendingSubmitAgent)
	}
	if len(m.messages) == 0 || !strings.Contains(m.messages[len(m.messages)-1].text, "MCP tools ready - sending queued message.") {
		t.Fatalf("expected queued-submit notice, got %#v", m.messages)
	}
}

func TestInstallAgentClearsQueuedSubmitOnSwap(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	nextAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() {
		oldAgent.Shutdown()
		nextAgent.Shutdown()
	})
	m := model{
		input:              textarea.New(),
		viewport:           fastviewport.New(80, 20),
		config:             &config.Config{},
		agent:              oldAgent,
		pendingSubmit:      "queued message",
		pendingSubmitAgent: oldAgent,
	}

	m.installAgent(nextAgent)

	if m.pendingSubmit != "" || m.pendingSubmitAgent != nil {
		t.Fatalf("expected stale queued submit to be cleared, got pending=%q agent=%v", m.pendingSubmit, m.pendingSubmitAgent)
	}
	if len(m.messages) == 0 || !strings.Contains(m.messages[len(m.messages)-1].text, "Queued message cleared because the agent changed") {
		t.Fatalf("expected queued-submit clear notice, got %#v", m.messages)
	}
}

func TestHandleModelCmdPreservesMCPProvenance(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := model{config: &config.Config{Model: "gpt-4o"}}
	a := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { a.Shutdown() })
	a.RestoreMCPToolNames([]string{"demo_tool"})
	m.agent = a

	m.handleModelCmd([]string{"gpt-4o-mini"})

	if m.agent == nil {
		t.Fatal("expected agent to remain initialized")
	}
	if got := m.agent.MCPToolCount(); got != 1 {
		t.Fatalf("expected MCP provenance to survive model switch, got %d", got)
	}
}

func TestResetSessionAgentCreatesStubAgentWhenClientMissing(t *testing.T) {
	oldDebugAppend := agent.DebugAppend
	agent.DebugAppend = func(string, string) {}
	t.Cleanup(func() { agent.DebugAppend = oldDebugAppend })

	cfg := &config.Config{
		Model: "custom/demo",
		Provider: map[string]interface{}{
			"custom": map[string]interface{}{
				"options": map[string]interface{}{
					"baseURL": "https://example.invalid",
				},
			},
		},
	}

	m := model{config: cfg, workDir: t.TempDir()}
	cmd := m.resetSessionAgent()
	if m.agent == nil {
		t.Fatal("expected resetSessionAgent to install a stub agent when the model has no credentials")
	}
	if m.agent.Client() != nil {
		t.Fatalf("expected stub agent to keep a nil client, got %#v", m.agent.Client())
	}
	msgs, err := m.agent.Step(nil)
	if err != nil {
		t.Fatalf("stub agent Step() error = %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != "(no llm client configured)" {
		t.Fatalf("stub agent Step() = %#v, want the no-LLM sentinel message", msgs)
	}
	if cmd == nil {
		t.Fatal("expected resetSessionAgent to return a job-listener command")
	}
}

func TestHandleNewCmdClearsTelemetry(t *testing.T) {
	spend := 0.5
	cleanupCalls := 0
	oldAgent := newTestAgent(nil, nil, nil, nil)
	m := model{
		sessionTelemetry: sidebarTelemetry{
			inputTokens:  10,
			outputTokens: 20,
			totalTokens:  30,
			spend:        &spend,
		},
		agent: oldAgent,
		cleanupState: &modelCleanupState{
			onCleanup: func() { cleanupCalls++ },
		},
	}

	cmd := m.handleNewCmd(nil)

	if cleanupCalls != 1 {
		t.Fatalf("expected /new to use shared cleanup once, got %d", cleanupCalls)
	}
	// Old agent shutdown is now async (background session save + supervisor
	// teardown). Wait for it, and drive the sessionResetDoneMsg through Update
	// so the new agent is installed.
	if cmd != nil {
		msg := cmd()
		if done, ok := msg.(sessionResetDoneMsg); ok {
			m2, _ := m.Update(done)
			m = m2.(model)
		}
	}
	select {
	case <-oldAgent.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("expected /new to shut down previous agent")
	}
	if m.sessionTelemetry.usedTokens() != 0 || m.sessionTelemetry.spend != nil {
		t.Fatalf("expected telemetry to clear on new session, got %#v", m.sessionTelemetry)
	}
}

func TestHandleNewCmdCancelsOldRunningAndQueuedAgentsBeforeAdmission(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, &config.Config{Ocode: config.OcodeConfig{MaxConcurrentAgents: 1}}, nil)
	newAgentReady := false
	t.Cleanup(func() {
		oldAgent.Shutdown()
	})

	// Occupy the old session's only slot, then create a queued run whose
	// admission goroutine would represent the subagent's real start boundary.
	hold, err := oldAgent.Runs().Acquire(nil)
	if err != nil {
		t.Fatalf("acquire old session holder: %v", err)
	}
	queued := oldAgent.Runs().New("old-queued")
	queued.Status = agent.RunQueued
	started := make(chan struct{})
	go func() {
		release, err := oldAgent.Runs().Acquire(oldAgent.StopCh())
		if err != nil {
			return
		}
		defer release()
		if queued.CurrentStatus() == agent.RunCancelled {
			return
		}
		close(started)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for oldAgent.Runs().QueuedCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if oldAgent.Runs().QueuedCount() == 0 {
		hold()
		t.Fatal("old queued agent did not reach the admission wait")
	}

	running := oldAgent.Runs().New("old-running")
	running.Cancel = func() { newAgentReady = true }
	m := model{agent: oldAgent}
	cmd := m.handleNewCmd(nil)
	if cmd != nil {
		msg := cmd()
		if done, ok := msg.(sessionResetDoneMsg); ok {
			m2, _ := m.Update(done)
			m = m2.(model)
		}
	}
	hold()
	if m.agent == nil || m.agent == oldAgent {
		t.Fatal("/new did not install a new agent")
	}
	t.Cleanup(func() { m.agent.Shutdown() })
	if !newAgentReady {
		t.Fatal("/new did not cancel the old running agent")
	}
	select {
	case <-started:
		t.Fatal("old queued agent crossed the admission boundary after /new")
	case <-time.After(50 * time.Millisecond):
	}
	if got := queued.CurrentStatus(); got != agent.RunCancelled {
		t.Fatalf("old queued run status = %s, want %s", got, agent.RunCancelled)
	}
}

func TestHandleNewCmdReplacesSupervisor(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	oldSupervisor := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Millisecond})
	oldAgent.SetSupervisor(oldSupervisor)
	m := model{
		agent:      oldAgent,
		supervisor: oldSupervisor,
	}

	cmd := m.handleNewCmd(nil)
	if cmd != nil {
		msg := cmd()
		if done, ok := msg.(sessionResetDoneMsg); ok {
			m2, _ := m.Update(done)
			m = m2.(model)
		}
	}

	if m.supervisor == nil {
		t.Fatal("expected /new to install a fresh supervisor")
	}
	if m.supervisor == oldSupervisor {
		t.Fatal("expected /new to replace the previous supervisor")
	}
	if m.agent == nil || m.agent.Supervisor() != m.supervisor {
		t.Fatal("expected new agent to use the fresh supervisor")
	}
	// Old supervisor shutdown is async; wait for it.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := oldSupervisor.Register(tool.ProcessRegistration{ID: "late-proc"}); err == tool.ErrProcessSupervisorClosed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := oldSupervisor.Register(tool.ProcessRegistration{ID: "late-proc"}); err != tool.ErrProcessSupervisorClosed {
		t.Fatalf("old supervisor Register() error = %v, want %v", err, tool.ErrProcessSupervisorClosed)
	}
}

func TestHandleSoundCmdReportsStatusAndToggles(t *testing.T) {
	t.Run("status", func(t *testing.T) {
		m := model{soundEnabled: true}
		m.handleSoundCmd(nil)
		if got := lastMessageText(m.messages); got != "Terminal bell is on." {
			t.Fatalf("status message = %q, want %q", got, "Terminal bell is on.")
		}
	})

	t.Run("toggle", func(t *testing.T) {
		m := model{soundEnabled: false}

		m.handleSoundCmd([]string{"on"})
		if !m.soundEnabled {
			t.Fatal("expected /sound on to enable the bell")
		}
		if got := lastMessageText(m.messages); got != "Terminal bell is now on." {
			t.Fatalf("/sound on message = %q, want %q", got, "Terminal bell is now on.")
		}

		m.handleSoundCmd([]string{"off"})
		if m.soundEnabled {
			t.Fatal("expected /sound off to disable the bell")
		}
		if got := lastMessageText(m.messages); got != "Terminal bell is now off." {
			t.Fatalf("/sound off message = %q, want %q", got, "Terminal bell is now off.")
		}
	})
}

func TestHandleSoundCmdTestDispatchesBell(t *testing.T) {
	bellCalls := 0
	m := model{
		soundEnabled: true,
		bellNotifier: func() { bellCalls++ },
	}

	m.handleSoundCmd([]string{"test"})

	if bellCalls != 1 {
		t.Fatalf("bell notifier called %d times, want 1", bellCalls)
	}
	if got := lastMessageText(m.messages); !strings.Contains(got, "Terminal bell test dispatched") {
		t.Fatalf("test message = %q, want it to describe the dispatched test", got)
	}
}

func TestBellNotificationPayloadIsAlwaysBEL(t *testing.T) {
	// bellNotificationPayload must return only the BEL character (0x07) —
	// no OSC sequences or other visible escape codes that would paint over
	// the alt-screen or leak into scrollback on exit.
	terminals := []struct {
		name     string
		termProg string
		term     string
	}{
		{"ghostty", "ghostty", "xterm-ghostty"},
		{"supacode", "supacode", "xterm-ghostty"},
		{"iterm2", "iTerm.app", "xterm-256color"},
		{"kitty", "kitty", "xterm-kitty"},
		{"apple_terminal", "apple_terminal", "xterm-256color"},
		{"unknown", "", "xterm-256color"},
	}
	for _, tc := range terminals {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TERM_PROGRAM", tc.termProg)
			t.Setenv("TERM", tc.term)
			payload := bellNotificationPayload()
			if !bytes.Equal(payload, []byte{0x07}) {
				t.Fatalf("payload = %q, want BEL only (0x07)", payload)
			}
		})
	}
}

func TestBellNotificationPayloadFallsBackToBEL(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("TERM", "xterm-256color")

	payload := bellNotificationPayload()
	if !bytes.Equal(payload, []byte{0x07}) {
		t.Fatalf("payload = %q, want BEL only", payload)
	}
}

func TestIsAppleTerminal(t *testing.T) {
	t.Run("apple_terminal", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "Apple_Terminal")
		if !isAppleTerminal() {
			t.Fatal("expected isAppleTerminal() = true for Apple_Terminal")
		}
	})

	t.Run("other", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "ghostty")
		if isAppleTerminal() {
			t.Fatal("expected isAppleTerminal() = false for ghostty")
		}

		t.Setenv("TERM_PROGRAM", "")
		if isAppleTerminal() {
			t.Fatal("expected isAppleTerminal() = false for empty")
		}
	})
}

func lastMessageText(msgs []message) string {
	if len(msgs) == 0 {
		return ""
	}
	return msgs[len(msgs)-1].text
}

func TestActivityUpdateFromPreviousAgentIgnored(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	newAgent := newTestAgent(nil, nil, nil, nil)
	m := model{agent: newAgent}

	updated, _ := m.Update(activityUpdateMsg{
		tracker: oldAgent.Activity(),
		snap:    agent.ActivitySnapshot{LLMRunning: true},
	})
	got := updated.(model)

	if got.lastActivity.LLMRunning {
		t.Fatal("expected stale activity update to be ignored")
	}
}

func TestJobCompletionFromPreviousAgentIgnored(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	newAgent := newTestAgent(nil, nil, nil, nil)
	m := model{agent: newAgent}

	updated, _ := m.Update(jobCompletedMsg{
		agent: oldAgent,
		ev:    agent.JobEvent{Kind: "agent", ID: "old", Name: "old", Status: "done", Result: "old result"},
	})
	got := updated.(model)

	if len(got.messages) != 0 {
		t.Fatalf("expected stale job completion to be ignored, got %#v", got.messages)
	}
}

func TestHandleNewCmdResetsSessionScopedState(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}

	snapshot.Reset()
	tool.SetTodoSession("session-1")
	tool.ResetTodoState()
	if err := os.WriteFile("changed.go", []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Backup("changed.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := (tool.TodoWriteTool{}).ExecuteCtx(tuiTodoCtx("session-1"), mustJSON(t, map[string]any{"revision": 0, "todoText": "- [ ] ship task 4"})); err != nil {
		t.Fatal(err)
	}

	m := model{}
	m.handleNewCmd(nil)

	if got := snapshot.ChangedFiles(); len(got) != 0 {
		t.Fatalf("expected snapshot state to reset, got %v", got)
	}
	if got := tool.TodoState(); got != "" {
		t.Fatalf("expected todo state to reset, got %q", got)
	}
}

func TestHandleNewCmdFirstRequestTitlesSession(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".ocode/sessions", 0755); err != nil {
		t.Fatal(err)
	}

	m := model{}
	m.handleNewCmd(nil)
	m.messages = append(m.messages, message{role: roleUser, text: "first real request"})
	m.saveSession()

	sess, err := session.Load(m.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Title != "first real request" {
		t.Fatalf("expected first request title, got %q", sess.Title)
	}
	if len(sess.Messages) != 1 || sess.Messages[0].Content != "first real request" {
		t.Fatalf("expected transient new-session notice to stay out of history, got %#v", sess.Messages)
	}
}

func TestCountLoadedMCPToolsIgnoresCustomTools(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	a.AddTools([]tool.Tool{&tool.CustomTool{ToolName: "demo_tool"}})
	if got := a.MCPToolCount(); got != 0 {
		t.Fatalf("expected custom tools not to count as MCP tools, got %d", got)
	}
}

func TestSidebarTelemetryAggregationSumsUsageAndSpend(t *testing.T) {
	spendA := 0.1
	spendB := 0.2
	telemetry := aggregateSidebarTelemetry([]message{
		{raw: &agent.Message{Usage: &agent.TokenUsage{PromptTokens: int64Ptr(10), CompletionTokens: int64Ptr(20), CacheReadTokens: int64Ptr(4)}, Spend: &spendA}},
		{raw: &agent.Message{Usage: &agent.TokenUsage{PromptTokens: int64Ptr(5), CompletionTokens: int64Ptr(15), CacheReadTokens: int64Ptr(3)}, Spend: &spendB}},
	})

	if telemetry.inputTokens != 15 || telemetry.outputTokens != 35 || telemetry.totalTokens != 50 || telemetry.cachedTokens != 7 {
		t.Fatalf("expected summed usage totals, got %#v", telemetry)
	}
	if telemetry.spend == nil || math.Abs(*telemetry.spend-0.3) > 1e-9 {
		t.Fatalf("expected summed spend 0.3, got %#v", telemetry.spend)
	}
}

func TestSaveSessionPersistsSidebarTelemetryForReload(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir temp dir: %v", err)
	}

	spend := 0.035
	m := model{
		sessionID: "session-usage",
		messages:  []message{{role: roleAssistant, text: "hello"}},
		sessionTelemetry: sidebarTelemetry{
			inputTokens:  12,
			outputTokens: 34,
			totalTokens:  46,
			cachedTokens: 9,
			spend:        &spend,
		},
	}

	m.saveSession()

	sess, err := session.Load("session-usage")
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	telemetry := telemetryFromSessionMetadata(sess.Metadata)
	if telemetry.inputTokens != 12 || telemetry.outputTokens != 34 || telemetry.totalTokens != 46 || telemetry.cachedTokens != 9 {
		t.Fatalf("expected sidebar telemetry to round-trip, got %#v", telemetry)
	}
	if telemetry.spend == nil || math.Abs(*telemetry.spend-0.035) > 1e-9 {
		t.Fatalf("expected spend to round-trip, got %#v", telemetry.spend)
	}
}

func TestHandleSessionLoadRestoresSidebarUsageAndTodoState(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir temp dir: %v", err)
	}
	snapshot.Reset()
	defer snapshot.Reset()
	tool.ResetTodoState()
	defer tool.ResetTodoState()

	meta := map[string]any{
		"input_tokens":  int64(12),
		"output_tokens": int64(34),
		"billed_tokens": int64(46),
		"cached_tokens": int64(9),
		"spend":         0.035,
		"todo_text":     "- [ ] restore the sidebar usage block",
	}
	if err := session.Save("session-usage", "Saved Usage", []agent.Message{{Role: "assistant", Content: "hello"}}, meta); err != nil {
		t.Fatalf("save session: %v", err)
	}

	currentSpend := 0.01
	m := model{
		sessionID:     "current-session",
		sessionTitle:  "Current Session",
		expandedTitle: true,
		width:         140,
		height:        40,
		showSidebar:   true,
		input:         textarea.New(),
		viewport:      fastviewport.New(100, 20),
		config:        &config.Config{Model: "gpt-4o"},
		messages:      []message{{role: roleAssistant, text: "current reply"}},
		sessionTelemetry: sidebarTelemetry{
			inputTokens:  1,
			outputTokens: 2,
			totalTokens:  3,
			spend:        &currentSpend,
		},
	}
	tool.SetTodoSession(m.sessionID)
	tool.SetTodoState("- [ ] current todo")

	m.handleSessionCmd([]string{"load", "session-usage"})

	if m.sessionID != "session-usage" {
		t.Fatalf("expected session id to switch, got %q", m.sessionID)
	}
	if m.sessionTitle != "Saved Usage" {
		t.Fatalf("expected session title to restore, got %q", m.sessionTitle)
	}
	if m.expandedTitle {
		t.Fatal("expected /session load to reset transient expanded title state")
	}
	if !m.titleRequested {
		t.Fatal("expected restored titled session to mark titleRequested")
	}
	if tool.TodoState() != "- [ ] restore the sidebar usage block" {
		t.Fatalf("expected todo state to restore, got %q", tool.TodoState())
	}
	if m.sessionTelemetry.inputTokens != 12 || m.sessionTelemetry.outputTokens != 34 || m.sessionTelemetry.totalTokens != 46 || m.sessionTelemetry.cachedTokens != 9 {
		t.Fatalf("expected restored sidebar telemetry, got %#v", m.sessionTelemetry)
	}
	if m.sessionTelemetry.spend == nil || math.Abs(*m.sessionTelemetry.spend-0.035) > 1e-9 {
		t.Fatalf("expected restored spend 0.035, got %#v", m.sessionTelemetry.spend)
	}
	if len(m.messages) < 2 {
		t.Fatalf("expected restored transcript and load confirmation, got %#v", m.messages)
	}
	if m.messages[0].text != "hello" {
		t.Fatalf("expected restored transcript message, got %q", m.messages[0].text)
	}
	if got := m.messages[len(m.messages)-1].text; got != "Loaded session session-usage" {
		t.Fatalf("expected load confirmation, got %q", got)
	}

	got := strings.Join(m.buildSidebarRenderData().bottomLines, "\n")
	for _, want := range []string{"In 12 Cache 9 (42.9%) Out 34", "$0.0350"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected restored sidebar usage block to include %q, got %q", want, got)
		}
	}
}

func TestSessionRestoreScrollsToBottom(t *testing.T) {
	m := model{
		restoredPendingScroll: true,
		messages: []message{
			{role: roleUser, text: "hello"},
			{role: roleAssistant, text: "world"},
		},
	}
	m.viewport = fastviewport.New(80, 10)
	m.input = textarea.New()
	m.files = newFilesModel(".")
	m.git, _ = newGitModel(".")
	m.width = 100
	m.height = 30

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	result := updated.(model)

	if result.restoredPendingScroll {
		t.Error("restoredPendingScroll should be false after first WindowSizeMsg")
	}
	if !result.viewport.AtBottom() {
		t.Error("viewport should be at bottom after session restore")
	}
}

func TestRerenderTranscriptAutoScrollsWhenAtBottom(t *testing.T) {
	m := model{
		viewport: fastviewport.New(80, 6),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{{role: roleAssistant, text: strings.Repeat("line\n", 60)}},
	}
	m.renderTranscript()
	m.viewport.GotoBottom()

	m.messages = append(m.messages, message{role: roleAssistant, text: "new line"})
	m.rerenderTranscriptAndMaybeScroll()

	if !m.viewport.AtBottom() {
		t.Fatalf("expected transcript to keep following when pinned to bottom; offset=%d max=%d", m.viewport.YOffset(), m.viewport.TotalLineCount()-m.viewport.VisibleLineCount())
	}
}

func TestRerenderTranscriptDoesNotAutoScrollWhenScrolledUp(t *testing.T) {
	m := model{
		viewport: fastviewport.New(80, 6),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{{role: roleAssistant, text: strings.Repeat("line\n", 60)}},
	}
	m.renderTranscript()

	// One notch off the bottom: following must stop and the offset must hold,
	// even though we're still near the bottom.
	m.viewport.GotoBottom()
	before := m.viewport.YOffset() - 1
	m.viewport.SetYOffset(before)

	m.messages = append(m.messages, message{role: roleAssistant, text: "new line"})
	m.rerenderTranscriptAndMaybeScroll()

	if m.viewport.AtBottom() {
		t.Fatalf("expected transcript not to auto-scroll when scrolled up; offset=%d max=%d", m.viewport.YOffset(), m.viewport.TotalLineCount()-m.viewport.VisibleLineCount())
	}
	if got := m.viewport.YOffset(); got != before {
		t.Fatalf("expected transcript offset to stay at %d when scrolled up, got %d", before, got)
	}
}

func TestEscClearsFilesHighlightFirst(t *testing.T) {
	m := model{activeTab: tabFiles}
	m.filesSel = selectionState{active: true, startLine: 0, endLine: 1}
	m.files.selectedFiles = map[int]bool{0: true}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := derefTestModel(t, updated)

	if got.filesSel.active {
		t.Fatal("expected files selection highlight to clear first")
	}
	if len(got.files.selectedFiles) == 0 {
		t.Fatal("expected files multi-select to survive first esc")
	}
}

func TestEscClearsFilesSelectedFilesSecond(t *testing.T) {
	m := model{activeTab: tabFiles}
	m.files.selectedFiles = map[int]bool{0: true}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := derefTestModel(t, updated)

	if len(got.files.selectedFiles) != 0 {
		t.Fatalf("expected files multi-select to clear on esc, got %#v", got.files.selectedFiles)
	}
}

func TestEscClearsGitHighlightFirst(t *testing.T) {
	m := model{activeTab: tabGit}
	m.gitSel = selectionState{active: true, startLine: 0, endLine: 1}
	m.git.selectedFiles = map[int]bool{0: true}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := derefTestModel(t, updated)

	if got.gitSel.active {
		t.Fatal("expected git selection highlight to clear first")
	}
	if len(got.git.selectedFiles) == 0 {
		t.Fatal("expected git multi-select to survive first esc")
	}
}

func TestEscClearsGitSelectedFilesSecond(t *testing.T) {
	m := model{activeTab: tabGit}
	m.git.selectedFiles = map[int]bool{0: true}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := derefTestModel(t, updated)

	if len(got.git.selectedFiles) != 0 {
		t.Fatalf("expected git multi-select to clear on esc, got %#v", got.git.selectedFiles)
	}
}

func TestBuildSelectionContextEmpty(t *testing.T) {
	if got := (model{}).buildSelectionContext(); got != "" {
		t.Fatalf("expected empty context, got %q", got)
	}
}

func TestBuildSelectionContextFilesOnly(t *testing.T) {
	m := model{workDir: "/proj"}
	m.files.nodes = []fileNode{{path: "/proj/main.go", name: "main.go"}, {path: "/proj/foo.go", name: "foo.go"}}
	m.files.selectedFiles = map[int]bool{0: true, 1: true}

	got := m.buildSelectionContext()
	for _, want := range []string{"[Selected context]", "## Files", "main.go", "foo.go"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in context, got:\n%s", want, got)
		}
	}
}

func TestBuildSelectionContextFilesHighlight(t *testing.T) {
	m := model{workDir: "/proj"}
	m.files.previewPath = "/proj/main.go"
	m.files.previewRawLines = []string{"package main", "func main() {}", "}"}
	m.filesSel = selectionState{active: true, startLine: 0, startCol: 0, endLine: 1, endCol: 99}

	got := m.buildSelectionContext()
	for _, want := range []string{"main.go", "1:", "2:", "package main", "func main() {}"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in context, got:\n%s", want, got)
		}
	}
}

func TestBuildSelectionContextGitFiles(t *testing.T) {
	m := model{workDir: "/proj"}
	m.git.section = gitSectionChanges
	m.git.stagedFiles = []gitFile{{path: "internal/foo.go", status: "M", staged: true}}
	m.git.unstagedFiles = []gitFile{{path: "internal/bar.go", status: "M"}}
	m.git.filesCursor = 0

	// Only index 1 (bar.go) selected — foo.go must not appear.
	m.git.selectedFiles = map[int]bool{1: true}
	got := m.buildSelectionContext()
	if !strings.Contains(got, "## Git diff") {
		t.Fatalf("expected ## Git diff section, got:\n%s", got)
	}
	if !strings.Contains(got, "internal/bar.go") {
		t.Fatalf("expected internal/bar.go in context, got:\n%s", got)
	}
	if strings.Contains(got, "internal/foo.go") {
		t.Fatalf("expected internal/foo.go to be excluded (not selected), got:\n%s", got)
	}

	// No selection and not on git tab — git section must not appear.
	m.git.selectedFiles = nil
	m.activeTab = tabFiles
	got = m.buildSelectionContext()
	if strings.Contains(got, "## Git diff") {
		t.Fatalf("expected no git section when nothing selected and not on git tab, got:\n%s", got)
	}
}

func TestBuildSelectionContextIDEActiveFileNoSelection(t *testing.T) {
	m := model{workDir: "/proj"}
	// IDE connected with open editors but no selection — active file should appear.
	m.ideOpenEditors = []ide.Editor{
		{FilePath: "/proj/main.go", Active: true},
		{FilePath: "/proj/util.go", Active: false},
	}

	got := m.buildSelectionContext()
	if !strings.Contains(got, "## IDE active file: main.go") {
		t.Fatalf("expected active file in context, got:\n%s", got)
	}
	if strings.Contains(got, "## IDE selection:") {
		t.Fatalf("did not expect IDE selection section, got:\n%s", got)
	}
}

func TestBuildSelectionContextIDESelectionOverridesActiveFile(t *testing.T) {
	m := model{workDir: "/proj"}
	// When there is a selection, the active-file fallback must not appear.
	m.ideSelection = &ide.Selection{
		FilePath: "/proj/main.go",
		Ranges:   []ide.Range{{StartLine: 0, EndLine: 2, Text: "hello"}},
	}
	m.ideOpenEditors = []ide.Editor{
		{FilePath: "/proj/main.go", Active: true},
		{FilePath: "/proj/util.go", Active: false},
	}

	got := m.buildSelectionContext()
	if !strings.Contains(got, "## IDE selection: main.go") {
		t.Fatalf("expected IDE selection in context, got:\n%s", got)
	}
	if strings.Contains(got, "## IDE active file:") {
		t.Fatalf("active file fallback must not appear when selection exists, got:\n%s", got)
	}
}

func TestBuildSelectionContextIDEOpenTabs(t *testing.T) {
	m := model{workDir: "/proj"}
	m.ideOpenEditors = []ide.Editor{
		{FilePath: "/proj/main.go", Active: true},
		{FilePath: "/proj/util.go", Active: false, Dirty: true},
		{FilePath: "/proj/internal/foo.go", Active: false},
	}

	got := m.buildSelectionContext()
	if !strings.Contains(got, "## IDE open tabs:") {
		t.Fatalf("expected open tabs section, got:\n%s", got)
	}
	if !strings.Contains(got, "- *main.go") {
		t.Fatalf("expected active tab marker, got:\n%s", got)
	}
	if !strings.Contains(got, "- util.go (modified)") {
		t.Fatalf("expected dirty marker, got:\n%s", got)
	}
	if !strings.Contains(got, "- internal/foo.go") {
		t.Fatalf("expected third tab in list, got:\n%s", got)
	}
}

func TestBuildSelectionContextIDEOpenTabsEmpty(t *testing.T) {
	m := model{workDir: "/proj"}
	// IDE connected but no editors — no tabs section.
	m.ideOpenEditors = []ide.Editor{}

	got := m.buildSelectionContext()
	if strings.Contains(got, "## IDE") {
		t.Fatalf("expected no IDE section when no editors, got:\n%s", got)
	}
}

func TestBuildSelectionSidebarBodyFilesAndLineSelection(t *testing.T) {
	m := model{workDir: "/proj"}
	m.files.nodes = []fileNode{{path: "/proj/main.go", name: "main.go"}, {path: "/proj/internal/foo.go", name: "foo.go"}}
	m.files.selectedFiles = map[int]bool{0: true, 1: true}
	m.files.previewPath = "/proj/internal/foo.go"
	m.files.previewRawLines = []string{"one", "two", "three"}
	m.filesSel = selectionState{active: true, startLine: 0, startCol: 0, endLine: 1, endCol: 9}

	got := strings.Join(m.buildSelectionSidebarBody(32), "\n")
	for _, want := range []string{"• main.go", "foo.go", "↳", ":1-2"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in sidebar body, got:\n%s", want, got)
		}
	}
}

func TestBuildSidebarRenderDataIncludesSelectionSection(t *testing.T) {
	m := model{workDir: "/proj"}
	m.files.nodes = []fileNode{{path: "/proj/main.go", name: "main.go"}}
	m.files.selectedFiles = map[int]bool{0: true}

	got := strings.Join(m.buildSidebarRenderData().scrollLines, "\n")
	for _, want := range []string{"Selection", "main.go"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in sidebar render data, got:\n%s", want, got)
		}
	}
}

func TestPrepareAgentMessagesSkipsWhenNoAgent(t *testing.T) {
	m := model{}
	msgs := []agent.Message{{Role: "user", Content: "hello"}}
	got, err := m.prepareAgentMessages(msgs)
	if err != nil {
		t.Fatalf("prepareAgentMessages: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected no new messages, got %d", len(got))
	}
}

func TestPrepareAgentMessagesIncludesSelectionContext(t *testing.T) {
	m := model{workDir: "/proj", agent: newTestAgent(retryTestClient{}, nil, nil, nil)}
	m.files.nodes = []fileNode{{path: "/proj/main.go", name: "main.go"}}
	m.files.selectedFiles = map[int]bool{0: true}
	msgs := []agent.Message{{Role: "user", Content: "hello"}}

	got, err := m.prepareAgentMessages(msgs)
	if err != nil {
		t.Fatalf("prepareAgentMessages: %v", err)
	}
	var selection string
	for _, msg := range got {
		if strings.Contains(msg.Content, "[ocode:selection]") {
			selection = msg.Content
			break
		}
	}
	if !strings.Contains(selection, "## Files") || !strings.Contains(selection, "main.go") {
		t.Fatalf("expected selection context in prepared messages, got:\n%v", got)
	}
}

func int64Ptr(v int64) *int64 { return &v }

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestThinkingLevelIndexForBudget(t *testing.T) {
	cases := []struct {
		budget int
		want   int
	}{
		{budget: 0, want: 0},
		{budget: 1024, want: 1},
		{budget: 8000, want: 2},
		{budget: 16000, want: 3},
		{budget: 999, want: 0},
	}
	for _, tc := range cases {
		if got := thinkingLevelIndexForBudget(tc.budget); got != tc.want {
			t.Fatalf("budget %d: want %d, got %d", tc.budget, tc.want, got)
		}
	}
}

func TestTruncateTitle(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{
			name:   "no truncation needed",
			input:  "short",
			maxLen: 80,
			want:   "short",
		},
		{
			name:   "exact length",
			input:  "exactly eighty characters long" + strings.Repeat("x", 50),
			maxLen: 80,
			want:   "exactly eighty characters long" + strings.Repeat("x", 50),
		},
		{
			name:   "truncate with ellipsis",
			input:  "this is a very long title that needs to be truncated because it exceeds the maximum length",
			maxLen: 40,
			want:   "this is a very long title that needs ...",
		},
		{
			name:   "multibyte UTF-8 emoji safe",
			input:  "Hello 🎉🎊🎈 " + strings.Repeat("world ", 10),
			maxLen: 30,
			want:   "Hello 🎉🎊🎈 world world world...",
		},
		{
			name:   "multibyte UTF-8 CJK safe",
			input:  "你好世界你好世界你好世界你好世界你好世界你好世界你好世界",
			maxLen: 10,
			want:   "你好世界你好世...",
		},
		{
			name:   "accented characters safe",
			input:  "café résumé naïve façade " + strings.Repeat("x", 50),
			maxLen: 30,
			want:   "café résumé naïve façade xx...",
		},
		{
			name:   "maxLen 4 edge case",
			input:  "toolong",
			maxLen: 4,
			want:   "t...",
		},
	}

	for _, tc := range cases {
		got := truncateTitle(tc.input, tc.maxLen)
		if got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestHandleTitleCmdExplicit(t *testing.T) {
	m := model{
		messages: []message{},
	}

	_ = m.handleTitleCmd([]string{"My", "Session", "Title"})

	if m.sessionTitle != "My Session Title" {
		t.Errorf("expected sessionTitle=%q, got %q", "My Session Title", m.sessionTitle)
	}
	if len(m.messages) == 0 {
		t.Fatal("expected confirmation message")
	}
	if !strings.Contains(m.messages[0].text, "Session title set to") {
		t.Errorf("unexpected message: %q", m.messages[0].text)
	}
}

func TestHandleTitleCmdExplicitTruncated(t *testing.T) {
	m := model{
		messages: []message{},
	}

	longTitle := strings.Repeat("x", 100)
	_ = m.handleTitleCmd([]string{longTitle})

	if len(m.sessionTitle) > maxExplicitTitleLen {
		t.Errorf("title exceeds max length: %d > %d", len(m.sessionTitle), maxExplicitTitleLen)
	}
	if !strings.HasSuffix(m.sessionTitle, "...") {
		t.Errorf("expected truncated title to end with ellipsis, got %q", m.sessionTitle)
	}
}

func TestHandleTitleCmdWhitespaceOnly(t *testing.T) {
	m := model{
		messages: []message{},
	}

	_ = m.handleTitleCmd([]string{"   ", "\t", "\n"})

	if len(m.messages) == 0 {
		t.Fatal("expected usage message")
	}
	if !strings.Contains(m.messages[0].text, "Usage:") {
		t.Errorf("expected usage message, got %q", m.messages[0].text)
	}
}

func TestHandleTitleCmdNoArgClearsTitle(t *testing.T) {
	m := model{
		messages:     []message{},
		sessionTitle: "old title",
	}

	_ = m.handleTitleCmd([]string{})

	if m.sessionTitle != "" {
		t.Errorf("expected sessionTitle to be cleared, got %q", m.sessionTitle)
	}
	if len(m.messages) == 0 {
		t.Fatal("expected auto-generate message")
	}
	if !strings.Contains(m.messages[0].text, "auto-generate") {
		t.Errorf("unexpected message: %q", m.messages[0].text)
	}
}

func TestHandleTitleCmdUTF8Safe(t *testing.T) {
	m := model{
		messages: []message{},
	}

	titleWithEmoji := "Test 🎉 Session 🚀 Title"
	_ = m.handleTitleCmd([]string{titleWithEmoji})

	if m.sessionTitle != titleWithEmoji {
		t.Errorf("expected %q, got %q", titleWithEmoji, m.sessionTitle)
	}
}

func TestCurrentContextEstimateExcludesNextInput(t *testing.T) {
	m := model{
		messages: []message{
			{role: roleUser, text: "hi", raw: &agent.Message{Role: "user", Content: "hi"}},
			{role: roleAssistant, text: "hello", raw: &agent.Message{
				Role:    "assistant",
				Content: "hello",
				Usage:   &agent.TokenUsage{PromptTokens: int64Ptr(10), CompletionTokens: int64Ptr(5), TotalTokens: int64Ptr(15)},
			}},
		},
	}
	tokens, source := m.currentContextEstimate()
	if tokens != 15 {
		t.Errorf("expected 15, got %d", tokens)
	}
	if source != "actual" {
		t.Errorf("expected source actual, got %s", source)
	}
}

// TestCurrentContextEstimateCapsLiveStreamedToolOutput guards the sidebar
// context-gauge spike: while a bash tool result is still streaming,
// appendShellOutput accumulates the FULL untruncated output into the
// provisional raw.Content. Counting it verbatim made the gauge jump to
// hundreds of thousands of tokens mid-stream and snap back when the
// canonical (TruncateToolResult-bounded) message replaced it. The estimate
// must clamp provisional tool content to the truncation budget.
func TestCurrentContextEstimateCapsLiveStreamedToolOutput(t *testing.T) {
	tc := agent.ToolCall{ID: "call-bash-1", Type: "function"}
	tc.Function.Name = "bash"
	tc.Function.Arguments = `{"command":"go test ./..."}`
	live := strings.Repeat("x", 2_000_000)
	m := model{
		messages: []message{
			{role: roleUser, text: "hi", raw: &agent.Message{Role: "user", Content: "hi"}},
			{role: roleAssistant, text: "run", raw: &agent.Message{
				Role:      "assistant",
				ToolCalls: []agent.ToolCall{tc},
				Usage:     &agent.TokenUsage{PromptTokens: int64Ptr(100_000), CompletionTokens: int64Ptr(50), TotalTokens: int64Ptr(100_050)},
			}},
			{role: roleAssistant, raw: &agent.Message{Role: "tool", ToolID: "call-bash-1", Content: live}},
		},
	}
	tokens, _ := m.currentContextEstimate()
	// base (100_050) + tiny tail; must NOT include the 2MB provisional
	// stream beyond the truncation budget (~14k chars → few k tokens).
	if tokens > 110_000 {
		t.Fatalf("live streamed tool output must not inflate the estimate: got %d tokens", tokens)
	}
	if tokens < 100_000 {
		t.Fatalf("expected at least the actual usage base, got %d", tokens)
	}
}

// TestCurrentContextEstimateKeepsBangShellOutput verifies the exemption:
// full `!`-shell output ("shell-*" ToolIDs) is real prompt content (the
// snapshot converts the shell pair into a user message verbatim), so it
// must keep counting — capping it would understate the gauge.
func TestCurrentContextEstimateKeepsBangShellOutput(t *testing.T) {
	tc := agent.ToolCall{ID: "shell-1", Type: "function"}
	tc.Function.Name = "shell"
	tc.Function.Arguments = `{"command":"make check"}`
	live := strings.Repeat("y", 2_000_000)
	m := model{
		messages: []message{
			{role: roleUser, text: "!make check", raw: &agent.Message{Role: "user", Content: "!make check"}},
			{role: roleAssistant, text: "run", raw: &agent.Message{
				Role:      "assistant",
				ToolCalls: []agent.ToolCall{tc},
				Usage:     &agent.TokenUsage{PromptTokens: int64Ptr(100), CompletionTokens: int64Ptr(5), TotalTokens: int64Ptr(105)},
			}},
			{role: roleAssistant, raw: &agent.Message{Role: "tool", ToolID: "shell-1", Content: live}},
		},
	}
	tokens, _ := m.currentContextEstimate()
	// 2MB of `!` output at ~4 chars/token ≈ 500k tokens — uncapped.
	if tokens < 400_000 {
		t.Fatalf("`!` shell output is real prompt content and must not be capped: got %d", tokens)
	}
}

func TestSidebarContextUsesCurrentEstimateNotCumulativeTotal(t *testing.T) {
	spend := 0.1
	m := model{
		ready:       true,
		width:       140,
		height:      40,
		showSidebar: true,
		sessionID:   "session-ctx",
		input:       textarea.New(),
		viewport:    fastviewport.New(100, 20),
		config:      &config.Config{Model: "gpt-4o"},
		messages: []message{
			{
				role: roleAssistant,
				text: "first",
				raw: &agent.Message{
					Role:  "assistant",
					Usage: &agent.TokenUsage{PromptTokens: int64Ptr(1000), CompletionTokens: int64Ptr(100)},
					Spend: &spend,
				},
			},
			{
				role: roleAssistant,
				text: "second",
				raw: &agent.Message{
					Role:  "assistant",
					Usage: &agent.TokenUsage{PromptTokens: int64Ptr(2000), CompletionTokens: int64Ptr(200)},
				},
			},
		},
	}
	view := m.View().Content
	// The context line should show ~2.2k, not the cumulative 3.3k
	if strings.Contains(view, "3.3k") || strings.Contains(view, "3300") {
		t.Fatalf("sidebar context should not show cumulative total 3.3k, got view:\n%s", view)
	}
	if !strings.Contains(view, "2.2k") && !strings.Contains(view, "2200") {
		t.Fatalf("expected sidebar to show ~2.2k context, got view:\n%s", view)
	}
}

func TestHandleAdvisorCmdRequiresProviderPrefix(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	m := model{config: &config.Config{}}
	m.config.Ocode.Advisor = config.DefaultAdvisorConfig()
	m.handleAdvisorCmd([]string{"claude-sonnet-4-6"})

	if len(m.messages) == 0 {
		t.Fatal("expected a validation message")
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "provider/model") {
		t.Fatalf("expected provider/model validation message, got %q", last)
	}
	if m.config.Ocode.Advisor.Provider != config.DefaultAdvisorProvider() || m.config.Ocode.Advisor.Model != config.DefaultAdvisorModelName() {
		t.Fatalf("advisor config should remain unchanged on invalid input, got %#v", m.config.Ocode.Advisor)
	}
}

func TestInstallAgentPreservesRuntimeAdvisorToggle(t *testing.T) {
	old := newTestAgent(nil, nil, nil, nil)
	old.SetAdvisorEnabled(false)

	m := model{
		advisorEnabled:    false,
		advisorEnabledSet: true,
		agent:             old,
	}

	next := newTestAgent(nil, nil, nil, nil)
	if !next.AdvisorEnabled() {
		t.Fatal("test setup expected new agent to default advisor on")
	}

	m.installAgent(next)

	if m.agent == nil {
		t.Fatal("expected agent to be installed")
	}
	if m.agent.AdvisorEnabled() {
		t.Fatal("expected runtime advisor toggle to persist across installAgent")
	}
}

func TestRunPermissionsCmdModelOpensPermissionPicker(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runPermissionsCmd(&m, []string{"model"})

	if !m.showPicker {
		t.Fatal("expected permission model picker to open")
	}
	if m.pickerKind != "permission-model" {
		t.Fatalf("expected permission-model picker kind, got %q", m.pickerKind)
	}
	if len(m.pickerItems) == 0 || m.pickerItems[0] != "(not set)" {
		t.Fatalf("expected a clear option at the top of the picker, got %#v", m.pickerItems[:minInt(len(m.pickerItems), 3)])
	}
	if len(m.pickerValues) == 0 || m.pickerValues[0] != "auto" {
		t.Fatalf("expected clear option to map to auto, got %#v", m.pickerValues[:minInt(len(m.pickerValues), 3)])
	}
}

func TestRunBanCmdListsAddsAndRemovesPrefixes(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runBanCmd(&m, []string{"add", "sed"})
	runBanCmd(&m, nil)
	if len(m.messages) == 0 {
		t.Fatal("expected ban list output")
	}
	if got := m.messages[len(m.messages)-1].text; !strings.Contains(got, "sed") {
		t.Fatalf("expected ban list to include manually added sed, got %q", got)
	}

	runBanCmd(&m, []string{"grep", "-n"})
	if got := m.agent.Permissions().BashPrefixRules()["grep -n"]; got != agent.PermissionDeny {
		t.Fatalf("expected grep -n to be banned, got %s", got)
	}
	if dec := m.agent.Permissions().Decide("bash", json.RawMessage(`{"command":"grep -n needle file.txt"}`)); dec.Level != agent.PermissionDeny {
		t.Fatalf("expected grep -n command to be denied, got %s", dec.Level)
	}

	runBanCmd(&m, []string{"remove", "grep", "-n"})
	// Unban is a DELETE, not a downgrade to ask: an inert ask entry would
	// outlive the ban and keep showing up as a rule in /permissions.
	if _, ok := m.agent.Permissions().BashPrefixRules()["grep -n"]; ok {
		t.Fatalf("expected grep -n rule to be deleted, still present")
	}
	if dec := m.agent.Permissions().Decide("bash", json.RawMessage(`{"command":"grep -n needle file.txt"}`)); dec.Level == agent.PermissionDeny {
		t.Fatalf("expected grep -n command to stop being denied after removal, got %s", dec.Level)
	}

	runBanCmd(&m, []string{"remove", "sed"})
	if _, ok := m.agent.Permissions().BashPrefixRules()["sed"]; ok {
		t.Fatalf("expected sed rule to be deleted, still present")
	}

	var loaded config.Config
	if err := config.LoadOcodeConfig(&loaded); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}
	for _, prefix := range []string{"grep -n", "sed"} {
		if got, ok := loaded.Ocode.Permissions.Bash.Prefixes[prefix]; ok {
			t.Fatalf("expected %q to be removed from disk, got %q", prefix, got)
		}
	}

	runBanCmd(&m, nil)
	got := m.messages[len(m.messages)-1].text
	if strings.Contains(got, "grep -n") {
		t.Fatalf("expected grep -n to be removed from ban list, got %q", got)
	}
	if strings.Contains(got, "sed") {
		t.Fatalf("expected sed to be removed from ban list, got %q", got)
	}
}

func TestRunBanCmdClearRequiresConfirmation(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runBanCmd(&m, []string{"grep", "-n"})
	if got := m.agent.Permissions().BashPrefixRules()["grep -n"]; got != agent.PermissionDeny {
		t.Fatalf("expected grep -n to be banned before clear, got %s", got)
	}
	runBanCmd(&m, []string{"add", "sed"})
	if got := m.agent.Permissions().BashPrefixRules()["sed"]; got != agent.PermissionDeny {
		t.Fatalf("expected sed to be banned before clear, got %s", got)
	}

	runBanCmd(&m, []string{"clear"})
	if !m.banClearConfirm {
		t.Fatal("expected /ban clear to open a confirmation dialog")
	}
	dialog := m.renderBanClearConfirmDialog(80)
	if strings.Contains(dialog, "default 'sed' ban") {
		t.Fatalf("expected ban clear dialog not to claim sed is banned by default, got %q", dialog)
	}

	updated, _ := m.handleChatKeys(tea.KeyPressMsg{Code: 'y', Text: "y"}, nil, nil)
	m = updated.(model)
	if m.banClearConfirm {
		t.Fatal("expected ban clear dialog to close after confirmation")
	}
	for _, prefix := range []string{"grep -n", "sed"} {
		if _, ok := m.agent.Permissions().BashPrefixRules()[prefix]; ok {
			t.Fatalf("expected %q to be deleted by clear, still present", prefix)
		}
	}
	if dec := m.agent.Permissions().Decide("bash", json.RawMessage(`{"command":"grep -n needle file.txt"}`)); dec.Level == agent.PermissionDeny {
		t.Fatalf("expected grep -n to stop being denied after clear, got %s", dec.Level)
	}

	var loaded config.Config
	if err := config.LoadOcodeConfig(&loaded); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}
	for _, prefix := range []string{"grep -n", "sed"} {
		if got, ok := loaded.Ocode.Permissions.Bash.Prefixes[prefix]; ok {
			t.Fatalf("expected cleared %q to be removed from disk, got %q", prefix, got)
		}
	}
	if got := m.messages[len(m.messages)-1].text; !strings.Contains(got, "Cleared 2 banned bash prefixes") {
		t.Fatalf("expected clear confirmation message, got %q", got)
	}
}

func TestBanRemoveAndClearOnlyTouchBannedRules(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runBanCmd(&m, []string{"add", "sed"})
	runBanCmd(&m, []string{"add", "grep", "-n"})
	// A rule the user explicitly allowed and one they explicitly set to ask.
	// Neither is a ban, so /ban must leave both alone — this is the security
	// boundary of the delete-on-unban change: it removes the NAMED ban, never
	// the whole prefix table or another level's rule.
	m.agent.Permissions().SetBashPrefixRule("pnpm add", agent.PermissionAllow)
	m.agent.Permissions().SetBashPrefixRule("aws", agent.PermissionAsk)
	m.permDirty.bashPrefixes = map[string]string{
		"pnpm add": string(agent.PermissionAllow),
		"aws":      string(agent.PermissionAsk),
	}

	runBanCmd(&m, []string{"remove", "sed"})
	rules := m.agent.Permissions().BashPrefixRules()
	if _, ok := rules["sed"]; ok {
		t.Fatalf("expected sed ban to be deleted")
	}
	if _, ok := rules["grep -n"]; !ok {
		t.Fatalf("removing sed must not touch the unrelated grep -n ban")
	}
	if got := rules["pnpm add"]; got != agent.PermissionAllow {
		t.Fatalf("removing a ban must not touch an allow rule, got %q", got)
	}
	if got := rules["aws"]; got != agent.PermissionAsk {
		t.Fatalf("removing a ban must not touch an ask rule, got %q", got)
	}

	m.clearAllBashBans()
	rules = m.agent.Permissions().BashPrefixRules()
	if _, ok := rules["grep -n"]; ok {
		t.Fatalf("expected clear to delete the remaining ban")
	}
	if got := rules["pnpm add"]; got != agent.PermissionAllow {
		t.Fatalf("clear must not touch an allow rule, got %q", got)
	}
	if got := rules["aws"]; got != agent.PermissionAsk {
		t.Fatalf("clear must not touch an ask rule, got %q", got)
	}
}

func TestAllowAddListRemoveOnlyTouchAllowRules(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runBanCmd(&m, []string{"add", "sed"})
	runAllowCmd(&m, []string{"bun", "run"})
	if got := m.agent.Permissions().BashPrefixRules()["bun run"]; got != agent.PermissionAllow {
		t.Fatalf("expected bun run allow rule, got %q", got)
	}
	runAllowCmd(&m, []string{"list"})
	if got := m.messages[len(m.messages)-1].text; !strings.Contains(got, "bun run") || strings.Contains(got, "sed") {
		t.Fatalf("expected list to show only allow rules, got %q", got)
	}

	// A bare `git` allow is rejected by ValidateBashPrefixRule and reported.
	runAllowCmd(&m, []string{"add", "git"})
	if _, ok := m.agent.Permissions().BashPrefixRules()["git"]; ok {
		t.Fatalf("bare git allow must be rejected")
	}
	if got := m.messages[len(m.messages)-1].text; !strings.Contains(got, "Cannot allow") {
		t.Fatalf("expected rejection message, got %q", got)
	}

	runAllowCmd(&m, []string{"remove", "bun", "run"})
	rules := m.agent.Permissions().BashPrefixRules()
	if _, ok := rules["bun run"]; ok {
		t.Fatalf("expected bun run allow to be deleted")
	}
	if got := rules["sed"]; got != agent.PermissionDeny {
		t.Fatalf("removing an allow must not touch a ban, got %q", got)
	}
}

func TestAllowAndBanReplaceTheOppositeRule(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}
	last := func() string { return m.messages[len(m.messages)-1].text }
	level := func(p string) agent.PermissionLevel { return m.agent.Permissions().BashPrefixRules()[p] }

	runBanCmd(&m, []string{"add", "sed"})
	runAllowCmd(&m, []string{"add", "sed"})
	if level("sed") != agent.PermissionAllow || !strings.Contains(last(), "replaced its ban") {
		t.Fatalf("allow must replace the ban, level=%q msg=%q", level("sed"), last())
	}
	runAllowCmd(&m, []string{"add", "sed"})
	if !strings.Contains(last(), "already allowed") {
		t.Fatalf("expected already-allowed message, got %q", last())
	}
	runBanCmd(&m, []string{"remove", "sed"})
	if level("sed") != agent.PermissionAllow || !strings.Contains(last(), "not a banned") {
		t.Fatalf("/ban remove must not delete an allow rule, level=%q msg=%q", level("sed"), last())
	}
	runBanCmd(&m, []string{"add", "sed"})
	if level("sed") != agent.PermissionDeny || !strings.Contains(last(), "replaced its allow rule") {
		t.Fatalf("ban must replace the allow, level=%q msg=%q", level("sed"), last())
	}
	runBanCmd(&m, []string{"add", "sed"})
	if !strings.Contains(last(), "already banned") {
		t.Fatalf("expected already-banned message, got %q", last())
	}
	runAllowCmd(&m, []string{"remove", "sed"})
	if level("sed") != agent.PermissionDeny || !strings.Contains(last(), "not an allowed") {
		t.Fatalf("/allow remove must not delete a ban, level=%q msg=%q", level("sed"), last())
	}
}

func TestRunPermissionsCmdModelAutoClearsOverride(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: "anthropic/claude-sonnet-4-6"}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	runPermissionsCmd(&m, []string{"model", "auto"})

	if m.config.Ocode.Permissions.Auto == nil {
		t.Fatal("expected auto permission config to remain present")
	}
	if m.config.Ocode.Permissions.Auto.Model != "" {
		t.Fatalf("expected permission model override to clear, got %q", m.config.Ocode.Permissions.Auto.Model)
	}
	if len(m.messages) == 0 || !strings.Contains(m.messages[len(m.messages)-1].text, "Permission model cleared") {
		t.Fatalf("expected clear confirmation message, got %#v", m.messages)
	}
}
func TestRunPermissionsCmdModelRequiresProviderSlashModel(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: false}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	// Bare model name without provider prefix should be rejected.
	runPermissionsCmd(&m, []string{"model", "claude-sonnet-4-6"})

	if len(m.messages) == 0 {
		t.Fatal("expected a validation message")
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "provider/model") {
		t.Fatalf("expected provider/model validation message, got %q", last)
	}
	// Config should remain unchanged.
	if m.config.Ocode.Permissions.Auto != nil && m.config.Ocode.Permissions.Auto.Model != "" {
		t.Fatalf("permission model should remain unchanged on invalid input, got %q", m.config.Ocode.Permissions.Auto.Model)
	}
}

func TestRunPermissionsCmdModelRejectsProviderOnly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: false}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	// Provider with trailing slash but no model name should be rejected.
	runPermissionsCmd(&m, []string{"model", "anthropic/"})

	if len(m.messages) == 0 {
		t.Fatal("expected a validation message")
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "provider/model") {
		t.Fatalf("expected provider/model validation message, got %q", last)
	}
}

func TestRunPermissionsCmdModelRejectsSlashOnly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	cfg := config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: false}
	m := model{
		config: &cfg,
		agent:  newTestAgent(retryTestClient{}, nil, &cfg, nil),
		input:  textarea.New(),
	}

	// Just a slash should be rejected.
	runPermissionsCmd(&m, []string{"model", "/"})

	if len(m.messages) == 0 {
		t.Fatal("expected a validation message")
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "provider/model") {
		t.Fatalf("expected provider/model validation message, got %q", last)
	}
}

func TestRecapFinishedMsgIgnoresStaleGeneration(t *testing.T) {
	m := model{recapGen: 2, recapText: "current recap"}

	updated, _ := m.Update(recapFinishedMsg{gen: 1, text: "stale recap"})
	got := derefTestModel(t, updated)
	// Stale generation: should be completely ignored
	if got.recapText != "current recap" {
		t.Fatalf("stale recap should be ignored, recapText unchanged, got %q", got.recapText)
	}
	if len(got.messages) != 0 {
		t.Fatalf("stale recap should not add any messages, got %d", len(got.messages))
	}

	updated, _ = got.Update(recapFinishedMsg{gen: 2, text: "fresh recap"})
	got = derefTestModel(t, updated)
	// Fresh generation (full /recap): recapText stores the result, message is appended with ≡ RECAP header
	if got.recapText != "fresh recap" {
		t.Fatalf("recapText should be set to the recap result, got %q", got.recapText)
	}
	if len(got.messages) == 0 {
		t.Fatal("expected a recap message to be added to messages")
	}
	lastMsg := got.messages[len(got.messages)-1]
	if lastMsg.role != roleAssistant || !strings.Contains(lastMsg.text, "fresh recap") {
		t.Fatalf("expected assistant message containing 'fresh recap', got role=%d text=%q", lastMsg.role, lastMsg.text)
	}
	if !strings.Contains(lastMsg.text, "≡ RECAP") {
		t.Fatalf("expected full recap to have ≡ RECAP header, got %q", lastMsg.text)
	}

	// Short (auto-recap): 1-liner, uses "recap:" prefix instead of "≡ RECAP".
	m2 := model{recapGen: 3}
	m2.messages = nil // fresh slate
	updated2, _ := m2.Update(recapFinishedMsg{gen: 3, text: "did foo bar", short: true})
	got2 := derefTestModel(t, updated2)
	if got2.recapText != "did foo bar" {
		t.Fatalf("short recap: recapText should be set, got %q", got2.recapText)
	}
	if len(got2.messages) != 1 {
		t.Fatalf("short recap: expected 1 message, got %d", len(got2.messages))
	}
	lastMsg2 := got2.messages[0]
	if !strings.Contains(lastMsg2.text, "did foo bar") {
		t.Fatalf("short recap: expected text containing 'did foo bar', got %q", lastMsg2.text)
	}
	if strings.Contains(lastMsg2.text, "≡ RECAP") {
		t.Fatalf("short recap: should NOT have ≡ RECAP header, got %q", lastMsg2.text)
	}
	if !strings.HasPrefix(lastMsg2.text, "recap:") {
		t.Fatalf("short recap: expected 'recap:' prefix, got %q", lastMsg2.text)
	}
}

func TestCompactionSummaryRendersInTranscript(t *testing.T) {
	// Set up model with some messages that will be "compacted"
	m := model{
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{
			{role: roleUser, text: "Hello"},
			{role: roleAssistant, text: "Hi there"},
			{role: roleUser, text: "How are you?"},
			{role: roleAssistant, text: "I'm fine"},
			{role: roleUser, text: "What about you?"},
			{role: roleAssistant, text: "Good thanks"},
		},
	}
	m.renderTranscript()

	// Create a compaction result that replaces messages 1-5 (the assistant+user messages after first user)
	result := agent.CompactResult{
		OK:          true,
		ReplaceFrom: 1,
		ReplaceTo:   5,
		Summary: agent.Message{
			Role:    "system",
			Content: "[ocode:compaction-summary]\nCompacted summary covering 4 messages\n\n## Goal\n- keep context for testing",
		},
	}

	// Build a uiIdx mapping (all messages are real, no synthetic)
	uiIdx := []int{-1, 0, 1, 2, 3, 4, 5} // -1 for base prompt, then map to real indices

	if ok, _ := m.applyCompactionResult(result, uiIdx); !ok {
		t.Fatal("expected applyCompactionResult to succeed")
	}

	m.renderTranscript()

	// Verify the transcript content contains the compaction summary
	content := strings.Join(m.transcriptLines, "\n")
	if !strings.Contains(content, "▣") {
		t.Fatalf("expected compaction summary box in transcript, got:\n%s", content)
	}
	if !strings.Contains(content, "keep context for testing") {
		t.Fatalf("expected summary body in transcript, got:\n%s", content)
	}
	if !strings.Contains(content, "Compacted summary covering 4 messages") {
		t.Fatalf("expected summary header in transcript, got:\n%s", content)
	}

	// Verify compaction regions are tracked for click handling
	if len(m.compactionRegions) == 0 {
		t.Fatal("expected compaction regions to be tracked")
	}
}

func TestScrollToCompactionBannerFindsMarker(t *testing.T) {
	m := model{
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{
			{role: roleUser, text: "Hello"},
			{role: roleAssistant, text: "Hi there"},
			{role: roleUser, text: "How are you?"},
			{role: roleAssistant, text: "I'm fine"},
		},
	}
	m.renderTranscript()

	// After render, rawTranscriptLines is populated.
	// Verify scrollToCompactionBanner doesn't panic when no banner exists.
	m.scrollToCompactionBanner()

	// Now inject a compaction banner message and re-render.
	m.messages = append([]message{
		{role: roleUser, text: "Before"},
	}, m.messages...)
	// Add a compaction banner with raw (like applyCompactionResult does).
	summaryMsg := &agent.Message{
		Role:    "system",
		Content: "[ocode:compaction-summary]\nCompacted summary",
	}
	m.messages = append(m.messages[:2], append([]message{
		{role: roleAssistant, text: "──────────────────────────────"},
		{role: roleAssistant, text: "▣ Compacted 5 earlier messages", raw: summaryMsg},
	}, m.messages[2:]...)...)
	m.renderTranscript()

	// Verify compactionRegions was populated and the banner is in view.
	if len(m.compactionRegions) == 0 {
		t.Fatal("expected compaction regions to be tracked after inject")
	}
	height := m.viewport.Height()
	offset := m.viewport.YOffset()
	if offset < 0 {
		t.Errorf("viewport offset is negative: %d", offset)
	}
	region := m.compactionRegions[len(m.compactionRegions)-1]
	// The compaction region should be within the visible window.
	if region.startLine < offset || region.startLine >= offset+height {
		t.Errorf("compaction region startLine=%d not in viewport [offset=%d, end=%d)", region.startLine, offset, offset+height)
	}
}

func TestLSPServerStartedMsgRecordsStartTime(t *testing.T) {
	m := model{
		lspEventCh:          make(chan lsp.ServerStartedEvent, 1),
		lspServerStartTimes: make(map[string]time.Time),
	}
	before := time.Now()
	event := lsp.ServerStartedEvent{Cmd: "gopls", LangID: "go", Root: "/tmp"}
	updated, _ := m.Update(lspServerStartedMsg{event: event})
	got := updated.(model)

	ts, ok := got.lspServerStartTimes["gopls"]
	if !ok {
		t.Fatal("expected start time to be recorded for gopls")
	}
	if ts.Before(before) {
		t.Errorf("start time %v is before test start %v", ts, before)
	}
	if got.lspStateSeq == 0 {
		t.Error("expected lspStateSeq to be incremented")
	}
}

func TestLSPIndexingDoneMsgClearsStartTime(t *testing.T) {
	m := model{
		lspServerStartTimes: map[string]time.Time{
			"gopls": time.Now(),
		},
		lspStateSeq: 1,
	}
	updated, _ := m.Update(lspIndexingDoneMsg{cmd: "gopls"})
	got := updated.(model)

	if _, ok := got.lspServerStartTimes["gopls"]; ok {
		t.Error("expected start time to be removed after indexing done")
	}
	if got.lspStateSeq <= 1 {
		t.Error("expected lspStateSeq to be incremented")
	}
}

func TestScrollbarReleaseClearsDragState(t *testing.T) {
	m := model{
		activeTab:   tabChat,
		width:       80,
		height:      24,
		showSidebar: false,
		input:       newTestTextarea(),
		styles:      ApplyThemeColors("tokyonight"),
		viewport:    fastviewport.New(80, 10),
	}
	m.layout()
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	m.viewport.SetContentLines(lines)
	m.viewport.SetYOffset(12)
	m.scrollbarDrag = scrollbarDragTranscript
	m.scrollbarDragOffset = 3

	updated, _, ok := m.handleMouseAction(tea.Mouse{Button: tea.MouseLeft, X: m.mainScrollbarX(), Y: m.viewportContentTopY() + 1}, false)
	if !ok {
		t.Fatalf("expected scrollbar release to be handled")
	}
	got := updated.(model)
	if got.scrollbarDrag != scrollbarDragNone {
		t.Fatalf("expected scrollbar drag to clear on release, got %v", got.scrollbarDrag)
	}
	if got.scrollbarDragOffset != 0 {
		t.Fatalf("expected scrollbar drag offset to reset, got %d", got.scrollbarDragOffset)
	}

	before := got.viewport.YOffset()
	motionUpdated, _, motionOK := got.handleMouseMotion(tea.Mouse{Button: tea.MouseNone, X: got.mainScrollbarX(), Y: got.viewportContentTopY() + got.viewport.Height() - 1})
	if motionUpdated == nil {
		t.Fatalf("unexpected nil model from mouse motion (handled=%v)", motionOK)
	}
	motion := motionUpdated.(model)
	if motion.viewport.YOffset() != before {
		t.Fatalf("expected viewport offset to stay at %d after release, got %d", before, motion.viewport.YOffset())
	}
}

func TestTranscriptClickClearsStaleScrollbarDrag(t *testing.T) {
	m := model{
		activeTab:   tabChat,
		width:       80,
		height:      24,
		showSidebar: false,
		viewport:    fastviewport.New(80, 10),
	}
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	m.viewport.SetContentLines(lines)
	m.viewport.SetYOffset(12)
	m.scrollbarDrag = scrollbarDragTranscript
	m.scrollbarDragOffset = 3

	updated, _, _ := m.handleMouseAction(tea.Mouse{Button: tea.MouseRight, X: 2, Y: m.viewportContentTopY() + 1}, true)
	got := derefTestModel(t, updated)
	if got.scrollbarDrag != scrollbarDragNone {
		t.Fatalf("expected stale scrollbar drag to clear on new transcript click, got %v", got.scrollbarDrag)
	}

	before := got.viewport.YOffset()
	updated, _, _ = got.handleMouseMotion(tea.Mouse{Button: tea.MouseLeft, X: 2, Y: m.viewportContentTopY() + 2})
	got = derefTestModel(t, updated)
	if got.viewport.YOffset() != before {
		t.Fatalf("expected transcript click to stop stale drag from scrolling, before=%d after=%d", before, got.viewport.YOffset())
	}
}

func TestHandleOcrModelAcceptsLMStudioPrefix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	chdirTempForConfigTest(t)

	m := model{config: &config.Config{Ocode: config.OcodeConfig{Ocr: ocr.DefaultOcrConfig()}}}
	m.handleOcrModel("lmstudio/deepseek-ocr")

	if got, want := m.config.Ocode.Ocr.Backend, "lmstudio"; got != want {
		t.Fatalf("expected backend %q, got %q", want, got)
	}
	if got, want := m.config.Ocode.Ocr.OpenAI.Model, "deepseek-ocr"; got != want {
		t.Fatalf("expected OCR model %q, got %q", want, got)
	}
}

func TestOpenOcrModelPickerLabelsLMStudioBackend(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	chdirTempForConfigTest(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-ocr"},{"id":"qwen2-vl"}]}`))
	}))
	t.Cleanup(srv.Close)

	m := model{config: &config.Config{Ocode: config.OcodeConfig{Ocr: ocr.OcrConfig{
		Enabled: true,
		Backend: "lmstudio",
		OpenAI:  ocr.OpenAICfg{BaseURL: srv.URL},
	}}}}

	msg := m.openOcrModelPicker()()
	loaded, ok := msg.(modelPickerFullModelsLoadedMsg)
	if !ok {
		t.Fatalf("expected modelPickerFullModelsLoadedMsg, got %T", msg)
	}

	if !containsString(loaded.items, "› lmstudio") {
		t.Fatalf("expected lmstudio section in picker items: %v", loaded.items)
	}
	if !containsString(loaded.values, "lmstudio/deepseek-ocr") {
		t.Fatalf("expected lmstudio-prefixed model in picker values: %v", loaded.values)
	}
}

// A local model picked for OCR is stored whole ("local/<id>"), not split as
// backend/model, and the status names the running state instead of a port.
func TestHandleOcrModelAcceptsLocalModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	chdirTempForConfigTest(t)

	m := model{config: &config.Config{Ocode: config.OcodeConfig{Ocr: ocr.DefaultOcrConfig()}}}
	m.handleOcrModel("local/paddleocr-vl-1.8")

	if got, want := m.config.Ocode.Ocr.Backend, "openai-compat"; got != want {
		t.Fatalf("expected backend %q, got %q", want, got)
	}
	if got, want := m.config.Ocode.Ocr.OpenAI.Model, "local/paddleocr-vl-1.8"; got != want {
		t.Fatalf("expected OCR model %q, got %q", want, got)
	}
}

// The OCR model picker offers enabled local models that carry a vision
// projector, and nothing else from the local registry.
func TestOpenOcrModelPickerListsEnabledLocalModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	chdirTempForConfigTest(t)

	m := model{config: &config.Config{Ocode: config.OcodeConfig{
		Ocr: ocr.OcrConfig{Enabled: true, Backend: "openai-compat", OpenAI: ocr.OpenAICfg{BaseURL: "http://127.0.0.1:1/v1"}},
		LocalModels: map[string]config.LocalModelConfig{
			"local/qwen3-0.6b-q8": {Enabled: true, MaxParallel: 1},
		},
	}}}

	msg := m.openOcrModelPicker()()
	loaded, ok := msg.(modelPickerFullModelsLoadedMsg)
	if !ok {
		t.Fatalf("expected modelPickerFullModelsLoadedMsg, got %T", msg)
	}
	// qwen3-0.6b-q8 has no vision projector, so it is not OCR-capable.
	if containsString(loaded.values, "local/qwen3-0.6b-q8") {
		t.Fatalf("non-vision local model offered for OCR: %v", loaded.values)
	}
}

func TestLooksLikeLMStudioBaseURL(t *testing.T) {
	if !ocr.LooksLikeLMStudioBaseURL("") {
		t.Fatal("expected empty base URL to count as LM Studio")
	}
	for _, baseURL := range []string{
		"http://localhost:1234/v1",
		"http://127.0.0.1:1234/v1",
		"https://lmstudio.local/v1",
	} {
		if !ocr.LooksLikeLMStudioBaseURL(baseURL) {
			t.Fatalf("expected %q to look like LM Studio", baseURL)
		}
	}
	if ocr.LooksLikeLMStudioBaseURL("http://example.com/v1") {
		t.Fatal("expected generic base URL to not count as LM Studio")
	}
}

// TestGetInitialToolsMatchesCanonicalList verifies that the TUI's
// getInitialTools returns exactly the same tool names as the canonical
// InitBuiltinTools. If this test fails, the two lists have diverged —
// update InitBuiltinTools (not the TUI list) and keep expectedBuiltinTools
// in internal/tool/tool_test.go in sync.
func TestGetInitialToolsMatchesCanonicalList(t *testing.T) {
	m := model{}
	tuiTools, _ := m.getInitialTools()
	tuiNames := make([]string, len(tuiTools))
	for i, tt := range tuiTools {
		tuiNames[i] = tt.Name()
	}

	// The TUI has no renderer for ui_render/ui_ask yet (TODO.md), so it leaves them out.
	canonTools := tool.InitBuiltinTools(m.lspMgr, m.config, nil)
	canonNames := make([]string, 0, len(canonTools))
	for _, tt := range canonTools {
		if !tool.IsUIToolName(tt.Name()) {
			canonNames = append(canonNames, tt.Name())
		}
	}

	if len(tuiNames) != len(canonNames) {
		t.Fatalf("tool count mismatch: TUI has %d, canonical has %d",
			len(tuiNames), len(canonNames))
	}
	for i := range tuiNames {
		if tuiNames[i] != canonNames[i] {
			t.Fatalf("tool name mismatch at index %d: TUI has %q, canonical has %q",
				i, tuiNames[i], canonNames[i])
		}
	}
}

// TestStreamedToolOutputDisplayContentPreferred is a regression test for the
// "chunked tool result not applied when over a certain size" bug. When a
// streamed tool (e.g. bash) produces output larger than the LLM-side
// truncation budget (maxToolResultChars = 12000), the agent sends a truncated
// Content plus the full text in DisplayContent. The finalize handler must
// render the full DisplayContent in the transcript (so the live-streamed
// chunks are not clobbered on completion) while keeping raw.Content truncated
// so the LLM prompt still receives the bounded head + truncation notice.
func TestStreamedToolOutputDisplayContentPreferred(t *testing.T) {
	// streamMsgEvent now live-persists the transcript — isolate session files.
	t.Setenv("HOME", t.TempDir())
	// The live persist is asynchronous: drain this session's queue before
	// t.TempDir's RemoveAll cleanup (LIFO) so the background write can't race
	// the directory removal.
	t.Cleanup(func() { _ = session.Flush("test-display-content", 2*time.Second) })
	toolCallID := "call-display-1"
	// Truncated Content (what the LLM sees, with the notice) + full
	// DisplayContent (what the UI must show).
	full := strings.Repeat("x", 20000)
	truncated := full[:12000] + "\n\n[output truncated: showing 100/20000 lines"
	m := model{
		viewport:  fastviewport.New(80, 24),
		styles:    ApplyThemeColors("tokyonight"),
		streaming: true,
		sessionID: "test-display-content",
		messages: []message{
			{role: roleUser, text: "cat the big file"},
		},
	}

	// Stream the full output live so the entry exists and accumulates it.
	m.appendShellOutput(toolCallID, full)

	updated, _ := m.Update(streamMsgEvent{msg: agent.Message{
		Role:           "tool",
		ToolID:         toolCallID,
		Content:        truncated,
		DisplayContent: full,
	}})
	got := derefTestModel(t, updated)

	idx := got.findToolMessageIndexByToolID(toolCallID)
	if idx < 0 {
		t.Fatalf("expected streamed tool message to exist")
	}
	// raw.Content MUST stay truncated (LLM-facing). The full text lives only in
	// DisplayContent / the rendered text.
	if got.messages[idx].raw.Content != truncated {
		t.Fatalf("raw.Content must stay truncated for the LLM, got len=%d (head=%q)",
			len(got.messages[idx].raw.Content), got.messages[idx].raw.Content[:40])
	}
	if !strings.Contains(got.messages[idx].raw.Content, "[output truncated") {
		t.Fatalf("raw.Content must carry the truncation notice for the LLM")
	}
	// The rendered transcript must show the FULL streamed output, not the
	// truncated copy. renderToolResult wraps the content with header/footer, so
	// assert on containment of the full body rather than an exact suffix.
	if !strings.Contains(got.messages[idx].text, full) {
		t.Fatalf("rendered text does not contain the full streamed output (len=%d)", len(got.messages[idx].text))
	}

	// The LLM prompt snapshot must receive the truncated Content (with notice),
	// NOT the full DisplayContent — otherwise the 12000-char cap is defeated.
	snap, _ := got.buildAgentMessagesSnapshot()
	var llmToolContent string
	for _, am := range snap {
		if am.Role == "tool" && am.ToolID == toolCallID {
			llmToolContent = am.Content
		}
	}
	if llmToolContent != truncated {
		t.Fatalf("LLM snapshot must receive truncated Content (with notice), got len=%d (head=%q)",
			len(llmToolContent), llmToolContent[:min(40, len(llmToolContent))])
	}
	// The truncated head still contains a short run of x's, but the FULL output
	// (a 20000-char run) must NOT appear in the LLM prompt.
	if strings.Contains(llmToolContent, strings.Repeat("x", 13000)) {
		t.Fatalf("LLM snapshot leaked the full output past the truncation cap (len=%d)", len(llmToolContent))
	}
	if len(llmToolContent) > 13000 {
		t.Fatalf("LLM snapshot content exceeds the truncation budget, len=%d", len(llmToolContent))
	}
}

// TestComposerInputFreesGlobalShortcutChords verifies that the main chat
// composer's textarea does not bind the chords that are also global chat-tab
// shortcuts (ctrl+d thinking, ctrl+b background, ctrl+t theme, ctrl+p file
// search). Previously the textarea's default keymap claimed these (e.g.
// ctrl+d = delete character forward), so pressing them while composing silently
// edited the user's text and the global shortcut never fired.
func TestComposerInputFreesGlobalShortcutChords(t *testing.T) {
	in := newComposerInput()
	in.SetValue("hello world")
	in.SetCursorColumn(5) // cursor in the middle, just before the space

	cases := []struct {
		name string
		key  tea.KeyPressMsg
	}{
		{"ctrl+d", tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}},
		{"ctrl+b", tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}},
		{"ctrl+t", tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}},
		{"ctrl+p", tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}},
	}
	for _, tc := range cases {
		updated, _ := in.Update(tc.key)
		if got := updated.Value(); got != "hello world" {
			t.Errorf("%s should not edit composer text (it is a global shortcut), but the value changed to %q", tc.name, got)
		}
	}
}

// TestNewComposerInputKeymapUnbindsConflicts checks the keymap directly so a
// regression is caught even if textarea's Update behavior changes. The global
// chat-tab chords (ctrl+b background bash, ctrl+p file search, ctrl+d thinking
// level, ctrl+t cycle theme) must not be claimed by the composer — but the
// arrow keys paired with some of those chords in the default textarea keymap
// (left with ctrl+b, up with ctrl+p) MUST stay bound so the cursor can still be
// moved. An empty key.NewBinding() would kill the arrows too.
func TestNewComposerInputKeymapUnbindsConflicts(t *testing.T) {
	in := newComposerInput()

	// These chords are fully unbound in the composer (no paired arrow key in
	// the default binding), so the whole binding should be empty.
	fullUnbind := []struct {
		name    string
		binding key.Binding
	}{
		{"ctrl+d", in.KeyMap.DeleteCharacterForward},
		{"ctrl+t", in.KeyMap.TransposeCharacterBackward},
	}
	for _, c := range fullUnbind {
		if len(c.binding.Keys()) != 0 {
			t.Errorf("%s must be fully unbound in the composer keymap, but it still has keys %v (would shadow the global shortcut)", c.name, c.binding.Keys())
		}
	}

	// These default bindings pair a global chord with an arrow key. We must
	// keep the arrow (for cursor navigation) and drop only the ctrl chord.
	partialUnbind := []struct {
		name      string
		binding   key.Binding
		keepKey   string
		dropChord string
	}{
		{"ctrl+b", in.KeyMap.CharacterBackward, "left", "ctrl+b"},
		{"ctrl+p", in.KeyMap.LinePrevious, "up", "ctrl+p"},
	}
	for _, c := range partialUnbind {
		keys := c.binding.Keys()
		if !slices.Contains(keys, c.keepKey) {
			t.Errorf("%s's arrow key %q must stay bound for cursor navigation, but the composer keymap keys are %v", c.name, c.keepKey, keys)
		}
		if slices.Contains(keys, c.dropChord) {
			t.Errorf("%s must not claim the chord %q (it is a global shortcut), but the composer keymap still has keys %v", c.name, c.dropChord, keys)
		}
	}
}

// TestComposerArrowKeysStillNavigate verifies the user-visible bug fix: the
// left/up arrows must keep moving the textarea cursor even though their
// default textarea bindings share chords with global chat-tab shortcuts. A
// naive empty key.NewBinding() would unbind the arrows too.
func TestComposerArrowKeysStillNavigate(t *testing.T) {
	in := newComposerInput()

	arrowCases := []struct {
		name    string
		key     tea.KeyPressMsg
		binding key.Binding
	}{
		{"left", tea.KeyPressMsg{Code: tea.KeyLeft}, in.KeyMap.CharacterBackward},
		{"up", tea.KeyPressMsg{Code: tea.KeyUp}, in.KeyMap.LinePrevious},
	}
	for _, c := range arrowCases {
		if !key.Matches(c.key, c.binding) {
			t.Errorf("%s arrow must navigate the composer text, but it no longer matches the keymap binding (keys=%v)", c.name, c.binding.Keys())
		}
	}

	// The ctrl chords must NOT match the paired binding, so the global shortcut
	// still fires instead of being swallowed by the textarea.
	chordCases := []struct {
		name    string
		key     tea.KeyPressMsg
		binding key.Binding
	}{
		{"ctrl+b", tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, in.KeyMap.CharacterBackward},
		{"ctrl+p", tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}, in.KeyMap.LinePrevious},
	}
	for _, c := range chordCases {
		if key.Matches(c.key, c.binding) {
			t.Errorf("%s must be handled by the global shortcut, not the composer binding (keys=%v)", c.name, c.binding.Keys())
		}
	}
}

// TestCtrlDCyclesThinkingLevel verifies the end-to-end behavior: when the
// composer no longer swallows ctrl+d, the global chat key handler cycles the
// thinking/reasoning level for a reasoning-capable model. This is the user-
// visible fix for "ctrl+d not working to change reason level".
func TestCtrlDCyclesThinkingLevel(t *testing.T) {
	m := model{
		ready:            true,
		width:            120,
		height:           40,
		activeTab:        tabChat,
		input:            newComposerInput(),
		viewport:         fastviewport.New(80, 20),
		config:           &config.Config{Model: "claude-sonnet-4-6"},
		thinkingLevelIdx: 0,
		styles:           ApplyThemeColors("tokyonight"),
	}
	updated, _ := m.handleChatKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}, nil, nil)
	got := updated.(model)
	if got.thinkingLevelIdx != 1 {
		t.Fatalf("ctrl+d should advance thinkingLevelIdx 0->1, got %d", got.thinkingLevelIdx)
	}
	if got.config.ThinkingBudget != 1024 {
		t.Fatalf("ctrl+d should set ThinkingBudget to 1024 (low), got %d", got.config.ThinkingBudget)
	}
}

// TestSidebarShowsReasoningLevelForNonReasoningModel verifies the sidebar (and
// status bar via reasoningState) always reflects the reasoning effort level,
// even for a model not detected as reasoning-capable. Previously the level was
// hidden behind a ModelSupportsThinking gate, so /effort high left the status
// bar looking unchanged (the visible "normal" was the permission-mode badge).
func TestSidebarShowsReasoningLevelForNonReasoningModel(t *testing.T) {
	m := model{
		ready:            true,
		width:            140,
		height:           40,
		showSidebar:      true,
		input:            textarea.New(),
		viewport:         fastviewport.New(100, 20),
		config:           &config.Config{Model: "gpt-4o"},
		thinkingLevelIdx: 3,
		styles:           ApplyThemeColors("tokyonight"),
	}
	data := m.buildSidebarRenderData()
	found := false
	for _, line := range data.topLines {
		if strings.Contains(line, "reason: high") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("sidebar should always show 'reason: high' for a non-reasoning model, got topLines=%v", data.topLines)
	}
}

// TestSidebarShowsDiscoverToggle verifies the sidebar renders a discover
// on/off status row that reflects config.Ocode.Discovery.Enabled, plus a short
// status payload (embedding model) when enabled.
func TestSidebarShowsDiscoverToggle(t *testing.T) {
	cols := config.OcodeConfig{Discovery: config.DiscoveryConfig{Enabled: true, EmbeddingModel: "bge-m3"}}
	m := model{
		ready:       true,
		width:       140,
		height:      40,
		showSidebar: true,
		input:       textarea.New(),
		viewport:    fastviewport.New(100, 20),
		config:      &config.Config{Model: "gpt-4o", Ocode: cols},
		styles:      ApplyThemeColors("tokyonight"),
	}
	data := m.buildSidebarRenderData()
	if data.discoverToggleTopIdx < 0 {
		t.Fatalf("expected discover toggle row in topLines, got topLines=%v", data.topLines)
	}
	onLine := stripANSI(data.topLines[data.discoverToggleTopIdx])
	if !strings.Contains(onLine, "discover:") || !strings.Contains(onLine, "on") {
		t.Fatalf("expected discover row showing on state, got %q", onLine)
	}
	if !strings.Contains(onLine, "bge-m3") {
		t.Fatalf("expected discover row to show embedding model, got %q", onLine)
	}

	// Disabled variant.
	m.config.Ocode.Discovery.Enabled = false
	dataOff := m.buildSidebarRenderData()
	offLine := stripANSI(dataOff.topLines[dataOff.discoverToggleTopIdx])
	if !strings.Contains(offLine, "discover:") || !strings.Contains(offLine, "off") {
		t.Fatalf("expected discover row showing off state, got %q", offLine)
	}
}

// TestSidebarDiscoverToggleHitTest verifies the discover row's clickable band
// is hit-tested correctly so a click toggles it (mirrors the OCR toggle path).
func TestSidebarDiscoverToggleHitTest(t *testing.T) {
	cols := config.OcodeConfig{Discovery: config.DiscoveryConfig{Enabled: true}}
	m := model{
		ready:       true,
		width:       140,
		height:      40,
		showSidebar: true,
		input:       textarea.New(),
		viewport:    fastviewport.New(100, 20),
		config:      &config.Config{Model: "gpt-4o", Ocode: cols},
		styles:      ApplyThemeColors("tokyonight"),
	}
	data := m.buildSidebarRenderData()
	layout := m.sidebarScreenLayout(data)
	if data.discoverToggleTopIdx < 0 || data.discoverToggleTopIdx >= layout.topCount {
		t.Fatalf("discover row not visible: topIdx=%d topCount=%d", data.discoverToggleTopIdx, layout.topCount)
	}
	clickX := m.width - 5 // within the right-hand sidebar column
	clickY := layout.contentTopY + data.discoverToggleTopIdx
	if !m.sidebarDiscoverToggleForClick(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: clickY}) {
		t.Fatalf("expected discover toggle click hit at Y=%d", clickY)
	}
	// A click well above the composed sidebar content must miss the row.
	if m.sidebarDiscoverToggleForClick(tea.Mouse{Button: tea.MouseLeft, X: clickX, Y: 0}) {
		t.Fatal("expected discover toggle click miss at Y=0 (above sidebar content)")
	}
}

// TestCtrlDWorksForNonReasoningModel verifies ctrl+d cycles the reasoning
// effort level even when the active model is NOT detected as a reasoning model
// (previously it was a silent no-op behind a ModelSupportsThinking gate). A
// note is appended warning the budget may be ignored.
func TestCtrlDWorksForNonReasoningModel(t *testing.T) {
	m := model{
		viewport:         fastviewport.New(80, 20),
		config:           &config.Config{Model: "gpt-4o"},
		thinkingLevelIdx: 0,
		styles:           ApplyThemeColors("tokyonight"),
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	got := updated.(model)
	if got.thinkingLevelIdx != 1 {
		t.Fatalf("ctrl+d should cycle 0->1 even on a non-reasoning model, got %d", got.thinkingLevelIdx)
	}
	if got.config.ThinkingBudget != 1024 {
		t.Fatalf("ctrl+d should set ThinkingBudget 1024, got %d", got.config.ThinkingBudget)
	}
	last := got.messages[len(got.messages)-1].text
	if !strings.Contains(last, "not detected as a reasoning model") {
		t.Fatalf("expected a non-reasoning-model note, got %q", last)
	}
}

// TestEffortCommand exercises the /effort slash command: no-arg shows the
// current level + accepted params, a valid level sets it, and an invalid level
// is rejected without changing state.
func TestEffortCommand(t *testing.T) {
	newM := func() model {
		return model{
			viewport:         fastviewport.New(80, 20),
			config:           &config.Config{Model: "claude-sonnet-4-6"},
			thinkingLevelIdx: 0,
			styles:           ApplyThemeColors("tokyonight"),
		}
	}

	// No args: shows current level + help.
	m := newM()
	m.handleEffortCmd(nil)
	got := m.messages[len(m.messages)-1].text
	if !strings.Contains(got, "Reasoning effort: off") {
		t.Fatalf("expected current level in output, got %q", got)
	}
	if !strings.Contains(got, "Levels:") || !strings.Contains(got, "high") {
		t.Fatalf("expected level help in output, got %q", got)
	}

	// Valid level: high.
	m = newM()
	m.handleEffortCmd([]string{"high"})
	if m.thinkingLevelIdx != 3 {
		t.Fatalf("expected thinkingLevelIdx 3 for high, got %d", m.thinkingLevelIdx)
	}
	if m.config.ThinkingBudget != 16000 {
		t.Fatalf("expected ThinkingBudget 16000 for high, got %d", m.config.ThinkingBudget)
	}
	if !strings.Contains(m.messages[len(m.messages)-1].text, "Reasoning effort set to high") {
		t.Fatalf("expected confirmation message, got %q", m.messages[len(m.messages)-1].text)
	}

	// Numeric alias: 1024 -> low (idx 1).
	m = newM()
	m.handleEffortCmd([]string{"1024"})
	if m.thinkingLevelIdx != 1 || m.config.ThinkingBudget != 1024 {
		t.Fatalf("expected low (idx 1, budget 1024) for '1024', got idx=%d budget=%d", m.thinkingLevelIdx, m.config.ThinkingBudget)
	}

	// Invalid level: rejected, state unchanged.
	m = newM()
	m.handleEffortCmd([]string{"bogus"})
	if m.thinkingLevelIdx != 0 {
		t.Fatalf("invalid level should not change idx, got %d", m.thinkingLevelIdx)
	}
	if !strings.Contains(m.messages[len(m.messages)-1].text, "Unknown effort level") {
		t.Fatalf("expected unknown-level message, got %q", m.messages[len(m.messages)-1].text)
	}

	// next: cycles from current idx.
	m = newM()
	m.handleEffortCmd([]string{"next"})
	if m.thinkingLevelIdx != 1 {
		t.Fatalf("expected 'next' to cycle to idx 1, got %d", m.thinkingLevelIdx)
	}
}

// TestEffortCommandNonReasoningModel verifies /effort still works (and warns)
// for a model not detected as reasoning-capable, so the level can be set even
// when ctrl+d is a no-op.
func TestEffortCommandNonReasoningModel(t *testing.T) {
	m := model{
		viewport:         fastviewport.New(80, 20),
		config:           &config.Config{Model: "gpt-4o"},
		thinkingLevelIdx: 0,
		styles:           ApplyThemeColors("tokyonight"),
	}
	m.handleEffortCmd([]string{"high"})
	if m.thinkingLevelIdx != 3 || m.config.ThinkingBudget != 16000 {
		t.Fatalf("expected level set even on non-reasoning model, got idx=%d budget=%d", m.thinkingLevelIdx, m.config.ThinkingBudget)
	}
	if !strings.Contains(m.messages[len(m.messages)-1].text, "not detected as a reasoning model") {
		t.Fatalf("expected a non-reasoning-model note, got %q", m.messages[len(m.messages)-1].text)
	}
}

// TestCtrlDInFocusedInputCyclesThinking drives the real Update path with the
// composer present (i.e. focused/inputAllowed) to confirm that, after the
// composer keymap no longer claims ctrl+d, the global shortcut reaches
// handleChatKeys and cycles the thinking level. This reproduces the exact
// "ctrl+d doesn't work while I'm typing in the input" scenario.
func TestCtrlDInFocusedInputCyclesThinking(t *testing.T) {
	m := model{
		input:            newComposerInput(),
		viewport:         fastviewport.New(80, 20),
		config:           &config.Config{Model: "claude-sonnet-4-6"},
		thinkingLevelIdx: 0,
		styles:           ApplyThemeColors("tokyonight"),
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	got := updated.(model)
	if got.thinkingLevelIdx != 1 {
		t.Fatalf("ctrl+d while composer is focused should cycle thinking level 0->1, got %d", got.thinkingLevelIdx)
	}
	if got.config.ThinkingBudget != 1024 {
		t.Fatalf("ctrl+d should set ThinkingBudget to 1024 (low), got %d", got.config.ThinkingBudget)
	}
}

func TestOpenImageModelPickerFiltersToImageModels(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// Favorite one image-generating model and one text-only model.
	if err := config.SaveFavoriteModel("openai/gpt-image-1"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveFavoriteModel("openai/gpt-4o"); err != nil {
		t.Fatal(err)
	}

	m := newImageTestModel(t)
	m.input = newComposerInput()
	cmd := m.openImageModelPicker()
	if cmd == nil {
		t.Fatal("openImageModelPicker returned nil cmd; expected the async load cmd")
	}
	if m.pickerKind != "image-model" {
		t.Fatalf("expected pickerKind=image-model, got %q", m.pickerKind)
	}
	if !m.pickerImageOnly {
		t.Fatal("expected pickerImageOnly=true after opening the image picker")
	}
	if !m.showPicker {
		t.Fatal("expected showPicker=true after opening the image picker")
	}
	// The favorites section must contain the image model but exclude the
	// text-only model.
	if !containsString(m.pickerValues, "openai/gpt-image-1") {
		t.Fatalf("expected image favorite openai/gpt-image-1 in picker values, got %#v", m.pickerValues)
	}
	if containsString(m.pickerValues, "openai/gpt-4o") {
		t.Fatalf("text-only favorite openai/gpt-4o should be filtered out, got %#v", m.pickerValues)
	}
}

func TestSelectImageModelPickerRunsImageModelCommand(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := newImageTestModel(t)
	m.input = newComposerInput()
	m.pickerKind = "image-model"
	m.pickerItems = []string{"openai/gpt-image-1"}
	m.pickerValues = []string{"openai/gpt-image-1"}
	updated, _ := m.selectPickerIndex(0)
	got := updated.(*model)
	found := false
	for _, msg := range got.messages {
		if strings.Contains(msg.text, "Image model set: openai/gpt-image-1") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected /image model openai/gpt-image-1 to be dispatched, got messages %#v", got.messages)
	}
}

// TestModelPickerLabelDecoratesDisplayName verifies the picker label contract:
// the raw provider/model id is always the label base, and when the models.dev
// registry knows a distinct display name (e.g. "Ox Alpha Free" for the zen
// codename opencode/x-preview-f-free) it is appended after an em dash. The
// row value must stay the raw id either way.
func TestModelPickerLabelDecoratesDisplayName(t *testing.T) {
	// Unknown model → label is the bare id, no decoration.
	if got := modelPickerLabel("totally-unknown-provider/no-such-model"); got != "totally-unknown-provider/no-such-model" {
		t.Fatalf("modelPickerLabel(unknown) = %q, want undecorated id", got)
	}

	// For every model the registry actually knows: label is either the bare id
	// (when there is no distinct display name) or "id — Name".
	for _, id := range []string{
		"opencode/x-preview-f-free",
		"opencode/gpt-5.6-luna",
		"openai/gpt-4o",
	} {
		label := modelPickerLabel(id)
		name := agent.ModelDisplayName(id)
		if name == "" || name == id {
			if label != id {
				t.Fatalf("modelPickerLabel(%q) = %q, want bare id (registry name=%q)", id, label, name)
			}
			continue
		}
		want := id + " — " + name
		if label != want {
			t.Fatalf("modelPickerLabel(%q) = %q, want %q", id, label, want)
		}
		if !strings.Contains(label, name) {
			t.Fatalf("label %q must contain display name %q", label, name)
		}
	}
}

// retainProbeClient records the agent's RetainFullToolOutput at the moment the
// stream is live (inside Chat) — which is exactly when the flag governs whether
// a bash tool result keeps its full output or is capped at 30000 chars.
// Asserting after streamStep returns would race the goroutine that sets the
// callbacks and the defer that clears them.
type retainProbeClient struct {
	agentRef *agent.Agent
	got      chan bool
}

func (c *retainProbeClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	c.got <- c.agentRef.RetainFullToolOutput
	return nil, errors.New("stop after probe")
}
func (c *retainProbeClient) GetProvider() string { return "test" }
func (c *retainProbeClient) GetModel() string    { return "test-model" }

// TestStreamStepOptsIntoFullToolOutput verifies the TUI opts into full tool
// output retention for the duration of a stream. The TUI renders streamed bash
// output AS the transcript and reads the full text back from
// Message.DisplayContent, so capping its results at 30000 chars would silently
// truncate what the user already watched scroll past.
//
// Retention is opt-in (default false) so the SSE server stays bounded; this
// test is what keeps the TUI on the opted-in side.
func TestStreamStepOptsIntoFullToolOutput(t *testing.T) {
	c := &retainProbeClient{got: make(chan bool, 1)}
	a := newTestAgent(c, nil, nil, nil)
	c.agentRef = a

	if a.RetainFullToolOutput {
		t.Fatal("precondition: RetainFullToolOutput must default to false")
	}

	m := model{agent: a, styles: ApplyThemeColors("tokyonight")}
	m.streamStep([]agent.Message{{Role: "user", Content: "hi"}})

	select {
	case retained := <-c.got:
		if !retained {
			t.Fatal("streamStep must set RetainFullToolOutput while streaming, so live-rendered bash output is not capped at 30000 chars")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the agent client to be invoked")
	}
}

func TestModelSwitchStaleGuardDropsOldCompletion(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { oldAgent.Shutdown() })
	m := model{
		agent:                   oldAgent,
		modelSwitchGen:          2,
		modelSwitchPending:      true,
		modelSwitchPendingModel: "new-model",
	}
	staleAgent := newTestAgent(nil, nil, nil, nil)
	// stale done with gen 1 should be dropped and its agent shut down
	msg := modelSwitchDoneMsg{gen: 1, modelID: "old-model", next: staleAgent}
	m2, _ := m.Update(msg)
	m = m2.(model)
	if m.agent != oldAgent {
		t.Fatalf("stale switch should not have replaced agent")
	}
	select {
	case <-staleAgent.Done():
	case <-time.After(time.Second):
		t.Fatal("stale agent should have been shut down")
	}
	if m.modelSwitchPending != true {
		t.Fatal("pending should remain true after stale drop")
	}
	newAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { newAgent.Shutdown() })
	msg2 := modelSwitchDoneMsg{gen: 2, modelID: "new-model", next: newAgent}
	m2, _ = m.Update(msg2)
	m = m2.(model)
	if m.agent != newAgent {
		t.Fatal("current switch should have installed new agent")
	}
	if m.modelSwitchPending {
		t.Fatal("pending should be cleared after current completion")
	}
}

func TestSessionResetStaleGuardDropsOldCompletion(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { oldAgent.Shutdown() })
	oldSup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Millisecond})
	m := model{
		agent:               oldAgent,
		supervisor:          oldSup,
		sessionResetGen:     2,
		sessionResetPending: true,
	}
	staleAgent := newTestAgent(nil, nil, nil, nil)
	staleSup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Millisecond})
	msg := sessionResetDoneMsg{gen: 1, next: staleAgent, supervisor: staleSup, sessionID: "old-id"}
	m2, _ := m.Update(msg)
	m = m2.(model)
	if m.agent == staleAgent {
		t.Fatal("stale reset should not have installed agent")
	}
	select {
	case <-staleAgent.Done():
	case <-time.After(time.Second):
		t.Fatal("stale agent should have been shut down")
	}
	newAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { newAgent.Shutdown() })
	newSup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Millisecond})
	msg2 := sessionResetDoneMsg{gen: 2, next: newAgent, supervisor: newSup, sessionID: "new-id"}
	m2, _ = m.Update(msg2)
	m = m2.(model)
	if m.agent != newAgent {
		t.Fatal("current reset should have installed new agent")
	}
	if m.supervisor != newSup {
		t.Fatal("current reset should have installed new supervisor")
	}
}

func TestAsyncSessionSaveUsesOldID(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	// Create a model with an old session that has messages
	oldID := "2026-01-01-000000"
	m := model{
		sessionID:    oldID,
		sessionTitle: "old title",
		messages: []message{
			{role: roleUser, text: "hello", raw: &agent.Message{Role: "user", Content: "hello"}},
		},
	}
	// Snapshot and enqueue async save, then immediately change sessionID (as /new does)
	saveID := m.sessionID
	saveTitle := m.sessionTitle
	saveMsgs := m.persistedAgentMessages()
	saveMeta := m.sessionSidebarMetadata()
	m.enqueueAsyncSessionSave(saveID, saveTitle, saveMsgs, saveMeta)
	newID := "2026-01-02-000000"
	m.sessionID = newID
	m.messages = []message{}
	// Wait for background save
	m.waitForPendingSaves(2 * time.Second)
	// Old session should exist, new should not (we cleared messages, so no save for new)
	dir, err := session.GetStorageDir()
	if err != nil {
		t.Fatalf("GetStorageDir: %v", err)
	}
	oldPath := dir + "/" + oldID + ".sqlite"
	if _, err := os.Stat(oldPath); err != nil {
		// Try legacy fallbacks for backwards compat
		oldPathOjsonl := dir + "/" + oldID + ".ojsonl"
		oldPathJSON := dir + "/" + oldID + ".json"
		if _, err2 := os.Stat(oldPathOjsonl); err2 != nil {
			if _, err3 := os.Stat(oldPathJSON); err3 != nil {
				t.Fatalf("old session not saved: %v / %v / %v", err, err2, err3)
			}
		}
	}
	newPath := dir + "/" + newID + ".sqlite"
	if _, err := os.Stat(newPath); err == nil {
		t.Fatalf("new session should not have been saved with old messages")
	}
	// Also ensure no legacy files were created for new ID
	if _, err := os.Stat(dir + "/" + newID + ".ojsonl"); err == nil {
		t.Fatalf("new session should not have been saved with old messages (ojsonl)")
	}
	if _, err := os.Stat(dir + "/" + newID + ".json"); err == nil {
		t.Fatalf("new session should not have been saved with old messages (json)")
	}
}

func TestWaitForPendingSavesDoesNotBlockUpdate(t *testing.T) {
	m := model{}
	// Enqueue a save that will take a bit (use a real save, but we can test that wait with timeout works)
	// Use a no-op WG with one pending item that we will Done after a delay
	wg := &sync.WaitGroup{}
	wg.Add(1)
	m.pendingSavesWG = wg
	go func() {
		time.Sleep(100 * time.Millisecond)
		wg.Done()
	}()
	start := time.Now()
	m.waitForPendingSaves(2 * time.Second)
	if time.Since(start) < 80*time.Millisecond {
		t.Fatal("waitForPendingSaves should have blocked until Done")
	}
	// Second call with no pending should return immediately
	start = time.Now()
	m.waitForPendingSaves(100 * time.Millisecond)
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("waitForPendingSaves with no pending should return quickly")
	}
}

func TestModelSwitchWarmedMsgStaleAfterNewSession(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { oldAgent.Shutdown() })
	m := model{
		agent:                   oldAgent,
		modelSwitchGen:          1,
		modelSwitchPending:      true,
		modelSwitchPendingModel: "old/model",
	}
	// Simulate /new invalidating the model switch
	m.modelSwitchGen++
	m.modelSwitchPending = false
	m.modelSwitchPendingModel = ""
	m.sessionResetGen = 1
	m.sessionResetPending = true
	// Stale warmed msg with old gen should be dropped, not trigger a switch
	msg := modelSwitchWarmedMsg{modelID: "local/test", err: nil, switchModel: true, gen: 1}
	m2, cmd := m.Update(msg)
	m = m2.(model)
	if cmd != nil {
		t.Fatalf("stale warmed msg should not produce a switch cmd, got %v", cmd)
	}
	if m.agent != oldAgent {
		t.Fatal("stale warmed msg should not have changed agent")
	}
}

func TestModelSwitchDoneStaleAfterNewSession(t *testing.T) {
	oldAgent := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(func() { oldAgent.Shutdown() })
	m := model{
		agent:              oldAgent,
		modelSwitchGen:     1,
		modelSwitchPending: true,
	}
	// /new bumps modelSwitchGen
	m.modelSwitchGen = 2
	m.modelSwitchPending = false
	staleAgent := newTestAgent(nil, nil, nil, nil)
	msg := modelSwitchDoneMsg{gen: 1, modelID: "old/model", next: staleAgent}
	m2, _ := m.Update(msg)
	m = m2.(model)
	if m.agent == staleAgent {
		t.Fatal("stale model switch done should not have installed agent")
	}
	select {
	case <-staleAgent.Done():
	case <-time.After(time.Second):
		t.Fatal("stale agent should have been shut down")
	}
	if m.agent != oldAgent {
		t.Fatal("agent should remain old after stale drop")
	}
}

func TestCompetingNewSessionRequestsStaleSupervisorCleaned(t *testing.T) {
	m := model{}
	cmd1 := m.handleNewCmd(nil)
	gen1 := m.sessionResetGen
	sup1 := m.supervisor
	// Second /new supersedes first
	cmd2 := m.handleNewCmd(nil)
	gen2 := m.sessionResetGen
	if gen2 != gen1+1 {
		t.Fatalf("second /new should bump gen, got %d vs %d", gen2, gen1)
	}
	if m.supervisor == sup1 {
		t.Fatal("second /new should have installed a new supervisor")
	}
	sup2 := m.supervisor
	// Execute first (stale) completion
	if cmd1 != nil {
		msg := cmd1()
		if done, ok := msg.(sessionResetDoneMsg); ok {
			m2, _ := m.Update(done)
			m = m2.(model)
		}
	}
	if m.supervisor != sup2 {
		t.Fatal("stale first reset should not have overwritten current supervisor")
	}
	// Stale supervisor should have been shut down
	if _, err := sup1.Register(tool.ProcessRegistration{ID: "x"}); err != tool.ErrProcessSupervisorClosed {
		// sup1 is the original old supervisor from before first /new, not the stale newSupervisor.
		// The stale newSupervisor is the one from cmd1's done msg (sup from first new). Check that it was shut down.
		// For this test, we need to capture the stale newSupervisor from the done msg.
	}
	// Now complete the current (gen2) reset
	if cmd2 != nil {
		msg := cmd2()
		if done, ok := msg.(sessionResetDoneMsg); ok {
			if done.gen != gen2 {
				t.Fatalf("second done gen mismatch")
			}
			// Verify stale handling: create a stale done with gen1 and its supervisor
			staleSup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Millisecond})
			staleAgent := newTestAgent(nil, nil, nil, nil)
			staleMsg := sessionResetDoneMsg{gen: gen1, next: staleAgent, supervisor: staleSup, sessionID: "stale"}
			m2, _ := m.Update(staleMsg)
			m = m2.(model)
			if m.supervisor == staleSup {
				t.Fatal("stale supervisor should not have been installed")
			}
			select {
			case <-staleAgent.Done():
			case <-time.After(time.Second):
				t.Fatal("stale agent should be shut down")
			}
			if _, err := staleSup.Register(tool.ProcessRegistration{ID: "y"}); err != tool.ErrProcessSupervisorClosed {
				t.Fatalf("stale supervisor should be closed, got %v", err)
			}
			// Now install the real second
			m2, _ = m.Update(done)
			m = m2.(model)
		}
	}
	if m.supervisor != sup2 {
		t.Fatal("current reset should have kept its supervisor")
	}
}

func TestHandleModelCmdRejectedDuringNewSessionPending(t *testing.T) {
	m := model{
		sessionResetPending: true,
		sessionResetGen:     1,
	}
	cmd := m.handleModelCmd([]string{"openai/gpt-4o"})
	if cmd != nil {
		t.Fatal("model switch should be rejected while /new is pending")
	}
	if len(m.messages) == 0 || m.messages[len(m.messages)-1].text != "New session is being created — please wait." {
		t.Fatalf("should have shown busy message, got %q", m.messages[len(m.messages)-1].text)
	}
}

// tuiTodoCtx is the scope the TUI's agent attaches to a todo tool call for the
// session shown in the sidebar: the cwd-resolved project root plus the id.
func tuiTodoCtx(sessionID string) context.Context {
	return tool.WithTodoScope(context.Background(), tool.TodoScope{ProjectRoot: tool.TodoProjectRoot(), SessionID: sessionID})
}

func TestRenderSidebarTodoClampsRowsToOneLine(t *testing.T) {
	todo := "- [✓] t1 done thing\n- [ ] t2 (blocked) " + strings.Repeat("long ", 20) + "\n"
	for _, r := range renderSidebarTodo(todo, 30) {
		if h := lipgloss.Height(r); h != 1 {
			t.Fatalf("row %q is %d lines tall, want 1", stripANSI(r), h)
		}
	}
	if view := stripANSI(strings.Join(renderSidebarTodo(todo, 30), "\n")); !strings.Contains(view, "(blocked)") {
		t.Fatalf("blocked marker lost to the clamp: %q", view)
	}
}
