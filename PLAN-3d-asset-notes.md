# PLAN-3d-asset-notes: 3D assets editor with positioned notes in the Files tab

## Goal
Open 3D asset files (.glb/.gltf/.obj/.fbx/.stl) in the Files tab file editor with a 3D viewer. Let the user add notes/comments pinned at exact 3D positions in the scene, stored in a sidecar file so they survive reloads and are shareable. Let chat see what was added, including the file path and exact position of one or more notes.

## Scope (in / out)
- In: `model3d` preview kind; Files-tab routing; `Preview/Model3DViewer.tsx` (three.js, orbit controls, raycast hit-to-place note); notes list UI (add/edit/delete, text + type note|comment); sidecar `<asset>.notes.json` storage (schema version + asset size/hash for stale detection); chat handoff through the app-level annotation path (`App.tsx` `chatInputRefs`, copied from ImageViewer/Excel) so the note lands in the right session's composer — never auto-send.
- Out: `.blend` and `.3ds` (no browser loader — stay OS-open fallback); `.gltf` in v1 (references separate `.bin`/texture files a single blob URL can't load; limit v1 to `.glb`, `.stl`, `.obj`, `.fbx`; note limit in TODO.md); live 3D preview pane inside chat (extra scope); real-time collaboration.
- Sidecar visibility: new `*.notes.json` files will show up in the Files tree, git, and the Changes tab. That is intentional (shareable notes), but users will see them — mention it in release notes / TODO.md.

## Part 1 — Kind map + routing
- `web/src/lib/previewKind.ts`: add `model3d` to `PreviewKind` union; map `.glb/.stl/.obj/.fbx` to `model3d` in `kindByExt`; remove those four from `NON_PREVIEWABLE_EXTS` (leave `.blend`, `.3ds`, and `.gltf` — `.gltf` is out of v1 scope). Verify `.gltf`/`.obj`/`.stl` are not caught by another early `return null` around line 183.
- `web/src/components/Files/FileTabContent.tsx`: route `model3d` (preview-only, read-only) to `PreviewSurface` with `kind="model3d"`; add a read-only "3D model" label; no Monaco split needed.
- `web/src/components/Preview/PreviewSurface.tsx`: add `model3d` → lazy `Model3DViewer`.
- Verification: `bun check .` in `web/`; existing `handler_preview_test.go` unchanged; frontend typecheck passes.

## Part 2 — Model3D viewer
- Add `three` (pinned major, e.g. `three@^0`) + `@types/three` to `web/package.json`; import loaders from `three/examples/jsm` (GLTFLoader/OBJLoader/STLLoader/FBXLoader) and `OrbitControls`. Do not add `@react-three/*`.
- `web/src/components/Preview/Model3DViewer.tsx` (new): lazy-load three.js behind `lazy`/`Suspense` like other heavy viewers; load asset bytes via `api.fetchFileRaw(path, projectRoot, projectHost)` → blob URL → three.js loader by extension; OrbitControls; render scene.
- Click/raycast in scene → hit point `[x,y,z]` + surface normal + intersected mesh/node name → open add-note dialog at that position.
- Notes list panel: each entry {id, position, text, type (note|comment), node, updatedAt}; click a note → camera jumps to its position (store optional camera pose); markers drawn in scene at each note position.
- Edit/delete notes; dirty state; save writes sidecar (Part 3).
- Verification: viewer mounts for a .glb; clicking places a note marker; notes persist across re-render.

## Part 3 — Notes sidecar storage
- Notes stored in `<asset>.notes.json` next to the asset (e.g. `model.glb.notes.json`).
- Schema: `{ version: 1, assetSize?: number, assetHash?: string, notes: [ {id, position:[x,y,z], text, type, node, camera?, updatedAt} ] }`.
- Read/write through existing files API (`api.saveFileRaw` or PUT `/api/files/content`); pass `projectRoot`/`projectHost` on every call so remote projects work. Write on add/edit/delete; mark dirty until saved.
- Stale detection: compare stored asset size first (cheap); only hash when sizes match (hashing a large asset in the browser on every open is slow). If size/hash mismatch, flag notes "possibly stale — positions may not match the current model" instead of deleting.
- Verification: sidecar created on first note; reopening asset shows notes; changing asset bytes flags stale without removing notes.

## Part 4 — Chat handoff
- Reuse the app-level annotation path: `App.tsx:1812` sends annotations to the right session tab through `chatInputRefs` (copy how ImageViewer/Excel send annotations), NOT `ChatInput.addAnnotation` directly.
- Note → chat: compose text like `Note on models/car.glb at [1.2, -0.4, 3.1] (node: chassis): "check weld here"`; optionally attach a screenshot of the viewer; hand to composer via the app-level path; user sends manually (never auto-send).
- Verification: `ChatInput.annotation.test.tsx` AND `App.annotation.test.tsx` still pass / extended; note text appears in composer.

## Validation
- `cd web && bun check .` (or the repo's frontend typecheck/lint) after each part.
- Existing `web/src/components/Chat/ChatInput.annotation.test.tsx` passes; extend `App.annotation.test.tsx` for the app-level annotation path.
- Manual: open a .glb in Files tab, place 2+ notes, confirm markers + list, reopen, confirm notes persist; send a note to chat, confirm text shows file + position.
- Real-browser check: run the viewer on the private-port setup from memory, send a screenshot to chat confirming the 3D scene + note markers render.
- No server changes needed (sidecar via existing files API); `go build ./... && go vet ./...` only if server files touched (they aren't).
