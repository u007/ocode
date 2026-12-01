# 04 — pause / resume

## Server

- `paused` flag on the session-manager entry (`SetPaused`, `IsPaused`).
- Gates, each returns without starting a turn while paused:
  - top of the `executeTurnJob` pending loop
  - the auto-continue / goal `continue` in `runTurn`
  - the dispatch decision in `runQueueDrainer`
- Resume clears the flag and calls `scheduleQueueDrain`.
- `/state` and `/status` carry `paused`; the web UI shows a "Paused by
  <from>" banner with a Resume button.

## TUI

- `m.peerPaused` (and `m.peerPausedBy`).
- Gates: `drainQueuedItems`, `fireAutoContinue`, goal-judge re-arm, and the
  idle branch of the external-queue helper.
- Status row shows `paused by <from>`. Any message the human types resumes.
- Resume calls `drainQueuedItems`.

## Tests

- Paused server session: queue persists, no turn starts; resume runs it.
- Paused TUI: auto-continue does not fire; resume drains the queue.
