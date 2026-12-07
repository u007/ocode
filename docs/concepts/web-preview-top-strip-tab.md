---
type: Concept
title: Session preview is a top-strip tab, not a chat sub-tab
description: 'Rule: the web preview is its own pill in the top tab strip right after its session''s chat pill; previewOpen is the pill, activeSubTab "preview" is the focused surface, and in-memory previewOpen must survive every server-data rebuild of Tab objects.'
resource: web/src/components/Layout/UnifiedTabBar.tsx
tags:
  - web-ui
  - tabs
  - preview
  - session-scoping
timestamp: 2026-12-04T03:14:13Z
status: active
---

# Session preview is a top-strip tab

The web preview (`PreviewTabPage`) used to be a sub-tab inside a chat session, next to Chat, Agents, Changes and the rest. It is now its own pill in the top tab strip, placed directly after its session's chat pill. The session sub-tab strip no longer has a Preview button.

## State model

- `Tab.previewOpen?: boolean` in `web/src/stores/projectStore.tsx` means the preview pill exists for that session.
- `SessionSubTabId` still contains `"preview"`, but it now means "this session's top-strip preview tab is the focused surface". The sub-tab strip renders nothing while the active tab's `activeSubTab` is `"preview"`.
- `SET_TAB_SUB_TAB` with `"preview"` sets `previewOpen` as well as the sub-tab, so focusing preview always shows its pill.
- `CLOSE_TAB_PREVIEW` clears `previewOpen` and, if preview was focused, returns `activeSubTab` to `"chat"`.
- `previewOpen` is in memory only. `tabs.json` persists just `sub_tab`, so after a reload the pill comes back only if the saved `sub_tab` was `"preview"` (`fromServerTabs`). Preview contents are not restored.

## Opening and closing

- Chat file links and the mobile `preview_open` dispatch send `SET_TAB_SUB_TAB` with `"preview"`. Desktop AI `preview_open` still opens the side pane instead (see `web/src/lib/sidePaneVisibility.ts`).
- The "New preview tab" button in `UnifiedTabBar` opens the preview for the active session.
- Clicking a chat pill sets that session's `activeSubTab` back to `"chat"`.
- The preview pill's close button closes it without a confirmation dialog.
- Cmd/Ctrl+W with a focused preview closes the preview only; the chat session stays open (`onCloseSession` in `web/src/App.tsx`).
- Cmd/Ctrl+S saves the focused preview's Monaco text buffer directly (capture-phase, focus-gated in `TextViewer`); see [web-keyboard-shortcuts.md](web-keyboard-shortcuts.md).
- `PreviewTabPage` mounts per chat tab only while `previewOpen` is true. Closing the pill unmounts it, so a reopened preview starts empty.

## Strip rules

- The preview pill is not a `UnifiedTabKey` and is not in the persisted tab order (`ocode.ui.tabOrder.v1`).
- It is not draggable (`sortDisabled`) and always follows its chat pill. Both are rendered in one keyed Fragment.
- The chat pill is `aria-selected` only when the sub-tab is not `"preview"`; the preview pill is selected only when it is.
- The mobile dropdown has a `preview` entry kind with no rename.

## Invariant: `previewOpen` survives server rebuilds

Two paths replace local tab objects with server-derived literals: `mergeExternalTabs` (the `tabs_changed` refetch) and `RESTORE_TABS`. Both call `carryPreviewOpen`, which copies the in-memory `previewOpen` flag from the local tabs onto the server copies. Any new code path that rebuilds `Tab` objects from server data must carry the flag too, or the open preview pill silently disappears.

## Gates that still key on the chat sub-tab

These check `activeSubTab === "chat"`, so they are off while preview is focused:

- The desktop side pane (`web/src/lib/sidePaneVisibility.ts`).
- The cowork sidebar.
- Session-owned ask dialogs (see `docs/concepts/session-bound-dialog-scoping.md`).

Do not treat the preview pill as a second chat sub-tab when adding a new gate.

## Verification

Checked on 2026-12-03: web typecheck clean, vitest 836 passing, and the strip checked in headless Chrome.
