import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import UmlDiagram from "./UmlDiagram";
import type { UmlIndex } from "../../api/types";

const index: UmlIndex = {
  version: 1,
  root: "/proj",
  generated_at: "2026-12-08T00:00:00Z",
  monorepo: "none",
  packages: [
    { id: "internal/agent", label: "internal/agent", lang: "Go", file_count: 1, symbol_count: 1 },
    { id: "src", label: "src", lang: "TS", file_count: 1, symbol_count: 1 },
  ],
  symbols: [
    {
      id: "internal/agent/agent.go:10:Agent", name: "Agent", kind: "struct", lang: "Go",
      pkg: "internal/agent", file: "internal/agent/agent.go", line: 10, end_line: 20,
    },
    {
      id: "src/a.ts:1:Widget", name: "Widget", kind: "class", lang: "TS",
      pkg: "src", file: "src/a.ts", line: 1, end_line: 3,
    },
  ],
  edges: [],
};

function renderDiagram(over: Partial<React.ComponentProps<typeof UmlDiagram>> = {}) {
  const props: React.ComponentProps<typeof UmlDiagram> = {
    view: "map",
    index,
    zoom: 1,
    pan: { x: 0, y: 0 },
    onViewChange: vi.fn(),
    selectedId: null,
    onSelect: vi.fn(),
    onOpenSource: vi.fn(),
    onOpenLine: vi.fn(),
    onClusterActivate: vi.fn(),
    focusRequest: null,
    ...over,
  };
  const utils = render(<UmlDiagram {...props} />);
  const svg = utils.container.querySelector("svg")!;
  return { ...utils, svg, props };
}

describe("UmlDiagram", () => {
  it("a cluster click still activates after a real pan", () => {
    const { svg, props } = renderDiagram();

    // Pan on empty space beyond the 3px threshold: dragMoved goes true.
    fireEvent.pointerDown(svg, { clientX: 10, clientY: 10, pointerId: 1 });
    fireEvent.pointerMove(svg, { clientX: 60, clientY: 60 });
    fireEvent.pointerUp(svg);

    // The next press lands on a cluster. onPointerDown early-returns for
    // [data-cluster] targets, so dragMoved must have been reset by that
    // press itself — otherwise the click is refused forever.
    const cluster = screen.getByRole("button", { name: /internal\/agent: open class diagram/ });
    fireEvent.pointerDown(cluster, { clientX: 100, clientY: 100, pointerId: 2 });
    fireEvent.click(cluster);
    expect(props.onClusterActivate).toHaveBeenCalledWith("internal/agent");
  });

  it("a plain cluster click activates", () => {
    const { props } = renderDiagram();
    const cluster = screen.getByRole("button", { name: /src: open class diagram/ });
    fireEvent.click(cluster);
    expect(props.onClusterActivate).toHaveBeenCalledWith("src");
  });
});
