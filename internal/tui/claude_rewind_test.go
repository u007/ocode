package tui

import (
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/session"
)

// The rewind marker must survive metadata round-trips so a restart before the
// restored send still starts a fresh Claude Code conversation.
func TestClaudeRewindMetadataRoundTrip(t *testing.T) {
	gc := &agent.GenericClient{Provider: "claude-code", Model: "sonnet"}
	a := newTestAgent(gc, nil, nil, nil)
	m := model{agent: a}

	m.restoreSessionMetadata(map[string]any{
		agent.ClaudeCodeSessionMetadataKey: "old-cli-session",
		agent.ClaudeCodeRewindMetadataKey:  true,
	})
	if got := a.ClaudeCodeSessionID(); got != "old-cli-session" {
		t.Fatalf("restored CLI session id = %q", got)
	}
	if !a.ClaudeCodeRewindPending() {
		t.Fatal("restored rewind marker was not applied to the agent")
	}

	if !a.ResetClaudeCodeConversation() {
		t.Fatal("ResetClaudeCodeConversation returned false for a Claude Code agent")
	}
	meta := m.sessionSidebarMetadata()
	if _, ok := meta[agent.ClaudeCodeSessionMetadataKey]; ok {
		t.Fatalf("old CLI session id survived reset: %v", meta)
	}
	if pending, _ := meta[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatalf("rewind marker missing after reset: %v", meta)
	}

	a.SetClaudeCodeSessionID("fresh-cli-session")
	meta = m.sessionSidebarMetadata()
	if got := meta[agent.ClaudeCodeSessionMetadataKey]; got != "fresh-cli-session" {
		t.Fatalf("fresh CLI session id = %v, want fresh-cli-session", got)
	}
	if _, ok := meta[agent.ClaudeCodeRewindMetadataKey]; ok {
		t.Fatalf("rewind marker survived a captured session id: %v", meta)
	}
}

// A session save/reload must keep the marker so a restart before the restored
// send still starts a fresh CLI conversation.
func TestClaudeRewindMarkerSurvivesSessionReload(t *testing.T) {
	root := t.TempDir()
	id := session.NewSessionID()
	gc := &agent.GenericClient{Provider: "claude-code", Model: "sonnet"}
	a := newTestAgent(gc, nil, nil, nil)
	m := model{agent: a, workDir: root, sessionID: id}
	m.restoreSessionMetadata(map[string]any{agent.ClaudeCodeRewindMetadataKey: true})

	msgs := []agent.Message{{Role: "user", Content: "kept", UserSeq: 1}}
	if err := session.SaveForDir(root, id, "rewind", msgs, m.sessionSidebarMetadata()); err != nil {
		t.Fatal(err)
	}
	loaded, err := session.LoadForDir(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if pending, _ := loaded.Metadata[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatalf("marker lost on disk: %v", loaded.Metadata)
	}

	// A fresh agent on reload has no in-memory marker; the persisted one must
	// restore it through the owned-key path.
	fresh := newTestAgent(&agent.GenericClient{Provider: "claude-code"}, nil, nil, nil)
	reloaded := model{agent: fresh, workDir: root, sessionID: id}
	reloaded.sessionBaseMetadata = sessionBaseFromLoaded(loaded.Metadata)
	reloaded.restoreSessionMetadata(loaded.Metadata)
	if !fresh.ClaudeCodeRewindPending() {
		t.Fatal("marker did not survive save and reload")
	}
	if pending, _ := reloaded.sessionSidebarMetadata()[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatal("reloaded session dropped the marker on its next save")
	}
}

// A rewind is session-level: on a non-Claude model the picker still arms the
// marker, so a later switch to claude-code starts fresh and replays the kept
// turns instead of hard-erroring on the missing CLI session id.
func TestClaudeRewindMarkerArmedOnNonClaudeModel(t *testing.T) {
	gc := &agent.GenericClient{Provider: "openai", Model: "gpt-5"}
	a := newTestAgent(gc, nil, nil, nil)
	m := model{agent: a}

	if a.ResetClaudeCodeConversation() {
		t.Fatal("ResetClaudeCodeConversation must be a no-op outside Claude Code")
	}
	a.SetClaudeCodeRewindPending(true) // the picker path arms it explicitly
	meta := m.sessionSidebarMetadata()
	if pending, _ := meta[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatalf("non-Claude rewind did not arm the marker: %v", meta)
	}
	if _, ok := meta[agent.ClaudeCodeSessionMetadataKey]; ok {
		t.Fatalf("non-Claude rewind wrote a CLI session id: %v", meta)
	}
}
