package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// runGitSession returns a live session on a registered project, whose agent has
// the real bash tool and whose working directory is the project root. The
// project root is a temp dir (checked), so a `git init` in it is harmless.
func runGitSession(t *testing.T) (*Handler, string, string) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	if !strings.HasPrefix(root, os.TempDir()) {
		t.Fatalf("test project root %q is not a temp dir", root)
	}
	ag := h.lookupAgentSession(id).agent
	ag.SetWorkDir(root)
	ag.AddTools([]tool.Tool{&tool.BashTool{}})
	return h, id, root
}

func runGitArgs(id string, argv string) string {
	return `{"session_id":"` + id + `","args":` + argv + `}`
}

// Options before the subcommand are refused before any session is read.
func TestRunGitRefusesOptionBeforeSubcommand(t *testing.T) {
	h, id, root := runGitSession(t)
	for _, argv := range []string{`["-c","alias.x=!sh","status"]`, `["--git-dir=/x","status"]`} {
		requirePeerWriteErr(t, h, "run_git", runGitArgs(id, argv), "run_git_refused")
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Fatal("a refused call created a repository")
	}
}

func TestRunGitRefusesEmptyArgsAndNUL(t *testing.T) {
	h, id, _ := runGitSession(t)
	requirePeerWriteErr(t, h, "run_git", runGitArgs(id, `[]`), "args is required")
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"`+id+`"}`, "args is required")
	requirePeerWriteErr(t, h, "run_git", runGitArgs(id, `["log","a\u0000b"]`), "NUL")
}

// A host is refused on this socket, and an unknown field is refused by the
// strict decode: no path or cwd argument exists.
func TestRunGitRefusesHostAndUnknownFields(t *testing.T) {
	h, id, _ := runGitSession(t)
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"`+id+`","args":["status"],"host":"box"}`, "host is not accepted")
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"`+id+`","args":["status"],"cwd":"/"}`, "invalid arguments")
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"`+id+`","args":["status"],"project":"/"}`, "invalid arguments")
}

func TestRunGitRefusesSessionIDProblems(t *testing.T) {
	h, _, _ := runGitSession(t)
	requirePeerWriteErr(t, h, "run_git", `{"args":["status"]}`, "session_id is required")
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"  ","args":["status"]}`, "blank")
	requirePeerWriteErr(t, h, "run_git", `{"session_id":"ses_nope","args":["status"]}`, "not found")
}

// A session registered with no project root is refused, never run at the process
// working directory.
func TestRunGitRefusesSessionWithoutProjectRoot(t *testing.T) {
	h, _, _ := runGitSession(t)
	registerResidentSession(t, h, "ses_noroot", "", false, nil)
	h.lookupAgentSession("ses_noroot").agent.AddTools([]tool.Tool{&tool.BashTool{}})
	requirePeerWriteErr(t, h, "run_git", runGitArgs("ses_noroot", `["status"]`), "no project root")
}

// A session whose project is served by a remote host runs git there, never here.
func TestRunGitRefusesRemoteProject(t *testing.T) {
	h, id, root := runGitSession(t)
	if err := h.projects.AddRemote("user@devbox", root); err != nil {
		t.Fatal(err)
	}
	requirePeerWriteErr(t, h, "run_git", runGitArgs(id, `["status"]`), "remote host user@devbox")
}

// A registered session that is not live on this server cannot run git.
func TestRunGitRefusesNotLiveSession(t *testing.T) {
	h, _, root := runGitSession(t)
	h.sessions.Register("ses_cold", root)
	requirePeerWriteErr(t, h, "run_git", runGitArgs("ses_cold", `["status"]`), "not live")
}

// A session mid-turn refuses, as a browser action does, so git never runs beside
// the agent's own tool calls.
func TestRunGitRefusesBusyTurn(t *testing.T) {
	h, id, root := runGitSession(t)
	// An approver is set, so the refusal is the busy check and not needs_approval.
	h.lookupAgentSession(id).agent.SetSubAgentPermAsker(func(agent.PermissionRequest) agent.PermissionResponse {
		return agent.PermissionResponse{Level: agent.PermissionAllow}
	})
	h.sessions.setTurnActive(id, true)
	t.Cleanup(func() { h.sessions.setTurnActive(id, false) })
	requirePeerWriteErr(t, h, "run_git", runGitArgs(id, `["init","-q"]`), "busy")
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Fatal("a busy session ran git")
	}
}

// With no interactive approver the call returns needs_approval and the bash tool
// does not run: the same init that would create .git is never executed.
func TestRunGitNeedsApproverAndRunsNothing(t *testing.T) {
	h, id, root := runGitSession(t)
	requirePeerWriteErr(t, h, "run_git", runGitArgs(id, `["init","-q"]`), "needs_approval:")
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Fatal("bash ran without an approver")
	}
}

// With an allowing approver the same call runs at the project root.
func TestRunGitApprovedRunsAtProjectRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h, id, root := runGitSession(t)
	h.lookupAgentSession(id).agent.SetSubAgentPermAsker(func(agent.PermissionRequest) agent.PermissionResponse {
		return agent.PermissionResponse{Level: agent.PermissionAllow}
	})
	out, err := peerCall(t, h, "run_git", runGitArgs(id, `["init","-q"]`))
	if err != nil {
		t.Fatalf("approved init: %v (%s)", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		t.Fatalf("approved init did not create .git at the project root: %v", err)
	}
}

// The MCP access toggle refuses run_git on the socket before anything runs.
func TestRunGitMCPAccessOffRefuses(t *testing.T) {
	h, id, root := runGitSession(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	_, err := peerCall(t, h, "run_git", runGitArgs(id, `["init","-q"]`))
	if err == nil || err.Error() != config.MCPAccessOffMessage {
		t.Fatalf("err = %v, want %q", err, config.MCPAccessOffMessage)
	}
	if _, serr := os.Stat(filepath.Join(root, ".git")); serr == nil {
		t.Fatal("run_git ran with MCP access off")
	}
}
