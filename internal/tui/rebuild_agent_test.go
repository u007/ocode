package tui

import (
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// rebuildAgentClient replaces m.agent wholesale, so it must re-apply the same
// live wiring installAgent performs — most critically wireCompactCallbacks
// (whose doc comment requires re-invocation whenever m.agent is replaced).
// Without it the rebuilt agent's OnCompact is nil: the next auto-compaction's
// result is silently dropped, pendingCompactUIIdx never clears, and both
// compaction and input submission stay gated off for the rest of the session.
func TestRebuildAgentClientRewiresCompactCallbacks(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(fakeCompactSummaryClient{}, nil, cfg, nil)

	m := model{
		config:         cfg,
		agent:          prev,
		compactCh:      make(chan agent.CompactResult, 4),
		compactStartCh: make(chan struct{}, 4),
		recapCh:        make(chan recapFinishedMsg, 1),
		usageCh:        make(chan usageEvent, 16),
	}

	m.rebuildAgentClient()

	if m.agent == nil {
		t.Fatal("rebuildAgentClient left m.agent nil")
	}
	if m.agent == prev {
		t.Fatal("rebuildAgentClient did not replace the agent")
	}
	if m.agent.OnCompact == nil {
		t.Error("rebuilt agent has nil OnCompact — compaction results would be silently dropped")
	}
	if m.agent.OnCompactStart == nil {
		t.Error("rebuilt agent has nil OnCompactStart — compacting indicator would never show")
	}
	if m.agent.OnRecap == nil {
		t.Error("rebuilt agent has nil OnRecap")
	}
	if m.agent.OnUsage == nil {
		t.Error("rebuilt agent has nil OnUsage")
	}
}

func requireAgentExtraRoot(t *testing.T, ag *agent.Agent, want string) {
	t.Helper()
	norm, ok := tool.NormalizeRootPath(want)
	if !ok {
		t.Fatalf("normalize %q failed", want)
	}
	for _, r := range ag.ExtraAllowedPaths() {
		if r == norm {
			return
		}
	}
	t.Fatalf("agent extra roots = %v, want %s", ag.ExtraAllowedPaths(), norm)
}

func TestRebuildAgentClientReloadsProjectExtraAllowedPaths(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	workDir := t.TempDir()
	extra := t.TempDir()
	same := func(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }
	if _, err := config.AddProjectExtraAllowedPath(workDir, extra, same); err != nil {
		t.Fatalf("seed project extras: %v", err)
	}
	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(fakeCompactSummaryClient{}, nil, cfg, nil)
	m := model{
		config:         cfg,
		agent:          prev,
		workDir:        workDir,
		compactCh:      make(chan agent.CompactResult, 4),
		compactStartCh: make(chan struct{}, 4),
		recapCh:        make(chan recapFinishedMsg, 1),
		usageCh:        make(chan usageEvent, 16),
	}
	m.rebuildAgentClient()
	if m.agent == nil {
		t.Fatal("rebuildAgentClient left m.agent nil")
	}
	requireAgentExtraRoot(t, m.agent, extra)
}

func TestInstallAgentReloadsProjectExtraAllowedPaths(t *testing.T) {
	workDir := t.TempDir()
	extra := t.TempDir()
	same := func(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }
	if _, err := config.AddProjectExtraAllowedPath(workDir, extra, same); err != nil {
		t.Fatalf("seed project extras: %v", err)
	}
	m := chatFolderModel(t, workDir)
	next := newTestAgent(nil, nil, &config.Config{}, nil)
	m.installAgent(next)
	if m.agent != next {
		t.Fatal("installAgent did not install the replacement agent")
	}
	requireAgentExtraRoot(t, next, extra)
}

func TestRebuildAgentClientClearsStalePendingSubmit(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(fakeCompactSummaryClient{}, nil, cfg, nil)

	m := model{
		config:             cfg,
		agent:              prev,
		pendingSubmit:      "queued message",
		pendingSubmitAgent: prev,
		compactCh:          make(chan agent.CompactResult, 4),
		compactStartCh:     make(chan struct{}, 4),
		recapCh:            make(chan recapFinishedMsg, 1),
		usageCh:            make(chan usageEvent, 16),
	}

	m.rebuildAgentClient()

	if m.pendingSubmit != "" {
		t.Fatalf("pendingSubmit not cleared: %q", m.pendingSubmit)
	}
	if m.pendingSubmitAgent != nil {
		t.Fatalf("pendingSubmitAgent not cleared: %#v", m.pendingSubmitAgent)
	}
}

func TestRebuildAgentClientPreservesOpenCodeSessionID(t *testing.T) {
	cfg := &config.Config{Model: "opencode-go/mimo-v2.5"}
	prev := newTestAgent(&agent.GenericClient{Provider: "opencode-go"}, nil, cfg, nil)
	prev.SetOpenCodeSessionID("tui-session")

	m := model{
		config:         cfg,
		sessionID:      "tui-session",
		agent:          prev,
		compactCh:      make(chan agent.CompactResult, 4),
		compactStartCh: make(chan struct{}, 4),
		recapCh:        make(chan recapFinishedMsg, 1),
		usageCh:        make(chan usageEvent, 16),
	}
	m.rebuildAgentClient()

	if m.agent == nil {
		t.Fatal("rebuildAgentClient left m.agent nil")
	}
	if got := m.agent.OpenCodeSessionID(); got != "tui-session" {
		t.Fatalf("rebuilt agent OpenCode session ID = %q, want %q", got, "tui-session")
	}
}

// Every agent replacement must re-bind the fresh snapshot store to the
// current session: a store with no session id journals nothing and
// rehydrates nothing, so after a /model switch, MCP rebuild, or connect-flow
// rebuild the Changes tab emptied and later edits were lost on resume.
func TestRebuildAgentClientBindsChangesSession(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(fakeCompactSummaryClient{}, nil, cfg, nil)
	m := model{
		config:         cfg,
		agent:          prev,
		sessionID:      "ses_rebuild",
		compactCh:      make(chan agent.CompactResult, 4),
		compactStartCh: make(chan struct{}, 4),
		recapCh:        make(chan recapFinishedMsg, 1),
		usageCh:        make(chan usageEvent, 16),
	}

	m.rebuildAgentClient()

	if got := m.agent.ChangesSessionID(); got != "ses_rebuild" {
		t.Fatalf("rebuilt agent changes session = %q, want ses_rebuild", got)
	}
}

func TestInstallAgentBindsChangesSession(t *testing.T) {
	next := newTestAgent(nil, nil, nil, nil)
	t.Cleanup(next.Shutdown)
	m := model{config: &config.Config{}, sessionID: "ses_install"}

	m.installAgent(next)

	if got := m.agent.ChangesSessionID(); got != "ses_install" {
		t.Fatalf("installed agent changes session = %q, want ses_install", got)
	}
}

// A live permission toggle (yolo, a rule, auto-permission) lives only on the
// current agent's PermissionManager — the TUI's m.config snapshot predates it.
// Replacing the agent from m.config without carrying the live state over reset
// the mode to normal, so picking the Claude Code model after enabling yolo ran
// the CLI in manual mode and the approval bridge kept asking.
func TestModelSwitchCarriesPermissionState(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(nil, nil, cfg, nil)
	t.Cleanup(prev.Shutdown)
	prev.Permissions().SetMode(agent.PermissionModeYOLO)
	prev.Permissions().SetAutoPermissionEnabled(true)
	prev.Permissions().SetRule("bash", agent.PermissionDeny)

	m := model{config: cfg, agent: prev}
	cmd := m.finishModelSwitchWithGen("deepseek/deepseek-reasoner", 1)
	if cmd == nil {
		t.Fatal("model switch returned no command")
	}
	raw := cmd()
	msg, ok := raw.(modelSwitchDoneMsg)
	if !ok {
		t.Fatalf("switch command returned %T, want modelSwitchDoneMsg", raw)
	}
	if msg.err != nil || msg.next == nil {
		t.Fatalf("switch failed: err=%v next=%v", msg.err, msg.next)
	}
	t.Cleanup(func() { msg.next.Shutdown() })

	pm := msg.next.Permissions()
	if got := pm.Mode(); got != agent.PermissionModeYOLO {
		t.Fatalf("permission mode after model switch = %q, want yolo", got)
	}
	if !pm.AutoPermissionEnabled() {
		t.Fatal("model switch dropped auto-permission state")
	}
	if got := pm.Check("bash"); got != agent.PermissionDeny {
		t.Fatalf("model switch dropped rule bash=deny, got %s", got)
	}
}

func TestRebuildAgentClientCarriesPermissionState(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	cfg := &config.Config{Model: "deepseek/deepseek-chat"}
	prev := newTestAgent(fakeCompactSummaryClient{}, nil, cfg, nil)
	prev.Permissions().SetMode(agent.PermissionModeYOLO)
	prev.Permissions().SetAutoPermissionEnabled(true)
	prev.Permissions().SetRule("bash", agent.PermissionDeny)

	m := model{
		config:         cfg,
		agent:          prev,
		compactCh:      make(chan agent.CompactResult, 4),
		compactStartCh: make(chan struct{}, 4),
		recapCh:        make(chan recapFinishedMsg, 1),
		usageCh:        make(chan usageEvent, 16),
	}

	m.rebuildAgentClient()

	pm := m.agent.Permissions()
	if got := pm.Mode(); got != agent.PermissionModeYOLO {
		t.Fatalf("permission mode after rebuild = %q, want yolo", got)
	}
	if !pm.AutoPermissionEnabled() {
		t.Fatal("rebuild dropped auto-permission state")
	}
	if got := pm.Check("bash"); got != agent.PermissionDeny {
		t.Fatalf("rebuild dropped rule bash=deny, got %s", got)
	}
}
