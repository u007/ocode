package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// chatFolderFixture is a git project root (so the env prompt finds it) with a
// chat folder web/ inside it, plus the .claude directory the escalation test needs.
type chatFolderFixture struct {
	root string
	sub  string
}

// projectFixtureDir returns a symlink-resolved directory that is NOT under a
// temp root. pathscope exempts every temp root from scope checks, so a project
// under t.TempDir would make "outside the project" checks pass for any path.
// The directory is created inside the package directory and removed by
// t.Cleanup.
func projectFixtureDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "activecwd-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return real
}

func newChatFolderFixture(t *testing.T) chatFolderFixture {
	t.Helper()
	root := projectFixtureDir(t)
	f := chatFolderFixture{root: root, sub: filepath.Join(root, "web")}
	for _, d := range []string{filepath.Join(root, ".git"), filepath.Join(root, ".claude"), f.sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q): %v", d, err)
		}
	}
	return f
}

// resolvedTestDir returns a symlink-resolved temp dir (macOS /var is /private/var).
func resolvedTestDir(t *testing.T) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return real
}

func activeCwdDecideBash(t *testing.T, pm *PermissionManager, command string) PermissionDecision {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"command": command})
	return pm.Decide("bash", args)
}

// TestActiveCwd_RelativeReadFromChatFolder: a relative read names a file that
// exists only in the chat folder. It is resolved from there, so it is allowed.
func TestActiveCwd_RelativeReadFromChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)
	if err := os.WriteFile(filepath.Join(f.sub, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetWorkDir(f.root)
	pm.SetActiveCwd(f.sub)

	args, _ := json.Marshal(map[string]string{"path": "notes.txt"})
	if dec := pm.Decide("read", args); dec.Level != PermissionAllow {
		t.Errorf("relative read of web/notes.txt from the chat folder = %v, want Allow", dec.Level)
	}
}

// TestActiveCwd_RedirectIntoDotClaudeAsksFromChatFolder: a chat folder of
// <root>/.claude makes `echo x > settings.json` a write to the Claude settings
// file, which is a permission escalation and must ask.
func TestActiveCwd_RedirectIntoDotClaudeAsksFromChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)
	pm := NewPermissionManager()
	pm.SetWorkDir(f.root)
	pm.SetActiveCwd(filepath.Join(f.root, ".claude"))

	if dec := activeCwdDecideBash(t, pm, "echo x > settings.json"); dec.Level != PermissionAsk {
		t.Errorf("redirect to .claude/settings.json from a .claude chat folder = %v, want Ask", dec.Level)
	}
}

// TestActiveCwd_RelativeRedirectScopeCheckedFromChatFolder: from web/, a
// redirect to ../ok.txt lands inside the project and is allowed. One that
// climbs out of the project still asks.
func TestActiveCwd_RelativeRedirectScopeCheckedFromChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)
	pm := NewPermissionManager()
	pm.SetWorkDir(f.root)
	pm.SetActiveCwd(f.sub)

	if dec := activeCwdDecideBash(t, pm, "echo x > ../ok.txt"); dec.Level == PermissionAsk {
		t.Errorf("redirect to ../ok.txt (inside the project) from web/ asked, want no scope ask")
	}
	if dec := activeCwdDecideBash(t, pm, "echo x > ../../../../../../../../../../tmp-escape-active-cwd.txt"); dec.Level != PermissionAsk {
		t.Errorf("redirect that escapes the project from web/ = %v, want Ask", dec.Level)
	}
}

// TestActiveCwd_BrowserUploadSecretFromChatFolderAsks: a relative upload of a
// secret file (.env in the chat folder) asks, the same as from the root.
func TestActiveCwd_BrowserUploadSecretFromChatFolderAsks(t *testing.T) {
	f := newChatFolderFixture(t)
	if err := os.WriteFile(filepath.Join(f.sub, ".env"), []byte("TOKEN=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	a.SetActiveCwd(f.sub)

	args, _ := json.Marshal(map[string]any{"action": "upload", "files": []string{".env"}})
	dec := a.browserSensitiveUploadDecision(args, PermissionDecision{Level: PermissionAllow})
	if dec.Level != PermissionAsk {
		t.Errorf("upload of web/.env from the chat folder = %v, want Ask", dec.Level)
	}
}

// TestActiveCwd_NestedClaudeMDFoundForRelativePath: a relative path read from
// the chat folder surfaces the CLAUDE.md of the directory it names, walking up
// to the project root but not past it.
func TestActiveCwd_NestedClaudeMDFoundForRelativePath(t *testing.T) {
	f := newChatFolderFixture(t)
	if err := os.MkdirAll(filepath.Join(f.sub, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.sub, "CLAUDE.md"), []byte("web rules MARKER-WEB"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.sub, "pkg", "x.go"), []byte("package pkg"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	a.SetActiveCwd(f.sub)

	a.trackDirMDTouch("read", json.RawMessage(`{"path":"pkg/x.go"}`))
	blocks := a.drainDirMDPending()
	joined := strings.Join(blocks, "\n")
	if !strings.Contains(joined, "MARKER-WEB") {
		t.Errorf("web/CLAUDE.md not surfaced for relative pkg/x.go from the chat folder; blocks=%q", joined)
	}
}

// TestActiveCwd_AgentSetActiveCwdReachesPermissions: the agent's setter updates
// the permission manager the tool calls are judged with, so a relative read in
// the chat folder is judged from there.
func TestActiveCwd_AgentSetActiveCwdReachesPermissions(t *testing.T) {
	f := newChatFolderFixture(t)
	if err := os.WriteFile(filepath.Join(f.sub, "only-here.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	a.SetActiveCwd(f.sub)

	args, _ := json.Marshal(map[string]string{"path": "only-here.txt"})
	if dec := a.permissions.Decide("read", args); dec.Level != PermissionAllow {
		t.Errorf("agent permissions judged the chat-folder read as %v, want Allow", dec.Level)
	}
}

// TestActiveCwd_EnvBlockChatFolderLine: the chat-folder line appears right
// after the workspace root only when the chat folder differs from the project,
// and the cached block is rebuilt when the folder changes.
func TestActiveCwd_EnvBlockChatFolderLine(t *testing.T) {
	f := newChatFolderFixture(t)
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)

	plain := a.environmentPrompt()
	if strings.Contains(plain, "Chat folder:") {
		t.Fatalf("no chat folder set, but env has a Chat folder line:\n%s", plain)
	}
	if !strings.Contains(plain, "  Is directory a git repo: yes") {
		t.Errorf("project root is a git repo, env says otherwise:\n%s", plain)
	}

	a.SetActiveCwd(f.sub)
	withChat := a.environmentPrompt()
	want := "  Workspace root folder: " + f.root + "\n" + chatFolderEnvLine + "\n  Is directory a git repo: yes"
	if !strings.Contains(withChat, want) {
		t.Errorf("chat folder line not placed after the workspace root:\n%s", withChat)
	}
	if !strings.Contains(withChat, "  Working directory: "+f.sub+"\n") {
		t.Errorf("working directory should be the chat folder:\n%s", withChat)
	}

	// Back to the project root: the cached block must drop the line again.
	a.SetActiveCwd(f.root)
	if back := a.environmentPrompt(); back != plain {
		t.Errorf("env block after clearing the chat folder differs from the original\nwant:\n%s\ngot:\n%s", plain, back)
	}
}

// TestActiveCwd_EnvBlockEmptyWorkDirInGitRepo: with no workDir bound (ocode run,
// ACP, cron) the workspace root comes from the process cwd, so a git repo is
// detected instead of an empty root.
func TestActiveCwd_EnvBlockEmptyWorkDirInGitRepo(t *testing.T) {
	f := newChatFolderFixture(t)
	t.Chdir(f.root)
	a := newTestAgent(nil, nil, nil, nil)

	env := a.environmentPrompt()
	if !strings.Contains(env, "  Workspace root folder: "+f.root+"\n") {
		t.Errorf("empty workDir: workspace root should be the process cwd repo %q:\n%s", f.root, env)
	}
	if !strings.Contains(env, "  Is directory a git repo: yes") {
		t.Errorf("empty workDir inside a git repo should report a git repo:\n%s", env)
	}
}

// TestActiveCwd_CwdChangeTailUserRoleAndAbsentWhenUnchanged: the [ocode:cwd]
// note is a user-role tail, is absent until the directory moves after an env
// prompt was rendered, and states the latest change when it moves again.
func TestActiveCwd_CwdChangeTailUserRoleAndAbsentWhenUnchanged(t *testing.T) {
	f := newChatFolderFixture(t)
	base := []Message{{Role: "user", Content: "hello"}}

	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	if out := a.injectCwdChangeTail(base); len(out) != len(base) {
		t.Fatalf("no change yet: tail injected (%d messages)", len(out))
	}

	// A change before any env prompt was rendered is not a change the model saw.
	a.SetActiveCwd(f.sub)
	if out := a.injectCwdChangeTail(base); len(out) != len(base) {
		t.Fatalf("change before first env prompt must not inject a note")
	}

	a2 := newTestAgent(nil, nil, nil, nil)
	a2.SetWorkDir(f.root)
	_ = a2.environmentPrompt()
	a2.SetActiveCwd(f.sub)
	out := a2.injectCwdChangeTail(base)
	if len(out) != len(base)+1 {
		t.Fatalf("change after env prompt: want one appended note, got %d messages", len(out))
	}
	note := out[len(out)-1]
	if note.Role != "user" || !strings.HasPrefix(note.Content, "[ocode:cwd]") {
		t.Errorf("note must be user-role and start with [ocode:cwd]: role=%q content=%q", note.Role, note.Content)
	}
	if !strings.Contains(note.Content, "from "+f.root+" to "+f.sub+".") {
		t.Errorf("note should name old and new dirs: %q", note.Content)
	}
	if isHumanPromptMessage(note) {
		t.Errorf("cwd note must not count as a human prompt")
	}
	if len(base) != 1 {
		t.Errorf("base slice must not be mutated")
	}

	// Moving back still states the latest change.
	a2.SetActiveCwd(f.root)
	back := a2.injectCwdChangeTail(base)
	if got := back[len(back)-1].Content; !strings.Contains(got, "from "+f.sub+" to "+f.root+".") {
		t.Errorf("latest change not stated after moving back: %q", got)
	}
}

// TestActiveCwd_ClonedPermissionsFollowLaterSetWorkDir: a clone of a manager with
// no project root and no chat folder keeps relative paths relative (it must not
// pin the process cwd), and then follows a later SetWorkDir.
func TestActiveCwd_ClonedPermissionsFollowLaterSetWorkDir(t *testing.T) {
	other := resolvedTestDir(t)
	pm := NewPermissionManager()

	clone := pm.Clone()
	if got := clone.relBase(); got != "" {
		t.Fatalf("clone of an unbound manager: relative base = %q, want empty (relative stays relative)", got)
	}
	clone.SetWorkDir(other)
	if got := clone.effectiveActiveWorkDir(); got != other {
		t.Errorf("clone effective dir after SetWorkDir = %q, want %q", got, other)
	}
	if got := clone.relBase(); got != other {
		t.Errorf("clone relative base after SetWorkDir = %q, want %q", got, other)
	}
}

// TestActiveCwd_SetWorkDirClearsChatFolder: a new project invalidates the chat
// folder recorded for the old one.
func TestActiveCwd_SetWorkDirClearsChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)
	other := resolvedTestDir(t)
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	a.SetActiveCwd(f.sub)

	a.SetWorkDir(other)
	if got := a.ActiveCwd(); got != other {
		t.Errorf("ActiveCwd after SetWorkDir = %q, want the new project %q", got, other)
	}
	if got := a.permissions.relBase(); got != other {
		t.Errorf("permission relative base after SetWorkDir = %q, want %q", got, other)
	}
}

// TestActiveCwd_ClaudeCodeClientRunsInChatFolder: the claude-code client starts
// its CLI in the chat folder and resolves relative file paths from it, while its
// containment root stays the project.
func TestActiveCwd_ClaudeCodeClientRunsInChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)
	a := newTestAgent(nil, nil, nil, nil)
	a.SetWorkDir(f.root)
	gc := &GenericClient{WorkDir: f.root}
	a.client = gc
	a.bindClaudeCodeClientHooks(gc)

	if got := gc.claudeRunDir(); got != f.root {
		t.Errorf("run dir without chat folder = %q, want project root %q", got, f.root)
	}
	a.SetActiveCwd(f.sub)
	if got := gc.claudeRunDir(); got != f.sub {
		t.Errorf("run dir with chat folder = %q, want %q", got, f.sub)
	}
	if gc.WorkDir != f.root {
		t.Errorf("WorkDir (session store, change root) must stay the project root, got %q", gc.WorkDir)
	}
	if got := claudeCodeResolveFrom(f.root, gc.claudeRunDir(), "x.go"); got != filepath.Join(f.sub, "x.go") {
		t.Errorf("relative claude path resolved to %q, want the chat folder", got)
	}
	if got := claudeCodeResolveFrom(f.root, gc.claudeRunDir(), "../docs/y.md"); got != filepath.Join(f.root, "docs", "y.md") {
		t.Errorf("relative claude path ../docs/y.md = %q, want it inside the project", got)
	}
	if got := claudeCodeResolvePath(f.root, "x.go"); got != filepath.Join(f.root, "x.go") {
		t.Errorf("claudeCodeResolvePath with root-only base = %q, want %q", got, filepath.Join(f.root, "x.go"))
	}
	if got := claudeCodeExecutedCall(f.root, gc.claudeRunDir(), "id1", "Edit", map[string]any{"file_path": "x.go"}); !strings.Contains(string(mustMarshalArgs(t, got)), filepath.Join(f.sub, "x.go")) {
		t.Errorf("executed call file_path should be the chat-folder path, got %s", mustMarshalArgs(t, got))
	}
}

func mustMarshalArgs(t *testing.T, tc ToolCall) []byte {
	t.Helper()
	return []byte(tc.Function.Arguments)
}

// TestActiveCwd_NodeModulesBinFromChatFolder: a project-local shim named relative
// to the chat folder auto-allows. When the chat folder's node_modules is a
// symlink to a directory outside the project, it must not.
func TestActiveCwd_NodeModulesBinFromChatFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shim paths")
	}
	f := newChatFolderFixture(t)
	bin := filepath.Join(f.sub, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "tsc"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !matchSubcommandAllow("./node_modules/.bin/tsc --noEmit", f.sub, f.root) {
		t.Errorf("web/node_modules/.bin/tsc named from the chat folder should auto-allow")
	}

	// A symlinked node_modules that leaves the project must not auto-allow,
	// even though its lexical path is inside the chat folder.
	outside := projectFixtureDir(t)
	outBin := filepath.Join(outside, ".bin")
	if err := os.MkdirAll(outBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outBin, "tsc"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	escapeFrom := filepath.Join(f.root, "api")
	if err := os.MkdirAll(escapeFrom, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(escapeFrom, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if matchSubcommandAllow("./node_modules/.bin/tsc --noEmit", escapeFrom, f.root) {
		t.Errorf("a chat-folder node_modules symlinked outside the project must not auto-allow")
	}
}
