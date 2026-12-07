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
