package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// TestReconcileProfileAgentRebuildsOnPreferenceMemoryToggle pins that flipping
// the preference-memory flag reaches a live session: the fragment is baked into
// the cached system prompt, so reconcile must rebuild, then keep the rebuilt
// agent on the next pass.
func TestReconcileProfileAgentRebuildsOnPreferenceMemoryToggle(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	proj := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, proj)

	ready := make(chan struct{})
	close(ready)
	h.mcpCache = &mcpCache{ready: ready, tools: []tool.Tool{}, errs: nil}

	h.mu.Lock()
	h.cfg.Ocode.PreferenceMemoryEnabled = false
	h.mu.Unlock()
	as, stage, err := h.buildAgentSession(id, "opencode-go/deepseek-v4-flash", nil, proj)
	if err != nil {
		t.Fatalf("build agent: %v (stage %s)", err, stage)
	}
	defer as.agent.Shutdown()
	if as.agent.PreferenceMemoryEnabled() {
		t.Fatalf("agent built with preference memory off reports enabled")
	}
	h.replaceAgentSession(id, as)

	h.mu.Lock()
	h.cfg.Ocode.PreferenceMemoryEnabled = true
	h.mu.Unlock()

	reb, err := h.reconcileProfileAgent(id, as, as.model)
	if err != nil {
		t.Fatalf("reconcile (after toggle on): %v", err)
	}
	if reb == as {
		t.Fatalf("expected a rebuilt agent after the preference-memory toggle")
	}
	defer reb.agent.Shutdown()
	if !reb.agent.PreferenceMemoryEnabled() {
		t.Fatalf("rebuilt agent still has preference memory off")
	}

	again, err := h.reconcileProfileAgent(id, reb, reb.model)
	if err != nil {
		t.Fatalf("reconcile (no further change): %v", err)
	}
	if again != reb {
		t.Fatalf("a reconcile with no toggle change must keep the rebuilt agent")
	}
}

// TestHandleFeaturesConfigPreferenceMemory pins the features endpoint contract
// for the opt-in toggle: GET reports it off by default, PUT applies an explicit
// value, and an omitted key keeps the stored value.
func TestHandleFeaturesConfigPreferenceMemory(t *testing.T) {
	h := testConfigHandler(t)
	h.mu.Lock()
	h.cfg.Ocode.PreferenceMemoryEnabled = false
	h.mu.Unlock()

	put := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.HandleSetFeaturesConfig(w, httptest.NewRequest("PUT", "/api/config/ocode/features", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body=%s", w.Code, w.Body.String())
		}
	}
	stored := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.cfg.Ocode.PreferenceMemoryEnabled
	}

	put(`{"memory_enabled":true,"doc_prompt_enabled":false}`)
	if stored() {
		t.Fatal("an absent preference_memory_enabled key must keep the stored OFF")
	}
	put(`{"memory_enabled":true,"doc_prompt_enabled":false,"preference_memory_enabled":true}`)
	if !stored() {
		t.Fatal("preference_memory_enabled=true was not applied")
	}
	put(`{"memory_enabled":true,"doc_prompt_enabled":false}`)
	if !stored() {
		t.Fatal("an absent key must not reset a stored true")
	}

	w := httptest.NewRecorder()
	h.HandleGetFeaturesConfig(w, httptest.NewRequest("GET", "/api/config/ocode/features", nil))
	var resp struct {
		PreferenceMemoryEnabled bool `json:"preference_memory_enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if !resp.PreferenceMemoryEnabled {
		t.Error("GET reports preference_memory_enabled=false, want true")
	}
}

// TestConfigurePulseAgentTurnsPreferenceMemoryOff pins that the Pulse assistant
// never carries the preference-memory fragment, even when the user's flag is on.
func TestConfigurePulseAgentTurnsPreferenceMemoryOff(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := pulseTestHandler(t)
	cfg := &config.Config{}
	cfg.Ocode.PreferenceMemoryEnabled = true
	ag := agent.NewAgent(nil, nil, cfg, nil)
	if !ag.PreferenceMemoryEnabled() {
		t.Fatal("precondition: agent built with the flag on must report it enabled")
	}
	h.configurePulseAgent(ag, cfg)
	t.Cleanup(ag.Shutdown)
	if ag.PreferenceMemoryEnabled() {
		t.Fatal("configurePulseAgent left preference memory enabled")
	}
	for _, m := range ag.BasePromptMessages() {
		if strings.HasPrefix(m.Content, "[ocode:preference_memory]") {
			t.Fatal("Pulse agent has a [ocode:preference_memory] message")
		}
	}
}
