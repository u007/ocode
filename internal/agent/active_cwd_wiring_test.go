package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// activeCwdArgs marshals tool arguments for a direct executeToolCallWithContext
// or Decide call.
func activeCwdArgs(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return b
}

// activeCwdSystemText joins the system-role messages of a request, where the
// env block lives.
func activeCwdSystemText(msgs []Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.Role == "system" {
			b.WriteString(m.Content)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// TestActiveCwd_VeloReadOnlyAllowedOnlyAtProjectRoot: the read-only velo
// auto-allow applies at the project root, and a chat folder turns it into an
// Ask, because the velo check resolves arguments from the project root. /bin/sh
// stands in for a trusted velo (as in velo_guard_test.go) so the allow branch
// is really reached before the chat folder is set.
func TestActiveCwd_VeloReadOnlyAllowedOnlyAtProjectRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/sh is POSIX-only")
	}
	setHomeTree(t, t.TempDir())
	f := newChatFolderFixture(t)
	resolved, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatalf("EvalSymlinks(/bin/sh): %v", err)
	}
	if err := config.SetVeloProject(f.root, config.VeloProject{Enabled: true, Binary: "/bin/sh"}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	command := resolved + " status"
	args := activeCwdArgs(t, map[string]string{"command": command})

	atRoot := NewPermissionManager()
	atRoot.SetWorkDir(f.root)
	if !isVeloReadOnlyCommand(atRoot, command) {
		t.Fatalf("isVeloReadOnlyCommand at the project root = false, want true (control)")
	}
	if dec := atRoot.Decide("bash", args); dec.Level != PermissionAllow {
		t.Fatalf("velo read-only at the project root = %s, want Allow (control)", dec.Level)
	}

	inChat := NewPermissionManager()
	inChat.SetWorkDir(f.root)
	inChat.SetActiveCwd(f.sub)
	if isVeloReadOnlyCommand(inChat, command) {
		t.Errorf("isVeloReadOnlyCommand with a chat folder = true, want false")
	}
	if dec := inChat.Decide("bash", args); dec.Level == PermissionAllow {
		t.Errorf("velo read-only with a chat folder = Allow, want Ask")
	}
}

// TestActiveCwd_TaskChildInheritsChatFolder: a dispatched sub-agent renders its
// <env> from the parent's chat folder, and from the project root when the
// parent has none. The child's system prompt is read from the client it was
// given (contractScriptClient records the last child request).
func TestActiveCwd_TaskChildInheritsChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)

	dispatch := func(t *testing.T, chat string) string {
		t.Helper()
		client := &contractScriptClient{childResponses: []string{"done"}}
		a, taskTool := newContractTaskTool(client)
		a.SetWorkDir(f.root)
		if chat != "" {
			a.SetActiveCwd(chat)
		}
		if _, err := taskTool.Execute(json.RawMessage(`{"prompt":"look around","agent":"general"}`)); err != nil {
			t.Fatalf("task dispatch: %v", err)
		}
		if client.childCalls == 0 {
			t.Fatal("sub-agent never called the model")
		}
		return activeCwdSystemText(client.lastChildMsgs)
	}

	withChat := dispatch(t, f.sub)
	if !strings.Contains(withChat, "  Working directory: "+f.sub+"\n") {
		t.Errorf("sub-agent of a chat with a folder must run in that folder:\n%s", withChat)
	}
	if !strings.Contains(withChat, chatFolderEnvLine) {
		t.Errorf("sub-agent env lacks the chat folder line:\n%s", withChat)
	}

	plain := dispatch(t, "")
	if !strings.Contains(plain, "  Working directory: "+f.root+"\n") {
		t.Errorf("sub-agent of a chat with no folder must run in the project root:\n%s", plain)
	}
	if strings.Contains(plain, "Chat folder:") {
		t.Errorf("sub-agent of a chat with no folder has a Chat folder line:\n%s", plain)
	}
}

// TestActiveCwd_SideQueryChildInheritsChatFolder: the ask side-query child takes
// the parent's chat folder, and none when the parent has none.
func TestActiveCwd_SideQueryChildInheritsChatFolder(t *testing.T) {
	f := newChatFolderFixture(t)

	parent := newTestAgent(nil, nil, nil, nil)
	parent.SetWorkDir(f.root)
	parent.SetActiveCwd(f.sub)
	child, err := parent.newSideQueryAgent(AskLoopOptions{Client: &captureClient{}})
	if err != nil {
		t.Fatalf("newSideQueryAgent: %v", err)
	}
	t.Cleanup(child.shutdownTransient)
	if got := child.rawActiveCwd(); got != f.sub {
		t.Errorf("side-query child chat folder = %q, want %q", got, f.sub)
	}
	if env := child.environmentPrompt(); !strings.Contains(env, "  Working directory: "+f.sub+"\n") {
		t.Errorf("side-query child env does not run in the chat folder:\n%s", env)
	}

	noFolder := newTestAgent(nil, nil, nil, nil)
	noFolder.SetWorkDir(f.root)
	plain, err := noFolder.newSideQueryAgent(AskLoopOptions{Client: &captureClient{}})
	if err != nil {
		t.Fatalf("newSideQueryAgent (no chat folder): %v", err)
	}
	t.Cleanup(plain.shutdownTransient)
	if got := plain.rawActiveCwd(); got != "" {
		t.Errorf("side-query child of a chat with no folder has chat folder %q, want none", got)
	}
	if env := plain.environmentPrompt(); !strings.Contains(env, "  Working directory: "+f.root+"\n") {
		t.Errorf("side-query child of a chat with no folder must run in the project root:\n%s", env)
	}
}

// TestActiveCwd_EnvCacheKeyedOnProjectDir: the chat folder line depends on the
// project dir, not only on cwd and root. The chat folder stays web/. Moving the
// project dir to web/ itself keeps cwd and root equal, so only the projectDir
// key can tell the cached block is stale.
func TestActiveCwd_EnvCacheKeyedOnProjectDir(t *testing.T) {
	f := newChatFolderFixture(t)
	t.Chdir(f.root)
	a := newTestAgent(nil, nil, nil, nil)
	a.SetActiveCwd(f.sub)

	first := a.environmentPrompt()
	if !strings.Contains(first, chatFolderEnvLine) {
		t.Fatalf("project dir is the root, chat folder is web/: want the chat folder line:\n%s", first)
	}

	t.Chdir(f.sub)
	second := a.environmentPrompt()
	if strings.Contains(second, "Chat folder:") {
		t.Errorf("project dir is now the chat folder, but the cached env still has the line:\n%s", second)
	}
	if !strings.Contains(second, "  Workspace root folder: "+f.root+"\n") {
		t.Errorf("workspace root should stay the git repo root:\n%s", second)
	}
}

// TestActiveCwd_StepSendsCwdNoteOnlyInRequest: after the chat folder moves past
// a rendered env prompt, the model request carries one user-role [ocode:cwd]
// note, and the messages Step returns (what gets persisted) do not.
func TestActiveCwd_StepSendsCwdNoteOnlyInRequest(t *testing.T) {
	f := newChatFolderFixture(t)
	client := &captureClient{}
	a := newTestAgent(client, nil, nil, nil)
	a.SetWorkDir(f.root)
	_ = a.environmentPrompt() // the model has seen the env block the change is relative to
	a.SetActiveCwd(f.sub)

	out, err := a.Step([]Message{{Role: "user", Content: "where are we?"}})
	if err != nil {
		t.Fatalf("Step: %v", err)
	}

	var inRequest []Message
	for _, m := range client.Messages {
		if strings.HasPrefix(m.Content, cwdChangeMarker) {
			inRequest = append(inRequest, m)
		}
	}
	if len(inRequest) != 1 {
		t.Fatalf("model request carries %d [ocode:cwd] notes, want 1", len(inRequest))
	}
	if inRequest[0].Role != "user" {
		t.Errorf("cwd note role = %q, want user", inRequest[0].Role)
	}
	for _, m := range out {
		if strings.Contains(m.Content, cwdChangeMarker) {
			t.Errorf("returned (persisted) messages carry the cwd note: role=%s", m.Role)
		}
	}
}

// TestActiveCwd_ToolCallRelativePathsResolveFromChatFolder: a read and a bash
// call made through executeToolCallWithContext (the real tool dispatch, below
// the permission layer) resolve relative paths and the start directory from the
// chat folder. A project-root agent is the control: it cannot see the file.
func TestActiveCwd_ToolCallRelativePathsResolveFromChatFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash tool needs a POSIX shell")
	}
	f := newChatFolderFixture(t)
	const marker = "only-in-chat-folder"
	if err := os.WriteFile(filepath.Join(f.sub, "notes.txt"), []byte(marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readArgs := activeCwdArgs(t, map[string]string{"path": "notes.txt"})

	chat := newTestAgent(nil, []tool.Tool{tool.ReadTool{}, tool.BashTool{}}, nil, nil)
	chat.toolBatchDelay = 0
	chat.SetWorkDir(f.root)
	chat.SetActiveCwd(f.sub)

	out, err := chat.executeToolCallWithContext(context.Background(), "read", readArgs, nil, "call-read")
	if err != nil {
		t.Fatalf("read from chat folder: %v", err)
	}
	if !strings.Contains(out, marker) {
		t.Errorf("relative read did not resolve from the chat folder: %q", out)
	}

	bashArgs := activeCwdArgs(t, map[string]string{"command": "pwd"})
	out, err = chat.executeToolCallWithContext(context.Background(), "bash", bashArgs, nil, "call-bash")
	if err != nil {
		t.Fatalf("bash from chat folder: %v", err)
	}
	if !strings.Contains(out, f.sub) {
		t.Errorf("bash pwd = %q, want the chat folder %q", out, f.sub)
	}

	root := newTestAgent(nil, []tool.Tool{tool.ReadTool{}}, nil, nil)
	root.toolBatchDelay = 0
	root.SetWorkDir(f.root)
	out, err = root.executeToolCallWithContext(context.Background(), "read", readArgs, nil, "call-read-root")
	if err == nil && strings.Contains(out, marker) {
		t.Errorf("relative read from the project root found the chat-folder file: %q", out)
	}
}
