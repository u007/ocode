package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/gitexec"
	"github.com/u007/ocode/internal/profileenv"
	"github.com/u007/ocode/internal/remote"
)

// errStashPathNotFound reports a restore path that is absent from the stash
// entirely (as opposed to one the stash deleted, which is restorable). It is a
// client error, not a git failure, so the handler answers 400.
var errStashPathNotFound = errors.New("path not found in stash")

// gitActionRequest is the shared body for git mutation endpoints. Paths may be
// project-relative (as returned by the file tree) or absolute paths inside the
// project root. An empty Paths list lets whole-repo operations (stash/commit)
// proceed. Path is a single-path convenience alias merged into Paths. The
// target project is taken from the ?project= query param (the same convention
// as the existing GET git endpoints) so POST routes stay consistent.
type gitActionRequest struct {
	Paths   []string `json:"paths"`
	Path    string   `json:"path"`
	Message string   `json:"message"`
	// IncludeUntracked makes a stash push also record untracked files
	// (`git stash push -u`). It is only meaningful for the stash endpoint;
	// the other actions ignore it.
	IncludeUntracked bool `json:"include_untracked"`
}

// gitStashApplyRequest restores selected files from a stash entry into the
// working tree. An empty Paths list is rejected — applying a whole stash is
// `git stash apply`/`pop`, a distinct (stash-consuming) action.
type gitStashApplyRequest struct {
	Index int      `json:"index"`
	Paths []string `json:"paths"`
}

// gitStashRefRequest addresses one stash entry by its list position.
type gitStashRefRequest struct {
	Index int `json:"index"`
}

// resolveRepoPath validates a single requested path against dir. It accepts
// paths that do not yet exist on disk (e.g. a deleted file being staged) by
// resolving the nearest existing ancestor, then confirming that ancestor — and
// the full lexical path — stay inside the repo root and outside .git after
// symlink resolution. It returns the absolute path (for diagnostics) and the
// repo-relative pathspec git should operate on.
func resolveRepoPath(dir, p string) (abs string, spec string, err error) {
	if p == "" {
		return "", "", fmt.Errorf("empty path")
	}
	// Resolve the repo root through symlinks first, then build the candidate
	// from the resolved root — comparing an EvalSymlinks(root) against a path
	// joined onto the unresolved root (e.g. /var vs /private/var on macOS)
	// would wrongly report an in-repo path as escaped.
	realDir := dir
	if rd, dErr := filepath.EvalSymlinks(dir); dErr == nil {
		realDir = rd
	}
	candidate := p
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(realDir, p)
	}
	candidate = filepath.Clean(candidate)

	// Walk up to the nearest existing ancestor so missing files (deletions,
	// not-yet-created paths) still validate against a real, resolvable parent.
	cur := candidate
	for {
		if _, statErr := os.Stat(cur); statErr == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", "", fmt.Errorf("path %q escapes the project root", p)
		}
		cur = parent
	}

	realCur, cErr := filepath.EvalSymlinks(cur)
	if cErr != nil {
		return "", "", fmt.Errorf("cannot resolve path %q", p)
	}

	// Containment of the existing ancestor (symlink-resolved) — this is what
	// blocks a symlink inside the project from pointing at /etc, since the
	// ancestor's resolved location must itself sit inside the repo root.
	relCur, rErr := filepath.Rel(realDir, realCur)
	if rErr != nil || relCur == ".." || strings.HasPrefix(relCur, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path %q is outside the project root", p)
	}
	if relCur == ".git" || strings.HasPrefix(relCur, ".git"+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path %q is inside .git and cannot be modified", p)
	}

	// The full (possibly missing) path must also remain lexically inside dir.
	realCand := candidate
	if rc, cErr := filepath.EvalSymlinks(candidate); cErr == nil {
		realCand = rc
	}
	relFull, fErr := filepath.Rel(realDir, realCand)
	if fErr != nil || relFull == ".." || strings.HasPrefix(relFull, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path %q is outside the project root", p)
	}
	if relFull == ".git" || strings.HasPrefix(relFull, ".git"+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path %q is inside .git and cannot be modified", p)
	}

	// git operates with the repo-root-relative pathspec (cmd.Dir is set to dir,
	// which is the same logical location as realDir).
	spec, sErr := filepath.Rel(realDir, candidate)
	if sErr != nil {
		spec = candidate
	}
	return candidate, spec, nil
}

// resolveRepoPaths validates every requested path; empty input yields an empty
// slice (callers decide whether that is an error).
func resolveRepoPaths(dir string, paths []string) ([]string, error) {
	specs := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		_, spec, err := resolveRepoPath(dir, p)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// decodeGitAction decodes the shared git action body. It is separate from
// prepareGitAction so handlers that need extra fields (stash's
// include_untracked) can decode once and still reuse the path validation.
// It writes the error response and returns ok=false on a malformed body.
func decodeGitAction(w http.ResponseWriter, r *http.Request) (gitActionRequest, bool) {
	var req gitActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	return req, true
}

// prepareGitActionFor validates an already-decoded request against the target
// repo: it resolves the project directory via mutationProjectDir (registered +
// extra allowed roots, no global broadening), enforces that it is a git
// repository, and resolves+validates req's paths to repo-relative pathspecs.
// It writes the error response and returns ok=false on any failure.
func (h *Handler) prepareGitActionFor(w http.ResponseWriter, r *http.Request, req gitActionRequest) (dir string, specs []string, ok bool) {
	dir, valid := h.mutationProjectDir(r)
	if !valid {
		writeError(w, http.StatusBadRequest, "unknown project")
		return "", nil, false
	}
	// Detect a repository via git itself so worktrees and bare setups are
	// recognised, not just a literal .git directory entry.
	if out, err := gitRunInDir(dir, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(out) != "true" {
		writeError(w, http.StatusBadRequest, "not a git repository")
		return "", nil, false
	}
	in := append([]string{}, req.Paths...)
	if req.Path != "" {
		in = append(in, req.Path)
	}
	specs, err := resolveRepoPaths(dir, in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", nil, false
	}
	return dir, specs, true
}

// prepareGitAction decodes the request and validates it against the target
// repo. It writes the error response and returns ok=false on any failure.
func (h *Handler) prepareGitAction(w http.ResponseWriter, r *http.Request) (dir string, specs []string, message string, ok bool) {
	req, ok := decodeGitAction(w, r)
	if !ok {
		return "", nil, "", false
	}
	dir, specs, ok = h.prepareGitActionFor(w, r, req)
	if !ok {
		return "", nil, "", false
	}
	return dir, specs, req.Message, true
}

// gitDirForMutation validates a target project and confirms it is a work tree.
// Network actions use this instead of prepareGitAction because they do not
// operate on caller-supplied path specs.
func (h *Handler) gitDirForMutation(w http.ResponseWriter, r *http.Request) (string, bool) {
	dir, valid := h.mutationProjectDir(r)
	if !valid {
		writeError(w, http.StatusBadRequest, "unknown project")
		return "", false
	}
	return gitWorkTreeRoot(w, dir)
}

// gitWorkTreeRoot resolves dir to the top level of its repository. Git accepts
// a subdirectory as cmd.Dir and then silently applies operations to its
// containing repository, and porcelain paths are repo-relative, so every
// handler that maps a conflict or status path back to a file must normalize
// first. It writes the 400 response and returns ok=false outside a repository.
func gitWorkTreeRoot(w http.ResponseWriter, dir string) (string, bool) {
	root, err := gitRunInDir(dir, "rev-parse", "--show-toplevel")
	if err != nil || root == "" {
		writeError(w, http.StatusBadRequest, "not a git repository")
		return "", false
	}
	return root, true
}

// runGitNetwork runs a git operation with a bounded lifetime and disables
// terminal prompts. A web request must return an error when credentials or
// network access are unavailable rather than waiting for an invisible prompt.
func runGitNetwork(ctx context.Context, dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// The bound profile's key (profileenv.SSHCommand) wins over the inherited command.
	sshCommand := nonInteractiveSSHCommand(cmp.Or(profileenv.SSHCommand(dir), os.Getenv("GIT_SSH_COMMAND")))
	// gitexec.Env (not os.Environ) keeps the pull from taking git's OPTIONAL
	// index lock, so ocode's own git traffic cannot make the user's `git add`
	// fail with "index.lock: File exists". Only optional locks are skipped;
	// the index write a merge/rebase needs is mandatory and still taken.
	cmd.Env = append(gitexec.Env(dir),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_MERGE_AUTOEDIT=no",
		"GIT_SSH_COMMAND="+sshCommand,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(out))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("%s: %w", message, err)
	}
	return nil
}

// gitPushRequest is the body of POST /api/git/push. The remote/branch fields
// let the Branches view push one branch (and set its upstream) or delete a
// remote branch, instead of only pushing the current branch's configured
// upstream. Empty fields preserve the original "git push" behaviour.
type gitPushRequest struct {
	Force bool `json:"force"`
	// Remote is a configured remote name ("origin").
	Remote string `json:"remote,omitempty"`
	// Branch is the local branch to push, or the remote branch to delete.
	Branch string `json:"branch,omitempty"`
	// Delete runs `git push <remote> --delete <branch>`.
	Delete bool `json:"delete,omitempty"`
	// SetUpstream adds -u, recording the pushed branch as its upstream.
	SetUpstream bool `json:"set_upstream,omitempty"`
}

// gitPushArgs builds the push argv. Values that reach a shell (the remote
// transport joins them verbatim) are refused when they look like an option or
// carry whitespace; the remote path additionally single-quotes every argument.
func gitPushArgs(req gitPushRequest) ([]string, error) {
	validValue := func(v string) bool {
		return v != "" && !strings.HasPrefix(v, "-") && !strings.ContainsAny(v, " \t\r\n")
	}
	if req.Remote != "" && !validValue(req.Remote) {
		return nil, fmt.Errorf("invalid remote %q", req.Remote)
	}
	if req.Branch != "" && !validValue(req.Branch) {
		return nil, fmt.Errorf("invalid branch %q", req.Branch)
	}
	if req.Delete {
		if req.Remote == "" || req.Branch == "" {
			return nil, fmt.Errorf("deleting a remote branch needs remote and branch")
		}
		return []string{"push", req.Remote, "--delete", req.Branch}, nil
	}
	if req.SetUpstream && req.Remote == "" {
		return nil, fmt.Errorf("setting an upstream needs a remote")
	}
	// `git push feat` treats feat as a remote name, not a branch, so a branch
	// without a remote would silently push to the wrong place (or fail).
	if req.Branch != "" && req.Remote == "" {
		return nil, fmt.Errorf("pushing a branch needs a remote")
	}
	args := []string{"push"}
	if req.Force {
		args = append(args, "--force-with-lease")
	}
	if req.SetUpstream {
		args = append(args, "--set-upstream")
	}
	if req.Remote != "" {
		args = append(args, req.Remote)
	}
	if req.Branch != "" {
		args = append(args, req.Branch)
	}
	return args, nil
}

var sshBatchModeOption = regexp.MustCompile(`(?i)(?:^|\s)-o(?:\s+|)BatchMode\s*=\s*[^\s]+`)

func nonInteractiveSSHCommand(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		command = "ssh"
	}
	// GIT_SSH_COMMAND is shell-like text, so remove only explicit BatchMode
	// options and preserve all other configured arguments verbatim.
	command = strings.TrimSpace(sshBatchModeOption.ReplaceAllString(command, ""))
	return command + " -o BatchMode=yes"
}

// HandleGitFetch updates all remote-tracking branches without changing the
// current branch or working tree.
func (h *Handler) HandleGitFetch(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, ok := h.remoteGitDirForMutation(w, r, host)
		if !ok {
			return
		}
		if err := remoteRunNetwork(r.Context(), rw, remoteGitCommand(rw.Path, "fetch", "--all", "--prune")); err != nil {
			writeError(w, http.StatusInternalServerError, "git fetch failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitFetchLocal(w, r)
}

func (h *Handler) gitFetchLocal(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	if err := runGitNetwork(r.Context(), dir, "fetch", "--all", "--prune"); err != nil {
		writeError(w, http.StatusInternalServerError, "git fetch failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

// gitPullFlag is the reconcile flag appended to `git pull`. ocode always
// answers git's merge-vs-rebase question explicitly (Settings → Git, backed by
// config.GitConfig) instead of leaving it to the repository's git config,
// because git >= 2.33 aborts a divergent pull outright when neither
// pull.rebase, pull.ff nor branch.<name>.rebase says how to reconcile.
//
// Computed before any git/lock work so the read never overlaps a held h.mu.
func (h *Handler) gitPullFlag() string {
	h.mu.Lock()
	cfg := config.GitConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Git
	}
	h.mu.Unlock()
	return cfg.PullFlag()
}

// HandleGitPull merges or rebases the configured upstream into the current
// branch. The reconcile strategy comes from Settings → Git and is always passed
// explicitly, so the same behaviour applies to a remote project (where the flag
// travels in the remote command) and cannot be overridden by that host's git
// config.
func (h *Handler) HandleGitPull(w http.ResponseWriter, r *http.Request) {
	flag := h.gitPullFlag()
	if host := hostParam(r); host != "" {
		rw, ok := h.remoteGitDirForMutation(w, r, host)
		if !ok {
			return
		}
		oldHead, err := remoteRunGit(r.Context(), rw, remoteGitCommand(rw.Path, "rev-parse", "HEAD"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
			return
		}
		if err := remoteRunNetwork(r.Context(), rw, remoteGitCommandWithProfile(h, rw, "pull", flag)); err != nil {
			writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
			return
		}
		pulled, err := countPulledCommits(r.Context(), oldHead, func(args ...string) (string, error) {
			return remoteRunGit(r.Context(), rw, remoteGitCommand(rw.Path, args...))
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
			return
		}
		status, err := remoteGitStatus(r.Context(), rw)
		if err != nil {
			writeRemoteGitError(w, rw, err)
			return
		}
		status.PulledCommits = &pulled
		writeJSON(w, http.StatusOK, status)
		return
	}
	h.gitPullLocal(w, r, flag)
}

// countPulledCommits counts the upstream commits a completed pull integrated:
// everything reachable from @{u} but not from the pre-pull HEAD. Never
// old..HEAD, because a rebase re-creates the local commits with new ids and
// would count them as pulled.
//
// run must be the same local/remote git runner the pull used. A failure is an
// error, never 0: 0 reads as "nothing to pull" in the client.
func countPulledCommits(ctx context.Context, oldHead string, run func(args ...string) (string, error)) (int, error) {
	out, err := run("rev-list", "--count", strings.TrimSpace(oldHead)+"..@{u}")
	if err != nil {
		return 0, fmt.Errorf("could not count pulled commits: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("could not count pulled commits: %q is not a number", strings.TrimSpace(out))
	}
	return n, nil
}

func (h *Handler) gitPullLocal(w http.ResponseWriter, r *http.Request, flag string) {
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	oldHead, err := gitRunInDir(dir, "rev-parse", "HEAD")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
		return
	}
	if err := runGitNetwork(r.Context(), dir, "pull", flag); err != nil {
		writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
		return
	}
	pulled, err := countPulledCommits(r.Context(), oldHead, func(args ...string) (string, error) {
		return gitRunInDir(dir, args...)
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "git pull failed: "+err.Error())
		return
	}
	status, err := gitStatusForDir(dir)
	if err != nil {
		writeLocalGitError(w, dir, err)
		return
	}
	status.PulledCommits = &pulled
	writeJSON(w, http.StatusOK, status)
}

// HandleGitPush pushes the current branch. A forced push uses
// --force-with-lease, which protects against overwriting remote commits that
// were not present in the local remote-tracking ref.
func (h *Handler) HandleGitPush(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, ok := h.remoteGitDirForMutation(w, r, host)
		if !ok {
			return
		}
		var req gitPushRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		args, aerr := gitPushArgs(req)
		if aerr != nil {
			writeError(w, http.StatusBadRequest, aerr.Error())
			return
		}
		// remoteGitCommand joins argv verbatim; quote every part so the remote
		// shell cannot interpret a branch or remote value.
		for i := range args {
			args[i] = remote.ShellQuote(args[i])
		}
		if err := remoteRunNetwork(r.Context(), rw, remoteGitCommand(rw.Path, args...)); err != nil {
			writeError(w, http.StatusInternalServerError, "git push failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitPushLocal(w, r)
}

func (h *Handler) gitPushLocal(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	var req gitPushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	args, err := gitPushArgs(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// git would reject an unknown remote or a malformed branch itself, but the
	// error is far less clear than naming the value the panel sent.
	if req.Remote != "" && !gitRemoteExists(dir, req.Remote) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown remote %q", req.Remote))
		return
	}
	if req.Branch != "" && !gitBranchNameValid(dir, req.Branch) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid branch name %q", req.Branch))
		return
	}
	if err := runGitNetwork(r.Context(), dir, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "git push failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

// gitRemoteExists reports whether name is one of the repository's configured
// remotes, so a push cannot be pointed at an arbitrary string.
func gitRemoteExists(dir, name string) bool {
	out, err := gitRunInDir(dir, "remote")
	if err != nil {
		// intentionally not logged: a repository with no remotes is a normal
		// answer (the push is refused), not a diagnostic event.
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// HandleGitResetRemote is the explicit destructive alternative to a forced
// pull. It fetches remotes and hard-resets the current branch to its upstream;
// it never runs as part of the ordinary pull action.
func (h *Handler) HandleGitResetRemote(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, ok := h.remoteGitDirForMutation(w, r, host)
		if !ok {
			return
		}
		var req gitPushRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Force {
			writeError(w, http.StatusBadRequest, "reset to remote requires force confirmation")
			return
		}
		if err := remoteRunNetwork(r.Context(), rw, remoteGitCommand(rw.Path, "fetch", "--all", "--prune")); err != nil {
			writeError(w, http.StatusInternalServerError, "git fetch before reset failed: "+err.Error())
			return
		}
		if err := remoteRunNetwork(r.Context(), rw, remoteGitCommandWithProfile(h, rw, "reset", "--hard", "@{upstream}")); err != nil {
			writeError(w, http.StatusInternalServerError, "git reset to remote failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitResetRemoteLocal(w, r)
}

func (h *Handler) gitResetRemoteLocal(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	var req gitPushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Force {
		writeError(w, http.StatusBadRequest, "reset to remote requires force confirmation")
		return
	}
	if err := runGitNetwork(r.Context(), dir, "fetch", "--all", "--prune"); err != nil {
		writeError(w, http.StatusInternalServerError, "git fetch before reset failed: "+err.Error())
		return
	}
	if err := runGitNetwork(r.Context(), dir, "reset", "--hard", "@{upstream}"); err != nil {
		writeError(w, http.StatusInternalServerError, "git reset to remote failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

func (h *Handler) HandleGitStage(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, specs, _, ok := h.remotePrepareGitAction(w, r, host)
		if !ok {
			return
		}
		if len(specs) == 0 {
			writeError(w, http.StatusBadRequest, "no paths provided")
			return
		}
		args := append([]string{"add", "--"}, remoteQuoteSpecs(specs)...)
		if err := remoteGitMutation(r.Context(), rw, remoteGitCommand(rw.Path, args...)); err != nil {
			writeError(w, http.StatusInternalServerError, "git add failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitStageLocal(w, r)
}

func (h *Handler) gitStageLocal(w http.ResponseWriter, r *http.Request) {
	dir, specs, _, ok := h.prepareGitAction(w, r)
	if !ok {
		return
	}
	if len(specs) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	args := append([]string{"add", "--"}, specs...)
	if _, err := gitRunInDir(dir, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "git add failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

func (h *Handler) HandleGitUnstage(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, specs, _, ok := h.remotePrepareGitAction(w, r, host)
		if !ok {
			return
		}
		if len(specs) == 0 {
			writeError(w, http.StatusBadRequest, "no paths provided")
			return
		}
		args := append([]string{"reset", "--"}, remoteQuoteSpecs(specs)...)
		if err := remoteGitMutation(r.Context(), rw, remoteGitCommand(rw.Path, args...)); err != nil {
			writeError(w, http.StatusInternalServerError, "git reset failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitUnstageLocal(w, r)
}

func (h *Handler) gitUnstageLocal(w http.ResponseWriter, r *http.Request) {
	dir, specs, _, ok := h.prepareGitAction(w, r)
	if !ok {
		return
	}
	if len(specs) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	args := append([]string{"reset", "--"}, specs...)
	if _, err := gitRunInDir(dir, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "git reset failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

// HandleGitDiscard reverts working-tree changes for the given tracked paths
// (the git equivalent of "Restore" in a file explorer). Untracked paths are
// ignored by git here; removing them is a file-system delete, exposed
// separately as the Delete action.
func (h *Handler) HandleGitDiscard(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, specs, _, ok := h.remotePrepareGitAction(w, r, host)
		if !ok {
			return
		}
		if len(specs) == 0 {
			writeError(w, http.StatusBadRequest, "no paths provided")
			return
		}
		args := append([]string{"checkout", "HEAD", "--"}, remoteQuoteSpecs(specs)...)
		if err := remoteGitMutation(r.Context(), rw, remoteGitCommand(rw.Path, args...)); err != nil {
			if !strings.Contains(err.Error(), "pathspec") {
				writeError(w, http.StatusInternalServerError, "git checkout failed: "+err.Error())
				return
			}
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitDiscardLocal(w, r)
}

func (h *Handler) gitDiscardLocal(w http.ResponseWriter, r *http.Request) {
	dir, specs, _, ok := h.prepareGitAction(w, r)
	if !ok {
		return
	}
	if len(specs) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	args := append([]string{"checkout", "HEAD", "--"}, specs...)
	if _, err := gitRunInDir(dir, args...); err != nil {
		// A "pathspec did not match" error means some paths were untracked and
		// simply have nothing to discard — not a real failure.
		if !strings.Contains(err.Error(), "pathspec") {
			writeError(w, http.StatusInternalServerError, "git checkout failed: "+err.Error())
			return
		}
	}
	writeLocalGitStatus(w, dir)
}

func (h *Handler) HandleGitStash(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		req, ok := decodeGitAction(w, r)
		if !ok {
			return
		}
		rw, specs, ok := h.remotePrepareGitActionFor(w, r, host, req)
		if !ok {
			return
		}
		if err := remoteGitMutation(r.Context(), rw, remoteGitCommandWithProfile(h, rw, remoteStashPushArgs(req, remoteQuoteSpecs(specs))...)); err != nil {
			writeError(w, http.StatusInternalServerError, "git stash failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitStashLocal(w, r)
}

// stashPushArgs builds the `git stash push` argv shared by the local and
// remote paths: optional -m message, -u for untracked files, then the
// validated pathspecs.
func stashPushArgs(req gitActionRequest, specs []string) []string {
	return stashPushArgsQuoted(req, specs, false)
}

// remoteStashPushArgs is stashPushArgs for the remote transport. It is a
// separate entry point because the remote command is a shell command line:
// the free-form message must be shell-quoted, while the local path passes
// argv directly to exec and must NOT quote (quotes would become literal
// characters in the message).
func remoteStashPushArgs(req gitActionRequest, specs []string) []string {
	return stashPushArgsQuoted(req, specs, true)
}

func stashPushArgsQuoted(req gitActionRequest, specs []string, quoteMessage bool) []string {
	args := []string{"stash", "push"}
	if req.Message != "" {
		message := req.Message
		if quoteMessage {
			message = remote.ShellQuote(message)
		}
		args = append(args, "-m", message)
	}
	if req.IncludeUntracked {
		args = append(args, "-u")
	}
	if len(specs) > 0 {
		args = append(args, "--")
		args = append(args, specs...)
	}
	return args
}

func (h *Handler) gitStashLocal(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeGitAction(w, r)
	if !ok {
		return
	}
	dir, specs, ok := h.prepareGitActionFor(w, r, req)
	if !ok {
		return
	}
	if _, err := gitRunInDir(dir, stashPushArgs(req, specs)...); err != nil {
		writeError(w, http.StatusInternalServerError, "git stash failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}

// HandleGitStashApply restores the selected files from a stash entry into the
// working tree, leaving them unstaged (git restore --source). The stash entry
// itself is kept — dropping it is a separate, explicitly confirmed action.
func (h *Handler) HandleGitStashApply(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		h.remoteGitStashApply(w, r, host)
		return
	}
	h.gitStashApplyLocal(w, r)
}

func (h *Handler) gitStashApplyLocal(w http.ResponseWriter, r *http.Request) {
	var req gitStashApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rev, rerr := stashRev(req.Index)
	if rerr != nil {
		writeError(w, http.StatusBadRequest, rerr.Error())
		return
	}
	dir, specs, ok := h.prepareGitActionFor(w, r, gitActionRequest{Paths: req.Paths})
	if !ok {
		return
	}
	if len(specs) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	resolved, verr := gitRunInDir(dir, "rev-parse", "--verify", rev+"^{commit}")
	if verr != nil || resolved == "" {
		writeError(w, http.StatusBadRequest, "unknown stash")
		return
	}
	if err := restoreStashPaths(dir, resolved, specs); err != nil {
		if errors.Is(err, errStashPathNotFound) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "git stash restore failed: "+err.Error())
		return
	}
	writeLocalGitWorkspace(w, dir)
}

// restoreStashPaths restores the selected paths from the stash commit
// resolved to hash into the working tree, without staging them. Files that
// were untracked when the stash was created live in the stash's third parent
// (<hash>^3) rather than its main tree; files the stash deleted are removed
// from the working tree (a path present in the stash's base — <hash>^1 — but
// absent from the stash tree). Specs are repo-relative and already validated
// by resolveRepoPaths.
func restoreStashPaths(dir, hash string, specs []string) error {
	tracked := gitPathSetForRev(dir, hash)
	untracked := gitPathSetForRev(dir, hash+"^3")
	base := gitPathSetForRev(dir, hash+"^1")
	var inTree, inUntracked, deleted []string
	for _, spec := range specs {
		switch {
		case tracked[spec]:
			inTree = append(inTree, spec)
		case untracked[spec]:
			inUntracked = append(inUntracked, spec)
		case base[spec]:
			deleted = append(deleted, spec)
		default:
			return fmt.Errorf("%w: %s", errStashPathNotFound, spec)
		}
	}
	if len(inTree) > 0 {
		args := append([]string{"restore", "--source=" + hash, "--worktree", "--"}, inTree...)
		if _, err := gitRunInDir(dir, args...); err != nil {
			return err
		}
	}
	if len(inUntracked) > 0 {
		args := append([]string{"restore", "--source=" + hash + "^3", "--worktree", "--"}, inUntracked...)
		if _, err := gitRunInDir(dir, args...); err != nil {
			return err
		}
	}
	for _, spec := range deleted {
		abs, _, err := resolveRepoPath(dir, spec)
		if err != nil {
			return err
		}
		if rmErr := os.Remove(abs); rmErr != nil && !os.IsNotExist(rmErr) {
			return rmErr
		}
	}
	return nil
}

// gitPathSetForRev returns the set of repo-relative paths in a rev's tree. An
// unresolvable rev (e.g. a stash with no third parent) yields an empty set.
func gitPathSetForRev(dir, rev string) map[string]bool {
	set := map[string]bool{}
	out, err := gitRunInDir(dir, "ls-tree", "-r", "--name-only", rev)
	if err != nil {
		return set
	}
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			set[line] = true
		}
	}
	return set
}

// HandleGitStashDrop deletes one stash entry (?index resolution in the body)
// and returns the refreshed stash list.
func (h *Handler) HandleGitStashDrop(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		h.remoteGitStashDrop(w, r, host)
		return
	}
	h.gitStashDropLocal(w, r)
}

func (h *Handler) gitStashDropLocal(w http.ResponseWriter, r *http.Request) {
	var req gitStashRefRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rev, rerr := stashRev(req.Index)
	if rerr != nil {
		writeError(w, http.StatusBadRequest, rerr.Error())
		return
	}
	dir, ok := h.gitDirForMutation(w, r)
	if !ok {
		return
	}
	if _, err := gitRunInDir(dir, "rev-parse", "--verify", rev+"^{commit}"); err != nil {
		writeError(w, http.StatusBadRequest, "unknown stash")
		return
	}
	if _, err := gitRunInDir(dir, "stash", "drop", rev); err != nil {
		writeError(w, http.StatusInternalServerError, "git stash drop failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gitStashListForDir(dir))
}

func (h *Handler) HandleGitCommit(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		rw, specs, message, ok := h.remotePrepareGitAction(w, r, host)
		if !ok {
			return
		}
		if message == "" {
			writeError(w, http.StatusBadRequest, "commit message is required")
			return
		}
		// The message is free-form user text and remoteGitCommand embeds argv
		// in a shell command line, so it must be shell-quoted here: unquoted,
		// the remote shell word-splits it and git parses the tail as pathspecs
		// ("pathspec 'review' did not match any file(s)").
		args := []string{"commit", "-m", remote.ShellQuote(message)}
		if len(specs) > 0 {
			args = append(args, "--")
			args = append(args, remoteQuoteSpecs(specs)...)
		}
		if err := remoteGitMutation(r.Context(), rw, remoteGitCommandWithProfile(h, rw, args...)); err != nil {
			writeError(w, http.StatusInternalServerError, "git commit failed: "+err.Error())
			return
		}
		writeRemoteGitStatus(w, r.Context(), rw)
		return
	}
	h.gitCommitLocal(w, r)
}

func (h *Handler) gitCommitLocal(w http.ResponseWriter, r *http.Request) {
	dir, specs, message, ok := h.prepareGitAction(w, r)
	if !ok {
		return
	}
	if message == "" {
		writeError(w, http.StatusBadRequest, "commit message is required")
		return
	}
	args := []string{"commit", "-m", message}
	if len(specs) > 0 {
		args = append(args, "--")
		args = append(args, specs...)
	}
	if _, err := gitRunInDir(dir, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "git commit failed: "+err.Error())
		return
	}
	writeLocalGitStatus(w, dir)
}
