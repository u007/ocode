---
type: Concept
title: Web UI Global Keyboard Shortcuts
description: 'Canonical reference for the ocode web/desktop keyboard shortcuts: app-level bindings in useKeyboard, the local chat find bar, the per-surface preview find and Cmd/Ctrl+S save exceptions (PDF/Markdown/Word/HTML/text), the Git commit-box chords, and the browser/desktop caveats.'
resource: "web/src/hooks/useKeyboard.ts; web/src/App.tsx:1135-1220; web/src/components/Preview/findDom.ts; web/src/components/Preview/useTextFileSave.tsx (capture-phase Cmd/Ctrl+S save, used by TextViewer and the Markdown edit mode); web/src/components/Git/GitPanel.tsx (commit textarea onKeyDown, commit, commitAndPush, canCommit)"
tags:
  - web
  - keyboard
  - shortcuts
  - ui
  - reference
  - find
  - preview
  - git
timestamp: 2026-12-09T05:17:09Z
---
# Web UI Global Keyboard Shortcuts

Canonical reference for the ocode web/desktop keyboard bindings. The source of truth is the code (the `useKeyboard.ts` and `App.tsx` anchors re-derived 2026-12-09, the rest as of 2026-12-04); this doc records the contract and the caveats.

## Where they live

- **Dispatch:** `web/src/hooks/useKeyboard.ts` — a single `window` `keydown` listener created by `useKeyboard` (`useKeyboard.ts:35`) with one `useEffect` and an empty dep array; handlers are read through a ref so re-renders never rebind. This is the only place **app-level/global** shortcuts may be registered (the surface-local find listeners are the single documented exception, below).
- **Wiring/semantics:** `web/src/App.tsx:1135-1220` — an `openNewChat` helper (`:1135-1139`) plus the top-level `useKeyboard({...})` call (`:1141-1220`), which supplies `onNewSession`, `onNewTerminal`, `onCommandPalette`, `onFilePicker`, `onSave`, `onEscape`, `onCloseSession`, `onCloseBrowserTab`, `onToggleCoworkSidebar`, and `focusedKind` / `activeBrowserId`.
- **Component-local (not global):** chat find (`⌘/Ctrl+F`) lives inside `web/src/components/Chat/ChatPanel.tsx:1306-1320`, guarded to the visible chat tab (`offsetParent === null` → ignore). The `/search`, `/find` commands open the same bar via the `ocode:open-chat-search` window `CustomEvent` (`ChatPanel.tsx:1334`).
- **Commit-box-local (not global):** the Git commit textarea in `web/src/components/Git/GitPanel.tsx` owns `⌘/Ctrl+Enter` and `⌘/Ctrl+Shift+Enter` in its React `onKeyDown`; there is no window listener, API, desktop-native, or terminal binding.
- **Surface-local (not global):** in-document find in the PDF / Markdown / Word / HTML previews is owned by each viewer (`FindBar` + a window keydown gated to that surface). See the exception caveat and [preview-find.md](preview-find.md).
- **Preview save-local (not global):** `web/src/components/Preview/TextViewer.tsx` binds `⌘/Ctrl+S` for its own Monaco buffer through the shared hook `web/src/components/Preview/useTextFileSave.tsx`, in the capture phase, gated on that editor having text focus. The Markdown edit mode (`MarkdownSourceEditor` in `web/src/components/Preview/MarkdownViewer.tsx`) uses the same hook. See the save caveat below.

## Bindings

| Shortcut | Action |
|---|---|
| `⌘K` / `Ctrl+K` | Open CommandPalette (`onCommandPalette`) |
| `⌘P` / `Ctrl+P` | Open FilePicker (`onFilePicker`) |
| `⌘S` / `Ctrl+S` | Save the visible editor tab (`onSave`) — also exposed as a **header Save button** (`<Save />`, `aria-label="Save file"`, `FileEditor.tsx:1034-1050`) for touch devices that have no keyboard; both paths invoke the same `saveEditorTab` call (`App.tsx:1176-1180` keyboard path and `App.tsx:2164-2166` header button) |
| `⌘S` / `Ctrl+S` (preview) | Save the focused text preview's or Markdown edit mode's Monaco buffer directly (`PUT /api/files/content` via `api.saveFileContent`); no-op when clean. Markdown read mode does not save. Capture-phase and focus-gated in the shared `useTextFileSave` hook, used by `TextViewer` and the Markdown edit mode (surface-local, not the global hook) — see the caveat |
| `⌘N` / `Ctrl+N` | New chat — reveals the merged **Sessions** view on the chat half, then opens (or reuses the blank) chat tab (`onNewSession` → `openNewChat`). Identical to the tab-bar "new chat" button |
| `⌘T` / `Ctrl+T` | New terminal on the merged **Sessions** view; on any other view the same new-chat reveal (`onNewTerminal`) |
| `⌘W` / `Ctrl+W` | Close the frontmost thing (desktop shell only — see caveats) |
| `Escape` | Close the CommandPalette / FilePicker (`onEscape`) |
| `⌘F` / `Ctrl+F` | In-chat find bar (ChatPanel-local, not the global hook) |
| `⌘Enter` / `Ctrl+Enter` (Git commit box) | Commit staged changes via the existing `commit()` action (textarea-local, not the global hook). Inert unless at least one file is staged |
| `⌘⇧Enter` / `Ctrl+Shift+Enter` (Git commit box) | Commit, then push via the existing `commitAndPush()` action (textarea-local, not the global hook). Inert unless at least one file is staged |
| `⌘F` / `Ctrl+F` (preview) | In-document find in the active PDF/Markdown/Word/HTML preview — the shared `FindBar` (surface-local, not the global hook). Claimed only by the surface the reader is in |
| `F3` / `Shift+F3` | Next / previous match while a preview find bar is open (also walks PDF matches) |
| `Escape` (preview) | Close the preview find bar when it is open |
| `⌘⇧A` / `Ctrl+Shift+A` | Toggle the Pulse assistant window (`onToggleAssistant` → `toggleAssistantWindow`, `components/Pulse/pulseAssistantPrefs.ts`). Closed opens; a minimised window restores; otherwise closes. The same toggle is the top bar's "Toggle assistant" button |
| `⌘J` / `Ctrl+J` | Toggle the Pulse dashboard (`onTogglePulse` → `togglePulse`, `web/src/lib/pulseViewState.ts`): leaving it returns to the previous view. On the Ctrl path an event inside `.terminal-host` is left alone (Ctrl+J is readline "kill line"); Cmd+J is not guarded |
| `⌘B` / `Ctrl+B` | Toggle the chat session's right-hand cowork sidebar (`onToggleCoworkSidebar`). It flips the same `coworkOpen` state as the status-bar "Toggle cowork panel" button (its tooltip reads "Toggle cowork panel (⌘/Ctrl+B)"). The sidebar is mounted only when `shouldRenderCoworkSidebar` holds (sessions view, chat sub-tab, chat focused). The handler matches `e.key` "b" (lowercased) with Cmd or Ctrl and no Alt or Shift, and skips an event another handler already prevented (`useKeyboard.ts:110-116`). On the Ctrl path an event inside `.terminal-host`, `.monaco-editor`, or a text-entry control (`input`, `textarea`, `select`, or a `[contenteditable]` not set to `false`) is left alone (`useKeyboard.ts:118-122`); Cmd+B is never guarded |

`e.preventDefault()` is called on every bound combo so the webview's own handling (e.g. browser find) does not also fire.

## Git commit box (local exception)

The commit-message textarea in `GitPanel` (`web/src/components/Git/GitPanel.tsx`) owns these chords through its React `onKeyDown`; it registers no global listener. A chord is considered only for `Enter` with Meta or Ctrl. Alt and `nativeEvent.isComposing` return without preventing the default behavior. An accepted chord calls `preventDefault()`, then invokes the existing `commitAndPush()` when Shift is held or `commit()` otherwise.

Both actions and both buttons share `canCommit = !busy && !opInProgress && stagedFiles.length > 0 && !!commitMessage.trim()`. A blank message, no staged file (unstaged-only or conflicted changes included), an in-flight mutation (including a repeated chord), or an in-progress Git operation therefore cannot start another commit. With nothing staged the buttons are disabled and their title reads "Stage changes first". The server commit never stages on its own, so the panel does not auto-stage either: see [the gotcha](../gotchas/git-commit-opaque-exit-status.md). The buttons advertise `Control+Enter Meta+Enter` and `Control+Shift+Enter Meta+Shift+Enter` through `aria-keyshortcuts`; their `title` text names the chord, or tells the user to finish or abort the in-progress Git operation first.

## Semantics of ⌘N, ⌘T and ⌘W

**⌘N** (`App.tsx:1154-1159`, helper at `:1135-1139`): `openNewChat()` = `setActiveView("sessions"); setFocusedKind("chat"); openNewSessionTab(isNewSessionTabEmpty(activeTabId))`. It reveals the merged Sessions view on the chat half and opens (or reuses the blank) chat tab, so it works from any view (Files/Settings/…) exactly like the tab bar's "new chat" button (`UnifiedTabBar.tsx:1117-1119`). Before this change ⌘N only touched the tab stores, so pressed from a non-Sessions view the new tab landed behind the current view and the shortcut looked inert; the reveal is the fix. It is the sibling of ⌘T for a new terminal.

**⌘T** (`App.tsx:1160-1173`): when `activeView === "sessions"` it focuses the terminal kind and calls `terminalRefs.current.get(proj)?.openTerminal()` — terminal handles are **project-scoped**, looked up by the active project path. On any other view it calls the same `openNewChat()` helper (it previously called `openNewSessionTab(...)` directly, i.e. added a chat tab without revealing it — now consistent with ⌘N).

**⌘W** (`App.tsx:1181-1215`, `useKeyboard.ts:61-75`): closes whatever is frontmost, mirroring the tab bar's X:
1. Sessions view + terminal focused → `closeActiveTerminal()` (returns early on success), else bail.
2. Files view → `requestCloseTab(visibleActiveEditorTabId)`.
3. Sessions view + chat focused → the full session teardown: `closeSessionBackend` → `closeSessionTab` → `cancelLiveDeltas` → `clearQueue` → `clearInputHistory` → `dispatch({type:"RESET"})`.
4. Browser tab focused (`focusedKind === "browser"` and `activeBrowserId` set) → `onCloseBrowserTab(id)`, which strips identity/page state and calls `browserActions.close(...)` (`useKeyboard.ts:70-71`).

## Semantics of ⌘P (direct path hit)

**⌘P** (`onFilePicker`) opens `FilePicker`. Besides the ranked list, the picker pins an **exact typed path** first, folder or file:

- The typed text is stat'd only when it is a single token (no whitespace; trailing `/` stripped). The `directHit` effect in `FilePicker.tsx` waits 120 ms, then calls `GET /api/files/stat?path=…&project_root=…[&host=…]`. An existing path is listed ahead of the ranking.
- The stat is independent of the `GET /api/files/tree?depth=0` index, so the hit appears while the tree is still loading or truncated.
- `HandleFileStat` (`internal/server/handler_files.go`, route registered in `internal/server/server.go`) applies the same editor containment as `/api/files/access`. A missing or out-of-scope path returns `200 {"exists":false,"is_dir":false}`, not an error.
- An existing path returns `path` too: the repo-relative spelling `/api/files/tree` uses (`./`, doubled and trailing slashes normalised). The picker dedupes against tree rows and opens that path, so a typed `./src/a.go` and the tree's `src/a.go` are one tab. An absolute spelling through a symlink alias has no in-root spelling and returns `exists:false`.
- The hit is held as `{query, scope}` state (`directHitScope` in `FilePicker.tsx`), where scope is the project path plus host. It is drawn only while the typed text and scope still match, so a row for an earlier query or another project/host never renders; typing hides it at once.
- The picker treats a non-OK stat response as no hit and logs it with `console.error`. An aborted request (a superseded keystroke) is not logged.
- Remote projects run one ssh command (`DIR` / `FILE` / `NONE`) after `remoteWorkForFileRead` and `remoteRawContainment`, bounded by `remoteStatTimeout` (5 s, a slot wait included). A transport failure (ssh will not start, the link dies, or the bound expires) returns `502`; any other remote error returns `500`; a bad host or project root returns `400`. A stat cancelled by the client is logged at debug only.
- A folder hit is pinned only when the picker has `onOpenFolder`. Choosing it calls `revealPathInTree` in `App.tsx`, which switches to the Files view and expands the tree to that path. A file hit goes to `onOpenFile`.

Tests: `web/src/components/Files/FilePicker.directHit.test.tsx`. Go: `TestFileStat_*` in `internal/server/handler_file_grants_test.go` (local only; the remote branch is untested).

## Caveats (the load-bearing part)

- **⌘W is desktop-shell only.** `useKeyboard.ts:61` gates it on `isDesktopShell()` (Wails runtime present). In a plain browser the OS/webview consumes ⌘W to close the browser tab and it cannot be intercepted, so binding it would double-close. See the hook's header comment.
- **Ctrl+W inside the embedded terminal is not stolen.** `useKeyboard.ts:61-75` (guard at `:67`): if `!e.metaKey` and the event target is inside `.terminal-host`, the handler returns — Ctrl+W is readline's "delete previous word" while typing in the pty. Cmd+W (`metaKey`) is never sent to the pty, so it still closes the frontmost tab even when the terminal has focus (regression: `web/src/hooks/useKeyboard.test.ts` "closes via Cmd+W even when the embedded terminal has focus").
- **⌘N and ⌘T have no native desktop menu accelerator.** The Wails webview receives the keys and `useKeyboard` handles them; `buildAppMenu` (`cmd/ocode-desktop/main.go:1020`) binds these accelerators: `CmdOrCtrl+,` (Settings, `main.go:1029`), `CmdOrCtrl+Shift+J` (Dashboard, `main.go:1039`), `CmdOrCtrl+q` (Quit, `main.go:1059`) and `CmdOrCtrl+Shift+S` (Share Session, `main.go:1109`, in the Share submenu). The Windows/Linux File menu repeats Settings, Dashboard and Quit. The Edit menu is the Wails role `menu.AddRole(application.EditMenu)` (`main.go:1087`), whose accelerators are the standard ones (⌘Z / ⇧⌘Z, ⌘X, ⌘C, ⌘V, ⌘⇧⌥V, Backspace, ⌘A, plus the Speech submenu) — none is ⌘N or ⌘T. Adding/removing these bindings is hook-only.
- **⌘N / ⌘T are browser-chrome shortcuts in a plain browser tab.** `Ctrl+N` is "new window" and `Ctrl+T` is "new tab", both on Chrome's **non-overridable** list (`Ctrl+T`, `Ctrl+N`, `Ctrl+W`/`F4`, `Ctrl+Shift+T`, `Ctrl+Shift+N`, `Ctrl+Tab`, `F12`/`Ctrl+Shift+I`, `Ctrl+Shift+C`, `Ctrl+U`, `Ctrl+Shift+Del`), so `e.preventDefault()` cannot reliably claim them there. Contrast omnibox-family keys such as `Ctrl+K`, which pages *are* allowed to take (GitHub overrides it) — that is why ⌘K works in a browser while ⌘N/⌘T may not. The desktop shell is unaffected (its webview has no browser chrome), and outside it the reliable entry point is the tab-bar buttons.
- **Save has a touch-path button.** The Files-tab editor header renders a Save button (lucide `Save`, `aria-label="Save file"`, `FileEditor.tsx:1034-1050`) when `onSave` is provided and `dirty` is true — disabled otherwise. On the Files tab this header button is the touch-device save path (no keyboard). `TextViewer` passes no `onSave`, so no header button renders there. Both preview save surfaces render their own `TextSaveBar`, a Save button that is disabled while the buffer is clean or saving, and that shows a Reload from disk button when a save conflicts, so touch devices can save there too. `TextViewer` saves through its own Cmd/Ctrl+S listener (caveat below). `MarkdownViewer` read mode has no save at all. Its edit mode (`MarkdownSourceEditor`, reached only through the Edit-as-text button that appears for files detected as binary) saves through its own Cmd/Ctrl+S listener and the same `TextSaveBar`, not the Files-tab header Save button. Files-tab save failures surface via `reportActionError(…, "Save file")` → `ActionErrorToast`, and a Files-tab 409 conflict also sets the in-editor external-change banner. A preview 409 shows its error in the `TextSaveBar` with a Reload from disk button.
- **⌘K does not reach the palette from the focused terminal.** `TerminalPanel.tsx` lets ⌘W/⌘N/⌘T/⌘P/⌘S/⌘J (`APP_META_SHORTCUT_KEYS`, `TerminalPanel.tsx:139`) and ⌘⇧A (`APP_META_SHIFT_SHORTCUT_KEY`, `:141`) bubble to this hook from the terminal (`:1415-1418`), but deliberately not ⌘K, so the terminal keeps that key. The table's ⌘K row applies outside the terminal. The terminal's list is hand-synced with this file: when a Cmd binding is added here, add it there too (⌘J is in the terminal list because its Pulse toggle works from the terminal).
- **⌘B (cowork sidebar) is deliberately absent from the terminal list.** It is a deliberate exception to the terminal-list hand-sync rule above: `b` is not in `APP_META_SHORTCUT_KEYS` (`TerminalPanel.tsx:139`), so Cmd+B pressed inside the terminal does not reach this hook. That is correct, because the cowork sidebar is not mounted while a terminal is focused and there is nothing to toggle there.
- **Why ⌘B / Ctrl+B.** It is one-handed, it follows the VS Code "toggle sidebar" convention, no other binding in the table uses B, and the chat composer is plain text, so ⌘B does not clash with a bold-text shortcut. Ctrl+B stays guarded inside the terminal, Monaco and text-entry controls, because on macOS Ctrl+B is "cursor back" in text fields and readline's cursor-back elsewhere, and it is the tmux prefix in the terminal. Cmd+B is never guarded.
- **No raw listeners in child components — deliberate, gate-scoped exceptions.** Registering bindings outside `useKeyboard` bypasses the desktop-shell and terminal guards above, so the rule stands for every **app-level** shortcut. Two exceptions exist, each refusing to act unless its surface is focused/visible:
  - **Per-surface find listeners** in the four preview viewers (`MarkdownViewer.tsx:507-523` (gate `:511`), `DocxViewer.tsx:80-96`, `HtmlViewer.tsx:120-137`, `PdfViewer.tsx:1056`): they bind `window` keydown for Ctrl/⌘F, F3/Shift+F3 and Esc, but each refuses to act unless the reader is inside that preview, so no one surface can swallow a key meant for another. Two gate shapes:
    - **PDF gates on its `active` prop** (`if (!active) return` at `PdfViewer.tsx:1056`): only the visible viewer attaches the listener, so N mounted-but-hidden PDF panes cannot all flip `find.active` or race on F3.
    - **Markdown / Word / HTML gate on `previewWantsFindShortcut(root)`** (`findDom.ts:175`): `offsetParent === null` → refuse (`findDom.ts:178`, rejects a CSS-hidden keep-alive pane), otherwise claim only when focus is inside, a selection is anchored inside, or `root.matches(":hover")`.

  All four also skip editable targets (`isEditableTarget`, `findDom.ts:158`, so an input keeps native find) and handle F3/Esc only while their bar is open. This gate is what keeps **one** Ctrl/⌘F from opening both the ChatPanel find bar and a preview find bar — precedence comes from the gate, never from listener registration order. A new preview kind must reuse `previewWantsFindShortcut` (or an equivalent visibility gate), not claim the key unconditionally. Details: [preview-find.md](preview-find.md).
- **Preview Monaco save (`TextViewer` and the Markdown edit mode)** — the shared hook `useTextFileSave.tsx` (used by `TextViewer.tsx` and by `MarkdownSourceEditor` in `MarkdownViewer.tsx`) registers a `window` keydown in the **capture phase** and acts only on `(metaKey || ctrlKey) + "s"` when its own Monaco instance has text focus (`editorRef.current?.hasTextFocus()`). It then calls `preventDefault()` + `stopImmediatePropagation()` and its own `save()` (a no-op on a clean buffer). **`stopImmediatePropagation` is load-bearing**: the App-level `onSave` would otherwise fire and call `saveEditorTab(visibleActiveEditorTabId)`, saving an unrelated hidden Files tab. Monaco binds no Save command and a preview has no editor-tab id, so before this listener the preview ignored Cmd/Ctrl+S entirely. The focus gate keeps a background/sidebar preview from stealing the key from the Files editor. The other Monaco-internal chords and window-level app bindings already worked in the preview; Cmd/Ctrl+S was the only gap.
- **Keep `skills/ocode-web/SKILL.md` §10 in sync.** That table lists the same bindings (⌘K, ⌘P, ⌘S, ⌘N, ⌘T, ⌘W, Escape, plus the note that ⌘, opens Settings via the native menu) — when a binding changes, update both this doc and the skill.

## Tests

- `web/src/hooks/useKeyboard.cowork.test.ts` — the Cmd/Ctrl+B cowork-sidebar toggle (nine cases, including Ctrl+B left to a text field and Cmd+B still toggling from one).
- `web/src/hooks/useKeyboard.test.ts` — Cmd+W / Ctrl+W dispatch in the desktop shell, no binding in a plain browser, Ctrl+W not stolen inside the embedded terminal, Cmd+W with terminal focus, plain W ignored, and ⌘N still fires `onNewSession`. Unchanged by the ⌘N-reveal work (the hook itself was not modified).
- `web/src/App.newChatShortcut.test.tsx` — the App-level wiring: from a restored Files view, ⌘/Ctrl+N switches to the Sessions view on the chat half and clears the no-open-sessions empty state (a tab now exists); a second press reuses the blank tab rather than stacking (exactly one chat pane); with the terminal half active it moves focus back to chat; and ⌘/Ctrl+T outside Sessions performs the same reveal. Mutation-verified by temporary revert: dropping `setActiveView("sessions")` failed 3 of the 4, dropping `setFocusedKind("chat")` failed the terminal-half case, and dropping the `reuseIfEmpty` argument failed the reuse case.
- `web/src/hooks/useKeyboard.browser.test.ts` — ⌘W closes the focused browser tab, falls back to session close when chat is focused or no active browser id.
- `web/src/components/Files/FileEditor.save.test.tsx` — header Save button: renders disabled when not dirty, enabled and calls `onSave` when dirty, omitted entirely when `onSave` is undefined (read-only surfaces).
- `web/src/components/Preview/TextViewer.save.test.tsx` — the preview's own Cmd/Ctrl+S: a focused, dirty preview saves once; a blurred preview is a no-op; a clean buffer is a no-op.
- `web/src/App.editorTabScope.test.tsx` — "wires a Save handler and the dirty flag into each editor pane".
- `web/src/components/Preview/findDom.test.ts` — index/match/range math plus the `previewWantsFindShortcut` gate (focus, hover, selection, hidden via `offsetParent`).
- `web/src/components/Preview/{MarkdownViewer,DocxViewer,HtmlViewer,PdfViewer}.find.test.tsx` — the four viewers' FindBar wiring and their shortcut gating; `htmlFindAgent.test.ts` covers the serialised iframe agent.
- `web/src/components/Git/GitPanel.test.tsx` — Meta/Ctrl+Enter commit-only and Meta/Ctrl+Shift+Enter commit-then-push chords, no changes, unstaged-only changes (buttons and chords disabled), a staged file enabling Commit, an in-flight repeat, an in-progress Git operation, and IME composition.

## Composer (chat input)

The composer (`web/src/components/Chat/ChatInput.tsx`) has its own key handling inside `handleKeyDown` — these are **not** global bindings (they only fire when the textarea is focused) and are deliberately excluded from `useKeyboard`.

| Shortcut | Action |
|---|---|
| `Enter` | Send the draft (`handleSend`) |
| `Shift+Enter` | Newline in the composer (does not send) |
| `↑` / `↓` | Walk sent-input history (see [web-chat-input-history.md](web-chat-input-history.md)) |
| `/` | Open slash menu (command autocomplete) |
| `!` | Shell command (sent as `!shell …`); excluded from history recall |

**Caret gate for ↑/↓:** plain ↑ first enters the history walk **only** when the caret is on the first line (no newline above it) and there is no slash menu open. Once inside the walk (`historyIndexRef !== -1`), arrows keep walking regardless of caret position. Modifier keys (Shift/Alt/Meta/Ctrl) on arrow presses are ignored by the history handler, so ⌘↑ etc. fall through to the browser/default.