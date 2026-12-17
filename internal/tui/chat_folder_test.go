package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tui/fastviewport"
)

// chatFolderModel builds a model whose project root is root and whose agent is
// bound to it, the way a resumed TUI chat looks after startup.
func chatFolderModel(t *testing.T, root string) model {
	t.Helper()
	return chatFolderModelWithClient(t, root, nil)
}

// chatFolderModelWithClient is chatFolderModel with the agent on a given client.
// Claude Code session state lives on a GenericClient, so the rewind tests pass
// one with the claude-code provider.
func chatFolderModelWithClient(t *testing.T, root string, client agent.LLMClient) model {
	t.Helper()
	setHomeTree(t, t.TempDir())
	m := newTestModel()
	m.input = newTestTextarea()
	m.viewport = fastviewport.New(80, 20)
	m.workDir = root
	m.agent = newTestAgent(client, nil, &config.Config{}, nil)
	m.agent.SetWorkDir(root)
	return m
}

func mkdirUnder(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// chatFolderAllText joins every transcript line, so a notice is found wherever in
// the transcript the command put it.
func chatFolderAllText(m model) string {
	var b strings.Builder
	for _, msg := range m.messages {
		b.WriteString(msg.text)
		b.WriteString("\n")
	}
	return b.String()
}

func claudeCodeClient() agent.LLMClient {
	return &agent.GenericClient{Provider: "claude-code", Model: "claude-test"}
}

// Bug 3: a chat the web started in a subfolder stores active_cwd. The TUI used
// to ignore it and ran bash from the project root.
func TestRestoreAppliesStoredChatFolder(t *testing.T) {
	root := t.TempDir()
	sub := mkdirUnder(t, root, "sub")
	m := chatFolderModel(t, root)

	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: sub})

	if got := m.agent.ActiveCwd(); got != filepath.Clean(sub) {
		t.Fatalf("expected agent cwd %q, got %q", sub, got)
	}
	if got := m.sessionSidebarMetadata()[session.ActiveCwdMetadataKey]; got != sub {
		t.Fatalf("expected the folder to survive a save, got %v", got)
	}
}

// A session with no stored folder must clear the previous session's folder.
func TestRestoreClearsFolderWhenSessionHasNone(t *testing.T) {
	root := t.TempDir()
	sub := mkdirUnder(t, root, "sub")
	m := chatFolderModel(t, root)
	m.agent.SetActiveCwd(sub)

	m.restoreSessionMetadata(map[string]any{})

	if got := m.agent.ActiveCwd(); got != filepath.Clean(root) {
		t.Fatalf("expected the project root after restoring a chat with no folder, got %q", got)
	}
}

// A folder that is gone is dropped from the carried metadata, the user is told,
// and a stored Claude Code conversation is reset with its rewind marker armed.
func TestRestoreDropsMissingFolderAndRearmsClaudeRewind(t *testing.T) {
	root := t.TempDir()
	gone := filepath.Join(root, "gone")
	m := chatFolderModelWithClient(t, root, claudeCodeClient())

	m.restoreSessionMetadata(map[string]any{
		session.ActiveCwdMetadataKey:       gone,
		agent.ClaudeCodeSessionMetadataKey: "claude-sid-1",
	})

	if _, ok := m.sessionBaseMetadata[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected the missing folder dropped from the carried metadata")
	}
	if got := m.agent.ActiveCwd(); got == gone {
		t.Fatal("agent must not run in the missing folder")
	}
	if got := m.agent.ClaudeCodeSessionID(); got != "" {
		t.Fatalf("expected the stored Claude Code session id dropped, got %q", got)
	}
	if !m.agent.ClaudeCodeRewindPending() {
		t.Fatal("expected the Claude Code rewind marker armed")
	}
	if text := chatFolderAllText(m); !strings.Contains(text, "is gone") || !strings.Contains(text, "project root") {
		t.Fatalf("expected a one-line notice about the missing folder, got %q", text)
	}
	md := m.sessionSidebarMetadata()
	if _, ok := md[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected the dropped folder absent from the next save")
	}
	if pending, _ := md[agent.ClaudeCodeRewindMetadataKey].(bool); !pending {
		t.Fatal("expected the rewind marker written on the next save")
	}
}

// Without a stored Claude Code conversation a dropped folder arms nothing.
func TestRestoreDropsMissingFolderWithoutClaudeIDArmsNothing(t *testing.T) {
	root := t.TempDir()
	m := chatFolderModel(t, root)

	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: filepath.Join(root, "gone")})

	if m.agent.ClaudeCodeRewindPending() {
		t.Fatal("expected no rewind marker when no Claude Code session was stored")
	}
}

// A folder that exists but lies outside the project is not a chat folder.
func TestRestoreDropsFolderOutsideProject(t *testing.T) {
	root := t.TempDir()
	outside := mkdirUnder(t, t.TempDir(), "elsewhere")
	m := chatFolderModel(t, root)

	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: outside})

	if _, ok := m.sessionBaseMetadata[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected a folder outside the project dropped")
	}
	if got := m.agent.ActiveCwd(); got == outside {
		t.Fatal("agent must not run in a folder outside the project")
	}
}

// Resuming while no agent is built yet keeps the folder: the next install
// applies it.
func TestChatFolderAppliedWhenAgentInstalledLater(t *testing.T) {
	root := t.TempDir()
	sub := mkdirUnder(t, root, "sub")
	m := chatFolderModel(t, root)
	m.agent = nil

	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: sub})
	next := newTestAgent(nil, nil, &config.Config{}, nil)
	next.SetWorkDir(root)
	m.installAgent(next)

	if got := m.agent.ActiveCwd(); got != filepath.Clean(sub) {
		t.Fatalf("expected the installed agent in %q, got %q", sub, got)
	}
}

// A folder that vanished while no agent existed is dropped at install, and the
// Claude Code rewind is armed on the agent that gets installed.
func TestMissingFolderDroppedAtInstallArmsRewind(t *testing.T) {
	root := t.TempDir()
	sub := mkdirUnder(t, root, "sub")
	m := chatFolderModelWithClient(t, root, claudeCodeClient())
	m.agent = nil
	m.restoreSessionMetadata(map[string]any{
		session.ActiveCwdMetadataKey:       sub,
		agent.ClaudeCodeSessionMetadataKey: "claude-sid-2",
	})
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}

	next := newTestAgent(claudeCodeClient(), nil, &config.Config{}, nil)
	next.SetWorkDir(root)
	m.installAgent(next)

	if _, ok := m.sessionBaseMetadata[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected the vanished folder dropped at install")
	}
	if !m.agent.ClaudeCodeRewindPending() {
		t.Fatal("expected the rewind marker armed on the installed agent")
	}
}

// /new starts in the project root: the replacement agent gets no folder and the
// old chat's rewind does not carry over.
func TestNewChatStartsInProjectRoot(t *testing.T) {
	root := t.TempDir()
	sub := mkdirUnder(t, root, "sub")
	m := chatFolderModel(t, root)
	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: sub})

	m.handleNewCmd(nil)
	if _, ok := m.sessionBaseMetadata[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected /new to drop the folder from the carried metadata")
	}
	fresh := newTestAgent(nil, nil, &config.Config{}, nil)
	fresh.SetWorkDir(root)
	m.installAgent(fresh)

	if got := m.agent.ActiveCwd(); got != filepath.Clean(root) {
		t.Fatalf("expected a new chat in the project root, got %q", got)
	}
}

// /cd keeps a chat folder that is still inside the new root.
func TestCdKeepsChatFolderInsideNewRoot(t *testing.T) {
	top := t.TempDir()
	oldRoot := mkdirUnder(t, top, "a")
	sub := mkdirUnder(t, oldRoot, "sub")
	m := chatFolderModel(t, oldRoot)
	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: sub})

	runCdAndRestoreCwd(t, &m, top)

	if got := m.agent.ActiveCwd(); got != filepath.Clean(sub) {
		t.Fatalf("expected the folder kept after /cd to an ancestor, got %q", got)
	}
}

// /cd to a root that does not contain the chat folder drops it and says so.
func TestCdDropsChatFolderOutsideNewRoot(t *testing.T) {
	top := t.TempDir()
	oldRoot := mkdirUnder(t, top, "a")
	sub := mkdirUnder(t, oldRoot, "sub")
	other := mkdirUnder(t, top, "b")
	m := chatFolderModel(t, oldRoot)
	m.restoreSessionMetadata(map[string]any{session.ActiveCwdMetadataKey: sub})

	runCdAndRestoreCwd(t, &m, other)

	if _, ok := m.sessionBaseMetadata[session.ActiveCwdMetadataKey]; ok {
		t.Fatal("expected the folder dropped after /cd outside its root")
	}
	if got := m.agent.ActiveCwd(); got != filepath.Clean(other) {
		t.Fatalf("expected the new project root, got %q", got)
	}
	if text := chatFolderAllText(m); !strings.Contains(text, "outside this project") {
		t.Fatalf("expected a notice that the folder is outside the project, got %q", text)
	}
}

// runCdAndRestoreCwd runs the real /cd command. /cd chdirs the test process, so
// the working directory is put back when the test ends.
func runCdAndRestoreCwd(t *testing.T, m *model, target string) {
	t.Helper()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	runCdCmd(m, []string{target})
}
