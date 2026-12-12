import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { api } from "../../api/client";
import Model3DViewer from "./Model3DViewer";

// The viewer reads only activeTabId (chat handoff) from the project store; the
// real provider would start network calls on mount.
vi.mock("../../stores/projectStore", () => ({
  useProjectState: () => ({ activeTabId: null }),
}));

// Real component logic runs in jsdom; only the WebGL surface is replaced. The
// fake renderer does nothing, and the raycaster still works because the mocked
// container reports a real size (see beforeEach).
vi.mock("three", async (importOriginal) => {
  const actual = await importOriginal<typeof import("three")>();
  class FakeRenderer {
    domElement = document.createElement("canvas");
    setSize() {}
    setPixelRatio() {}
    // The real render() refreshes the camera's world matrix; the raycaster reads it.
    render(_scene: unknown, camera: { updateMatrixWorld(): void }) {
      camera.updateMatrixWorld();
    }
    dispose() {}
  }
  return { ...actual, WebGLRenderer: FakeRenderer };
});

vi.mock("three/addons/loaders/GLTFLoader.js", async () => {
  const THREE = await import("three");
  return {
    GLTFLoader: class {
      async parseAsync() {
        const group = new THREE.Group();
        group.add(new THREE.Mesh(new THREE.BoxGeometry(1, 1, 1), new THREE.MeshBasicMaterial()));
        return { scene: group };
      }
    },
  };
});

vi.mock("three/addons/controls/OrbitControls.js", () => ({
  OrbitControls: class {
    target = { copy() {}, set() {} };
    enableDamping = false;
    dampingFactor = 0;
    update() {}
    dispose() {}
  },
}));

const MODEL = "/m/a.glb";
const SIDECAR = "/m/a.glb.notes.json";

let files: Record<string, string>;

function note(id: string, text: string) {
  return { id, position: [0, 0, 0] as [number, number, number], text, type: "note", updatedAt: "2026-01-01T00:00:00Z" };
}

async function renderLoaded(path = MODEL) {
  const utils = render(<Model3DViewer path={path} projectRoot="/proj" />);
  await waitFor(() => expect(screen.queryByText("Loading 3D model…")).toBeNull());
  // Let the render loop run once so the camera's world matrix is current for raycasts.
  await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
  return utils;
}

async function addNoteViaDialog(text: string) {
  fireEvent.click(screen.getByRole("button", { name: "Add note at origin" }));
  fireEvent.change(screen.getByPlaceholderText("Your note or comment…"), { target: { value: text } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
}

beforeEach(() => {
  files = {};
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  // A real size so the raycaster has a non-degenerate viewport (jsdom reports 0).
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(400);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(300);
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({
    left: 0, top: 0, right: 400, bottom: 300, width: 400, height: 300, x: 0, y: 0, toJSON() {},
  } as DOMRect);
  vi.spyOn(api, "fetchFileRaw").mockResolvedValue(new ArrayBuffer(16));
  vi.spyOn(api, "getFileContent").mockImplementation(async (p: string) => {
    if (p in files) return { content: files[p], is_binary: false };
    throw new Error("File not found");
  });
  vi.spyOn(api, "saveFileContent").mockResolvedValue(undefined as never);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Model3DViewer notes: Discard", () => {
  it("restores the last-loaded notes, not an empty list or the unsaved edits", async () => {
    files[SIDECAR] = JSON.stringify({ version: 1, notes: [note("n1", "alpha")] });
    await renderLoaded();
    await screen.findByText("Notes (1)");

    fireEvent.click(screen.getByRole("button", { name: "Delete note" }));
    expect(screen.getByText("Notes (0)")).toBeDefined();

    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    await screen.findByText("Notes (1)");
    expect(screen.queryByRole("button", { name: "Discard" })).toBeNull();
  });

  it("restores the last-saved snapshot after a save, not the load-time notes", async () => {
    files[SIDECAR] = JSON.stringify({ version: 1, notes: [note("n1", "alpha")] });
    await renderLoaded();
    await screen.findByText("Notes (1)");

    await addNoteViaDialog("beta");
    await screen.findByText("Notes (2)");
    fireEvent.click(screen.getByRole("button", { name: "Save notes" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Save notes" })).toBeNull());
    const saveSpy = vi.mocked(api.saveFileContent);
    expect(saveSpy).toHaveBeenCalledTimes(1);
    const saved = JSON.parse(saveSpy.mock.calls[0][1] as string);
    expect(saved.notes).toHaveLength(2);

    fireEvent.click(screen.getAllByRole("button", { name: "Delete note" })[0]);
    expect(screen.getByText("Notes (1)")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    await screen.findByText("Notes (2)");
  });

  it("closes an open note dialog when discarding", async () => {
    files[SIDECAR] = JSON.stringify({ version: 1, notes: [note("n1", "alpha")] });
    await renderLoaded();
    await screen.findByText("Notes (1)");

    fireEvent.click(screen.getByRole("button", { name: "Delete note" }));
    fireEvent.click(screen.getByRole("button", { name: "Add note at origin" }));
    expect(await screen.findByRole("dialog")).toBeDefined();

    // The open dialog marks the toolbar aria-hidden, so query it explicitly.
    fireEvent.click(screen.getByRole("button", { name: "Discard", hidden: true }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await screen.findByText("Notes (1)");
  });
});

describe("Model3DViewer orbit drag", () => {
  function dispatchPointerDown(target: Element, x: number, y: number) {
    target.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: x, clientY: y }));
  }

  it("does not open the add-note dialog when a drag ends in a click", async () => {
    await renderLoaded();
    const viewport = document.querySelector("div.flex-1.min-h-0") as HTMLElement;
    expect(viewport).not.toBeNull();

    // Press off-centre, release on the model centre: a drag that would hit the
    // model if the click were not discarded.
    dispatchPointerDown(viewport, 100, 150);
    fireEvent.click(viewport, { clientX: 200, clientY: 150 });

    // The click handler is a native listener, so its state update lands after a
    // macrotask; wait one before asserting that no dialog opened.
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("opens the add-note dialog for a click that did not move", async () => {
    await renderLoaded();
    const viewport = document.querySelector("div.flex-1.min-h-0") as HTMLElement;

    dispatchPointerDown(viewport, 200, 150);
    fireEvent.click(viewport, { clientX: 200, clientY: 150 });

    expect(await screen.findByRole("dialog")).toBeDefined();
    expect(screen.getByText("Add note")).toBeDefined();
  });
});
