# 01 — `internal/peerctl`

New package. No dependency on `tui` or `server`.

## Files

- `gitcommon.go`: `CommonDir(dir)` walks up to `.git`. A `.git` file means a
  linked worktree or submodule: follow `gitdir:`, then `commondir` if present.
  Returns the cleaned absolute path. Error when no repo is found.
- `protocol.go`: one JSON request line, one JSON response line per connection.
  - Request: `{op, session_id, from, content, timeout_sec}`.
  - Ops: `list`, `info`, `ask`, `queue`, `stop`, `pause`, `resume`, `wait`.
  - `SessionInfo`: `id, title, cwd, git_common_dir, kind (tui|serve|desktop),
    pid, turn_active, paused, pending_ask, todo, goal, last_message,
    touched_files`.
- `server.go`: `Serve(host Host) (stop func(), err error)` creates the socket,
  accepts with a per-connection deadline, dispatches to `Host`.
- `client.go`: `Discover(ctx)` lists sockets, dials each with a short timeout,
  calls `list`, removes sockets that refuse. `Call(socket, req)`.
- `Host` interface: `Sessions()`, `Info(id)`, `Ask(ctx, id, from, q)`,
  `Queue(id, from, text)`, `Stop(id)`, `Pause(id)`, `Resume(id)`.
  `wait` is implemented in the server by polling `Info` (no host method).
- `ExternalMessage(from, text)` builds `[external-agent:<from>]\n<text>`.
  `from` is validated: `[A-Za-z0-9._-]{1,40}`.

## Tests

- Common dir: plain repo, linked worktree, submodule, nested subdir, no repo.
- Round trip through a fake `Host` for every op.
- Stale socket file is pruned by `Discover`.
- Socket and dir permissions.
- `list` sorted by `id`.
