package server

import (
	"net/http"
	"os"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/session"
)

// claudeIDStoredChat saves a chat on an other-provider model that still carries
// a stored Claude Code CLI session id, the state a chat is left in after it
// switches away from Claude Code.
func claudeIDStoredChat(t *testing.T, f cwdFixture, extra map[string]any) string {
	t.Helper()
	md := map[string]any{agent.ClaudeCodeSessionMetadataKey: "cli-old"}
	for k, v := range extra {
		md[k] = v
	}
	return f.saveChat(t, "openai/gpt-test", md)
}

// assertFolderMoveStored checks the chat's disk state after a folder change:
// the stored CLI id is gone and the rewind marker is armed or not, as wanted.
func assertFolderMoveStored(t *testing.T, f cwdFixture, sid string, wantArmed bool) {
	t.Helper()
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := md[agent.ClaudeCodeSessionMetadataKey]; ok {
		t.Fatalf("stored CLI session id %v kept after the folder moved", id)
	}
	armed, _ := md[agent.ClaudeCodeRewindMetadataKey].(bool)
	if armed != wantArmed {
		t.Fatalf("rewind marker armed = %v, want %v: %v", armed, wantArmed, md)
	}
}

// TestPutSessionCwdDropsStoredClaudeSessionOnFolderMove: a chat that used Claude
// Code and now sits on another model loses its stored CLI id when its folder
// moves, in the same write, and the rewind marker is armed so a later switch back
// starts fresh.
func TestPutSessionCwdDropsStoredClaudeSessionOnFolderMove(t *testing.T) {
	f := newCwdFixture(t)
	sid := claudeIDStoredChat(t, f, nil)

	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusOK {
		t.Fatalf("PUT cwd = %d: %s", rec.Code, rec.Body.String())
	}
	assertFolderMoveStored(t, f, sid, true)
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := md[activeCwdMetadataKey].(string); got != f.sub {
		t.Fatalf("active_cwd = %q, want %q", got, f.sub)
	}
}

// TestPutSessionCwdKeepsStoredClaudeSessionWhenFolderUnchanged: setting the folder
// the chat already has is not a move, so the CLI id and the marker are untouched.
func TestPutSessionCwdKeepsStoredClaudeSessionWhenFolderUnchanged(t *testing.T) {
	f := newCwdFixture(t)
	sid := claudeIDStoredChat(t, f, map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)

	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusOK {
		t.Fatalf("PUT cwd = %d: %s", rec.Code, rec.Body.String())
	}
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := md[agent.ClaudeCodeSessionMetadataKey].(string); got != "cli-old" {
		t.Fatalf("stored CLI id = %q, want it kept when the folder is unchanged: %v", got, md)
	}
	if _, armed := md[agent.ClaudeCodeRewindMetadataKey]; armed {
		t.Fatalf("rewind marker armed without a folder move: %v", md)
	}
}

// TestPutSessionCwdArmsNothingWithoutStoredClaudeSession: a chat that never
// stored a CLI id gets no rewind marker when its folder moves.
func TestPutSessionCwdArmsNothingWithoutStoredClaudeSession(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", map[string]any{})

	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusOK {
		t.Fatalf("PUT cwd = %d: %s", rec.Code, rec.Body.String())
	}
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if _, armed := md[agent.ClaudeCodeRewindMetadataKey]; armed {
		t.Fatalf("rewind marker armed for a chat with no stored CLI id: %v", md)
	}
}

// TestPutSessionCwdClearsResidentClaudeSessionOnFolderMove: a resident agent can
// still hold the old CLI id in memory after its chat switched model. The move
// clears that copy too, so it cannot win over the disk.
func TestPutSessionCwdClearsResidentClaudeSessionOnFolderMove(t *testing.T) {
	f := newCwdFixture(t)
	sid := claudeIDStoredChat(t, f, nil)
	as := claudeCodeAsForTest(t, f, sid, "cli-old")

	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusOK {
		t.Fatalf("PUT cwd = %d: %s", rec.Code, rec.Body.String())
	}
	if id := as.agent.ClaudeCodeSessionID(); id != "" {
		t.Fatalf("resident CLI session id = %q, want cleared", id)
	}
	if !as.agent.ClaudeCodeRewindPending() {
		t.Fatal("resident rewind marker not armed after the folder moved")
	}
	assertFolderMoveStored(t, f, sid, true)
}

// TestMovedFolderResetPersistsStoredClaudeSessionForOtherModel: a chat on another
// model whose folder vanished still loses its stored CLI id, so a later switch
// back to Claude Code does not resume the old folder's session.
func TestMovedFolderResetPersistsStoredClaudeSessionForOtherModel(t *testing.T) {
	f := newCwdFixture(t)
	sid := claudeIDStoredChat(t, f, map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)
	a := agent.NewAgent(&scriptedAutoContinueClient{}, nil, nil, nil)
	a.SetWorkDir(f.proj)
	a.SetActiveCwd(f.sub)
	as := &agentSession{agent: a, model: "openai/gpt-test"}
	if err := os.Remove(f.sub); err != nil {
		t.Fatal(err)
	}

	if got := f.h.checkActiveCwdAtTurnStart(sid, as); got != f.sub {
		t.Fatalf("dropped = %q, want %q", got, f.sub)
	}
	assertFolderMoveStored(t, f, sid, true)
}
