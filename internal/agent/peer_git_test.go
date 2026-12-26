package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/tool"
)

// peerGitTestBash stands in for the bash tool. It counts its runs and keeps the
// last command it was asked to run, so a test can show whether a peer git call
// reached the tool and what it sent.
type peerGitTestBash struct {
	runs *int
	last *string
}

func (t peerGitTestBash) Name() string        { return "bash" }
func (t peerGitTestBash) Description() string { return "peer git test bash" }
func (t peerGitTestBash) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "bash"}
}
func (t peerGitTestBash) Parallel() bool { return false }
func (t peerGitTestBash) Execute(args json.RawMessage) (string, error) {
	*t.runs++
	var p struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", err
	}
	*t.last = p.Command
	return "ran", nil
}

// peerGitCommand builds the command for argv, failing the test on a refusal.
func peerGitCommand(t *testing.T, argv ...string) string {
	t.Helper()
	cmd, err := peerctl.GitCommandFor(argv)
	if err != nil {
		t.Fatal(err)
	}
	return cmd
}

// Without an approver the agent refuses before the bash tool is reached, even
// for a command the rules would allow.
func TestPeerGitActionNeedsApproverBeforeTheTool(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	runs, last := 0, ""
	a := newTestAgent(nil, nil, &config.Config{}, nil)
	a.AddTools([]tool.Tool{peerGitTestBash{runs: &runs, last: &last}})
	a.SetWorkDir(root)
	_, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "status"))
	if err == nil || !strings.HasPrefix(err.Error(), "needs_approval:") {
		t.Fatalf("err = %v, want needs_approval", err)
	}
	if runs != 0 {
		t.Fatalf("bash ran %d times without an approver", runs)
	}
}

// A command that asks (reset --hard) runs only when this session's human allows
// it. A denial runs nothing, and the same call with an allowing asker runs once.
func TestPeerGitActionRunsOnlyWhenApproved(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	command := peerGitCommand(t, "reset", "--hard")

	runs, last := 0, ""
	deny := newTestAgent(nil, nil, &config.Config{}, nil)
	deny.AddTools([]tool.Tool{peerGitTestBash{runs: &runs, last: &last}})
	deny.SetWorkDir(root)
	deny.SetSubAgentPermAsker(func(PermissionRequest) PermissionResponse {
		return PermissionResponse{Level: PermissionDeny}
	})
	if _, err := deny.PeerGitAction(context.Background(), "claude", root, command); err == nil || !strings.HasPrefix(err.Error(), "denied:") {
		t.Fatalf("denied err = %v, want denied:", err)
	}
	if runs != 0 {
		t.Fatalf("bash ran %d times after a denial", runs)
	}

	runs, last = 0, ""
	allow := newTestAgent(nil, nil, &config.Config{}, nil)
	allow.AddTools([]tool.Tool{peerGitTestBash{runs: &runs, last: &last}})
	allow.SetWorkDir(root)
	allow.SetSubAgentPermAsker(allowAll)
	out, err := allow.PeerGitAction(context.Background(), "claude", root, command)
	if err != nil {
		t.Fatalf("allowed call: %v", err)
	}
	if runs != 1 || out != "ran" {
		t.Fatalf("allowed call: runs = %d, out = %q", runs, out)
	}
	if last != command {
		t.Fatalf("bash received %q, want the built command %q", last, command)
	}
}

// The command runs in the bash tool's directory, so an agent whose working
// directory is not the session's project root refuses, even with an approver.
func TestPeerGitActionRefusesWhenNotAtProjectRoot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root, other := t.TempDir(), t.TempDir()
	runs, last := 0, ""
	a := newTestAgent(nil, nil, &config.Config{}, nil)
	a.AddTools([]tool.Tool{peerGitTestBash{runs: &runs, last: &last}})
	a.SetWorkDir(other)
	a.SetSubAgentPermAsker(allowAll)
	_, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "status"))
	if err == nil || !strings.Contains(err.Error(), "working directory") {
		t.Fatalf("err = %v, want a working-directory refusal", err)
	}
	if runs != 0 {
		t.Fatalf("bash ran %d times outside the project root", runs)
	}
}

// A chat folder set below the root would make the bash tool run there instead,
// so the call is refused until the folder is back at the root.
func TestPeerGitActionRefusesChatSubfolder(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	sub := filepath.Join(root, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	runs, last := 0, ""
	a := newTestAgent(nil, nil, &config.Config{}, nil)
	a.AddTools([]tool.Tool{peerGitTestBash{runs: &runs, last: &last}})
	a.SetWorkDir(root)
	a.SetActiveCwd(sub)
	a.SetSubAgentPermAsker(allowAll)
	_, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "status"))
	if err == nil || !strings.Contains(err.Error(), "chat folder") {
		t.Fatalf("err = %v, want a chat-folder refusal", err)
	}
	if runs != 0 {
		t.Fatalf("bash ran %d times from a chat subfolder", runs)
	}
}

// Parity: the built command gets the same permission decision as the bare git
// command, for commands the rules ask about and for a /ban deny prefix. The
// tokenizer strips the quotes and the GIT_OPTIONAL_LOCKS prefix, so a quoted
// subcommand must not slip past a rule the bare form would hit.
func TestPeerGitBuiltCommandMatchesBareDecision(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	a := newTestAgent(nil, nil, &config.Config{}, nil)
	a.SetWorkDir(root)
	pm := a.Permissions()
	pm.SetWorkDir(root)
	pm.SetBashPrefixRule("git push", PermissionDeny)

	for _, argv := range [][]string{
		{"stash"},
		{"reset", "--hard", "HEAD"},
		{"clean", "-fd"},
		{"push", "--force"},
		{"push", "origin", "main"},
		{"status"},
		{"log", "--format=%H $(id)"},
	} {
		bare := "git " + strings.Join(argv, " ")
		built := peerGitCommand(t, argv...)
		bareDec := pm.Decide("bash", json.RawMessage(mustJSONCommand(t, bare)))
		builtDec := pm.Decide("bash", json.RawMessage(mustJSONCommand(t, built)))
		if bareDec.Level != builtDec.Level {
			t.Errorf("%v: bare %q = %s, built %q = %s", argv, bare, bareDec.Level, built, builtDec.Level)
		}
	}
	dec := pm.Decide("bash", json.RawMessage(mustJSONCommand(t, peerGitCommand(t, "push", "origin", "main"))))
	if dec.Level != PermissionDeny {
		t.Fatalf("built push under a /ban git push rule = %s, want deny", dec.Level)
	}
}

func mustJSONCommand(t *testing.T, cmd string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A real git repo through the real bash tool: with no approver nothing runs, so
// no repository appears; with an allowing approver the same call creates it.
func TestPeerGitActionRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	a := newTestAgent(nil, []tool.Tool{&tool.BashTool{}}, &config.Config{}, nil)
	a.SetWorkDir(root)

	if _, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "init", "-q")); err == nil || !strings.HasPrefix(err.Error(), "needs_approval:") {
		t.Fatalf("no approver err = %v, want needs_approval", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Fatal("a repository was created without an approver")
	}

	a.SetSubAgentPermAsker(allowAll)
	if _, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "init", "-q")); err != nil {
		t.Fatalf("approved init: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		t.Fatalf("approved init did not create .git: %v", err)
	}
	out, err := a.PeerGitAction(context.Background(), "claude", root, peerGitCommand(t, "status", "--porcelain"))
	if err != nil {
		t.Fatalf("approved status: %v", err)
	}
	if strings.Contains(out, "Command failed") {
		t.Fatalf("status failed: %q", out)
	}
}
