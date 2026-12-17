package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/session"
)

// HandleListProjects returns all saved project roots.
func (h *Handler) HandleListProjects(w http.ResponseWriter, _ *http.Request) {
	if h.projects == nil {
		writeJSON(w, http.StatusOK, []projectDTO{})
		return
	}
	writeJSON(w, http.StatusOK, withWorktreeParents(h.projects.List()))
}

// HandleAddProject adds a new project root to the saved list.
// Accepts either a local project (`{path}`) or a remote project
// (`{host, path}` where host is `[user@]host` or `wsl:<distro>`).
func (h *Handler) HandleAddProject(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}

	var body struct {
		Path string `json:"path"`
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	var err error
	resp := map[string]string{"status": "ok"}
	if body.Host != "" {
		err = h.projects.AddRemote(body.Host, body.Path, body.Port)
	} else {
		err = h.projects.Add(body.Path)
		// Echo the path Add stored. A client that registered "~/app" on this host
		// cannot otherwise learn the expansion, and the Pulse assistant maps a
		// saved "~" project to its host path with it.
		if err == nil {
			if stored, cerr := projects.CanonicalPath(body.Path); cerr == nil {
				resp["path"] = stored
			}
		}
	}
	if err != nil {
		status := http.StatusInternalServerError
		if body.Host != "" {
			status = http.StatusBadRequest
		}
		writeError(w, status, fmt.Sprintf("add project: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// HandleDuplicateProjectAsRemote creates a NEW remote (SSH/WSL) project entry
// that reuses an existing project's path, so the same folder can also be
// opened over a remote connection. The display name and group are carried
// over from the source row by the client. Unlike HandleAddProject, a target
// that is already saved is a conflict (409) rather than an upsert, so the
// dialog can tell the user the project is already in the list.
func (h *Handler) HandleDuplicateProjectAsRemote(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}

	var body struct {
		Host  string `json:"host"`
		Path  string `json:"path"`
		Port  int    `json:"port"`
		Name  string `json:"name"`
		Group string `json:"group"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	project, err := h.projects.DuplicateAsRemote(body.Host, body.Path, body.Port, body.Name, body.Group)
	if err != nil {
		if errors.Is(err, projects.ErrProjectExists) {
			writeError(w, http.StatusConflict, "that project is already in the list for this host")
			return
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("duplicate project: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, project)
}

// HandleRemoveProject removes a project root from the saved list.
// For remote projects pass `?host=<host>` to scope the deletion to that
// (host, path) entry. Without `?host` the legacy local-only path is used.
func (h *Handler) HandleRemoveProject(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}

	// The path is URL-encoded in the path value.
	path := r.PathValue("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	host := r.URL.Query().Get("host")
	var err error
	if host != "" {
		err = h.projects.RemoveRemote(host, path)
	} else {
		err = h.projects.Remove(path)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("remove project: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleListProjectSessions returns sessions scoped to a specific project root.
// The project root is passed as a query parameter `path` (URL-encoded).
func (h *Handler) HandleListProjectSessions(w http.ResponseWriter, r *http.Request) {
	projectPath := r.URL.Query().Get("path")
	projectHost := r.URL.Query().Get("host")
	if projectPath == "" {
		writeError(w, http.StatusBadRequest, "path query parameter is required")
		return
	}

	// Resolve the query path to a saved project root, and keep the resolved form
	// for the directory scan below.
	//
	// A remote project is registered with its path verbatim ("~/www/aimsai2" —
	// the separator and "~" belong to the remote shell, see projects.AddRemote),
	// but the host-side `ocode serve --remote` expands "~" when it saves that
	// project (projects.Add, via the local branch of HandleAddProject). A
	// request proxied through /api/remote/{host}/ therefore arrives carrying the
	// tilde form while the host's registry holds the expanded path, so a plain
	// exact-match gate 404s every tilde-keyed remote project and its session
	// list never loads. resolveWorkspaceRoot expands "~" before matching a saved
	// LOCAL root — the same trust decision the git/fs endpoints already make,
	// and one that narrows rather than widens the accepted set.
	listPath := projectPath
	if h.projects != nil {
		if projectHost != "" {
			// A remote entry is keyed by (host, verbatim path) — no expansion,
			// because the path belongs to another machine.
			found := false
			for _, p := range h.projects.List() {
				if p.Path == projectPath && p.Host == projectHost {
					found = true
					break
				}
			}
			if !found {
				writeError(w, http.StatusNotFound, "project not found in saved list")
				return
			}
		} else {
			// Saved root, a path inside one, or a validated linked Git
			// worktree whose main checkout is saved. A worktree resolves to its
			// own checkout, so its sessions (keyed by that checkout's slug) are
			// the ones returned.
			root, _, ok := h.resolveWorkspaceRoot(projectPath)
			if !ok {
				writeError(w, http.StatusNotFound, "project not found in saved list")
				return
			}
			listPath = root
		}
	}
	// Remote sessions live on the remote ocode instance, not in this server's
	// local session directory. Never return local sessions for a same-named
	// remote path.
	if projectHost != "" {
		writeJSON(w, http.StatusOK, []SessionInfo{})
		return
	}

	refs, err := session.ListRefsWithClaudeForDir(listPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("list sessions: %v", err))
		return
	}

	result := make([]SessionInfo, 0, len(refs))
	for _, ref := range refs {
		result = append(result, SessionInfo{
			ID:          ref.ID,
			Title:       ref.Title,
			CreatedAt:   ref.CreatedAt.Format(time.RFC3339),
			UpdatedAt:   ref.UpdatedAt.Format(time.RFC3339),
			ProjectPath: listPath,
		})
	}

	writeJSON(w, http.StatusOK, result)
}

// DirectoryEntry is a single directory in a browse listing.
type DirectoryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// BrowseResponse is returned by the directory browser endpoint.
type BrowseResponse struct {
	CurrentPath string           `json:"current_path"`
	ParentPath  string           `json:"parent_path"`
	Directories []DirectoryEntry `json:"directories"`
}

// HandleBrowseDirectory lists subdirectories at the given path for the
// folder browser UI. The path is provided as a query parameter.
func (h *Handler) HandleBrowseDirectory(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")

	// Determine which directory to list.
	dir := path
	if dir == "" {
		// No path → list filesystem roots (platform-dependent).
		entries, err := listRoots()
		if err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("list roots: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, BrowseResponse{
			CurrentPath: "",
			ParentPath:  "",
			Directories: entries,
		})
		return
	}

	// Resolve to absolute, clean path.
	absPath, err := filepath.Abs(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid path: %v", err))
		return
	}

	// Verify it's a directory.
	info, err := os.Stat(absPath)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("path not found: %v", err))
		return
	}
	if !info.IsDir() {
		writeError(w, http.StatusBadRequest, "path is not a directory")
		return
	}

	// Read directory contents.
	f, err := os.Open(absPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("open directory: %v", err))
		return
	}
	defer f.Close()

	names, err := f.Readdirnames(-1)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("read directory: %v", err))
		return
	}

	// Non-nil so an empty folder encodes as [], never null: the web UI
	// iterates this list and a null crashes the page.
	dirs := []DirectoryEntry{}
	for _, name := range names {
		// Skip hidden directories on Unix.
		if name[0] == '.' {
			continue
		}
		fullPath := filepath.Join(absPath, name)
		if fi, sterr := os.Stat(fullPath); sterr == nil && fi.IsDir() {
			// Check readability.
			readable := true
			df, oerr := os.Open(fullPath)
			if oerr != nil {
				readable = false
			} else {
				df.Close()
			}
			if readable {
				dirs = append(dirs, DirectoryEntry{Name: name, Path: fullPath})
			}
		}
	}

	sort.Slice(dirs, func(i, j int) bool {
		return dirs[i].Name < dirs[j].Name
	})

	parentPath := filepath.Dir(absPath)
	// If parent is same as current (root directory), clear it so the UI
	// knows there is no parent to navigate to.
	if parentPath == absPath {
		parentPath = ""
	}

	writeJSON(w, http.StatusOK, BrowseResponse{
		CurrentPath: absPath,
		ParentPath:  parentPath,
		Directories: dirs,
	})
}

// listRoots returns the filesystem root directories for the current platform.
func listRoots() ([]DirectoryEntry, error) {
	// Non-nil for the same reason as the folder listing: [] over null.
	roots := []DirectoryEntry{}

	// Unix-like: single root "/".
	if filepath.VolumeName("/") == "" {
		roots = append(roots, DirectoryEntry{Name: "/", Path: "/"})
	} else {
		// Windows: enumerate drives A:-Z.
		for d := 'A'; d <= 'Z'; d++ {
			root := string(d) + ":\\"
			if _, err := os.Stat(root); err == nil {
				roots = append(roots, DirectoryEntry{Name: root, Path: root})
			}
		}
	}

	// Also include the user's home directory for convenience.
	if home, err := os.UserHomeDir(); err == nil {
		homeName := filepath.Base(home)
		if homeName == "" {
			homeName = home
		}
		roots = append(roots, DirectoryEntry{Name: "~ (" + homeName + ")", Path: home})
	}

	return roots, nil
}

// ── Rename / Reorder / Group endpoints ─────────────────────────────────────

// HandleRenameProject changes the display name of a project. Pass `host`
// to scope the rename to a remote (host, path) entry (SSH `user@host` or
// `wsl:<distro>`); without `host` the legacy local-only match is used and
// a remote entry sharing the same path string is never touched.
func (h *Handler) HandleRenameProject(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}
	var body struct {
		Path string `json:"path"`
		Host string `json:"host"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := h.projects.RenameRef(projects.ProjectRef{Path: body.Path, Host: body.Host}, body.Name); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("rename project: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleUpdateRemoteProject updates a saved SSH/WSL project. The old host/path
// identifies the entry; the new structured target and path become its new
// identity. Existing terminal sessions for the old identity are invalidated
// immediately after the update commits, so they cannot reconnect to stale
// details and a failed update leaves them untouched.
func (h *Handler) HandleUpdateRemoteProject(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}
	var body struct {
		OldHost string `json:"old_host"`
		OldPath string `json:"old_path"`
		Path    string `json:"path"`
		Kind    string `json:"kind"`
		User    string `json:"user"`
		Host    string `json:"host"`
		Port    int    `json:"port"`
		Distro  string `json:"distro"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.OldHost == "" || body.OldPath == "" || body.Path == "" {
		writeError(w, http.StatusBadRequest, "old_host, old_path, and path are required")
		return
	}
	var target remote.Target
	switch body.Kind {
	case "ssh":
		target = remote.Target{Kind: remote.KindSSH, User: body.User, Host: body.Host, Port: body.Port}
	case "wsl":
		target = remote.Target{Kind: remote.KindWSL, Distro: body.Distro, Port: body.Port}
	default:
		writeError(w, http.StatusBadRequest, "kind must be ssh or wsl")
		return
	}
	if err := target.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.remoteProjectMu.Lock()
	defer h.remoteProjectMu.Unlock()
	updated, err := h.projects.UpdateRemote(projects.ProjectRef{Host: body.OldHost, Path: body.OldPath}, target, body.Path)
	if err != nil {
		if strings.Contains(err.Error(), "already exists") {
			writeError(w, http.StatusConflict, err.Error())
		} else if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
		} else {
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if h.terminalSessions != nil {
		oldProject := body.OldHost + ":" + body.OldPath
		for _, session := range h.terminalSessions.invalidateProject(oldProject) {
			session.kill()
		}
	}
	writeJSON(w, http.StatusOK, updated)
}

// HandleReorderProjects sets the manual sort order for all projects.
// Accepts either the legacy `{paths: [...]}` (local entries, cleaned) or
// the scoped `{projects: [{path, host?}, ...]}` form, which orders remote
// entries by (host, path) identity so the same path on two hosts (or local
// vs remote) keeps its own position. Remote paths are never Cleaned.
func (h *Handler) HandleReorderProjects(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}
	var body struct {
		Paths    []string `json:"paths"`
		Projects []struct {
			Path string `json:"path"`
			Host string `json:"host"`
		} `json:"projects"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if len(body.Projects) > 0 {
		refs := make([]projects.ProjectRef, 0, len(body.Projects))
		for _, p := range body.Projects {
			if p.Path == "" {
				writeError(w, http.StatusBadRequest, "projects entries require path")
				return
			}
			refs = append(refs, projects.ProjectRef{Path: p.Path, Host: p.Host})
		}
		if err := h.projects.ReorderRefs(refs); err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("reorder projects: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if len(body.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "paths is required")
		return
	}
	if err := h.projects.Reorder(body.Paths); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("reorder projects: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleSetProjectGroup assigns a project to a group (or clears it). Pass
// `host` to scope the move to a remote (host, path) entry; without `host`
// the legacy local-only match is used.
func (h *Handler) HandleSetProjectGroup(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}
	var body struct {
		Path  string `json:"path"`
		Host  string `json:"host"`
		Group string `json:"group"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if err := h.projects.SetGroupRef(projects.ProjectRef{Path: body.Path, Host: body.Host}, body.Group); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("set group: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleSetProjectProfile binds a project (local, or remote when host is set) to a config profile ("" clears).
func (h *Handler) HandleSetProjectProfile(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		writeError(w, http.StatusInternalServerError, "project store not available")
		return
	}
	var body struct {
		Path    string `json:"path"`
		Host    string `json:"host"`
		Profile string `json:"profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	profile := strings.TrimSpace(body.Profile)
	if profile != "" {
		if err := config.ValidateProfileName(profile); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, ok := config.GetProfile(profile); !ok {
			writeError(w, http.StatusNotFound, "profile not found")
			return
		}
	}
	if err := h.projects.SetProfileRef(projects.ProjectRef{Path: body.Path, Host: body.Host}, profile); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("set profile: %v", err))
		return
	}
	if h.bus != nil {
		// Reuse the existing `profile.changed` channel: the SPA already
		// subscribes to it, and `action` distinguishes a project binding from a
		// profile CRUD event. A dedicated name would have no subscriber.
		h.bus.Publish("profile.changed", "", "", map[string]string{
			"action":  "project_bound",
			"path":    body.Path,
			"host":    body.Host,
			"profile": profile,
		})
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ── Group endpoints ────────────────────────────────────────────────────────

// HandleListGroups returns all project groups.
func (h *Handler) HandleListGroups(w http.ResponseWriter, _ *http.Request) {
	if h.projectGroups == nil {
		writeJSON(w, http.StatusOK, []projects.ProjectGroup{})
		return
	}
	groups := h.projectGroups.ListGroups()
	if groups == nil {
		groups = []projects.ProjectGroup{}
	}
	writeJSON(w, http.StatusOK, groups)
}

// HandleCreateGroup creates a new project group.
func (h *Handler) HandleCreateGroup(w http.ResponseWriter, r *http.Request) {
	if h.projectGroups == nil {
		writeError(w, http.StatusInternalServerError, "group store not available")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := h.projectGroups.CreateGroup(body.Name); err != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("create group: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleDeleteGroup removes a group and ungroups its projects.
func (h *Handler) HandleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	if h.projectGroups == nil {
		writeError(w, http.StatusInternalServerError, "group store not available")
		return
	}
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	// Ungroup all projects in this group.
	if h.projects != nil {
		for _, p := range h.projects.List() {
			if p.Group == name {
				_ = h.projects.SetGroupRef(projects.ProjectRef{Path: p.Path, Host: p.Host}, "")
			}
		}
	}
	if err := h.projectGroups.DeleteGroup(name); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("delete group: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleRenameGroup changes the name of a group.
func (h *Handler) HandleRenameGroup(w http.ResponseWriter, r *http.Request) {
	if h.projectGroups == nil {
		writeError(w, http.StatusInternalServerError, "group store not available")
		return
	}
	var body struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.OldName == "" {
		writeError(w, http.StatusBadRequest, "old_name is required")
		return
	}
	if body.NewName == "" {
		writeError(w, http.StatusBadRequest, "new_name is required")
		return
	}
	projs, err := h.projectGroups.RenameGroup(body.OldName, body.NewName, h.projects)
	if err != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("rename group: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, projs)
}

// HandleReorderGroups sets the order for all groups.
func (h *Handler) HandleReorderGroups(w http.ResponseWriter, r *http.Request) {
	if h.projectGroups == nil {
		writeError(w, http.StatusInternalServerError, "group store not available")
		return
	}
	var body struct {
		Names []string `json:"names"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if len(body.Names) == 0 {
		writeError(w, http.StatusBadRequest, "names is required")
		return
	}
	if err := h.projectGroups.ReorderGroups(body.Names); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("reorder groups: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleSetGroupCollapsed toggles the collapsed state of a group.
func (h *Handler) HandleSetGroupCollapsed(w http.ResponseWriter, r *http.Request) {
	if h.projectGroups == nil {
		writeError(w, http.StatusInternalServerError, "group store not available")
		return
	}
	var body struct {
		Name      string `json:"name"`
		Collapsed bool   `json:"collapsed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid request: %v", err))
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := h.projectGroups.SetCollapsed(body.Name, body.Collapsed); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("set collapsed: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
