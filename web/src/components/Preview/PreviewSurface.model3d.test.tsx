import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, waitFor } from "@testing-library/react";
import PreviewSurface from "./PreviewSurface";

// Records every mount of the 3D viewer. The real viewer builds a WebGL renderer,
// which jsdom cannot construct; what matters here is whether PreviewSurface
// remounts it when the model changes (remount = fresh notes/dirty/stale state).
const mounts = vi.hoisted(() => [] as string[]);

vi.mock("./Model3DViewer", async () => {
  const React = await import("react");
  return {
    default: ({ path }: { path: string }) => {
      // Empty deps: records real mounts only, so a path change without a remount is caught.
      React.useEffect(() => {
        mounts.push(path);
      }, []);
      return <div className="model3d" data-path={path} />;
    },
  };
});

describe("PreviewSurface model3d remount", () => {
  beforeEach(() => {
    mounts.length = 0;
  });

  it("remounts the 3D viewer when the model path changes", async () => {
    const { rerender, container } = render(
      <PreviewSurface path="/a.glb" kind="model3d" projectRoot="/proj" />,
    );
    await waitFor(() => expect(mounts).toEqual(["/a.glb"]));

    rerender(<PreviewSurface path="/b.glb" kind="model3d" projectRoot="/proj" />);
    await waitFor(() => expect(mounts).toEqual(["/a.glb", "/b.glb"]));
    expect(container.querySelector(".model3d")?.getAttribute("data-path")).toBe("/b.glb");
  });

  it("remounts when the same relative path belongs to another project", async () => {
    const { rerender } = render(
      <PreviewSurface path="/models/chair.glb" kind="model3d" projectRoot="/proj-a" />,
    );
    await waitFor(() => expect(mounts).toHaveLength(1));

    rerender(<PreviewSurface path="/models/chair.glb" kind="model3d" projectRoot="/proj-b" />);
    await waitFor(() => expect(mounts).toHaveLength(2));
  });

  it("does not remount on a live-reload revision bump for the same model", async () => {
    const { rerender } = render(
      <PreviewSurface path="/a.glb" kind="model3d" projectRoot="/proj" revision={1} />,
    );
    await waitFor(() => expect(mounts).toHaveLength(1));

    rerender(<PreviewSurface path="/a.glb" kind="model3d" projectRoot="/proj" revision={2} />);
    // Let any (incorrect) remount flush before asserting it did not happen.
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(mounts).toHaveLength(1);
  });
});
