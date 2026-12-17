import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import InputHistorySidebar, { MAX_RAIL_TICKS } from "./InputHistorySidebar";

const items = [
  { input: "earlier ask", messageIndex: 0 },
  { input: "latest ask", messageIndex: 1 },
];

describe("InputHistorySidebar", () => {
  it("renders nothing when there are no inputs", () => {
    const { container } = render(<InputHistorySidebar items={[]} onJump={vi.fn()} />);
    expect(container.firstChild).toBeNull();
  });

  it("renders one clickable row per input with the full text in the tooltip", () => {
    render(<InputHistorySidebar items={items} onJump={vi.fn()} />);
    const rows = screen.getAllByRole("button", { name: /earlier ask|latest ask/ });
    expect(rows).toHaveLength(2);
    expect(screen.getByTitle("earlier ask")).toBeInTheDocument();
    expect(screen.getByTitle("latest ask")).toBeInTheDocument();
  });

  it("marks the newest tick bright and older ticks muted", () => {
    render(<InputHistorySidebar items={items} onJump={vi.fn()} />);
    expect(screen.getByTitle("Current input")).toHaveClass("bg-foreground");
    expect(screen.getByTitle("Earlier input (1)")).toHaveClass("bg-muted-foreground");
  });

  it("exposes an accessible name on the rail button", () => {
    render(<InputHistorySidebar items={items} onJump={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Show input history" })).toBeInTheDocument();
  });

  it("keyboard focus lands on the rail and it is reachable via Tab", () => {
    render(<InputHistorySidebar items={items} onJump={vi.fn()} />);
    const rail = screen.getByRole("button", { name: "Show input history" });
    // The rail is a real focusable button with no negative tabIndex.
    expect(rail.getAttribute("tabindex")).not.toBe("-1");
    rail.focus();
    expect(document.activeElement).toBe(rail);
    // The rail sits inside the shared `group` root that contains the popover list,
    // so focusing it can open the list via group-focus-within.
    expect(rail.closest('[class*="group"]')).not.toBeNull();
  });

  it("caps the rail ticks at MAX_RAIL_TICKS but keeps every input in the list", () => {
    const many = Array.from({ length: 10 }, (_, i) => ({
      input: `ask ${i}`,
      messageIndex: i,
    }));
    render(<InputHistorySidebar items={many} onJump={vi.fn()} />);
    const railButton = screen.getByRole("button", { name: "Show input history" });
    const ticks = within(railButton).getAllByTitle(/Earlier input|Current input/);
    expect(ticks).toHaveLength(MAX_RAIL_TICKS);
    // every input still appears in the list
    expect(screen.getAllByTitle(/^ask /)).toHaveLength(10);
  });

  it("keeps the list hidden until hovered: no clicks, no selection block", () => {
    const { container } = render(<InputHistorySidebar items={items} onJump={vi.fn()} />);
    const list = container.querySelector(".invisible.pointer-events-none.opacity-0");
    expect(list).not.toBeNull();
    expect(list).toHaveClass("group-hover:visible");
    expect(list).toHaveClass("group-hover:opacity-100");
    expect(list).toHaveClass("group-hover:pointer-events-auto");
    expect(list).toHaveClass("group-focus-within:visible");
    expect(list).toHaveClass("group-focus-within:opacity-100");
    expect(list).toHaveClass("group-focus-within:pointer-events-auto");
  });

  it("calls onJump with the matching message index when a row is clicked", () => {
    const onJump = vi.fn();
    render(<InputHistorySidebar items={items} onJump={onJump} />);
    fireEvent.click(screen.getByTitle("earlier ask"));
    expect(onJump).toHaveBeenCalledWith(0);
    fireEvent.click(screen.getByTitle("latest ask"));
    expect(onJump).toHaveBeenCalledWith(1);
  });

  it("blurs the clicked row so the list closes after a click", () => {
    const onJump = vi.fn();
    render(<InputHistorySidebar items={items} onJump={onJump} />);
    const row = screen.getByTitle("earlier ask");
    row.focus();
    expect(document.activeElement).toBe(row);
    fireEvent.click(row);
    expect(onJump).toHaveBeenCalledWith(0);
    expect(document.activeElement).not.toBe(row);
  });
});
