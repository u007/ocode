package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func squashRepo(t *testing.T, count int) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	initGitRepo(t, dir)
	hashes := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		writeFile(t, filepath.Join(dir, "f.txt"), fmt.Sprintf("%d\n", i))
		run(t, dir, "git", "add", ".")
		run(t, dir, "git", "commit", "-m", fmt.Sprintf("commit %d", i))
		hashes = append(hashes, headOf(t, dir))
	}
	return dir, hashes
}

func squashPost(t *testing.T, h *Handler, query string, body GitSquashRequest) *httptest.ResponseRecorder {
	t.Helper()
	return worktreePost(t, h, "/api/git/squash"+query, body, h.HandleGitSquash)
}

func decodeSquashResult(t *testing.T, rec *httptest.ResponseRecorder) GitRefActionResult {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var res GitRefActionResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode squash result: %v\n%s", err, rec.Body.String())
	}
	return res
}

func headMessage(t *testing.T, dir, rev string) string {
	t.Helper()
	return runOut(t, dir, "git", "log", "-1", "--format=%B", rev)
}

func commitCount(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(runOut(t, dir, "git", "rev-list", "--count", "HEAD"))
}

func cleanWorktree(t *testing.T, dir string) {
	t.Helper()
	if got := strings.TrimSpace(runOut(t, dir, "git", "status", "--porcelain")); got != "" {
		t.Fatalf("worktree is not clean:\n%s", got)
	}
}

func TestGitSquashCombinesHeadWithPrevious(t *testing.T) {
	dir, hashes := squashRepo(t, 3)
	// A verbatim cleanup setting must not leak git's "# This is a combination"
	// comment block into the merged commit message.
	run(t, dir, "git", "config", "commit.cleanup", "verbatim")
	tree := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}"))
	h := NewHandler()
	h.SetWorkDir(dir)

	res := decodeSquashResult(t, squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[2]},
		Head:    hashes[2],
	}))
	if res.Workspace.Status.HasChanges {
		t.Errorf("workspace reports changes after squash: %+v", res.Workspace.Status)
	}
	if got := commitCount(t, dir); got != "2" {
		t.Fatalf("commit count = %s, want 2", got)
	}
	if got := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}")); got != tree {
		t.Errorf("HEAD tree changed: %s -> %s", tree, got)
	}
	msg := headMessage(t, dir, "HEAD")
	if !strings.Contains(msg, "commit 2") || !strings.Contains(msg, "commit 3") {
		t.Errorf("squashed message = %q, want both commit 2 and commit 3", msg)
	}
	if strings.Contains(msg, "# This is a combination") {
		t.Errorf("squashed message kept git's comment block: %q", msg)
	}
	cleanWorktree(t, dir)
}

func TestGitSquashCombinesADownwardRunIncludingIntoRoot(t *testing.T) {
	dir, hashes := squashRepo(t, 5)
	tree := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}"))
	h := NewHandler()
	h.SetWorkDir(dir)

	// Newest to oldest: commit 4, commit 3, commit 2 each fold into the one
	// before; commit 2's parent is the root, so the rebase uses --root.
	decodeSquashResult(t, squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[3], hashes[2], hashes[1]},
		Head:    hashes[4],
	}))
	if got := commitCount(t, dir); got != "2" {
		t.Fatalf("commit count = %s, want 2", got)
	}
	lines := strings.Split(strings.TrimSpace(runOut(t, dir, "git", "log", "--format=%H")), "\n")
	if len(lines) != 2 {
		t.Fatalf("log has %d commits, want 2", len(lines))
	}
	rootMsg := headMessage(t, dir, lines[1])
	for _, want := range []string{"commit 1", "commit 2", "commit 3", "commit 4"} {
		if !strings.Contains(rootMsg, want) {
			t.Errorf("root message %q missing %q", rootMsg, want)
		}
	}
	headMsg := headMessage(t, dir, lines[0])
	if !strings.Contains(headMsg, "commit 5") {
		t.Errorf("head message = %q, want commit 5", headMsg)
	}
	if got := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}")); got != tree {
		t.Errorf("HEAD tree changed: %s -> %s", tree, got)
	}
	cleanWorktree(t, dir)
}

func TestGitSquashNonAdjacentSelections(t *testing.T) {
	dir, hashes := squashRepo(t, 4)
	tree := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}"))
	h := NewHandler()
	h.SetWorkDir(dir)

	decodeSquashResult(t, squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[3], hashes[1]},
		Head:    hashes[3],
	}))
	if got := commitCount(t, dir); got != "2" {
		t.Fatalf("commit count = %s, want 2", got)
	}
	lines := strings.Split(strings.TrimSpace(runOut(t, dir, "git", "log", "--format=%H")), "\n")
	olderMsg := headMessage(t, dir, lines[1])
	if !strings.Contains(olderMsg, "commit 1") || !strings.Contains(olderMsg, "commit 2") {
		t.Errorf("older message = %q, want commit 1 and commit 2", olderMsg)
	}
	newerMsg := headMessage(t, dir, lines[0])
	if !strings.Contains(newerMsg, "commit 3") || !strings.Contains(newerMsg, "commit 4") {
		t.Errorf("newer message = %q, want commit 3 and commit 4", newerMsg)
	}
	if got := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "HEAD^{tree}")); got != tree {
		t.Errorf("HEAD tree changed: %s -> %s", tree, got)
	}
	cleanWorktree(t, dir)
}

func TestGitSquashIgnoresUserRebaseConfig(t *testing.T) {
	dir, hashes := squashRepo(t, 4)
	run(t, dir, "git", "branch", "side", hashes[2])
	writeFile(t, filepath.Join(dir, "fix.txt"), "fix\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "fixup! commit 3")
	head := headOf(t, dir)
	run(t, dir, "git", "config", "rebase.autoSquash", "true")
	run(t, dir, "git", "config", "rebase.autoStash", "true")
	run(t, dir, "git", "config", "rebase.updateRefs", "true")
	h := NewHandler()
	h.SetWorkDir(dir)

	decodeSquashResult(t, squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[2]},
		Head:    head,
	}))
	if got := strings.TrimSpace(runOut(t, dir, "git", "rev-parse", "side")); got != hashes[2] {
		t.Errorf("side branch moved to %s, want it left at %s", got, hashes[2])
	}
	if got := commitCount(t, dir); got != "4" {
		t.Fatalf("commit count = %s, want 4 (only the selected commit folded)", got)
	}
	if msg := headMessage(t, dir, "HEAD"); !strings.Contains(msg, "fixup! commit 3") {
		t.Errorf("fixup commit was auto-squashed away: head message = %q", msg)
	}
	cleanWorktree(t, dir)
}

func TestGitSquashRefusesBadRequests(t *testing.T) {
	dir, hashes := squashRepo(t, 3)
	h := NewHandler()
	h.SetWorkDir(dir)

	cases := []struct {
		name     string
		body     GitSquashRequest
		wantCode int
		wantText string
	}{
		{
			"no commits",
			GitSquashRequest{Commits: nil, Head: hashes[2]},
			http.StatusBadRequest,
			"select at least one commit to squash",
		},
		{
			"invalid commit hash",
			GitSquashRequest{Commits: []string{"nope"}, Head: hashes[2]},
			http.StatusBadRequest,
			"invalid commit hash",
		},
		{
			"short commit hash",
			GitSquashRequest{Commits: []string{hashes[2][:7]}, Head: hashes[2]},
			http.StatusBadRequest,
			`invalid commit hash`,
		},
		{
			"missing head",
			GitSquashRequest{Commits: []string{hashes[2]}, Head: ""},
			http.StatusBadRequest,
			"head must be the HEAD commit hash",
		},
		{
			"root commit has no previous commit",
			GitSquashRequest{Commits: []string{hashes[0]}, Head: hashes[2]},
			http.StatusBadRequest,
			"cannot squash the first commit",
		},
		{
			"head moved since listing",
			GitSquashRequest{Commits: []string{hashes[2]}, Head: hashes[1]},
			http.StatusConflict,
			"HEAD moved since the commit list was loaded",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := squashPost(t, h, "", tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.wantText) {
				t.Errorf("body %q does not contain %q", rec.Body.String(), tc.wantText)
			}
		})
	}
}

func TestGitSquashRefusesCommitsOffCurrentBranch(t *testing.T) {
	dir, hashes := squashRepo(t, 2)
	run(t, dir, "git", "branch", "side")
	run(t, dir, "git", "switch", "side")
	writeFile(t, filepath.Join(dir, "side.txt"), "side\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "side commit")
	side := headOf(t, dir)
	run(t, dir, "git", "switch", "main")
	h := NewHandler()
	h.SetWorkDir(dir)

	rec := squashPost(t, h, "", GitSquashRequest{
		Commits: []string{side},
		Head:    hashes[1],
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if got := refActionError(t, rec); !strings.Contains(got, "is not on the current branch") {
		t.Errorf("error = %q, want not-on-current-branch", got)
	}
}

func TestGitSquashRefusesMergeInRange(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "base")
	run(t, dir, "git", "switch", "-c", "feature")
	writeFile(t, filepath.Join(dir, "feature.txt"), "feature\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "feature")
	run(t, dir, "git", "switch", "main")
	writeFile(t, filepath.Join(dir, "main.txt"), "main\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "main")
	run(t, dir, "git", "merge", "--no-ff", "--no-edit", "feature")
	mergeHash := headOf(t, dir)
	writeFile(t, filepath.Join(dir, "after.txt"), "after\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "after")
	afterHash := headOf(t, dir)
	h := NewHandler()
	h.SetWorkDir(dir)

	for name, hash := range map[string]string{"merge commit": mergeHash, "commit after merge": afterHash} {
		t.Run(name, func(t *testing.T) {
			rec := squashPost(t, h, "", GitSquashRequest{
				Commits: []string{hash},
				Head:    afterHash,
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body.String())
			}
			if got := refActionError(t, rec); !strings.Contains(got, "cannot squash across merge commit") {
				t.Errorf("error = %q, want merge refusal", got)
			}
		})
	}
}

func TestGitSquashRefusesDirtyWorktreeAndHaltedOperation(t *testing.T) {
	dir, hashes := squashRepo(t, 3)
	h := NewHandler()
	h.SetWorkDir(dir)

	writeFile(t, filepath.Join(dir, "f.txt"), "dirty\n")
	rec := squashPost(t, h, "", GitSquashRequest{Commits: []string{hashes[2]}, Head: hashes[2]})
	if rec.Code != http.StatusConflict {
		t.Fatalf("dirty status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := refActionError(t, rec); !strings.Contains(got, "commit or stash your changes first") {
		t.Errorf("error = %q, want clean-worktree refusal", got)
	}
	if got := headOf(t, dir); got != hashes[2] {
		t.Errorf("HEAD moved on refused dirty squash: %s", got)
	}
	run(t, dir, "git", "checkout", "--", "f.txt")

	conflicted := gitConflictedMerge(t)
	hc := NewHandler()
	hc.SetWorkDir(conflicted)
	mergeHead := headOf(t, conflicted)
	rec = squashPost(t, hc, "", GitSquashRequest{Commits: []string{mergeHead}, Head: mergeHead})
	if rec.Code != http.StatusConflict {
		t.Fatalf("halted operation status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := refActionError(t, rec); !strings.Contains(got, "is in progress") {
		t.Errorf("error = %q, want in-progress refusal", got)
	}
}

func TestGitSquashRefusesWhileARebaseIsInProgress(t *testing.T) {
	dir, hashes := squashRepo(t, 3)
	rebaseDir := filepath.Join(dir, ".git", "rebase-merge")
	if err := os.MkdirAll(rebaseDir, 0o755); err != nil {
		t.Fatalf("mkdir rebase-merge: %v", err)
	}
	writeFile(t, filepath.Join(rebaseDir, "interactive"), "")
	writeFile(t, filepath.Join(rebaseDir, "msgnum"), "1\n")
	writeFile(t, filepath.Join(rebaseDir, "end"), "2\n")
	writeFile(t, filepath.Join(rebaseDir, "head-name"), "refs/heads/main\n")
	writeFile(t, filepath.Join(rebaseDir, "onto"), hashes[0]+"\n")
	h := NewHandler()
	h.SetWorkDir(dir)

	rec := squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[2]},
		Head:    hashes[2],
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := refActionError(t, rec); !strings.Contains(got, "rebase-interactive is in progress") {
		t.Errorf("error = %q, want rebase-in-progress refusal", got)
	}
	if _, err := os.Stat(rebaseDir); err != nil {
		t.Fatalf("pre-existing rebase state was disturbed: %v", err)
	}
	status, err := gitStatusForDir(dir)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Operation == nil || status.Operation.Kind != "rebase-interactive" {
		t.Errorf("operation = %+v, want the pre-existing rebase still in progress", status.Operation)
	}
	if got := headOf(t, dir); got != hashes[2] {
		t.Errorf("HEAD moved while rebase was in progress: %s", got)
	}
}

func TestGitSquashRefusesOverlongRange(t *testing.T) {
	chain := make([]squashCommit, maxSquashRange+1)
	for i := range chain {
		hash := fmt.Sprintf("%040x", i+1)
		parents := []string{}
		if i+1 < len(chain) {
			parents = []string{fmt.Sprintf("%040x", i+2)}
		}
		chain[i] = squashCommit{Hash: hash, Parents: parents}
	}
	_, reason := buildSquashPlan(chain, []string{chain[maxSquashRange-1].Hash})
	if !strings.Contains(reason, "squash range is too large") {
		t.Fatalf("reason = %q, want range-too-large refusal", reason)
	}
}

func TestSquashNeedsAbortReadsTheRepoState(t *testing.T) {
	dir, _ := squashRepo(t, 2)
	if localSquashNeedsAbort(dir) {
		t.Fatal("clean repo reported a rebase state")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git", "rebase-merge"), 0o755); err != nil {
		t.Fatalf("mkdir rebase-merge: %v", err)
	}
	if !localSquashNeedsAbort(dir) {
		t.Fatal("rebase-merge directory not detected")
	}
}

func TestGitSquashRefusesTodoOverEnvByteCap(t *testing.T) {
	chain := make([]squashCommit, 400)
	for i := range chain {
		hash := fmt.Sprintf("%064x", i+1)
		parents := []string{}
		if i+1 < len(chain) {
			parents = []string{fmt.Sprintf("%064x", i+2)}
		}
		chain[i] = squashCommit{Hash: hash, Parents: parents}
	}
	_, reason := buildSquashPlan(chain, []string{chain[398].Hash})
	if !strings.Contains(reason, "squash range is too large") || !strings.Contains(reason, "bytes") {
		t.Fatalf("reason = %q, want byte-cap refusal", reason)
	}
}

func TestGitSquashEmptyResultLeavesNoHaltedRebase(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeFile(t, filepath.Join(dir, "base.txt"), "base\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "base")
	writeFile(t, filepath.Join(dir, "temp.txt"), "temp\n")
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", "add temp")
	run(t, dir, "git", "rm", "-q", "temp.txt")
	run(t, dir, "git", "commit", "-m", "remove temp")
	removeHash := headOf(t, dir)
	h := NewHandler()
	h.SetWorkDir(dir)

	rec := squashPost(t, h, "", GitSquashRequest{
		Commits: []string{removeHash},
		Head:    removeHash,
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 200 or 409: %s", rec.Code, rec.Body.String())
	}
	status, err := gitStatusForDir(dir)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Operation != nil {
		t.Errorf("operation left behind: %+v", status.Operation)
	}
	cleanWorktree(t, dir)
}

func TestGitSquashAbortsWhenTheRebaseFails(t *testing.T) {
	dir, hashes := squashRepo(t, 3)
	// A failing signer makes git reject the rewritten commit, so the rebase
	// stops mid-way. The handler must abort it and leave the original history.
	gpg := filepath.Join(t.TempDir(), "gpg")
	writeFile(t, gpg, "#!/bin/sh\necho squash signer rejected >&2\nexit 1\n")
	if err := os.Chmod(gpg, 0o755); err != nil {
		t.Fatalf("chmod gpg stub: %v", err)
	}
	run(t, dir, "git", "config", "commit.gpgSign", "true")
	run(t, dir, "git", "config", "gpg.program", gpg)
	h := NewHandler()
	h.SetWorkDir(dir)

	rec := squashPost(t, h, "", GitSquashRequest{
		Commits: []string{hashes[2]},
		Head:    hashes[2],
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	var conflict GitRefActionConflict
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v\n%s", err, rec.Body.String())
	}
	if conflict.Error == "" {
		t.Error("conflict error is empty, want git's failure text")
	}
	if conflict.Workspace.Status.Operation != nil {
		t.Errorf("operation left behind after abort: %+v", conflict.Workspace.Status.Operation)
	}
	if got := commitCount(t, dir); got != "3" {
		t.Errorf("commit count = %s, want 3 after abort", got)
	}
	if got := headOf(t, dir); got != hashes[2] {
		t.Errorf("HEAD = %s, want original %s after abort", got, hashes[2])
	}
	cleanWorktree(t, dir)
}

func TestRemoteGitSquashOverFakeSSH(t *testing.T) {
	h, repo, first, sshLog := remoteRefFixture(t)
	writeFile(t, filepath.Join(repo, "second.txt"), "two\n")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-m", "second")
	writeFile(t, filepath.Join(repo, "third.txt"), "three\n")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-m", "third")
	third := headOf(t, repo)
	connectedTurnHost(t, h, "ci.local", func() bool { return false }, 0)

	rec := squashPost(t, h, "?host=ci.local&project="+repo, GitSquashRequest{
		Commits: []string{third},
		Head:    third,
	})
	decodeSquashResult(t, rec)
	if got := commitCount(t, repo); got != "2" {
		t.Fatalf("remote commit count = %s, want 2", got)
	}
	if got := strings.TrimSpace(runOut(t, repo, "git", "rev-parse", "HEAD~1")); got != first {
		t.Errorf("older remote commit %s stays? older = %s, want first %s", first, got, first)
	}
	if msg := headMessage(t, repo, "HEAD"); !strings.Contains(msg, "second") || !strings.Contains(msg, "third") {
		t.Errorf("remote squashed message = %q, want second and third", msg)
	}
	if inv := readSSHInvocations(t, sshLog); !strings.Contains(inv, "OCODE_SQUASH_TODO") {
		t.Errorf("remote squash command did not pass the todo env; invocations: %q", inv)
	}
	cleanWorktree(t, repo)
}

func TestRemoteGitSquashAbortsWhenRebaseFails(t *testing.T) {
	h, repo, first, _ := remoteRefFixture(t)
	writeFile(t, filepath.Join(repo, "second.txt"), "two\n")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-m", "second")
	writeFile(t, filepath.Join(repo, "third.txt"), "three\n")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-m", "third")
	third := headOf(t, repo)
	gpg := filepath.Join(t.TempDir(), "gpg")
	writeFile(t, gpg, "#!/bin/sh\necho remote signer rejected >&2\nexit 1\n")
	if err := os.Chmod(gpg, 0o755); err != nil {
		t.Fatalf("chmod gpg stub: %v", err)
	}
	run(t, repo, "git", "config", "commit.gpgSign", "true")
	run(t, repo, "git", "config", "gpg.program", gpg)
	connectedTurnHost(t, h, "ci.local", func() bool { return false }, 0)

	rec := squashPost(t, h, "?host=ci.local&project="+repo, GitSquashRequest{
		Commits: []string{third},
		Head:    third,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	var conflict GitRefActionConflict
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v\n%s", err, rec.Body.String())
	}
	if conflict.Workspace.Status.Operation != nil {
		t.Errorf("remote operation left behind after abort: %+v", conflict.Workspace.Status.Operation)
	}
	if got := commitCount(t, repo); got != "3" {
		t.Errorf("remote commit count = %s, want 3 after abort", got)
	}
	if got := headOf(t, repo); got != third {
		t.Errorf("remote HEAD = %s, want original %s (first %s)", got, third, first)
	}
	cleanWorktree(t, repo)
}

func TestRemoteGitSquashRefusesWhileATurnRuns(t *testing.T) {
	h, repo, first, _ := remoteRefFixture(t)
	head, _ := twoCommits(t, repo)
	connectedTurnHost(t, h, "ci.local", func() bool { return true }, 0)

	rec := squashPost(t, h, "?host=ci.local&project="+repo, GitSquashRequest{
		Commits: []string{head},
		Head:    head,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := refActionError(t, rec); !strings.Contains(got, "chat turn is running") {
		t.Errorf("error = %q, want turn-guard refusal", got)
	}
	if got := headOf(t, repo); got != head {
		t.Errorf("HEAD moved while turn active: %s -> %s", first, got)
	}
}
