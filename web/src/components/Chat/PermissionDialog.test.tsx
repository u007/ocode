import { useState } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import PermissionDialog from "./PermissionDialog";
import type { PermissionDecision } from "@/api/types";
import type { PermissionDecideResult } from "./PermissionDialog";

/**
 * Mirrors production: the ask is confined to the session's chat surface, so the
 * dialog portals INTO this wrapper. The sibling button stands in for the
 * composer, which lives inside the same container.
 */
function Scoped(props: Omit<Parameters<typeof PermissionDialog>[0], "container">) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null);
  return (
    <div ref={setContainer} data-testid="chat-surface">
      <button type="button">composer</button>
      <PermissionDialog {...props} container={container} />
    </div>
  );
}

function renderDialog(overrides: Partial<Parameters<typeof PermissionDialog>[0]> = {}) {
  const onDecide = vi.fn(async (_id: string, _d: PermissionDecision): Promise<PermissionDecideResult> => ({ ok: true }));
  const props: Omit<Parameters<typeof PermissionDialog>[0], "container"> = {
    open: true,
    tool: "bash",
    command: "rm -rf build",
    requestId: "call-1",
    onDecide,
    ...overrides,
  };
  const view = render(<Scoped {...props} />);
  return { onDecide, unmount: () => view.unmount() };
}

describe("PermissionDialog confinement", () => {
  // The dialog is confined to the session's chat surface (its `container`), so
  // these two pin what "confined" must NOT mean: the rest of the app staying
  // interactive must never be read as "the user dismissed the ask".
  it("portals the ask into the chat surface instead of the viewport", async () => {
    renderDialog();
    await screen.findByRole("dialog");

    const surface = screen.getByTestId("chat-surface");
    const dialog = screen.getByRole("dialog");
    expect(surface.contains(dialog)).toBe(true);
    expect(surface.querySelector("[data-scoped-dialog-overlay]")).toBeTruthy();
  });

  it("does NOT deny when the composer inside the surface takes focus", async () => {
    // ChatInput focuses its textarea programmatically (draft restore, session
    // switch) and the composer lives INSIDE the container. If that counted as an
    // outside interaction, the dialog would deny itself with no user action —
    // the scrim click and Escape are the only dismissal paths.
    const { onDecide } = renderDialog();
    await screen.findByRole("dialog");
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });

    await act(async () => {
      screen.getByRole("button", { name: "composer" }).focus();
    });

    expect(onDecide).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("still denies on a scrim click inside the surface", async () => {
    const { onDecide } = renderDialog();
    await screen.findByRole("dialog");
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });

    const overlay = screen
      .getByTestId("chat-surface")
      .querySelector("[data-scoped-dialog-overlay]")!;
    await act(async () => {
      fireEvent.pointerDown(overlay);
    });

    expect(onDecide).toHaveBeenCalledWith("call-1", "deny");
  });
});

describe("PermissionDialog", () => {
  it("shows all execution parameters alongside the command without truncation", () => {
    const args = {
      command: "echo ready",
      timeout: 600,
      run_in_background: false,
      nested: { values: [null, true, "<script>not markup</script>"] },
      content: "long-value-".repeat(2000) + "END-OF-PARAMETERS",
    };
    renderDialog({ command: args.command, args });
    expect(screen.getByText(args.command)).toBeTruthy();
    const block = screen.getByRole("region", { name: "Tool execution parameters" }).querySelector("pre")!;
    expect(block.textContent).toBe(JSON.stringify(args, null, 2));
    expect(block.querySelector("script")).toBeNull();
    expect(block.className).toContain("overflow-y-auto");
    expect(block.className).toContain("whitespace-pre-wrap");
    expect(block.className).toContain("[overflow-wrap:anywhere]");
  });

  it("keeps legacy command-only requests working", () => {
    renderDialog();
    expect(screen.queryByRole("region", { name: "Tool execution parameters" })).toBeNull();
    expect(screen.getByText("rm -rf build")).toBeTruthy();
  });

  it("shows explicitly empty parameter objects", () => {
    renderDialog({ args: {} });
    expect(screen.getByRole("region", { name: "Tool execution parameters" }).querySelector("pre")?.textContent).toBe("{}");
  });

  it("sends allow and deny decisions", async () => {
    // One dialog per decision: a resolved (ok=true) dialog expects to be
    // unmounted by the parent, so its buttons stay disabled afterwards.
    const first = renderDialog();
    fireEvent.click(screen.getByText("Allow once"));
    await waitFor(() =>
      expect(first.onDecide).toHaveBeenCalledWith("call-1", "allow"),
    );
    first.unmount();

    const deny = renderDialog();
    fireEvent.click(screen.getByText("Deny"));
    await waitFor(() => expect(deny.onDecide).toHaveBeenCalledWith("call-1", "deny"));
  });

  it("hides always-tool for bash asks (TUI parity)", () => {
    renderDialog({ scope: "bash_prefix", prefix: "rm", prefixCandidates: ["rm"], alwaysRuleAvailable: true });
    expect(screen.queryByText("Always allow tool")).toBeNull();
    expect(screen.getByText("Always allow rule")).toBeTruthy();
  });

  it("hides always-rule when the server flags it unavailable", () => {
    const { unmount } = renderDialog({ scope: "bash_prefix", prefix: "git push", alwaysRuleAvailable: false });
    expect(screen.queryByText("Always allow rule")).toBeNull();
    unmount();

    renderDialog({ scope: "bash_prefix", prefix: "rm", alwaysRuleAvailable: false });
    expect(screen.queryByText("Always allow rule")).toBeNull();
  });

  it("offers both always choices for non-bash tools and confirms before sending", async () => {
    const { onDecide } = renderDialog({
      tool: "delete",
      command: "/tmp/outside/x",
      scope: "tool",
      alwaysRuleAvailable: true,
    });

    expect(screen.getByText("Always allow rule")).toBeTruthy();
    expect(screen.getByText("Always allow tool")).toBeTruthy();

    // The confirm step guards the click path: first click only shows the
    // description of what will persist.
    fireEvent.click(screen.getByText("Always allow tool"));
    expect(onDecide).not.toHaveBeenCalled();
    expect(screen.getByText(/always allow ALL uses of the/i)).toBeTruthy();

    fireEvent.click(screen.getByText("Confirm"));
    await waitFor(() =>
      expect(onDecide).toHaveBeenCalledWith("call-1", "always_tool"),
    );
  });

  it("describes the out-of-scope path persistence on confirm", async () => {
    renderDialog({
      scope: "bash_prefix",
      prefix: "tail",
      outOfScopePath: "/var/log/system.log",
      alwaysRuleAvailable: true,
    });

    fireEvent.click(screen.getByText("Always allow rule"));
    expect(
      screen.getByText(/extra_allowed_paths/),
    ).toBeTruthy();
    expect(screen.getByText(/\/var\/log\/system\.log/)).toBeTruthy();
  });

  it("re-enables buttons after a failed onDecide so the user can retry", async () => {
    const onDecide = vi.fn(async (): Promise<PermissionDecideResult> => ({ ok: false, error: "resolve failed: boom" }));
    const { unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    const allowBtn = screen.getByText("Allow once") as HTMLButtonElement;
    fireEvent.click(allowBtn);
    await waitFor(() => expect(onDecide).toHaveBeenCalledWith("call-1", "allow"));
    // After failure, loading is cleared — button must be enabled again for retry.
    await waitFor(() => expect(allowBtn.disabled).toBe(false));
    expect(screen.getByText("Deny").closest("button")?.disabled).toBe(false);
    // The failure is never silent: the reason is shown inline.
    expect(screen.getByRole("alert").textContent).toContain("resolve failed: boom");
    unmount();
  });

  it("clears the inline error on the next attempt and when a new request arrives", async () => {
    const onDecide = vi
      .fn<(id: string, d: PermissionDecision) => Promise<PermissionDecideResult>>()
      .mockResolvedValueOnce({ ok: false, error: "first failed" })
      .mockResolvedValue({ ok: true });
    const { rerender, unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    fireEvent.click(screen.getByText("Allow once"));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("first failed"));
    // A new ask promoted from the queue must not show the previous ask's error.
    rerender(
      <Scoped open={true} tool="bash" command="ls /tmp" requestId="call-2" onDecide={onDecide} />,
    );
    expect(screen.queryByRole("alert")).toBeNull();
    unmount();
  });

  it("keeps buttons disabled after a successful decision until unmount (single permission)", async () => {
    const onDecide = vi.fn(async (): Promise<PermissionDecideResult> => ({ ok: true }));
    const { unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    const allowBtn = screen.getByText("Allow once") as HTMLButtonElement;
    fireEvent.click(allowBtn);
    await waitFor(() => expect(onDecide).toHaveBeenCalled());
    // Success without a new request keeps the dialog disabled — parent unmounts it.
    expect(allowBtn.disabled).toBe(true);
    unmount();
  });

  it("resets loading when a new requestId arrives while the dialog stays mounted (queued permission)", async () => {
    const onDecide = vi.fn(async (): Promise<PermissionDecideResult> => ({ ok: true }));
    const { rerender, unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    fireEvent.click(screen.getByText("Allow once"));
    await waitFor(() => expect(onDecide).toHaveBeenCalledWith("call-1", "allow"));
    // Simulate the queue resurfacing the next ask: same mounted Dialog, new requestId.
    rerender(
      <Scoped open={true} tool="bash" command="ls /tmp" requestId="call-2" onDecide={onDecide} />,
    );
    // New request must not inherit the previous loading/confirming state.
    const newAllowBtn = screen.getByText("Allow once") as HTMLButtonElement;
    expect(newAllowBtn.disabled).toBe(false);
    expect(screen.getByText("Deny").closest("button")?.disabled).toBe(false);
    // Second decision must be sent with the new requestId, not the stale one.
    fireEvent.click(newAllowBtn);
    await waitFor(() => expect(onDecide).toHaveBeenCalledWith("call-2", "allow"));
    unmount();
  });

  it("clears the always-allow confirm UI when requestId changes", async () => {
    const onDecide = vi.fn(async (): Promise<PermissionDecideResult> => ({ ok: true }));
    // A bash ask only offers always-rule when it carries a real command prefix
    // (a prefix-less bash ask would persist a blanket tool-level allow).
    const { rerender, unmount } = render(
      <Scoped
        open={true}
        tool="bash"
        command="rm -rf build"
        scope="bash_prefix"
        prefix="rm"
        prefixCandidates={["rm"]}
        alwaysRuleAvailable={true}
        requestId="call-1"
        onDecide={onDecide}
      />,
    );
    fireEvent.click(screen.getByText("Always allow rule"));
    expect(screen.getByText("Confirm")).toBeTruthy();
    // Queue promotes the next permission — confirm state must clear.
    rerender(
      <Scoped
        open={true}
        tool="bash"
        command="ls /tmp"
        scope="bash_prefix"
        prefix="ls"
        prefixCandidates={["ls"]}
        requestId="call-2"
        onDecide={onDecide}
      />,
    );
    expect(screen.queryByText("Confirm")).toBeNull();
    expect(screen.getByText("Allow once")).toBeTruthy();
    unmount();
  });

  it("dismissing the dialog (close button / Escape / overlay) submits deny when not loading", async () => {
    const onDecide = vi.fn(async (): Promise<PermissionDecideResult> => ({ ok: true }));
    const { unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    // Radix DialogContent includes an accessible Close button (X)
    const closeBtn = document.querySelector('button[aria-label="Close"]') as HTMLButtonElement | null;
    // Fallback to the sr-only Close text if aria-label not present in this version
    const target = closeBtn ?? screen.getByText("Close").closest("button")!;
    fireEvent.click(target);
    await waitFor(() => expect(onDecide).toHaveBeenCalledWith("call-1", "deny"));
    unmount();
  });

  it("does not submit a dismissal while a decision is in-flight (loading guard)", async () => {
    // onDecide that never resolves keeps the dialog in loading=true
    const onDecide = vi.fn(() => new Promise<PermissionDecideResult>(() => {}));
    const { unmount } = render(
      <Scoped open={true} tool="bash" command="rm -rf build" requestId="call-1" onDecide={onDecide} />,
    );
    fireEvent.click(screen.getByText("Allow once"));
    await waitFor(() => expect(onDecide).toHaveBeenCalledWith("call-1", "allow"));
    onDecide.mockClear();
    const closeBtn = document.querySelector('button[aria-label="Close"]') as HTMLButtonElement | null;
    const target = closeBtn ?? screen.getByText("Close").closest("button")!;
    fireEvent.click(target);
    // Dismissal is suppressed while loading — no additional deny should be sent
    expect(onDecide).not.toHaveBeenCalled();
    unmount();
  });

  it("renders a wide dialog with wrapped, bounded content for long unbreakable text", () => {
    const longToken =
      "curl -X POST https://example.com/a/very/long/path/that/never/breaks/across-spaces/segment-9f8e7d6c5b4a3210deadbeef -d " +
      "x".repeat(240);
    const { unmount } = renderDialog({
      command: longToken,
      rule: "bash.prefix.a/very/long/unbreakable/rule/token/".repeat(6),
      summary: "summary with a long token " + "y".repeat(200),
      denyReason: "denied because " + "z".repeat(200),
    });

    const content = screen
      .getByText("Permission Required")
      .closest('[role="dialog"]') as HTMLElement | null;
    expect(content).toBeTruthy();
    // Width expanded beyond the old narrow max-w-md, with a viewport gutter so
    // the dialog can never paint past the window edge.
    expect(content!.className).toContain("sm:max-w-2xl");
    expect(content!.className).not.toContain("max-w-md");
    expect(content!.className).toContain("w-[calc(100%-2rem)]");
    // Tall content stays bounded vertically inside the CONTAINER (a viewport cap
    // would be wrong now the panel is confined and can be shorter than the
    // window), and horizontal overflow from any descendant is explicitly clipped
    // (no sideways scroll past the dialog edge).
    expect(content!.className).not.toContain("dialog-viewport-max");
    expect(content!.className).not.toContain("max-h-[calc(100vh-2rem)]");
    expect(content!.className).toContain("overflow-y-auto");
    expect(content!.className).toContain("overflow-x-clip");

    // The command block wraps instead of scrolling sideways.
    const commandBlock = screen.getByText(longToken) as HTMLElement;
    expect(commandBlock.className).toContain("whitespace-pre-wrap");
    expect(commandBlock.className).toContain("break-words");
    expect(commandBlock.className).toContain("[overflow-wrap:anywhere]");
    expect(commandBlock.className).toContain("max-h-32");
    expect(commandBlock.className).not.toContain("overflow-x-auto");

    // Dynamic text regions carry wrapping classes so long unbreakable tokens
    // cannot push content past the dialog bounds.
    const ruleSpan = screen.getByText(/bash\.prefix\./) as HTMLElement;
    expect(ruleSpan.className).toContain("[overflow-wrap:anywhere]");
    const summaryBlock = screen.getByText(/summary with a long token/) as HTMLElement;
    expect(summaryBlock.className).toContain("[overflow-wrap:anywhere]");
    const denyBlock = screen.getByText(/denied because/) as HTMLElement;
    expect(denyBlock.className).toContain("[overflow-wrap:anywhere]");

    unmount();
  });

  it("keeps the confirmation explanation bounded and wrapped for long dynamic tokens", () => {
    const longPrefix = "very_long_command_name_with_no_spaces_".repeat(6);
    const first = renderDialog({
      scope: "bash_prefix",
      prefix: longPrefix,
      prefixCandidates: [longPrefix],
      alwaysRuleAvailable: true,
    });

    // Always-rule confirmation step echoes the (unbreakable) bash prefix.
    fireEvent.click(screen.getByText("Always allow rule"));
    expect(screen.getByText("Confirm")).toBeTruthy();
    const prefixExplanation = screen.getByText(/Persist a bash-prefix rule/) as HTMLElement;
    expect(prefixExplanation.className).toContain("max-w-full");
    expect(prefixExplanation.className).toContain("break-words");
    expect(prefixExplanation.className).toContain("[overflow-wrap:anywhere]");
    expect(prefixExplanation.textContent).toContain(longPrefix);
    first.unmount();

    const longTool = "extremely_long_tool_name_without_spaces_".repeat(6);
    const second = renderDialog({ tool: longTool, scope: "tool" });

    // Always-tool confirmation step echoes the tool name.
    fireEvent.click(screen.getByText("Always allow tool"));
    const toolExplanation = screen.getByText(/always allow ALL uses of the/) as HTMLElement;
    expect(toolExplanation.className).toContain("max-w-full");
    expect(toolExplanation.className).toContain("break-words");
    expect(toolExplanation.className).toContain("[overflow-wrap:anywhere]");
    expect(toolExplanation.textContent).toContain(longTool);
    second.unmount();
  });
});

describe("PermissionDialog model context", () => {
  it("shows the last model message and its thinking", () => {
    renderDialog({
      context: {
        text: "Cleaning the build output before redeploying.",
        thinking: "The dist directory is stale, so remove it first.",
      },
    });
    const region = screen.getByRole("region", { name: "Last model message" });
    expect(region.textContent).toContain(
      "Cleaning the build output before redeploying.",
    );
    expect(region.textContent).toContain(
      "The dist directory is stale, so remove it first.",
    );
  });

  it("renders no model-context panel without a context", () => {
    renderDialog();
    expect(
      screen.queryByRole("region", { name: "Last model message" }),
    ).toBeNull();
  });
});
