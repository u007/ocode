package peerctl

import (
	"errors"
	"fmt"
	"strings"
)

// MaxGitResultBytes caps the output one run_git call returns to a peer. The
// session's bash tool already truncates its own output (30000 chars), so this
// is the backstop, not the usual limit.
const MaxGitResultBytes = 256 << 10

// GitCommandFor builds the shell command a run_git call runs through the
// session's own bash tool. argv is the git argv without the word "git":
// argv[0] is the subcommand. Every element is single-quoted, so the shell
// hands git exactly the elements the peer sent: no expansion, no word
// splitting, no globbing. It is the only place a peer's argv becomes shell text.
//
// An option before the subcommand is refused (`-c alias.x=!sh`, `--git-dir`),
// because git reads those before it reads the subcommand.
func GitCommandFor(argv []string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("args is required: at least the git subcommand, e.g. [\"status\"]")
	}
	for i, a := range argv {
		if strings.ContainsRune(a, 0) {
			return "", fmt.Errorf("run_git_refused: argument %d contains a NUL byte", i)
		}
	}
	if strings.HasPrefix(argv[0], "-") {
		return "", fmt.Errorf("run_git_refused: the first argument must be the git subcommand, not an option (%q): options before the subcommand are not accepted", argv[0])
	}
	if argv[0] == "" {
		return "", errors.New("run_git_refused: the git subcommand is empty")
	}
	words := make([]string, 0, len(argv))
	for _, a := range argv {
		words = append(words, shellWord(a))
	}
	return "GIT_OPTIONAL_LOCKS=0 git " + strings.Join(words, " "), nil
}

// shellWord returns s as one POSIX shell word: single-quoted, with each ' written
// as '\'' so it closes the quote, emits a literal quote, and reopens it.
func shellWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CheckGitTarget refuses a run_git call before it reaches the session's bash
// tool. The order matches CheckBrowserTarget: no approver, then a pending ask
// (peers never answer asks), then a running turn.
func CheckGitTarget(s SessionInfo) error {
	if !s.CanApprove {
		return fmt.Errorf("needs_approval: %s has no interactive approver", s.ID)
	}
	if s.PendingAsk != "" {
		return fmt.Errorf("session %s has a pending %s; only its human answers that, so the git command is refused", s.ID, s.PendingAsk)
	}
	if s.TurnActive {
		return fmt.Errorf("session %s is busy: a turn is running; retry when it is idle (ocode session wait)", s.ID)
	}
	return nil
}

// CapGitResult cuts a git result to MaxGitResultBytes, with the same visible
// marker as CapBrowserResult.
func CapGitResult(text string) string {
	return capResult(text, MaxGitResultBytes)
}
