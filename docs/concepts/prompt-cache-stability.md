---
type: Concept
title: Prompt Cache Stability
description: 'Anthropic prompt-cache prefix order and the rules for any change that touches tools or the base prompt: deterministic tool order, sticky sets, role-determines-caching, tail injection by volatility, breakpoints, and the one-time busts from the browser tool schema (the backend-neutral rewrite, the wait-for-load and navigate sentences, and the frames and then_text arguments) and the static [ocode:htr_routing] fragment.'
resource: CLAUDE.md
tags:
  - prompt-cache
  - anthropic
  - tools
  - discovery
timestamp: 2026-12-17T04:19:33Z
---
# Prompt Cache Stability

Anthropic prompt caching reads one linear prefix in a **fixed order: `tools` →
`system` → `messages`** (breakpoints set in `internal/agent/client.go` — system
~:4112, last tool ~:4154, and the last two user-role messages via
`applyAnthropicConversationBreakpoints` ~:4475). Because tools come
first, **any change to the tools array invalidates the `system` block and the
message prefix too** — they sit downstream of tools in the prefix. This is the
dominant cost when adding features that vary what gets sent.

The agent's base system prompt now also includes a static `[ocode:recap]`
contract fragment (`recapPromptContent` in `internal/agent/prompt.go`), a const
so it is cache-safe and re-cached the prefix once when it shipped.

## Two one-time busts shipped together (browser backend note)

- **The `browser` tool's schema text changed.** `browserTool.Definition`'s
  `description` went from `"Drive browser tabs (Chrome, on the machine running
  this session). …"` to the backend-neutral `"Drive browser tabs on the machine
  running this session. …"` (`internal/server/browser_tool.go:421`).
  `Description()` (`browser_tool.go:370`) is already neutral. This is a tools
  array change, so it invalidated the **whole** cached prefix once — `tools`,
  then `system`, then `messages` — for every session that carries the tool. It is
  a one-time re-cache, not a per-turn cost. Leaving a backend name in the schema
  would have made the tools array claim something the `htrcli` surface cannot
  honour (it can drive the client's Firefox too), so neutrality is the correct
  state; do not restore a backend name to "fix" the re-cache.
- **A new static `[ocode:htr_routing]` system fragment appeared.** It is
  `htrRoutingPromptContent` (`internal/agent/prompt.go:52`), appended directly
  after `[ocode:browser_routing]` in `BasePromptMessages`
  (`prompt.go:331-333`). It is a `const` and its gate is the config flag
  `browser.htr_enabled` (default true,
  `internal/config/ocodeconfig.go:1850`), never daemon health — the text itself
  tells the model to verify with `command -v htrcli` and `htrcli health` — so the
  prefix stays byte-stable while the daemon starts and stops. It re-cached the
  `system` block once for sessions with the flag on; flipping the setting
  re-caches it once more, exactly like any other prompt-shape change. The gate
  does not require the session to have the `browser` tool: the fragment describes
  the machine's shell CLI availability, not this agent's toolset. Pinned by
  `TestHTRRoutingPromptGatedOnConfig` (on, off, nil-config, and `system` role).

## Browser tool schema: two more one-time busts (2026-11-16)

Two later changes to the `browser` tool's schema each invalidated the whole cached
prefix once, for every session that carries the tool. Neither varies per turn.

- **The wait-for-load sentences (committed in `a2633873`).** The tool description
  gained "open, navigate, back, forward and reload wait for the page to load before
  returning; the result says whether it finished." and "navigate opens a new tab
  when none exists." Nothing else in the schema changed in that commit.
- **`frames` and `then_text` (uncommitted when this was written).** `Definition`
  gained two properties: `frames` (an array of 1 to 4 integer millisecond offsets)
  and `then_text` (a string). It also gained one description sentence ("To see what
  an action causes, add frames … or then_text … to click, key, type or fill."), and
  the `timeout` property's description changed from "wait only" to "wait and
  then_text only". The schema is `browserTool.Definition` in
  `internal/server/browser_tool.go`; the code is in `internal/server/browser_frames.go`.

Both changes are static text, so the tools array stays byte-stable after each
re-cache. Keep per-turn facts (open tabs, the current page, a backend name) out of
the description: that is the rule the neutral rewrite above relies on.

## Rules for any change that touches tools or the base prompt

- **Never put per-turn-varying content in `tools` or `system`.** `LoadContext`
  (system) must be a function of stable, preload-time state (config flags), not
  of a per-turn computed result.
- **`GetToolDefinitions` must emit a deterministic order** (`sort.Strings` over
  names). `a.tools` is a map — unsorted iteration randomizes the tools array
  every turn and busts the cache on every request.
- **Tool sets that grow must be grow-only/sticky within a session** (see the
  discovery `Session`). A no-new-attachment turn then sends a byte-identical
  tools array → full cache hit; only growth turns pay a re-cache.
- **Discovery candidates pass through the TypeSafe relevance judge before
  attaching.** `Session.Select` ranks and returns not-yet-attached candidates
  *without* mutating the sticky set; `RunDiscovery` then judges them and seeds
  only those that meet the lenient shared floor. The judge may only veto: not
  connected, a transport/decode error, or a missing answer all fail open (seed
  everything). It never changes `renderDiscoveryContext` — the names-index stays
  a function of the doc set. See `docs/concepts/discovery-typesafe-judge.md`.
- **Discovery must never fail open the MCP tool gate.** `discoveryAllows`
  (`internal/agent/discovery_glue.go`) gates MCP tools to the sticky attached
  set and consults NO warm/corpus state — a cold embedder cache is the normal
  first turn, so a cold turn legitimately starts with **zero** MCP tool
  definitions and `discover_more` is the recovery path. The only fail-open is
  `disco == nil || !disco.enabled`. A failed `Session.Select` attaches nothing
  for that turn and never sets `disco.enabled = false`. **Every** attach path is
  judged (per-turn `runDiscovery` and on-demand `discover_more` both run
  `judgeDiscoveryCandidates` before `Seed`); a second unjudged attach path is a
  bypass. See `docs/concepts/discovery-mcp-tool-gating.md`.
- **doc_search results pass through the same TypeSafe relevance judge before
  the context subagent sees them** (`newDocToolsWithJudge` with
  `Agent.docSearchJudge()`, nil when TypeSafe is not connected; filtering runs
  before `get_top` body inlining; fail-open like discovery). Shared mechanics
  live in `judgeRelevanceQuestions` (`internal/agent/relevance_typesafe.go`);
  see `docs/concepts/doc-search-relevance-judge.md`.
- **Role determines caching, not array position — because of the hoist.** The
  Anthropic builder (`chatAnthropic` → `collectAndRemoveSystemMessages` in
  `client.go`) pulls **every `system`-role message — including tail ones — into
  the top-level `system` field**, which carries `cache_control`. So a
  `system`-role message appended at the tail is NOT in the uncached suffix; it
  rides the **cached** system block. Consequence: any tail `system` injection
  whose content **varies per turn** (e.g. growing) rewrites and busts the whole
  cached system prompt. Every volatile tail injector is therefore user-role:
  `injectNotesTail`, `injectTodoTail`, `injectDirMDTail`, `injectLSPDelta`,
  `injectCwdChangeTail` (the `[ocode:cwd]` note for a chat folder that moved
  after the env prompt was rendered; `internal/agent/active_cwd.go`).
- **LSP diagnostics are message-level, never system-role** (`internal/agent/
  lsp_inject.go`). A single-file write tool (`write`, `edit`, `multiedit`,
  `replace_lines`, `format`) re-syncs its file with the language server and
  waits up to 2s for a fresh publish; non-empty diagnostics are appended to
  that tool's result (transcript history, byte-stable once persisted). Files
  whose diagnostics changed elsewhere (package-level fallout, user edits
  between turns) are rendered once as a `[ocode:lsp]` user-role tail block by
  `injectLSPDelta` before each model call; the agent keeps a per-URI
  fingerprint of what it last reported, so an unchanged store adds nothing.
  LSP server problems (binary missing) stay out of the prompt entirely: they
  ride `Message.Notice` via `NoticedError` and show only in the transcript UI.
- **Per-turn UI state and transcript notices are user-role too.** The TUI file
  selection (`[ocode:selection]`) is appended by `PrepareMessages` at the
  tail as user-role, not by `BasePromptMessages` (which is system-only and
  takes no per-turn arguments). Background agent/process completion notices
  (`[ocode:event]`) and "add file to context" blocks (`[ocode:context]`) are
  persisted as user-role transcript messages with an explicit marker line so
  the model still reads them as out-of-band. Never persist a `system`-role
  transcript message for anything that can happen more than once per session.
- **Subdirectory `CLAUDE.md`/`AGENTS.md`/`OCODE.md` are lazy and volatile**
  (`internal/agent/dir_docs.go`). After a path-touching tool succeeds
  (`read`, `write`, `edit`, `multiedit`, `replace_lines`, `format`, `lsp`,
  `ast`, `glob`, `list`, `grep`, and every `edits[].path` of
  `multi_file_edit`; `apply_patch` is not covered), the agent walks from the
  touched path up to the project root, exclusive, and queues each unseen
  directory's docs for one user-role `[ocode:discovery]` tail block before the
  next model call. A directory is seen once per session; compaction
  (`runCompact`) clears the seen set because the injected blocks were never
  persisted and are gone with the splice.
- **Per-model hard triggers belong in `{MODEL}.OCODE.md`, not in a shared
  fragment.** A model-specific file (e.g. `minimax-m3.OCODE.md` — renamed from the wildcard `minimax-m*.OCODE.md` on 2026-10-21; see the wildcard-vs-exact boundary note below) is injected as the `[ocode:model_context]` system message
  (`internal/agent/prompt.go`), so it sits in the cached prefix **for that
  model only** — it cannot change any other model's behaviour, and it does not
  re-cache the prefix for anyone else. The shared `docPromptContent` fragment
  is a `const`, so editing it re-caches the system prefix **once for every
  model**. When a behaviour needs to differ per model (e.g. a weak model that
  skips the `context`-agent routing rule), put it in the per-model file; only
  change the shared fragment when the rule is genuinely universal. A shared
  `prompt.go` fragment for this trigger was tried and reverted: its isolated
  arm (9/18) was statistically indistinguishable from the arm with both
  changes (p = 0.34) while it re-caches the system prefix for every model, so
  the per-model `OCODE.md` file is the only shipped change.
  - **Do not put a carve-out in a hard trigger.** A soft exception ("direct
    grep/read is correct for a path you already know exactly") becomes a
    licence the model grants itself: measured on `minimax-m3.1-flash-free` in
    a 42-run A/B, a trigger WITH that carve-out scored 0/12 delegations, while
    the same trigger with the carve-out removed scored 9/18 (Fisher exact
    two-sided p = 0.004; 22% fewer tool calls; correctness 18/18 vs 12/12) —
    the model's own reasoning quoted the rule and then used the exception to
    override it. A hard trigger is either unconditional or it is not a hard
    trigger.
  - **A per-model file is inert until it is committed.** `readContextFileAt`
    (`internal/agent/context.go`) uses the git HEAD version of a tracked file
    when the working tree has unstaged changes, so an uncommitted
    `{MODEL}.OCODE.md` edit is silently ignored at load time (it logs "using
    HEAD version of ... due to unstaged changes"). Verify with
    `agent.LoadModelContextWithSourceAt(root, "<model-id>")` after committing.
- **Anthropic breakpoints (`applyAnthropicConversationBreakpoints` in
  `client.go`):** tools (last tool), system (single block), and the last two
  user-role messages (tool results are user-role). The marker on the most
  recently appended turn is what lets the next request read the whole prior
  transcript from cache; the old placement on the FIRST user message cached
  nothing after turn one. Do not add a fifth marker — Anthropic allows four.
- **Split tail injection by volatility (`injectDiscoveryContext` is the model):**
  - *Stable* content (e.g. the discovery name index + prompt contract — names
    don't change turn to turn) → **`system`-role** → hoisted into the cached
    system block, so it caches.
  - *Volatile* content (e.g. attached-skill full descriptions and attached
    project-doc full file content, which grow with the sticky set) →
    **`user`-role** → `collectAndRemove` leaves it in the messages array
    (uncached suffix), where it coalesces with the current user turn and never
    busts the system cache. Wrap it in the `[ocode:discovery]` marker so the
    model reads it as system-origin, not user speech.
- **Markdown docs are part of the discovery corpus (`md_discovery.go`).** Every
  project `*.md` except the always-on briefing set (`AGENTS.md`, `CLAUDE.md`,
  `OCODE.md`, `.cursorrules`, `.opencode/rules/*.md`, which `LoadContext` injects
  in full) **and files inside an active OKF knowledge bundle's `docs/` directory**
  (owned by the knowledge system — nothing from it is injected into the prompt;
  `knowledge_lookup` / the `context` sub-agent retrieve any concept doc on
  demand) is a `Kind:"md"` Doc whose `Text` is an LLM summary (small model when
  configured, else the main client), cached at `.ocode/md-summaries.json` keyed
  by file content (mtime+size gate, then sha256). The first activation runs a
  **blocking** pass (`mdSummarizePass`, bounded concurrency `mdSummaryWorkers`)
  so the corpus is fully summarized before the turn proceeds; failed
  summarizations are negative-cached (`mdFailBackoff`) and never become
  placeholders. The names-index lists `path — summary`; the full file content is
  attached to the volatile tail only on query match. Editing a doc invalidates
  its summary on the next throttled scan (`mdScanThrottle`), so `/doc-sync` edits
  are reflected automatically.

## Wire-only dedup of trailing duplicate user messages

`dedupeTrailingUserMessages` (`internal/agent/message_tail_dedup.go`, called at
the top of `GenericClient.ChatWithContext`, `client.go:927`) collapses duplicate
sends in the trailing user-run of the transcript **in the outgoing provider
payload only** — the UI and the persisted transcript keep every message the user
sent.

- **One funnel.** It runs in `ChatWithContext`, the single path every transport
  passes through (Anthropic Messages, chat/completions, OpenAI Responses,
  Google, WebSocket), so no transport needs its own call.
- **Deliberately before the redaction safety net.** Redaction rewrites secrets to
  a placeholder, so two genuinely different messages can become textually equal
  *after* it; collapsing those would silently drop a real user turn.
- **Scope: the maximal suffix of user-role messages, adjacent repeats only.** A
  user message following a real assistant turn is a follow-up, not a repeat, and
  `[a, b, a]` is left alone so the order the user typed survives. When a
  duplicate pair collapses, the newest copy is kept — the content is equal, it
  just carries the later `UserSeq`.
- **Identity: trimmed content + every attached image.** `UserSeq`, `Notice` and
  `DisplayContent` are deliberately excluded: none of them change what the model
  sees, so messages differing only in them are one request.
- **The volatile user-role tail injections join the run.** Discovery, todo
  re-anchor, notes delta, LSP delta, selection and cwd-change blocks are appended *after*
  the user's message, so they are part of that same trailing suffix: they extend
  the run rather than separating a duplicate pair, and their distinct content
  keeps them from being dropped.
- **Cache-safe when there is nothing to trim.** The input slice is returned
  unchanged, so an ordinary turn still sends a byte-identical `messages` array
  and the Anthropic cache breakpoints above do not move.