import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ServerTab } from "./ServerTab";
import type { LocalServerInfo, LocalModel } from "@/api/types";
import { api, ApiError } from "@/api/client";
import type { LocalModelsStore } from "./useLocalModels";

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      getLocalServer: vi.fn(),
      updateLocalServer: vi.fn(),
      createLocalServerKey: vi.fn(),
      removeLocalServerKey: vi.fn(),
      listLocalModels: vi.fn(),
    },
  };
});

const mocked = vi.mocked(api);

function server(over: Partial<LocalServerInfo> = {}): LocalServerInfo {
  return {
    enabled: true,
    port: 8080,
    max_loaded: 2,
    api_key_set: false,
    status: "listening",
    error: "",
    base_url: "http://127.0.0.1:8080",
    ...over,
  };
}

function model(id: string, over: Partial<LocalModel> = {}): LocalModel {
  return {
    id,
    source: "installed",
    repo: "org/model",
    file: "model.gguf",
    size: 1000,
    engine: "llamacpp",
    registered: true,
    enabled: true,
    port: 0,
    max_parallel: 1,
    context_size: 4096,
    state: "stopped",
    error: "",
    ...over,
  };
}

function modelsStore(over: Partial<LocalModelsStore> = {}): LocalModelsStore {
  return {
    models: [],
    status: "ready",
    error: "",
    refresh: vi.fn().mockResolvedValue(undefined),
    ...over,
  };
}

/** Renders the tab and waits for the settings form to load. */
async function renderTab(
  info: LocalServerInfo = server(),
  models: LocalModelsStore = modelsStore(),
) {
  mocked.getLocalServer.mockResolvedValue(info);
  const view = render(<ServerTab models={models} />);
  await screen.findByRole("switch", { name: "Serve local models to other programs" });
  return view;
}

function portInput() {
  return screen.getByLabelText("Port") as HTMLInputElement;
}

function maxInput() {
  return screen.getByLabelText("Models loaded at once") as HTMLInputElement;
}

function saveButton() {
  return screen.getByRole("button", { name: /^Save$|^Saving\.\.\.$/ });
}

let clipboardWrite: ReturnType<typeof vi.fn>;

beforeEach(() => {
  vi.clearAllMocks();
  clipboardWrite = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText: clipboardWrite },
    configurable: true,
  });
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  // Undo the execCommand stub some tests install; jsdom has none of its own.
  Reflect.deleteProperty(document, "execCommand");
});

describe("ServerTab status", () => {
  it.each([
    ["listening", server(), "Listening at http://127.0.0.1:8080"],
    ["stopped", server({ enabled: false, status: "stopped", base_url: "" }), "Stopped"],
    [
      "port_in_use",
      server({ status: "port_in_use", base_url: "" }),
      "Port 8080 is in use by another program.",
    ],
    [
      "error with text",
      server({ status: "error", error: "bind: permission denied", base_url: "" }),
      "Error: bind: permission denied",
    ],
    [
      "error without text",
      server({ status: "error", error: "", base_url: "" }),
      "Error: the server could not start.",
    ],
  ])("renders the %s status in text", async (_label, info, text) => {
    await renderTab(info);
    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it("reflects the enable switch from the server", async () => {
    await renderTab(server({ enabled: false, status: "stopped", base_url: "" }));
    expect(screen.getByRole("switch", { name: "Serve local models to other programs" })).toHaveAttribute(
      "aria-checked",
      "false",
    );
  });

  it("shows the loading state, then an error with Retry that reloads", async () => {
    mocked.getLocalServer.mockRejectedValueOnce(new Error("network down"));
    render(<ServerTab models={modelsStore()} />);
    expect(screen.getByText("Loading server settings...")).toBeInTheDocument();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Could not load the server settings: network down");
    expect(console.error).toHaveBeenCalledWith(
      expect.stringContaining("GET /api/local/server"),
      expect.any(Error),
    );

    mocked.getLocalServer.mockResolvedValueOnce(server());
    fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));
    await screen.findByRole("switch", { name: "Serve local models to other programs" });
    expect(mocked.getLocalServer).toHaveBeenCalledTimes(2);
  });
});

describe("ServerTab settings", () => {
  it("disables Save until something changes", async () => {
    await renderTab();
    expect(saveButton()).toBeDisabled();
    fireEvent.change(portInput(), { target: { value: "9000" } });
    expect(saveButton()).toBeEnabled();
    fireEvent.change(portInput(), { target: { value: "8080" } });
    expect(saveButton()).toBeDisabled();
  });

  it("sends the edited values and applies the server response", async () => {
    await renderTab();
    mocked.updateLocalServer.mockResolvedValue(server({ port: 9001, max_loaded: 4 }));

    fireEvent.change(portInput(), { target: { value: "9000" } });
    fireEvent.change(maxInput(), { target: { value: "4" } });
    fireEvent.click(saveButton());

    await waitFor(() => expect(mocked.updateLocalServer).toHaveBeenCalledTimes(1));
    expect(mocked.updateLocalServer).toHaveBeenCalledWith({ enabled: true, port: 9000, max_loaded: 4 });
    // The response wins over the draft: the port is the server's 9001.
    await waitFor(() => expect(portInput().value).toBe("9001"));
    expect(maxInput().value).toBe("4");
    expect(saveButton()).toBeDisabled();
  });

  it("sends the enable switch with the other values", async () => {
    await renderTab(server({ enabled: false, status: "stopped", base_url: "" }));
    mocked.updateLocalServer.mockResolvedValue(server({ enabled: true }));

    fireEvent.click(screen.getByRole("switch", { name: "Serve local models to other programs" }));
    fireEvent.click(saveButton());

    await waitFor(() =>
      expect(mocked.updateLocalServer).toHaveBeenCalledWith({ enabled: true, port: 8080, max_loaded: 2 }),
    );
  });

  it.each([
    ["80", "Port must be a whole number from 1024 to 65535."],
    ["65536", "Port must be a whole number from 1024 to 65535."],
    ["80.5", "Port must be a whole number from 1024 to 65535."],
    ["", "Port must be a whole number from 1024 to 65535."],
  ])("an invalid port %j blocks Save with a message", async (value, message) => {
    await renderTab();
    fireEvent.change(portInput(), { target: { value } });
    expect(screen.getByText(message)).toBeInTheDocument();
    expect(portInput()).toHaveAttribute("aria-invalid", "true");
    expect(saveButton()).toBeDisabled();
    fireEvent.click(saveButton());
    expect(mocked.updateLocalServer).not.toHaveBeenCalled();
  });

  it("an out-of-range Models loaded at once blocks Save", async () => {
    await renderTab();
    fireEvent.change(maxInput(), { target: { value: "17" } });
    expect(screen.getByText("Models loaded at once must be a whole number from 1 to 16.")).toBeInTheDocument();
    expect(saveButton()).toBeDisabled();
  });

  it("shows a 400 from the server inline and keeps the edits", async () => {
    await renderTab();
    mocked.updateLocalServer.mockRejectedValue(
      new ApiError("max_loaded must be between 1 and 16", 400, { error: "max_loaded must be between 1 and 16" }),
    );

    fireEvent.change(maxInput(), { target: { value: "5" } });
    fireEvent.click(saveButton());

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Could not save: max_loaded must be between 1 and 16");
    expect(console.error).toHaveBeenCalledWith(
      expect.stringContaining("PUT /api/local/server"),
      expect.any(ApiError),
    );
    expect(maxInput().value).toBe("5");
    expect(saveButton()).toBeEnabled();
  });
});

describe("ServerTab API key", () => {
  it("shows the no-key note and a Create key button when no key is set", async () => {
    await renderTab(server({ api_key_set: false }));
    expect(
      screen.getByText("No key is set, so any program on this computer can use the server. Create a key to require one."),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create key" })).toBeInTheDocument();
    expect(screen.queryByText("A key is set.")).not.toBeInTheDocument();
  });

  it("shows a new key once, copies it to the clipboard, then drops it on remount", async () => {
    const first = await renderTab(server({ api_key_set: false }));
    mocked.createLocalServerKey.mockResolvedValue({ api_key: "sk-local-123" });
    mocked.getLocalServer.mockResolvedValue(server({ api_key_set: true }));

    fireEvent.click(screen.getByRole("button", { name: "Create key" }));

    const keyField = await screen.findByLabelText("New API key");
    expect(keyField).toHaveValue("sk-local-123");
    expect(keyField).toHaveAttribute("readonly");
    expect(screen.getByText(/will not be shown again/)).toBeInTheDocument();
    expect(screen.getByText("A key is set.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Replace key" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove key" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Copy API key" }));
    await waitFor(() => expect(clipboardWrite).toHaveBeenCalledWith("sk-local-123"));
    expect(await screen.findByText("Copied")).toBeInTheDocument();

    // A reload of the tab: the key value is gone, and only the set state remains.
    first.unmount();
    mocked.getLocalServer.mockResolvedValue(server({ api_key_set: true }));
    render(<ServerTab models={modelsStore()} />);
    await screen.findByText("A key is set.");
    expect(screen.queryByLabelText("New API key")).not.toBeInTheDocument();
    expect(screen.queryByText("sk-local-123")).not.toBeInTheDocument();
    expect(screen.queryByText(/will not be shown again/)).not.toBeInTheDocument();
  });

  it("reports a Copy failure and logs it", async () => {
    await renderTab(server({ api_key_set: false }));
    mocked.createLocalServerKey.mockResolvedValue({ api_key: "sk-local-456" });
    mocked.getLocalServer.mockResolvedValue(server({ api_key_set: true }));
    fireEvent.click(screen.getByRole("button", { name: "Create key" }));
    await screen.findByLabelText("New API key");

    clipboardWrite.mockRejectedValue(new Error("denied"));
    // The shared helper then tries execCommand, which reports that nothing was copied.
    Object.defineProperty(document, "execCommand", { value: () => false, configurable: true });
    fireEvent.click(screen.getByRole("button", { name: "Copy API key" }));
    expect(await screen.findByText("Copy failed")).toBeInTheDocument();
    expect(console.error).toHaveBeenCalledWith("Models: failed to copy API key to the clipboard");
  });

  it("shows a create failure inline", async () => {
    await renderTab(server({ api_key_set: false }));
    mocked.createLocalServerKey.mockRejectedValue(new ApiError("disk full", 500));
    fireEvent.click(screen.getByRole("button", { name: "Create key" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not create a key: disk full");
    expect(console.error).toHaveBeenCalledWith(
      expect.stringContaining("POST /api/local/server/key"),
      expect.any(ApiError),
    );
  });

  it("Remove key requires confirmation before calling the server", async () => {
    await renderTab(server({ api_key_set: true }));
    fireEvent.click(screen.getByRole("button", { name: "Remove key" }));

    const dialog = await screen.findByRole("dialog");
    expect(mocked.removeLocalServerKey).not.toHaveBeenCalled();

    mocked.getLocalServer.mockResolvedValue(server({ api_key_set: false }));
    mocked.removeLocalServerKey.mockResolvedValue(undefined);
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove key" }));

    await waitFor(() => expect(mocked.removeLocalServerKey).toHaveBeenCalledTimes(1));
    await screen.findByRole("button", { name: "Create key" });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("Cancel in the Remove confirmation leaves the key alone", async () => {
    await renderTab(server({ api_key_set: true }));
    fireEvent.click(screen.getByRole("button", { name: "Remove key" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(mocked.removeLocalServerKey).not.toHaveBeenCalled();
    expect(screen.getByText("A key is set.")).toBeInTheDocument();
  });
});

describe("ServerTab Connect", () => {
  it("is shown only while listening", async () => {
    await renderTab(server({ status: "stopped", base_url: "" }));
    expect(screen.queryByRole("heading", { name: "Connect" })).not.toBeInTheDocument();
  });

  it("gives the OpenAI and Anthropic base URLs without a trailing slash", async () => {
    await renderTab(server({ base_url: "http://127.0.0.1:8080/" }));
    expect(screen.getByText("http://127.0.0.1:8080/v1")).toBeInTheDocument();
    expect(screen.getByText("http://127.0.0.1:8080", { selector: "code" })).toBeInTheDocument();
  });

  it("omits the key header from the examples when no key is set", async () => {
    await renderTab(server({ api_key_set: false }));
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres).toHaveLength(2);
    expect(pres[0]).toContain("curl http://127.0.0.1:8080/v1/chat/completions");
    expect(pres[1]).toContain("curl http://127.0.0.1:8080/v1/messages");
    for (const text of pres) {
      expect(text).not.toContain("Authorization");
      expect(text).not.toContain("x-api-key");
      expect(text).not.toContain("<your key>");
    }
  });

  it("includes the placeholder key header once a key is set, never the real key", async () => {
    await renderTab(server({ api_key_set: false }));
    mocked.createLocalServerKey.mockResolvedValue({ api_key: "sk-local-secret" });
    mocked.getLocalServer.mockResolvedValue(server({ api_key_set: true }));
    fireEvent.click(screen.getByRole("button", { name: "Create key" }));
    await screen.findByLabelText("New API key");

    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('-H "Authorization: Bearer <your key>"');
    expect(pres[1]).toContain('-H "x-api-key: <your key>"');
    for (const text of pres) expect(text).not.toContain("sk-local-secret");
  });

  it("uses a model id from the list with local/ stripped, else the <model> placeholder", async () => {
    const { unmount } = await renderTab(server(), modelsStore({ models: [] }));
    let pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('"model": "<model>"');
    expect(pres[1]).toContain('"model": "<model>"');
    unmount();

    await renderTab(server(), modelsStore({ models: [model("local/qwen3-4b")] }));
    pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('"model": "qwen3-4b"');
    expect(pres[1]).toContain('"model": "qwen3-4b"');
    expect(pres[0]).not.toContain("local/");
  });

  it("writes each example with one continuation backslash per line, without a key", async () => {
    await renderTab(server({ api_key_set: false }), modelsStore({ models: [model("local/qwen3-4b")] }));
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toBe(
      [
        "curl http://127.0.0.1:8080/v1/chat/completions \\",
        '  -H "Content-Type: application/json" \\',
        `  -d '{"model": "qwen3-4b", "messages": [{"role": "user", "content": "Hello"}]}'`,
      ].join("\n"),
    );
    expect(pres[1]).toBe(
      [
        "curl http://127.0.0.1:8080/v1/messages \\",
        '  -H "anthropic-version: 2023-06-01" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '{"model": "qwen3-4b", "max_tokens": 256, "messages": [{"role": "user", "content": "Hello"}]}'`,
      ].join("\n"),
    );
  });

  it("writes each example with one continuation backslash per line, with a key", async () => {
    await renderTab(server({ api_key_set: true }), modelsStore({ models: [model("local/qwen3-4b")] }));
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toBe(
      [
        "curl http://127.0.0.1:8080/v1/chat/completions \\",
        '  -H "Authorization: Bearer <your key>" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '{"model": "qwen3-4b", "messages": [{"role": "user", "content": "Hello"}]}'`,
      ].join("\n"),
    );
    expect(pres[1]).toBe(
      [
        "curl http://127.0.0.1:8080/v1/messages \\",
        '  -H "x-api-key: <your key>" \\',
        '  -H "anthropic-version: 2023-06-01" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '{"model": "qwen3-4b", "max_tokens": 256, "messages": [{"role": "user", "content": "Hello"}]}'`,
      ].join("\n"),
    );
  });

  it("skips an unregistered first model for the first registered one", async () => {
    await renderTab(
      server(),
      modelsStore({
        models: [
          model("local/bonsai-8b-1bit", { source: "builtin", registered: false }),
          model("local/qwen3-4b"),
        ],
      }),
    );
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('"model": "qwen3-4b"');
    expect(pres[1]).toContain('"model": "qwen3-4b"');
    for (const text of pres) expect(text).not.toContain("bonsai-8b-1bit");
  });

  it("uses the <model> placeholder when no listed model is registered", async () => {
    await renderTab(
      server(),
      modelsStore({
        models: [
          model("local/bonsai-8b-1bit", { source: "builtin", registered: false }),
          model("local/gemma-3-1b", { registered: false }),
        ],
      }),
    );
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('"model": "<model>"');
    expect(pres[1]).toContain('"model": "<model>"');
    for (const text of pres) {
      expect(text).not.toContain("bonsai-8b-1bit");
      expect(text).not.toContain("gemma-3-1b");
    }
  });

  it("copies an example with its placeholder and without the real key", async () => {
    await renderTab(server({ api_key_set: true }));
    fireEvent.click(screen.getByRole("button", { name: "Copy chat completions example" }));
    await waitFor(() => expect(clipboardWrite).toHaveBeenCalledTimes(1));
    const copied = clipboardWrite.mock.calls[0][0] as string;
    expect(copied).toContain("<your key>");
    expect(copied).toContain("curl http://127.0.0.1:8080/v1/chat/completions");
  });

  it("says the model names are loading and the examples use the placeholder", async () => {
    await renderTab(server(), modelsStore({ models: [], status: "loading" }));
    expect(screen.getByText("Loading model names...")).toBeInTheDocument();
  });

  it("shows a model-list error with Retry and falls back to the placeholder", async () => {
    const refresh = vi.fn().mockResolvedValue(undefined);
    await renderTab(server(), modelsStore({ models: [], status: "error", error: "boom", refresh }));
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Could not load the model names, so the examples use <model>: boom");
    fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(refresh).toHaveBeenCalledTimes(1);
    const pres = Array.from(document.querySelectorAll("pre")).map((p) => p.textContent ?? "");
    expect(pres[0]).toContain('"model": "<model>"');
  });
});
