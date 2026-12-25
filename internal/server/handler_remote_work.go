package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/remote"
)

// remoteWork is a resolved remote work target: the parsed host target and
// the verbatim remote project path. Resolved by remoteWorkFor from the
// ?host= query param plus the saved projects store; every remote-aware
// git/files endpoint goes through it.
type remoteWork struct {
	Target remote.Target
	Path   string
}

// remoteProjectEntry looks up a saved project entry by (host, path) pair,
// mirroring remoteProjectRegistered's matching (verbatim path, canonical
// host). Returns ok=false when not registered.
func (h *Handler) remoteProjectEntry(host, path string) (projects.Project, bool) {
	if h.projects == nil || host == "" || path == "" {
		return projects.Project{}, false
	}
	for _, p := range h.projects.List() {
		if p.Host == host && p.Path == path {
			return p, true
		}
	}
	return projects.Project{}, false
}

// remoteWorkFor resolves the ?host= + ?project= pair (or the JSON body's
// host/project fields, handled by callers) into a validated remoteWork.
//
// The pair must name a registered remote project — the same admission rule the
// terminal endpoint applies (remoteProjectRegistered) — so an endpoint can't be
// aimed at unregistered hosts. ParseTarget accepts the same canonical strings
// the projects store keys on ("[user@]host" with an optional :port suffix, or
// "wsl:<distro>").
//
// "Names a project" includes a path INSIDE one: the file tree browses into a
// subfolder and sends it as ?project=, and the read endpoints have always
// admitted it through its containing root (remoteTreeRoot). Mutations do the
// same here, so a session rooted at a subfolder can still create, rename and
// delete. The returned Path is the REQUESTED path, so every downstream
// containment check (remoteRelCheck, remoteSafeSpec) stays anchored exactly
// where the caller asked — a sub-path can only narrow what is reachable, never
// widen it. Read callers anchor with remoteReadRelCheck; mutation callers with
// remoteRelCheck (which also refuses .git).
//
// Mutation callers must use remoteMutationWorkFor instead, which additionally
// re-checks the canonical directory (see below).
// remoteHostTarget validates that host names a saved remote project host and
// returns the parsed target with its saved port filled in. Shared by
// remoteWorkFor and remoteFileWorkFor so the host-trust and port resolution
// logic exists in one place.
func (h *Handler) remoteHostTarget(host string) (remote.Target, error) {
	target, err := remote.ParseTarget(host)
	if err != nil {
		return remote.Target{}, fmt.Errorf("invalid remote host: %w", err)
	}
	hostKnown := false
	var savedPort int
	if h.projects != nil {
		for _, proj := range h.projects.List() {
			if proj.Host == target.String() {
				hostKnown = true
				if savedPort == 0 && proj.RemotePort > 0 {
					savedPort = proj.RemotePort
				}
			}
		}
	}
	if !hostKnown {
		return remote.Target{}, fmt.Errorf("host/project_path is not a remote project registered with this server")
	}
	if target.Port == 0 && savedPort > 0 {
		target.Port = savedPort
	}
	if err := remote.ValidateTargetOS(target); err != nil {
		return remote.Target{}, err
	}
	return target, nil
}

func (h *Handler) remoteWorkFor(host, path string) (remoteWork, error) {
	if host == "" {
		return remoteWork{}, fmt.Errorf("host is required")
	}
	if path == "" {
		return remoteWork{}, fmt.Errorf("path is required")
	}
	target, err := h.remoteHostTarget(host)
	if err != nil {
		return remoteWork{}, err
	}
	// Admission: path must name a registered project or sit under one.
	if _, ok := h.remoteProjectEntry(target.String(), path); !ok {
		if _, ok := h.remoteTreeRoot(target.String(), path); !ok {
			return remoteWork{}, fmt.Errorf("host/project_path is not a remote project registered with this server")
		}
	}
	return remoteWork{Target: target, Path: path}, nil
}

// remoteFileWorkFor is the UI FILE surface's admission on a remote host (user
// decision, 2026-12-25). The host must be a SAVED host (remoteHostTarget refuses
// anything else), and the path must be absolute or home-rooted ("~/") with no
// ".." component. A registered project is NOT required: the file browser reaches
// the whole saved host. remoteWorkFor keeps its project admission for git, ports
// and the other project surfaces, and is not loosened.
func (h *Handler) remoteFileWorkFor(host, p string) (remoteWork, error) {
	if host == "" {
		return remoteWork{}, fmt.Errorf("host is required")
	}
	if p == "" {
		return remoteWork{}, fmt.Errorf("path is required")
	}
	if containsDotDot(p) {
		return remoteWork{}, fmt.Errorf("path is outside the project root")
	}
	if !remoteIsAbsPath(p) {
		return remoteWork{}, fmt.Errorf("path must be absolute")
	}
	target, err := h.remoteHostTarget(host)
	if err != nil {
		return remoteWork{}, err
	}
	return remoteWork{Target: target, Path: p}, nil
}

// remoteFileReadWork admits a UI read (content, raw, access, stat) on a saved
// host. root (project_root), when given, is the folder a RELATIVE path resolves
// under. With no root the path must be absolute and is its own anchor.
func (h *Handler) remoteFileReadWork(host, root, p string) (remoteWork, error) {
	if containsDotDot(p) {
		return remoteWork{}, fmt.Errorf("path is outside the project root")
	}
	if root == "" {
		if !remoteIsAbsPath(p) {
			return remoteWork{}, fmt.Errorf("path must be absolute when project_root is empty")
		}
		return h.remoteFileWorkFor(host, p)
	}
	return h.remoteFileWorkFor(host, root)
}

// remoteIsAbsPath reports whether p names a location on the remote host without
// a project anchor: an absolute path, or a home-rooted "~/" path that the remote
// shell expands (saved projects are spelled that way).
func remoteIsAbsPath(p string) bool {
	return strings.HasPrefix(p, "/") || p == "~" || strings.HasPrefix(p, "~/")
}

// remoteFileAbs resolves a UI path on a remote host: an absolute or "~/" path
// stands alone, and a relative one is joined under anchor.
func remoteFileAbs(anchor, p string) string {
	if remoteIsAbsPath(p) {
		return p
	}
	return remoteAbsJoin(anchor, p)
}

// remoteMutationWorkFor is remoteWorkFor for an endpoint that WRITES on the
// host. A registered project root passes straight through (no extra round
// trip). A path inside one is legal too, but its canonical directory must still
// sit inside that project: otherwise a symlinked subdirectory would become a
// mutation anchor reaching into another tree — a write the read path's
// documented lexical tolerance must not be able to escalate into.
// remoteFileMutationWorkFor is remoteFileWorkFor for a UI FILE-surface WRITE
// (fs actions, upload, archive). A folder outside every registered project is
// admitted on the saved host alone: the file browser may act on any folder it
// browses. A folder inside a registered project keeps the symlink guard of
// remoteMutationWorkFor, so a symlinked subdirectory cannot become a mutation
// anchor that reaches into another tree.
func (h *Handler) remoteFileMutationWorkFor(ctx context.Context, host, p string) (remoteWork, error) {
	rw, err := h.remoteFileWorkFor(host, p)
	if err != nil {
		return remoteWork{}, err
	}
	if _, exact := h.remoteProjectEntry(rw.Target.String(), rw.Path); exact {
		return rw, nil
	}
	anchor, ok := h.remoteTreeRoot(rw.Target.String(), rw.Path)
	if !ok {
		return rw, nil
	}
	inside, cerr := remoteDirInside(ctx, remoteWork{Target: rw.Target, Path: anchor}, rw.Path)
	if cerr != nil {
		return remoteWork{}, cerr
	}
	if !inside {
		return remoteWork{}, fmt.Errorf("project path is outside its registered project (a symlinked directory cannot be a mutation target)")
	}
	return rw, nil
}

func (h *Handler) remoteMutationWorkFor(ctx context.Context, host, path string) (remoteWork, error) {
	rw, err := h.remoteWorkFor(host, path)
	if err != nil {
		return remoteWork{}, err
	}
	if _, exact := h.remoteProjectEntry(rw.Target.String(), rw.Path); exact {
		return rw, nil
	}
	anchor, ok := h.remoteTreeRoot(rw.Target.String(), rw.Path)
	if !ok {
		return remoteWork{}, fmt.Errorf("host/project_path is not a remote project registered with this server")
	}
	inside, cerr := remoteDirInside(ctx, remoteWork{Target: rw.Target, Path: anchor}, rw.Path)
	if cerr != nil {
		return remoteWork{}, cerr
	}
	if !inside {
		return remoteWork{}, fmt.Errorf("project path is outside its registered project (a symlinked directory cannot be a mutation target)")
	}
	return rw, nil
}

// remoteDirInside reports whether the canonical (symlink-resolved) directory of
// sub is inside the canonical directory of root. Both are resolved on the host
// in ONE command so a path that does not exist, or a `pwd -P` that fails, is
// answered as an error rather than as a permissive default. Runs through
// remoteRun, so it obeys the per-host exec slot pool and the usual timeouts.
func remoteDirInside(ctx context.Context, rw remoteWork, sub string) (bool, error) {
	script := fmt.Sprintf(`a=$(cd %s && pwd -P) || exit 3; b=$(cd %s && pwd -P) || exit 4; printf '%%s\n%%s\n' "$a" "$b"`,
		remote.ShellQuotePath(rw.Path), remote.ShellQuotePath(sub))
	out, err := remoteRun(ctx, rw, script)
	if err != nil {
		return false, fmt.Errorf("cannot resolve project path on the host: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || lines[0] == "" || lines[1] == "" {
		return false, fmt.Errorf("cannot resolve project path on the host")
	}
	realRoot := strings.TrimRight(lines[0], "/")
	realSub := strings.TrimRight(lines[1], "/")
	if realSub == realRoot {
		return true, nil
	}
	if realRoot == "" { // root canonicalised to "/"
		return strings.HasPrefix(realSub, "/"), nil
	}
	return strings.HasPrefix(realSub, realRoot+"/"), nil
}

// hostParam extracts the remote ?host= routing parameter. Empty means the
// local-filesystem path (the historical behavior).
func hostParam(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("host"))
}

// remoteRun executes one command on the remote target and returns trimmed
// stdout. stderr is surfaced in the error, mirroring gitRunInDir. A
// non-zero remote exit yields an error carrying the remote stderr.
// Transport-level failures (ssh won't start, connection dead, command
// timed out) are wrapped in *remoteTransportError so HTTP handlers can
// map them to 5xx instead of 400 — see isRemoteTransportError.
func remoteRun(ctx context.Context, rw remoteWork, command string) (string, error) {
	return remoteRunRaw(ctx, rw, command, remoteExecForeground)
}

// remoteRunGit is remoteRun for git commands (status, diff, log, mutations).
// Git competes for the git sub-cap (remoteExecGitSlotsPerHost) plus a
// whole-pool slot, so slow git on a remote repo cannot fill every slot and
// starve file edits.
func remoteRunGit(ctx context.Context, rw remoteWork, command string) (string, error) {
	return remoteRunRaw(ctx, rw, command, remoteExecGit)
}

// remoteTransportError marks transport-level remote failures: the ssh
// process itself failed (not the remote command's exit status), or the
// run was killed by the timeout/cancellation bound. Callers use
// isRemoteTransportError to pick 502/500 over 400 for these.
type remoteTransportError struct {
	msg string
}

func (e *remoteTransportError) Error() string { return e.msg }

// isRemoteTransportError reports whether err is (or wraps) a transport
// failure rather than a remote-command error carrying stderr text.
func isRemoteTransportError(err error) bool {
	if err == nil {
		return false
	}
	var te *remoteTransportError
	if errors.As(err, &te) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "remote command timed out after") ||
		strings.Contains(msg, "remote command cancelled")
}

// remoteRunRaw is remoteRun without output trimming (the raw stdout), for
// commands whose payload shape matters byte-for-byte (diffs). kind selects
// which exec sub-cap the command competes for.
func remoteRunRaw(ctx context.Context, rw remoteWork, command string, kind remoteExecKind) (string, error) {
	cmd, err := remote.ExecCommand(rw.Target, command)
	if err != nil {
		return "", &remoteTransportError{msg: err.Error()}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := runWithContext(ctx, rw.Target, cmd, kind); err != nil {
		return "", remoteExecError(err, &stdout, &stderr)
	}
	return stdout.String(), nil
}

// remoteExecError maps a failed remote exec onto the error its caller sees.
// A transport failure passes through unchanged; a remote non-zero exit carries
// the remote's own words (stderr, else stdout, else the exit error) instead.
func remoteExecError(err error, stdout, stderr *bytes.Buffer) error {
	if isRemoteTransportError(err) {
		return err
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = strings.TrimSpace(stdout.String())
	}
	if msg == "" {
		msg = err.Error()
	}
	if isRemoteTransportError(fmt.Errorf("%s", msg)) {
		return &remoteTransportError{msg: msg}
	}
	return fmt.Errorf("%s", msg)
}

// remoteRunGitOperation is remoteRun with the local git-operation contract:
// the gitOperationTimeout bound and combined stdout+stderr, trimmed — the
// remote counterpart of runGitOperation. A non-zero remote exit is returned as
// the error (not a transport error), with git's words in the output, so a git
// refusal can be answered as a 409 exactly like the local path.
func remoteRunGitOperation(ctx context.Context, rw remoteWork, command string) (string, error) {
	// 2>&1 merges stderr into the single captured stream, matching
	// CombinedOutput without racing two writers on one buffer.
	cmd, err := remote.ExecCommand(rw.Target, command+" 2>&1")
	if err != nil {
		return "", &remoteTransportError{msg: err.Error()}
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := runBounded(ctx, rw.Target, cmd, gitOperationTimeout, remoteExecGit); err != nil {
		return strings.TrimSpace(out.String()), err
	}
	return strings.TrimSpace(out.String()), nil
}

// runWithContext runs cmd, aborting it when ctx is done. kind selects which
// exec sub-cap the command competes for. Context support is attached at start
// time (CommandContext) so an abandoned web request can't leave an ssh child
// running; without a deadline (plain requests) the exec is bounded by
// remoteExecTimeout anyway.
func runWithContext(ctx context.Context, t remote.Target, cmd *exec.Cmd, kind remoteExecKind) error {
	return runBounded(ctx, t, cmd, remoteExecTimeout, kind)
}

// remoteShellResult is the outcome of running one shell command on a remote
// target, shaped like internal/shell.Result so the /api/shell handler can
// answer local and remote requests identically.
type remoteShellResult struct {
	Output   string
	ExitCode int
	Err      error
}

// remoteShellRun executes command on rw through the remote host's OWN login
// shell (remote.LoginShellScript), with rw.Path as the working directory.
//
// The remote shell is resolved remotely, per the "remote server is the
// execution authority" rule in docs/superpowers/specs/2026-09-11-desktop-remote-ssh-workspace-design.md:
// the local process's $SHELL and the local /etc/shells describe this machine,
// not the target, so the command runs under a shell the target actually has. A
// non-zero remote exit is reported via ExitCode, never Err, mirroring
// internal/shell.Run; Err is reserved for transport failures (ssh could not
// start, the connection died, the command exceeded the bound).
//
// timeout is the caller's budget: the `!` prefix passes shell.DefaultTimeout so
// a remote command gets the same allowance as a local one (the shorter
// remoteExecTimeout is a git/files bound, too tight for interactive commands).
func remoteShellRun(ctx context.Context, rw remoteWork, command string, timeout time.Duration) remoteShellResult {
	cmd, err := remote.ExecCommand(rw.Target, remote.CdedLoginShellScript(rw.Path, command))
	if err != nil {
		return remoteShellResult{ExitCode: 1, Err: err}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := runBounded(ctx, rw.Target, cmd, timeout, remoteExecLongRunning); err != nil {
		out := joinedShellOutput(stdout.String(), stderr.String())
		// A remote command that ran and exited non-zero is reported via
		// ExitCode with its output, never Err — the same contract
		// internal/shell.Run documents. Everything else (the ssh process
		// failed to start, the connection died, the bound fired) is a genuine
		// error with no usable output of its own.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return remoteShellResult{Output: out, ExitCode: exitErr.ExitCode()}
		}
		return remoteShellResult{Output: out, ExitCode: 1, Err: err}
	}
	return remoteShellResult{Output: joinedShellOutput(stdout.String(), stderr.String())}
}

// joinedShellOutput mirrors internal/shell's combined-stream behavior: callers
// render one output string, so stdout and stderr are concatenated (stdout
// first, since a shell typically emits its useful payload there).
func joinedShellOutput(stdout, stderr string) string {
	if stderr == "" {
		return stdout
	}
	if stdout == "" {
		return stderr
	}
	return stdout + stderr
}

// remoteShellCacheEntry is one memoized remote shell probe. A probe is an ssh
// round-trip, so it is cached per host for the process lifetime: a host's
// installed shells change far less often than the Settings UI polls this.
// There is no TTL by design — a deliberately changed remote shell is a
// reconnect, and a stale answer is still validated remote-side at exec time
// (the launch/login loops test -x themselves), so caching can never cause a
// failed command, only a slightly stale picker.
type remoteShellCacheEntry struct {
	info remote.RemoteShellInfo
}

// remoteShellProbeTimeout bounds one shell probe. The probe is a handful of
// `[ -x ]` tests plus an /etc/shells read, so anything near this is a dead or
// hung ssh, not a slow remote.
const remoteShellProbeTimeout = 15 * time.Second

// remoteShellProbeFn runs remote.ShellProbeCommand on t and returns its
// stdout. A package var so tests can substitute canned probe output instead
// of shelling out to a real ssh. The default is kind-aware (remote.ExecCommand
// routes a WSL target through wsl.exe) and bounded: a hung ssh must not pin
// the HTTP request goroutine, and the output buffers are capped so a runaway
// remote cannot grow the process without limit.
var remoteShellProbeFn = func(ctx context.Context, t remote.Target) (string, error) {
	cmd, err := remote.ExecCommand(t, remote.ShellProbeCommand())
	if err != nil {
		return "", err
	}
	stdout := &remote.LimitedBuffer{Max: remote.MaxExecOutput}
	cmd.Stdout = stdout
	cmd.Stderr = &remote.LimitedBuffer{Max: remote.MaxExecOutput}
	if err := runBounded(ctx, t, cmd, remoteShellProbeTimeout, remoteExecForeground); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

// remoteShellCacheKey identifies a probe target. Target.String() drops the SSH
// port, and two registered targets on one host that differ only by port are
// different machines (or containers) with different shells, so the port is
// part of the key.
func remoteShellCacheKey(t remote.Target) string {
	if t.Port > 0 {
		return t.String() + ":" + strconv.Itoa(t.Port)
	}
	return t.String()
}

// remoteShellInfo probes (or returns the cached probe for) the shells a remote
// target can actually run. The probe runs outside h.mu because it blocks on
// ssh; the cache has its own mutex for that reason.
//
// A probe failure (including the bound firing) is not an error: the result
// degrades to /bin/sh, is cached like any other answer, and callers render it
// as "the remote reported no shells".
func (h *Handler) remoteShellInfo(ctx context.Context, rw remoteWork) remote.RemoteShellInfo {
	key := remoteShellCacheKey(rw.Target)

	h.remoteShellCacheMu.Lock()
	if h.remoteShellCache != nil {
		if entry, ok := h.remoteShellCache[key]; ok {
			h.remoteShellCacheMu.Unlock()
			return entry.info
		}
	}
	h.remoteShellCacheMu.Unlock()

	// Probe without holding the lock: two concurrent first-requests for the
	// same host may both ssh, which is harmless (idempotent, read-only) and
	// strictly better than serializing every other host behind one slow probe.
	info := remote.RemoteShellInfo{Default: "/bin/sh"}
	if out, err := remoteShellProbeFn(ctx, rw.Target); err != nil {
		log.Printf("[remote] shell probe failed for %s; using /bin/sh: %v", key, err)
	} else {
		info = remote.ParseShellProbe(out)
	}

	h.remoteShellCacheMu.Lock()
	if h.remoteShellCache == nil {
		h.remoteShellCache = map[string]remoteShellCacheEntry{}
	}
	h.remoteShellCache[key] = remoteShellCacheEntry{info: info}
	h.remoteShellCacheMu.Unlock()
	return info
}

// runBounded runs cmd with a bounded lifetime: a hung network filesystem or
// dead ssh must not pin the request goroutine forever. The command is
// rebuilt through CommandContext when possible — but callers hand us an
// already-built *exec.Cmd, so the bound is enforced with a watcher goroutine
// that kills the process when the deadline fires (no cmd.Cancel mutation,
// which os/exec only honors on CommandContext-created commands).
//
// At most remoteExecSlotsPerHost commands run against one target at a time
// (see acquireRemoteExecSlot); waiting for a slot counts toward timeout, so the
// caller's bound still holds. kind selects the foreground/long-running side of
// the cap, so a pile of long-running shell commands cannot starve the git
// status poll.
func runBounded(ctx context.Context, t remote.Target, cmd *exec.Cmd, timeout time.Duration, kind remoteExecKind) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// bound is the budget this call actually runs under: timeout, or the
	// caller's remaining deadline when that is shorter. It names the bound in
	// the timeout error, so a 5s caller deadline is not reported as 30s.
	bound := timeout
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < bound {
		bound = time.Until(dl).Round(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	release, err := acquireRemoteExecSlot(ctx, t, bound, kind)
	if err != nil {
		return err
	}
	defer release()
	if err := cmd.Start(); err != nil {
		return &remoteTransportError{msg: err.Error()}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			<-done // reap
		}
		if ctx.Err() == context.Canceled && ctx != context.Background() {
			return &remoteTransportError{msg: "remote command cancelled"}
		}
		return &remoteTransportError{msg: fmt.Sprintf("remote command timed out after %s", bound)}
	}
}

// errRemoteIdle is the cancel cause runIdleBounded sets when stdout stays quiet
// for the whole idle bound. It is a distinct cause so the timeout is reported as
// an idle expiry, not as a client cancellation.
var errRemoteIdle = errors.New("remote command idle")

// idleWriter forwards stdout to w and reports every write to onWrite, so the
// idle timer in runIdleBounded restarts on real output.
type idleWriter struct {
	w       io.Writer
	onWrite func()
}

func (iw *idleWriter) Write(p []byte) (int, error) {
	iw.onWrite()
	return iw.w.Write(p)
}

// runIdleBounded is runBounded whose primary bound is silence, not total time.
// The idle timer restarts on every stdout write, so a transfer that keeps
// flowing is never cut short, while a command quiet for idle is cancelled.
// fsDownloadOverallTimeout remains the backstop for the whole run. stdout
// receives the bytes; the caller owns cmd.Stderr.
func runIdleBounded(ctx context.Context, t remote.Target, cmd *exec.Cmd, stdout io.Writer, idle time.Duration) error {
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(idle, func() { cancel(errRemoteIdle) })
	defer timer.Stop()
	cmd.Stdout = &idleWriter{w: stdout, onWrite: func() { timer.Reset(idle) }}
	err := runBounded(runCtx, t, cmd, fsDownloadOverallTimeout, remoteExecForeground)
	if err != nil && context.Cause(runCtx) == errRemoteIdle {
		return &remoteTransportError{msg: fmt.Sprintf("remote command timed out after %s without output", idle)}
	}
	return err
}

// remoteRunIdle is remoteRunRaw bounded by silence (runIdleBounded) instead of
// remoteExecTimeout. Its error mapping is remoteExecError's, so stderr still
// surfaces exactly as it does for remoteRunRaw.
func remoteRunIdle(ctx context.Context, rw remoteWork, command string, idle time.Duration) (string, error) {
	cmd, err := remote.ExecCommand(rw.Target, command)
	if err != nil {
		return "", &remoteTransportError{msg: err.Error()}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runIdleBounded(ctx, rw.Target, cmd, &stdout, idle); err != nil {
		return "", remoteExecError(err, &stdout, &stderr)
	}
	return stdout.String(), nil
}

// remoteExecSlotsPerHost caps concurrent remote commands per target. SSH
// execs share one ControlMaster connection, and sshd's MaxSessions (default
// 10) caps sessions per connection — past it new execs are refused. Many
// projects on one host polling git at once used to exceed it (and pile up
// 30s-bounded requests); the cap queues the excess instead, leaving
// headroom under 10 for anything else sharing the connection.
const remoteExecSlotsPerHost = 8

// remoteExecLongRunningSlotsPerHost is the sub-cap for LONG-RUNNING work
// (remote shell commands, which a user can leave running for minutes). A share
// of the cap is held back for short-lived foreground work — git, file reads,
// file writes — because starving those is far more damaging. The git_status
// emitter polls every 10s per viewed project, so a pool held entirely by long
// commands makes the whole Git panel for that host go stale while every starved
// poll burns its own 30s bound.
//
// The reserve is a SUB-CAP layered on the same pool, not a second pool: total
// concurrency still cannot exceed remoteExecSlotsPerHost (and so sshd's
// MaxSessions). The reserve only decides who may take the last slots.
//
// 5 long-running + 2 git = 7 slots, leaving at least one whole-pool slot for
// foreground file edits even when both sub-caps are full.
const remoteExecLongRunningSlotsPerHost = 5

// remoteExecGitSlotsPerHost caps concurrent git operations per connection.
// Git status/diff/log on a slow remote repo can hold a foreground slot for up
// to remoteExecTimeout each; without this sub-cap, N slow git operations can
// fill all 8 slots and block file reads and writes. Capping git at 2 leaves
// room for file edits even when every git slot is busy. Git competes for these
// 2 slots plus a whole-pool slot; file reads and writes are plain foreground
// and can use any free slot.
const remoteExecGitSlotsPerHost = 2

// remoteExecKind selects which side of the cap a command competes for.
type remoteExecKind int

const (
	// remoteExecForeground is short-lived work the user is waiting on right now
	// (file reads, file writes, the shell probe). May use every slot.
	remoteExecForeground remoteExecKind = iota
	// remoteExecLongRunning is a command that may legitimately occupy its slot
	// for minutes, and is capped at remoteExecLongRunningSlotsPerHost.
	remoteExecLongRunning
	// remoteExecGit is git work (status, diff, log, mutations). Capped at
	// remoteExecGitSlotsPerHost so slow git on a remote repo cannot fill every
	// slot and starve file edits.
	remoteExecGit
)

var (
	remoteExecSlotsMu sync.Mutex
	// remoteExecSlots holds one entry per CONNECTION, keyed by remoteSlotKey.
	// Each entry carries both the overall cap and the long-running sub-cap.
	remoteExecSlots = map[string]*remoteSlotPools{}
)

// remoteSlotPools is one connection's capacity.
type remoteSlotPools struct {
	// all admits any kind, up to remoteExecSlotsPerHost.
	all chan struct{}
	// long counts long-running holders, up to
	// remoteExecLongRunningSlotsPerHost. It gates admission; the token is held
	// for the command's lifetime so the sub-cap is a true occupancy limit.
	long chan struct{}
	// git counts git-operation holders, up to remoteExecGitSlotsPerHost. It
	// gates admission; the token is held for the command's lifetime so slow git
	// on a remote repo cannot fill every slot and starve file edits.
	git chan struct{}
}

// remoteSlotKey is the per-connection identity for the exec slot pools: user,
// host AND port. Target.String() alone is NOT a safe key — it drops the SSH
// port and is identical for two users, so one pool covered several independent
// connections (each with its own sshd MaxSessions budget) and let unrelated
// projects throttle one another.
//
// It delegates to remoteConnectionKey so the exec pool and the host registry
// cannot drift apart: they are two caches of the same thing (a live connection)
// and a disagreement between their keys is exactly the bug class this
// indirection exists to prevent.
func remoteSlotKey(t remote.Target) string {
	return remoteConnectionKey(t.String(), t.Port)
}

// acquireRemoteExecSlot blocks until t has a free exec slot for kind, or ctx
// ends. The returned release must be called exactly once.
//
// Admission is an all-or-nothing pair: a long-running command must take its
// `long` token AND an `all` token, and it takes `long` FIRST and
// non-blockingly. Taking `long` first is what actually enforces the reserve —
// a long command that cannot get a sub-cap slot is refused rather than queued
// behind foreground work, because queueing would let N long commands reclaim
// the whole pool the moment foreground work drained.
func acquireRemoteExecSlot(ctx context.Context, t remote.Target, timeout time.Duration, kind remoteExecKind) (func(), error) {
	key := remoteSlotKey(t)
	remoteExecSlotsMu.Lock()
	pools, ok := remoteExecSlots[key]
	if !ok {
		pools = &remoteSlotPools{
			all:  make(chan struct{}, remoteExecSlotsPerHost),
			long: make(chan struct{}, remoteExecLongRunningSlotsPerHost),
			git:  make(chan struct{}, remoteExecGitSlotsPerHost),
		}
		remoteExecSlots[key] = pools
	}
	remoteExecSlotsMu.Unlock()

	if kind == remoteExecLongRunning {
		select {
		case pools.long <- struct{}{}:
		default:
			// Sub-cap full: a foreground slot is reserved for git status. This
			// is a normal, expected outcome, not a transport fault.
			return nil, fmt.Errorf("remote command refused: %s already has %d long-running commands (cap %d); retry when one finishes",
				key, remoteExecLongRunningSlotsPerHost, remoteExecLongRunningSlotsPerHost)
		}
		// Now take a whole-pool slot, waiting if needed. If we give up, the
		// sub-cap token must be handed back.
		select {
		case pools.all <- struct{}{}:
			return func() {
				<-pools.all
				<-pools.long
			}, nil
		case <-ctx.Done():
			<-pools.long
			return nil, remoteSlotWaitErr(ctx, key, timeout)
		}
	}

	if kind == remoteExecGit {
		// Git work queues for its own sub-cap slot instead of failing
		// immediately, then takes a whole-pool slot. This keeps slow git from
		// filling all 8 slots while still letting a burst of git share the 2
		// git slots. Release both on the way out.
		select {
		case pools.git <- struct{}{}:
		case <-ctx.Done():
			return nil, remoteSlotWaitErr(ctx, key, timeout)
		}
		select {
		case pools.all <- struct{}{}:
			return func() {
				<-pools.all
				<-pools.git
			}, nil
		case <-ctx.Done():
			<-pools.git
			return nil, remoteSlotWaitErr(ctx, key, timeout)
		}
	}

	select {
	case pools.all <- struct{}{}:
		return func() { <-pools.all }, nil
	case <-ctx.Done():
		return nil, remoteSlotWaitErr(ctx, key, timeout)
	}
}

// remoteSlotWaitErr explains that the caller ran out of time waiting for
// capacity, naming the connection so a timeout is attributable.
func remoteSlotWaitErr(ctx context.Context, key string, timeout time.Duration) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return &remoteTransportError{msg: "remote command cancelled while waiting for a free " + key + " exec slot"}
	}
	return &remoteTransportError{msg: fmt.Sprintf("remote command timed out after %s waiting for a free %s exec slot", timeout, key)}
}

// remoteGitStatusTTL is how long a cached remote git status map is trusted.
// A stale map is returned immediately with badges that may be a few seconds
// behind; a background refresh updates it.
const remoteGitStatusTTL = 10 * time.Second

// remoteGitStatusCacheEntry is one cached git status map for one repo on one
// connection. refreshing marks an in-flight run so concurrent callers don't
// each start their own slow git status and consume an exec slot.
type remoteGitStatusCacheEntry struct {
	status     map[string]string
	updated    time.Time
	refreshing bool
}

// remoteGitStatusCache caches git status maps per connection+repo so that
// concurrent file-tree requests share one slow git status run instead of each
// starting its own and consuming an exec slot.
var (
	remoteGitStatusCacheMu sync.Mutex
	remoteGitStatusCache   = map[string]*remoteGitStatusCacheEntry{}

	// runRemoteGitStatusMu guards runRemoteGitStatusFn, which is only
	// overridden in tests. All callers read it via runRemoteGitStatusLocked.
	runRemoteGitStatusMu sync.Mutex
	// runRemoteGitStatusFn is the seam used to run git status on the remote.
	// It defaults to runRemoteGitStatus but can be overridden in tests to
	// simulate slow or failing git without ssh.
	runRemoteGitStatusFn = runRemoteGitStatus
)

// runRemoteGitStatusLocked returns the current git status function, safe for
// concurrent use by tests that swap the seam.
func runRemoteGitStatusLocked() func(context.Context, remoteWork) (map[string]string, error) {
	runRemoteGitStatusMu.Lock()
	defer runRemoteGitStatusMu.Unlock()
	return runRemoteGitStatusFn
}

// remoteGitStatusCacheKey identifies one repo on one connection.
func remoteGitStatusCacheKey(rw remoteWork) string {
	return remoteSlotKey(rw.Target) + ":" + rw.Path
}

// runRemoteGitStatus runs one `git status --short` on the remote and returns
// the parsed badge map. An empty repo (no changes) returns an empty map, not
// an error, so clean repos are cached too and never re-run git status.
// Used both by the foreground path and the background refresher.
func runRemoteGitStatus(ctx context.Context, rw remoteWork) (map[string]string, error) {
	out, err := remoteRunGit(ctx, rw, remoteGitCommand(rw.Path,
		"-c", "core.quotepath=false", "status", "--short"))
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		code := strings.TrimSpace(line[:2])
		p := strings.TrimSpace(line[3:])
		if idx := strings.LastIndex(p, " -> "); idx >= 0 {
			p = p[idx+4:]
		}
		badge := "M"
		if strings.Contains(code, "?") {
			badge = "?"
		} else if strings.Contains(code, "A") {
			badge = "A"
		} else if strings.Contains(code, "D") {
			badge = "D"
		} else if strings.Contains(code, "R") {
			badge = "R"
		}
		m[p] = badge
	}
	return m, nil
}

// remoteGitStatusMap returns the git status badge map for rw, using a
// per-connection+repo cache. A fresh cache entry is returned immediately. A
// stale entry is returned immediately and refreshed in the background. A cache
// miss blocks on one git status run; concurrent callers while that run is in
// flight get the stale/empty result and wait for the next tick. This prevents
// N slow git status calls from filling every exec slot and blocking file edits.
func remoteGitStatusMap(ctx context.Context, rw remoteWork) (map[string]string, error) {
	key := remoteGitStatusCacheKey(rw)

	remoteGitStatusCacheMu.Lock()
	entry, ok := remoteGitStatusCache[key]
	if ok && time.Since(entry.updated) < remoteGitStatusTTL {
		status := entry.status
		remoteGitStatusCacheMu.Unlock()
		return status, nil
	}

	// Stale entry with a refresh in flight: return its stale status, no new run.
	if ok && entry.refreshing {
		status := entry.status
		remoteGitStatusCacheMu.Unlock()
		return status, nil
	}

	// Stale entry, no refresh running: return stale immediately and refresh
	// in the background so the next request gets fresh badges.
	if ok && entry.status != nil {
		status := entry.status
		entry.refreshing = true
		remoteGitStatusCacheMu.Unlock()
		crashguard.Go(func() { refreshRemoteGitStatus(key, rw, entry) })
		return status, nil
	}

	// Cache miss (no entry or nil status): block on one git status run.
	entry = &remoteGitStatusCacheEntry{refreshing: true}
	remoteGitStatusCache[key] = entry
	remoteGitStatusCacheMu.Unlock()

	status, err := runRemoteGitStatusLocked()(ctx, rw)

	remoteGitStatusCacheMu.Lock()
	// Only replace our own entry: if another caller cleared the cache and
	// started a newer run while we were blocked, leave that entry alone.
	cur := remoteGitStatusCache[key]
	if cur == entry {
		delete(remoteGitStatusCache, key)
		if err == nil && status != nil {
			remoteGitStatusCache[key] = &remoteGitStatusCacheEntry{
				status:  status,
				updated: time.Now(),
			}
		}
	}
	remoteGitStatusCacheMu.Unlock()

	return status, err
}

// refreshRemoteGitStatus refreshes a stale cache entry in the background, so
// the next file-tree request gets fresh badges without blocking. entry is the
// exact cache entry this run owns; it writes its result only if that entry is
// still the current one for key, so an old refresh can never clobber a newer
// entry created after a cache clear.
func refreshRemoteGitStatus(key string, rw remoteWork, entry *remoteGitStatusCacheEntry) {
	defer func() {
		remoteGitStatusCacheMu.Lock()
		if cur := remoteGitStatusCache[key]; cur == entry {
			cur.refreshing = false
		}
		remoteGitStatusCacheMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), remoteExecTimeout)
	defer cancel()

	status, err := runRemoteGitStatusLocked()(ctx, rw)
	if err != nil {
		log.Printf("[remote] git status refresh failed for %s: %v", key, err)
	}

	remoteGitStatusCacheMu.Lock()
	if cur := remoteGitStatusCache[key]; cur == entry && err == nil && status != nil {
		remoteGitStatusCache[key] = &remoteGitStatusCacheEntry{
			status:  status,
			updated: time.Now(),
		}
	}
	remoteGitStatusCacheMu.Unlock()
}

// clearRemoteGitStatusCache evicts the cached git status for one repo on one
// connection. Called after git mutations (stage, commit, discard, write) so
// badges refresh on the next file-tree request instead of staying stale up to
// remoteGitStatusTTL.
func clearRemoteGitStatusCache(target remote.Target, path string) {
	key := remoteSlotKey(target) + ":" + path
	remoteGitStatusCacheMu.Lock()
	delete(remoteGitStatusCache, key)
	remoteGitStatusCacheMu.Unlock()
}

// remoteExecTimeout bounds every remote exec. Git status/diff on a modest
// repo is well under this; fetch/pull/push get their own longer bound via
// remoteRunNetwork.
const remoteExecTimeout = 30 * time.Second

// remoteRunNetwork executes a git network command (fetch/pull/push/reset)
// on the remote target with a longer bound than plain execs. The remote
// shell runs the command with the same non-interactive defenses as the
// local runGitNetwork path (GIT_TERMINAL_PROMPT=0, GIT_EDITOR=true, ...):
// a divergent git pull that needs a merge message and a missing
// credential must fail fast instead of hanging on an invisible prompt on
// the remote side with no tty (bounded by remoteNetworkTimeout only as a
// backstop). BatchMode ssh still guards the ssh layer itself.
func remoteRunNetwork(ctx context.Context, rw remoteWork, command string) error {
	command = "GIT_TERMINAL_PROMPT=0 GIT_EDITOR=true GIT_SEQUENCE_EDITOR=true GIT_MERGE_AUTOEDIT=no " + command
	cmd, err := remote.ExecCommand(rw.Target, command)
	if err != nil {
		return &remoteTransportError{msg: err.Error()}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := runBounded(ctx, rw.Target, cmd, remoteNetworkTimeout, remoteExecLongRunning); err != nil {
		if isRemoteTransportError(err) {
			return err
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// remoteNetworkTimeout bounds fetch/pull/push/reset (which may transfer).
const remoteNetworkTimeout = 120 * time.Second

// remoteGitCommand builds "cd <dir> && GIT_OPTIONAL_LOCKS=0 git <args...>" with
// dir shell-quoted (the remote shell interprets it). Args are NOT quoted:
// callers pass repo-relative pathspecs already validated to contain no shell
// metachars (see remotePathSpec), or fixed literals.
//
// Any FREE-FORM argument (a commit/stash message, a ref) is neither: it must
// be wrapped with remote.ShellQuote by the caller before being passed here,
// or the remote shell word-splits it and git mis-parses the tail (e.g. a
// multi-word commit message becomes trailing pathspecs).
//
// The env prefix is the same opt-out the local helpers apply (gitexec.Env):
// without it ocode's remote status/diff probes refresh the index on the host
// and take its .git/index.lock as a side effect, contending with the user's own
// git on that machine. A leading VAR=value is POSIX sh syntax and both remote
// shells (ssh → POSIX sh, WSL → sh) accept it; mandatory locks are unaffected.
func remoteGitCommand(dir string, args ...string) string {
	return remoteGitCommandEnv(dir, nil, args...)
}

// remoteGitCommandEnv is remoteGitCommand with extra VAR=value assignments
// placed immediately before `git`. The remote shell applies a leading
// assignment only to the command that follows it, so these must sit after
// `cd <dir> &&` and after GIT_OPTIONAL_LOCKS=0, never before `cd`.
func remoteGitCommandEnv(dir string, env []string, args ...string) string {
	parts := make([]string, 0, len(args)+len(env)+5)
	parts = append(parts, "cd", shellQuotePathPOSIX(dir), "&&", "GIT_OPTIONAL_LOCKS=0")
	parts = append(parts, env...)
	parts = append(parts, "git")
	parts = append(parts, args...)
	return strings.Join(parts, " ")
}

// remoteGitCommandWithProfile is remoteGitCommand with the bound profile's git
// identity prepended as env assignments. Only name/email are forwarded: the SSH
// key path and Claude config dir are local to this machine and meaningless on
// the remote host. Returns the plain command (no identity) when the project is
// not bound to a profile or the profile sets no identity fields.
func remoteGitCommandWithProfile(h *Handler, rw remoteWork, args ...string) string {
	return remoteGitCommandEnv(rw.Path, remoteGitProfileEnv(h, rw), args...)
}

// remoteGitProfileEnv returns the shell-quoted git identity env assignments for
// the remote project's bound profile, or nil when there is none.
func remoteGitProfileEnv(h *Handler, rw remoteWork) []string {
	var env []string
	if h.projects != nil {
		target := rw.Target.String()
		if target != "" {
			if proj, ok := h.remoteProjectEntry(target, rw.Path); ok && proj.Profile != "" {
				if delta, ok := config.GetProfile(proj.Profile); ok {
					if delta.GitName != "" {
						env = append(env, "GIT_AUTHOR_NAME="+shellQuoteRemote(delta.GitName),
							"GIT_COMMITTER_NAME="+shellQuoteRemote(delta.GitName))
					}
					if delta.GitEmail != "" {
						env = append(env, "GIT_AUTHOR_EMAIL="+shellQuoteRemote(delta.GitEmail),
							"GIT_COMMITTER_EMAIL="+shellQuoteRemote(delta.GitEmail))
					}
				}
			}
		}
	}
	return env
}

// shellQuoteRemote quotes a value for safe inclusion in a remote shell VAR=value
// assignment. Values are single-quoted; inner single quotes are escaped.
func shellQuoteRemote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellQuotePathPOSIX quotes a path for use in a remote shell command. The
// remote for an SSH project is a POSIX shell; for WSL it is sh inside the
// distro — same quoting rules.
func shellQuotePathPOSIX(p string) string {
	return remote.ShellQuotePath(p)
}

// remoteSpecCore holds the checks every remote path validator shares: the
// path must be non-empty, repo-relative and free of control characters.
// Absolute paths are refused because the frontend sends tree-anchored
// relative paths.
func remoteSpecCore(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return fmt.Errorf("remote pathspecs must be repo-relative")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("path contains control characters")
		}
	}
	return nil
}

// remoteGitSpec validates a repo-relative git pathspec for a remote command.
// Unlike remoteSpecCore it also refuses what quoting cannot neutralize: git
// glob syntax (* ? [ would match other files), a leading ":" (pathspec magic
// such as ":!x"), and a Windows drive prefix ("C:").
func remoteGitSpec(p string) (string, error) {
	if err := remoteSpecCore(p); err != nil {
		return "", err
	}
	if p[0] == ':' {
		return "", fmt.Errorf("pathspec magic is not allowed: %q", p)
	}
	if len(p) >= 2 && p[1] == ':' && (p[0]|0x20) >= 'a' && (p[0]|0x20) <= 'z' {
		return "", fmt.Errorf("drive-letter paths are not allowed: %q", p)
	}
	if strings.ContainsAny(p, "*?[") {
		return "", fmt.Errorf("glob characters are not allowed in a pathspec: %q", p)
	}
	return p, nil
}

// remoteAbsJoin resolves a possibly-remote-project-relative path against the
// remote project root. Relative paths from the frontend become
// "<root>/<rel>"; a path already anchored at the remote root passes through
// unchanged (callers still bound the result to the root with
// remoteReadRelCheck/remoteRelCheck).
//
// "Already anchored" cannot be a leading-"/" test: a remote project root may
// be "~"-relative ("~/www/app"), and the file tree sends root-joined paths
// (treePathForRequest), not only root-relative ones. Testing only for "/"
// prefixed those onto the root a SECOND time — "~/www/app/~/www/app/Makefile"
// — so every create/copy/paste destination on a tilde-rooted remote project
// failed with `parent directory of "~/www/app/Makefile" does not exist`.
func remoteAbsJoin(root, p string) string {
	if p == "" {
		return root
	}
	// Compare against a slash-trimmed root so "~/www/app/" still matches a
	// request path spelled "~/www/app/Makefile"; remoteRelCheck trims the same
	// way, so both spellings of the saved root resolve identically.
	rootPrefix := remoteRootPrefix(root)
	if p == rootPrefix || strings.HasPrefix(p, rootPrefix+"/") {
		return p
	}
	if strings.HasPrefix(p, "/") {
		return p
	}
	if rootPrefix == "" {
		return "/" + p
	}
	return rootPrefix + "/" + p
}

// remoteRootPrefix drops trailing slashes from a remote project root. The saved
// path is verbatim, so "~/www/app/" and "~/www/app" must behave the same.
func remoteRootPrefix(root string) string {
	return strings.TrimRight(root, "/")
}

// remoteReadRelCheck is remoteRelCheck without the .git boundary: READ
// endpoints use it so the remote file surface behaves like the local one,
// where resolveEditorFilePath checks only project-root containment and
// reading .git/config is allowed. The .git clause exists for mutations
// ("cannot be modified"); reads have no local equivalent.
func remoteReadRelCheck(root, p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	// Trim trailing slashes so a root saved as "~/www/app/" still contains
	// "~/www/app/x" (and yields "x", not "/x").
	root = remoteRootPrefix(root)
	if !strings.HasPrefix(p, root+"/") {
		if p == root {
			return ".", nil
		}
		return "", fmt.Errorf("path is outside the project root")
	}
	rel := p[len(root)+1:]
	if rel == "" {
		return ".", nil
	}
	if rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "/../") || strings.HasSuffix(rel, "/..") {
		return "", fmt.Errorf("path is outside the project root")
	}
	return rel, nil
}

// remoteRelCheck validates that p stays inside root and returns the
// repo-relative spec (lexical — the remote side has no EvalSymlinks here;
// symlink containment on remote trees is accepted as a documented residual,
// mirroring the file tree's lexical handling of linked folders). It is the
// MUTATION containment check: it additionally refuses any path inside .git.
// Read endpoints must use remoteReadRelCheck instead.
func remoteRelCheck(root, p string) (string, error) {
	rel, err := remoteReadRelCheck(root, p)
	if err != nil {
		return "", err
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git/") || strings.HasSuffix(rel, "/.git") || strings.Contains(rel, "/.git/") {
		return "", fmt.Errorf("path is inside .git and cannot be modified")
	}
	return rel, nil
}

// remoteReadIdleTimeout is remoteReadFile's silence bound. Its total time grows
// with the file, so it is bounded by output, not by remoteExecTimeout: a large
// file on a slow link finishes while bytes flow, and a wedged read fails after
// this long with no output. A var so a test can shorten it.
var remoteReadIdleTimeout = fsDownloadIdleTimeout

// remoteReadFile returns a file's bytes from the remote host. Content
// travels base64-encoded so binary files and any encoding survive the exec
// pipe; the command itself carries only the path. found=false means the
// remote path does not exist (the caller maps that to its own response
// shape, e.g. 404).
func remoteReadFile(ctx context.Context, rw remoteWork, path string) ([]byte, bool, error) {
	const marker = "OCODE_EOF_9f7c_END"
	q := remote.ShellQuotePath(path)
	// Portable form: no GNU-only flags. `base64` wraps at 76 columns on
	// GNU and 76 on busybox; the client strips all newlines before decode.
	// An empty file yields empty output followed by the marker on its own
	// line — handled by the LastIndex split below.
	cmd := "if [ -d " + q + " ]; then echo DIR; exit 0; fi; " +
		"if [ -f " + q + " ]; then base64 < " + q + "; echo " + marker + "; else echo MISSING; exit 0; fi"
	out, err := remoteRunIdle(ctx, rw, cmd, remoteReadIdleTimeout)
	if err != nil {
		return nil, false, err
	}
	trimmed := strings.TrimRight(out, "\n")
	if trimmed == "DIR" {
		return nil, false, fmt.Errorf("path is a directory")
	}
	if trimmed == "MISSING" {
		return nil, false, nil
	}
	idx := strings.LastIndex(trimmed, "\n"+marker)
	if idx < 0 {
		if trimmed == marker {
			return []byte{}, true, nil
		}
		return nil, false, fmt.Errorf("remote read failed: unexpected output")
	}
	b64 := strings.ReplaceAll(trimmed[:idx], "\n", "")
	b64 = strings.ReplaceAll(b64, "\r", "")
	data, decErr := base64Decode(b64)
	if decErr != nil {
		return nil, false, fmt.Errorf("remote read failed: %w", decErr)
	}
	return data, true, nil
}

// base64Decode decodes standard base64 (with padding) from s.
func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(s))
}

// remoteReadFileCapped is remoteReadFile with a server-side size bound: the
// remote stat is checked before the base64 read, so a file over maxBytes
// returns errTooLarge (carrying the actual size) without streaming the
// payload — the raw-preview endpoint maps that to its 400, mirroring the
// local os.Stat gate. Non-regular files (dirs, missing) behave exactly
// like remoteReadFile (DIR error / found=false).
var errTooLarge = fmt.Errorf("file exceeds the size limit")

// errRemoteIsDir means the remote path is a directory, which no byte-reading
// endpoint can serve.
var errRemoteIsDir = fmt.Errorf("path is a directory")

// remoteFileSize stats a remote regular file's byte count. found=false means
// the path is missing or not a regular file; a directory is errRemoteIsDir.
func remoteFileSize(ctx context.Context, rw remoteWork, path string) (int64, bool, error) {
	q := remote.ShellQuotePath(path)
	// Portable stat: `wc -c` prints "<bytes> <path>" on GNU and busybox;
	// dirs/missing are filtered first so the count parse only sees files.
	// Quoting: path travels only as a quoted shell word, never interpolated.
	sizeOut, serr := remoteRun(ctx, rw, "if [ -d "+q+" ]; then echo DIR; exit 0; fi; "+
		"if [ ! -f "+q+" ]; then echo MISSING; exit 0; fi; "+
		"wc -c < "+q)
	if serr != nil {
		return 0, false, serr
	}
	trimmed := strings.TrimSpace(sizeOut)
	if trimmed == "DIR" {
		return 0, false, errRemoteIsDir
	}
	if trimmed == "MISSING" {
		return 0, false, nil
	}
	var size int64
	if _, perr := fmt.Sscanf(trimmed, "%d", &size); perr != nil || size < 0 {
		return 0, false, fmt.Errorf("remote read failed: unexpected size output")
	}
	return size, true, nil
}

func remoteReadFileCapped(ctx context.Context, rw remoteWork, path string, maxBytes int64) ([]byte, bool, error) {
	size, found, err := remoteFileSize(ctx, rw, path)
	if err != nil || !found {
		return nil, false, err
	}
	if size > maxBytes {
		return nil, false, fmt.Errorf("%w: %d bytes exceeds %d-byte limit", errTooLarge, size, maxBytes)
	}
	return remoteReadFile(ctx, rw, path)
}

// remoteWriteFile writes content to a remote path through stdin (never
// interpolated into argv). The command is a fixed shell script; the only
// variable input is the path (quoted) — the payload travels on stdin.
func remoteWriteFile(ctx context.Context, rw remoteWork, path string, data []byte) error {
	return remoteWriteStdin(ctx, rw, "cat > "+remote.ShellQuotePath(path), data)
}

// remoteWriteStdin runs a fixed shell script on the remote host with data
// on its stdin. The script is built by the caller; only quoted paths and
// numbers are interpolated into it.
func remoteWriteStdin(ctx context.Context, rw remoteWork, script string, data []byte) error {
	cmd, err := remote.ExecCommand(rw.Target, script)
	if err != nil {
		return err
	}
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runWithContext(ctx, rw.Target, cmd, remoteExecForeground); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	clearRemoteGitStatusCache(rw.Target, rw.Path)
	return nil
}

// remoteMkdirAll creates dir (and parents) on the remote host.
func remoteMkdirAll(ctx context.Context, rw remoteWork, dir string) error {
	_, err := remoteRun(ctx, rw, "mkdir -p -- "+remote.ShellQuotePath(dir))
	return err
}

// remoteExists reports whether path exists (file or dir) on the remote host.
func remoteExists(ctx context.Context, rw remoteWork, path string) bool {
	out, err := remoteRun(ctx, rw, "[ -e "+remote.ShellQuotePath(path)+" ] && echo yes || echo no")
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) == "yes"
}

// remoteStatIsDir reports whether path is a directory on the remote host.
func remoteStatIsDir(ctx context.Context, rw remoteWork, path string) bool {
	out, err := remoteRun(ctx, rw, "[ -d "+remote.ShellQuotePath(path)+" ] && echo yes || echo no")
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) == "yes"
}
