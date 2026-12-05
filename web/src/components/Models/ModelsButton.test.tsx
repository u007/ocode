import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ModelsButton } from "./ModelsButton";

afterEach(() => {
  cleanup();
});

describe("ModelsButton", () => {
  it("is always rendered, labelled Models, and calls onClick", () => {
    const onClick = vi.fn();
    render(<ModelsButton onClick={onClick} />);
    const button = screen.getByRole("button", { name: "Models" });
    expect(button).toHaveAttribute("type", "button");
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
