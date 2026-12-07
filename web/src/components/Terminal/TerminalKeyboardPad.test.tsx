import { render, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { TerminalKeyboardPad } from "./TerminalKeyboardPad";
import type { QuickActionChip } from "../../api/types";

function makeTerm() {
  const input = vi.fn((data: string, wasUserInput: boolean) => {
    if (wasUserInput) term._data?.(data);
  });
  const modes: Record<number, boolean> = {};
  const term = {
    input,
    getMode: vi.fn((mode: number) => modes[mode] ?? false),
    _data: undefined as ((data: string) => void) | undefined,
  };
  return { term, input, modes };
}

function renderPad(
  enabled: boolean,
  term: ReturnType<typeof makeTerm>["term"],
  opts: { ctrlArmed?: boolean; quickActions?: QuickActionChip[]; pinOpen?: boolean } = {},
) {
  const inputGuard = { noteInput: vi.fn() };
  const onToggleCtrl = vi.fn();
  return {
    inputGuard,
    onToggleCtrl,
    render: render(
      <TerminalKeyboardPad
        getTerm={() => term}
        enabled={enabled}
        inputGuard={inputGuard}
        ctrlArmed={opts.ctrlArmed ?? false}
        onToggleCtrl={onToggleCtrl}
        quickActions={opts.quickActions ?? []}
        pinOpen={opts.pinOpen ?? false}
      />,
    ),
  };
}

function key(id: string): HTMLElement {
  return document.querySelector(`[data-testid="terminal-keyboard-${id}"]`)!;
}

describe("TerminalKeyboardPad", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
  });

  const toggle = () => document.querySelector<HTMLElement>('[data-testid="terminal-keyboard-toggle"]')!;

  it("keeps the keys on one sideways-scrolling row", () => {
    renderPad(true, makeTerm().term);
    const keys = document.querySelector('[data-testid="terminal-keyboard-keys"]')!;
    expect(keys.className).toContain("overflow-x-auto");
    expect(keys.className).not.toContain("flex-wrap");
    expect(keys.contains(key("esc"))).toBe(true);
  });

  it("collapses to a handle and remembers it", () => {
    const first = renderPad(true, makeTerm().term);
    fireEvent.click(toggle());
    expect(key("esc")).toBeNull();
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    first.render.unmount();

    renderPad(true, makeTerm().term);
    expect(key("esc")).toBeNull();
    fireEvent.click(toggle());
    expect(key("esc")).not.toBeNull();
  });

  it("stays expanded while pinned open, even when collapsed", () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "1");
    renderPad(true, makeTerm().term, { pinOpen: true });
    expect(key("esc")).not.toBeNull();
    expect(toggle().hasAttribute("disabled")).toBe(true);
  });

  it("renders every key and disables them all until the shell is attached", () => {
    const { term } = makeTerm();
    const { render: r } = renderPad(false, term);
    const bar = r.container.querySelector('[data-testid="terminal-keyboard-pad"]');
    expect(bar).not.toBeNull();
    // The collapse handle is not a key: it works before the shell attaches.
    const buttons = r.container.querySelectorAll('[data-testid="terminal-keyboard-keys"] button');
    // Esc, Tab, Ctrl, ^C, ^D, ^Z, ^L, ^R, ^A, 4 arrows, Home, End, PgUp,
    // PgDn, Del, |, ~, /, -
    expect(buttons.length).toBe(22);
    for (const b of Array.from(buttons)) expect(b).toBeDisabled();
  });

  it("sends an up arrow as CSI in normal cursor mode", () => {
    const { term, input } = makeTerm();
    term.getMode = vi.fn(() => false); // normal cursor mode
    const { inputGuard } = renderPad(true, term);

    fireEvent.click(key("up"));

    expect(input).toHaveBeenCalledWith("\x1b[A", true);
    expect(inputGuard.noteInput).toHaveBeenCalledTimes(1);
    expect(inputGuard.noteInput.mock.invocationCallOrder[0]).toBeLessThan(
      input.mock.invocationCallOrder[0],
    );
  });

  it("sends an up arrow in application-cursor mode when mode 1 is set", () => {
    const { term, input } = makeTerm();
    term.getMode = vi.fn((mode: number) => mode === 1); // DECCKM on
    renderPad(true, term);

    fireEvent.click(key("up"));

    expect(input).toHaveBeenCalledWith("\x1bOA", true);
  });

  it("sends the Home/End/PgUp/PgDn/Del sequences", () => {
    const { term, input } = makeTerm();
    renderPad(true, term);
    const cases: Array<[string, string]> = [
      ["home", "\x1b[H"],
      ["end", "\x1b[F"],
      ["pgup", "\x1b[5~"],
      ["pgdn", "\x1b[6~"],
      ["delete", "\x1b[3~"],
    ];
    for (const [id, seq] of cases) {
      input.mockClear();
      fireEvent.click(key(id));
      expect(input).toHaveBeenCalledWith(seq, true);
    }
  });

  it("sends literal control bytes for ^C, ^R, Tab and Esc", () => {
    const { term, input } = makeTerm();
    renderPad(true, term);
    const cases: Array<[string, string]> = [
      ["c-c", "\x03"],
      ["c-r", "\x12"],
      ["tab", "\t"],
      ["esc", "\x1b"],
    ];
    for (const [id, bytes] of cases) {
      input.mockClear();
      fireEvent.click(key(id));
      expect(input).toHaveBeenCalledWith(bytes, true);
    }
  });

  it("sends printable shell characters", () => {
    const { term, input } = makeTerm();
    renderPad(true, term);
    for (const [id, ch] of [["pipe", "|"], ["tilde", "~"], ["slash", "/"], ["dash", "-"]] as const) {
      input.mockClear();
      fireEvent.click(key(id));
      expect(input).toHaveBeenCalledWith(ch, true);
    }
  });

  it("toggles sticky Ctrl instead of sending bytes", () => {
    const { term, input } = makeTerm();
    const { onToggleCtrl } = renderPad(true, term);

    fireEvent.click(key("ctrl"));

    expect(onToggleCtrl).toHaveBeenCalledTimes(1);
    expect(input).not.toHaveBeenCalled();
  });

  it("reflects the armed Ctrl state", () => {
    const { term } = makeTerm();
    const { render: r } = renderPad(true, term, { ctrlArmed: true });

    const ctrl = key("ctrl");
    expect(ctrl).toHaveAttribute("aria-pressed", "true");
    expect(ctrl.className).toContain("bg-primary");
    // A non-modifier key is never a toggle button.
    expect(key("esc")).not.toHaveAttribute("aria-pressed", "true");
    expect(r.container.querySelector('[data-testid="terminal-keyboard-pad"]')).toHaveAttribute(
      "data-terminal-chrome",
      "",
    );
  });

  it("does not send when disabled", () => {
    const { term, input } = makeTerm();
    const { inputGuard } = renderPad(false, term);

    fireEvent.click(key("esc"));

    expect(input).not.toHaveBeenCalled();
    expect(inputGuard.noteInput).not.toHaveBeenCalled();
  });

  it("disarms an armed Ctrl when the bar collapses", () => {
    const { term } = makeTerm();
    const { onToggleCtrl } = renderPad(true, term, { ctrlArmed: true });

    fireEvent.click(toggle());

    expect(key("esc")).toBeNull();
    expect(onToggleCtrl).toHaveBeenCalledTimes(1);
  });

  it("leaves an unarmed Ctrl alone when the bar collapses", () => {
    const { term } = makeTerm();
    const { onToggleCtrl } = renderPad(true, term);

    fireEvent.click(toggle());

    expect(onToggleCtrl).not.toHaveBeenCalled();
  });

  it("does not touch Ctrl when the bar expands", () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "1");
    const { term } = makeTerm();
    const { onToggleCtrl } = renderPad(true, term);

    fireEvent.click(toggle());

    expect(key("esc")).not.toBeNull();
    expect(onToggleCtrl).not.toHaveBeenCalled();
  });

  it("disarms an armed Ctrl when the bar is already hidden on mount", () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "1");
    const { term } = makeTerm();
    const { onToggleCtrl } = renderPad(true, term, { ctrlArmed: true });

    expect(key("ctrl")).toBeNull();
    expect(onToggleCtrl).toHaveBeenCalledTimes(1);
  });

  it("keeps the voice mic rendered while collapsed", () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "1");
    const { term } = makeTerm();
    render(
      <TerminalKeyboardPad
        getTerm={() => term}
        enabled
        inputGuard={{ noteInput: vi.fn() }}
        ctrlArmed={false}
        onToggleCtrl={vi.fn()}
        quickActions={[]}
        pinOpen={false}
      >
        <button type="button" data-testid="voice-mic">Mic</button>
      </TerminalKeyboardPad>,
    );

    expect(key("esc")).toBeNull();
    expect(document.querySelector('[data-testid="terminal-keyboard-keys"]')).toBeNull();
    const mic = document.querySelector('[data-testid="voice-mic"]');
    expect(mic).not.toBeNull();
    expect(document.querySelector('[data-testid="terminal-keyboard-pad"]')!.contains(mic)).toBe(true);
  });

  it("types a quick-action message into the shell line without pressing Enter", () => {
    const { term, input } = makeTerm();
    const chip = { id: "recap", label: "Recap", icon: "file-text", message: "/recap", mode: "send" as const };
    const { inputGuard, render: r } = renderPad(true, term, { quickActions: [chip] });
    const button = r.getByTestId("terminal-quick-action-recap");
    fireEvent.click(button);
    expect(input).toHaveBeenCalledWith("/recap", true);
    expect(input.mock.calls.some(([data]) => data.includes("\r") || data.includes("\n"))).toBe(false);
    expect(inputGuard.noteInput).toHaveBeenCalledTimes(1);
  });
});
