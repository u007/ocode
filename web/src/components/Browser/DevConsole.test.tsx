import { act, render, screen, fireEvent } from "@testing-library/react";
import { afterEach, describe, it, expect, vi } from "vitest";
import { DevConsole } from "./DevConsole";

const copyTextToClipboard = vi.hoisted(() => vi.fn(async (_text: string) => true));
vi.mock("../../lib/clipboard", () => ({ copyTextToClipboard }));

const consoleEvents = [
  { level: "log", text: "hello world", ts: 1 },
  { level: "error", text: "boom failure", ts: 2 },
  { level: "warn", text: "careful now", ts: 3 },
  { level: "info", text: "fyi detail", ts: 4 },
  { level: "debug", text: "trace detail", ts: 5 },
];
const networkEvents = [
  { requestId: "req-1", method: "GET", url: "https://a.dev/x", status: 200, durationMs: 12, ts: 1 },
];

describe("DevConsole", () => {
  const base = {
    consoleEvents,
    networkEvents,
    responseBodies: {},
    perfMetrics: {},
    perfRecording: true,
    perfAvailable: true,
    onClearConsole: vi.fn(),
    onClearNetwork: vi.fn(),
    onClearPerformance: vi.fn(),
    onTogglePerfRecording: vi.fn(),
    onRequestBody: vi.fn(),
  };

  it("starts collapsed and expands on toggle", () => {
    render(<DevConsole {...base} />);
    expect(screen.queryByText(/hello world/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Expand console"));
    expect(screen.getByText(/hello world/)).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Collapse console"));
    expect(screen.queryByText(/hello world/)).not.toBeInTheDocument();
  });

  it("filters console entries", () => {
    render(<DevConsole {...base} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    expect(screen.getByText(/hello world/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Filter"), { target: { value: "boom" } });
    expect(screen.queryByText(/hello world/)).not.toBeInTheDocument();
    expect(screen.getByText(/boom failure/)).toBeInTheDocument();
  });

  it("shows every level by default and toggles one level off", () => {
    render(<DevConsole {...base} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    for (const text of ["hello world", "boom failure", "careful now", "fyi detail", "trace detail"]) {
      expect(screen.getByText(new RegExp(text))).toBeInTheDocument();
    }
    const warnChip = screen.getByLabelText("Show warnings");
    expect(warnChip).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(warnChip);
    expect(warnChip).toHaveAttribute("aria-pressed", "false");
    expect(screen.queryByText(/careful now/)).not.toBeInTheDocument();
    expect(screen.getByText(/boom failure/)).toBeInTheDocument();
    // Re-enabling restores the row.
    fireEvent.click(warnChip);
    expect(screen.getByText(/careful now/)).toBeInTheDocument();
  });

  it("combines level toggles with the text filter", () => {
    render(<DevConsole {...base} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByLabelText("Show errors"));
    fireEvent.change(screen.getByLabelText("Filter"), { target: { value: "detail" } });
    expect(screen.queryByText(/boom failure/)).not.toBeInTheDocument();
    expect(screen.getByText(/fyi detail/)).toBeInTheDocument();
    expect(screen.getByText(/trace detail/)).toBeInTheDocument();
    expect(screen.queryByText(/hello world/)).not.toBeInTheDocument();
  });

  it("says no messages match when every level is toggled off", () => {
    render(<DevConsole {...base} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    for (const label of ["Show errors", "Show warnings", "Show info", "Show logs", "Show debug"]) {
      fireEvent.click(screen.getByLabelText(label));
    }
    expect(screen.getByText("No messages match the selected levels")).toBeInTheDocument();
    expect(screen.queryByText("No console output")).not.toBeInTheDocument();
  });

  it("keeps an unknown level visible under the toggles", () => {
    render(<DevConsole {...base} consoleEvents={[{ level: "verbose", text: "odd level", ts: 9 }]} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    for (const label of ["Show errors", "Show warnings", "Show info", "Show logs", "Show debug"]) {
      fireEvent.click(screen.getByLabelText(label));
    }
    expect(screen.getByText(/odd level/)).toBeInTheDocument();
  });

  it("does not show level toggles on the network tab", () => {
    render(<DevConsole {...base} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    expect(screen.queryByLabelText("Show errors")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Show warnings")).not.toBeInTheDocument();
  });

  it("clears the console", () => {
    const onClearConsole = vi.fn();
    render(<DevConsole {...base} onClearConsole={onClearConsole} />);
    fireEvent.click(screen.getByLabelText("Clear"));
    expect(onClearConsole).toHaveBeenCalled();
  });

  it("switches to the Network tab and expands the collapsed panel", () => {
    render(<DevConsole {...base} />);
    expect(screen.queryByText("hello world")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    expect(screen.getByText("https://a.dev/x")).toBeInTheDocument();
    expect(screen.getByLabelText("Collapse console")).toBeInTheDocument();
    // Clicking the already-active tab does not collapse the panel.
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    expect(screen.getByLabelText("Collapse console")).toBeInTheDocument();
  });

  it("expands a local network row without requesting a CDP body", () => {
    const onRequestBody = vi.fn();
    const localEvents = [
      { requestId: "local-1-1", method: "POST", url: "https://api.dev/collect", status: 204, durationMs: 5, ts: 1, requestHeaders: { "content-type": "application/json" }, responseHeaders: { "x-req": "1" } },
    ];
    render(
      <DevConsole
        {...base}
        networkEvents={localEvents}
        responseBodies={{ "local-1-1": { body: "{\"ok\":true}", base64Encoded: false, truncated: false } }}
        onRequestBody={onRequestBody}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    fireEvent.click(screen.getByText("https://api.dev/collect"));
    expect(screen.getByText("Request Headers")).toBeInTheDocument();
    expect(screen.getByText("Response Headers")).toBeInTheDocument();
    expect(onRequestBody).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /body/i }));
    expect(screen.getByText("{\"ok\":true}")).toBeInTheDocument();
  });

  it("keeps an expanded local row open when its body arrives later", () => {
    // A fetch body is a SEPARATE message posted after the row. It must update
    // the row's detail in place, never re-mount the list and collapse the row
    // the user just opened.
    const row = { requestId: "local-2-1", method: "POST", url: "https://api.dev/late", status: 200, durationMs: 9, ts: 2 };
    const { rerender } = render(<DevConsole {...base} networkEvents={[row]} responseBodies={{}} />);
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    fireEvent.click(screen.getByText("https://api.dev/late"));
    fireEvent.click(screen.getByRole("button", { name: /body/i }));
    expect(screen.getByText("Body not captured in local mode")).toBeInTheDocument();

    rerender(
      <DevConsole
        {...base}
        networkEvents={[row]}
        responseBodies={{ "local-2-1": { body: "{\"late\":true}", base64Encoded: false, truncated: false } }}
      />,
    );
    // Still expanded, still on the Body sub-tab, and the body is now visible.
    expect(screen.getByRole("button", { name: /headers/i })).toBeInTheDocument();
    expect(screen.getByText("{\"late\":true}")).toBeInTheDocument();
  });

  it("requests a body for a CDP row that has none yet", () => {
    const onRequestBody = vi.fn();
    render(
      <DevConsole
        {...base}
        networkEvents={[
          { requestId: "1234.56", method: "GET", url: "https://a.dev/cdp", status: 200, durationMs: 4, ts: 9 },
        ]}
        responseBodies={{}}
        onRequestBody={onRequestBody}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    fireEvent.click(screen.getByText("https://a.dev/cdp"));
    expect(onRequestBody).toHaveBeenCalledWith("1234.56");
    // Collapsing the row fetches nothing.
    fireEvent.click(screen.getByText("https://a.dev/cdp"));
    expect(onRequestBody).toHaveBeenCalledTimes(1);
  });

  it("expands a legacy row with no requestId and never asks CDP for one", () => {
    const onRequestBody = vi.fn();
    render(
      <DevConsole
        {...base}
        networkEvents={[{ requestId: "", method: "GET", url: "https://a.dev/legacy", status: 200, durationMs: 2, ts: 7 }]}
        responseBodies={{}}
        onRequestBody={onRequestBody}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /network/i }));
    fireEvent.click(screen.getByText("https://a.dev/legacy"));
    expect(screen.getByText("No headers available")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /body/i }));
    expect(screen.getByText("Body not captured in local mode")).toBeInTheDocument();
    expect(onRequestBody).not.toHaveBeenCalled();
  });

  it("performance tab shows Stop + Recording indicator while recording", () => {
    const onTogglePerfRecording = vi.fn();
    render(<DevConsole {...base} onTogglePerfRecording={onTogglePerfRecording} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
    expect(screen.getByLabelText("Stop performance recording")).toBeInTheDocument();
    expect(screen.getByLabelText("Recording performance metrics")).toHaveTextContent("Recording");
    fireEvent.click(screen.getByLabelText("Stop performance recording"));
    expect(onTogglePerfRecording).toHaveBeenCalledTimes(1);
  });

  it("performance tab shows Record + Paused indicator when stopped", () => {
    render(<DevConsole {...base} perfRecording={false} perfMetrics={{ Nodes: 42 }} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
    expect(screen.getByLabelText("Start performance recording")).toBeInTheDocument();
    expect(screen.getByLabelText("Performance recording paused")).toHaveTextContent("Paused");
    // Last snapshot is preserved while stopped.
    expect(screen.getByText("42")).toBeInTheDocument();
  });

  it("performance tab Clear only clears metrics, not recording state", () => {
    const onClearPerformance = vi.fn();
    const onTogglePerfRecording = vi.fn();
    render(<DevConsole {...base} onClearPerformance={onClearPerformance} onTogglePerfRecording={onTogglePerfRecording} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
    fireEvent.click(screen.getByLabelText("Clear performance metrics"));
    expect(onClearPerformance).toHaveBeenCalledTimes(1);
    expect(onTogglePerfRecording).not.toHaveBeenCalled();
  });

  it("performance toggle is disabled off Chrome mode", () => {
    render(<DevConsole {...base} perfAvailable={false} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
    expect(screen.getByLabelText("Stop performance recording")).toBeDisabled();
  });

  describe("copy output", () => {
    afterEach(() => {
      copyTextToClipboard.mockClear();
      copyTextToClipboard.mockResolvedValue(true);
      vi.useRealTimers();
    });

    it("copies only the filtered console rows as LEVEL text lines", async () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.change(screen.getByLabelText("Filter"), { target: { value: "boom" } });
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy console output"));
      });
      expect(copyTextToClipboard).toHaveBeenCalledWith("ERROR boom failure");
      expect(screen.getByLabelText("Copy console output").dataset.state).toBe("copied");
    });

    it("copy follows the level toggles", async () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByLabelText("Show errors"));
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy console output"));
      });
      expect(copyTextToClipboard).toHaveBeenCalledWith(
        "LOG hello world\nWARN careful now\nINFO fyi detail\nDEBUG trace detail",
      );
    });

    it("copies network rows with the fields the row shows", async () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: /network/i }));
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy network output"));
      });
      expect(copyTextToClipboard).toHaveBeenCalledWith("200 GET https://a.dev/x 12ms —");
    });

    it("copies performance metrics with their display labels and values", async () => {
      render(<DevConsole {...base} perfMetrics={{ Nodes: 42, JSHeapUsedSize: 2048 }} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy performance output"));
      });
      // Same order as the table: sorted by raw metric key.
      expect(copyTextToClipboard).toHaveBeenCalledWith("JS Heap Used: 2.0 KB\nDOM Nodes: 42");
    });

    it("shows the failure state when the clipboard write is refused", async () => {
      copyTextToClipboard.mockResolvedValue(false);
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy console output"));
      });
      expect(screen.getByLabelText("Copy console output").dataset.state).toBe("failed");
    });

    it("returns to the idle state after the confirmation expires", async () => {
      vi.useFakeTimers();
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Copy console output"));
      });
      expect(screen.getByLabelText("Copy console output").dataset.state).toBe("copied");
      await act(async () => {
        vi.advanceTimersByTime(1500);
      });
      expect(screen.getByLabelText("Copy console output").dataset.state).toBe("idle");
    });

    it("is disabled when the active tab has no rows", () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.change(screen.getByLabelText("Filter"), { target: { value: "no-such-text" } });
      expect(screen.getByLabelText("Copy console output")).toBeDisabled();
    });
  });

  describe("selectable output", () => {
    afterEach(() => {
      window.getSelection()?.removeAllRanges();
    });

    it.each([
      ["console", "hello world"],
      ["network", "https://a.dev/x"],
      ["performance", "DOM Nodes"],
    ] as const)("makes the %s output selectable", (tab, marker) => {
      const { container } = render(<DevConsole {...base} perfMetrics={{ Nodes: 42 }} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: new RegExp(tab, "i") }));
      expect((container.firstChild as HTMLElement).className).not.toContain("select-none");
      expect(screen.getByText(marker).closest(".overflow-auto")).toHaveClass("select-text");
    });

    it("keeps the tab bar out of the selection", () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      expect(screen.getByRole("tab", { name: /console/i }).parentElement).toHaveClass("select-none");
    });

    it("does not toggle a network row when the click ends a text selection", () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: /network/i }));
      const url = screen.getByText("https://a.dev/x");
      const range = document.createRange();
      range.selectNodeContents(url);
      window.getSelection()!.removeAllRanges();
      window.getSelection()!.addRange(range);
      fireEvent.click(url);
      expect(screen.queryByText("No headers available")).not.toBeInTheDocument();
    });

    it("still expands a network row on a plain click", () => {
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: /network/i }));
      fireEvent.click(screen.getByText("https://a.dev/x"));
      expect(screen.getByText("No headers available")).toBeInTheDocument();
    });
  });

  describe("follows the tail", () => {
    // jsdom has no layout: every element reports scrollHeight/clientHeight 0, so
    // a pin is indistinguishable from a no-op. Give the whole prototype a
    // content height taller than the viewport for the duration of each test.
    const CONTENT_HEIGHT = 600;
    const VIEWPORT_HEIGHT = 200;
    const mountLayout = () => {
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
        configurable: true,
        get: () => CONTENT_HEIGHT,
        set: () => {},
      });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", {
        configurable: true,
        get: () => VIEWPORT_HEIGHT,
        set: () => {},
      });
    };
    const content = () => screen.getByTestId("devconsole-content");
    const readerScrollsUp = () => {
      content().scrollTop = 100;
      fireEvent.scroll(content());
    };

    afterEach(() => {
      delete (HTMLElement.prototype as unknown as Record<string, unknown>).scrollHeight;
      delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientHeight;
    });

    it("opens at the newest output", () => {
      mountLayout();
      render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
    });

    it("follows new console rows while the reader is at the tail", () => {
      mountLayout();
      const { rerender } = render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      content().scrollTop = 0;
      rerender(
        <DevConsole {...base} consoleEvents={[...consoleEvents, { level: "log", text: "later", ts: 3 }]} />,
      );
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
    });

    it("leaves a reader who scrolled up alone", () => {
      mountLayout();
      const { rerender } = render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      readerScrollsUp();
      rerender(
        <DevConsole {...base} consoleEvents={[...consoleEvents, { level: "log", text: "later", ts: 3 }]} />,
      );
      expect(content().scrollTop).toBe(100);
    });

    it("honours an upward wheel before its scroll event lands", () => {
      // A row burst can arrive between the gesture and the `scroll` event; the
      // wheel alone must already stop the follow.
      mountLayout();
      const { rerender } = render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      // The viewport has visibly moved but the `scroll` event has not run yet.
      content().scrollTop = 100;
      fireEvent.wheel(content(), { deltaY: -120 });
      rerender(
        <DevConsole {...base} consoleEvents={[...consoleEvents, { level: "log", text: "later", ts: 3 }]} />,
      );
      expect(content().scrollTop).toBe(100);
    });

    it("keeps following when an upward wheel cannot move a short list", () => {
      // No overflow means no `scroll` event to re-arm on, so a wheel over a list
      // that fits must not count as leaving the tail — output arriving later
      // still has to be followed.
      mountLayout();
      const { rerender } = render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      const el = content();
      Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => VIEWPORT_HEIGHT });
      fireEvent.wheel(el, { deltaY: -120 });
      rerender(
        <DevConsole {...base} consoleEvents={[...consoleEvents, { level: "log", text: "later", ts: 3 }]} />,
      );
      expect(el.scrollTop).toBe(VIEWPORT_HEIGHT);
    });

    it("re-arms once the reader returns to the bottom", () => {
      mountLayout();
      const { rerender } = render(<DevConsole {...base} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      readerScrollsUp();
      content().scrollTop = CONTENT_HEIGHT - VIEWPORT_HEIGHT;
      fireEvent.scroll(content());
      rerender(
        <DevConsole {...base} consoleEvents={[...consoleEvents, { level: "log", text: "later", ts: 3 }]} />,
      );
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
    });

    it("starts every tab at the bottom, performance included", () => {
      mountLayout();
      const { rerender } = render(<DevConsole {...base} perfMetrics={{ Nodes: 42 }} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      readerScrollsUp();
      fireEvent.click(screen.getByRole("tab", { name: /network/i }));
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
      readerScrollsUp();
      fireEvent.click(screen.getByRole("tab", { name: /performance/i }));
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
      // A tab switch re-arms the follow for that tab's later output.
      content().scrollTop = 0;
      rerender(<DevConsole {...base} perfMetrics={{ Nodes: 43 }} />);
      expect(content().scrollTop).toBe(CONTENT_HEIGHT);
    });

    it("leaves the DOM tab's own scroll alone", () => {
      mountLayout();
      const dom = {
        mode: "chrome" as const,
        status: "ready" as const,
        error: null,
        root: null,
        truncated: false,
        selectedId: null,
        hoverId: null,
        pick: false,
        gen: 1,
      };
      render(<DevConsole {...base} dom={dom} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      fireEvent.click(screen.getByRole("tab", { name: /^dom$/i }));
      expect(content().scrollTop).toBe(0);
    });
  });
});

describe("DevConsole console prompt", () => {
  const base = {
    consoleEvents: [],
    networkEvents: [],
    responseBodies: {},
    perfMetrics: {},
    perfRecording: false,
    perfAvailable: true,
    onClearConsole: vi.fn(),
    onClearNetwork: vi.fn(),
    onClearPerformance: vi.fn(),
    onTogglePerfRecording: vi.fn(),
    onRequestBody: vi.fn(),
  };

  function openConsole(onEvaluate = vi.fn()) {
    render(<DevConsole {...base} onEvaluate={onEvaluate} />);
    fireEvent.click(screen.getByLabelText("Expand console"));
    return { onEvaluate, input: screen.getByLabelText("Console input") as HTMLTextAreaElement };
  }

  it("runs on Enter, clears the prompt, and keeps Shift+Enter as a newline", () => {
    const { onEvaluate, input } = openConsole();
    fireEvent.change(input, { target: { value: "const a = 1;\na + 1" } });
    expect(input.rows).toBe(2);
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true });
    expect(onEvaluate).not.toHaveBeenCalled();
    expect(input.value).toBe("const a = 1;\na + 1");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onEvaluate).toHaveBeenCalledWith("const a = 1;\na + 1");
    expect(input.value).toBe("");
  });

  it("runs with Ctrl+Enter and the Run button, ignoring blank input", () => {
    const { onEvaluate, input } = openConsole();
    const run = screen.getByLabelText("Run script");
    expect(run).toBeDisabled();
    fireEvent.change(input, { target: { value: "  " } });
    expect(run).toBeDisabled();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onEvaluate).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: "1 + 1" } });
    expect(run).toBeEnabled();
    fireEvent.keyDown(input, { key: "Enter", ctrlKey: true });
    expect(onEvaluate).toHaveBeenCalledWith("1 + 1");
    fireEvent.change(input, { target: { value: "2 + 2" } });
    fireEvent.click(run);
    expect(onEvaluate).toHaveBeenLastCalledWith("2 + 2");
  });

  it("ignores Enter while an IME composition is active", () => {
    const { onEvaluate, input } = openConsole();
    fireEvent.change(input, { target: { value: "abc" } });
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    expect(onEvaluate).not.toHaveBeenCalled();
  });

  it("ignores the IME confirming Enter (keyCode 229) after composition ends", () => {
    const { onEvaluate, input } = openConsole();
    fireEvent.change(input, { target: { value: "abc" } });
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    expect(onEvaluate).not.toHaveBeenCalled();
  });

  it("recalls history with Up/Down and restores the draft", () => {
    const { onEvaluate, input } = openConsole();
    const run = (expr: string) => {
      fireEvent.change(input, { target: { value: expr } });
      fireEvent.keyDown(input, { key: "Enter" });
    };
    run("first()");
    run("second()");
    fireEvent.change(input, { target: { value: "draft" } });
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("second()");
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("first()");
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("first()");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(input.value).toBe("second()");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(input.value).toBe("draft");
    expect(onEvaluate).toHaveBeenCalledTimes(2);
  });

  it("only recalls history from the first/last line of multiline input", () => {
    const { input } = openConsole();
    fireEvent.change(input, { target: { value: "prev()" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "line1\nline2" } });
    input.setSelectionRange(7, 7);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("line1\nline2");
    input.setSelectionRange(2, 2);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("prev()");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(input.value).toBe("line1\nline2");
  });

  it("does not recall history while a selection is active", () => {
    const { input } = openConsole();
    fireEvent.change(input, { target: { value: "prev()" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "hello" } });
    input.setSelectionRange(0, 3);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("hello");
  });
});
