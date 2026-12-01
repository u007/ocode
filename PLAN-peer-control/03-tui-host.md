# 03 — TUI adapter

`internal/tui/peer_host.go`. `tui.Run` starts the socket after
`tea.NewProgram`. Every op is a `peerRequestMsg{req, reply chan}` sent with
`p.Send`; `Update` owns the state and answers. The adapter waits on the reply
with a timeout, so a wedged `Update` cannot hang a client.

- `Sessions` / `Info`: the one current session. `turn_active` = `m.streaming`.
- `Queue`: same branch as `delayedChatInputMsg`, extracted into one helper:
  streaming or shell → append to `queuedItems` and inject; compacting → compact
  queue; idle → start the turn. Never call `askAgent` directly.
- `Stop`: the Esc cancel path (`handleEscKey`'s stream part), extracted.
- `Ask`: snapshot with `buildAgentMessagesSnapshot`, tier-1 redaction, then
  `AskLoopAsync` with `btwTools()`. Answer goes back on the reply channel, not
  the btw dialog.
- Show one transcript notice per external op (`[peer] <from> queued a
  message`), so the human sees who drove the session.

## Tests

- External queue while streaming: queued, not a second concurrent turn.
- External queue while idle: starts exactly one turn.
- Stop while streaming: stream done with `context.Canceled`.
