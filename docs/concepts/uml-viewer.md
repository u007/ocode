---
type: Concept
title: UML viewer (Go + TS symbol index, two diagram views, open-at-line)
description: "The web UI's `uml` session sub-tab: the internal/umlinfo index (Go AST plus the pure-Go TS/JS tokenizer scanner), its fingerprint cache and caps, the /api/uml contract including the remote-host proxy rule, package-map and class-diagram views with LOD, per-session view-state persistence, and the Monaco line-reveal race it shares with chat file links."
resource: internal/umlinfo/umlinfo.go; internal/umlinfo/goanalyze.go; internal/umlinfo/tsanalyze.go; internal/server/handler_uml.go; web/src/components/UML/UmlPanel.tsx; web/src/components/UML/UmlDiagram.tsx; web/src/components/UML/umlFilter.ts; web/src/components/UML/umlViewState.ts
tags: [web, uml, go-ast, typescript, index, diagram, remote, persistence]
timestamp: 2026-12-08T05:20:00Z
status: active
---
# UML viewer

The `uml` session sub-tab shows a project's declarations without opening its
files, from one index (Go `go/parser` AST plus a pure-Go TS/JS tokenizer
scanner, landed 2026-12-08) that feeds two SVG views and a searchable symbol
list. Clicking a symbol selects it; double-clicking opens its file at the
declaration line in the Files tab. A real `web/src` scan indexes 36 packages
and 3975 symbols.

## Two views

- **Package map** — one cluster per package, sized by counts, with edges between
  clusters; layered by longest path over the import graph, a cycle falling back
  to layer 0 (`layerPackages`, `web/src/components/UML/UmlDiagram.tsx:116`).
  Clusters are clickable (`data-cluster`): a click switches to the class view
  scoped to that package and selects its first drawable symbol.
- **Class diagram** — per-layer grids of type boxes whose members appear at zoom
  1.15 and boxes at 0.6 (`UmlDiagram.tsx:372-373`), laid out by hand with no
  layout library; drawable kinds are `struct | interface | class | enum`
  (`isDrawableKind` in `umlFilter.ts:32`, shared by `UmlPanel`/`UmlDiagram`).
  Both views share ctrl/cmd+wheel zoom (0.35–2.6), drag pan and selection.
  Drag pan never steals a click: `onPointerDown` (`UmlDiagram.tsx:348`) returns
  early when the press starts on a node or cluster (`closest("[data-id],
  [data-cluster]")`, `:356`) and captures the pointer on the svg
  `currentTarget` instead. Single click selects a node; double-click opens
  its source.

## Sub-tab plumbing

`uml` is a member of `SessionSubTabId` (`web/src/stores/projectStore.tsx:11`) and
is accepted by `toSubTab` (`:668`), with an unknown value falling back to
`chat`. The Go side never learns the tab's meaning: `internal/tabs` stores
`SubTab string` (`internal/tabs/tabs.go:43`) in `tabs.json`, so adding `"uml"`
needed **no store or handler change** and `tabs.json` keeps its cross-process
merge semantics.

## Index shape

`umlinfo.Index` is `version`, `root`, `generated_at`, `monorepo`, `truncated`,
`packages`, `symbols`, `edges`. A symbol carries `kind`
(`struct | interface | type | func | method` for Go; `class | interface |
enum | type | func | method` for TS), `lang` (`Go` or `TS`), `pkg`, `file` (relative
to root), `line`/`end_line` (1-based), `doc`, `receiver` for methods (unwrapped
from pointer/generic receivers), `sig`, `members` (fields and methods, capped at
40) and `is_test`; a package is a directory plus label and counts; an edge is
`from` → `to`, kind `import`. A folder holding both Go and TS files gets
`Package.Lang "Mixed"` (`BuildIndex`, `umlinfo.go:161`); per-symbol `Lang`
stays authoritative and the UI colours per symbol lang. The package, symbol
and edge lists are sorted deterministically (only `generated_at` varies
between builds).

## Scan and analysis rules

`BuildIndex` walks the root with `WalkDir`, honouring root-level `.gitignore`
and `.ignore` through a gitignore matcher — per file as well as per directory
(`collectFiles`, `umlinfo.go:328`; the shared `walkRoot` behind the fingerprint
does the same at `:440`) — and skipping the usual junk
directories (`node_modules`, `vendor`, `dist`, …). Non-regular entries are
skipped, which closes the symlink-escape hole: a symlink inside the project can
never pull in a file from outside it. Caps sit next to `SchemaVersion`
(`internal/umlinfo/umlinfo.go:30`, `MaxSourceFiles` at `:32` — renamed from
`MaxGoFiles` when TS joined the scan): 20k files, 1 MiB per file, 50k symbols, 40
members, 240 chars of doc; any hit sets `Index.Truncated`, shown as a UI badge.

Parsing uses `go/parser` with `SkipObjectResolution | ParseComments`, keeps only
the first GoDoc paragraph, and no model generates prose. Monorepo markers
(`go.work`, `pnpm-workspace.yaml`, `package.json`, `pyproject.toml`) count at the
root only, and import edges map back to directories through the root `go.mod`
module path.

### TS/JS scanning (`internal/umlinfo/tsanalyze.go`)

TS/JS analysis ships as a pure-Go tokenizer scanner (`analyzeTSFile`,
`internal/umlinfo/tsanalyze.go:21`) — no tree-sitter/cgo, because the remote
binaries build `CGO_ENABLED=0`. It collects `.ts/.tsx/.mts/.cts/.js/.jsx/.mjs/.cjs`
(`sourceExts`, `internal/umlinfo/umlinfo.go:216`), skips declaration files
(`.d.ts`/`.d.mts`/`.d.cts`, `isSourceFile` at `:218-220`), and emits
`class`/`interface`/`enum`/`type`/`func` symbols with `Lang "TS"`, members
(field/method with visibility), and relative-import package edges
(`tsImportToRel`, `umlinfo.go:242`; bare specifiers yield no edge). Class
methods also emit as their own `method` symbols with `Receiver` set, mirroring
Go so focus-by-method resolves to the class node. Import routing is
per-language: Go files go through `importToRel`, TS/JS through
`tsImportToRel` (`umlinfo.go:168-172`). A folder import (`./components`) edges
to the folder itself unless a sibling file (`components.ts`) exists, matching
TS resolution (`:252-266`); the escape check runs on the slash-normalised rel
(`rel == ".."` or a `../` prefix, `:249`).

`sigText` (`tsanalyze.go:763`) renders string literals as `""`, so a token
embedded in a default or body never enters the index, the list search
haystack, or the remote proxy.

Known scanner limits (the tokenizer shortcut): computed member names,
namespace blocks and overload signatures degrade to missed symbols; return-type
object literals are handled; scan depth recovers at a line-start `export` if an
earlier brace was miscounted.

## Fingerprint and cache

`Fingerprint` (`umlinfo.go:565`, hashing every source file via
`isSourceFile`) hashes the sorted `(rel path, size, mtimeNano)`
of every Go **and TS** file (`collectFiles` likewise covers `sourceExts`) and
is the only freshness signal — there is no watcher; the cache key therefore
includes TS changes. `Indexer` keys entries by absolute root and keeps at most
4 projects; `Get` hits only on a matching fingerprint; `StartBuild`
(`umlinfo.go:582`) parses in a
background goroutine (`crashguard.Go`, 30 s deadline) behind a per-root
`building` single-flight, so concurrent polls never start parallel parses
(`Build` is the synchronous path tests use). **A failed rebuild keeps the
previous index** (failure and time recorded on the entry), and **a truncated
fingerprint appends `:truncated`**, which cannot match a stored fingerprint and
so forces a rebuild instead of a false hit.

## HTTP contract

Routes sit in `Server.registerRoutes()` behind `authMiddleware`
(`internal/server/server.go:445-445`). `HandleUml` (`handler_uml.go:37`) returns
`200` + `{state:"ready", index}` on a fresh fingerprint, else `202` +
`{state:"indexing"}` while starting the background build, and the client polls
`/api/uml` again every 1 s; `400` when `project` is missing; `403` when it is
outside `allowedProjectRoots()`. Resolution is containment against those roots —
never `h.workDir`, never `os.Getwd()`, since a server hosts many projects and a
desktop app can boot with cwd `/`. The handler holds no `h.mu`: a build must
never park a request behind another session's turn.

## Remote projects

`?host=` hands off to `remoteUml` (`handler_uml.go:129`), which proxies to that
host's own `ocode serve` over the workspace connection (`pulseRemoteRequest`;
30 s, 64 MiB body cap) without forwarding `host`, so the remote server indexes
its own filesystem. **A remote project is never answered from a local index** —
the paths exist on the other machine, so a local walk would fail containment or
index nothing. A 4xx passes through; a missing connection, timeout or other
failure is `502`; there is no fallback. The host's own `202` decodes as a `200`
with `state:"indexing"`, so the client's poll loop is identical either way.

## UI behaviour and view state

`UmlPanel` fetches once, polls on `202`, and filters client-side: AND-tokenized
search over name, file, package, signature, doc, receiver and member names,
intersected with kind/language/package chips (`matchesFilter`). Language chips
enable per languages **present** in the index (`presentLangs` in `umlFilter.ts:19`,
derived from symbols plus non-`Mixed` package langs, so a mixed folder cannot
hide its TS symbols from the list);
`DEFAULT_LANGS` is Go+TS (`umlFilter.ts:11`), and a restored pre-TS filter is
widened once per distinct language set the index reports (`UmlPanel.tsx:100-125`
`presentKey`/`widenedFor`, through the `setKinds` union), so a deliberate
toggle-off still sticks across
reindexes. At most 400 rows render (`LIST_RENDER_CAP`, `umlFilter.ts:49`) and
the count line says how many were hidden. The class view caps materialised
nodes at 400 per cluster (`CLASS_VIEW_NODE_CAP`, `umlFilter.ts:29`; sliced in
`layoutClasses`, `UmlDiagram.tsx:231`, overflow labelled "showing X of Y
classes" at `:423`), and the focused/selected symbol is always kept in the
visible slice — swapped into the last slot (`:234`) — so focus never misses at
the cap. View,
zoom/pan, selected symbol and the query/chips persist in localStorage under
`ocode.ui.umlViewState.v1` (`umlViewState.ts:11`), keyed
`${host ?? "local"}::${root}::${sessionId}` — the same host-scoped convention as
the PDF viewer's `ocode.ui.previewViewState.v1` (see
[PDF viewer zoom, Space navigation, and find](pdf-viewer-zoom-find.md)). Writes
debounce 250 ms and a quota failure is swallowed: view state is a nicety, never
a failed click. Which tab is open is `tabs.json`'s job, not this store's.

## Open-at-line and the Monaco reveal race

Double-clicking a symbol (node `onDoubleClick` in `UmlDiagram.tsx`, list row
in `UmlPanel`) dispatches the standard `ocode:open-file` event
(`OPEN_FILE_EVENT`, dispatched by `openSource` at `UmlPanel.tsx:218` and
`openLine` at `:226`), so it shares the Files-tab path with
chat file links rather than adding a UML-specific opener.

That path had a bug, fixed in the same series: `FileEditor` applied a pending
highlight on one 50 ms timer, Monaco loads its model lazily, so the timer could
fire against an empty or short model and `revealLineInCenter` clamped to line 1.
It now polls every 50 ms until the model's line count covers the target (capped
at 40 attempts, ~2 s), then applies anyway so a non-line highlight still lands
(`web/src/components/Files/FileEditor.tsx:926`). The fix also repairs chat file links carrying `:line`;
see [Chat file links with relative or ~ hrefs silently did
nothing](../gotchas/chat-file-links-silent-noop.md).

## Deferred (recorded in `TODO.md`)

Python analysis is still deferred (chip disabled, tooltip "Python analysis is
not implemented yet", `UmlPanel.tsx:319`); a real TS parser behind a cgo-free
build, elkjs layout, small-model comment generation, call graphs, export,
watch mode, cross-machine view-state sync, and any change to the caps remain
open. Two v1 limits are deliberate: each poll is a full stat-only fingerprint
walk (~0.14 s on 101 packages), and the remote path is verified against a fake
host only — a real `ocode serve --remote` answering `/api/uml` is still
unverified, and a remote host needs the new binary deployed and restarted to
index TS at all.