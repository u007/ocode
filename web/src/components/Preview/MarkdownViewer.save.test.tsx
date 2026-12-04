// Markdown "Edit as text" saves like the text preview: Cmd/Ctrl+S with the
// editor focused PUTs the file with the expected hash, and read mode never
// captures the shortcut. jsdom cannot send a real Monaco keypress, so the fake
// editor exposes `hasTextFocus()` and the test dispatches a window keydown.
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
  onChange: null as null | ((v: string) => void),
  onEditorMount: null as null | ((ed: unknown) => void),
  saveFileContent: vi.fn().mockResolvedValue({ path: "/notes.md", saved: true }),
}));

vi.mock("../../api/client", () => ({
  api: {
    getFileContent: vi.fn().mockResolvedValue({ content: "", is_binary: false }),
    saveFileContent: mocks.saveFileContent,
  },
}));
vi.mock("../Files/FileEditor", () => ({
  default: (props: { onChange?: (v: string) => void; onEditorMount?: (ed: unknown) => void }) => {
    mocks.onChange = props.onChange ?? null;
    mocks.onEditorMount = props.onEditorMount ?? null;
    return null;
  },
}));
vi.mock("./MermaidViewer", () => ({ default: () => null }));

import MarkdownViewer from "./MarkdownViewer";
import { api } from "../../api/client";
import { hashContent } from "../Files/editorTabsPersistence";

const SOURCE = "# Notes\n\nbody\n";

function fakeEditor(hasFocus: boolean) {
  return { hasTextFocus: () => hasFocus, getModel: () => null };
}

/** Dispatches Cmd+S on the window and returns the event, so a test can read defaultPrevented. */
function pressCmdS(): KeyboardEvent {
  const ev = new KeyboardEvent("keydown", { key: "s", metaKey: true, cancelable: true });
  window.dispatchEvent(ev);
  return ev;
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  mocks.onChange = null;
  mocks.onEditorMount = null;
});

describe("MarkdownViewer edit-as-text Cmd/Ctrl+S", () => {
  it("saves the Markdown file with the expected hash when the editor has focus", async () => {
    vi.mocked(api.getFileContent).mockResolvedValueOnce({ content: SOURCE, is_binary: true });
    render(<MarkdownViewer path="/notes.md" onOpenFile={() => {}} />);
    fireEvent.click(await screen.findByRole("button", { name: "Edit as text" }));
    await waitFor(() => expect(mocks.onEditorMount).not.toBeNull());
    mocks.onEditorMount?.(fakeEditor(true));
    act(() => mocks.onChange?.("# Notes\n\nbody edited\n"));
    await waitFor(() => expect(screen.getByText("Unsaved changes")).toBeInTheDocument());

    const ev = pressCmdS();

    await waitFor(() => expect(mocks.saveFileContent).toHaveBeenCalledTimes(1));
    const args = mocks.saveFileContent.mock.calls[0];
    expect(args[0]).toBe("/notes.md");
    expect(args[1]).toBe("# Notes\n\nbody edited\n");
    expect(args[3]).toBe(hashContent(SOURCE));
    expect(ev.defaultPrevented).toBe(true);
  });

  it("read mode does not save and does not capture Cmd/Ctrl+S", async () => {
    vi.mocked(api.getFileContent).mockResolvedValueOnce({ content: SOURCE, is_binary: false });
    render(<MarkdownViewer path="/notes.md" onOpenFile={() => {}} />);
    await screen.findByRole("heading", { name: "Notes" });
    expect(mocks.onEditorMount).toBeNull();

    const ev = pressCmdS();

    expect(ev.defaultPrevented).toBe(false);
    expect(mocks.saveFileContent).not.toHaveBeenCalled();
  });
});
