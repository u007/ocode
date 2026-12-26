package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/redact"
)

// Read-only project and session tools served on the peer socket to an outside
// agent (`ocode mcp serve`). Each one reads; none writes, and none calls a
// mutation handler. Every tool takes exactly one scope: a session_id (checked as
// the Pulse tools check it) or a registered project. Nothing here reads outside
// the project root and that project's extra allowed directories.
const (
	peerToolSessionTodo    = "session_todo"
	peerToolSessionChanges = "session_changes"
	peerToolLSPStatus      = "lsp_status"
	peerToolLSPDiagnostics = "lsp_diagnostics"
	peerToolListFiles      = "list_files"
	peerToolReadFile       = "read_file"
	peerToolGitStatus      = "git_status"
	peerToolGitDiff        = "git_diff"
	peerToolGitLog         = "git_log"
	peerToolGitShow        = "git_show"
	peerToolSessionState   = "session_state"
)

// peerReadTools is the dispatch table: the tool name to its handler. A tool is
// served only if it is listed here, so adding one is a deliberate change.
var peerReadTools = map[string]func(*Handler, json.RawMessage) (string, error){
	peerToolSessionTodo:    (*Handler).peerSessionTodo,
	peerToolSessionChanges: (*Handler).peerSessionChanges,
	peerToolLSPStatus:      (*Handler).peerLSPStatus,
	peerToolLSPDiagnostics: (*Handler).peerLSPDiagnostics,
	peerToolListFiles:      (*Handler).peerListFiles,
	peerToolReadFile:       (*Handler).peerReadFile,
	peerToolGitStatus:      (*Handler).peerGitStatus,
	peerToolGitDiff:        (*Handler).peerGitDiff,
	peerToolGitLog:         (*Handler).peerGitLog,
	peerToolGitShow:        (*Handler).peerGitShow,
	peerToolSessionState:   (*Handler).peerSessionState,
}

const (
	// peerReadTextMaxBytes caps the text one read tool returns: a file window,
	// or the patch text of a diff. Socket replies are not size-limited on the
	// client side, so the cap is the only bound.
	peerReadTextMaxBytes = 256 << 10
	// peerReadFileMaxBytes refuses a file too large to read through the socket.
	// The file is redacted whole before it is windowed, so it is read whole.
	peerReadFileMaxBytes = 8 << 20
	// peerBinarySniffBytes is how much of a file is checked for NUL bytes.
	peerBinarySniffBytes = 8 << 10
	// peerReadLineMaxRunes clips one returned line of a file window.
	peerReadLineMaxRunes = 2000

	peerFilesDefaultLimit   = 200
	peerFilesMaxLimit       = 500
	peerChangesDefaultLimit = 50
	peerChangesMaxLimit     = 200
	peerReadLinesDefault    = 2000
	peerReadLinesMax        = 5000
	peerGitLogDefaultLimit  = 50
	peerGitLogMaxLimit      = 200
)

// peerHiddenDirs are directories no read tool returns. .velo is hard-excluded
// from every file surface (CLAUDE.md), and .git holds remote URLs and
// credentials.
var peerHiddenDirs = map[string]bool{veloStoreDirName: true, ".git": true}

// peerReadTool runs one read-only tool. A non-empty host is refused, as it is
// for every peer tool. Access (mcp_access_enabled) is checked by CallTool first.
func (h *Handler) peerReadTool(tool string, raw json.RawMessage) (string, error) {
	var target struct {
		Host string `json:"host"`
	}
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &target); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if target.Host != "" {
		return "", errors.New("host is not accepted: the peer socket acts only on this server's own sessions")
	}
	return peerReadTools[tool](h, raw)
}

// peerReadRoot resolves what a read tool acts on. Exactly one of session_id or
// project is given. A session must pass sessionCommTargetAllowed (the same
// checks as the Pulse tools); a project must be an exact registered root.
func (h *Handler) peerReadRoot(sessionID, project string) (string, error) {
	var root string
	switch {
	case sessionID != "" && project != "":
		return "", errors.New("give session_id or project, not both")
	case sessionID != "":
		if err := h.sessionCommTargetAllowed("", sessionID); err != nil {
			return "", err
		}
		entry, err := h.sessions.Resolve(sessionID)
		if err != nil || entry == nil {
			return "", fmt.Errorf("session %q not found", sessionID)
		}
		root = entry.ProjectRoot
		if root == "" {
			return "", fmt.Errorf("session %q has no project root", sessionID)
		}
	case project != "":
		for _, r := range h.peerRegisteredRoots() {
			if r == project {
				root = r
			}
		}
		if root == "" {
			return "", fmt.Errorf("project %q is not a registered project root", project)
		}
	default:
		return "", errors.New("session_id or project is required")
	}
	if root == "" {
		return "", errors.New("the project has no root directory")
	}
	return root, nil
}

// peerStateSession is the per-session part of session_state: the values the web
// sidebar shows for one chat.
type peerStateSession struct {
	MainModel           string   `json:"main_model"`
	ThinkingLevel       string   `json:"thinking_level"`
	PermissionMode      string   `json:"permission_mode"`
	AdvisorModel        string   `json:"advisor_model"`
	AdvisorEnabled      bool     `json:"advisor_enabled"`
	AdvisorCheckpoints  []string `json:"advisor_checkpoints"`
	AutoContinueEnabled bool     `json:"auto_continue_enabled"`
}

// peerStateSkill is one skill of the project layer, with its effective state.
type peerStateSkill struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// peerStateProject is the project part of session_state.
type peerStateProject struct {
	ExtraAllowedPaths []string         `json:"extra_allowed_paths"`
	Skills            []peerStateSkill `json:"skills"`
}

// peerStateGlobal is the global part of session_state: the settings the sidebar
// reads from the config, one named field each.
type peerStateGlobal struct {
	SmallModel            string `json:"small_model"`
	SmallModelEnabled     bool   `json:"small_model_enabled"`
	ExplorerModel         string `json:"explorer_model"`
	ExplorerModelEnabled  bool   `json:"explorer_model_enabled"`
	ContextModel          string `json:"context_model"`
	ContextModelEnabled   bool   `json:"context_model_enabled"`
	AutoPermissionEnabled bool   `json:"auto_permission_enabled"`
	PermissionModel       string `json:"permission_model"`
	SpeechSummaryModel    string `json:"speech_summary_model"`
	SpeechSummaryEnabled  bool   `json:"speech_summary_enabled"`
	DiscoveryEnabled      bool   `json:"discovery_enabled"`
	AutoContinueModel     string `json:"auto_continue_model"`
}

// peerStateView is the whole session_state reply. It is a plain object: the
// session part is present only for a session_id, and every list is sorted.
type peerStateView struct {
	SessionID       string            `json:"session_id,omitempty"`
	Project         string            `json:"project"`
	Session         *peerStateSession `json:"session,omitempty"`
	ProjectSettings peerStateProject  `json:"project_settings"`
	Global          peerStateGlobal   `json:"global"`
}

// peerModelFlag is the {model, enabled} body of the purpose, judge and
// permission GET handlers.
type peerModelFlag struct {
	Model   string `json:"model"`
	Enabled bool   `json:"enabled"`
}

// peerSessionState is the read tool session_state. It is an allowlist by
// construction: each value comes from the sidebar's own read (a per-session
// helper or a GET handler, run in-process) and is copied into a typed field by
// name. The config is never serialised, so no API key or token can reach the
// reply. It does not use the session status endpoint, which warms the project's
// language servers as a side effect; this tool only reads.
func (h *Handler) peerSessionState(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID *string `json:"session_id"`
		Project   *string `json:"project"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	sessionID, project, err := peerScopeArgs(args.SessionID, args.Project)
	if err != nil {
		return "", err
	}
	root, err := h.peerReadRoot(sessionID, project)
	if err != nil {
		return "", err
	}
	view := peerStateView{SessionID: sessionID, Project: root}
	if sessionID != "" {
		sess, err := h.peerStateSessionOf(sessionID)
		if err != nil {
			return "", err
		}
		view.Session = &sess
	}
	if view.ProjectSettings, err = h.peerStateProjectOf(root, sessionID); err != nil {
		return "", err
	}
	if view.Global, err = h.peerStateGlobalOf(); err != nil {
		return "", err
	}
	b, err := marshalPulse(view)
	if err != nil {
		return "", fmt.Errorf("encode session state: %w", err)
	}
	return string(b), nil
}

// peerStateSessionOf reads one session's values with the helpers the status
// snapshot uses, so the answer matches the sidebar.
func (h *Handler) peerStateSessionOf(id string) (peerStateSession, error) {
	var snap TUIStatus
	snap.MainModel = h.effectiveSessionModel(id)
	// A bridged TUI session shows its own live model, as the status snapshot does.
	if rc := h.RCBridge(); rc != nil && rc.SessionID == id {
		if live := rc.TUIStatus(); live.MainModel != "" {
			snap.MainModel = live.MainModel
		}
	}
	h.applySessionPermissionFields(&snap, id)
	h.applySessionThinkingBudget(&snap, id)
	h.applySessionAdvisorFields(&snap, id)
	h.applySessionAutoContinueFields(&snap, id)
	checkpoints := append([]string{}, snap.AdvisorCheckpoints...)
	sort.Strings(checkpoints)
	return peerStateSession{
		MainModel:           snap.MainModel,
		ThinkingLevel:       config.ThinkingBudgetLabels[config.ThinkingLevelIndexForBudget(snap.ThinkingBudget)],
		PermissionMode:      snap.PermissionMode,
		AdvisorModel:        snap.AdvisorModel,
		AdvisorEnabled:      snap.AdvisorEnabled,
		AdvisorCheckpoints:  checkpoints,
		AutoContinueEnabled: snap.AutoContinueOn,
	}, nil
}

// peerStateProjectOf reads a project's extra allowed paths and its skills. The
// skills are the project layer, the same list the sidebar shows (session_id is
// passed as the sidebar passes it, so the session's root is the one read).
func (h *Handler) peerStateProjectOf(root, sessionID string) (peerStateProject, error) {
	extra, err := h.projectExtraAllowedPaths(root)
	if err != nil {
		return peerStateProject{}, fmt.Errorf("read extra allowed paths of %s: %w", root, err)
	}
	out := peerStateProject{ExtraAllowedPaths: append([]string{}, extra...)}
	sort.Strings(out.ExtraAllowedPaths)

	q := url.Values{"path": {root}}
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	var list struct {
		Skills []peerStateSkill `json:"skills"`
	}
	if err := peerGetJSON("/api/skills/manage?"+q.Encode(), h.HandleListManageableSkills, &list); err != nil {
		return peerStateProject{}, err
	}
	out.Skills = append([]peerStateSkill{}, list.Skills...)
	sort.SliceStable(out.Skills, func(i, j int) bool { return out.Skills[i].Name < out.Skills[j].Name })
	return out, nil
}

// peerStateGlobalOf reads the global settings through the sidebar's GET handlers.
func (h *Handler) peerStateGlobalOf() (peerStateGlobal, error) {
	var small, explorer, context, perm, speech, autoc peerModelFlag
	var discovery struct {
		Enabled bool `json:"enabled"`
	}
	reads := []struct {
		target string
		call   func(w http.ResponseWriter, r *http.Request)
		dst    any
	}{
		{"/api/config/small-model", h.HandleGetSmallModel, &small},
		{"/api/config/explorer-model", h.HandleGetExplorerModel, &explorer},
		{"/api/config/context-model", h.HandleGetContextModel, &context},
		{"/api/config/permission-model", h.HandleGetPermissionModel, &perm},
		{"/api/config/ocode/speech-summary", h.HandleGetSpeechSummaryConfig, &speech},
		{"/api/config/ocode/autocontinue", h.HandleGetAutoContinue, &autoc},
		{"/api/config/ocode/discovery", h.HandleGetDiscoveryConfig, &discovery},
	}
	for _, rd := range reads {
		if err := peerGetJSON(rd.target, rd.call, rd.dst); err != nil {
			return peerStateGlobal{}, err
		}
	}
	return peerStateGlobal{
		SmallModel:            small.Model,
		SmallModelEnabled:     small.Enabled,
		ExplorerModel:         explorer.Model,
		ExplorerModelEnabled:  explorer.Enabled,
		ContextModel:          context.Model,
		ContextModelEnabled:   context.Enabled,
		AutoPermissionEnabled: perm.Enabled,
		PermissionModel:       perm.Model,
		SpeechSummaryModel:    speech.Model,
		SpeechSummaryEnabled:  speech.Enabled,
		DiscoveryEnabled:      discovery.Enabled,
		AutoContinueModel:     autoc.Model,
	}, nil
}

// peerGetJSON runs one GET handler in-process and decodes its body into dst. A
// refusal (400 and above) is an error.
func peerGetJSON(target string, call func(w http.ResponseWriter, r *http.Request), dst any) error {
	path, _, _ := strings.Cut(target, "?")
	raw, err := pulseCall(http.MethodGet, target, nil, call)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// peerReadRoots returns the directories a file read may land in: the project
// root first, then that project's extra allowed paths. An unreadable extra list
// fails the call; it never reads as "no extra paths".
func (h *Handler) peerReadRoots(root string) ([]string, error) {
	extra, err := h.projectExtraAllowedPaths(root)
	if err != nil {
		return nil, fmt.Errorf("read extra allowed paths of %s: %w", root, err)
	}
	roots := []string{root}
	for _, p := range extra {
		if !filepath.IsAbs(p) {
			log.Printf("peer tools: ignoring relative extra allowed path %q of %s", p, root)
			continue
		}
		roots = append(roots, p)
	}
	return roots, nil
}

// peerHiddenName reports whether one path component names a hidden directory.
// The compare is case-insensitive: macOS and Windows filesystems resolve ".GIT"
// to the same directory as ".git".
func peerHiddenName(name string) bool {
	for hidden := range peerHiddenDirs {
		if strings.EqualFold(name, hidden) {
			return true
		}
	}
	return false
}

// peerHiddenPath reports whether a relative path passes through a hidden directory.
func peerHiddenPath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if peerHiddenName(part) {
			return true
		}
	}
	return false
}

// peerResolvePath resolves rel to a real path inside one of roots. A relative
// rel is joined to roots[0]. Symlinks are followed before the check, so a link
// that leaves the root is refused. A ".." component, a hidden directory, and a
// path that does not exist are all refused.
func peerResolvePath(rel string, roots []string) (string, error) {
	if containsDotDot(rel) {
		return "", errors.New("path may not contain ..")
	}
	if peerHiddenPath(rel) {
		return "", fmt.Errorf("path %q is not readable through the peer socket", rel)
	}
	candidate := rel
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(roots[0], candidate)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("path %q: %w", rel, err)
	}
	for _, root := range roots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue // a root that cannot be resolved admits nothing
		}
		inside, err := filepath.Rel(realRoot, resolved)
		if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			continue
		}
		if peerHiddenPath(inside) {
			return "", fmt.Errorf("path %q is not readable through the peer socket", rel)
		}
		return resolved, nil
	}
	return "", fmt.Errorf("path %q is outside the project root and its extra allowed directories", rel)
}

// peerInsideLexically reports whether abs is inside one of roots without
// resolving symlinks, for a path that no longer exists (a deleted file has no
// symlink to follow). Hidden directories are refused.
func peerInsideLexically(abs string, roots []string) bool {
	for _, root := range roots {
		if !containedLexical(abs, root) {
			continue
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			continue
		}
		return !peerHiddenPath(rel)
	}
	return false
}

// peerGitPathArg refuses a git path argument that git could read as an option
// or pathspec magic, an absolute path, a ".." component, or a hidden directory.
func peerGitPathArg(p string) error {
	if p == "" {
		return nil
	}
	if strings.HasPrefix(p, "-") || strings.HasPrefix(p, ":") || filepath.IsAbs(p) ||
		containsDotDot(p) || peerHiddenPath(p) {
		return fmt.Errorf("path %q is not a repository-relative path", p)
	}
	return nil
}

// peerRequireRepo returns an error unless root is inside a git repository.
// gitStatusForDir reports a non-repo as IsRepo=false with no error, and the
// diff and log helpers read that as an empty result, so the check is explicit.
func peerRequireRepo(root string) error {
	st, err := gitStatusForDir(root)
	if err != nil {
		return err
	}
	if !st.IsRepo {
		return fmt.Errorf("%s is not a git repository", root)
	}
	return nil
}

// peerJSON encodes a tool result.
func peerJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return string(b), nil
}

// peerCapText cuts s to at most limit bytes, on a rune boundary.
func peerCapText(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// redactPeerFileText masks secrets in file bytes before they leave the machine.
// It uses the file-content mode (known secret formats, no keyword heuristics),
// the mode redactFileText uses for file content. A detector panic is an error,
// and the raw text is never returned.
func redactPeerFileText(text string) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", fmt.Errorf("redaction failed, file content withheld: %v", r)
		}
	}()
	spans := redact.DetectSecrets(text, nil, redact.DetectOpts{FileContent: true})
	return peerMaskSpans(text, spans), nil
}

// peerMaskSpans replaces each secret span with one marker and keeps the
// span's newlines, so the line numbers of the returned text match the file.
// Overlapping spans are merged.
func peerMaskSpans(text string, spans []redact.Span) string {
	sorted := append([]redact.Span(nil), spans...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	var b strings.Builder
	cursor := 0
	for _, s := range sorted {
		start, end := max(s.Start, 0), min(s.End, len(text))
		start = max(start, cursor)
		if start >= end {
			continue
		}
		b.WriteString(text[cursor:start])
		b.WriteString("[REDACTED:" + s.Kind + "]")
		b.WriteString(strings.Repeat("\n", strings.Count(text[start:end], "\n")))
		cursor = end
	}
	b.WriteString(text[cursor:])
	return b.String()
}

// peerFitItems keeps the leading items whose JSON encodings fit in budget bytes,
// each item costing its encoding plus one separator. It returns the kept items,
// the bytes they use and whether any item was dropped. A nil list is returned as
// an empty one, so the JSON stays an array.
func peerFitItems[T any](items []T, budget int) ([]T, int, bool, error) {
	if items == nil {
		return []T{}, 0, false, nil
	}
	used := 0
	for i, it := range items {
		b, err := json.Marshal(it)
		if err != nil {
			return nil, 0, false, fmt.Errorf("encode result: %w", err)
		}
		if used+len(b)+1 > budget {
			return items[:i], used, true, nil
		}
		used += len(b) + 1
	}
	return items, used, false, nil
}

// peerRedactAndCapFiles redacts each patch, then keeps files until the byte
// budget is spent. The last file that fits is cut on a rune boundary.
func peerRedactAndCapFiles(files []GitDiffFile) ([]GitDiffFile, bool, error) {
	out := make([]GitDiffFile, 0, len(files))
	budget := peerReadTextMaxBytes
	for _, f := range files {
		patch, err := redactPeerFileText(f.Patch)
		if err != nil {
			return nil, false, err
		}
		if len(patch) > budget {
			f.Patch, _ = peerCapText(patch, budget)
			return append(out, f), true, nil
		}
		budget -= len(patch)
		f.Patch = patch
		out = append(out, f)
	}
	return out, false, nil
}

// peerSessionTodo returns the full plan of one session: every item, the done
// and total counts and the current item. A session without a plan gets an empty
// plan, not an error.
func (h *Handler) peerSessionTodo(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID string `json:"session_id"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	id := strings.TrimSpace(args.SessionID)
	if id == "" {
		return "", errors.New("session_id is required")
	}
	root, err := h.peerReadRoot(id, "")
	if err != nil {
		return "", err
	}
	ev, found, err := readTodoUpdatedEvent(root, id)
	if err != nil {
		return "", fmt.Errorf("read todo plan of %s: %w", id, err)
	}
	if !found {
		ev = TodoUpdatedEvent{SessionID: id, Items: []TodoUpdatedItem{}}
	}
	return peerJSON(ev)
}

// peerSessionChanges lists the files a session changed, sorted by path and
// paginated. With path, it returns the unified diff of that one file against
// the session's first backup.
func (h *Handler) peerSessionChanges(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Path      string `json:"path"`
		peerPage
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	id := strings.TrimSpace(args.SessionID)
	if id == "" {
		return "", errors.New("session_id is required")
	}
	limit, offset, err := args.resolve(peerChangesDefaultLimit, peerChangesMaxLimit)
	if err != nil {
		return "", err
	}
	root, err := h.peerReadRoot(id, "")
	if err != nil {
		return "", err
	}
	if args.Path != "" {
		return h.peerChangeDiff(id, root, args.Path)
	}
	list := h.changesSnapshot(id)
	sort.SliceStable(list, func(i, j int) bool { return list[i].OriginalPath < list[j].OriginalPath })
	start, end := peerPageBounds(len(list), limit, offset)
	page := make([]fileChangeDTO, 0, end-start)
	for _, c := range list[start:end] {
		// The last bash command is user-typed text and can carry a secret.
		cmd, err := redactLogText(c.LastBashCommand)
		if err != nil {
			return "", err
		}
		c.LastBashCommand = cmd
		page = append(page, c)
	}
	kept, _, truncated, err := peerFitItems(page, peerReadTextMaxBytes)
	if err != nil {
		return "", err
	}
	return peerJSON(struct {
		Changes   []fileChangeDTO `json:"changes"`
		Total     int             `json:"total"`
		Truncated bool            `json:"truncated"`
	}{Changes: kept, Total: len(list), Truncated: truncated})
}

// peerChangeDiff renders the diff of one file in the session's change list.
// The path must be one the session recorded and must be inside the project
// root or its extra allowed directories.
func (h *Handler) peerChangeDiff(id, root, path string) (string, error) {
	if containsDotDot(path) {
		return "", errors.New("path may not contain ..")
	}
	roots, err := h.peerReadRoots(root)
	if err != nil {
		return "", err
	}
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = filepath.Clean(abs)
	list := h.changesSnapshot(id)
	var found *fileChangeDTO
	for i := range list {
		if filepath.Clean(list[i].OriginalPath) == abs {
			found = &list[i]
			break
		}
	}
	if found == nil {
		return "", fmt.Errorf("path %q is not in the session's change list", path)
	}
	if _, statErr := os.Lstat(abs); statErr == nil {
		if _, err := peerResolvePath(abs, roots); err != nil {
			return "", err
		}
	} else if !peerInsideLexically(abs, roots) {
		return "", fmt.Errorf("path %q is outside the project root and its extra allowed directories", path)
	}
	patch, err := changes.RenderDiff(found.FirstBackupPath, abs)
	if err != nil {
		return "", fmt.Errorf("render diff: %w", err)
	}
	clean, err := redactPeerFileText(patch)
	if err != nil {
		return "", err
	}
	capped, truncated := peerCapText(clean, peerReadTextMaxBytes)
	return peerJSON(struct {
		Path      string `json:"path"`
		Patch     string `json:"patch"`
		Truncated bool   `json:"truncated"`
	}{Path: path, Patch: capped, Truncated: truncated})
}

// peerLSPStatus lists the language servers of one project, or of every
// registered project when none is named. It never starts a server.
func (h *Handler) peerLSPStatus(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	all := h.collectLSPStatuses()
	servers := []LSPStatus{}
	if args.Project != "" {
		root, err := h.peerReadRoot("", args.Project)
		if err != nil {
			return "", err
		}
		servers = append(servers, filterLSPStatusesByRoot(all, root)...)
	} else {
		keys := map[string]bool{}
		for _, r := range h.peerRegisteredRoots() {
			keys[lspProjectRootKey(r)] = true
		}
		for _, s := range all {
			if keys[lspProjectRootKey(s.Root)] {
				servers = append(servers, s)
			}
		}
	}
	return peerJSON(struct {
		Servers []LSPStatus `json:"servers"`
	}{Servers: servers})
}

// peerLSPManager returns the language-server manager already running for root,
// or nil. Unlike lspManagerFor it never creates one: a read must not start
// language servers.
func (h *Handler) peerLSPManager(root string) *lsp.Manager {
	h.lspMu.Lock()
	defer h.lspMu.Unlock()
	return h.lspMgrs[canonicalLSPProjectRoot(root)]
}

// peerDiagnostic is one diagnostic of a file, with 1-based line and column.
type peerDiagnostic struct {
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Message  string `json:"message"`
	Code     string `json:"code,omitempty"`
	Source   string `json:"source,omitempty"`
	Server   string `json:"server,omitempty"`
}

// peerLSPDiagnostics returns the diagnostics of one file together with the
// state of its language servers, so an empty list from a cold or failed server
// is not read as "no problems". Only a file the language server has open has
// diagnostics.
func (h *Handler) peerLSPDiagnostics(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Project   string `json:"project"`
		Path      string `json:"path"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	if strings.TrimSpace(args.Path) == "" {
		return "", errors.New("path is required")
	}
	root, err := h.peerReadRoot(strings.TrimSpace(args.SessionID), args.Project)
	if err != nil {
		return "", err
	}
	roots, err := h.peerReadRoots(root)
	if err != nil {
		return "", err
	}
	resolved, err := peerResolvePath(args.Path, roots)
	if err != nil {
		return "", err
	}
	// The server may have opened the file under the resolved or the lexical
	// spelling, so both URIs are looked up.
	lexical := args.Path
	if !filepath.IsAbs(lexical) {
		lexical = filepath.Join(root, lexical)
	}
	var uris []string
	for _, p := range []string{resolved, lexical} {
		uri, err := lsp.AbsURI(p)
		if err != nil {
			return "", fmt.Errorf("file URI of %s: %w", p, err)
		}
		if !slices.Contains(uris, uri) {
			uris = append(uris, uri)
		}
	}

	diags := []peerDiagnostic{}
	note := ""
	mgr := h.peerLSPManager(root)
	var store *lsp.DiagnosticStore
	if mgr != nil {
		store = mgr.Diagnostics()
	}
	switch {
	case mgr == nil:
		note = "no language server is running for this project"
	case store == nil:
		note = "the language server has no diagnostics store"
	default:
		for _, uri := range uris {
			for _, d := range store.FilteredByURI(uri) {
				msg, err := redactLogText(d.Message)
				if err != nil {
					return "", err
				}
				diags = append(diags, peerDiagnostic{
					Severity: d.Severity.String(),
					Line:     d.Range.Start.Line + 1,
					Column:   d.Range.Start.Character + 1,
					Message:  msg,
					Code:     d.Code,
					Source:   d.Source,
					Server:   d.ServerCmd,
				})
			}
		}
	}
	return peerJSON(struct {
		Path        string           `json:"path"`
		Servers     []LSPStatus      `json:"servers"`
		Diagnostics []peerDiagnostic `json:"diagnostics"`
		Note        string           `json:"note,omitempty"`
	}{
		Path:        args.Path,
		Servers:     filterLSPStatusesByRoot(h.collectLSPStatuses(), root),
		Diagnostics: diags,
		Note:        note,
	})
}

// peerFileEntry is one row of a directory listing. Symlinks are reported as
// symlinks and never followed.
type peerFileEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size *int64 `json:"size,omitempty"`
}

// peerEntryType names a directory entry's kind without following a link.
func peerEntryType(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "dir"
	case m&fs.ModeSymlink != 0:
		return "symlink"
	case m.IsRegular():
		return "file"
	default:
		return "other"
	}
}

// peerListFiles lists one directory, sorted by name and paginated. Hidden
// directories are left out.
func (h *Handler) peerListFiles(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Project   string `json:"project"`
		Path      string `json:"path"`
		peerPage
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	limit, offset, err := args.resolve(peerFilesDefaultLimit, peerFilesMaxLimit)
	if err != nil {
		return "", err
	}
	root, err := h.peerReadRoot(strings.TrimSpace(args.SessionID), args.Project)
	if err != nil {
		return "", err
	}
	roots, err := h.peerReadRoots(root)
	if err != nil {
		return "", err
	}
	rel := args.Path
	if rel == "" {
		rel = "."
	}
	dir, err := peerResolvePath(rel, roots)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("list %q: %w", rel, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", rel)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("list %q: %w", rel, err)
	}
	visible := make([]fs.DirEntry, 0, len(entries))
	for _, e := range entries {
		if !peerHiddenName(e.Name()) {
			visible = append(visible, e)
		}
	}
	start, end := peerPageBounds(len(visible), limit, offset)
	out := struct {
		Path    string          `json:"path"`
		Entries []peerFileEntry `json:"entries"`
		Total   int             `json:"total"`
	}{Path: rel, Entries: []peerFileEntry{}, Total: len(visible)}
	for _, e := range visible[start:end] {
		ent := peerFileEntry{Name: e.Name(), Type: peerEntryType(e.Type())}
		if e.Type().IsRegular() {
			fi, err := e.Info()
			if err != nil {
				log.Printf("peer tools: list_files size of %s: %v", e.Name(), err)
			} else {
				size := fi.Size()
				ent.Size = &size
			}
		}
		out.Entries = append(out.Entries, ent)
	}
	return peerJSON(out)
}

// peerReadFile returns a line-numbered window of one text file. The whole file
// is redacted before the window is cut, so a secret that starts before the
// window is still masked. A binary file, a non-regular file and a file over
// peerReadFileMaxBytes are refused.
func (h *Handler) peerReadFile(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Project   string `json:"project"`
		Path      string `json:"path"`
		peerPage
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	if strings.TrimSpace(args.Path) == "" {
		return "", errors.New("path is required")
	}
	limit, offset, err := args.resolve(peerReadLinesDefault, peerReadLinesMax)
	if err != nil {
		return "", err
	}
	root, err := h.peerReadRoot(strings.TrimSpace(args.SessionID), args.Project)
	if err != nil {
		return "", err
	}
	roots, err := h.peerReadRoots(root)
	if err != nil {
		return "", err
	}
	file, err := peerResolvePath(args.Path, roots)
	if err != nil {
		return "", err
	}
	// A regular-file check comes before any open: opening a FIFO blocks.
	info, err := os.Stat(file)
	if err != nil {
		return "", fmt.Errorf("read %q: %w", args.Path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", args.Path)
	}
	if info.Size() > peerReadFileMaxBytes {
		return "", fmt.Errorf("%q is %d bytes; read_file takes files up to %d bytes", args.Path, info.Size(), peerReadFileMaxBytes)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read %q: %w", args.Path, err)
	}
	sniff := data
	if len(sniff) > peerBinarySniffBytes {
		sniff = sniff[:peerBinarySniffBytes]
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		return "", fmt.Errorf("%q is a binary file", args.Path)
	}
	text, err := redactPeerFileText(string(data))
	if err != nil {
		return "", err
	}
	lines := strings.Split(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	total := len(lines)
	start := min(offset, total)
	end := start
	truncated := false
	var b strings.Builder
	for i := start; i < total && i-start < limit; i++ {
		entry := fmt.Sprintf("%6d\t%s\n", i+1, peerClipRunes(lines[i], peerReadLineMaxRunes))
		if b.Len()+len(entry) > peerReadTextMaxBytes {
			truncated = true
			break
		}
		b.WriteString(entry)
		end = i + 1
	}
	return peerJSON(struct {
		Path       string `json:"path"`
		TotalLines int    `json:"total_lines"`
		FromLine   int    `json:"from_line"`
		ToLine     int    `json:"to_line"`
		HasMore    bool   `json:"has_more"`
		Truncated  bool   `json:"truncated"`
		Content    string `json:"content"`
	}{
		Path:       args.Path,
		TotalLines: total,
		FromLine:   start + 1,
		ToLine:     end,
		HasMore:    end < total,
		Truncated:  truncated,
		Content:    b.String(),
	})
}

// peerClipRunes shortens s to at most limit runes.
func peerClipRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// peerGitRoot returns the registered project a git tool reads.
func (h *Handler) peerGitRoot(project string) (string, error) {
	return h.peerReadRoot("", project)
}

// peerGitStatus returns the working-tree status of a project's repository.
func (h *Handler) peerGitStatus(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	root, err := h.peerGitRoot(args.Project)
	if err != nil {
		return "", err
	}
	st, err := gitStatusForDir(root)
	if err != nil {
		return "", err
	}
	// The file lists of a large change set are capped in total, changed first.
	changed, used, truncChanged, err := peerFitItems(st.ChangedFiles, peerReadTextMaxBytes)
	if err != nil {
		return "", err
	}
	staged, _, truncStaged, err := peerFitItems(st.StagedFiles, peerReadTextMaxBytes-used)
	if err != nil {
		return "", err
	}
	st.ChangedFiles, st.StagedFiles = changed, staged
	return peerJSON(struct {
		GitStatus
		Truncated bool `json:"truncated"`
	}{GitStatus: st, Truncated: truncChanged || truncStaged})
}

// peerGitDiff returns the diff of a project's repository: the index with
// staged, otherwise the working tree with untracked files. An untracked file
// that resolves outside the project is left out.
func (h *Handler) peerGitDiff(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		Path    string `json:"path"`
		Staged  bool   `json:"staged"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	root, err := h.peerGitRoot(args.Project)
	if err != nil {
		return "", err
	}
	if err := peerGitPathArg(args.Path); err != nil {
		return "", err
	}
	if err := peerRequireRepo(root); err != nil {
		return "", err
	}
	files := diffFilesForDir(root, args.Staged, args.Path)
	kept := make([]GitDiffFile, 0, len(files))
	for _, f := range files {
		if f.Status == "untracked" {
			if _, err := peerResolvePath(f.Path, []string{root}); err != nil {
				log.Printf("peer tools: git_diff leaves out untracked %s: %v", f.Path, err)
				continue
			}
		}
		kept = append(kept, f)
	}
	out, truncated, err := peerRedactAndCapFiles(kept)
	if err != nil {
		return "", err
	}
	return peerJSON(struct {
		Files     []GitDiffFile `json:"files"`
		Truncated bool          `json:"truncated"`
	}{Files: out, Truncated: truncated})
}

// peerGitLog returns one page of commit history, newest first, optionally only
// for commits that touch path.
func (h *Handler) peerGitLog(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		Path    string `json:"path"`
		peerPage
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	limit, offset, err := args.resolve(peerGitLogDefaultLimit, peerGitLogMaxLimit)
	if err != nil {
		return "", err
	}
	root, err := h.peerGitRoot(args.Project)
	if err != nil {
		return "", err
	}
	if err := peerGitPathArg(args.Path); err != nil {
		return "", err
	}
	if err := peerRequireRepo(root); err != nil {
		return "", err
	}
	argv := gitLogArgs(gitLogOptions{limit: limit, skip: offset})
	if args.Path != "" {
		argv = append(argv, "--", args.Path)
	}
	out, err := gitRunInDir(root, argv...)
	if err != nil {
		return "", fmt.Errorf("git log: %w", err)
	}
	commits, _, truncated, err := peerFitItems(parseGitLog(out), peerReadTextMaxBytes)
	if err != nil {
		return "", err
	}
	return peerJSON(struct {
		Commits   []GitCommit `json:"commits"`
		Truncated bool        `json:"truncated"`
	}{Commits: commits, Truncated: truncated})
}

// peerGitShow returns the diff of one commit. The revision is resolved to a
// commit id first, so it cannot name a range or an option.
func (h *Handler) peerGitShow(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		Commit  string `json:"commit"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	rev := strings.TrimSpace(args.Commit)
	if rev == "" || strings.HasPrefix(rev, "-") || strings.ContainsAny(rev, " \t\n:") {
		return "", errors.New("commit must be a single revision")
	}
	root, err := h.peerGitRoot(args.Project)
	if err != nil {
		return "", err
	}
	if err := peerRequireRepo(root); err != nil {
		return "", err
	}
	resolved, err := gitRunInDir(root, "rev-parse", "--verify", rev+"^{commit}")
	if err != nil || resolved == "" {
		return "", fmt.Errorf("unknown commit %q", rev)
	}
	out, err := gitRunInDir(root, "show", "--no-color", "--format=", resolved)
	if err != nil {
		return "", fmt.Errorf("git show: %w", err)
	}
	files, truncated, err := peerRedactAndCapFiles(parseUnifiedDiff(out))
	if err != nil {
		return "", err
	}
	return peerJSON(struct {
		Commit    string        `json:"commit"`
		Files     []GitDiffFile `json:"files"`
		Truncated bool          `json:"truncated"`
	}{Commit: resolved, Files: files, Truncated: truncated})
}
