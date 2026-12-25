# Decision log

## 2026-12-02 File-change journal: keying (D1) and capture mechanism (D2) for terminal, !shell and Claude Code writes
- Level: council
- Options: D1 (a) per-project journal with source field / (b) per-session keying. D2 (a) fsnotify watcher per project root, time-window attribution / (b) per-command stat-walk wrap of PTY and !shell / (c) no terminal or !shell tracking
- Recommendation: D1 a — terminal tabs outlive sessions; D2 a with guards — the user's stated wish is coverage, and (c) leaves the stated gap open
- Debate:
  - skeptic: D1 a, D2 a — (b) cannot bound interactive shells; (c) leaves the blind spot
  - visionary: D1 a, D2 a — one watcher per project sees every writer
  - operator: D1 a, D2 c — fsnotify attribution is guesswork without PIDs
  - chair: D1 a, D2 c — no stated wish found; easiest-to-undo fallback (see note)
- Picked: none — not pursued (by: user)
- Options considered, with flaws:
  - D1 a (per-project journal + source field): handles terminal tabs that outlive sessions. Flaw: a second store, a second view filter, and a rule for which journal a row lands in. Adds no capture by itself.
  - D1 b (per-session keying): terminal writes land on the session that owns the tab. Flaw: a tab that outlives its session, or switches session, puts rows on the wrong session.
  - D2 a (one fsnotify watcher per project root, time-window attribution): sees every writer, including tools ocode cannot wrap. Flaws: paths only, no PIDs, so overlapping writes are guesses; kernel event overflow under heavy writes drops events silently; inotify max_user_watches on large repos; kqueue needs one fd per watched file on macOS; .gitignore and watcher.ignore paths never appear; rows cannot be undone.
  - D2 b (per-command stat-walk wrap of PTY and !shell): exact per command. Flaw: an interactive shell has no command boundary to bound the walk.
  - D2 c (no terminal or !shell tracking): no misattribution. Flaw: the terminal, !shell and Claude Code blind spot stays open.
  - Exact capture exists only for Claude Code Write and Edit calls (stream `file_path`, internal/agent/claude_code_client.go around lines 427-435). Exact terminal or !shell tracking would need command boundaries such as OSC 133 prompt markers, which are unverified for ocode's shells, and background processes still escape them.
- Risk (if ever revisited): time-window misattribution; mitigation: label "likely from", never undoable, mark overlapping windows unattributed, show overflow in the tab.
- Note: the chair's "no stated wish" premise was wrong. The user stated they want terminal, !shell and Claude Code writes tracked. The chair's D2 c pick did not meet that wish.
- Concern raised: yes
- Own pick: D1 a, D2 a
- Revisit only if the user asks. Do not start this work by default.
- User verdict: declined — user chose not to pursue this attempt.

## 2026-12-04 Editor file grants: do not reach the agent's file scope
- Level: user decision (no council run)
- Options: A (grants feed the agent's allowed roots: per session, prompted, read and write, host-bound for remote) / B (grants stay editor-only; agent scope stays separate)
- Recommendation: B — the documented split and `TestFileGrant_DoesNotWidenAgentScope` pin it; A reverses it and needs a host-binding design
- Picked: B (by: user)
- Scope: the Files tab's "Open folder…" action (an editor grant) lists any absolute folder and is not bounded by the agent's accessible-files list. The agent's list is a separate scope and can hold any path.
- Revisit only if the user asks, and only with a fresh go-ahead. Do not wire grants into `internal/agent` or `internal/tool` by default.
- Recorded in: `docs/concepts/file-editor-grants.md`

## 2026-12-04 Checked granted files: the LLM may read them (reverses "grants do not reach the agent")
- Level: user decision (no council run)
- Decision (by: user): a granted tab shows the include-in-context checkbox. When checked, its absolute path is sent to the active chat session as an `@path` reference. The LLM reads the file with its own read tool. File content is never injected directly. The Files tab lists granted files.
- Scope: this does not change the agent's allowed roots. A read of a granted path still goes through the agent's normal permission check. Earlier answers (session-only grant, read and write, remote) are superseded: this entry covers read only.
- Open: the agent's allowed-roots list is process-wide (`internal/tool/file.go`), so a per-session grant was never implemented. Not needed under this decision.
- Image exclusion: granted image files get no checkbox and are never sent. The server embeds `@` image references into the request with no permission check (`internal/agent/client.go`, `IsImageFile`), which would inject content directly. Text files are sent as paths only, and the server leaves them as literal text.
- Verified: a read outside the agent's roots asks for permission (`internal/agent/permissions.go`, `tool.read.out_of_scope`). Web `@path` text is not expanded on the server.
- Revisit if the user asks for write access, for prompt-free reads, or for granted images.

## 2026-12-08 MoE detection for the local-model fit badge
- Level: council
- Options: A heuristic name / B GGUF header read / C HF repo metadata / D no detection
- Recommendation: D - keep the size-only badge; easiest to undo, no profile or stated wish breaks the tie
- Debate:
  - skeptic: D now, then B for installed files only - size badge is correct, exact header beats guesses
  - visionary: B - GGUF header holds exact expert counts; resolve lazily and cache
  - operator: D - memory figures already right for MoE; detection adds latency and failure modes
- Picked: D (by: council)
- Risk: a too-large MoE file may still run with --n-cpu-moe offload, so the badge understates it; mitigation is total-memory wording, no "cannot run", no speed figure
- First step: debug-log-only count of too-large files whose names match the A<n>B pattern, no UI or handler change
- Concern raised: yes
- Own pick: B
- User verdict: pending (the user asked for the council; a verdict on D is still open)
- Correction (advisor review, same day): the council's risk premise was wrong. On Apple Silicon, --n-cpu-moe keeps expert weights in the same RAM pool, so a too-large MoE file stays too large. The open question is whether expert buffers fall outside the 78% Metal budget, which would only affect the partial tier; unverified. Also, the visionary was the only seat that picked B outright; the skeptic's first step was D, with B later for installed files only. ocode passes no -ngl, --fit or cpu-moe flags; llama-server b9777 defaults are -ngl auto and --fit on, so the "Partial GPU Offload" label describes llama.cpp's own auto-fit, not an ocode setting (not verified by starting a model).
- User verdict: overrode to C (2026-12-08). Scope: one lazy GET /api/local/catalog/arch per selected repo, GGUF architecture checked against an allowlist of MoE architectures present in the pinned llama-b9777 build; label only, memory figures unchanged; no active-parameter display.
## 2026-12-08 Advisor gate: review-only turns get the completion review
- Level: user decision (batched triage question, no council run)
- Options: A keep the current policy (a zero-write turn skips the judge; live scenario 7 pins skip_not_substantive) / B review review-only turns too
- Recommendation: A — deliberate policy, pinned by a live scenario
- Picked: B (by: user)
- Scope: change the `advisorNoSessionChanges` short-circuit and the `advisorGateInstructions` "answer to a question is not substantive" rule; add a live scenario pinning it (gated on TYPESAFE_API_KEY — unset on this machine, so unverified here); update the CLAUDE.md advisor section and `docs/concepts/advisor-gate-judge.md` (via the context writer) in the same landing. Supersedes the 2026-11-17 TODO entry.
- Revisit: only if advisor spend on answer-only turns becomes a problem.

## 2026-12-08 Claude Code bridge: refuse sudo elevation asks
- Level: user decision (batched triage question, no council run)
- Options: A refuse elevation asks outright / B keep staging plus a warning that the password is unused / C leave as-is
- Recommendation: A — Claude Code runs sudo itself with no TTY, so a staged password is never used
- Picked: A (by: user)
- Scope: the decide-only approval path of the Claude Code approval bridge returns a clear refusal for sudo/su elevation instead of staging a password. No secret staging at all.

## 2026-12-08 Temp-dir permission policy: the test aligns to the implementation
- Level: user decision (batched triage question, no council run)
- Options: A align the test to policy (temp dirs auto-allowed for EVERY path-scoped tool) / B narrow the predicates (temp allowed for shell only) / C leave the test failing
- Recommendation: A — the implementation states the policy in two places; only the test disagrees
- Picked: A (by: user)
- Scope: TEST-ONLY change: the `read /tmp/test.txt` case of TestPermissions_TempDirAutoAllowed becomes PermissionAllow with a comment citing this decision. The implementation is unchanged — this is not a permission relaxation.

## 2026-12-11 Velo project snapshots: per-project watcher
- Level: user decision (design approved with "go"; no council run)
- Options: A project `.ocode/settings.json` / B per-user `velo.json` keyed by root / C no persisted toggle
- Recommendation: B — a cloned repo must not enable a watcher or supply a binary (advisor security review)
- Picked: B; toggle in the project menu and Settings → Files & Data → Velo; MIT license pending user confirmation
- Scope: `docs/superpowers/specs/2026-12-11-velo-project-snapshots-design.md`. Enable starts one `velo watch` and disable stops it through `tool.StartSupervised`. Read-only auto-allow is limited to the resolved binary, read-only subcommands, no redirect flags and in-root paths. `~/www/velo` is untouched until the license is confirmed.
- Note: the context writer is unavailable, so the spec and the docs index/log were written directly; verify them when the writer works.
- Approved: user 2026-12-11. Plan split into `INDEX.md` plus parts 01-06; the persistent project-row Velo badge moved to phase 2 because it would need per-project polling.
- Landed 2026-12-12: per-user toggle, supervised watcher, remote upload, chat awareness, read-only allowlist with write-tool/execution guards, scanner exclusions, UI. Final gates: build, vet, gofmt, all touched Go packages, web 99 tests + typecheck, packaging. Deferred: I5 desktop payload, remote Windows naming, compaction notice (TODO.md).

## 2026-12-18 Browser content guard whitelist and toggle
- Level: quick pass (advisor consulted; user approved "yes build")
- Options: A reuse permissions.allowed_hosts for the wider browser exemption / B add permissions.content_guard.allowed_urls that only skips the content guard
- Recommendation: B — allowed_hosts means "may visit without asking" and often holds sites with user-posted content; reusing it would silently trust more content
- Picked: B (by: user)
- Scope: `permissions.content_guard.allowed_urls` (host/wildcard/URL-prefix matching shared with allowed_hosts) exempts frame-less URL-carrying browser reads (`text`, `find`, `snapshot`, `controls`, `pick`, `select`, `fill_form`) and the `browser_run` final page. `console`, `network`, `tabs`, frame reads and raw URL-less actions stay judged; missing/invalid/non-http URLs fail closed. New `permissions.content_guard.browser_enabled` toggle (default true) in Settings UI. Config routes stay covered by the self-escalation guard.
- Residual accepted (2026-12-18, advisor review): frame-less `snapshot` and `controls` on an allowlisted remote page include embedded-frame content and are delivered unjudged; the explicit user-maintained allowlist trusts that page as it does for the loopback residual. `permissions.content_guard` is global-config only — a project `.ocode/settings.json` cannot set or override it (that loader reads only `extra_allowed_paths`, and `ParsePermissionRules` reads only tools/bash). The allowlist and toggle apply to sessions on the host that owns the config; remote SSH/WSL projects use their own host's config.

## 2026-12-18 Public HTTPS MCP endpoint for cloud connectors: hub relay vs direct funnel
- Level: architectural (design only; user decision pending)
- Options: A ocode → kakiit outbound relay + public HTTPS MCP endpoint on kakiit (`/api/ocode/mcp`) using sync-bearer poll/reply and kakiit OAuth 2.1 / B expose ocode directly through Tailscale funnel / C OpenAI Secure MCP Tunnel (ChatGPT only, not Gemini)
- Recommendation: A — kakiit already terminates public HTTPS and runs OAuth 2.1 + Dynamic Client Registration with Streamable HTTP MCP (kakiit `src/server/api/mcp.ts:60-67`, `src/server/api/routes/mcp.ts:4-5,17,68-69,94`, `src/server/api/routes/oauth/*`, routed in `src/server.ts:49-61`); it has ocode sync-bearer routes under `/api/ocode/*` (`src/server/api/lib/ocode-sync-auth.ts:25-41`; mounted at `src/server/api/index.ts:211-218,832-845`) and a long-running PM2/Bun server (`ecosystem.config.cjs:68-72`). ocode only has local stdio `mcp serve`/peer Unix socket and no inbound public listener.
- Ruled out: Option B (Tailscale funnel) conflicts with the project rule "Never add an HTTP route for this: default `serve` has no auth" and would expose ocode to the internet without a ChatGPT/Gemini OAuth story; Option C covers ChatGPT only.
- Picked: A (by: user, 2026-12-18). The earlier turn's changes (`internal/mcpconnect/`, `internal/server/handler_mcp_clients.go`, `server.go` route lines, `OpencodeMcpForm.tsx` + tests) belong to the desktop connect buttons, not this goal.
- Security questions for the user: (1) Recommended: relayed external tool calls go through the session's normal permission ask/auto-judge — the 2026-12-14 accepted risk (no per-call ask, like `mcp serve`) covered trusted local callers, and a cloud caller is less trusted. (2) The cloud relay must never be able to answer a pending permission ask (CLAUDE.md self-escalation rule): hard-code a relay tool allowlist omitting `resolve_permission`, `answer_question`, `dismiss_question` (never an exclusion list) and add `TestCloudRelayToolSetNeverIncludesAskResolvers` (patterned on `TestTerminalToolsAreOnlyForThePulseAssistant`) so a resolver reaching the relay fails a test. (3) JSON-RPC args/results transit and are briefly queued in kakiit's DB; keep short TTL, no payload logging, explicit opt-in.
- Target-machine routing (settle before building): the Settings card must show which ocode machine a cloud call will hit and require an explicit target; never silently route to "most recently active".
- Stop conditions: revoked sync bearer → `requireSyncToken` returns 401 (invalid or revoked sync token) and stops the poller; disconnected ocode → pending request expires and the public endpoint returns "no ocode app connected"; `mcp_access_enabled` off → ocode refuses every `tools/call`; disabling the cloud connector stops polling.
- Scope if approved: kakiit DB migration (created with the migration tool, never by hand) + relay queue + `/api/ocode/mcp` Streamable HTTP endpoint with an `ocode:connect` OAuth scope and path-aware protected-resource metadata; ocode long-poll client reusing the `internal/mcpcli` tool dispatch + Settings → MCP "Cloud connector" card (explicit opt-in, loopback-guarded, target machine shown); tests both sides; docs via `okf:context-writer`. Kakiit is its own repo with its own CLAUDE.md, decision log and migration rules.
- Landed 2026-12-18 (working tree; nothing committed):
  - kakiit: migration `0334_ocode_mcp_relay.sql` (generated by drizzle-kit; applied locally; snapshot reconcile `0335` recorded) creates `ocode_mcp_device` (unique on (userId, deviceId), explicit updatedAt) and `ocode_mcp_request` (status check constraint `pending|claimed|done|expired`, expiresAt index). `relay-service.ts` registers devices without upserts, claims with `SELECT … FOR UPDATE SKIP LOCKED` inside a conditional UPDATE, waits by polling, and hard-deletes expired rows after a grace period. `ocode.mcp.ts` serves sync-bearer `/api/ocode/mcp/{poll,reply,status}`. `mcp-ocode.ts` serves the public OAuth-protected Streamable HTTP endpoint `/api/mcp/ocode/:deviceId` (`mcp:connect` scope, token user must own the device; 405 GET/DELETE; path-scoped protected-resource metadata `/.well-known/oauth-protected-resource/api/mcp/ocode/:deviceId`). Tests: `ocode.mcp.test.ts` 5 passing.
  - ocode: `mcp_cloud_enabled` config (default off, fail-closed read, targeted save), `internal/mcpcloud` long-poll relay (stops on 401/403 revoked sync token; survives transient failures with backoff; persistent device id file `mcp/cloud-device.json` 0600), `internal/mcpcli` cloud relay with a hard-coded 11-tool allowlist (no ask resolvers; `TestCloudRelayToolSetNeverIncludesAskResolvers`), `GET/PUT /api/config/ocode/mcp-cloud` (409 when access off or no sync login; 409 on remote-mode server), wired at boot, sync login/logout and Handler.Shutdown. Web Settings → MCP "Cloud connector" card shows the target machine (`device_name` + `device_id`), the device-scoped public URL, copy button and enable/disable. Tests: mcpcli, mcpcloud, config, server handler, web (18 OpencodeMcpForm tests).
  - Security posture applied: cloud callers can only use the non-resolver allowlist; `send_message` queues a normal session turn (which faces the session's own permission ask/auto-judge), read/stop tools do not execute shell/writes, and ask resolvers are excluded; every tools/call still checks `mcp_access_enabled`; hub rows are short-TTL and hard-pruned; payloads are never logged; Settings card names the target device explicitly.
  - Not live-tested: real ChatGPT/Gemini OAuth connector flow and production hub migration deployment.

## 2026-12-21 Embedded browser: per-project shared login, middle-click background tab
- Level: user decision (proposal + advisor review + batched picks)
- Options: A sub-tab inside browser pane / B standalone background tab / C keep per-tab isolation
- Recommendation: B — full browser tabs are already a top-level tab kind with OPEN_BACKGROUND and per-project persistence; a side-pane sub-tab strip would duplicate UnifiedTabBar
- Picked: B (by: user, 2026-12-21)
- Scope: one login pool per project via a server-validated partition key (cookie jar + pooled Chrome context shared across that project's stateKeys; isolated across projects). The session cookie name stays PER-SURFACE (`tabCookieName(stateKey)`): browsers match cookies by host, not port, so every tab origin on 127.0.0.1 would overwrite a project-named cookie and log siblings out — sharing lives in the jar/context behind the per-surface cookie. stateKey stays per-surface UI identity. Revoke: closing a tab ends only its session (pool survives); wiping the pool is an explicit per-project sign-out (`RevokePartition`, API only — no UI yet, see TODO.md). Middle-click (chat links, inside Chrome, inside iframe/local pages) opens a background standalone tab with the same pool; plain click unchanged, URL chooser kept for plain clicks outside the browser.
- Agent browser: user override — the agent JOINS the per-project pool (advisor recommended separate in phase 1; accepted risk: a prompt-injected page could act via browser_run as the signed-in user; content guard filters reads, not actions).
- Remote projects: host owns jar/session via forwarding origin; never local fallback (fail-closed).
- Trade-off accepted: within a project, tabs lose protection from each other's cookie tricks (tossing/session fixation); sign-in/out propagates project-wide. Cross-project 403 tossing defence stays.

## 2026-12-24 Embedded browser: other sites may reach local ports while a localhost tab is open
- Level: security confirmation
- Options: keep access for other sites in the same project / block it
- Recommendation: keep, with the risk stated (a page in that project can call services on the machine that renders it, remote host included for remote tabs)
- Picked: keep (by: user, 2026-12-24)

## 2026-12-25 UI file browser has full filesystem access; only the AI stays confined
- Level: user decision (security change)
- Options: keep per-folder editor grants / full access for the UI, AI confined to project root + extra dirs
- Recommendation: build as asked; a grant was self-service for any client that could already open a terminal
- Picked: full access (by: user, 2026-12-25: "ui files browser and opening file should always have full access, only ai is limited to the project root and extra dirs allocated")
- Supersedes: the editor-grant gate and the closed-LFI containment rule in `docs/concepts/file-editor-grants.md`. The 2026-12-04 rule (grants never widen the agent's roots) still holds.
- Kept: `..` refusal, saved-remote-host check, `.git` protection, agent roots. Added: the agent's loopback calls to `/api/files`, `/api/fs`, `/api/db` always ask; cross-site writes to `/api/` are refused.
- Accepted risk: a server with no login lets anyone who reaches it read and write any file (the terminal already allowed this).
