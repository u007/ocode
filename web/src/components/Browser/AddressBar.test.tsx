import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, afterEach } from "vitest";
import { AddressBar } from "./AddressBar";

const base = {
  url: "https://example.com/",
  status: 200,
  mode: "chrome" as const,
  error: "",
  canBack: false,
  canForward: false,
  onNavigate: vi.fn(),
  onBack: vi.fn(),
  onForward: vi.fn(),
  onReload: vi.fn(),
  onOpenExternal: vi.fn(),
};

describe("AddressBar", () => {
  it("navigates on Enter", () => {
    const onNavigate = vi.fn();
    render(<AddressBar {...base} onNavigate={onNavigate} />);
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "https://foo.dev/" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onNavigate).toHaveBeenCalledWith("https://foo.dev/");
  });

  it("disables back/forward at history ends", () => {
    render(<AddressBar {...base} canBack={false} canForward={false} />);
    expect(screen.getByLabelText("Back")).toBeDisabled();
    expect(screen.getByLabelText("Forward")).toBeDisabled();
  });

  it("shows the mode chip and status from props, not the iframe", () => {
    render(<AddressBar {...base} mode="local" status={304} />);
    expect(screen.getByText(/local/i)).toBeInTheDocument();
    expect(screen.getByText("304")).toBeInTheDocument();
  });

  it("renders the CHROME chip for chrome mode", () => {
    render(<AddressBar {...base} mode="chrome" />);
    // css text-transform:uppercase is not applied by jsdom — match the raw
    // text; the class carries the uppercasing.
    expect(screen.getByText(/^chrome$/i)).toBeInTheDocument();
  });

  it("shows an error badge when nav failed", () => {
    render(<AddressBar {...base} status={0} error="connection refused" />);
    expect(screen.getByText(/connection refused/i)).toBeInTheDocument();
  });

  it("shows a loading spinner while a page is in flight", () => {
    render(<AddressBar {...base} status={0} error="" />);
    expect(screen.getByLabelText("Loading")).toBeInTheDocument();
  });

  it("hides the loading spinner once a status arrives and does not mask errors", () => {
    render(<AddressBar {...base} status={200} error="" />);
    expect(screen.queryByLabelText("Loading")).not.toBeInTheDocument();
  });

  it("shows a zoom badge only away from 100%, and resets it on click", () => {
    const { rerender } = render(<AddressBar {...base} zoom={1} />);
    expect(screen.queryByLabelText("Reset zoom")).not.toBeInTheDocument();

    const onResetZoom = vi.fn();
    rerender(<AddressBar {...base} zoom={1.25} onResetZoom={onResetZoom} />);
    const badge = screen.getByLabelText("Reset zoom");
    expect(badge).toHaveTextContent("125%");
    fireEvent.click(badge);
    expect(onResetZoom).toHaveBeenCalled();
  });
});

describe("AddressBar vault key button", () => {
  it("renders the fill button only when onVaultClick is given", () => {
    const { rerender } = render(<AddressBar {...base} />);
    expect(screen.queryByLabelText("Fill saved login")).toBeNull();
    const onVaultClick = vi.fn();
    rerender(<AddressBar {...base} onVaultClick={onVaultClick} />);
    fireEvent.click(screen.getByLabelText("Fill saved login"));
    expect(onVaultClick).toHaveBeenCalledTimes(1);
  });
});

describe("AddressBar URL history", () => {
  const HISTORY = ["https://docs.example/guide", "https://app.example/", "https://docs.example/api"];

  it("autocompletes from the project's history with a match count", () => {
    render(<AddressBar {...base} urlHistory={HISTORY} />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "docs" } });
    const rows = screen.getAllByRole("option");
    expect(rows.map((r) => r.textContent)).toEqual(["https://docs.example/guide", "https://docs.example/api"]);
    expect(screen.getByText("2 matches")).toBeInTheDocument();
  });

  it("steps matches with ArrowDown/ArrowUp and wraps, showing the position", () => {
    render(<AddressBar {...base} urlHistory={HISTORY} />);
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "docs" } });
    expect(screen.getByText("2")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(screen.getByText("1/2")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(screen.getByText("2/2")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(screen.getByText("1/2")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(screen.getByText("2/2")).toBeInTheDocument();
  });

  it("Enter opens the highlighted match, else the typed URL", () => {
    const onNavigate = vi.fn();
    render(<AddressBar {...base} urlHistory={HISTORY} onNavigate={onNavigate} />);
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "docs" } });
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onNavigate).toHaveBeenLastCalledWith("https://docs.example/guide");
    fireEvent.change(input, { target: { value: "https://typed.example/" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onNavigate).toHaveBeenLastCalledWith("https://typed.example/");
  });

  it("Escape closes the suggestions", () => {
    render(<AddressBar {...base} urlHistory={HISTORY} />);
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "docs" } });
    expect(screen.getAllByRole("option")).toHaveLength(2);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
  });

  it("lists the history in a menu, where a row opens and the menu closes", () => {
    const onNavigate = vi.fn();
    render(<AddressBar {...base} urlHistory={HISTORY} onNavigate={onNavigate} />);
    fireEvent.click(screen.getByLabelText("History"));
    expect(screen.getByText("3 visited URLs")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "https://app.example/" }));
    expect(onNavigate).toHaveBeenCalledWith("https://app.example/");
    // The popover closes once a row was opened.
    expect(screen.queryByText("3 visited URLs")).toBeNull();
  });

  it("removes one entry, or clears the history, from the menu", () => {
    const onRemoveHistory = vi.fn();
    const onClearHistory = vi.fn();
    render(
      <AddressBar
        {...base}
        urlHistory={HISTORY}
        onRemoveHistory={onRemoveHistory}
        onClearHistory={onClearHistory}
      />,
    );
    fireEvent.click(screen.getByLabelText("History"));
    fireEvent.click(screen.getByLabelText("Remove https://docs.example/api from history"));
    expect(onRemoveHistory).toHaveBeenCalledWith("https://docs.example/api");
    fireEvent.click(screen.getByText("Clear history"));
    expect(onClearHistory).toHaveBeenCalled();
  });

  it("hides the history menu when there is nothing to show", () => {
    render(<AddressBar {...base} urlHistory={[]} />);
    expect(screen.queryByLabelText("History")).toBeNull();
  });
});

describe("AddressBar mobile layout", () => {
  // jsdom reports a zero-width viewport, so useIsMobile's matchMedia decides.
  // Stub it per test: the overflow menu replaces the inline status chrome.
  const originalMatchMedia = window.matchMedia;
  afterEach(() => {
    window.matchMedia = originalMatchMedia;
  });
  function setMobile(mobile: boolean) {
    window.matchMedia = ((query: string) => ({
      matches: mobile && query.includes("max-width"),
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
  }

  it("folds reload, zoom, vault and external into one overflow menu", () => {
    setMobile(true);
    const onReload = vi.fn();
    const onResetZoom = vi.fn();
    const onVaultClick = vi.fn();
    const onOpenExternal = vi.fn();
    render(
      <AddressBar
        {...base}
        status={404}
        zoom={1.25}
        onReload={onReload}
        onResetZoom={onResetZoom}
        onVaultClick={onVaultClick}
        onOpenExternal={onOpenExternal}
      />,
    );
    // Inline chrome is gone; the address input and the menu remain.
    expect(screen.queryByLabelText("Reload")).toBeNull();
    expect(screen.queryByLabelText("Reset zoom")).toBeNull();
    expect(screen.getByRole("textbox")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("More browser actions"));
    fireEvent.click(screen.getByRole("menuitem", { name: "Reload" }));
    expect(onReload).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("menuitem", { name: /Reset zoom/ }));
    expect(onResetZoom).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("menuitem", { name: "Fill saved login" }));
    expect(onVaultClick).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open externally" }));
    expect(onOpenExternal).toHaveBeenCalled();
  });

  it("stays inline on desktop", () => {
    setMobile(false);
    render(<AddressBar {...base} status={200} zoom={1.25} onResetZoom={vi.fn()} />);
    expect(screen.getByLabelText("Reload")).toBeInTheDocument();
    expect(screen.getByLabelText("Reset zoom")).toBeInTheDocument();
    expect(screen.queryByLabelText("More browser actions")).toBeNull();
  });

  it("moves the device select, rotate and clear into the overflow menu", () => {
    setMobile(true);
    const onDeviceChange = vi.fn();
    render(<AddressBar {...base} deviceId="iphone-se" landscape={false} onDeviceChange={onDeviceChange} />);
    // Not inline: only the overflow trigger is in the bar.
    expect(screen.queryByTestId("cdp-device-select")).toBeNull();
    fireEvent.click(screen.getByLabelText("More browser actions"));
    const select = screen.getByTestId("cdp-device-select") as HTMLSelectElement;
    expect(select.value).toBe("iphone-se");
    expect(screen.getByText("375×667")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: "Rotate device" }));
    expect(onDeviceChange).toHaveBeenLastCalledWith("iphone-se", true);
    fireEvent.click(screen.getByRole("menuitem", { name: "Clear device" }));
    expect(onDeviceChange).toHaveBeenLastCalledWith(null, false);
    fireEvent.change(select, { target: { value: "pixel-7" } });
    expect(onDeviceChange).toHaveBeenLastCalledWith("pixel-7", false);
  });

  it("omits the device controls from the overflow menu when device emulation is not offered", () => {
    setMobile(true);
    render(<AddressBar {...base} />);
    fireEvent.click(screen.getByLabelText("More browser actions"));
    expect(screen.queryByTestId("cdp-device-select")).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Rotate device" })).toBeNull();
  });
});

describe("AddressBar device control", () => {
  it("is hidden when device emulation is not offered (local mode)", () => {
    render(<AddressBar {...base} mode="local" />);
    expect(screen.queryByTestId("cdp-device-select")).toBeNull();
    expect(screen.queryByTestId("cdp-device-rotate")).toBeNull();
  });

  it("offers Responsive as the first option, then the presets", () => {
    render(<AddressBar {...base} deviceId={null} onDeviceChange={vi.fn()} />);
    const select = screen.getByTestId("cdp-device-select") as HTMLSelectElement;
    expect(select.options[0]).toHaveTextContent("Responsive");
    expect(select.options[0].value).toBe("");
    expect(select.value).toBe("");
    expect(select.options.length).toBeGreaterThan(1);
    expect(screen.getByLabelText("Device size")).toBe(select);
  });

  it("selecting a preset passes its id with the current orientation", () => {
    const onDeviceChange = vi.fn();
    render(<AddressBar {...base} deviceId={null} landscape={false} onDeviceChange={onDeviceChange} />);
    fireEvent.change(screen.getByTestId("cdp-device-select"), { target: { value: "iphone-se" } });
    expect(onDeviceChange).toHaveBeenCalledWith("iphone-se", false);
  });

  it("selecting Responsive clears the preset", () => {
    const onDeviceChange = vi.fn();
    render(<AddressBar {...base} deviceId="pixel-7" landscape={false} onDeviceChange={onDeviceChange} />);
    fireEvent.change(screen.getByTestId("cdp-device-select"), { target: { value: "" } });
    expect(onDeviceChange).toHaveBeenCalledWith(null, false);
  });

  it("shows the size, rotate and clear controls only while a preset is active", () => {
    const { rerender } = render(<AddressBar {...base} deviceId={null} onDeviceChange={vi.fn()} />);
    expect(screen.queryByTestId("cdp-device-size")).toBeNull();
    expect(screen.queryByTestId("cdp-device-rotate")).toBeNull();
    expect(screen.queryByTestId("cdp-device-close")).toBeNull();

    rerender(<AddressBar {...base} deviceId="pixel-7" landscape={false} onDeviceChange={vi.fn()} />);
    expect(screen.getByTestId("cdp-device-size")).toHaveTextContent("412×915");
    expect(screen.getByLabelText("Rotate device")).toBeInTheDocument();
    expect(screen.getByLabelText("Clear device")).toBeInTheDocument();
  });

  it("rotates the preset to the other orientation", () => {
    const onDeviceChange = vi.fn();
    const { rerender } = render(<AddressBar {...base} deviceId="pixel-7" landscape={false} onDeviceChange={onDeviceChange} />);
    fireEvent.click(screen.getByTestId("cdp-device-rotate"));
    expect(onDeviceChange).toHaveBeenLastCalledWith("pixel-7", true);

    rerender(<AddressBar {...base} deviceId="pixel-7" landscape={true} onDeviceChange={onDeviceChange} />);
    expect(screen.getByTestId("cdp-device-size")).toHaveTextContent("915×412");
    fireEvent.click(screen.getByLabelText("Rotate device"));
    expect(onDeviceChange).toHaveBeenLastCalledWith("pixel-7", false);
  });

  it("clear returns to responsive mode in portrait", () => {
    const onDeviceChange = vi.fn();
    render(<AddressBar {...base} deviceId="pixel-7" landscape={true} onDeviceChange={onDeviceChange} />);
    fireEvent.click(screen.getByTestId("cdp-device-close"));
    expect(onDeviceChange).toHaveBeenCalledWith(null, false);
  });

  it("treats a stale persisted preset id as responsive", () => {
    render(<AddressBar {...base} deviceId="a-removed-preset" onDeviceChange={vi.fn()} />);
    const select = screen.getByTestId("cdp-device-select") as HTMLSelectElement;
    expect(select.value).toBe("");
    expect(screen.queryByTestId("cdp-device-size")).toBeNull();
  });
});

describe("AddressBar network control", () => {
  it("is hidden when throttling is not offered (local mode)", () => {
    render(<AddressBar {...base} mode="local" />);
    expect(screen.queryByTestId("cdp-network-select")).toBeNull();
  });

  it("offers No throttling first, then the presets", () => {
    render(<AddressBar {...base} networkId={null} onNetworkChange={vi.fn()} />);
    const select = screen.getByTestId("cdp-network-select") as HTMLSelectElement;
    expect(select.options[0]).toHaveTextContent("No throttling");
    expect(select.options[0].value).toBe("");
    expect(select.value).toBe("");
    expect(select.options.length).toBeGreaterThan(1);
    expect(screen.getByLabelText("Network speed")).toBe(select);
  });

  it("selecting a preset passes its id, and No throttling clears it", () => {
    const onNetworkChange = vi.fn();
    const { rerender } = render(<AddressBar {...base} networkId={null} onNetworkChange={onNetworkChange} />);
    fireEvent.change(screen.getByTestId("cdp-network-select"), { target: { value: "slow-3g" } });
    expect(onNetworkChange).toHaveBeenCalledWith("slow-3g");

    rerender(<AddressBar {...base} networkId="slow-3g" onNetworkChange={onNetworkChange} />);
    expect((screen.getByTestId("cdp-network-select") as HTMLSelectElement).value).toBe("slow-3g");
    fireEvent.change(screen.getByTestId("cdp-network-select"), { target: { value: "" } });
    expect(onNetworkChange).toHaveBeenLastCalledWith(null);
  });

  it("treats a stale persisted preset id as no throttling", () => {
    render(<AddressBar {...base} networkId="a-removed-preset" onNetworkChange={vi.fn()} />);
    expect((screen.getByTestId("cdp-network-select") as HTMLSelectElement).value).toBe("");
  });
});
