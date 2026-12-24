package velowatch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

// setHomeTree points HOME and every XDG/Windows equivalent at one temp tree so
// config path resolution is identical on darwin and Linux.
func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

// writeWatcherStub writes a velo stub that answers `version` and `gitignore` and
// sleeps for `watch`, recording its PID in $VELO_PIDFILE.
func writeWatcherStub(t *testing.T) string {
	t.Helper()
	return writeShellStub(t, `case "$1" in
  version)
    printf '%s\n' "velo-stub 9.9"
    exit 0
    ;;
  gitignore)
    exit 0
    ;;
  watch)
    printf '%s\n' "$$" >> "$VELO_PIDFILE"
    printf '%s\n' "watching $3"
    while :; do sleep 0.2; done
    ;;
esac
exit 0
`)
}

// writeExternalStub writes a stub whose `watch` exits immediately with velo's
// lock-held diagnostic.
func writeExternalStub(t *testing.T) string {
	t.Helper()
	return writeShellStub(t, `case "$1" in
  version)
    printf '%s\n' "velo-stub"
    exit 0
    ;;
  gitignore)
    exit 0
    ;;
  watch)
    printf '%s\n' "lock /store/.velo/.lock is held by another velo process"
    exit 1
    ;;
esac
exit 0
`)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitState(t *testing.T, m *Manager, root string, want State) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := m.Status(root)
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %q, want %q", st.State, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d is still alive", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManager_EnableStartsAndDisableStops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("VELO_PIDFILE", pidFile)
	stub := writeWatcherStub(t)

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st := waitState(t, m, root, StateRunning)
	if st.State != StateRunning {
		t.Fatalf("state = %q, want %q", st.State, StateRunning)
	}
	if st.PID == 0 {
		t.Fatal("expected a PID for the running watcher")
	}
	if st.Version != "velo-stub 9.9" {
		t.Fatalf("version = %q, want %q", st.Version, "velo-stub 9.9")
	}
	waitForFile(t, pidFile)
	pid := st.PID

	if err := m.SetEnabled(context.Background(), root, config.VeloProject{}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	st = m.Status(root)
	if st.State != StateDisabled {
		t.Fatalf("state = %q, want %q", st.State, StateDisabled)
	}
	if st.Enabled {
		t.Fatal("disabled project should not report enabled")
	}
	waitProcessGone(t, pid)
}

// TestManager_StatusConfiguredBinaryAndStopClearsResolved: Status exposes the
// user's configured override separately from the resolved path, and a disable
// clears the resolved binary/version/pid while keeping the configured value.
func TestManager_StatusConfiguredBinaryAndStopClearsResolved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("VELO_PIDFILE", pidFile)
	stub := writeWatcherStub(t)

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	waitState(t, m, root, StateRunning)
	st := m.Status(root)
	if st.ConfiguredBinary != stub {
		t.Fatalf("ConfiguredBinary = %q, want %q", st.ConfiguredBinary, stub)
	}
	if st.Binary != evalSymlinks(t, stub) {
		t.Fatalf("Binary = %q, want resolved %q", st.Binary, evalSymlinks(t, stub))
	}
	if st.Version == "" || st.PID == 0 {
		t.Fatalf("running status lost version/pid: version=%q pid=%d", st.Version, st.PID)
	}

	// Disable but keep the override configured: config keeps the entry.
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: false, Binary: stub}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	st = m.Status(root)
	if st.State != StateDisabled {
		t.Fatalf("state = %q, want %q", st.State, StateDisabled)
	}
	if st.Binary != "" || st.Version != "" || st.PID != 0 {
		t.Fatalf("stop left a resolved path: binary=%q version=%q pid=%d", st.Binary, st.Version, st.PID)
	}
	if st.ConfiguredBinary != stub {
		t.Fatalf("ConfiguredBinary after stop = %q, want %q", st.ConfiguredBinary, stub)
	}
}

func TestManager_SecondEnableDoesNotSpawn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("VELO_PIDFILE", pidFile)
	stub := writeWatcherStub(t)

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	entry := config.VeloProject{Enabled: true, Binary: stub}
	if err := m.SetEnabled(context.Background(), root, entry); err != nil {
		t.Fatalf("first enable: %v", err)
	}
	waitState(t, m, root, StateRunning)
	waitForFile(t, pidFile)
	pid := m.Status(root).PID

	if err := m.SetEnabled(context.Background(), root, entry); err != nil {
		t.Fatalf("second enable: %v", err)
	}
	if got := m.Status(root).PID; got != pid {
		t.Fatalf("second enable changed the PID: %d -> %d", pid, got)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	if lines := strings.Fields(strings.TrimSpace(string(data))); len(lines) != 1 {
		t.Fatalf("pid file holds %d PIDs (%q), want exactly one spawn", len(lines), string(data))
	}
}

func TestManager_ExternalLockReportsExternal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeExternalStub(t)

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st := waitState(t, m, root, StateExternal)
	if st.PID != 0 {
		t.Fatalf("external watcher should have no PID, got %d", st.PID)
	}
}

func TestManager_ShutdownStopsEveryRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("VELO_PIDFILE", pidFile)
	stub := writeWatcherStub(t)
	m := NewManager(Options{})

	var pids []int
	for i := 0; i < 2; i++ {
		root := t.TempDir()
		if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
			t.Fatalf("enable root %d: %v", i, err)
		}
		pids = append(pids, waitState(t, m, root, StateRunning).PID)
	}
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, pid := range pids {
		waitProcessGone(t, pid)
	}
}

func TestManager_StatusUnknownRootIsDisabled(t *testing.T) {
	setHomeTree(t, t.TempDir())
	m := NewManager(Options{})
	st := m.Status(t.TempDir())
	if st.State != StateDisabled {
		t.Fatalf("state = %q, want %q", st.State, StateDisabled)
	}
	if st.Enabled {
		t.Fatal("unknown root should not report enabled")
	}
}

func TestManager_StatusReadsLastSnapshot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".velo"), 0o755); err != nil {
		t.Fatalf("mkdir .velo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".velo", "LAST"), []byte("snap-abc123\n"), 0o644); err != nil {
		t.Fatalf("write LAST: %v", err)
	}
	m := NewManager(Options{})
	if got := m.Status(root).LastSnapshot; got != "snap-abc123" {
		t.Fatalf("LastSnapshot = %q, want %q", got, "snap-abc123")
	}
	if got := m.Status(root).Store; got != filepath.Join(config.CanonicalVeloRoot(root), ".velo") {
		t.Fatalf("Store = %q, want %q", got, filepath.Join(config.CanonicalVeloRoot(root), ".velo"))
	}
}

func TestManager_StatusInitializingUntilFirstSnapshot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	stub := writeShellStub(t, `case "$1" in
  version)
    printf '%s\n' "velo-stub 9.9"
    exit 0
    ;;
  gitignore)
    exit 0
    ;;
  watch)
    printf '%s\n' "watching $3"
    sleep 0.3
    printf '%s\n' "[14:09:39] snapshot 20261224T060939.205Z: +1 ~0 -0"
    while :; do sleep 0.2; done
    ;;
esac
exit 0
`)
	root := t.TempDir()
	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	waitState(t, m, root, StateRunning)
	if !m.Status(root).Initializing {
		t.Fatal("a fresh watcher must report initializing before its first snapshot line")
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.Status(root).Initializing {
		if time.Now().After(deadline) {
			t.Fatal("watcher stayed initializing after its first snapshot line")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManager_StatusNotInitializingWhenStoreExists(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".velo"), 0o755); err != nil {
		t.Fatalf("mkdir .velo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".velo", "LAST"), []byte("20261224T060939.205Z\n"), 0o644); err != nil {
		t.Fatalf("write LAST: %v", err)
	}
	stub := writeWatcherStub(t)
	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st := waitState(t, m, root, StateRunning)
	if st.Initializing {
		t.Fatal("an existing store must not report initializing")
	}
}

// writeGitignoreDelayStub is writeWatcherStub with the `gitignore` branch
// sleeping for delay seconds, so a test can hold a start in its slow phase.
func writeGitignoreDelayStub(t *testing.T, delay string) string {
	t.Helper()
	return writeShellStub(t, `case "$1" in
  version)
    printf '%s\n' "velo-stub 9.9"
    exit 0
    ;;
  gitignore)
    sleep `+delay+`
    exit 0
    ;;
  watch)
    printf '%s\n' "$$" >> "$VELO_PIDFILE"
    printf '%s\n' "watching $3"
    while :; do sleep 0.2; done
    ;;
esac
exit 0
`)
}

func TestManager_SetEnabledReturnsBeforeStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	stub := writeGitignoreDelayStub(t, "2")

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	began := time.Now()
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if elapsed := time.Since(began); elapsed >= time.Second {
		t.Fatalf("SetEnabled took %s, want it to return before the slow start", elapsed)
	}
	if st := m.Status(root); st.State != StateStarting {
		t.Fatalf("state = %q, want %q", st.State, StateStarting)
	}

	deadline := time.Now().Add(10 * time.Second)
	for m.Status(root).State != StateRunning {
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not reach %q within 10s; state = %q", StateRunning, m.Status(root).State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManager_StopDuringStartNeverSpawns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("VELO_PIDFILE", pidFile)
	stub := writeGitignoreDelayStub(t, "1")

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := m.SetEnabled(context.Background(), root, config.VeloProject{}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	time.Sleep(2500 * time.Millisecond)

	if _, err := os.Stat(pidFile); err == nil {
		t.Fatal("watcher was spawned after the stop superseded its start")
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat pid file: %v", err)
	}
	if st := m.Status(root); st.State != StateDisabled {
		t.Fatalf("state = %q, want %q", st.State, StateDisabled)
	}
}

func TestManager_StartFailureSurfacesInStatus(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-velo")

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true, Binary: missing}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st := waitState(t, m, root, StateError)
	if st.Message == "" {
		t.Fatal("error state carries no message")
	}
	if err := m.Ensure(root); err == nil {
		t.Fatal("Ensure: want the start error, got nil")
	}
}

func TestManager_StaleWaiterDoesNotClobberNewerRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	stub := writeWatcherStub(t)
	entry := config.VeloProject{Enabled: true, Binary: stub}

	m := NewManager(Options{})
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	if err := m.SetEnabled(context.Background(), root, entry); err != nil {
		t.Fatalf("enable: %v", err)
	}
	waitState(t, m, root, StateRunning)

	r := m.lookup(config.CanonicalVeloRoot(root))
	r.mu.Lock()
	oldCmd, oldDone, oldPID, oldGen := r.cmd, r.done, r.pid, r.gen
	r.mu.Unlock()
	if oldCmd == nil || oldPID == 0 {
		t.Fatalf("running run has cmd=%v pid=%d", oldCmd, oldPID)
	}

	// An already-cancelled context makes stop return without waiting for the
	// old waiter, so the new run is claimed while the old one is still exiting.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.stop(cancelled, root); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := m.Ensure(root); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	select {
	case <-oldDone:
	case <-time.After(10 * time.Second):
		t.Fatal("old watcher did not exit within 10s")
	}

	r.mu.Lock()
	newGen := r.gen
	r.mu.Unlock()
	if newGen <= oldGen {
		t.Fatalf("gen = %d after re-ensure, want > %d", newGen, oldGen)
	}
	st := m.Status(root)
	if st.State != StateRunning {
		t.Fatalf("state = %q after old waiter exit, want %q (message %q)", st.State, StateRunning, st.Message)
	}
	if st.PID == oldPID {
		t.Fatalf("PID = %d is the old watcher's PID", st.PID)
	}
	if !processAlive(st.PID) {
		t.Fatalf("new watcher PID %d is not alive", st.PID)
	}
}

func TestManager_LateWaiterIgnoresStaleRun(t *testing.T) {
	m := NewManager(Options{})
	root := t.TempDir()

	short := exec.Command("sh", "-c", "exit 3")
	if err := short.Start(); err != nil {
		t.Fatalf("start short process: %v", err)
	}
	long := exec.Command("sleep", "30")
	if err := long.Start(); err != nil {
		t.Fatalf("start long process: %v", err)
	}
	t.Cleanup(func() {
		_ = long.Process.Kill()
		_ = long.Wait()
	})
	shortDone := make(chan struct{})

	r := m.runFor(root)
	r.mu.Lock()
	r.state = StateRunning
	r.gen = 2
	r.cmd = long
	r.pid = long.Process.Pid
	r.done = make(chan struct{})
	r.mu.Unlock()

	// The waiter belongs to generation 1, which is no longer the run's owner.
	m.wait(r, short, shortDone, short.Process.Pid, 1)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != StateRunning {
		t.Fatalf("stale waiter changed state to %q, want %q", r.state, StateRunning)
	}
	if r.cmd != long {
		t.Fatal("stale waiter cleared the newer run's cmd")
	}
	if r.pid != long.Process.Pid {
		t.Fatalf("stale waiter changed pid to %d, want %d", r.pid, long.Process.Pid)
	}
	select {
	case <-shortDone:
	default:
		t.Fatal("stale waiter did not close its own done channel")
	}
}

func TestSetEnabled_EmptyRootRejected(t *testing.T) {
	setHomeTree(t, t.TempDir())
	m := NewManager(Options{})

	for _, root := range []string{"", "   "} {
		if err := m.SetEnabled(context.Background(), root, config.VeloProject{Enabled: true}); err == nil {
			t.Fatalf("SetEnabled(%q): want an error, got nil", root)
		}
	}
	path, err := config.VeloConfigPath()
	if err != nil {
		t.Fatalf("VeloConfigPath: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty root wrote the velo config: stat err = %v", err)
	}
}
