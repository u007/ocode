# Agent Instructions — ocode

This file is the canonical, always-on briefing for any LLM agent (ocode, Claude
Code, Cursor, etc.) working in this repo. ocode loads it silently and
unconditionally at session start via `internal/agent/context.go` — see
"Context Loading" below. Keep the content here focused on **cross-cutting
rules that affect more than one file**: recurring bug classes, architectural
constraints, and process rules. Feature descriptions belong in `README.md` or
the `skills/ocode-*` catalog, not here.

This repo deliberately has no root `AGENTS.md`: ocode loads only one of the
two when both exist, so a second file would never be seen. Do not recreate it.

## Tech Stack
- Go 1.26.1 (per `go.mod`)
- Charm TUI (Bubble Tea, Lipgloss v2 — note v2 wraps each rune in its own
  SGR sequence; substring assertions on rendered output need `stripANSI` from
  `internal/tui/selection.go`)
- Web/desktop terminal emulator: `ghostty-web` (libghostty-vt wasm, canvas 2D), installed from the vendored
  tarball `web/vendor/ghostty-web-0.4.0-<sha>.tgz` built from the `u007/ghostty-web` `security-fixes` fork by
  `web/scripts/pack-ghostty-web.sh`, never from npm. The fork is upstream main after 0.4.0, so it
  reports the mouse itself (removed after `open()`, ocode's `terminalMouse.ts` is the only sender),
  has no OSC handler API, rings `onBell` on OSC terminators, and copies selections itself; ocode's
  wrappers live in `web/src/components/Terminal/` (`terminalStream.ts`, `terminalMouse.ts`,
  `ghosttyInternals.ts`). Details: `docs/concepts/web-terminal-ghostty-web.md`.
- LLM providers: OpenAI, Anthropic, Google, Z.AI, Alibaba, plus the
  `opencode-go` (DeepSeek) and Minimax routes
- `typesafe` (TypeSafe AI System One, model `jev-1.16.0`) is **decision-only**:
  `POST /v1/systemone` answers typed choice/score/noul questions and never
  generates text. `NewClient` builds a `TypesafeClient` whose `Chat` fails
  with `ErrTypesafeDecisionOnly`. Its only consumers are the auto-permission
  judge (`consultPermissionModel` → `askPermissionModelTypesafe`), the
  auto-continue triage judge (`Ocode.AutoContinueModel = "typesafe/<model>"` →
  `runAutoContinueJudgeTypesafe`; it picks one key from the closed
  `autoContinueActions` set, each with a FIXED resume prompt — answer-class
  keys `proceed`/`skip`/`reject` act for the user and are admitted only with the
  `awaiting_confirmation` reason at the permission floor, see
  `docs/concepts/server-auto-continue.md`), the discovery relevance judge
  (`judgeDiscoveryCandidates`) and the doc_search relevance judge
  (`judgeDocSearchResults`; wired only for the context subagent's doc tools).
  All send the request as structured state. Each judge has its own confidence
  floor, scaled to the cost of a wrong decision, and an explicitly configured
  `permissions.auto.min_confidence` always governs the opaque relaxation.
  **Every decision request passes one shared state budget**
  (`prepareDecisionState`, `internal/agent/state_budget.go`): measure the
  MARSHALLED state against the model's budget: `decisionStateBudgetBytes` (64 KB, from Jev's
  stricter 32k `state` limit at ~2 bytes/token; 96 KB at 3 bytes/token let a
  markup-heavy 92 KB verdict through to a `400 max_tokens_exceeded`), or 256 KB for the exact id
  `jev-1.16.0` (`decisionBudgetFor`), which then sends `TypeSafe-Danger-Zone-Long-Context: true`
  only when TypeSafe's default limits could be exceeded (`needsLongContext`: state + longest
  question over 28 KB against 32k tokens, or the whole request over 56 KB against 64k; images
  excluded) (header and budget both come from `supportsLongContext`; no toggle;
  256 KB still fits digit/hex-dense text at ~1 byte/token), then project an allowlist of
  bulky keys to a bounded preview, then REFUSE if it still does not fit. Both
  clients call the same function so clef and Jev cannot drift. Rules that are
  easy to get wrong:
  - **Measure marshalled size, never payload size.** JSON framing is real (a
    100-byte payload marshals to 116 bytes), so a guard or test sized on the
    payload never reaches the comparison it is meant to exercise.
  - **The budget is an estimate and errs toward NOT asking.** There is no real
    tokenizer here; `TestSharedStateBudget_WorstCaseProductionPayloads` is the
    safety net.
  - **Projection must be SIGNALLABLE.** A clipped state carries a structured
    top-level `_projection` field naming what was cut, because the permission
    judge already treats `interpreter.source.truncated` as "do not approve on a
    partial view". A preview the judge is not told about lets it auto-allow a
    `write` on the clipped bytes. Never add a truncation path here without one.
  - **Refusal must not fall back to the other backend**, and must not silently
    send an over-budget state: both callers already surface the error as a
    deferral to the human.
- **`validateAnswer`** (`state_budget.go`) gates whether a returned answer may be
  trusted: type must match the question, `noul`/`confidence`/probabilities in
  [0,1] and finite, a choice must be one actually offered, probabilities must sum
  to 1 within 1e-3. **A rejected answer must KEEP the candidate** — the zero
  value of `Noul` is 0, which reads as "definitely irrelevant" and vetoes, so a
  rejection that fell through to the score comparison would be a fail-*closed*
  bug inside a fail-open system. It is called from exactly one place, the
  relevance judge's per-candidate path; `discoveryAllows` (the MCP tool gate)
  never consults a judge and so cannot fail open.
  **Decision backends go through the `Decider` interface** (`internal/agent/decider.go`)
  — four methods (`Decide`, `DecideCtx`, `GetProvider`, `GetModel`), deliberately
  narrower than `LLMClient` so a decision-only backend cannot reach the chat,
  compaction, small-model or interpreter-effects paths. `*TypesafeClient`
  satisfies it unchanged; `isDecisionModel` is the single place that decides
  which ids route to a decision backend. `resolveDecider(slot)` resolves one of
  twelve `judgeSlot`s (permission, auto_continue, discovery, doc_search,
  code_search, network_guard, content_guard, goal, pulse_activation,
  browser_run, advisor_gate, loop_stuck); all currently default to `typesafe/jev-1.16.0`. Auto-continue
  selection is not a slot: it scores with the verdict's own Decider. Judges label
  their requests with `deciderLabel(client)`
  — provider-qualified, never a hardcoded prefix — so the usage ledger does not
  book one backend's tokens to another.
  **Never** widen `Decider` with a `Chat` method, and never cache a nil decision
  client: a nil is deliberately re-resolved each call so a mid-session `/connect`
  takes effect immediately (`warnedNoAPIKey` in `NewClient` dedupes the "no API
  key" debug line per provider+model, so re-resolving does not spam the log).
  Jev's `confidence` is a distribution-shape statistic that runs below
  `probabilities[choice]`, so never reuse the permission floor for a
  lower-stakes judge. Per-judge detail: `docs/concepts/auto-permission-enforced-categories.md`,
  `docs/concepts/server-auto-continue.md`,
  `docs/concepts/discovery-typesafe-judge.md`,
  `docs/concepts/doc-search-relevance-judge.md`. Never route TypeSafe through the chat,
  compaction, small-model, or interpreter-effects paths.
- Every request to an `opencode*` provider must carry `X-Opencode-Session`, an
  opaque ID stable for one conversation (Zen/Go pin the conversation to one
  upstream for prompt caching; some Go models 400 without it). All transports
  capable of serving `opencode*` providers call `setOpencodeSessionHeader`.
  The identity source is `Agent.SetSessionID` for CLI/server sessions,
  `Agent.SetOpenCodeSessionID` for TUI sessions, or one lazily resolved
  fallback on the owning agent. Compaction, replacement, and side-query
  clients inherit the same identity. New transports must call the helper too.
- Every request to `openrouter` must carry `x-session-id` with the same
  stable conversation ID (OpenRouter's explicit sticky-routing key: pins
  model+provider from turn one so prompt caching engages immediately; also
  groups the session in OpenRouter logs). `setOpenRouterAttributionHeaders`
  sets it alongside the `HTTP-Referer`/`X-Title` attribution headers.
  Because the conversation ID is the session id itself, `/reset-id` re-keys a
  chat to a fresh `ses_…` id (`docs/concepts/session-rekey-reset-id.md`). Any
  new session-id-keyed map or journal must be moved by that path too, or
  `/reset-id` leaves it stranded under the deleted id.

## Git Worktrees
The default location for `git worktree` checkouts is `.worktrees/` in the
project root. The directory is gitignored — worktree contents are
developer-local state and must never be committed.
```bash
git worktree add .worktrees/feature-branch feature-branch
```

A fresh worktree builds a plain `go build ./...` with **no copying**: the only
embed inputs a source build needs are the committed `.gitkeep` placeholders for
`web/dist/` and `cmd/ocode-desktop/embedded-assets/` (a `//go:embed` pattern
matches a directory holding only `.gitkeep`, so the directive compiles while
serving no assets).

The `web/dist/.gitkeep` and `cmd/ocode-desktop/embedded-assets/.gitkeep` placeholders are tracked
and must stay in the tree. Vite's `emptyOutDir` deletes the web one on every direct `vite build`
or `pnpm run build`; the vite config's `closeBundle` hook and `make web-build` both re-create it.
A ` D web/dist/.gitkeep` in `git status` is never an intentional change. Restore it with
`git checkout -- web/dist/.gitkeep`, and never stage or commit its deletion.

The other two embed inputs are **generated, gitignored, and gated behind build
tags**, so a plain build never needs them:

- `internal/browse/cdp/htr-assets.zip` — the `htr` build tag. Produced by
  `make prepare-htr-assets` from out-of-tree HTR sources
  (`htr_assets_embed.go` / `htr_assets_stub.go`).
- `internal/agent/models-snapshot.json` — the `models` build tag. Produced by
  `make models-snapshot`, which fetches models.dev
  (`models_snapshot_embed.go` / `models_snapshot_stub.go`). Without the tag the
  registry resolves from the runtime cache plus a live models.dev fetch, which is
  the same path a stale snapshot already took (`loadRegistry` skips any snapshot
  older than `modelsCacheTTL`).

So a **tagged** build fails loudly with `pattern <file>: no matching files found`
when its input is missing. `make install`, `make desktop`, and
`make desktop-remote-binaries` pass `-tags "htr models"` and depend on both
generators; copy the HTR archive into a worktree before running them:

```bash
git worktree add .worktrees/feature-branch feature-branch
cp internal/browse/cdp/htr-assets.zip .worktrees/feature-branch/internal/browse/cdp/
```

When a worktree (or any checkout) is used as a regression baseline, a
mutation-testing result is only meaningful if the mutant **compiles** — a mutant
that only breaks the build is `INVALID`, never `CAUGHT`. See
`docs/gotchas/mutation-check-mutants-must-compile.md`. When comparing failures
against a pristine baseline, note that a session-local sandbox may deny
`/dev/ptmx`, which fails every pty-dependent test (e.g. `TestTerminalWS*`) at
pristine HEAD too — that is an environment limit, not a regression from your
diff.

## Coding Standards
- Use modular packages in `internal/`.
- Respect `.gitignore` and `watcher.ignore`.
- Follow Go best practices and standard formatting (`gofmt`, `go vet`).
- **A test that overrides `HOME` must use the package's `setHomeTree(t, home)`
  helper, never a bare `t.Setenv("HOME", …)`.** ocode's path resolution is
  deliberately platform-split: `paths.GlobalConfigDir()` ignores
  `XDG_CONFIG_HOME` on darwin but honours it elsewhere, and
  `paths.OcodeGlobalDataDir()` does the mirror image for `XDG_DATA_HOME`. Both
  packages' `TestMain` therefore points the XDG variables at ONE package-wide
  temp dir, so a test that sets only `HOME` gets a private config dir on macOS
  but **shares the package-wide one on Linux** — the file lands where the test
  never looks, and one test observes another test's writes. `setHomeTree` sets
  each XDG variable to the matching XDG-default subdirectory of the same temp
  home, so every platform resolves identically. This cost 44 `internal/config`
  and several `internal/agent` failures that were invisible for as long as the
  suite only ever ran on darwin; CI (ubuntu) is where they surfaced. Never "fix"
  it by clearing the XDG variables in `TestMain` instead — that stops the suite
  exercising the Linux resolution path, which is the path CI runs on.
- **Avoid `git stash` / `git reset --hard` / `git checkout -- <file>` /
  `git clean -fd` as a default coping strategy.** They destroy user state
  the user may not be unable to recover.
  - To *revert a file edit you just made*, prefer the **`undo_file_change`**
    tool: pass the `tool_call_id` of the write/edit/patch/delete/multi-edit/
    replace that produced the change, and it restores exactly the files that
    call touched to their pre-edit state. It is valid within your most recent
    agent steps (default 10, configurable via `ocode.undo_max_age_delta` in
    `ocodeconfig.json`; `0`/unset uses the default), so call it promptly after a
    bad edit. It **refuses** (returns a conflict, leaving the file untouched) if
    any affected file was changed outside ocode's tracked write tools since the
    original call — e.g. the user edited it in an external editor — rather than
    overwriting those changes. (Every file
    write is backed up automatically by the snapshot store, so no extra setup
    is needed.)
  - Only fall back to git (`git checkout`/`git restore`/`git revert`) when you
    specifically need to undo a *commit*, switch branches, or restore files
    the write-snapshot did not capture (e.g. untracked files). Never use
    `git checkout -- <file>` / `git clean -fd` just to undo your own recent
    edits.
  - If a change conflicts, stop and ask; do not unwind the user's working
    tree.
- **Never overwrite production or remote `.env` files** (`.env`,
  `.env.production`, `.env.local`, or any environment-specific variant used
  in deployed/remote contexts) unless the user explicitly requests it.
  These files often contain secrets, API keys, or configuration that is
  different from local dev — blindly replacing them can break deployments
  or leak credentials. When in doubt, ask.

## Local models in the pickers and OCR

A started local model (`local_models` in ocodeconfig.json, the Models view) is
selectable in the MAIN chat and advisor pickers, in both the TUI and the web.
The two surfaces differ on a stopped model, on purpose:

- **TUI** lists every enabled entry and WARMS a stopped one on pick
  (`handleModelCmd` → `warmLocalModelIfNeededCmd`); the advisor warms it in
  `AdvisorTool.ExecuteCtx`, bounded by the call context.
- **Web** main picker lists only a RUNNING model (`GET /api/local/models`,
  `state: "ready"`, read for the SESSION'S host) because an HTTP pick has no
  warm step, and both model setters refuse a stopped `local/` pick through
  `refusedModelNotRunning`: a 409 when the model has a port but nothing serves
  it (or it has no port yet), and a 500 when its config cannot be read. Start it
  in the Models view first. The web advisor picker lists every ENABLED model
  instead, because the advisor starts a stopped one itself (the advisor pick
  goes through `HandleSetAdvisor`, not the model setters); a local advisor that
  is disabled or cancelled is refused with a clear error, never swapped for the
  default model.

The OCR tool (`internal/tool/ocr.go`) reads its settings from disk on every
call, never the captured `OcrTool.Config`. `ocr.model = local/<id>` binds an
ocode local model: the agent injects the resolvers (`NewAgent`), the port is
resolved per call (`LocalModelBaseURL`), and the manifest must carry a vision
projector (`MMProjPath`). The resolve is cancellable (`ExecuteCtx`), so Stop
ends the wait. With no OCR model configured, exactly one running vision-capable
local model is auto-bound (the result says so, and the configured endpoint's key
and LM Studio native mode are dropped); two or more refuse instead of guessing. `internal/tool` cannot import `internal/discovery`
(it would cycle), which is why the resolvers are injected fields.

## Sandbox permission mode

`sandbox` is the fourth permission mode (besides `normal`/`yolo`/`locked`). It is
**write-integrity confinement only** — it does NOT protect secrets or prevent
exfiltration. The live mode is per chat session on the web/desktop server.

- Only the agent **shell tool** (`bash`) is wrapped. The interactive PTY terminal
  and the web `!shell` path run unsandboxed. Reads, exec and network stay open, so
  a sandboxed `python`/`node` can still read `.env`/`~/.ssh`/`auth.json` and POST
  them anywhere; the static Ask checks catch direct commands, not interpreter bodies.
- Static checks apply to **every constituent of a compound command**
  (`cd repo && git stash` asks). The Ask → auto-judge hand-off judges the **whole
  line from `req.Args`**, never `Request.Command`
  (`docs/gotchas/auto-permission-harmful-segment-masked-by-earlier-ask.md`).
- Wrappers are peeled before those checks (`effectiveCommandWords`); a command whose
  binary is a shell expansion → Ask (`sandbox.opaque_command`).
- Explicit `/ban` deny rules are a hard Deny, never re-considered by the judge.
- Writes to permission-defining files and loopback `/api/permissions*` and `/api/config/*` → Ask in all
  modes (self-escalation guard).
- The UI file APIs (`/api/files*`, `/api/fs/*`, `/api/db/*`) read and write the whole machine (user
  decision, 2026-12-25), so loopback calls to them ask too (bash, webfetch, browser navigate). Only the
  AI is confined to the project root and extra dirs; never gate the UI file surface on those again.
- Fail-closed on macOS/Linux: sandbox mode with no backend → the command errors
  before starting.

Writable roots, the full Ask list, platform matrix and persistence:
`docs/concepts/sandbox-permission-mode.md`.

## Velo project snapshots (opt-in, per project)

Velo is a content-addressed directory snapshotter bundled with the desktop app and **off by default**. The toggle is per user (`<GlobalDataDir>/velo.json`), never the repo. Full page: `docs/concepts/velo-project-snapshots.md`. Invariants:

- Enabling a local project starts one supervised `velo watch`; disabling stops only the watcher ocode started. History and the `.gitignore` line are kept. The remote server owns a remote project's watcher.
- Read-only velo commands auto-allow only for the exact resolved binary outside every agent-writable root, a strict verb/flag/path allowlist, and one simple command. Never widen it to `watch`/`restore`/unknown flags/out-of-root paths; an explicit `/ban` and `permissions.tools.bash = deny` win.
- `velo.json` is a self-escalation surface: bash writes AND the write tools (`write`, `edit`, `multiedit`, `multi_file_edit`, `replace_lines`, `delete`, `apply_patch`, `format`, `imagegen`, `audiogen`, `videogen`, with `~`/`:line` normalized) ask. Do not remove that guard.
- The permission decision path never executes the binary; it uses the path-only resolver (`ResolveBinaryPath`). Keep execution out of the decision.
- `.velo` is hard-excluded from the file tree, searches, discovery, the Changes walk and the secret scanner, even with `show_hidden`. Keep it excluded.
- **File version history** (`internal/velowatch/history.go`, `/api/velo/file-history|file-diff|restore|restore-chunk`, `VeloHistoryTab.tsx`): listing/diff use `velo log`/`velo show` plus the server's deterministic line diff; the FileTree `History` item appears only on files under the active project root when Velo is enabled. The tab kind `velo-history` is read-only: no save, no context attachment, no external-change polling, its own host/project-qualified id, persisted with `kind`, renamed kind-aware, and kept open when the file is deleted. `file-diff` takes `against=current` (default, working tree) or `against=<snapshot>` (previous row in that file's own history; read-only comparison, restore controls disabled, and disabled for the oldest row with no predecessor).
- **A restore must never lose unversioned content.** Both restore routes take the real target's `saveLockFor`, require an exact file entry in the snapshot (velo restore matches paths by prefix), verify `current_hash` (sha256 of raw bytes, `"missing"` when absent), reject symlinks/parent escapes, then `velo once` and verify the newest snapshot holds the exact current bytes before overwriting; re-check the hash after that safety snapshot and before writing. A file velo skipped (ignored/binary/oversize) or changed during the snapshot is refused, not overwritten. Chunk restore also requires the requested range to match a recomputed hunk.

## Secret and PII redaction (`internal/redact`)

Secrets are redacted unconditionally on the way to a model. PII is **opt-in**
per category group (`contact`, `financial`, `identity`, `legal`, `network`,
`money`) and dormant unless `security.redaction.enabled` is on. Design, limits
and the per-group recognizer table:
`docs/superpowers/specs/2026-11-24-pii-redaction-design.md`.

- **Judge, guard, explain-digest and commit-error payloads stay secrets-only.**
  They reach `redact.DetectSecrets` (via `redactText`/`redactFileText`), which
  takes no category input, so PII cannot reach them by construction. `Detect` is
  the only PII-capable entry point; adding categories to a judge call site is a
  security regression, not a feature.
- **PII attaches only to the main conversation client.** `GenericClient.PIICategories`
  is written by `Agent.applyPIIToClient` alone. Side clients built through
  `bindSideClient`/`attachRedactionHook` stay secrets-only — never set categories
  there.
- **`detectPII` is the only memoized detector**, keyed on the text hash, the
  canonical category set, custom words and `FileContent`. It stores offsets and
  kinds only, never matched text. Never memoize `DetectSecrets`: its result
  depends on the session registry.
- **A PII detection error is fatal.** `scanToolResult`, the egress safety net
  and the note bus fail closed; no unmasked fallback in either `fail_mode`,
  which governs only the tier-2 scanner.
- **`/reset-id` moves the vault** (`redact.RekeyVault`) and keeps the in-memory
  registry, so tokens already in the transcript still resolve.

## Context Loading

- `CLAUDE.md`, `AGENTS.md`, `OCODE.md`, and `.cursorrules` (plus every
  `.opencode/rules/*.md`) are loaded at session start by
  `internal/agent/context.go::LoadContext`. **`CLAUDE.md` takes
  priority over `AGENTS.md`**: when both are present, only
  `CLAUDE.md` is loaded; when only `AGENTS.md` is present, it is
  loaded as a fallback.
- **The always-on context files resolve from the session's project root**
  (`root`), not the server process cwd. A server hosts many projects and the
  desktop `.app` boots with cwd `/`, so a cwd-relative read injected the wrong
  project's rules into a session's cached system prompt. `root == ""` keeps
  the legacy cwd-relative behavior for callers that never threaded a root
  through.
- If a context file is tracked by git AND has unstaged modifications, the
  committed `HEAD` version is used instead of the working-tree copy. This
  keeps the base prompt stable across edits; commit the changes to make
  them effective. A line is logged to stderr when this swap occurs.
- When reading files, show only the relevant excerpts needed for the
  current task — do not dump entire files. Whole-file dumps waste the
  context window and obscure the signal.

## Knowledge System (OKF Bundle)
An optional **OKF v0.1 bundle** at `docs/` (markdown + YAML frontmatter). It is
active only when both gates hold: `DocPromptEnabled` (`/docs on`) and `docs/index.md`
carries `okf_version: "0.1"` (created by `/docs init`). Agents, tools, `/docs`
subcommands and the maintenance worker: `docs/concepts/okf-knowledge-system.md`.

- **Nothing from the bundle is injected into the system prompt**, not even
  `docs/index.md`. The main agent reaches it only through the `context` sub-agent
  (`knowledge_lookup` or `task` with `agent=context`). When the bundle is active,
  route ALL non-exploration work (why/decision/playbook, doc updates, mixed
  why+where) through `context`; it also subsumes `explore`, which is then hidden.
- **Sole-automated-writer invariant:** no agent path outside `context` may write
  to the bundle; the main agent never gets `doc_write`/`doc_deprecate`. Deletion
  only via `/docs cleanup --yes` (one batch confirmation); the `/docs cleanup`
  audit that marks docs deprecated is itself a `context` turn, so the same
  sole-writer rule applies. Mutations go through
  `knowledge.WithBundleLock` (`docs/.okf.lock`).
- **Code line anchors in bundle pages drift silently.** Adding or removing any line
  ABOVE a cited `file.go:123` invalidates it. When a change adds/removes lines in a
  file the bundle cites, re-derive EVERY anchor on that page (ranges too — check both
  endpoints) by extracting each `\w+\.go:\d+` and printing the real source line;
  never trust a sub-agent's "anchors corrected" list. Cancel a context sub-agent that
  wanders and do the correction directly.

## Authoring knowledge and skill files: read the target first

`docs/**` bundle pages and `skills/*/SKILL.md` are shared, concurrently-edited
knowledge artifacts — unlike source files, they are often untracked while being
written, so an accidental overwrite has **no git history to recover from**.

- **Read the exact target path before writing it.** A directory listing
  (`ls skills/*/`) is not proof a skill is absent: another session can create
  the file between your listing and your write. This has already happened — a
  `skills/ocode-remote-ssh/SKILL.md` was replaced mid-authoring by a weaker
  draft and survived only because the write tool's undo existed.
- **Prefer the `edit` tool over a whole-file `write` for any path that may
  already exist.** An anchored replace fails loudly when the anchor is missing;
  `write` silently clobbers.
- When you do overwrite by mistake, `undo_file_change` restores the file — but
  the **staged index is separate**: re-stage the restored file, or a later commit
  will land the bad version. Prefer a **path-limited** commit
  (`git commit <path>`) to correct one file without sweeping a shared tree.

## TUI Output Safety (alt-screen)
The TUI runs in Bubble Tea's alt-screen. Any raw write to `os.Stdout` /
`os.Stderr` from a path the running TUI invokes paints directly over the
rendered frame and corrupts it (text overlap / "hairwire" at the bottom of
the chat, status line pushed off-screen). This is a recurring bug class —
when fixing rendering glitches, suspect raw writes, not just layout.

In any code reachable while the TUI is live (agent loop, tools, hooks,
session, plugins, auth, config reload):

- **Never** `fmt.Print*`, `fmt.Fprint*(os.Stdout|os.Stderr, …)`, `println`,
  or raw `os.Stderr.Write` for diagnostics. Use `agent.emitDebug` /
  `agent.DebugAppendf` inside the `agent` package, or the stdlib `log`
  package elsewhere — `tui.Run()` calls `log.SetOutput(debugLogWriter{})`,
  so `log.Printf` lands in the debug panel, never the terminal. `emitDebug`
  falls back to stderr only when no sink is set (headless `run`/`serve`/`acp`).
- **Capture subprocess output** (`cmd.Stdout = &buf`) — never inherit the
  terminal with `cmd.Stdout = os.Stdout`. Surface captured output via
  `log`/the error, not the inherited fd.
- **Clamp one-line status/activity rows** with `.Width(w).MaxHeight(1)` so
  long content can't wrap and grow the bottom chrome past the terminal
  height.
- **Never use double-width emoji as inline status prefixes** (e.g. `⏳`, `⌛`, `⚙️`). Wide emoji are 2-cell characters; VS Code's terminal renderer shifts all following text right, making rows appear crooked/misaligned. Use single-width ASCII symbols (`~`, `*`, `>`) for inline status indicators in `appendDiscoveryNotice` and similar helpers.
- **Spawn goroutines through `crashguard.Go(fn)`** (or `defer
  crashguard.Recover()` first thing in a `go func(args…)`) in `internal/tui`
  and `internal/agent` — never a bare `go func()`. Bubble Tea only recovers
  panics in `Update`/`View` and its own cmd goroutines; a panic in a raw
  goroutine kills the process before it can disable mouse tracking and leave
  the alt-screen, so the user's shell fills with `[<35;20;10M` garbage on
  every mouse move. `tui.Run` registers the terminal-reset hook via
  `installCrashTerminalReset`; the crash still terminates the process and
  prints the original stack. Sites that intentionally `recover()` to turn a
  panic into an error (stream goroutine, `ask.go`, `subagent.go`, scheduler)
  keep their own recover — that is a different contract.

## TUI Mouse: clickable chrome vs selectable content
Terminal mouse capture is **global per frame** — `tea.View.MouseMode` is one
flag for the whole screen, so capture makes tabs/menus/buttons clickable but
**blocks native terminal text selection**, and it cannot be scoped to a region.
Never disable `MouseMode` to regain native selection — that kills every click
target. **Keep capture ON and implement selection in-app** on every content
surface: press records the anchor, motion extends it, release copies if the
anchor moved, else falls through to the click handler. Hover effects need
`MouseModeAllMotion` and cached hit-test maps (the handler fires on every
cursor move). The full recipe (`selectionState`, `applySelectionHighlight`,
`copyToClipboard` — never call `clipboard.WriteAll` from a view) is
`skills/ocode-tui/SKILL.md` §5.

## TUI Clickable URLs — confirm before opening
URLs in the chat transcript (markdown `[text](url)` and raw `https?://...`)
are clickable on the chat tab. **A click always opens a Y/N confirmation
dialog before launching the browser** — `m.showURLDialog` in
`internal/tui/model.go`. There is no "trust once for the session"
shortcut. The URL is sanity-checked by `looksLikeURL` (http/https only,
host has a dot or is `localhost`) but is not otherwise sanitized; the
dialog is the safety layer. Adding a new URL surface (sidebar, log tab,
file preview) must follow the same confirm-before-open pattern.

## TUI In-Chat Find Bar
`ctrl+f` on the chat tab opens a find bar above the input area (NOT on
other tabs — the model picker, file search, and the log tab all bind
`ctrl+f` for themselves). The bar is closed when the user leaves the chat
tab (`closeChatSearchIfLeavingChat`). Implementation lives in
`internal/tui/chat_search.go`; do not add a second find surface without
consolidating the dispatch.

## TUI Changes Tab
`internal/tui/changes_model.go` lists every file the session (main agent + sub-agents)
added or edited, with per-file diffs and file/block-level undo. It derives from the
snapshot store (`internal/snapshot.Store`) plus a pre/post-stat bash detection hook, not
from git. See `docs/changes-tab.md`. The opt-in desktop-control tool is documented in
`docs/computer-use.md`.

## User Interaction
- TUI supports `/commands` and `!shell`. Use `ctrl+x` for leader keys and `ctrl+p` for
  the palette; avoid raw shortcuts likely to conflict with Warp/Ghostty/iTerm2 and prefer
  `ctrl+x` sequences for non-essential toggles. Sessions are saved and resumed automatically.
- **Slash commands entered while streaming or compacting are queued** (`m.queuedItems`)
  and drained in the `agentStreamDoneMsg` / `compactFinishedMsg` handlers; only
  `/exit`/`/quit`/`/q` and "instant" commands bypass. **The `isInstantCmd` chain in
  `handleCommand` (`internal/tui/model.go`) is the sole list of instant commands** — add a
  new synchronous local command there, not here. Commands that mutate persistent state
  mid-stream (`/doc-sync`, `/agents limit <n>`) stay queued by design. `/goal`
  with no argument or a lone clear verb is instant through a separate check after
  the chain; `/goal <condition>` queues (see "Goal condition loop" below). Details:
  `docs/concepts/tui-slash-command-queuing.md`.

## Goal condition loop (`/goal`)

`/goal` (`internal/agent/goal.go`) keeps a session's agent taking turns until the goal
judge says met or impossible, or pauses the goal. Concept, verdict table and endpoints:
`docs/concepts/goal-condition-loop.md`. Invariants:

- **The resume is a user-role `[ocode:goal]` message** (`GoalResumeMessage`), never
  system-role, the same cache rule as the tail injectors in "Prompt Cache Stability".
- **While a goal is evaluable (active or paused), the goal judge owns the post-turn
  verdict.** The auto-continue judge is not dispatched alongside it: server
  `autoContinueShouldResume` (`internal/server/agent_session.go:1884`, the `GoalEvaluable`
  stand-aside inside the function), TUI `streamDoneMsg` (`internal/tui/model.go:5754`, the
  `goalEvaluable` branch; the RC branches at `:5500` and `:5572` use the same gate).
- **A pending permission or question ask never auto-resumes a goal.** Server
  `agent_session.go:1670` (`!h.sessionHasOutstandingAsk(as)` in `runTurn`); TUI post-turn
  decisions sit behind `queueDrainBlocked()`. The one thing that may run on a pending
  `question` ask is the auto-continue QUESTION judge (below), and it runs under a goal
  too: it either rewrites the ask into an answered tool result (after which the loop
  steps on an answered transcript) or leaves it pending; it never resumes past it.
- **The auto-continue question judge answers a structured `question` ask on the user's
  behalf only when the transcript already determines the answer**
  (`internal/agent/autocontinue_question_typesafe.go`; hosts: server
  `autoContinueAnswerQuestion`, TUI `maybeDispatchQuestionJudge`). Jev only: the chat
  judge is never offered it. One `choice` per single-select prompt (labels plus a
  mandatory `defer_to_user`), one `noul` per option for multi-select (combinations are
  never enumerated), plus an owner `choice` (`determined_by_transcript` vs
  `user_preference`) per prompt. All-or-nothing across prompts; every consumed answer
  passes `validateAnswer` and a rejection DEFERS (the judge acts for the user, so this
  path fails closed, unlike the relevance judges). Floors are its own constants, never the
  permission floor. The answer is applied through the same path as a human answer
  (`applyQuestionAnswer` / `submitQuestionAnswers`), so the model sees a plain user answer;
  only a transcript notice says the judge answered. A deferral appends NO transcript row:
  a row after the open ask moves it off the tail and breaks `applyQuestionAnswer` and the
  pending-ask scan. Prose options in a reply ("1. / A)") are NOT handled and stay
  `await_user`; RC-bridged TUI prompts are never auto-answered.
  Spec: `docs/concepts/server-auto-continue.md`.
- **Pause never clears.** A paused goal keeps its condition, and `GoalMarkHumanTurn`
  reactivates it. Only `ClearGoal` removes it: `/goal clear`, `/new`, `/clear`, or a
  session switch. Human turns never reactivate `met` or `impossible`.
- **`/new` and `/clear` clear the goal** (`handleNewCmd`, `internal/tui/model.go:12391`).
- **The 50-turn cap is sticky.** Only `SetGoal` (a new `/goal <text>`) resets `Turns`;
  a human turn does not. The judge still runs on a capped turn: a `not_met` pauses as
  `capped`, but `met` and `impossible` still close the goal.
- **`slotGoal` has its own confidence floor** (`goalMinConfidenceDefault`, 0.6). Never
  reuse the permission floor, and never fall back to another backend: an unset judge
  pauses the goal as `unavailable`.
- **Every agent-side goal mutation bumps `goalGen`.** `GoalJudgeSync` writes its verdict
  back only when the generation is unchanged; otherwise the verdict is `stale` and dropped.
- **`goal` is a session-owned metadata key** (`sessionOwnedMetadataKeys`,
  `internal/tui/model.go:22535`), so the TUI's carry-forward copy cannot overwrite it.

## Advisor reviews are decided by the advisor gate (`advisor_gate`)

The advisor (second model) is consulted by the loop at three moments. The `advisor_gate`
decision judge (`internal/agent/advisor_gate_typesafe.go`) decides the completion and commit
reviews; the first-write design review is ungated. A stored `"plan"` stays a valid design
trigger and does NOT migrate to `"done"` (`config.NormalizeAdvisorCheckpoints`, called from
`AdvisorConfigFromConfig`, `Agent.SetAdvisorConfig` and the server's metadata reader).
Concept: `docs/concepts/advisor-gate-judge.md`.

- **First write batch** (`advisorPlanCheckpoint`): once per Step, after the first executed
  write-class batch, the advisor reviews the approach while it is cheap to correct. The batch
  is already applied — the review is injected as a user message and the loop fixes in place.
  It stands down for a pending ask, a skill `skip_advisor`, or a read-only batch.
- **End of turn** (`advisorDoneCheckpoint`): the judge is asked on every turn, including a turn
  that wrote no files — a substantive review-only output (e.g. a code-review report) may earn
  `review_now` (2026-12-08 decision; the zero-write short-circuit is gone). Only when it gives
  no usable answer (no backend, error, rejected answer, an answer below `advisorGateChoiceFloor`)
  does the old threshold rule apply.
- **Before a commit** (`advisorCommitHold`): a `git commit` in a tool batch only triggers the
  QUESTION. The commit is withheld for a review solely on a decided `review_now`; every other
  outcome, an unavailable judge included, runs the commit untouched. Never add a fallback rule
  that holds a commit without the judge.
- **`checkpointPlan` and `checkpointDone` are independent names.** A session whose list lacks
  `"plan"` gets no design review; one that lacks `"done"` (or is `[]`) gets neither the
  completion review nor the commit hold.
- **A withheld commit call still gets its tool message** (the review text, plain prose, no
  sentinel prefix), the same orphan rule as "Cancelling a turn".
- **The judge decides from facts, so keep them explicit.** `facts.review_count`,
  `facts.unreviewed_file_count` and `facts.files_written_this_turn` exist because Jev misread
  the bare lists (it took "fix and commit" as declining a review, and post-review fixes as
  already reviewed). `user_request` comes from `lastHumanUserContent`, never from a synthetic
  `[ocode:event]` notice. Re-run `TestAdvisorGateLiveScenarios` (gated on `TYPESAFE_API_KEY`)
  after any change to the rubric, criteria or state.
- **The review ledger is in-memory per agent** (`advisorReviews`) and "unreviewed" means a
  SNAPSHOT WRITE newer than the last review's watermark (`Store.LastWriteSeq` /
  `Store.ChangedSince`). Never go back to extracting paths from tool arguments: `apply_patch`
  carries only `patchText`, and a formatter or bash edit carries no path at all, which made
  post-review fixes look reviewed. `recordAdvisorWrites`/`advisorWritesSinceReview` are gone.
- **`slotAdvisorGate` has its own answer floor** (`advisorGateChoiceFloor`, 0.6 chosen-option
  probability) applied to EVERY answer, `review_now` included; a missing probability for the
  chosen option is not a decision. Never reuse the permission floor, and never fall back to
  another backend.

## browser_run step loop (`browser_run`)
`browser_run` (`internal/agent/browser_run.go`) lets Jev pick each click of a browser task.
Statuses, floors and the permission story: `docs/concepts/browser-run-jev-step-loop.md`. Invariants:

- **Sub-steps go through `handleToolCallWithContext`, never a direct `ExecuteCtx`.** That path
  carries the refusal, the permission ask, the judge and the content guard. A direct call skips all four.
- **The loop never calls a chat model, `navigate` or `open`.** Its only model is the
  `browser_run` decision slot, and Jev acts only on controls the page offers.
- **A mutation is never retried.** A stale ref or a failed read costs a step or a read retry;
  a click, fill, check or key is sent once.
- **`slotBrowserRun` has its own floors**: operation confidence 0.55; target and value chosen-option probability 0.60; done noul 0.85.
  Never reuse the permission floor, and never fall back to another backend.
- **`data` values never enter a Jev request.** Only key names do. An over-budget state stops the run
  as `page_too_dense` rather than being sent, or falls to the screenshot view when the backend takes images.
- **In the screenshot view, text-entry controls are masked before the image is attached.** The image
  still shows the visible page, so page text can appear in it; only text-entry controls are masked. Jev
  picks only among drawn refs, and the image is not text-guarded. Images are sent only by `*TypesafeClient`
  (`imageDecider`), never by a `Decider` that is not one.
- **The loop never passes the `PERMISSION_ASK` sentinel through.** Main-agent asks use a per-call
  asker; with no blocking asker the run stops as `needs_approval`.

## Task Output Contracts (`expected_output`)
An optional `expected_output` on a `task` dispatch is verified (shape, not truth)
against the child's final result and retried once in place. Mechanism, contract
resolution and reporting: `docs/concepts/task-output-contracts.md`. Invariants:

- **The retry lives inside `runSyncDispatch`, not via `resume_task_id`** — routing
  it through `TaskTool.Execute` rebuilds the child and trips `subagentDispatchLimit`.
- **`CheckFailed` is not "not satisfied".** A verifier timeout/LLM error/unparseable
  verdict means the result was never judged; every consumer branches on
  `CheckFailed` before treating `!Satisfied` as a failure (`contract ?`, not `✗`).
- **No hardcoded total-call deadline** on the verifier; no built-in agent declares a
  default contract; the badge never means "verified correct".

## Persistent todo plan (`todowrite` / `todoread` / `todo_update`)
A per-session plan at `.ocode/todo/<session-id>.md`; format, revision protocol and
injection details: `docs/concepts/persistent-todo-plan.md`. Invariants:

- **Plans are addressed by `tool.TodoScope` (project root + session id) carried in
  the tool context** (`tool.WithTodoScope` in `executeToolCallWithContext`; the same
  `a.todoScope()` feeds `injectTodoTail` and the auto-continue `next` gate). The
  todo tools refuse without a scope — never fall back to the TUI sidebar's global
  `SetTodoSession` cursor: a multi-session server never sets it, and the old
  cwd + cursor store made every todo tool fail there with "todo session not set".
- **The main agent is the only writer**; subagents have `todoread` only
  (`filterMainOnlyTools`). The in-memory copy is a cache, never a second source of
  truth (`TodoState()` never touches disk; advance it only after a successful write).
- **Mutations hold the flock across the whole read → verify revision → apply →
  write sequence** and must cite the revision they were based on; stale → rejected.
- **Destructive full replacements are rejected with no override flag.** Order is
  `guardNoDroppedItems` → `inheritTodoIDs` → `assignTodoIDs`; assigning ids first
  makes the guard vacuous.
- **Strict parse, never silent reset:** a file that fails to parse refuses writes
  and surfaces the error; legacy headerless content must still parse.
- **The plan fragment (`[ocode:plan]`, `planExecutePromptContent`) is static, primary-only
  and sits directly after recap** in `BasePromptMessages`; never make it vary per turn.
- **Re-anchor injection is user-role, never system-role** (`injectTodoTail`), and only
  when an open item exists, so the cached prefix stays byte-stable.
- **Deps block `in_progress`/`done`** (`t3 is blocked by t1`), on `todo_update` and on a
  `todowrite` rewrite alike. The `task` tool's `todo_item` link is a system mutation
  (`LinkTodoItemToRun`/`FinishTodoItemRun`) that needs no cited revision and is refused
  from a sub-agent dispatcher; item detail lines are in `docs/concepts/persistent-todo-plan.md`.
- `ResetTodoState` clears memory only; it must not delete the outgoing session's file.

## Sub-agent transcripts: `OnSubAgentMessage` + child sessions
A dispatched child's messages must NEVER reach the parent's `OnMessage`/`OnDelta` —
both hosts persist/replay those as the parent's own turns. `attachRunTranscript`
routes them to `run.appendTranscript`, `Agent.OnSubAgentMessage` and
`TaskTool.persistChild` (child session `<parent>_child_<agent>_<ts>`). The persister
from `Agent.SetChildSessionPersistence` MUST be a live async save. Details:
`docs/concepts/subagent-transcripts-child-sessions.md`.

## Cancelling a turn: answer every tool call, cancel every nested run
Pressing Stop (TUI `Esc`, web/desktop Stop) must leave NO trace of in-flight work.
Two invariants, both load-bearing:

- **Every `tool_call` in a cancelled round MUST get a tool message.** `Step` appends
  the assistant message (with its `ToolCalls`) to `newMsgs` BEFORE any tool runs, but
  the results are published much later. Every cancellation exit in between must route
  through `finishCancelledRound`, never a bare `return newMsgs, nil` — a bare return
  leaves an **orphan**, and an orphan is worse than cosmetic: the web `ToolBlock`
  sets `resultContent: undefined` so `pending` lights a pulsing "running…" forever,
  AND `recoverOrphanedToolCalls` **re-executes** it on the next turn (a tool the user
  just stopped silently runs again). Publish results that DID complete, and fill the
  rest with `tool.ToolCancelledResult`. It is plain prose with **no sentinel prefix**
  on purpose — a new prefix would need threading through every consumer that
  pattern-matches tool content (`isSentinelToolContent`, `tool.UnansweredAsk`), and a
  miss in one would suppress the block or fake a dialog.
  `finishCancelledRound`'s `published` count exists because the publish-loop exit has
  already emitted a prefix of `results`; re-emitting it puts two tool messages with one
  `tool_call_id` in the transcript.
- **`AgentRunRegistry.CancelAll` MUST recurse into `run.Sub.Runs()`.** Each dispatched
  sub-agent is a full `*Agent` with its own registry, and every surface renders nested
  runs verbatim (`buildRunDTO` → `dto.Children`, `agentRunChildren` → `run.Sub.Runs()`,
  web `AgentPreview` counting `status === "running"`). Without the recursion a nested
  run stays `RunRunning` forever, so Stop leaves a child task displayed as running.
  `run.Cancel` only closes the sub-agent's stop channel, so it does not reach the
  child's own children either. A `visited map[*AgentRunRegistry]bool` guard is
  mandatory: `run.Sub` is a live pointer, so a registry cycle is representable.

## In-batch task DAG (`id` / `depends_on`)
Parallel `task` batches may declare `id`/`depends_on`; omitting both preserves the
flat fan-out exactly. Scheduler: `internal/agent/task_dag.go`. Spec and semantics:
`docs/concepts/task-dag.md`. Invariants:

- **Only `task`/`agent` calls participate** (`isDAGEligibleCall`); `id` is an ordinary
  param on `agent_status`/`bash_output`/`kill_shell`. Never widen this filter.
- **Waiting happens in the scheduler, never inside the dispatched child** — a child
  that acquires a slot then waits deadlocks a chain under `max_concurrent_agents`.
- **Failure propagation is per-edge** (`predecessorBlocked`), never a graph-global
  abort flag (that makes unrelated nodes race). Cancellation is the only batch-global
  signal. No fallback or partial execution of a node whose inputs are missing.
- Validation errors are reported only on the subagent-dispatch positions, not on
  unrelated parallel calls; `depends_on` on a `run_in_background` node is invalid.
- The group bus brackets the WHOLE DAG; bus agent ids are assigned in batch order.
- `id`/`depends_on` are static schema props: never enumerate live ids in a tool
  description (busts the cached prefix). v1 is in-batch only, no nested DAGs.

## Peer control socket (`internal/peerctl`)

Another local agent (Claude Code through the claude-si `ocode-peers` plugin, or a
second ocode) drives live sessions through `ocode session ls|info|wait|ask|tell|stop|pause|resume`.
Plan and rationale: `PLAN-peer-control/`.

- **One Unix socket per process**, `<GlobalDataDir>/peers/<pid>.sock` (dir 0700,
  socket 0600). Same-uid trust, no token. Never add an HTTP route for this: default
  `serve` has no auth. Hosts register with `peerctl.Register`; a TUI running `/rc`
  has two hosts (TUI + embedded server) on one socket, and the server host skips
  the bridged session so the TUI owns it.
- **Same project = `peerctl.ProjectKey`**: the git common dir, so linked worktrees
  match their main checkout. Never compare project slugs (they hash the toplevel,
  which differs per worktree).
- **TUI ops go through `Update`** (`peerRequestMsg`). A peer `tell` uses
  `queuePeerInput` → `submitOrQueueInput`, never `askAgent`, so it cannot start a
  second concurrent turn. `ask` snapshots in `Update` and runs the side query on
  the socket goroutine.
- **`ask` is read-only by allowlist**: `Agent.AskPeer` sets
  `AskLoopOptions.AllowedTools = PeerAskToolNames` on the FINAL tool map. Never
  widen it to bash or a write tool, and never switch it to an exclusion list.
- **`tell` is a user turn** marked `[external-agent:<name>]` (`peerctl.ExternalMessage`),
  deliberately not `[ocode:`, so hooks and auto-continue treat it as human input.
- **Only `OpTool` answers asks** (`server/peer_tools.go`, an explicit tool allowlist; server
  hosts only, no `host` arg, registered project roots only). Its clients are outside tools via
  `ocode mcp serve`. It reuses the Pulse resolver tools, so elevation, box start, escape hatch and
  login state stay human-only; no per-call ask applies to the other requests.
- **Accepted risk (user decision, 2026-12-14): an ocode agent can self-approve** by talking to the
  socket directly. `mcp serve` hiding resolvers (`OCODE_SESSION_ID`/`OCODE_MCP_CHILD`) and the
  `peerControlReach` bash ask are best-effort, not a boundary. Do not describe them as one.
- **MCP session write tools (user decision, 2026-12-26) are `agentHidden` and reach the handlers
  without a per-call ask.** `session_setting`, `new_session`, `extra_dir_add`/`remove`, `skill_set_enabled`
  and `run_git` (`peerWriteTools`, `peerRunGit`) are hidden from agents ocode starts (the same
  best-effort guard as the resolvers). `session_setting` includes `permission_mode` (yolo too),
  `auto_permission_enabled` and `permission_model`, which change approvals in every session. So an
  agent could switch its own session to yolo through the socket. This is accepted with the
  self-approval risk above; do not describe the guard as a boundary. Only `run_git` goes through the
  session's permission path (`handleToolCallWithContext`). `extra_dir_add` refuses the filesystem root, home and its ancestors, credential dirs, ocode's data/config dirs and system dirs.
  Nothing in these tools is in `cloudRelayScopes`.
- **Read tools (`session_todo`, `session_changes`, `session_state`, `lsp_*`, `list_files`, `read_file`,
  `git_status`/`diff`/`log`/`show`)** resolve only the project root and its extra allowed dirs, refuse
  `.git` and `.velo` case-insensitively, redact file output, and never start a language server.
- **`browser` is a socket op, never an HTTP route** (`OpBrowser`, `peerctl/browser_action.go`).
  It runs through the target's `handleToolCallWithContext` (`Agent.PeerBrowserAction`), so the
  target's own permission prompt reaches its human. A session with no blocking asker
  (`Agent.CanPeerApprove` false, `info.can_approve`) is refused with `needs_approval`, and the
  tool never runs.
- **Peer-origin browser asks go through the target's normal permission path, auto-judge included.**
  The judge may approve a peer's click (user decision, "just allow for now"). Revisit if that changes.
- **The browser allowlist is explicit, keyed on peer names** (`browserPeerActions`): list→tabs,
  read→text, press→key. An action not in that map is refused in `dispatch` before any host is
  reached. Arg keys are allowlisted too: `tab` comes only from the request, and `frames`,
  `then_text`, `backend`, `url` and `command` are refused.
- **A peer browser call appends no transcript row.** It builds no `Message` and never runs
  `Step`, so there is no tool_call to orphan. Its result is text only, capped at 32 KB.
- **`PeerAskToolNames` never includes `browser`.** The `ask` op is read-only; `browser` is a
  separate, asker-gated op.
- **Pause holds after the current turn.** Server gates: `queueWorkRemains`, the
  `executeTurnJob` pending loop (after the first item), and the auto-continue/goal
  branch of `runTurn`. TUI gates: `queueDrainBlocked`, `autoContinueLive`,
  `maybeDispatchGoalJudge`. A new path that starts a turn without a human must
  check the pause too. A human send clears it (`humanSendResumes`, `markHumanTurn`);
  `[ocode:` rows do not. `/reset-id` moves it (`rekeyPeerPause`).
- **A peer `tell` is its own turn in the TUI drainer.** `drainQueuedItems` never joins an
  `[external-agent:` item to a neighbour, so the human text is never credited to the peer.
  The server queue persists each message separately, so it needs no such rule.
- **`OCODE_SESSION_ID` is per bash call, never process-wide.** `withSessionEnv` sets it from
  `SessionIDFromContext` when the command runs, so `/reset-id` is followed and a `serve`
  process does not hand one id to every session. `ls` marks that session `(you)`.
- **The web resumes a peer pause through `POST /api/sessions/{id}/peer-resume`**
  (`clearPeerPause`). `peer_pause` is a `sessionScopedEvents` entry only: a pause can be set
  on an idle session, so the turn-scoped replay buffer cannot carry it; a reload reads `/state`.

- **Remote sessions are listed, messaged, stopped, paused and resumed through the local server's tunnel.** Ops `remote_list`, `remote_queue`, `remote_stop`, `remote_pause` and `remote_resume` are answered only by the server host (`RemoteHost`, `internal/server/peer_remote.go`, `peer_remote_control.go`). The CLI and MCP processes never dial a remote host. Listings never merge into `OpList` or `Sessions()`, and `owner()` never consults them.
- A remote host must already be connected in the app; a host that is not connected is a note, never an error. `ocode session ls --remote`, `tell|stop|pause|resume --host` and the MCP tools `list_remote_sessions`, `send_remote_message` and `control_remote_session` are the only remote paths. None is in `cloudRelayScopes`. Remote pause uses `POST /api/sessions/{id}/peer-pause` on the remote host, which an older remote answers with 404.
- Every other op (`ls`, `info`, `ask`, `wait`, `browser`, the ask resolvers) stays on this machine's sessions (never a remote host).

## Cloud MCP relay (public HTTPS endpoint for cloud connectors)

`mcp_cloud_enabled` (default off) opts a machine into the outbound relay to kakiit; Settings → MCP
"Cloud connector" shows the device-scoped URL `https://<hub>/api/mcp/ocode/<deviceId>`. kakiit serves
the public OAuth 2.1 Streamable HTTP endpoint (`mcp:connect` plus the `ocode:*` scopes, token user must own the device)
and queues short-lived JSON-RPC rows; ocode long-polls `/api/ocode/mcp/{poll,reply}` with its sync
bearer (`internal/mcpcloud`). Nothing listens inbound on the ocode side.

- **The relay tool set is a hard-coded allowlist, each tool mapped to one OAuth scope**
  (`cloudRelayScopes`, `internal/mcpcli/serve_cloud.go`): `ocode:read`, `ocode:control`, `ocode:approve`.
  The hub sends the token's scopes on each poll reply; no scopes means no tools (fail closed).
  The ask resolvers are served only under `ocode:approve` (user decision, 2026-12-24), and keep their
  human-only refusals (elevation, box start, escape hatch, login state). A connection holding that
  scope can approve commands that run on this machine. Never turn the map into an exclusion list, and
  never serve a tool without a scope. The hub must not advertise `ocode:*` scopes on its general
  (non-ocode) MCP metadata.
- **Every relayed `tools/call` checks `mcp_access_enabled`** through the shared `toolsCall`; the cloud
  toggle is default off, fails closed on unreadable config and is refused on remote-mode servers.
  The `ocode:control` tools only queue/stop turns (no shell or write); a queued turn keeps the session's
  normal permission ask/auto-judge.
- **A revoked sync token stops the relay**: 401/403 ends the poll loop; sync logout stops it; boot and
  login restart it when enabled. Turning `mcp_access_enabled` off also stops the relay. Hub rows expire
  and are hard-pruned; payloads are never logged.
- **Device scoping:** a hub user's token only reaches its own `(userId, deviceId)` row; the public URL
  names the device and the Settings card shows the target machine (`device_name` + `device_id`).

## Web/Desktop Server: `Handler.mu` is a map lock, never a work lock
`Handler.mu` guards the `h.agents` map and small config fields and is taken by every
endpoint, so holding it across slow work freezes all sessions ("a session is stuck
while another runs"). Rationale and cases: `docs/concepts/web-server-locking-and-liveness-rules.md`.

- **Never hold `h.mu` across an LLM call, `Step`, compaction, recap, or agent
  construction.** Build outside the lock with `buildAgentSession`, insert with
  `registerAgentSession`; use `ensureAgentSession`/`getOrCreateAgentSession`.
- **Per-turn work belongs under `agentSession.mu`.** Lock order is
  `agentSession.mu` → `h.mu`, never the reverse (same for `SessionManager.mu`); to scan
  sessions, snapshot candidates under `h.mu`, release, then lock each (`findPendingSession`).
- **A tool-call round can pause with several unresolved ask sentinels.** Scan the whole
  trailing round (`trailingToolRunStart`) by `ToolID`; don't re-`Step()` until every ask
  is resolved.
- **A pending ask must be recoverable from live session state** (`pending_asks` via
  `livePendingAsks`). Don't "fix" the async path by returning 409 pre-dispatch
  (`TestAsyncTurnRefusedWhilePermissionPending`).
- **Live `as.messages` reads from an HTTP handler use `as.mu.TryLock()`, never `Lock()`**;
  on failure fall back to persisted state. Same for any fan-out over `h.agents` from a
  request or poll path (`PendingPermissionAsks`, `applyLimitsToLiveSessions`): a blocking
  `as.mu.Lock()` there freezes the Settings save and the desktop UI for the whole turn.
- **Don't pin an HTTP connection for a turn.** `POST /api/chat` and
  `/api/sessions/{id}/message` take `"async": true` and reply `202`; output rides SSE.
- **One project must never block another:** per-item deadline (`exec.CommandContext`)
  plus per-item fan-out for any shared loop; never a bare `exec.Command`.
- **A session-scoped SSE event is a two-part change** (`sessionScopedEvents` and, if it is
  replayable, `liveFrameEvents`); momentary events stay out of `liveFrameEvents`.
- **Every path holding `turnActive=true` publishes `turn_heartbeat`**
  (`startTurnHeartbeat`).
- **Push emitters cover only VIEWED projects** (`EventBus.ViewedProjects()`); a badge
  needing live data for other projects must poll.
- **Routes live in `Server.registerRoutes()` behind one of four middleware wrappers**;
  pick one deliberately, and thread `?host=` on session/project-scoped routes.

## Remote connects: never park a proxied request, never storm a host
WKWebView allows ~6 concurrent HTTP connections per origin. Measured 2026-10-27: pending
fetches and SSE consume those slots, **WebSockets do not** (20 sockets + SSE left a ping at
2-5 ms), so terminal sockets are not a budget problem and need no multiplexer. A proxied
request parked on a slow remote connect (`workspaceForPort`) pins a slot, and ~5 of them
(`/api/events` holds one) freeze the whole UI for every project. Registry code in
`internal/server/remote_hosts.go`:

- **A failed connect is remembered for `remoteConnectCooldown` (5 s)**; callers in that
  window get the cached error. Never delete a failed entry immediately: browser polls then
  each start their own ~11 s connect and their own remote server. The one exception is an
  explicit user Connect (`HandleRemoteConnect`), which calls `clearFailed` first so it starts
  a fresh attempt; `clearFailed` evicts only a failed entry, never a connected or in-flight one.
- **The connect runs in the background (`runConnect`) and EVERY caller, the one that started
  it included, waits at most `remoteConnectWaitBound` (2 s)** then gets a "still in progress"
  error. Never block a request for the whole connect: that is how one slow project pinned
  browser slots and stalled all the others.
- **`drop()` is a no-op while a connect is in flight.** Superseding it lets the next poller
  start a parallel connect, which relaunches the remote server and orphans the first.
  The only exception is an **explicit user retry**: `dropForce` + `POST
  /api/remote/{host}/connect?force=1` (also used by `restart`, which otherwise no-ops
  mid-connect). The abandoned attempt runs detached and its own completion path
  disconnects any late workspace. The SPA calls it only after its 10s stall guard
  (`REMOTE_STALL_AFTER_MS`) fires, which is what turns "connecting…" forever into
  Reconnect → Restart host. Every explicit action must also `resetRemoteHostGate(host)`,
  or the 2-minute read backoff swallows the retry. **The deadline re-reads status
  before publishing the verdict**: `connecting` can be a 30 s-old snapshot, and a false
  prompt's Reconnect force-drops a healthy host (`useRemoteHostStatus`).
- **A connect still in progress is HTTP 503 + `Retry-After` (stage `remote-connecting`,
  `errConnectInProgress`), never 502.** The SPA opens a 2-minute unreachable window on a 502
  (`isHostUnreachable`) and treats a 503 as a skipped read (`isHostConnecting`).
- **After a fresh launch `killOrphanSlotServers` reaps same-version, same-slot strays** (the
  legacy per-host slot in production). `remote.ServeSlot` / `serve --state-slot` (per-project
  server) exist but are OFF: `RemoteWorkspace.slot()` returns `""`. Do not enable them before the
  registry is keyed per project and path-less session-scoped proxy calls reach the owning
  project's server (`TODO.md`).

## Git subprocesses: `gitexec`, never a bare `exec.Command("git", …)`

ocode polls git constantly (git-status emitter, web Git tab, TUI badge ticker),
and `git status`/`git diff` take an *optional* `.git/index.lock`, so a bare
`exec.Command("git", …)` makes ocode the background process that makes the
user's own `git add` fail with "Unable to create '<repo>/.git/index.lock': File
exists". Full analysis:
`docs/gotchas/git-index-lock-contention.md`.

- **Every lock-capable git subprocess sets `cmd.Env = gitexec.Env()`**
  (`internal/gitexec`, adds `GIT_OPTIONAL_LOCKS=0`). Safe on mutations too —
  only *optional* locks are skipped. Commands that never lock (`rev-parse`,
  `log`, `show`) don't need it.
- **Index-writing mutations are wrapped in `gitexec.WithLockRetry`** (retries
  only on `gitexec.LockHeld(err)`, bounded ~900ms; re-running is safe because a
  failed lock acquisition means git never started the operation).
- In `internal/server` and `internal/tui` this is centralised in `gitRunInDir` /
  `runGit`, with the executable a package var (`gitBinary`) so tests can stub
  it. Remote projects get the same treatment via `remoteGitCommand` (leading
  `GIT_OPTIONAL_LOCKS=0`) and `remoteGitMutation`.

## Web/Desktop Server: project dirs are per-session, not per-process
`h.workDir` is only the **default** project for a web/desktop server, never a
session's working directory. Details, endpoint params and remote-project routing:
`docs/concepts/web-server-project-scoping.md`.

- **Session work follows the session's project root** (`SessionManager` →
  `buildAgentSession` → `ag.SetWorkDir`, `h.lspManagerFor(projectRoot)`). Never route a
  session-scoped operation through `h.workDir`; a new directory-bound endpoint takes an
  explicit project param validated against `allowedProjectRoots()`.
- **Never call `os.Getwd()` inside an `internal/server` handler** — a Finder/Dock-launched
  desktop app starts with cwd `/`, which broke file writes and made
  `resolveWithinWorkdir`'s containment check pass trivially. Resolve against `h.workDir`.
- **Remote (SSH/WSL) project chat, sessions, terminals and the embedded browser are
  served by the host's `ocode serve --remote`**; files, git, `!` commands and port
  forwards stay per-request. The browser tab always renders in Chrome (CDP), never an
  iframe; a remote tab streams the host's Chrome over `/api/browse/cdp/{key}?host=`,
  and its nav/title events need the host in `eventBus.setHosts`
  (`docs/concepts/browser-local-projects-render-in-chrome.md`). A remote project's browser origin is the host's browse
  listener over the workspace browse tunnel (`GET /api/browse/config?host=`; grants,
  revoke and bypass via `/api/remote/{host}/api/browse/*`). Never fall back to this
  machine's browse origin for a remote host: `localhost` there is not the host's. A
  browser surface whose project is not in the list gets `host=null` and loads
  nothing (`hostForProject`); a remote origin is read on each panel mount, never cached
  (the host's browse port moves on restart); revoke carries the tab's project host.
  Only saved project hosts may be proxied. The remote token never reaches the browser,
  and the proxy must restore the browser's websocket subprotocol on a 101. A remote
  failure blocks the turn (502 `remote-connect`) — never fall back to a local agent.
  `~` is expanded only by the server owning that `$HOME` (`projects.ExpandHome`). The SPA
  resolves the host per session (`resolveSessionHost`). An older remote server is
  kept on connect and flagged outdated (`EnsureRemoteServer`), upgraded only by an explicit restart (`POST /api/remote/{host}/restart`); a newer one is reused, because
  the local client is the one that is behind (an older client's explicit restart would
  retire it, and two clients on one host would then keep killing each other's server).
- **A page cannot grant its own tab local access.** The Chrome egress proxy registers a
  page-started commit's host only when the tab's scope already admits it, or inside the
  loopback login-return window (`commitAdmitted`, `internal/browse/cdp/egress.go`). Only an
  explicit navigate registers unconditionally. A refused or abandoned tab releases what it registered.
- **The open-terminal tab list is server state** (`GET/PUT /api/terminal-tabs`,
  `internal/termtabs`): keys are opaque (never `filepath.Clean`); the PUT is a MERGE
  (emit an explicit empty entry for a project whose last tab closed); closing a tab is a
  PERMANENT discard (`DELETE /api/terminal/{id}` also removes disk history). The embedded
  browser's tab strip and per-tab navigation are server state the same way (`GET/PUT
  /api/browser-tabs`, `internal/browsertabs`); only scroll offsets stay per viewer.

## Public artifact sharing (Tailscale funnel): `/p` only, auth required
Public artifact links expose the local server through `tailscale serve`/`funnel`. The first two
invariants are pinned by `internal/server/tailscale_artifact_upstream_test.go`:

- **Every artifact `tailscaleShare` MUST come from `newArtifactTailscaleShare()`.** It is the only
  place `upstreamPath` (`/p`) is set. A bare `&tailscaleShare{mount: artifactTailscalePath}` makes
  `--set-path /p` strip the prefix and forward to the server ROOT, so a public `/p/api/...` request
  reaches the owner's authenticated API.
- **A funnel (public) start is refused with 403 unless `authConfigured()` is true.** Use that one
  predicate for both the funnel gate and `authMiddleware`/`mediaAuthMiddleware`; never re-derive
  `remoteMode || username || password` inline, or the two can disagree.

Artifact responses carry `Content-Security-Policy: sandbox allow-scripts; ...` (`handler_artifact_serve.go`):
the `sandbox` directive gives published pages an opaque origin, so they cannot read the owner's
storage or same-origin API even if a page is served through the share.

## Web/Desktop Context gauge: provider-reported first, estimate as fallback
The gauge (`TUIStatus.context_current_tokens`) and `/context` (`current_tokens`) use
the provider-reported occupancy whenever one exists; a chars/4 transcript estimate is
a last-resort fallback only. `Handler.applySessionContext` and
`Handler.HandleSessionContext` MUST walk the SAME chain (live TUI value →
`Agent.LastInputTokens()` → `Agent.CompactedContextTokens()` → transcript estimate) and
label `ContextSource` by origin — `"actual"` for a provider reading, `"estimated"` for
the fallback, never the reverse. Details: `docs/concepts/web-context-gauge-resolution.md`.

## Plugins: ocode and Claude Code formats share one namespace

`internal/plugins` loads ocode plugins (`plugin.json`) and Claude Code plugins
(`.claude-plugin/plugin.json`, including Claude Code's own installs from
`~/.claude/plugins/installed_plugins.json`). Details: `docs/plugins.md`.

- **One plugin per name, ocode first.** `LoadAllPluginsForProject` dedupes
  before any enable filtering, so an ocode plugin shadows a Claude Code
  install of the same name even when the ocode copy is disabled.
- **ocode's config decides enablement; Claude Code's is only the default.**
  Never write Claude Code's settings or delete from its plugin store —
  `plugins.Remove` refuses paths under it.
- **Listing vs loading.** UI lists and toggles must use
  `LoadAllPluginsForProject` (it includes plugins that are off by default);
  runtime paths use `LoadPluginsForProject(enabled, root)`.
- **SessionStart hook output is cached per process** (`SessionStartContext`)
  because it lands in the cached prompt prefix; re-running per turn would
  both spawn subprocesses and risk busting the prefix. Invalidate on plugin
  install/remove, never per turn.
- **Claude Code hook events other than SessionStart** (`PostToolUse`,
  `UserPromptSubmit`, `SubagentStart`; `internal/agent/plugin_hooks.go`,
  `internal/plugins/claudehooks.go`). The hook list is memoised per agent
  (`pluginHooksFor`); never go back to resolving it per tool call, which
  re-scans the plugin directories. `UserPromptSubmit` output is a user-role
  `[ocode:plugin-hook]` tail block, never system-role and never persisted, and
  runs only for a genuine human prompt (`isHumanPromptMessage`): a new
  synthetic user-role message must start with an `[ocode:` marker or it will
  trigger the hooks. `SubagentStart` output is one system message set at child
  creation only. No lock is held while a hook runs. A hook failure never
  fails the turn, and always writes a debug line.
- **A Claude Code plugin agent's `tools:` list is enforced through
  `AgentDefinition.Tools`, never through `Permissions`.** A sub-agent's
  `Permissions` are applied to the parent's shared `PermissionManager`, so a
  plugin agent's `write: deny` would deny writes for the main agent and every
  sibling. An empty `Tools` means all tools, so a `tools:` field that maps to
  nothing must not load the agent.

## MCP Apps widgets and plugin MCP servers
An MCP tool whose `tools/list` entry declares `_meta.ui.resourceUri` gets its `ui://` HTML rendered by the web chat; enabled plugins' stdio `.mcp.json` servers are merged into `cfg.MCP` in memory. Flow, host protocol and limits: `docs/concepts/mcp-apps-widgets.md`. Invariants:

- **Widget HTML never gets the SPA origin.** It is returned inside JSON and rendered as `srcdoc` with `sandbox="allow-scripts"` only; never add `allow-same-origin`, never serve it as a document from the ocode origin. The host accepts a message only when `event.source` is that iframe's window AND `event.origin === "null"`, and closes the view on a second `load` (self-navigation).
- **The widget tool-call endpoint does not widen what the model can call, and it is not permission-checked.** `MCPClient.AppToolAllowed` admits only tools the server LISTED with `_meta.ui.visibility` containing `"app"`; absent visibility, model-only and unlisted names are 403. Both `/mcp-app/` endpoints refuse a `locked` session. A widget call runs without the permission prompt, so that allowlist is its only gate. Never widen this to "any tool of the server".
- **Tools whose visibility lacks `"model"` are dropped in `ListTools`**, never later: anything in `a.tools` enters the discovery corpus and `GetTool` dispatch. `MCPTool.Definition()` must stay byte-stable (no `_meta`, title or annotations): it is part of the cached tools prefix.
- **Per-call MCP side channels are keyed by tool call ID, never by tool name.** One `*MCPClient` is shared by every session through the process-wide `mcpCache`; a name-keyed image or app result is a cross-session leak. `Execute` without a call ID records nothing.
- **`Message.MCPApp` is display state.** It is attached only when the tool actually ran (`TakeMCPAppResult` reports `ran`); a denied or unanswered call gets none. It must never enter a provider payload.
- **`ui/open-link` confirms before opening**, the same rule as every other URL surface.
- **A project-local plugin's MCP server starts only with an explicit enable** (`external_plugins` entry), never on `DefaultEnabled`: a cloned repo must not spawn a command by being opened. On the web server the process-wide config merges only shared plugins (`MergeSharedMCPServers`); project-local servers load per session, never through `mcpCache`.
- **Plugin MCP servers are stdio only, in memory only, and never override a user `cfg.MCP` entry** (enabled or disabled). `requiresAny` is checked at merge time.
- **The local MCP stdout reader routes by JSON-RPC id and drops everything else.** Never go back to "the next line is the response"; a widget polling a server makes stale and unsolicited lines routine.

## Generative UI ask (`ui_ask` / `ui_render`)
A model-composed UI in the web/desktop chat. Flow, hook config and limits: `docs/concepts/generative-ui-ask.md`. Invariants:

- **One ask pipeline.** A `ui_ask` is a `QUESTION_PROMPT:` row whose element has `kind: "ui"`. It reuses `POST /api/questions`, `pending_asks` and the question continuation. Never clone a handler, and the `question` tool must keep refusing ui fields.
- **The model names a hook; it never sets the command.** Commands come only from the user's global `ui.hooks.<name>` (`config.LoadUIHooks`). Project files never contribute hooks.
- **Tool definitions are static.** `UIRenderTool.Definition()` and `UIAskTool.Definition()` are built only from the catalog constants. Never put session ids, hook names or other live state in them.
- **The hook runs without `as.mu` or `h.mu`.** `startUIAskHook` rewrites the row to `UIAnswerHookRunningResult` before releasing the lock, so the ask is not pending during the hook. The stage re-locks through `claimUIAskTail`, which retries `findPendingSession` while the lock is busy for at most `uiAskRecordWait` (30 s), and checks the tail is still that row. If that finds nothing but the session is in memory, `claimUIAskSession` looks it up by id (TryLock polling) so the superseded path can rewrite its row. `turnActive` and the heartbeat stay up until the result is recorded, and are released explicitly before any hand-off to the continuation.
- **The stage's lock has one release path.** From the claim on, `runUIAskHookStage` holds `as.mu` and unlocks through a flag-guarded `release` with `defer release()`. `spawnAskWork` does not unlock for the ui stage (it is spawned with `held == nil`), so a panic on any early path would wedge the session. Clear the flag immediately before `publishAndContinue`.
- **Every early return after `turn_started` publishes a terminal turn event.** Busy, session gone, superseded, and Stop each call `publishTurnError` (Stop with `ErrTurnCancelled`, which gives `cancelled: true`). The web clears its running state only on a terminal event, so a silent return leaves the turn running forever. A new return path must do the same.
- **A superseded interim row is rewritten, never left promising a result.** `loseSupersededUIAnswer` rewrites the row to `UIAnswerHookLostResult`. On load, `recoverStrandedUIAnswers` does the same for a non-pending interim row. `sameUnresolvedUIAnswer` treats the interim and lost texts of one tool call as one row in `sameMessage` and the sqlite overlap check, so a save never conflicts with the stored interim row. Do not change one side without the other.
- **Stop during a hook writes `ToolCancelledResult` and does not resume.** A hook failure is the opposite: it records `hook.error` and resumes the turn, so the model sees the failure.
- **Validate answers before anything runs.** `validateUIAnswers` requires an object body whose keys are bound `$bindState` pointers, with matching JSON kinds. A rejected answer never reaches the hook.
- **Answering code must check the kind.** The question judge, server auto-continue and the parked child bridge refuse `kind: "ui"`. Pulse, peer `question_answer` and the `/rc` bridge branch of `HandleAnswerQuestion` check it explicitly through `pendingAskIsUI`, which reads the ask's transcript row under the session lock. A busy lock is a retry, never a pass, and the kind check runs before the answer's shape check. A new answer path must do the same, never rely on the answer's shape.
- **ui tools stay out of the TUI, every headless builder, `/btw` and sub-agents.** Headless builders (`run`, scheduled runs, `orchestrate`, ACP) call `tool.DropUITools`; the TUI filters with `IsUIToolName`; `/btw` and sub-agents use `BtwExcludedTools` and `mainAgentOnlyTools`. Telegram sends a `kind: "ui"` event as one plain message and registers no pending answer. A new surface that runs the agent or shows questions must make the same exclusion.
- **The catalog is two-sided.** `UICatalogComponents` and `UICatalogActions` in `internal/tool/misc.go` and `web/src/components/Chat/genui/catalog.ts` change together. `catalog.drift.test.ts` enforces it. `ValidateUISpec` enforces the same lists on the Go side, and `uiBindableProps` (`internal/tool/ui_state.go`) is the one table of bindable props: a new bindable prop goes there.
- **An answered ui result is vetted like a tool result, on BOTH paths.** `recordUIAskResult` runs `Agent.ScanUIAskResult` (redaction; the content guard on the hook output through `scanContentGuardSource`, only when a hook is named), then `TruncateToolResult`. The no-hook branch of `HandleAnswerQuestion` calls the same function with a nil hook, so a plain form is redacted and budgeted too. Never record ui answers through `uiAnswerJSON` alone. Redaction must keep the JSON valid: `maskUIJSON` falls back to masking decoded strings and keys when a span crosses a quote. Never add `ui_ask` to `contentGuardSourceFor`: it would vet the QUESTION_PROMPT sentinel. A flagged hook output records `hook.error` and is not delivered; the turn still resumes.
- **A hook's `"result_spec": null` is absent, not a rejected spec** (`runUIAskHook`).
- **Hook timeouts default to 30 s and cap at 60 s.** The hook's process group is killed on cancel and on timeout. An empty hook `cwd` runs in the session's project root (`in.ProjectRoot`), never the server's process directory.

## Pulse assistant
The Pulse dashboard's overview chat is one current `pulse_…` session at a time
(New chat rotates it; earlier chats stay on disk and are listed by
`GET /api/pulse/assistant/chats`), rooted at `<GlobalDataDir>/pulse` (not a project). Concept doc: `docs/concepts/pulse-assistant.md`.

- **Terminal tools are Pulse-only.** `terminal_tabs`, `terminal_read` and `terminal_screen` live in
  `pulseTools()` and reach an agent only through `configurePulseAgent` (gated on
  `isPulseSession`). Never add them to the builtin toolset. `TestTerminalToolsAreOnlyForThePulseAssistant`
  enforces it.
- **Session-communication tools are a narrow allowlist.** `sessionCommToolNames` (in
  `pulse_tools.go`) is the only Pulse-tool subset a non-Pulse session gets: `session_read`,
  `session_recap`, `session_ask`, `session_send` (with `queue`), `session_command`. They carry NO
  Allow rule, so every call asks. `sessionCommScope` confines each target to `allowedProjectRoots()`,
  refuses `host`, and refuses the caller's own id (canonical compare, `sessionCommTargetAllowed`).
  The ask resolvers `permission_resolve`, `question_answer` and `question_dismiss` never join this
  allowlist: a session that could resolve its own or a sibling's permission ask is self-escalation.
  Besides Pulse, only the peer socket serves them (see "Peer control socket").
  `pulse_board`, `project_list`, `agent_runs`, `host_connect`, `session_new` and `session_close` also
  stay Pulse-only for agents. The MCP socket reaches `session_new` only through its own `new_session` tool
  (`peerWriteTools`, agent-hidden), never through `sessionCommToolNames`. A denylist would leak new Pulse tools, so keep it an allowlist. Command lines go to the model only through `pulseTerminalRows`, which checks
  `terminalAccessAllowed`.
- **It is never on the board.** `buildPulseRows` skips every `pulse_` id; any new
  surface listing sessions (board text, `agent_runs`, search) must exclude it too.
- **`allowedProjectRoots()` is a security boundary; the pulse root is not in it.**
  Only `sessionSearchRoots` (session lookup) adds it. Never widen the boundary for it.
- **Permission design:** read tools and `memory_write` have explicit allow rules;
  the write tools (`pulseTool.ask`: `session_send`, `session_command`,
  `permission_resolve`, `question_answer`) get NO rule so each call is a normal
  permission ask. A new tool that acts outside the assistant's own files must set
  `ask`. `memory_write` is allowed only because it touches the assistant's own
  size-capped notes.
- **Board and memory are user-role, never system-role.** `[ocode:pulse]` (with the
  `[ocode:pulse-memory]` section) changes every turn; a system-role copy busts the
  prompt cache. The system prompt is one stable `SetSystemPromptOverride` message.
- **`session_command` is a fixed allowlist** (`pulseCommands`); an unsupported
  command is an error. Never add a "send it as chat text" fallback.
- **Write tools never queue.** `session_send` refuses a target that is mid-turn,
  compacting or paused on an ask. Write tools reuse the HTTP handlers through
  `pulseCall`; do not copy their logic. **A remote target is Pulse-only.** When
  the session is not local, `pulseWriteTargetHost` resolves the host from the
  board row (or an explicit `host`, always validated against saved projects) and
  refuses a host with no live connection — it never dials. The busy pre-check reads
  the host's `GET /api/sessions/{id}/state` (`turn_active`, `compacting`,
  `pending_asks`) and treats a missing field or a failed read as a refusal, then the
  same host handler is reached over the workspace connection
  (`pulseRemotePostJSON` → `/api/sessions/{id}/message` or `/queue`).
  The other write tools (`session_command`, `permission_resolve`,
  `question_answer`, `question_dismiss`, `session_close`) stay local-only and
  name the host. `sessionCommScope` still refuses `host`, so this does not widen
  the non-Pulse subset.
- **No pre-built agent on `GET /api/pulse/assistant`:** the first message builds it,
  so profile resolution matches the message path (a pre-build forced a rebuild and
  an illegal bootstrap transition).
- **The activation gate fails toward idle, never toward waking.** The assistant's own
  English condition (`activation_read`/`activation_write`, `<pulse root>/activation.md`) is
  applied by the `pulse_activation` decision judge to each stop-indicator batch
  (`internal/server/pulse_activation.go`); only a confident `wake` sends the assistant a
  user-role `[ocode:pulse-activation]` message. No condition, judge error, low confidence or
  no decision backend must leave it idle, and a held batch (assistant busy, 15 s cooldown)
  is judged later, never dropped to "wake anyway". The pass is non-reentrant (`tickMu.TryLock`),
  lock order is `pulseMu` -> `pulseAct.mu`, and a verdict from an older condition generation is
  discarded (`stale`), never sent. Concept: `docs/concepts/pulse-assistant.md`.
- **Recap runs under `pulseRecapTimeout` (90 s)** via `Agent.RecapCtx`; a timeout is
  an error, never "Recap timed out." text passed off as a recap.

## Data Storage
All persistent state lives under `internal/paths.GlobalDataDir()` (macOS
`~/.local/share/opencode`, Linux `$XDG_DATA_HOME/opencode`, Windows
`%LOCALAPPDATA%\opencode`); layout and sub-directories:
`docs/concepts/data-storage-layout.md`.

- Resolve the logs dir via `paths.LogsDir()`, never `filepath.Join(GlobalDataDir(), "logs")`.
- `tabs.json` (and `terminals.json`) are shared by every server process, so the store
  merges under a cross-process lock: a `PUT` replaces only the projects it names. Never
  turn this back into a whole-map replace.
- Sessions are keyed by a SHA-256 slug of the git repo root; the TUI's `m.workDir` (not
  `os.Getwd()`) is the source of truth for project resolution.

## Backend / Sync URL Split (2026-09-03)
`backend_url` is local-dev-only (empty or `http://localhost|127.0.0.1[:port]`); the
production hub belongs in `sync_url`. A legacy `backend_url: "https://hub.mercstudio.com"`
is preserved on disk but resolves to same-origin — when diagnosing a user whose hub
routing broke after an upgrade, check `ocodeconfig.json` and migrate it to `sync_url`.
Full migration notes: `docs/concepts/backend-sync-url-split.md`.

## Prompt Cache Stability
Anthropic prompt caching reads one linear prefix in a **fixed order: `tools` →
`system` → `messages`** (breakpoints in `internal/agent/client.go`), so **any change
to the tools array invalidates the `system` block and the message prefix too**. Full
rules and rationale: `docs/concepts/prompt-cache-stability.md`. For any change that
touches tools or the base prompt:

- **Never put per-turn-varying content in `tools` or `system`.** `LoadContext` must be a
  function of stable, preload-time state (config flags), not a per-turn result.
- **`GetToolDefinitions` must emit a deterministic order** (`sort.Strings` over names);
  `a.tools` is a map and unsorted iteration busts the cache every request.
- **Tool sets that grow are grow-only/sticky within a session** (discovery `Session`), so
  a no-new-attachment turn sends a byte-identical tools array.
- **Every discovery attach path is judged** (`runDiscovery` and `discover_more` both run
  `judgeDiscoveryCandidates` before `Seed`; the judge may only veto, failures fail open),
  and **discovery must never fail open the MCP tool gate** (`discoveryAllows` consults no
  warm/corpus state; a cold turn starts with zero MCP tools; a failed `Session.Select`
  attaches nothing and never sets `disco.enabled = false`). `doc_search` results pass
  through the same judge before the context subagent sees them. See
  `docs/concepts/discovery-typesafe-judge.md`,
  `docs/concepts/discovery-mcp-tool-gating.md`,
  `docs/concepts/doc-search-relevance-judge.md`.
  Two deliberate widenings, both still grow-only: **MCP tools attach per server**
  (`expandMCPServerGroups`: one judged-in tool of a server seeds its siblings, except a
  sibling the judge vetoed in that same pass, `judgeVetoedIDs`), and **pinned MCP servers**
  (`Agent.SetPinnedMCPServers`, from the session-metadata key `pinned_mcp_servers` that
  `POST /api/chat` accepts only on the creating request) are seeded by `SyncPinnedSkills`
  on every `runDiscovery`, never ranked or judged. The server name comes from
  `tool.MCPServerTool` (set in `addMCPTools`); a restored name set has none and expands to
  itself. The auto-permission judge state for an MCP call carries `tool_description` and
  `tool_risk` (the server's optional per-tool `risk` from `tools/list`, `tool.RiskHintTool`).
- **Role determines caching, not array position.** `collectAndRemoveSystemMessages`
  hoists EVERY `system`-role message (tail ones too) into the cached `system` field, so a
  tail `system` injection that varies per turn busts the whole system cache. Volatile tail
  injectors are therefore **user-role**: `injectNotesTail`, `injectTodoTail`,
  `injectDirMDTail`, `injectLSPDelta`, the TUI `[ocode:selection]`, and the
  `[ocode:event]`/`[ocode:context]` transcript notices. Split by volatility
  (`injectDiscoveryContext` is the model): stable content → `system`; volatile content →
  `user`, wrapped in an `[ocode:discovery]`-style marker. **Never persist a `system`-role
  transcript message for anything that can happen more than once per session.**
- **LSP diagnostics are message-level, never system-role** (`lsp_inject.go`): appended to
  the writing tool's result, or one `[ocode:lsp]` user-role tail block via `injectLSPDelta`;
  LSP server problems stay out of the prompt (`Message.Notice`).
- **Subdirectory `CLAUDE.md`/`AGENTS.md`/`OCODE.md` are lazy and volatile**
  (`dir_docs.go`): queued once per directory per session into a user-role
  `[ocode:discovery]` tail block; compaction clears the seen set.
- **Anthropic breakpoints** (`applyAnthropicConversationBreakpoints`): last tool, system,
  and the last two user-role messages. Do not add a fifth marker — Anthropic allows four.
- **Project `*.md` files are part of the discovery corpus** (`md_discovery.go`) except the
  always-on briefing set and files inside an active OKF bundle's `docs/`; summaries are
  cached in `.ocode/md-summaries.json`.

## Environment Prompt
The LLM receives an `<env>...</env>` block at session start from
`internal/agent/prompt.go` (working directory, git-repo flag, platform, date; a
remote-project session adds a `Project host:` line; there is no git-branch line).
Parse the block at runtime rather than assuming a shape. Details:
`docs/concepts/environment-prompt.md`.
