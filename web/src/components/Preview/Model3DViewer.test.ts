import { describe, expect, it } from "vitest";
import * as THREE from "three";
import { loadModel, movedBeyondClickSlop, parseNotesSidecar, type NotesSidecar } from "./Model3DViewer";

describe("movedBeyondClickSlop", () => {
  it("treats a click that did not move as a click", () => {
    expect(movedBeyondClickSlop({ x: 100, y: 100 }, { x: 100, y: 100 })).toBe(false);
  });

  it("treats a small jitter within the slop as a click", () => {
    expect(movedBeyondClickSlop({ x: 100, y: 100 }, { x: 103, y: 104 })).toBe(false);
  });

  it("treats a move of more than 5px as an orbit drag", () => {
    expect(movedBeyondClickSlop({ x: 100, y: 100 }, { x: 110, y: 100 })).toBe(true);
    expect(movedBeyondClickSlop({ x: 100, y: 100 }, { x: 104, y: 104 })).toBe(true);
  });

  it("treats a click with no recorded pointerdown as a click", () => {
    expect(movedBeyondClickSlop(null, { x: 500, y: 500 })).toBe(false);
  });
});

describe("parseNotesSidecar", () => {
  it("parses a valid sidecar with notes", () => {
    const sidecar: NotesSidecar = {
      version: 1,
      assetSize: 12345,
      notes: [
        { id: "n1", position: [1, 2, 3], text: "check weld", type: "note", updatedAt: "2026-01-01T00:00:00Z" },
      ],
    };
    const parsed = parseNotesSidecar(JSON.stringify(sidecar));
    expect(parsed.version).toBe(1);
    expect(parsed.assetSize).toBe(12345);
    expect(parsed.notes).toHaveLength(1);
    expect(parsed.notes[0].text).toBe("check weld");
    expect(parsed.notes[0].position).toEqual([1, 2, 3]);
  });

  it("parses a valid sidecar with an empty notes array", () => {
    const parsed = parseNotesSidecar(JSON.stringify({ version: 1, notes: [] }));
    expect(parsed.notes).toEqual([]);
  });

  it("throws on invalid JSON", () => {
    expect(() => parseNotesSidecar("{ not valid json ")).toThrow();
  });

  it("throws when the parsed value is not an object", () => {
    expect(() => parseNotesSidecar(JSON.stringify([1, 2, 3]))).toThrow();
  });

  it("throws when `notes` is missing", () => {
    expect(() => parseNotesSidecar(JSON.stringify({ version: 1 }))).toThrow();
  });

  it("throws when `notes` is not an array", () => {
    expect(() => parseNotesSidecar(JSON.stringify({ version: 1, notes: "nope" }))).toThrow();
  });
});

describe("loadModel", () => {
  // A binary `.obj` (compiled object file) or any non-model bytes must not
  // produce a silently blank scene: either the loader rejects, or the result
  // has no geometry so the viewer's empty-geometry guard shows an error.
  it("rejects garbage bytes for .glb", async () => {
    const garbage = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]).buffer;
    await expect(loadModel(garbage, ".glb")).rejects.toBeTruthy();
  });

  it("yields no geometry for garbage bytes parsed as .obj", async () => {
    const garbage = new TextEncoder().encode("\u0000\u0001 not an obj file \u0002\u0003").buffer;
    const model = await loadModel(garbage, ".obj");
    expect(new THREE.Box3().setFromObject(model).isEmpty()).toBe(true);
  });

  it("rejects an unsupported extension", async () => {
    await expect(loadModel(new ArrayBuffer(8), ".xyz")).rejects.toThrow(/Unsupported/);
  });
});
