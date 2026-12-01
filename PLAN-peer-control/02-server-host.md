# 02 — serve/desktop adapter

`internal/server/peer_host.go` implements `peerctl.Host` on `*Handler`.
Started from `Server.Serve` next to `registerServeInstance`, stopped with it.

- `Sessions`: resident agent sessions only (a disk-only session is not live).
  Each reports its `ProjectRoot` and its git common dir.
- `Info`: the `comm-status` data plus `pending_asks`, `paused` and
  `Agent.ChangedFiles()`.
- `Queue`: `enqueueQueuedMessage(id, peerctl.ExternalMessage(from, text))`.
- `Stop`: the `/cancel` path, shared with `HandleCancelSession` (extract one
  function; no copy).
- `Ask`: `AskLoopAsync` on the resident agent with the `btwMessages` snapshot
  and `BtwExcludedTools`. It is not registered in the btw run map, so a human's
  `/btw` is untouched. It waits for `onResult` or ctx.
- Bridged TUI session (`/rc`): skipped here. The TUI's own socket serves it.

## Tests

- Queue lands as a persisted user row with the marker; drainer runs it.
- Stop cancels a running turn.
- Ask returns the child answer and does not cancel an in-flight `/btw`.
