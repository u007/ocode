//go:build !windows

package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/redact"
)

// printfLines is a fake-CLI body that prints each line to stdout. The lines must
// not contain single quotes.
func printfLines(lines ...string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("printf '%s\\n' '" + l + "'\n")
	}
	return b.String()
}

// streamClient is a claude-code client wired to a fake CLI body, with every
// delta recorded as "kind:text".
func streamClient(t *testing.T, body string) (*GenericClient, *[]string) {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	var deltas []string
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: fakeClaude(t, body),
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	c.SetOnDelta(func(kind, text string) { deltas = append(deltas, kind+":"+text) })
	return c, &deltas
}

const (
	topTextDelta  = `{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`
	topThinkDelta = `{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"`
	blockStart    = `{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`
)

// A partial text delta is emitted live, and the full assistant block that
// follows adds nothing the deltas did not already carry.
func TestChatClaudeCodeStreamsPartialTextOnce(t *testing.T) {
	c, deltas := streamClient(t, printfLines(
		blockStart,
		topTextDelta+`hel"}}}`,
		topTextDelta+`lo"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`,
		`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_stop","index":0}}`,
		`{"type":"result","result":"hello","is_error":false}`,
	))
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"text:hel", "text:lo"}; strings.Join(*deltas, "|") != strings.Join(want, "|") {
		t.Fatalf("deltas = %v, want %v", *deltas, want)
	}
	if msg.Content != "hello" {
		t.Fatalf("content = %q", msg.Content)
	}
}

// When the full block extends what streamed, only the unstreamed remainder is
// emitted.
func TestChatClaudeCodeEmitsSnapshotRemainder(t *testing.T) {
	c, deltas := streamClient(t, printfLines(
		blockStart,
		topTextDelta+`hel"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"hello world"}]}}`,
		`{"type":"result","result":"hello world","is_error":false}`,
	))
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"text:hel", "text:lo world"}; strings.Join(*deltas, "|") != strings.Join(want, "|") {
		t.Fatalf("deltas = %v, want %v", *deltas, want)
	}
	if msg.Content != "hello world" {
		t.Fatalf("content = %q", msg.Content)
	}
}

// A sub-agent's partial events are internal detail, so only the top level streams.
func TestChatClaudeCodeIgnoresSubAgentStreamEvents(t *testing.T) {
	c, deltas := streamClient(t, printfLines(
		`{"type":"stream_event","parent_tool_use_id":"toolu_1","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"SUB"}}}`,
		topTextDelta+`MAIN"}}}`,
		`{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"content":[{"type":"text","text":"SUB"}]}}`,
		`{"type":"assistant","parent_tool_use_id":null,"message":{"content":[{"type":"text","text":"MAIN"}]}}`,
		`{"type":"result","result":"MAIN","is_error":false}`,
	))
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"text:MAIN"}; strings.Join(*deltas, "|") != strings.Join(want, "|") {
		t.Fatalf("deltas = %v, want %v", *deltas, want)
	}
	if msg.Content != "MAIN" {
		t.Fatalf("content = %q, want MAIN", msg.Content)
	}
}

// Thinking streams as reasoning deltas. A thinking block with no deltas is
// emitted whole, and the message keeps every thinking block joined.
func TestChatClaudeCodeStreamsReasoningAndKeepsReasoningContent(t *testing.T) {
	c, deltas := streamClient(t, printfLines(
		`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}}`,
		topThinkDelta+`think"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"think"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"more"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"answer"}]}}`,
		`{"type":"result","result":"answer","is_error":false}`,
	))
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"reasoning:think", "reasoning:more", "text:answer"}; strings.Join(*deltas, "|") != strings.Join(want, "|") {
		t.Fatalf("deltas = %v, want %v", *deltas, want)
	}
	if msg.ReasoningContent != "think\n\nmore" {
		t.Fatalf("reasoning content = %q", msg.ReasoningContent)
	}
	if msg.Content != "answer" {
		t.Fatalf("content = %q, want answer", msg.Content)
	}
}

// Tool calls run in the CLI. Each start and result reaches the external hook
// as display only, with secrets redacted and output capped, and the message
// still carries no ToolCalls.
func TestChatClaudeCodeExternalToolEventsAreRedactedAndCapped(t *testing.T) {
	big := strings.Repeat("x", 5000)
	body := printfLines(
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"echo AKIAIOSFODNN7EXAMPLE","description":"Print key"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"key AKIAIOSFODNN7EXAMPLE"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Write","input":{"file_path":"big.txt","content":"`+big+`"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"`+big+`"}]}]}}`,
		`{"type":"result","result":"done","is_error":false}`,
	)
	c, _ := streamClient(t, body)
	c.Redaction = &redact.NetHook{Registry: redact.NewRegistry("net"), Enabled: true}
	var events []ExternalToolEvent
	c.ExternalToolFn = func(ev ExternalToolEvent) { events = append(events, ev) }

	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatalf("tool calls must stay display-only, got %#v", msg.ToolCalls)
	}
	if len(events) != 4 {
		t.Fatalf("got %d external events, want 4: %+v", len(events), events)
	}
	start, result := events[0], events[1]
	if start.CallID != "t1" || start.Tool != "bash" || start.Done || !strings.Contains(start.Args, "command") {
		t.Fatalf("bash start = %+v", start)
	}
	if strings.Contains(start.Args, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("secret reached the start event: %q", start.Args)
	}
	if result.CallID != "t1" || !result.Done || strings.Contains(result.Output, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("bash result = %+v", result)
	}
	write := events[2]
	if write.CallID != "t2" || write.Tool != "write" || write.Done {
		t.Fatalf("write start = %+v", write)
	}
	// Over the cap the readable input summary replaces the JSON.
	if write.Args != ` file_path="big.txt"` {
		t.Fatalf("oversized args = %q", write.Args)
	}
	capped := events[3]
	if capped.CallID != "t2" || !capped.Done {
		t.Fatalf("write result = %+v", capped)
	}
	if !strings.HasSuffix(capped.Output, "…") || len(capped.Output) != 4000+len("…") {
		t.Fatalf("output not capped at 4000 bytes: len=%d", len(capped.Output))
	}
}

// A hook that did not succeed becomes a notice row; a success adds nothing.
func TestChatClaudeCodeHookFailureNotice(t *testing.T) {
	c, _ := streamClient(t, printfLines(
		`{"type":"system","subtype":"hook_response","hook_name":"PreToolUse:Bash","hook_event":"PreToolUse","output":"blocked-by-test\n","stdout":"","stderr":"blocked-by-test\n","exit_code":2,"outcome":"error"}`,
		`{"type":"system","subtype":"hook_response","hook_name":"PostToolUse:Bash","hook_event":"PostToolUse","output":"","stdout":"","stderr":"","exit_code":0,"outcome":"success"}`,
		`{"type":"system","subtype":"hook_response","hook_name":"Stop:Command","hook_event":"Stop","output":"","stdout":"","stderr":"","exit_code":1,"outcome":"error"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}`,
		`{"type":"result","result":"ok","is_error":false}`,
	))
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	want := ClaudeToolNoticeHeader + "\n" +
		"✗ hook PreToolUse:Bash (exit 2): blocked-by-test\n" +
		"✗ hook Stop:Command (exit 1)"
	if msg.Notice != want {
		t.Fatalf("notice = %q, want %q", msg.Notice, want)
	}
}

// readStdinContent parses the content of the single user line a fake CLI read
// from stdin. Content is an array here, so it cannot use stdinUserLine.
func readStdinContent(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Type    string `json:"type"`
		Message struct {
			Content []map[string]any `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &line); err != nil {
		t.Fatalf("stdin line is not JSON: %v\n%s", err, data)
	}
	if line.Type != "user" {
		t.Fatalf("stdin line type = %q", line.Type)
	}
	return line.Message.Content
}

// Images go to the CLI as base64 blocks ahead of the text.
func TestChatClaudeCodeSendsImagesOnStdin(t *testing.T) {
	stdinFile := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_CLAUDE_STDIN", stdinFile)
	c, _ := streamClient(t, `IFS= read -r line
printf '%s\n' "$line" > "$FAKE_CLAUDE_STDIN"
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}'
printf '%s\n' '{"type":"result","result":"ok","is_error":false}'
`)
	messages := []Message{{
		Role:    "user",
		Content: "look",
		Images:  []Image{{MIMEType: "image/png", Data: "aGk="}},
	}}
	if _, err := runFakeClaude(t, c, messages); err != nil {
		t.Fatal(err)
	}
	blocks := readStdinContent(t, stdinFile)
	if len(blocks) != 2 {
		t.Fatalf("content blocks = %#v, want image then text", blocks)
	}
	src, _ := blocks[0]["source"].(map[string]any)
	if blocks[0]["type"] != "image" || src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] != "aGk=" {
		t.Fatalf("image block = %#v", blocks[0])
	}
	if blocks[1]["type"] != "text" || blocks[1]["text"] != "look" {
		t.Fatalf("text block = %#v", blocks[1])
	}
}

// An image-only user message is a valid prompt: it sends the image and no text
// block.
func TestChatClaudeCodeImageOnlyMessageIsAPrompt(t *testing.T) {
	stdinFile := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_CLAUDE_STDIN", stdinFile)
	c, _ := streamClient(t, `IFS= read -r line
printf '%s\n' "$line" > "$FAKE_CLAUDE_STDIN"
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}'
printf '%s\n' '{"type":"result","result":"ok","is_error":false}'
`)
	messages := []Message{{Role: "user", Images: []Image{{MIMEType: "image/jpeg", Data: "anBn"}}}}
	if _, err := runFakeClaude(t, c, messages); err != nil {
		t.Fatalf("image-only message refused: %v", err)
	}
	blocks := readStdinContent(t, stdinFile)
	if len(blocks) != 1 || blocks[0]["type"] != "image" {
		t.Fatalf("content blocks = %#v, want one image block", blocks)
	}
}

// The streaming flags are part of every run, side queries included, so the
// live text and hook rows do not depend on the mode.
func TestChatClaudeCodeStreamingFlagsInEveryMode(t *testing.T) {
	for _, side := range []bool{false, true} {
		c, _ := streamClient(t, printfLines(`{"type":"result","result":"ok","is_error":false}`))
		c.claudeSideQuery = side
		if _, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}}); err != nil {
			t.Fatalf("side=%v: %v", side, err)
		}
		args := readFakeArgs(t)
		for _, flag := range []string{"--include-partial-messages", "--include-hook-events"} {
			if !hasArg(args, flag) {
				t.Fatalf("side=%v: %s missing from %v", side, flag, args)
			}
		}
		if got := argValue(args, "--thinking-display"); got != "summarized" {
			t.Fatalf("side=%v: thinking-display = %q, want summarized", side, got)
		}
	}
}
