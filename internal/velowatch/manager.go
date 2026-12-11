package velowatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os/exec"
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
type run struct {
	id   string
	root string

	mu       sync.Mutex
	state    State
	pid      int
	binary   string
	version  string
	message  string
	stopping bool
	cmd      *exec.Cmd
	tail     *tailWriter
	done     chan struct{}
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
// already running or externally owned. It is a no-op for a disabled project and
// for a running, starting or external one. A stopped or errored run is retried.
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
	r.mu.Lock()
	defer r.mu.Unlock()
	switch r.state {
	case StateStarting, StateRunning, StateExternal:
		return nil
	}
	return m.startLocked(r, entry)
}

// SetEnabled persists root's entry (under config's own lock and re-read) and
// then starts or stops the watcher to match.
func (m *Manager) SetEnabled(ctx context.Context, root string, entry config.VeloProject) error {
	clean := config.CanonicalVeloRoot(root)
	if clean == "." {
		return fmt.Errorf("velo: empty project root")
	}
	if err := config.SetVeloProject(clean, entry); err != nil {
		return err
	}
	if entry.Enabled {
		return m.Ensure(clean)
	}
	return m.stop(ctx, clean)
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

// startLocked resolves, ensures the ignore entry, spawns the watcher and starts
// the waiter. r.mu is held by the caller.
func (m *Manager) startLocked(r *run, entry config.VeloProject) error {
	binary, version, err := ResolveBinary(r.root, entry)
	if err != nil {
		r.failLocked(err)
		return err
	}
	r.state = StateStarting
	r.message = ""
	r.stopping = false
	r.binary = binary
	r.version = version

	// `not a git repo` and `store outside root` are normal, non-fatal helper
	// answers; a watcher still runs there.
	if err := EnsureGitignore(context.Background(), binary, r.root); err != nil {
		m.logf("velo: %v", err)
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
		r.failLocked(err)
		return err
	}

	done := make(chan struct{})
	r.cmd = cmd
	r.tail = tail
	r.pid = cmd.Process.Pid
	r.state = StateRunning
	r.done = done
	pid := cmd.Process.Pid
	crashguard.Go(func() { m.wait(r, cmd, done, pid) })
	return nil
}

// failLocked records a start failure. r.mu is held by the caller.
func (r *run) failLocked(err error) {
	r.state = StateError
	r.message = err.Error()
	r.pid = 0
	r.cmd = nil
}

// wait owns cmd.Wait. It records the terminal state and closes the run's done
// channel, then marks the supervisor record. A stop that set `stopping` wins;
// a store-lock exit is `external`; anything else is `error` with the last tail
// line.
func (m *Manager) wait(r *run, cmd *exec.Cmd, done chan struct{}, pid int) {
	code := 0
	if err := cmd.Wait(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}

	r.mu.Lock()
	stopping := r.stopping
	tail := ""
	if r.tail != nil {
		tail = r.tail.text()
	}
	r.cmd = nil
	r.pid = 0
	switch {
	case stopping:
		r.state = StateDisabled
		r.message = ""
	case strings.Contains(tail, externalLockText):
		r.state = StateExternal
		r.message = lastNonEmptyLine(tail)
	default:
		r.state = StateError
		r.message = lastNonEmptyLine(tail)
		if r.message == "" {
			r.message = fmt.Sprintf("velo watch exited with status %d", code)
		}
	}
	close(done)
	r.mu.Unlock()

	if stopping {
		m.sup.MarkKilledPID(r.id, pid, code)
	} else {
		m.sup.MarkExitedPID(r.id, pid, code)
	}
}

// stop terminates root's watcher if this manager started a live one, then
// records `disabled`. Another process's watcher is never signalled.
func (m *Manager) stop(ctx context.Context, root string) error {
	r := m.lookup(config.CanonicalVeloRoot(root))
	if r == nil {
		return nil
	}
	r.mu.Lock()
	cmd := r.cmd
	done := r.done
	running := r.state == StateRunning || r.state == StateStarting
	if running {
		r.stopping = true
	}
	r.mu.Unlock()

	if running && cmd != nil && cmd.Process != nil {
		_ = tool.TerminateProcess(cmd.Process, true)
		if !waitClosed(done, stopGracePeriod, ctx) {
			_ = tool.ForceKillProcess(cmd.Process, true)
			waitClosed(done, stopForcePeriod, ctx)
		}
	}

	r.mu.Lock()
	r.state = StateDisabled
	r.message = ""
	// Drop the resolved binary/version so Status stops reporting a stale path
	// after a disable; the configured override still comes from config.
	r.binary = ""
	r.version = ""
	r.pid = 0
	r.mu.Unlock()
	return nil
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
	w.lines = append(w.lines, line)
	if len(w.lines) > w.limit {
		w.lines = w.lines[len(w.lines)-w.limit:]
	}
	if w.logf != nil {
		w.logf("velo: %s", line)
	}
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
