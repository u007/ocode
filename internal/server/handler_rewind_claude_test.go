package server

import (
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/session"
)

// A rewind drops the CLI session id and arms the fresh-start marker so the next
// turn cannot resume the abandoned Claude Code conversation. The resident agent
// must be reset too; file changes are untouched, only the transcript and its
// metadata are rewritten.
func TestRewindMarksClaudeCodeForFreshStart(t *testing.T) {
	f := newRewindFixture(t, rewindMessages())
	client := &agent.GenericClient{Provider: "claude-code", Model: "sonnet", WorkDir: f.root}
	as := f.resident(client, rewindMessages())
	as.agent.SetClaudeCodeSessionID("old-cli-session")
	if err := session.UpdateMetadataForDir(f.root, f.id, func(md map[string]any) {
		md[agent.ClaudeCodeSessionMetadataKey] = "old-cli-session"
	}); err != nil {
		t.Fatal(err)
	}
	token := f.arm(2, "replace me", 2)

	job := &turnJob{content: "edited replacement", rewindToken: token, persistAck: make(chan struct{})}
	if !f.handler.commitPendingRewindTurn(f.id, &sessionEntry{ProjectRoot: f.root, SessionID: f.id}, job) {
		t.Fatalf("commitPendingRewindTurn failed: %v", job.err)
	}

	md, err := session.ReadMetadataForDir(f.root, f.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := md[agent.ClaudeCodeSessionMetadataKey]; ok {
		t.Fatalf("old Claude Code session id survived rewind: %v", md)
	}
	if pending, _ := md[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatalf("rewind marker missing from metadata: %v", md)
	}
	// The live agent must be reset too, or the parked CLI run keeps resuming.
	if got := as.agent.ClaudeCodeSessionID(); got != "" {
		t.Fatalf("live agent kept CLI session id %q after rewind", got)
	}
	if !as.agent.ClaudeCodeRewindPending() {
		t.Fatal("live agent did not arm the rewind marker")
	}
}
