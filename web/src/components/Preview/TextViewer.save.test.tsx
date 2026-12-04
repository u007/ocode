// Cmd/Ctrl+S in the preview's Monaco editor must save the previewed file, and
// must NOT leak to the app-level handler (which only saves Files editor tabs).
// jsdom cannot send a real Monaco keypress, so the fake editor exposes
// `hasTextFocus()` and the test dispatches a window keydown the capture-phase
// listener reads.
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
  onChange: null as null | ((v: string) => void),
  onEditorMount: null as null | ((ed: unknown) => void),
  content: null as null | string,
  saveFileContent: vi.fn().mockResolvedValue({ path: "/notes.txt", saved: true }),
}));

vi.mock("../../api/client", () => ({
  api: {
    getFileContent: vi.fn().mockResolvedValue({ content: "line1\nline2", is_binary: false }),
    saveFileContent: mocks.saveFileContent,
  },
}));
vi.mock("../Files/FileEditor", () => ({
  default: (props: {
    content: string;
    onChange?: (v: string) => void;
    onEditorMount?: (ed: unknown) => void;
  }) => {
    mocks.onChange = props.onChange ?? null;
    mocks.onEditorMount = props.onEditorMount ?? null;
    mocks.content = props.content;
    return null;
  },
}));

import { api } from "../../api/client";
import { hashContent } from "../Files/editorTabsPersistence";
import TextViewer from "./TextViewer";

function fakeEditor(hasFocus: boolean) {
  return { hasTextFocus: () => hasFocus, hasWidgetFocus: () => false, getModel: () => null };
}

function pressCmdS() {
  window.dispatchEvent(new KeyboardEvent("keydown", { key: "s", metaKey: true, cancelable: true }));
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  mocks.onChange = null;
  mocks.onEditorMount = null;
  mocks.content = null;
});

describe("TextViewer Cmd/Ctrl+S", () => {
  it("saves the draft when the preview editor has focus and is dirty", async () => {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));
    mocks.onChange?.("line1\nline2 edited");
    // Let the re-render run so saveRef.current closes over dirty=true.
    await waitFor(() => expect(screen.getByText("Unsaved changes")).toBeInTheDocument());

    pressCmdS();

    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
    expect(mocks.saveFileContent.mock.calls[0][0]).toBe("/notes.txt");
    expect(mocks.saveFileContent.mock.calls[0][1]).toBe("line1\nline2 edited");
  });

  it("saves the draft when focus is in an editor widget such as the find box", async () => {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.({ hasTextFocus: () => false, hasWidgetFocus: () => true, getModel: () => null });
    mocks.onChange?.("line1\nline2 edited");
    await waitFor(() => expect(screen.getByText("Unsaved changes")).toBeInTheDocument());

    pressCmdS();

    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
  });

  it("does not save when the preview editor does not have focus", async () => {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(false));
    act(() => mocks.onChange?.("line1\nline2 edited"));

    pressCmdS();

    expect(mocks.saveFileContent).not.toHaveBeenCalled();
  });

  it("does not write when the buffer is clean", async () => {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));

    pressCmdS();

    expect(mocks.saveFileContent).not.toHaveBeenCalled();
  });

  it("keeps keystrokes typed during an in-flight save in the draft and dirty", async () => {
    let resolveSave: (v: unknown) => void = () => {};
    mocks.saveFileContent.mockImplementationOnce(
      () => new Promise((resolve) => (resolveSave = resolve)),
    );
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));
    act(() => mocks.onChange?.("line1\nline2 v1"));

    act(() => pressCmdS());
    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
    expect(mocks.saveFileContent.mock.calls[0][1]).toBe("line1\nline2 v1");

    // Typed while the PUT is still pending.
    act(() => mocks.onChange?.("line1\nline2 v12"));
    await act(async () => resolveSave({ path: "/notes.txt", saved: true }));

    expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
    // The draft still holds the newer text: a fresh save sends it.
    act(() => pressCmdS());
    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(2));
    expect(mocks.saveFileContent.mock.calls[1][1]).toBe("line1\nline2 v12");
  });

  it("stops a focused dirty Cmd+S from reaching bubble-phase window listeners", async () => {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));
    act(() => mocks.onChange?.("line1\nline2 edited"));
    await waitFor(() => expect(screen.getByText("Unsaved changes")).toBeInTheDocument());

    const bubbleSpy = vi.fn();
    window.addEventListener("keydown", bubbleSpy);
    try {
      const event = new KeyboardEvent("keydown", { key: "s", metaKey: true, cancelable: true });
      act(() => {
        window.dispatchEvent(event);
      });
      // Only the preview's capture-phase listener calls preventDefault, so this also proves it ran.
      expect(event.defaultPrevented).toBe(true);
      expect(bubbleSpy).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("keydown", bubbleSpy);
    }
    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
  });
});
describe("TextViewer save base hash and 409 conflict", () => {
  async function dirtyPreview(text: string) {
    render(<TextViewer path="/notes.txt" />);
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));
    act(() => mocks.onChange?.(text));
    await waitFor(() => expect(screen.getByText("Unsaved changes")).toBeInTheDocument());
  }

  it("sends the hash of the loaded text as expected_hash", async () => {
    await dirtyPreview("line1\nline2 edited");

    act(() => pressCmdS());

    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
    expect(mocks.saveFileContent.mock.calls[0][3]).toBe(hashContent("line1\nline2"));
  });

  it("a 409 conflict shows an error, keeps the buffer dirty, and offers reload", async () => {
    mocks.saveFileContent.mockRejectedValueOnce(
      Object.assign(new Error("file has changed on disk"), { status: 409 }),
    );
    await dirtyPreview("line1\nline2 edited");

    act(() => pressCmdS());

    await waitFor(() =>
      expect(screen.getByText("File changed on disk. Save refused; your edits are kept.")).toBeInTheDocument(),
    );
    expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).not.toBeDisabled();
    expect(screen.getByRole("button", { name: "Reload from disk" })).toBeInTheDocument();
    expect(mocks.saveFileContent).toHaveBeenCalledTimes(1);
  });

  it("Reload from disk replaces the draft with the disk text and clears the buffer", async () => {
    mocks.saveFileContent.mockRejectedValueOnce(
      Object.assign(new Error("file has changed on disk"), { status: 409 }),
    );
    await dirtyPreview("line1\nline2 edited");
    // Queued after the initial load, so it answers only the reload's read.
    vi.mocked(api.getFileContent).mockResolvedValueOnce({ content: "disk v2", is_binary: false });
    act(() => pressCmdS());
    await waitFor(() => expect(screen.getByRole("button", { name: "Reload from disk" })).toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: "Reload from disk" }));

    await waitFor(() => expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument());
    expect(mocks.content).toBe("disk v2");
    expect(screen.queryByRole("button", { name: "Reload from disk" })).not.toBeInTheDocument();
  });
});
