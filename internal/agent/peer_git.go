package agent

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// peerBashToolName is the bash tool's registered name.
const peerBashToolName = "bash"

// PeerGitAction runs one git command for a peer on this agent. command is the
// shell string peerctl.GitCommandFor built from the peer's argv, and it runs
// through this session's own bash tool (runPeerTool, the same path a browser
// action takes), so the bans, the static asks, the auto-permission judge and the
// content guard all apply as they do to a bash call from the session.
//
// root is the session's project root as the server resolved it. The command
// runs in the bash tool's directory, which is this agent's working directory,
// so it is refused unless that directory is root and no chat subfolder is set.
// It is refused, not moved: the command string is never changed to add a cd.
func (a *Agent) PeerGitAction(ctx context.Context, peer, root, command string) (string, error) {
	if !a.CanPeerApprove() {
		return "", errors.New("needs_approval: no interactive approver for this session")
	}
	if err := a.checkPeerGitRoot(root); err != nil {
		return "", err
	}
	return a.runPeerTool(ctx, peer, peerBashToolName, "git", map[string]any{"command": command})
}

// checkPeerGitRoot refuses a git call unless the bash tool would run it in the
// project root. Both the working directory and the chat folder are checked,
// because the bash tool prefers the chat folder when one is set.
func (a *Agent) checkPeerGitRoot(root string) error {
	if root == "" {
		return errors.New("run_git: the session has no project root")
	}
	if wd := a.WorkDir(); !samePeerDir(wd, root) {
		return fmt.Errorf("run_git: the session's working directory is %q, not its project root %q; git runs only at the project root", wd, root)
	}
	if ac := a.rawActiveCwd(); ac != "" && !samePeerDir(ac, root) {
		return fmt.Errorf("run_git: the session's chat folder is %q, not its project root %q; git runs only at the project root (switch the chat folder back to the root)", ac, root)
	}
	return nil
}

// samePeerDir reports whether two directory paths name the same place. Symlinks
// are resolved where they can be (macOS /var is /private/var); an empty path
// never matches.
func samePeerDir(x, y string) bool {
	if x == "" || y == "" {
		return false
	}
	rx, errX := filepath.EvalSymlinks(x)
	ry, errY := filepath.EvalSymlinks(y)
	if errX != nil || errY != nil {
		rx, ry = filepath.Clean(x), filepath.Clean(y)
	}
	return rx == ry
}
