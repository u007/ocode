# 05 — CLI

Extend `internal/sessioncli`. Existing HTTP verbs (`status`, `send`, `queue`)
stay as they are.

New verbs talk to the peer sockets:

| Verb | Effect |
|------|--------|
| `ls [--all] [--json]` | live sessions; default filter = cwd's git common dir |
| `info <id>` | `SessionInfo` |
| `ask <id> <question...>` | waits for the answer (default 180 s) |
| `tell --yes <id> <text...>` | queue as external agent |
| `stop --yes <id>` | cancel the current turn |
| `pause --yes <id>` / `resume --yes <id>` | |
| `wait <id> [--timeout]` | block until the turn ends |

- `--as <name>` sets `from` (default `external`).
- `<id>` accepts a unique prefix.
- `queue` is taken by the HTTP verb, so the socket verb is `tell`.
- Output sorted by session id.
