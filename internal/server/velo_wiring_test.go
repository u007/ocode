package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// writeVeloWatchStub writes a velo stub that answers `version`/`gitignore` and
// sleeps for `watch`, recording its PID in $VELO_PIDFILE.
func writeVeloWatchStub(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "velo")
	script := `#!/bin/sh
case "$1" in
  version)
    printf '%s\n' "velo-stub 1.0"
    exit 0
    ;;
  gitignore)
    exit 0
    ;;
  watch)
    printf '%s\n' "$$" >> "$VELO_PIDFILE"
    while :; do sleep 0.2; done
    ;;
esac
exit 0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write velo stub: %v", err)
	}
	return path
}

func veloProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func waitVeloProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for veloProcessAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("velo process %d is still alive", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitVeloRunning polls until the project's watcher is running. The session
// build starts Ensure asynchronously, so a build test must wait rather than
// assert the state synchronously.
func waitVeloRunning(t *testing.T, h *Handler, root string) VeloStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := h.velo.Status(root)
		if st.State == "running" && st.PID != 0 {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("velo watcher for %s did not start: state=%q pid=%d", root, st.State, st.PID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func shutdownHandler(t *testing.T, h *Handler) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h.Shutdown(ctx)
}

func TestReconcileVelo_StartsEnabledLocalProjects(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set velo project: %v", err)
	}

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	if err := h.projects.Add(root); err != nil {
		t.Fatalf("add project: %v", err)
	}

	h.ReconcileVelo(context.Background())

	st := h.velo.Status(root)
	if st.State != "running" {
		t.Fatalf("state = %q, want running", st.State)
	}
	if st.PID == 0 {
		t.Fatal("expected a running watcher PID")
	}
}

// TestReconcileVelo_StartsPersistedSessionRoots: a project root known only
// through the session store (a persisted session the registry resolved) still
// gets its watcher, even when it is not in the saved project list.
func TestReconcileVelo_StartsPersistedSessionRoots(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set velo project: %v", err)
	}

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	// Deliberately NOT h.projects.Add(root): only the session registry knows it.
	h.sessions.Register("ses-velo-persisted", root)

	h.ReconcileVelo(context.Background())

	st := h.velo.Status(root)
	if st.State != "running" || st.PID == 0 {
		t.Fatalf("persisted session root did not start a watcher: state=%q pid=%d", st.State, st.PID)
	}
}

func TestReconcileVelo_SkipsRemoteProjects(t *testing.T) {
	setHomeTree(t, t.TempDir())
	remotePath := "/remote/velo-project"
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(remotePath, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set velo project: %v", err)
	}

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	if err := h.projects.AddRemote("user@example.com", remotePath); err != nil {
		t.Fatalf("add remote project: %v", err)
	}

	h.ReconcileVelo(context.Background())

	st := h.velo.Status(remotePath)
	if st.State == "running" || st.PID != 0 {
		t.Fatalf("remote project must not start a local watcher: state=%q pid=%d", st.State, st.PID)
	}
}

// TestVeloBootReconcileSpawnsLocalWatcherOnly pins the server-boot entry point:
// it must reach the manager for an enabled local project and never start a
// watcher for a remote one, which the remote server owns.
func TestVeloBootReconcileSpawnsLocalWatcherOnly(t *testing.T) {
	setHomeTree(t, t.TempDir())
	local := t.TempDir()
	remote := "/remote/velo-project"
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(local, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set local velo project: %v", err)
	}
	if err := config.SetVeloProject(remote, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set remote velo project: %v", err)
	}

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	if err := h.projects.Add(local); err != nil {
		t.Fatalf("add local project: %v", err)
	}
	if err := h.projects.AddRemote("user@example.com", remote); err != nil {
		t.Fatalf("add remote project: %v", err)
	}

	s := &Server{handler: h}
	s.reconcileVeloOnStart(context.Background())

	if st := h.velo.Status(local); st.State != "running" || st.PID == 0 {
		t.Fatalf("local project watcher: state=%q pid=%d, want running", st.State, st.PID)
	}
	if st := h.velo.Status(remote); st.State == "running" || st.PID != 0 {
		t.Fatalf("remote project must not start a local watcher: state=%q pid=%d", st.State, st.PID)
	}
}

func TestReconcileVelo_SkipsDisabledProjects(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	if err := h.projects.Add(root); err != nil {
		t.Fatalf("add project: %v", err)
	}

	h.ReconcileVelo(context.Background())

	st := h.velo.Status(root)
	if st.Enabled || st.State != "disabled" {
		t.Fatalf("disabled project reported enabled=%v state=%q", st.Enabled, st.State)
	}
}

func TestHandlerShutdown_StopsVeloWatcher(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set velo project: %v", err)
	}

	h := NewHandler()
	if err := h.projects.Add(root); err != nil {
		t.Fatalf("add project: %v", err)
	}
	h.ReconcileVelo(context.Background())
	st := h.velo.Status(root)
	if st.State != "running" || st.PID == 0 {
		t.Fatalf("expected a running watcher before shutdown, got state=%q pid=%d", st.State, st.PID)
	}

	shutdownHandler(t, h)

	if got := h.velo.Status(root); got.State != "disabled" {
		t.Fatalf("state after shutdown = %q, want disabled", got.State)
	}
	waitVeloProcessGone(t, st.PID)
}

func TestBuildAgentSession_EnsuresVeloWatcher(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeVeloWatchStub(t)
	t.Setenv("VELO_PIDFILE", filepath.Join(t.TempDir(), "pid"))
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("set velo project: %v", err)
	}

	h := NewHandler()
	t.Cleanup(func() { shutdownHandler(t, h) })
	id := session.NewSessionID()
	h.sessions.Register(id, root)
	ready := make(chan struct{})
	close(ready)
	h.mcpCache = &mcpCache{ready: ready, tools: []tool.Tool{}}

	as, stage, err := h.buildAgentSession(id, "opencode-go/deepseek-v4-flash", nil, root)
	if err != nil {
		t.Fatalf("buildAgentSession: %v (stage %s)", err, stage)
	}
	if as != nil && as.agent != nil {
		defer as.agent.Shutdown()
	}

	waitVeloRunning(t, h, root)
}
