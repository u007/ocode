package agent

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync/atomic"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/tool"
)

// btwAgentCounter namespaces each side-query agent's process IDs in the shared
// supervisor so a /btw loop's bash processes cannot collide with the main
// agent's or another side-query's identically-numbered processes.
var btwAgentCounter atomic.Uint64

// BtwExcludedTools lists tools the independent side-query loop (/btw) must not
// expose. It is used BOTH to filter the builtin slice (question, todo/plan
// tools) and as AskLoopOptions.ExcludedTools, which deletes NewAgent-registered
// tools (task family, wait, knowledge_lookup, advisor) from the child's final
// tool map — the slice filter alone cannot remove those, since NewAgent
// registers them unconditionally. The result stays non-interactive: any
// permission ASK is denied non-blockingly by AskLoopAsync.
//
// Exported so the web/desktop server (internal/server) runs the SAME
// side-query semantics as the TUI, with one source of truth for the list.
var BtwExcludedTools = []string{
	"question",
	"ui_render",
	"ui_ask",
	"task",
	"task_status",
	"agent_status",
	"task_cancel",
	"wait",
	"todo_write",
	"todo_update",
	"plan_enter",
	"plan_exit",
	"discover_more",
	"knowledge_lookup",
	"advisor",
	"viewer_control",
}

// FormatSideQueryActivity renders a compact activity line for a side-query
// loop message: "→ name args" for each assistant tool call (args trimmed,
// truncated to 60 chars with "..."). Returns "" when the message has nothing
// worth surfacing. Shared by the TUI popup and the web/desktop panel.
func FormatSideQueryActivity(m Message) string {
	if m.Role != "assistant" || len(m.ToolCalls) == 0 {
		return ""
	}
	var b strings.Builder
	for _, tc := range m.ToolCalls {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		args := strings.TrimSpace(tc.Function.Arguments)
		if len(args) > 60 {
			args = args[:57] + "..."
		}
		b.WriteString("→ " + tc.Function.Name + " " + args)
	}
	return b.String()
}

// AskLoopOptions configures the independent side-query agent loop behind
// AskLoopAsync (the /btw popup).
type AskLoopOptions struct {
	// Tools exposed to the side-query agent. When nil, the side-query agent
	// gets the receiver's current tool set (a.GetTools).
	Tools []tool.Tool
	// ExcludedTools lists tool names to REMOVE from the side-query agent's
	// final tool map after construction. NewAgent unconditionally registers
	// the dispatch family (task, task_status, agent_status, task_cancel,
	// wait) plus advisor/knowledge_lookup regardless of the Tools slice, so a
	// caller that wants a lean side query must name them here. Applied after
	// NewAgent, so the model never sees them and cannot dispatch sub-agents
	// or mutate session-owned state from inside the popup loop.
	ExcludedTools []string
	// AllowedTools, when non-nil, is an allowlist enforced on the FINAL tool
	// map: every tool not named here is removed after NewAgent, including the
	// ones NewAgent always registers. A peer's side query uses it so its tool
	// set cannot grow past read-only, whatever the permission mode.
	AllowedTools []string
	// MaxSteps caps the agentic loop. 0 = default cap (8).
	MaxSteps int
	// Client, when set, is used directly as the side-query client (test seam
	// / advanced callers). When nil, a FRESH client is built from the main
	// agent's model id — the side query never shares the main agent's client,
	// so its OnDelta/OnUsage can never race the main turn's installed
	// callbacks. A nil result from the fresh-client build is surfaced as a
	// startup error, never a deferred connection failure.
	Client LLMClient
	// OnMessage, if set, is invoked for each assistant/tool message produced
	// during the loop (live tool activity for the popup). Runs on the loop
	// goroutine — keep it fast and non-blocking.
	OnMessage func(Message)
	// OnDelta, if set, streams text tokens (kind "text"/"reasoning") from the
	// side-query's own client. Safe to set because the child owns a fresh
	// client — its deltas can never leak into the main transcript.
	OnDelta func(kind, text string)
}

// AskLoopAsync runs an INDEPENDENT agent loop (a full Step with tool calls) on
// a dedicated child agent with its OWN fresh client, so the side query can
// never race the main agent's OnDelta/OnUsage on a shared client. The child:
//
//   - shares the parent's snapshot store and changes registry, so side-query
//     file edits and bash mutations land in the Changes tab and stay undoable
//   - shares the parent's PermissionManager, but PermissionAsk decisions are
//     denied non-blockingly (the popup cannot show dialogs, and a sentinel
//     would end the loop early with a half answer)
//   - inherits redaction (registry, enabled state, tier-1 net hook re-applied
//     onto its own client, tier-2 scanner)
//   - runs with discovery skipped and a step cap
//
// The final concatenated assistant content is delivered via onResult; the
// returned cancel func stops the loop and kills only the child's own
// processes (never the shared supervisor's).
func (a *Agent) AskLoopAsync(messages []Message, opts AskLoopOptions, onResult func(content string, err error)) (cancel func()) {
	if onResult == nil {
		return func() {}
	}
	if a == nil {
		onResult("", errors.New("no agent available"))
		return func() {}
	}

	child, err := a.newSideQueryAgent(opts)
	if err != nil {
		a.emitDebug("SIDEQUERY", "AskLoopAsync: "+err.Error())
		onResult("", err)
		return func() {}
	}

	cancel = func() {
		child.Cancel()
		// Kill only the child's own processes — never KillAll(), which would
		// terminate every process on the shared supervisor.
		for _, p := range child.procs.Snapshot() {
			_, _ = child.procs.Kill(p.ID)
		}
	}

	crashguard.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				stack := string(debug.Stack())
				a.emitDebug("SIDEQUERY", fmt.Sprintf("side-query loop panic: %v\n%s", r, stack))
				onResult("", fmt.Errorf("side-query loop panic: %v", r))
			}
		}()
		// Stop the maintenance workers (memory/doc) started by NewAgent; the
		// SHARED snapshot store is deliberately NOT reset (never Shutdown()).
		defer child.shutdownTransient()

		resp, err := child.Step(messages)
		if err != nil {
			onResult("", err)
			return
		}
		// Record usage through the MAIN agent so side-query spend lands in the
		// same usage ledger as everything else.
		a.RecordSideUsageFromMessages(resp)
		var b strings.Builder
		for _, m := range resp {
			if m.Role == "assistant" && m.Content != "" {
				b.WriteString(m.Content)
			}
		}
		onResult(b.String(), nil)
	})
	return cancel
}

// newSideQueryAgent builds the dedicated child agent behind AskLoopAsync: a
// fresh client (never the main agent's — OnDelta/OnUsage isolation), the
// caller's tool set minus ExcludedTools (enforced on the FINAL map, since
// NewAgent unconditionally registers the dispatch family), shared
// snapshot/changes/permission state, redaction inheritance, and a namespaced
// supervisor. Split out of AskLoopAsync so tests can inspect the child's tool
// map directly. The returned child must be shut down with shutdownTransient
// (never Shutdown — the snapshot store is shared).
func (a *Agent) newSideQueryAgent(opts AskLoopOptions) (*Agent, error) {
	if a == nil {
		return nil, errors.New("no agent available")
	}

	// The child gets its OWN client. Derive the full model id from the main
	// agent's current client (provider + "/" + model round-trips through
	// NewClient; local-model ports and redaction are re-resolved/applied
	// below). Explicit opts.Client bypasses the build (test seam).
	client := opts.Client
	if client == nil {
		modelID := ""
		if a.client != nil {
			p := a.client.GetProvider()
			m := a.client.GetModel()
			if p != "" && m != "" {
				modelID = p + "/" + m
			} else if m != "" {
				modelID = m
			}
		}
		if modelID == "" && a.config != nil {
			modelID = a.config.Model
		}
		if modelID != "" && a.config != nil {
			client = a.newClient(a.config, modelID)
		}
		if client == nil {
			return nil, fmt.Errorf("could not build a side-query client for %q", modelID)
		}
	}

	tools := opts.Tools
	if tools == nil {
		tools = a.GetTools()
	}
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 8
	}

	child := NewAgent(client, tools, a.config, a.lspMgr)
	child.SetExtraAllowedPaths(a.ExtraAllowedPaths())
	child.toolBatchDelay = 0
	// An ask side-query is a helper: its answer is injected back into the
	// parent's context, not shown to the user. A raw suggestions block would
	// end up in the parent's prompt, and the user-facing recap, plan and
	// communication-style fragments do not apply. MarkHelperAgent turns all
	// four off.
	child.MarkHelperAgent()
	child.SetMaxSteps(maxSteps)
	child.skipDiscovery = true
	// Side-query agents belong to the same logical session. Share the root
	// advisor guard so a /btw query cannot run an advisor concurrently with the
	// main agent or a task child.
	child.SetParentAdvisorInFlight(a.advisorGuard())
	// The side query belongs to this chat, so it consults the advisor with this
	// chat's own model and triggers, not the process-wide seed.
	child.SetParentAdvisorConfig(&a.advisorConfig)
	// Enforce the caller's exclusion list on the FINAL tool map: NewAgent
	// unconditionally registers wait/task/task_status/agent_status/task_cancel
	// (+ advisor/knowledge_lookup) regardless of the Tools slice, so a side
	// query that must not dispatch sub-agents or block on session state has to
	// delete them here — the slice filter alone is not enough.
	for _, name := range opts.ExcludedTools {
		delete(child.tools, name)
	}
	if opts.AllowedTools != nil {
		allowed := make(map[string]bool, len(opts.AllowedTools))
		for _, n := range opts.AllowedTools {
			allowed[n] = true
		}
		for name := range child.tools {
			if !allowed[name] {
				delete(child.tools, name)
			}
		}
	}
	// Match the main agent's project root so the environment prompt and
	// path-scoped permission checks agree with the active /cd target. Direct
	// field assignment (not SetWorkDir) so the SHARED snapshot store's base
	// dir is not re-pointed.
	if wd := a.WorkDir(); wd != "" {
		child.workDir = wd
	}
	// Match the parent's project host too, so a remote project's side query
	// renders the same "this project lives on <host>" note rather than
	// presenting the local machine's paths as the project's.
	child.projectHost = a.ProjectHost()
	// The parent's chat folder is passed on before the client is re-bound below,
	// so the child's bash and relative paths (and its claude-code CLI cwd) match
	// the chat. Its permission manager is the parent's shared one (set below),
	// which already carries the same value.
	if acd := a.rawActiveCwd(); acd != "" {
		child.SetActiveCwd(acd)
	}
	// NewAgent bound the claude-code hooks before workDir and projectHost were
	// set, so re-bind to give the child's client the project root (its CLI cwd
	// and session lookup), then mark it as a side query.
	if gc, ok := child.clientSnapshot().(*GenericClient); ok {
		child.bindClaudeCodeClientHooks(gc)
		gc.claudeSideQuery = true
	}
	if a.sessionID != "" {
		child.SetSessionID(a.sessionID)
	} else if sessionID := a.OpenCodeSessionID(); sessionID != "" {
		child.SetOpenCodeSessionID(sessionID)
	}
	// Share session-scoped state so side-query mutations are tracked and
	// undoable in the Changes tab (same contract as subagents).
	child.shareChangeTrackingFrom(a)
	// Share permissions; ASK decisions resolve to a non-blocking deny so the
	// popup loop never waits on a dialog it cannot show. Auto-permission (LLM
	// judge) still runs first when enabled.
	if a.permissions != nil {
		child.permissions = a.permissions
	}
	child.OnPermissionAsk = func(req PermissionRequest) PermissionResponse {
		return PermissionResponse{Level: PermissionDeny}
	}
	// Redaction inheritance: registry, enabled state, tier-1 net hook and the
	// opt-in PII groups (both re-applied onto the child's OWN client), tier-2
	// scanner.
	child.redactionRegistry = a.redactionRegistry
	child.redactionEnabled = a.redactionEnabled
	child.redactionScanner = a.redactionScanner
	if a.redactionHook != nil {
		child.SetRedactionHook(a.redactionHook)
	}
	child.SetRedactionPIICategories(a.redactionPII)
	// Track child bash processes under the shared supervisor so they are
	// cleaned up on session teardown, namespaced so IDs cannot collide.
	if sup := a.Supervisor(); sup != nil {
		child.SetSupervisor(sup)
		child.SetSupervisorIDPrefix(fmt.Sprintf("btw-%d-", btwAgentCounter.Add(1)))
	}
	child.OnMessage = opts.OnMessage
	child.OnDelta = opts.OnDelta
	return child, nil
}

// PeerAskToolNames are the only tools a peer's side question may use: read
// and search, no shell and no writes. A peer is another agent, so its question
// must never change the session's files or state, whatever the permission mode.
// lsp is left out: its restart operation would disrupt the session's servers.
var PeerAskToolNames = []string{"read", "glob", "grep", "rgrep", "list"}

// AskPeer answers a peer's side question synchronously: an AskLoopAsync side
// query restricted to PeerAskToolNames. messages is the transcript snapshot
// with the question appended. ctx cancels the loop.
func (a *Agent) AskPeer(ctx context.Context, messages []Message) (string, error) {
	allowed := make(map[string]bool, len(PeerAskToolNames))
	for _, n := range PeerAskToolNames {
		allowed[n] = true
	}
	var tools []tool.Tool
	for _, t := range a.GetTools() {
		if allowed[t.Name()] {
			tools = append(tools, t)
		}
	}
	type result struct {
		content string
		err     error
	}
	done := make(chan result, 1)
	cancel := a.AskLoopAsync(messages, AskLoopOptions{
		Tools:        tools,
		AllowedTools: PeerAskToolNames,
	}, func(content string, err error) { done <- result{content, err} })
	select {
	case r := <-done:
		return r.content, r.err
	case <-ctx.Done():
		cancel()
		return "", ctx.Err()
	}
}
