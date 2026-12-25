// Full-width Preview sub-tab: a file outside the project opens in place. The
// file surfaces read any absolute path, so there is no access probe, no grant
// and no prompt in front of the viewer.
import { render, screen } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import PreviewTabPage from "./PreviewTabPage";
import { api } from "../../api/client";

vi.mock("../../api/client", () => ({
  api: { checkFileAccess: vi.fn(), grantFilePath: vi.fn(), getFileContent: vi.fn() },
}));
vi.mock("../Files/FilePicker", () => ({ default: () => null }));
vi.mock("./PreviewSurface", () => ({
  default: ({ path, projectRoot }: { path: string; projectRoot?: string }) => (
    <div data-testid="preview-surface" data-path={path} data-root={projectRoot ?? ""} />
  ),
}));

const OUTSIDE = "/elsewhere/shots/a.png";

describe("PreviewTabPage opens files outside the project in place", () => {
  beforeEach(() => {
    vi.mocked(api.checkFileAccess).mockReset();
    vi.mocked(api.grantFilePath).mockReset();
  });

  it("shows an outside-root file straight away, with no grant prompt", async () => {
    render(<PreviewTabPage projectRoot="/proj" nonce={1} request={{ path: OUTSIDE, kind: "image", page: 1 }} />);

    const surface = await screen.findByTestId("preview-surface");
    expect(surface.getAttribute("data-path")).toBe(OUTSIDE);
    expect(surface.getAttribute("data-root")).toBe("/proj");
    expect(screen.queryByRole("button", { name: /grant/i })).toBeNull();
  });

  it("neither probes access nor grants a folder to open an outside file", async () => {
    render(<PreviewTabPage projectRoot="/proj" nonce={1} request={{ path: OUTSIDE, kind: "image", page: 1 }} />);

    await screen.findByTestId("preview-surface");
    expect(api.checkFileAccess).not.toHaveBeenCalled();
    expect(api.grantFilePath).not.toHaveBeenCalled();
  });

  it("opens a relative outside path as given, against the project root", async () => {
    render(
      <PreviewTabPage
        projectRoot="/Users/x/proj"
        nonce={1}
        request={{ path: "../Downloads/pic.png", kind: "image", page: 1 }}
      />,
    );

    const surface = await screen.findByTestId("preview-surface");
    expect(surface.getAttribute("data-path")).toBe("../Downloads/pic.png");
    expect(surface.getAttribute("data-root")).toBe("/Users/x/proj");
  });
});
