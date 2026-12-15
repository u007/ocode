import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { api } from "../../api/client";
import { saveResponseAsFile } from "../../lib/saveBlob";
import CloudFileTree from "./CloudFileTree";

vi.mock("../../lib/saveBlob", () => ({ saveResponseAsFile: vi.fn(async () => {}) }));

/**
 * Cloud browsing lives in the Files tab. Hub connections (kakiit) are scoped
 * to the active project: their tokens are registered in that project's
 * manager, so every hub call names the project. Local connectors live in the
 * default manager and must never receive a project.
 */
const PROJECT = "/work/my-app";
const OTHER_PROJECT = "/work/other";
const HOST = "user@box";
const FUTURE = "2099-01-01T00:00:00Z";
const PAST = "2001-01-01T00:00:00Z";
const HUB_ID = "9f3ac2d1e0";

const HUB = [
  { provider: "dropbox", connection_id: HUB_ID, root_path: "/Backups", expires_at: FUTURE },
];
// The local entry reuses the hub id on purpose: the tree must list it once.
const LOCAL = [
  { id: "gdrive-main", provider: "google-drive" },
  { id: HUB_ID, provider: "dropbox" },
];
const FILE = { id: "f1", name: "a.txt", path: "a.txt", is_dir: false, size: 2 };

const originals: Record<string, unknown> = {};
const METHODS = [
  "listHubCloudConnections",
  "listCloudConnectors",
  "browseCloudConnector",
  "refreshHubCloudToken",
  "uploadCloudConnector",
  "deleteCloudConnector",
  "downloadCloudConnector",
] as const;

let listHub: ReturnType<typeof vi.fn>;
let listLocal: ReturnType<typeof vi.fn>;
let browse: ReturnType<typeof vi.fn>;
let refresh: ReturnType<typeof vi.fn>;
let download: ReturnType<typeof vi.fn>;

beforeEach(() => {
  cleanup();
  for (const key of METHODS) originals[key] = (api as any)[key];

  listHub = vi.fn(async () => HUB);
  listLocal = vi.fn(async () => LOCAL);
  browse = vi.fn(async () => []);
  refresh = vi.fn(async () => ({ access_token: "t", expires_at: FUTURE }));
  download = vi.fn(async () => new Response("hi"));

  Object.assign(api, {
    listHubCloudConnections: listHub,
    listCloudConnectors: listLocal,
    browseCloudConnector: browse,
    refreshHubCloudToken: refresh,
    uploadCloudConnector: vi.fn(async () => undefined),
    deleteCloudConnector: vi.fn(async () => ({ status: "ok" })),
    downloadCloudConnector: download,
  });
  vi.mocked(saveResponseAsFile).mockClear();
});

afterEach(() => {
  for (const [key, value] of Object.entries(originals)) (api as any)[key] = value;
  cleanup();
  vi.restoreAllMocks();
});

function renderTree(props: { projectPath?: string; projectHost?: string; onOpenFile?: (t: any) => void } = {}) {
  return render(
    <CloudFileTree
      projectPath={PROJECT}
      projectHost={HOST}
      {...props}
    />,
  );
}

describe("CloudFileTree — listing", () => {
  it("labels hub rows by provider name and lists a shared id once", async () => {
    renderTree();

    expect(await screen.findByText("Dropbox")).toBeTruthy();
    expect(screen.getByText("gdrive-main")).toBeTruthy();
    expect(screen.queryByText(HUB_ID)).toBeNull();
    // The local duplicate of the hub id is dropped, so no second dropbox row.
    expect(screen.queryByText("(dropbox)")).toBeNull();
    expect(listHub).toHaveBeenCalledWith(PROJECT, HOST);
  });

  it("skips the hub listing when no project is selected", async () => {
    renderTree({ projectPath: undefined });

    expect(await screen.findByText("gdrive-main")).toBeTruthy();
    expect(listHub).not.toHaveBeenCalled();
    expect(screen.queryByText("Dropbox")).toBeNull();
  });

  it("reloads and clears the tree when the project changes", async () => {
    browse.mockResolvedValueOnce([FILE]);
    const { rerender } = renderTree();
    fireEvent.click(await screen.findByText("Dropbox"));
    expect(await screen.findByText("a.txt")).toBeTruthy();

    rerender(<CloudFileTree projectPath={OTHER_PROJECT} projectHost={HOST} />);

    await waitFor(() => expect(listHub).toHaveBeenCalledWith(OTHER_PROJECT, HOST));
    await waitFor(() => expect(screen.queryByText("a.txt")).toBeNull());
  });
});

describe("CloudFileTree — errors", () => {
  it("shows a load failure visibly and logs it", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    listHub.mockRejectedValueOnce(new Error("kakiit down"));
    renderTree();

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toMatch(/unreachable/i);
    // Local connectors still list when the hub is down.
    expect(screen.getByText("gdrive-main")).toBeTruthy();
    expect(consoleError).toHaveBeenCalled();
  });

  it("shows a browse failure visibly instead of an empty folder", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    browse.mockRejectedValueOnce(new Error("permission denied"));
    renderTree();

    fireEvent.click(await screen.findByText("gdrive-main"));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("permission denied");
  });
});

describe("CloudFileTree — hub routing", () => {
  it("browses a hub root with project and host, a local root with host only", async () => {
    renderTree();

    fireEvent.click(await screen.findByText("Dropbox"));
    await waitFor(() =>
      expect(browse).toHaveBeenCalledWith(HUB_ID, "", HOST, PROJECT),
    );

    fireEvent.click(screen.getByText("gdrive-main"));
    await waitFor(() =>
      expect(browse).toHaveBeenCalledWith("gdrive-main", "", HOST, undefined),
    );
  });

  it("leaves an expired hub token to the server: the tree never refreshes it", async () => {
    // The file route refreshes an expired or unregistered connection itself, so
    // the browse carries only the project and host.
    listHub.mockResolvedValueOnce([{ ...HUB[0], expires_at: PAST }]);
    renderTree();

    fireEvent.click(await screen.findByText("Dropbox"));
    await waitFor(() =>
      expect(browse).toHaveBeenCalledWith(HUB_ID, "", HOST, PROJECT),
    );
    expect(refresh).not.toHaveBeenCalled();
  });

  it("opens a hub file with project and host", async () => {
    const onOpenFile = vi.fn();
    browse.mockResolvedValueOnce([FILE]);
    renderTree({ onOpenFile });

    fireEvent.click(await screen.findByText("Dropbox"));
    fireEvent.click(await screen.findByText("a.txt"));
    await waitFor(() =>
      expect(onOpenFile).toHaveBeenLastCalledWith({
        connectorId: HUB_ID,
        path: "a.txt",
        project: PROJECT,
        host: HOST,
      }),
    );
  });

  it("opens a local file with no project", async () => {
    const onOpenFile = vi.fn();
    browse.mockResolvedValueOnce([FILE]);
    renderTree({ onOpenFile });

    fireEvent.click(await screen.findByText("gdrive-main"));
    fireEvent.click(await screen.findByText("a.txt"));
    await waitFor(() =>
      expect(onOpenFile).toHaveBeenLastCalledWith({
        connectorId: "gdrive-main",
        path: "a.txt",
        project: undefined,
        host: HOST,
      }),
    );
  });

  it("downloads a hub file with its project and saves it", async () => {
    browse.mockResolvedValueOnce([FILE]);
    renderTree();

    fireEvent.click(await screen.findByText("Dropbox"));
    fireEvent.click(await screen.findByRole("button", { name: "Download a.txt" }));
    await waitFor(() =>
      expect(download).toHaveBeenCalledWith(HUB_ID, "a.txt", HOST, PROJECT),
    );
    await waitFor(() => expect(saveResponseAsFile).toHaveBeenCalled());
    expect(vi.mocked(saveResponseAsFile).mock.calls[0][1]).toBe("a.txt");
  });
});
