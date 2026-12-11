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