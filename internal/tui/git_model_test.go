package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestParseStatus(t *testing.T) {
	raw := "M  internal/tui/model.go\n M main.go\n?? newfile.go\nA  added.go"
	m := gitModel{}
	m.parseStatus(raw)
	if len(m.stagedFiles) != 2 {
		t.Fatalf("want 2 staged got %d", len(m.stagedFiles))
	}
	if len(m.unstagedFiles) != 1 {
		t.Fatalf("want 1 unstaged got %d", len(m.unstagedFiles))
	}
	if len(m.untrackedFiles) != 1 {
		t.Fatalf("want 1 untracked got %d", len(m.untrackedFiles))
	}
	if m.stagedFiles[0].path != "internal/tui/model.go" {
		t.Fatalf("unexpected staged path: %s", m.stagedFiles[0].path)
	}
	if !m.stagedFiles[0].staged {
		t.Fatal("expected staged flag to be true")
	}
}

func TestParseStatusRenames(t *testing.T) {
	raw := "R  new.go"
	m := gitModel{}
	m.parseStatus(raw)
	if len(m.stagedFiles) != 1 || m.stagedFiles[0].status != "R" {
		t.Fatalf("expected rename in staged, got %+v", m.stagedFiles)
	}
}

func TestPendingActionConfirmation(t *testing.T) {
	m := gitModel{
		section:       gitSectionChanges,
		unstagedFiles: []gitFile{{status: "M", path: "a.go"}},
		stagedFiles:   []gitFile{},
	}
	m2, _ := m.handleFilesKey("ctrl+d")
	if m2.pendingAction != gitPendingDiscard {
		t.Fatalf("want pendingAction=discard got %q", m2.pendingAction)
	}
	m3, _ := m2.handleFilesKey("ctrl+r")
	if m3.pendingAction != gitPendingNone {
		t.Fatalf("want pendingAction cleared, got %q", m3.pendingAction)
	}
}

func TestGitOpenBinaryUsesSystemOpener(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "binary.bin")
	if err := os.WriteFile(path, []byte{0, 1, 2, 3}, 0644); err != nil {
		t.Fatal(err)
	}

	m := gitModel{}
	called := false
	m.editorOpener = func(string) tea.Cmd {
		called = true
		return nil
	}

	if !isBinaryFile(path) {
		t.Fatal("expected binary detection to return true")
	}
	if cmd := m.openInEditor(path); cmd == nil {
		t.Fatal("expected binary open to return a system-opener command")
	}
	if called {
		t.Fatal("expected binary open to bypass editorOpener")
	}
}

func TestChangesFileListHighlight(t *testing.T) {
	ApplyThemeColors("opencode")
	m := gitModel{
		height:        20, // Set height to avoid scrollbar rendering
		section:       gitSectionChanges,
		panel:         gitPanelFiles,
		stagedFiles:   []gitFile{{status: "M", path: "staged.go"}},
		unstagedFiles: []gitFile{{status: "M", path: "unstaged.go"}},
		filesCursor:   0,
	}
	lines := m.renderFileList(40)
	found := false
	want := selectedStyle.Width(40).Render("  M staged.go")
	for _, l := range lines {
		if l == want {
			found = true
		}
	}
	if !found {
		t.Fatal("expected themed selected highlight on selected row, got none")
	}
}

func TestLoadBranchesCurrentMarker(t *testing.T) {
	m := gitModel{}
	raw := "  main\n* feature/foo\n  remotes/origin/main"
	m.parseBranches(raw)
	if m.currentBranch != "feature/foo" {
		t.Fatalf("want currentBranch=feature/foo got %q", m.currentBranch)
	}
	if len(m.branches) != 3 {
		t.Fatalf("want 3 branches got %d", len(m.branches))
	}
}

func TestParseHunks(t *testing.T) {
	diff := "diff --git a/foo.go b/foo.go\n--- a/foo.go\n+++ b/foo.go\n@@ -1,3 +1,4 @@\n package main\n+\n import \"fmt\"\n func main() {\n@@ -10,3 +11,4 @@ func main() {\n \tfmt.Println(\"hello\")\n+\tfmt.Println(\"world\")\n }\n"
	hunks := parseHunks(diff)
	if len(hunks) != 2 {
		t.Fatalf("want 2 hunks got %d", len(hunks))
	}
	if !strings.HasPrefix(hunks[0].header, "@@ -1,3") {
		t.Fatalf("unexpected hunk 0 header: %s", hunks[0].header)
	}
}

func TestGitRunPreservesTrailingWhitespaceInDiff(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "spaces.txt", "   \n")
	gitRunForTest(t, dir, "add", "--", "spaces.txt")
	gitRunForTest(t, dir, "commit", "-m", "add spaces")
	gitRunForTest(t, dir, "rm", "spaces.txt")

	m := gitModel{workDir: dir}
	out, err := m.gitRun("diff", "--no-color", "--cached", "--", "spaces.txt")
	if err != nil {
		t.Fatalf("git diff failed: %v", err)
	}
	if !strings.Contains(out, "-   ") {
		t.Fatalf("expected diff to preserve whitespace-only deleted line, got:\n%s", out)
	}
}

func TestGitStagePathStartingWithDashUsesPathSeparator(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "--all", "dash\n")
	writeFileForGitTest(t, dir, "other.txt", "changed\n")

	m := gitModel{
		workDir:        dir,
		section:        gitSectionChanges,
		panel:          gitPanelFiles,
		unstagedFiles:  []gitFile{{status: "M", path: "other.txt"}},
		untrackedFiles: []gitFile{{status: "?", path: "--all"}},
		filesCursor:    1,
		selectedFiles:  map[int]bool{1: true},
	}
	m, _ = m.handleFilesKey("ctrl+s")

	staged := gitOutputForTest(t, dir, "diff", "--cached", "--name-only")
	if staged != "--all" {
		t.Fatalf("staged files = %q, want only --all", staged)
	}
}

func TestGitUnstagePathStartingWithDashUsesPathSeparator(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "--all", "dash\n")
	writeFileForGitTest(t, dir, "other.txt", "changed\n")
	gitRunForTest(t, dir, "add", "--", "--all", "other.txt")

	m := gitModel{
		workDir:       dir,
		section:       gitSectionChanges,
		panel:         gitPanelFiles,
		stagedFiles:   []gitFile{{status: "A", path: "--all", staged: true}, {status: "M", path: "other.txt", staged: true}},
		filesCursor:   0,
		selectedFiles: map[int]bool{0: true},
	}
	m, _ = m.handleFilesKey("ctrl+u")

	staged := gitOutputForTest(t, dir, "diff", "--cached", "--name-only")
	if staged != "other.txt" {
		t.Fatalf("staged files after unstage = %q, want only other.txt", staged)
	}
}

func TestGitIgnoreSelectedFileAppendsToGitignore(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "tmp.log", "hello\n")

	m := gitModel{
		workDir:        dir,
		section:        gitSectionChanges,
		panel:          gitPanelFiles,
		untrackedFiles: []gitFile{{status: "?", path: "tmp.log"}},
	}
	got, _ := m.handleFilesKey("ctrl+l")

	content, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(content)) != "tmp.log" {
		t.Fatalf(".gitignore = %q, want tmp.log", string(content))
	}
	if got.statusMsg != "ignored tmp.log" {
		t.Fatalf("statusMsg = %q, want ignored tmp.log", got.statusMsg)
	}
}

func TestGitIgnoreCustomPathPromptAppendsToGitignore(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	m := gitModel{workDir: dir, section: gitSectionChanges, panel: gitPanelFiles}

	m, _ = m.handleFilesKey("ctrl+_")
	if !m.ignorePathInputMode {
		t.Fatal("expected ignore path prompt to open")
	}
	for _, key := range []tea.KeyPressMsg{{Code: 'b', Text: "b"}, {Code: 'u', Text: "u"}, {Code: 'i', Text: "i"}, {Code: 'l', Text: "l"}, {Code: 'd', Text: "d"}, {Code: '/'}, {Code: '*', Text: "*"}} {
		m, _ = m.Update(key, 80, 24)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, 80, 24)

	content, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(content)) != "build/*" {
		t.Fatalf(".gitignore = %q, want build/*", string(content))
	}
	if m.statusMsg != "ignored build/*" {
		t.Fatalf("statusMsg = %q, want ignored build/*", m.statusMsg)
	}
}

func TestGitRefreshShortcutReloadsState(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "new.txt", "added\n")
	gitRunForTest(t, dir, "add", "--", "new.txt")

	m := gitModel{workDir: dir, section: gitSectionChanges, panel: gitPanelFiles}
	if got := m.renderHints(); !strings.Contains(got, "ctrl+r refresh") {
		t.Fatalf("expected refresh shortcut in hints, got %q", got)
	}

	m, cmd := m.handleKey(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}, 100, 30)
	if cmd == nil {
		t.Fatal("expected refresh shortcut to return a command")
	}
	msg := cmd()
	refresh, ok := msg.(gitRefreshMsg)
	if !ok {
		t.Fatalf("expected gitRefreshMsg from refresh shortcut, got %T", msg)
	}
	m, _ = m.Update(refresh, 100, 30)
	if len(m.stagedFiles) != 1 || m.stagedFiles[0].path != "new.txt" {
		t.Fatalf("expected refreshed staged files to include new.txt, got staged=%+v unstaged=%+v", m.stagedFiles, m.unstagedFiles)
	}
}

func TestDiffReadyMsgRejectsStaleWorkDir(t *testing.T) {
	m := gitModel{
		workDir:     "/repo-a",
		diffLoadSeq: 3,
		diffLoading: true,
		diffHeader:  "old header\n",
		hunks:       []diffHunk{{header: "old hunk"}},
		diff:        viewport.New(viewport.WithWidth(40), viewport.WithHeight(10)),
	}

	stale := diffReadyMsg{
		seq:     3,
		workDir: "/repo-b",
		content: "stale content",
		hunks:   []diffHunk{{header: "stale hunk"}},
		header:  "stale header\n",
	}
	m, _ = m.Update(stale, 40, 10)
	if !m.diffLoading {
		t.Fatal("expected stale diffReadyMsg to be ignored")
	}
	if m.diffHeader != "old header\n" || len(m.hunks) != 1 || m.hunks[0].header != "old hunk" {
		t.Fatalf("stale diffReadyMsg changed state: header=%q hunks=%+v", m.diffHeader, m.hunks)
	}

	current := diffReadyMsg{
		seq:     3,
		workDir: "/repo-a",
		content: "fresh content",
		hunks:   []diffHunk{{header: "fresh hunk"}},
		header:  "fresh header\n",
	}
	m, _ = m.Update(current, 40, 10)
	if m.diffLoading {
		t.Fatal("expected matching diffReadyMsg to clear loading state")
	}
	if m.diffHeader != "fresh header\n" || len(m.hunks) != 1 || m.hunks[0].header != "fresh hunk" {
		t.Fatalf("matching diffReadyMsg did not update state: header=%q hunks=%+v", m.diffHeader, m.hunks)
	}
}

func TestGitViewStatusBarStaysOneLine(t *testing.T) {
	m := gitModel{
		section:       gitSectionChanges,
		panel:         gitPanelFiles,
		filterActive:  true,
		filterQuery:   strings.Repeat("very-long-filter-query-", 4),
		stagedFiles:   []gitFile{{status: "M", path: "staged.go"}},
		unstagedFiles: []gitFile{{status: "M", path: "unstaged.go"}},
	}

	view := m.View(42, 18, ApplyThemeColors("tokyonight"), false, false)
	if got := lipgloss.Height(view); got > 18 {
		t.Fatalf("expected git view to stay within 18 rows, got %d rows:\n%s", got, view)
	}
}

// --- Git action status/toast regression tests -----------------------------
//
// A failed `git push` used to be invisible: the status bar rendered
// `hints + statusMsg` and then truncated to the terminal width, and the hint
// line is ~250 columns wide, so the error was cut off entirely. These tests
// pin the fix: the message is rendered first, truncated to width, and errors
// are sticky while successes auto-clear after gitStatusTimeout.

// stubGitNotify replaces the OS notifier so tests never spawn
// osascript/notify-send subprocesses, and records the calls for assertions.
func stubGitNotify(t *testing.T) *[]string {
	t.Helper()
	orig := notifyGitAction
	var calls []string
	notifyGitAction = func(title, message string) {
		calls = append(calls, title+": "+message)
	}
	t.Cleanup(func() { notifyGitAction = orig })
	return &calls
}

func TestGitStatusMessageVisibleDespiteLongHints(t *testing.T) {
	m := gitModel{
		section:     gitSectionChanges,
		panel:       gitPanelFiles,
		statusMsg:   "push failed: remote rejected (fetch first)",
		stagedFiles: []gitFile{{status: "M", path: "a.go"}},
	}
	view := m.View(80, 20, ApplyThemeColors("tokyonight"), false, false)
	if !strings.Contains(view, "push failed") {
		t.Fatalf("status message not visible at 80 cols (regression: clipped off):\n%s", view)
	}
}

func TestGitStatusMessageTruncatedToWidth(t *testing.T) {
	m := gitModel{
		section:     gitSectionChanges,
		panel:       gitPanelFiles,
		statusMsg:   strings.Repeat("x", 500),
		stagedFiles: []gitFile{{status: "M", path: "a.go"}},
	}
	view := m.View(80, 20, ApplyThemeColors("tokyonight"), false, false)
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("render exceeded width 80 (%d)", w)
		}
	}
}

func TestGitStatusClassifiesErrors(t *testing.T) {
	errs := []string{
		"push failed: remote rejected",
		"commit failed: nothing to commit",
		"fetch failed: exit status 128: fatal: could not read Username",
		"stash apply failed: error",
		"cannot discard untracked file",
		"commit message is required",
	}
	for _, s := range errs {
		if !gitStatusIsError(s) {
			t.Errorf("expected error classification for %q", s)
		}
	}
	oks := []string{
		"pushed", "fetched", "committed", "staged a.go", "switched to main", "stash dropped",
		// Interpolated paths/branches must not trip the classifier: only the
		// label before the first ':' is inspected, never the payload.
		"staged src/errors.go", "switched to feature/error-recovery", "ignored logs/error.log",
		"deleted failed-experiment", "created and switched to fix/failed-login",
	}
	for _, s := range oks {
		if gitStatusIsError(s) {
			t.Errorf("expected success classification for %q", s)
		}
	}
}

func TestGitErrorMessageIsSticky(t *testing.T) {
	stubGitNotify(t)
	m := gitModel{workDir: t.TempDir()}
	m.setGitStatus("push failed: rejected")
	if !gitStatusIsError(m.statusMsg) {
		t.Fatalf("expected error status, got %q", m.statusMsg)
	}
	// An error must not schedule an auto-clear: applying the timeout message
	// (were one scheduled) with the current seq would be a no-op anyway, but
	// the key guarantee is that setGitStatus returns no timer for errors.
	seq := m.statusSeq
	m2, _ := m.Update(gitStatusTimeoutMsg{seq: seq}, 80, 20)
	if m2.statusMsg != "push failed: rejected" {
		t.Fatalf("error was cleared by timeout: %q", m2.statusMsg)
	}
}

func TestGitSuccessAutoClearsAfterTimeout(t *testing.T) {
	stubGitNotify(t)
	m := gitModel{workDir: t.TempDir()}
	m.setGitStatus("pushed")
	if m.statusMsg != "pushed" {
		t.Fatalf("expected success status, got %q", m.statusMsg)
	}
	// A success must schedule an auto-clear (the 5-second toast) and must
	// return the timer command so the message can disappear on schedule.
	if cmd := m.setGitStatus("fetched"); cmd == nil {
		t.Fatal("expected a timeout command for a success message")
	}
	m.statusMsg = "pushed"
	// A matching timeout clears a success.
	m2, _ := m.Update(gitStatusTimeoutMsg{seq: m.statusSeq}, 80, 20)
	if m2.statusMsg != "" {
		t.Fatalf("expected success to clear, got %q", m2.statusMsg)
	}
}

func TestGitOSNotificationOnlyForErrors(t *testing.T) {
	// The on-screen status message is the toast for every action; the OS
	// notification is reserved for failures so a success does not spam the
	// desktop notification centre.
	calls := stubGitNotify(t)
	m := gitModel{workDir: t.TempDir()}
	m.setGitStatus("pushed")
	if len(*calls) != 0 {
		t.Fatalf("success must not raise an OS notification, got %v", *calls)
	}
	m.setGitStatus("push failed: rejected")
	if len(*calls) != 1 {
		t.Fatalf("expected one OS notification for the failure, got %v", *calls)
	}
	if !strings.Contains((*calls)[0], "push failed") {
		t.Fatalf("expected failure notification, got %v", *calls)
	}
}

func TestGitStaleStatusTimeoutDoesNotClearNewMessage(t *testing.T) {
	stubGitNotify(t)
	m := gitModel{workDir: t.TempDir()}
	m.setGitStatus("pushed")
	stale := m.statusSeq
	// A newer error arrives before the success timer fires.
	m.setGitStatus("push failed: rejected")
	// The stale timer must not wipe the newer error.
	m2, _ := m.Update(gitStatusTimeoutMsg{seq: stale}, 80, 20)
	if m2.statusMsg != "push failed: rejected" {
		t.Fatalf("stale timeout cleared newer message: %q", m2.statusMsg)
	}
}

func TestGitRunInDirSurfacesStderr(t *testing.T) {
	dir := t.TempDir()
	// `git log` in a non-repo fails and git writes the reason to stderr.
	// Before the fix only "exit status 128" was returned; now the actionable
	// stderr text must be included.
	_, err := gitRunInDir(dir, "log")
	if err == nil {
		t.Fatal("expected error from git log outside a repository")
	}
	if !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("stderr not surfaced in error: %v", err)
	}
}

func TestGitRunInDirSurfacesStdoutReason(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	// `git commit` with nothing staged writes its explanation to STDOUT, not
	// stderr. Before the fix the error was a bare "exit status 1" and the user
	// could not tell why the commit failed.
	writeFileForGitTest(t, dir, "other.txt", "changed\n")
	_, err := gitRunInDir(dir, "commit", "-m", "nope")
	if err == nil {
		t.Fatal("expected error committing with nothing staged")
	}
	if !strings.Contains(err.Error(), "no changes added to commit") &&
		!strings.Contains(err.Error(), "nothing added to commit") {
		t.Fatalf("stdout reason not surfaced in error: %v", err)
	}
}

func TestGitPreviewShowsTruncationNotice(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	writeFileForGitTest(t, dir, "big.txt", strings.Repeat("abcdefghijklmnopqrstuvwxyz\n", 3000))

	m := gitModel{
		workDir:        dir,
		section:        gitSectionChanges,
		panel:          gitPanelFiles,
		untrackedFiles: []gitFile{{status: "?", path: "big.txt"}},
		filesCursor:    0,
		diff:           viewport.New(viewport.WithWidth(80), viewport.WithHeight(12)),
	}

	cmd := m.startLoadDiff(ApplyThemeColors("tokyonight"))
	if cmd == nil {
		t.Fatal("expected a diff load command")
	}
	msg, ok := cmd().(diffReadyMsg)
	if !ok {
		t.Fatalf("expected diffReadyMsg, got %T", msg)
	}
	m, _ = m.Update(msg, 80, 12)

	got := stripANSI(m.diff.View())
	if !strings.Contains(got, "[truncated — 1MB limit]") {
		t.Fatalf("expected truncation notice in diff preview, got %q", got)
	}
}

func TestAppendUniqueLineAvoidsDuplicateGitignoreEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte("tmp.log\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := appendUniqueLine(path, "tmp.log\n"); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "tmp.log\n" {
		t.Fatalf(".gitignore = %q, want single tmp.log entry", string(content))
	}
}

func initGitRepoForPathSeparatorTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRunForTest(t, dir, "init")
	gitRunForTest(t, dir, "config", "user.email", "test@example.com")
	gitRunForTest(t, dir, "config", "user.name", "Test User")
	writeFileForGitTest(t, dir, "other.txt", "base\n")
	gitRunForTest(t, dir, "add", "--", "other.txt")
	gitRunForTest(t, dir, "commit", "-m", "base")
	return dir
}

func writeFileForGitTest(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func gitRunForTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func gitOutputForTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestParseStatusZ(t *testing.T) {
	raw := "M  staged.go\x00 M unstaged.go\x00 D deleted.go\x00R  new.go\x00old.go\x00?? new file.go\x00"
	m := gitModel{}
	m.parseStatus(raw)
	if len(m.stagedFiles) != 2 {
		t.Fatalf("want 2 staged got %+v", m.stagedFiles)
	}
	if m.stagedFiles[1].status != "R" || m.stagedFiles[1].path != "new.go" {
		t.Fatalf("unexpected rename entry: %+v", m.stagedFiles[1])
	}
	if len(m.unstagedFiles) != 2 || m.unstagedFiles[0].path != "unstaged.go" || m.unstagedFiles[1].status != "D" {
		t.Fatalf("want unstaged [M unstaged.go, D deleted.go] got %+v", m.unstagedFiles)
	}
	if len(m.untrackedFiles) != 1 || m.untrackedFiles[0].path != "new file.go" {
		t.Fatalf("unexpected untracked: %+v", m.untrackedFiles)
	}
}

// TestRootModelRoutesGitStatusTimeout pins that the root Update forwards
// gitStatusTimeoutMsg to the git model. The timer command returned by
// setGitStatus is dispatched through the root router, so a missing case there
// silently drops the message and success statuses never auto-clear — the
// gitModel.Update-level tests above cannot catch that.
func TestRootModelRoutesGitStatusTimeout(t *testing.T) {
	stubGitNotify(t)
	m := model{width: 100, height: 30, git: gitModel{workDir: t.TempDir()}}
	m.git.setGitStatus("pushed")
	updated, _ := m.Update(gitStatusTimeoutMsg{seq: m.git.statusSeq})
	if got := updated.(model).git.statusMsg; got != "" {
		t.Fatalf("root Update did not route gitStatusTimeoutMsg: statusMsg=%q", got)
	}
}

func TestNetworkActionMessage(t *testing.T) {
	cases := []struct {
		op           string
		beforeAhead  int
		beforeBehind int
		afterAhead   int
		afterBehind  int
		want         string
	}{
		// push: ahead = local commits not yet pushed; a successful push clears it.
		{"push", 3, 0, 0, 0, "pushed 3 commits"},
		{"push", 1, 0, 0, 0, "pushed 1 commit"},
		{"push", 0, 0, 0, 0, "nothing to push"},
		// pull / fetch: behind = remote commits not yet integrated; cleared on success.
		{"pull", 0, 2, 0, 0, "pulled 2 commits"},
		{"pull", 0, 1, 0, 0, "pulled 1 commit"},
		{"pull", 0, 0, 0, 0, "nothing to pull"},
		{"fetch", 0, 0, 0, 4, "fetched 4 commits"},
		{"fetch", 0, 0, 0, 1, "fetched 1 commit"},
		{"fetch", 0, 0, 0, 0, "nothing fetched"},
		// Unavailable counts (-1, e.g. no upstream) fall back to "nothing changed".
		{"push", -1, 0, -1, 0, "nothing to push"},
		{"pull", 0, -1, 0, -1, "nothing to pull"},
	}
	for _, c := range cases {
		got := networkActionMessage(c.op, c.beforeAhead, c.beforeBehind, c.afterAhead, c.afterBehind)
		if got != c.want {
			t.Errorf("networkActionMessage(%s, %d, %d, %d, %d) = %q, want %q",
				c.op, c.beforeAhead, c.beforeBehind, c.afterAhead, c.afterBehind, got, c.want)
		}
	}
}

// makeGitRepo creates a local repo with one commit, a bare remote, and the
// upstream branch set, then returns (localDir, remoteDir, gitHelper).
func makeNetworkTestRepo(t *testing.T) (string, string, func(string, ...string) string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	if err := exec.Command("git", "init", "--bare", remote).Run(); err != nil {
		t.Fatalf("init bare remote: %v", err)
	}
	local := filepath.Join(root, "local")
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatalf("mkdir local: %v", err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v in %s: %v", args, dir, err)
		}
		return strings.TrimSpace(string(out))
	}
	git(local, "init")
	git(local, "config", "user.email", "t@t.co")
	git(local, "config", "user.name", "T")
	git(local, "remote", "add", "origin", remote)
	git(local, "commit", "--allow-empty", "-m", "base")
	git(local, "push", "-u", "origin", "HEAD")
	return local, remote, git
}

func TestCmdNetworkOpPushReportsCount(t *testing.T) {
	local, _, git := makeNetworkTestRepo(t)
	// One more local commit: ahead = 1.
	git(local, "commit", "--allow-empty", "-m", "second")
	if got := git(local, "rev-list", "--count", "@{u}..HEAD"); got != "1" {
		t.Fatalf("expected ahead=1 before push, got %q", got)
	}
	m := gitModel{workDir: local}
	msg := m.cmdNetworkOp("push", "push")()
	gs, ok := msg.(gitStatusMsg)
	if !ok {
		t.Fatalf("expected gitStatusMsg, got %T", msg)
	}
	if got := gs.text; got != "pushed 1 commit" {
		t.Fatalf("expected 'pushed 1 commit', got %q", got)
	}
	if got := git(local, "rev-list", "--count", "@{u}..HEAD"); got != "0" {
		t.Fatalf("expected ahead=0 after push, got %q", got)
	}
}

// TestCmdNetworkOpPullReportsUnfetchedCommits pins the case the behind delta
// could not see: the upstream moved but this clone never fetched, so behind is
// 0 before AND after the pull. The count must still report the commits.
func TestCmdNetworkOpPullReportsUnfetchedCommits(t *testing.T) {
	local, remote, git := makeNetworkTestRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	git(filepath.Dir(other), "clone", remote, other)
	git(other, "config", "user.email", "t@t.co")
	git(other, "config", "user.name", "T")
	git(other, "commit", "--allow-empty", "-m", "upstream one")
	git(other, "commit", "--allow-empty", "-m", "upstream two")
	git(other, "push", "origin", "HEAD")

	// The premise: no fetch, so behind is still 0 in this clone.
	if got := git(local, "rev-list", "--count", "HEAD..@{u}"); got != "0" {
		t.Fatalf("test premise broken: behind = %q before the pull, want 0", got)
	}

	m := gitModel{workDir: local}
	msg := m.cmdNetworkOp("pull", "pull", "--rebase")()
	gs, ok := msg.(gitStatusMsg)
	if !ok {
		t.Fatalf("expected gitStatusMsg, got %T", msg)
	}
	if got := gs.text; got != "pulled 2 commits" {
		t.Fatalf("expected 'pulled 2 commits', got %q", got)
	}
}

func TestCmdNetworkOpNothingPushed(t *testing.T) {
	local, _, git := makeNetworkTestRepo(t)
	// Nothing ahead: a push is a no-op.
	if got := git(local, "rev-list", "--count", "@{u}..HEAD"); got != "0" {
		t.Fatalf("expected ahead=0, got %q", got)
	}
	m := gitModel{workDir: local}
	msg := m.cmdNetworkOp("push", "push")()
	gs, ok := msg.(gitStatusMsg)
	if !ok {
		t.Fatalf("expected gitStatusMsg, got %T", msg)
	}
	if got := gs.text; got != "nothing to push" {
		t.Fatalf("expected 'nothing to push', got %q", got)
	}
}

func TestCmdNetworkOpErrorKeepsFailureLabel(t *testing.T) {
	// A push against a repo with no remote must fail and keep the "push failed"
	// label so gitStatusIsError still classifies it as an error.
	m := gitModel{workDir: t.TempDir()}
	msg := m.cmdNetworkOp("push", "push")()
	gs, ok := msg.(gitStatusMsg)
	if !ok {
		t.Fatalf("expected gitStatusMsg, got %T", msg)
	}
	if !strings.HasPrefix(gs.text, "push failed:") {
		t.Fatalf("expected 'push failed: ...', got %q", gs.text)
	}
	if !gitStatusIsError(gs.text) {
		t.Fatalf("expected error classification for %q", gs.text)
	}
}

// TestGitNetworkKeysRunNoGitInHandler pins that ctrl+g/ctrl+p/ctrl+o build their
// Cmd without spawning git. The before ahead/behind counts must run inside the
// Cmd, so the key handler returns before any git child process exists. The op
// itself now runs through gitBinary too, so the stub sees all three calls.
func TestGitNetworkKeysRunNoGitInHandler(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub for git")
	}
	cases := []struct {
		key, op, want string
		calls         int
	}{
		{"ctrl+g", "fetch", "nothing fetched", 5},
		{"ctrl+p", "pull", "nothing to pull", 3},
		{"ctrl+o", "push", "nothing to push", 5},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "git-calls.log")
			stub := filepath.Join(dir, "git-stub")
			script := "#!/bin/sh\necho call >> '" + logPath + "'\necho 0\n"
			if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			oldBin := gitBinary
			gitBinary = stub
			defer func() { gitBinary = oldBin }()

			m := gitModel{workDir: dir, section: gitSectionChanges, panel: gitPanelFiles}
			_, cmd := m.handleFilesKey(c.key)
			if cmd == nil {
				t.Fatalf("%s: expected a command", c.key)
			}
			if _, err := os.Stat(logPath); !os.IsNotExist(err) {
				t.Fatalf("%s: git ran synchronously inside the key handler (stat err=%v)", c.key, err)
			}

			// Every git child is stubbed, so the sequence inside the Cmd is:
			// for push/fetch, two before-count rev-list calls, the network op,
			// two after-count rev-list calls (ahead + behind on each side);
			// for pull, rev-parse HEAD, the op, and one oldHead..@{u} count.
			gs, ok := cmd().(gitStatusMsg)
			if !ok {
				t.Fatalf("%s: expected gitStatusMsg from Cmd", c.key)
			}
			if gs.text != c.want {
				t.Fatalf("%s: expected %q, got %q", c.key, c.want, gs.text)
			}
			b, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatalf("%s: before counts did not run inside the Cmd: %v", c.key, err)
			}
			if got := strings.Count(string(b), "call"); got != c.calls {
				t.Fatalf("%s: want %d git calls inside the Cmd, got %d", c.key, c.calls, got)
			}
		})
	}
}

// TestIsLinkedWorktreeResolvesRelativeCommonDir pins the comparison the sidebar
// relies on. git prints `--git-dir` absolute but `--git-common-dir` relative to
// the CWD when it runs inside a subdirectory, so a plain string compare would
// call every subdirectory of the main checkout a worktree.
func TestIsLinkedWorktreeResolvesRelativeCommonDir(t *testing.T) {
	base := filepath.Join(string(filepath.Separator), "repo", "internal")
	cases := []struct {
		name      string
		gitDir    string
		commonDir string
		want      bool
	}{
		{"main root", "/repo/.git", "/repo/.git", false},
		{"main subdirectory mixes spellings", "/repo/.git", "../.git", false},
		{"linked worktree", "/repo/.git/worktrees/feat", "/repo/.git", true},
		{"unresolved git dir", "", "/repo/.git", false},
	}
	for _, tc := range cases {
		if got := isLinkedWorktree(base, tc.gitDir, tc.commonDir); got != tc.want {
			t.Errorf("%s: isLinkedWorktree(%q, %q) = %v, want %v", tc.name, tc.gitDir, tc.commonDir, got, tc.want)
		}
	}
}

// TestLoadBranchesDetectsLinkedWorktree drives the real git probe: the main
// checkout, a subdirectory of it, and a linked worktree must be classified
// differently, because the sidebar uses this to say WHERE the branch lives.
func TestLoadBranchesDetectsLinkedWorktree(t *testing.T) {
	dir := initGitRepoForPathSeparatorTest(t)
	linked := filepath.Join(dir, "linked")
	gitRunForTest(t, dir, "worktree", "add", "-b", "feat", linked)
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}

	mainModel := gitModel{workDir: dir}
	mainModel.loadBranches()
	if mainModel.isWorktree {
		t.Errorf("main checkout reported as a worktree")
	}

	subModel := gitModel{workDir: sub}
	subModel.loadBranches()
	if subModel.isWorktree {
		t.Errorf("subdirectory of the main checkout reported as a worktree")
	}

	linkedModel := gitModel{workDir: linked}
	linkedModel.loadBranches()
	if !linkedModel.isWorktree {
		t.Errorf("linked worktree not detected")
	}
}
