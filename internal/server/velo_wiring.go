package server

import (
	"context"
	"log"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/velowatch"
)

// newVeloManager builds the handler's watcher manager with its own dedicated
// process supervisor, so a long-lived `velo watch` shares no grace period or
// record table with browsers, bash or remote hosts. A single manager per
// process owns every project's watcher.
func newVeloManager() *velowatch.Manager {
	return velowatch.NewManager(velowatch.Options{
		ProcSup: tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 15 * time.Second}),
		Logf:    log.Printf,
	})
}

// veloManager returns the handler's watcher manager, or nil for a hand-built
// Handler that never installed one.
func (h *Handler) veloManager() *velowatch.Manager {
	return h.veloMgr
}

// ReconcileVelo starts a watcher for every enabled LOCAL project the server
// knows about: saved projects plus project roots the session store has resolved
// from persisted sessions. It snapshots the project list outside h.mu (the
// store carries its own lock) and skips saved rows with a non-empty Host: the
// remote server owns those watchers, and the local server must never start one
// for a remote root. A session entry never carries a Host (remote sessions live
// on the remote server), so its root is local by construction. A start failure
// is logged, never fatal. The same function runs on the remote server against
// its own saved projects and sessions.
func (h *Handler) ReconcileVelo(ctx context.Context) {
	mgr := h.veloManager()
	if mgr == nil || h.projects == nil {
		return
	}
	seen := make(map[string]bool)
	ensure := func(root string) bool {
		if root == "" || seen[root] {
			return true
		}
		seen[root] = true
		if config.VeloProjectFor(root).Enabled {
			if err := mgr.Ensure(root); err != nil {
				log.Printf("velo: start watcher for %s: %v", root, err)
			}
		}
		select {
		case <-ctx.Done():
			return false
		default:
			return true
		}
	}
	for _, p := range h.projects.List() {
		if p.Host != "" {
			continue
		}
		if !ensure(p.Path) {
			return
		}
	}
	// Persisted sessions the registry has resolved: a project opened once and
	// then removed from the saved list still has history, and an enabled entry
	// for it should keep watching. Snapshot copies under the manager's lock.
	if h.sessions != nil {
		for _, e := range h.sessions.Snapshot() {
			if !ensure(e.ProjectRoot) {
				return
			}
		}
	}
}

// reconcileVeloOnStart restores the watcher of every enabled local saved
// project on server boot. It stays synchronous so a test can await it; Serve
// runs it in the background because Ensure spawns one `velo watch` process per
// project and that must never delay serving.
func (s *Server) reconcileVeloOnStart(ctx context.Context) {
	if s == nil || s.handler == nil {
		return
	}
	s.handler.ReconcileVelo(ctx)
}
