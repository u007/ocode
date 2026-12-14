package tool

import (
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/hooks"
	"github.com/u007/ocode/internal/profileenv"
	"github.com/u007/ocode/internal/shell/sandbox"
)

type processOutputWriter struct{ p *Process }

func (w processOutputWriter) Write(b []byte) (int, error) {
	w.p.appendOutput(b)
	return len(b), nil
}

var (
	processHooksMu sync.RWMutex
	processHooks   *hooks.Pipeline
)

// SetHookPipeline wires the hook pipeline into the process/tool layer.
// Safe to call concurrently.
func SetHookPipeline(p *hooks.Pipeline) {
	processHooksMu.Lock()
	processHooks = p
	processHooksMu.Unlock()
}

// ProcStatus is the lifecycle state of a background process.
type ProcStatus string

const (
	ProcRunning ProcStatus = "running"
	ProcExited  ProcStatus = "exited"
	ProcKilled  ProcStatus = "killed"
)

// procBufferCap bounds the in-memory per-process stdout+stderr ring. Output past
// it is spooled to disk in full (see appendOutput).
const procBufferCap = 50 * 1024

// procSpoolCap bounds the bytes written to one process's spool file. A var so
// tests can reach the cap without writing 32 MiB.
var procSpoolCap = 32 * 1024 * 1024

// spoolNameReplacer keeps a spool file name a single path element.
var spoolNameReplacer = strings.NewReplacer("/", "_", `\`, "_")

// openSpools holds the base names of spool files whose process is still
// running in this ocode process. Cleanup must never remove one, whatever its age.
var (
	openSpoolsMu sync.Mutex
	openSpools   = map[string]bool{}
)

// KillProcessGroup force-kills the process group rooted at proc, so a grandchild
// that ignores SIGTERM does not outlive its leader. Only call it on a process
// that has not been reaped, so its pid still names the group.
func KillProcessGroup(proc *os.Process) error {
	return killProcessGroup(proc)
}

// SpoolIsOpen reports whether the spool file with this base name belongs to a
// process still running in this ocode process.
func SpoolIsOpen(fileName string) bool {
	openSpoolsMu.Lock()
	defer openSpoolsMu.Unlock()
	return openSpools[fileName]
}

// Process is one background shell process.
type Process struct {
	ID        string
	Command   string
	Status    ProcStatus
	ExitCode  int
	StartedAt time.Time
	EndedAt   time.Time
	// PID is the OS process id, set once cmd.Start() succeeds (0 until
	// then). Written once and never mutated afterward, so — like ID and
	// Command — it's safe to read without holding mu.
	PID int

	// supKey is the key used when reporting this process's lifecycle to the
	// shared ProcessSupervisor. Equals ID for an empty SupervisorIDPrefix and
	// "<prefix>"+ID otherwise. Captured at registration so finalizeManagedProcess
	// can MarkExited/MarkKilled the right record without re-resolving the prefix.
	supKey string

	mu           sync.Mutex
	buf          []byte   // last <=procBufferCap bytes of the logical stream
	dropped      int      // count of bytes dropped off the front
	readCursor   int      // logical offset already returned by readSince
	spool        *os.File // full output once buf overflowed; nil after finish closes it
	spoolPath    string   // kept after the spool closes so the file stays discoverable
	spoolBytes   int      // bytes written to spool, <= procSpoolCap
	spoolFailed  bool     // spooling failed; output is in-memory only
	spoolCapped  bool     // procSpoolCap reached; later output is not saved
	cmd          *exec.Cmd
	notifyOnExit bool
	bgRequestCh  chan struct{}
	bgRequested  bool
}

// SupKey returns the supervisor-scoped key for this process (ID, optionally
// namespaced by the owning registry's SupervisorIDPrefix). Empty when the
// process was created without a registry.
func (p *Process) SupKey() string {
	if p == nil || p.supKey == "" {
		return ""
	}
	return p.supKey
}

// appendOutput appends process output. Past procBufferCap the ring drops its
// oldest bytes, so the spool takes the full stream from the first overflow on.
func (p *Process) appendOutput(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Gate on spoolPath, not spool: finish closes spool but keeps spoolPath, so a
	// late write cannot start a second file for the same process.
	if p.spoolPath == "" && !p.spoolFailed && len(p.buf)+len(b) > procBufferCap {
		// Nothing has been dropped yet, so buf is still the whole stream.
		p.openSpoolLocked(p.buf)
	}
	p.spoolWriteLocked(b)
	p.buf = append(p.buf, b...)
	if len(p.buf) > procBufferCap {
		over := len(p.buf) - procBufferCap
		p.buf = p.buf[over:]
		p.dropped += over
	}
}

// openSpoolLocked creates the spool file and writes pre (the stream so far).
// The file is named proc-<ownerpid>-<unixnano>-<name>.log, where ownerpid is
// this ocode process's pid, so cleanup can keep a spool whose owner is still
// running (see SpoolOwnerPID). Caller holds p.mu.
func (p *Process) openSpoolLocked(pre []byte) {
	dir := toolResultCacheDir()
	name := p.SupKey()
	if name == "" {
		name = p.ID
	}
	path := filepath.Join(dir, fmt.Sprintf("proc-%d-%d-%s.log", os.Getpid(), time.Now().UnixNano(), spoolNameReplacer.Replace(name)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		p.spoolFailLocked(path, err)
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		p.spoolFailLocked(path, err)
		return
	}
	p.spool = f
	p.spoolPath = path
	openSpoolsMu.Lock()
	openSpools[filepath.Base(path)] = true
	openSpoolsMu.Unlock()
	p.spoolWriteLocked(pre)
}

// SpoolOwnerPID parses a spool file's base name (see openSpoolLocked) and
// returns the pid of the ocode process that wrote it. It returns 0, false for
// any name that is not a spool name with a positive owner pid.
func SpoolOwnerPID(fileName string) (int, bool) {
	if !strings.HasPrefix(fileName, "proc-") || !strings.HasSuffix(fileName, ".log") {
		return 0, false
	}
	field, _, _ := strings.Cut(strings.TrimPrefix(fileName, "proc-"), "-")
	pid, err := strconv.Atoi(field)
	// Above MaxInt32 is not a pid. Such a value is an old nanosecond-only stamp,
	// and the int32 cast in spoolOwnerAlive would wrap it.
	if err != nil || pid <= 0 || pid > math.MaxInt32 {
		return 0, false
	}
	return pid, true
}

// spoolWriteLocked writes b to the spool up to procSpoolCap, then one marker
// line. A no-op when no spool is open. Caller holds p.mu.
func (p *Process) spoolWriteLocked(b []byte) {
	if p.spool == nil || p.spoolCapped {
		return
	}
	capped := len(b) > procSpoolCap-p.spoolBytes
	if capped {
		b = b[:procSpoolCap-p.spoolBytes]
	}
	n, err := p.spool.Write(b)
	p.spoolBytes += n
	if err != nil {
		p.spoolFailLocked(p.spoolPath, err)
		return
	}
	if capped {
		p.spoolCapped = true
		if _, err := p.spool.WriteString("\n[…spool capped at 32 MiB; later output not saved]\n"); err != nil {
			p.spoolFailLocked(p.spoolPath, err)
		}
	}
}

// spoolFailLocked abandons spooling. The process keeps running with in-memory
// output only; it is never failed over a spool error. Caller holds p.mu.
func (p *Process) spoolFailLocked(path string, err error) {
	log.Printf("process %s: spooling output to %s failed: %v", p.ID, path, err)
	p.closeSpoolLocked()
	p.spoolFailed = true
	p.spoolPath = ""
}

// closeSpoolLocked closes the spool handle but keeps spoolPath. Caller holds p.mu.
func (p *Process) closeSpoolLocked() {
	if p.spool == nil {
		return
	}
	openSpoolsMu.Lock()
	delete(openSpools, filepath.Base(p.spoolPath))
	openSpoolsMu.Unlock()
	if err := p.spool.Close(); err != nil {
		log.Printf("process %s: closing spool %s failed: %v", p.ID, p.spoolPath, err)
	}
	p.spool = nil
}

// truncationMarkerLocked names n dropped bytes and where their full text lives.
// Caller holds p.mu.
func (p *Process) truncationMarkerLocked(n int) string {
	if p.spoolPath != "" {
		return fmt.Sprintf("[…truncated %d bytes; full output: %s (read it with the read tool, using offset/limit)]\n", n, p.spoolPath)
	}
	return fmt.Sprintf("[…truncated %d bytes; full output unavailable]\n", n)
}

// SpoolPath returns the file holding the full output, or "" when none was written.
func (p *Process) SpoolPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.spoolPath
}

// readSince returns logical-stream bytes not yet returned, advancing the
// cursor. The second return is the current status string.
func (p *Process) readSince() (string, ProcStatus) {
	p.mu.Lock()
	defer p.mu.Unlock()
	logicalEnd := p.dropped + len(p.buf)
	start := p.readCursor
	var prefix string
	if start < p.dropped {
		prefix = p.truncationMarkerLocked(p.dropped - start)
		start = p.dropped
	}
	out := prefix + string(p.buf[start-p.dropped:])
	p.readCursor = logicalEnd
	return out, p.Status
}

// snapshotStatus returns status and exit code under the lock.
func (p *Process) snapshotStatus() (ProcStatus, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Status, p.ExitCode
}

// SnapshotStatus returns the current lifecycle status under the lock. Exported
// for callers (e.g. the discovery local-server spawn) that need to detect an
// immediate start failure without racing on the Status field.
func (p *Process) SnapshotStatus() ProcStatus {
	s, _ := p.snapshotStatus()
	return s
}

func (p *Process) snapshotViewState() (ProcStatus, int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Status, p.ExitCode, !p.EndedAt.IsZero()
}

// ProcessRegistry holds an agent's background processes.
// When a ProcessSupervisor is attached, lifecycle (registration, shutdown)
// delegates to the supervisor while output buffering and incremental reads
// remain local. Without a supervisor the registry is self-contained.
type ProcessRegistry struct {
	mu        sync.Mutex
	sup       *ProcessSupervisor
	supPrefix string
	procs     map[string]*Process
	order     []string
	counter   int
	onDone    func(*Process)
}

// supID returns the ID used when talking to the shared ProcessSupervisor.
// When multiple ProcessRegistry instances (e.g. subagents) share one
// supervisor, supPrefix namespaces their IDs so monotonically-issued
// "proc-N" counters from different registries do not collide in the
// supervisor's records map.
func (r *ProcessRegistry) supID(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.supIDLocked(id)
}

// supIDLocked is the lock-held variant of supID. Caller must hold r.mu.
func (r *ProcessRegistry) supIDLocked(id string) string {
	if r.supPrefix == "" {
		return id
	}
	return r.supPrefix + id
}

func NewProcessRegistry() *ProcessRegistry {
	return &ProcessRegistry{procs: map[string]*Process{}}
}

func (r *ProcessRegistry) nextIDLocked() string {
	r.counter++
	return "proc-" + strconv.Itoa(r.counter)
}

// Counter returns the high-water mark of proc-N IDs issued by this registry.
func (r *ProcessRegistry) Counter() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counter
}

// SeedCounter raises this registry's proc-N counter to at least n, so the next
// issued ID continues past n. Used when a new agent (e.g. after /model switch)
// inherits a still-live session supervisor whose records map already holds the
// previous agent's proc-N IDs — continuing the sequence avoids reusing an index
// and colliding in the supervisor. Never lowers the counter.
func (r *ProcessRegistry) SeedCounter(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > r.counter {
		r.counter = n
	}
}

// SetSupervisor attaches a session-scoped process supervisor. After this call:
//   - StartBackground registers new processes with the supervisor.
//   - KillAll delegates through supervisor.Shutdown.
//   - Snapshot reads from supervisor records.
func (r *ProcessRegistry) SetSupervisor(sup *ProcessSupervisor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sup = sup
}

// SetSupervisorIDPrefix sets a namespace prefix prepended to this registry's
// IDs when registering with the shared ProcessSupervisor. Internal proc IDs
// (those returned to callers / used in wait_tool) are unchanged. Use this when
// multiple registries share one supervisor (e.g. subagents inheriting the
// parent agent's supervisor) so their proc-N counters do not collide.
func (r *ProcessRegistry) SetSupervisorIDPrefix(prefix string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.supPrefix = prefix
}

// Supervisor returns the attached process supervisor (may be nil).
func (r *ProcessRegistry) Supervisor() *ProcessSupervisor {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sup
}

// SetOnDone registers a callback fired (on its own goroutine) when a process
// exits or is killed.
func (r *ProcessRegistry) SetOnDone(fn func(*Process)) {
	r.mu.Lock()
	r.onDone = fn
	r.mu.Unlock()
}

func (r *ProcessRegistry) onDoneCallback() func(*Process) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.onDone
}

// StartBackground launches command detached and returns its Process record.
func (r *ProcessRegistry) StartBackground(command string) *Process {
	p, _ := r.startBackground(command, command, "", "", nil, sandbox.RootSet{}, false)
	return p
}

// StartBackgroundDisplay is StartBackground with the shown Command text
// decoupled from the string actually executed — for callers (e.g. the bash
// tool's run_in_background) that wrap the real command in scaffolding (see
// WrapWithParentMonitor) but want bash_output/kill_shell listings, and the
// supervisor's own record, to show the caller's original text. Set once at
// construction, before p is published to r.procs or the supervisor, so the
// "write-once, safe to read without holding mu" invariant Command shares
// with ID and PID (see the Process struct's PID doc comment) still holds —
// nothing may mutate Command after this point. The background cmd inherits
// the process cwd.
func (r *ProcessRegistry) StartBackgroundDisplay(command, displayCommand string) *Process {
	p, _ := r.startBackground(command, displayCommand, "", "", nil, sandbox.RootSet{}, false)
	return p
}

// StartBackgroundDisplayDir is StartBackgroundDisplay with an explicit
// session workdir: cmd.Dir and the process-hook cwd resolve against dir when
// non-empty (the session project root), falling back to the process cwd for
// non-agent callers. The bash tool passes the session workdir through so
// background commands run in the project even when the process cwd differs
// (desktop/.app launches with cwd "/").
func (r *ProcessRegistry) StartBackgroundDisplayDir(command, displayCommand, dir string) *Process {
	p, _ := r.startBackground(command, displayCommand, dir, "", nil, sandbox.RootSet{}, false)
	return p
}

// StartBackgroundSandbox is the fail-closed background entry used by the bash
// tool: the command is built AND sandbox-wrapped before any registry record
// exists, so a wrap failure (sandbox active, backend unavailable) returns an
// error and leaves no phantom process. dir is the session workdir; w/roots are
// the confinement backend and compiled write boundary; active selects whether
// confinement is required at all.
//
// sessionID is the calling session's id, exported to the command as
// OCODE_SESSION_ID; "" exports nothing.
func (r *ProcessRegistry) StartBackgroundSandbox(command, displayCommand, dir, sessionID string, w sandbox.Wrapper, roots sandbox.RootSet, active bool) (*Process, error) {
	return r.startBackground(command, displayCommand, dir, sessionID, w, roots, active)
}

// startBackground builds the command (and, when active, sandbox-wraps it)
// BEFORE publishing any ProcessRegistry record, so a wrap failure can never
// leave a phantom process. Inactive builds never consult the backend.
func (r *ProcessRegistry) startBackground(command, displayCommand, dir, sessionID string, w sandbox.Wrapper, roots sandbox.RootSet, active bool) (*Process, error) {
	cwd := dir
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	cmd, err := buildBashCmd(nil, command, cwd, w, roots, active)
	if err != nil {
		return nil, err
	}

	// Only now — after a successful build/wrap — create the process record.
	r.mu.Lock()
	id := r.nextIDLocked()
	supKey := r.supIDLocked(id)
	p := &Process{ID: id, supKey: supKey, Command: displayCommand, Status: ProcRunning, StartedAt: time.Now(), notifyOnExit: true}
	r.procs[id] = p
	r.order = append(r.order, id)
	onDone := r.onDone
	sup := r.sup
	r.mu.Unlock()

	processHooksMu.RLock()
	ph := processHooks
	processHooksMu.RUnlock()
	if ph != nil {
		extra := ph.RunShellEnv(cwd)
		if len(extra) > 0 {
			base := os.Environ()
			for k, v := range extra {
				base = append(base, k+"="+v)
			}
			cmd.Env = base
		}
	}
	p.mu.Lock()
	// After the hook block, so it appends to whatever env the hooks set.
	withSessionEnv(cmd, sessionID)
	profileenv.Apply(cmd)
	p.cmd = cmd
	p.mu.Unlock()

	// Single shared cmd.Wait() so the supervisor's defaultWait and the
	// pump-then-finalize goroutine below don't both call Wait concurrently
	// (which races on cmd internal state).
	waitState := newCommandWait()

	supID := supKey
	if sup != nil {
		reg := ProcessRegistration{
			ID:               supID,
			Command:          displayCommand,
			Kind:             ProcessKindBackgroundBash,
			Cmd:              cmd,
			OwnsProcessGroup: runtime.GOOS != "windows",
			StartedAt:        p.StartedAt,
			waitFn:           waitState.Wait,
		}
		if _, err := sup.Register(reg); err != nil {
			p.appendOutput([]byte("failed to start: " + err.Error()))
			finishProcess(p, 1, ProcExited, onDone)
			sup.MarkFailedToStart(supID, err)
			return p, nil
		}
	}

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		p.appendOutput([]byte("failed to start: " + err.Error()))
		finishProcess(p, 1, ProcExited, onDone)
		if sup != nil {
			sup.MarkFailedToStart(supID, err)
		}
		return p, nil
	}
	p.PID = cmd.Process.Pid

	pump := func(rc io.Reader) {
		if _, err := io.Copy(processOutputWriter{p: p}, rc); err != nil {
			log.Printf("process: copy error for %q: %v", p.Command, err)
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); pump(stdout) }()
	go func() { defer wg.Done(); pump(stderr) }()

	go func() { waitState.Store(cmd.Wait()) }()

	go func() {
		wg.Wait()
		err := waitState.Wait()
		code := 0
		status := ProcExited
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = 1
			}
		}
		p.mu.Lock()
		if p.Status == ProcKilled {
			status = ProcKilled
		}
		p.mu.Unlock()
		finishProcess(p, code, status, onDone)
		if sup != nil {
			if status == ProcKilled {
				sup.MarkKilled(supID, code)
			} else {
				sup.MarkExited(supID, code)
			}
		}
	}()
	return p, nil
}

// RegisterForeground adds a running foreground bash command to the registry so
// the UI can promote it to the background mid-execution.
func (r *ProcessRegistry) RegisterForeground(command string, cmd *exec.Cmd, startedAt time.Time, waitFn func() error) (*Process, error) {
	pid := 0
	if cmd != nil && cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	r.mu.Lock()
	id := r.nextIDLocked()
	supKey := r.supIDLocked(id)
	p := &Process{
		ID:          id,
		supKey:      supKey,
		Command:     command,
		Status:      ProcRunning,
		StartedAt:   startedAt,
		PID:         pid,
		cmd:         cmd,
		bgRequestCh: make(chan struct{}),
	}
	r.procs[id] = p
	r.order = append(r.order, id)
	sup := r.sup
	r.mu.Unlock()

	if sup != nil {
		_, err := sup.Register(ProcessRegistration{
			ID:               supKey,
			Command:          command,
			Kind:             ProcessKindBackgroundBash,
			Cmd:              cmd,
			OwnsProcessGroup: runtime.GOOS != "windows",
			StartedAt:        startedAt,
			waitFn:           waitFn,
		})
		if err != nil {
			r.mu.Lock()
			delete(r.procs, id)
			for i, existing := range r.order {
				if existing == id {
					r.order = append(r.order[:i], r.order[i+1:]...)
					break
				}
			}
			r.mu.Unlock()
			return nil, err
		}
	}

	return p, nil
}

// RequestBackgroundLatest promotes the newest running foreground bash command
// into a background job. It returns that process's id and command.
func (r *ProcessRegistry) RequestBackgroundLatest() (string, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.order) - 1; i >= 0; i-- {
		p := r.procs[r.order[i]]
		if p == nil {
			continue
		}
		p.mu.Lock()
		ok := p.Status == ProcRunning && p.bgRequestCh != nil && !p.bgRequested
		if ok {
			p.bgRequested = true
			p.notifyOnExit = true
			close(p.bgRequestCh)
			id, command := p.ID, p.Command
			p.mu.Unlock()
			return id, command, true
		}
		p.mu.Unlock()
	}
	return "", "", false
}

// finishProcess records terminal state on a Process and fires onDone once.
func finishProcess(p *Process, code int, status ProcStatus, onDone func(*Process)) {
	p.mu.Lock()
	if p.Status != ProcRunning && !p.EndedAt.IsZero() {
		p.mu.Unlock()
		return
	}
	if status != ProcKilled {
		p.Status = status
	} else {
		p.Status = ProcKilled
	}
	p.ExitCode = code
	p.EndedAt = time.Now()
	// Every caller drains the output pumps before finishing, so no write can follow.
	p.closeSpoolLocked()
	notifyOnExit := p.notifyOnExit
	p.mu.Unlock()
	if notifyOnExit && onDone != nil {
		go onDone(p)
	}
}

// lookup returns the registered process and its supervisor, or ok=false when id
// is unknown. Callers release the registry lock before doing anything else.
func (r *ProcessRegistry) lookup(id string) (p *Process, sup *ProcessSupervisor, ok bool) {
	r.mu.Lock()
	p, ok = r.procs[id]
	sup = r.sup
	r.mu.Unlock()
	return p, sup, ok
}

// Output returns incremental output, status, and exit code for a process.
func (r *ProcessRegistry) Output(id string) (text string, status ProcStatus, exitCode int, err error) {
	p, sup, ok := r.lookup(id)
	if !ok {
		return "", "", 0, fmt.Errorf("unknown process id %q", id)
	}
	out, _ := p.readSince()
	st, code := r.viewState(p, id, sup)
	return out, st, code, nil
}

// SpoolPath returns the spool file holding process id's full output, or "" when
// the process is unknown or never overflowed its in-memory ring.
func (r *ProcessRegistry) SpoolPath(id string) string {
	r.mu.Lock()
	p, ok := r.procs[id]
	r.mu.Unlock()
	if !ok {
		return ""
	}
	return p.SpoolPath()
}

// Kill terminates a process group. Idempotent.
func (r *ProcessRegistry) Kill(id string) (string, error) {
	p, sup, ok := r.lookup(id)
	if !ok {
		return "", fmt.Errorf("unknown process id %q", id)
	}
	st, code := p.snapshotStatus()
	if st != ProcRunning {
		return fmt.Sprintf("process %s already %s (exit %d)", id, st, code), nil
	}
	p.mu.Lock()
	p.Status = ProcKilled
	cmd := p.cmd
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = killProcessGroup(cmd.Process)
	}
	if sup != nil {
		sup.MarkKilled(p.SupKey(), code)
	}
	return fmt.Sprintf("process %s killed", id), nil
}

// KillAll terminates every running process (lifecycle teardown). When a
// supervisor is attached this delegates through TerminateAll so the session
// can continue registering new processes afterward; callers that need permanent
// shutdown should invoke supervisor.Shutdown directly.
func (r *ProcessRegistry) KillAll() {
	r.mu.Lock()
	sup := r.sup
	r.mu.Unlock()

	if sup != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = sup.TerminateAll(ctx)
		return
	}
	r.mu.Lock()
	ids := append([]string(nil), r.order...)
	r.mu.Unlock()
	for _, id := range ids {
		_, _ = r.Kill(id)
	}
}

// ProcInfo is a read-only snapshot for the TUI.
type ProcInfo struct {
	ID        string
	Command   string
	Status    ProcStatus
	ExitCode  int
	StartedAt time.Time
}

// Snapshot returns all processes in start order.
func (r *ProcessRegistry) Snapshot() []ProcInfo {
	r.mu.Lock()
	sup := r.sup
	ids := append([]string(nil), r.order...)
	procs := make(map[string]*Process, len(r.procs))
	for id, p := range r.procs {
		procs[id] = p
	}
	r.mu.Unlock()

	if sup != nil {
		out := make([]ProcInfo, 0, len(ids))
		for _, id := range ids {
			p := procs[id]
			if p == nil {
				continue
			}
			st, code := r.viewState(p, id, sup)
			out = append(out, ProcInfo{
				ID:        id,
				Command:   p.Command,
				Status:    st,
				ExitCode:  code,
				StartedAt: p.StartedAt,
			})
		}
		return out
	}
	out := make([]ProcInfo, 0, len(ids))
	for _, id := range ids {
		p := procs[id]
		if p == nil {
			continue
		}
		st, code := p.snapshotStatus()
		out = append(out, ProcInfo{ID: id, Command: p.Command, Status: st, ExitCode: code, StartedAt: p.StartedAt})
	}
	return out
}

// RunningCount returns the number of processes still running.
func (r *ProcessRegistry) RunningCount() int {
	n := 0
	for _, pi := range r.Snapshot() {
		if pi.Status == ProcRunning {
			n++
		}
	}
	return n
}

// ProcessStatus returns the supervisor-aware lifecycle status of process id,
// or an error when the registry holds no such process. Unlike reading
// Process.PID directly, this also covers processes an attached supervisor
// has marked exited/killed before the local record finalizes.
func (r *ProcessRegistry) ProcessStatus(id string) (ProcStatus, error) {
	p, sup, ok := r.lookup(id)
	if !ok {
		return "", fmt.Errorf("unknown process id %q", id)
	}
	st, _ := r.viewState(p, id, sup)
	return st, nil
}

// Dump returns the full current buffer without advancing any cursor.
func (r *ProcessRegistry) Dump(id string) (string, ProcStatus, int, error) {
	p, sup, ok := r.lookup(id)
	if !ok {
		return "", "", 0, fmt.Errorf("unknown process id %q", id)
	}
	p.mu.Lock()
	out := ""
	if p.dropped > 0 {
		out = p.truncationMarkerLocked(p.dropped)
	}
	out += string(p.buf)
	p.mu.Unlock()
	st, code := r.viewState(p, id, sup)
	return out, st, code, nil
}

func (r *ProcessRegistry) viewState(p *Process, id string, sup *ProcessSupervisor) (ProcStatus, int) {
	localStatus, localCode, localDone := p.snapshotViewState()
	if localDone {
		return localStatus, localCode
	}
	if sup != nil {
		key := p.SupKey()
		if key == "" {
			key = r.supID(id)
		}
		if rec, ok := sup.Lookup(key); ok {
			return viewStatus(rec.Status), rec.ExitCode
		}
	}
	return localStatus, localCode
}

func viewStatus(status ProcStatus) ProcStatus {
	if status == ProcFailedToStart {
		return ProcExited
	}
	return status
}
