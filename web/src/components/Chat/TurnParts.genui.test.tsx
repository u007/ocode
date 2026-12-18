import { render as rtlRender, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { describe, expect, it } from "vitest";
import { ToolBlock } from "./TurnParts";
import { ChatDisplayTestProvider } from "./chatDisplayTestUtils";
import { UI_ASK_HOOK_RUNNING, UI_RENDER_OK } from "./genui/toolArgs";

function render(ui: ReactElement) {
  return rtlRender(<ChatDisplayTestProvider>{ui}</ChatDisplayTestProvider>);
}

const renderArgs = JSON.stringify({
  title: "Status",
  spec: { root: "t", elements: { t: { type: "Heading", props: { text: "Inline card" }, children: [] } } },
});

describe("ToolBlock with ui_render", () => {
  it("renders the spec inline once Go accepted it", () => {
    render(<ToolBlock tool="ui_render" command={renderArgs} output={UI_RENDER_OK} />);
    expect(screen.getByRole("heading", { name: "Inline card" })).toBeTruthy();
  });

  it("renders no card for a rejected or still-streaming ui_render", () => {
    const { unmount } = render(
      <ToolBlock tool="ui_render" command={renderArgs} output="ui_render: spec is 90000 bytes; the limit is 65536" />,
    );
    expect(screen.queryByRole("heading", { name: "Inline card" })).toBeNull();
    unmount();
    render(<ToolBlock tool="ui_render" command='{"spec": {"root"' />);
    expect(screen.queryByRole("heading", { name: "Inline card" })).toBeNull();
  });
});

describe("ToolBlock with ui_ask", () => {
  it("never shows the raw pending sentinel", () => {
    const sentinel = 'QUESTION_PROMPT:\n[{"kind":"ui","header":"Form","options":[]}]\n\nWAITING_FOR_USER_RESPONSE';
    const { container } = render(<ToolBlock tool="ui_ask" command="{}" output={sentinel} />);
    expect(container.textContent ?? "").not.toContain("QUESTION_PROMPT");
    expect(container.textContent ?? "").not.toContain("WAITING_FOR_USER_RESPONSE");
  });

  it("shows the answered result read-only", () => {
    const output = JSON.stringify({ answers: { "/form/name": "Ada" }, hook: { ok: true, output: "Booked" } });
    render(<ToolBlock tool="ui_ask" command="{}" output={output} />);
    expect(screen.getByText("Submitted form")).toBeTruthy();
    expect(screen.getByText("Ada")).toBeTruthy();
    expect(screen.getByText("Booked")).toBeTruthy();
  });

  it("shows the interim hook-running state", () => {
    render(<ToolBlock tool="ui_ask" command="{}" output={UI_ASK_HOOK_RUNNING} />);
    expect(screen.getByText("Submitted. The answer hook is running.")).toBeTruthy();
  });
});
