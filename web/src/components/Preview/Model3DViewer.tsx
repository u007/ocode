import { useCallback, useEffect, useRef, useState } from "react";
import * as THREE from "three";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";
import { OBJLoader } from "three/addons/loaders/OBJLoader.js";
import { STLLoader } from "three/addons/loaders/STLLoader.js";
import { FBXLoader } from "three/addons/loaders/FBXLoader.js";
import { OrbitControls } from "three/addons/controls/OrbitControls.js";
import { api } from "../../api/client";
import { cn } from "../../lib/utils";
import { useProjectState } from "../../stores/projectStore";
import { Button } from "../ui/button";
import { dispatchBrowserAnnotation } from "../Browser/annotation";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "../ui/dialog";
import { Input } from "../ui/input";
import { Plus, Trash2, Edit2, MessageCircle, Pin } from "lucide-react";

type NoteType = "note" | "comment";

export interface Note {
  id: string;
  position: [number, number, number];
  text: string;
  type: NoteType;
  node?: string;
  camera?: { position: [number, number, number]; target: [number, number, number] };
  updatedAt: string;
}

export interface NotesSidecar {
  version: number;
  assetSize?: number;
  notes: Note[];
}

interface Model3DViewerProps {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  /** Live-refresh revision from PreviewSurface: bumped when the file changes on
   *  disk, so the scene reloads instead of showing stale geometry. */
  revision?: number;
}

const SIDECAR_SUFFIX = ".notes.json";
const SCHEMA_VERSION = 1;

function newNoteId() {
  return `${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;
}

function emptyNote(position: [number, number, number], node?: string): Note {
  return {
    id: newNoteId(),
    position,
    text: "",
    type: "note",
    node,
    updatedAt: new Date().toISOString(),
  };
}

/** Pixels a pointer may travel between pointerdown and click before the gesture
 *  counts as an orbit drag instead of a click that places a note. */
export const CLICK_SLOP_PX = 5;

/** True when the pointer moved far enough between pointerdown and click that the
 *  click must be ignored (it is the tail of an orbit drag). A click with no
 *  recorded pointerdown is treated as a plain click. */
export function movedBeyondClickSlop(
  down: { x: number; y: number } | null,
  up: { x: number; y: number },
  slopPx: number = CLICK_SLOP_PX,
): boolean {
  if (!down) return false;
  return Math.hypot(up.x - down.x, up.y - down.y) > slopPx;
}

function extOf(path: string) {
  const base = path.slice(Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1);
  const dot = base.lastIndexOf(".");
  return dot <= 0 ? "" : base.slice(dot).toLowerCase();
}

async function loadGLTF(data: ArrayBuffer): Promise<THREE.Group> {
  const gltf = await new GLTFLoader().parseAsync(data, "");
  return gltf.scene;
}

function loadOBJ(data: ArrayBuffer): Promise<THREE.Group> {
  return Promise.resolve(new OBJLoader().parse(new TextDecoder().decode(data)) as THREE.Group);
}

function loadSTL(data: ArrayBuffer): Promise<THREE.Mesh> {
  return Promise.resolve(
    new THREE.Mesh(new STLLoader().parse(data), new THREE.MeshStandardMaterial({ color: 0x888888, roughness: 0.6 })),
  );
}

function loadFBX(data: ArrayBuffer): Promise<THREE.Group> {
  return Promise.resolve(new FBXLoader().parse(data, "") as THREE.Group);
}

export async function loadModel(data: ArrayBuffer, ext: string): Promise<THREE.Object3D> {
  switch (ext) {
    case ".glb":
      return loadGLTF(data);
    case ".obj":
      return loadOBJ(data);
    case ".stl":
      return loadSTL(data);
    case ".fbx":
      return loadFBX(data);
    default:
      throw new Error(`Unsupported 3D format: ${ext}`);
  }
}

/**
 * Parses and validates a notes sidecar file. Throws on invalid JSON or an
 * unexpected shape so the caller can distinguish "no sidecar yet" (404) from a
 * genuinely corrupt sidecar.
 */
export function parseNotesSidecar(text: string): NotesSidecar {
  const parsed: unknown = JSON.parse(text);
  if (!parsed || typeof parsed !== "object" || !Array.isArray((parsed as NotesSidecar).notes)) {
    throw new Error("sidecar has invalid shape");
  }
  return parsed as NotesSidecar;
}

export default function Model3DViewer({ path, projectRoot, projectHost, revision }: Model3DViewerProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const sceneRef = useRef<THREE.Scene | null>(null);
  const cameraRef = useRef<THREE.PerspectiveCamera | null>(null);
  const rendererRef = useRef<THREE.WebGLRenderer | null>(null);
  const controlsRef = useRef<any>(null);
  const raycasterRef = useRef(new THREE.Raycaster());
  const mouseRef = useRef(new THREE.Vector2());
  const markersRef = useRef<THREE.Sprite[]>([]);
  const assetSizeRef = useRef<number | null>(null);
  const onClickRef = useRef<((e: MouseEvent) => void) | null>(null);
  const resizeListenerRef = useRef<(() => void) | null>(null);
  // Where the current pointer gesture started; used to tell an orbit drag from a click.
  const pointerDownRef = useRef<{ x: number; y: number } | null>(null);
  // Notes as they were last loaded from or successfully saved to the sidecar.
  // Discard restores this snapshot, so unsaved edits are dropped, not kept.
  const savedNotesRef = useRef<Note[]>([]);

  const [notes, setNotes] = useState<Note[]>([]);
  const [dirty, setDirty] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const [openNote, setOpenNote] = useState<Note | null>(null);
  const [sidecarReadError, setSidecarReadError] = useState<Error | null>(null);

  const sidecarPath = `${path}${SIDECAR_SUFFIX}`;

  // ── Chat handoff (app-level annotation path) ───────────────────────────
  const { activeTabId } = useProjectState();
  const chatStateKey = activeTabId ? `side:chat:${activeTabId}` : null;
  const [sendError, setSendError] = useState<string | null>(null);

  const sendNoteToChat = useCallback(
    (note: Note) => {
      if (!chatStateKey) {
        setSendError("No chat session is open to receive the note.");
        return;
      }
      const fileName = path.split("/").pop() ?? path;
      const text = `Note on ${fileName} at [${note.position.join(", ")}]${note.node ? ` (node: ${note.node})` : ""}: "${note.text}"`;
      const accepted = dispatchBrowserAnnotation({ stateKey: chatStateKey, text, image: null });
      if (!accepted) {
        setSendError("No open chat composer accepted the note. Open a chat in this project and try again.");
      } else {
        setSendError(null);
      }
    },
    [chatStateKey, path],
  );

  // ── Load asset + sidecar, init three.js scene ──────────────────────────
  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    let raf = 0;
    const init = async () => {
      try {
        setLoading(true);
        setError(null);
        // Asset is required; sidecar is optional (404 = no notes yet). Any other
        // sidecar read error is surfaced and blocks saving so we never overwrite
        // existing notes with an empty list.
        let assetBuf: ArrayBuffer;
        try {
          assetBuf = await api.fetchFileRaw(path, projectRoot, projectHost, controller.signal);
        } catch (e) {
          throw new Error(`Failed to load model "${path}": ${e instanceof Error ? e.message : String(e)}`);
        }
        if (cancelled) return;

        // The sidecar is a JSON text file, so it reads/writes through the TEXT
        // content endpoint (the raw endpoint only serves allowlisted binary
        // previews and rejects `.json`). A missing sidecar is a 404 "file not
        // found"; any other error is surfaced and blocks saving so we never
        // overwrite existing notes with an empty list.
        // shortcut: "no notes yet" is detected by matching the 404 wording
        // because `getFileContent` throws a plain Error without the status code;
        // if the server's wording changes, a missing sidecar reads as a real
        // error and saving is blocked until reload. Upgrade by surfacing the
        // status code (or a `checkFileAccess`-style probe).
        let sidecarContent: string | null = null;
        let sidecarErr: Error | null = null;
        let storedNotes: Note[] = [];
        try {
          const res = await api.getFileContent(sidecarPath, projectRoot, projectHost);
          sidecarContent = res.content;
        } catch (e) {
          const err = e instanceof Error ? e : new Error(String(e));
          if (/not found|404/i.test(err.message)) {
            sidecarContent = null; // sidecar doesn't exist yet — that's fine
          } else {
            sidecarErr = err; // real problem — surface it, block saving
          }
        }
        if (cancelled) return;

        if (sidecarErr) {
          setSidecarReadError(sidecarErr);
          console.error(`[Model3DViewer] failed to read notes sidecar ${sidecarPath}:`, sidecarErr);
        } else if (sidecarContent !== null) {
          try {
            const sidecar = parseNotesSidecar(sidecarContent);
            storedNotes = sidecar.notes;
            setStale(sidecar.assetSize !== undefined && sidecar.assetSize !== assetBuf.byteLength);
            assetSizeRef.current = assetBuf.byteLength;
            setNotes(storedNotes);
          } catch (e) {
            const err = e instanceof Error ? e : new Error(String(e));
            setSidecarReadError(err);
            console.error(`[Model3DViewer] failed to parse notes sidecar ${sidecarPath}:`, err);
          }
        } else {
          assetSizeRef.current = assetBuf.byteLength;
        }
        savedNotesRef.current = storedNotes;

        const container = containerRef.current;
        if (!container) return;
        const ext = extOf(path);
        const model = await loadModel(assetBuf, ext);
        if (cancelled) return;
        // A binary `.obj` (compiled object file) or an empty/unsupported model
        // parses to a group with no geometry — surface that as an error instead
        // of a blank canvas.
        if (new THREE.Box3().setFromObject(model).isEmpty()) {
          throw new Error("The model has no renderable geometry (unsupported or empty file).");
        }

        const scene = new THREE.Scene();
        scene.background = new THREE.Color(0x0f0f11);
        scene.add(model);

        // Lights
        const ambient = new THREE.AmbientLight(0xffffff, 0.5);
        scene.add(ambient);
        const dir = new THREE.DirectionalLight(0xffffff, 1.2);
        dir.position.set(5, 10, 7);
        scene.add(dir);

        const camera = new THREE.PerspectiveCamera(45, container.clientWidth / container.clientHeight, 0.1, 1000);
        sceneRef.current = scene;
        cameraRef.current = camera;

        const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true });
        renderer.setSize(container.clientWidth, container.clientHeight);
        renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
        container.appendChild(renderer.domElement);
        rendererRef.current = renderer;

        const controls = new OrbitControls(camera, renderer.domElement);
        controls.enableDamping = true;
        controls.dampingFactor = 0.05;
        controlsRef.current = controls;

        // Resize listener (set up here, after the renderer exists, so it never
        // runs before the renderer is ready and never fires after cleanup).
        const onResize = () => {
          if (!cameraRef.current || !rendererRef.current || !containerRef.current) return;
          const rect = containerRef.current.getBoundingClientRect();
          cameraRef.current.aspect = rect.width / rect.height;
          cameraRef.current.updateProjectionMatrix();
          rendererRef.current.setSize(rect.width, rect.height);
        };
        window.addEventListener("resize", onResize);
        const ro = new ResizeObserver(onResize);
        if (containerRef.current) {
          ro.observe(containerRef.current);
        }
        resizeListenerRef.current = () => {
          window.removeEventListener("resize", onResize);
          ro.disconnect();
        };

        // Frame camera to the model
        const box = new THREE.Box3().setFromObject(model);
        const center = box.getCenter(new THREE.Vector3());
        const size = box.getSize(new THREE.Vector3());
        const maxDim = Math.max(size.x, size.y, size.z) || 2;
        const dist = maxDim * 2.5;
        camera.position.set(center.x + dist * 0.6, center.y + dist * 0.6, center.z + dist);
        camera.lookAt(center);
        controls.target.copy(center);
        controls.update();

        // Existing note markers
        storedNotes.forEach((n) => addMarker(n));

        // Click → raycast → place note
        onClickRef.current = (e: MouseEvent) => {
          // OrbitControls fires a click after every drag; only a click that
          // stayed put places a note.
          const down = pointerDownRef.current;
          pointerDownRef.current = null;
          if (movedBeyondClickSlop(down, { x: e.clientX, y: e.clientY })) return;
          if (!sceneRef.current || !cameraRef.current || !containerRef.current) return;
          const rect = containerRef.current.getBoundingClientRect();
          mouseRef.current.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
          mouseRef.current.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;
          raycasterRef.current.setFromCamera(mouseRef.current, cameraRef.current);
          const hits = raycasterRef.current.intersectObjects(sceneRef.current.children, true);
          if (!hits.length) return;
          const hit = hits[0];
          const pos = hit.point.toArray() as [number, number, number];
          setOpenNote(emptyNote(pos, hit.object.name || undefined));
        };
        containerRef.current?.removeEventListener("click", onClickRef.current);
        containerRef.current?.addEventListener("click", onClickRef.current);

        raf = requestAnimationFrame(function loop() {
          controls.update();
          renderer.render(scene, camera);
          raf = requestAnimationFrame(loop);
        });
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      } finally {
        if (!cancelled) setLoading(false);
      }
    };
    init();
    return () => {
      cancelled = true;
      controller.abort();
      cancelAnimationFrame(raf);
      if (resizeListenerRef.current) {
        resizeListenerRef.current();
        resizeListenerRef.current = null;
      }
      if (onClickRef.current) {
        containerRef.current?.removeEventListener("click", onClickRef.current);
      }
      const controls = controlsRef.current;
      if (controls) {
        controls.dispose();
        controlsRef.current = null;
      }
      const renderer = rendererRef.current;
      if (renderer) {
        // Dispose every geometry and material in the scene so GPU memory is
        // freed when the preview closes (tab switches, etc.).
        const scene = sceneRef.current;
        if (scene) {
          scene.traverse((object) => {
            if (object.type === "Mesh") {
              const mesh = object as THREE.Mesh;
              mesh.geometry.dispose();
              const material = mesh.material;
              if (Array.isArray(material)) {
                material.forEach((m) => m.dispose());
              } else if (material) {
                material.dispose();
              }
            }
          });
          // Dispose note markers (sprites use a shared material).
          markersRef.current.forEach((m) => {
            scene.remove(m);
            m.material.dispose();
          });
          markersRef.current = [];
          spriteMaterial.current?.dispose();
          spriteMaterial.current = null;
        }
        renderer.dispose();
        renderer.domElement.remove();
      }
      sceneRef.current = null;
      cameraRef.current = null;
      rendererRef.current = null;
    };
  }, [path, projectRoot, projectHost, revision]);

  // ── Marker helpers ─────────────────────────────────────────────────────
  const spriteMaterial = useRef<THREE.SpriteMaterial | null>(null);

  const addMarker = useCallback(
    (note: Note) => {
      const scene = sceneRef.current;
      if (!scene) return;
      if (!spriteMaterial.current) {
        spriteMaterial.current = new THREE.SpriteMaterial({
          color: note.type === "comment" ? 0xef4444 : 0x22c37e,
          transparent: true,
          opacity: 0.85,
        });
      }
      const sprite = new THREE.Sprite(spriteMaterial.current);
      sprite.position.set(note.position[0], note.position[1], note.position[2]);
      sprite.scale.set(0.35, 0.35, 1);
      scene.add(sprite);
      markersRef.current.push(sprite);
    },
    [],
  );

  // Re-render markers when notes change (positions can move on edit).
  useEffect(() => {
    markersRef.current.forEach((m) => sceneRef.current?.remove(m));
    markersRef.current = [];
    notes.forEach(addMarker);
  }, [notes, addMarker]);

  // ── Sidecar persistence ────────────────────────────────────────────────
  const saveNotes = useCallback(async () => {
    if (sidecarReadError) {
      throw new Error(`Cannot save notes: previous read of ${sidecarPath} failed (${sidecarReadError.message}). Reload to retry.`);
    }
    const toSave = notes;
    const sidecar: NotesSidecar = {
      version: SCHEMA_VERSION,
      assetSize: assetSizeRef.current ?? undefined,
      notes: toSave,
    };
    await api.saveFileContent(sidecarPath, JSON.stringify(sidecar), projectRoot, undefined, undefined, projectHost);
    savedNotesRef.current = toSave;
    setDirty(false);
  }, [sidecarPath, notes, projectRoot, projectHost, sidecarReadError]);

  const discardNotes = useCallback(() => {
    setNotes(savedNotesRef.current);
    setDirty(false);
    setOpenNote(null);
  }, []);

  const addNote = useCallback(
    (note: Note) => {
      setNotes((prev) => [...prev, note]);
      setDirty(true);
    },
    [],
  );

  const updateNote = useCallback(
    (id: string, patch: Partial<Note>) => {
      setNotes((prev) =>
        prev.map((n) => (n.id === id ? { ...n, ...patch, updatedAt: new Date().toISOString() } : n)),
      );
      setDirty(true);
    },
    [],
  );

  const deleteNote = useCallback(
    (id: string) => {
      setNotes((prev) => prev.filter((n) => n.id !== id));
      setDirty(true);
    },
    [],
  );

  // ── Dialog: add / edit note ────────────────────────────────────────────
  const [draftType, setDraftType] = useState<NoteType>("note");
  const [draftText, setDraftText] = useState("");

  useEffect(() => {
    if (openNote) {
      setDraftText(openNote.text);
      setDraftType(openNote.type);
    }
  }, [openNote]);

  const handleSave = useCallback(() => {
    if (!openNote) return;
    const exists = notes.some((n) => n.id === openNote.id);
    if (exists) {
      updateNote(openNote.id, { text: draftText, type: draftType });
    } else {
      const note: Note = { ...openNote, text: draftText, type: draftType, updatedAt: new Date().toISOString() };
      addNote(note);
    }
    setOpenNote(null);
  }, [openNote, draftText, draftType, notes, updateNote, addNote]);

  // ── Jump camera to a note ──────────────────────────────────────────────
  const focusNote = useCallback(
    (note: Note) => {
      const camera = cameraRef.current;
      const controls = controlsRef.current;
      if (!camera || !controls) return;
      const [x, y, z] = note.position;
      camera.position.set(x + 2, y + 2, z + 5);
      camera.lookAt(x, y, z);
      controls.target.set(x, y, z);
      controls.update();
    },
    [],
  );

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Toolbar */}
      <div className="flex shrink-0 items-center gap-2 border-b border-border bg-muted/40 px-3 py-2 text-xs">
        <span className="mr-auto truncate">{path.split("/").pop() ?? path}</span>
        {stale && (
          <span className="flex items-center gap-1 rounded border border-destructive/30 bg-destructive/5 px-2 py-0.5 text-[10px] text-destructive">
            Notes may be stale — the model changed since they were saved
          </span>
        )}
        {sidecarReadError && (
          <span className="flex items-center gap-1 rounded border border-destructive/30 bg-destructive/5 px-2 py-0.5 text-[10px] text-destructive" title={sidecarReadError.message}>
            Notes unavailable — {sidecarReadError.message}
          </span>
        )}
        <div className="flex items-center gap-2">
          <Button size="sm" onClick={() => setOpenNote(emptyNote([0, 0, 0]))} disabled={!sceneRef.current}>
            <Plus className="h-3.5 w-3.5" /> Add note at origin
          </Button>
          {dirty && (
            <Button size="sm" onClick={saveNotes} disabled={!dirty}>
              Save notes
            </Button>
          )}
          {dirty && <Button size="sm" variant="outline" onClick={discardNotes}>Discard</Button>}
        </div>
      </div>

      {/* 3D scene */}
      <div
        ref={containerRef}
        className="flex-1 min-h-0 relative bg-background"
        onContextMenu={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          pointerDownRef.current = { x: e.clientX, y: e.clientY };
        }}
      >
        {loading && !error && (
          <div className="absolute inset-0 flex items-center justify-center text-xs text-muted-foreground pointer-events-none">
            Loading 3D model…
          </div>
        )}
        {error && (
          <div className="absolute inset-0 flex flex-col items-center justify-center p-4 text-center text-sm text-destructive">
            <p className="mb-2">Failed to load 3D model</p>
            <p className="text-muted-foreground break-words">{error}</p>
          </div>
        )}
        {stale && !loading && !error && (
          <div className="absolute inset-0 flex items-center justify-center bg-black/40 backdrop-blur-sm z-10 pointer-events-none">
            <span className="text-white font-medium">Model changed — note positions may no longer match</span>
          </div>
        )}
      </div>

      {/* Notes list */}
      <div className="flex-none border-t border-border bg-muted/20 h-48 overflow-y-auto p-2 text-xs">
        <div className="flex items-center justify-between mb-1">
          <span className="font-medium text-foreground">Notes ({notes.length})</span>
          <span className="text-muted-foreground">click to jump to position</span>
        </div>
        {sendError && (
          <div className="mb-1 rounded border border-destructive/30 bg-destructive/5 px-2 py-1 text-[10px] text-destructive">
            {sendError}
          </div>
        )}
        {notes.length === 0 ? (
          <p className="text-muted-foreground text-center mt-6">No notes yet. Click the model to place one.</p>
        ) : (
          <div className="space-y-1.5">
            {notes.map((note) => {
              const typeColor = note.type === "comment" ? "text-destructive" : "text-emerald-700";
              const TypeIcon = note.type === "comment" ? MessageCircle : Pin;
              return (
                <div
                  key={note.id}
                  className={cn(
                    "flex items-center gap-1.5 rounded border p-1.5 cursor-pointer hover:bg-accent transition-colors",
                    dirty ? "border-destructive/40" : "border-border",
                  )}
                  onClick={() => focusNote(note)}
                  title={note.text}
                >
                  <TypeIcon className={`h-3 w-3 ${typeColor}`} />
                  <span className={`truncate ${typeColor} font-medium`}>{note.node ?? note.position.join(", ")}</span>
                  <span className="ml-auto truncate max-w-[140px] text-muted-foreground">{note.text}</span>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={(e) => {
                      e.stopPropagation();
                      setOpenNote(note);
                    }}
                    aria-label="Edit note"
                  >
                    <Edit2 className="h-3 w-3" />
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={(e) => {
                      e.stopPropagation();
                      void sendNoteToChat(note);
                    }}
                    aria-label="Send note to chat"
                  >
                    Chat
                  </Button>
                  <Button
                    size="sm"
                    variant="destructive"
                    onClick={(e) => {
                      e.stopPropagation();
                      deleteNote(note.id);
                    }}
                    aria-label="Delete note"
                  >
                    <Trash2 className="h-3 w-3" />
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Add/edit dialog */}
      <Dialog open={!!openNote} onOpenChange={(open) => { if (!open) setOpenNote(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{openNote && notes.some((n) => n.id === openNote.id) ? "Edit note" : "Add note"}</DialogTitle>
            <DialogDescription>
              Position [{openNote?.position.join(", ") ?? "—"}]{openNote?.node ? ` · node: ${openNote.node}` : ""}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <div className="flex items-center gap-2">
              <span className="text-sm text-muted-foreground">Type</span>
              <Input
                value={draftType}
                onChange={(e) => setDraftType(e.target.value as NoteType)}
                className="w-24"
              />
            </div>
            <textarea
              value={draftText}
              onChange={(e: React.ChangeEvent<HTMLTextAreaElement>) => setDraftText(e.target.value)}
              placeholder="Your note or comment…"
              className="h-24 w-full border border-input bg-background rounded px-2 py-1 text-sm focus:outline-none focus:ring-1 focus:ring-ring disabled:cursor-not-allowed disabled:opacity-50"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setOpenNote(null)}>
              Cancel
            </Button>
            <Button onClick={handleSave} disabled={!draftText.trim()}>
              Save
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
