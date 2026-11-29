# PLAN: Peer control — drive a live ocode session from another agent

Let an agent in another process (Claude Code, or a second ocode) find the ocode
sessions live on the same project, read their state, ask them a side question,
queue a message as an external agent, and stop, pause or resume them.

## Decisions

- **Transport:** one Unix socket per ocode process at
  `<GlobalDataDir>/peers/<pid>.sock`, directory 0700, socket 0600. Trust is
  same uid; no token. The socket answering is the liveness proof, so no lock
  or heartbeat file is needed: a dead socket is pruned by the reader. Go supports
  AF_UNIX on Windows 10 1803+, which every supported target meets.
- **Why not HTTP:** default `serve` has no auth on 0.0.0.0, desktop's token is
  debug-only, a plain TUI has no server.
- **Same project = same git common dir**, so a main checkout and all its linked
  worktrees match. Resolved by reading `.git` / `gitdir` / `commondir` files,
  not by spawning git.
- **Attribution:** a queued external message is a user turn whose first line is
  `[external-agent:<name>]`. It is not `[ocode:`, so hooks and auto-continue
  treat it as human input.
- **External agents never answer permission or question asks.** They only see
  that one is pending.
- **Pause takes effect after the current turn.** While paused, queued messages
  persist but no new turn starts (queue drain, auto-continue, goal resume).
- **Ask** is synchronous over the socket, uses its own slot (never cancels the
  human's `/btw`), and builds the child from the live transcript.

## Parts

| Part | Title | Depends on |
|------|-------|-----------|
| `01-peerctl.md` | socket protocol, server, client, git common dir | none |
| `02-server-host.md` | serve/desktop adapter | 01 |
| `03-tui-host.md` | TUI adapter, routed through `Update` | 01 |
| `04-pause.md` | pause/resume gates, visible state | 02, 03 |
| `05-cli.md` | `ocode session ls/info/ask/queue/stop/pause/resume/wait` | 01 |
| `06-claude-si-plugin.md` | `ocode-peers` plugin in claude-si | 05 |

## Out of scope

- Remote (SSH) peers. Local machine only.
- Claude Code sessions as peers (they expose no control plane).
- Answering asks, compaction, model switch.
