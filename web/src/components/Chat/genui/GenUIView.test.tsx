import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { GenUIView } from "./GenUIView";
import { OPEN_URL_EVENT, type OpenURLDetail } from "@/lib/externalLinks";
import { UIAskAnswerBlock } from "./GenUIAskResult";
import { UI_ASK_HOOK_RUNNING } from "./toolArgs";

const card = {
  root: "root",
  elements: {
    root: { type: "Card", props: { title: "Status" }, children: ["ok", "link"] },
    ok: { type: "Text", props: { text: "All systems nominal" }, children: [] },
    link: { type: "Link", props: { label: "Open docs", url: "https://example.com/docs" }, children: [] },
  },
};

describe("GenUIView", () => {
  afterEach(() => vi.restoreAllMocks());

  it("renders a valid spec", () => {
    render(<GenUIView spec={card} mode="view" />);
    expect(screen.getByText("Status")).toBeTruthy();
    expect(screen.getByText("All systems nominal")).toBeTruthy();
  });

  it("renders an error card with the reason for an invalid spec, never a blank view", () => {
    render(<GenUIView spec={{ root: "t", elements: { t: { type: "Table", props: {} } } }} mode="view" />);
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Could not show this UI.");
    expect(alert.textContent).toContain('unknown component "Table"');
  });

  it("open_link goes through the URL chooser, carrying the url", () => {
    const seen: OpenURLDetail[] = [];
    const chooser = (event: Event) => {
      seen.push((event as CustomEvent<OpenURLDetail>).detail);
      event.preventDefault();
    };
    window.addEventListener(OPEN_URL_EVENT, chooser);
    try {
      render(<GenUIView spec={card} mode="view" />);
      fireEvent.click(screen.getByRole("button", { name: "Open docs" }));
      expect(seen).toEqual([{ url: "https://example.com/docs" }]);
    } finally {
      window.removeEventListener(OPEN_URL_EVENT, chooser);
    }
  });

  it("view mode disables inputs and submit buttons", () => {
    const form = {
      root: "root",
      elements: {
        root: { type: "Stack", props: {}, children: ["name", "send"] },
        name: { type: "TextField", props: { value: { $bindState: "/n" } }, children: [] },
        send: { type: "Button", props: { label: "Send" }, on: { press: { action: "submit" } }, children: [] },
      },
      state: { n: "x" },
    };
    render(<GenUIView spec={form} mode="view" />);
    expect(screen.getByRole("textbox")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  });
});

describe("UIAskAnswerBlock", () => {
  it("shows the submitted values and the hook output", () => {
    const output = JSON.stringify({
      answers: { "/form/name": "Ada", "/agree": true },
      hook: { ok: true, output: "Booked room 4" },
    });
    render(<UIAskAnswerBlock output={output} />);
    expect(screen.getByText("Submitted form")).toBeTruthy();
    expect(screen.getByText("/form/name")).toBeTruthy();
    expect(screen.getByText("Ada")).toBeTruthy();
    expect(screen.getByText("true")).toBeTruthy();
    expect(screen.getByText("Booked room 4")).toBeTruthy();
  });

  it("renders the hook result_spec read-only", () => {
    const output = JSON.stringify({
      answers: {},
      hook: { ok: true, result_spec: { root: "t", elements: { t: { type: "Heading", props: { text: "Confirmed" }, children: [] } } } },
    });
    render(<UIAskAnswerBlock output={output} />);
    expect(screen.getByRole("heading", { name: "Confirmed" })).toBeTruthy();
  });

  it("shows the hook error", () => {
    const output = JSON.stringify({ answers: {}, hook: { ok: false, error: "hook \"book\" exited with code 2" } });
    render(<UIAskAnswerBlock output={output} />);
    expect(screen.getByText(/Hook failed: hook "book" exited with code 2/)).toBeTruthy();
  });

  it("shows the interim hook-running state", () => {
    render(<UIAskAnswerBlock output={UI_ASK_HOOK_RUNNING} />);
    expect(screen.getByText("Submitted. The answer hook is running.")).toBeTruthy();
  });
});
