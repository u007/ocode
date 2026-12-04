import { describe, it, expect, vi, beforeAll } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import EditorTabBar from "./EditorTabBar";

const TABS = [{ id: "a", path: "/proj/src/app.ts", projectRoot: "/proj" }];

function renderBar(tab: (typeof TABS)[number] & { includeInContext?: boolean }) {
  const onToggleInclude = vi.fn();
  render(
    <EditorTabBar
      editorTabs={[tab]}
      activeEditorTabId={tab.id}
      onSelectTab={vi.fn()}
      onCloseTab={vi.fn()}
      onToggleInclude={onToggleInclude}
    />,
  );
  return { onToggleInclude };
}

beforeAll(() => {
  if (!(globalThis as any).PointerEvent) (globalThis as any).PointerEvent = MouseEvent;
  if (!(globalThis as any).ResizeObserver) {
    (globalThis as any).ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

describe("EditorTabBar chat-context checkbox", () => {
  it("shows an opened file as excluded from chat context by default", () => {
    renderBar(TABS[0]);
    expect(
      screen.getByRole("checkbox", { name: /excluded from chat context/i }),
    ).toHaveAttribute("aria-checked", "false");
  });

  it("calls onToggleInclude with the tab id when the checkbox is clicked", () => {
    const { onToggleInclude } = renderBar({ ...TABS[0], includeInContext: false });
    fireEvent.click(screen.getByRole("checkbox", { name: /excluded from chat context/i }));
    expect(onToggleInclude).toHaveBeenCalledWith("a");
  });

  it("shows an opted-in file as checked", () => {
    renderBar({ ...TABS[0], includeInContext: true });
    expect(
      screen.getByRole("checkbox", { name: /included in chat context/i }),
    ).toHaveAttribute("aria-checked", "true");
  });

  it("shows the checkbox for a granted tab and hides it for a foreign-project tab", () => {
    render(
      <EditorTabBar
        editorTabs={[
          { id: "a", path: "/proj/src/app.ts", projectRoot: "/proj" },
          // A granted tab keeps its checkbox: its absolute path reaches the chat.
          { id: "g", path: "notes.md", projectRoot: "/grant" },
          // A non-granted tab of another project has no checkbox.
          { id: "o", path: "/other/x.ts", projectRoot: "/other", hideContextToggle: true },
        ]}
        activeEditorTabId="a"
        onSelectTab={vi.fn()}
        onCloseTab={vi.fn()}
        onToggleInclude={vi.fn()}
      />,
    );
    expect(screen.getAllByRole("checkbox")).toHaveLength(2);
    expect(screen.getByRole("checkbox", { name: /app\.ts/ })).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: /notes\.md/ })).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: /x\.ts/ })).not.toBeInTheDocument();
  });
});
