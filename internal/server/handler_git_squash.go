package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/remote"
)

// GitSquashRequest is the body of POST /api/git/squash. Commits are the full
// hashes to fold into the commit before each one, newest or oldest order. Head
// is the HEAD hash the dialog listed against; a mismatch refuses a stale
// request.
type GitSquashRequest struct {
	Commits []string `json:"commits"`
	Head    string   `json:"head"`
}

// squashCommit is one row of the current branch's first-parent chain.
type squashCommit struct {
	Hash    string
	Parents []string
}

// squashPlan is the rebase todo built from a validated selection. Base empty
// means the history starts at the root commit (--root).
type squashPlan struct {
	base string
	todo string
}

var errSquashDetached = errors.New("detached HEAD")

const (
	squashAbortTimeout = 15 * time.Second
	// maxSquashRange caps the rebase todo so the todo env cannot exceed the
	// OS per-variable limit (~128 KB on Linux); maxSquashTodoBytes also bounds
	// SHA-256 lines under Windows' ~32 KB command-line/env limit.
	maxSquashRange     = 500
	maxSquashTodoBytes = 24 * 1024
	// Fixed shell command: the todo travels in OCODE_SQUASH_TODO, never inside
	// the command string, and "$1" is the todo path git passes to the editor.
	squashSequenceEditor = `sh -c 'printf "%s" "$OCODE_SQUASH_TODO" > "$1"' sh`
)

// squashRepoLocks serialises squash operations per repository. Without it
// two concurrent requests can both pass the "no operation in progress" check,
// the second rebase fails with "already a rebase-merge directory", and its
// abort would cancel the first one. Other git mutations do not take this
// lock; the modal dialog blocks the same tab, and the HEAD-moved guard catches
// a stale request from another tab before the rebase starts.
var squashRepoLocks sync.Map // map[string]*sync.Mutex

func lockSquashRepo(key string) func() {
	loaded, _ := squashRepoLocks.LoadOrStore(key, &sync.Mutex{})
	mu := loaded.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// HandleGitSquash folds selected commits on the current branch into the commit
// before each one. A remote project dispatches to the host through ?host=.
func (h *Handler) HandleGitSquash(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		h.remoteGitSquash(w, r, host)
		return
	}
	var req GitSquashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	selected, reason := validateSquashRequest(req)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	unlock := lockSquashRepo("local:" + dir)
	defer unlock()
	if h.projectTurnActive(dir) {
		writeError(w, http.StatusConflict, "squash refused: a chat turn is running in this project; try again when it finishes")
		return
	}
	status, err := gitStatusForDir(dir)
	if err != nil {
		writeLocalGitError(w, dir, err)
		return
	}
	if reason, code := squashStatusRefusal(status); reason != "" {
		writeError(w, code, reason)
		return
	}
	chain, err := localSquashChain(dir)
	if errors.Is(err, errSquashDetached) {
		writeError(w, http.StatusBadRequest, "cannot squash on a detached HEAD; check out a branch first")
		return
	}
	if err != nil {
		writeLocalGitError(w, dir, err)
		return
	}
	if len(chain) == 0 {
		writeError(w, http.StatusBadRequest, "the current branch has no commits")
		return
	}
	if !strings.EqualFold(chain[0].Hash, strings.TrimSpace(req.Head)) {
		writeError(w, http.StatusConflict, "HEAD moved since the commit list was loaded; refresh the history and try again")
		return
	}
	plan, reason := buildSquashPlan(chain, selected)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}

	out, err := runLocalSquash(r.Context(), dir, plan)
	if err != nil {
		slog.Error("git squash failed", "project", dir, "commits", selected, "err", err)
		ws, wsErr := gitWorkspaceForDir(dir)
		if wsErr != nil {
			writeLocalGitError(w, dir, wsErr)
			return
		}
		writeJSON(w, http.StatusConflict, GitRefActionConflict{
			Error:     squashErrorText(out, err),
			Workspace: ws,
		})
		return
	}
	ws, err := gitWorkspaceForDir(dir)
	if err != nil {
		writeLocalGitError(w, dir, err)
		return
	}
	writeJSON(w, http.StatusOK, GitRefActionResult{Workspace: ws, Output: out})
}

// remoteGitSquash is HandleGitSquash's remote-host counterpart. It mirrors the
// local validation and guards, runs the same rebase argv on the host, and
// returns the same response types.
func (h *Handler) remoteGitSquash(w http.ResponseWriter, r *http.Request, host string) {
	var req GitSquashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	selected, reason := validateSquashRequest(req)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	project := r.URL.Query().Get("project")
	rw, err := h.remoteMutationWorkFor(r.Context(), host, project)
	if err != nil {
		if isRemoteTransportError(err) {
			slog.Error("remote git squash: resolve workspace", "host", host, "project", project, "err", err)
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rw, err = remoteGitToplevelFor(r.Context(), rw)
	if err != nil {
		if isRemoteTransportError(err) {
			writeRemoteGitError(w, rw, err)
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	unlock := lockSquashRepo("remote:" + host + ":" + rw.Path)
	defer unlock()
	if !h.remoteWorktreeActionIdle(w, r.Context(), host, project, "squash") {
		return
	}
	status, err := remoteGitStatus(r.Context(), rw)
	if err != nil {
		writeRemoteGitError(w, rw, err)
		return
	}
	if reason, code := squashStatusRefusal(status); reason != "" {
		writeError(w, code, reason)
		return
	}
	chain, err := remoteSquashChain(r.Context(), rw)
	if errors.Is(err, errSquashDetached) {
		writeError(w, http.StatusBadRequest, "cannot squash on a detached HEAD; check out a branch first")
		return
	}
	if err != nil {
		writeRemoteGitError(w, rw, err)
		return
	}
	if len(chain) == 0 {
		writeError(w, http.StatusBadRequest, "the current branch has no commits")
		return
	}
	if !strings.EqualFold(chain[0].Hash, strings.TrimSpace(req.Head)) {
		writeError(w, http.StatusConflict, "HEAD moved since the commit list was loaded; refresh the history and try again")
		return
	}
	plan, reason := buildSquashPlan(chain, selected)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}

	out, err := runRemoteSquash(r.Context(), rw, plan, remoteGitProfileEnv(h, rw))
	if err != nil {
		slog.Error("remote git squash failed", "host", rw.Target.String(), "project", rw.Path, "commits", selected, "err", err)
		if isRemoteTransportError(err) {
			writeRemoteGitError(w, rw, err)
			return
		}
		ws, wsErr := remoteGitWorkspace(r.Context(), rw)
		if wsErr != nil {
			writeRemoteGitError(w, rw, wsErr)
			return
		}
		writeJSON(w, http.StatusConflict, GitRefActionConflict{
			Error:     squashErrorText(out, err),
			Workspace: ws,
		})
		return
	}
	ws, err := remoteGitWorkspace(r.Context(), rw)
	if err != nil {
		writeRemoteGitError(w, rw, err)
		return
	}
	writeJSON(w, http.StatusOK, GitRefActionResult{Workspace: ws, Output: out})
}

// squashStatusRefusal answers why a repository state cannot be squashed, or ""
// when it can. Uncommitted work is refused rather than stashed: an autostash
// could silently resurrect changes after a rewrite.
func squashStatusRefusal(status GitStatus) (string, int) {
	if status.Operation != nil {
		return fmt.Sprintf("squash refused: a %s is in progress; finish or abort it first", status.Operation.Kind), http.StatusConflict
	}
	if status.HasChanges {
		return "squash refused: commit or stash your changes first", http.StatusConflict
	}
	return "", 0
}

// validateSquashRequest checks the request shape and returns the deduped
// lowercase commit list.
func validateSquashRequest(req GitSquashRequest) ([]string, string) {
	if len(req.Commits) == 0 {
		return nil, "select at least one commit to squash"
	}
	head := strings.ToLower(strings.TrimSpace(req.Head))
	if !isFullCommitHash(head) {
		return nil, "head must be the HEAD commit hash"
	}
	seen := make(map[string]bool, len(req.Commits))
	selected := make([]string, 0, len(req.Commits))
	for _, raw := range req.Commits {
		h := strings.ToLower(strings.TrimSpace(raw))
		if !isFullCommitHash(h) {
			return nil, fmt.Sprintf("invalid commit hash %q", raw)
		}
		if seen[h] {
			continue
		}
		seen[h] = true
		selected = append(selected, h)
	}
	return selected, ""
}

func isFullCommitHash(s string) bool {
	return (len(s) == 40 || len(s) == 64) && isHexHash(s)
}

func shortSquashHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// parseFirstParentChain parses `git log --first-parent --format=%H%x00%P`.
func parseFirstParentChain(out string) []squashCommit {
	commits := []squashCommit{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\x00", 2)
		if len(fields) != 2 || !isHexHash(fields[0]) {
			continue
		}
		parents := make([]string, 0, 2)
		for _, p := range strings.Fields(fields[1]) {
			if isHexHash(p) {
				parents = append(parents, p)
			}
		}
		commits = append(commits, squashCommit{Hash: fields[0], Parents: parents})
	}
	return commits
}

// buildSquashPlan validates the selection against the first-parent chain
// (newest first) and builds the oldest-first rebase todo. A selected commit is
// changed to squash, folding it into the pick before it. The oldest selected
// commit's parent must be in the todo too, so the rebase base is that parent's
// parent (or --root when the parent is the root commit).
func buildSquashPlan(chain []squashCommit, selected []string) (squashPlan, string) {
	if len(chain) == 0 {
		return squashPlan{}, "the current branch has no commits"
	}
	index := make(map[string]int, len(chain))
	for i, c := range chain {
		index[c.Hash] = i
	}
	chosen := make(map[string]bool, len(selected))
	maxIdx := -1
	for _, h := range selected {
		i, ok := index[h]
		if !ok {
			return squashPlan{}, fmt.Sprintf("commit %s is not on the current branch", shortSquashHash(h))
		}
		chosen[h] = true
		if i > maxIdx {
			maxIdx = i
		}
	}
	if maxIdx < 0 {
		return squashPlan{}, "select at least one commit to squash"
	}
	if maxIdx+1 >= len(chain) {
		return squashPlan{}, "cannot squash the first commit: it has no previous commit"
	}
	if maxIdx+2 > maxSquashRange {
		return squashPlan{}, fmt.Sprintf("squash range is too large (%d commits); select commits within %d of HEAD", maxIdx+2, maxSquashRange)
	}
	// The range from P (the oldest selected commit's parent) through HEAD must
	// be linear: replaying across a merge would flatten it.
	for i := 0; i <= maxIdx+1; i++ {
		if len(chain[i].Parents) > 1 {
			return squashPlan{}, fmt.Sprintf("cannot squash across merge commit %s; only linear history can be squashed", shortSquashHash(chain[i].Hash))
		}
	}
	parent := chain[maxIdx+1]
	if len(chain[maxIdx].Parents) != 1 || chain[maxIdx].Parents[0] != parent.Hash {
		return squashPlan{}, "cannot determine the previous commit"
	}
	base := ""
	if len(parent.Parents) == 1 {
		base = parent.Parents[0]
	}
	var todo strings.Builder
	for i := maxIdx + 1; i >= 0; i-- {
		command := "pick"
		if chosen[chain[i].Hash] {
			command = "squash"
		}
		todo.WriteString(command)
		todo.WriteByte(' ')
		todo.WriteString(chain[i].Hash)
		todo.WriteByte('\n')
	}
	todoText := todo.String()
	if len(todoText) > maxSquashTodoBytes {
		return squashPlan{}, fmt.Sprintf("squash range is too large (%d bytes); select fewer commits", len(todoText))
	}
	return squashPlan{base: base, todo: todoText}, ""
}

func localSquashChain(dir string) ([]squashCommit, error) {
	branch, err := gitRunInDir(dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || strings.TrimSpace(branch) == "" {
		return nil, errSquashDetached
	}
	out, err := gitRunInDir(dir, "log", "--first-parent", "--format=%H%x00%P", "HEAD")
	if err != nil {
		if strings.Contains(err.Error(), "does not have any commits") || strings.Contains(err.Error(), "unknown revision") {
			return []squashCommit{}, nil
		}
		return nil, err
	}
	return parseFirstParentChain(out), nil
}

func remoteSquashChain(ctx context.Context, rw remoteWork) ([]squashCommit, error) {
	branch, err := remoteGitRunCmd(ctx, rw, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		if isRemoteTransportError(err) {
			return nil, err
		}
		return nil, errSquashDetached
	}
	if strings.TrimSpace(branch) == "" {
		return nil, errSquashDetached
	}
	out, err := remoteGitRunCmd(ctx, rw, "log", "--first-parent", "--format=%H%x00%P", "HEAD")
	if err != nil {
		if isRemoteTransportError(err) {
			return nil, err
		}
		if strings.Contains(err.Error(), "does not have any commits") || strings.Contains(err.Error(), "unknown revision") {
			return []squashCommit{}, nil
		}
		return nil, err
	}
	return parseFirstParentChain(strings.TrimSpace(out)), nil
}

// squashRebaseArgs pins the rebase options user config could otherwise
// change: no autosquash todo rewriting, no autostash, no moving other branch
// refs, no rebase-merges mode, and comment-stripped squash messages.
func squashRebaseArgs(plan squashPlan) []string {
	args := []string{
		"-c", "rebase.autoSquash=false",
		"-c", "rebase.autoStash=false",
		"-c", "rebase.updateRefs=false",
		"-c", "rebase.rebaseMerges=false",
		"-c", "commit.cleanup=strip",
		"rebase",
		"--interactive",
	}
	if plan.base == "" {
		args = append(args, "--root")
	} else {
		args = append(args, plan.base)
	}
	return args
}

func squashLocalEnv(todo string) []string {
	return []string{
		"GIT_SEQUENCE_EDITOR=" + squashSequenceEditor,
		"OCODE_SQUASH_TODO=" + todo,
	}
}

func squashRemoteEnv(todo string) []string {
	return []string{
		"GIT_SEQUENCE_EDITOR=" + shellQuoteRemote(squashSequenceEditor),
		"OCODE_SQUASH_TODO=" + shellQuoteRemote(todo),
	}
}

func shellQuoteArgs(args []string) []string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = remote.ShellQuote(a)
	}
	return quoted
}

// localSquashNeedsAbort reports whether a rebase state directory now exists
// in dir. We checked no operation was in progress before starting, so a state
// present after our failed command belongs to that command. Deciding from the
// repository (not from git's error text) also aborts when the rebase hit an
// index lock after rewriting had already started.
func localSquashNeedsAbort(dir string) bool {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		out, err := gitRunInDir(dir, "rev-parse", "--git-path", name)
		if err != nil {
			continue
		}
		path := strings.TrimSpace(out)
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// remoteSquashNeedsAbort is localSquashNeedsAbort over the transport.
func remoteSquashNeedsAbort(rw remoteWork) bool {
	ctx, cancel := context.WithTimeout(context.Background(), squashAbortTimeout)
	defer cancel()
	script := "cd " + shellQuotePathPOSIX(rw.Path) +
		" && for p in rebase-merge rebase-apply; do " +
		"d=$(GIT_OPTIONAL_LOCKS=0 git rev-parse --git-path \"$p\") || continue; " +
		"[ -d \"$d\" ] && exit 0; done; exit 1"
	_, err := remoteRunGit(ctx, rw, script)
	// intentionally not logged: a non-zero exit is the "no rebase state"
	// answer, and a transport error must not abort an unreachable host.
	return err == nil
}

func runLocalSquash(ctx context.Context, dir string, plan squashPlan) (string, error) {
	// Closing the tab must not kill a rebase mid-rewrite; the inner
	// gitOperationTimeout still bounds it.
	ctx = context.WithoutCancel(ctx)
	out, err := runGitOperationEnvNoRetry(ctx, dir, squashLocalEnv(plan.todo), squashRebaseArgs(plan)...)
	if err != nil && localSquashNeedsAbort(dir) {
		if aerr := abortLocalSquash(dir); aerr != nil {
			slog.Warn("git squash: abort after failed rebase failed", "project", dir, "err", aerr)
		}
	}
	return out, err
}

func abortLocalSquash(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), squashAbortTimeout)
	defer cancel()
	_, err := runGitOperation(ctx, dir, "rebase", "--abort")
	return err
}

func runRemoteSquash(ctx context.Context, rw remoteWork, plan squashPlan, profileEnv []string) (string, error) {
	// A client disconnect must not cancel the remote rebase mid-rewrite.
	ctx = context.WithoutCancel(ctx)
	args := shellQuoteArgs(squashRebaseArgs(plan))
	env := append(squashRemoteEnv(plan.todo), profileEnv...)
	command := remoteGitRefCommandEnv(rw, env, args)
	out, err := remoteGitRefRunOnce(ctx, rw, command)
	if err != nil && remoteSquashNeedsAbort(rw) {
		if aerr := abortRemoteSquash(rw); aerr != nil {
			slog.Warn("remote git squash: abort after failed rebase failed",
				"host", rw.Target.String(), "project", rw.Path, "err", aerr)
		}
	}
	return out, err
}

func abortRemoteSquash(rw remoteWork) error {
	ctx, cancel := context.WithTimeout(context.Background(), squashAbortTimeout)
	defer cancel()
	args := shellQuoteArgs([]string{"rebase", "--abort"})
	_, err := remoteGitRefRun(ctx, rw, remoteGitRefCommand(rw, args))
	return err
}

func squashErrorText(out string, err error) string {
	if s := strings.TrimSpace(out); s != "" {
		return s
	}
	if err != nil {
		return err.Error()
	}
	return "git squash failed"
}
