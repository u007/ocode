---
type: Concept
title: Project sidebar open terminal and browser tab counts
description: 'ProjectBadges renders per-project open terminal (SquareTerminal) and browser (AppWindow) tab counts as muted chips after the git changed-files chip, never in the attention Bell total; counts come from module-level stores polling GET /api/terminal-tabs and GET /api/browser-tabs keyed by projectTerminalsKey(path, host).'
resource: web/src/components/Layout/ProjectSidebar.tsx
tags: [web, frontend, sidebar, badges, tabs]
timestamp: 2026-12-23T04:12:32Z
status: active
---
# Project sidebar open terminal and browser tab counts

`ProjectBadges` in `web/src/components/Layout/ProjectSidebar.tsx` renders per-project open terminal and browser tab counts as two muted chips, after the git changed-files chip and never part of the attention Bell total.

## What it shows

Each project row's badge cluster (`ProjectBadges`, ~line 354) can contain:

- **Terminal tabs** — lucide `SquareTerminal`, title `N terminal tab(s) open`, shown only when `N > 0`.
- **Browser tabs** — lucide `AppWindow`, title `N browser tab(s) open`, shown only when `N > 0`.

Both chips sit below the `SessionDot` and alongside the session, streaming, stalled, pending-permission and terminal-beep badges. The git changed-files chip comes first; the terminal and browser chips follow it.

The two counts are **informational, not attention signals**: an open tab is not something the user needs to act on. They are deliberately excluded from `attentionTotal` (stalled + pending permission/question + terminal beep only, ~line 381), so they never light the sidebar Bell and never add to its `pendingCount` badge.

## Data source: `web/src/lib/projectTabCounts.ts`

Neither count can come from the live React stores:

- `terminalStore.byProject` only holds projects this window opened — `adoptServerList` returns early when `!cur?.live`, so projects opened in other windows are absent.
- The browser strip is only synced with the server for the project on screen (`useBrowserPersistence` in `UnifiedTabBar`).

Both server lists are keyed by `projectTerminalsKey(path, host)` = `host::path` for a remote project or the bare path locally, which is the key the sidebar reads. So the counts come from one server call each, shared across every mounted row:

- `useProjectTerminalTabCounts()` — `GET /api/terminal-tabs`, event `terminal_tabs_changed`
- `useProjectBrowserTabCounts()` — `GET /api/browser-tabs` (returns **every** project in one call), event `browser_tabs_changed`

One factory (`createProjectTabCounts`) builds both module-level stores. Each store:

- reads through `useSyncExternalStore`,
- fetches on first subscription,
- refetches on the unscoped `*_tabs_changed` bus event and on bus reconnect while a row is mounted,
- drops its bus subscriptions when the last row unmounts,
- keeps the last snapshot on a failed read (logged) — a blip never flashes every badge to zero, and a project the server has never stored is simply absent, reading as 0.

## Collapsed rail

The collapsed rail (`data-testid="sidebar-collapsed-rail"`) has no badge row. The terminal and browser counts ride along in its single tooltip line instead (`tooltipDetails`, ~line 1403), so they are still visible there.

## Tests

- `web/src/lib/projectTabCounts.test.ts` — 6 cases covering the shared snapshot, event/reconnect refetch, last-subscription unmount, and failed-read keeps-snapshot behavior.
- `web/src/components/Layout/ProjectSidebar.test.tsx` — 4 new cases: counts shown, singular/hidden zero, remote `host::path` keying, collapsed-rail tooltip.

`bun check .` is clean.

## Known behaviour

The terminal chip counts **entries in the shared terminal list** (`GET /api/terminal-tabs`), not live shells. A terminal whose shell exited on its own may still count as open until its entry is removed — only killing a terminal removes its entry (`terminal_kill` now removes the shared tab entry; see TODO.md). It is an entry count, not a liveness probe.
