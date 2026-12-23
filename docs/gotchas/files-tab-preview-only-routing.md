---
type: Gotcha
title: Files Tab Auto-Previews Binary/Office/Media Formats (Preview-Only Routing + Local Media Streaming)
description: 'Gotcha: Files-tab auto-preview routing for binary/Office/media/HTML formats plus markdown/MDX/HTML Edit/Preview/Split mode switch. Open-classification model: specialized renderers + binary denylist + default text. An extension missing from kindByExt degrades the sidebar to raw text even when split preview handles it. UTF-16/UTF-32 BOM text is transcoded, not flagged binary. Per-kind find availability.'
resource: ""
tags: [gotcha, web, files-tab, editor, preview, monaco, binary, pdf, docx, pptx, excel, image, audio, video, media, routing, useEditorTabs, streaming, http-range, servecontent, capability-token, media-token, auth, markdown, mdx, split-mode, useResizableSplit, json, jsonviewer, find, html, htm, htmlviewer, split-preview, svg, csv]
timestamp: 2026-12-23T03:26:47Z
---
# Files Tab Auto-Previews Binary/Office/Media Formats (Preview-Only Routing + Local Media Streaming)

Implemented **2026-09-16**. Before this change, clicking any file in the web
**Files tab** created a Monaco editor tab: binary files hit the
"Binary File — Edit anyway" dead-end placeholder, because preview rendering
existed only in explicitly-activated surfaces (the sidebar `PreviewHost` and
the session's preview tab in the top strip, see `concepts/web-preview-top-strip-tab.md`).

Now the Files-tab editor tab body is routed by file kind, and the
binary/Office/media kinds never open Monaco.

## Routing rule

`FileTabContent` (`web/src/components/Files/FileTabContent.tsx:83`) is the sole
routing point for a Files-tab editor tab body. It checks, in order:

1. **Split-preview format, not binary.** `splitPreviewKindForPath(path)` returns
   a kind and `props.isBinary` is false → the Edit / Preview / Split branch
   (`FileTabContent.tsx:182`): Monaco for the source, `PreviewSurface` for the
   preview pane. This covers markdown (`.md`, `.markdown`, `.mdx`), html, svg,
   csv/tsv, mermaid and json.
2. `previewOnlyKindForPath(path)` returns a kind → render the shared
   `PreviewSurface` (`FileTabContent.tsx:346`).
3. `isLegacyOfficePath(path)` → render `LegacyOfficePane`
   (`FileTabContent.tsx:365-366`).
4. otherwise → render `FileEditor` (Monaco) (`FileTabContent.tsx:371`).

Step 1 runs first, but correctness does not depend on that order:
`previewOnlyKindForPath` returns null for every split-preview format
(`previewKind.ts:269`), so no split format can reach step 2 or the
preview-only fetch skip. A split-preview format that the content endpoint
sniffs as binary skips step 1 and falls through to `FileEditor`, which shows
its "Binary File" placeholder.

The **preview-only kind set** is `pdf`, `docx`, `pptx`, `excel`, `image`,
`audio`, `video`, `sqlite`, `model3d` (`PREVIEW_ONLY_KINDS`,
`web/src/lib/previewKind.ts:200`). These
are binary containers with no editable text representation. A split-preview
format is never preview-only even when its kind is in that set: `.svg` (kind
`image`) and `.csv`/`.tsv` (kind `excel`) are edited as text (see the
2026-12-03 section). Raster images, `.xlsx`/`.xls`, and 3D models stay
preview-only.
`markdown`, `text`, and `mermaid` are not in the set and keep the Monaco editor
(`.mmd` was promoted to split preview on 2026-09-28, see the history note
below). `.mdx` is also **deliberately excluded** and keeps the Monaco editor
(it routes to the same markdown mode switch as `.md`/`.markdown`).
`previewOnlyKindForPath` (`previewKind.ts:267`) is therefore the narrow
"must not open in Monaco" subset of the broader previewable set.

`FileTabContent` also owns the PDF-page and PPTX-slide state
(`FileTabContent.tsx:147-148`) that the controlled viewers need; every editor
tab stays mounted (hidden, not unmounted — `App.tsx` renders panes for **all**
`editorTabs` and hides non-visible ones with the CSS `hidden` class, gated by a
`visitedEditorTabsRef` lazy-mount set), so this state survives tab switches
**and project switches** (2026-09-20). `visibleEditorTabs` still drives the tab
bar, the resolved active id, context attachments, and save/close; the per-tab
`session` prop is gated on a `visibleEditorTabIds` Set so a background
project's pane does not fetch diff decorations for the active session.

### Project switch (2026-09-20)

A project switch used to reset an open preview because App rendered panes from
`visibleEditorTabs = visibleEditorTabsForProject(editorTabs, activeProject)`,
removing the outgoing project's `FileTabContent` from the tree. Panes now stay
mounted and are hidden with CSS. The sidebar `PreviewHost` still remounts on a
project switch (its `key={sideStateKey}` changes with `activeTabId`), so it
persists shell state per project via `web/src/components/Preview/sidebarPreviewState.ts`,
and per-file viewer state lives in `web/src/lib/previewViewState.ts`. See
`gotchas/project-scope-is-mounting-not-visibility.md` for the full mechanism.

## Find in the preview — per kind (2026-11-03)

Find is a **viewer** feature, not a routing feature. `FileTabContent`'s
toolbar holds Print (`FileTabContent.tsx:310`) and the light/dark toggle; it
renders no find control at all. Each viewer owns its own header row with a
visible **Find** button (`aria-label="Find in document"`), so availability
follows the viewer that was routed to.

| Preview kind | Find | Engine |
|---|---|---|
| `markdown` (`.md`, `.markdown`, `.mdx`) | yes | DOM text index (`useDomFind`) |
| `docx` | yes | DOM text index (`useDomFind`) |
| `html` | yes | serialized agent injected into the iframe `srcDoc` |
| `pdf` | yes | pdf.js text items (`usePdfFind`) |
| `pptx` / `excel` / `image` / media; `text` / `json` / `mermaid` (Monaco); `model3d` | no | no bar is rendered |

Two consequences of that placement:

- **The Word body is written asynchronously.** `DocxViewer` bumps `docVersion`
  (state at `DocxViewer.tsx:26`, bump at `:65`) only after `docx-preview`'s
  `renderAsync` resolves (`:58`), and `useDomFind` (`:30`) keys its text index
  on that value. Without
  the bump the first find after a load indexes an empty body and reports 0
  matches.
- **Find state is per-mount.** It is deliberately absent from
  `previewViewState.ts`, so a remount (app reload, sidebar change) reopens with
  an empty bar.

Ctrl/⌘F inside a preview is gated so it cannot race the chat's own find bar —
that gate is described in [concepts/preview-find.md](../concepts/preview-find.md),
along with the two engines, the highlight overlay and the tests.

## Open-classification model (2026-09-23)

File open classification is a **three-tier model — not an extension allowlist**.
`previewKindForPath` (`web/src/lib/previewKind.ts`) resolves a path as:

1. **Specialized renderer** — if the extension maps to one of
   `pdf`, `docx`, `pptx`, `xlsx`, `xls`, `csv`, `png`, `jpg`, `jpeg`, `gif`,
   `webp`, `svg`, `audio`, `video`, `mmd`, `md`, `markdown`, `mdx`, `sqlite`,
   or `.glb`/`.stl`/`.obj`/`.fbx` (`model3d`).
2. **Binary / no renderer** (`null`) — if the extension is in
   `NON_PREVIEWABLE_EXTS` (`web/src/lib/previewKind.ts`): archives
   (`.zip`, `.tar`, `.gz`, `.7z`, `.rar`, `.bz2`), executables and shared
   libraries (`.exe`, `.dll`, `.so`, `.dylib`, `.o`, `.a`), fonts (`.ttf`,
   `.otf`, `.woff`, `.woff2`, `.eot`), databases (`.mdb`, `.accdb` — the
   SQLite extensions `.sqlite`/`.sqlite3`/`.db`/`.db3` are specialized
   renderers in `kindByExt`), non-browser-playable media (`.mkv`, `.avi`, `.flv`,
   `.wmv`), unsupported images (`.bmp`, `.tiff`, `.ico`, `.psd`), legacy/binary
   Office (`.doc`, `.ppt`, `.docm`, `.pptm`), and other opaque
   containers.
3. **Text** — otherwise (including extensionless paths and dotfiles like
   `.gitignore`, `Dockerfile`).

`previewOnlyKindForPath` returns a kind only for tier 1 (specialized
renderers), and never for a split-preview format (svg, csv, tsv), which is
tier 1 too but stays in Monaco (see the routing rule); tier 2 falls back to
the OS-open `LegacyOfficePane`; tier 3 opens Monaco. The authoritative binary gate is **content-based** —
`GET /api/files/content` returns `is_binary` from a NUL byte sniff
(`internal/server/text_content.go`), so a non-denylisted extension that
contains NUL bytes surfaces "Binary File — Edit anyway" regardless of the
extension.

The server-side open handler mirrors this: `internal/tool/preview.go`
`Execute()` — `previewOpenKinds` maps only specialized renderers + the markdown
family; `previewNonTextExts` holds the matching denylist; it falls back to
`kind="text"` for any non-denylisted extension and refuses only denylisted
formats (mkv/avi/exe/zip/doc/ppt/...). **`previewNonTextExts` and
`NON_PREVIEWABLE_EXTS` must stay in sync** (they are independently maintained
and need not appear in `previewRawTypes` — denylisted paths never reach the raw
fetch).

## Markdown mode switch (2026-09-17, .mdx added 2026-09-21)

`FileTabContent` now renders an **Edit / Preview / Split mode switch** for
`.md`/`.markdown`/`.mdx` files (when `!props.isBinary`). That switch is the
split branch in the routing rule above, which since 2026-12-03 serves every
`splitPreviewKindForPath` format; the rules below are the markdown specifics. The mode control is a
`role="group"` (`aria-label="Markdown view mode"`) of `aria-pressed` toggle
buttons — the same pattern as `FileTree.tsx`'s list/column view switch. New
exported helper `isMarkdownPath(path)` (`previewKind.ts:206`) returns
`previewKindForPath(path) === "markdown"` — this is `true` for `.md`,
`.markdown`, AND `.mdx`.

**Three modes:**

| Mode | Default | Behavior |
|------|---------|----------|
| `edit` | **yes** | Pure Monaco (same as before) |
| `preview` | no | Full-width `PreviewSurface kind="markdown"` |
| `split` | no | Monaco left, preview right, `role="separator"` divider |

### Key invariants

- **Monaco is hidden with CSS, never unmounted** when the mode changes, so
  cursor, scroll, and undo history survive. `FileEditor` now sets
  `automaticLayout: true` in its `editorOptions` (`FileEditor.tsx:348`) because
  the pane width changes (split drag + the pre-existing file-tree pane resize);
  without it Monaco paints against stale geometry.

- **`.md`/`.markdown`/`.mdx` remain deliberately excluded from
  `PREVIEW_ONLY_KINDS`** (`previewKind.ts:193`). The fetch-skip invariant for
  preview-only paths is unaffected — `/api/files/content` is still always
  fetched for markdown tabs.

- **`.mdx` is NOT evaluated.** `MarkdownViewer` uses `react-markdown` +
  `remark-gfm` only — ESM `import`/`export` lines and JSX components render as
  source-level text. Evaluating MDX would execute arbitrary JavaScript from a
  previewed file. See `docs/gotchas/mdx-preview-not-evaluated.md`.

## HTML documents (2026-11-18)

`.html` / `.htm` resolve to kind `html`: both are entries in `kindByExt`
(`web/src/lib/previewKind.ts`), with `isHtmlPath` as the exported predicate.
They are **NOT** in `PREVIEW_ONLY_KINDS`, so the Files tab still opens them in
Monaco with the same Edit/Preview/Split switch as Markdown, and
`splitPreviewKindForPath` returns `"html"`. Both entries were re-added to
`kindByExt` on 2026-11-18 — the 2026-09-23 text-set purge below had removed
`.html` from it.

Every other host resolves the kind through `previewKindForPath`: the sidebar
`PreviewHost` via `resolvePreviewDoc` (which ignores the directive's own
`kind`), `PreviewTabPage`, and the `preview_open` tool (`previewOpenKinds` in
`internal/tool/preview.go`, with no `previewRawTypes` entry because HTML reads
through the text content endpoint). Those hosts render `HtmlViewer` but pass no
live editor text, so it runs UNCONTROLLED: it fetches `/api/files/content` and
refetches silently when `revision` advances. Only the Files tab's Split view
passes `content` (controlled), the same split as `MarkdownViewer`.
`PreviewSurface` forwards `path`, `projectRoot`, `projectHost`, `content` and
`revision` to it from the `kind === "html"` branch. Rendering stays
`<iframe sandbox="allow-scripts" srcDoc=...>` — an opaque origin with no
`allow-same-origin`. Relative local `<img>` sources (e.g. `images/x.png`) are
rewritten to `data:` URLs before they enter `srcDoc` by the shared
`inlineHtmlLocalImages` (`inlineLocalImages.ts:98`) called from `HtmlViewer`
(`HtmlViewer.tsx:131`), in both controlled and uncontrolled modes. The first
load with local images shows a loading placeholder until the rewrite resolves;
later edits/revisions keep the same file's last resolved document visible while
rewriting, so the frame does not flash back to a broken relative image. The
cache resets on path/project/revision change. `data:`/`http(s)`/`blob:` and
protocol-relative sources are left alone. Other relative assets (CSS `url()`,
`style=""` backgrounds, `<link>`, `<script src>`) still do not resolve.

**Failure mode:** an extension missing from `kindByExt` degrades every
non-Files-tab host to `text` and shows the source as code, even when
`splitPreviewKindForPath` handles it for the Files tab. Here Edit/Preview/Split
rendered `HtmlViewer` while `PreviewHost`, `PreviewTabPage` and `preview_open`
landed on `TextViewer`. `.json` remains the deliberate exception (split-preview
only, still out of `kindByExt`).

## Audio/video were added to the preview-only set

`PreviewKind` (`previewKind.ts:27`) gained `audio` and `video`, and
`previewOpenKinds` (`internal/tool/preview.go`) and `previewRawTypes`
(`internal/server/handler_files.go:1309`) gained matching types/captured
extensions. 2026-09-16: `.mmd` (Mermaid flow) was already in the markdown kind
and renders through `MermaidViewer`. 2026-09-21: `.mdx` added to the markdown
kind. 2026-09-28: `.mmd` promoted to Edit/Preview/Split — `splitPreviewKindForPath`
returns `"mermaid"`, `MmdViewer` gained a `content` prop (controlled mode skips
fetch + revision refresh), `PreviewSurface` passes `content` to it, and the
SPLIT_KIND_LABELS map gained `mermaid: "Mermaid"`. 2026-09-28: `.json` promoted
to Edit/Preview/Split — `splitPreviewKindForPath` returns `"json"`, rendered by
the new `JsonViewer` (collapsible tree view). `.json` deliberately stays OUT of
`kindByExt`, so `previewKindForPath` still returns `"text"` and the file opens
in Monaco; only `splitPreviewKindForPath` returns `"json"`. The SPLIT_KIND_LABELS
map gained `json: "JSON"`. Invalid JSON (common while typing in split mode) shows
an inline parse-error message — the preview never throws.
kind (previewable, editor default Edit with mode switch).

## 3D model preview — kind `model3d` (2026-12-11)

`previewKind` (`web/src/lib/previewKind.ts:40`) gained `model3d`, and
`kindByExt` (`:104-107`) maps `.glb`, `.stl`, `.obj`, `.fbx` to it. The four
were removed from `NON_PREVIEWABLE_EXTS` (`:120`), so they no longer degrade to
raw text or the OS-open fallback. `.gltf` stays out (it references external
`.bin`/texture files a single blob URL cannot load), and `.blend`/`.3ds` stay
out (no browser loader). `model3d` is in `PREVIEW_ONLY_KINDS` (`:200`):
`FileTabContent` routes `previewKind === "model3d"` to the shared
`PreviewSurface` as preview-only and read-only — Monaco is never offered.
`PreviewSurface` lazy-loads the new `web/src/components/Preview/Model3DViewer.tsx`,
which renders the asset with three.js loaders from `three/addons/loaders`
(GLTFLoader, OBJLoader, STLLoader, FBXLoader) plus `OrbitControls`.

**Notes.** A user can pin a note/comment at an exact 3D position: the raycast
hit point `[x, y, z]`, the surface normal, and the mesh/node name
(`Note { id, position: [number, number, number], text, type, node?, camera?,
updatedAt }`). Notes persist in a sidecar `<asset>.notes.json` next to the asset
(schema `{version, assetSize, notes[]}`), read and written through the **text**
content endpoint (`getFileContent`/`saveFileContent`) — `.json` is not in the
server's raw allowlist (`previewRawTypes`). A sidecar `assetSize` that no longer
matches the loaded asset flags the notes "possibly stale" without deleting them.
Each note has a **"Chat"** button that sends
`Note on <file> at [x,y,z] (node: ...): "text"` to the active chat composer via
the app-level annotation path (`dispatchBrowserAnnotation`, state key
`side:chat:<activeTabId>`) — it fills the composer and never auto-sends.

**Server.** `previewRawTypes` (`internal/server/handler_files.go:1346`) now
serves `.glb`→`model/gltf-binary`, `.stl`→`model/stl`, `.obj`→
`text/plain; charset=utf-8`, `.fbx`→`application/octet-stream`, so
`GET /api/files/raw` serves them; `previewOpenKinds`
(`internal/tool/preview.go:63`) maps the same four to `model3d`, and they were
removed from `previewNonTextExts`. The raw preview is capped at 32 MiB
(see "Transport caps stayed in place"); a larger model surfaces the
"exceeds the 32 MiB preview limit" error in the viewer's error view.

## UTF-16 / UTF-32 BOM transcoding (2026-09-23)

The NUL-byte binary sniff (`bytes.IndexByte(data, 0) >= 0`) used to flag valid
UTF-16/UTF-32 text as binary because they contain NUL bytes — files like `.sql`
saved as UTF-16 appeared as "Binary File — Edit anyway".

`internal/server/text_content.go` `editorTextContent(data)` now detects a
UTF-16/UTF-32 BOM (`FF FE`, `00 00 FE FF`, `FF FE 00 00`, `FE FF`) and
transcodes the content to UTF-8, returning `isBinary=false`. UTF-8 BOM
(`EF BB BF`) is deliberately **not** stripped (it contains no NULs and
already round-trips). Both `HandleFileContent` (`internal/server/handler_files.go`)
and `remoteFileContent` (`internal/server/handler_remote_files.go`) use this
helper. Saving a transcoded file writes UTF-8 (consistent with the editor's
existing "byte fidelity not guaranteed" caveat).

Tests: `internal/server/text_content_test.go`,
`internal/server/handler_binary_test.go` `TestHandleFileContentTranscodesUTF16`,
`internal/tool/preview_test.go` `TestPreviewOpenToolDefaultsText`.

## Transport caps stayed in place

The 32 MiB document budget and the 128 MiB remote-buffered cap were kept; media
was carved out first (branching at `handler_files.go:1398`), so media streams
while documents stay buffered. The split is verified by
`TestPreviewRawCoversOfficeSet` and `TestPreviewRawCapSplitsMedia`
(`handler_preview_test.go`).

| Transport | Documents/images | Audio/video |
|---|---|---|
| Local (`HandleFileRaw`) | 32 MiB buffered (`previewRawMaxBytes`) | **uncapped, streamed** (`serveMediaFile`) |
| Remote (`remoteFileRaw`) | 32 MiB buffered | 128 MiB buffered (`previewRawMediaMaxBytes`) |

The local non-media path only ever sees the 32 MiB document budget
(`handler_files.go:1403`), because media already branched to streaming at
`:1398`. `previewRawMediaMaxBytes` therefore now applies **only to the remote
buffered path**: `remoteFileRaw`
(`internal/server/handler_remote_files.go:756`) calls
`remoteReadFileCapped(..., previewRawCap(ct))` (`:781`) — remote media is
still fetch-into-memory + base64 over the transport, so it keeps the 128 MiB
budget and the stat-before-read guard that stops a huge binary OOMing the
server. There is **no range transport over SSH**, so remote media cannot use
`serveMediaFile`.

## Local media capability tokens (`POST /api/files/media-token`)

A browser `<video>`/`<audio>` element **cannot attach an `Authorization`
header**, and the master `?token=` query form is deliberately forbidden in
`--remote` mode (it leaks the whole credential into logs, proxies, and
devtools). The local streaming path therefore uses a **short-lived, single-file
capability** in `?media_token=`:

- **Store** — `internal/server/media_tokens.go`, an in-memory `mediaTokenStore`
  held on the `Handler` (`internal/server/handler.go:480`, initialized `:895`).
  `mediaTokenTTL = 6h`, `mediaTokenMaxLen = 128`, and tokens are 32 bytes of
  `crypto/rand` base64url (**256 bits**). A `mediaGrant` is bound to the exact
  `(path, project_root, host)` triple and authorizes nothing else. Pruning is
  lazy, on `issue` (the only growth point). Tokens are in-process only and die
  with the server — no on-disk store to leak; a restart drops them by design.
- **Issue endpoint** — `POST /api/files/media-token` → `Handler.HandleMediaToken`
  (`internal/server/handler_files.go:1591`), registered as
  `s.authMiddleware(s.handleMediaToken)` (`internal/server/server.go:523`), i.e.
  issuing **requires the normal credential**. Validation: non-empty `path`;
  `host` must be empty (`"media streaming is local-only"` — remote is
  blob-only); the extension must be media (`previewExtIsMedia`); `project_root`,
  when present, must pass `fileContentRootFor`; and the path must not contain
  `..`. Returns `{"token": "..."}`; a 500 (never a predictable token) if the
  system RNG fails.
- **Grant validation happens at use time, in the middleware**, against the exact
  triple (`server.go:1167`) — the token is a capability, never a substitute for
  the raw handler's own anchoring/containment checks.

## `mediaAuthMiddleware` — the rejection policy is load-bearing

`mediaAuthMiddleware` (`server.go:1167`) wraps `handleFileRaw` (`GET /api/files/raw`) and enforces
three constraints that make the capability safe even if leaked:

- **No cross-host reuse.** A token granted for `(path, root, host_A)` fails
  validation on host B or a different root (the `mediaGrant` is triple-bound).
- **No wildcard grant.** There is no "all files under root" token — each token
  is one path. Multi-file browsing re-issues tokens per file via the UI.
- **No extension bypass.** The extension check lives at grant time, not just
  at use time; a media token cannot be reused for a document.

Together these mean leaking a token gives an attacker one file, on one host,
inside one project, for six hours — not arbitrary read access. The
`mediaTokenMaxLen` bound prevents header-injection-style long values, and the
in-memory store means there is no persistence layer to compromise.

**Why not just use the master `?token=` query form?** Because the master token
leaks the credential (see above) and cannot be scoped to a single file or
project. The capability form gives per-file, per-host, per-project, time-bounded
access with no replay across resources.

## Load-bearing invariant: the fetch skip must stay in sync with the watcher guards

`useEditorTabs` (`web/src/hooks/useEditorTabs.ts`) treats a preview-only path as
having **no editable buffer**, so it must not fetch `/api/files/content` for it.
The viewers read their own bytes through `/api/files/raw`.

- `loadEditorTab` skips the content fetch entirely for preview-only paths
  (`useEditorTabs.ts:333`, called from `handleOpenFile` at `:452`), so a large binary is not transferred and
  JSON-decoded into a JS string a second time.
- The module-scope helper `isPreviewOnlyPath` (`useEditorTabs.ts:123`, =
  `previewOnlyKindForPath(path) !== null || isLegacyOfficePath(path)`) guards
  **all three external-change watchers** so they do not re-download the whole
  binary just to compare an unused hash:
  - `reloadTabFromDisk` — `useEditorTabs.ts:1027-1031`
  - `checkAll` (the 10s / focus / visibilitychange poll) — the per-tab
    `checkOne` early return at `useEditorTabs.ts:1118` (`checkAll` at `:1159`)
  - the **activate-tab re-check effect** — `useEditorTabs.ts:1187-1194`

**These guards are load-bearing and must stay in sync with the open-time skip.**
Without the activate-tab guard, switching to a preview tab re-ran the
external-change re-check, repopulated the tab's `content` from
`/api/files/content`, and re-introduced the duplicate fetch the skip exists to
avoid. The skip and the three watcher guards are one invariant expressed in
four places: a preview-only path is never fetched for content, only opened.

## Outside-root preview-only paths must reach the grant dialog (2026-11-03)

`handleOpenFile`'s preview-only branch probes the server with `api.checkFileAccess`
(`GET /api/files/access`) before it creates a tab. On any probe failure it releases
the open claim and returns `false`, so `openFileAndShow` can offer the
out-of-project grant instead of creating a tab (chat file links only; see
[concepts/file-editor-grants.md](../concepts/file-editor-grants.md)). The reason is the same invariant as the fetch skip: a
preview-only path is never fetched, so the `/api/files/content` containment check
never runs, and the access probe is the only check that does. Without it,
`ImageViewer` showed "Image failed: path is outside the project root" on a tab that
should never have opened. The probe is containment only and never reads the file, so
the fetch skip stays intact. Do not drop the probe when touching the skip. The
sidebar `PreviewHost` and the session's top-strip preview tab use the same probe through
`isOutsideProjectRoot` (`web/src/components/Preview/outsideRootAccess.ts`). The grant
flow and the known gaps are in
[concepts/file-editor-grants.md](../concepts/file-editor-grants.md).

## Legacy `.doc` / `.ppt` OS-open fallback

Legacy binary Office formats (`.doc`, `.ppt`) have no in-browser renderer
(`docx-preview` handles only `.docx`; there is no server-side conversion in v1).
`isLegacyOfficePath` (`previewKind.ts:279`) matches them and
`LegacyOfficePane` (`web/src/components/Preview/LegacyOfficePane.tsx`) renders
the OS-open fallback instead of a "Binary File" editor dead-end. The pane was
extracted out of `PreviewHost`, which now shares it
(`web/src/components/Preview/PreviewHost.tsx:19`, used at `:639`).
"Open in app" runs on the **server** host (`POST /api/files/open` has no remote
path — it uses the local OS on the server machine, not the user's browser/OS),
so the user sees the server's default app for that type. The server must have a
GUI/desktop environment or a default handler registered for the MIME type.

`.mkv`, `.avi` and other media with no browser native support fall through to
`isLegacyOfficePath` too (they are not in `previewOpenKinds`), so the OS-open
path is the only option — there is no web player fallback. See the media
section above for the streaming exception for native formats (`.mp4`, `.webm`,
`.mp3`, `.wav`).

`isPreviewOnlyPath` (`useEditorTabs.ts:123`) combines preview-only kinds
(`previewOnlyKindForPath(path) !== null`) with the legacy Office fallback
(`isLegacyOfficePath(path)`), so both groups skip the content fetch and the
external-change watchers. The legacy group is binary and has no editor anyway.

## SVG, CSV and TSV stay editable (2026-12-03)

Before this change, `previewOnlyKindForPath` returned `image` for `.svg` and
`excel` for `.csv`/`.tsv`, both in `PREVIEW_ONLY_KINDS`. `isPreviewOnlyPath`
therefore opened those tabs with `content: ""` and `isBinary: true` and skipped
the content fetch. The split branch requires `splitKind && !props.isBinary`,
so the Edit / Preview / Split switch was unreachable for them: users saw a
preview with no Edit button.

`previewOnlyKindForPath` now returns null first when
`splitPreviewKindForPath(path) !== null` (`previewKind.ts:269`). Effects:

- SVG, CSV and TSV tabs fetch real content through `/api/files/content`, open
  in Monaco with the Edit / Preview / Split switch (default Edit), and save
  through the normal text save path.
- The open-time fetch skip and the three watcher guards all read the same
  `isPreviewOnlyPath`, so they moved together. Those tabs are now re-checked
  and re-fetched like any text file.
- Raster images and `.xlsx`/`.xls` stay preview-only.

**Rule:** a format in `splitPreviewKindForPath` must never be preview-only.
The exclusion lives in `previewOnlyKindForPath`, not in call-site ordering, so
the rule holds whatever order the branches are checked in. Test:
`web/src/lib/previewKind.test.ts`, "keeps split-preview text formats (SVG/CSV/TSV)
out of preview-only so they stay editable". The change was verified by
typecheck and unit tests on 2026-12-03.

## New/changed files

**2026-12-11 — 3D model preview (kind `model3d`):**

- `docs/gotchas/files-tab-preview-only-routing.md` — this page: documents the
  `model3d` kind, its extensions, the read-only `Model3DViewer`, and the notes
  sidecar + chat handoff.
- `web/src/lib/previewKind.ts` — `model3d` added to the `PreviewKind` union,
  `kindByExt` (`.glb`/`.stl`/`.obj`/`.fbx`), and `PREVIEW_ONLY_KINDS`; the four
  removed from `NON_PREVIEWABLE_EXTS`.
- `web/src/components/Preview/Model3DViewer.tsx` (new) — read-only viewer:
  three.js GLTF/OBJ/STL/FBX loaders + OrbitControls; notes pinned at raycast
  hit points in an `<asset>.notes.json` sidecar (text content endpoint); per-note
  "Chat" handoff via `dispatchBrowserAnnotation` (`side:chat:<activeTabId>`).
- `internal/server/handler_files.go` — `previewRawTypes` gains
  `.glb`→`model/gltf-binary`, `.stl`→`model/stl`, `.obj`→
  `text/plain; charset=utf-8`, `.fbx`→`application/octet-stream`.
- `internal/tool/preview.go` — `previewOpenKinds` maps the four to `model3d`;
  removed from `previewNonTextExts`.

**2026-12-03 — split-preview text formats stay editable:**

- `web/src/lib/previewKind.ts` — `previewOnlyKindForPath` returns null for any
  `splitPreviewKindForPath` format.
- `web/src/lib/previewKind.test.ts` — "keeps split-preview text formats
  (SVG/CSV/TSV) out of preview-only so they stay editable".

**2026-09-23 — binary denylist + UTF-16 transcoding (this fix):**

- `web/src/lib/previewKind.ts` — `kindByExt` **removed** its tiny text set
  (`.txt/.ts/.tsx/.js/.jsx/.go/.py/.json/.yaml/.yml/.html/.css`); now holds
  ONLY specialized renderers (`pdf`, `docx`, `pptx`, `xlsx`, `xls`, `csv`,
  images, audio, video, markdown family). New `NON_PREVIEWABLE_EXTS` denylist
  (archives, executables/libs/objects, fonts, databases, non-browser media,
  unsupported images, legacy/binary Office). `previewKindForPath` now returns
  specialized kind → else `null` if denylisted → else `"text"` (extensionless
  and dotfiles are text).
- `web/src/lib/editorLanguage.ts` — expanded with valid Monaco basic-language
  ids (`java`, `cs`→`csharp`, `php`, `perl`, `r`, `lua`, `elixir`, `clojure`,
  `scala`, `dart`, `proto`→`protobuf`, `ini`/`conf`/`properties`,
  `powershell`, `bat`, `fsharp`, `vb`, `julia`, `solidity`, `cypher`,
  `sparql`, `coffee`, `pug`, `handlebars`, `twig`, `liquid`, `rst`, `hcl`,
  `mysql`/`pgsql`, …); `.tf`/`.tfvars` fixed from unregistered `"terraform"`
  id to `"hcl"`.
- `internal/server/text_content.go` (new) — `editorTextContent(data)`:
  UTF-16/UTF-32 BOM → transcode to UTF-8, `isBinary=false`; otherwise NUL
  sniff. Wired into `HandleFileContent` (`handler_files.go`) and
  `remoteFileContent` (`handler_remote_files.go`).
- `internal/tool/preview.go` — `previewOpenKinds` now maps only specialized
  renderers + markdown family; new `previewNonTextExts` denylist mirrors
  `NON_PREVIEWABLE_EXTS`; `Execute()` falls back to `kind="text"` for
  non-denylisted extensions, refuses only denylisted formats.
- `internal/server/text_content_test.go` (new), `internal/server/handler_binary_test.go`
  (`TestHandleFileContentTranscodesUTF16`), `web/src/lib/previewKind.test.ts`,
  `internal/tool/preview_test.go` (`TestPreviewOpenToolDefaultsText`) — all
  mutation-verified.

**2026-09-21 — .mdx support:**

- `web/src/lib/previewKind.ts` — `.mdx` moved to the specialized renderer set
  as `".mdx": "markdown"` (was in `kindByExt` text entries before this fix);
  `isMarkdownPath` now true for `.md`, `.markdown`, `.mdx`
- `web/src/lib/editorLanguage.ts` (new) — `languageForFile(path)` extracted
  from duplicated Monaco maps; `.mdx` → `mdx`, `.md`/`.markdown` → `markdown`
- `web/src/lib/editorLanguage.test.ts` (new), `web/src/lib/previewKind.test.ts`
  (`.mdx` + `isMarkdownPath` describe),
  `web/src/components/Files/FileTabContent.test.tsx` ("treats .mdx as markdown
  too")
- `internal/tool/preview.go` `previewOpenKinds`: `".mdx"/".markdown"` → `"text"`;
  `internal/server/handler_files.go` `previewRawTypes`: `".markdown"/".mdx"` →
  `text/markdown; charset=utf-8`
- `internal/tool/preview_test.go`, `internal/server/handler_preview_test.go`,
  `internal/server/handler_files.go` tests updated

**Sync contract (corrected):** the specialized renderer extensions must appear
in all three of `kindByExt` (→ renderer kind), `previewOpenKinds` (→ text/open
fallback), and `previewRawTypes` (→ content-type). The denylist
(`NON_PREVIEWABLE_EXTS`/`previewNonTextExts`) is independently maintained and
need not appear in `previewRawTypes` — denylisted paths never reach the raw
fetch. The old contract where `kindByExt` also held text entries (requiring all
three to be kept in sync with a text layer) is replaced by this narrower
requirement: only specialized renderer entries must match across the three.

`model3d` keeps the contract: `.glb`, `.stl`, `.obj`, `.fbx` appear in all
three of `kindByExt`, `previewOpenKinds`, and `previewRawTypes`.

## Test-suite status

The pre-existing `PreviewSurface.integration.test.tsx` failure is **fixed**:
importing `PreviewSurface` pulled `TextViewer → FileEditor → monaco-setup`,
which vitest's resolver could not load. The test now `vi.mock`s every viewer
(including `MediaViewer`) and covers only `PreviewSurface`'s kind routing
(`PreviewSurface.integration.test.tsx:7-15`).

Re-verified 2026-09-16 with a fresh full `vitest run`: the **full web suite is
green** — every test file and test passes, including every preview test and
`PreviewSurface.integration.test.tsx` — and `tsc --noEmit` is clean.

Re-verified 2026-09-17: `FileTabContent.test.tsx` expanded to 10 tests
covering the markdown mode switch (Edit default, preview with Monaco hidden,
split pane rendering, live-content propagation, divider interaction,
`.markdown` extension, no mode chrome on code/plain-text). Full web suite
green; `tsc --noEmit` clean; `npm run build` green.

Re-verified 2026-09-21: `.mdx` support verified — `FileTabContent.test.tsx`
gains "treats .mdx as markdown too"; `previewKind.test.ts` gains `.mdx` →
markdown and `isMarkdownPath` describe; `editorLanguage.test.ts` (new) covers
`.mdx` → `mdx`, `.md`/`.markdown` → `markdown`; Go tests in
`internal/tool/preview_test.go` accept `notes.markdown`/`docs/page.mdx`;
`internal/server/handler_preview_test.go` covers markdown-family content
types. Mutation-verified: removing the `kindByExt` `.mdx` entry fails 3 tests.
Full web suite green; `tsc --noEmit` clean.

Re-verified 2026-09-23 (this fix): `previewKind.test.ts` covers the new
three-tier model (specialized renderer → kind, denylisted → null, text →
"text"); `TestHandleFileContentTranscodesUTF16` verifies UTF-16 → UTF-8
transcoding with `isBinary=false`; `TestPreviewOpenToolDefaultsText` verifies
non-denylisted extensions fall back to `kind="text"`. Go and web suites green;
`tsc --noEmit` and `go vet` clean.

Treat this as a **point-in-time** result, not a standing fact. A suite-status
note captured while another file is mid-edit does not describe the committed
tree — this section once briefly carried unrelated failures from a
concurrently-modified hook, which were gone on a clean re-run. Re-run
`pnpm vitest run` and `bun check .` in `web/` before repeating any
green/failing summary, and do not pin volatile file/test totals into the
bundle.

## Related

- `docs/concepts/preview-find.md` — find engines, overlay colours, and the
  Ctrl/⌘F ownership gate for the four document previews.
- `docs/gotchas/browser-panel-transition-inconsistency.md` — another
  documentation-vs-landed-behavior mismatch in the web preview/browser surface.
- `docs/gotchas/mdx-preview-not-evaluated.md` — MDX preview rule: rendered as
  Markdown, never evaluated (security).
- `docs/superpowers/specs/2026-09-10-preview-multipurpose-design.md` —
  superseded §2 for the Files-tab `.md` behavior (now Edit/Preview/Split in
  `FileTabContent`); sidebar `PreviewHost` path unchanged.
