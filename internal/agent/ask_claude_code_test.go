package agent

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

// A /btw side query on a claude-code chat must fork the main CLI session, not
// resume it: resuming would write the aside into the main conversation, and a
// fresh id saved back would repoint the main chat at the aside's session.
func TestSideQueryClaudeCodeForksMainSessionWithoutSavingIt(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	t.Setenv("FAKE_CLAUDE_STDIN", filepath.Join(t.TempDir(), "stdin"))
	fake := claudeRewindFake(t)

	var saved []string
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load:          func(string, string) (string, error) { return "main-id", nil },
		Save:          func(_, _, id string) error { saved = append(saved, id); return nil },
		RewindPending: func(string, string) (bool, error) { return false, nil },
	})
	t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })

	prevNewClient := newClientFn
	t.Cleanup(func() { newClientFn = prevNewClient })
	newClientFn = func(*config.Config, string) LLMClient {
		return &GenericClient{
			Provider:              "claude-code",
			Model:                 "sonnet",
			claudeCLIPathOverride: fake,
			PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
			ClaudeCodeApproveFn:   allowAllClaudeApprove,
		}
	}

	workDir := t.TempDir()
	parent := &GenericClient{
		Provider:         "claude-code",
		Model:            "sonnet",
		PermissionModeFn: func() PermissionMode { return PermissionModeNormal },
	}
	main := newTestAgent(parent, nil, &config.Config{}, nil)
	main.SetWorkDir(workDir)
	main.SetSessionID("ses_test")

	child, err := main.newSideQueryAgent(AskLoopOptions{})
	if err != nil {
		t.Fatalf("newSideQueryAgent: %v", err)
	}
	defer child.shutdownTransient()
	client, ok := child.clientSnapshot().(*GenericClient)
	if !ok {
		t.Fatal("side-query client is not a GenericClient")
	}
	if client.WorkDir != workDir {
		t.Fatalf("side-query WorkDir = %q, want the project root %q", client.WorkDir, workDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = client.chatClaudeCode(ctx, []Message{
		{Role: "user", Content: "earlier question"},
		{Role: "assistant", Content: "earlier answer"},
		{Role: "user", Content: "aside"},
	}, nil)
	if err != nil {
		t.Fatalf("side query failed: %v", err)
	}

	args := readFakeArgs(t)
	if !slices.Contains(args, "--fork-session") {
		t.Fatalf("args = %v, want --fork-session", args)
	}
	if i := slices.Index(args, "--permission-mode"); i < 0 || i+1 >= len(args) || args[i+1] != "plan" {
		t.Fatalf("args = %v, want --permission-mode plan", args)
	}
	if i := slices.Index(args, "--permission-prompts"); i < 0 || i+1 >= len(args) || args[i+1] != "none" {
		t.Fatalf("args = %v, want --permission-prompts none so no prompt can wait", args)
	}
	if i := slices.Index(args, "--resume"); i < 0 || i+1 >= len(args) || args[i+1] != "main-id" {
		t.Fatalf("args = %v, want --resume main-id", args)
	}
	if !slices.Contains(args, "--no-session-persistence") {
		t.Fatalf("args = %v, want --no-session-persistence so the aside is not kept", args)
	}
	if i := slices.Index(args, "--tools"); i < 0 || i+1 >= len(args) || args[i+1] != "Read,Glob,Grep" {
		t.Fatalf("args = %v, want --tools Read,Glob,Grep so the aside cannot write", args)
	}
	if len(saved) != 0 {
		t.Fatalf("side query saved session ids %v, want none", saved)
	}

	// A second call on the same side client must fork the main session again,
	// never resume the fork's id, which was never written to disk.
	if _, err := client.chatClaudeCode(ctx, []Message{
		{Role: "user", Content: "earlier question"},
		{Role: "assistant", Content: "earlier answer"},
		{Role: "user", Content: "aside"},
	}, nil); err != nil {
		t.Fatalf("second side query failed: %v", err)
	}
	args = readFakeArgs(t)
	if i := slices.Index(args, "--resume"); i < 0 || i+1 >= len(args) || args[i+1] != "main-id" {
		t.Fatalf("second call args = %v, want --resume main-id", args)
	}
}
