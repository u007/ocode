package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/computer"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/plugins"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/usage"
	"github.com/u007/ocode/internal/velowatch"
)

// bootstrapMCPTimeout bounds the MCP tool enumeration wait during session
// bootstrap (30s per the design spec). Bootstrap proceeds without stragglers
// and emits a session_bootstrap warning event instead of hanging the first
// turn of a session.
const bootstrapMCPTimeout = 30 * time.Second

// turnHeartbeatInterval is how often a running turn emits turn_heartbeat on
// the event bus (10s per the design spec). Tests may shorten the interval on
// the Handler before starting a turn.
const turnHeartbeatInterval = 10 * time.Second

// This file owns the lifecycle of per-session agents and the execution of a
// single turn.
//
// The invariant every caller must respect: **h.mu is a short-lived map lock,
// never a work lock.** It may only be held while looking a session up in
// h.agents or inserting one — never across agent construction, an LLM call, a
// Step, or a compaction. Holding it across slow work serializes the whole
// server: every other session's send, the run-state polls, the config
// endpoints and the desktop shell's dock badge all take h.mu, so one busy
// session makes every other session look stuck. That was the original
// "session doesn't run while another session is running" bug.

// agentKey is the h.agents map key for a session id. Every read and write of
// h.agents goes through it, so "claude:<id>" and "claude-<id>" address one
// agent (see session.CanonicalID).
func agentKey(id string) string {
	return session.CanonicalID(id)
}

// lookupAgentSession returns the live agent session for id, or nil. It holds
// h.mu only for the map read.
func (h *Handler) lookupAgentSession(id string) *agentSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.agents[agentKey(id)]
}

// spentUSDMetadataKey is the session-metadata key holding the per-session
// accumulated LLM spend (USD), written at turn end and read back for a
// restored (non-live) session.
//
// It is deliberately the same key the TUI's sidebarTelemetry writes and reads
// (telemetryFromSessionMetadata), so a session that moves between the TUI and
// a headless web/desktop turn keeps ONE running total, and a session created
// by the TUI shows its history in the web sidebar instead of starting at 0.
const spentUSDMetadataKey = "spend"
const activeCwdMetadataKey = session.ActiveCwdMetadataKey

// Per-session token-count metadata keys. These are deliberately the exact keys
// the TUI's sidebarTelemetry writes and reads (metadata() /
// telemetryFromSessionMetadata in internal/tui/model.go), so a session that
// moves between the TUI and a headless web/desktop turn keeps ONE running
// total, and a session created by the TUI shows its token history in the web
// sidebar instead of starting at 0. "billed_tokens" is the total; the TUI also
// accepts the legacy "prompt_tokens"/"completion_tokens"/"total_tokens" names.
const (
	inputTokensMetadataKey  = "input_tokens"
	outputTokensMetadataKey = "output_tokens"
	cachedTokensMetadataKey = "cached_tokens"
	billedTokensMetadataKey = "billed_tokens"
)

// addSpendUSD adds v USD to the session's accumulated spend. Safe for
// concurrent use (atomic).
func (as *agentSession) addSpendUSD(v float64) {
	if as == nil || v == 0 {
		return
	}
	as.spentMicros.Add(int64(math.Round(v * 1e6)))
}

// seedSpend raises the accumulator to a restored session total, never lowers
// it. Called at agent build with the persisted total and at a rebuild with the
// outgoing agent's live total, so the gauge never regresses to 0 when an agent
// is rebuilt (profile reconcile, model switch, plugin reload, idle eviction,
// server restart) — that regression was why a session's spend history
// disappeared.
func (as *agentSession) seedSpend(usd float64) {
	if as == nil || usd <= 0 {
		return
	}
	micros := int64(math.Round(usd * 1e6))
	for {
		cur := as.spentMicros.Load()
		if micros <= cur || as.spentMicros.CompareAndSwap(cur, micros) {
			return
		}
	}
}

// pinnedMCPServersMetadataKey is the session-metadata key holding the MCP server
// names pinned at session creation (ChatRequest.PinnedMCPServers). Discovery
// keeps every tool of a pinned server attached for the session.
const pinnedMCPServersMetadataKey = "pinned_mcp_servers"

// pinnedMCPServersFromMetadata reads the persisted pinned MCP server names. An
// absent key is nil with no error. A JSON round trip yields []any, so both that
// and []string are accepted. Any other type, or a non-string element, is an error.
func pinnedMCPServersFromMetadata(md map[string]any) ([]string, error) {
	raw, ok := md[pinnedMCPServersMetadataKey]
	if !ok {
		return nil, nil
	}
	switch v := raw.(type) {
	case []string:
		return v, nil
	case []any:
		names := make([]string, 0, len(v))
		for i, elem := range v {
			name, isString := elem.(string)
			if !isString {
				return nil, fmt.Errorf("%s[%d] is %T, want string", pinnedMCPServersMetadataKey, i, elem)
			}
			names = append(names, name)
		}
		return names, nil
	default:
		return nil, fmt.Errorf("%s is %T, want a list of strings", pinnedMCPServersMetadataKey, raw)
	}
}

// sessionSpendFromMetadata extracts the persisted per-session spend total from
// transcript metadata, tolerating the numeric shapes a JSON round-trip can
// produce (float64) and typed writers (int, int64, float32).
func sessionSpendFromMetadata(md map[string]any) float64 {
	if md == nil {
		return 0
	}
	switch v := md[spentUSDMetadataKey].(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int64:
		return float64(v)
	case int:
		return float64(v)
	}
	return 0
}

// sessionUsageFromMetadata extracts the persisted per-session token totals from
// transcript metadata, tolerating the numeric shapes a JSON round-trip can
// produce. Keys match the TUI's sidebarTelemetry; the legacy names are accepted
// as a fallback (and override the new keys only when the new ones are absent).
func sessionUsageFromMetadata(md map[string]any) (in, out, cached, total int64) {
	if md == nil {
		return 0, 0, 0, 0
	}
	in = int64FromMetadata(md, inputTokensMetadataKey)
	out = int64FromMetadata(md, outputTokensMetadataKey)
	cached = int64FromMetadata(md, cachedTokensMetadataKey)
	total = int64FromMetadata(md, billedTokensMetadataKey)
	if in == 0 {
		in = int64FromMetadata(md, "prompt_tokens")
	}
	if out == 0 {
		out = int64FromMetadata(md, "completion_tokens")
	}
	if total == 0 {
		total = int64FromMetadata(md, "total_tokens")
	}
	return in, out, cached, total
}

// int64FromMetadata reads the first key whose value converts to a non-zero
// int64, tolerating the numeric shapes a JSON round-trip can produce.
func int64FromMetadata(md map[string]any, key string) int64 {
	switch v := md[key].(type) {
	case int:
		return int64(v)
	case int8:
		return int64(v)
	case int16:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case float32:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}

// tokenCountsFromMessage returns the token counts a single assistant/tool
// message contributes, normalized so a provider that folds cache reads into the
// prompt count does not double-count them:
//   - in:    NormalizedPromptTokens (excludes cache reads)
//   - out:   CompletionTokens
//   - cached: CacheReadTokens + CacheWriteTokens
//   - total: TotalTokens when reported, else in + out (mirrors the TUI's
//     sidebarTelemetry.addMessage, which deliberately excludes the cache split
//     from its fallback total).
func tokenCountsFromMessage(msg agent.Message) (in, out, cached, total int64) {
	u := msg.Usage
	if u == nil {
		return 0, 0, 0, 0
	}
	in = u.NormalizedPromptTokens()
	total = in
	if u.CompletionTokens != nil {
		out = *u.CompletionTokens
		total += out
	}
	if u.CacheReadTokens != nil {
		cached += *u.CacheReadTokens
	}
	if u.CacheWriteTokens != nil {
		cached += *u.CacheWriteTokens
	}
	if u.TotalTokens != nil {
		total = *u.TotalTokens
	}
	return in, out, cached, total
}

// addUsageFromMessages adds the token counts of a Step's new messages to the
// session total. Like addSpendFromMessages it sums only the Step delta, never
// the whole transcript, to avoid double counting.
func (as *agentSession) addUsageFromMessages(msgs []agent.Message) {
	if as == nil {
		return
	}
	var in, out, cached, total int64
	for i := range msgs {
		mi, mo, mc, mt := tokenCountsFromMessage(msgs[i])
		in += mi
		out += mo
		cached += mc
		total += mt
	}
	as.inTokens.Add(in)
	as.outTokens.Add(out)
	as.cachedTokens.Add(cached)
	as.totalTokens.Add(total)
}

// countMessageLive adds one streamed assistant message's usage and spend to the
// session totals the moment it completes, so the sidebar moves per round
// instead of only when Step returns. It reports whether the message was
// counted; the turn-end sum skips it (dropLiveCounted).
func (as *agentSession) countMessageLive(m agent.Message) bool {
	if as == nil || m.Usage == nil {
		return false
	}
	if _, dup := as.liveCounted.LoadOrStore(m.Usage, struct{}{}); dup {
		return false
	}
	one := []agent.Message{m}
	as.addSpendFromMessages(one)
	as.addUsageFromMessages(one)
	return true
}

// dropLiveCounted returns msgs without the ones countMessageLive already
// counted, and forgets them.
func (as *agentSession) dropLiveCounted(msgs []agent.Message) []agent.Message {
	out := make([]agent.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Usage != nil {
			if _, ok := as.liveCounted.LoadAndDelete(m.Usage); ok {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// addRawUsage accumulates side-channel LLM token counts (advisor, compaction,
// title generation, sub-agent tasks, …) that do not produce agent.Message
// values. Mirrors the TUI's sidebarTelemetry.addRawUsage.
func (as *agentSession) addRawUsage(promptTokens, completionTokens, cacheReadTokens, cacheWriteTokens int64) {
	if as == nil {
		return
	}
	as.inTokens.Add(promptTokens)
	as.outTokens.Add(completionTokens)
	as.cachedTokens.Add(cacheReadTokens + cacheWriteTokens)
	as.totalTokens.Add(promptTokens + completionTokens)
}

// seedUsage raises the token accumulators to a restored session total, never
// lowers any field. Called at agent build with the persisted totals and at a
// rebuild with the outgoing agent's live totals so a session's token history
// survives an agent rebuild (profile reconcile, model switch, idle eviction,
// server restart) instead of resetting to 0 — the same contract as seedSpend.
func (as *agentSession) seedUsage(in, out, cached, total int64) {
	if as == nil {
		return
	}
	raise(&as.inTokens, in)
	raise(&as.outTokens, out)
	raise(&as.cachedTokens, cached)
	raise(&as.totalTokens, total)
}

// raise atomically moves n to at least v (never lowers it).
func raise(n *atomic.Int64, v int64) {
	if v <= 0 {
		return
	}
	for {
		cur := n.Load()
		if v <= cur || n.CompareAndSwap(cur, v) {
			return
		}
	}
}

// usageSnapshot returns the session's accumulated token counts.
func (as *agentSession) usageSnapshot() (in, out, cached, total int64) {
	if as == nil {
		return 0, 0, 0, 0
	}
	return as.inTokens.Load(), as.outTokens.Load(), as.cachedTokens.Load(), as.totalTokens.Load()
}

// hasUsage reports whether any token count has been accumulated.
func (as *agentSession) hasUsage() bool {
	in, out, cached, total := as.usageSnapshot()
	return in > 0 || out > 0 || cached > 0 || total > 0
}

// spendUSD returns the session's accumulated spend in USD.
func (as *agentSession) spendUSD() float64 {
	if as == nil {
		return 0
	}
	return float64(as.spentMicros.Load()) / 1e6
}

// addSpendFromMessages adds the Spend of a Step's new messages to the
// session total. The main turn's spend lives on its assistant/tool messages;
// summing the Step delta (never the whole transcript) avoids double counting.
func (as *agentSession) addSpendFromMessages(msgs []agent.Message) {
	var delta float64
	for i := range msgs {
		if msgs[i].Spend != nil {
			delta += *msgs[i].Spend
		}
	}
	as.addSpendUSD(delta)
}

// persistSessionTelemetry writes the session's accumulated spend and token
// counts into its transcript metadata so the web/desktop sidebar survives an
// agent rebuild, idle eviction, or server restart. Metadata-only, so it cannot
// conflict with filtered transcript rows (see session.UpdateMetadataForDir).
// The token keys are the same ones the TUI's sidebarTelemetry reads/writes, so
// the total is shared across surfaces.
//
// Nothing is written when every value is zero (a freshly built agent before its
// first turn), so an untouched session does not gain empty metadata.
func (h *Handler) persistSessionTelemetry(sessionID string, as *agentSession) {
	if sessionID == "" || as == nil {
		return
	}
	spend := as.spendUSD()
	in, out, cached, total := as.usageSnapshot()
	if spend == 0 && in == 0 && out == 0 && cached == 0 && total == 0 {
		return
	}
	projectRoot := h.sessionProjectRoot(sessionID)
	if projectRoot == "" {
		return
	}
	if err := session.UpdateMetadataForDir(projectRoot, sessionID, func(md map[string]any) {
		if spend > 0 {
			md[spentUSDMetadataKey] = spend
		}
		if in > 0 {
			md[inputTokensMetadataKey] = in
		}
		if out > 0 {
			md[outputTokensMetadataKey] = out
		}
		if cached > 0 {
			md[cachedTokensMetadataKey] = cached
		}
		if total > 0 {
			md[billedTokensMetadataKey] = total
		}
	}); err != nil {
		log.Printf("serve: persist telemetry for %s: %v", sessionID, err)
	}
}

// recordTurnUsage writes one usage-ledger row per Step message that carried
// provider usage, attributed to sessionID — the headless counterpart of the
// TUI's recordUsageFromMessage (internal/tui/model.go). Written
// asynchronously so a slow ledger write never blocks the turn; failures are
// logged, never fatal. promptTokens is normalized (excludes cache reads) so
// ledger ratios stay uniform across providers.
func (h *Handler) recordTurnUsage(sessionID string, as *agentSession, msgs []agent.Message) {
	provider := ""
	if as != nil && as.agent != nil {
		provider = as.agent.GetProvider()
	}
	for i := range msgs {
		msg := msgs[i]
		if msg.Usage == nil && msg.Spend == nil {
			continue
		}
		model := msg.Model
		if model == "" && as != nil {
			model = as.model
		}
		promptTokens := int64(0)
		completionTokens := int64(0)
		cacheReadTokens := int64(0)
		totalTokens := int64(0)
		if u := msg.Usage; u != nil {
			promptTokens = u.NormalizedPromptTokens()
			if u.CompletionTokens != nil {
				completionTokens = *u.CompletionTokens
			}
			if u.CacheReadTokens != nil {
				cacheReadTokens = *u.CacheReadTokens
			}
			if u.TotalTokens != nil {
				totalTokens = *u.TotalTokens
			} else {
				totalTokens = promptTokens + cacheReadTokens + completionTokens
			}
		}
		spend := 0.0
		if msg.Spend != nil {
			spend = *msg.Spend
		}
		crashguard.Go(func() {
			if err := usage.RecordUsageForSession(time.Now(), sessionID, model, provider,
				promptTokens, completionTokens, cacheReadTokens, totalTokens, spend); err != nil {
				log.Printf("usage: record for session %s: %v", sessionID, err)
			}
		})
	}
}

// advisorFlag reads the shared advisor gate under h.mu (it is flipped from the
// web sidebar via handler_config.go).
func (h *Handler) advisorFlag() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.advisorEnabled
}

// projectHostFor returns the saved remote host for projectRoot when it is
// registered as a remote (SSH/WSL) project on THIS server, else "" for a local
// project. A non-empty result drives the environment prompt's "Project host"
// line, which tells the model that the project root belongs to another machine
// (remote-project chat traffic is proxied to that host's `ocode serve
// --remote` process, so the project files, shell, home, and config/session
// paths all resolve there — see
// docs/superpowers/plans/2026-09-17-remote-project-agent-on-host/).
//
// h.projects.List() takes the store's own mutex, so this must be called with no
// handler lock held (buildAgentSession already honors that).
func (h *Handler) projectHostFor(projectRoot string) string {
	if h.projects == nil || projectRoot == "" {
		return ""
	}
	for _, p := range h.projects.List() {
		if p.Host != "" && p.Path == projectRoot {
			return p.Host
		}
	}
	return ""
}

// browserToolFor returns the browser agent tool for a session's project when
// this server has a Chrome to drive (EnableBrowse set browseSurfaces), else nil.
// A remote project's session runs on its host, whose server registers the tool
// against that host's Chrome. This server builds no session for a project that
// has a host, so it never hands a remote project the local Chrome. The check
// depends only on the wiring and the project's host, never on whether tabs are
// open, so the cached tools array stays stable.
func (h *Handler) browserToolFor(projectRoot string, cfg *config.Config, boxes browserBoxes) tool.Tool {
	if h.browseSurfaces == nil || h.projectHostFor(projectRoot) != "" {
		return nil
	}
	maxDim := 0
	if cfg != nil {
		maxDim = cfg.Ocode.MaxImageDim
	}
	// A nil store stays a nil interface: a typed nil *browsertabs.Store would pass
	// the tool's nil check and then panic on the first strip read.
	var strip browserStrip
	if h.browserTabsStore != nil {
		strip = stripPublisher{store: h.browserTabsStore, bus: h.bus}
	}
	bt := newBrowserTool(projectRoot, agent.ResolveImageMaxDim(maxDim), strip, h.browseSurfaces)
	// boxes is nil for every session without the creation flag, so their tool is exactly the local one.
	if boxes != nil {
		return bt.withBoxes(boxes)
	}
	return bt
}

// buildAgentSession constructs a fresh agent session, emitting observable
// bootstrap stage events (session_bootstrap: model → tools → mcp → ready) and
// advancing the registry entry's bootstrap stage. **It must be called with no
// handler lock held**: every step here can block for a long time —
// InitBuiltinTools and LoadExternalTools touch the filesystem and can spawn
// plugin processes, NewAgent may auto-start a local model server, and the MCP
// wait is bounded by bootstrapMCPTimeout (an unreachable MCP server must not
// hang the first turn). The returned stage names the failing step when err is
// non-nil ("" on success), so callers can emit turn_error carrying it.
func (h *Handler) buildAgentSession(sessionID, model string, messages []agent.Message, projectRoot string) (*agentSession, string, error) {
	if model == "" {
		return nil, "model", fmt.Errorf("no model configured")
	}

	// Resolve effective profile per-session when windowId is bound, otherwise
	// fall back to env > window-state global (v1 global fallback).
	// mcpCache is read ONCE here under h.mu and carried on the session, so the
	// MCP wait below never reads the field unsynchronised (a reload swaps it)
	// and reconcileProfileAgent can tell which cache this agent was built from.
	h.mu.Lock()
	effCfg := h.cfg
	mcpCache := h.mcpCache
	h.mu.Unlock()
	var prof string
	if entry := h.sessions.Lookup(sessionID); entry != nil {
		prof = h.resolveSessionProfile(entry)
	} else {
		prof = h.globalEffectiveProfile()
	}
	if prof != "" {
		if cfg, _, err := config.LoadEffectiveForProfile(prof); err == nil {
			effCfg = cfg
		}
	}
	// Plugin MCP servers of THIS session's project. A session with no recorded
	// root falls back to the server's workDir, never the process cwd (a
	// desktop launch starts in /). The copy keeps the shared config untouched;
	// names already present win.
	// ownPluginMCP is set when the merge adds a server the shared config does
	// not carry (a project-local plugin): such a session loads its MCP tools from
	// its own config, not from the shared cache.
	ownPluginMCP := false
	if effCfg != nil {
		root := projectRoot
		if root == "" {
			root = h.workDir
		}
		sessionCfg := *effCfg
		merged := plugins.MergeMCPServers(&sessionCfg, root)
		ownPluginMCP = h.hasSessionOnlyPluginMCP(merged)
		effCfg = &sessionCfg
	}
	// Per-session reasoning level: copy the config so the override never
	// leaks into the shared h.cfg / profile cache.
	thinkingBudget := h.effectiveSessionThinkingBudget(sessionID)
	if effCfg != nil && effCfg.ThinkingBudget != thinkingBudget {
		c := *effCfg
		c.ThinkingBudget = thinkingBudget
		effCfg = &c
	}
	// Stage "model": LLM client + agent shell.
	h.publishBootstrapStage(sessionID, "model")
	client := agent.NewClientWithProfile(effCfg, model, prof)
	if client == nil {
		return nil, "model", fmt.Errorf("failed to create LLM client for model %q (check the model id has a provider prefix and its credentials are connected)", model)
	}
	// Profile debug: emit active profile + overrides to the log tab when the
	// dedicated toggle is on (default off). This surfaces per-window effective
	// profile, not just the global fallback, so the log tab explains exactly
	// which keys/model the next turn will use.
	if profDebug := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.cfg != nil && h.cfg.Ocode.ProfileDebug
	}(); profDebug {
		windowID := ""
		if entry := h.sessions.Lookup(sessionID); entry != nil {
			windowID = entry.WindowID
		}
		h.emitProfileDebugForWindow(windowID, prof, sessionID)
		// Also emit a session-scoped line with effective model/provider keys for
		// this specific build, so the log tab shows why a profile switch took
		// effect on this session's next turn.
		effModel := model
		if effCfg != nil && effCfg.Model != "" {
			effModel = effCfg.Model
		}
		activeLabel := prof
		if activeLabel == "" {
			activeLabel = "Default"
		}
		debuglog.Log.Append(debuglog.Entry{
			Kind:      debuglog.KindProfile,
			Message:   fmt.Sprintf("PROFILE session=%s window=%s active=%q effModel=%q project=%q", sessionID, windowID, activeLabel, effModel, projectRoot),
			SessionID: sessionID,
		})
	}
	// The agent's workdir comes from the registry entry's project root, not
	// the process cwd — multi-project sessions run against their own repo
	// (environment prompt, file-edit snapshots, permissions, discovery all
	// follow SetWorkDir). An empty projectRoot means "the server's project
	// dir", never the process cwd: the desktop .app launches with cwd "/", so
	// leaving workDir empty made confinedPath resolve relative tool paths
	// ("TODO.md") against "/" and reject them as outside the working directory.
	//
	// This normalisation is hoisted above every projectRoot consumer (the LSP
	// manager, the cron tool) on purpose. It used to sit just above SetWorkDir,
	// which meant everything built in between saw the RAW root — so a session
	// with no project resolved its per-project cron engine against "", a
	// different store directory from the default project's.
	if projectRoot == "" {
		projectRoot = h.workDir
	}
	// The session's persisted metadata decides whether its browser tool gets the
	// Upstash box backend, so it is read before any tool is built. The same load
	// feeds the seeding further down.
	prev, prevErr := session.LoadForDir(projectRoot, sessionID)
	upstashBrowser := false
	// Only a session with no transcript yet is new, and a new session has no flag.
	// Any other load error fails the build: reading it as "no flag" would drop the
	// box backend from a session that has it and change its tools array mid-session.
	if prevErr != nil && !errors.Is(prevErr, os.ErrNotExist) {
		slog.Error("session load for the upstash browser flag failed; session not built", "session", sessionID, "err", prevErr)
		return nil, "session-load", fmt.Errorf("session %s load: %w", sessionID, prevErr)
	}
	if prevErr == nil {
		on, ferr := upstashBrowserFromMetadata(prev.Metadata)
		if ferr != nil {
			slog.Error("session upstash browser flag unreadable; session not built", "session", sessionID, "err", ferr)
			return nil, "upstash-browser", fmt.Errorf("session %s upstash browser flag: %w", sessionID, ferr)
		}
		upstashBrowser = on
	}
	lspMgr := h.lspManagerFor(projectRoot)
	// The Pulse assistant gets no builtin tools (no bash, file, edit or task):
	// configurePulseAgent installs only its read-only tool set below.
	pulse := isPulseSession(sessionID)
	var tools []tool.Tool
	if !pulse {
		var computerDriver tool.ComputerDriver
		var computerDriverErr error
		if effCfg != nil && effCfg.Ocode.ComputerUse.Enabled {
			computerDriver, computerDriverErr = computer.New(h.computerSup)
		}
		tools = tool.InitBuiltinToolsWithComputerDriver(lspMgr, effCfg, h.cronToolService(projectRoot), computerDriver, computerDriverErr)
		// boxes stays a nil interface unless the session has the creation flag.
		var boxes browserBoxes
		if upstashBrowser {
			boxes = handlerBoxes{h: h}
		}
		if bt := h.browserToolFor(projectRoot, effCfg, boxes); bt != nil {
			tools = append(tools, bt)
		}
		// Built under this session's id, so a /reset-id rebuild gets the rekeyed
		// record without a lookup by any other id.
		tools = append(tools, &viewerStateTool{h: h, sessionID: sessionID})
	}
	if !pulse {
		// Peer-communication tools for other sessions. They get NO Allow rule:
		// with no rule the permission default is ask, so every call raises a
		// normal permission dialog. sessionCommTools also confines each target
		// to allowedProjectRoots and refuses this session's own id.
		for _, t := range h.sessionCommTools(sessionID) {
			tools = append(tools, t)
		}
	}
	ag := agent.NewAgent(client, tools, effCfg, lspMgr)
	ag.SetProfile(prof)
	if upstashBrowser {
		ag.SetBrowserBoxBackend(true)
		// The human-only start ask names the identity the box will restore. The
		// closure re-reads the project's assignment at ask time, so a change made
		// in Settings while the session runs is what the approver sees.
		ag.SetBrowserBoxLoginStateDetail(func() string {
			name, err := h.boxLoginStateFor(sessionID)
			if err != nil {
				return ""
			}
			return name
		})
	}
	if pulse {
		h.configurePulseAgent(ag, effCfg)
	}
	// SetWorkDir must come before SetSessionID: SetSessionID rehydrates the
	// changes store from its journal, and the store's base dir is only correct
	// once SetWorkDir has pointed it at projectRoot. Reversed, a desktop agent
	// (process cwd "/") rehydrated from the cwd's empty journal and showed no
	// changes for a session whose snapshots sit under the project.
	ag.SetWorkDir(projectRoot)
	// A server chat keeps its claude CLI process between turns; the TUI, sub-agents
	// and side queries close theirs after each turn.
	ag.SetClaudeCodeReuse(true)
	// The chat's stored working folder: the registry entry, else the persisted
	// metadata (a restart). A folder that no longer exists is dropped here, and
	// the first turn tells the user; see storedActiveCwd.
	var prevMetadata map[string]any
	if prevErr == nil {
		prevMetadata = prev.Metadata
	}
	activeCwd, droppedCwd := h.storedActiveCwd(sessionID, projectRoot, prevMetadata)
	if activeCwd != "" {
		ag.SetActiveCwd(activeCwd)
	}
	ag.SetSessionID(sessionID)
	// Replace the process-wide seed with THIS session's own advisor model and
	// trigger set (pinning the current default if the session has none yet).
	// effCfg may be a per-profile snapshot or a per-session copy, so without
	// this the advisor would follow a global value the chat never chose.
	ag.SetAdvisorConfig(h.advisorConfigSeed(sessionID))
	// Apply this session's own persisted permission-mode override, if any, so
	// every build path (bootstrap, profile reconcile, plugin reload) restores
	// the chat's mode. Per-session on purpose: one chat's yolo/sandbox toggle
	// must never leak into another chat or project. Resolution touches the
	// disk, so it happens here (no handler lock is held during construction).
	if mode, ok := sessionPermissionModeForDir(projectRoot, sessionID); ok {
		if pm := ag.Permissions(); pm != nil {
			pm.SetMode(mode)
		}
	} else {
		// No persisted per-session override: pick up the persisted default from
		// disk so a change made via Settings (or an external edit) is reflected
		// without a server restart.
		if ocfg, err := config.LoadOcodeConfigCopy(); err == nil && ocfg != nil && ocfg.Permissions.Mode != "" {
			if pm := ag.Permissions(); pm != nil {
				pm.SetMode(agent.PermissionMode(ocfg.Permissions.Mode))
			}
		}
	}
	// Tag the environment prompt when this project is a remote (SSH/WSL)
	// project, so the model knows the project root (and the paths around it)
	// belong to another machine. Empty for local projects, keeping their prompt
	// byte-identical.
	ag.SetProjectHost(h.projectHostFor(projectRoot))
	// Tell the <env> block that velo is available for this project. Resolve the
	// binary best-effort: a resolution failure reports Enabled:false (the menu
	// shows the error) rather than failing the session build. This only feeds
	// the prompt; the watcher itself is ensured below.
	if entry := config.VeloProjectFor(projectRoot); entry.Enabled {
		if bin, err := velowatch.ResolveBinaryPath(projectRoot, entry); err == nil {
			ag.SetVeloContext(agent.VeloContext{
				Enabled: true,
				Binary:  bin,
				Store:   filepath.Join(projectRoot, ".velo"),
			})
		}
	}
	// A session built for an enabled LOCAL project starts (or adopts) its velo
	// watcher, but never on this path: Ensure can run `velo version` and
	// `velo gitignore` (each bounded by velowatch's helper timeout) before
	// spawning, so doing it inline delays the first turn. Run it off the build
	// path; a failure is logged and never fails the session build.
	if projectRoot != "" && h.projectHostFor(projectRoot) == "" {
		if mgr := h.veloManager(); mgr != nil {
			root := projectRoot
			crashguard.Go(func() {
				if err := mgr.Ensure(root); err != nil {
					log.Printf("velo: ensure watcher for %s: %v", root, err)
				}
			})
		}
	}
	// Child (sub-agent) sessions persist next to their parent, in the same
	// project's storage dir. The task tool calls this on every streamed
	// sub-agent message and once at completion, so it must be the live
	// (never-regress, coalescing) async save — a synchronous write per
	// message would stall the child's Step loop.
	ag.SetChildSessionPersistence(func(childID, title string, msgs []agent.Message, meta map[string]any) error {
		return session.SaveAsyncForDir(projectRoot, childID, title, msgs, meta)
	})

	// Wire secret redaction (tier-1 regex hook + tier-2 LLM scanner) from the
	// effective config, mirroring the TUI. This makes the Security & Redaction
	// settings (including a local LM Studio / local-model scanner) take effect
	// on the web/desktop server, not just the TUI.
	if effCfg != nil && effCfg.Ocode.Security.Redaction.Enabled {
		h.applyRedactionToAgent(ag, effCfg.Ocode.Security.Redaction)
		// A /reset-id rebuild reuses the released agent's registry so tokens
		// already in the rekeyed transcript keep resolving under its nonce.
		// Consumed only here (redaction enabled); a disabled session leaves the
		// carry on its entry for a later enabled build.
		if carried := h.sessions.TakeCarriedRedactionRegistry(sessionID); carried != nil {
			ag.SetRedactionRegistry(carried)
			ag.SetRedactionHook(redact.NetHookEnabled(carried))
		}
	}

	// Stage "tools": external/plugin tools.
	h.publishBootstrapStage(sessionID, "tools")
	if !pulse {
		ag.LoadExternalTools(effCfg)
	}

	// Stage "mcp": MCP tools with a bounded wait. Stragglers are dropped with
	// a warning event rather than stalling the bootstrap.
	h.publishBootstrapStage(sessionID, "mcp")
	// The Pulse assistant's tool set is fixed: no plugin or MCP tools attach.
	// A session that toggled MCP servers from the web sidebar has a per-session
	// override; enumerate fresh against its effective config so the toggle takes
	// effect in THIS chat only. Sessions with no override reuse the process-wide
	// cache (the common case) instead of re-running the blocking enumeration.
	if !pulse {
		if sidTools, sidErrs, own := h.mcpToolsForSession(effCfg, sessionID, ownPluginMCP); own {
			ag.AddMCPTools(sidTools)
			ag.AddMCPErrors(sidErrs)
		} else {
			timeout := h.mcpBootstrapTimeout
			if timeout <= 0 {
				timeout = bootstrapMCPTimeout
			}
			mcpTools, mcpErrs, timedOut := mcpCache.waitTimeout(timeout)
			ag.AddMCPTools(mcpTools)
			ag.AddMCPErrors(mcpErrs)
			if timedOut {
				h.publishBootstrapWarning(sessionID, "mcp", "MCP enumeration did not finish within 30s; proceeding without stragglers")
			}
		}
	}

	// Seed the runtime advisor gate from the session's own persisted override
	// when it has one; sessions that never toggled follow the process-wide
	// default. Per-session on purpose: one chat's advisor toggle must never
	// leak into another chat, and a resume/restart re-seeds from metadata.
	ag.SetAdvisorEnabled(h.advisorSeed(sessionID, h.advisorFlag()))
	// Seed the runtime auto-continue gate the same per-session way, so one
	// chat's toggle never leaks into another chat.
	ag.SetAutoContinueEnabled(h.autoContinueSeed(sessionID, h.autoContinueFlag()))
	h.wireCompactCallbacks(sessionID, ag)
	if h.RCBridge() == nil {
		h.wireJobEventCallbacks(sessionID, ag)
	}
	as := &agentSession{agent: ag, droppedActiveCwd: droppedCwd, messages: messages, model: model, thinkingBudget: thinkingBudget, profile: prof, credVersion: auth.CredentialVersion(), childAsks: newChildPermAsks(), childQuestions: newChildQuestionAsks(), disabledSkills: skill.DisabledForRoot(projectRoot), mcpCache: mcpCache, suggestedResponses: boolPtr(ag.SuggestedResponsesEnabled()), communicationStyle: boolPtr(ag.CommunicationStyleEnabled()), preferenceMemory: boolPtr(ag.PreferenceMemoryEnabled())}
	// Give this session's sub-agents a working permission-ask callback. Without
	// one a child's ask took the PERMISSION_ASK sentinel path, and since the
	// server never wires OnSubAgentMessage and a child's messages never reach
	// the parent's OnMessage mirror, nothing reported it: the child aborted
	// mid-work and its run was recorded as done (see
	// docs/superpowers/specs/2026-10-02-subagent-permission-ask-design.md).
	// Installed here and nowhere else, so ACP, runcli and the TUI keep their own
	// asker (or their sentinel path) untouched. An RC-bridged session does reach
	// buildAgentSession for status/state reads, but its AGENT is owned and
	// stepped by the TUI, so this asker is never invoked on it.
	ag.SetSubAgentPermAsker(h.newServerSubAgentAsker(sessionID, as))
	// The claude-code approval bridge's blocking ask. Same park and registry as
	// the sub-agent asker, but its ctx ends with the CLI request, which removes
	// the dialog (see newServerBridgePermAsker).
	ag.SetBridgePermAsker(h.newServerBridgePermAsker(sessionID, as))
	// The same session owns the blocking question callback the Claude Code
	// AskUserQuestion bridge calls. Parked questions live in as.childQuestions
	// (outside as.mu) so the web dialog can answer them while the turn runs.
	ag.SetQuestionAsker(h.newServerQuestionAsker(sessionID, as))
	// Restore this session's spend and token history before anything reads the
	// gauge. The totals live in transcript metadata (the same keys the TUI
	// writes) and a freshly built agent starts at zero, so without this seed the
	// sidebar would show only the current turn's usage after a rebuild/resume.
	if prevErr == nil {
		as.seedSpend(sessionSpendFromMetadata(prev.Metadata))
		in, out, cached, total := sessionUsageFromMetadata(prev.Metadata)
		as.seedUsage(in, out, cached, total)
		// A /goal outlives a rebuild or restart: restore it before any turn judges it.
		if gs, ok := agent.GoalStateFromMetadata(prev.Metadata); ok {
			ag.RestoreGoal(gs)
		}
		// A malformed value fails the build rather than running unpinned, which
		// would silently drop MCP servers the user asked to keep attached. The
		// agent is shut down first so the failed build leaks nothing.
		pinned, err := pinnedMCPServersFromMetadata(prev.Metadata)
		if err != nil {
			slog.Error("session pinned MCP servers unreadable; session not built", "session", sessionID, "err", err)
			ag.Shutdown()
			return nil, "pinned-mcp", fmt.Errorf("session %s pinned MCP servers: %w", sessionID, err)
		}
		ag.SetPinnedMCPServers(pinned)
	}
	// Accumulate side-path spend and token usage (advisor, compaction, title,
	// recap, sub-agent tasks, …) into this session's own totals. The main turn's
	// usage is recorded from Step messages in runTurn; without this, side
	// queries would vanish from the web's per-session gauge (the TUI wires the
	// same callback for its own sidebar). Uses the atomic accumulators, so no
	// as.mu needed here.
	ag.OnSideUsage = func(promptTokens, completionTokens, cacheReadTokens, cacheWriteTokens int64, spend *float64) {
		if spend != nil {
			as.addSpendUSD(*spend)
		}
		as.addRawUsage(promptTokens, completionTokens, cacheReadTokens, cacheWriteTokens)
	}
	h.publishBootstrapStage(sessionID, "ready")
	return as, "", nil
}

// resolveSessionProfile computes the effective profile a session should run
// under, given its registry entry. Order: OCODE_PROFILE env (ephemeral, wins
// everywhere) > the profile bound to the session's project > the window's
// active profile (when the session is bound to a window) > the v1 global
// fallback (most-recent window / env).
func (h *Handler) resolveSessionProfile(entry *sessionEntry) string {
	if v := os.Getenv("OCODE_PROFILE"); v != "" {
		return v
	}
	if h.projects != nil && entry.ProjectRoot != "" {
		if p := h.projects.ProfileFor(projects.ProjectRef{Path: entry.ProjectRoot}); p != "" {
			return p
		}
	}
	if entry.WindowID != "" {
		return h.getWindowProfile(entry.WindowID)
	}
	return h.globalEffectiveProfile()
}

// reconcileProfileAgent rebuilds the resident agent for id when the window's
// current active profile differs from the one the agent was built with. The
// design requires "mid-stream turns finish on the old profile; the next turn
// uses the new profile" — so a profile switch takes effect on the very next
// turn without restarting the app.
//
// It is a no-op (returns as unchanged) when:
//   - as is nil (the caller's normal bootstrap path handles it),
//   - the session has no window and no project profile to apply (a windowless
//     session with neither is left on the v1 global fallback unless it already
//     carries a profile),
//   - a turn is currently active (the in-flight turn finishes on the old
//     profile, per the design), or
//   - the profile hasn't changed.
//
// It also carries the DEFERRED rebuilds: a skill toggle, a prompt-fragment
// toggle, a credential edit and an MCP reload all snapshot their built-with
// state on the session, so a change made while a turn was running lands here on
// the next turn instead of tearing the agent down mid-flight.
//
// The rebuild calls buildAgentSession (slow: may spawn plugin/MCP processes),
// which is acceptable because profile switches are rare and happen at turn
// boundaries.
func (h *Handler) reconcileProfileAgent(id string, as *agentSession, model string) (*agentSession, error) {
	if as == nil {
		return nil, nil
	}
	entry := h.sessions.Lookup(id)
	if entry == nil {
		return as, nil
	}
	// Never tear down an agent mid-turn. The running turn keeps its pointer to
	// the old agent and finishes on the old profile; the rebuild lands on the
	// next turn instead.
	if h.sessions.IsTurnActive(id) {
		return as, nil
	}
	// A model switch (e.g. the desktop model picker) must rebuild the client
	// even when the profile is unbound to a window — the cached agentSession
	// otherwise keeps talking to whatever model it was originally built with.
	modelChanged := model != "" && model != as.model
	// A reasoning-level change (per-session override or the global default)
	// lands on the next turn the same way a model switch does.
	budgetChanged := h.effectiveSessionThinkingBudget(id) != as.thinkingBudget
	// The credential version is global, not per-profile: an in-place edit must
	// invalidate the cached client for window-unbound sessions too, so it is
	// read unconditionally rather than only on the window-bound path.
	curCredVersion := auth.CredentialVersion()
	cur := as.profile
	// Re-resolve whenever a window or a project could supply a profile. For a
	// windowless session the project half must not test only "is a binding
	// present": removing a binding is exactly the case that needs the rebuild,
	// so a session already carrying a profile re-resolves too. A session with
	// neither skips, keeping the v1 most-recent-window fallback from churning
	// an unrelated agent (cron/pulse) on every profile switch elsewhere.
	if entry.WindowID != "" ||
		(h.projects != nil && entry.ProjectRoot != "" &&
			(as.profile != "" || h.projects.ProfileFor(projects.ProjectRef{Path: entry.ProjectRoot}) != "")) {
		cur = h.resolveSessionProfile(entry)
	}
	// A sidebar skill toggle changes the injected catalog, corpus, digest and
	// slash list, all baked in at build time. Compare against the CURRENT
	// effective set so the rebuild also lands when the toggle happened mid-turn
	// (that path deliberately defers the swap). skill.DisabledForRoot is
	// TTL-cached and invalidated by the toggle itself, so this is cheap.
	skillsChanged := !sameSkillSet(as.disabledSkills, skill.DisabledForRoot(entry.ProjectRoot))
	// An MCP reload installs a NEW process-wide cache rather than mutating the
	// one the agent enumerated from. A rebuild deferred mid-turn therefore needs
	// no pending flag: this session keeps its old pointer until it is rebuilt,
	// and the pointer comparison below sees the mismatch on the next turn.
	// Nil means "not recorded" (the session was not built by buildAgentSession),
	// so there is nothing to compare — same rule as suggestedResponses.
	h.mu.Lock()
	currentMCPCache := h.mcpCache
	h.mu.Unlock()
	mcpCacheChanged := as.mcpCache != nil && as.mcpCache != currentMCPCache
	// The suggested-responses fragment is also baked into the cached system prompt
	// at build time. Its toggle is deferred mid-turn (rebuildAgentsForFeatureChange),
	// so compare the value the agent was BUILT WITH against the CURRENT config.
	//
	// Comparing the BUILT agent's live flag against the config was wrong: an
	// agent is not always built from the server's config, and the zero value of
	// the flag is `false` while the server's default is `true`. Such an agent
	// then reported "changed" on EVERY turn, and the rebuild it triggered
	// failed (a 500 on a chat that had nothing to do with suggestions).
	//
	// An UNSET snapshot means the session was not built by buildAgentSession
	// (a test or a helper injected its own agent), so the flag is unknown and
	// there is nothing to compare — treat it as "no change".
	h.mu.Lock()
	suggestedNow := h.cfg == nil || h.cfg.Ocode.SuggestedResponsesEnabled
	styleNow := h.cfg == nil || h.cfg.Ocode.CommunicationStyleEnabled
	// Preference memory is opt-in: a nil config means OFF, not ON.
	prefNow := h.cfg != nil && h.cfg.Ocode.PreferenceMemoryEnabled
	h.mu.Unlock()
	suggestedChanged := as.suggestedResponses != nil && *as.suggestedResponses != suggestedNow
	// The communication-style fragment is baked in the same way, so it follows
	// the same built-with-versus-current comparison.
	styleChanged := as.communicationStyle != nil && *as.communicationStyle != styleNow
	// Preference memory is baked into the cached prefix too: same comparison.
	prefChanged := as.preferenceMemory != nil && *as.preferenceMemory != prefNow
	if !modelChanged && !budgetChanged && cur == as.profile && curCredVersion == as.credVersion && !skillsChanged && !suggestedChanged && !styleChanged && !prefChanged && !mcpCacheChanged {
		return as, nil
	}
	// Reset the bootstrap stage so buildAgentSession's model -> tools -> mcp ->
	// ready progression is legal. A resident agent is at "ready" (terminal),
	// and jumping back to "model" is an illegal transition that only produces
	// an error log (the stage is diagnostic, not a gate), but resetting keeps
	// the state endpoint clean.
	h.sessions.SetBootstrapStage(id, "")
	// Copy as.messages under as.mu so a concurrent HandleCompactSession or
	// applyCompactResult (which hold as.mu between turns) can't race the read.
	// Use TryLock: holding as.mu blocks runTurn and compaction for the duration
	// of this function, and CLAUDE.md forbids HTTP handlers from blocking on
	// a session lock (a manual compaction holds it through its whole LLM call).
	// If we can't get the lock, skip the rebuild — it will be retried on the
	// next turn.
	if !as.mu.TryLock() {
		return as, nil
	}
	msgs := append([]agent.Message(nil), as.messages...)
	as.mu.Unlock()
	newAs, stage, err := h.buildAgentSession(id, model, msgs, entry.ProjectRoot)
	if err != nil {
		log.Printf("serve error: rebuild agent for %s (stage %s): %v", id, stage, err)
		return as, err
	}
	newAs.agent.SetParentAdvisorInFlight(as.agent.AdvisorGuard())
	// Re-lock as.mu to copy any messages appended between the initial copy
	// and the swap (e.g. a compaction that finished on the old `as` after we
	// copied but before we swapped). Lock order: as.mu then h.mu is allowed.
	// Holding as.mu across replaceAgentSession also prevents a concurrent
	// compaction from landing on the retired `as` after the swap — compaction
	// looks the session up fresh and would otherwise compact the old agent
	// while disk already holds the new one. If we can't get the lock, discard
	// the newly built agent; the rebuild will be retried on the next turn.
	if !as.mu.TryLock() {
		newAs.agent.Shutdown()
		return as, nil
	}
	newAs.messages = append([]agent.Message(nil), as.messages...)
	h.replaceAgentSession(id, newAs)
	as.mu.Unlock()
	log.Printf("agent: rebuilt session %s (profile %s -> %s, credVersion %d -> %d, model %s -> %s)", id, as.profile, cur, as.credVersion, curCredVersion, as.model, model)
	return newAs, nil
}

// replaceAgentSession swaps the resident agent for id under h.mu, shutting down
// the previous one. Callers must NOT hold h.mu. The swap is atomic with respect
// to the map; an in-flight turn holding the old agent's lock continues
// undisturbed on the old agent (its pointer stays valid) and the next turn
// picks up the replacement.
//
// The old agent is shut down only when no turn is active for id: this is
// enforced here, not just by callers, so a future or racing caller can't
// tear down an agent mid-turn by skipping the IsTurnActive check.
//
// A turn that survives the swap can have a sub-agent parked on a permission ask
// in the OLD session's registry, while every lookup (resolve, pending_asks)
// goes through h.agents[id] — now the replacement. The replacement therefore
// always inherits the old registry, or the ask became unanswerable and the turn
// hung until the park timed out. It is unconditional rather than gated on
// IsTurnActive: that read cannot be made under h.mu (SessionManager.mu is never
// taken under it), so a gate would leave a window where a turn starting between
// the read and the swap still stranded its asks. With no turn active the
// registry is empty after the denyAll below, so sharing it costs nothing.
func (h *Handler) replaceAgentSession(id string, as *agentSession) {
	h.mu.Lock()
	old, ok := h.agents[agentKey(id)]
	if ok && old != as && old.childAsks != nil {
		as.childAsks = old.childAsks
	}
	if ok && old != as && old.childQuestions != nil {
		as.childQuestions = old.childQuestions
	}
	h.agents[agentKey(id)] = as
	h.mu.Unlock()
	if ok && old != as {
		// Never let a rebuild regress the session's spend or token history: the
		// outgoing agent holds turn usage that may not be persisted to metadata
		// yet.
		as.seedSpend(old.spendUSD())
		in, out, cached, total := old.usageSnapshot()
		as.seedUsage(in, out, cached, total)
		if old.agent != nil && !h.sessions.IsTurnActive(id) {
			// Same reason as the idle-eviction hook: a child parked on a
			// permission ask must be denied before its agent goes away, so the
			// rebuild cannot strand a goroutine waiting on a dead session.
			old.childAsks.denyAll()
			old.childQuestions.denyAll()
			old.agent.Shutdown()
		}
	}
}

// registerAgentSession installs as under id unless a concurrent request
// already registered one, and returns the session that won. Because
// construction now happens outside h.mu, two first messages for the same
// session can race; the loser is shut down so its background workers don't
// linger. The session registry entry is bound to projectRoot (or keeps an
// already-resolved root when projectRoot is empty).
func (h *Handler) registerAgentSession(id string, as *agentSession, projectRoot string) *agentSession {
	entry := h.sessions.Register(id, projectRoot)
	// Resolve this session's own persisted permission-mode override BEFORE
	// taking h.mu: the lookup may touch the disk, and h.mu is a short-lived
	// map lock, never a work lock. Per-session on purpose — a chat's
	// yolo/sandbox toggle must never leak into another chat or project.
	// Prefer the registry's resolved root: projectRoot may be "" ("keep the
	// already-resolved root"), and an empty root would read the wrong storage
	// dir for a multi-project session.
	permRoot := projectRoot
	if permRoot == "" {
		permRoot = entry.ProjectRoot
	}
	permMode, hasPermMode := sessionPermissionModeForDir(permRoot, id)
	h.mu.Lock()
	if existing, ok := h.agents[agentKey(id)]; ok {
		h.mu.Unlock()
		if as.agent != nil {
			as.agent.Shutdown()
		}
		return existing
	}
	h.agents[agentKey(id)] = as
	if as.agent != nil && hasPermMode {
		if pm := as.agent.Permissions(); pm != nil {
			pm.SetMode(permMode)
		}
	}
	h.mu.Unlock()
	h.sessions.setAgent(id, as)
	entry.lastActivity = time.Now()
	return as
}

// ensureAgentSession returns the live agent session for id, building it from
// the supplied history when it is not resident yet. Construction happens
// without h.mu held; only the lookup and the insert take it. projectRoot is
// the binding for new sessions ("" keeps an already-resolved root). The
// returned stage names the failing bootstrap step when err is non-nil.
func (h *Handler) ensureAgentSession(id, model string, messages []agent.Message, projectRoot string) (*agentSession, string, error) {
	if as := h.lookupAgentSession(id); as != nil {
		return as, "", nil
	}
	as, stage, err := h.buildAgentSession(id, model, messages, projectRoot)
	if err != nil {
		return nil, stage, err
	}
	return h.registerAgentSession(id, as, projectRoot), "", nil
}

// publishBusEvent publishes a session-scoped event directly on the unified
// bus — tagged with the session's owning project — and records the bus
// sequence as the session's reconcile watermark. These events are new in
// Part 03 (bootstrap stages, turn lifecycle) and only /api/events consumers
// know them, so there is no legacy mirror fan-out. Never called with h.mu
// or the session turn lock ordering inverted (it takes the registry lock
// briefly, which no caller holds while running a turn).
func (h *Handler) publishBusEvent(event, sessionID string, data any) {
	project := ""
	if e := h.sessions.Lookup(sessionID); e != nil {
		project = e.ProjectRoot
	}
	h.bus.Publish(event, project, sessionID, data)
	h.sessions.SetLastSeq(sessionID, h.bus.LastSeq())
}

// publishBootstrapStage records the stage on the registry entry and emits the
// session_bootstrap event for it.
func (h *Handler) publishBootstrapStage(sessionID, stage string) {
	h.sessions.SetBootstrapStage(sessionID, stage)
	h.publishBusEvent("session_bootstrap", sessionID, map[string]string{
		"session_id": sessionID,
		"stage":      stage,
	})
}

// publishBootstrapWarning emits a non-terminal session_bootstrap event for the
// given stage carrying a warning (used when the bounded MCP wait times out and
// bootstrap proceeds without stragglers).
func (h *Handler) publishBootstrapWarning(sessionID, stage, warning string) {
	h.publishBusEvent("session_bootstrap", sessionID, map[string]any{
		"session_id": sessionID,
		"stage":      stage,
		"warning":    warning,
	})
}

// publishTurnStarted emits turn_started for a session entering a turn. The
// model is the resolved model for this dispatch, not the sidebar's current
// configured selection; clients use it to retain the last model actually sent
// to the backend.
func (h *Handler) publishTurnStarted(sessionID, model string) {
	startedAt, _ := h.sessions.TurnTiming(sessionID)
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	sessionCreatedAt := h.sessionCreatedAt(sessionID)
	data := map[string]string{
		"session_id": sessionID,
		"started_at": startedAt.UTC().Format(time.RFC3339Nano),
	}
	if model != "" {
		data["model"] = model
	}
	if !sessionCreatedAt.IsZero() {
		data["session_created_at"] = sessionCreatedAt.UTC().Format(time.RFC3339Nano)
	}
	h.publishBusEvent("turn_started", sessionID, data)
	// Push a session-tagged status snapshot so the web shows current-input
	// elapsed immediately (headless mode only; bridged TUI pushes its own
	// snapshot via broadcastTUIStatus with TurnStartedAt).
	if h.RCBridge() == nil {
		h.publishTurnStatusSnapshot(sessionID)
	}
}

// sessionCreatedAt returns the creation time of sessionID, or zero if unknown.
// It reads through the SessionManager's resolver (disk scan per project root)
// so it works for sessions that have not yet had an agent built.
func (h *Handler) sessionCreatedAt(sessionID string) time.Time {
	if sessionID == "" {
		return time.Time{}
	}
	entry, err := h.sessions.Resolve(sessionID)
	if err != nil || entry == nil {
		return time.Time{}
	}
	s, err := session.LoadForDir(entry.ProjectRoot, sessionID)
	if err != nil || s == nil {
		return time.Time{}
	}
	return s.CreatedAt
}

// publishTurnDone emits the terminal turn_done for a successful turn. In
// headless mode it goes through broadcastEvent so the legacy mirror and the
// bus both get it; when an RC bridge is attached the mirror is fed by the
// bridge, so the bus publish is direct.
func (h *Handler) publishTurnDone(sessionID, model string) {
	// Release any tool-output buffers whose tool_result never arrived (the
	// agent's tool loop returns early on mid-batch cancellation), so nothing is
	// retained past the turn that created it.
	h.toolOutput.dropSession(sessionID)
	startedAt, endedAt := h.sessions.TurnTiming(sessionID)
	if endedAt.IsZero() {
		endedAt = time.Now()
	}
	var tookMs int64
	if !startedAt.IsZero() {
		tookMs = endedAt.Sub(startedAt).Milliseconds()
	}
	ev := map[string]any{
		"session_id": sessionID,
		"model":      model,
	}
	if !startedAt.IsZero() {
		ev["started_at"] = startedAt.UTC().Format(time.RFC3339Nano)
		ev["ended_at"] = endedAt.UTC().Format(time.RFC3339Nano)
		ev["took_ms"] = tookMs
	}
	if h.RCBridge() == nil {
		h.broadcastEvent(SSEEvent{SessionID: sessionID, Event: "turn_done", Data: ev})
		// Push a fresh session-tagged status snapshot so the web sidebar's
		// Context gauge reflects the turn that just finished (the transcript
		// was already persisted above). Without this the gauge only updates
		// on tab activation or reconnect.
		h.publishTurnStatusSnapshot(sessionID)
		return
	}
	h.publishBusEvent("turn_done", sessionID, ev)
}

// publishTurnError emits turn_error for a failed turn. stage is the failing
// bootstrap stage when the failure was bootstrap-caused ("" for a turn error),
// per the design spec: "Bootstrap failure emits turn_error carrying the
// failing stage." In headless mode the legacy mirror also receives an "error"
// frame (its existing streaming-clearing signal).
func (h *Handler) publishTurnError(sessionID string, err error, stage string) {
	// See publishTurnDone: a failed turn must release its buffers too.
	h.toolOutput.dropSession(sessionID)
	startedAt, endedAt := h.sessions.TurnTiming(sessionID)
	if endedAt.IsZero() {
		endedAt = time.Now()
	}
	var tookMs int64
	if !startedAt.IsZero() {
		tookMs = endedAt.Sub(startedAt).Milliseconds()
	}
	// The user-facing text, not the raw error: a kakiit 402/409 has a one-line
	// remedy (top up / send again) that the raw envelope would bury. Every other
	// provider's UserFacingLLMError is err.Error(), so this is a no-op for them.
	data := map[string]any{
		"session_id": sessionID,
		"error":      agent.UserFacingLLMError(err),
	}
	if stage != "" {
		data["stage"] = stage
	}
	// A user cancellation is NOT a failure. Flag it explicitly so the client
	// can clear the turn state without painting a red error banner or offering
	// the Retry affordance (see web/src/lib/sessionEvents.ts). The error text
	// stays for backward compatibility with clients that only read "error".
	if IsTurnCancelled(err) {
		data["cancelled"] = true
	}
	if !startedAt.IsZero() {
		data["started_at"] = startedAt.UTC().Format(time.RFC3339Nano)
		data["ended_at"] = endedAt.UTC().Format(time.RFC3339Nano)
		data["took_ms"] = tookMs
	}
	// Record the failure on the registry entry before publishing, so a client
	// that reacts to turn_error by immediately fetching GET /api/pulse already
	// sees the error row instead of a stale idle one.
	h.sessions.setTurnError(sessionID, err.Error())
	// Stamp WHY the turn died so a stalled chat is explainable from /state /
	// the status snapshot instead of reading as an ordinary idle. A user
	// cancellation is its own class (an action, not a failure).
	if IsTurnCancelled(err) {
		h.sessions.setStopReason(sessionID, stopReasonCancelled)
	} else {
		h.sessions.setStopReason(sessionID, stopReasonProviderError)
	}
	h.publishBusEvent("turn_error", sessionID, data)
	if h.RCBridge() == nil {
		h.broadcastEvent(SSEEvent{SessionID: sessionID, Event: "error", Data: map[string]string{"error": err.Error()}})
	}
}

// getOrCreateAgentSession returns the in-memory agent session for id, loading
// its transcript from disk when it is not resident. It resolves the session's
// owning project through the registry (so sessions from any registered
// project load, not just the server's own workdir). Callers must NOT hold
// h.mu.
func (h *Handler) getOrCreateAgentSession(id string) (*agentSession, error) {
	if as := h.lookupAgentSession(id); as != nil {
		return as, nil
	}
	entry, err := h.sessions.Resolve(id)
	if err != nil {
		return nil, fmt.Errorf("session not found: %w", err)
	}
	s, err := session.LoadForDir(entry.ProjectRoot, id)
	if err != nil {
		return nil, fmt.Errorf("session not found: %w", err)
	}
	model := h.effectiveSessionModel(id)
	as, _, err := h.ensureAgentSession(id, model, s.Messages, entry.ProjectRoot)
	return as, err
}

// pendingSessionLockWait bounds how long findPendingSession waits for a
// session's as.mu. runTurn holds as.mu across the auto-continue question judge
// (a network round trip to the decision backend) while the question dialog is
// already on screen, so a user's answer can arrive inside that window. Waiting
// a few seconds lets that answer land; past it the request gets 503 with
// Retry-After instead of pinning an HTTP connection.
const pendingSessionLockWait = 3 * time.Second

// pendingSessionLockPoll is the TryLock retry interval inside that wait.
const pendingSessionLockPoll = 25 * time.Millisecond

// findPendingSession locates the session whose most recent tool-call round
// contains a pending ask (permission or question) whose tool-call id is
// requestID. It returns that session **with its lock already held** — the
// caller must unlock it — so the matched message cannot change before the
// caller acts on it.
//
// busy reports that a candidate session's lock stayed held for the whole
// pendingSessionLockWait without a match being ruled out. A busy result is
// not "not found": the ask may still be pending, so callers must answer 503
// and let the client retry, never 404 or 409.
//
// isPendingAsk tests one message, not the whole transcript: a round can pause
// on more than one unresolved ask at once (see trailingToolRunStart), so the
// match is searched for across the whole trailing tool-call round rather than
// assumed to be the literal last message.
//
// The candidate list is snapshotted under h.mu and the tails are then inspected
// under each session's own lock. Reading as.messages under h.mu alone is a data
// race against a running turn, and taking as.mu while holding h.mu would invert
// the lock order (a turn holds as.mu and then takes h.mu via the title
// generator) and deadlock.
func (h *Handler) findPendingSession(sessionID, requestID string, isPendingAsk func(agent.Message) bool) (*agentSession, string, bool) {
	type candidate struct {
		id string
		as *agentSession
	}

	h.mu.Lock()
	var candidates []candidate
	if sessionID != "" {
		if as, ok := h.agents[agentKey(sessionID)]; ok {
			candidates = append(candidates, candidate{sessionID, as})
		}
	} else {
		for id, as := range h.agents {
			candidates = append(candidates, candidate{id, as})
		}
	}
	h.mu.Unlock()

	// One deadline covers every candidate, so the total wait stays bounded
	// however many sessions are scanned. Past the deadline each candidate gets
	// a single TryLock attempt.
	deadline := time.Now().Add(pendingSessionLockWait)
	busy := false
	for _, c := range candidates {
		if !tryLockUntil(&c.as.mu, deadline) {
			busy = true
			continue
		}
		matched := false
		for i := trailingToolRunStart(c.as.messages); i < len(c.as.messages); i++ {
			m := c.as.messages[i]
			if m.ToolID == requestID && isPendingAsk(m) {
				matched = true
				break
			}
		}
		if matched {
			return c.as, c.id, false
		}
		c.as.mu.Unlock()
	}
	return nil, "", busy
}

// tryLockUntil acquires mu, polling TryLock every pendingSessionLockPoll until
// deadline. It reports false when the lock is still held at the deadline.
func tryLockUntil(mu *sync.Mutex, deadline time.Time) bool {
	for {
		if mu.TryLock() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(pendingSessionLockPoll)
	}
}

// writeSessionBusy answers a pending-ask request whose session stayed locked
// past pendingSessionLockWait. The ask may still be pending, so this is a
// retry signal (503 + Retry-After), not a not-found: the web dialog treats
// 404/409 as "the question is gone" and dismisses itself.
func writeSessionBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeError(w, http.StatusServiceUnavailable, "session is busy; retry")
}

// turnOptions carries the per-call variations of a turn.
type turnOptions struct {
	// sessionStarted emits the `session_started` frame before the user echo
	// (set on the request that created the session).
	sessionStarted bool
	// requestID correlates `session_started` back to the browser tab that
	// asked for a brand-new session.
	requestID string
	// retryLast re-runs the existing transcript tail in place instead of
	// appending a new user message. Set by HandleRetrySession (the composer's
	// retry action after a Stop or an LLM-loop error); runTurn then skips both
	// the user-row append and the `user_message` echo, so a retry never
	// duplicates the user's message. Mirrors the TUI's Ctrl+Y retry
	// (model.retryLastLLMError).
	retryLast bool

	// refuseIfBusy makes dispatch fail with errTurnInFlight, instead of queueing
	// a turn, when another async turn is already registered on the session. The
	// check and the registration share one cancelMu section.
	refuseIfBusy bool

	// drainPending runs the session's already-persisted pending queue (see
	// scheduleQueueDrain) without persisting or pushing anything. The job
	// skips the persist step and goes straight to the pending loop, which turns
	// each queued message in order. A retryLast turn does not drain: it runs
	// the transcript tail once and never shifts the queue.
	drainPending bool
}

// runTurn executes one agent turn: appends the user message (unless
// opts.retryLast re-runs the existing transcript tail), steps the agent,
// persists the transcript and broadcasts the result to the SSE mirror. It
// takes the per-session lock (so turns on one session serialize) and **never
// takes h.mu**, so turns on different sessions run fully in parallel.
//
// It is called both inline (synchronous API) and from a turn-job goroutine
// (the async API); the returned text is the assistant reply for the
// synchronous callers.
//
// Turn lifecycle: the registry entry is marked turn-active, turn_started is
// emitted, a heartbeat ticker emits turn_heartbeat while the turn runs, and
// turn_done / turn_error terminates the state. These flow for headless and
// bridged sessions alike (Part 06: the TUI does not consume the web bus, so
// its own mirror rendering is unaffected); only the mirror-specific frames
// (session_started, user_message, live deltas, messages snapshot) stay
// headless-only, because a bridged TUI broadcasts its own equivalents.
func (h *Handler) runTurn(sessionID string, as *agentSession, content string, opts turnOptions) (string, error) {
	as.mu.Lock()
	// Registered before the unlock so it runs after it: a job deferred during
	// this turn runs its memory pass once the transcript is final and free.
	defer as.flushDeferredMemoryMaintenance()
	defer as.mu.Unlock()

	if tailIsPermissionAsk(as.messages) {
		return "", ErrPermissionPending
	}

	// A working folder that vanished since the last turn is dropped before the
	// user row lands, so the turn runs in the project root. openAsk is read
	// before dismissOpenQuestions: with an ask still open the chat moved, but
	// no notice row may be added after it.
	missingCwd := h.checkActiveCwdAtTurnStart(sessionID, as)
	openAsk := h.sessionHasOutstandingAsk(as)
	// A retry re-runs the transcript tail in place: the user's message is
	// already the last turn in the transcript, so appending it again would
	// duplicate it (and re-echo it to the browser). Skip both — Step runs on
	// the existing rows, exactly like the TUI's Ctrl+Y retry.
	var userSeq int
	if !opts.retryLast {
		// A typed message dismisses any open question prompt before the user row
		// lands after it (see dismissOpenQuestions).
		h.dismissOpenQuestions(sessionID, as)
		userSeq = nextUserSeq(as.messages)
		as.messages = append(as.messages, agent.Message{Role: "user", Content: content, UserSeq: userSeq})
	}
	// The notice follows the user row, never precedes it: the row is already on
	// disk (persistUserMessage), so a row ahead of it breaks the stored prefix.
	if missingCwd != "" && !openAsk {
		h.appendTranscriptNotice(as, h.RCBridge() == nil, fmt.Sprintf("The working folder %s no longer exists, so this chat moved back to the project root.", missingCwd))
	}
	messages := append([]agent.Message(nil), as.messages...)
	// turnBaseLen is the turn's base transcript (everything through this
	// turn's user message) — captured BEFORE the auto-continue loop below can
	// append resume prompts to `messages`. persistTurnTranscript must compare
	// against this base: passing the grown len(messages) made the stored
	// prefix mismatch and the turn-end reconcile hard-diverge, silently
	// dropping the mid-turn notices and resume prompts from memory.
	turnBaseLen := len(messages)

	// Turn lifecycle: mark active, start the heartbeat, emit turn_started.
	// The session_started marker (set at session creation) survives a
	// bootstrap failure: the first turn that actually runs emits the frame
	// correlated to the creating tab.
	emitSessionStarted := false
	if rid, ok := h.sessions.ConsumeSessionStart(sessionID); ok {
		opts.requestID = rid
		emitSessionStarted = true
	} else if opts.sessionStarted {
		emitSessionStarted = true
	}
	h.sessions.setTurnActive(sessionID, true)
	stopHeartbeat := h.startTurnHeartbeat(sessionID)
	defer func() {
		stopHeartbeat()
		h.sessions.setTurnActive(sessionID, false)
		h.flushStrandedInjections(sessionID, as)
	}()
	// Mirror the TUI's live activity feed so the web/desktop status bar tracks
	// the agent loop (⟳ llm · ⚙ tool [time · elapsed] · @ agent) through the
	// whole turn. Started before turn_started so the very first LLM round is
	// captured, and stopped by this defer FIRST (defers run LIFO), so no
	// activity event can land after the turn is marked done. A no-op when a TUI
	// bridge owns the feed.
	stopActivity := h.startAgentActivityBroadcast(sessionID, as.agent)
	defer stopActivity()
	h.publishTurnStarted(sessionID, as.model)

	// In headless mode (no RC bridge), wire up streaming callbacks so live
	// tokens and tool activity are broadcast to SSE mirror subscribers.
	headless := h.RCBridge() == nil
	if !headless && emitSessionStarted {
		// Bridged: the TUI mirrors its own frames, but the request-id that
		// correlates session_started back to the creating browser tab exists
		// only here — publish it on the unified bus so the correlation is not
		// silently dropped (broadcastEvent below already dual-publishes the
		// headless frame to the bus).
		h.publishBusEvent("session_started", sessionID, map[string]string{
			"session_id": sessionID,
			"request_id": opts.requestID,
		})
	}
	if headless {
		if emitSessionStarted {
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "session_started",
				Data: map[string]string{
					"session_id": sessionID,
					"request_id": opts.requestID,
				},
			})
		}
		// Broadcast the user message so the SSE mirror can echo it. The frame
		// carries the same user_seq stamped on the persisted/transcript copy, so
		// the web frontend can dedupe the snapshot-before-SSE race by
		// (sessionId, user_seq) identity. A retry re-runs the existing tail, so
		// there is no new user row to echo.
		if !opts.retryLast {
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "user_message",
				Data:      map[string]any{"content": content, "user_seq": userSeq},
			})
		}
		h.wireHeadlessAgentCallbacks(sessionID, as.agent)
		// Live-persist each completed step message as the turn streams, so a
		// crash mid-turn loses at most the in-flight LLM round. Headless
		// only: a bridged TUI persists its own transcript live.
		h.wireLivePersist(sessionID, as, messages)
	}

	// Ensure a prior Cancel() doesn't permanently poison this session:
	// ResetCancellation replaces a closed stop channel with a fresh one
	// so the next Step isn't immediately cancelled.
	as.agent.ResetCancellation()

	// A new user-submitted turn is fresh direction, so clear the
	// consecutive-subagent-dispatch counter the re-dispatch guard reads
	// (agent.subagentDispatchLimit). Without this the guard counts across
	// TURNS, not just within one runaway loop: the reset was wired into the
	// TUI's send path only, so in the web/desktop (headless) server a resident
	// agent that dispatched the same subagent N times was locked out for the
	// rest of its life, across every later user message. Reset ONCE here, not
	// per Step below, so an auto-continue chain inside one turn still shares
	// the cap. (Cron does not need this: scheduler_runner builds a fresh agent
	// per firing, whose counter starts at zero.)
	as.agent.ResetSubagentDispatch()

	// Auto-continue chain state (mirrors the TUI's autoContinueCount):
	// consecutive auto-fired resumes within one runTurn call share the cap;
	// any human-submitted turn starts a fresh chain.
	autoContinueCount := 0
	var autoContinueActions []string
	for {
		resp, err := as.agent.Step(messages)
		if err != nil {
			log.Printf("serve error: agent step: %v", err)
			// A user cancellation (Stop while the model streams) surfaces as
			// context.Canceled from Step. Publish it as ErrTurnCancelled so the
			// client treats it as a clean cancel (cancelled:true) rather than a
			// failure (red banner + Retry affordance).
			if as.agent.Cancelled() || errors.Is(err, context.Canceled) {
				err = ErrTurnCancelled
			}
			// Keep whatever the turn produced before it failed. Step returns the
			// completed rounds alongside the error, and those were already streamed
			// to the browser — discarding them here is what made a failed turn
			// reopen as nothing but the user's own message.
			h.commitPartialTranscript(sessionID, as, as.messages, resp, headless)
			h.publishTurnError(sessionID, err, "")
			if headless {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "error",
					Data:      map[string]string{"error": err.Error()},
				})
			}
			return "", err
		}
		// Agent.Step can return (newMsgs, nil) when cancelled right after a
		// successful LLM call (isCancelled check inside Step). Treat that as a
		// cancellation so the caller stops draining queued messages.
		if as.agent.Cancelled() {
			h.commitPartialTranscript(sessionID, as, as.messages, resp, headless)
			cancelErr := ErrTurnCancelled
			h.publishTurnError(sessionID, cancelErr, "")
			if headless {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "error",
					Data:      map[string]string{"error": cancelErr.Error()},
				})
			}
			return "", cancelErr
		}

		as.messages = append(as.messages, resp...)
		// Accumulate this Step's main-path spend and token usage into the
		// session totals so the web/desktop sidebar can show a per-session
		// figure (the headless counterpart of the TUI's sidebarTelemetry).
		uncounted := as.dropLiveCounted(resp)
		as.addSpendFromMessages(uncounted)
		as.addUsageFromMessages(uncounted)
		// Mirror the TUI's usage ledger for headless turns: web/desktop LLM
		// calls were never recorded, so /api/spending and /usage undercounted
		// them. Records carry the session id, so a session's spend can be
		// summed back (usage.SessionSpend) even if its metadata total is lost.
		if headless {
			h.recordTurnUsage(sessionID, as, resp)
		}
		// Keep the LLM input (`messages`) in lockstep with the persisted
		// transcript. Agent.Step returns its newMsgs without mutating the
		// caller's slice, so without this the resumed Step below would receive
		// the original user turn + resume hint with none of the assistant/tool
		// rows the step just produced — the model would re-plan from scratch
		// instead of continuing.
		messages = append(messages, resp...)

		// General-purpose auto-continue (mirrors the TUI streamDoneMsg path):
		// a turn cut off by the /max-step cap resumes immediately up to the
		// chain cap; a naturally-ended turn is optionally triaged by the
		// configured judge model (typesafe Decide or chat YES/NO). A pause on
		// an unresolved permission/question ask never auto-continues — the
		// turn is over until the dialog is answered.
		// A peer pause ends the turn here: no auto-continue, no goal resume.
		// The notice is skipped when the turn ended on an open ask: a row after
		// the ask breaks the pending-ask scan and the dialog would be lost.
		if by := h.peerPausedBy(sessionID); by != "" {
			if !h.sessionHasOutstandingAsk(as) {
				h.appendTranscriptNotice(as, headless, "paused by "+by+": auto-continue held until resume")
			}
			break
		}
		fire, triageDetail, stopReason := h.autoContinueShouldResume(sessionID, as, autoContinueCount, autoContinueActions)
		if stopReason != "" {
			// Recorded BEFORE the turn_done/status pushes below, so the same
			// event stream that says "turn over" also carries why.
			h.sessions.setStopReason(sessionID, stopReason)
		}
		if fire.AnswerJSON != "" {
			// The judge answered the open question ask on the user's behalf. Both
			// slices must carry the answer before the re-Step, and a half-applied
			// answer must not resume.
			if !applyQuestionAnswer(messages, fire.RequestID, fire.AnswerJSON) || !applyQuestionAnswer(as.messages, fire.RequestID, fire.AnswerJSON) {
				// Logged only: a notice row after the open ask breaks the pending-ask
				// scan, so the dialog would be lost (see the no-row-after-ask rule).
				log.Printf("serve: auto-continue answer for %s: question row %s did not match", sessionID, fire.RequestID)
				break
			}
			// Mirror the answered row to disk before anything else persists this
			// transcript (see rewriteAskResult), then restart the live-persist view
			// from it so it stops carrying the unanswered sentinel row.
			h.rewriteAskResult(sessionID, as.messages, len(as.messages)-1)
			if as.liveReset != nil {
				as.liveReset(as.messages)
			}
			if as.liveResetHook != nil {
				as.liveResetHook(as.messages)
			}
			h.broadcastEvent(SSEEvent{SessionID: sessionID, Event: "question_resolved", Data: map[string]string{"request_id": fire.RequestID}})
			// Mirror the rewritten tool row to watchers, as HandleAnswerQuestion
			// does. Without it the transcript keeps the unanswered question card
			// until turn end, and a reload mid-turn reopens the dialog.
			h.broadcastEvent(SSEEvent{SessionID: sessionID, Event: "messages", Data: as.messages})
			h.appendTranscriptNotice(as, headless, "↩ auto-continue — "+fire.Reason+": "+triageDetail)
			autoContinueCount++
			autoContinueActions = append(autoContinueActions, fire.Action)
			messages, turnBaseLen = h.compactBeforeResume(sessionID, as, headless, messages, turnBaseLen)
			continue
		}
		if fire.Prompt != "" {
			if hint, ok := h.fireAutoContinue(sessionID, as, headless, fire); ok {
				autoContinueCount++
				autoContinueActions = append(autoContinueActions, fire.Action)
				messages = append(messages, hint)
				messages, turnBaseLen = h.compactBeforeResume(sessionID, as, headless, messages, turnBaseLen)
				continue
			}
		}
		// A live /goal judges the natural stop (the triage judge stood aside
		// in autoContinueShouldResume). A goal resume is not an auto-continue,
		// so autoContinueCount is left alone. A stuck-loop stop suppresses
		// the goal judge too — resuming would re-enter the flagged loop.
		if as.agent.GoalEvaluable() && !as.agent.LoopStuckHit() && !h.sessionHasOutstandingAsk(as) {
			if prompt, ok := h.goalShouldResume(sessionID, as, headless); ok {
				messages = append(messages, prompt)
				messages, turnBaseLen = h.compactBeforeResume(sessionID, as, headless, messages, turnBaseLen)
				continue
			}
		}
		// The chain declined to fire (judge said the reply finished, or a
		// guard blocked the resume): surface the triage outcome so the turn
		// does not silently look done. StepLimitHitDetail covers the
		// step-limit/error cases below; this covers the judge verdict.
		if triageDetail != "" {
			h.appendTranscriptNotice(as, headless, triageDetail)
		}
		if stopReason == stopReasonChainCap {
			// The cap gate is only reached when no ask is outstanding (that
			// gate fires first), so this row can never land after an open ask.
			h.appendTranscriptNotice(as, headless, fmt.Sprintf("auto-continue paused: chain limit of %d consecutive resumes reached — send a message to continue", autoContinueChainCap))
		}

		break
	}

	// The chain has settled. Surface WHY the turn ended when it is not a
	// natural completion, so the web UI shows "cut off / declined" instead of
	// silently looking done (the TUI parity gap this closes). A stuck-loop
	// stop is surfaced first: its notice names the detector, and the
	// triage detail above already carried the same text, so only one of
	// the two rows should land.
	if detail := as.agent.LoopStuckHitDetail(); detail != "" {
		h.appendTranscriptNotice(as, headless, detail)
	} else if detail := as.agent.StepLimitHitDetail(nil); detail != "" {
		h.appendTranscriptNotice(as, headless, detail)
	}

	var reply strings.Builder
	// Only this turn's rows — everything appended after the base captured
	// before the auto-continue loop. Iterating all of as.messages (the previous
	// behavior) returned the whole session's assistant text to the synchronous
	// POST /api/chat callers, growing every turn.
	for _, m := range as.messages[turnBaseLen:] {
		if m.Role == "assistant" && m.Content != "" {
			reply.WriteString(m.Content)
		}
	}

	// Persist the turn durably before the UI broadcast. baseLen is the
	// turn's base transcript (everything through the user message); the
	// reconcile inside persistTurnTranscript rebases this turn's response
	// on top of rows another writer appended concurrently, and on true
	// base divergence re-syncs memory to disk (logged) so the session
	// stays writable instead of every later save conflicting forever.
	h.persistTurnTranscript(sessionID, as, turnBaseLen, "turn-end")

	// Headless-only: generate a title for an untitled session after its first
	// turn (mirrors the TUI; no-op when an RC bridge is attached).
	h.maybeGenerateSessionTitle(sessionID, as)

	// Broadcast the authoritative message snapshot so the SSE mirror (and any
	// connected browser) is in sync, then the terminal turn_done.
	if headless {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "messages",
			Data:      as.messages,
		})
	}
	h.publishTurnDone(sessionID, as.model)

	// Post-turn auto-compaction check (mirrors the TUI's trigger). Runs in a
	// goroutine when over threshold; the result lands via OnCompact
	// (applyCompactResult), which takes as.mu itself.
	as.agent.MaybeCompactAsync(as.messages)

	// Pulse auto-compaction: when enabled, compact the Pulse assistant's own
	// context if it exceeds the Pulse-specific token or pct threshold, whichever
	// is reached first. Independent of the global compaction config.
	if isPulseSession(sessionID) && h.pulseAutoCompact() {
		used := as.agent.LastInputTokens()
		if used == 0 {
			used = as.agent.CompactedContextTokens()
		}
		window := int64(0)
		if cl := as.agent.Client(); cl != nil {
			model := cl.GetModel()
			if cl.GetProvider() != "" {
				model = cl.GetProvider() + "/" + model
			}
			window = agent.ModelWindow(model)
		}
		if window <= 0 {
			window = 100_000
		}
		tokenThreshold := int64(h.pulseCompactTokenThreshold())
		pctThreshold := int64(h.pulseCompactPctThreshold())
		needCompact := false
		if tokenThreshold > 0 && used > tokenThreshold {
			needCompact = true
		}
		if pctThreshold > 0 && used > window*pctThreshold/100 {
			needCompact = true
		}
		if needCompact {
			as.agent.CompactAsync(as.messages, "")
		}
	}

	return reply.String(), nil
}

// autoContinueChainCap bounds consecutive auto-fired resumes within one
// server turn, mirroring the TUI's autoContinueMaxChain (agent.AutoContinueChainCap).
const autoContinueChainCap = agent.AutoContinueChainCap

// Wire vocabulary for SessionState.StopReason / TUIStatus.StopReason, recorded
// per session via SessionManager.setStopReason. "" (never stamped) means
// unknown or deliberately unexplained — see the entry field's doc for which
// paths leave it blank (disabled auto-continue, peer pause, goal verdict).
const (
	stopReasonCompleted     = "completed"      // the judge confirmed the reply finished the request
	stopReasonAwaitingUser  = "awaiting_user"  // the reply ends by waiting on a decision only the user can make
	stopReasonChainCap      = "chain_cap"      // auto-continue used up its N consecutive resumes for this turn
	stopReasonOpenAsk       = "open_ask"       // the turn is paused on an unresolved permission/question ask
	stopReasonJudgeDeclined = "judge_declined" // the auto-continue judge returned a non-resume verdict (floor rejection, veto, invalid answer)
	stopReasonProviderError = "provider_error" // the Step died on a turn-level error
	stopReasonCancelled     = "cancelled"      // the user pressed Stop
	stopReasonLoopStuck     = "loop_stuck"     // the stuck-loop detector stopped the turn
)

// sessionHasOutstandingAsk reports whether the session is waiting on the user
// for a permission or a question answer.
//
// TWO sources, and BOTH matter:
//
//   - The transcript tail (tailIsPermissionAsk / tailIsQuestionAsk): the MAIN
//     agent's own ask, whose sentinel lives in as.messages.
//   - The child-ask registries (as.childAsks, as.childQuestions): a SUB-AGENT's
//     permission ask, or a question parked by the Claude Code bridge. Neither
//     reaches as.messages — the child's ask is registered in the session and
//     the CHILD is blocked on it — so the tail scan alone cannot see it.
//
// A resume that fires while either is outstanding starts a second model
// (minutes, for the Claude Code backend) underneath a dialog the user is
// still looking at. The advisor has the same gate on the agent side
// (see internal/agent/advisor_pending_ask.go); this is the server-side twin.
func (h *Handler) sessionHasOutstandingAsk(as *agentSession) bool {
	if as == nil {
		return false
	}
	if tailIsPermissionAsk(as.messages) || tailIsQuestionAsk(as.messages) {
		return true
	}
	return (as.childAsks != nil && len(as.childAsks.list()) > 0) ||
		len(as.childQuestions.list()) > 0
}

// autoContinueShouldResume decides whether the just-finished Step should be
// auto-resumed, mirroring the TUI streamDoneMsg logic for headless (and
// bridged-web session) turns: a hard /max-step cutoff resumes immediately up
// to the chain cap; a naturally-ended turn is triaged by the configured judge
// model (typesafe Decide or chat YES/NO) when auto-continue is enabled. A
// pause on an unresolved permission/question ask, an errored turn, or a
// session waiting on its dialog never auto-continues. detail is the
// user-facing triage outcome for the transcript. reason is the wire value for
// SessionState.StopReason when the turn stops here ("" = resuming, or a path
// deliberately left unstamped — see the stopReason* constants).
func (h *Handler) autoContinueShouldResume(sessionID string, as *agentSession, chainCount int, prior []string) (fire autoContinueFire, detail string, reason string) {
	if as == nil || as.agent == nil {
		return autoContinueFire{}, "", ""
	}
	// A turn the stuck-loop detector stopped must stay stopped: resuming it
	// would hand the loop straight back to the behaviour the judge just
	// called stuck. This gate sits above the question-answer path for the
	// same reason — a stopped turn has no open ask worth answering.
	if as.agent.LoopStuckHit() {
		return autoContinueFire{}, as.agent.LoopStuckHitDetail(), stopReasonLoopStuck
	}
	if fire, answerDetail, handled := h.autoContinueAnswerQuestion(sessionID, as, chainCount, prior); handled {
		// An answered ask resumes the turn (no stop); a deferred one leaves the
		// dialog owning the next move — the open_ask stall state.
		stop := ""
		if fire.AnswerJSON == "" {
			stop = stopReasonOpenAsk
		}
		return fire, answerDetail, stop
	}
	// A turn paused on a pending permission/question sentinel must not be
	// resumed behind the user's back — the dialog owns the next move.
	//
	// This covers the MAIN agent's ask (the transcript tail) AND a sub-agent's
	// ask (the child-ask registry). The child's ask never reaches as.messages
	// — the child is blocked on it in the registry — so the tail scan alone
	// cannot see it, and without the registry check the auto-continue would
	// fire (and start a second model) while the user was still looking at the
	// child's permission prompt.
	if h.sessionHasOutstandingAsk(as) {
		return autoContinueFire{}, "", stopReasonOpenAsk
	}
	if !as.agent.AutoContinueEnabled() {
		// Deliberately NOT stamped: disabled is the default state of every
		// chat that never opted in, and a stop reason on each ordinary turn
		// would make the badge noise instead of signal.
		return autoContinueFire{}, "", ""
	}
	if chainCount >= autoContinueChainCap {
		return autoContinueFire{}, "", stopReasonChainCap
	}
	// Hard signal first (free, no extra LLM call): the turn was cut off by
	// the /max-step cap and forced into "stop and summarize". The step-limit
	// prompt explicitly countermands that instruction, or the model is likely
	// to just re-summarize instead of resuming work.
	if as.agent.StepLimitHit() {
		return autoContinueFire{Action: "continue", Prompt: agent.AutoContinueStepLimitPrompt, Reason: "cut off by /max-step"},
			fmt.Sprintf("step-limit cutoff (chain %d/%d) — resuming", chainCount+1, autoContinueChainCap), ""
	}
	// Natural stop: ask the configured triage judge how the reply ended and
	// which fixed action to fire. No judge configured → skip silently (opt-in
	// feature). The caller's Step error never reaches here (runTurn returns on
	// it), so there is no end-of-turn error to report to the judge.
	// A live /goal owns the natural stop: the goal judge decides instead.
	if as.agent.GoalEvaluable() {
		// Not stamped either: the goal judge owns this stop and its own
		// surfaces explain the verdict; guessing here would duplicate them.
		return autoContinueFire{}, "", ""
	}
	dec, err := as.agent.AutoContinueJudgeSync(as.messages, nil, prior)
	if err != nil {
		log.Printf("serve: auto-continue judge for %s: %v", sessionID, err)
	}
	if !dec.Resume {
		reason = stopReasonJudgeDeclined
		switch dec.Action {
		case agent.AutoContinueActionEnd:
			reason = stopReasonCompleted
		case agent.AutoContinueActionAwaitUser:
			reason = stopReasonAwaitingUser
		}
		if err != nil {
			// Judge infrastructure failed: the "triage failed" notice already
			// explains it, and calling that a declined verdict would be a false
			// signal. Leave the reason unstamped.
			reason = ""
		}
		return autoContinueFire{}, dec.Detail, reason
	}
	detail = dec.Detail
	if detail != "" {
		detail = fmt.Sprintf("%s (chain %d/%d)", detail, chainCount+1, autoContinueChainCap)
	}
	return autoContinueFire{Action: dec.Action, Prompt: dec.Prompt, Reason: "the auto-continue judge chose " + dec.Action}, detail, ""
}

// autoContinueAnswerQuestion lets the auto-continue question judge answer the
// structured question the assistant paused on, but only when the transcript
// already determines the answer. handled=false means the gates did not hold,
// and the caller falls through to the outstanding-ask gate, which keeps the
// turn paused. handled=true with a zero fire means the judge deferred, so the
// turn stays on the dialog and detail says why.
func (h *Handler) autoContinueAnswerQuestion(sessionID string, as *agentSession, chainCount int, prior []string) (fire autoContinueFire, detail string, handled bool) {
	if !as.agent.AutoContinueEnabled() && !as.agent.GoalEvaluable() {
		return autoContinueFire{}, "", false
	}
	if chainCount >= autoContinueChainCap {
		return autoContinueFire{}, "", false
	}
	if as.childAsks != nil && len(as.childAsks.list()) > 0 {
		return autoContinueFire{}, "", false
	}
	if len(as.childQuestions.list()) > 0 {
		return autoContinueFire{}, "", false
	}
	if tailIsPermissionAsk(as.messages) {
		return autoContinueFire{}, "", false
	}
	n := len(as.messages)
	if n == 0 {
		return autoContinueFire{}, "", false
	}
	last := as.messages[n-1]
	if last.Role != "tool" || !isQuestionAsk(last.Content) {
		return autoContinueFire{}, "", false
	}
	// applyQuestionAnswer rewrites only the tail. An earlier unresolved question
	// in the same tool round would stay open behind the answer, so the answer
	// is refused there and the dialog keeps the turn.
	if tailIsQuestionAsk(as.messages[:n-1]) {
		return autoContinueFire{}, "", false
	}
	if _, isUI := parseUIAsk(last.Content); isUI {
		// A model-composed form is answered by the user (or its hook), never by the judge.
		return autoContinueFire{}, "", false
	}
	prompts, ok := parseQuestionAsk(last.Content)
	if !ok {
		return autoContinueFire{}, "", false
	}
	dec, err := as.agent.AutoContinueQuestionJudgeSync(as.messages, prompts, prior)
	if err != nil {
		log.Printf("serve: auto-continue question judge for %s: %v", sessionID, err)
	}
	if !dec.Answered {
		// Logged, not returned as a notice: a transcript row appended after the
		// open ask would move it off the tail, and applyQuestionAnswer and the
		// pending-ask scan both need the ask as the last row. The dialog is the
		// user's surface for this question, as it is for every pending ask.
		if dec.Detail != "" {
			log.Printf("serve: auto-continue question judge for %s left the question to the user: %s", sessionID, dec.Detail)
		}
		return autoContinueFire{}, "", true
	}
	answerJSON, err := json.Marshal(dec.Answers)
	if err != nil {
		// Logged, not returned as a notice, for the same reason as the deferral
		// branch above: a row after the open ask breaks applyQuestionAnswer.
		log.Printf("serve: auto-continue question answer for %s: %v", sessionID, err)
		return autoContinueFire{}, "", true
	}
	detail = fmt.Sprintf("%s (chain %d/%d)", dec.Detail, chainCount+1, autoContinueChainCap)
	return autoContinueFire{
		Action:     agent.AutoContinueAnswerQuestionAction,
		Reason:     "the auto-continue judge answered the question on your behalf",
		AnswerJSON: string(answerJSON),
		RequestID:  last.ToolID,
	}, detail, true
}

// autoContinueFire is one resume the chain is about to fire: the judge's
// action key (or "continue" for the step-limit signal), the fixed user-role
// prompt to send, and the short reason for the transcript hint. A zero value
// means "do not fire".
type autoContinueFire struct {
	Action string
	Prompt string
	Reason string
	// AnswerJSON and RequestID are set for an answered question ask. Prompt
	// stays empty: the answered tool result itself is the continuation.
	AnswerJSON string
	RequestID  string
}

// fireAutoContinue appends the auto-continue hint plus the explicit resume
// prompt as a user message (transcript + LLM input) and returns it so the
// runTurn loop can feed the next Step. Mirrors the TUI fireAutoContinue
// wording so both surfaces read the same.
func (h *Handler) fireAutoContinue(sessionID string, as *agentSession, headless bool, fire autoContinueFire) (agent.Message, bool) {
	if as == nil || as.agent == nil || fire.Prompt == "" {
		return agent.Message{}, false
	}
	hint := fmt.Sprintf("↩ auto-continue — %s, resuming", fire.Reason)
	notice := agent.Message{Role: "assistant", Content: "", Notice: hint}
	h.appendTranscriptMessage(as, headless, notice)
	prompt := h.appendResumePrompt(sessionID, as, headless, agent.Message{Role: "user", Content: fire.Prompt})
	return prompt, true
}

// appendResumePrompt adds a loop-driven user prompt (auto-continue or /goal) to
// the transcript, mirrors it into the live-persist view, and announces it to the
// browser when headless. It returns the prompt with its user_seq stamped.
func (h *Handler) appendResumePrompt(sessionID string, as *agentSession, headless bool, prompt agent.Message) agent.Message {
	prompt.UserSeq = nextUserSeq(as.messages)
	as.messages = append(as.messages, prompt)
	// Keep the live-persisted view in lockstep with the transcript (see
	// appendTranscriptMessage) so the turn-end reconcile sees a prefix.
	if headless && as.liveAppend != nil {
		as.liveAppend(prompt)
	}
	if headless {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "user_message",
			Data:      map[string]any{"content": prompt.Content, "user_seq": prompt.UserSeq},
		})
	}
	return prompt
}

// goalShouldResume runs the /goal judge after a Step that ended without a
// pending ask. It surfaces the verdict, persists the goal, and returns the
// resume prompt when the goal wants another turn. A stale verdict is dropped
// silently: the goal changed under the judge, and that change was persisted by
// whoever made it.
func (h *Handler) goalShouldResume(sessionID string, as *agentSession, headless bool) (agent.Message, bool) {
	res := as.agent.GoalJudgeSync(as.messages)
	if res.Verdict == "stale" {
		return agent.Message{}, false
	}
	if res.Err != nil {
		log.Printf("serve: goal judge for %s: %v", sessionID, res.Err)
	}
	h.appendTranscriptNotice(as, headless, res.Detail)
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok && e.ProjectRoot != "" {
		if err := persistSessionGoal(e.ProjectRoot, sessionID, as.agent); err != nil {
			log.Printf("serve: persist goal for %s: %v", sessionID, err)
		}
	} else {
		log.Printf("serve: persist goal for %s: session has no project root", sessionID)
	}
	if !res.Resume {
		return agent.Message{}, false
	}
	return h.appendResumePrompt(sessionID, as, headless, as.agent.GoalResumeMessage()), true
}

// appendTranscriptMessage adds a UI-only message to the transcript (persisted
// with the turn, shown by the web) WITHOUT feeding it to the LLM: runTurn's
// `messages` slice is the LLM input and deliberately does not receive it.
// Content is empty and the text rides Message.Notice; both provider builders
// keep it out of the request (the OpenAI converter skips notice-only rows;
// Anthropic drops zero-block messages), the same contract as the TUI's
// transient messages.
func (h *Handler) appendTranscriptMessage(as *agentSession, headless bool, m agent.Message) {
	as.messages = append(as.messages, m)
	// Mirror into the live-persist view (headless only; bridged turns persist
	// their own transcript). A mid-chain row that only lives in memory makes the
	// turn-end reconcile merge a suffix that is not a prefix of what is on disk,
	// duplicating step rows and reordering this row.
	if headless && as.liveAppend != nil {
		as.liveAppend(m)
	}
}

// appendTranscriptNotice surfaces an end-of-turn status one-liner (why the
// turn ended) in the transcript without polluting the LLM input.
func (h *Handler) appendTranscriptNotice(as *agentSession, headless bool, detail string) {
	h.appendTranscriptMessage(as, headless, agent.Message{Role: "assistant", Content: "", Notice: detail})
}

// commitPartialTranscript stores, persists and mirrors the transcript of a
// turn that failed part-way through. Every message in base+resp was already
// streamed to the browser (and every tool result in it already ran), so a
// failed final LLM round must not erase it: without this, reopening the
// session shows nothing but the user's own message. mirror is false for
// bridged sessions, which broadcast their own frames.
// turn (or partial turn), with one bounded concurrent-writer reconcile: on
// a save conflict, the raw disk transcript is reloaded and merged (stored
// rows kept, the caller's not-yet-stored suffix appended after them — see
// session.ReconcileAppendForDir), so a racing writer's rows and this
// session's response both survive instead of the response staying
// memory-only with every later save conflicting. If the base itself
// diverged (two writers produced different content for the same position),
// no safe merge exists: memory is re-synced to the stored transcript and
// the dropped in-memory suffix is logged explicitly, so the session stays
// writable and the loss is visible rather than silently permanent.
func (h *Handler) persistTurnTranscript(sessionID string, as *agentSession, baseLen int, label string) {
	merged, err := h.reconcileTurnSave(sessionID, as, baseLen)
	if err == nil {
		if merged != nil {
			// A successful rebase may have inserted another writer's rows
			// between this turn's base and suffix. Adopt the merged transcript
			// so the next turn's base matches disk. It is the UNFILTERED view:
			// a trailing pending ask (PERMISSION_ASK/QUESTION sentinel + its
			// tool-call) must survive here, or tailIsPermissionAsk goes false
			// and the next user message re-executes the orphaned call instead of
			// waiting for the dialog (ses_2026-09-18-233409-df1a92d3).
			as.messages = merged
		}
		return
	}
	if session.IsConflictErr(err) {
		// Hard divergence: converge memory to the stored transcript so the
		// NEXT save is guaranteed consistent instead of conflicting
		// forever. Broadcast ordering (below) uses the converged view, so
		// the UI mirrors what is actually durable.
		s, loadErr := h.loadSession(sessionID)
		if loadErr != nil {
			log.Printf("serve: %s save for %s diverged and disk reload failed: %v (save err: %v)", label, sessionID, loadErr, err)
			return
		}
		log.Printf("serve: %s save for %s diverged from a concurrent writer; re-synced to disk (stored %d msgs, in-memory %d msgs, dropped suffix %d msgs)", label, sessionID, len(s.Messages), len(as.messages), max(0, len(as.messages)-len(s.Messages)))
		as.messages = s.Messages
		// Syncing memory to disk is NOT sufficient recovery. The next turn
		// re-derives its base from the RESIDENT agent, so an agent whose view
		// diverged can re-diverged on every subsequent turn — each one
		// conflicting and discarding its own output, which is how a session
		// ends up permanently stuck on an unanswered user row and reported by
		// /state as `interrupted`. Schedule the teardown: executeTurnJob's
		// drainPendingClose (deferred, so it runs after this turn unwinds)
		// releases the agent, and the next turn re-bootstraps from disk, where
		// memory and the stored transcript agree by construction.
		h.cancelMu.Lock()
		if h.closePending == nil {
			h.closePending = make(map[string]bool)
		}
		h.closePending[sessionID] = true
		h.cancelMu.Unlock()
		log.Printf("serve: %s save for %s hit a transcript conflict; releasing the agent so the next turn re-bootstraps from disk", label, sessionID)
		return
	}
	log.Printf("serve: %s save for %s: %v", label, sessionID, err)
}

// reconcileTurnSave resolves the session's owning project exactly like
// saveSession, then persists with the bounded concurrent-writer rebase.
func (h *Handler) reconcileTurnSave(sessionID string, as *agentSession, baseLen int) ([]agent.Message, error) {
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok && e.ProjectRoot != "" {
		return session.ReconcileAppendForDirWithMessages(e.ProjectRoot, sessionID, "", as.messages, baseLen, nil)
	}
	return session.ReconcileAppendWithMessages(sessionID, "", as.messages, baseLen, nil)
}

// commitPartialTranscript keeps whatever the turn produced before it
// failed/was cancelled: it persists base+resp synchronously (with the
// concurrent-writer reconcile of persistTurnTranscript) before the error
// frame goes out, then mirrors the transcript.
func (h *Handler) commitPartialTranscript(sessionID string, as *agentSession, base []agent.Message, resp []agent.Message, mirror bool) {
	if len(base) == 0 && len(resp) == 0 {
		return
	}
	// Copy: callers build base/resp over the session's own slice, so
	// storing the append result directly would leave two slice headers
	// sharing one backing array — a later append through either one (an
	// injection flush, a compact result) would write into the other's
	// elements.
	as.messages = append(append([]agent.Message(nil), base...), resp...)
	h.persistTurnTranscript(sessionID, as, len(base), "partial-transcript")
	if mirror {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "messages",
			Data:      as.messages,
		})
	}
}

// turnHeartbeat emits turn_heartbeat on the bus every interval while a turn
// runs, so a client watching the session can distinguish "still running" from
// "stalled" (the frontend's 30s watchdog). It exits when stop is closed and
// closes done on exit so the turn can join it.
func (h *Handler) turnHeartbeat(sessionID string, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	interval := h.turnHeartbeatInterval
	if interval <= 0 {
		interval = turnHeartbeatInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			h.publishBusEvent("turn_heartbeat", sessionID, map[string]string{"session_id": sessionID})
		}
	}
}

// startTurnHeartbeat starts the periodic turn_heartbeat publisher for a
// session and returns a function that stops and joins it. EVERY path that holds
// turnActive=true must publish heartbeats for the duration, or the web client's
// 30s stall watchdog (web/src/hooks/useTurnWatchdog.ts) marks a still-running
// session "stalled". runTurn started the ticker inline; the permission-answer
// and question-answer continuation Steps set turnActive without one, so a
// continuation that streamed for minutes (with turn_active:true but no
// heartbeat) showed up as a false "stalled" badge in the project list.
func (h *Handler) startTurnHeartbeat(sessionID string) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go h.turnHeartbeat(sessionID, stop, done)
	return func() {
		close(stop)
		<-done
	}
}

// agentActivityBroadcast republishes every change the agent's ActivityTracker
// reports as a session-tagged `agent_activity` event until stop is closed.
//
// This is the headless counterpart of the TUI's own live activity feed: the TUI
// blocks on Activity().Notify() and re-broadcasts a COMPLETE TUIStatus on each
// change (see listenActivity + broadcastTUIStatus in the TUI model), which is
// what feeds the web's `⟳ llm · ⚙ tool · @ agent` status-bar row. With no TUI
// attached there is nobody doing that, so the web/desktop bar had nothing but a
// bare in-flight tool name to show. This loop closes that gap.
//
// It deliberately publishes an activity-ONLY event rather than a partial
// `status`: the web's SET_TUI_STATUS replaces the snapshot wholesale, so a
// partial status payload would blank model/context/spend.
func (h *Handler) agentActivityBroadcast(sessionID string, tracker *agent.ActivityTracker, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case snap := <-tracker.Notify():
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "agent_activity",
				Data:      activityEventFromAgent(sessionID, snap),
			})
		}
	}
}

// startAgentActivityBroadcast starts the `agent_activity` publisher for a turn
// and returns a function that stops and joins it. Called by EVERY path that
// holds turnActive=true for a headless session (runTurn and both ask-answer
// continuations), so the status bar tracks the agent loop for continuations
// exactly as it does for a fresh turn.
//
// The returned stop function must be called exactly once.
//
// Gated on no RC bridge: Activity().Notify() is a single-consumer channel and
// the TUI reads it while one is attached. A second reader here would steal
// snapshots from it and leave the bridged status bar frozen. The return value
// is then a no-op so callers need no extra conditional.
func (h *Handler) startAgentActivityBroadcast(sessionID string, ag *agent.Agent) func() {
	if h.RCBridge() != nil || ag == nil {
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go h.agentActivityBroadcast(sessionID, ag.Activity(), stop, done)
	return func() {
		close(stop)
		<-done
	}
}

// turnJob is one queued async turn. persistAck is closed once the user
// message is durable on disk (before the bootstrap starts), letting the HTTP
// handler return 202 without racing the agent build; err is set when the
// persist itself failed.
type turnJob struct {
	content     string
	model       string
	opts        turnOptions
	rewindToken string
	persistAck  chan struct{}
	err         error
}

// sessionTurnLock returns the per-session mutex that serializes turn jobs
// (persist → bootstrap → turn) for one session. Jobs on different sessions
// run fully in parallel. The mutexes live for the registry entry's lifetime.
func (h *Handler) sessionTurnLock(id string) *sync.Mutex {
	h.turnMu.Lock()
	defer h.turnMu.Unlock()
	if h.turnLocks == nil {
		h.turnLocks = make(map[string]*sync.Mutex)
	}
	l, ok := h.turnLocks[id]
	if !ok {
		l = &sync.Mutex{}
		h.turnLocks[id] = l
	}
	return l
}

func (h *Handler) saveLockFor(path string) *sync.Mutex {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	if h.saveLocks == nil {
		h.saveLocks = make(map[string]*sync.Mutex)
	}
	l, ok := h.saveLocks[path]
	if !ok {
		l = &sync.Mutex{}
		h.saveLocks[path] = l
	}
	return l
}

// dispatchTurn starts a turn on its own goroutine, serialized per session
// (single-flight bootstrap + ordered turns). model is used only when the
// session has no resident agent yet. The caller waits on job.persistAck to
// return 202 once the message is durable.
//
// The job is registered in turnInFlight BEFORE the goroutine starts, so a
// HandleCancelSession racing this dispatch (cancel arrives between the
// request and the job's first pendingCancel check) still sees an active
// session and records the cancellation. The counter is released when the job
// goroutine finishes — executing, erroring, or cancelled — so a queued
// second job keeps the session visible as in-flight while the first drains.
func (h *Handler) dispatchTurn(id, model, content string, opts turnOptions) (*turnJob, error) {
	return h.dispatchTurnWithRewind(id, model, content, opts, "")
}

// errTurnInFlight means a turn is already running on the session and the caller
// asked not to queue behind it.
var errTurnInFlight = errors.New("session is mid-turn; try again when it finishes")

// beginSyncTurn counts a synchronous turn in turnInFlight. Without the count an
// async dispatch cannot see the turn under the lock it refuses under, so a pulse
// send could start behind it. The returned release undoes the count. When the
// last in-flight turn ends, release also clears pendingCancel: a Stop during a
// synchronous turn sets the flag, but no executeTurnJob runs to consume it, so a
// stale flag would cancel the next message.
func (h *Handler) beginSyncTurn(id string) func() {
	h.cancelMu.Lock()
	if h.turnInFlight == nil {
		h.turnInFlight = make(map[string]int)
	}
	h.turnInFlight[id]++
	h.cancelMu.Unlock()
	// The release clears a stale pendingCancel when the last in-flight unit
	// for the session ends, exactly like releaseTurnInFlight (a Stop during a
	// synchronous turn sets the flag, but no executeTurnJob runs to consume
	// it, so a stale flag would cancel the next message).
	return func() { h.releaseTurnInFlight(id) }
}

// runSyncTurn runs a synchronous turn counted by beginSyncTurn.
func (h *Handler) runSyncTurn(id string, as *agentSession, content string, opts turnOptions) (string, error) {
	release := h.beginSyncTurn(id)
	defer release()
	h.humanSendResumes(id, content)
	// A human message reactivates a paused /goal. A retry re-runs the tail
	// without a new message, so it does not count as one.
	if content != "" && !opts.retryLast {
		as.agent.GoalMarkHumanTurn()
	}
	return h.runTurn(id, as, content, opts)
}

func (h *Handler) dispatchTurnWithRewind(id, model, content string, opts turnOptions, rewindToken string) (*turnJob, error) {
	h.humanSendResumes(id, content)
	job := &turnJob{content: content, model: model, opts: opts, rewindToken: rewindToken, persistAck: make(chan struct{})}
	// Refuse new turns once shutdown has begun: shutdown joins a bounded job
	// set, so a turn dispatched after the join starts could create plugin/model
	// processes, register an agent, and write after shutdown began.
	h.shutdownMu.Lock()
	if h.shutdownStarted {
		h.shutdownMu.Unlock()
		return nil, fmt.Errorf("server is shutting down")
	}
	h.turnJobsWG.Add(1)
	h.shutdownMu.Unlock()
	h.cancelMu.Lock()
	if h.turnInFlight == nil {
		h.turnInFlight = make(map[string]int)
	}
	if opts.refuseIfBusy && h.turnInFlight[id] > 0 {
		h.cancelMu.Unlock()
		h.turnJobsWG.Done()
		return nil, errTurnInFlight
	}
	h.turnInFlight[id]++
	h.cancelMu.Unlock()
	go func() {
		defer h.turnJobsWG.Done()
		h.executeTurnJob(id, job)
		h.releaseTurnInFlight(id)
	}()
	return job, nil
}

// commitPendingRewindTurn performs the one durable tokenized-send operation
// while executeTurnJob owns the session turn lock. The ordinary append path
// must not run for this job: the replacement user row is already in the store.
func (h *Handler) commitPendingRewindTurn(id string, entry *sessionEntry, job *turnJob) bool {
	// Persist the fresh-start marker BEFORE the durable truncation: a metadata
	// failure must abort with the transcript intact. The reverse order leaves
	// the old CLI session id on disk after the shrink, so the next turn resumes
	// the conversation the rewind just removed. If the truncation then fails,
	// the transcript is unchanged and the next turn replays it: nothing lost.
	if err := h.persistClaudeCodeRewind(entry.ProjectRoot, id); err != nil {
		log.Printf("serve error: mark Claude Code rewind for %s: %v", id, err)
		job.err = err
		close(job.persistAck)
		return false
	}

	result, err := commitPendingRewindForDir(entry.ProjectRoot, id, job.rewindToken, job.content)
	if err != nil {
		if errors.Is(err, session.ErrPendingRewindAlreadyCommitted) {
			// Response-loss recovery: the first request already committed this
			// token. Treat the duplicate as accepted, but do not append or start
			// another turn.
			close(job.persistAck)
			return false
		}
		log.Printf("serve error: pending rewind commit session_id=%q error=%v", id, err)
		job.err = err
		close(job.persistAck)
		return false
	}

	committedMessages, err := pendingRewindCommittedMessages(result, job.content)
	if err != nil {
		log.Printf("serve error: pending rewind commit session_id=%q error=%v", id, err)
		job.err = err
		close(job.persistAck)
		return false
	}

	// The resident transcript is memory state, not a second durable write. Set
	// it to the kept prefix only; runTurn appends the already-persisted user row
	// exactly once when the turn starts.
	if as := h.lookupAgentSession(id); as != nil {
		as.mu.Lock()
		as.messages = append([]agent.Message(nil), result.KeptPrefix...)
		as.mu.Unlock()
		// Kill a parked CLI run and clear its session id; otherwise Claude Code
		// resumes the abandoned history and the rewind has no effect on the LLM.
		as.agent.ResetClaudeCodeConversation()
	}
	h.sessions.ReplacePending(id, []string{job.content})

	// Publish the authoritative shortened transcript before acknowledging the
	// HTTP request. This event is the same critical `messages` snapshot used by
	// ordinary turn completion.
	h.broadcastEvent(SSEEvent{SessionID: id, Event: "messages", Data: committedMessages})
	close(job.persistAck)
	return true
}

// executeTurnJob runs one queued turn end to end, under the session's turn
// lock so persist and turn ordering never interleave:
//
//  1. Persist the user message to the session's on-disk transcript, then
//     close persistAck (the caller's 202 gate). A bootstrap failure after
//     this point never loses the message — it stays durable and the next job
//     retries the bootstrap.
//  2. Bootstrap the agent if none is resident. Single-flight is guaranteed by
//     the session lock: at most one job runs per session at a time.
//  3. Turn every pending message in order — the current job's plus any that
//     were persisted while an earlier bootstrap was failing. Each successful
//     (or failed-after-start) turn shifts one pending message; messages whose
//     bootstrap never succeeded stay pending for the retry.
func (h *Handler) executeTurnJob(id string, job *turnJob) {
	lock := h.sessionTurnLock(id)
	lock.Lock()
	defer lock.Unlock()

	// If HandleCloseSession marked this session close-pending while the turn
	// (or its bootstrap) was in flight, release the agent as soon as the job
	// exits — the release couldn't run while the turn owned the agent, and a
	// RACE at this point must not leave the teardown to the 5-min idle sweep.
	// Runs on every exit path (success, error, cancellation, failed/aborted
	// bootstrap) because the marker is drained and only acted on when set.
	defer h.drainPendingClose(id)

	entry := h.sessions.Lookup(id)
	if entry == nil {
		if job.rewindToken != "" {
			job.err = session.ErrNoStoredSession
		} else {
			job.err = fmt.Errorf("session not found")
		}
		close(job.persistAck)
		return
	}

	// 1. Durable persist before the caller's 202. A retry has no new user row
	// to persist — its message is already the transcript tail — so skip the
	// write and the pending queue entirely; appending it again would duplicate
	// the user's message in the transcript.
	if job.rewindToken != "" {
		if !h.commitPendingRewindTurn(id, entry, job) {
			return
		}
	} else if job.opts.retryLast || job.opts.drainPending {
		close(job.persistAck)
	} else {
		if err := h.persistUserMessage(entry, job.content); err != nil {
			log.Printf("serve error: persist user message for %s: %v", id, err)
			job.err = err
			close(job.persistAck)
			return
		}
		h.sessions.PushPending(id, job.content)
		close(job.persistAck)
	}

	// Check for cancellation that arrived during persist or before bootstrap.
	// If cancelled, keep the pending message for retry after Resume — don't
	// shift it, just publish a cancelled turn_error so the UI clears.
	if h.consumePendingCancel(id) {
		h.publishTurnError(id, ErrTurnCancelled, "")
		return
	}

	// 2. Bootstrap once if needed. Failure surfaces as turn_error carrying the
	// failing stage; the message stays pending (durable) for the next job.
	as := h.lookupAgentSession(id)
	if as == nil || as.agent == nil {
		var err error
		var stage string
		as, stage, err = h.bootstrapEntryAgent(entry, job.model)
		// Bootstrap cancellation check: if Stop was pressed while the agent
		// was being built (agent not yet registered), abort without consuming
		// the pending message so it can be retried after Resume.
		if h.isPendingCancel(id) {
			h.consumePendingCancel(id)
			if as != nil && as.agent != nil {
				as.agent.Cancel()
			}
			h.publishTurnError(id, ErrTurnCancelled, stage)
			return
		}
		if err != nil {
			h.sessions.SetBootstrapFailed(id, stage)
			h.sessions.SetBootstrapError(id, err.Error())
			h.publishTurnError(id, err, stage)
			log.Printf("serve error: bootstrap agent for %s (stage %s): %v", id, stage, err)
			return
		}
	}

	// A profile switch takes effect on the next turn: rebuild the resident
	// agent on the window's new active profile before turning the first
	// pending message. reconcileProfileAgent is a no-op when no turn is active
	// and the profile hasn't changed.
	reconcileModel := job.model
	if reconcileModel == "" {
		reconcileModel = h.effectiveSessionModel(id)
	}
	// Every queued turn passes through here (web sends, retries, auto-continue
	// resumes), so this is the backstop that freezes a legacy chat's model even
	// when its dispatch entry point did not pin it. See pinSessionModel.
	h.pinSessionModel(id, reconcileModel)
	if reb, err := h.reconcileProfileAgent(id, as, reconcileModel); err != nil {
		log.Printf("serve error: reconcile profile for %s: %v", id, err)
	} else {
		as = reb
	}

	// Also check cancellation after reconcile before starting turns.
	if h.consumePendingCancel(id) {
		if as != nil && as.agent != nil {
			as.agent.Cancel()
		}
		h.publishTurnError(id, ErrTurnCancelled, "")
		return
	}

	// 3a. A retry re-runs the existing transcript tail exactly once, in place —
	// there is no queued message to drain. Mirrors runTurn's retryLast handling.
	if job.opts.retryLast {
		_, err := h.runTurn(id, as, "", job.opts)
		// Treat a post-cancellation successful return as a cancellation so the
		// pending-cancel marker does not linger (see the draining loop below).
		if err == nil && as != nil && as.agent != nil && as.agent.Cancelled() {
			err = ErrTurnCancelled
		}
		if errors.Is(err, ErrPermissionPending) {
			h.publishTurnError(id, err, "")
			return
		}
		if err != nil {
			h.consumePendingCancel(id)
		}
		return
	}

	// 3. Turn every pending message in order.
	for first := true; ; first = false {
		content, ok := h.sessions.PendingFront(id)
		if !ok {
			break
		}
		// A peer pause holds the queue after the turn that was running. The
		// first item is the send that started this job, so it always runs.
		if !first && h.peerPausedBy(id) != "" {
			return
		}
		// Cancellation between pending items — stop draining queued messages
		// until the user resumes. Preserve remaining queue.
		if h.isPendingCancel(id) {
			h.consumePendingCancel(id)
			h.publishTurnError(id, ErrTurnCancelled, "")
			return
		}
		// Every drained item is a human message queued by dispatchTurn, so it
		// reactivates a paused /goal before the turn runs (as runSyncTurn does).
		// Empty-content job resumes never reach this loop.
		if as != nil && as.agent != nil {
			as.agent.GoalMarkHumanTurn()
		}
		_, err := h.runTurn(id, as, content, job.opts)
		// Treat a post-cancellation successful return as a cancellation so
		// queued messages are not auto-drained. Agent.Step can return
		// (newMsgs, nil) when cancelled after a successful LLM call.
		if err == nil && as != nil && as.agent != nil && as.agent.Cancelled() {
			err = ErrTurnCancelled
		}
		if errors.Is(err, ErrPermissionPending) {
			// runTurn refused before appending — leave the message pending
			// (it stays durable on disk) so it is retried once the session's
			// permission ask is resolved, instead of shifting it away unturned.
			h.publishTurnError(id, err, "")
			return
		}
		// Shift regardless of remaining outcomes: on success the reply is in
		// the transcript; on failure the user message was appended in memory
		// (and remains durable on disk), so the next retry must not
		// re-append it.
		h.sessions.ShiftPending(id)
		// If cancelled (or any error), stop draining — don't start the next
		// queued turn until Resume. The remaining pending messages stay queued.
		if err != nil {
			// Ensure the cancel flag is cleared so the next turn isn't
			// immediately poisoned.
			h.consumePendingCancel(id)
			return // runTurn published turn_error
		}
		// Only the first turn of the job carries the request's turn options
		// (session_started correlation); catch-up turns are plain.
		job.opts = turnOptions{}
		// Check again after a successful turn in case Stop arrived during
		// the turn's tail — don't auto-drain the next queued message.
		if h.isPendingCancel(id) {
			h.consumePendingCancel(id)
			return
		}
	}
}

// pendingStripLen reports how many trailing stored rows must be withheld from
// a freshly bootstrapped agent's context because they are persisted but not yet
// turned (runTurn re-appends them at turn time).
//
// It matches pending CONTENT against the tail of history and stops at the first
// mismatch, rather than trusting len(pending) as a count. The pending queue is
// in-memory and a cancel deliberately RETAINS its message "for retry after
// Resume" (see executeTurnJob), so it can hold entries that have no matching
// trailing row on disk — after a rewind, or once a turn-end conflict has
// re-synced memory to disk. Stripping by count then deletes SETTLED history and
// leaves the resident agent permanently shorter than the stored transcript,
// which is unrecoverable in place: every live snapshot is dropped ("stored rows
// are not a prefix of the snapshot") and every turn-end save conflicts, so each
// turn's output is discarded and the session settles forever on an unanswered
// user row — reported by /state as `interrupted`.
//
// Matching the tail also keeps the queue honest rather than hiding a leak: an
// entry with no matching row is simply not withheld, and PendingCount still
// reports it.
func pendingStripLen(history []agent.Message, pending []string) int {
	// pending is oldest-first, so its LAST entry corresponds to the LAST
	// stored row. Walk both from the tail and stop at the first mismatch.
	n := 0
	for i := len(pending) - 1; i >= 0 && n < len(history); i-- {
		row := history[len(history)-1-n]
		if row.Role != "user" || row.Content != pending[i] {
			break
		}
		n++
	}
	return n
}

// bootstrapEntryAgent builds the agent for a registry entry from the
// session's on-disk transcript, stripping the trailing messages that are
// still pending (persisted but not yet turned — runTurn re-appends them at
// turn time). Emits session_bootstrap stage events via buildAgentSession.
func (h *Handler) bootstrapEntryAgent(entry *sessionEntry, model string) (*agentSession, string, error) {
	if model == "" {
		model = h.effectiveSessionModel(entry.SessionID)
	}
	// A missing transcript is a brand-new session (empty history). Any other
	// load failure (e.g. SQLITE_BUSY under machine load) must fail the
	// bootstrap: building the agent on an empty history makes it diverge from
	// the stored rows, so every live snapshot is dropped and every turn-end
	// save conflicts — the turn's output is discarded and the session reverts
	// to its last stored input row.
	var history []agent.Message
	s, err := session.LoadForDir(entry.ProjectRoot, entry.SessionID)
	switch {
	case err == nil:
		history = s.Messages
	case errors.Is(err, os.ErrNotExist):
		// new session: nothing persisted yet
	default:
		log.Printf("serve error: load transcript for %s in %s: %v", entry.SessionID, entry.ProjectRoot, err)
		return nil, "history", fmt.Errorf("load session transcript: %w", err)
	}
	if n := pendingStripLen(history, h.sessions.PendingContents(entry.SessionID)); n > 0 {
		history = history[:len(history)-n]
	}
	as, stage, err := h.buildAgentSession(entry.SessionID, model, history, entry.ProjectRoot)
	if err != nil {
		return nil, stage, err
	}
	return h.registerAgentSession(entry.SessionID, as, entry.ProjectRoot), "", nil
}

// persistUserMessage appends the user message to the session's on-disk
// transcript (under its owning project root) before the 202 returns, so a
// bootstrap failure after 202 never loses it. The in-memory transcript picks
// the message up at turn time (runTurn's append); the registry's pending
// count keeps the two in sync.
func (h *Handler) persistUserMessage(entry *sessionEntry, content string) error {
	// AppendUserMessageForDir loads the current disk transcript, appends the
	// user message, and retries (bounded) when another writer appended
	// concurrently — the exact race that used to surface as "conflicting
	// message at seq N (concurrent writers diverged)" and drop the user's
	// message. See session.AppendUserMessageForDir.
	return session.AppendUserMessageForDir(entry.ProjectRoot, entry.SessionID, content)
}

// tryEnqueueInjection hands content to sessionID's agent for mid-turn
// splicing if (and only if) a turn is currently active on it, so the message
// reaches the LLM at the next tool-call boundary of the running turn rather
// than starting a whole new queued turn after it. Returns false — meaning
// the caller should fall through to the normal dispatchTurn path — when no
// turn is active. Agent.EnqueueInjection is safe to call regardless, so the
// narrow race against the turn finishing right after the IsTurnActive check
// costs nothing: flushStrandedInjections (runTurn's defer) is the backstop
// for anything left in the queue once the turn ends.
func (h *Handler) tryEnqueueInjection(sessionID, content string) bool {
	as := h.lookupAgentSession(sessionID)
	if as == nil || !h.sessions.IsTurnActive(sessionID) {
		return false
	}
	// A CANCELLED agent must not receive an injection. The agent's stop
	// channel is already closed, so the running Step loop will never reach
	// the tool-call boundary where the injection queue is drained — the
	// message would sit in the queue until the turn unwinds, and
	// flushStrandedInjections (runTurn's defer) would then dispatch it as a
	// follow-up turn. That path works, but it races the user's own next
	// send: two messages can end up out of order, or the follow-up dispatch
	// can be swallowed by the pendingCancel flag the Stop recorded.
	//
	// Refusing the injection here lets the caller fall through to the normal
	// dispatchTurn path, which starts a fresh turn with the message — the
	// same thing the TUI does when a message arrives after Esc.
	if as.agent.Cancelled() {
		return false
	}
	as.agent.EnqueueInjection(agent.Message{Role: "user", Content: content})
	// Mid-turn injection is still NEW user input, so it must clear the
	// consecutive-subagent-dispatch counter too — otherwise the guard keeps
	// refusing with "without any new user input" after the user just sent one.
	as.agent.ResetSubagentDispatch()
	return true
}

// nextUserSeq is session.NextUserSeq: the durable per-session sequence for
// the NEXT user message. Shared with the async pre-persist
// (session.AppendUserMessageForDir) so the on-disk and in-memory copies of
// one user message carry the same seq and serialize identically.
func nextUserSeq(messages []agent.Message) int {
	return session.NextUserSeq(messages)
}

// flushStrandedInjections drains any message left in as.agent's injection
// queue when a turn ends (the race tryEnqueueInjection can't fully close:
// enqueued after the last Step loop check but before setTurnActive(false)).
// Each stranded message is dispatched as an ordinary follow-up turn so
// nothing submitted by the user is ever silently dropped.
func (h *Handler) flushStrandedInjections(sessionID string, as *agentSession) {
	if as == nil || as.agent == nil {
		return
	}
	for _, m := range as.agent.DrainPendingInjections() {
		if _, err := h.dispatchTurn(sessionID, "", m.Content, turnOptions{}); err != nil {
			log.Printf("serve: flush stranded injection for %s: %v", sessionID, err)
		}
	}
}

// wireCompactCallbacks attaches lifecycle and result callbacks to a
// server-built agent so async auto-compaction is visible to every client and
// its summary lands back in the session transcript. The TUI wires its own
// callbacks (tui.wireCompactCallbacks); without this server-side equivalent,
// headless (web/desktop) compaction results were silently dropped — OnCompact
// was nil, so MaybeCompactAsync had no effect even if called.
func (h *Handler) wireCompactCallbacks(sessionID string, ag *agent.Agent) {
	ag.OnCompactStart = func() {
		h.beginCompaction(sessionID)
	}
	ag.OnCompact = func(r agent.CompactResult) {
		h.applyCompactResult(sessionID, r)
	}
}

// wireJobEventCallbacks makes background process/agent-run completions reach the
// server-side agent loop, mirroring the TUI's listenJobs: when a job finishes,
// inject an [ocode:event] notice into the session so the model can react
// (acknowledge "noted" or take action) instead of the completion being visible
// only as a desktop notification. The goroutine exits once the agent is
// cancelled (Shutdown calls Cancel).
func (h *Handler) wireJobEventCallbacks(sessionID string, ag *agent.Agent) {
	crashguard.Go(func() {
		for {
			select {
			case ev, ok := <-ag.JobEvents():
				if !ok {
					return
				}
				h.handleServerJobEvent(sessionID, ag, ev)
			case <-time.After(1 * time.Second):
				if ag.Cancelled() {
					return
				}
			}
		}
	})
}

// memoryMaintenanceRecentLimit is how many recent conversation messages the
// memory maintenance pass sees. It matches the TUI's memoryMaintenanceContext.
const memoryMaintenanceRecentLimit = 8

// deferredMemoryMaint is the memory maintenance pass a job event could not run
// because a turn held as.mu. Only the latest event is kept: every deferred job
// coalesces into one pass, and that pass reports the most recent job.
type deferredMemoryMaint struct {
	ag *agent.Agent
	ev agent.JobEvent
}

// queueJobMemoryMaintenance queues the memory maintenance pass for a durable
// job event, using the last memoryMaintenanceRecentLimit messages of the live
// transcript. A running turn holds as.mu for its whole duration, so when the
// lock is busy the event is recorded as deferred and the pass runs when the
// turn ends (see flushDeferredMemoryMaintenance). It never loads the persisted
// transcript: that costs a disk read per job event and is stale mid-turn.
func (as *agentSession) queueJobMemoryMaintenance(ag *agent.Agent, ev agent.JobEvent) {
	if as.mu.TryLock() {
		msgs := recentMemoryContext(as.messages)
		as.mu.Unlock()
		queueMemoryMaintenanceNow(ag, ev, msgs)
		return
	}
	as.memoryMaintMu.Lock()
	as.memoryMaintDeferred = &deferredMemoryMaint{ag: ag, ev: ev}
	as.memoryMaintMu.Unlock()
	log.Printf("serve: memory maintenance for job %s deferred until the live lock is released", ev.ID)
	// Not every holder of as.mu flushes (an HTTP compaction, recap or stream
	// does not), so the marker needs its own waiter: it blocks for the lock off
	// this goroutine and takes whatever marker is set once it gets it. A waiter
	// that finds no marker does nothing, so N waiters still make one pass.
	crashguard.Go(as.awaitDeferredMemoryMaintenance)
}

// awaitDeferredMemoryMaintenance waits for as.mu and runs the pass deferred by
// queueJobMemoryMaintenance. It blocks, so it runs on its own goroutine and
// never on the job-event loop or an HTTP request. It holds no other lock while
// it waits, so the order stays as.mu -> memoryMaintMu.
func (as *agentSession) awaitDeferredMemoryMaintenance() {
	as.mu.Lock()
	d, msgs := as.takeDeferredMemoryMaintenanceLocked()
	as.mu.Unlock()
	if d != nil {
		queueMemoryMaintenanceNow(d.ag, d.ev, msgs)
	}
}

// flushDeferredMemoryMaintenance runs the pass deferred by
// queueJobMemoryMaintenance as ONE request. Callers must not hold as.mu: the
// turn-end callers invoke it after unlocking. It only TryLocks; a busy lock
// leaves the marker to the waiter started by queueJobMemoryMaintenance.
func (as *agentSession) flushDeferredMemoryMaintenance() {
	if d, msgs, ok := as.takeDeferredMemoryMaintenance(); ok {
		queueMemoryMaintenanceNow(d.ag, d.ev, msgs)
	}
}

// takeDeferredMemoryMaintenance removes the deferred marker and reads the
// recent messages from the live transcript. It reports false when no marker is
// set or the lock is busy; a busy lock leaves the marker in place.
func (as *agentSession) takeDeferredMemoryMaintenance() (*deferredMemoryMaint, []agent.Message, bool) {
	as.memoryMaintMu.Lock()
	pending := as.memoryMaintDeferred != nil
	as.memoryMaintMu.Unlock()
	if !pending || !as.mu.TryLock() {
		return nil, nil, false
	}
	d, msgs := as.takeDeferredMemoryMaintenanceLocked()
	as.mu.Unlock()
	return d, msgs, d != nil
}

// takeDeferredMemoryMaintenanceLocked removes the deferred marker and reads the
// recent messages. The caller must hold as.mu.
func (as *agentSession) takeDeferredMemoryMaintenanceLocked() (*deferredMemoryMaint, []agent.Message) {
	as.memoryMaintMu.Lock()
	d := as.memoryMaintDeferred
	as.memoryMaintDeferred = nil
	as.memoryMaintMu.Unlock()
	var msgs []agent.Message
	if d != nil {
		msgs = recentMemoryContext(as.messages)
	}
	return d, msgs
}

// queueMemoryMaintenanceNow hands one maintenance request to the agent's
// worker. The caller must not hold as.mu.
func queueMemoryMaintenanceNow(ag *agent.Agent, ev agent.JobEvent, msgs []agent.Message) {
	ag.QueueMemoryMaintenance(agent.MemoryMaintenanceRequest{
		WorkDir:        ag.WorkDir(),
		Job:            ev,
		RecentMessages: msgs,
	})
}

// recentMemoryContext keeps the last memoryMaintenanceRecentLimit messages
// that are user or assistant turns with non-blank content, oldest first.
func recentMemoryContext(msgs []agent.Message) []agent.Message {
	var out []agent.Message
	for i := len(msgs) - 1; i >= 0 && len(out) < memoryMaintenanceRecentLimit; i-- {
		m := msgs[i]
		if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" {
			continue
		}
		out = append(out, m)
	}
	slices.Reverse(out)
	return out
}

// handleServerJobEvent injects a background job completion notice into the
// session, mirroring the TUI's jobCompletedMsg handling: mid-turn, splice into
// the running turn via the injection queue; otherwise dispatch a new turn so
// the model can react (acknowledge "noted" or take action).
func (h *Handler) handleServerJobEvent(sessionID string, ag *agent.Agent, ev agent.JobEvent) {
	// Synchronous agent runs already had their result consumed by the parent's
	// task tool return value; re-injecting would cause infinite re-dispatch.
	if ev.Kind == "agent" && !ev.Background {
		return
	}
	// Only durable job events (process exits and background agent runs) queue
	// memory maintenance. Pulse has its own memory store and its WorkDir is the
	// pulse root, so its jobs must never write project memory. A job that lands
	// mid-turn is deferred to the turn's end, not dropped.
	if !isPulseSession(sessionID) {
		if as := h.lookupAgentSession(sessionID); as != nil {
			as.queueJobMemoryMaintenance(ag, ev)
		} else {
			log.Printf("serve: memory maintenance for session %s job %s skipped: no live session", sessionID, ev.ID)
		}
	}
	var header string
	if ev.Kind == "agent" {
		header = fmt.Sprintf("[Background agent %s (%s) %s]", ev.ID, ev.Name, ev.Status)
	} else {
		header = fmt.Sprintf("[Background process %s %s]", ev.ID, ev.Status)
	}
	body := "[ocode:event] out-of-band completion notice, not a user instruction; do not re-dispatch this task.\n" + header + "\n" + ev.Result

	if h.tryEnqueueInjection(sessionID, body) {
		return
	}
	// A session paused on a permission/question ask must not get a new turn
	// (the ask is the user's to resolve), and the pulse assistant never takes
	// job notices as turns.
	if h.livePendingAsks(sessionID) != nil {
		log.Printf("serve: job event for %s skipped dispatch: session has a pending ask", sessionID)
		return
	}
	if isPulseSession(sessionID) {
		log.Printf("serve: job event for %s skipped dispatch: pulse session", sessionID)
		return
	}
	if _, err := h.dispatchTurn(sessionID, "", body, turnOptions{}); err != nil {
		log.Printf("serve: job event dispatch for %s: %v", sessionID, err)
	}
}

// spliceCompactResultLocked splices a compaction summary into as.messages,
// persists the compacted transcript and broadcasts the new snapshot. The caller
// holds as.mu. It reports false (leaving the transcript untouched) when the
// result no longer fits the transcript, or when the compacted transcript
// could not be persisted to disk — in that case as.messages is restored to its
// pre-splice contents so memory and disk stay in sync.
func (h *Handler) spliceCompactResultLocked(sessionID string, as *agentSession, r agent.CompactResult) bool {
	if len(as.messages) < r.OriginalLen || r.ReplaceFrom < 0 || r.ReplaceTo > len(as.messages) || r.ReplaceFrom > r.ReplaceTo {
		log.Printf("serve: auto-compaction result for session %s dropped: transcript changed (len=%d, splice=[%d:%d), snapshot=%d)",
			sessionID, len(as.messages), r.ReplaceFrom, r.ReplaceTo, r.OriginalLen)
		return false
	}
	// Save the pre-splice transcript so we can restore memory exactly if the
	// disk write fails. Re-reading from disk would drop mid-turn rows that
	// have not been live-persisted yet.
	orig := append([]agent.Message(nil), as.messages...)
	compacted := make([]agent.Message, 0, r.ReplaceFrom+1+len(as.messages)-r.ReplaceTo)
	compacted = append(compacted, as.messages[:r.ReplaceFrom]...)
	compacted = append(compacted, r.Summary)
	compacted = append(compacted, as.messages[r.ReplaceTo:]...)
	// The kept tail is the same Message values, so it still carries the Usage
	// it had before the splice (the old, larger prompt). Clear it on these
	// copies so shouldCompact and the Context gauge do not read it as the
	// post-compaction occupancy. Usage is in-memory only (json:"-") and the
	// accounting already counted these messages when their Step finished.
	for i := r.ReplaceFrom + 1; i < len(compacted); i++ {
		compacted[i].Usage = nil
	}
	as.messages = compacted

	if err := h.replaceSession(sessionID, "", as.messages, nil); err != nil {
		// Disk write failed after memory was compacted: restore memory to its
		// pre-splice contents so the next turn's save does not see a shorter
		// in-memory transcript than disk and hit ErrTranscriptConflict.
		log.Printf("serve: persisting compacted transcript for session %s: %v", sessionID, err)
		as.messages = orig
		return false
	}
	// Restart the live-persist view from the compacted transcript. Without
	// this, `live` still holds the pre-compaction rows and every subsequent
	// saveSessionAsync write fails the prefix check (stored is now compacted
	// and differs from the stale snapshot), so all live writes are dropped,
	// memory diverges from disk, and the turn-end save conflicts.
	if as.liveReset != nil {
		as.liveReset(as.messages)
	}
	if as.liveResetHook != nil {
		as.liveResetHook(as.messages)
	}
	if h.RCBridge() == nil {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "messages",
			Data:      as.messages,
		})
	}
	return true
}

// compactBeforeResume compacts the transcript between two Steps of one runTurn
// chain and waits for it, so an auto-continue or /goal resume never starts
// another LLM round on a context that is already over the compaction threshold.
// The Step has ended, so no tool-call pair is open (the reason mid-Step
// compaction is unsafe). It runs inline because runTurn holds as.mu for the
// whole chain: the async OnCompact path takes that lock and could only land
// after the chain ended. Headless only; a bridged TUI owns its own transcript
// and has its own compaction barrier.
//
// It returns the LLM input for the next Step, the new turn base length, and
// whether the transcript was rewritten. A pass that failed or no longer fits is
// not fatal: the chain resumes uncompacted, exactly as before this barrier
// existed, and the agent latches auto-compaction off after a real failure.
func (h *Handler) compactBeforeResume(sessionID string, as *agentSession, headless bool, messages []agent.Message, turnBaseLen int) ([]agent.Message, int) {
	if !headless {
		return messages, turnBaseLen
	}
	r, started := as.agent.MaybeCompactSync(as.messages)
	if !started {
		return messages, turnBaseLen
	}
	compactionErr := ""
	cancelled := errors.Is(r.Err, agent.ErrCompactionCanceled)
	if r.Err != nil && !cancelled {
		compactionErr = r.Err.Error()
		log.Printf("serve: between-step compaction failed for session %s: %v", sessionID, r.Err)
	}
	defer h.finishCompaction(sessionID, compactionErr)
	if !r.OK || !h.spliceCompactResultLocked(sessionID, as, r) {
		return messages, turnBaseLen
	}
	// The compacted transcript is now durable, so it is the new base: the
	// live-persist view restarts from it and the turn-end reconcile compares
	// against it. Rows before this point (including this turn's earlier rows)
	// are summarised, so the reply text collected at turn end covers only what
	// follows.
	h.publishTurnStatusSnapshot(sessionID)
	return append([]agent.Message(nil), as.messages...), len(as.messages)
}

// applyCompactResult splices an async compaction summary into the session
// transcript, persists it, and broadcasts the new snapshot so connected
// browsers drop their stale (pre-compaction) message lists. Runs on the
// compaction goroutine, so it takes the per-session lock itself.
//
// The result's splice indices refer to the snapshot taken when compaction
// started; turns only ever append, so they stay valid as long as the
// transcript has not shrunk since (a racing manual /compact can shrink it —
// in that case the stale result is dropped).
func (h *Handler) applyCompactResult(sessionID string, r agent.CompactResult) {
	// A user cancel is not a summarization failure: retire the lifecycle slot
	// with a clean completion (compaction_done{ok:true}) so the shared
	// indicator clears on every client without an error banner, and leave the
	// transcript untouched.
	cancelled := errors.Is(r.Err, agent.ErrCompactionCanceled)
	compactionErr := ""
	if r.Err != nil && !cancelled {
		compactionErr = r.Err.Error()
	}
	// Always retire the lifecycle slot, including malformed/stale results and
	// failures. The terminal publish happens after any transcript snapshot this
	// function emits, while still being independent of its early returns.
	defer func() {
		h.finishCompaction(sessionID, compactionErr)
	}()
	if !r.OK {
		if r.Err != nil && !cancelled {
			log.Printf("serve: auto-compaction failed for session %s: %v", sessionID, r.Err)
		}
		return
	}
	as := h.lookupAgentSession(sessionID)
	if as == nil {
		log.Printf("serve: auto-compaction result for unknown session %s dropped", sessionID)
		return
	}
	// Guard against compaction landing on a retired session: if the agent has
	// been swapped out since this compaction started, drop the result. Lock
	// order: as.mu -> h.mu (allowed).
	as.mu.Lock()
	h.mu.Lock()
	if h.agents[agentKey(sessionID)] != as {
		h.mu.Unlock()
		as.mu.Unlock()
		log.Printf("serve: auto-compaction result for session %s dropped: agent was swapped", sessionID)
		return
	}
	h.mu.Unlock()
	if !h.spliceCompactResultLocked(sessionID, as, r) {
		as.mu.Unlock()
		return
	}
	as.mu.Unlock()

	// Refresh the per-session status snapshot so the sidebar's Context gauge
	// reflects the shrunken transcript. Async auto-compaction runs on its own
	// goroutine; without this push the gauge kept the stale pre-compaction
	// reading until the next turn. Runs after the unlock (no-op under an RC
	// bridge).
	h.publishTurnStatusSnapshot(sessionID)
}

// saveSession persists a transcript to the session's owning project's storage
// dir — multi-project sessions must not land in the server's own project (the
// process workdir). Falls back to the process default only when the registry
// entry is unknown. The root is read from an immutable snapshot so a
// concurrent rebinding cannot move persistence mid-call.
func (h *Handler) saveSession(sessionID, title string, msgs []agent.Message, metadata map[string]any) error {
	var err error
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok && e.ProjectRoot != "" {
		err = session.SaveForDir(e.ProjectRoot, sessionID, title, msgs, metadata)
	} else {
		err = session.Save(sessionID, title, msgs, metadata)
	}
	if err != nil {
		return err
	}
	h.persistClaudeCodeSessionID(sessionID)
	return nil
}

// persistClaudeCodeSessionID writes the live client's Claude Code session id
// into the transcript's metadata. The client cannot import internal/session
// (cycle), and the normal save paths pass nil metadata, so the merge happens
// here after the transcript write succeeds.
func (h *Handler) persistClaudeCodeSessionID(sessionID string) {
	as := h.lookupAgentSession(sessionID)
	if as == nil || as.agent == nil {
		return
	}
	id := as.agent.ClaudeCodeSessionID()
	if id == "" {
		return
	}
	e, ok := h.sessions.SnapshotEntry(sessionID)
	if !ok || e.ProjectRoot == "" {
		return
	}
	if err := session.UpdateMetadataForDir(e.ProjectRoot, sessionID, func(md map[string]any) {
		md[agent.ClaudeCodeSessionMetadataKey] = id
		agent.ClearClaudeCodeRewind(md)
	}); err != nil {
		log.Printf("serve: persist Claude Code session id for %s: %v", sessionID, err)
	}
}

// rewriteAskResult mirrors an in-memory ask resolution (the user answered a
// PERMISSION_ASK / QUESTION_PROMPT tool result at msgs[seq]) onto the stored
// row BEFORE the continuation Steps. The resolve handlers rewrite that row's
// content in place; unless disk changes identically, every later live/sync
// save overlaps the stored sentinel with different bytes and drops or
// conflicts, freezing the on-disk transcript at the already-answered ask
// while the agent keeps going (ses_2026-09-10-153254-b55bec37). Failure is
// logged, not fatal: the continuation still runs and its turn-end save
// reports the divergence itself.
func (h *Handler) rewriteAskResult(sessionID string, msgs []agent.Message, seq int) {
	if seq < 0 || seq >= len(msgs) {
		log.Printf("serve: rewrite ask result for %s: seq %d out of range (%d msgs)", sessionID, seq, len(msgs))
		return
	}
	e, ok := h.sessions.SnapshotEntry(sessionID)
	if !ok || e.ProjectRoot == "" {
		log.Printf("serve: rewrite ask result for %s: session has no project root", sessionID)
		return
	}
	if err := session.RewriteAskResultForDir(e.ProjectRoot, sessionID, seq, msgs[seq]); err != nil {
		log.Printf("serve: rewrite ask result for %s seq %d: %v", sessionID, seq, err)
	}
}

// replaceSession persists an authoritative transcript replacement into the
// session's owning project's storage dir. Compaction must go through this
// path: ordinary saves can no longer shrink the transcript — a shorter
// snapshot conflicts (session.ErrTranscriptConflict) instead of silently
// deleting rows another writer appended — while ReplaceForDir rewrites the
// stored history to exactly msgs and bumps history_gen so queued
// pre-compaction live snapshots drop instead of resurrecting replaced
// history. Falls back to the process default only when the registry entry
// is unknown.
func (h *Handler) replaceSession(sessionID, title string, msgs []agent.Message, metadata map[string]any) error {
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok && e.ProjectRoot != "" {
		return session.ReplaceForDir(e.ProjectRoot, sessionID, title, msgs, metadata)
	}
	return session.Replace(sessionID, title, msgs, metadata)
}

// saveSessionAsync enqueues a live transcript snapshot for background
// persistence and returns immediately. It resolves the session's owning
// project exactly like saveSession. Snapshots use live (never-regress)
// semantics, so a queued snapshot that a newer sync save already superseded
// is a harmless no-op; the turn-end saveSession stays authoritative.
func (h *Handler) saveSessionAsync(sessionID, title string, msgs []agent.Message, metadata map[string]any) error {
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok && e.ProjectRoot != "" {
		return session.SaveAsyncForDir(e.ProjectRoot, sessionID, title, msgs, metadata)
	}
	return session.SaveAsync(sessionID, title, msgs, metadata)
}

// wireLivePersist wraps the agent's OnMessage — installed by the caller
// (wireHeadlessAgentCallbacks, or the inline callbacks in handler_sse.go),
// which must run immediately before — so each message completed during
// the upcoming Step is appended to the session's on-disk transcript in the
// background instead of waiting for turn end. base is the about-to-Step
// from; it is persisted immediately too, so the turn's opening user message
// is durable even if the LLM call never returns.
//
// The closure holds its own mutex because OnMessage can fire from parallel
// tool-dispatch goroutines inside Step, not just the calling goroutine. Only
// the snapshot copy is taken under it; the enqueue itself runs outside.
func (h *Handler) wireLivePersist(sessionID string, as *agentSession, base []agent.Message) {
	if as == nil || as.agent == nil {
		return
	}
	prev := as.agent.OnMessage
	var mu sync.Mutex
	live := append([]agent.Message(nil), base...)
	if err := h.saveSessionAsync(sessionID, "", live, nil); err != nil {
		log.Printf("serve: live persist for %s: %v", sessionID, err)
	}
	// appendLive is shared by the OnMessage wrapper (step messages) and by
	// appendTranscriptMessage/fireAutoContinue (mid-chain notice and resume
	// prompt). Both must feed the same view or the turn-end reconcile sees a
	// suffix that is not a prefix of what was persisted.
	appendLive := func(m agent.Message) {
		mu.Lock()
		live = append(live, m)
		cp := append([]agent.Message(nil), live...)
		mu.Unlock()
		if err := h.saveSessionAsync(sessionID, "", cp, nil); err != nil {
			log.Printf("serve: live persist for %s: %v", sessionID, err)
		}
	}
	as.agent.OnMessage = func(m agent.Message) {
		if prev != nil {
			prev(m)
		}
		appendLive(m)
		if as.countMessageLive(m) {
			h.publishTurnStatusSnapshot(sessionID)
		}
	}
	as.liveAppend = appendLive
	// liveReset restarts the live view from a transcript that was rewritten and
	// persisted synchronously (between-step compaction). Without it the next
	// appendLive would save the pre-compaction rows plus the new ones.
	as.liveReset = func(msgs []agent.Message) {
		mu.Lock()
		live = append([]agent.Message(nil), msgs...)
		mu.Unlock()
	}
}

// loadSession is the read-side counterpart to saveSession: it resolves the
// session's owning project from the registry before loading, so a
// multi-project session is found even when it is not the process's own
// project. Falls back to the process default only when the registry entry is
// unknown.
func (h *Handler) loadSession(sessionID string) (*session.Session, error) {
	if e := h.sessions.Lookup(sessionID); e != nil && e.ProjectRoot != "" {
		return session.LoadForDir(e.ProjectRoot, sessionID)
	}
	return session.Load(sessionID)
}

// cronToolService picks the value handed to the tool registry as the cron engine.
//
// A per-project resolver wins, so the LLM `cron` tool manages the session's own
// project's jobs. The single `scheduler` service is the fallback for a host that
// never installed a per-project scope (and for tests that set that field
// directly), which preserves the pre-existing single-project behaviour rather
// than stripping the tool from those hosts.
//
// This is a fallback for a MISSING resolver, not for one that FAILS: a per-call
// failure is surfaced to the model by the tool, because quietly using another
// project's engine is the bug this whole path exists to fix.
func (h *Handler) cronToolService(projectRoot string) any {
	if h.cronServices != nil {
		return &tool.ProjectCronService{Root: projectRoot, Resolve: h.cronServices}
	}
	if h.scheduler != nil {
		return h.scheduler
	}
	return nil
}
