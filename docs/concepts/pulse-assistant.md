---
type: Concept
title: Pulse assistant — overview chat that reads and, with approval, acts on sessions (server side)
description: 'Server side of the Pulse assistant: one global chat session (pulse_ id, dedicated root, state.json) that reads every local session and terminal and, through permission-gated write tools, sends messages, runs allowlisted slash commands and resolves asks. Endpoints (assistant, pulse-model, pulse-system-prompt), config keys, model slot, system-prompt override and per-turn board plus memory injection (user-role, never system-role), the permission design, assistant-owned memory files, recap deadline, exclusion from the board, and known limits. Also records that the session-communication subset is exposed to every non-Pulse session via sessionCommTools() and the two general endpoints GET /api/sessions/{id}/comm-status and POST /api/sessions/{id}/queue.'
tags:
  - pulse
  - assistant
  - sessions
  - tools
  - server
  - api
  - prompt-cache
timestamp: 2026-11-29T17:21:50Z
---
# Pulse assistant — overview chat that reads and, with approval, acts on sessions (server side)

## Purpose

The assistant answers "what is going on?" on the Pulse dashboard
([pulse-dashboard.md](pulse-dashboard.md)): which sessions need attention, what a
session did, what a terminal printed. It is ONE global chat that can read every
local session and terminal of this server process. Its read tools run freely.
Its write tools (message a session, run a slash command, answer an ask) go
through the normal permission dialog, see "Permission design".

The session-communication subset of these tools is no longer Pulse-only: every
non-Pulse session gets it through `sessionCommTools()` (see
[inter-session-communication.md](inter-session-communication.md)). Terminal,
memory and activation tools remain Pulse-only. This page describes the full set;
that page covers the shared subset, its wiring and the HTTP surface.

## Identity and root

- It is an ordinary server chat session, so persistence, SSE streaming,
  `GET /api/sessions/{id}`, `POST /api/sessions/{id}/message` and the per-session
  model override (`PUT/DELETE /api/sessions/{id}/model`) work unchanged.
- Its id starts with `pulse_` (`pulseSessionPrefix`, `isPulseSession`), followed by
  the same timestamp and random suffix other session ids use.
- Its project root is `<GlobalDataDir>/pulse` (`pulseAssistantRoot`, created 0o755
  on demand). The root is **not a project**: no CLAUDE.md, discovery or dir docs
  load for it, and it is not in `allowedProjectRoots` (that list is a security
  boundary). `sessionSearchRoots` adds it to the SessionManager's search space only,
  so a message sent after a restart still finds the transcript.
- Exactly one id is persisted as the CURRENT chat, in `<root>/state.json` as `{"session_id": "..."}`,
  written atomically (`secretfile.WriteFileAtomic`) under `Handler.pulseMu`. It is
  never stored in `ocodeconfig.json`. A state file whose id is not `pulse_` plus
  `[A-Za-z0-9_-]+` (`isValidPulseChatID`) is rejected with a 500, not repaired; fix or
  delete `state.json` to recover.
- Minting persists an EMPTY transcript (title "Pulse assistant", pulse root) before
  the id is returned or the agent registered, so `GET /api/sessions/{id}` and the
  advisor pin find it. If `state.json` names an id whose transcript is gone, the
  next `GET /api/pulse/assistant` logs it and mints a new id.

## API

| Route | Response |
|---|---|
| `PUT /api/pulse/assistant` | Body `{"session_id": "pulse_..."}`. Makes an earlier chat current. `400` for an id outside `pulse_` plus `[A-Za-z0-9_-]+` (`isValidPulseChatID`; the id becomes a path segment, so a traversal id is refused before any file is probed), `404` when its transcript is gone, `409` while the CURRENT chat is mid-turn, compacting or paused on an ask (switching would hide that chat). Returns the same body as GET. |
| `POST /api/pulse/assistant/new` | Starts an empty chat and makes it current under `pulseMu`; the previous transcript stays on disk. Same `409` rule as PUT. Registers only, never pre-builds the agent. Returns the same body as GET. |
| `GET /api/pulse/assistant/chats?limit=&offset=` | `{chats: [{session_id, title, created_at, updated_at}], total, offset, limit, current}`, newest first by `updated_at`. `limit` defaults to 20, capped at 100; `limit<1` or a negative offset is `400`. Lists only `pulse_` transcripts in the pulse root. |
| `GET /api/pulse/assistant` | `200 {"session_id": "pulse_...", "model": "<effective model id>"}`. First call mints and persists the id; every call registers the session entry but does NOT build the agent: the first message builds it through the normal path (a pre-build under the endpoint's profile resolution differed from the message path's and forced a rebuild plus an illegal bootstrap transition). `400 no model configured` when neither slot nor chat model is set. |
| `GET /api/config/pulse-model` | `200 {"model": "..."}`, empty string when unset. |
| `PUT /api/config/pulse-model` | Body `{"model": "..."}`; empty string clears. `400` when the `model` key is absent. Returns `{"model": "..."}`. |
| `GET /api/config/pulse-activation-model` | `200 {"model": "<configured or empty>", "effective": "<model the activation gate uses>"}`. |
| `PUT /api/config/pulse-activation-model` | Body `{"model": "typesafe/<model>"}`; empty string clears (back to `typesafe/jev-latest`). `400` for a model that is not a decision backend (`agent.DecisionBackendName`), since the gate asks typed questions and never generates text. Persisted by `config.SavePulseActivationModel`; applies on the gate's next judge call. |
| `GET /api/config/pulse-system-prompt` | `200 {"prompt": "<operator instructions or empty>", "default": "<built-in prompt with the tool list rendered>", "effective": "<exact prompt the assistant sees — built-in plus appended instructions if any>"}`. `prompt` is what the operator wrote (empty = none); `default` is `pulseBaseSystemPrompt`; `effective` is `pulseSystemPrompt`. |
| `PUT /api/config/pulse-system-prompt` | Body `{"prompt": "..."}`; empty string clears; `400` when the key is absent. Persisted by `config.SavePulseSystemPrompt` and re-applied to the live assistant (`Agent.SetSystemPromptOverride` is atomic), so it takes effect on its next model call, no rebuild. |
| `GET /api/config/pulse-auto-receive` | `200 {"enabled": true|false}`. Whether the assistant auto-receives stop indicators from other sessions. |
| `PUT /api/config/pulse-auto-receive` | Body `{"enabled": true|false}`. Persisted; takes effect immediately. |
| `GET /api/config/pulse-auto-gap-ms` | `200 {"gap_ms": 2000}`. The quiet gap (ms) after the last stop indicator before the assistant processes it. |
| `PUT /api/config/pulse-auto-gap-ms` | Body `{"gap_ms": <ms>}`. Must be >= 0. Persisted. |
| `GET /api/config/pulse-auto-compact` | `200 {"enabled": true|false}`. Whether the assistant auto-comacts its own context. |
| `PUT /api/config/pulse-auto-compact` | Body `{"enabled": true|false}`. Persisted; takes effect immediately. |
| `GET /api/config/pulse-compact-thresholds` | `200 {"token_threshold": 250000, "pct_threshold": 80}`. Auto-compaction thresholds; whichever is reached first triggers compaction. |
| `PUT /api/config/pulse-compact-thresholds` | Body `{"token_threshold": <n>, "pct_threshold": <n>}`. Persisted. |

All of these sit behind `authMiddleware`, like `GET /api/pulse`. Handlers:
`HandlePulseAssistant`, `HandleGetPulseModel`, `HandleSetPulseModel`
(`internal/server/pulse_assistant.go`).

### Inter-session communication endpoints

Two general session endpoints carry the same feature outside the assistant
([inter-session-communication.md](inter-session-communication.md)):

| Route | Response |
|---|---|
| `GET /api/sessions/{id}/comm-status` | `{session_id, project_path, title, turn_active, goal?, todo?, last_message, message_count}`. `404` for an unknown session. The live transcript is used when the session lock can be taken without blocking (`TryLock`), otherwise the persisted copy; `last_message` is the last non-empty assistant message; `goal` and `todo` are omitted when unset. |
| `POST /api/sessions/{id}/queue` | Body `{"content": "..."}`. Persists the user message, appends it to the session pending queue and drains it when the session goes idle (`scheduleQueueDrain`). `202 {session_id, queued: true}`; `400` when content is empty; `404` for an unknown session; `429` when the queue already holds 10 messages. |

Handlers: `HandleSessionCommStatus`, `HandleSessionQueue`
(`internal/server/handler_session_comm.go`), registered in
`Server.registerRoutes`.

## Config keys

- `ocode.pulse_model` (string): model slot. Written only by
  `config.SavePulseModel`, a targeted load-modify-write (never a snapshot save).
- `ocode.pulse_system_prompt` (string): the operator's extra instructions,
  appended to the built-in prompt as a final "Operator instructions" section
  (`pulseCustomPromptHeader` / `pulseCustomPromptTail`). The built-in prompt — tool list
  (`pulseBaseSystemPrompt`, `{{TOOLS}}` filled from registered tools), the per-line
  stop-report format (`<project>`/`<session>`: waiting for `<kind>` — `<summary>`), the
  "N stops this round, nothing needs me." terminal rule, and the activation-gate
  protocol (`activation_read` / `activation_write`) — is preserved unchanged. Empty value
  = built-in prompt alone (byte-identical, prompt-cache stable). Edited through
  `/api/config/pulse-system-prompt`; reset button "Clear instructions".
- `ocode.pulse_activation_model` (string): decision-judge model for the activation gate
  (see "Activation gate"). Empty uses `typesafe/jev-latest`. Edited through
  `/api/config/pulse-activation-model` (or `ocodeconfig.json`); the condition itself is not
  config, it lives in the assistant's private root.
- `ocode.pulse_auto_receive` (bool): when `true`, the Pulse assistant
  automatically receives stop indicators (turn done, permission ask, question ask,
  task complete) from other sessions. Default `false` (off). Edited through
  `/api/config/pulse-auto-receive`.
- `ocode.pulse_auto_gap_ms` (int): quiet gap (ms) after the last stop indicator
  before the assistant processes it. Default `2000` (2s). Edited through
  `/api/config/pulse-auto-gap-ms`.
- `ocode.pulse_auto_compact` (bool): when `true`, auto-compacts the assistant's
  own context when it hits the token or pct threshold. Default `false` (off).
  Edited through `/api/config/pulse-auto-compact`.
- `ocode.pulse_compact_token_threshold` (int): token count at which auto-compaction
  fires. Default `250000` (250k). Edited through `/api/config/pulse-compact-thresholds`.
- `ocode.pulse_compact_pct_threshold` (int): percent of model context window at
  which auto-compaction fires. Default `80`. Edited through
  `/api/config/pulse-compact-thresholds`.

## Model slot resolution

`effectiveSessionModel` for a `pulse_` session: per-session override (transcript
metadata) > `ocode.pulse_model` > the server's default chat model. Changing the
slot needs no restart: every message calls `reconcileProfileAgent`, which compares
the desired model with the live agent's and rebuilds on the next turn. A running
turn finishes on the old model.

## Prompt override and board snapshot

Built in `buildAgentSession` when `isPulseSession(id)`, via
`configurePulseAgent`:

- **Tools**: no builtins, no plugin/MCP tools. `Agent.RestrictToTools` replaces the
  whole tool map (NewAgent registers bash/task/advisor itself) and turns discovery
  off. The read tools and `memory_write` get explicit `allow` permission rules; the
  tools marked **asks** get none (see "Permission design"). Non-Pulse sessions do not
  run `configurePulseAgent`; they get the shared subset via `sessionCommTools()`
  instead (see [inter-session-communication.md](inter-session-communication.md)).
- **System prompt**: `Agent.SetSystemPromptOverride` makes `BasePromptMessages`
  return one stable system message, replacing the env block, mode, recap and
  project context. Default text is `pulseBaseSystemPrompt` (built-in) with the
  tool list filled from registered tools plus the operator's custom instructions
  appended (`pulseSystemPrompt`); with no custom instructions the result is
  byte-identical to the built-in prompt (`CLAUDE.md` "Prompt Cache Stability"). The
  prompt can never advertise a tool that is not installed; a short custom instruction
  (e.g. "Answer in at most two sentences.") cannot delete the contract-carrying
  sections (tool list, stop-report format, grouping rule, activation-gate protocol).
- **Board**: `Agent.SetPulseSnapshot(h.pulseBoardSnapshot)`. Each Step appends one
  block wrapped `[ocode:pulse]` ... `[/ocode:pulse]`, one line per live row:
  `status | project basename | session_id | title (<=80 runes) | ask or current task (<=120 runes)`.
  Rows come from `buildPulseRows(gatherPulseInputs(live))` in board order, capped at
  60 (`pulseBoardMaxRows`), with a header stating shown-of-total.
  The same block then carries a **running terminals** section from
  `renderPulseTerminals(h.pulseTerminalRows())`: one line per terminal whose
  foreground is a program other than the shell (`terminal_id | project | title | command`),
  capped at 20 (`pulseBoardMaxTerminals`). Idle shells are left out; with none running
  the line reads `No programs running in terminals.` `pulseTerminalRows` memoizes its
  process-table walk for `terminalProcsPollInterval` (1.5 s), so the board, `terminal_tabs`
  and the dashboard poll share one walk. The memo is keyed by the registry generation, so a
  terminal opened or closed shows at once; a command started inside the interval can read as
  idle until the memo expires.
- **Memory section**: the same block carries a second section wrapped
  `[ocode:pulse-memory]`: global memory plus the memory of every project with a row
  on the board (deduped, sorted), each clipped to 8 KB (`pulseMemoryPromptCap`) with
  a `(truncated, use memory_read)` marker. Omitted when nothing is saved. A memory
  read error is logged and shown in the section, never silently dropped.

**Why user-role.** Every system-role message is hoisted into the cached `system`
block by the provider builders (`collectAndRemoveSystemMessages`). The board
changes every turn, so a system-role copy would bust the whole prompt cache. It is
a tail block like `injectTodoTail`/`injectNotesTail`, never persisted. Memory
changes between turns too (`memory_write`, a project going live), so it rides the
same user-role block. The system prompt itself is constant per session, so it
caches.

## Auto-receive of stop indicators

When `ocode.pulse_auto_receive` is `true`, the Pulse assistant automatically
receives stop indicators from other sessions: turn done, permission ask, question
ask, task complete. These surface on the board as rows with `needs_permission` or
`needs_question` status, and the assistant sees them on its next turn via the
`[ocode:pulse]` block.

A quiet gap (`ocode.pulse_auto_gap_ms`, default 2000 ms) debounces rapid-fire
indicators: the assistant only processes after the gap elapses with no new
indicator. The Pulse assistant window on the dashboard shows a pulsing badge and
plays a short ding when a new stop indicator arrives while auto-receive is on.

The setting is persisted in `ocodeconfig.json` and toggled through
`/api/config/pulse-auto-receive` (and `/api/config/pulse-auto-gap-ms` for the
gap). Default: off.

## Activation gate

Auto-receive alone only puts stops on the board; nothing starts the assistant until the
operator types. The **activation gate** (`internal/server/pulse_activation.go`,
judge `agent.JudgePulseActivation` in `internal/agent/pulse_activation.go`) makes
notifications push, without paying for an assistant turn per notification:

1. The assistant writes an English **activation condition** with `activation_write`
   (for example "wake me when a session fails, asks a permission or question, or a build
   terminal finishes; skip routine turn completions"). It is stored at
   `<pulse root>/activation.md`, atomic, max 4000 characters
   (`PulseActivationMaxConditionLen`). Empty clears it.
2. A loop (`pulseActivationLoop`, ticks every 2 s while an `/api/events` client is
   connected, exits 30 s after the last one, restarted by `GET /api/pulse/assistant`)
   refreshes the stop-indicator transitions, waits for the quiet gap
   (`ocode.pulse_auto_gap_ms`), then judges the new batch.
3. The judge is slot `pulse_activation` (default `typesafe/jev-latest`, override
   `ocode.pulse_activation_model`): one `choice` question, `wake` or `skip`, sent as
   structured state `{condition, events[<=20]}` through the shared state budget.
   A `wake` needs confidence >= 0.5 (`pulseActivationMinConfidence`).
4. Only a confident `wake` calls `HandleSendMessage` (async) on the current assistant
   chat with a user-role message opening `[ocode:pulse-activation]` that lists the events
   as data (each summary one line, clipped). That is the only thing that starts its LLM loop.

**Indicator kinds** recorded: `turn_done`, `terminal_stop`, and (new with the gate)
`permission_ask` / `question_ask`, recorded once on the transition into an ask
(`recordPulseAskStops`, called from `gatherLivePulseInputs`). The assistant's own session
never produces indicators.

**Fail toward saving tokens, never toward waking.** No condition, auto-receive off, no
assistant chat minted yet, an unconfigured judge, a judge error, an invalid answer, a
low-confidence `wake` or an over-budget state all leave the assistant idle. The stop is
still on the board for the next turn. An error is recorded in the decision log and its
batch is resolved, so one failing judge cannot wedge the gate on the same batch.

**Bursts are processed in bulk, deferred, never raced** (`pulseActivationTick`):

- *Debounce.* A backlog is judged once its newest indicator has been quiet for
  `ocode.pulse_auto_gap_ms`, so a burst is one judge call, not one per notification. A steady
  trickle cannot starve it: the oldest indicator waits at most 30 s
  (`pulseActivationMaxHold`), and a full chunk is judged at once.
- *Coalescing.* Repeats of the same (kind, id) collapse to the latest with an `(xN)` count
  (`coalescePulseStops`), so the judge's budget goes to distinct events.
- *Chunks.* At most `PulseActivationBatchMax` (50) indicators are judged per pass, oldest
  first, and the cursor moves only past that chunk. A bigger backlog is judged on the next
  passes; nothing is truncated away.
- *Hold, don't drop.* No judge call is spent while the assistant is mid-turn, compacting,
  paused on an ask, or inside the 15 s cooldown after a wake
  (`pulseActivationMinInterval`); the backlog keeps growing and is judged as one bigger batch
  later. If the assistant becomes unavailable *during* the judge call (the operator typed),
  or the send itself loses that race, the verdict is parked as a *held wake* and delivered
  on a later pass **without a second judge call**. A held wake is delivered before anything
  newer is judged, and is dropped as `stale` after 5 min or when the condition is rewritten.
- *A judge failure is not a verdict.* A timeout, backend error or missing key leaves the
  cursor where it is and retries the same stops with exponential backoff (5 s, 10 s), at most
  3 consecutive attempts (`pulseActivationJudgeTries`); only then is the batch given up on
  and logged as `error`. A transient outage therefore cannot swallow a permission ask.
- *Nothing to judge against means no scan.* With auto-receive off, no condition, or no
  assistant chat, a pass does not scan sessions or the terminal process table; it only moves
  the cursor to the current counter (`pulseActivationSkipHistory`) and drops any held wake. So
  the ring can be trimmed again, and switching the gate on later never replays old stops.
- *Cooldown starts at the attempt.* `lastWake` is set before the send and restored if the
  send fails, so nothing reading it while the (async) send is in flight sees a stale value.
- *Stale verdicts.* `activation_write` bumps a generation after writing the file, and a pass
  reads the generation before the condition. A verdict made under an older condition is
  recorded as `stale` and never sent. A write also moves the cursor past the existing
  backlog and drops any held wake.
- *No re-entrancy.* `tickMu.TryLock` makes a second concurrent pass a no-op, so one batch is
  never judged or woken twice. The cursor, the held wake and `lastWake` are only advanced by
  the pass holding it (plus the condition write, which only moves the cursor forward).
- *One stop, one indicator.* Detection is "snapshot live state, then apply the transition
  to the previous-state maps". `pulseDetectMu` serialises that whole pass
  (`gatherLivePulseInputs`, `detectPulseTerminalStops`), because the gate's tick and the
  board poll both run it: an older snapshot applied after a newer one would reset the
  previous-state and report the same stop twice.
- *An ask is reported once even across eviction.* `pulsePreviousAsk` keeps a mark per session
  and drops it only when the session is seen without an ask, or after an hour unseen
  (`pulseAskMarkTTL`); a session evicted while its ask is pending and restored with the same
  ask is the same stop.
- *The judge request is size-bounded.* Every event field is clipped (kind 40, project 80, id
  120, summary 200 runes), and `pulseActivationState` keeps the MARSHALLED state under 64 KB
  by shrinking summaries (200, 80, 0) and adding a top-level `clipped` note so the judge knows
  it sees partial text. If even that does not fit it refuses, which is a judge failure (retried,
  never a wake).
- *The ring never drops an unjudged stop.* It is trimmed to 200 (`pulseStopIndicatorMax`),
  but only below the gate's cursor; unjudged indicators are kept up to a hard cap of 1000,
  and dropping past that is logged.
- *Restart.* The cursor is re-seeded on every loop start, so stops recorded while no
  dashboard was connected are history, not replayed as news. The loop is also started from
  `/api/events` (after the client subscribes), and its idle exit re-checks the subscriber
  count under the lock `startPulseActivation` takes, so it is never left stopped with a
  client connected.
- *Last check before sending.* The condition generation is re-read immediately before the
  send, so a rewrite that lands after the verdict still cannot wake on the old condition.
- *Lock order* is `pulseDetectMu` -> `pulseMu` -> `pulseAct.mu`, never reversed; `h.mu` is a leaf. No lock is held
  across the process-table walk (`detectPulseTerminalStops` walks first), a judge call or a
  send.

Indicators recorded before the loop first started, or before the latest `activation_write`,
are history and are never judged. Decision outcomes: `woke`, `skipped`, `deferred` (held),
`stale`, `error`.

**Tools** (`activation_read`, `activation_write`) carry explicit allow rules like
`memory_write`: they only touch the assistant's own file, cannot act on any session, and
the worst a bad condition does is wake the assistant, whose write tools still ask the
operator. `activation_read` returns `{prompt, max_chars, judge_model, auto_receive,
active, recent_decisions, note?}`; `recent_decisions` is the last 20 gate outcomes
(`woke`/`skipped`/`deferred`/`stale`/`error`, token counts) from memory, so the assistant can see what its
condition did and tune it. `active` is `auto_receive && prompt != ""`; the `note` says
why when it is false.

**Why a decision judge and not the small chat model.** The gate runs on every stop, so it
must cost far less than a turn, and a decision backend returns a typed choice with a
confidence rather than free text (see the decision-judge rules in `CLAUDE.md`). It
therefore needs a decision backend: with none configured the gate never wakes.

## Auto-compaction of the assistant's own context

When `ocode.pulse_auto_compact` is `true`, the Pulse assistant auto-compacts its
own context after each turn if it exceeds either threshold, whichever is reached
first:

- `ocode.pulse_compact_token_threshold` (default 250000 tokens)
- `ocode.pulse_compact_pct_threshold` (default 80 percent of model context)

This is independent of the global compaction config (`ocode.compact`). The check
runs after every Pulse turn and uses `LastInputTokens`/`CompactedContextTokens`
against `ModelWindow(model)`. Persisted through
`/api/config/pulse-auto-compact` and `/api/config/pulse-compact-thresholds`.
Default: off.

## Tools

Read tools: `internal/server/pulse_tools.go`; write tools: `pulse_tools_write.go`;
memory tools: `pulse_memory.go`. Built by `h.pulseTools()`, all `Parallel()`. Results are JSON strings; lists are sorted; each result is capped at
`pulseToolResultCap` (24 KB) by `pulseCapped`, which keeps the most useful items
and appends `"truncated": true` as the trailing field. Errors are returned as
errors, never as an empty result. Arguments decode strictly: an unknown field is an
error.

**Exposure.** The table below is the full set. Every non-Pulse session gets
`sessionCommTools()` instead: `h.pulseTools()` minus every `terminal_*`,
`memory_*` and `activation_*` tool. That leaves `pulse_board`, `session_read`,
`session_recap`, `session_ask`, `project_list`, `agent_runs`, `session_send`,
`session_new`, `session_close`, `session_command`, `permission_resolve`,
`question_answer`, `question_dismiss` and `host_connect`. Read tools get an allow
rule; the ask tools keep the normal permission dialog. See
[inter-session-communication.md](inter-session-communication.md).

| Tool | Args | Returns | Limits |
|---|---|---|---|
| `pulse_board` | `scope?` live (default) / all | `{items: [PulseRow], hosts_unavailable?: [{host, reason}]}`: this server's rows as `GET /api/pulse` plus the rows of every connected remote host, merged in board order; a remote row carries `host` | cap drops tail rows; a remote host that is not connected or does not answer contributes no rows and is named in `hosts_unavailable` (see "Remote hosts") |
| `session_read` | `session_id`, `host?`, `last?` 1-200 (30), `search?` | `{session_id, host?, project_path, title, goal?, todo?, messages: [{index, role, content, tool_calls?: [{name, args}]}]}` | content 2000 runes, args 200 runes, rune-safe; cap drops OLDEST messages; `search` is case-insensitive over content, `index` is absolute; `goal` is the live or persisted goal state and `todo` the persisted plan, both omitted when unset; child (`_child_`) sessions readable; the assistant's own id is refused |
| `session_recap` | `session_id`, `host?` | `{session_id, recap}` via `Handler.recapSessionCtx` | runs a model call under a 90 s deadline (`pulseRecapTimeout`); a timeout is an error naming it, never "Recap timed out." text; own id refused |
| `project_list` | none | `{projects: [{path, name, host?, kind?, group?, connected?}]}`: every project in the store, local and remote (SSH/WSL) | sorted by host then path (local first); `connected` appears on remote projects only and says whether this server holds a live connection to the host right now, without dialing |
| `host_connect` | `host` | `{host, state: "connected"\|"connecting"\|"failed", error?, retry_after_seconds?}` | **allow rule, no per-call ask**; the host must be the host of a saved project, and the connect uses that project's path and port. Starts the connect in the background and returns after at most `remoteConnectWaitBound` (2 s); `connecting` means check `project_list` or the board later. Never reconnects a connected host, never forces or supersedes an attempt in flight, and leaves a host alone for 30 s after an attempt (`pulseHostConnectCooldown`), answering from the last result |
| `terminal_tabs` | none | `{projects: [{project, host?, remote_error?, terminals: [{id, title, osc_title?, live, running, command?}]}]}`: open tabs from `internal/termtabs`, joined with the live registry | sorted by host then project, terminal id; `live` = a shell is running, `running` = a program other than the shell is in the foreground, `command` names it. A remote project (tab key `<host>::<path>`) carries its `host`, which `terminal_read`/`terminal_screen` take; its live state comes from that host's own server, and a host that is not connected or does not answer lists its tabs without live state and says why in `remote_error` |
| `terminal_read` | `terminal_id`, `host?`, `lines?` 1-1000 (100), `offset?` (default 0), `head?` (default false) | `{terminal_id, host?, project, head?, offset?, lines, has_more_before?, has_more_after?, truncated?, line_clipped?}` | ANSI stripped, `\r` redraws collapsed (a line ending in `\r` shows its last redraw, so progress bars do not read as blank; a redraw that erases the line with `CSI K`/`CSI J` shows it empty), 2000 runes per line; a tail read counts `offset` back from the end, so repeated calls page backwards; `head` reads from the start and `offset` then counts forward; only the newest (or oldest) `pulseTerminalWindowBytes` (1 MiB) of the history log is reachable, read in 256 KB chunks; each call reads the output as it is at that moment, not a pinned snapshot, so paging a still-writing terminal can overlap or skip lines (the history endpoint pins a byte cursor; this read does not); same access gate and project boundary as `GET /api/terminal/{id}/history`; a remote terminal needs its `host` (see "Remote hosts"); the cap drops the far end (OLDEST lines of a tail page, NEWEST of a head page) and sets `truncated` |
| `terminal_screen` | `terminal_id`, `host?` | `{terminal_id, host?, project, cols, rows, lines, truncated?}` via `renderPulseScreen` (`internal/server/pulse_screen.go`) | the current screen of a live terminal, laid out at its pty size (`cols`×`rows` from the registry), replayed from the newest 256 KiB of its log pinned to one snapshot; plain text, ANSI and cursor moves applied, trailing blank rows dropped, visible rows only (not scrollback); an ESC-led window start, so no sequence tail prints as text; a terminal with no reported size, or not live, is an error, never a guessed size; same access gate and project boundary as `terminal_read`; the cap drops the TOP rows (the bottom holds the prompt) and sets `truncated` |
| `memory_read` | `scope` global/project, `project_path?` | `{scope, path, content}`; empty content = nothing saved | project scope needs a path in `allowedProjectRoots()` |
| `memory_write` | `scope`, `project_path?`, `content` | `{scope, path, bytes}`; full replace, atomic | ~30k tokens (`pulseMemoryTokenBudget`) = 90 KB at 3 bytes/token (`pulseMemoryCap`), over-cap rejected; the system prompt tells the assistant to keep only important, durable notes |
| `session_send` | `session_id`, `content`, `queue?`, `host?` | `{session_id, accepted: true}`; starts an async turn via `HandleSendMessage`. With `queue: true` on a busy target: `{session_id, queued: true}` | **asks**; refuses the assistant's own id, child ids and unknown sessions. A target that is mid-turn, compacting or paused on an ask is refused unless `queue: true`, in which case the message is persisted, pushed onto its pending queue (cap 10) and drained when it goes idle (`scheduleQueueDrain`). On an idle target `queue` is ignored and the send starts immediately. The pre-check is re-checked at dispatch: a turn that starts after it refuses the send (`turnOptions.refuseIfBusy`, under `cancelMu`), and a synchronous turn can still slip past that check. A session on a connected remote host is supported: `host?` (or the session's fresh board row) must name a saved project's connected host (`pulseWriteTargetHost`), and the send goes to that host's own `/message` (`{content, async: true}`) or `/queue` (`{content}`) through `pulseRemotePostJSON` — the only send path; the busy pre-check reads the host's `state` (`turn_active`, `compacting`, `pending_asks`), and a missing field or a failed read refuses rather than assuming idle |
| `session_command` | `session_id`, `command`, `args?` | `{session_id, command, result}` where `result` is the operation's own JSON | **asks**; fixed allowlist `/btw` `/cancel` `/compact` `/recap` `/title`, anything else is an error listing them, no send-as-text fallback |
| `permission_resolve` | `session_id`, `request_id`, `decision` allow/deny | `{session_id, request_id, decision, accepted: true}` via `HandleResolvePermission` | **asks**; unknown request id is an error; always_* decisions are not offered |
| `session_ask` | `session_id`, `host?` | `{session_id, permissions: [PermissionEvent...], questions: [QuestionEvent...]}` (empty arrays when nothing is pending) | read; details of the pending permission/question ask(s) a session is paused on — tool for permissions, header/question/options/multiple for questions; use before resolving so the request_id and available options are known. Unless terminal access is enabled (the same gate as `pulseTerminalRows`), a permission keeps only `request_id`, `tool`, `scope` and `agent_name`; an unknown session is an error |
| `permission_resolve` | `session_id`, `request_id`, `decision` allow/deny | `{session_id, request_id, decision, accepted: true}` via `HandleResolvePermission` | **asks**; unknown request id is an error; always_* decisions are not offered |
| `question_answer` | `session_id`, `request_id`, `answers` | `{session_id, request_id, accepted: true}` via `HandleAnswerQuestion` (same payload as `POST /api/questions`) | **asks**; unknown request id is an error. Each answer is `{header, question, answers: [{label, text, custom}]}` — labels select an option, `text`+`custom` sends a free-text/custom entry, `multiple` allows several choices per question. |
| `question_dismiss` | `session_id`, `request_id` | `{session_id, request_id, dismissed: true}` via `HandleDismissQuestion` | **asks**; cancels a pending question without answering it (no continuation turn). "Switch tab" for a multi-question prompt means answering each question in its own `answers` entry. |
| `session_new` | `project_path`, `host?`, `content` | `{session_id, project_path}`; starts a new local chat session with an initial message via an async `POST /api/chat` (202). On success the SERVER registers a background chat tab in that project (`Store.AddTab` in `internal/tabs/tabs.go`) and publishes `tabs_changed`; every viewer sees the tab without anyone's active tab changing, and it works with zero viewers (e.g. an activation wake). The server-side registration is deliberate: the assistant can create sessions while no Pulse drawer is open, and a drawer-local listener would miss them | **asks**; local only — remote/WSL hosts refused; a tab-add failure is logged and the tool still returns success, because the session already exists and erroring would duplicate it on retry |
| `session_close` | `session_id` | `{session_id, closed: true}` | **asks**; refuses the assistant's own session, child sessions, unknown ids |
| `terminal_new` | `project_path?`, `host?`, `title?` | `{terminal_id, host?, project_path?}`; starts a new pty shell, locally or on a connected remote host | **asks**; Unix-only (Windows refuses); refuses unregistered projects, gated on terminal access. With `host` the path must be a saved project of that host and the host connected; the shell is created by a websocket attach on the host and left detached (see "Remote hosts") |
| `terminal_kill` | `terminal_id`, `host?` | `{terminal_id, host?, killed: true}`; kills the shell, removes history and shared tab entry | **asks**; refuses a terminal whose project is not a registered project root. With `host` the terminal must be live on that host and in one of its saved projects |
| `activation_read` | none | `{prompt, max_chars, judge_model, auto_receive, active, recent_decisions: [{at, events, outcome, detail, input_tokens?, output_tokens?}], note?}` | read; allow rule; see "Activation gate" |
| `activation_write` | `prompt` (full replacement, `""` clears) | same body as `activation_read` after the write | allow rule (own file only); over 4000 characters is rejected and the old condition kept; a write skips the backlog recorded before it |
| `agent_runs` | `session_id?` | `{sessions: [{session_id, runs: [...nested children]}]}` | transcripts omitted, results 500 runes; sessions without runs omitted; the assistant is excluded |

### Terminal tools

`terminal_tabs`, `terminal_read` and `terminal_screen` let the assistant see terminals:
which are open, which is running a program, what a terminal printed, and what a
full-screen program such as `claude` is showing now. They are read-only. Nothing
in this set writes to a terminal, and the terminal send tool is not built.

**Scope: Pulse assistant only.** All three tools are defined in `pulseTools()`
(`internal/server/pulse_tools.go`). That set reaches an agent in one place:
`configurePulseAgent`, called from `buildAgentSession` only when `isPulseSession(id)`.
The built-in toolset that ordinary sessions get (`tool.InitBuiltinToolsWithComputerDriver`)
does not contain either name. The Pulse agent is restricted to the Pulse set with
`RestrictToTools`. `TestTerminalToolsAreOnlyForThePulseAssistant`
(`internal/server/handler_pulse_terminal_scope_test.go`) pins both directions: an
ordinary agent never lists them, and a Pulse agent lists only Pulse tools and includes
them. Do not register a terminal tool anywhere else. Add it to `pulseTools()` and the
scope test will say whether it leaked. The rest of `pulseTools()` is not Pulse-only:
`sessionCommTools()` exposes the session-communication subset to every non-Pulse
session (see [inter-session-communication.md](inter-session-communication.md)).

**What the tools return**

- `terminal_tabs` returns the open tabs, grouped by project, from `internal/termtabs`.
  Each terminal carries `live` (a shell is running), and when live also `running` (a
  program other than the shell is in the foreground) and `command` (that program's
  command line). The live join reads the process table on each call.
- `terminal_read` returns N lines of a terminal's output history with ANSI codes stripped.
  `lines` is 1–1000, default 100. By default it returns the last lines. `offset` pages
  back from the end. `head: true` reads from the start instead, and then `offset` counts
  forward. Only the newest or oldest `pulseTerminalWindowBytes` (1 MiB) is reachable,
  read in 256 KB chunks, because the history reader caps each call. The page reports
  `has_more_before` and `has_more_after`. A still-writing terminal is not pinned: each call
  reads the output as it is at that moment, so paging can overlap or skip lines. The
  history HTTP endpoint pins a byte cursor; this read does not. When the window holds no
  newline on the read side, one line is cut at the window edge: its bytes are returned (a
  line-based offset cannot reach them otherwise), and `line_clipped: true` marks the first
  line (tail) or last line (head) as a fragment.

- `terminal_screen` returns a live terminal's current screen as text, at the pty's own
  size, the same screen the dashboard row shows. It replays the newest 256 KiB of the log
  (`pulseTerminalScreenBytes`) through an emulator (`charmbracelet/x/vt`, pinned in
  `go.mod`). Use it for full-screen programs: `terminal_read` returns the frames of a
  repainting program as a jumble of lines. The size is the one the browser last reported
  (`cols`/`rows` on the registry entry). A terminal with no reported size is an error that
  says to open it in a browser, not a guessed screen.
  Known gap: a wide character whose cells reach the last column is dropped. In the
  exact-fit case the text after it also lands on the wrong row. The dashboard card, on
  xterm, keeps it. The tool strips `ESC[3J` from the
  input before writing, since x/vt would otherwise blank the visible screen on it. See
  `docs/gotchas/pulse-screen-emulator-parity.md`.

**Remote hosts**

A remote (SSH/WSL) project's shells and sessions live in the host's own `ocode serve
--remote`, so nothing in this process's registries describes them. `project_list`
shows which remote projects exist and whether their host is connected. The terminal
tools reach a remote terminal by asking that host's server over the workspace
connection, with the same bearer token the browser proxy injects
(`internal/server/pulse_remote.go`, `pulse_remote_terminal.go`):

- `terminal_tabs` joins each remote project's tabs with the host's
  `GET /api/pulse/terminals`; hosts are asked in parallel. Each host's list has one
  deadline (`pulseRemoteTimeout`, 8 s) shared by all its pages. A host with more than 50
  pages of 200 terminals is an error, never a shorter list: a truncated list would make
  `terminal_kill` report a live terminal as not live (`pulseRemoteLive`). A tab key's host
  part counts only when it is a saved host (`pulseSplitTabKey`), so a local path that
  contains `::` is never read as a host.
- `terminal_read` and `terminal_screen` with `host` read the host's
  `GET /api/terminal/{id}/history` page by page through the same window code a local
  log uses (`pulseHistoryReader`), so paging, `head`, `offset`, the 1 MiB window and the
  256 KiB screen replay behave identically. The screen's `cols`/`rows` come from the
  host's live row, so it needs a size the host's browser reported, as a local one does.
- **A read or write tool never dials.** It uses `connectedWorkspace`, so an LLM loop cannot
  start an SSH connect or park on one (CLAUDE.md "Remote connects"). A saved host with no
  live connection is an error naming it, never a retry. The one tool that connects is
  `host_connect`, below; the operator can also connect by opening a project of that host.
- **`host_connect` is the only dialing tool, and it is bounded.** It is allowed without a
  per-call ask because it can only reach hosts the operator already saved, and it does what
  opening a project of that host does. It goes through `workspaceForPort`, so the connect
  runs in the background, every caller waits at most 2 s, and a connect already in flight
  is joined, not duplicated. On top of the registry's 5 s failed-connect memory the tool
  keeps its own 30 s per-host cooldown (`pulseRemoteConnectState`), because a model
  retrying in a loop would otherwise start an SSH connect every few seconds. It has no
  `force` (a stuck "connecting" stays the operator's Reconnect action in the UI) and no
  config or restart side effects. A repeat call inside that cooldown reports the background
  attempt's real error once it has failed. The system prompt tells the model to call it only
  when the operator asks about, or asks to connect, a host the board lists under "Remote hosts
  not shown", and to check again on a later turn after `connecting`.
- **Admission is the browser proxy's.** The host must be the host of a saved project, and
  the terminal's path must be a saved project of that host. A saved `~/app` matches only
  the host path that the host reported for it when this server registered the project
  (`pulseRemoteSavedPath`). The host's `POST /api/projects` answer carries the path it
  stored, which is the only place the expansion is known. The match is exact, never a
  suffix match. A `~` project whose expansion is not known yet matches nothing.
  `pulseRemoteRegisterTilde` registers the host's saved `~` projects before a terminal is
  matched, so this still holds after a restart of this server. The project is registered on
  the host first (`ensureRemoteProject`), as the proxy does, because the host's history
  endpoint admits only registered projects. The saved path is what is registered and what
  keys the tab store. The history request names the host's own path of the project
  (`pulseRemoteProjectPaths`).
- **`session_send` reaches a remote session, through the host.** `pulseWriteTargetHost` is
  the admission: an optional `host` argument or the session's fresh board row
  (`pulseRemoteSessionHost`), which must be a saved project's host
  (`pulseRemoteSessionHostOK`) with a live workspace (`pulseRemoteHostConnected`);
  otherwise the tool refuses and never dials. The busy pre-check reads the host's
  `GET /api/sessions/{id}/state` (`turn_active`, `compacting` and `pending_asks`); a
  missing field or a failed read is an error, never an assumed-idle send. A busy target
  is refused unless `queue=true`, and the send goes to
  the host's own `POST /api/sessions/{id}/message` (`{content, async: true}`) or
  `POST /api/sessions/{id}/queue` (`{content}`) through `pulseRemotePostJSON` — the host's
  handler is the only send path, never a second implementation. The other write tools stay
  local-only.
- The local `terminalAccessAllowed()` gate applies to remote output too: it reaches the
  model provider from this process, so the remote host's own gate is not the only one.
- `terminal_new` with `host` creates the shell on the host: the host spawns a pty when a
  websocket attaches with a new `terminal_id` (`HandleTerminalWS`), so the tool attaches
  with a fresh `pulse-term-<ns>` id, waits for the attach frame, and closes the socket.
  The host keeps a detached shell for `terminalDetachTTLRemote` (24 h) and the browser
  reattaches to it by id. The tab is stored under `<host>::<path>` like any remote tab.
  The path must match a saved project of that host verbatim, and the project is
  registered on the host first. If the attach fails after the websocket upgrade (a bad
  first frame, the read deadline), the shell already exists, so the tool sends
  `DELETE /api/terminal/{id}` to the host (`pulseRemoteDiscardTerminal`) and returns the
  attach error. A failed `terminal_new` leaves neither a shell nor a tab.
- `terminal_kill` with `host` asks the host for its live terminals, requires the id to be
  there and its project to be a saved project of the host (the host's kill endpoint takes
  only an id, so that check lives here), then `DELETE /api/terminal/{id}` and drops the tab.
  It registers the host's saved `~` projects first, so a live terminal of a `~` project is
  matched after a restart.
- Both write tools stay **asks**: each call raises the permission dialog.

**Remote sessions on the board.** `pulse_board` and the per-turn board merge every
connected host's own `GET /api/pulse` rows (`pulseBoardRows`, up to 3 pages of 100 per
host), tagged with `host`, into the one board order (`sortPulseRows`). The board's project
column reads `name@host` for a remote row. A host that is not connected, or fails, adds
no rows and is listed under "Remote hosts not shown:" (and `hosts_unavailable`) with the
reason, so absence is never read as "nothing running there". The merge sits in front of an
LLM call, so it is bounded. Hosts are asked in parallel. One host's fetch has one 3 s
deadline for all its pages (`fetchPulseRemoteRows`), so a slow host is not charged a
timeout per page. Rows are cached for 5 s, and a failed host is left alone for 30 s
(`pulseRemoteBoardCache`). A cached row or failure belongs to the connection it was
fetched over, so after a reconnect (a new workspace) it is refetched rather than served
for its TTL. Concurrent callers on a cold cache share the fetch already in flight for that
host and scope (`pulseRemoteFlight`), so N racing turns cost one `/api/pulse` request. The
session host that a write refusal names (`pulseRemoteSessionHost`) comes only from fresh,
successful rows of a connected host (2 min). Only the assistant's board merges hosts;
`GET /api/pulse` itself stays this server's sessions.
`session_read`, `session_recap` and `session_ask` take the row's `host` and ask the host's
`GET /api/sessions/{id}` (newest N, or the whole transcript for a search), `/recap` and
`/state`; message indexes are absolute within the host's transcript. A remote project's
memory is not injected (project memory keys on local paths). `session_send` reaches a
remote session through the host's own message/queue handler (see the bullet above); the
other write tools (`session_command`, `permission_resolve`, `question_answer`,
`question_dismiss`, `session_close`) still refuse a remote session with an error naming
the host.

**Access**

- `terminal_read`, `terminal_screen`, the per-turn board's running-terminal block, and
  every `command` value go through `terminalAccessAllowed()`: server auth or a loopback bind. The gate is
  checked inside `pulseTerminalRows`, so the board and `terminal_tabs` share it. On
  Windows the gate is a stub that returns false.
- `terminal_tabs` still lists tab ids and titles without the gate. Only the live fields
  are gated. This is a known gap, recorded in the Known limits below.

**The same data for the UI.** The web Pulse dashboard does not use these tools. It reads
`GET /api/pulse/terminals` for the live terminals (see `pulse-dashboard.md`, "Terminals
section"). The terminal endpoints `GET /api/terminal` and `GET /api/terminal/{id}/history`
serve the Processes tab and the terminal panel. All of these apply the same gate.

## Permission design

The read tools, `memory_write` and `activation_write` get explicit `allow` rules in
`configurePulseAgent`. The tools marked **asks** (`pulseToolAsk`) get NO
rule, so the permission manager's default applies: every call becomes a normal
permission ask that the assistant window renders as a dialog, and the operator can "always
allow" from it like any tool. `memory_write` is exempt because it only replaces the
assistant's own size-capped notes under its private root. The system prompt tells
the model to use write tools only when the operator's CURRENT message explicitly
asks for that action on that session.

The write tools call the existing HTTP handlers in-process (`pulseCall`, a
response recorder with no network), so the real rules (RC-bridge routing, profile
reconcile, ask matching, always-allow guards) stay in one place. A handler status
of 400 or above becomes a tool error carrying the handler's message.

For a non-Pulse session, `buildAgentSession` appends `sessionCommTools()` and sets
an allow rule for every tool with `ask == false` (board, transcript, recap, ask
inspection, project list, run list, `host_connect`). The ask tools keep no rule, so
each call raises the normal permission dialog for that session exactly as it does
for the assistant. There is no separate comm permission mode.

### `permission_resolve` and human-only asks

`permission_resolve` is an ask tool, so it runs through `pulsePermissionResolveTool`
(`internal/server/pulse_tools_write.go:478`). Before delegating to
`HandleResolvePermission` (`internal/server/handler_permissions_resolve.go:180`), the
Pulse caller reads `h.livePendingAsks(session_id)`
(`internal/server/handler_session_state.go:143`) and runs the human-only guards
(elevation, browser box start, browser escape hatch, login-state) only over that
live view (`internal/server/pulse_tools_write.go:513-531`). An `allow` is now
refused unless the exact requested `request_id` is present in that view
(`internal/server/pulse_tools_write.go:534-536`); a nil view (no resident agent, or
`TryLock` failure) or a view containing only asks for other request ids therefore
fails closed. The reason: `livePendingAsks` can return nil or a partial view, while
`HandleResolvePermission` has no human-only guard on a plain allow and waits briefly
for a resident ask, so a stale or partial view could otherwise approve a
human-only ask. `deny` is unchanged: it always passes through, and the resolver
reports a missing ask itself (`no pending permission found for request_id`).
Covered by `TestPermissionResolveRefusesAllowWithoutLiveAsk`
(`internal/server/pulse_tools_write_test.go:193`), which checks both the nil view and
a live view containing only a different request id.

## Memory layout

`<pulse root>/memory/global.md` and `<pulse root>/memory/projects/<slug>.md`, where
`<slug>` is `memory.ProjectSlug` (the same key `internal/memory` uses; memoised in
`pulseSlugCache` because it spawns git). Separate from the user/project memory of
`internal/memory`.

Live state wins over disk in `session_read`: a resident session's in-memory
transcript is used when its lock can be taken without blocking (`TryLock`, because
a running turn holds it for the whole turn), otherwise the persisted copy.

Deviations from the first spec, kept deliberately: `agent_runs` takes an optional
`session_id` and groups by session because `/api/agents/runs` is per-session (with
no session it returns nothing); the run view omits message transcripts, which would
exhaust the cap on one run; the ANSI stripper is a small regexp in
`pulse_ansi.go` because the repo's existing strippers are unexported in `tui` and
`shell`.

## Exclusion from the board

`buildPulseRows` skips any `pulse_` id (and its children) in both passes, so the
assistant never appears as a card, never counts as a child, and is absent from
`pulse_board`, the injected board and `agent_runs`. Tested in `pulse_rows_test.go`.

## Not built yet

- Always-allow decisions through `permission_resolve` (only allow/deny are exposed;
  harmful operations must stay a human click).
- Reading or writing memory for remote (SSH/WSL) projects.
- Acting on remote sessions beyond `session_send` (commands, permission and question
  answers, close), and stop indicators from remote hosts.

## Known limits

- `terminal_tabs` lists tab ids and titles without the terminal access gate; only the
  live fields (`running`, `command`) are gated. Gate the whole tool, or accept that tab
  ids and titles reach the model, and record which in this list.
- `terminal_read` returns only the newest or oldest 1 MiB of a terminal's history, and a
  still-writing terminal is not pinned, so paging can overlap or skip lines.
- Cross-process blindness carries over from Pulse: the assistant sees only this
  server process's live sessions (and, for `scope=all`, the disk listing of local
  projects). Sessions held by another `ocode` process are invisible until they
  persist.
- Remote (SSH/WSL) projects: their terminals and sessions are readable through `host` (see
  "Remote hosts"), but only while connected. Sessions are the host's live registry plus
  what its `/api/pulse` reports; this server's disk scan never reaches them. `session_send`
  reaches a remote session through its host; acting on one otherwise (command, permission
  and question answers, close) is not built.
- Stop indicators and the activation gate cover this server's sessions and terminals only;
  a remote host's turn-done, ask or terminal-stop never wakes the assistant.
- A remote host is readable only while connected from this server. The assistant can start
  a connect with `host_connect` but not force or restart one.
- The board is a point-in-time snapshot built when the turn starts; the model must
  call tools for fresher data.
- Idle eviction (30 min) drops the live agent like any session; `GET
  /api/pulse/assistant` or the next message rebuilds it from the transcript.

## Web surface

- `web/src/components/Pulse/PulseAssistantWindow.tsx` reuses the real chat surface (`ChatPanel`
  + `ChatInput`) and now exposes a **Logs** tab beside Chat. Both panels are force-mounted and
  CSS-hidden while inactive so the log SSE stream and scroll position survive tab switches.
  `LogPanel` is scoped to the assistant's own `pulse_...` session id (`host={undefined}`),
  streams through `/api/logs` / `/api/logs/stream` with `session_id=pulse_...`, and offers the
  standard kind filter and clear behaviour.

## References

- `internal/server/pulse_assistant.go`, `pulse_tools.go`, `pulse_terminal.go`
- `internal/server/pulse_remote.go`, `pulse_remote_terminal.go` (remote hosts: `project_list`, remote tabs, remote log reader)
- `internal/server/pulse_activation.go`, `internal/agent/pulse_activation.go` (activation gate)
- `internal/agent/pulse_assistant.go` (`SetSystemPromptOverride`, `SetPulseSnapshot`, `RestrictToTools`)
- `internal/server/agent_session.go` (`buildAgentSession` pulse branch and the non-Pulse `sessionCommTools()` wiring)
- `internal/server/handler_session_comm.go` (`comm-status`, queue)
- [inter-session-communication.md](inter-session-communication.md) (shared subset and HTTP surface)
- Tests: `handler_pulse_remote_test.go` (remote hosts), `pulse_activation_test.go` (server and agent), `handler_pulse_assistant_test.go`, `pulse_tools_test.go`, `pulse_rows_test.go`, `session_comm_test.go`, `internal/agent/pulse_assistant_test.go`
