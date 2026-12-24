package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/velowatch"
)

// VeloStatus is the JSON body of GET /api/velo/status.
type VeloStatus struct {
	Enabled          bool   `json:"enabled"`
	State            string `json:"state"`
	Initializing     bool   `json:"initializing"`
	PID              int    `json:"pid"`
	Binary           string `json:"binary"`
	Version          string `json:"version"`
	Store            string `json:"store"`
	LastSnapshot     string `json:"last_snapshot"`
	Message          string `json:"message"`
	ConfiguredBinary string `json:"configured_binary"`
}

// VeloService is the per-project watcher supervisor the HTTP layer talks to.
// The exported contract never names an internal/velowatch type; the unexported
// veloManagerAdapter below is the one bridge.
type VeloService interface {
	Status(root string) VeloStatus
	SetEnabled(ctx context.Context, root string, entry config.VeloProject) error
	FileHistory(ctx context.Context, root, rel string, skip, limit int) (VeloFileHistory, error)
	FileDiff(ctx context.Context, root, rel, snapshot, against string) (VeloFileDiff, error)
	RestoreFile(ctx context.Context, root, rel, snapshot, currentHash string) error
	RestoreChunk(ctx context.Context, root, rel, snapshot, currentHash string, hunk VeloChunkRange) error
}

// noVeloService is installed by default: no supervisor is wired, so reads
// report a disabled project and writes are refused (mapped to 503).
type noVeloService struct{}

func (noVeloService) Status(string) VeloStatus {
	return VeloStatus{State: "disabled"}
}

func (noVeloService) SetEnabled(context.Context, string, config.VeloProject) error {
	return errors.New("velo supervisor unavailable")
}

// veloStatusRequest is the PUT /api/velo body.
type veloStatusRequest struct {
	Project string `json:"project"`
	Enabled bool   `json:"enabled"`
	Binary  string `json:"binary"`
}

// HandleVeloStatus serves GET /api/velo/status?project=<root>. It never mutates.
func (h *Handler) HandleVeloStatus(w http.ResponseWriter, r *http.Request) {
	root, err := h.veloProjectRoot(r.URL.Query().Get("project"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.velo.Status(root))
}

// HandleSetVelo serves PUT /api/velo. It validates the project, persists the
// per-user entry through the service (which starts or stops the watcher) and
// returns the fresh status.
func (h *Handler) HandleSetVelo(w http.ResponseWriter, r *http.Request) {
	var req veloStatusRequest
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	root, err := h.veloProjectRoot(req.Project)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entry := config.VeloProject{Enabled: req.Enabled, Binary: req.Binary}
	if err := h.velo.SetEnabled(r.Context(), root, entry); err != nil {
		// SetEnabled returns only config-save (and stop) errors: an enable returns
		// as soon as the start is claimed, so a spawn failure shows through Status
		// (state error, message), not through this error.
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	st := h.velo.Status(root)
	// Tell the live sessions of this project about the new state on their next
	// turn. This runs after every successful save, even when the start fails
	// later, so no session keeps the pre-toggle state. The notice is one-shot
	// and never dispatches a turn on its own.
	h.notifyVeloToggle(root, entry, st)
	writeJSON(w, http.StatusOK, st)
}

// notifyVeloToggle sets a one-shot [ocode:velo] notice on every live session
// bound to root. Session ids are snapshotted under h.mu, which is released
// before sessionProjectRoot resolves each root (that may touch the disk). A
// notice rides the next prepared prompt only; a session that is not found is
// not an error.
func (h *Handler) notifyVeloToggle(root string, entry config.VeloProject, st VeloStatus) {
	// A just-enabled watcher is still "starting" and its resolved binary is not
	// known yet. Resolve the path (no execution) so the <env> block and the
	// notice never advertise an empty binary; the session build does the same.
	if entry.Enabled && st.Binary == "" {
		if bin, err := velowatch.ResolveBinaryPath(root, config.VeloProjectFor(root)); err == nil {
			st.Binary = bin
		}
	}
	text := veloToggleNotice(root, entry, st)
	h.mu.Lock()
	ids := make([]string, 0, len(h.agents))
	for id := range h.agents {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	want := config.CanonicalVeloRoot(root)
	for _, id := range ids {
		// Compare CANONICAL roots: a session registered through a symlinked or
		// /var alias of the same project must still receive the notice.
		if config.CanonicalVeloRoot(h.sessionProjectRoot(id)) != want {
			continue
		}
		if as := h.lookupAgentSession(id); as != nil && as.agent != nil {
			// Update both the cached <env> block and the one-shot notice: the
			// persisted environment must not keep claiming velo is on after a
			// toggle. SetVeloContext invalidates the cached env block so
			// PrepareMessages rebuilds it with the new state.
			as.agent.SetVeloContext(agent.VeloContext{
				Enabled: entry.Enabled,
				Binary:  st.Binary,
				Store:   st.Store,
			})
			as.agent.SetVeloNotice(text)
		}
	}
}

// veloToggleNotice is the body of the one-shot [ocode:velo] message. It covers
// BOTH enable and disable, names the binary and store, and repeats the .env /
// deleted-file warning so the model never keeps believing velo is on after it
// is turned off (or the reverse).
func veloToggleNotice(root string, entry config.VeloProject, st VeloStatus) string {
	store := velowatch.SanitizeForPrompt(filepath.Join(root, ".velo"))
	if entry.Enabled {
		binary := st.Binary
		if binary == "" {
			binary = entry.Binary
		}
		binary = velowatch.SanitizeForPrompt(binary)
		return fmt.Sprintf(
			"velo is now ENABLED for this project.\n"+
				"Binary: %s\nStore: %s\n"+
				"Read commands (use the absolute binary path so they auto-allow): %s status, %s log --oneline, %s show <snap> [path], %s diff [snap], %s cat <snap>:<path>.\n"+
				"`restore` changes files and needs user confirmation.\n"+
				"The store keeps copies of .env, .env.* and deleted files; disabling velo or deleting a file does not remove them.",
			binary, store, binary, binary, binary, binary, binary,
		)
	}
	return fmt.Sprintf(
		"velo is now DISABLED for this project.\n"+
			"Do not rely on velo snapshots. Existing snapshots under %s are kept; disabling velo does not remove copies of .env, .env.* or deleted files.",
		store,
	)
}

// veloProjectRoot validates an explicit project root: home-expanded, absolute,
// and an exact member of this server's allowed project roots. It never falls
// back to h.workDir — an endpoint that writes a per-project setting must not
// guess which project the caller meant.
func (h *Handler) veloProjectRoot(project string) (string, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return "", errors.New("project is required")
	}
	expanded, err := projects.ExpandHome(project)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		return "", fmt.Errorf("project %q is not an absolute path", project)
	}
	root := filepath.Clean(expanded)
	for _, allowed := range h.allowedProjectRoots() {
		if root == allowed {
			return root, nil
		}
	}
	return "", fmt.Errorf("project %q is not registered with this server", project)
}

// veloManagerAdapter bridges the internal/velowatch manager to VeloService. It
// is the only place a velowatch type crosses into the HTTP layer: every field is
// mapped explicitly so VeloStatus stays independent of that package.
type veloManagerAdapter struct {
	mgr *velowatch.Manager
}

func (a veloManagerAdapter) Status(root string) VeloStatus {
	st := a.mgr.Status(root)
	return VeloStatus{
		Enabled:          st.Enabled,
		State:            string(st.State),
		Initializing:     st.Initializing,
		PID:              st.PID,
		Binary:           st.Binary,
		Version:          st.Version,
		Store:            st.Store,
		LastSnapshot:     st.LastSnapshot,
		Message:          st.Message,
		ConfiguredBinary: st.ConfiguredBinary,
	}
}

func (a veloManagerAdapter) SetEnabled(ctx context.Context, root string, entry config.VeloProject) error {
	return a.mgr.SetEnabled(ctx, root, entry)
}
