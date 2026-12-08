import { beforeAll, describe, expect, it } from "vitest";
import { SimplePagedScreenReaderStrategy } from "monaco-editor/esm/vs/editor/browser/controller/editContext/screenReaderUtils.js";
import { fixWebKitBackwardSelectionKeystroke } from "./monacoSelectionPatch";

beforeAll(() => fixWebKitBackwardSelectionKeystroke());

// The selection fields `fromEditorSelection` reads. Monaco's own `Selection`
// reports direction 1 for a right-to-left selection (anchor after the caret).
function selection(startColumn: number, endColumn: number, direction: 0 | 1) {
  return {
    startLineNumber: 1,
    startColumn,
    endLineNumber: 1,
    endColumn,
    getDirection: () => direction,
  };
}

// The smallest model `fromEditorSelection` needs for a single-line document
// with `trimLongText` off.
function singleLineModel(text: string) {
  const toOffset = (line: number, column: number) => (line === 1 ? column - 1 : text.length);
  return {
    getLineCount: () => 1,
    getLineMaxColumn: () => text.length + 1,
    getValueLengthInRange: () => 0,
    modifyPosition: () => null,
    getValueInRange: (range: {
      startLineNumber: number;
      startColumn: number;
      endLineNumber: number;
      endColumn: number;
    }) => text.slice(toOffset(range.startLineNumber, range.startColumn), toOffset(range.endLineNumber, range.endColumn)),
  };
}

function stateFor(testSelection: ReturnType<typeof selection>) {
  const strategy = new SimplePagedScreenReaderStrategy();
  return strategy.fromEditorSelection(singleLineModel("Foo"), testSelection, 10, false);
}

describe("SimplePagedScreenReaderStrategy offsets", () => {
  it("writes ordered offsets for a backward selection", () => {
    // Anchor at the end, caret at the start: direction is right-to-left.
    const state = stateFor(selection(1, 4, 1));
    expect(state.value).toBe("Foo");
    expect(state.selectionStart).toBe(0);
    expect(state.selectionEnd).toBe(3);
  });

  it("writes ordered offsets for a forward selection", () => {
    const state = stateFor(selection(1, 4, 0));
    expect(state.selectionStart).toBe(0);
    expect(state.selectionEnd).toBe(3);
  });
});
