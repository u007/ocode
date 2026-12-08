import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import UmlPanel from "./UmlPanel";
import { OPEN_FILE_EVENT } from "../../lib/fileLinks";
import type { UmlIndex, UmlResponse } from "../../api/types";
import { saveUmlViewState, umlViewStateKey } from "./umlViewState";

const index: UmlIndex = {
  version: 1,
  root: "/proj",
  generated_at: "2026-11-18T00:00:00Z",
  monorepo: "none",
  packages: [
    { id: "internal/agent", label: "internal/agent", lang: "Go", file_count: 1, symbol_count: 2 },
  ],
  symbols: [
    {
      id: "internal/agent/agent.go:10:Agent", name: "Agent", kind: "struct", lang: "Go",
      pkg: "internal/agent", file: "internal/agent/agent.go", line: 10, end_line: 40,
      doc: "Agent is the core coding agent.",
      sig: "struct { provider LLMClient }",
      members: [{ kind: "field", name: "provider", sig: "LLMClient" }],
    },
    {
      id: "internal/agent/client.go:20:LLMClient", name: "LLMClient", kind: "interface", lang: "Go",
      pkg: "internal/agent", file: "internal/agent/client.go", line: 20, end_line: 30,
      doc: "LLMClient abstracts chat completions.",
      members: [{ kind: "method", name: "Chat", sig: "func(ctx, msgs) (*Response, error)" }],
    },
  ],
  edges: [],
};

function stubFetchSequence(...bodies: (() => UmlResponse | object)[]) {
  let call = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => {
      const next = bodies[Math.min(call++, bodies.length - 1)];
      const body = next();
      const text = JSON.stringify(body);
      const status = (body as { state?: string }).state === "indexing" ? 202 : 200;
      return { ok: status < 300, status, statusText: "", headers: new Headers(), text: async () => text, json: async () => JSON.parse(text) } as Response;
    }),
  );
}

describe("UmlPanel", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useRealTimers();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("polls through 202 and renders symbols when ready", async () => {
    stubFetchSequence(() => ({ state: "indexing" }), () => ({ state: "ready", index }));
    render(<UmlPanel projectRoot="/proj" sessionId="s1" embedded={false} />);
    expect(screen.getByText(/Indexing sources/i)).toBeTruthy();
    await waitFor(() => expect(screen.getByText("Agent")).toBeTruthy(), { timeout: 3000 });
    expect(screen.getByText("LLMClient")).toBeTruthy();
  });

  it("lists results and jumps to source via ocode:open-file", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    const seen: { path?: string; line?: number }[] = [];
    window.addEventListener(OPEN_FILE_EVENT, (e: Event) => {
      const d = (e as CustomEvent).detail as { path: string; line?: number };
      seen.push({ path: d.path, line: d.line });
    });
    render(<UmlPanel projectRoot="/proj" sessionId="s1" embedded={false} />);
    await waitFor(() => expect(screen.getByText("Agent")).toBeTruthy());
    fireEvent.click(screen.getByText("Agent"));
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
    fireEvent.click(screen.getByText(/Open in editor at line 10/));
    expect(seen).toEqual([{ path: "/proj/internal/agent/agent.go", line: 10 }]);
  });

  it("widens a pre-TS restored kinds filter so TS classes appear in the list", async () => {
    // Saved state from before TS existed: kinds lack class/enum/type.
    const key = umlViewStateKey(undefined, "/proj", "s1");
    saveUmlViewState(key, {
      view: "map", zoom: 1, panX: 0, panY: 0, selectedId: null, query: "",
      langs: ["Go"], kinds: ["struct", "interface", "func", "method"], pkg: "all",
    });
    const idx: UmlIndex = {
      version: 1, root: "/proj", generated_at: "2026-12-08T00:00:00Z", monorepo: "none",
      packages: [{ id: "src", label: "src", lang: "TS", file_count: 1, symbol_count: 1 }],
      symbols: [
        { id: "src/a.ts:1:Widget", name: "Widget", kind: "class", lang: "TS", pkg: "src", file: "src/a.ts", line: 1, end_line: 3 },
      ],
      edges: [],
    };
    stubFetchSequence(() => ({ state: "ready", index: idx }));
    render(<UmlPanel projectRoot="/proj" sessionId="s1" embedded={false} />);
    await waitFor(() => expect(screen.getByText("Widget")).toBeTruthy(), { timeout: 3000 });
  });

  it("collapses the symbol list in embedded mode and expands on toggle", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    render(<UmlPanel projectRoot="/proj" sessionId="s1" embedded />);
    await waitFor(() => expect(screen.getByText(/0 import edges/)).toBeTruthy());
    expect(screen.queryByLabelText("Search symbols")).toBeNull();
    fireEvent.click(screen.getByLabelText("Toggle symbol list"));
    expect(screen.getByLabelText("Search symbols")).toBeTruthy();
  });

  it("focuses a class/method from initialFocus", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "internal/agent/client.go", line: 20, nonce: 1 }}
      />,
    );
    // The inspector (non-embedded) shows the resolved symbol.
    await waitFor(() => expect(screen.getByText(/Open in editor at line 20/)).toBeTruthy());
  });

  it("defers initialFocus until the index is ready, then applies once per nonce", async () => {
    stubFetchSequence(() => ({ state: "indexing" }), () => ({ state: "ready", index }));
    const focus = (file: string, line: number, nonce: number) => (
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file, line, nonce }}
      />
    );
    const { rerender } = render(focus("internal/agent/client.go", 20, 1));
    // While indexing, nothing is selected yet.
    expect(screen.queryByText(/Open in editor at line 20/)).toBeNull();
    // Once ready, the requested symbol is focused.
    await waitFor(() => expect(screen.getByText(/Open in editor at line 20/)).toBeTruthy(), { timeout: 3000 });
    // A new nonce focuses a different symbol.
    rerender(focus("internal/agent/agent.go", 10, 2));
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy(), { timeout: 3000 });
    // Re-rendering with the SAME nonce does not refocus (still Agent).
    rerender(focus("internal/agent/agent.go", 10, 2));
    expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy();
  });

  it("file-only initialFocus picks the lowest-line symbol in the file", async () => {
    const two: UmlIndex = {
      ...index,
      symbols: [
        { id: "a.go:20:B", name: "B", kind: "struct", lang: "Go", pkg: ".", file: "a.go", line: 20, end_line: 25 },
        { id: "a.go:5:A", name: "A", kind: "struct", lang: "Go", pkg: ".", file: "a.go", line: 5, end_line: 10 },
      ],
    };
    stubFetchSequence(() => ({ state: "ready", index: two }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "a.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/Open in editor at line 5/)).toBeTruthy());
  });

  it("shows a notice for an unresolvable initialFocus and does not loop", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "missing.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/no UML symbols in missing.go/)).toBeTruthy());
  });

  it("file-only focus skips a leading function and picks the first struct", async () => {
    const idx: UmlIndex = {
      ...index,
      symbols: [
        { id: "a.go:5:helper", name: "helper", kind: "func", lang: "Go", pkg: ".", file: "a.go", line: 5, end_line: 7 },
        { id: "a.go:10:Widget", name: "Widget", kind: "struct", lang: "Go", pkg: ".", file: "a.go", line: 10, end_line: 20 },
      ],
    };
    stubFetchSequence(() => ({ state: "ready", index: idx }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "a.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
  });

  it("file-only focus with only functions shows the notice and does not loop", async () => {
    const idx: UmlIndex = {
      ...index,
      symbols: [
        { id: "a.go:5:helper", name: "helper", kind: "func", lang: "Go", pkg: ".", file: "a.go", line: 5, end_line: 7 },
      ],
    };
    stubFetchSequence(() => ({ state: "ready", index: idx }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "a.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/no UML symbols in a.go/)).toBeTruthy());
  });

  it("focus switches from the package map to the class diagram", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "internal/agent/agent.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
    const classTab = [...document.querySelectorAll('[role="tab"]')].find(
      (t) => t.textContent.trim() === "Class diagram",
    );
    expect(classTab?.getAttribute("aria-selected")).toBe("true");
  });

  it("focus clears a kind filter that hides the target", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    const { rerender } = render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "internal/agent/agent.go", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
    const structChip = () => screen.getByRole("button", { name: "struct" });
    // Hide structs via the kind filter.
    fireEvent.click(structChip());
    expect(structChip().className).not.toContain("58a6ff");
    // A new focus request must clear the filter (struct active again).
    rerender(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "internal/agent/agent.go", nonce: 2 }}
      />,
    );
    await waitFor(() => expect(structChip().className).toContain("58a6ff"));
  });

  it("file+line on a method focuses its receiver struct", async () => {
    const idx: UmlIndex = {
      ...index,
      symbols: [
        { id: "a.go:10:Widget", name: "Widget", kind: "struct", lang: "Go", pkg: ".", file: "a.go", line: 10, end_line: 30 },
        { id: "a.go:20:Do", name: "Do", kind: "method", receiver: "Widget", lang: "Go", pkg: ".", file: "a.go", line: 20, end_line: 25 },
      ],
    };
    stubFetchSequence(() => ({ state: "ready", index: idx }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "a.go", line: 20, nonce: 1 }}
      />,
    );
    // The method's receiver struct (Widget, line 10) is focused.
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
  });

  it("focus widens the language filter for a non-Go target", async () => {
    const idx: UmlIndex = {
      ...index,
      symbols: [
        { id: "a.ts:10:Widget", name: "Widget", kind: "struct", lang: "TS", pkg: ".", file: "a.ts", line: 10, end_line: 20 },
      ],
    };
    stubFetchSequence(() => ({ state: "ready", index: idx }));
    render(
      <UmlPanel
        projectRoot="/proj"
        sessionId="s1"
        embedded={false}
        initialFocus={{ file: "a.ts", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByText(/Open in editor at line 10/)).toBeTruthy());
    // The TS language chip is now active (default filter is Go only).
    expect(screen.getByRole("button", { name: "TS" }).className).toContain("58a6ff");
  });

  it("filters the list by query", async () => {
    stubFetchSequence(() => ({ state: "ready", index }));
    render(<UmlPanel projectRoot="/proj" sessionId="s1" embedded={false} />);
    await waitFor(() => expect(screen.getByText("Agent")).toBeTruthy());
    // "LLMClient" also matches Agent's signature field (provider LLMClient),
    // so filter on a doc word only LLMClient carries.
    fireEvent.change(screen.getByLabelText("Search symbols"), { target: { value: "chat completions" } });
    expect(screen.queryByText("Agent")).toBeNull();
    expect(screen.getByText("LLMClient")).toBeTruthy();
  });
});
