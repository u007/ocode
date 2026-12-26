import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import MobileSidePane from "./MobileSidePane";

vi.mock("./MobilePanel", () => ({
  default: () => <div data-testid="mobile-panel-stub" />,
}));

describe("MobileSidePane", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    cleanup();
    localStorage.clear();
  });

  it("renders the phone header, the mirror, and a close button", () => {
    render(<MobileSidePane onClose={vi.fn()} />);

    expect(screen.getByText("Phone")).toBeTruthy();
    expect(screen.getByTestId("mobile-panel-stub")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close phone preview" })).toBeTruthy();
  });

  it("calls onClose when the close button is clicked", () => {
    const onClose = vi.fn();
    render(<MobileSidePane onClose={onClose} />);

    fireEvent.click(screen.getByRole("button", { name: "Close phone preview" }));

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("exposes a right-side resize separator at the default width", () => {
    render(<MobileSidePane onClose={vi.fn()} />);

    const separator = screen.getByRole("separator", { name: "Resize phone preview" });
    expect(separator.getAttribute("aria-valuenow")).toBe("400");
    expect(separator.getAttribute("aria-valuemin")).toBe("320");
    expect(separator.getAttribute("aria-valuemax")).toBe("900");
  });
});
