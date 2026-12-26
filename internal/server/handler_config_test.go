package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/browse/cdp"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// testConfigHandler builds a *Handler with a zero-valued in-memory OcodeConfig
// and an isolated HOME, so the Handle*Config setters under test persist to a
// throwaway ocodeconfig.json instead of the developer's real global config
// (~/.config/opencode/ocodeconfig.json).
//
// The home MUST go through setHomeTree, not a bare t.Setenv("HOME", …): the
// XDG variables win on Linux, so a bare HOME left these setters writing into
// the package-wide TestMain config dir — which leaked a persisted
// `permissions.mode = sandbox` into every later test in the binary (the
// permissions_mode_test.go assertions run after this file).
func testConfigHandler(t *testing.T) *Handler {
	t.Helper()
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	h.mu.Lock()
	h.cfg = &config.Config{
		Ocode: config.OcodeConfig{},
	}
	h.mu.Unlock()
	return h
}

func TestHandleGetRecapConfigDefaults(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/ocode/recap", nil)
	h.HandleGetRecapConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		RecapModel          string `json:"recap_model"`
		RecapModelEnabled   bool   `json:"recap_model_enabled"`
		RecapTimeoutSeconds int    `json:"recap_timeout_seconds"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.RecapModel != "" || resp.RecapModelEnabled {
		t.Errorf("expected zero-value defaults, got %+v", resp)
	}
}

func TestHandleSetRecapConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"recap_model":"gpt-4o-mini","recap_model_enabled":true,"recap_timeout_seconds":90}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/recap", strings.NewReader(body))
	h.HandleSetRecapConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}

	h.mu.Lock()
	got := h.cfg.Ocode
	h.mu.Unlock()
	if got.RecapModel != "gpt-4o-mini" || !got.RecapModelEnabled || got.RecapTimeoutSeconds != 90 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetCommitMsgConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"commit_msg_model":"claude-sonnet-5","commit_msg_prompt":"Write a concise commit message."}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/commit-msg", strings.NewReader(body))
	h.HandleSetCommitMsgConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode
	h.mu.Unlock()
	if got.CommitMsgModel != "claude-sonnet-5" || got.CommitMsgPrompt != "Write a concise commit message." {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

// seedCompactOnDiskOnly writes a compact block straight to ocodeconfig.json,
// bypassing the handler, and leaves h.cfg alone. Used to model a SECOND writer
// (another ocode process / another window) that the handler's cache has not
// seen.
func seedCompactOnDiskOnly(t *testing.T, cfg config.CompactConfig) {
	t.Helper()
	if err := config.SaveOcodeCompactConfig(cfg); err != nil {
		t.Fatalf("seed disk: %v", err)
	}
}

// seedCompactOnDisk writes cfg to disk AND syncs the handler's cache, i.e. the
// state a handler is in right after its own successful save.
func seedCompactOnDisk(t *testing.T, h *Handler, cfg config.CompactConfig) {
	t.Helper()
	seedCompactOnDiskOnly(t, cfg)
	h.mu.Lock()
	h.cfg.Ocode.Compact = cfg
	h.mu.Unlock()
}

// readCompactFromDisk re-reads the persisted block through the public loader, so
// an assertion cannot pass on the handler's in-memory copy alone.
func readCompactFromDisk(t *testing.T) config.CompactConfig {
	t.Helper()
	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg.Compact
}

func TestHandleSetCompactConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"enabled":true,"summary_provider":"anthropic","summary_model":"claude-haiku-4-5",` +
		`"token_threshold":0.8,"keep_recent_turns":4,"keep_recent_tokens":2000,"min_messages":6,` +
		`"summary_timeout_seconds":30,"summary_first_token_timeout_seconds":300,"summary_max_retries":2,"max_summary_input_tokens":50000}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(body))
	h.HandleSetCompactConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Compact
	h.mu.Unlock()
	if !got.Enabled || got.SummaryModel != "claude-haiku-4-5" || got.KeepRecentTurns != 4 || got.SummaryFirstTokenTimeoutSeconds != 300 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

// TestHandleSetCompactConfigPartialBodyPreservesOtherFields is the regression
// for the lost-update race between the three independent writers of this block
// (the CoworkSidebar on/off toggle, the model picker's direct persist, and the
// Settings → Compact form). PUT /api/config/ocode/compact used to REPLACE the
// struct, so a single-field write — or a full body the client had fetched
// before another control changed — silently reset every field it did not
// mention. The handler now merges the keys the body actually carries onto the
// stored config, read fresh from disk under the config file lock.
func TestHandleSetCompactConfigPartialBodyPreservesOtherFields(t *testing.T) {
	h := testConfigHandler(t)
	seedCompactOnDisk(t, h, config.CompactConfig{
		Enabled:               true,
		SummaryModel:          "anthropic/claude-haiku-4-5",
		TokenThreshold:        0.8,
		KeepRecentTurns:       4,
		SummaryTimeoutSeconds: 30,
		SummaryMaxRetries:     2,
	})

	// Only the gate — exactly what the sidebar toggle sends.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(`{"enabled":false}`))
	h.HandleSetCompactConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}

	h.mu.Lock()
	got := h.cfg.Ocode.Compact
	h.mu.Unlock()
	if got.Enabled {
		t.Error("enabled must be flipped to false")
	}
	// Every other field must survive untouched.
	if got.SummaryModel != "anthropic/claude-haiku-4-5" {
		t.Errorf("summary_model was clobbered by a single-field write: %q", got.SummaryModel)
	}
	if got.TokenThreshold != 0.8 || got.KeepRecentTurns != 4 || got.SummaryTimeoutSeconds != 30 || got.SummaryMaxRetries != 2 {
		t.Errorf("tuning fields were clobbered by a single-field write: %+v", got)
	}
	// The merge source is DISK, so the persisted file must agree too — not just
	// the handler's in-memory cache.
	if onDisk := readCompactFromDisk(t); onDisk.SummaryModel != "anthropic/claude-haiku-4-5" || onDisk.Enabled {
		t.Errorf("on-disk block was clobbered: %+v", onDisk)
	}

	// The response is the merged block (authoritative), not the request echo.
	var resp config.CompactConfig
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.SummaryModel != "anthropic/claude-haiku-4-5" || resp.TokenThreshold != 0.8 || resp.Enabled {
		t.Errorf("response must be the merged block, got %+v", resp)
	}
}

// TestHandleSetCompactConfigMergesFromDiskNotCache pins WHY the merge happens
// server-side: the handler's in-memory copy can be stale relative to the file
// (a second ocode process, or a Settings window that saved after this handler
// last loaded). A whole-struct replace from a client-held snapshot would then
// silently revert that other writer. Merging on disk keeps the newest value.
func TestHandleSetCompactConfigMergesFromDiskNotCache(t *testing.T) {
	h := testConfigHandler(t)
	// Handler cache and disk deliberately disagree: disk is newer.
	h.mu.Lock()
	h.cfg.Ocode.Compact = config.CompactConfig{SummaryModel: "stale/in-cache", Enabled: true}
	h.mu.Unlock()
	seedCompactOnDiskOnly(t, config.CompactConfig{SummaryModel: "fresh/on-disk", Enabled: true, KeepRecentTurns: 7})

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(`{"enabled":false}`))
	h.HandleSetCompactConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}

	h.mu.Lock()
	got := h.cfg.Ocode.Compact
	h.mu.Unlock()
	if got.SummaryModel != "fresh/on-disk" {
		t.Errorf("merge must come from disk, not the handler's stale cache: got %q", got.SummaryModel)
	}
	if got.KeepRecentTurns != 7 {
		t.Errorf("another writer's on-disk field was lost: %+v", got)
	}
}

// TestHandleSetCompactConfigHonoursExplicitZero pins the other half of the
// absent-vs-zero distinction: the model picker's "Clear" sends
// {"summary_model":"","summary_provider":""} to go back to the auto fallback,
// and those explicit empty strings MUST be written. Only an ABSENT key leaves
// a field alone.
func TestHandleSetCompactConfigHonoursExplicitZero(t *testing.T) {
	h := testConfigHandler(t)
	seedCompactOnDisk(t, h, config.CompactConfig{
		Enabled:         true,
		SummaryProvider: "openai",
		SummaryModel:    "gpt-4o-mini",
	})

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(`{"summary_model":"","summary_provider":""}`))
	h.HandleSetCompactConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}

	h.mu.Lock()
	got := h.cfg.Ocode.Compact
	h.mu.Unlock()
	if got.SummaryModel != "" || got.SummaryProvider != "" {
		t.Errorf("an explicit empty string must clear the field, got model=%q provider=%q", got.SummaryModel, got.SummaryProvider)
	}
	// The unrelated gate is still not touched.
	if !got.Enabled {
		t.Error("enabled must be preserved when the body does not mention it")
	}
}

// TestHandleSetCompactConfigRejectsEmptyBody: a body with no recognised key is
// almost certainly a client bug, and accepting it would still fire
// OnConfigSaved and rewrite the config file for nothing. Mirrors
// HandleSetSmallModel's "model or enabled is required".
func TestHandleSetCompactConfigRejectsEmptyBody(t *testing.T) {
	h := testConfigHandler(t)

	for _, body := range []string{`{}`, `{"unrelated_key":1}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(body))
		h.HandleSetCompactConfig(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, w.Code)
		}
	}
}

// TestHandleSetCompactConfigRejectsMalformedBody keeps the 400 path.
func TestHandleSetCompactConfigRejectsMalformedBody(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(`{`))
	h.HandleSetCompactConfig(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
}

func TestHandleSetAutoPermissionConfigPersists(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Model: "existing-model"}
	h.mu.Unlock()

	body := `{"enabled":true,"allow_destructive":false,"prompt":"custom prompt",` +
		`"max_context_bytes":4096,"max_context_sources":3,"max_context_lines_per_source":50,` +
		`"min_confidence":0.9,"grants":[]}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-auto", strings.NewReader(body))
	h.HandleSetAutoPermissionConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Permissions.Auto
	h.mu.Unlock()
	if got == nil || !got.Enabled || got.MaxContextBytes != 4096 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
	if got.Model != "existing-model" {
		t.Errorf("Model must be preserved, got %q", got.Model)
	}
}

// TestHandleGetPermissionConcernsServesRubricCatalog pins the settings checkbox
// catalog to the judge's own rubric: the endpoint must expose every concern
// category except "none", in rubric order, with the partly-gated caveats.
func TestHandleGetPermissionConcernsServesRubricCatalog(t *testing.T) {
	h := testConfigHandler(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/ocode/permissions-concerns", nil)
	h.HandleGetPermissionConcerns(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var got struct {
		Concerns []agent.RelaxableConcern `json:"concerns"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v (body=%s)", err, w.Body.String())
	}
	want := agent.RelaxableConcerns()
	if len(got.Concerns) != len(want) || len(want) == 0 {
		t.Fatalf("catalog size = %d, want %d", len(got.Concerns), len(want))
	}
	for i := range want {
		if got.Concerns[i].Key != want[i].Key || got.Concerns[i].Label != want[i].Label {
			t.Errorf("concerns[%d] = %+v, want %+v", i, got.Concerns[i], want[i])
		}
	}
	for _, c := range got.Concerns {
		if c.Key == "none" {
			t.Error("\"none\" must not be offered as an enforceable category")
		}
	}
}

// The PUT must round-trip the negative enforcement set (and the setter must not
// invent a default: an omitted field stays empty = everything enforced).
func TestHandleSetAutoPermissionConfigPersistsRelaxedConcerns(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-auto",
		strings.NewReader(`{"enabled":true,"relaxed_concerns":["secrets","network"]}`))
	h.HandleSetAutoPermissionConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Permissions.Auto
	h.mu.Unlock()
	if got == nil || len(got.RelaxedConcerns) != 2 || !got.ConcernRelaxed("secrets") {
		t.Fatalf("in-memory relaxed_concerns not updated: %+v", got)
	}

	// A later save with no opt-outs clears them (the form always sends the
	// complete list, so the writer must not merge).
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest("PUT", "/api/config/ocode/permissions-auto",
		strings.NewReader(`{"enabled":true,"relaxed_concerns":[]}`))
	h.HandleSetAutoPermissionConfig(w2, r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w2.Code, w2.Body.String())
	}
	h.mu.Lock()
	got = h.cfg.Ocode.Permissions.Auto
	h.mu.Unlock()
	if len(got.RelaxedConcerns) != 0 {
		t.Fatalf("relaxed_concerns should be cleared, got %#v", got.RelaxedConcerns)
	}
}

// The PUT must push the new auto-permission config to every live agent so an
// already-open chat honors the change on its next judge call. Without the push,
// the resident agent keeps the config it was built with (the reported bug:
// unchecking a concern in Settings had no effect on a running session).
func TestHandleSetAutoPermissionConfigPushesToLiveAgents(t *testing.T) {
	h := testConfigHandler(t)

	agentCfg := &config.Config{}
	agentCfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{
		Enabled:         true,
		Model:           "mock/judge",
		RelaxedConcerns: []string{"secrets"},
	}
	live := agent.NewAgent(nil, nil, agentCfg, nil)
	h.mu.Lock()
	h.agents["ses_live"] = &agentSession{agent: live}
	h.mu.Unlock()

	if got := live.Permissions().AutoPermissionConfig(); got == nil || !got.ConcernRelaxed("secrets") {
		t.Fatalf("precondition: live agent config = %+v", got)
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-auto",
		strings.NewReader(`{"enabled":true,"model":"mock/judge","relaxed_concerns":[]}`))
	h.HandleSetAutoPermissionConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}

	got := live.Permissions().AutoPermissionConfig()
	if got == nil {
		t.Fatal("live agent lost its auto config")
	}
	if got.ConcernRelaxed("secrets") {
		t.Fatalf("live agent still relaxes secrets after the push: %+v", got.RelaxedConcerns)
	}
	if !live.Permissions().AutoPermissionEnabled() {
		t.Fatal("live agent auto-permission should remain enabled")
	}
}

func TestHandleSetDiscoveryConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"enabled":true,"embedding_model":"bge-m3","embedding_backend":"local",` +
		`"local_model_status":"ready","local_server_url":"","pinned_skills":["foo"],"ignore_paths":["dist/"]}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/discovery", strings.NewReader(body))
	h.HandleSetDiscoveryConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Discovery
	h.mu.Unlock()
	if !got.Enabled || got.EmbeddingModel != "bge-m3" || len(got.PinnedSkills) != 1 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleGetPermissionModeConfigDefaultsToNormal(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/ocode/permissions-mode", nil)
	h.HandleGetPermissionModeConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp permissionModeConfigDTO
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Mode != "normal" {
		t.Errorf("mode = %q, want normal", resp.Mode)
	}
}

func TestHandleSetPermissionModeConfigPersistsSandbox(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-mode", strings.NewReader(`{"mode":"sandbox"}`))
	h.HandleSetPermissionModeConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Permissions.Mode
	h.mu.Unlock()
	if got != "sandbox" {
		t.Errorf("in-memory cfg mode = %q, want sandbox (Decision 2 override: sandbox may persist as default)", got)
	}

	// Confirm it round-trips through GET too.
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest("GET", "/api/config/ocode/permissions-mode", nil)
	h.HandleGetPermissionModeConfig(w2, r2)
	var resp permissionModeConfigDTO
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Mode != "sandbox" {
		t.Errorf("GET mode = %q, want sandbox", resp.Mode)
	}
}

func TestHandleSetPermissionModeConfigRejectsInvalid(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-mode", strings.NewReader(`{"mode":"bogus"}`))
	h.HandleSetPermissionModeConfig(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
}

func TestHandleSetTUIConfigSectionPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"theme":"dracula","mouse":true,"scroll_speed":2.5,"keybinds":{"quit":"ctrl+c"},` +
		`"leader_timeout":1000,"branchless":false}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/tui", strings.NewReader(body))
	h.HandleSetTUIConfigSection(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.TUI
	h.mu.Unlock()
	if got.Theme != "dracula" || got.Mouse == nil || !*got.Mouse || got.Keybinds["quit"] != "ctrl+c" {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetEditorConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"editor":"code","editor_mode":"external","ide_mode":"none"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/editor", strings.NewReader(body))
	h.HandleSetEditorConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode
	h.mu.Unlock()
	if got.Editor != "code" || got.EditorMode != "external" || got.IDEMode != "none" {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetImageGenConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"enabled":true,"provider":"gemini","model":"gemini-3-pro-image","output_path":"/tmp/img","timeout":120}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/imagegen", strings.NewReader(body))
	h.HandleSetImageGenConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.ImageGen
	h.mu.Unlock()
	if !got.Enabled || got.Provider != "gemini" || got.Model != "gemini-3-pro-image" || got.Timeout != 120 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetPathsConfigPersists(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)

	body := `{"extra_allowed_paths":["/tmp/scratch","/data"],"upload_dir":"/data/uploads"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/paths", strings.NewReader(body))
	h.HandleSetPathsConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	got, err := config.LoadProjectExtraAllowedPaths(project)
	if err != nil {
		t.Fatalf("load project settings: %v", err)
	}
	if !slicesEqualSet(got, "/tmp/scratch", "/data") {
		t.Errorf("project extra_allowed_paths = %v, want /tmp/scratch and /data", got)
	}
	h.mu.Lock()
	uploadDir := h.cfg.Ocode.UploadDir
	h.mu.Unlock()
	if uploadDir != "/data/uploads" {
		t.Errorf("in-memory upload_dir = %q, want /data/uploads", uploadDir)
	}
}

// GET /api/config/ocode/paths must report the server's GOOS so the Files-tab
// "reveal in file manager" action can label itself (Finder/Explorer/File
// Manager) from the machine the command actually runs on, rather than the
// browser's navigator.platform.
func TestHandleGetPathsConfigIncludesPlatform(t *testing.T) {
	h := testConfigHandler(t)
	isolatedProject(t, h)

	w := httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got, _ := body["platform"].(string); got != runtime.GOOS {
		t.Errorf("platform = %q, want %q", got, runtime.GOOS)
	}
}

// GET /api/config/ocode/paths reports the Office add-in presets and marks the
// ones already granted. The comparison must go through root normalization: a
// stored trailing slash (or "~/...") must still read as checked.
func TestHandleGetPathsConfigMarksOfficeAddinsAllowed(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("home: %v", err)
	}
	excelPath := filepath.Join(home, "office", "excel", "wef")
	wordPath := filepath.Join(home, "office", "word", "wef")
	if err := os.MkdirAll(filepath.Dir(excelPath), 0o755); err != nil {
		t.Fatalf("mkdir excel parent: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(wordPath), 0o755); err != nil {
		t.Fatalf("mkdir word parent: %v", err)
	}
	const excelStored = "~/office/excel/wef/"

	h.officeAddinPaths = func() []paths.OfficeAddinPath {
		return []paths.OfficeAddinPath{
			{App: "excel", Label: "Excel", Path: excelPath, Available: true},
			{App: "word", Label: "Word", Path: wordPath, Available: true},
		}
	}

	if _, err := config.SaveProjectExtraAllowedPaths(project, []string{excelStored}); err != nil {
		t.Fatalf("seed project extra paths: %v", err)
	}

	w := httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	var body struct {
		ExtraAllowedPaths []string                `json:"extra_allowed_paths"`
		OfficeAddinPaths  []paths.OfficeAddinPath `json:"office_addin_paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.OfficeAddinPaths) != 2 {
		t.Fatalf("office_addin_paths = %+v, want 2 entries", body.OfficeAddinPaths)
	}
	if !body.OfficeAddinPaths[0].Allowed {
		t.Errorf("excel preset must be marked allowed (stored as ~ with a trailing separator)")
	}
	if body.OfficeAddinPaths[0].AllowedPath != excelStored {
		t.Errorf("allowed_path = %q, want the raw stored entry %q", body.OfficeAddinPaths[0].AllowedPath, excelStored)
	}
	if body.OfficeAddinPaths[1].Allowed {
		t.Errorf("word preset must not be marked allowed")
	}
	if body.OfficeAddinPaths[0].Path != excelPath {
		t.Errorf("preset path = %q, want %q", body.OfficeAddinPaths[0].Path, excelPath)
	}
}

func TestHandleSetLimitsConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	// Note: the on-wire key is image_max_dim (the struct JSON tag), not
	// max_image_dim — struct tags are the source of truth (plan constraint #19).
	body := `{"max_steps":150,"image_max_dim":2500,"max_concurrent_agents":4,"undo_max_age_delta":8,"loop_stuck_threshold_minutes":45}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/limits", strings.NewReader(body))
	h.HandleSetLimitsConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode
	h.mu.Unlock()
	if got.MaxSteps != 150 || got.MaxImageDim != 2500 || got.MaxConcurrentAgents != 4 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
	if got.UndoMaxAgeDelta != 8 {
		t.Errorf("undo_max_age_delta not updated: %d", got.UndoMaxAgeDelta)
	}
	if got.LoopStuckThresholdMinutes != 45 {
		t.Errorf("loop_stuck_threshold_minutes not updated: %d", got.LoopStuckThresholdMinutes)
	}
}

// TestHandleSetLimitsConfigLoopStuckThreshold pins the absent/zero/negative
// split: a request that omits the field keeps the current value (an older
// client must not silently disable the detector), an explicit 0 turns it
// off, and a negative is rejected without touching config.
func TestHandleSetLimitsConfigLoopStuckThreshold(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode int
		want     int
	}{
		{"absent keeps current", `{"max_steps":10,"image_max_dim":100,"max_concurrent_agents":1,"undo_max_age_delta":2}`, http.StatusOK, 30},
		{"explicit zero disables", `{"max_steps":10,"image_max_dim":100,"max_concurrent_agents":1,"undo_max_age_delta":2,"loop_stuck_threshold_minutes":0}`, http.StatusOK, 0},
		{"negative rejected", `{"max_steps":10,"image_max_dim":100,"max_concurrent_agents":1,"undo_max_age_delta":2,"loop_stuck_threshold_minutes":-1}`, http.StatusBadRequest, 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := testConfigHandler(t)
			h.mu.Lock()
			h.cfg.Ocode.LoopStuckThresholdMinutes = 30
			h.mu.Unlock()

			w := httptest.NewRecorder()
			r := httptest.NewRequest("PUT", "/api/config/ocode/limits", strings.NewReader(tc.body))
			h.HandleSetLimitsConfig(w, r)

			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d, body=%s", w.Code, tc.wantCode, w.Body.String())
			}
			h.mu.Lock()
			got := h.cfg.Ocode.LoopStuckThresholdMinutes
			h.mu.Unlock()
			if got != tc.want {
				t.Errorf("LoopStuckThresholdMinutes = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestHandleSetBrowserConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"chrome_path":"","idle_timeout_minutes":5,"screencast_quality":92}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/browser", strings.NewReader(body))
	h.HandleSetBrowserConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Browser
	h.mu.Unlock()
	if got.IdleTimeoutMinutes != 5 {
		t.Errorf("idle_timeout_minutes not updated: %d", got.IdleTimeoutMinutes)
	}
	if got.ScreencastQuality != 92 {
		t.Errorf("screencast_quality not updated: %d", got.ScreencastQuality)
	}

	// Out-of-range quality is rejected.
	w = httptest.NewRecorder()
	r = httptest.NewRequest("PUT", "/api/config/ocode/browser", strings.NewReader(`{"screencast_quality":101}`))
	h.HandleSetBrowserConfig(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
}

func TestHandleGetBrowserConfigReportsSharedProvenance(t *testing.T) {
	h := testConfigHandler(t)
	// A readable htrcli config with its own token, plus an ocode-side override,
	// so the reported provenance is the resolution's and not a default.
	htrcliDir := filepath.Join(t.TempDir(), ".htrcli")
	if err := os.MkdirAll(htrcliDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Dir(htrcliDir))
	if err := os.WriteFile(filepath.Join(htrcliDir, "config.json"),
		[]byte(`{"server":"http://127.0.0.1:3845","token":"htrcli_tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.cfg.Ocode.Browser.HTREnabled = true
	h.cfg.Ocode.Browser.HTRShared = true
	h.cfg.Ocode.Browser.HTRPort = 3846
	h.cfg.Ocode.Browser.HTRToken = "super_secret_token"
	h.mu.Unlock()

	w := httptest.NewRecorder()
	h.HandleGetBrowserConfig(w, httptest.NewRequest("GET", "/api/config/ocode/browser", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "super_secret_token") || strings.Contains(body, "htrcli_tok") {
		t.Fatalf("response leaks a bearer token: %s", body)
	}
	var resp struct {
		HTRShared       bool   `json:"htr_shared"`
		HTRTokenSet     bool   `json:"htr_token_set"`
		EffectivePort   int    `json:"effective_port"`
		EffectiveSocket string `json:"effective_socket"`
		TokenSource     string `json:"token_source"`
		AdoptOnly       bool   `json:"adopt_only"`
		ConfigPath      string `json:"config_path"`
		HTRPort         int    `json:"htr_port"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.HTRShared {
		t.Error("htr_shared must report the configured mode")
	}
	if !resp.HTRTokenSet {
		t.Error("htr_token_set must be true when a token is configured")
	}
	if resp.EffectivePort != 3845 {
		t.Errorf("effective_port = %d, want 3845 from the htrcli config", resp.EffectivePort)
	}
	if resp.TokenSource != "ocode-config" {
		t.Errorf("token_source = %q, want ocode-config", resp.TokenSource)
	}
	if resp.AdoptOnly {
		t.Error("a readable config with a token must not report adopt_only")
	}
	if resp.ConfigPath == "" {
		t.Error("config_path must name the htrcli config")
	}
	if resp.EffectiveSocket == "" {
		t.Error("effective_socket must be reported in shared mode")
	}
	// The legacy fields keep reporting what is configured, so the settings UI
	// still edits them; only the "effective_" pair describes the resolution.
	if resp.HTRPort != 3846 {
		t.Errorf("htr_port = %d, want the configured 3846, not the effective port", resp.HTRPort)
	}
}

// The private rollback must report private provenance, so the UI can tell the
// two modes apart even though both answer the same endpoint.
func TestHandleGetBrowserConfigPrivateModeProvenance(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.Browser.HTREnabled = true
	h.cfg.Ocode.Browser.HTRShared = false
	h.cfg.Ocode.Browser.HTRPort = 3846
	h.mu.Unlock()

	w := httptest.NewRecorder()
	h.HandleGetBrowserConfig(w, httptest.NewRequest("GET", "/api/config/ocode/browser", nil))
	var resp struct {
		TokenSource   string `json:"token_source"`
		ConfigPath    string `json:"config_path"`
		EffectivePort int    `json:"effective_port"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.TokenSource != "generated" {
		t.Errorf("token_source = %q, want generated in private mode", resp.TokenSource)
	}
	if resp.ConfigPath != "" {
		t.Errorf("config_path = %q, want empty in private mode: htrcli's config is never consulted", resp.ConfigPath)
	}
	if resp.EffectivePort != 3846 {
		t.Errorf("effective_port = %d, want the configured 3846 in private mode", resp.EffectivePort)
	}
}

func TestHandleSetFeaturesConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"memory_enabled":true,"doc_prompt_enabled":false}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/features", strings.NewReader(body))
	h.HandleSetFeaturesConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode
	h.mu.Unlock()
	if !got.MemoryEnabled || got.DocPromptEnabled {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetPluginsEnabledConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"ast":true}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/plugins-enabled", strings.NewReader(body))
	h.HandleSetPluginsEnabledConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Plugins
	h.mu.Unlock()
	if !got.AST {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

// The Models view registers models straight to disk. GET must report them even
// when the in-memory mirror does not have them, or the web client's PUT of the
// stale map erases them.
func TestHandleGetLocalModelsConfigReadsDisk(t *testing.T) {
	h := testConfigHandler(t)
	const id = "local/models-view-registered"
	if err := config.SaveLocalModelConfig(id, false, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	h.HandleGetLocalModelsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/local-models", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	var got map[string]config.LocalModelConfig
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	lm, ok := got[id]
	if !ok {
		t.Fatalf("GET omitted %s, which is registered on disk: %s", id, w.Body.String())
	}
	if lm.Port < config.LocalModelPortRangeStart {
		t.Fatalf("GET port = %d, want the assigned port", lm.Port)
	}
}

func TestHandleSetLocalModelsConfigPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"local/bonsai-8b-1bit":{"enabled":true,"max_parallel":2}}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/local-models", strings.NewReader(body))
	h.HandleSetLocalModelsConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.LocalModels
	h.mu.Unlock()
	lm, ok := got["local/bonsai-8b-1bit"]
	if !ok || !lm.Enabled || lm.MaxParallel != 2 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
	// The mirror must hold the port as persisted, not the request's (absent) port.
	if lm.Port < config.LocalModelPortRangeStart || lm.Port >= config.LocalModelPortRangeStart+config.LocalModelPortRangeSize {
		t.Errorf("in-memory port = %d, want one inside the local-model range", lm.Port)
	}
}

func TestHandleSetAdvisorPreservesUnsetFields(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.Advisor = config.AdvisorConfig{
		Model: "old-model", Provider: "anthropic", ClaudeCode: true, Checkpoints: []string{"done"},
	}
	h.mu.Unlock()

	// Only model is sent — provider/claude_code/checkpoints must be preserved.
	body := `{"model":"new-model"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/advisor", strings.NewReader(body))
	h.HandleSetAdvisor(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Advisor
	h.mu.Unlock()
	if got.Model != "new-model" {
		t.Errorf("Model = %q, want new-model", got.Model)
	}
	if got.Provider != "anthropic" || !got.ClaudeCode || len(got.Checkpoints) != 1 {
		t.Errorf("unset fields were cleared: %+v", got)
	}
}

func TestHandleSetAdvisorSetsProviderClaudeCode(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"provider":"claude-code","model":"claude-sonnet-4-6","checkpoints":["plan","done"]}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/advisor", strings.NewReader(body))
	h.HandleSetAdvisor(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Advisor
	h.mu.Unlock()
	if got.Provider != "claude-code" || !got.ClaudeCode || got.Model != "claude-sonnet-4-6" {
		t.Errorf("advisor not updated: %+v", got)
	}
	if len(got.Checkpoints) != 2 {
		t.Errorf("checkpoints not updated: %+v", got.Checkpoints)
	}
}

func TestHandleSetAdvisorDoesNotChangeRecentModels(t *testing.T) {
	h := testConfigHandler(t)
	const recent = "openai/gpt-4o"
	if err := config.SaveRecentModel(recent); err != nil {
		t.Fatalf("seed recent model: %v", err)
	}

	body := `{"provider":"anthropic","model":"claude-sonnet-4-6"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/advisor", strings.NewReader(body))
	h.HandleSetAdvisor(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	if got := config.LoadRecentModels(); len(got) != 1 || got[0] != recent {
		t.Fatalf("recent models = %v, want [%s]", got, recent)
	}
}

func TestHandleGetMaskConfigIncludesAdvancedFields(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction = config.RedactionConfig{
		Enabled: true, Model: "m", BaseURL: "http://localhost:11434", FailMode: "block",
		AllowRemoteTier2: true, CustomWords: []string{"secret1"},
	}
	h.mu.Unlock()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/mask", nil)
	h.HandleGetMaskConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		BaseURL          string   `json:"base_url"`
		FailMode         string   `json:"fail_mode"`
		AllowRemoteTier2 bool     `json:"allow_remote_tier2"`
		CustomWords      []string `json:"custom_words"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.BaseURL != "http://localhost:11434" || resp.FailMode != "block" ||
		!resp.AllowRemoteTier2 || len(resp.CustomWords) != 1 || resp.CustomWords[0] != "secret1" {
		t.Errorf("advanced fields missing from GET response: %+v", resp)
	}
}

func TestHandleSetMaskAdvancedPersists(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"base_url":"http://localhost:11434","fail_mode":"warn","allow_remote_tier2":true,` +
		`"custom_words":["acme","secret1"]}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/mask/advanced", strings.NewReader(body))
	h.HandleSetMaskAdvanced(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.Security.Redaction
	h.mu.Unlock()
	if got.BaseURL != "http://localhost:11434" || got.FailMode != "warn" ||
		!got.AllowRemoteTier2 || len(got.CustomWords) != 2 {
		t.Errorf("in-memory cfg not updated: %+v", got)
	}
}

func TestHandleSetMaskAdvancedRejectsBadFailMode(t *testing.T) {
	h := testConfigHandler(t)

	body := `{"fail_mode":"explode"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/mask/advanced", strings.NewReader(body))
	h.HandleSetMaskAdvanced(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
}

// Regression for the 2026-08-23 resume-bootstrap failure: a bare model id
// ("gpt-4o-mini" with no provider prefix) persisted as last_model made every
// later start/resume build its client from an unresolvable string, which
// NewClient refuses ("no API key for provider openai"). HandleSetModel must
// reject such ids instead of poisoning persisted state.
func TestHandleSetModelRejectsProviderlessModel(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/model", strings.NewReader(`{"model":"gpt-4o-mini"}`))
	h.HandleSetModel(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if got := config.GetLastModel(); got != "" {
		t.Fatalf("last_model = %q, want empty (bare id must not be persisted)", got)
	}
	if h.cfg.Model != "" {
		t.Fatalf("cfg.Model = %q, want unchanged", h.cfg.Model)
	}

	// A properly prefixed id is still accepted.
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest("PUT", "/api/config/model", strings.NewReader(`{"model":"openai/gpt-4o-mini"}`))
	h.HandleSetModel(w2, r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("prefixed id: status = %d, want 200", w2.Code)
	}
}

// TestHandleSetBackendConfigRejectsWithMigrationHint verifies that posting the
// legacy production hub URL returns 400 with a migration-specific message
// pointing at the new sync_url setting, rather than a generic "invalid URL"
// error. backend_url is local-dev-only as of the backend/sync split.
func TestHandleSetBackendConfigRejectsWithMigrationHint(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/backend",
		strings.NewReader(`{"backend_url":"https://hub.mercstudio.com"}`))
	h.HandleSetBackendConfig(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(resp.Error, "sync_url") {
		t.Fatalf("error should mention the sync_url migration, got %q", resp.Error)
	}
	if strings.Contains(resp.Error, "must be http for localhost") {
		t.Fatalf("error should be the migration hint, not a generic validation error: %q", resp.Error)
	}

	// In-memory cfg must not be mutated by the rejected request.
	h.mu.Lock()
	got := h.cfg.Ocode.BackendURL
	h.mu.Unlock()
	if got != "" {
		t.Fatalf("BackendURL should remain empty on rejected hub value, got %q", got)
	}
}

// TestHandleSetBackendConfigAcceptsLocalhost verifies the migration is scoped:
// a valid localhost backend_url still normalizes and persists normally.
func TestHandleSetBackendConfigAcceptsLocalhost(t *testing.T) {
	h := testConfigHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/backend",
		strings.NewReader(`{"backend_url":"http://localhost:4096/"}`))
	h.HandleSetBackendConfig(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := h.cfg.Ocode.BackendURL
	h.mu.Unlock()
	if got != "http://localhost:4096" {
		t.Fatalf("BackendURL = %q, want http://localhost:4096", got)
	}
}

// stubHTRSeams replaces the HTR lifecycle seams with fakes so handler tests
// never resolve assets, probe a port, or spawn a process.
func stubHTRSeams(t *testing.T) (*int, *int, *bool) {
	t.Helper()
	origEnsure, origStop, origStatus, origTabs, origOpts := ensureHTRServeFn, stopHTRServeFn, htrDaemonStatusFn, listHTRTabsFn, htrOptionsFn
	origProv := htrProvenanceFn
	t.Cleanup(func() {
		ensureHTRServeFn, stopHTRServeFn, htrDaemonStatusFn, listHTRTabsFn, htrOptionsFn = origEnsure, origStop, origStatus, origTabs, origOpts
		htrProvenanceFn = origProv
	})
	startCalls, stopCalls := 0, 0
	running := false
	ensureHTRServeFn = func(sup *tool.ProcessSupervisor, opts cdp.HTROptions, lg *log.Logger) (cdp.HTRStatus, error) {
		startCalls++
		running = true
		return cdp.HTRStatus{Running: true, Addr: "127.0.0.1:3846"}, nil
	}
	stopHTRServeFn = func(sup *tool.ProcessSupervisor, port int, lg *log.Logger) (cdp.HTRStatus, error) {
		stopCalls++
		running = false
		return cdp.HTRStatus{Running: false}, nil
	}
	htrDaemonStatusFn = func(port int, socketPath, _ string) cdp.HTRDaemonInfo {
		return cdp.HTRDaemonInfo{Running: running, Managed: running, Addr: "127.0.0.1:3846", Port: 3846, Binary: "/opt/htrcli"}
	}
	listHTRTabsFn = func(port int, _ string) ([]cdp.HTRTab, error) {
		return []cdp.HTRTab{{ID: 3, URL: "https://example.com", Title: "Example", Active: true, Browser: "chrome"}}, nil
	}
	htrOptionsFn = func(browser config.BrowserConfig) (cdp.HTROptions, string) {
		return cdp.HTROptions{Enabled: browser.HTREnabled, Port: browser.HTRPort}, ""
	}
	// The real provenance reader consults ocode's owner marker on disk, which
	// would reach outside the temp HOME these tests set; the running/stopped
	// flag stands in for the entitlement, so `running` here also means "ocode
	// may stop it".
	htrProvenanceFn = func(port int) cdp.HTRProvenance {
		if !running {
			return cdp.HTRProvenance{}
		}
		return cdp.HTRProvenance{DaemonPID: 4242, StartedByOcode: true}
	}
	return &startCalls, &stopCalls, &running
}

func TestHandleHTRLifecycle(t *testing.T) {
	h := testConfigHandler(t)
	startCalls, stopCalls, _ := stubHTRSeams(t)

	// Status before start: stopped and disabled (zero-value browser config).
	var st htrStatusResponse
	w := httptest.NewRecorder()
	h.HandleGetHTRStatus(w, httptest.NewRequest("GET", "/api/config/ocode/htr", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status code = %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Running || st.Enabled {
		t.Fatalf("pre-start status = %+v", st)
	}

	// Start: enables, starts exactly one, reports the port label.
	w = httptest.NewRecorder()
	h.HandleStartHTR(w, httptest.NewRequest("POST", "/api/config/ocode/htr/start", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("start code = %d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if *startCalls != 1 {
		t.Fatalf("start calls = %d, want 1", *startCalls)
	}
	if !st.Enabled || !st.Running || st.Port != 3846 || st.Addr != "127.0.0.1:3846" || st.Binary != "/opt/htrcli" {
		t.Fatalf("start status = %+v", st)
	}
	h.mu.Lock()
	enabled := h.cfg.Ocode.Browser.HTREnabled
	h.mu.Unlock()
	if !enabled {
		t.Fatal("start must persist htr_enabled=true")
	}

	// List tabs.
	w = httptest.NewRecorder()
	h.HandleListHTRTabs(w, httptest.NewRequest("GET", "/api/config/ocode/htr/tabs", nil))
	var tabsResp struct {
		Tabs  []cdp.HTRTab `json:"tabs"`
		Error string       `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &tabsResp); err != nil {
		t.Fatal(err)
	}
	if tabsResp.Error != "" || len(tabsResp.Tabs) != 1 || tabsResp.Tabs[0].ID != 3 {
		t.Fatalf("tabs response = %+v", tabsResp)
	}

	// Stop: disables and stops.
	w = httptest.NewRecorder()
	h.HandleStopHTR(w, httptest.NewRequest("POST", "/api/config/ocode/htr/stop", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stop code = %d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if *stopCalls != 1 {
		t.Fatalf("stop calls = %d, want 1", *stopCalls)
	}
	if st.Enabled || st.Running {
		t.Fatalf("stop status = %+v", st)
	}
	h.mu.Lock()
	enabled = h.cfg.Ocode.Browser.HTREnabled
	h.mu.Unlock()
	if enabled {
		t.Fatal("stop must persist htr_enabled=false")
	}

	// PUT /browser with htr_enabled live-applies the toggle.
	w = httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/browser", strings.NewReader(`{"screencast_quality":90,"htr_enabled":true}`))
	h.HandleSetBrowserConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("browser PUT code = %d body=%s", w.Code, w.Body.String())
	}
	if *startCalls != 2 {
		t.Fatalf("PUT htr_enabled=true must live-start: start calls = %d, want 2", *startCalls)
	}
}

func TestHandleStartHTRSurfacesFailure(t *testing.T) {
	h := testConfigHandler(t)
	origEnsure, origStatus, origOpts := ensureHTRServeFn, htrDaemonStatusFn, htrOptionsFn
	t.Cleanup(func() {
		ensureHTRServeFn, htrDaemonStatusFn, htrOptionsFn = origEnsure, origStatus, origOpts
	})
	htrOptionsFn = func(browser config.BrowserConfig) (cdp.HTROptions, string) {
		return cdp.HTROptions{Enabled: true}, ""
	}
	htrDaemonStatusFn = func(port int, socketPath, _ string) cdp.HTRDaemonInfo {
		return cdp.HTRDaemonInfo{Addr: "127.0.0.1:3846", Port: 3846}
	}
	ensureHTRServeFn = func(sup *tool.ProcessSupervisor, opts cdp.HTROptions, lg *log.Logger) (cdp.HTRStatus, error) {
		return cdp.HTRStatus{}, errors.New("htrcli not found")
	}

	w := httptest.NewRecorder()
	h.HandleStartHTR(w, httptest.NewRequest("POST", "/api/config/ocode/htr/start", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}
	var st htrStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Running || !strings.Contains(st.Error, "htrcli not found") {
		t.Fatalf("failure status = %+v", st)
	}

	// PUT /browser live-apply must surface the same failure as htr_error.
	w = httptest.NewRecorder()
	h.HandleSetBrowserConfig(w, httptest.NewRequest("PUT", "/api/config/ocode/browser", strings.NewReader(`{"screencast_quality":90,"htr_enabled":true}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("browser PUT code = %d", w.Code)
	}
	var put map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &put); err != nil {
		t.Fatal(err)
	}
	if got, _ := put["htr_error"].(string); !strings.Contains(got, "htrcli not found") {
		t.Fatalf("browser PUT htr_error = %q, want start failure", got)
	}
}

// TestHandleSetCompactConfigDoesNotHoldMuAcrossSave pins the lock scope: the
// compact save is a cross-process read-modify-write that can wait ~5s, and h.mu
// is the map lock every session send / run-state poll takes. While the save is
// blocked, an h.mu-taking request must still complete.
func TestHandleSetCompactConfigDoesNotHoldMuAcrossSave(t *testing.T) {
	h := testConfigHandler(t)

	release := make(chan struct{})
	entered := make(chan struct{})
	orig := saveCompactConfigPatch
	saveCompactConfigPatch = func(patch config.CompactConfigPatch) (config.CompactConfig, error) {
		close(entered)
		<-release
		return config.CompactConfig{TokenThreshold: 0.9}, nil
	}
	defer func() { saveCompactConfigPatch = orig }()

	putDone := make(chan struct{})
	go func() {
		defer close(putDone)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PUT", "/api/config/ocode/compact", strings.NewReader(`{"token_threshold":0.9}`))
		h.HandleSetCompactConfig(w, r)
	}()
	<-entered

	muDone := make(chan struct{})
	go func() {
		defer close(muDone)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/config/ocode/auto-permission", nil)
		h.HandleGetAutoPermissionConfig(w, r)
	}()
	select {
	case <-muDone:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("h.mu was held across the config save; a concurrent request stalled")
	}
	close(release)
	select {
	case <-putDone:
	case <-time.After(2 * time.Second):
		t.Fatal("compact PUT did not finish after the save was released")
	}
}

// TestHandleSetMaskAdvancedDoesNotHoldMuAcrossSave pins the same lock scope for
// the redaction save: it is a cross-process read-modify-write, and h.mu is the
// map lock every session send / run-state poll takes. While the save is
// blocked, an h.mu-taking request must still complete.
func TestHandleSetMaskAdvancedDoesNotHoldMuAcrossSave(t *testing.T) {
	h := testConfigHandler(t)

	release := make(chan struct{})
	entered := make(chan struct{})
	orig := saveSecurityRedactionPatch
	saveSecurityRedactionPatch = func(mutate func(*config.RedactionConfig)) error {
		close(entered)
		<-release
		mutate(&config.RedactionConfig{})
		return nil
	}
	defer func() { saveSecurityRedactionPatch = orig }()

	putDone := make(chan struct{})
	go func() {
		defer close(putDone)
		w := httptest.NewRecorder()
		body := `{"base_url":"http://127.0.0.1:1234/v1","fail_mode":"warn","allow_remote_tier2":false,"custom_words":["acme"],"pii_categories":["contact"]}`
		r := httptest.NewRequest("PUT", "/api/config/mask/advanced", strings.NewReader(body))
		h.HandleSetMaskAdvanced(w, r)
	}()
	<-entered

	muDone := make(chan struct{})
	go func() {
		defer close(muDone)
		w := httptest.NewRecorder()
		h.HandleGetMaskConfig(w, httptest.NewRequest("GET", "/api/config/mask", nil))
	}()
	select {
	case <-muDone:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("h.mu was held across the redaction save; a concurrent request stalled")
	}
	close(release)
	select {
	case <-putDone:
	case <-time.After(2 * time.Second):
		t.Fatal("mask advanced PUT did not finish after the save was released")
	}

	// The PUT still applied its fields to the in-memory config.
	h.mu.Lock()
	got := h.cfg.Ocode.Security.Redaction
	h.mu.Unlock()
	if got.BaseURL != "http://127.0.0.1:1234/v1" || got.FailMode != "warn" || len(got.PIICategories) != 1 || got.PIICategories[0] != "contact" {
		t.Fatalf("redaction config not applied: %+v", got)
	}
}

// TestHandleGetMaskConfigReportsConfigLoadError pins the boot-error surface: a
// malformed config must not be silent, but only the error string may reach the
// client — never config file contents.
func TestHandleGetMaskConfigReportsConfigLoadError(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"model": "SENTINEL-CONTENT`)

	h := NewHandler()
	w := httptest.NewRecorder()
	h.HandleGetMaskConfig(w, httptest.NewRequest("GET", "/api/config/mask", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		ConfigLoadError string `json:"config_load_error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.Contains(resp.ConfigLoadError, "OPENCODE_CONFIG_CONTENT") {
		t.Fatalf("config_load_error = %q, want the load failure", resp.ConfigLoadError)
	}
	if strings.Contains(resp.ConfigLoadError, "SENTINEL-CONTENT") {
		t.Fatalf("config_load_error echoed config contents: %q", resp.ConfigLoadError)
	}
}

// TestMaskAdvancedRoundTripsPII covers the PII payload on the existing mask
// endpoints: GET returns the slice, PUT persists it (in memory and on disk),
// and an unknown name is rejected with a 4xx without changing state.
func TestMaskAdvancedRoundTripsPII(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction.PIICategories = []string{"contact"}
	h.mu.Unlock()

	get := func() []string {
		t.Helper()
		w := httptest.NewRecorder()
		h.HandleGetMaskConfig(w, httptest.NewRequest("GET", "/api/config/mask", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET mask status = %d, body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			PIICategories []string `json:"pii_categories"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal GET: %v", err)
		}
		return resp.PIICategories
	}

	if got := strings.Join(get(), ","); got != "contact" {
		t.Fatalf("GET pii_categories = %q, want contact", got)
	}

	body := `{"pii_categories":["contact","legal"]}`
	w := httptest.NewRecorder()
	h.HandleSetMaskAdvanced(w, httptest.NewRequest("PUT", "/api/config/mask/advanced", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	got := strings.Join(h.cfg.Ocode.Security.Redaction.PIICategories, ",")
	h.mu.Unlock()
	if got != "contact,legal" {
		t.Fatalf("in-memory PII = %q, want contact,legal", got)
	}
	persisted, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if got := strings.Join(persisted.Security.Redaction.PIICategories, ","); got != "contact,legal" {
		t.Fatalf("persisted PII = %q, want contact,legal", got)
	}
	if got := strings.Join(get(), ","); got != "contact,legal" {
		t.Fatalf("GET after PUT pii_categories = %q, want contact,legal", got)
	}

	// An unknown name is a 4xx and leaves the stored value untouched.
	bad := `{"pii_categories":["bogus"]}`
	w = httptest.NewRecorder()
	h.HandleSetMaskAdvanced(w, httptest.NewRequest("PUT", "/api/config/mask/advanced", strings.NewReader(bad)))
	if w.Code < 400 || w.Code >= 500 {
		t.Fatalf("PUT bad group status = %d, want 4xx, body=%s", w.Code, w.Body.String())
	}
	if got := strings.Join(get(), ","); got != "contact,legal" {
		t.Fatalf("GET after rejected PUT = %q, want contact,legal", got)
	}
}

// TestLiveReapplyKeepsPII pins that applying the redaction config to a live
// agent writes the PII groups onto its main conversation client.
func TestLiveReapplyKeepsPII(t *testing.T) {
	h := testConfigHandler(t)
	gc := &agent.GenericClient{Model: "openai/gpt-4o", Provider: "openai"}
	ag := agent.NewAgent(gc, nil, &config.Config{}, nil)

	h.applyRedactionToAgent(ag, config.RedactionConfig{
		Enabled:       true,
		PIICategories: []string{"contact", "legal"},
	})

	if len(gc.PIICategories) != 2 ||
		gc.PIICategories[0] != redact.PIIContact || gc.PIICategories[1] != redact.PIILegal {
		t.Fatalf("client PIICategories = %v, want [contact legal]", gc.PIICategories)
	}
}

// isolatedProject moves the test into an empty project root (a bare .git dir)
// and points h at it, so handlers read no real .ocode/settings.json. config
// caches the work dir override process-wide, so it is reset after the test.
func isolatedProject(t *testing.T, h *Handler) string {
	t.Helper()
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	config.SetWorkDir(project)
	t.Cleanup(func() { config.SetWorkDir("") })
	if h != nil {
		h.mu.Lock()
		h.workDir = project
		h.mu.Unlock()
	}
	return project
}

// effectiveExtraPaths reads the project's .ocode/settings.json and the global
// upload dir from disk, the way a fresh process would.
func effectiveExtraPaths(t *testing.T) ([]string, string) {
	t.Helper()
	var cfg config.Config
	if err := config.LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("LoadOcodeConfig: %v", err)
	}
	return cfg.Ocode.ExtraAllowedPaths, cfg.Ocode.UploadDir
}

func postAddExtraDir(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.HandleAddExtraDir(w, httptest.NewRequest("POST", "/api/config/ocode/paths/extra", strings.NewReader(body)))
	return w
}

func TestHandleAddExtraDirKeepsRootAndUploadDirWrittenByAnotherWriter(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)
	if err := config.SaveOcodeUploadDir("/data/uploads"); err != nil {
		t.Fatal(err)
	}
	// Another writer (a permission "always" answer, or the TUI) adds a root
	// after this handler loaded its snapshot.
	if _, err := config.AddProjectExtraAllowedPath(project, "/concurrent", sameExtraRoot); err != nil {
		t.Fatal(err)
	}
	if w := postAddExtraDir(t, h, `{"path":"/scratch"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	got, upload := effectiveExtraPaths(t)
	if !slicesEqualSet(got, "/concurrent", "/scratch") {
		t.Errorf("extra paths on disk = %v, want /concurrent and /scratch", got)
	}
	if upload != "/data/uploads" {
		t.Errorf("upload_dir = %q, want /data/uploads (add must not touch it)", upload)
	}
}

func TestHandleAddExtraDirRefusesRelativeAndEmptyPaths(t *testing.T) {
	h := testConfigHandler(t)
	isolatedProject(t, h)
	for _, body := range []string{`{"path":"scratch"}`, `{"path":"  "}`, `{"path":"./x"}`} {
		if w := postAddExtraDir(t, h, body); w.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, w.Code)
		}
	}
	if got, _ := effectiveExtraPaths(t); len(got) != 0 {
		t.Errorf("refused paths were saved: %v", got)
	}
}

func TestHandleAddExtraDirIsIdempotentForTheSameRoot(t *testing.T) {
	h := testConfigHandler(t)
	isolatedProject(t, h)
	postAddExtraDir(t, h, `{"path":"/scratch"}`)
	w := postAddExtraDir(t, h, `{"path":"/scratch/"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got, _ := effectiveExtraPaths(t); len(got) != 1 {
		t.Errorf("extra paths = %v, want one entry", got)
	}
}

func TestHandleExtraDirsArePerProject(t *testing.T) {
	h := testConfigHandler(t)
	projectA, projectB := t.TempDir(), t.TempDir()
	h.mu.Lock()
	h.workDir = projectA
	h.mu.Unlock()
	if w := postAddExtraDir(t, h, `{"path":"/a-only"}`); w.Code != http.StatusOK {
		t.Fatalf("add in A: status = %d, body=%s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	h.workDir = projectB
	h.mu.Unlock()
	w := httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("get in B: status = %d, body=%s", w.Code, w.Body.String())
	}
	var body struct {
		ExtraAllowedPaths []string `json:"extra_allowed_paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.ExtraAllowedPaths) != 0 {
		t.Fatalf("project B extra paths = %v, want none (A's grant leaked)", body.ExtraAllowedPaths)
	}
	h.mu.Lock()
	h.workDir = projectA
	h.mu.Unlock()
	w = httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !slicesEqualSet(body.ExtraAllowedPaths, "/a-only") {
		t.Fatalf("project A extra paths = %v, want [/a-only]", body.ExtraAllowedPaths)
	}
}

func TestHandleExtraDirsRejectUnknownSession(t *testing.T) {
	h := testConfigHandler(t)
	w := httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths?session_id=ses_missing", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for unknown session", w.Code)
	}
}

func TestHandleExtraDirsResolveSavedSessionFromDisk(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)
	if _, err := config.SaveProjectExtraAllowedPaths(project, []string{"/disk-extra"}); err != nil {
		t.Fatalf("seed project extras: %v", err)
	}
	id := "ses_disk_only"
	if err := session.SaveForDir(project, id, "disk session", nil, nil); err != nil {
		t.Fatalf("save session: %v", err)
	}
	if h.sessions.Lookup(id) != nil {
		t.Fatalf("test setup: session %s unexpectedly loaded in memory", id)
	}
	w := httptest.NewRecorder()
	h.HandleGetPathsConfig(w, httptest.NewRequest("GET", "/api/config/ocode/paths?session_id="+id, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	var body struct {
		ExtraAllowedPaths []string `json:"extra_allowed_paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !slicesEqualSet(body.ExtraAllowedPaths, "/disk-extra") {
		t.Fatalf("extra paths = %v, want [/disk-extra]", body.ExtraAllowedPaths)
	}
}

func TestHandleAddExtraDirRefreshesOnlyThatProjectsLiveAgents(t *testing.T) {
	h := testConfigHandler(t)
	projectA := isolatedProject(t, h)
	projectB := t.TempDir()
	agA := agent.NewAgent(nil, nil, nil, nil)
	agB := agent.NewAgent(nil, nil, nil, nil)
	t.Cleanup(func() {
		agA.Shutdown()
		agB.Shutdown()
	})
	agA.SetWorkDir(projectA)
	agB.SetWorkDir(projectB)
	h.mu.Lock()
	h.agents = map[string]*agentSession{
		"ses-a": {agent: agA},
		"ses-b": {agent: agB},
	}
	h.mu.Unlock()

	if w := postAddExtraDir(t, h, `{"path":"/scratch"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	rootA, ok := tool.NormalizeRootPath("/scratch")
	if !ok {
		t.Fatalf("normalize /scratch failed")
	}
	gotA := agA.ExtraAllowedPaths()
	if len(gotA) != 1 || gotA[0] != rootA {
		t.Fatalf("project A agent extra roots = %v, want [%s]", gotA, rootA)
	}
	if gotB := agB.ExtraAllowedPaths(); len(gotB) != 0 {
		t.Fatalf("project B agent inherited extra roots: %v", gotB)
	}
}

func TestHandleRemoveExtraDirRemovesProjectEntryAndKeepsOtherKeys(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)
	settings := filepath.Join(project, ".ocode", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"extra_allowed_paths":["/proj","/glob"],"keep":1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	remove := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.HandleRemoveExtraDir(w, httptest.NewRequest("DELETE", "/api/config/ocode/paths/extra?path="+p, nil))
		return w
	}
	if w := remove("/proj"); w.Code != http.StatusOK {
		t.Fatalf("remove /proj: status = %d, body=%s", w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "/proj") || !strings.Contains(string(raw), "/glob") || !strings.Contains(string(raw), `"keep"`) {
		t.Errorf("project settings after remove = %s, want /proj gone, /glob and other keys kept", raw)
	}
	if got, _ := effectiveExtraPaths(t); !slicesEqualSet(got, "/glob") {
		t.Errorf("effective paths = %v, want only /glob", got)
	}

	if w := remove("/glob"); w.Code != http.StatusOK {
		t.Fatalf("remove /glob: status = %d", w.Code)
	}
	if got, _ := effectiveExtraPaths(t); len(got) != 0 {
		t.Errorf("effective paths after removing both = %v, want none", got)
	}
}

func TestHandleAddExtraDirDedupesEquivalentSpellingFromAnotherWriter(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)
	// Another writer saved "/scratch" after this handler loaded its snapshot.
	if _, err := config.AddProjectExtraAllowedPath(project, "/scratch", sameExtraRoot); err != nil {
		t.Fatal(err)
	}
	if w := postAddExtraDir(t, h, `{"path":"/scratch/"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	if got, _ := effectiveExtraPaths(t); len(got) != 1 {
		t.Errorf("extra paths on disk = %v, want one entry for the root", got)
	}
}

func TestHandleRemoveExtraDirMatchesEquivalentSpelling(t *testing.T) {
	h := testConfigHandler(t)
	isolatedProject(t, h)
	postAddExtraDir(t, h, `{"path":"/scratch"}`)
	w := httptest.NewRecorder()
	h.HandleRemoveExtraDir(w, httptest.NewRequest("DELETE", "/api/config/ocode/paths/extra?path=/scratch/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	if got, _ := effectiveExtraPaths(t); len(got) != 0 {
		t.Errorf("extra paths after removing an equivalent spelling = %v, want none", got)
	}
}

func TestHandleRemoveExtraDirMalformedProjectFileChangesNothing(t *testing.T) {
	h := testConfigHandler(t)
	project := isolatedProject(t, h)
	settings := filepath.Join(project, ".ocode", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.HandleRemoveExtraDir(w, httptest.NewRequest("DELETE", "/api/config/ocode/paths/extra?path=/glob", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{not json` {
		t.Errorf("malformed project settings were modified: %q", raw)
	}
}

func TestHandleRemoveExtraDirRequiresPath(t *testing.T) {
	h := testConfigHandler(t)
	isolatedProject(t, h)
	w := httptest.NewRecorder()
	h.HandleRemoveExtraDir(w, httptest.NewRequest("DELETE", "/api/config/ocode/paths/extra", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

// slicesEqualSet reports whether got holds exactly the want entries, in any order.
func slicesEqualSet(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(got))
	for _, g := range got {
		seen[g] = true
	}
	for _, w := range want {
		if !seen[w] {
			return false
		}
	}
	return true
}

// The Settings form PUTs a whole map it read at mount. The Models view's
// enabled toggle must not depend on that map: a model registered after the
// form loaded survives a toggle of another model, and only enabled changes.
func TestHandleSetLocalModelEnabledKeepsOtherModels(t *testing.T) {
	h := testConfigHandler(t)
	const first = "local/toggle-first"
	const later = "local/toggle-added-later"
	if err := config.SaveLocalModelConfig(first, true, 2, 4096); err != nil {
		t.Fatal(err)
	}
	// The stale snapshot a mounted form holds.
	snap := httptest.NewRecorder()
	h.HandleGetLocalModelsConfig(snap, httptest.NewRequest("GET", "/api/config/ocode/local-models", nil))
	if snap.Code != http.StatusOK {
		t.Fatalf("GET status = %d", snap.Code)
	}
	if err := config.SaveLocalModelConfig(later, true, 1, 2048); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	h.HandleSetLocalModelEnabled(w, httptest.NewRequest("POST", "/api/config/ocode/local-models/enabled",
		strings.NewReader(`{"id":"`+first+`","enabled":false}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
	}
	var got map[string]config.LocalModelConfig
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("response has %d models, want 2 (the later-added one must survive): %s", len(got), w.Body.String())
	}
	if got[first].Enabled || got[first].MaxParallel != 2 || got[first].ContextSize != 4096 || got[first].Port < config.LocalModelPortRangeStart {
		t.Fatalf("toggled model = %+v, want enabled=false with its other fields kept", got[first])
	}
	if l := got[later]; !l.Enabled || l.MaxParallel != 1 || l.ContextSize != 2048 {
		t.Fatalf("later model = %+v, want it unchanged", l)
	}
	h.mu.Lock()
	mirror := h.cfg.Ocode.LocalModels
	h.mu.Unlock()
	if len(mirror) != 2 || mirror[first] != got[first] {
		t.Fatalf("in-memory mirror %v does not match the saved map %v", mirror, got)
	}

	// An unknown id is 404 and leaves the disk alone.
	w = httptest.NewRecorder()
	h.HandleSetLocalModelEnabled(w, httptest.NewRequest("POST", "/api/config/ocode/local-models/enabled",
		strings.NewReader(`{"id":"local/nope","enabled":true}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown id status = %d, want 404", w.Code)
	}
	disk, err := config.LocalModelConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(disk) != 2 || disk[first].Enabled {
		t.Fatalf("unknown id changed the disk: %v", disk)
	}

	// enabled is required: a body without it must not disable the model.
	w = httptest.NewRecorder()
	h.HandleSetLocalModelEnabled(w, httptest.NewRequest("POST", "/api/config/ocode/local-models/enabled",
		strings.NewReader(`{"id":"`+later+`"}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing enabled status = %d, want 400", w.Code)
	}
	if disk, _ := config.LocalModelConfigs(); !disk[later].Enabled {
		t.Fatal("a body without enabled changed the model")
	}
}
