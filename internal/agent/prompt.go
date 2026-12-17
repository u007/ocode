package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/velowatch"
)

const (
	promptEnvMarker            = "[ocode:environment]"
	promptProviderMarker       = "[ocode:provider]"
	promptModeMarker           = "[ocode:mode]"
	promptContextMarker        = "[ocode:context]"
	promptModelCtxMarker       = "[ocode:model_context]"
	promptSelectionMarker      = "[ocode:selection]"
	promptNotesMarker          = "[ocode:notes]"
	promptDocPromptMarker      = "[ocode:doc_prompt]"
	promptRecapMarker          = "[ocode:recap]"
	promptPlanMarker           = "[ocode:plan]"
	promptSystemOverrideMarker = "[ocode:system_override]"
	// promptSuggestionsMarker labels the suggested-responses prompt fragment.
	// It is distinct from the in-text block markers in suggestions.go
	// (SuggestionsBlockOpen/Close): this one names the SYSTEM fragment, the
	// other one delimits the model's OUTPUT block.
	promptSuggestionsMarker = "[ocode:suggested_responses]"
	// promptCommunicationStyleMarker labels the communication-style prompt fragment.
	promptCommunicationStyleMarker = "[ocode:communication_style]"
	// promptPreferenceMemoryMarker labels the preference-memory prompt fragment.
	promptPreferenceMemoryMarker = "[ocode:preference_memory]"
	// promptBrowserRoutingMarker labels the browser-routing prompt fragment.
	promptBrowserRoutingMarker = "[ocode:browser_routing]"
	// promptHTREnabledMarker labels the HTR (htrcli) shell-availability prompt fragment.
	promptHTREnabledMarker = "[ocode:htr_routing]"
)

// browserRoutingPromptContent steers the model off webfetch and the shell for
// JavaScript-heavy sites. It is emitted only when the session has a browser tool.
const browserRoutingPromptContent = "For sites that need JavaScript, a login or clicks, use browser_run (multi-step) or browser (single read/action); webfetch is for static pages only. Do not script page extraction in the shell."

// htrRoutingPromptContent notes that htrcli (HTR NControl) is available for
// browser automation from the shell. Emitted statically when htr_enabled is
// on, regardless of whether the daemon is currently reachable, so the cached
// prefix stays byte-stable. The model must check availability at runtime.
const htrRoutingPromptContent = "htrcli (HTR NControl) is available on this machine for browser automation from the shell: recording, network mocking, contexts, and raw commands. Prefer browser_run/browser for page tasks when those tools are present. Verify availability before relying on it: `command -v htrcli` and `htrcli health`. This fragment may be present while the daemon is down — check before relying on it."

// docPromptContent is the documentation-first development prompt injected
// when DocPromptEnabled is true. It requires inspection and alignment checks
// for nontrivial changes, allows a quick look only for narrowly scoped
// single-file edits, and requires doc updates when the change affects
// documented behavior.
const docPromptContent = `## Documentation-First Development

Before acting, assess scope. For nontrivial, cross-file, behavioral, or unfamiliar changes, you must read relevant docs, check documentation alignment, and build a mental model before acting:
1. **Read existing documentation** — look for README, CLAUDE.md, ARCHITECTURE.md, API docs, style guides, and schema definitions related to your changes.
2. **Check documentation alignment** — if existing docs describe behavior your changes will affect, verify there is no conflict. If there is a conflict, ask the user before proceeding.
3. **Build a mental model** of affected code paths and dependencies.

Only small, self-contained tasks (one file, explicitly scoped by the user, localized, with no public-interface, documented-behavior, schema, dependency, or cross-file implication) may proceed after a quick look at the named area — and even then, if the change affects documented behavior or public interfaces, the documentation obligations below still apply.

If the change affects documented behavior or public interfaces, you must update documentation to reflect your changes:
1. **Update inline documentation** — function/type comments, docstrings.
2. **Update project documentation** — README, API docs, architecture docs, migration notes if your changes affect public APIs, config, setup steps, or data flow.
3. **State explicitly if no doc updates are needed** and explain why.

## Use the Knowledge Bundle via the Context Agent (not direct reads)

When the knowledge bundle is active, OKF documentation (docs/) is ONLY accessible through the **context** sub-agent. The main agent must NOT read docs/ files directly. For any **why / what-did-we-decide / playbook / gotcha** question about THIS project, route the question to the context agent -- via knowledge_lookup (for pure knowledge questions) or task with agent=context (for mixed or code-level work). The context agent searches existing database documents via doc_search/doc_get and manages the bundle via doc_write/doc_deprecate.

**Do NOT read docs/ files directly with the read tool** to answer knowledge questions. The docs/ directory is owned by the knowledge system: retrieval is intentionally routed through the context agent so answers stay curated, verified, and citation-tracked. Only fall back to read on docs/ if the context agent explicitly reports the bundle has no relevant information.

**Context subsumes explore when the bundle is active:** the context sub-agent also handles codebase exploration (where/how/what) and has the full explore toolkit plus doc tools. When the bundle is active, dispatch task with agent=context for code-level or mixed (why+where) questions — explore is hidden from the schema. Pure exploration (no doc involvement) may use grep/glob/read/lsp directly. On grep/rgrep/glob you must pass the required intent so the relevance judge can filter out-of-scope files. Priority: doc_search first (get_top: 3), then doc_get as needed, then code tools; for mixed questions you MAY call doc_search and code tools (grep/glob/lsp/read) in parallel in the same batch — if docs answer, ignore the parallel code results.`

// recapPromptContent teaches the agent to close a response that did work
// with a recap block. It is a static const on purpose: it sits in the cached
// system-role prefix, so it must be a function of construction-time state
// only and never vary per turn (see append_stable.go). Adding it re-caches the
// prefix once for existing sessions, which is the accepted cost of a new
// system fragment.
//
// It applies to PRIMARY agents only. Sub-agents, ask helpers and the advisor
// turn it off (see SetRecapPromptEnabled): their output is a tool result the
// model consumes, not a response shown to the user, and they see only a slice
// of the conversation, so a recap they write would be noise and wrong.
const recapPromptContent = `## Recap

Close every response that DID work with a recap block. Caveman style: short, punchy, no filler. Never restate the request back to the user.

Sections, in this order:

1. ASKED — what was requested.
2. WORKED — what you produced, under ONE label chosen for the job: BUILT (new feature or capability), FIXED (a bug), or CHANGED (refactor, config, docs). Pick the one that fits; never list all three.
3. FOUND — what was discovered, and what it implies.
4. DECIDED — the decisions made, then a final line "BOTTOM LINE: …" carrying the conclusion.
5. NEXT — pending tasks or suggested actions. Every item states its reason: what to do, then why it matters. Write "None — <reason>" when nothing is pending.

Rules: the point that matters most goes first. Say what it MEANS, not what happened. Report status honestly — a blocked or unvalidated item is stated as such, never smoothed over.

Skip the block entirely for conversational turns, one-line answers, and turns that only ran tools. No recap about nothing.`

// planExecutePromptContent teaches the agent to write a todo plan before
// multi-step work, work it item by item, and delegate self-contained items
// with task(todo_item=tN). Static const in the cached system-role prefix: it
// must never vary per turn (see append_stable.go). PRIMARY agents only; the
// same helpers that turn recap off turn it off (SetPlanPromptEnabled).
const planExecutePromptContent = `## Plan then execute

For any request that needs three or more steps or touches two or more files, write the plan BEFORE the first edit: call todowrite with one item per step, in order. When an item cannot start until another finishes, record that with todo_update set_deps; a blocked item cannot be started and the harness rejects it.

Work one item at a time. Set it in_progress before you start, and set it done with a one-line result the moment it is verified. Never batch status updates at the end. When the work reveals a new step, append it or insert it after its anchor; never drop items.

Delegate an item with task(todo_item=tN) when it is self-contained, when answering it means reading across many files, or when it would pour large tool output (test logs, grep sweeps, long files) into this conversation. The child runs in its own context and you receive only its final report; the harness marks the item in_progress when the child starts and writes the first line of its report back as the item's result. Brief the child like a peer: a short description (it labels the task card), the goal, what you already ruled out, and the files worth reading. Do not delegate a lookup whose target you already know, or an edit of a few lines.

Skip the plan for one-step requests, questions and conversational turns.`

// suggestedResponsesPromptContent teaches the agent to end its reply with a
// machine-readable block of follow-up options the user can click.
//
// It is a static const on purpose: it sits in the cached system-role prefix,
// so it must be a function of construction-time state only and never vary per
// turn (see append_stable.go). Adding it re-caches the prefix once for
// existing sessions, which is the accepted cost of a new system fragment —
// the same cost the recap fragment carries.
//
// It applies to PRIMARY agents only. Sub-agents, ask helpers and the advisor
// turn it off (see SetSuggestedResponsesEnabled): their output is a tool
// result the model consumes, not a response shown to the user, so suggestions
// there would be noise and would never be rendered.
const suggestedResponsesPromptContent = `## Suggested responses

After your final reply, end the message with a machine-readable block of up to FIVE short follow-up options the user could pick to continue. The client renders them as one-click suggestions under the composer, so they must read as something the user would SAY or DO next.

Format — emit this block LAST, after all prose, exactly like this:

<ocode:suggestions>
["First option", "Second option", "Third option"]
</ocode:suggestions>

Rules:
- At most five options. Fewer is fine; a bad option is worse than no option.
- Each option is ONE short imperative line (a few words to a sentence). No numbering, no explanation, no trailing punctuation.
- They must be specific to what you just did and what would naturally come next in this conversation. Never generic filler like "Ask a follow-up question".
- The block is OPTIONAL. Skip it when nothing useful follows (a pure acknowledgement, a question the user must answer, a destructive action awaiting confirmation).
- Never mention the block itself, and never repeat it in your prose.`

// communicationStylePromptContent sets how the primary agent words its replies:
// ASD-STE100 structural constraints, then software-domain overrides. Static
// const in the cached system-role prefix: it must never vary per turn (see
// append_stable.go). PRIMARY agents only; helper agents call MarkHelperAgent,
// which turns it off along with the other user-facing fragments.
const communicationStylePromptContent = `# Agent Communication & Style Standard

## 1. ASD-STE100 Structural Constraints
- Instruction limit: Maximum 20 words per action.
- Description limit: Maximum 25 words per sentence.
- Voice: Strictly active voice. Start procedural steps with imperative verbs (e.g., "Add", "Run", "Remove").
- Order of operations: Always state conditions or safety warnings *before* the action.
  - Good: "If the port is busy, kill process on :3000."
  - Bad: "Kill the process on :3000 if the port is busy."
- Formatting: One discrete action per numbered line.

## 2. Software Domain Overrides
- Lexicon: Do not restrict yourself to the ASD-STE100 900-word vocabulary. Use exact technical nouns (e.g., "idempotency", "goroutine", "debounce").
- Consistency: Never rotate synonyms. If an entity is named ` + "`authService`" + `, call it ` + "`authService`" + ` everywhere. Do not switch between ` + "`authService`" + `, "authentication module", and "login handler".
- Output delivery: Give code edits and terminal commands first. Keep descriptive explanations below the implementation.`

// PrepareMessages prepends the stable base prompt fragments for this agent.
// It is safe to call more than once; marked fragments are not duplicated.
// Any persisted <env> block is stripped first so the freshly built one is
// re-inserted (the date or the velo context may have changed since it was made).
func (a *Agent) PrepareMessages(messages []Message, selectionContext string) []Message {
	if a == nil {
		return messages
	}
	// Strip any persisted <env> block so the fresh one is re-inserted below.
	// The block is a function of stable inputs (date, workDir, velo context,
	// runtime env) but TWO of them can change mid-session: the date rolling over,
	// and a velo toggle (SetVeloContext). Dedup below keeps an existing marker,
	// so without this strip a toggled session would keep the old "velo is
	// enabled" lines. Regenerating is byte-identical when nothing changed.
	messages = stripMarker(messages, promptEnvMarker)
	// The selection is per-turn UI state (sidebar file picks). It rides the
	// volatile user-role tail, never the system block: every system-role
	// message is hoisted into the cached system prompt by the provider
	// builders, so a selection change would bust the whole prefix.
	// Preserve an existing selection marker already in messages (the TUI
	// builds selection context via PrepareMessages then re-enters
	// agent.Step, which would otherwise strip it every turn).
	if selectionContext == "" {
		if sel := extractSelectionContext(messages); sel != "" {
			selectionContext = sel
		}
	}
	messages = stripMarker(messages, promptSelectionMarker)
	base := a.BasePromptMessages()
	existing := existingPromptMarkers(messages)
	out := make([]Message, 0, len(base)+len(messages)+1)
	for _, msg := range base {
		marker := promptMarker(msg.Content)
		if marker != "" && existing[marker] {
			continue
		}
		out = append(out, msg)
	}
	out = append(out, messages...)
	if sel := strings.TrimSpace(selectionContext); sel != "" {
		out = append(out, Message{Role: "user", Content: promptSelectionMarker + "\n" + sel})
	}
	// The one-shot [ocode:velo] toggle notice is not injected here. Only Step's
	// real model request consumes it (Step calls injectVeloNotice right after its
	// PrepareMessages). Compaction and the TUI pre-send path also call
	// PrepareMessages, so consuming here would drop the notice before any model
	// request saw it.
	return out
}

// extractSelectionContext pulls the content of an existing
// promptSelectionMarker block from messages, so a caller that already
// ran PrepareMessages with a selection context can re-enter
// PrepareMessages (e.g. agent.Step) without losing it.
func extractSelectionContext(messages []Message) string {
	for _, msg := range messages {
		if promptMarker(msg.Content) == promptSelectionMarker {
			trimmed := strings.TrimPrefix(msg.Content, promptSelectionMarker)
			return strings.TrimSpace(trimmed)
		}
	}
	return ""
}

// stripMarker removes the first message with the given marker from messages.
func stripMarker(messages []Message, marker string) []Message {
	for i, msg := range messages {
		if promptMarker(msg.Content) == marker {
			return append(messages[:i:i], messages[i+1:]...)
		}
	}
	return messages
}

// BasePromptMessages returns the base system fragments shared by TUI, CLI,
// server, ACP, and subagent entrypoints. Everything here is system-role and
// therefore part of the cached prefix; per-turn state must not be added.
func (a *Agent) BasePromptMessages() []Message {
	if override := a.systemPromptOverride.Load(); override != nil && *override != "" {
		// Server-supplied prompt replaces the whole base set (env block, mode,
		// recap, project context): the Pulse root is not a project. One stable
		// system message, so the cached prefix is byte-identical per session.
		return []Message{{Role: "system", Content: promptSystemOverrideMarker + "\n" + *override}}
	}
	var msgs []Message
	if env := a.environmentPrompt(); env != "" {
		msgs = append(msgs, Message{Role: "system", Content: promptEnvMarker + "\n" + env})
	}
	if a.client != nil {
		if pp := modelFamilyPrompt(a.client.GetProvider(), a.client.GetModel()); pp != "" {
			msgs = append(msgs, Message{Role: "system", Content: promptProviderMarker + "\n" + pp})
		}
	}
	agentPrompt := a.Mode().SystemPrompt()
	// The subagent_<name> override is applied here, at assembly time, so an edit
	// in the store reaches the next turn of a spec installed before the edit.
	// Specs keep the raw built-in text; the override only applies while that
	// text is unmodified (see overrideBuiltinPrompt).
	if a.spec != nil && strings.TrimSpace(a.spec.SystemPrompt) != "" {
		agentPrompt = strings.TrimSpace(SubAgentPromptWithOverride(a.spec.Name, a.spec.SystemPrompt))
	}
	// Harness identity line (opencode parity): real opencode's system prompt
	// opens by naming itself (anthropic.txt: "You are OpenCode, the best
	// coding agent on the planet." / default.txt: "You are opencode, an
	// interactive CLI tool that helps users with software engineering
	// tasks."). Under the opencode harness the mode fragment carries that
	// opening, so the model identifies as opencode while ocode's mode
	// workflow still governs behavior. ocode harness adds nothing — the
	// agent answers as ocode. Lives inside the cached system block: the
	// harness only changes via /fake-agent, an explicit act that SHOULD
	// re-cache the prefix.
	if agentPrompt != "" && ActiveHarness() == HarnessOpencode {
		agentPrompt = "You are opencode, an interactive CLI tool that helps users with software engineering tasks.\n" + agentPrompt
	}
	if agentPrompt != "" {
		msgs = append(msgs, Message{Role: "system", Content: promptModeMarker + "\n" + agentPrompt})
	}
	// Recap contract sits directly after the mode fragment: the mode says what
	// the agent may do, the recap says how it closes a turn that did work. Both
	// are static, so the ordering is stable for the cached prefix.
	if a.RecapPromptEnabled() {
		if text, ok := config.ResolvePrompt("recap", recapPromptContent); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptRecapMarker + "\n" + text})
		}
	}
	// Plan-then-execute contract sits directly after recap. Static, so the
	// ordering is stable for the cached prefix.
	if a.PlanPromptEnabled() {
		if text, ok := config.ResolvePrompt("plan", planExecutePromptContent); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptPlanMarker + "\n" + text})
		}
	}
	// Communication-style standard sits directly after plan. Static, so the
	// ordering is stable for the cached prefix.
	if a.CommunicationStyleEnabled() {
		if text, ok := config.ResolvePrompt("communication_style", communicationStylePromptContent); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptCommunicationStyleMarker + "\n" + text})
		}
	}
	// Preference memory follows the communication style. Opt-in and static for
	// the session: the global file is read once per agent (preferenceMemoryText).
	if a.PreferenceMemoryEnabled() {
		if text, ok := a.preferenceMemoryText(); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptPreferenceMemoryMarker + "\n" + text})
		}
	}
	// Browser routing follows the communication style. The browser tool is bound
	// at construction and never removed, so this fragment is fixed for the session.
	a.toolsMu.RLock()
	_, hasBrowser := a.tools["browser"]
	a.toolsMu.RUnlock()
	if hasBrowser {
		msgs = append(msgs, Message{Role: "system", Content: promptBrowserRoutingMarker + "\n" + browserRoutingPromptContent})
	}
	// HTR (htrcli) shell-availability note. Gated on the config flag (stable at
	// session start, so the cached prefix stays byte-stable) rather than on
	// runtime daemon health, so it is present even when htrcli is unavailable.
	if a.config != nil && a.config.Ocode.Browser.HTREnabled {
		msgs = append(msgs, Message{Role: "system", Content: promptHTREnabledMarker + "\n" + htrRoutingPromptContent})
	}
	ctx := a.getPreloadedContext()
	if ctx == "" {
		enabled := make(map[string]bool)
		if a.config != nil {
			for name, p := range a.config.Plugins {
				enabled[name] = p.Enabled
			}
		}
		activeModel := ""
		if a.client != nil {
			activeModel = a.client.GetModel()
		}
		root := a.WorkDir()
		if root == "" {
			if cwd, err := os.Getwd(); err == nil {
				root = cwd
			}
		}
		ctx = LoadContext(enabled, a.MemoryEnabled(), a.discoveryConfigEnabled(), activeModel, root)
	}
	if strings.TrimSpace(ctx) != "" {
		msgs = append(msgs, Message{Role: "system", Content: promptContextMarker + "\nContext and rules:\n" + ctx})
	}
	if a.client != nil {
		// Anchor the search at the agent's workDir (the real project) — the
		// process cwd can be "/" for desktop/web launches and would silently
		// find nothing (or the wrong project's file). Cache shared with
		// ModelContextInfo/ModelContextContent.
		a.loadModelContextCached()
		if a.preloadedModelContext != "" {
			msgs = append(msgs, Message{Role: "system", Content: promptModelCtxMarker + "\nModel-specific context:\n" + a.preloadedModelContext})
		}
	}
	if a.DocPromptEnabled() {
		if text, ok := config.ResolvePrompt("doc_prompt", docPromptContent); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptDocPromptMarker + "\n" + text})
		}
	}
	// Suggested responses: the same static-fragment contract as the doc prompt
	// above — a const in the cached prefix, gated on a construction-time flag.
	if a.SuggestedResponsesEnabled() {
		if text, ok := config.ResolvePrompt("suggested_responses", suggestedResponsesPromptContent); ok {
			msgs = append(msgs, Message{Role: "system", Content: promptSuggestionsMarker + "\n" + text})
		}
	}
	// Notes protocol fragment. Gate strictly on bus presence:
	// a child not in a group has no bus, and the prompt must
	// be byte-identical to the non-group case (zero overhead
	// on the common path). The fragment is part of the stable
	// prefix; it does not change per loop. See
	// append_stable.go for the cache-stability contract.
	if a.noteBus != nil && a.noteAgentID != "" {
		if n := a.notesProtocolPrompt(a.noteAgentID); n != "" {
			msgs = append(msgs, Message{Role: "system", Content: promptNotesMarker + "\n" + n})
		}
	}
	return msgs
}

// notesProtocolPrompt returns the stable prompt fragment
// that teaches a grouped child the notes bus protocol. The
// fragment names the agent's own id, shows the wire format,
// and states the two cardinal rules (leads-not-facts,
// cross-agent-value only). The wording is intentionally
// short — the [ocode:notes] marker is part of the stable
// prefix, so a long block costs cache tokens on every loop.
//
// "seq" and "by" attributes are filled by the system. The
// parser ignores any "by" the wire carries, and the bus
// stamps "seq" on append, so a child that authors them
// anyway is breaking the protocol AND will not be
// impersonated either way. The prompt states this so the
// child does not try.
func (a *Agent) notesProtocolPrompt(id string) string {
	return "Shared notes bus — protocol\n" +
		"You are agent " + id + ".\n" +
		"\n" +
		"Other agents in this group (a1, a2, ...) can read your notes and you can read theirs. The " +
		"shared bus is your only way to coordinate with them mid-task.\n" +
		"\n" +
		"EMIT — share only findings that have cross-agent value:\n" +
		"  <oc-note at=\"symbol-or-snippet\">caveman text</oc-note>\n" +
		"Do NOT author seq= or by= attributes. The system fills them.\n" +
		"Keep own-report-only findings OUT of the bus — they belong in your final report.\n" +
		"\n" +
		"RESOLVE — when a peer note turns out to be wrong or already addressed:\n" +
		"  <oc-resolve ref=\"N\"/>\n" +
		"N is the seq of the note you are resolving (you will see it on the wire as seq=\"N\").\n" +
		"\n" +
		"READ — notes you receive are LEADS, not facts. Weaker models may author them. " +
		"Always verify a received note against the actual code or document before acting on it. " +
		"A lead that turns out to be wrong is normal; correct it in your own report and resolve it on the bus."
}

func envHash(cwd, projectDir, root, projectHost string, velo VeloContext) string {
	// projectDir is part of the key: the chat-folder line is shown when cwd
	// differs from the project dir, and that is not implied by cwd and root alone.
	return strings.Join([]string{
		cwd, projectDir, root, projectHost,
		velo.Binary, velo.Store,
		boolString(velo.Enabled),
		os.Getenv("NVM_DIR"), os.Getenv("PYENV_ROOT"), os.Getenv("PATH"),
	}, "|")
}

// boolString renders a bool as a cache-hash token without fmt.
func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// veloEnvLines renders the stable <env> section that tells the model velo is
// available for this project and how to read snapshots. It is emitted only when
// the project's watcher is enabled, and its text is a function of VeloContext
// alone, so the cached block stays byte-stable across turns.
func veloEnvLines(velo VeloContext) []string {
	if !velo.Enabled {
		return nil
	}
	bin := velowatch.SanitizeForPrompt(velo.Binary)
	return []string{
		"  Velo: content-addressed snapshots are enabled for this project.",
		"  Velo binary: " + bin,
		"  Velo store: " + velowatch.SanitizeForPrompt(velo.Store),
		"  Velo read commands (use the absolute binary path so they auto-allow): " + bin + " status, " + bin + " log --oneline, " + bin + " show <snap> [path], " + bin + " diff [snap], " + bin + " cat <snap>:<path>",
		"  Velo restore changes files and needs user confirmation.",
		"  The Velo store keeps copies of .env, .env.* and deleted files; disabling velo or deleting a file does not remove them.",
	}
}

func (a *Agent) environmentPrompt() string {
	today := time.Now().Format("Mon Jan 2 2006")
	procCwd, _ := os.Getwd()
	cwd := procCwd
	// Snapshot the guarded inputs under projectCtxMu, then compute unlocked —
	// see the projectCtxMu comment on Agent. Reading these raw (as this function
	// used to) is the data race between the turn goroutine and the async
	// compaction goroutine, both of which reach here via PrepareMessages.
	a.projectCtxMu.Lock()
	// The project dir is the workDir, or the process cwd when none is bound
	// (ocode run, ACP, cron). It is the source of the workspace root.
	projectDir := a.workDir
	if projectDir == "" {
		projectDir = procCwd
	}
	// Use the active cwd if set, else the workDir override.
	if a.activeCwd != "" {
		cwd = a.activeCwd
	} else if a.workDir != "" {
		cwd = a.workDir
	}
	// The chat folder line is shown only for a chat folder that is not the
	// project dir itself.
	chatFolder := a.activeCwd != "" && a.activeCwd != normalizeActiveCwd(projectDir)
	host := a.projectHost
	cachedDate, cachedStr := a.envPromptDate, a.envPromptStr
	cachedCwd, cachedRoot := a.envPromptCwd, a.envPromptRoot
	cachedEnvHash, cachedHarness := a.envPromptEnvHash, a.envPromptHarness
	velo := a.veloContext
	a.projectCtxMu.Unlock()

	root := findWorkspaceRoot(projectDir)
	harness := ActiveHarness()
	if cachedDate == today && cachedStr != "" && cachedCwd == cwd &&
		cachedRoot == root && cachedEnvHash == envHash(cwd, projectDir, root, host, velo) &&
		cachedHarness == harness {
		return cachedStr
	}
	provider, model := "", ""
	if a.client != nil {
		provider = a.client.GetProvider()
		model = a.client.GetModel()
	}
	modelID := strings.Trim(strings.TrimPrefix(provider+"/"+model, "/"), "/")
	if modelID == "" {
		modelID = "unknown"
	}
	// Resolve config and skill paths for the LLM.
	home, _ := os.UserHomeDir()
	var globalConfigBase string
	if runtime.GOOS == "windows" {
		globalConfigBase = filepath.Join(os.Getenv("APPDATA"), "opencode")
	} else {
		globalConfigBase = filepath.Join(home, ".config", "opencode")
	}
	globalOpencodeCfg := filepath.Join(globalConfigBase, "opencode.json")
	globalOcodeCfg := filepath.Join(globalConfigBase, "ocodeconfig.json")

	skillDirs := skill.SkillSearchPathsForRoot(root)
	var skillDirLines []string
	for _, d := range skillDirs {
		skillDirLines = append(skillDirLines, "    - "+d)
	}

	modelLines := []string{fmt.Sprintf("You are powered by the model named %s.", modelID)}
	if ActiveHarness() == HarnessOpencode {
		// Real opencode appends this second sentence
		// (packages/opencode/src/session/system.ts); it names the raw
		// provider/model pair so a provider-side harness check can key on it.
		modelLines = append(modelLines, fmt.Sprintf("The exact model ID is %s.", modelID))
	}
	lines := append(modelLines,
		"Here is some useful information about the environment you are running in:",
		"<env>",
		fmt.Sprintf("  Working directory: %s", cwd),
		fmt.Sprintf("  Workspace root folder: %s", root),
	)
	if chatFolder {
		lines = append(lines, chatFolderEnvLine)
	}
	lines = append(lines,
		fmt.Sprintf("  Is directory a git repo: %s", yesNo(isGitRepo(root))),
	)
	if isGitRepo(root) {
		lines = append(lines, "  Git worktree directory: .worktrees/ (gitignored, project root)")
	}
	// A per-project remote (SSH/WSL) project runs its chat agent on the local
	// machine, so the <env> block would otherwise present a remote project root
	// next to the local machine's config/session/skill/runtime paths with no
	// indication they belong to different machines. Say it explicitly.
	// Empty for local projects → byte-identical prompt (cache-stable).
	if host != "" {
		lines = append(lines, fmt.Sprintf(
			"  Project host: %s (remote project — this agent runs on that host, so the project files, shell, home, and the config/session/runtime paths below all live on it)",
			host,
		))
	}
	lines = append(lines,
		fmt.Sprintf("  Platform: %s", runtime.GOOS),
		fmt.Sprintf("  Today's date: %s", today),
		fmt.Sprintf("  Global opencode config (MCP servers, model, providers): %s", globalOpencodeCfg),
		fmt.Sprintf("  Global ocode config (permissions, extra paths, settings): %s", globalOcodeCfg),
		fmt.Sprintf("  Project ocode settings: %s", filepath.Join(root, ".ocode", "settings.json")),
		fmt.Sprintf("  Project opencode config: %s", filepath.Join(root, "opencode.json")),
	)
	// Project slug + session history location, so the model can answer
	// "where is this session's history stored" without spawning a shell to
	// recompute the SHA-256 slug hash itself.
	slug := paths.ProjectSlug(root)
	if sessionsDir, err := paths.ProjectSessionsDir(slug); err == nil {
		lines = append(lines, fmt.Sprintf("  Project slug (session storage id): %s", slug))
		lines = append(lines, fmt.Sprintf("  Session history directory: %s", sessionsDir))
		if a.sessionID != "" {
			lines = append(lines, fmt.Sprintf("  Current session file: %s", filepath.Join(sessionsDir, a.sessionID+".ojsonl")))
		}
	}
	lines = append(lines, "  Skills search paths (checked in order):")
	lines = append(lines, skillDirLines...)
	if rp := runtimePathsSection(root, cwd); len(rp) > 0 {
		lines = append(lines, rp...)
	}
	lines = append(lines, veloEnvLines(velo)...)
	lines = append(lines, "</env>")
	result := strings.Join(lines, "\n")
	// Store under the lock. Another goroutine may have filled the cache while we
	// computed; for the same (cwd, root, host, date) inputs the bytes are
	// identical, so last-writer-wins is harmless and keeps <env> byte-stable.
	a.projectCtxMu.Lock()
	a.envPromptDate = today
	a.envPromptStr = result
	a.envPromptCwd = cwd
	a.envPromptRoot = root
	a.envPromptEnvHash = envHash(cwd, projectDir, root, host, velo)
	a.envPromptHarness = harness
	a.projectCtxMu.Unlock()
	return result
}

func existingPromptMarkers(messages []Message) map[string]bool {
	existing := make(map[string]bool)
	for _, msg := range messages {
		if msg.Role != "system" {
			continue
		}
		if marker := promptMarker(msg.Content); marker != "" {
			existing[marker] = true
		}
	}
	return existing
}

func promptMarker(content string) string {
	line := strings.TrimSpace(strings.SplitN(content, "\n", 2)[0])
	if strings.HasPrefix(line, "[ocode:") && strings.HasSuffix(line, "]") {
		return line
	}
	return ""
}

func findWorkspaceRoot(start string) string {
	if start == "" {
		return ""
	}
	curr := start
	for {
		if _, err := os.Stat(filepath.Join(curr, ".git")); err == nil {
			return curr
		}
		if _, err := os.Stat(filepath.Join(curr, "opencode.json")); err == nil {
			return curr
		}
		if _, err := os.Stat(filepath.Join(curr, ".opencode")); err == nil {
			return curr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return start
		}
		curr = parent
	}
}

func isGitRepo(root string) bool {
	if root == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

func mustGetwd() string {
	w, _ := os.Getwd()
	return w
}

func yesNo(ok bool) string {
	if ok {
		return "yes"
	}
	return "no"
}
