package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claudeRewindFake(t *testing.T) string {
	t.Helper()
	body := "printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"fresh-id\"}'\n"
	body += "IFS= read -r line\nprintf '%s\\n' \"$line\" > \"$FAKE_CLAUDE_STDIN\"\n"
	body += "printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}'\n"
	body += "printf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\",\"is_error\":false}'\n"
	return fakeClaude(t, body)
}

func claudeRewindClient(t *testing.T) *GenericClient {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	stdinFile := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_CLAUDE_STDIN", stdinFile)
	return &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: claudeRewindFake(t),
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
}

func claudeRewindStore(t *testing.T, id string, pending bool) {
	t.Helper()
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load:          func(string, string) (string, error) { return id, nil },
		Save:          func(string, string, string) error { return nil },
		RewindPending: func(string, string) (bool, error) { return pending, nil },
	})
	t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })
}

func rewindMessages() []Message {
	return []Message{
		{Role: "user", Content: "earlier question"},
		{Role: "assistant", Content: "earlier answer"},
		{Role: "user", Content: "restored question"},
	}
}

func TestClaudeCodeRewindStartsFreshSessionWithKeptContext(t *testing.T) {
	claudeRewindStore(t, "", false)
	c := claudeRewindClient(t)
	c.setClaudeRewindPending(true)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}

	args := readFakeArgs(t)
	if got := argValue(args, "--resume"); got != "" {
		t.Fatalf("rewind must not resume the old CLI session, got --resume %q (args=%v)", got, args)
	}
	content := readStdinUserLine(t, os.Getenv("FAKE_CLAUDE_STDIN")).Message.Content
	for _, want := range []string{"[ocode:rewind-context]", "User: earlier question", "Assistant: earlier answer", "restored question"} {
		if !strings.Contains(content, want) {
			t.Fatalf("prompt = %q, want it to contain %q", content, want)
		}
	}
	if c.claudeRewindPendingPeek() {
		t.Fatal("in-memory rewind marker was not consumed")
	}
}

func TestClaudeCodeRewindMarkerFromStore(t *testing.T) {
	// A restart between commit and send leaves only the persisted marker.
	claudeRewindStore(t, "", true)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "" {
		t.Fatalf("persisted rewind must not resume, got --resume %q", got)
	}
	content := readStdinUserLine(t, os.Getenv("FAKE_CLAUDE_STDIN")).Message.Content
	if !strings.Contains(content, "User: earlier question") {
		t.Fatalf("prompt = %q, want kept prefix", content)
	}
}

func TestClaudeCodePlainTurnStillResumes(t *testing.T) {
	claudeRewindStore(t, "stored-id", false)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "stored-id" {
		t.Fatalf("--resume = %q, want stored-id", got)
	}
	content := readStdinUserLine(t, os.Getenv("FAKE_CLAUDE_STDIN")).Message.Content
	if strings.Contains(content, "rewind-context") {
		t.Fatalf("ordinary turn must not inject rewind context: %q", content)
	}
}

func TestAgentResetClaudeCodeConversationKillsParkedRun(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_CLAUDE_ARGS", argsFile)
	path := fakeClaude(t, `IFS= read -r first
printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","description":"working"}]}'
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"started"}]}}'
printf '%s\n' '{"type":"result","result":"started","is_error":false}'
IFS= read -r second
cat > /dev/null
`)
	claudeRewindStore(t, "stored-id", false)
	c := &GenericClient{
		Provider:                   "claude-code",
		Model:                      "sonnet",
		WorkDir:                    t.TempDir(),
		claudeCLIPathOverride:      path,
		PermissionModeFn:           func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:        allowAllClaudeApprove,
		ClaudeCodeInjectionPending: func() bool { return true },
	}
	t.Cleanup(c.closeParkedClaudeCodeRun)
	a := &Agent{client: c}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "start"}}, nil); err != nil {
		t.Fatal(err)
	}
	if !c.hasParkedClaudeCodeRun() {
		t.Fatal("run did not park before reset")
	}
	c.setClaudeSessionID("stored-id")
	if !a.ResetClaudeCodeConversation() {
		t.Fatal("ResetClaudeCodeConversation returned false for a Claude Code client")
	}
	if c.hasParkedClaudeCodeRun() {
		t.Fatal("reset left a parked CLI run alive with the old history")
	}
	if got := c.claudeSessionIDValue(); got != "" {
		t.Fatalf("reset left CLI session id %q", got)
	}
	if !c.claudeRewindPendingPeek() {
		t.Fatal("reset did not arm the rewind marker")
	}
}

// A missing CLI session id with no rewind marker is still a hard error: the
// marker is the only thing that authorizes starting fresh with earlier turns.
func TestClaudeCodeMissingSessionIDWithoutRewindErrors(t *testing.T) {
	prev := currentClaudeCodeSessionStore()
	t.Cleanup(func() { SetClaudeCodeSessionStore(prev) })
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load:          func(string, string) (string, error) { return "", nil },
		Save:          func(string, string, string) error { return nil },
		RewindPending: func(string, string) (bool, error) { return false, nil },
	})
	c := &GenericClient{
		Provider:            "claude-code",
		Model:               "sonnet",
		WorkDir:             t.TempDir(),
		PermissionModeFn:    func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn: allowAllClaudeApprove,
	}
	_, err := c.chatClaudeCode(context.Background(), []Message{
		{Role: "user", Content: "earlier question"},
		{Role: "assistant", Content: "earlier answer"},
		{Role: "user", Content: "next question"},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "stored Claude session id is missing") {
		t.Fatalf("err = %v, want the missing-session-id error", err)
	}
}

// A failed metadata write at rewind time can leave the old CLI id on disk while
// the in-memory marker is armed. The marker must win: hydrating the id first
// would resume the conversation the rewind truncated away.
func TestClaudeCodeRewindDoesNotHydrateAStaleStoredID(t *testing.T) {
	claudeRewindStore(t, "old-id", false)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")
	c.setClaudeRewindPending(true)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "" {
		t.Fatalf("a pending rewind must not resume the stored id, got --resume %q", got)
	}
	if content := readStdinUserLine(t, os.Getenv("FAKE_CLAUDE_STDIN")).Message.Content; !strings.Contains(content, "User: earlier question") {
		t.Fatalf("prompt = %q, want the kept prefix", content)
	}
}

// The same ordering across a restart: a persisted marker must beat a stale
// persisted CLI id.
func TestClaudeCodePersistedRewindOverridesAStaleStoredID(t *testing.T) {
	claudeRewindStore(t, "old-id", true)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "" {
		t.Fatalf("a persisted rewind must not resume the stored id, got --resume %q", got)
	}
}
