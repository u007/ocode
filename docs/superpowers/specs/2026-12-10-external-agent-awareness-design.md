# External agent awareness — design

**Date:** 2026-12-10
**Status:** Approved design; self-reviewed 2026-12-10, pending user review
**Scope:** ocode learns which other coding agents (Claude Code, Codex,
Antigravity/Gemini ACP, Cursor) are live on the same project, tells its human
and its model at session start, re-checks on demand, asks before overlapping
edits, and can message a live Claude Code session over Claude's own
cross-session socket. The claude-si `ocode-peers` plugin gains the mirror
on-demand check.

This is the reverse direction of `PLAN-peer-control/`. Peer control lets
*another* agent drive ocode sessions. This design lets *ocode* see the others.

## 1. Why

ocode already knows its own peers: every TUI/`serve`/desktop host registers on
the peerctl Unix socket (`internal/peerctl`, `<pid>.sock` under the global
data dir), and `ocode session ls` matches sessions by git common dir
(`peerctl.CommonDir`), worktrees included. Claude Code reaches ocode through
the claude-si `ocode-peers` SessionStart hook (`announce.sh` prints
`ocode session ls`) and its skill.

Nothing tells ocode that a Claude Code, Codex, Antigravity, or Cursor session
is working the same files right now. Edits from those agents skip ocode's
snapshot store and Changes tab (which reads snapshots plus ocode's own bash
detection hook, `internal/tui/changes_model.go`), and their `git` commands can
contend on `index.lock` — `gitexec` protects ocode's own git calls only.

The user runs several agents side by side on this machine (live on
2026-12-10: four Claude Code CLI sessions, one on this very project). ocode
must check first, the way the claude-si hook checks first from the Claude
side — but driven by ocode itself.

## 2. What the probes found (2026-12-10, darwin, this machine)

Live signals per agent, verified by execution:

| Agent | Signal | Strength |
|---|---|---|
| Claude Code CLI | `~/.claude/sessions/<pid>.json`: pid, cwd, status (`busy`/`idle`), name, version, `peerProtocol`, `peerFeatures`, `messagingSocketPath`. `claude agents --json` lists the same plus background sessions. | Gold |
| Codex | Rollout first lines: `session_meta.payload.cwd`. Liveness: live `codex` pid or recent mtime. | Medium |
| Antigravity / Gemini ACP | Process shape `gemini --experimental-acp` / `agy`; ocode spawns the former itself as its `antigravity/` model backend (`internal/agent/antigravity_launch.go:86`). The Antigravity app keeps only helpers running; conversations are opaque `.pb` blobs, no project map. | Weak |
| Cursor | `workspaceStorage/<hash>/workspace.json` → `folder`. Persists after quit. | Weak |

Claude Code also has **native cross-session messaging** (documented at
code.claude.com/docs/en/cross-session-messaging, tools `ListAgents` /
`SendMessage`, `notify_when_idle` since v2.1.236). The wire protocol was
reverse-engineered by third parties (leecaa/claude-code-message PROTOCOL.md,
Claude 2.1.282) — it is **not a public contract** and may change in any release:

- Registry: `~/.claude/sessions/<pid>.json` (table in §4.1).
- Inbox: `/tmp/cc-socks/<pid>.sock` on macOS (dir 0700, socket 0600).
- Auth: receiver key file
  `~/.claude/sessions/<pid>.<sha256(path.resolve(sock))>.key` (0600) holding
  `{"peerToken": …, "procStart": …, "pidDomain": …}`. `path.resolve` does not
  follow symlinks.
- Wire: one connection per message, newline-delimited JSON, sender writes
  then half-closes. Frames:

  ```json
  {"type":"auth","token":"<receiver peerToken>"}
  {"msgV":1,"msg_id":"<uuid>","type":"user","priority":"next",
   "from":"uds:<sender sock>",
   "message":{"role":"user","content":"<cross-session-message from=\"uds:<sender sock>\" from-name=\"<name>\" from-mode=\"bypass|prompting\">\n<text>\n</cross-session-message>"}}
  ```

- Receiver checks the token, then applies **permission-class parity**:
  `from-mode` must match the receiving session's class (`bypass` /
  `prompting`); mismatch, or an undeclared sender to a bypass recipient, is
  **held** for human approval. Outcomes: delivered / held / refused / dropped.
  `delivered` means queue admission, not model consumption.
- `from-mode` accepts only `bypass` or `prompting` — never the CLI spellings
  (`default`, `bypassPermissions`).
- Replies connect back to the `from` address, which must be a local socket.
- `procStart` on macOS is `LC_ALL=C TZ=UTC ps -o lstart= -p <pid>`; a
  local-time value makes the record look like a recycled pid and is silently
  skipped by Claude itself.

### Spike results (this machine, Claude 2.1.341)

Throwaway interactive receiver (`claude --name extagents-spike --tools ""` in
a PTY, cwd = ocode repo). Only `from-mode` changed between runs:

- **Spike 1 (`bypass` vs prompting receiver):** auth accepted, sender pid
  verified, message **held** — "The sending session's permission mode class
  doesn't match this session's". Held message reaches Claude only on human
  approval.
- **Spike 2 (`prompting`):** **delivered**. Transcript shows a user turn:
  `Another Claude session sent a message: <cross-session-message
  from="uds:…" from-name="ocode-spike" from-mode="prompting">SPIKE-MSG…`;
  PTY shows `Message from @ocode-spike: SPIKE-MSG…`.
- **Unproven:** reply/control path. Receiver had `--tools ""` (no
  `SendMessage`), so no reply was captured. Same-connection responses were
  empty; zero connections arrived at the spike listener socket.
- Cleanup verified both runs: spike pid dead, its
  `~/.claude/sessions/<pid>*` files and socket removed. Live sessions
  (including pid 58757 on this project) untouched.

Spike 3 (tools-enabled receiver, reply capture) is a gate for the reply path
only — see §5.

## 3. Decisions locked

- **Direction:** ocode checks. Not other agents checking ocode.
- **Scope:** announce at session start + on-demand tool.
- **Agents:** Claude Code, Codex, Antigravity/Gemini ACP, Cursor.
- **Collision:** ask the user before an overlapping edit (human decides).
- **Claude socket send: included** (user override of advisor's defer
  recommendation), spike-gated, ask-every-time. Reasons accepted with
  mitigations in §6: impersonation concern (sender must honestly declare
  `from-name="ocode"`, `from-mode="prompting"`), held-message silence
  (reported as `sent (unacknowledged)`), loop risk (peer messages count as
  human turns on both sides), protocol drift (degrade to read-only).
- **No messaging to Codex/Antigravity/Cursor** in v1 — no proven inbound
  channel. Inform + ask user only.
- **No process-scan claims beyond evidence.** Weak signals are labelled as
  such (§5). Never merge Codex `live` and `recent`.
- **Advisor amendments folded in:** parent-chain self-exclusion (not
  registries), `external_peers` tool registered statically at session start,
  `procStart` liveness check, git-common-dir project match for peers (cwd may
  be a subfolder), advisory wording at the gate, P1+P2 merged, P4 pulled
  early, P3 held until detector data exists.
- **Duplicate-work check (2026-12-10):** the one live ocode session on this
  project titled "Ocode Peer Awareness Across Agents" is this design
  session itself (`(you)` in `ocode session ls`; `touched_files` = this
  spec + its todo only). No second session is building this feature.

## 4. Detector — `internal/extagents` (new package)

One entry point:

```go
Detect(projectRoot string) []Agent
```

`Agent` carries: kind (`claude-code` | `codex` | `antigravity` | `cursor`),
pid (0 when unknown), name, status (`busy` | `idle` | `live` | `recent` |
`running`), cwd, project match, since, `touched_files` (info only, §4.5),
and for Claude: socket path, session id, peer features.

Project match: resolve the peer's cwd to its git common dir via the existing
`peerctl.CommonDir` and compare with the project's common dir. Cache per
cwd. Never string-match raw cwd (subfolder-safe, worktree-safe). Peers
outside any git repo match only on exact cwd equality and are reported with
their raw cwd.

Every probe is best-effort: a failed probe contributes nothing, never an
error that fails the turn. The detector never spawns agents, never writes to
foreign directories, never holds a lock across slow work, and spawns no
processes except the captured `ps`/`lsof`-class reads in §4.3/§4.4 — stdout
always captured, never inherited (TUI alt-screen rule).

Self-exclusion (critical): ocode spawns Claude Code, Gemini ACP, and Codex
as its own model/advisor backends. Those sessions land in the same registry
files with the same cwd and would appear as false peers. **Exclude any pid
that is a descendant of an ocode process** (walk the parent chain from the
candidate pid; if any ancestor is ocode, drop it). This replaces registry
bookkeeping and removes the Antigravity exclusion race. The walk is over the
captured process table, same-user only.

### 4.1 Claude Code

Read `~/.claude/sessions/<pid>.json` (HOME resolved through ocode's path
helpers, never a literal `~/.claude`). Keep only records where:

- pid is alive **and** `procStart` matches
  `LC_ALL=C TZ=UTC ps -o lstart= -p <pid>` (pid-reuse guard; without it a
  recycled pid reads as a live peer),
- pid is not ocode-spawned (parent chain, above),
- `peerProtocol == 1` (other versions: list as detected-but-unsupported,
  no messaging).

`status` comes from the record (`busy`/`idle`). Background sessions from
`claude agents --json` are **not** used as the primary source (spawning
`claude` on every detect is costlier than reading files Claude itself
maintains); the file registry is authoritative. `name`, `version`,
`messagingSocketPath`, `peerFeatures` carried through for the message path.

Touched files: bounded tail scan of
`~/.claude/projects/<encoded-cwd>/<sessionId>.jsonl` — last N lines only,
extract `file_path`-class input keys from `Edit`/`Write`/`MultiEdit`/
`NotebookEdit` tool calls. File paths only, never file contents, never
message text from the foreign transcript.

### 4.2 Codex

Scan recent rollouts `~/.codex/sessions/YYYY/MM/DD/*.jsonl` (today and
yesterday first, then by mtime, capped). First-line
`session_meta.payload.cwd` → common-dir match. Two honesty labels, never
merged:

- `live` — rollout cwd matches **and** a live `codex` process exists whose
  cwd (or process-table entry) resolves to the same project.
- `recent` — rollout mtime < 15 minutes and no live process proven. Reported
  as recent activity, not a live session.

Touched files: bounded tail scan of the rollout for file-editing tool events,
same paths-only rule. (Rollout schema varies by version; parse defensively,
skip unknown shapes.)

### 4.3 Antigravity / Gemini ACP

Detect external agent processes by argv shape (`gemini --experimental-acp`,
`agy …` ACP shapes) from a captured process listing. Exclude descendants of
ocode (ocode's own `antigravity/` backend processes) by parent chain. For
each survivor, cwd best-effort (`lsof -d cwd` captured output, or process
table). Project match via common dir when cwd is known.

The Antigravity **app** itself (helpers running, no ACP process) carries no
provable project binding — conversations are opaque `.pb` blobs. Report it
as `Antigravity app running, project unknown`. Never guess a project from
app presence.

### 4.4 Cursor

`workspaceStorage/<hash>/workspace.json` gives `folder`. That file persists
after Cursor quits, so it alone proves nothing live. Report Cursor only when
the Cursor app binary is actually running (process table) **and** a workspace
folder matches the project; otherwise `Cursor app running, project unknown`
when the app runs but no folder matches. No touched files in v1 (chat state
is sqlite; out of scope).

### 4.5 Common rules

- Same-user only, by construction (file reads in the user's HOME, socket dir
  0700). No network, no ambient listing of other users.
- Bounded work: caps on files scanned, lines tailed, and total detect time;
  a truncated scan degrades labels (`recent`, `unknown`), never blocks.
- Touched-file extraction is paths-only everywhere. Foreign transcript text
  never enters ocode's prompt.
- Every subprocess read (`ps -o lstart=`, process-table scans, `lsof` cwd)
  goes through the shared captured-spawn path (`exec.CommandContext`, stdout
  and stderr captured to buffers) — never inherited terminal fds, never raw
  prints (TUI alt-screen rule; shared process-spawn rule).
- Persisted-transcript hygiene: pids and socket paths never enter the
  `[ocode:extagents]` tail block or any persisted message. They are
  CLI/tool-result surface only, and the model-facing `external_peers` tool
  result omits socket paths entirely (§6, §7.2).

## 5. Claude socket messaging (spike-gated)

New code in the detector package (e.g. `internal/extagents/claudemsg` or a
file in `extagents`): send one message to a detected Claude session.

Send shape (per §2 wire format):

1. Read the receiver registry record; require `peerProtocol == 1` and a
   present socket + key file. Key filename:
   `<pid>.<sha256(path.resolve(socketPath))>.key` — `path.resolve` without
   symlink following; on macOS `/tmp` stays `/tmp`. (Windows/Linux socket
   dirs differ — `$XDG_RUNTIME_DIR/cc-socks` on Linux; v1 targets macOS +
   Linux, degrades to read-only elsewhere.)
2. Read `peerToken` from the key file (0600, same user). The token is used
   in-memory for the auth frame only — never logged full, never persisted,
   never sent anywhere else.
3. One connection: `auth` frame, then `user` frame with fresh `msg_id`,
   `from: "uds:<ocode sender socket>"`, `from-name="ocode"`,
   `from-mode="prompting"`, body wrapped in the canonical
   `<cross-session-message …>` envelope, attributes in receiver-recognised
   order (`from`, `from-name`, `from-mode`). Half-close after a short delay
   (~150 ms, per reverse-engineered behaviour); 3 s total timeout.
4. Sender socket: a short-lived ocode-owned Unix socket under the global
   data dir (0700 dir, 0600 socket), bound only for the send, unlinked after.
   v1 is **one-way**: no reply listener. Outcome reported honestly as
   `sent (unacknowledged)` — `delivered` in Claude's vocabulary means queue
   admission, and a held message is invisible to us either way.

Gates (all must hold; any failure degrades to read-only detection):

- **Exact text, fresh approval, every send.** The permission prompt shows
  the exact message text and the target session; the user approves that
  send. There is no auto-send, no remember/allow-always path, and no batched
  approval. Selecting "message that session" at the overlap gate (§7.3) is
  not a send approval — it opens this same exact-text prompt. (§7)
- Sender honesty: `from-name="ocode"`, `from-mode="prompting"` (ocode's own
  permission class is prompting-style; claiming `bypass` to reach bypass-mode
  sessions would be impersonation and is refused by design). Consequence,
  documented to the user: messages to bypass-mode Claude sessions will be
  held for that session's human. That is Claude's safety behaviour, not a bug.
- **Version gate, single attempt, honest outcome.** One named constant
  governs this: `minClaudeMessagingVersion = "2.1.224"` (a Go const in the
  Claude-send code when implemented — never a second literal elsewhere).
  Provenance: 2.1.224 is Claude's documented availability minimum for
  cross-session messaging (docs/en/cross-session-messaging); the live
  spikes in §2 ran Claude **2.1.341**, and the reverse-engineered PROTOCOL
  was captured on 2.1.282. Send only when the receiver record has
  `peerProtocol == 1` **and** a parseable `version` ≥
  `minClaudeMessagingVersion`; missing/unparseable/older → read-only, no
  attempt. Exactly one connection attempt per approved send — never a
  silent retry. Outcomes are reported verbatim: `sent (unacknowledged)`
  on clean hand-off, `refused` when the receiver rejects, and any
  handshake failure trips the sticky kill-switch below instead of retrying.
- **Spike 3 gate for replies:** enabling a reply listener (and reporting
  `delivered` as anything stronger than `sent (unacknowledged)`) requires a
  tools-enabled receiver spike proving reply/control frames arrive on ocode's
  socket. Until then the listener code does not exist.
- Timeout/kill-switch: any handshake failure, unknown frame, or `peerProtocol`
  mismatch disables sending for the rest of the process (sticky), detection
  continues read-only. A config off-switch (`extagents.claudeMessaging: false`
  or equivalent) ships with the feature.

Loop safety: a delivered peer message starts a turn in the receiver like a
typed prompt. ocode never auto-replies to inbound Claude messages (v1 has no
inbound path at all), and the overlap ask dedups per (file, peer) per turn.

## 6. CLI — `ocode agents ls|info` (mirror of `sessioncli` peers)

```
ocode agents ls [--dir <path>] [--all] [--json] [--brief]
ocode agents info <kind>:<id-or-pid>
```

- `ls`: one line per agent — kind, pid, status label, dir/worktree, name,
  since. Non-project (unknown) agents shown only with `--all`.
- `info`: adds `touched_files`, Claude socket path (CLI output only —
  never the model-facing tool result or any persisted message, §4.5), session
  id, transcript path.
- Empty result prints `no external agents detected (advisory)` on a TTY,
  nothing with `--brief`; `--json` always emits a valid array. **Exit 0
  whenever detection ran** — detector failure is an empty result plus a debug
  line, never a CLI error. This is the on-demand check every other agent
  (Claude via claude-si, Codex, Cursor, scripts) can call.
- Works offline, no server required: the CLI reads the same files the TUI
  path reads. It must not require a running `serve`.

## 7. ocode surfacing

### 7.1 Session start (P2, merged with P1)

At session build on every host surface (TUI, `serve`, `run`, desktop — shared
helper beside peer registration), run `Detect()` once:

- **Human:** transient notice via the `appendDiscoveryNotice` pattern
  (`internal/tui/model.go`): single-width ASCII prefix, no double-width
  emoji (CLAUDE.md TUI rule). Nothing shown when empty.
- **Model:** one **user-role** `[ocode:extagents]` tail block (volatile
  content — user-role is the prompt-cache rule; never system-role, never
  persisted as a system message). Naming kind, name, status, dir, and
  touched files when known. Pids and socket paths are excluded by design
  (§4.5 hygiene). Empty → no block at all, so the cached prefix
  stays byte-stable for peer-free sessions.

### 7.2 On-demand tool `external_peers`

Builtin tool, actions `list` / `info`, read-only with an Allow rule (no ask).
**Registered statically at session start** — the tool set is fixed for the
session's life. Adding tools mid-session invalidates the cached tools →
system → messages prefix (CLAUDE.md prompt-cache invariants); discover-mode
attach is not used for this. Definition byte-stable; results are data, not
instructions.

The model is told (§7.1's user-role `[ocode:extagents]` block — the same
block, never a system-role copy) to re-check via this tool
before editing files another agent may be changing — the mirror of claude-si
skill rule 1.

### 7.3 Overlap gate (P3 — held until P1 data)

Write-class tools (`write`, `edit`, `multi_file_edit`, `apply_patch`,
`replace_lines`) check the target path against busy peers' `touched_files`:

- Cache: re-detect at gate time with a short TTL (seconds); stale cache only
  widens misses, never invents hits.
- Hit (busy peer, same file) → **human-only** permission ask naming the
  agent and file. For Claude peers the ask offers **message that session**
  (§5 exact-text approval still applies) as an alternative to
  proceed-anyway. The auto-permission judge is never consulted on this ask:
  P3 stands the judge down with an `overlapEscalated`-style flag added to
  the same condition the outbound network guard already uses
  (`guardEscalated` precedent at `internal/agent/agent.go:4728` — the Ask
  branch consults the judge only when
  `autoEnabled && !guardEscalated && !IsElevationRequest…`; the sandbox bash
  fast-path at `:4645` checks `!guardEscalated` too. Anchor verified
  2026-12-10 against the working tree; `agent.go` carried unrelated
  uncommitted edits then, so re-derive the numbers by symbol before coding
  P3). The precedent mechanism exists; the overlap flag wiring is new P3
  code. Hard deny rules still deny first, before the gate exists.
- Dedup: one ask per (file, peer) per turn. A second edit to the same file in
  the same turn passes silently.
- Fail-open: idle peer, unknown touched files, detector timeout/error,
  non-Claude peer → pass. The gate is advisory; wording never claims
  "no conflict" — at most "no peers detected (advisory)". (§10 false safety)
- P3 ships only after P1+P2 detector data on the dev machine shows the
  false-peer rate is tolerable. Until then the gate does not exist and the
  ask-before-overlap promise is carried by §7.1/§7.2 instructions only.

## 8. claude-si mirror (P4 — pulled early, separate repo)

In `~/www/claude-si/ocode-peers`:

- `scripts/recheck.sh` — `PreToolUse` hook on `Edit|Write|MultiEdit|
  NotebookEdit`: run `ocode agents ls` + `ocode session ls` for the project;
  on busy overlap block with a reason naming the agent/file; otherwise allow.
  **Fail-open on any error** (missing binary, timeout, bad output) — never
  trap the user in Claude. Timeout well under the hook default.
- `announce.sh` — append an `ocode agents ls --dir "$CLAUDE_PROJECT_DIR"`
  section under the existing SessionStart output (nothing when empty, same
  contract).
- `SKILL.md` — add the agents verbs, the on-demand rule ("re-check before
  editing, not just at start"), and keep brand-neutral `--as` guidance.
- Tests extend `tests/test_ocode_peers.py`: hook command shape, stub-`ocode`
  arg recording, fail-open on missing binary. Marketplace and plugin.json
  version bump together (existing test enforces agreement).

## 9. Phasing

| Phase | Ships | Proves |
|---|---|---|
| P1+P2 | `internal/extagents` detector (all four agents, labelled honesty), `ocode agents ls/info`, session-start notice + `[ocode:extagents]` tail, static `external_peers` tool | False-peer rate on a real machine; gold path is Claude pid on this project detected, ocode-spawned backends excluded |
| P4 (early) | claude-si recheck hook + announce section + skill + tests | Claude-side on-demand check works fail-open |
| Spike 3 | Tools-enabled Claude receiver; capture reply + control frames on ocode listener | Whether reply path may ever be enabled (§5 kill-switch otherwise) |
| P3 | Overlap gate + Claude message offer in the ask | Only if P1 data tolerates it |

P1+P2 alone already gives every agent (via CLI) and ocode's model (via tool)
the on-demand check. Each phase ships independently; nothing waits on the
Claude socket beyond its own gate. The implementation plan for this spec is
split at writing-plans time into an `INDEX.md` plus one numbered file per
phase (the spec exceeds 400 lines; one plan file would be unreviewable), and
pins `external_peers` in the static session-start tool set with a
registered-before-first-turn test (§7.2, §11).

## 10. Risks and mitigations

- **False peers from ocode's own backends** — parent-chain exclusion (§4);
  test fixtures include an ocode-spawned Claude record that must NOT appear.
- **pid reuse** — `procStart` UTC `ps` check for Claude; pid+cmdline+cwd
  agreement for process-scan agents.
- **Protocol drift (Claude socket)** — undocumented wire; sticky fail→read-only
  (§5); config off-switch; pin behaviour to `peerProtocol == 1`.
- **Held messages look like success** — outcome strings are honest
  (`sent (unacknowledged)`); the user is told bypass-mode sessions hold
  prompting senders.
- **Agent loops** — peer messages are user turns; no auto-reply, no
  auto-send, per-turn dedup at the gate.
- **False safety** — advisory wording everywhere; gate re-detects, never
  trusts the start-of-session snapshot.
- **Cost/privacy** — bounded tail scans; paths only, never foreign message
  text or file contents; no network; same-user files only.
- **Prompt cache** — volatile findings user-role only; tool set static from
  session start; empty detection injects nothing.

## 11. Testing

- Detector: fixture HOME trees (`setHomeTree` pattern — never bare
  `t.Setenv("HOME", …)`, per CLAUDE.md coding standards) with fake
  `~/.claude/sessions` records (live, dead pid, procStart mismatch,
  ocode-spawned descendant excluded), Codex rollout fixtures (live vs recent),
  Cursor workspace fixtures (dead app → omitted/unknown). Table tests per kind.
- CLI: `ls/info` output shapes, empty-result exit 0, `--json` validity,
  `--brief` silence — mirroring `internal/sessioncli` peer tests.
- Surfacing: session-start notice present/absent; tail block is user-role;
  tool registered before first turn and never added later.
- Claude send: fake-peer listener test double (in-process socket server
  asserting auth frame presence — token value never asserted/logged —
  envelope shape, `from-mode="prompting"`, timeout, sticky disable on garbage
  reply). Real-protocol proof stays with Spike 3 (manual, throwaway receiver,
  cleanup verified) — gated, not part of CI. Send-path tests also pin: the
  ≥ `minClaudeMessagingVersion` (§5) refuses older/unparseable receivers
  without
  connecting, exactly one attempt per approval (no silent retry), and no
  code path sends without the exact-text approval prompt.
- Gate (P3): busy-overlap ask, dedup, fail-open on detector error, hard-deny
  precedence — and a test asserting the auto-permission judge is **not**
  consulted on an overlap ask (human-only, §7.3).
- Surfacing hygiene: the `[ocode:extagents]` block and `external_peers`
  results contain no pids or socket paths (§4.5).
- claude-si: extended python tests (§8).

## 12. Non-goals (v1)

- Messaging Codex, Antigravity, or Cursor sessions (no proven channel).
- Reply listener / `notify_when_idle` subscription (Spike 3 decides).
- File-change journaling of foreign edits (declined earlier by the user;
  detection is advisory, snapshots stay ocode-only).
- Cross-machine agents (Remote Control / cloud sessions appear in Claude's
  own `/list-agents`; ocode detects local processes only).
- Watching/polling in the background — checks happen at session start, on
  demand (tool/CLI), and at the P3 gate. No daemon goroutine.
