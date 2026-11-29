import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import PreviewHost from "./PreviewHost";

vi.mock("../../api/client", () => ({
  api: {
    putSessionViewer: vi.fn(() => Promise.resolve()),
    deleteSessionViewer: vi.fn(() => Promise.resolve()),
    checkFileAccess: vi.fn(() => Promise.resolve()),
    fetchFileRaw: vi.fn(),
    getFileContent: vi.fn(),
    saveFileContent: vi.fn(),
    openFileWithOS: vi.fn(),
    grantFilePath: vi.fn(),
  },
}));
vi.mock("../Browser/BrowserPanel", () => ({
  BrowserPanel: () => <div data-testid="browser-panel" />,
}));
vi.mock("./PreviewSurface", () => ({
  default: () => <div data-testid="preview-surface" />,
}));
vi.mock("../../lib/eventBus", () => ({
  eventBus: { on: () => () => undefined },
}));
vi.mock("../Files/FileEditor", () => ({ default: () => null }));

describe("PreviewHost artifact surface", () => {
  beforeEach(() => {
    localStorage.clear();
    window.history.replaceState({}, "", "/");
  });

  it("shows a sandboxed artifact iframe for an http wrapper URL", () => {
    const wrapper = "http://localhost:3000/p/a1/tok/~bridge";
    window.history.replaceState(
      {},
      "",
      `/?artifact=${encodeURIComponent(wrapper)}`,
    );

    render(
      <PreviewHost
        stateKey="side:chat:artifact-test"
        projectRoot="/proj"
        request={null}
        nonce={0}
      />,
    );

    fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));

    const frame = screen.getByTitle("Artifact preview");
    const src = new URL(frame.getAttribute("src") ?? "");
    expect(`${src.origin}${src.pathname}`).toBe(wrapper);
    expect(src.searchParams.get("embedOrigin")).toBe(window.location.origin);
    expect(frame.getAttribute("sandbox")).toBe("allow-scripts");
    expect(frame.getAttribute("sandbox")).not.toContain("allow-same-origin");
  });

  it("passes a hub grant through as the wrapper access param", () => {
    vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "https://hub.example.com");
    try {
      window.history.replaceState(
        {},
        "",
        `/?artifact=${encodeURIComponent("https://hub.example.com/p/a1/tok/~bridge")}&grant=signed-grant`,
      );
      render(
        <PreviewHost
          stateKey="side:chat:artifact-grant"
          projectRoot="/proj"
          request={null}
          nonce={0}
        />,
      );
      fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
      const src = new URL(
        screen.getByTitle("Artifact preview").getAttribute("src") ?? "",
      );
      expect(src.searchParams.get("access")).toBe("signed-grant");
    } finally {
      vi.unstubAllEnvs();
    }
  });

  it("does not send the page grant to the app's own origin", () => {
    vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "https://hub.example.com");
    try {
      window.history.replaceState(
        {},
        "",
        `/?artifact=${encodeURIComponent(`${window.location.origin}/p/a1/tok/~bridge`)}&grant=signed-grant`,
      );
      render(
        <PreviewHost
          stateKey="side:chat:artifact-grant-app-origin"
          projectRoot="/proj"
          request={null}
          nonce={0}
        />,
      );
      fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
      const src = new URL(
        screen.getByTitle("Artifact preview").getAttribute("src") ?? "",
      );
      expect(src.searchParams.get("access")).toBeNull();
    } finally {
      vi.unstubAllEnvs();
    }
  });

  it("keeps the access token the wrapper URL already carries", () => {
    vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "https://hub.example.com");
    try {
      window.history.replaceState(
        {},
        "",
        `/?artifact=${encodeURIComponent("https://hub.example.com/p/a1/tok/~bridge?access=own-token")}&grant=page-grant`,
      );
      render(
        <PreviewHost
          stateKey="side:chat:artifact-grant-existing"
          projectRoot="/proj"
          request={null}
          nonce={0}
        />,
      );
      fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
      const src = new URL(
        screen.getByTitle("Artifact preview").getAttribute("src") ?? "",
      );
      expect(src.searchParams.get("access")).toBe("own-token");
    } finally {
      vi.unstubAllEnvs();
    }
  });

  it("does not frame the app itself when ?artifact= is absent", () => {
    window.history.replaceState({}, "", "/");
    render(
      <PreviewHost
        stateKey="side:chat:artifact-absent"
        projectRoot="/proj"
        request={null}
        nonce={0}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
    expect(screen.queryByTitle("Artifact preview")).toBeNull();
    expect(screen.getByText(/No artifact URL/)).toBeDefined();
  });

  it("refuses a wrapper URL on another origin", () => {
    window.history.replaceState(
      {},
      "",
      `/?artifact=${encodeURIComponent("https://evil.example/p/a1/tok/~bridge")}`,
    );
    render(
      <PreviewHost
        stateKey="side:chat:artifact-foreign"
        projectRoot="/proj"
        request={null}
        nonce={0}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
    expect(screen.queryByTitle("Artifact preview")).toBeNull();
  });

  it("refuses a non-http artifact URL", () => {
    window.history.replaceState({}, "", "/?artifact=javascript:alert(1)");

    render(
      <PreviewHost
        stateKey="side:chat:artifact-test-2"
        projectRoot="/proj"
        request={null}
        nonce={0}
      />,
    );

    fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
    expect(screen.queryByTitle("Artifact preview")).toBeNull();
    expect(screen.getByText(/No artifact URL/)).toBeDefined();
  });

  describe("VITE_ARTIFACT_HUB_ORIGIN", () => {
    afterEach(() => {
      vi.unstubAllEnvs();
    });

    it("loads a hub artifact when the configured origin has a trailing slash", () => {
      vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "https://hub.example.com/");
      const hubArtifact = "https://hub.example.com/p/a1/tok/~bridge";
      window.history.replaceState(
        {},
        "",
        `/?artifact=${encodeURIComponent(hubArtifact)}`,
      );
      render(
        <PreviewHost
          stateKey="side:chat:artifact-hub-trailing-slash"
          projectRoot="/proj"
          request={null}
          nonce={0}
        />,
      );
      fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
      const src = new URL(
        screen.getByTitle("Artifact preview").getAttribute("src") ?? "",
      );
      expect(`${src.origin}${src.pathname}`).toBe(hubArtifact);
    });

    it("refuses a hub artifact and reports an invalid configured origin", () => {
      vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "not a url");
      const errorSpy = vi
        .spyOn(console, "error")
        .mockImplementation(() => undefined);
      try {
        window.history.replaceState(
          {},
          "",
          `/?artifact=${encodeURIComponent("https://hub.example.com/p/a1/tok/~bridge")}`,
        );
        render(
          <PreviewHost
            stateKey="side:chat:artifact-hub-invalid"
            projectRoot="/proj"
            request={null}
            nonce={0}
          />,
        );
        fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
        expect(screen.queryByTitle("Artifact preview")).toBeNull();
        expect(errorSpy).toHaveBeenCalled();
        expect(String(errorSpy.mock.calls[0]?.[0])).toContain(
          "VITE_ARTIFACT_HUB_ORIGIN",
        );
      } finally {
        errorSpy.mockRestore();
      }
    });

    it("still loads a same-origin artifact when the hub origin is invalid", () => {
      vi.stubEnv("VITE_ARTIFACT_HUB_ORIGIN", "not a url");
      const errorSpy = vi
        .spyOn(console, "error")
        .mockImplementation(() => undefined);
      try {
        window.history.replaceState(
          {},
          "",
          `/?artifact=${encodeURIComponent(`${window.location.origin}/p/a1/tok/~bridge`)}`,
        );
        render(
          <PreviewHost
            stateKey="side:chat:artifact-same-origin-invalid-hub"
            projectRoot="/proj"
            request={null}
            nonce={0}
          />,
        );
        fireEvent.click(screen.getByRole("tab", { name: "Artifact" }));
        expect(screen.getByTitle("Artifact preview")).toBeDefined();
      } finally {
        errorSpy.mockRestore();
      }
    });
  });
});
