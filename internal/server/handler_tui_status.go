package server

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/u007/ocode/internal/agent"
)

// HandleGetTUIStatus returns the latest TUI status snapshot pushed by the TUI
// whenever any tracked field changes. When no TUI is attached (server is
// running headless), it returns a snapshot built from the local handler config
// and a zero session ID so the web UI can still render a meaningful page.
func (h *Handler) HandleGetTUIStatus(w http.ResponseWriter, r *http.Request, rc *RCBridge) {
	if rc != nil {
		writeJSON(w, http.StatusOK, rc.TUIStatus())
		return
	}
	writeJSON(w, http.StatusOK, h.buildStatusSnapshot())
}

// buildStatusSnapshot assembles a TUIStatus snapshot from the server's own
// config — used for the headless (no TUI attached) fallback and to push fresh
// state to the web after web-initiated config changes (model selection,
// small-model toggle, etc.).
//
// ModelPrompt is resolved from the process-wide cfg.Model + server workDir. A
// caller that then replaces MainModel/CWD with a SESSION's effective values must
// follow with applySessionModelPrompt, or the banner keeps describing the global
// model/project (see that helper).
func (h *Handler) buildStatusSnapshot() TUIStatus {
	snap := TUIStatus{
		AdvisorEnabled: h.advisorEnabled,
		OcrBackend:     "openai-compat",
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339Nano),
	}
	if h.cfg != nil {
		snap.MainModel = h.cfg.Model
		snap.ThinkingBudget = h.cfg.ThinkingBudget
		snap.SmallModel = h.cfg.Ocode.SmallModel
		snap.SmallModelOn = h.cfg.Ocode.SmallModelEnabled
		snap.ExplorerModel = h.cfg.Ocode.ExplorerModel
		snap.ExplorerModelOn = h.cfg.Ocode.ExplorerModelEnabled
		snap.ContextAgentModel = h.cfg.Ocode.ContextModel
		snap.ContextAgentModelOn = h.cfg.Ocode.ContextModelEnabled
		snap.AutoContinueModel = h.cfg.Ocode.AutoContinueModel
		snap.AutoContinueOn = h.cfg.Ocode.AutoContinueEnabled
		snap.AdvisorModel = h.cfg.Ocode.Advisor.Model
		if h.cfg.Ocode.Permissions.Auto != nil {
			snap.PermissionModel = h.cfg.Ocode.Permissions.Auto.Model
			snap.PermissionAutoAllow = h.cfg.Ocode.Permissions.Auto.Enabled
		}
		// Permission mode is PER SESSION now (see handler_permissions.go). This
		// process-wide snapshot has no session to resolve, so it reports the
		// persisted config default. Per-session snapshot builders overwrite
		// this with the session's own mode; GET /api/tui-status (headless
		// fallback) is the only consumer of the bare default.
		defaultMode := agent.PermissionModeNormal
		if h.cfg != nil {
			if mode, ok := normalizePermissionMode(h.cfg.Ocode.Permissions.Mode); ok {
				defaultMode = mode
			}
		}
		snap.PermissionMode = string(defaultMode)
		snap.PermissionSandboxSupported = agent.SandboxSupported()
		snap.PermissionEffectiveBehavior = effectivePermissionBehavior(defaultMode)
		snap.OcrBackend = h.cfg.Ocode.Ocr.Backend
		if snap.OcrBackend == "" {
			snap.OcrBackend = "openai-compat"
		}
		switch snap.OcrBackend {
		case "paddle":
			snap.OcrModel = h.cfg.Ocode.Ocr.Paddle.Variant
		default:
			snap.OcrModel = h.cfg.Ocode.Ocr.OpenAI.Model
		}
		snap.OcrEnabled = h.cfg.Ocode.Ocr.Enabled
	}
	// CWD: the server's anchored project root (set by the desktop shell) is the
	// source of truth — os.Getwd() can be "/" for a Finder-launched .app or
	// drift from the configured workdir on a headless serve.
	cwd := h.workDir
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}
	snap.CWD = cwd
	if paths, err := h.projectExtraAllowedPaths(cwd); err != nil {
		log.Printf("status: load project extra_allowed_paths for %q: %v", cwd, err)
	} else {
		snap.ExtraAllowedPaths = paths
	}
	// Model-prompt indicator (custom .OCODE.md + force-injected Kaizen
	// directives) for the model actually in force. Anchored at the server's
	// workdir — NOT the process cwd, which can be "/" for a Finder-launched
	// .app or drift from the configured workdir on a headless serve.
	snap.ModelPrompt = buildModelPromptInfo(cwd, snap.MainModel)
	snap.LSPServers = h.collectLSPStatuses()
	return snap
}

// applySessionExtraAllowedPaths replaces a session snapshot's extra dirs with
// its own project's .ocode/settings.json list. A bridged TUI owns its snapshot,
// so its live list wins when present.
func (h *Handler) applySessionExtraAllowedPaths(snap *TUIStatus, id string) {
	if rc := h.RCBridge(); rc != nil && rc.SessionID == id {
		if live := rc.TUIStatus(); live.ExtraAllowedPaths != nil {
			snap.ExtraAllowedPaths = live.ExtraAllowedPaths
			return
		}
	}
	root := h.projectRootForSession(id)
	paths, err := h.projectExtraAllowedPaths(root)
	if err != nil {
		log.Printf("status: load project extra_allowed_paths for %q: %v", root, err)
		paths = nil
	}
	snap.ExtraAllowedPaths = paths
}

// pushStatusSnapshot broadcasts a fresh status snapshot to connected web
// clients after a web-initiated config change. In headless mode it goes to the
// local SSE bus (the same "status" event the TUI pushes through the RC
// bridge). When an RC bridge is attached, it merges the config-derived model
// fields into the TUI's latest snapshot — preserving TUI-owned fields (session,
// cwd, context, spending) — and sets it on the bridge status store, which also
// fires the "status" SSE event. Without this, the web's status bar would keep
// showing the mount-time (or last TUI-broadcast) model until the next turn.
func (h *Handler) pushStatusSnapshot() {
	snap := h.buildStatusSnapshot()
	if h.rc != nil {
		cur := h.rc.TUIStatus()
		cur.MainModel = snap.MainModel
		cur.ThinkingBudget = snap.ThinkingBudget
		cur.SmallModel = snap.SmallModel
		cur.SmallModelOn = snap.SmallModelOn
		cur.ExplorerModel = snap.ExplorerModel
		cur.ExplorerModelOn = snap.ExplorerModelOn
		cur.ContextAgentModel = snap.ContextAgentModel
		cur.ContextAgentModelOn = snap.ContextAgentModelOn
		cur.AutoContinueModel = snap.AutoContinueModel
		cur.AutoContinueOn = snap.AutoContinueOn
		cur.AdvisorModel = snap.AdvisorModel
		cur.PermissionModel = snap.PermissionModel
		cur.PermissionAutoAllow = snap.PermissionAutoAllow
		// Permission mode is per-session and owned by whichever surface holds
		// the session; this process-wide push (model/advisor/etc.) must not
		// stamp the config default onto the TUI's live mode. Leave
		// cur.PermissionMode untouched, and keep the effective-behavior text
		// in step with it; only a snapshot with no live mode yet takes the
		// config default's behavior.
		cur.PermissionSandboxSupported = snap.PermissionSandboxSupported
		if liveMode, ok := normalizePermissionMode(cur.PermissionMode); ok {
			cur.PermissionEffectiveBehavior = effectivePermissionBehavior(liveMode)
		} else {
			cur.PermissionEffectiveBehavior = snap.PermissionEffectiveBehavior
		}
		cur.UpdatedAt = snap.UpdatedAt
		h.rc.StatusStore().Set(cur, h.rc)
		return
	}
	h.broadcastEvent(SSEEvent{Event: "status", Data: snap})
}

// HandleGetSpending returns the cumulative USD cost for today, sourced from the
// usage records. The web displays this next to the model in the status bar so
// the user can see spend accumulate as the model runs.
func (h *Handler) HandleGetSpending(w http.ResponseWriter, r *http.Request) {
	total, records, err := computeSpending()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	writeJSON(w, http.StatusOK, map[string]any{
		"spending_usd": total,
		"records":      records,
		"from":         from.Format(time.RFC3339),
		"to":           now.Format(time.RFC3339),
	})
}

// HandleGetLSPStatuses returns the current lifecycle states of discovered LSP
// servers, derived from the TUI's bridge snapshot (when attached) or from the
// handler's own shared LSP manager (headless web/desktop). The inventory is
// bounded by the static server table and active manager count, so pagination
// is intentionally not applied here.
func (h *Handler) HandleGetLSPStatuses(w http.ResponseWriter, r *http.Request, rc *RCBridge) {
	var servers []LSPStatus
	if rc == nil {
		servers = h.collectLSPStatuses()
	} else {
		servers = rc.TUIStatus().LSPServers
	}
	if servers == nil {
		servers = []LSPStatus{}
	}
	if filterRoot := r.URL.Query().Get("root"); filterRoot != "" {
		want := lspProjectRootKey(filterRoot)
		filtered := make([]LSPStatus, 0, len(servers))
		for _, s := range servers {
			if lspProjectRootKey(s.Root) == want {
				filtered = append(filtered, s)
			}
		}
		servers = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"lsp_servers": servers})
}

// HandleGetModifiedFiles returns the list of files the TUI knows are modified
// in this session, with a one-character git status code when known. The TUI
// pushes these via the status snapshot; we expose them on a dedicated endpoint
// so the web can refresh just the file list without re-fetching the whole
// payload.
func (h *Handler) HandleGetModifiedFiles(w http.ResponseWriter, r *http.Request, rc *RCBridge) {
	if rc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"modified_files": []FileStatus{}})
		return
	}
	files := rc.TUIStatus().ModifiedFiles
	if files == nil {
		files = []FileStatus{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"modified_files": files,
	})
}

// absPath is a small helper that returns the absolute, cleaned form of p. It
// is used by the TUI when building the modified-files list so paths in the
// web UI match what the user sees in the TUI sidebar.
func absPath(p string) string {
	if p == "" {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return abs
}
