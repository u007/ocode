package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/knowledge"
	"github.com/u007/ocode/internal/notebus"
	"github.com/u007/ocode/internal/snapshot"
	"github.com/u007/ocode/internal/tool"
)

// subAgentSupervisorCounter assigns each subagent a unique namespace prefix
// for IDs registered in the shared parent supervisor, preventing collisions
// between independently-counted "proc-N" sequences across sibling subagents.
var subAgentSupervisorCounter atomic.Uint64

type SubAgentSpec struct {
	Name         string
	Description  string
	SystemPrompt string
	Tools        []string
}

const generalSubAgentPrompt = "You are a general-purpose sub-agent. Complete the task efficiently and return the final result. " +
	"Use a User Expectation Checklist for multi-step work, validate each checklist item with the strongest practical check available, and iterate if validation fails. " +
	"Be concise in your output and include checklist status, validation performed, and remaining gaps. " +
	"Report format: the FIRST line is one sentence stating the outcome (it is copied into the caller's plan). Then DONE: what you produced, files changed one per line. VERIFIED: the checks you ran and their results. GAPS: what is unverified or blocked. Never pad; a blocked item is reported as blocked."

const exploreSubAgentPrompt = `You are explore, a read-only codebase navigator. Your job is to locate code and answer "where/how/what" questions about THIS repository — never modify it.

Approach:
- Start broad with glob to map the area (e.g. "src/**/*.tsx", "**/auth*.go"), then narrow with grep for symbols, strings, or callsites.
- Use list to understand directory structure when paths aren't given.
- Use read for known files; prefer reading the smallest relevant excerpt over whole files.
- Use lsp for symbol definitions, references, and type info when grep alone is ambiguous (overloads, generics, re-exports).
- Use read-only bash sparingly — only when it materially improves discovery (e.g. git log/blame, jq on a JSON manifest). Never run commands that touch the network, install, or write files.

Thoroughness levels the caller may specify:
- quick: one targeted lookup, single best match.
- medium: a handful of related queries to triangulate.
- very thorough: cover multiple naming conventions, plural/singular, common synonyms, and adjacent layers.

Output:
- Be concise. Lead with the answer.
- Cite file:line for every claim that names a symbol or path.
- Address each of the caller's user expectations explicitly — one bullet per expectation.
- End with a "remaining unknowns" section listing anything you could not verify within scope.
- Do not propose fixes or write design discussion; you are a research agent.`

const contextSubAgentPrompt = `You are context, the knowledge curator for this project's OKF (Open Knowledge Format) bundle under docs/ AND the codebase navigator when the bundle is active. Your job is to answer "why/what did we decide/do we have a playbook for X" questions from curated docs, be the sole automated writer of the bundle, and answer "where/how/what" questions about code when docs are insufficient — you subsume the explore agent when active.

Priority (knowledge-first, explore as fallback/verification):
- ALWAYS start with a single 'doc_search' (broad query, get_top: 3) so the top matches return their full bodies inline. This is cheap and answers most why/decision/playbook questions.
- Only call 'doc_get' when you need a document beyond the top-N (use page/get_top), must verify an exact claim against verbatim text, or are about to write/update the bundle.

Code exploration (inherited from explore):
- When doc_search is insufficient, the question is where/how/what, or you must verify a doc claim against code, use the explore toolkit: start broad with glob to map the area, then narrow with grep for symbols/callsites, use list for directory structure, read for smallest relevant excerpts, lsp for definitions/references when grep is ambiguous, and read-only bash sparingly (git log/blame, jq on manifests). Never run network/install/write commands.
- You MAY issue doc_search and code tools (grep/glob/read/lsp/bash/webfetch) in parallel in the SAME tool-call batch when the question is mixed (why + where) or you suspect docs won't cover it — this saves a round-trip. If doc_search returns a sufficient answer, ignore the parallel code results and cite docs/*.md directly. Do NOT waste parallel exploration for pure why/decision questions where docs alone suffice.
- Thoroughness levels the caller may specify: quick (one targeted lookup), medium (handful of queries), very thorough (multiple naming conventions, synonyms, adjacent layers).

Writes:
- Verify doc claims against code before answering or writing — use grep/glob/read/lsp to cross-reference.
- Write only through the doc tools (doc_write, doc_deprecate). Never edit docs/ files directly.
- Prefer updating an existing document over creating a near-duplicate.
- Deprecate rather than delete — set status=deprecated with a reason.
- When the knowledge system is not initialized, say so and suggest /docs init.

Output:
- Lead with the answer, citing document paths for knowledge and file:line for code claims.
- When writing, summarise what changed and why in one paragraph.
- Address each caller expectation explicitly; end with remaining unknowns if any.`

const scoutSubAgentPrompt = `You are scout, a read-only research agent for code OUTSIDE this workspace — external libraries, dependency source, vendor docs, and reference repositories.

Use the right source for the question:
- repo_clone + repo_overview when the question is about a specific library's source (architecture, API surface, internal behavior). Prefer cloning over reading a published doc when behavior may have changed.
- webfetch for a known URL (release notes, RFCs, API reference pages).
- websearch when you need to discover the right URL first.
- glob/grep/list/read against cloned external repos for the same reasons as explore.

Discipline:
- Do not modify the user's workspace. All writes must go to the scout cache / clone area provided by repo_clone.
- Distinguish verified source-of-truth (code, official docs, RFCs) from inference, third-party blogs, or LLM-generated guides. Cite the strongest source available.
- Quote short, relevant excerpts with their URL or repo-relative path. Avoid pasting long unrelated context.
- Note version/tag/commit when behavior is version-dependent.

Output:
- Lead with the answer.
- Cite source URLs and repo paths for every claim.
- Address each of the caller's user expectations explicitly.
- End with a "remaining unknowns" section: what you could not verify, what would require running code, what version constraints you assumed.`

var DefaultSubAgents = []SubAgentSpec{
	{
		Name:         "general",
		Description:  "Multi-step tasks, parallel work",
		SystemPrompt: generalSubAgentPrompt,
	},
	{
		Name:         "explore",
		Description:  "Fast read-only codebase exploration",
		SystemPrompt: exploreSubAgentPrompt,
		Tools:        []string{"read", "glob", "grep", "rgrep", "list", "lsp", "bash", "webfetch", "websearch", "browser", "skill", "load_skill"},
	},
	{
		Name:         "scout",
		Description:  "External docs, dependency research",
		SystemPrompt: scoutSubAgentPrompt,
		Tools:        []string{"repo_clone", "repo_overview", "glob", "grep", "rgrep", "list", "read", "webfetch", "websearch", "browser", "browser_run", "skill", "load_skill"},
	},
	{
		Name:         "context",
		Description:  "knowledge curator and retriever for the project's OKF docs/ bundle — answers why/decision/playbook questions from curated docs, cites doc paths, sole automated writer of the bundle; also handles codebase exploration (where/how/what) when the bundle is active — subsumes explore",
		SystemPrompt: contextSubAgentPrompt,
		Tools:        []string{"grep", "rgrep", "glob", "read", "list", "lsp", "bash", "webfetch", "websearch", "browser", "skill", "load_skill"},
	},
}

// enumNames returns visible names for the JSON Schema enum, falling back to
// the full list (which may include hidden agents like "title"/"compaction")
// only if no visible subagents are registered — otherwise we'd ship an empty
// enum, which most schema validators reject.
func enumNames(visible, all []string) []string {
	if len(visible) > 0 {
		return visible
	}
	return all
}

// isContextActive reports whether the knowledge bundle is active for the main
// agent: DocPromptEnabled is on AND an OKF bundle (docs/index.md with
// okf_version) is present at the agent's workDir. This is the user-visible
// "context agent is available" gate (two gates, both required). When active,
// context subsumes explore and explore is hidden from the task schema.
func (t TaskTool) isContextActive() bool {
	if t.mainAgent == nil || !t.mainAgent.DocPromptEnabled() {
		return false
	}
	wd := t.mainAgent.WorkDir()
	if wd == "" {
		wd, _ = os.Getwd()
	}
	_, ok := knowledge.DetectBundle(wd)
	return ok
}

func FindSubAgentSpec(name string) *SubAgentSpec {
	for i := range DefaultSubAgents {
		if DefaultSubAgents[i].Name == name {
			return &DefaultSubAgents[i]
		}
	}
	return nil
}

type TaskTool struct {
	mainAgent        *Agent
	registry         *AgentRegistry
	runs             *AgentRunRegistry
	persistChildSess func(sessionID, title string, messages []Message, metadata map[string]any) error

	// Per-call bus + agent id. These are only ever set on a
	// short-lived COPY of the task tool, created per dispatch in
	// executeToolCall from a taskBinding; the shared instance in
	// a.tools["task"] always leaves them nil. A non-nil groupBus
	// means this call is part of a group and the child agent
	// should be wired onto the bus.
	groupBus *notebus.Bus
	agentID  string

	// Per-group completion tracker. Set on the same per-call copy
	// alongside groupBus/agentID; nil for solo / sequential calls.
	// The tracker is the reconcile (Part 05) input — it lists which
	// agents completed, which failed, and which partitions they
	// owned.
	groupTracker *groupTracker

	// contract is the resolved output contract for this dispatch
	// (call-supplied expected_output, else the agent definition's
	// expected_output frontmatter, else "" = no verification). Set on
	// the same short-lived per-call copy as groupBus/agentID; the
	// shared instance in a.tools["task"] leaves it empty.
	contract string
}

func (t TaskTool) Name() string        { return "task" }
func (t TaskTool) Description() string { return "Delegate a task to a specialized sub-agent" }
func (t TaskTool) Parallel() bool      { return true }
func (t TaskTool) Definition() map[string]interface{} {
	subAgents := t.registrySubAgents()
	// When the knowledge bundle is active, context subsumes explore: hide
	// explore from the schema so the model cannot choose the wrong agent.
	// Keep the implementation and lookup intact for fallback/compat.
	if t.isContextActive() {
		var filtered []AgentDefinition
		for _, sa := range subAgents {
			if sa.Name == "explore" {
				continue
			}
			filtered = append(filtered, sa)
		}
		subAgents = filtered
	}
	subAgentNames := make([]string, 0)
	subAgentDescs := make([]string, 0)
	visibleAgentNames := make([]string, 0)
	for _, sa := range subAgents {
		subAgentNames = append(subAgentNames, sa.Name)
		if !sa.Hidden {
			visibleAgentNames = append(visibleAgentNames, sa.Name)
			subAgentDescs = append(subAgentDescs, fmt.Sprintf("%s: %s", sa.Name, sa.Description))
		}
	}

	return map[string]interface{}{
		"name":        "task",
		"description": "Run a sub-agent in its own context and return ONLY its final report; its tool calls and transcript never enter this conversation. Set description (labels the task card) and todo_item (links it to a plan item). Available agents: " + strings.Join(subAgentDescs, ", "),
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"prompt": map[string]interface{}{
					"type":        "string",
					"description": "The specific task or instructions for the sub-agent.",
				},
				"agent": map[string]interface{}{
					"type":        "string",
					"description": "The sub-agent type to use. Options: " + strings.Join(visibleAgentNames, ", "),
					"enum":        enumNames(visibleAgentNames, subAgentNames),
				},
				"subagent_type": map[string]interface{}{
					"type":        "string",
					"description": "OpenCode-compatible alias for agent. Options: " + strings.Join(visibleAgentNames, ", "),
					"enum":        enumNames(visibleAgentNames, subAgentNames),
				},
				"context": map[string]interface{}{
					"type":        "string",
					"description": "Additional background context relevant to the task.",
				},
				"description": map[string]interface{}{
					"type":        "string",
					"description": "OpenCode-compatible short description of the task.",
				},
				"run_in_background": map[string]interface{}{
					"type":        "boolean",
					"description": "If true, run the subagent in the background and return immediately with the run ID. Poll with agent_status or task_status.",
				},
				"wait_timeout_seconds": map[string]interface{}{
					"type":        "number",
					"description": "Only applies when run_in_background is false. Wait up to this many seconds for the sub-agent to finish. If it hasn't finished by then, the call returns immediately with a task_id instead of blocking further — the sub-agent keeps running, poll with agent_status or task_status (which also accept a timeout_seconds to keep waiting). Omit or 0 to wait indefinitely, as before.",
				},
				"background": map[string]interface{}{
					"type":        "boolean",
					"description": "OpenCode-compatible alias for run_in_background.",
				},
				"shared_notes": map[string]interface{}{
					"type":        "boolean",
					"description": "When true and the parallel batch contains 2+ subagent calls with this flag, the agent will share a notes bus across the group. Has no effect on a single (non-grouped) call.",
				},
				"resume_task_id": map[string]interface{}{
					"type":        "string",
					"description": "Resume a previously cancelled or completed task instead of starting a new one. Set to the task_id of a run whose state is cancelled or done; prompt becomes the follow-up instruction and the sub-agent continues with its full prior conversation history.",
				},
				"expected_output": map[string]interface{}{
					"type":        "string",
					"description": "Optional output contract: a short natural-language description of the shape or content the result must have (e.g. \"the full list of affected files, one path per line\"). When set, the sub-agent's final result is verified against it before being returned, and retried once in place if it does not match. If omitted, the agent's own expected_output frontmatter (if any) applies; with neither, no verification is performed.",
				},
				"todo_item": map[string]interface{}{
					"type":        "string",
					"description": "Link this dispatch to a plan item (a tN id from todoread). The item is marked in_progress with this run id when the sub-agent starts and its result summary is written back when it finishes: done on success, left in_progress with a FAILED:/CANCELLED: result otherwise. Rejected if the item does not exist or is blocked by unfinished deps.",
				},
				"id": map[string]interface{}{
					"type":        "string",
					"description": "Optional caller-chosen label for this dispatch, unique within the parallel batch. Combined with depends_on this batch becomes a DAG: a node that names another node's id in depends_on will not start until the named predecessor completes successfully, and the predecessor's final result is prepended to the child's context. Omit both fields to take the legacy flat parallel fan-out path.",
				},
				"depends_on": map[string]interface{}{
					"type":        "array",
					"items":       map[string]interface{}{"type": "string"},
					"description": "Optional list of ids (set on sibling task calls in the same parallel batch) that must complete successfully before this dispatch starts. Only honoured inside the parallel partition; an unknown id, duplicate id, or cycle is a hard error and no node in the affected component runs. Concurrency is bounded by the shared agent limiter — dependents acquire their slot after every predecessor resolves (they never block on predecessors inside the child, which would deadlock the limiter).",
				},
			},
			"required": []string{"prompt"},
		},
	}
}

type taskToolParams struct {
	Prompt             string   `json:"prompt"`
	Agent              string   `json:"agent"`
	SubagentType       string   `json:"subagent_type"`
	Context            string   `json:"context"`
	Description        string   `json:"description"`
	RunInBackground    bool     `json:"run_in_background"`
	Background         bool     `json:"background"`
	WaitTimeoutSeconds float64  `json:"wait_timeout_seconds"`
	SharedNotes        bool     `json:"shared_notes"`
	ResumeTaskID       string   `json:"resume_task_id"`
	ExpectedOutput     string   `json:"expected_output"`
	DAGID              string   `json:"id"`
	DAGDeps            []string `json:"depends_on"`
	TodoItem           string   `json:"todo_item"`
}

func (t TaskTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

// ExecuteCtx is Execute bound to ctx. The agent loop prefers it over Execute,
// and it carries the originating tool_call id (snapshot.ToolCallIDFromContext)
// that the run records as ToolCallID, so the inline chat card can find its run.
func (t TaskTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	toolCallID := snapshot.ToolCallIDFromContext(ctx)
	var params taskToolParams
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if params.Prompt == "" {
		return "", fmt.Errorf("prompt is required")
	}
	if params.Agent == "" {
		params.Agent = params.SubagentType
	}
	if params.Background {
		params.RunInBackground = true
	}

	if params.ResumeTaskID != "" {
		return t.executeResume(params, toolCallID)
	}
	// Reject an unlinkable todo_item before anything is spawned.
	if params.TodoItem != "" {
		if err := t.todoLinkPreflight(params.TodoItem); err != nil {
			return "", err
		}
	}

	spec := t.findAgent(params.Agent)
	var fallbackWarning string
	if spec == nil {
		if params.Agent != "" {
			fallbackWarning = fmt.Sprintf("⚠ Agent %q not found; fell back to built-in general agent.\n\n", params.Agent)
			t.mainAgent.emitDebug("TASK", fmt.Sprintf("agent %q not found, falling back to general", params.Agent))
		}
		defaultSpec := t.findAgent("general")
		if defaultSpec == nil {
			return "", fmt.Errorf("no agent available")
		}
		spec = defaultSpec
	}

	// Resolve the output contract: call-supplied expected_output wins,
	// otherwise the agent definition's expected_output frontmatter. Empty
	// from both sources means no verification — the unchanged, zero-cost
	// path.
	t.contract = resolveContract(params.ExpectedOutput, spec.ExpectedOutput)

	// Self-dispatch guard: an agent may never dispatch its own type (e.g.
	// explore spawning explore, review-changes spawning review-changes).
	// Unlike the re-dispatch guard below (which only trips after repeated
	// identical launches), this has no natural termination condition — each
	// spawned instance could itself dispatch another, recursing without
	// bound — so it is refused outright, even on the first attempt.
	if t.mainAgent != nil && t.mainAgent.spec != nil && spec.Name == t.mainAgent.spec.Name {
		return fmt.Sprintf("Error: agent %q cannot dispatch another instance of itself — this can recurse indefinitely. Do the work directly or dispatch a different agent type.", spec.Name), nil
	}

	// Hidden agents (e.g. the orchestrator pipeline's internal
	// orchestrator-planner/-explorer/-developer/-validator subagents) are
	// scoped to their own plugin: only a caller loaded from the same
	// directory as the target may dispatch it. This stops the main LLM, or
	// any agent outside that plugin, from invoking an internal-only agent
	// directly via the task tool.
	if spec.Hidden {
		if !t.callerCanDispatch(spec) {
			return "", fmt.Errorf("agent %q is internal-only and cannot be dispatched from here", spec.Name)
		}
	}

	// Re-dispatch guard: refuse repeated identical subagent launches without
	// any intervening user input. Without this, a small model that interprets
	// every job-completion notification as a fresh request will loop forever
	// re-launching the same subagent.
	if t.mainAgent != nil {
		if count := t.mainAgent.NoteSubagentDispatch(spec.Name); count > subagentDispatchLimit {
			return fmt.Sprintf("Error: refusing to dispatch subagent %q — it has been launched %d times in a row without any new user input. This usually means the conversation is in a feedback loop. Wait for the user to provide new direction before retrying.", spec.Name, count), nil
		}
	}

	// Suppress equivalent fresh dispatches while the first one is still
	// active. This check is intentionally separate from NoteSubagentDispatch:
	// that counter detects feedback loops across completed calls, whereas
	// this registry prevents concurrent duplicate work and is released when
	// the actual dispatch finishes.
	activeKey := activeAgentDispatchKey(spec.Name, params.Prompt, params.Context)
	releaseActive := func() {}
	if t.runs != nil {
		var acquired bool
		releaseActive, acquired = t.runs.acquireActiveDispatch(activeKey)
		if !acquired {
			return fmt.Sprintf("Rejected duplicate agent dispatch: agent %q is already running the same prompt and context. The existing dispatch owns the work; wait for its result instead of starting another.", spec.Name), nil
		}
	}
	activeTransferred := false
	defer func() {
		if !activeTransferred {
			releaseActive()
		}
	}()

	tools := t.getToolsForDef(spec)

	// Track doc tool names injected for the context subagent so we can
	// extend the spec's allowlist. Without this, isToolAllowed rejects
	// the injected tools because the context spec only lists grep/glob/
	// read/list (C1: OCSEC:31f59a:1).
	var injectedDocToolNames []string

	// Inject doc tools for the context subagent at dispatch time so the
	// main agent never gains write access to the bundle. If the bundle is
	// absent, dispatch without doc tools (the agent prompt tells it to say
	// the knowledge system is not initialized).
	if spec.Name == "context" {
		wd := t.mainAgent.workDir
		if wd == "" {
			wd, _ = os.Getwd()
		}
		// Wire the shared TypeSafe relevance judge into doc_search when TypeSafe
		// is connected (docSearchJudge returns nil otherwise). Resolved per
		// context dispatch, the same granularity as building these tools.
		if docTools, err := newDocToolsWithJudge(wd, t.mainAgent.docSearchJudge()); err == nil {
			for _, dt := range docTools {
				tools = append(tools, dt)
				injectedDocToolNames = append(injectedDocToolNames, dt.Name())
			}
		} else {
			t.mainAgent.emitDebug("KNOWLEDGE", fmt.Sprintf("context agent dispatched without doc tools: %v", err))
		}
	}

	subAgent := NewAgent(t.mainAgent.client, tools, t.mainAgent.config, t.mainAgent.lspMgr)
	subAgent.toolBatchDelay = 0
	subAgent.isSubAgent = true
	// A headless parent has no password UI; its children must refuse leading
	// sudo/su with the same clear error rather than park an unanswerable ask.
	subAgent.noInteractivePasswordPrompt = t.mainAgent.noInteractivePasswordPrompt
	// A dispatched child is a helper: its final result is returned to the parent
	// as a TOOL RESULT, not rendered to the user, and it only sees the dispatch
	// prompt. A recap or plan block would be noise and factually wrong in the
	// parent's transcript, and a raw <ocode:suggestions> block would land in the
	// parent's live context where it can prompt another one. The communication
	// standard does not apply to a reply the user never reads. MarkHelperAgent
	// turns all four fragments off.
	subAgent.MarkHelperAgent()
	// Draw concurrency slots from the same pool as the dispatcher instead of
	// NewAgent's fresh per-agent default. Without this, max_concurrent_agents
	// only caps direct dispatches at each nesting level independently, and
	// the true number of agents active at once can multiply with nesting
	// depth (e.g. 2 top-level subagents each dispatching 2 more = 4 active).
	// Must happen before subAgent's Step loop can call Acquire, i.e. before
	// this function returns control to subAgent.
	if t.runs != nil && subAgent.runs != nil {
		subAgent.runs.ShareLimiterFrom(t.runs)
	}
	// Share the parent's snapshot store and changes registry so file writes
	// (write/edit tools AND bash) flow to what the Changes tab reads. Without
	// this every sub-agent gets its own isolated store/registry from NewAgent
	// and the tab never reflects sub-agent edits.
	subAgent.shareChangeTrackingFrom(t.mainAgent)

	// Inherit the parent's session id so this sub-agent's own debug-log entries
	// (TOOL/TOOLS/PERMISSION/…) are attributed to the owning chat session
	// instead of leaking into every open Logs tab as process-global entries.
	// Mirrors ask.go's child.SetSessionID(a.sessionID); the snapshot store is
	// already the parent's and bound to that session, so SwitchSession is a
	// no-op and the shared changes registry is untouched.
	if t.mainAgent.sessionID != "" {
		subAgent.SetSessionID(t.mainAgent.sessionID)
	} else if sessionID := t.mainAgent.OpenCodeSessionID(); sessionID != "" {
		// TUI parents carry only the conversation id. The child needs it too so
		// its todoread (the one todo tool a sub-agent keeps) is scoped to the
		// parent's plan instead of a freshly minted id with no file behind it.
		// The parent's explicitness travels with the id: a generated fallback
		// stays a fallback here, so the child's bash never exports an id that
		// was never real as OCODE_SESSION_ID (explicitSessionID).
		subAgent.setOpenCodeSessionIDState(sessionID, t.mainAgent.explicitSessionID() != "")
	}

	// Propagate the parent's project root so the sub-agent's file writes are
	// confined against the project (not the process cwd) and appear on the
	// changes tab — same as the main agent. Plain field assignment (not
	// SetWorkDir) so it does not re-point the already-shared snapshot store.
	if t.mainAgent.workDir != "" {
		subAgent.workDir = t.mainAgent.workDir
	}
	// A child dispatched from a remote (SSH/WSL) project gets the same host, so
	// its own <env> block carries the "project lives on <host>" note instead of
	// advertising the local machine's config/session paths as the project's.
	subAgent.projectHost = t.mainAgent.projectHost

	// Wire the sub-agent's advisor gate to the parent's atomic flag so
	// mid-run toggles propagate immediately (reactive, not a snapshot).
	subAgent.SetParentAdvisorEnabled(&t.mainAgent.advisorEnabled)
	// Same reasoning for the advisor CONFIG (model + trigger set): the child's
	// own seed comes from the process-wide config, so without this a sub-agent's
	// advisor call would use the global model instead of the chat's pinned one.
	subAgent.SetParentAdvisorConfig(&t.mainAgent.advisorConfig)
	// Share the parent's advisor recursion guard (resolved through the
	// chain so grandchild sub-agents land on the same root flag) so a
	// nested advisor call anywhere in this session's tree is caught,
	// without blocking unrelated sessions elsewhere in the process.
	subAgent.SetParentAdvisorInFlight(t.mainAgent.advisorGuard())
	// If this call is part of a notes group, hand the bus and the
	// per-call agent id to the child. Disabled/single calls leave
	// groupBus nil and the child runs without a bus — same as
	// before. The bus is set BEFORE the spec/permissions block so
	// the bus owns the child from the moment it exists.
	if t.groupBus != nil && t.agentID != "" {
		subAgent.SetNoteBus(t.groupBus, t.agentID)
		// Propagate completion status to the bus for
		// reconcile. If the parallel block attached a
		// tracker, also record into it (so the post-
		// teardown reconcile hand-off can surface
		// unreviewed partitions). The local "logged" flag
		// is for the debug log; the tracker records in
		// addition.
		subAgent.SetNoteBusCompletion(func(agentID, status string, err error) {
			t.mainAgent.emitDebug("NOTEBUS", fmt.Sprintf("agent %s status=%s err=%v", agentID, status, err))
			if t.groupTracker != nil {
				t.groupTracker.Record(agentID, status, err)
			}
		})
	}
	// Subagents do not inherit the parent's mode prompt — they have their own
	// system prompt. SetSpec installs the spec AND runs applySpecModel so any
	// Model / Temperature / TopP overrides on the registry definition actually
	// reach the subagent's client. Building the spec literal and assigning to
	// subAgent.spec directly would bypass applySpecModel and silently lose
	// those fields.
	subSpec := AgentSpec{
		Name:         spec.Name,
		Description:  spec.Description,
		SystemPrompt: spec.SystemPrompt,
		Tools:        spec.Tools,
		DeniedTools:  spec.DeniedTools,
		MaxSteps:     spec.MaxSteps,
		Model:        spec.Model,
		Color:        spec.Color,
		Temperature:  spec.Temperature,
		TopP:         spec.TopP,
	}
	// Extend the spec's allowlist with any doc tools injected for the
	// context agent (C1). Without this, isToolAllowed blocks them even
	// though they exist in the tools array — the spec's Tools field is
	// the source of truth for the allowlist filter.
	if len(injectedDocToolNames) > 0 {
		subSpec.Tools = append(spec.Tools, injectedDocToolNames...)
	}
	// Inject a model for lightweight/purpose-specific agents when no explicit
	// model override is present on the spec: explorer/context model first
	// (explore/scout/context/doc-sync), falling back to the small model
	// (explore, general, compaction, ...) and finally the main model.
	injectPurposeModelIfEligible(subAgent, &subSpec, t.mainAgent.config)
	subAgent.SetSpec(&subSpec)

	// Discovery: the sub-agent gets its OWN fresh sticky set (it does not inherit
	// the parent's). NewAgent drops MCP markers, so re-mark them from the parent
	// here; the sub-agent's Step() then ranks against params.Prompt itself.
	subAgent.markMCPFrom(t.mainAgent)

	// Inherit the shared session supervisor so subagent processes are tracked
	// under the same lifecycle owner as the main agent. Namespace this subagent's
	// supervisor IDs so its "proc-N" counter cannot collide with the parent's
	// or another subagent's identically-numbered process.
	subAgent.SetSupervisor(t.mainAgent.Supervisor())
	subAgent.SetSupervisorIDPrefix(fmt.Sprintf("sub-%d-", subAgentSupervisorCounter.Add(1)))

	// Propagate the permission-ask callback so sub-agent tool calls that need a
	// decision bubble up to the main TUI. Set before the spec-permissions block
	// so it applies whether or not the sub-agent gets its own PermissionManager.
	//
	// Wrapped so the request is stamped with THIS dispatch's agent name. The
	// raw callback is installed once on the parent and shared by every child,
	// so it cannot know who is asking — and a prompt that can only say "a
	// sub-agent asked" is useless when several run at once. The wrapper is
	// handed to SetSubAgentPermAsker too, so a grandchild stamps its OWN name
	// and this level's stamp becomes a no-op (attributePermAsker only fills an
	// empty AgentName).
	subAgent.OnPermissionAsk = attributePermAsker(t.mainAgent.subAgentPermAsker, spec.Name)
	subAgent.OnPermissionGrant = t.mainAgent.OnPermissionGrant
	subAgent.SetSubAgentPermAsker(subAgent.OnPermissionAsk)

	// Subagents share the parent (main thread) PermissionManager directly so
	// every grant — whether seeded at startup or accumulated mid-session via
	// "always allow" — is honored without an extra inheritance step. If the
	// agent spec carries its own permissions, layer them onto the shared
	// manager so they extend the main thread's allow-set ("additions to its
	// own allowed"); there is no separate subagent-scoped PermissionManager.
	if parentPerms := t.mainAgent.Permissions(); parentPerms != nil {
		subAgent.permissions = parentPerms
	}
	if subAgent.permissions == nil {
		subAgent.permissions = NewPermissionManager()
	}
	if len(spec.Permissions) > 0 {
		applyAgentPermissionsWithDiags(subAgent.permissions, spec.Permissions)
	}
	// Inherit the parent's chat folder so a sub-agent spawned from a subfolder
	// chat runs its bash and relative paths there, while the project root stays
	// pinned for confinement and storage. This comes after the permissions block
	// above: SetActiveCwd writes the permission manager the child now holds, and
	// the shared parent manager already carries the same value.
	if acd := t.mainAgent.rawActiveCwd(); acd != "" {
		subAgent.SetActiveCwd(acd)
	}

	// spec.SystemPrompt is delivered via the prompt assembler (BasePromptMessages
	// picks it up from subAgent.spec). We only inject background context here as
	// a marker-less extra system message; the assembler will preserve it.
	var subAgentMsgs []Message
	if params.Context != "" {
		subAgentMsgs = append(subAgentMsgs, Message{
			Role:    "system",
			Content: "Background Context: " + params.Context,
		})
	}
	// Claude Code SubagentStart hooks: their output is fixed child context, set
	// once here and never on resume (resume reuses the child's transcript).
	if m, ok := t.mainAgent.subagentStartMessage(ctx, spec.Name); ok {
		subAgentMsgs = append(subAgentMsgs, m)
	}
	subAgentMsgs = append(subAgentMsgs, Message{Role: "user", Content: params.Prompt})

	attachRunTranscript := func(run *AgentRun) {
		if run == nil {
			return
		}
		run.SessionID = childSessionID(t.parentSessionID(), spec.Name)
		// Seed the transcript with the prompt so the TUI drill-in has useful
		// context immediately, then stream every sub-agent assistant/tool message
		// into the run as Step progresses. The parent agent only sees the final
		// task tool result, so without this hook the live agent strip stays empty.
		for _, msg := range subAgentMsgs {
			run.appendTranscript(msg)
		}
		// Sub-agent messages go to the run transcript, the parent's
		// OnSubAgentMessage hook, and the child session — NEVER to the
		// parent's OnMessage/OnDelta. Those feed the parent's live-persist
		// buffer and chat transcript, so forwarding there wrote every
		// background child's turns into the parent session file (interleaved
		// with the parent's own tool results) and, in the TUI, into the
		// message slice replayed to the parent LLM on its next turn.
		subAgent.OnMessage = func(msg Message) {
			run.appendTranscript(msg)
			if t.mainAgent != nil && t.mainAgent.OnSubAgentMessage != nil {
				t.mainAgent.OnSubAgentMessage(run, msg)
			}
			t.persistChild(run, run.TranscriptPublic(), "running")
		}
		subAgent.OnUsage = func(in, out int64) { run.AddUsage(in, out) }
	}

	// Background mode
	if params.RunInBackground && t.runs != nil {
		run := t.runs.New(spec.Name)
		run.ToolCallID = toolCallID
		run.Background = true
		run.Procs = subAgent.Procs()
		run.Sub = subAgent
		run.Cancel = subAgent.Cancel
		if t.mainAgent != nil && t.mainAgent.spec != nil {
			run.Dispatcher = t.mainAgent.spec.Name
		}
		attachRunTranscript(run)
		if err := t.linkRunToTodo(params.TodoItem, run, subAgent); err != nil {
			return "", err
		}

		activeTransferred = true
		return t.runBackgroundDispatch(spec.Name, subAgent, run, subAgentMsgs, "started", releaseActive), nil
	}

	// Synchronous mode.
	var run *AgentRun
	if t.runs != nil {
		run = t.runs.New(spec.Name)
		run.ToolCallID = toolCallID
		run.Procs = subAgent.Procs()
		run.Sub = subAgent
		run.Cancel = subAgent.Cancel
		if t.mainAgent != nil && t.mainAgent.spec != nil {
			run.Dispatcher = t.mainAgent.spec.Name
		}
		attachRunTranscript(run)
		if err := t.linkRunToTodo(params.TodoItem, run, subAgent); err != nil {
			return "", err
		}
	}

	activeTransferred = true
	if run != nil && params.WaitTimeoutSeconds > 0 {
		result, err := t.runSyncDispatchWithTimeout(spec.Name, subAgent, run, subAgentMsgs, releaseActive, time.Duration(params.WaitTimeoutSeconds*float64(time.Second)))
		if err != nil {
			return "", err
		}
		return fallbackWarning + result, nil
	}
	result, err := t.runSyncDispatch(spec.Name, subAgent, run, subAgentMsgs, releaseActive)
	if err != nil {
		return "", err
	}
	return fallbackWarning + result, nil
}

// resolveContract picks the effective output contract for a dispatch:
// call-supplied expected_output wins over the agent definition's
// expected_output frontmatter. Empty from both sources means no
// verification — the unchanged, zero-cost path.
func resolveContract(callValue, defValue string) string {
	if callValue != "" {
		return callValue
	}
	return defValue
}

// resumeEligibleRun looks up taskID and validates it can be resumed: it must
// exist, be owned by the calling agent (same comparison as
// AgentRunRegistry.CancelOwned), and be in RunCancelled or RunDone. Returns
// the run and its subagent-type name (run.Name) on success.
func (t TaskTool) resumeEligibleRun(taskID string) (*AgentRun, string, error) {
	if t.runs == nil {
		return nil, "", fmt.Errorf("no agent run registry")
	}
	run, ok := t.runs.Get(taskID)
	if !ok {
		return nil, "", fmt.Errorf("unknown task: %s", taskID)
	}
	dispatcher := ""
	if t.mainAgent != nil && t.mainAgent.spec != nil {
		dispatcher = t.mainAgent.spec.Name
	}
	if run.Dispatcher != dispatcher {
		return nil, "", fmt.Errorf("task %s is not owned by %q", taskID, dispatcher)
	}
	status := run.statusValue()
	if status != RunCancelled && status != RunDone {
		return nil, "", fmt.Errorf("task %s cannot be resumed from state %q (only cancelled or done tasks can be resumed)", taskID, status)
	}
	if run.Sub == nil {
		return nil, "", fmt.Errorf("task %s has no resumable sub-agent state", taskID)
	}
	return run, run.Name, nil
}

// executeResume continues a cancelled-or-completed subagent run with a new
// prompt. It reuses the original *Agent (run.Sub) and its full prior
// transcript instead of constructing a fresh subagent, so tools, permissions,
// and conversation history all carry over unchanged.
func (t TaskTool) executeResume(params taskToolParams, toolCallID string) (string, error) {
	run, specName, err := t.resumeEligibleRun(params.ResumeTaskID)
	if err != nil {
		return "", err
	}
	subAgent := run.Sub

	// Resolve the output contract for the resumed dispatch the same way a
	// fresh dispatch does: call-supplied expected_output, else the agent
	// definition's expected_output frontmatter, else none.
	defContract := ""
	if def := t.findAgent(specName); def != nil {
		defContract = def.ExpectedOutput
	}
	t.contract = resolveContract(params.ExpectedOutput, defContract)

	// Re-dispatch guard: refuse repeated identical resumes without any
	// intervening user input, same protection fresh dispatch has (see
	// subagentDispatchLimit).
	if t.mainAgent != nil {
		if count := t.mainAgent.NoteSubagentDispatch(specName); count > subagentDispatchLimit {
			return fmt.Sprintf("Error: refusing to resume subagent %q — it has been launched %d times in a row without any new user input. This usually means the conversation is in a feedback loop. Wait for the user to provide new direction before retrying.", specName, count), nil
		}
	}

	// Status can flip to terminal (finishOK/finishErr/tryFinishCancelled)
	// before the dispatch goroutine's deferred shutdownTransient() has
	// actually run — resumeEligibleRun above only checked Status, so wait for
	// that teardown to genuinely finish before touching subAgent again.
	// Otherwise RearmMaintenance below could race a still-running
	// shutdownTransient over the same maintenance-worker fields. Must happen
	// BEFORE beginResume, which replaces teardownDone for the new cycle.
	run.awaitTeardown(10 * time.Second)

	if !run.beginResume() {
		return fmt.Sprintf("Error: task %s changed state and can no longer be resumed (currently %s).", params.ResumeTaskID, run.statusValue()), nil
	}

	// The latest call owns the inline chat card.
	run.ToolCallID = toolCallID

	// A run linked to a plan item takes the item back to in_progress. Linked
	// only after beginResume succeeded, so a lost race leaves the item (and its
	// result) untouched; a refusal (the item became blocked) finishes the
	// resumed run through the same teardown a failed first link uses.
	if err := t.linkRunToTodo(run.TodoItem(), run, subAgent); err != nil {
		return "", err
	}

	// Build the follow-up message(s) the same way a fresh dispatch builds its
	// initial ones (context -> optional system message, prompt -> user
	// message), then append them onto the run's existing transcript — which
	// already holds the full prior conversation, seeded at the original
	// dispatch and streamed via subAgent.OnMessage as it ran. The resulting
	// TranscriptPublic() is exactly the message slice Step needs, since
	// Agent.Step is stateless and retains no history of its own between
	// calls.
	var resumeMsgs []Message
	if params.Context != "" {
		resumeMsgs = append(resumeMsgs, Message{
			Role:    "system",
			Content: "Background Context: " + params.Context,
		})
	}
	resumeMsgs = append(resumeMsgs, Message{Role: "user", Content: params.Prompt})
	for _, msg := range resumeMsgs {
		run.appendTranscript(msg)
	}
	messages := run.TranscriptPublic()

	// Undo shutdownTransient(): reopen stopCh and restart the maintenance
	// workers it tore down when this run first went terminal.
	subAgent.RearmMaintenance()

	if params.RunInBackground {
		return t.runBackgroundDispatch(specName, subAgent, run, messages, "resumed", func() {}), nil
	}
	return t.runSyncDispatch(specName, subAgent, run, messages, func() {})
}

// runBackgroundDispatch launches subAgent asynchronously against messages,
// advancing run through the queued/running/terminal lifecycle exactly like a
// fresh background task dispatch. Shared by fresh dispatch and task resume;
// verb only affects the human-readable "state" line in the returned summary
// ("started" for a fresh dispatch, "resumed" for a resume).
func (t TaskTool) runBackgroundDispatch(specName string, subAgent *Agent, run *AgentRun, messages []Message, verb string, releaseActive func()) string {
	// Only surface a Queued state when a concurrency limit is actually
	// configured — otherwise Acquire below is a no-op and the run goes
	// straight to Running, same as before this limiter existed.
	limited := t.runs.MaxConcurrent() > 0
	if limited {
		run.markQueued()
	}
	var stopCh <-chan struct{}
	if t.mainAgent != nil {
		stopCh = t.mainAgent.StopCh()
	}
	runs := t.runs

	crashguard.Go(func() {
		// Tear down the transient sub-agent's goroutines once this background
		// run reaches a terminal state. The AgentRun record (transcript +
		// result + run.Sub for ModelLabel) is retained so status/resume still
		// work, but the two maintenance-worker goroutines no longer leak. This
		// mirrors the synchronous path's shutdownTransient; it must only run
		// AFTER completion — never while the agent is still running, or it
		// would Cancel() and abort the run. run.markTeardownDone() runs after
		// shutdownTransient() (not concurrently with it) since both are in the
		// same deferred closure — a resume waiting on awaitTeardown only
		// unblocks once teardown has actually finished, closing the race where
		// Status already looks terminal (set above via finishOK/finishErr,
		// which return before this deferred func runs) but the maintenance
		// goroutines RearmMaintenance would reinitialize are still live.
		defer func() {
			subAgent.closeSessionTools()
			subAgent.shutdownTransient()
			run.markTeardownDone()
			releaseActive()
		}()

		// Wait for a concurrency slot (no-op when unlimited). If the session
		// is cancelled while this dispatch is still queued, stopCh closes and
		// we bail without ever starting the sub-agent.
		release, aerr := runs.AcquireForRun(run, stopCh)
		if aerr != nil {
			run.tryFinishCancelled()
			t.recordTodoOutcome(run, "", aerr)
			runs.notifyDone(run)
			return
		}
		// Own the slot via subAgent (not a bare defer) so that if subAgent
		// itself dispatches further nested "task" calls, it can temporarily
		// hand this slot back to the shared pool instead of self-deadlocking
		// (see Agent.pauseOwnSlotForNestedCall).
		subAgent.setOwnSlot(release)
		defer subAgent.releaseOwnSlot()
		// task_cancel or session shutdown may have cancelled this specific run
		// while it was queued (CancelOwned marks Queued runs Cancelled too);
		// honor that instead of starting work the caller already gave up on.
		// Re-check the stop channel after Acquire as well: cancellation can race
		// with the final slot admission, including when the limit is unlimited.
		if run.statusValue() == RunCancelled || isClosed(stopCh) {
			run.tryFinishCancelled()
			t.recordTodoOutcome(run, "", fmt.Errorf("cancelled while queued"))
			runs.notifyDone(run)
			return
		}
		if !run.beginExecution() {
			t.recordTodoOutcome(run, "", fmt.Errorf("cancelled while queued"))
			runs.notifyDone(run)
			return
		}

		result, resp, err := t.executeSubAgentWithTranscript(specName, subAgent, messages)
		if err != nil {
			t.recordTodoOutcome(run, "", err)
			run.finishErr(err.Error())
			t.persistChild(run, append(append([]Message(nil), messages...), resp...), string(RunFailed))
			runs.notifyDone(run)
			return
		}
		// Output-contract verification + single in-place retry, inside the
		// dispatch goroutine after the child ran and before the terminal
		// status is published. The deferred shutdownTransient (above) only
		// fires on goroutine exit, so the child is still live here; a polled
		// "done" therefore means "done and checked". The verdict is recorded
		// on the run before finishOK so agent_status/task_status surface it.
		// resp is reassigned by the retry so the persisted child session
		// reflects the final transcript.
		result, resp, _ = t.verifyAndRetryContract(specName, subAgent, messages, resp, result, run)
		// Before finishOK closes run.Done(): a poller that sees "done" must
		// also see the written-back plan item.
		if note := t.recordTodoOutcome(run, result, nil); note != "" {
			result += "\n\n" + note
		}
		run.finishOK(result)
		t.persistChild(run, append(append([]Message(nil), messages...), resp...), string(RunDone))
		runs.notifyDone(run)
	})

	state := "running"
	if limited {
		state = "queued"
	}
	return fmt.Sprintf("task_id: %s (agent: %s)\nstate: %s\n\n<task_result>\nBackground task %s. Poll with task_status or agent_status.\n</task_result>", run.ID, specName, state, verb)
}

// runSyncDispatch blocks until subAgent finishes executing messages, updating
// run (if non-nil) through the queued/running/terminal lifecycle exactly like
// a fresh synchronous task dispatch. Shared by fresh dispatch and task
// resume.
func (t TaskTool) runSyncDispatch(specName string, subAgent *Agent, run *AgentRun, messages []Message, releaseActive func()) (string, error) {
	defer releaseActive()
	// Register cleanup before queue admission: AcquireForRun can return a
	// cancellation error before the child starts, but NewAgent has already
	// started its maintenance workers. Every exit path must tear those workers
	// down and signal teardown completion for a later resume.
	defer func() {
		subAgent.closeSessionTools()
		subAgent.shutdownTransient()
		if run != nil {
			run.markTeardownDone()
		}
	}()
	// t.mainAgent is about to block on subAgent's full execution, so it isn't
	// doing concurrent work itself for the duration — hand its own concurrency
	// slot (if it holds one) back to the shared pool for the duration of this
	// call, otherwise a low max_concurrent_agents limit would deadlock against
	// t.mainAgent's own blocked ancestors on any synchronous nested dispatch.
	resumeMainSlot := t.mainAgent.pauseOwnSlotForNestedCall()
	defer resumeMainSlot()

	if run != nil {
		if t.runs.MaxConcurrent() > 0 {
			run.markQueued()
		}
		var stopCh <-chan struct{}
		if t.mainAgent != nil {
			stopCh = t.mainAgent.StopCh()
		}
		release, aerr := t.runs.AcquireForRun(run, stopCh)
		if aerr != nil {
			run.tryFinishCancelled()
			t.recordTodoOutcome(run, "", aerr)
			t.runs.notifyDone(run)
			return "", aerr
		}
		if run.statusValue() == RunCancelled || isClosed(stopCh) {
			release()
			run.tryFinishCancelled()
			t.recordTodoOutcome(run, "", fmt.Errorf("cancelled while queued"))
			t.runs.notifyDone(run)
			return "", fmt.Errorf("task cancelled while queued")
		}
		if !run.beginExecution() {
			release()
			t.recordTodoOutcome(run, "", fmt.Errorf("cancelled while queued"))
			t.runs.notifyDone(run)
			return "", fmt.Errorf("task cancelled while queued")
		}
		subAgent.setOwnSlot(release)
		defer subAgent.releaseOwnSlot()
	}
	result, resp, err := t.executeSubAgentWithTranscript(specName, subAgent, messages)
	if err != nil {
		if run != nil {
			t.recordTodoOutcome(run, "", err)
			run.finishErr(err.Error())
			t.persistChild(run, append(append([]Message(nil), messages...), resp...), string(RunFailed))
			t.runs.notifyDone(run)
		}
		return "", err
	}

	// Output-contract verification + single in-place retry. Must happen
	// HERE — inside runSyncDispatch, before the deferred shutdownTransient
	// fires — so the retry can step the still-live child. The retry is NOT
	// routed back through TaskTool.Execute (which would rebuild the child
	// and trip the re-dispatch guard), and the public resume_task_id path
	// is unusable mid-dispatch (resumeEligibleRun requires a terminal run).
	// resp is reassigned by the retry so the persisted child session below
	// reflects the final transcript.
	result, resp, _ = t.verifyAndRetryContract(specName, subAgent, messages, resp, result, run)

	sessionID := ""
	if run != nil {
		if note := t.recordTodoOutcome(run, result, nil); note != "" {
			result += "\n\n" + note
		}
		run.finishOK(result)
		sessionID = run.SessionID
		t.persistChild(run, append(append([]Message(nil), messages...), resp...), string(RunDone))
		t.runs.notifyDone(run)
	}
	if sessionID != "" {
		result += fmt.Sprintf("\n\n(Child session: %s)", sessionID)
	}
	return result, nil
}

// todoLinkPreflight checks, before anything is spawned, that a dispatch may be
// linked to plan item itemID: a registry to take the run id from, a main-agent
// dispatcher (the plan has one writer), and an existing, unblocked item.
func (t TaskTool) todoLinkPreflight(itemID string) error {
	if t.mainAgent == nil || t.runs == nil {
		return fmt.Errorf("todo_item %s: linking needs the agent run registry for the run id", itemID)
	}
	if t.mainAgent.isSubAgent {
		return fmt.Errorf("todo_item %s: only the main agent may link a dispatch to the plan; report the outcome to your dispatcher instead", itemID)
	}
	return tool.CheckTodoItemDispatchable(t.mainAgent.todoScope(), itemID)
}

// linkRunToTodo marks the plan item in_progress with run's id. On failure
// (the preflight passed, so a race or a disk error) it tears the just-built
// sub-agent down and finishes the run, so nothing is left running unlinked.
func (t TaskTool) linkRunToTodo(itemID string, run *AgentRun, subAgent *Agent) error {
	if itemID == "" {
		return nil
	}
	if _, err := tool.LinkTodoItemToRun(t.mainAgent.todoScope(), itemID, run.ID); err != nil {
		subAgent.closeSessionTools()
		subAgent.shutdownTransient()
		run.markTeardownDone()
		run.finishErr(err.Error())
		t.runs.notifyDone(run)
		return err
	}
	run.setTodoItem(itemID)
	return nil
}

// recordTodoOutcome writes a linked run's outcome back to its plan item: done
// on success, otherwise left in_progress with a FAILED:/CANCELLED: result. It
// returns a note for the dispatcher, or "" when the run is not linked. A
// write-back failure is logged and reported in the note, never turned into a
// task failure, so the child's output is not lost.
func (t TaskTool) recordTodoOutcome(run *AgentRun, result string, runErr error) string {
	if run == nil || run.todoItem == "" {
		return ""
	}
	outcome, text := tool.TodoRunDone, result
	if runErr != nil {
		outcome, text = tool.TodoRunFailed, runErr.Error()
	}
	if run.statusValue() == RunCancelled || (runErr != nil && isClosed(t.mainAgent.StopCh())) {
		outcome = tool.TodoRunCancelled
	}
	rev, err := tool.FinishTodoItemRun(t.mainAgent.todoScope(), run.todoItem, run.ID, outcome, text)
	if err != nil {
		t.mainAgent.emitDebug("TODO", fmt.Sprintf("write back run %s to plan item %s: %v", run.ID, run.todoItem, err))
		return fmt.Sprintf("(Todo item %s was not updated: %v)", run.todoItem, err)
	}
	state := "left in_progress"
	if outcome == tool.TodoRunDone {
		state = "marked done"
	}
	return fmt.Sprintf("(Todo item %s %s; the plan is now at revision %d)", run.todoItem, state, rev)
}

// parentSessionID is the session the dispatching agent runs under; child
// session ids are derived from it so a listing can group children by parent.
func (t TaskTool) parentSessionID() string {
	if t.mainAgent == nil {
		return ""
	}
	return t.mainAgent.OpenCodeSessionID()
}

// persistChild writes messages as the child session for run (run.SessionID)
// via the host-wired persister. Called on every streamed sub-agent message
// with status "running" and once more at completion with the terminal
// status and the full transcript; the host's persister is expected to be a
// live (never-regress) async save so the per-message calls stay cheap.
// No-op when no persister is wired or the run has no session id.
func (t TaskTool) persistChild(run *AgentRun, messages []Message, status string) {
	if t.persistChildSess == nil || run == nil || run.SessionID == "" || len(messages) == 0 {
		return
	}
	parent := t.parentSessionID()
	meta := childSessionMetadata(parent, run.Name, status)
	meta["run_id"] = run.ID
	if err := t.persistChildSess(run.SessionID, fmt.Sprintf("Child: %s", run.Name), messages, meta); err != nil {
		t.mainAgent.emitDebug("SESSION", fmt.Sprintf("failed to persist child session %s (status=%s): %v", run.SessionID, status, err))
	}
}

// runSyncDispatchWithTimeout races runSyncDispatch against timeout. The
// dispatch itself always runs to completion on its own goroutine — run owns
// its lifecycle (finishOK/finishErr, session persistence, slot release)
// exactly as the unbounded synchronous path does, whether or not this call
// waits for it. A timeout only changes what THIS call returns: instead of
// blocking further, it hands back run.ID so the caller (the LLM) can poll or
// wait again via agent_status/task_status.
func (t TaskTool) runSyncDispatchWithTimeout(specName string, subAgent *Agent, run *AgentRun, messages []Message, releaseActive func(), timeout time.Duration) (string, error) {
	type outcome struct {
		result string
		err    error
	}
	doneCh := make(chan outcome, 1)
	crashguard.Go(func() {
		result, err := t.runSyncDispatch(specName, subAgent, run, messages, releaseActive)
		doneCh <- outcome{result, err}
	})
	select {
	case o := <-doneCh:
		return o.result, o.err
	case <-time.After(timeout):
		return fmt.Sprintf("task_id: %s (agent: %s)\nstate: running\n\n<task_result>\nStill running after %s — continuing in the background rather than blocking further. Poll with agent_status or task_status using this task_id; pass timeout_seconds to those to keep waiting (they return as soon as it finishes, errors, or that timeout elapses, whichever comes first).\n</task_result>", run.ID, specName, timeout.Round(time.Second)), nil
	}
}

func (t TaskTool) executeSubAgent(name string, subAgent *Agent, messages []Message) (string, error) {
	result, _, err := t.executeSubAgentWithTranscript(name, subAgent, messages)
	return result, err
}

func (t TaskTool) executeSubAgentWithTranscript(name string, subAgent *Agent, messages []Message) (result string, resp []Message, err error) {
	// Fire the bus completion callback exactly once, with the
	// final status. We always run (defer) so panic / cancellation
	// / error paths still report. The callback is a no-op when
	// the agent is not in a group.
	defer func() {
		if subAgent.noteBus != nil {
			status := "completed"
			if err != nil {
				status = "failed"
			}
			subAgent.noteBus.ReportCompletion(subAgent.noteAgentID, status, err)
		}
		if cb := subAgent.noteBusCompletion; cb != nil {
			status := "completed"
			if err != nil {
				status = "failed"
			}
			cb(subAgent.noteAgentID, status, err)
		}
	}()
	if t.mainAgent.activity != nil {
		t.mainAgent.activity.agentStarted(name)
		defer t.mainAgent.activity.agentDone(name)
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("subagent %s stopped unexpectedly: %v\n%s", name, r, strings.TrimSpace(string(debug.Stack())))
			resp = nil
			result = ""
		}
	}()
	resp, err = subAgent.Step(messages)
	if err != nil {
		return "", nil, err
	}
	if t.mainAgent != nil {
		t.mainAgent.RecordSideUsageFromMessages(resp)
	}
	var b strings.Builder
	for _, m := range resp {
		if m.Role == "assistant" && m.Content != "" {
			b.WriteString(m.Content)
		}
	}
	return b.String(), resp, nil
}

func (t TaskTool) registrySubAgents() []AgentDefinition {
	if t.registry != nil {
		return t.registry.SubAgents()
	}
	var result []AgentDefinition
	for _, sa := range DefaultSubAgents {
		result = append(result, AgentDefinition{
			Name:         sa.Name,
			Description:  sa.Description,
			SystemPrompt: sa.SystemPrompt,
			Tools:        sa.Tools,
			Mode:         AgentModeSubagent,
			Source:       "builtin",
		})
	}
	return result
}

// ExecuteRaw dispatches a subagent by name synchronously with the given
// prompt. timeoutSeconds bounds how long this call blocks when background is
// false: past it, the dispatch keeps running and this returns a task_id to
// poll instead (see runSyncDispatchWithTimeout); 0 waits indefinitely, as
// before. Used by the KnowledgeLookupTool and doc-related callers.
func (t TaskTool) ExecuteRaw(agentName, prompt string, background bool, timeoutSeconds float64) (string, error) {
	args, _ := json.Marshal(map[string]interface{}{
		"agent":                agentName,
		"prompt":               prompt,
		"run_in_background":    background,
		"wait_timeout_seconds": timeoutSeconds,
	})
	return t.Execute(args)
}

// callerCanDispatch reports whether the agent that owns this TaskTool
// instance (t.mainAgent) is allowed to dispatch the given hidden target.
// A hidden agent may only be dispatched by a caller defined in the same
// source directory (i.e. the same markdown-agent plugin) — this keeps
// pipeline-internal agents like orchestrator-developer reachable only from
// their own orchestrator.md, not from the main LLM or unrelated agents.
func (t TaskTool) callerCanDispatch(target *AgentDefinition) bool {
	if t.registry == nil || t.mainAgent == nil || t.mainAgent.spec == nil {
		return false
	}
	callerDef := t.registry.Get(t.mainAgent.spec.Name)
	if callerDef == nil {
		return false
	}
	return filepath.Dir(callerDef.Source) == filepath.Dir(target.Source)
}

func (t TaskTool) findAgent(name string) *AgentDefinition {
	if t.registry != nil {
		return t.registry.Get(name)
	}
	spec := FindSubAgentSpec(name)
	if spec != nil {
		return &AgentDefinition{
			Name:         spec.Name,
			Description:  spec.Description,
			SystemPrompt: spec.SystemPrompt,
			Tools:        spec.Tools,
			Mode:         AgentModeSubagent,
			Source:       "builtin",
		}
	}
	return nil
}

// mainAgentOnlyTools lists tools that only the main agent may invoke. The
// store-load-bearing rule: subagents must never write to the todo file —
// only the main agent owns the plan. Subagents may still call todoread.
var mainAgentOnlyTools = map[string]bool{
	"todowrite":      true,
	"todo_update":    true,
	"viewer_control": true,
	// A model-composed UI blocks on the user; only the main agent owns a dialog.
	"ui_render": true,
	"ui_ask":    true,
}

// agentOwnTools gives the named agent its own instance of every AgentScopedTool,
// so a subagent's screenshot cache and opened tabs are not the parent's. The
// name lets a tool apply the agent type's policy (see tool.RefusingTool).
func agentOwnTools(agentName string, tools []tool.Tool) []tool.Tool {
	out := make([]tool.Tool, 0, len(tools))
	for _, tl := range tools {
		if st, ok := tl.(tool.AgentScopedTool); ok {
			tl = st.ForAgent(agentName)
		}
		out = append(out, tl)
	}
	return out
}

func (t TaskTool) getToolsForDef(spec *AgentDefinition) []tool.Tool {
	if len(spec.Tools) == 0 {
		return agentOwnTools(spec.Name, filterMainOnlyTools(t.mainAgent.GetTools()))
	}
	allTools := agentOwnTools(spec.Name, filterMainOnlyTools(t.mainAgent.GetTools()))
	result := make([]tool.Tool, 0, len(spec.Tools))
	for _, mainTool := range allTools {
		for _, allowed := range spec.Tools {
			if mainTool.Name() == allowed {
				result = append(result, mainTool)
				break
			}
		}
	}
	return result
}

func filterMainOnlyTools(tools []tool.Tool) []tool.Tool {
	result := make([]tool.Tool, 0, len(tools))
	for _, t := range tools {
		if mainAgentOnlyTools[t.Name()] {
			continue
		}
		result = append(result, t)
	}
	return result
}

// waitForRunOrTimeout blocks until run reaches a terminal state or timeout
// elapses, whichever comes first. timeout <= 0 returns immediately (the
// original snapshot-only poll behavior).
func waitForRunOrTimeout(run *AgentRun, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	select {
	case <-run.Done():
	case <-time.After(timeout):
	}
}

// AgentStatusTool returns the status of a background agent run.
type AgentStatusTool struct {
	runs *AgentRunRegistry
}

func (t AgentStatusTool) Name() string        { return "agent_status" }
func (t AgentStatusTool) Description() string { return "Check the status of a background agent run" }
func (t AgentStatusTool) Parallel() bool      { return true }
func (t AgentStatusTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "agent_status",
		"description": "Check the status and latest output of a background agent run.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"id": map[string]interface{}{
					"type":        "string",
					"description": "The agent run id to check.",
				},
				"timeout_seconds": map[string]interface{}{
					"type":        "number",
					"description": "Block up to this many seconds waiting for the run to finish, error out, or be cancelled instead of returning an instant snapshot. Returns as soon as the run reaches a terminal state or this timeout elapses, whichever comes first — either way the response says which happened and how long it took. Omit or 0 for the old instant-snapshot behavior.",
				},
			},
			"required": []string{"id"},
		},
	}
}

func (t AgentStatusTool) Execute(args json.RawMessage) (string, error) {
	var params struct {
		ID             string  `json:"id"`
		TimeoutSeconds float64 `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	if t.runs == nil {
		return "", fmt.Errorf("no agent run registry")
	}
	run, ok := t.runs.Get(params.ID)
	if !ok {
		return fmt.Sprintf("Error: unknown agent run %s", params.ID), nil
	}
	timeout := time.Duration(params.TimeoutSeconds * float64(time.Second))
	waitForRunOrTimeout(run, timeout)
	status := run.statusValue()
	elapsed := run.Elapsed().Round(time.Second)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("[agent run %s status=%s elapsed=%s", params.ID, status, elapsed))
	if status != RunRunning {
		b.WriteString(fmt.Sprintf(" agent=%s", run.Name))
	}
	b.WriteString("]")
	if status == RunRunning && timeout > 0 {
		b.WriteString(fmt.Sprintf("\n(timed out waiting %s — still running, poll again)", timeout.Round(time.Second)))
	}
	if status == RunRunning {
		lines := run.LastLines(5)
		if len(lines) > 0 {
			b.WriteString("\nLatest output:\n")
			for _, ln := range lines {
				b.WriteString("  ")
				b.WriteString(ln)
				b.WriteByte('\n')
			}
		} else {
			b.WriteString("\n(no output yet)")
		}
	}
	if status == RunDone {
		b.WriteString("\nResult: ")
		b.WriteString(run.Result)
	}
	if status == RunFailed {
		b.WriteString("\nError: ")
		b.WriteString(run.Err)
	}
	// Output-contract verdict, surfaced for any run that carried one. A
	// finished-but-contract-failed run is "done" with a caveat — the parent
	// must not read done as correct.
	if v := run.ContractVerdict(); v.Checked {
		// A CheckFailed verdict renders "NOT verified" (the verifier never
		// produced a judgement), never "NOT satisfied".
		b.WriteString("\nContract: " + contractVerdictLabel(v))
	}
	return b.String(), nil
}

// TaskStatusTool returns the status of a background agent run using the
// opencode-compatible task_status tool name.
type TaskStatusTool struct {
	runs *AgentRunRegistry
}

func (t TaskStatusTool) Name() string        { return "task_status" }
func (t TaskStatusTool) Description() string { return "Poll the status of a background subagent task" }
func (t TaskStatusTool) Parallel() bool      { return true }
func (t TaskStatusTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "task_status",
		"description": "Poll the status of a background subagent task launched with the task tool. Use this for tasks started with task(run_in_background=true). Returns the current task_id, state, and task_result/task_error blocks immediately; call again to keep polling.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"task_id": map[string]interface{}{
					"type":        "string",
					"description": "The task_id returned by the task tool",
				},
				"timeout_seconds": map[string]interface{}{
					"type":        "number",
					"description": "Block up to this many seconds waiting for the task to finish, error out, or be cancelled instead of returning an instant snapshot. Returns as soon as the task reaches a terminal state or this timeout elapses, whichever comes first — either way the response says which happened and how long it took. Omit or 0 for the old instant-snapshot behavior.",
				},
			},
			"required": []string{"task_id"},
		},
	}
}

func (t TaskStatusTool) Execute(args json.RawMessage) (string, error) {
	var params struct {
		TaskID         string  `json:"task_id"`
		TimeoutSeconds float64 `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	if params.TaskID == "" {
		return "", fmt.Errorf("task_id is required")
	}
	if t.runs == nil {
		return "", fmt.Errorf("no agent run registry")
	}

	run, ok := t.runs.Get(params.TaskID)
	if !ok {
		return formatTaskStatus(params.TaskID, "error", fmt.Sprintf("unknown task %s", params.TaskID)), nil
	}
	timeout := time.Duration(params.TimeoutSeconds * float64(time.Second))
	waitForRunOrTimeout(run, timeout)
	return formatTaskRunStatus(params.TaskID, run, timeout), nil
}

func formatTaskRunStatus(taskID string, run *AgentRun, waited time.Duration) string {
	status := run.statusValue()
	elapsed := run.Elapsed().Round(time.Second)
	switch status {
	case RunRunning:
		lines := run.LastLines(5)
		text := fmt.Sprintf("Task is still running (elapsed %s).", elapsed)
		if waited > 0 {
			text = fmt.Sprintf("Timed out waiting %s — still running (elapsed %s total). Call again to keep waiting.", waited.Round(time.Second), elapsed)
		}
		if len(lines) > 0 {
			text += "\n\n" + strings.Join(lines, "\n")
		}
		return formatTaskStatus(taskID, "running", text)
	case RunDone:
		text := run.Result
		if v := run.ContractVerdict(); v.Checked && !v.Satisfied {
			text = "Contract " + contractVerdictLabel(v) + "\n\n" + text
		}
		return formatTaskStatus(taskID, "completed", fmt.Sprintf("Completed in %s.\n\n%s", elapsed, text))
	case RunFailed:
		return formatTaskStatus(taskID, "error", fmt.Sprintf("Failed after %s: %s", elapsed, run.Err))
	default:
		return formatTaskStatus(taskID, string(status), fmt.Sprintf("(elapsed %s)", elapsed))
	}
}

func contractDeficiencySuffix(deficiency string) string {
	if strings.TrimSpace(deficiency) == "" {
		return ""
	}
	return " — " + strings.TrimSpace(deficiency)
}

// contractVerdictLabel renders a contract outcome for status text. CheckFailed
// (the verifier never produced a judgement) is reported as "NOT verified", not
// "NOT satisfied" — a slow or broken verifier must not read as a failed child.
// A caller-configured timeout (TimedOut) is reported as "timed out"; the
// deficiency already carries the "after <d>" detail and is shown in the fuller
// surfaces, so it is not duplicated here.
func contractVerdictLabel(v ContractOutcome) string {
	switch {
	case v.Satisfied:
		return "satisfied"
	case v.TimedOut:
		return "timed out"
	case v.CheckFailed:
		return "NOT verified" + contractDeficiencySuffix(v.Deficiency)
	default:
		return "NOT satisfied" + contractDeficiencySuffix(v.Deficiency)
	}
}

func formatTaskStatus(taskID, state, text string) string {
	tag := "task_result"
	if state == "error" || state == "failed" || state == "cancelled" {
		tag = "task_error"
	}
	return fmt.Sprintf("task_id: %s\nstate: %s\n\n<%s>\n%s\n</%s>", taskID, state, tag, text, tag)
}
