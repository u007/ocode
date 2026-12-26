package server

import (
	"bytes"
	"context"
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

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/tool"
)

// Write tools served on the peer socket to an outside agent (`ocode mcp serve`).
// Most of them change something the web sidebar also changes, and run the
// sidebar's own HTTP handler in-process through pulseCall, so no setter logic is
// copied here. The handlers keep their own rules (the model prefix, the
// thinking-level labels, the skill layer, the registered-root checks). These
// wrappers add only the scope and the closed enum, and they fail closed: an
// error from a handler is returned to the caller, never turned into success.
// run_git is the exception: it runs a git command through the session's own
// bash tool (peerRunGit), so it takes the peer's ctx and name for the permission
// wait.
//
// None of these is in the Pulse allowlist. The agent-side guard that hides them
// from an agent started by ocode is in internal/mcpcli (agentHidden).
const (
	peerToolNewSession      = "new_session"
	peerToolSessionSetting  = "session_setting"
	peerToolExtraDirAdd     = "extra_dir_add"
	peerToolExtraDirRemove  = "extra_dir_remove"
	peerToolSkillSetEnabled = "skill_set_enabled"
	peerToolRunGit          = "run_git"
)

// peerWriteFunc is one write tool's handler. ctx bounds a permission wait, and
// from names the peer for the permission prompt's attribution.
type peerWriteFunc func(h *Handler, ctx context.Context, from string, raw json.RawMessage) (string, error)

// peerWriteTools is the dispatch table, the write-side twin of peerReadTools. A
// tool is served only if it is listed here.
var peerWriteTools = map[string]peerWriteFunc{
	peerToolNewSession:      peerNoCtx((*Handler).peerNewSession),
	peerToolSessionSetting:  peerNoCtx((*Handler).peerSessionSetting),
	peerToolExtraDirAdd:     peerNoCtx((*Handler).peerExtraDirAdd),
	peerToolExtraDirRemove:  peerNoCtx((*Handler).peerExtraDirRemove),
	peerToolSkillSetEnabled: peerNoCtx((*Handler).peerSkillSetEnabled),
	peerToolRunGit:          (*Handler).peerRunGit,
}

// peerNoCtx adapts a write tool that needs neither the peer's ctx nor its name.
func peerNoCtx(f func(*Handler, json.RawMessage) (string, error)) peerWriteFunc {
	return func(h *Handler, _ context.Context, _ string, raw json.RawMessage) (string, error) {
		return f(h, raw)
	}
}

// peerWriteTool runs one write tool. A non-empty host is refused, as it is for
// every peer tool. Access (mcp_access_enabled) is checked by CallTool first.
func (h *Handler) peerWriteTool(ctx context.Context, from, tool string, raw json.RawMessage) (string, error) {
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
	out, err := peerWriteTools[tool](h, ctx, from, raw)
	if err != nil {
		log.Printf("peer write %s refused or failed: %v", tool, err)
		return "", err
	}
	return out, nil
}

// peerRunGit runs one git command at the session's project root, through the
// session's own bash tool (Agent.PeerGitAction). The argv is checked first
// (peerctl.GitCommandFor); the session is then checked as a browser target is
// (live, not remote, approver, no pending ask, no running turn). No path or cwd
// is accepted: the directory is always the project root from peerReadRoot.
func (h *Handler) peerRunGit(ctx context.Context, from string, raw json.RawMessage) (string, error) {
	var args struct {
		SessionID *string  `json:"session_id"`
		Args      []string `json:"args"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	command, err := peerctl.GitCommandFor(args.Args)
	if err != nil {
		return "", err
	}
	sessionID, _, err := peerScopeArgs(args.SessionID, nil)
	if err != nil {
		return "", fmt.Errorf("run_git: %w", err)
	}
	if sessionID == "" {
		return "", errors.New("run_git: session_id is required")
	}
	root, err := h.peerReadRoot(sessionID, "")
	if err != nil {
		return "", fmt.Errorf("run_git: %w", err)
	}
	p := peerHost{h: h}
	s, err := p.Info(sessionID)
	if err != nil {
		return "", fmt.Errorf("run_git: %w", err)
	}
	// A remote project's files and git live on that host; this server must not
	// run git against its path.
	if host := h.projectHostFor(root); host != "" {
		return "", fmt.Errorf("run_git: project is served by remote host %s; its git runs there", host)
	}
	if err := peerctl.CheckGitTarget(s); err != nil {
		return "", err
	}
	as := h.lookupAgentSession(sessionID)
	if as == nil || as.agent == nil {
		return "", fmt.Errorf("session %s is not live here", sessionID)
	}
	out, err := as.agent.PeerGitAction(ctx, from, root, command)
	if err != nil {
		return "", err
	}
	return peerctl.CapGitResult(out), nil
}

// peerScopeArgs reads the optional session_id and project of a write tool. A
// field that is present must not be blank: a blank value must never turn a
// scoped write into a global one.
func peerScopeArgs(sessionID, project *string) (string, string, error) {
	var s, p string
	if sessionID != nil {
		if s = strings.TrimSpace(*sessionID); s == "" {
			return "", "", errors.New("session_id is blank")
		}
	}
	if project != nil {
		if p = strings.TrimSpace(*project); p == "" {
			return "", "", errors.New("project is blank")
		}
	}
	return s, p, nil
}

// peerNewSession starts a session in a registered project, through the Pulse
// session_new tool (pulseSessionNewTool). That tool checks the project again and
// starts the turn asynchronously.
func (h *Handler) peerNewSession(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		Content string `json:"content"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	root, err := h.peerReadRoot("", strings.TrimSpace(args.Project))
	if err != nil {
		return "", fmt.Errorf("new session: %w", err)
	}
	// The Pulse tool checks content == "", so a whitespace-only message would
	// start a session with an empty turn. Refuse it here, before anything runs.
	if strings.TrimSpace(args.Content) == "" {
		return "", errors.New("new session: content is required")
	}
	body, err := json.Marshal(map[string]string{"project_path": root, "content": args.Content})
	if err != nil {
		return "", fmt.Errorf("new session: encode request: %w", err)
	}
	out, err := h.pulseSessionNewTool(body)
	if err != nil {
		return "", fmt.Errorf("new session in %s: %w", root, err)
	}
	log.Printf("peer new_session: created a session in %s", root)
	return out, nil
}

// settingScope says how a setting is addressed.
type settingScope int

const (
	// settingSession needs a live session_id: the change is that session's only.
	settingSession settingScope = iota
	// settingSessionOptional takes an optional session_id. Given, the change is
	// that session's; absent, it is the handler's process-wide or global change.
	settingSessionOptional
	// settingGlobal takes no session_id; the handler does not accept one.
	settingGlobal
)

// settingValue is a validated value: text for the string settings, flag for the
// boolean ones.
type settingValue struct {
	text string
	flag bool
	// clear is set by a JSON null on a clearable setting (main_model).
	clear bool
}

type sessionSetting struct {
	scope   settingScope
	boolean bool
	enum    []string
	// clearable: a JSON null is the request to clear the setting, not an error.
	clearable bool
	// live: a given session_id must name a live agent. The handler acts on the
	// live agent only and reports success for a session it does not hold, so
	// the check is made here.
	live bool
	// apply runs the sidebar's handler for the setting. id is "" when the setting
	// is global or no session_id was given.
	apply func(h *Handler, id string, v settingValue) (json.RawMessage, error)
}

// sessionSettings is the closed enum of session_setting. Its names must match
// sessionSettingNames in internal/mcpcli; TestPeerWriteSettingsTable checks it.
var sessionSettings = map[string]sessionSetting{
	"main_model":              {scope: settingSession, clearable: true, apply: applyMainModel},
	"advisor_model":           {scope: settingSessionOptional, apply: applyAdvisorModel},
	"advisor_enabled":         {scope: settingSessionOptional, boolean: true, apply: applyAdvisorEnabled},
	"thinking_level":          {scope: settingSession, enum: []string{"off", "low", "med", "high", "xhigh", "max"}, apply: applyThinkingLevel},
	"permission_mode":         {scope: settingSession, enum: []string{"normal", "yolo", "locked", "sandbox"}, apply: applyPermissionMode},
	"small_model":             {scope: settingGlobal, apply: applySmallModel},
	"small_enabled":           {scope: settingGlobal, boolean: true, apply: applySmallEnabled},
	"auto_continue_enabled":   {scope: settingSessionOptional, boolean: true, apply: applyAutoContinueEnabled},
	"auto_continue_model":     {scope: settingGlobal, apply: applyAutoContinueModel},
	"auto_permission_enabled": {scope: settingGlobal, boolean: true, apply: applyAutoPermissionEnabled},
	"permission_model":        {scope: settingGlobal, apply: applyPermissionModel},
	"explorer_model":          {scope: settingGlobal, apply: applyExplorerModel},
	"explorer_enabled":        {scope: settingGlobal, boolean: true, apply: applyExplorerEnabled},
	"context_model":           {scope: settingGlobal, apply: applyContextModel},
	"context_enabled":         {scope: settingGlobal, boolean: true, apply: applyContextEnabled},
	"speech_summary_model":    {scope: settingGlobal, apply: applySpeechSummaryModel},
	"speech_summary_enabled":  {scope: settingGlobal, boolean: true, apply: applySpeechSummaryEnabled},
	"discovery_enabled":       {scope: settingGlobal, boolean: true, apply: applyDiscoveryEnabled},
	"agent":                   {scope: settingSession, live: true, apply: applyAgent},
}

func sortedSettingNames() []string {
	names := make([]string, 0, len(sessionSettings))
	for name := range sessionSettings {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// parseSettingValue checks the JSON value against the setting's type. A null,
// a blank string, or the wrong JSON type is refused before any handler runs.
func parseSettingValue(name string, spec sessionSetting, raw json.RawMessage) (settingValue, error) {
	trimmed := bytes.TrimSpace(raw)
	if string(trimmed) == "null" && spec.clearable {
		return settingValue{clear: true}, nil
	}
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return settingValue{}, fmt.Errorf("%s: value is required", name)
	}
	if spec.boolean {
		var b bool
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return settingValue{}, fmt.Errorf("%s: value must be true or false", name)
		}
		return settingValue{flag: b}, nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return settingValue{}, fmt.Errorf("%s: value must be a string", name)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return settingValue{}, fmt.Errorf("%s: value is required", name)
	}
	if spec.enum != nil {
		lower := strings.ToLower(s)
		if !slices.Contains(spec.enum, lower) {
			return settingValue{}, fmt.Errorf("%s: value must be one of %s, got %q", name, strings.Join(spec.enum, ", "), s)
		}
		s = lower
	}
	return settingValue{text: s}, nil
}

// peerSessionSetting changes one setting. Scope and value are checked here; the
// rest is the sidebar's handler. A session-only setting must be live on this
// server, because only a live agent takes a per-session change right away.
func (h *Handler) peerSessionSetting(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID *string         `json:"session_id"`
		Setting   string          `json:"setting"`
		Value     json.RawMessage `json:"value"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	name := strings.TrimSpace(args.Setting)
	spec, ok := sessionSettings[name]
	if !ok {
		return "", fmt.Errorf("unknown setting %q: use one of %s", name, strings.Join(sortedSettingNames(), ", "))
	}
	id := ""
	switch spec.scope {
	case settingGlobal:
		if args.SessionID != nil {
			return "", fmt.Errorf("%s is a global setting: session_id is not accepted", name)
		}
	case settingSession:
		if args.SessionID == nil {
			return "", fmt.Errorf("%s is set per session: session_id is required", name)
		}
		fallthrough
	case settingSessionOptional:
		if args.SessionID != nil {
			id = strings.TrimSpace(*args.SessionID)
			if id == "" {
				return "", fmt.Errorf("%s: session_id is blank", name)
			}
		}
	}
	v, err := parseSettingValue(name, spec, args.Value)
	if err != nil {
		return "", err
	}
	if id != "" {
		if err := h.sessionCommTargetAllowed("", id); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
	}
	if spec.scope == settingSession || (spec.live && id != "") {
		if as := h.lookupAgentSession(id); as == nil || as.agent == nil {
			return "", fmt.Errorf("%s: session %s is not live here: this setting applies to a live session", name, id)
		}
	}
	out, err := spec.apply(h, id, v)
	if err != nil {
		return "", fmt.Errorf("set %s (session %q): %w", name, id, err)
	}
	log.Printf("peer session_setting: set %s (session %q)", name, id)
	res := struct {
		Setting   string          `json:"setting"`
		SessionID string          `json:"session_id,omitempty"`
		Result    json.RawMessage `json:"result"`
	}{Setting: name, SessionID: id, Result: out}
	b, err := marshalPulse(res)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return string(b), nil
}

// The apply functions below each call one sidebar handler. They pass the body
// the web sends. The handler's response is returned as-is (it carries the
// effective value).

func applyMainModel(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	if v.clear {
		return pulseCall(http.MethodDelete, "/api/sessions/"+url.PathEscape(id)+"/model", nil,
			func(w http.ResponseWriter, r *http.Request) { h.HandleClearSessionModel(w, r, id) })
	}
	return pulseCall(http.MethodPut, "/api/sessions/"+url.PathEscape(id)+"/model",
		map[string]any{"model": v.text},
		func(w http.ResponseWriter, r *http.Request) { h.HandleSetSessionModel(w, r, id) })
}

// applyAdvisorModel splits "provider/model" into both fields. The handler only
// swaps the model when sent alone, so a qualified id must not go in as the
// model: that would keep the old provider in front of it.
func applyAdvisorModel(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	body := map[string]any{}
	if provider, model, qualified := strings.Cut(v.text, "/"); qualified {
		if provider == "" || model == "" {
			return nil, errors.New(`advisor_model must be a model id or "provider/model"`)
		}
		body["provider"] = provider
		body["model"] = model
	} else {
		body["model"] = v.text
	}
	if id != "" {
		body["session_id"] = id
	}
	return pulseCall(http.MethodPut, "/api/config/advisor", body, h.HandleSetAdvisor)
}

func applyAdvisorEnabled(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	body := map[string]any{"enabled": v.flag}
	if id != "" {
		body["session_id"] = id
	}
	return pulseCall(http.MethodPut, "/api/config/advisor-enabled", body, h.HandleSetAdvisorEnabled)
}

func applyThinkingLevel(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/sessions/"+url.PathEscape(id)+"/thinking-budget",
		map[string]any{"level": v.text},
		func(w http.ResponseWriter, r *http.Request) { h.HandleSetSessionThinkingBudget(w, r, id) })
}

func applyPermissionMode(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/permissions/mode",
		map[string]any{"mode": v.text, "session_id": id}, h.HandleSetPermissionMode)
}

func applySmallModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/small-model", map[string]any{"model": v.text}, h.HandleSetSmallModel)
}

func applySmallEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/small-model", map[string]any{"enabled": v.flag}, h.HandleSetSmallModel)
}

func applyAutoContinueEnabled(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	body := map[string]any{"enabled": v.flag}
	if id != "" {
		body["session_id"] = id
	}
	return pulseCall(http.MethodPut, "/api/config/ocode/autocontinue", body, h.HandleSetAutoContinue)
}

func applyAutoPermissionEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/permission-model", map[string]any{"enabled": v.flag}, h.HandleSetPermissionModel)
}

func applyPermissionModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/permission-model", map[string]any{"model": v.text}, h.HandleSetPermissionModel)
}

// purposeModelText checks the model value of a purpose setting. "auto" is the
// reset word the sidebar uses. Any other value must be a "provider/model" id, the
// rule HandleSetSessionModel applies, because a bare id cannot be resolved back
// to a provider.
func purposeModelText(name, text string) error {
	if text == "auto" || strings.Contains(text, "/") || strings.Contains(text, ":") {
		return nil
	}
	return fmt.Errorf(`%s must be a "provider/model" id or "auto", got %q`, name, text)
}

// applyExplorerModel and applyContextModel pass "auto" through: the handlers map
// it to the empty model. An empty model is a no-op there, so it is never sent.
func applyExplorerModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	if err := purposeModelText("explorer_model", v.text); err != nil {
		return nil, err
	}
	return pulseCall(http.MethodPut, "/api/config/explorer-model", map[string]any{"model": v.text}, h.HandleSetExplorerModel)
}

func applyExplorerEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/explorer-model", map[string]any{"enabled": v.flag}, h.HandleSetExplorerModel)
}

func applyContextModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	if err := purposeModelText("context_model", v.text); err != nil {
		return nil, err
	}
	return pulseCall(http.MethodPut, "/api/config/context-model", map[string]any{"model": v.text}, h.HandleSetContextModel)
}

func applyContextEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/context-model", map[string]any{"enabled": v.flag}, h.HandleSetContextModel)
}

// applyAutoContinueModel: "auto" clears the judge model, as the sidebar's clear
// does. The handler refuses an empty model that is not a clear.
func applyAutoContinueModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	if v.text == "auto" {
		return pulseCall(http.MethodPut, "/api/config/ocode/autocontinue", map[string]any{"clear": true}, h.HandleSetAutoContinue)
	}
	if err := purposeModelText("auto_continue_model", v.text); err != nil {
		return nil, err
	}
	return pulseCall(http.MethodPut, "/api/config/ocode/autocontinue", map[string]any{"model": v.text}, h.HandleSetAutoContinue)
}

// applySpeechSummaryModel: "auto" is sent as the empty model, which the handler
// stores as the cleared value (the pointer field is set, so it is not a no-op).
func applySpeechSummaryModel(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	model := v.text
	if model == "auto" {
		model = ""
	} else if err := purposeModelText("speech_summary_model", model); err != nil {
		return nil, err
	}
	return pulseCall(http.MethodPut, "/api/config/ocode/speech-summary", map[string]any{"model": model}, h.HandleSetSpeechSummaryConfig)
}

func applySpeechSummaryEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	return pulseCall(http.MethodPut, "/api/config/ocode/speech-summary", map[string]any{"enabled": v.flag}, h.HandleSetSpeechSummaryConfig)
}

// applyDiscoveryEnabled flips the discovery gate. The handler writes the whole
// discovery block, so the block is read first and only Enabled changes. It is
// read from disk, not from the server's copy: the TUI can change a field (pinned
// skills, for one) after this server loaded, and writing that copy back would
// undo the change.
func applyDiscoveryEnabled(h *Handler, _ string, v settingValue) (json.RawMessage, error) {
	ocfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		return nil, fmt.Errorf("read discovery config: %w", err)
	}
	if ocfg == nil {
		return nil, errors.New("read discovery config: no config loaded")
	}
	d := ocfg.Discovery
	body := discoveryConfigDTO{
		Enabled: v.flag, EmbeddingModel: d.EmbeddingModel, EmbeddingBackend: d.EmbeddingBackend,
		LocalModelStatus: d.LocalModelStatus, LocalServerURL: d.LocalServerURL,
		PinnedSkills: d.PinnedSkills, IgnorePaths: d.IgnorePaths,
	}
	return pulseCall(http.MethodPut, "/api/config/ocode/discovery", body, h.HandleSetDiscoveryConfig)
}

// applyAgent swaps the agent of a live session (in memory only, as the sidebar
// does). Without a session_id the handler validates the name and changes nothing.
func applyAgent(h *Handler, id string, v settingValue) (json.RawMessage, error) {
	body := map[string]any{"name": v.text}
	if id != "" {
		body["session_id"] = id
	}
	return pulseCall(http.MethodPut, "/api/config/agent", body, h.HandleSetAgent)
}

// peerExtraDirTarget reads the scope and path of an extra-directory tool. The
// project comes from the registered roots (peerReadRoot), and the handler is
// always given that exact root, so it never falls back to the server's default
// project.
func (h *Handler) peerExtraDirTarget(raw json.RawMessage) (string, string, error) {
	var args struct {
		SessionID *string `json:"session_id"`
		Project   *string `json:"project"`
		Path      string  `json:"path"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", "", err
	}
	p := strings.TrimSpace(args.Path)
	if p == "" {
		return "", "", errors.New("path is required")
	}
	sessionID, project, err := peerScopeArgs(args.SessionID, args.Project)
	if err != nil {
		return "", "", err
	}
	root, err := h.peerReadRoot(sessionID, project)
	if err != nil {
		return "", "", err
	}
	return root, p, nil
}

// peerExtraDirAdd adds one root with the single-root endpoint. The whole-list
// PUT is never used: it replaces every entry and erases the roots the sidebar
// did not send (docs/gotchas/sidebar-extra-dirs-whole-list-put-erases-roots.md).
func (h *Handler) peerExtraDirAdd(raw json.RawMessage) (string, error) {
	root, p, err := h.peerExtraDirTarget(raw)
	if err != nil {
		return "", err
	}
	p, err = extraDirRootOf(p)
	if err != nil {
		return "", err
	}
	out, err := pulseCall(http.MethodPost, "/api/config/ocode/paths/extra?"+url.Values{"project": {root}}.Encode(),
		map[string]any{"path": p}, h.HandleAddExtraDir)
	if err != nil {
		return "", fmt.Errorf("add extra dir %s to %s: %w", p, root, err)
	}
	log.Printf("peer extra_dir_add: %s to %s", p, root)
	return string(out), nil
}

// extraDirRootOf normalises an extra_dir_add path the way the allowed-roots
// check later will (tilde, clean, symlinks) and refuses a filesystem root ("/"
// or a Windows volume root), which would open the whole disk to the session's
// file tools. It returns the normalised path, which is what gets stored, so a
// raw "~/../.." cannot store a root. A relative path is refused before any
// Abs call, because Abs would resolve it against the server's cwd.
func extraDirRootOf(p string) (string, error) {
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "~") {
		return "", errors.New("path must be absolute")
	}
	n, ok := tool.NormalizeRootPath(p)
	if !ok {
		return "", fmt.Errorf("extra dir %s cannot be resolved", p)
	}
	if filepath.Dir(n) == n {
		return "", fmt.Errorf("refusing to add the filesystem root %s as an extra dir: pick a narrower directory", p)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	home, err = resolveExtraDirPath(home)
	if err != nil {
		return "", err
	}
	if pathWithin(home, n) {
		return "", fmt.Errorf("refusing %s: it is or contains your home directory", p)
	}
	protected, err := peerProtectedDirs(home)
	if err != nil {
		return "", err
	}
	for _, d := range protected {
		if pathWithin(n, d) {
			return "", fmt.Errorf("refusing %s: it is inside the protected directory %s", p, d)
		}
	}
	return n, nil
}

// peerProtectedDirs lists the directories an extra dir may not sit inside: the
// credential directories under home, ocode's own data and config dirs (they
// hold auth.json), and system directories. Each is symlink-resolved so it
// matches the resolved candidate.
func peerProtectedDirs(home string) ([]string, error) {
	dirs := []string{"/etc", "/private/etc", "/System", "/Library", "/usr", "/bin", "/sbin", "/boot", "/dev", "/proc", "/sys"}
	for _, rel := range []string{".ssh", ".aws", ".gnupg", ".config"} {
		dirs = append(dirs, filepath.Join(home, rel))
	}
	data, err := paths.GlobalDataDir()
	if err != nil {
		return nil, fmt.Errorf("resolve ocode data dir: %w", err)
	}
	cfg, err := paths.GlobalConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve ocode config dir: %w", err)
	}
	dirs = append(dirs, data, cfg)
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		r, err := resolveExtraDirPath(d)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// resolveExtraDirPath symlink-resolves p, or cleans it when it does not exist
// yet. Any other stat error fails closed.
func resolveExtraDirPath(p string) (string, error) {
	r, err := filepath.EvalSymlinks(p)
	if errors.Is(err, fs.ErrNotExist) {
		return filepath.Clean(p), nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", p, err)
	}
	return r, nil
}

// pathWithin reports whether p is dir or lies below it. Both must be cleaned,
// resolved paths.
func pathWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// peerExtraDirRemove removes the entries of one root with the single-root
// endpoint. Other entries are kept.
func (h *Handler) peerExtraDirRemove(raw json.RawMessage) (string, error) {
	root, p, err := h.peerExtraDirTarget(raw)
	if err != nil {
		return "", err
	}
	query := url.Values{"project": {root}, "path": {p}}.Encode()
	out, err := pulseCall(http.MethodDelete, "/api/config/ocode/paths/extra?"+query, nil, h.HandleRemoveExtraDir)
	if err != nil {
		return "", fmt.Errorf("remove extra dir %s from %s: %w", p, root, err)
	}
	log.Printf("peer extra_dir_remove: %s from %s", p, root)
	return string(out), nil
}

// peerSkillSetEnabled turns one skill on or off for a project's layer. The
// handler refuses a name that is not a known skill (404), and writes only the
// project layer because the scope is never "global". The project is passed as
// path=, and session_id is added when given, as the sidebar sends it.
func (h *Handler) peerSkillSetEnabled(raw json.RawMessage) (string, error) {
	var args struct {
		SessionID *string `json:"session_id"`
		Project   *string `json:"project"`
		Name      string  `json:"name"`
		Enabled   *bool   `json:"enabled"`
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return "", errors.New("name is required")
	}
	if args.Enabled == nil {
		return "", errors.New("enabled is required")
	}
	enabled := *args.Enabled
	sessionID, project, err := peerScopeArgs(args.SessionID, args.Project)
	if err != nil {
		return "", err
	}
	root, err := h.peerReadRoot(sessionID, project)
	if err != nil {
		return "", err
	}
	query := url.Values{"path": {root}}
	if sessionID != "" {
		query.Set("session_id", sessionID)
	}
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	target := "/api/skills/" + url.PathEscape(name) + "/" + verb + "?" + query.Encode()
	out, err := pulseCall(http.MethodPut, target, nil,
		func(w http.ResponseWriter, r *http.Request) { h.HandleSetSkillEnabled(w, r, name, enabled) })
	if err != nil {
		return "", fmt.Errorf("%s skill %s in %s: %w", verb, name, root, err)
	}
	log.Printf("peer skill_set_enabled: %s %s in %s", verb, name, root)
	return string(out), nil
}
