import { describe, expect, it, vi, beforeEach } from "vitest";
import { useEffect } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import ModelDialog, { type ModelDialogTab } from "./ModelDialog";
import { ProjectProvider, useProjectDispatch } from "../../stores/projectStore";
import { useSessionHost } from "../../hooks/useSessionHost";
import type { LocalModel, ModelInfo } from "../../api/types";

// Fixtures in the exact order GET /api/models returns them: Recently Used
// first, then favorites, then provider-sorted remainder (see HandleListModels
// in internal/server/handler.go).
const hoisted = vi.hoisted(() => {
  const models: ModelInfo[] = [
    // Both recent and favorite — must appear only under Recently Used, but
    // keep its star lit (raw membership, mirroring TUI ctrl+f/IsFavorite).
    { name: "anthropic/claude-a", model: "claude-a", provider: "anthropic", active: false, recent: true, favorite: true, has_kaizen: true },
    { name: "openai/gpt-b", model: "gpt-b", provider: "openai", active: false, favorite: true },
    { name: "openai/gpt-c", model: "gpt-c", provider: "openai", active: false, has_model_prompt: true },
    { name: "groq/compound", model: "compound", provider: "groq", active: false },
  ];
  const api = {
    listModels: vi.fn(async () => models.map((m) => ({ ...m }))),
    getConfigModel: vi.fn(async () => ({ model: "" })),
    getSmallModel: vi.fn(async () => ({ model: "" })),
    getAdvisor: vi.fn(async () => ({ model: "" })),
    getAdvisorFull: vi.fn(async () => ({ claude_code: false })),
    setModelFavorite: vi.fn(async (m: string, fav: boolean) => ({
      model: m,
      favorite: fav,
      favorites: fav
        ? ["anthropic/claude-a", "openai/gpt-b", m]
        : ["anthropic/claude-a"],
    })),
    removeModelRecent: vi.fn(async (m: string) => ({
      model: m,
      recent: false,
      recents: [],
    })),
    setConfigModel: vi.fn(async () => ({})),
    setSmallModel: vi.fn(async () => ({})),
    setAdvisorFull: vi.fn(async () => ({})),
    getLocalModelsConfig: vi.fn(async () => ({})),
    // Rich source for the MAIN/advisor pickers: registered local models with
    // their live state (GET /api/local/models).
    listLocalModels: vi.fn(async (): Promise<{ models: LocalModel[] }> => ({ models: [] })),
    getPermissionModel: vi.fn(async () => ({ model: "" })),
    setPermissionModel: vi.fn(async () => ({})),
    getContextModel: vi.fn(async () => ({ model: "", enabled: true })),
    setContextModel: vi.fn(async () => ({})),
    getExplorerModel: vi.fn(async () => ({ model: "", enabled: true })),
    setExplorerModel: vi.fn(async () => ({})),
    setSessionModel: vi.fn(async () => ({ model: "", session_id: "" })),
    clearSessionModel: vi.fn(async () => ({ model: "", session_id: "" })),
    getSessionStatus: vi.fn(async () => ({ main_model: "" })),
    // Auto-continue judge picker (purpose="autocontinue").
    getAutoContinue: vi.fn(async () => ({ enabled: false, model: "" })),
    setAutoContinue: vi.fn(async (_fields: { enabled?: boolean; model?: string; clear?: boolean }) => ({
      enabled: false,
      model: "",
    })),
    // ProjectProvider fires these on mount.
    listProjects: vi.fn(async (): Promise<unknown[]> => []),
    getCurrentProject: vi.fn(async () => null),
    listProjectSessions: vi.fn(async () => []),
    listGroups: vi.fn(async () => []),
    getTabs: vi.fn(async () => ({ projects: {} })),
    setTabs: vi.fn(async () => ({ status: "ok" })),
  };
  const dispatchSpy = vi.fn();
  return { models, api, dispatchSpy };
});

vi.mock("../../api/client", () => ({ api: hoisted.api }));
vi.mock("../../lib/eventBus", () => ({
  eventBus: { on: () => () => {}, onReconnect: () => () => {}, start: () => {}, stop: () => {} },
}));
vi.mock("../../stores/chatStore", () => ({
  useChatSelector: (sel: (s: { model: string; smallModel: string; advisorModel: string }) => unknown) =>
    sel({ model: "", smallModel: "", advisorModel: "" }),
  useChatDispatch: () => hoisted.dispatchSpy,
  getSessionSlice: () => ({ tuiStatus: { main_model: "" } }),
}));

beforeEach(() => {
  vi.clearAllMocks();
});

describe("ModelDialog keyboard navigation", () => {
  it("moves from search to a model row and selects it with Enter", async () => {
    const onClose = vi.fn();
    render(<ModelDialog open onClose={onClose} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    const input = screen.getByPlaceholderText("Search models...");
    const rows = Array.from(document.querySelectorAll<HTMLElement>("[data-list-nav-row]"));
    expect(rows).toHaveLength(4);

    act(() => input.focus());
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(document.activeElement).toBe(rows[0]);

    fireEvent.keyDown(rows[0], { key: "ArrowDown" });
    expect(document.activeElement).toBe(rows[1]);

    fireEvent.keyDown(rows[1], { key: "Enter" });
    await waitFor(() => expect(hoisted.api.setConfigModel).toHaveBeenCalledWith("openai/gpt-b"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("keeps favorite controls outside the primary row navigation", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    const star = screen.getByLabelText("Unfavorite anthropic/claude-a");
    const firstRow = document.querySelector<HTMLElement>('[data-list-nav-id="recents:anthropic/claude-a"]');
    expect(firstRow).not.toBeNull();
    act(() => firstRow!.focus());
    fireEvent.keyDown(firstRow!, { key: "ArrowDown" });
    expect(document.activeElement).not.toBe(firstRow);

    act(() => star.focus());
    fireEvent.keyDown(star, { key: "ArrowDown" });
    expect(document.activeElement).toBe(star);
    expect(star).toBeInTheDocument();
  });
});

describe("ModelDialog favorites/recents sections", () => {
  it("renders Recently Used and ★ Favorites above provider groups with TUI dedupe", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);

    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());
    expect(screen.getByText("★ Favorites")).toBeInTheDocument();

    // A model that is both recent and favorite appears exactly once, under
    // Recently Used with its full provider/model id (matching TUI's
    // modelPickerLabel), while provider groups show the bare model.
    expect(screen.getByText("anthropic/claude-a")).toBeInTheDocument();
    expect(screen.getAllByText("anthropic/claude-a")).toHaveLength(1);
    // gpt-b is favorite-only so it renders in ★ Favorites with provider prefix.
    expect(screen.getByText("openai/gpt-b")).toBeInTheDocument();
    expect(screen.getAllByText("openai/gpt-b")).toHaveLength(1);
    // gpt-c is provider-grouped, so it shows the bare model under the openai header.
    expect(screen.getByText("gpt-c")).toBeInTheDocument();
    expect(screen.getAllByText("gpt-c")).toHaveLength(1);

    // Radix dialogs portal to document.body, so section order must be read
    // from the document, not the render container.
    const text = document.body.textContent ?? "";
    expect(text.indexOf("Recently Used")).toBeLessThan(text.indexOf("★ Favorites"));
    expect(text.indexOf("★ Favorites")).toBeLessThan(text.indexOf("openai"));
  });

  it("star click toggles the favorite without selecting or closing the dialog", async () => {
    const onClose = vi.fn();
    render(<ModelDialog open onClose={onClose} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    // The recent+favorite row shows a lit star (aria-label says Unfavorite).
    const litStar = screen.getByLabelText("Unfavorite anthropic/claude-a");
    expect(litStar).toBeInTheDocument();

    // Favorite a plain model from the provider groups.
    fireEvent.click(screen.getByLabelText("Favorite openai/gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setModelFavorite).toHaveBeenCalledWith("openai/gpt-c", true),
    );
    // Star resyncs to the favorited state; dialog stays open (mirrors the
    // TUI picker where ctrl+f refreshes items in place).
    await waitFor(() =>
      expect(screen.getByLabelText("Unfavorite openai/gpt-c")).toBeInTheDocument(),
    );
    expect(onClose).not.toHaveBeenCalled();
    expect(hoisted.api.setConfigModel).not.toHaveBeenCalled();

    // Unfavorite it again.
    fireEvent.click(screen.getByLabelText("Unfavorite openai/gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setModelFavorite).toHaveBeenCalledWith("openai/gpt-c", false),
    );
    await waitFor(() =>
      expect(screen.getByLabelText("Favorite openai/gpt-c")).toBeInTheDocument(),
    );
  });

  it("badges tuned models (custom prompt / kaizen) with a 'tuned' marker", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    // claude-a (has_kaizen) and gpt-c (has_model_prompt) get the badge; the
    // other rows must not (Radix portals rows to document.body).
    expect(screen.getAllByText("tuned")).toHaveLength(2);
    const tuned = screen.getAllByText("tuned");
    for (const el of tuned) {
      expect(el.closest("button")?.textContent).toMatch(/claude-a|gpt-c/);
    }
    // gpt-b lives in ★ Favorites with provider prefix, compound in provider group bare.
    expect(screen.getByText("openai/gpt-b").closest("button")?.textContent).not.toContain("tuned");
    expect(screen.getByText("compound").closest("button")?.textContent).not.toContain("tuned");
  });

  it("shows provider-qualified names in Recently Used / Favorites and keeps display_name provider-prefixed", async () => {
    const displayModels: ModelInfo[] = [
      { name: "anthropic/claude-a", model: "claude-a", provider: "anthropic", active: false, recent: true, display_name: "Claude A" },
      { name: "openai/gpt-b", model: "gpt-b", provider: "openai", active: false, favorite: true, display_name: "GPT B" },
      // Guard: display_name === model should not duplicate parenthesis — falls back to base label.
      { name: "groq/compound", model: "compound", provider: "groq", active: false, display_name: "compound" },
      // Guard: display_name === name should not duplicate — falls back to base label.
      { name: "openai/gpt-c", model: "gpt-c", provider: "openai", active: false, display_name: "openai/gpt-c" },
      // Pseudo local model without provider prefix — should render bare without crashing.
      { name: "my-local", model: "my-local", provider: "", active: false, recent: true },
    ];
    hoisted.api.listModels.mockResolvedValueOnce(displayModels.map((m) => ({ ...m })));
    render(<ModelDialog open onClose={vi.fn()} />);

    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());
    // Recently Used: provider-qualified even with display_name
    expect(screen.getByText("Claude A (anthropic/claude-a)")).toBeInTheDocument();
    expect(screen.getByText("my-local")).toBeInTheDocument();
    // Favorites: provider-qualified with display_name
    expect(screen.getByText("GPT B (openai/gpt-b)")).toBeInTheDocument();
    // Guard cases: provider groups show bare model, no parenthetical duplication
    expect(screen.getByText("compound")).toBeInTheDocument();
    expect(screen.queryByText("compound (compound)")).toBeNull();
    // gpt-c is provider-grouped with display_name === name, guard keeps bare label
    const gptCBtn = screen.getByText("gpt-c").closest("button")?.textContent ?? "";
    expect(gptCBtn).not.toContain("(openai/gpt-c)");
    expect(gptCBtn).not.toContain("(gpt-c)");
  });

  it("renders shared priority sections before Claude Code and provider groups for advisor", async () => {
    render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

    expect(await screen.findByText("Recently Used")).toBeInTheDocument();
    expect(screen.getByText("★ Favorites")).toBeInTheDocument();

    // Shared section dedupe still applies: the recent+favorite model appears once.
    expect(screen.getAllByText("anthropic/claude-a")).toHaveLength(1);
    expect(screen.getAllByText("openai/gpt-b")).toHaveLength(1);
    expect(screen.getAllByText("gpt-c")).toHaveLength(1);

    // The web picker keeps one convention: priority sections first, then the
    // Claude Code provider group, then registry providers.
    const html = document.body.innerHTML;
    expect(html.indexOf("Recently Used")).toBeLessThan(html.indexOf("★ Favorites"));
    expect(html.indexOf("★ Favorites")).toBeLessThan(
      html.indexOf("Claude Code (Read-Only CLI)"),
    );
    expect(html.indexOf("Claude Code (Read-Only CLI)")).toBeLessThan(
      html.indexOf(">openai<"),
    );

    // Advisor can use shared favorites, but only main/permission own the star.
    expect(screen.queryByLabelText(/Favorite|Unfavorite/)).toBeNull();
  });

  it("omits empty priority sections in the advisor picker", async () => {
    hoisted.api.listModels.mockResolvedValueOnce([
      { name: "openai/gpt-c", model: "gpt-c", provider: "openai", active: false },
    ]);
    render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);

    expect(await screen.findByText("gpt-c")).toBeInTheDocument();
    expect(screen.getByText("Claude Code (Read-Only CLI)")).toBeInTheDocument();
    expect(screen.queryByText("Recently Used")).toBeNull();
    expect(screen.queryByText("★ Favorites")).toBeNull();
  });

  it("renders the priority sections without star toggles for small/recap/mask/autocontinue (TUI reuses openModelPicker, ctrl+f does not act)", async () => {
    for (const purpose of ["small", "recap", "mask", "autocontinue"] as const) {
      const { unmount } = render(
        <ModelDialog open onClose={vi.fn()} purpose={purpose} />,
      );
      await waitFor(() =>
        expect(screen.getByText("Recently Used")).toBeInTheDocument(),
      );
      expect(screen.getByText("★ Favorites")).toBeInTheDocument();
      // Sections render, but the star is not offered — matching the TUI
      // ctrl+f handler (model/permission/image kinds only).
      expect(screen.queryAllByLabelText(/avorite /)).toHaveLength(0);
      unmount();
    }
  });

  it("permission picker offers both the sections and the star toggle", async () => {
    render(<ModelDialog open onClose={vi.fn()} purpose="permission" />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());
    expect(screen.getByText("★ Favorites")).toBeInTheDocument();
    expect(screen.getByLabelText("Unfavorite anthropic/claude-a")).toBeInTheDocument();
    expect(screen.getByLabelText("Favorite openai/gpt-c")).toBeInTheDocument();
  });

  describe("advisor Claude Code (Read-Only CLI) section", () => {
    it("offers the CLI group before registry providers in the advisor picker", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
      await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

      // Section header + full-id rows mirror the TUI's prepended section.
      expect(await screen.findByText("Claude Code (Read-Only CLI)")).toBeInTheDocument();
      expect(screen.getByText("claude-code/claude-sonnet-4-6")).toBeInTheDocument();
      expect(screen.getByText("claude-code/claude-opus-5")).toBeInTheDocument();
      expect(screen.getByText("claude-code/claude-opus-5-5")).toBeInTheDocument();

      // The synthetic group renders before the first remaining registry provider.
      const html = document.body.innerHTML;
      expect(html.indexOf("Claude Code (Read-Only CLI)")).toBeLessThan(
        html.indexOf(">openai<"),
      );
    });

    it("keeps shared recents read-only", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
      await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

      const row = document.querySelector<HTMLElement>(
        '[data-list-nav-id="recents:anthropic/claude-a"]',
      );
      expect(row).not.toBeNull();
      expect(fireEvent.contextMenu(row!)).toBe(false);

      expect(
        screen.queryByRole("menuitem", { name: "Remove from recently used" }),
      ).toBeNull();
      expect(hoisted.api.removeModelRecent).not.toHaveBeenCalled();
    });

    it("selecting a CLI model turns the Claude Code backend on", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
      await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

      fireEvent.click(await screen.findByText("claude-code/claude-sonnet-5"));

      await waitFor(() =>
        // No session in scope: this is the default NEW chats start with.
        // The explicit undefined pins that the per-session branch was NOT taken.
        expect(hoisted.api.setAdvisorFull).toHaveBeenCalledWith(
          {
            model: "claude-sonnet-5",
            provider: "claude-code",
            claude_code: true,
          },
          undefined,
        ),
      );
      // The store keeps the bare alias (the value the sidebar renders).
      expect(hoisted.dispatchSpy).toHaveBeenCalledWith({
        type: "SET_ADVISOR_MODEL",
        model: "claude-sonnet-5",
      });
    });

    it("turns the backend off when a registry model is picked (TUI parity)", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
      await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

      fireEvent.click(await screen.findByText("gpt-c"));

      await waitFor(() =>
        expect(hoisted.api.setAdvisorFull).toHaveBeenCalledWith(
          {
            model: "gpt-c",
            provider: "openai",
            claude_code: false,
          },
          undefined,
        ),
      );
    });

    it("clearing the advisor also clears the CLI backend", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);
      await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

      fireEvent.click(screen.getByText("Clear (not set)"));

      await waitFor(() =>
        expect(hoisted.api.setAdvisorFull).toHaveBeenCalledWith({
          model: "",
          provider: "",
        }),
      );
    });

    it("is not offered by any other picker", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="main" />);
      await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());

      expect(screen.queryByText("Claude Code (Read-Only CLI)")).toBeNull();
      expect(screen.queryByText("claude-code/claude-sonnet-4-6")).toBeNull();
    });

    it("labels the main picker's server-listed Claude Code group without Read-Only", async () => {
      hoisted.api.listModels.mockResolvedValueOnce([
        { name: "claude-code/claude-haiku-5-5", model: "claude-haiku-5-5", provider: "claude-code", active: false },
      ]);
      render(<ModelDialog open onClose={vi.fn()} purpose="main" />);

      expect(await screen.findByText("Claude Code (external harness)")).toBeInTheDocument();
      expect(screen.queryByText("Claude Code (Read-Only CLI)")).toBeNull();
    });
  });

  describe("main model scoping (per-chat-session model)", () => {
    it("scopes a main-model pick to the session only, leaving the global default alone", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="main" sessionId="ses_123" />);
      await waitFor(() => expect(screen.getByText("gpt-c")).toBeInTheDocument());

      fireEvent.click(screen.getByText("gpt-c"));

      await waitFor(() =>
        expect(hoisted.api.setSessionModel).toHaveBeenCalledWith("ses_123", "openai/gpt-c"),
      );
      // Every other session without an override of its own resolves through
      // cfg.Model, so writing the global default here would make the pick
      // show up on every existing chat across every project.
      expect(hoisted.api.setConfigModel).not.toHaveBeenCalled();
      expect(hoisted.dispatchSpy).not.toHaveBeenCalledWith({
        type: "SET_MODEL",
        model: "openai/gpt-c",
      });
    });

    it("keeps a draft tab's pick local to the tab and still records the global default", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="main" sessionId="new-1700000000" />);
      await waitFor(() => expect(screen.getByText("openai/gpt-b")).toBeInTheDocument());

      fireEvent.click(screen.getByText("openai/gpt-b"));

      expect(hoisted.dispatchSpy).toHaveBeenCalledWith({
        type: "SET_SESSION_MODEL",
        sessionId: "new-1700000000",
        model: "openai/gpt-b",
      });
      // No session exists yet, so there is no session endpoint to call — but
      // the global default must move so the NEXT new session starts on it.
      expect(hoisted.api.setSessionModel).not.toHaveBeenCalled();
      await waitFor(() =>
        expect(hoisted.api.setConfigModel).toHaveBeenCalledWith("openai/gpt-b"),
      );
    });

    it("clearing on a real session calls the session-scoped DELETE only", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="main" sessionId="ses_9" />);
      await waitFor(() => expect(screen.getByText("gpt-c")).toBeInTheDocument());

      fireEvent.click(screen.getByText("Clear (not set)"));

      await waitFor(() => expect(hoisted.api.clearSessionModel).toHaveBeenCalledWith("ses_9"));
      expect(hoisted.api.setConfigModel).not.toHaveBeenCalled();
    });

    it("without a session context falls back to the global config model", async () => {
      render(<ModelDialog open onClose={vi.fn()} purpose="main" />);
      await waitFor(() => expect(screen.getByText("gpt-c")).toBeInTheDocument());

      fireEvent.click(screen.getByText("gpt-c"));

      await waitFor(() => expect(hoisted.api.setConfigModel).toHaveBeenCalledWith("openai/gpt-c"));
      expect(hoisted.api.setSessionModel).not.toHaveBeenCalled();
    });
  });
});

// A remote project's session header must resolve the session's host with
// `useSessionHost` and hand it to the model dialog, so the model list and the
// per-session pick come from that host's server rather than the local one.
const remoteProject = {
  path: "/remote",
  name: "remote",
  host: "devbox",
  added_at: "",
  last_used_at: "",
  order: 1,
  group: "",
};

/** Mirrors App's header wiring: resolve the active session's host, pass it in. */
function HeaderModelDialog({ sessionId, purpose }: { sessionId: string; purpose?: import("./ModelDialog").ModelDialogTab }) {
  const host = useSessionHost(sessionId);
  return <ModelDialog open onClose={vi.fn()} sessionId={sessionId} host={host} purpose={purpose} />;
}

/** Register the remote project and bind the session to a tab under it. */
function SeedRemoteTab({ children }: { children: React.ReactNode }) {
  const dispatch = useProjectDispatch();
  useEffect(() => {
    dispatch({ type: "SET_PROJECTS", projects: [remoteProject] });
    dispatch({ type: "SET_ACTIVE_PROJECT", project: remoteProject });
    dispatch({
      type: "ADD_TAB",
      tab: { id: "sess-remote", projectPath: "/remote", title: "Remote", activeSubTab: "chat" },
    });
  }, [dispatch]);
  return <>{children}</>;
}

describe("ModelDialog remote session host", () => {
  beforeEach(() => {
    hoisted.api.listModels.mockClear();
    hoisted.api.setSessionModel.mockClear();
    hoisted.api.listProjects.mockResolvedValue([remoteProject]);
  });

  it("loads a remote session's model list from that host and scopes the pick there", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }, "devbox"),
    );

    fireEvent.click(await screen.findByText("gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setSessionModel).toHaveBeenCalledWith("sess-remote", "openai/gpt-c", "devbox"),
    );
  });

  it("toggles a favorite on the session's host, not the local machine", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }, "devbox"));

    // The displayed star state comes from the host's list, so the write must
    // land on the host's model.json too — a local write would corrupt it.
    fireEvent.click(await screen.findByLabelText("Favorite openai/gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setModelFavorite).toHaveBeenCalledWith("openai/gpt-c", true, "devbox"),
    );
  });

  it("routes a small-model pick to the session's host", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" purpose="small" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }, "devbox"));
    // The dialog must seed its config reads from the host too.
    await waitFor(() => expect(hoisted.api.getSmallModel).toHaveBeenCalledWith("devbox"));
    expect(hoisted.api.getConfigModel).toHaveBeenCalledWith("devbox");
    // Host AND session: the advisor model is per chat, so the read must carry
    // the session id or the dialog would show the new-chat default.
    expect(hoisted.api.getAdvisor).toHaveBeenCalledWith("devbox", "sess-remote");

    fireEvent.click(await screen.findByText("gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setSmallModel).toHaveBeenCalledWith("openai/gpt-c", "devbox"),
    );
  });

  it("routes a context-model pick to the session's host", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" purpose="context" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }, "devbox"));
    await waitFor(() => expect(hoisted.api.getContextModel).toHaveBeenCalledWith("devbox"));

    fireEvent.click(await screen.findByText("gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setContextModel).toHaveBeenCalledWith("openai/gpt-c", "devbox"),
    );
  });

  it("routes an auto-continue pick to the session's host", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" purpose="autocontinue" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }, "devbox"));
    await waitFor(() => expect(hoisted.api.getAutoContinue).toHaveBeenCalledWith(undefined, "devbox"));

    fireEvent.click(await screen.findByText("gpt-c"));
    await waitFor(() =>
      expect(hoisted.api.setAutoContinue).toHaveBeenCalledWith({ model: "openai/gpt-c" }, undefined, "devbox"),
    );
  });

  // The local-model augmentation runs inside `withLocalModels`, a useCallback.
  // `purpose` does not change when the host resolves (undefined → "devbox"),
  // so if `hostArgs` is omitted from that callback's deps the augmentation
  // keeps a stale `[]` and fetches the LOCAL server's local models — the
  // remote picker silently omits that host's enabled local judge models.
  it("augments the permission/auto-continue list from the host's local models, not the local server", async () => {
    render(
      <ProjectProvider>
        <SeedRemoteTab>
          <HeaderModelDialog sessionId="sess-remote" purpose="autocontinue" />
        </SeedRemoteTab>
      </ProjectProvider>,
    );

    await waitFor(() => expect(hoisted.api.getAutoContinue).toHaveBeenCalledWith(undefined, "devbox"));
    // The LAST augmentation must carry the resolved host: the first render runs
    // before SeedRemoteTab's effect resolves it, so an assertion on any call
    // would pass on the stale-closure code.
    await waitFor(() =>
      expect(hoisted.api.getLocalModelsConfig).toHaveBeenLastCalledWith("devbox"),
    );
  });
});

// ── Auto-continue judge-model purpose (web counterpart of the TUI's
// kind="autocontinue-model" picker) ─────────────────────────────────────────
describe("ModelDialog autocontinue purpose", () => {
  it("shows the auto-continue title and merges enabled local models into the list", async () => {
    hoisted.api.getLocalModelsConfig.mockResolvedValueOnce({
      "bonsai-8b": { enabled: true },
      "disabled-8b": { enabled: false },
    });
    render(<ModelDialog open onClose={vi.fn()} purpose="autocontinue" />);

    await waitFor(() => expect(screen.getByText("Select Auto-Continue Judge Model")).toBeInTheDocument());
    // Enabled local models join the registry entries; disabled ones don't.
    await waitFor(() => expect(screen.getByText("bonsai-8b")).toBeInTheDocument());
    expect(screen.queryByText("disabled-8b")).toBeNull();
    // The current judge model is fetched so the active row can highlight.
    await waitFor(() => expect(hoisted.api.getAutoContinue).toHaveBeenCalled());
  });

  it("a pick with no owning form persists via setAutoContinue({model}) without touching the gate", async () => {
    render(<ModelDialog open onClose={vi.fn()} purpose="autocontinue" />);
    await waitFor(() => expect(screen.getByText("gpt-c")).toBeInTheDocument());

    fireEvent.click(screen.getByText("gpt-c"));

    await waitFor(() =>
      expect(hoisted.api.setAutoContinue).toHaveBeenCalledWith({ model: "openai/gpt-c" }, undefined),
    );
    // The enabled/model write shape matters: no `enabled` key, so the gate is untouched.
    const arg = hoisted.api.setAutoContinue.mock.calls[0][0];
    expect(Object.keys(arg)).toEqual(["model"]);
  });

  it("clear calls setAutoContinue({clear:true}) — judge model cleared, gate untouched", async () => {
    render(<ModelDialog open onClose={vi.fn()} purpose="autocontinue" />);
    await waitFor(() => expect(screen.getByText("gpt-c")).toBeInTheDocument());

    fireEvent.click(screen.getByText("Clear (not set)"));

    await waitFor(() =>
      expect(hoisted.api.setAutoContinue).toHaveBeenCalledWith({ clear: true }, undefined),
    );
  });
});

// ── Model-list loading (open must be instant; live fetch is explicit) ──────
describe("ModelDialog model-list loading", () => {
  it("opens from the cached list and never blocks on a live refresh", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);

    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }),
    );
    // A refresh on open is a multi-second network round trip — must not happen.
    expect(hoisted.api.listModels).not.toHaveBeenCalledWith(expect.objectContaining({ refresh: true }));
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());
  });

  it("Refresh fetches live provider lists and updates the rows", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    hoisted.api.listModels.mockResolvedValueOnce([
      { name: "openai/gpt-live", model: "gpt-live", provider: "openai", active: false },
    ]);
    fireEvent.click(screen.getByLabelText("Refresh model list"));

    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({ refresh: true, configured: true }),
    );
    await waitFor(() => expect(screen.getByText("gpt-live")).toBeInTheDocument());
  });
});

describe("ModelDialog Claude Code rows", () => {
  const claudeRow: ModelInfo = {
    name: "claude-code/claude-sonnet-4-6",
    model: "claude-sonnet-4-6",
    provider: "claude-code",
    active: false,
  };

  it("offers the external harness on main and toggles it by model id", async () => {
    hoisted.api.listModels.mockResolvedValueOnce([...hoisted.models, claudeRow]);
    render(<ModelDialog open onClose={vi.fn()} />);

    expect(await screen.findByText("claude-code/claude-sonnet-4-6")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Favorite claude-code/claude-sonnet-4-6"));
    await waitFor(() =>
      expect(hoisted.api.setModelFavorite).toHaveBeenCalledWith(
        "claude-code/claude-sonnet-4-6",
        true,
      ),
    );
  });

  it("hides the external harness from non-main pickers", async () => {
    hoisted.api.listModels.mockResolvedValueOnce([...hoisted.models, claudeRow]);
    render(<ModelDialog open onClose={vi.fn()} purpose="permission" />);

    await waitFor(() => expect(hoisted.api.listModels).toHaveBeenCalled());
    expect(screen.queryByText("claude-code/claude-sonnet-4-6")).toBeNull();
  });
});

describe("ModelDialog provider render cap", () => {
  it("caps the unfiltered provider list and points at search", async () => {
    // 6 providers × 100 = 600 > MAX_VISIBLE_PROVIDER_MODELS (500), so the last
    // provider is dropped entirely and the hint reports the hidden count.
    const many: ModelInfo[] = [];
    for (let p = 0; p < 6; p++) {
      for (let m = 0; m < 100; m++) {
        many.push({
          name: `p${p}/p${p}-m${m}`,
          model: `p${p}-m${m}`,
          provider: `p${p}`,
          active: false,
        });
      }
    }
    hoisted.api.listModels.mockResolvedValueOnce(many);
    render(<ModelDialog open onClose={vi.fn()} />);

    await waitFor(() =>
      expect(screen.getByText(/100 more models not shown/)).toBeInTheDocument(),
    );
    // The last provider's rows are beyond the budget and are not mounted.
    expect(screen.queryByText("p5-m0")).toBeNull();
    // The first provider's rows are present.
    expect(screen.getAllByText("p0-m0").length).toBeGreaterThan(0);
  });

  it("keeps enabled local judge models selectable even when the registry fills the cap", async () => {
    // 6 providers × 100 = 600 > 500: without the Local Models exemption the
    // client-appended local group would be beyond the budget and unmounted.
    const many: ModelInfo[] = [];
    for (let p = 0; p < 6; p++) {
      for (let m = 0; m < 100; m++) {
        many.push({
          name: `p${p}/p${p}-m${m}`,
          model: `p${p}-m${m}`,
          provider: `p${p}`,
          active: false,
        });
      }
    }
    hoisted.api.listModels.mockResolvedValueOnce(many);
    hoisted.api.getLocalModelsConfig.mockResolvedValueOnce({ "bonsai-8b": { enabled: true } });
    render(<ModelDialog open onClose={vi.fn()} purpose="permission" />);

    await waitFor(() => expect(screen.getByText("bonsai-8b")).toBeInTheDocument());
    // The cap still trimmed the registry.
    expect(screen.queryByText("p5-m0")).toBeNull();
  });
});

describe("ModelDialog main/advisor local models", () => {
  const localModel = (id: string, over: Partial<LocalModel> = {}): LocalModel => ({
    id,
    source: "builtin" as const,
    repo: "o/m",
    file: "m.gguf",
    size: 1,
    engine: "llamacpp" as const,
    registered: true,
    enabled: true,
    port: 11458,
    max_parallel: 1,
    context_size: 4096,
    state: "ready" as const,
    error: "",
    ...over,
  });

  it("offers the MAIN picker only local models whose server is running", async () => {
    hoisted.api.listLocalModels.mockResolvedValueOnce({
      models: [
        localModel("local/ready-vl", { state: "ready" }),
        localModel("local/stopped-vl", { state: "stopped" }),
        localModel("local/disabled-vl", { state: "ready", enabled: false }),
      ],
    });
    render(<ModelDialog open onClose={vi.fn()} purpose="main" />);

    await waitFor(() => expect(screen.getByText("local/ready-vl")).toBeInTheDocument());
    expect(screen.queryByText("local/stopped-vl")).toBeNull();
    expect(screen.queryByText("local/disabled-vl")).toBeNull();
  });

  it("offers the advisor picker every enabled local model, running or not", async () => {
    // AdvisorTool warms a local advisor before building its client, so a
    // stopped-but-enabled entry is usable there (unlike the main picker).
    hoisted.api.listLocalModels.mockResolvedValueOnce({
      models: [
        localModel("local/ready-vl", { state: "ready" }),
        localModel("local/stopped-vl", { state: "stopped" }),
        localModel("local/disabled-vl", { state: "ready", enabled: false }),
      ],
    });
    render(<ModelDialog open onClose={vi.fn()} purpose="advisor" />);

    await waitFor(() => expect(screen.getByText("local/stopped-vl")).toBeInTheDocument());
    expect(screen.getByText("local/ready-vl")).toBeInTheDocument();
    expect(screen.queryByText("local/disabled-vl")).toBeNull();
  });
});

describe("ModelDialog all-providers toggle", () => {
  const unconfigured: ModelInfo = {
    name: "nano-gpt/only-unconfigured",
    model: "only-unconfigured",
    provider: "nano-gpt",
    active: false,
  };

  it("defaults to configured-only, loads the full registry when toggled on, and resets off on reopen", async () => {
    const { rerender } = render(<ModelDialog open onClose={vi.fn()} />);
    // Default: opened with configured=true and the unconfigured row is absent.
    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }),
    );
    expect(screen.getByLabelText("Show all providers")).not.toBeChecked();
    expect(screen.queryByText("only-unconfigured")).toBeNull();

    // Toggle on: no configured param, full list rendered.
    hoisted.api.listModels.mockResolvedValueOnce([
      ...hoisted.models.map((m) => ({ ...m })),
      unconfigured,
    ]);
    fireEvent.click(screen.getByLabelText("Show all providers"));
    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({}),
    );
    await waitFor(() => expect(screen.getByText("only-unconfigured")).toBeInTheDocument());

    // Close and reopen: the toggle resets to off (default) and the list is
    // requested configured-only again.
    hoisted.api.listModels.mockClear();
    rerender(<ModelDialog open={false} onClose={vi.fn()} />);
    rerender(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() =>
      expect(hoisted.api.listModels).toHaveBeenCalledWith({ configured: true }),
    );
    expect(screen.getByLabelText("Show all providers")).not.toBeChecked();
    expect(screen.queryByText("only-unconfigured")).toBeNull();
  });
});

describe("ModelDialog recents context menu", () => {
  it("removes a recently used model via right-click → Remove from recently used", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    // Right-click the recents row to open the context menu.
    const row = document.querySelector<HTMLElement>('[data-list-nav-id="recents:anthropic/claude-a"]');
    expect(row).not.toBeNull();
    fireEvent.contextMenu(row!);

    const menuItem = screen.getByRole("menuitem", { name: "Remove from recently used" });
    expect(menuItem).toBeInTheDocument();
    fireEvent.click(menuItem);

    await waitFor(() =>
      expect(hoisted.api.removeModelRecent).toHaveBeenCalledWith("anthropic/claude-a"),
    );

    // The optimistic removal drops the row from the section immediately; the
    // resync from the endpoint confirms it.
    await waitFor(() => expect(screen.queryByText("Recently Used")).toBeNull());
    expect(screen.getByText("★ Favorites")).toBeInTheDocument();
    expect(screen.getByText("anthropic/claude-a")).toBeInTheDocument();
  });

  it("does not offer Remove from recently used on non-recents rows", async () => {
    render(<ModelDialog open onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Recently Used")).toBeInTheDocument());

    // gpt-c lives in the openai provider group, not recents.
    const row = document.querySelector<HTMLElement>('[data-list-nav-id="openai:openai/gpt-c"]');
    expect(row).not.toBeNull();
    // No Radix wrapper on this row, so the renderer's own handler must still
    // suppress the native menu (dispatchEvent returns false when prevented).
    expect(fireEvent.contextMenu(row!)).toBe(false);

    expect(screen.queryByRole("menuitem", { name: "Remove from recently used" })).toBeNull();
    expect(hoisted.api.removeModelRecent).not.toHaveBeenCalled();
  });
});

describe("ModelDialogHost", () => {
  it("opens for the requested purpose without a parent state change", async () => {
    const { ModelDialogHost } = await import("./ModelDialogHost");
    const ref: { current: import("./ModelDialogHost").ModelDialogHostHandle | null } = { current: null };
    let parentRenders = 0;
    function Parent() {
      parentRenders++;
      return <ModelDialogHost ref={ref} />;
    }
    render(<Parent />);
    const rendersAfterMount = parentRenders;
    expect(screen.queryByRole("dialog")).toBeNull();

    act(() => ref.current!.open("advisor"));
    await waitFor(() => expect(screen.getByText("Select Advisor Model")).toBeInTheDocument());
    // The row list is deferred behind the dialog shell but must still mount.
    await waitFor(() => expect(document.querySelectorAll("[data-list-nav-row]").length).toBeGreaterThan(0));
    expect(parentRenders).toBe(rendersAfterMount);
  });

  it("retitles an already-open dialog opened for another purpose", async () => {
    const { ModelDialogHost } = await import("./ModelDialogHost");
    const ref: { current: import("./ModelDialogHost").ModelDialogHostHandle | null } = { current: null };
    render(<ModelDialogHost ref={ref} />);
    act(() => ref.current!.open("advisor"));
    await waitFor(() => expect(screen.getByText("Select Advisor Model")).toBeInTheDocument());

    act(() => ref.current!.open("main"));
    await waitFor(() => expect(screen.getByText("Select Model")).toBeInTheDocument());
    expect(screen.queryByText("Select Advisor Model")).toBeNull();
  });

  it("writes nothing for an unknown purpose, then reopens normally", async () => {
    const { ModelDialogHost } = await import("./ModelDialogHost");
    const ref: { current: import("./ModelDialogHost").ModelDialogHostHandle | null } = { current: null };
    render(<ModelDialogHost ref={ref} />);
    act(() => ref.current!.open("not-a-purpose" as ModelDialogTab));
    await waitFor(() =>
      expect(document.querySelectorAll("[data-list-nav-row]").length).toBeGreaterThan(0),
    );

    // handleSelect's default branch only calls onPick, and the host passes none.
    fireEvent.click(document.querySelector<HTMLElement>('[data-list-nav-id="openai:openai/gpt-b"]')!);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(hoisted.api.setConfigModel).not.toHaveBeenCalled();
    expect(hoisted.api.setSessionModel).not.toHaveBeenCalled();
    expect(hoisted.api.setPermissionModel).not.toHaveBeenCalled();

    act(() => ref.current!.open("main"));
    await waitFor(() => expect(screen.getByText("Select Model")).toBeInTheDocument());
  });
});
