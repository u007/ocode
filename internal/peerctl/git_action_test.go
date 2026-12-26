package peerctl

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestGitCommandForRefusesOptionBeforeSubcommand: git reads options before the
// subcommand, so `-c alias.x=!sh` and `--git-dir` must never reach the shell.
func TestGitCommandForRefusesOptionBeforeSubcommand(t *testing.T) {
	for _, argv := range [][]string{
		{"-c", "alias.x=!sh", "status"},
		{"--git-dir=/x", "status"},
		{"-C", "/etc", "status"},
	} {
		if _, err := GitCommandFor(argv); err == nil || !strings.HasPrefix(err.Error(), "run_git_refused:") {
			t.Fatalf("GitCommandFor(%q) err = %v, want run_git_refused", argv, err)
		}
	}
}

// TestGitCommandForRefusesEmptyAndNUL: no argv means nothing to run, an empty
// subcommand names nothing, and a NUL cannot exist in a shell word.
func TestGitCommandForRefusesEmptyAndNUL(t *testing.T) {
	if _, err := GitCommandFor(nil); err == nil {
		t.Fatal("empty argv accepted")
	}
	if _, err := GitCommandFor([]string{}); err == nil {
		t.Fatal("zero-length argv accepted")
	}
	if _, err := GitCommandFor([]string{""}); err == nil {
		t.Fatal("empty subcommand accepted")
	}
	if _, err := GitCommandFor([]string{"log", "a\x00b"}); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("NUL argument err = %v, want a NUL refusal", err)
	}
}

// TestGitCommandForExactQuotedForm: an argument with a space, a single quote and
// a command substitution is single-quoted, with the quote written as '\''.
func TestGitCommandForExactQuotedForm(t *testing.T) {
	got, err := GitCommandFor([]string{"log", "--format=a b'c$(id)"})
	if err != nil {
		t.Fatal(err)
	}
	want := `GIT_OPTIONAL_LOCKS=0 git 'log' '--format=a b'\''c$(id)'`
	if got != want {
		t.Fatalf("command = %s\nwant    %s", got, want)
	}
}

// TestGitCommandForDeliversEachElementLiterally runs the built command through
// /bin/sh with a fake git on PATH that prints its argv, NUL-separated. The fake
// is not git: it shows the shell hands git each element exactly, with no
// expansion, word splitting or glob. The marker file must never appear.
func TestGitCommandForDeliversEachElementLiterally(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "git")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\0' \"$a\"; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "marker")
	argv := []string{
		"log",
		"a b",
		"it's",
		"$(touch " + marker + ")",
		"`touch " + marker + "`",
		"*",
		"$HOME",
		"x;touch " + marker,
		"",
		"two\nlines",
	}
	cmdText, err := GitCommandFor(argv)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", cmdText)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("sh -c %s: %v", cmdText, err)
	}
	got := strings.Split(strings.TrimSuffix(out.String(), "\x00"), "\x00")
	if !reflect.DeepEqual(got, argv) {
		t.Fatalf("git received %q\nwant %q", got, argv)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a substitution in an argument ran")
	}
}

// TestCheckGitTargetOrder: no approver first, then a pending ask, then a running
// turn, each refused with its own message.
func TestCheckGitTargetOrder(t *testing.T) {
	base := SessionInfo{ID: "ses_x", CanApprove: true}
	if err := CheckGitTarget(base); err != nil {
		t.Fatalf("idle approved session refused: %v", err)
	}
	noApprover := base
	noApprover.CanApprove = false
	noApprover.PendingAsk = "permission"
	noApprover.TurnActive = true
	if err := CheckGitTarget(noApprover); err == nil || !strings.HasPrefix(err.Error(), "needs_approval:") {
		t.Fatalf("no approver err = %v, want needs_approval first", err)
	}
	pending := base
	pending.PendingAsk = "permission"
	pending.TurnActive = true
	if err := CheckGitTarget(pending); err == nil || !strings.Contains(err.Error(), "pending permission") {
		t.Fatalf("pending ask err = %v", err)
	}
	busy := base
	busy.TurnActive = true
	if err := CheckGitTarget(busy); err == nil || !strings.HasPrefix(err.Error(), "session ses_x is busy") {
		t.Fatalf("busy err = %v", err)
	}
}

// TestCapGitResult: a result over the cap is cut on a rune boundary and says so;
// one under it is returned unchanged.
func TestCapGitResult(t *testing.T) {
	short := "On branch main"
	if got := CapGitResult(short); got != short {
		t.Fatalf("short result changed: %q", got)
	}
	long := strings.Repeat("é", MaxGitResultBytes) // 2 bytes each, so the cut lands mid-rune
	got := CapGitResult(long)
	if !strings.Contains(got, "[truncated: showing the first") {
		t.Fatalf("no truncation marker: %q", got[len(got)-80:])
	}
	body := got[:strings.Index(got, "\n[truncated")]
	if len(body) > MaxGitResultBytes || !strings.HasPrefix(long, body) || len(body) == 0 {
		t.Fatalf("cut body len %d not a rune-aligned prefix under %d", len(body), MaxGitResultBytes)
	}
}
