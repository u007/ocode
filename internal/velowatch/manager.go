package velowatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/tool"
)

const (
	defaultGracePeriod = 15 * time.Second
	stopGracePeriod    = 15 * time.Second
	stopForcePeriod    = 5 * time.Second
	tailLineLimit      = 64
	// externalLockText is velo's lock-held diagnostic. A tail that contains it
	// means another process owns the store; ocode reports `external` and never
	// duplicates the watcher.
	externalLockText = "held by another velo process"
)

// Options wires a Manager to its host.
type Options struct {
	// ProcSup is the dedicated supervisor the watcher processes are registered
	// with. nil builds one (15 s grace) for a standalone manager.
	ProcSup *tool.ProcessSupervisor
	// Logf receives every captured output line. nil falls back to log.Printf.
	Logf func(format string, args ...any)
}

// Manager owns one watcher run per project root. A run is created the first time
// an enabled project is ensured; the manager never spawns for a disabled one.
type Manager struct {
	sup  *tool.ProcessSupervisor
	logf func(string, ...any)

	mu   sync.Mutex
	runs map[string]*run
}

// run is one project's watcher generation. Its mutex guards every mutable field;
// Manager.mu only guards the map.
//
// gen is bumped under mu by every claimStart and every stop, before any process
// is terminated. A waiter whose gen no longer matches is not the owner of the
// run, so a late exit can never overwrite a newer run's state.
type run struct {
	id   string
	root string

	mu    sync.Mutex
	gen   uint64
	state State
	// initializing stays true until the watcher reports its first snapshot,
	// unless the project already had a store or velo config at launch.
	initializing bool
	pid          int
	binary       string
	version      string
	message      string
	cmd          *exec.Cmd
	tail         *tailWriter
	done         chan struct{}
	killedPID    int
}

// NewManager builds a manager. The caller owns shutdown through Shutdown.
func NewManager(opts Options) *Manager {
	sup := opts.ProcSup
	if sup == nil {
		sup = tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: defaultGracePeriod})
	}
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	return &Manager{sup: sup, logf: logf, runs: map[string]*run{}}
}

// Ensure starts root's watcher when the project is enabled and no watcher is
// already starting, running or externally owned. It is a no-op for a disabled
// project. A stopped or errored run is retried. Ensure is synchronous, so a boot
// caller sees the start error, but r.mu is never held during the slow work.
func (m *Manager) Ensure(root string) error {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	clean := config.CanonicalVeloRoot(root)
	entry := config.VeloProjectFor(clean)
	if !entry.Enabled {
		return nil
	}

	r := m.runFor(clean)
	gen, ok := m.claimStart(r)
	if !ok {
		return nil
	}
	return m.runStart(r, gen, entry)
}

// SetEnabled persists root's entry (under config's own lock and re-read) and
// then starts or stops the watcher to match. An enable returns as soon as the
// start is claimed: the resolve and spawn run in the background, and a start
// failure surfaces only through Status (state error and message). A disable
// stops the watcher and waits for it to exit, bounded by ctx.
func (m *Manager) SetEnabled(ctx context.Context, root string, entry config.VeloProject) error {
	clean := config.CanonicalVeloRoot(root)
	if clean == "" {
		return fmt.Errorf("velo: empty project root")
	}
	if err := config.SetVeloProject(clean, entry); err != nil {
		return err
	}
	if !entry.Enabled {
		return m.stop(ctx, clean)
	}
	saved := config.VeloProjectFor(clean)
	r := m.runFor(clean)
	gen, ok := m.claimStart(r)
	if !ok {
		return nil
	}
	crashguard.Go(func() {
		if err := m.runStart(r, gen, saved); err != nil {
			m.logf("velo: start watcher for %s: %v", clean, err)
		}
	})
	return nil
}

// Shutdown stops every watcher this manager started and then shuts the
// supervisor down as a backstop. Every stop wait is bounded by ctx.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	roots := make([]string, 0, len(m.runs))
	for root := range m.runs {
		roots = append(roots, root)
	}
	m.mu.Unlock()

	var errs []error
	for _, root := range roots {
		if err := m.stop(ctx, root); err != nil {
			errs = append(errs, err)
		}
	}
	if err := m.sup.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// claimStart moves r to starting under r.mu and bumps its generation. It returns
// the new generation, or ok false when a start, running or external watcher
// already holds the run. Starting implies r.cmd == nil.
func (m *Manager) claimStart(r *run) (gen uint64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch r.state {
	case StateStarting, StateRunning, StateExternal:
		return 0, false
	}
	r.gen++
	r.state = StateStarting
	r.message = ""
	return r.gen, true
}

// runStart resolves the binary, ensures the gitignore entry and spawns the
// watcher for generation gen. r.mu is held only for the short reads and writes
// around the slow work. A stop, or a newer claim, makes the attempt stale: it
// skips the spawn, or it terminates the process it already spawned.
func (m *Manager) runStart(r *run, gen uint64, entry config.VeloProject) error {
	binary, version, err := ResolveBinary(r.root, entry)
	if err != nil {
		r.failIfCurrent(gen, err)
		return err
	}
	r.mu.Lock()
	if r.gen != gen {
		r.mu.Unlock()
		return nil
	}
	r.binary = binary
	r.version = version
	r.initializing = !hasSnapshotStore(r.root)
	r.mu.Unlock()

	// `not a git repo` and `store outside root` are normal, non-fatal helper
	// answers; a watcher still runs there.
	if err := EnsureGitignore(context.Background(), binary, r.root); err != nil {
		m.logf("velo: %v", err)
	}

	r.mu.Lock()
	stale := r.gen != gen
	r.mu.Unlock()
	if stale {
		return nil
	}

	cmd := exec.CommandContext(context.Background(), binary, "watch", "--root", r.root)
	tail := newTailWriter(tailLineLimit, m.logf)
	cmd.Stdout = tail
	cmd.Stderr = tail
	reg := tool.ProcessRegistration{
		ID:              r.id,
		Name:            "velo watch",
		Command:         binary + " watch --root " + r.root,
		Kind:            tool.ProcessKindVelo,
		ReplaceTerminal: true,
	}
	if _, err := tool.StartSupervised(m.sup, cmd, reg); err != nil {
		r.failIfCurrent(gen, err)
		return err
	}

	pid := cmd.Process.Pid
	done := make(chan struct{})
	r.mu.Lock()
	if r.gen != gen {
		r.killedPID = pid
		r.mu.Unlock()
		crashguard.Go(func() { m.wait(r, cmd, done, pid, gen) })
		terminateAndWait(context.Background(), cmd, done)
		return nil
	}
	r.cmd = cmd
	r.tail = tail
	r.pid = pid
	r.state = StateRunning
	r.done = done
	r.mu.Unlock()
	crashguard.Go(func() { m.wait(r, cmd, done, pid, gen) })
	return nil
}

// failIfCurrent records a start failure for generation gen. A failure from a
// superseded attempt is dropped, so it cannot overwrite a newer run's state.
func (r *run) failIfCurrent(gen uint64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gen != gen {
		return
	}
	r.state = StateError
	r.message = err.Error()
	r.pid = 0
	r.cmd = nil
}

// wait owns cmd.Wait for generation gen. Only the current owner (same gen and
// r.cmd == cmd) writes the run's state: a store-lock exit is `external`, and
// anything else is `error` with the last tail line. A non-owner touches no run
// field and only closes its own done. The supervisor record is marked killed
// when stop or a stale start terminated this pid, and exited otherwise.
func (m *Manager) wait(r *run, cmd *exec.Cmd, done chan struct{}, pid int, gen uint64) {
	code := 0
	if err := cmd.Wait(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}

	r.mu.Lock()
	owner := r.gen == gen && r.cmd == cmd
	killed := r.killedPID == pid
	if owner {
		tail := ""
		if r.tail != nil {
			tail = r.tail.text()
		}
		r.cmd = nil
		r.pid = 0
		if strings.Contains(tail, externalLockText) {
			r.state = StateExternal
			r.message = lastNonEmptyLine(tail)
		} else {
			r.state = StateError
			r.message = lastNonEmptyLine(tail)
			if r.message == "" {
				r.message = fmt.Sprintf("velo watch exited with status %d", code)
			}
		}
	}
	close(done)
	r.mu.Unlock()

	if killed {
		m.sup.MarkKilledPID(r.id, pid, code)
	} else {
		m.sup.MarkExitedPID(r.id, pid, code)
	}
}

// stop records `disabled` at once, then terminates root's watcher if this
// manager started a live one and waits for it to exit, bounded by ctx. The
// generation is bumped before any terminate, so the exit that stop causes is
// seen by its waiter as a non-owner. Reporting disabled first lets an enable
// issued during the wait start a fresh run instead of being a silent no-op.
// Another process's watcher is never signalled.
func (m *Manager) stop(ctx context.Context, root string) error {
	r := m.lookup(config.CanonicalVeloRoot(root))
	if r == nil {
		return nil
	}
	r.mu.Lock()
	cmd := r.cmd
	done := r.done
	r.gen++
	r.state = StateDisabled
	r.message = ""
	// Drop the resolved binary/version so Status stops reporting a stale path
	// after a disable; the configured override still comes from config.
	r.binary = ""
	r.version = ""
	r.initializing = false
	r.pid = 0
	r.cmd = nil
	live := cmd != nil && cmd.Process != nil
	if live {
		r.killedPID = cmd.Process.Pid
	}
	r.mu.Unlock()

	if live {
		terminateAndWait(ctx, cmd, done)
	}
	return nil
}

// terminateAndWait asks cmd's process group to exit and waits up to
// stopGracePeriod for done. If that wait ends without done closing, it
// force-kills the group and waits up to stopForcePeriod. Both waits end early
// when ctx ends.
func terminateAndWait(ctx context.Context, cmd *exec.Cmd, done chan struct{}) {
	_ = tool.TerminateProcess(cmd.Process, true)
	if !waitClosed(done, stopGracePeriod, ctx) {
		_ = tool.ForceKillProcess(cmd.Process, true)
		waitClosed(done, stopForcePeriod, ctx)
	}
}

// runFor returns root's run, creating it on first use.
func (m *Manager) runFor(root string) *run {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.runs[root]; r != nil {
		return r
	}
	r := &run{id: watcherID(root), root: root, state: StateDisabled}
	m.runs[root] = r
	return r
}

// lookup returns root's run without creating one.
func (m *Manager) lookup(root string) *run {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[root]
}

// watcherID is the stable supervisor id for a project root.
func watcherID(root string) string {
	sum := sha256.Sum256([]byte(config.CanonicalVeloRoot(root)))
	return "velo-" + hex.EncodeToString(sum[:])[:12]
}

// waitClosed waits up to d for done to close, returning early when ctx ends.
func waitClosed(done chan struct{}, d time.Duration, ctx context.Context) bool {
	if done == nil {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// lastNonEmptyLine returns the last non-blank line of s.
func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// tailWriter keeps the last N non-blank output lines, logging each one as it
// arrives. stdout and stderr share one writer, so every method locks.
type tailWriter struct {
	mu      sync.Mutex
	limit   int
	lines   []string
	partial string
	logf    func(string, ...any)
	// snapshot records whether a velo "[time] snapshot …" line has been seen,
	// which marks the watcher's first snapshot (initialisation) as done.
	snapshot bool
}

func newTailWriter(limit int, logf func(string, ...any)) *tailWriter {
	return &tailWriter{limit: limit, logf: logf}
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial += string(p)
	for {
		i := strings.IndexByte(w.partial, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(w.partial[:i], "\r")
		w.partial = w.partial[i+1:]
		w.appendLocked(line)
	}
	return len(p), nil
}

func (w *tailWriter) appendLocked(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	if strings.Contains(line, "] snapshot ") {
		w.snapshot = true
	}
	w.lines = append(w.lines, line)
	if len(w.lines) > w.limit {
		w.lines = w.lines[len(w.lines)-w.limit:]
	}
	if w.logf != nil {
		w.logf("velo: %s", line)
	}
}

// sawSnapshot reports whether a snapshot line has been written by the watcher.
func (w *tailWriter) sawSnapshot() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot
}

// hasSnapshotStore reports whether root already has a velo store snapshot or a
// velo config (a custom store destination makes the default LAST unreadable).
// Either means a launch is not the project's first snapshot.
func hasSnapshotStore(root string) bool {
	if _, err := os.Stat(filepath.Join(root, ".veloconf.conf")); err == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(root, ".velo", "LAST"))
	return err == nil
}

// text returns the retained tail plus any trailing partial line.
func (w *tailWriter) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := append([]string(nil), w.lines...)
	if strings.TrimSpace(w.partial) != "" {
		out = append(out, w.partial)
	}
	return strings.Join(out, "\n")
}
