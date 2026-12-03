import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { tabLoadKey } from "@/hooks/useKeyedLoad";
import SessionSubTabs from "./SessionSubTabs";

const activeTab: { id: string; projectPath: string; activeSubTab: "chat" | "preview" } = {
  id: "session-a",
  projectPath: "/project",
  activeSubTab: "chat",
};

vi.mock("../../stores/projectStore", () => ({
  // resolveSessionHost (useSessionHost.ts) imports this directly, so the
  // real implementation runs against the stub state in these tests.
  findTabForSession: () => undefined,
  useProjectState: () => ({
    tabs: [activeTab],
    activeTabId: activeTab.id,
    dispatch: vi.fn(),
  }),
}));
vi.mock("../../stores/chatStore", () => ({
  getSessionSlice: vi.fn(() => ({})),
  useChatSelector: vi.fn(() => ({})),
}));
vi.mock("@/hooks/useSessionHost", () => ({
  resolveSessionHost: () => undefined,
}));

describe("SessionSubTabs loading indicators", () => {
  it("marks the Changes sub-tab busy from its session-specific key", () => {
    const key = tabLoadKey(undefined, "/project", "session-a:changes");
    render(<SessionSubTabs loadingStates={new Map([[key, { phase: "refresh" }]])} />);
    const changes = screen.getByRole("button", { name: /Changes/ });
    expect(changes).toHaveAttribute("aria-busy", "true");
    expect(changes).toHaveTextContent("Loading Changes");
  });

  beforeEach(() => {
    activeTab.activeSubTab = "chat";
  });

  it("no longer renders the DB sub-tab (DB is a project-level tab now)", () => {
    render(<SessionSubTabs />);
    expect(screen.queryByRole("button", { name: /^DB$/ })).toBeNull();
    // The remaining session sub-tabs are unchanged.
    expect(screen.getByRole("button", { name: /UML/ })).toBeTruthy();
  });

  it("has no Preview sub-tab (the preview is its own top-strip tab)", () => {
    render(<SessionSubTabs />);
    expect(screen.queryByRole("button", { name: /Preview/ })).toBeNull();
  });

  it("renders nothing while the session's preview tab is focused", () => {
    activeTab.activeSubTab = "preview";
    const { container } = render(<SessionSubTabs />);
    expect(container.firstChild).toBeNull();
  });
});
