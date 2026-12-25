import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Tabs } from "@/components/ui/tabs";
import TopTabs from "@/components/Layout/TopTabs";

vi.mock("@/components/Layout/SyncStatusWidget", () => ({ default: () => null }));
vi.mock("@/components/Layout/PortMapsWidget", () => ({ default: () => null }));
vi.mock("@/components/Pulse/PulseAssistantWindow", () => ({ AssistantToggleButton: () => null }));
vi.mock("@/stores/projectStore", () => ({
  findTabForSession: () => undefined,
  useProjectState: () => ({
    state: { activeProject: { path: "/proj", name: "proj" }, projects: [], tabsByProject: {} },
  }),
}));
vi.mock("@/hooks/useRemoteHostStatus", () => ({
  useRemoteHostStatus: () => ({ status: null }),
}));
vi.mock("@/components/Terminal/terminalPersistence", () => ({
  loadProjectTerminals: () => ({ terminals: [] }),
}));
vi.mock("@/api/client", () => ({
  api: { getGitStatus: vi.fn().mockResolvedValue({ staged_files: [], changed_files: [] }) },
}));
vi.mock("@/lib/eventBus", () => ({
  eventBus: { on: () => () => {} },
}));

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", ResizeObserverStub);
});

describe("Mobile top-level tab", () => {
  it("renders a Mobile tab that selects the mobile view", () => {
    const onTabSelect = vi.fn();
    render(
      <Tabs value="sessions" onValueChange={onTabSelect}>
        <TopTabs activeTab="sessions" onTabSelect={onTabSelect} />
      </Tabs>,
    );
    const mobileTab = screen.getByRole("tab", { name: /Mobile/ });
    expect(mobileTab).toBeInTheDocument();
    fireEvent.mouseDown(mobileTab, { button: 0, ctrlKey: false });
    expect(onTabSelect).toHaveBeenCalledWith("mobile");
  });

  it("marks the Mobile tab active when activeTab is mobile", () => {
    render(
      <Tabs value="mobile" onValueChange={() => {}}>
        <TopTabs activeTab="mobile" onTabSelect={() => {}} />
      </Tabs>,
    );
    expect(screen.getByRole("tab", { name: /Mobile/ })).toHaveAttribute("data-state", "active");
  });
});
