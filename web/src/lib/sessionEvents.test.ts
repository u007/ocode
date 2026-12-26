import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  routeBusEnvelope,
  reconcileOpenSessions,
  revalidateSession,
  hydrateSessionOnActivation,
  applyReconcileState,
  RECONCILE_PAGE_SIZE,
  LIVE_DELTA_FLUSH_MS,
  cancelLiveDeltas,
  closeSessionBackend,
  __resetLastAppliedSeqForTests,
  type SessionEventRouter,
} from "./sessionEvents";
import { noteSessionRevision, resetSessionRevisions } from "./sessionRevision";
import type { BusEnvelope } from "./eventBus";
import type { ChatAction, ChatState } from "../stores/chatStore";
import { chatReducer, initialState } from "../stores/chatStore";
import { clearDraft, getDraft, setDraft } from "./tabDrafts";
import { clearQueue, getQueue, pushQueued, QUEUE_CHANGED_EVENT } from "./tabQueue";
import { browserStore } from "./browserStore";
import {
  __resetCompactionStateForTests,
  clearCompaction,
  getCompactionState,
  markLocalCompactionEnd,
  markLocalCompactionStart,
  resetCompactionGenerations,
  setCompactionState,
} from "./compactionState";

const mockGetSessionState = vi.fn();
const mockGetSession = vi.fn();
const mockCloseSession = vi.fn();
vi.mock("../api/client", () => ({
  api: {
    getSessionState: (...a: unknown[]) => mockGetSessionState(...a),
    getSession: (...a: unknown[]) => mockGetSession(...a),
    closeSession: (...a: unknown[]) => mockCloseSession(...a),
  },
  apiPath: (p: string) => p,
}));

function env(event: string, over: Partial<BusEnvelope> = {}): BusEnvelope {
  return { event, project: "/proj", session_id: "s1", seq: 1, data: {}, ...over };
}

function makeRouter(
  openIds: string[] = ["s1"],
  onNewTab?: (id: string, project?: string) => void,
  hostFor?: (sessionId: string) => string | undefined,
) {
  const actions: ChatAction[] = [];
  const projectActions: unknown[] = [];
  let state: ChatState = initialState;
  const router: SessionEventRouter = {
    openSessionIds: new Set(openIds),
    dispatch: (a) => {
      actions.push(a);
      state = chatReducer(state, a);
    },
    projectDispatch: (a) => void projectActions.push(a),
    getState: () => state,
    onNewTab,
    hostFor,
  };
  return { router, actions, projectActions, getState: () => state };
}

/** Marks sessions as opened this page load (their ChatPanel mounted): lazy tab
 *  hydration only fetches a transcript for such slices. */
function hydrate(router: SessionEventRouter, ...ids: string[]) {
  for (const id of ids) router.dispatch({ type: "MARK_INITIALIZED", sessionId: id });
}

describe("routeBusEnvelope", () => {
  beforeEach(() => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    __resetCompactionStateForTests();
    clearCompaction("s1");
    clearCompaction("s2");
  });
  afterEach(() => vi.restoreAllMocks());

  it("routes compaction lifecycle events for a client that did not start them", () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("compaction_started", { data: { started_at: "2026-09-25T15:00:00Z" } }),
      router,
    );
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });

    routeBusEnvelope(env("compaction_done", { data: { ok: true } }), router);
    expect(getCompactionState("s1")).toBeUndefined();
  });

  it("keeps a failed compaction visible to the other client", () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(env("compaction_started", { data: { started_at: "2026-09-25T15:00:00Z" } }), router);
    routeBusEnvelope(
      env("compaction_done", { data: { ok: false, error: "summarizer failed" } }),
      router,
    );
    expect(getCompactionState("s1")).toEqual({ status: "error", error: "summarizer failed" });
  });

  it("ignores a late done from an older generation after a newer start", () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("compaction_started", { data: { started_at: "2026-09-25T15:00:02Z", generation: 2 } }),
      router,
    );
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });

    routeBusEnvelope(env("compaction_done", { data: { ok: true, generation: 1 } }), router);
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });

    routeBusEnvelope(env("compaction_done", { data: { ok: true, generation: 2 } }), router);
    expect(getCompactionState("s1")).toBeUndefined();
  });

  it("does not resurrect a group whose done arrived before its late start", () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(env("compaction_done", { data: { ok: true, generation: 3 } }), router);
    routeBusEnvelope(
      env("compaction_started", { data: { started_at: "2026-09-25T15:00:03Z", generation: 3 } }),
      router,
    );
    expect(getCompactionState("s1")).toBeUndefined();
  });

  it("accepts a new server generation after an SSE reconnect resets the counter", () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(env("compaction_done", { data: { ok: true, generation: 5 } }), router);
    resetCompactionGenerations();
    routeBusEnvelope(
      env("compaction_started", { data: { started_at: "2026-09-25T16:00:00Z", generation: 1 } }),
      router,
    );
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });
  });

  it("routes chat events to the open session's slice", () => {
    vi.useFakeTimers();
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "hi" } }), router);
    routeBusEnvelope(env("text", { data: { delta: "hel" } }), router);
    routeBusEnvelope(env("text", { data: { delta: "lo" } }), router);
    // isStreaming flips synchronously; the delta text itself is coalesced.
    expect(getState().sessions["s1"].isStreaming).toBe(true);
    vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
    const slice = getState().sessions["s1"];
    expect(slice.messages[0]).toMatchObject({ role: "user", content: "hi" });
    expect(slice.live).toEqual([{ kind: "text", text: "hello" }]);
    vi.useRealTimers();
  });

  // Snapshot-before-SSE race on a brand-new session: POST /api/chat persists
  // the user message to disk BEFORE returning 202, and the tab's rekey makes
  // ChatPanel fetch that snapshot while the agent is still bootstrapping. The
  // later `user_message` echo must not append a second copy. Both copies
  // carry the same durable user_seq (server stamps it identically), which is
  // the dedup identity — plain content equality would conflate two
  // legitimate identical consecutive messages.
  it("does not append a user_message echo already present by user_seq", () => {
    const { router, getState } = makeRouter(["s1"]);
    router.dispatch({
      type: "MERGE_SNAPSHOT",
      sessionId: "s1",
      messages: [{ role: "user", content: "hi", user_seq: 1 }],
      total: 1,
    });
    routeBusEnvelope(env("user_message", { data: { content: "hi", user_seq: 1 } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.messages).toHaveLength(1);
    expect(slice.isStreaming).toBe(true);
  });

  it("still appends identical consecutive user messages with distinct user_seq", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "again", user_seq: 1 } }), router);
    routeBusEnvelope(env("user_message", { data: { content: "again", user_seq: 2 } }), router);
    expect(getState().sessions["s1"].messages).toHaveLength(2);
  });

  // Queued input injected mid-turn: assistant output already streamed into
  // `live` (rendered after `messages`), so the echo must join `live` in order
  // or the user line is hoisted above output that preceded it.
  it("keeps a mid-turn user_message after the live output that preceded it", () => {
    vi.useFakeTimers();
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "first", user_seq: 1 } }), router);
    routeBusEnvelope(env("text", { data: { delta: "working" } }), router);
    vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
    routeBusEnvelope(env("user_message", { data: { content: "also", user_seq: 2 } }), router);
    routeBusEnvelope(env("user_message", { data: { content: "also", user_seq: 2 } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.messages).toHaveLength(1);
    expect(slice.live).toEqual([
      { kind: "text", text: "working" },
      { kind: "user", content: "also", user_seq: 2 },
    ]);
    vi.useRealTimers();
  });

  it("never dedupes a legacy user_message without user_seq", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "x" } }), router);
    routeBusEnvelope(env("user_message", { data: { content: "x" } }), router);
    expect(getState().sessions["s1"].messages).toHaveLength(2);
  });

  // Mid-turn injection pickup: a message typed while streaming is injected
  // into the live loop AND kept in tabQueue flagged `dispatched` (up-arrow
  // recall + drain backstop). The server's user_message echo for an injected
  // message confirms the agent spliced it in — the queue entry must be
  // dropped at that moment (web mirror of the TUI's removeQueuedInputByText),
  // or the "N queued" line lingers until the turn-end drain silently
  // discards it. Only a DISPATCHED entry matching the content is dropped; the
  // echo for a turn's own opening message finds no queue entry (no-op), and
  // pending (undispatched) entries are never touched.
  it("drops the dispatched queue entry when the injected message's pickup echo arrives", () => {
    const { router } = makeRouter(["s1"]);
    const seen: { tabId: string }[] = [];
    const onQueueChanged = (e: Event) => seen.push((e as CustomEvent<{ tabId: string }>).detail);
    window.addEventListener(QUEUE_CHANGED_EVENT, onQueueChanged);
    try {
      pushQueued("s1", { kind: "message", text: "injected", dispatched: true });
      pushQueued("s1", { kind: "message", text: "still pending" });
      routeBusEnvelope(env("user_message", { data: { content: "injected", user_seq: 7 } }), router);
      // The dispatched entry is gone; the pending one survives for the drain.
      expect(getQueue("s1")).toEqual([{ kind: "message", text: "still pending" }]);
      expect(seen).toEqual([{ tabId: "s1" }]);
    } finally {
      window.removeEventListener(QUEUE_CHANGED_EVENT, onQueueChanged);
    }
    clearQueue("s1");
  });

  it("a turn-opening user_message echo is a no-op for the queue", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "hi", user_seq: 1 } }), router);
    expect(getQueue("s1")).toEqual([]);
    expect(getState().sessions["s1"].messages).toHaveLength(1);
  });

  // Guards the fix for the desktop-app CPU spike: a reasoning stream can
  // emit far more, smaller deltas than plain text — without coalescing, each
  // one dispatched (and re-rendered) individually. See TODO.md's TUI
  // precedent for the identical class of bug.
  describe("thinking/text delta coalescing", () => {
    afterEach(() => vi.useRealTimers());

    it("coalesces many rapid deltas into a single dispatch per flush interval", () => {
      vi.useFakeTimers();
      const { router, actions, getState } = makeRouter(["s1"]);
      for (let i = 0; i < 50; i++) {
        routeBusEnvelope(env("thinking", { data: { delta: `${i} ` } }), router);
      }
      const liveDeltaCountBeforeFlush = actions.filter((a) => a.type === "LIVE_DELTA").length;
      expect(liveDeltaCountBeforeFlush).toBe(0);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
      const liveDeltaCountAfterFlush = actions.filter((a) => a.type === "LIVE_DELTA").length;
      expect(liveDeltaCountAfterFlush).toBe(1);
      const expected = Array.from({ length: 50 }, (_, i) => `${i} `).join("");
      expect(getState().sessions["s1"].live).toEqual([{ kind: "thinking", text: expected }]);
    });

    it("flushes a pending delta immediately when the turn ends, losing no text", () => {
      vi.useFakeTimers();
      const { router, getState } = makeRouter(["s1"]);
      routeBusEnvelope(env("thinking", { data: { delta: "partial" } }), router);
      // turn_done fires before the flush timer would have — must not drop it.
      routeBusEnvelope(env("turn_done", { data: {} }), router);
      expect(getState().sessions["s1"].live).toEqual([{ kind: "thinking", text: "partial" }]);
      expect(getState().sessions["s1"].isStreaming).toBe(false);
    });

    it("flushes a pending delta immediately when a messages snapshot lands", () => {
      vi.useFakeTimers();
      const { router, getState } = makeRouter(["s1"]);
      routeBusEnvelope(env("text", { data: { delta: "partial" } }), router);
      routeBusEnvelope(env("messages", { data: [{ role: "assistant", content: "final" }] }), router);
      // The turn-boundary snapshot clears `live` regardless — this asserts the
      // buffered delta's now-cancelled timer doesn't fire later and resurrect
      // a stray live block after the snapshot committed.
      const slice = getState().sessions["s1"];
      expect(slice.live).toEqual([]);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS * 2);
      expect(getState().sessions["s1"].live).toEqual([]);
    });

    it("cancelLiveDeltas drops a pending buffer without dispatching (tab close)", () => {
      vi.useFakeTimers();
      const { router, actions } = makeRouter(["s1"]);
      routeBusEnvelope(env("thinking", { data: { delta: "x" } }), router);
      cancelLiveDeltas("s1");
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS * 2);
      expect(actions.some((a) => a.type === "LIVE_DELTA")).toBe(false);
    });

    // Regression for the split-bubble bug: the model streams "…and d", the
    // 90ms flush lands it, then "esktop." is buffered just as tool_start
    // arrives. Without flushing before part-appending dispatches, the tail
    // flushed after the tool block and rendered as a separate bubble below
    // the tools (text | bash | grep | "esktop.").
    it("flushes a pending text tail into the bubble above an incoming tool part", () => {
      vi.useFakeTimers();
      const { router, getState } = makeRouter(["s1"]);
      routeBusEnvelope(env("text", { data: { delta: "…and d" } }), router);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS); // first segment lands
      routeBusEnvelope(env("text", { data: { delta: "esktop." } }), router);
      // tool_start lands while "esktop." is still buffered:
      routeBusEnvelope(
        env("tool_start", { data: { tool: "bash", call_id: "c1", command: "ls" } }),
        router,
      );
      // Order must already be correct without waiting for the flush timer.
      expect(getState().sessions["s1"].live).toEqual([
        { kind: "text", text: "…and desktop." },
        { kind: "tool", tool: "bash", callId: "c1", command: "ls", startedAt: expect.any(Number) },
      ]);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS * 2);
      expect(getState().sessions["s1"].live).toEqual([
        { kind: "text", text: "…and desktop." },
        { kind: "tool", tool: "bash", callId: "c1", command: "ls", startedAt: expect.any(Number) },
      ]);
    });

    it("keeps genuinely post-tool text in a new part below the tool block", () => {
      vi.useFakeTimers();
      const { router, getState } = makeRouter(["s1"]);
      routeBusEnvelope(
        env("tool_start", { data: { tool: "bash", call_id: "c1" } }),
        router,
      );
      routeBusEnvelope(env("text", { data: { delta: "after the tool" } }), router);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
      expect(getState().sessions["s1"].live).toEqual([
        { kind: "tool", tool: "bash", callId: "c1", startedAt: expect.any(Number) },
        { kind: "text", text: "after the tool" },
      ]);
    });

    it("flushes pending deltas before an active permission_check / advisor_checkpoint status part", () => {
      vi.useFakeTimers();
      const { router, getState } = makeRouter(["s1"]);
      routeBusEnvelope(env("text", { data: { delta: "tail" } }), router);
      routeBusEnvelope(
        env("permission_check", { data: { tool: "bash", model: "m", active: true } }),
        router,
      );
      routeBusEnvelope(env("thinking", { data: { delta: "t2" } }), router);
      routeBusEnvelope(
        env("advisor_checkpoint", { data: { kind: "pre", active: true } }),
        router,
      );
      expect(getState().sessions["s1"].live).toEqual([
        { kind: "text", text: "tail" },
        { kind: "status", text: "Checking permission for bash (m)…" },
        { kind: "thinking", text: "t2" },
        { kind: "status", text: "Advisor pre checkpoint — reviewing…" },
      ]);
    });

    it("does not flush on inactive permission_check (removes a part, appends none)", () => {
      vi.useFakeTimers();
      const { router, actions, getState } = makeRouter(["s1"]);
      routeBusEnvelope(
        env("permission_check", { data: { tool: "bash", model: "m", active: true } }),
        router,
      );
      routeBusEnvelope(env("text", { data: { delta: "buf" } }), router);
      routeBusEnvelope(
        env("permission_check", { data: { tool: "bash", model: "m", active: false } }),
        router,
      );
      // The status part removal must not have dragged the buffered text out
      // early — it lands only when its own flush timer fires.
      expect(actions.filter((a) => a.type === "LIVE_DELTA")).toHaveLength(0);
      vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
      expect(getState().sessions["s1"].live).toEqual([{ kind: "text", text: "buf" }]);
    });
  });

  it("permission_check surfaces and clears a status live part", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("permission_check", { data: { tool: "bash", model: "local/qwen3-4b", active: true } }),
      router,
    );
    expect(getState().sessions["s1"].live).toEqual([
      { kind: "status", text: "Checking permission for bash (local/qwen3-4b)…" },
    ]);
    routeBusEnvelope(
      env("permission_check", { data: { tool: "bash", model: "local/qwen3-4b", active: false } }),
      router,
    );
    expect(getState().sessions["s1"].live).toEqual([]);
  });

  it("advisor_checkpoint surfaces and clears a status live part", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("advisor_checkpoint", { data: { kind: "done", active: true } }), router);
    expect(getState().sessions["s1"].live).toEqual([
      { kind: "status", text: "Advisor done checkpoint — reviewing…" },
    ]);
    routeBusEnvelope(env("advisor_checkpoint", { data: { kind: "done", active: false } }), router);
    expect(getState().sessions["s1"].live).toEqual([]);
  });

  it("advisor_checkpoint shows the before-commit review", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("advisor_checkpoint", { data: { kind: "commit", active: true } }), router);
    expect(getState().sessions["s1"].live).toEqual([
      { kind: "status", text: "Advisor commit checkpoint — reviewing…" },
    ]);
    routeBusEnvelope(env("advisor_checkpoint", { data: { kind: "commit", active: false } }), router);
    expect(getState().sessions["s1"].live).toEqual([]);
  });

  it("discovery and md_indexing append transient notice live parts", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("discovery", { data: { delta: "Notion/search, github/pr" } }), router);
    routeBusEnvelope(env("md_indexing", { data: { delta: "docs/README.md" } }), router);
    expect(getState().sessions["s1"].live).toEqual([
      { kind: "notice", text: "Discovered: Notion/search, github/pr" },
      { kind: "notice", text: "Indexing: docs/README.md" },
    ]);
  });

  it("flushes a buffered text tail before a discovery notice (no mid-sentence split)", () => {
    vi.useFakeTimers();
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("text", { data: { delta: "working on it" } }), router);
    routeBusEnvelope(env("discovery", { data: { delta: "Skill/x" } }), router);
    // No timer advance: the notice's flush must have dispatched the tail.
    expect(getState().sessions["s1"].live).toEqual([
      { kind: "text", text: "working on it" },
      { kind: "notice", text: "Discovered: Skill/x" },
    ]);
    vi.useRealTimers();
  });

  it("turn lifecycle drives turn state (streaming flag)", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_started", { data: { session_id: "s1" } }), router);
    expect(getState().sessions["s1"].turnActive).toBe(true);
    routeBusEnvelope(env("turn_done", { data: { session_id: "s1" } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.turnActive).toBe(false);
    expect(slice.isStreaming).toBe(false);
    expect(slice.lastHeartbeatAt).toBeNull();
  });

  it("turn_error surfaces the error and clears turn state", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "boom" } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.turnActive).toBe(false);
    expect(slice.error).toBe("boom");
  });

  // A failed turn must stop the spinner as well as the turn state: turn_error
  // is the only terminal frame the permission/question continuation paths emit
  // on the bus, so leaving isStreaming set makes a failed turn look like one
  // that is still streaming forever.
  it("turn_error stops the streaming spinner", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("user_message", { data: { content: "hi" } }), router);
    expect(getState().sessions["s1"].isStreaming).toBe(true);
    routeBusEnvelope(env("turn_error", { data: { error: "boom" } }), router);
    expect(getState().sessions["s1"].isStreaming).toBe(false);
  });

  // A user cancellation (Stop / Esc) is the user's own action, not a failure.
  // The server flags it explicitly (internal/server/run_states.go:
  // ErrTurnCancelled). Painting it as a red error and offering the Retry
  // affordance made a deliberate Stop look like a crash, and blocked the
  // composer right when the user wants to type their next message.
  it("turn_error for a cancellation clears the error instead of showing one", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "cancelled", cancelled: true } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.error).toBeNull();
    // The turn state still unwinds — the cancelled turn IS over.
    expect(slice.turnActive).toBe(false);
    expect(slice.isStreaming).toBe(false);
    // And the composer must NOT offer Retry: there is no failure to retry.
    expect(slice.turnError).toBe(false);
  });

  // The negative control: a genuine failure still surfaces, and still offers
  // Retry. Without this, a client that swallowed every turn_error would look
  // correct on the cancellation case while hiding real errors.
  it("turn_error for a genuine failure still surfaces and still offers Retry", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "provider exploded" } }), router);
    const slice = getState().sessions["s1"];
    expect(slice.error).toBe("provider exploded");
    expect(slice.turnError).toBe(true);
  });

  it("session_bootstrap records the stage", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("session_bootstrap", { data: { stage: "mcp" } }), router);
    expect(getState().sessions["s1"].bootstrapStage).toBe("mcp");
  });

  // The headless server's live agent-loop feed. Before this, the bottom status
  // bar's "⟳ llm · ⚙ tool · @ agent" row only ever filled in when a TUI was
  // attached; web chat and desktop chat are both headless, so it showed a bare
  // tool name or "working…" instead. The `agent_activity` frame merges the three
  // activity fields into tuiStatus so StatusBar's existing renderer works
  // against either source.
  it("agent_activity merges live agent-loop activity into the session's status snapshot", () => {
    const { router, actions, getState } = makeRouter(["s1"]);
    // A full status snapshot arrives first (turn start): model + context are
    // the fields the rest of the status bar renders.
    routeBusEnvelope(
      env("status", { data: { main_model: "anthropic/claude", context_current_tokens: 1234 } }),
      router,
    );
    routeBusEnvelope(
      env("agent_activity", {
        data: {
          session_id: "s1",
          llm_running: true,
          active_tools: [{ name: "bash", started_at: "2026-09-24T10:00:00Z" }],
          active_agents: ["code-reviewer"],
        },
      }),
      router,
    );

    expect(actions.some((a) => a.type === "SET_AGENT_ACTIVITY")).toBe(true);
    const snap = getState().sessions["s1"].tuiStatus;
    expect(snap?.llm_running).toBe(true);
    expect(snap?.active_tools).toEqual([{ name: "bash", started_at: "2026-09-24T10:00:00Z" }]);
    expect(snap?.active_agents).toEqual(["code-reviewer"]);
    // The merge must NOT clobber the rest of the snapshot — that is the whole
    // reason this is a separate event instead of a partial `status` payload.
    expect(snap?.main_model).toBe("anthropic/claude");
    expect(snap?.context_current_tokens).toBe(1234);
  });

  // A tool that finished publishes a frame with no tools left. Without this the
  // bar would keep showing a dead "⚙ bash" for the rest of the turn.
  it("agent_activity with an empty payload clears the running tools", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("agent_activity", {
        data: { session_id: "s1", active_tools: [{ name: "bash" }], active_agents: ["scout"] },
      }),
      router,
    );
    routeBusEnvelope(env("agent_activity", { data: { session_id: "s1" } }), router);

    const snap = getState().sessions["s1"].tuiStatus;
    expect(snap?.llm_running).toBe(false);
    expect(snap?.active_tools).toEqual([]);
    expect(snap?.active_agents).toEqual([]);
  });

  // Turn boundary: nothing is running any more, so a late frame must not park a
  // dead "⟳ llm" in the snapshot that the NEXT turn would inherit.
  it("turn_done clears the live agent activity", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("status", { data: { main_model: "anthropic/claude" } }),
      router,
    );
    routeBusEnvelope(
      env("agent_activity", { data: { session_id: "s1", llm_running: true, active_tools: [{ name: "bash" }] } }),
      router,
    );
    expect(getState().sessions["s1"].tuiStatus?.llm_running).toBe(true);

    routeBusEnvelope(env("turn_done", { data: { session_id: "s1" } }), router);
    const snap = getState().sessions["s1"].tuiStatus;
    expect(snap?.llm_running).toBeUndefined();
    expect(snap?.active_tools).toBeUndefined();
    expect(snap?.active_agents).toBeUndefined();
    // Clearing activity must not disturb the rest of the status snapshot.
    expect(snap?.main_model).toBe("anthropic/claude");
  });

  it("session_started rekeys a new-* tab and keeps the routing set in sync", () => {
    const { router, actions, projectActions } = makeRouter(["new-123"]);
    setDraft("new-123", "draft");
    pushQueued("new-123", { kind: "message", text: "queued" });
    routeBusEnvelope(
      env("session_started", { session_id: "s9", data: { session_id: "s9", request_id: "new-123" } }),
      router,
    );
    expect(actions.some((a) => a.type === "REKEY_SESSION" && a.oldId === "new-123" && a.newId === "s9")).toBe(true);
    expect(projectActions).toEqual([
      expect.objectContaining({ type: "UPDATE_TAB_ID", oldId: "new-123", newId: "s9" }),
    ]);
    expect(router.openSessionIds.has("new-123")).toBe(false);
    expect(router.openSessionIds.has("s9")).toBe(true);
    expect(getDraft("new-123")).toBe("");
    expect(getDraft("s9")).toBe("draft");
    expect(getQueue("new-123")).toEqual([]);
    expect(getQueue("s9")).toEqual([{ kind: "message", text: "queued" }]);
    clearDraft("s9");
    clearQueue("s9");
  });

  it("session_rekeyed rebinds an open tab to the new session id", () => {
    const { router, actions, projectActions } = makeRouter(["old-id"]);
    setDraft("old-id", "draft");
    pushQueued("old-id", { kind: "message", text: "queued" });
    routeBusEnvelope(
      env("session_rekeyed", { session_id: "new-id", data: { session_id: "new-id", old_id: "old-id" } }),
      router,
    );
    expect(actions.some((a) => a.type === "REKEY_SESSION" && a.oldId === "old-id" && a.newId === "new-id")).toBe(true);
    expect(projectActions).toEqual([
      expect.objectContaining({ type: "UPDATE_TAB_ID", oldId: "old-id", newId: "new-id" }),
    ]);
    expect(router.openSessionIds.has("old-id")).toBe(false);
    expect(router.openSessionIds.has("new-id")).toBe(true);
    expect(getDraft("new-id")).toBe("draft");
    expect(getQueue("new-id")).toEqual([{ kind: "message", text: "queued" }]);
    clearDraft("new-id");
    clearQueue("new-id");
  });

  it("session_rekeyed for an untracked session does not rebind other tabs", () => {
    const { router, actions, projectActions } = makeRouter(["unrelated"]);
    routeBusEnvelope(
      env("session_rekeyed", { session_id: "new-id", data: { session_id: "new-id", old_id: "not-open" } }),
      router,
    );
    expect(actions.some((a) => a.type === "REKEY_SESSION")).toBe(false);
    expect(projectActions).toEqual([]);
    expect(router.openSessionIds.has("unrelated")).toBe(true);
  });

  it("does not create a slice for a never-opened session (memory-leak guard)", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("text", { session_id: "other", data: { delta: "x" } }), router);
    expect(warn).not.toHaveBeenCalled();
    expect(getState().sessions["other"]).toBeUndefined();
  });

  it("keeps updating an existing slice after its tab closes (late turn tail)", () => {
    const { router, getState } = makeRouter(["s1", "old"]);
    routeBusEnvelope(env("user_message", { session_id: "old", data: { content: "hi" } }), router);
    // Tab closes: the id leaves the routing set, but the slice shell remains
    // until RESET — late turn-tail events must still land on it.
    router.openSessionIds.delete("old");
    routeBusEnvelope(env("turn_done", { session_id: "old", data: {} }), router);
    expect(getState().sessions["old"]).toBeDefined();
    expect(getState().sessions["old"]?.turnActive).toBe(false);
  });

  it("session-tagged status never leaks its advisor gate into the global fallback; a process-global status still seeds it", () => {
    const { router, getState } = makeRouter(["s1"]);
    // A session-tagged snapshot carries that chat's own advisor gate
    // (per-session since the toggle was scoped): it must not overwrite the
    // shared pre-session/draft fallback, nor create a slice for an unopened
    // session, nor replace the global model.
    routeBusEnvelope(
      env("status", { session_id: "ghost", data: { advisor_enabled: false, main_model: "m" } }),
      router,
    );
    expect(getState().sessions["ghost"]).toBeUndefined();
    expect(getState().advisorEnabled).toBe(true);
    // A status snapshot's main_model is that session's effective model (which
    // may be a per-session override). Feeding it into the global model is what
    // made one tab's model leak across every tab — the global stays at its
    // startup (config) value.
    expect(getState().model).toBeNull();

    // A genuinely process-global snapshot (no session id) still seeds it.
    routeBusEnvelope(env("status", { session_id: "", data: { advisor_enabled: false } }), router);
    expect(getState().advisorEnabled).toBe(false);
  });

  it("session-tagged status carries the advisor MODEL to that chat only, never to the global", () => {
    // The advisor model is per chat, so one chat's pick must not repaint every
    // other tab's picker. The server stamps the session's own model into a
    // session-tagged snapshot; only an untagged snapshot may write the global
    // (which is the default a NEW chat starts with).
    const { router, getState } = makeRouter(["s1", "s2"]);
    routeBusEnvelope(
      env("status", {
        session_id: "s1",
        data: { advisor_model: "openai/gpt-5.1", advisor_checkpoints: ["done"] },
      }),
      router,
    );
    expect(getState().sessions["s1"]?.tuiStatus?.advisor_model).toBe("openai/gpt-5.1");
    expect(getState().sessions["s1"]?.advisorModel).toBeUndefined();
    expect(getState().sessions["s1"]?.tuiStatus?.advisor_checkpoints).toEqual(["done"]);
    // The other chat is untouched, and the global new-chat default is not
    // overwritten by this chat's value.
    expect(getState().sessions["s2"]?.tuiStatus?.advisor_model).toBeUndefined();
    expect(getState().advisorModel).toBeNull();

    // An untagged (process-global) snapshot still seeds the default.
    routeBusEnvelope(
      env("status", { session_id: "", data: { advisor_model: "deepseek/deepseek-v4-pro" } }),
      router,
    );
    expect(getState().advisorModel).toBe("deepseek/deepseek-v4-pro");
    // ...and still must not stamp either chat's slice.
    expect(getState().sessions["s1"]?.tuiStatus?.advisor_model).toBe("openai/gpt-5.1");
  });

  it("a tagged status without advisor_model clears the session's model without leaving an override", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("status", {
        session_id: "s1",
        data: { advisor_model: "openai/gpt-5.1", advisor_checkpoints: ["done"] },
      }),
      router,
    );
    expect(getState().sessions["s1"]?.tuiStatus?.advisor_model).toBe("openai/gpt-5.1");
    // Remote clear: the server omits an empty advisor_model field.
    routeBusEnvelope(
      env("status", {
        session_id: "s1",
        data: { session_title: "S", updated_at: "2026-12-25T15:00:00Z" },
      }),
      router,
    );
    expect(getState().sessions["s1"]?.tuiStatus?.advisor_model).toBeUndefined();
    expect(getState().sessions["s1"]?.advisorModel).toBeUndefined();
  });

  it("warns for a session-scoped event without any session id", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(env("text", { session_id: "", data: { delta: "x" } }), router);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining("without a session id"));
  });

  it("status events patch the open session's slice (per-session model included) and update global fields", () => {
    const { router, getState, actions } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("status", {
        session_id: "s1",
        data: { session_id: "s1", session_title: "T", main_model: "m1", small_model: "sm" },
      }),
      router,
    );
    const slice = getState().sessions["s1"];
    expect(slice.tuiStatus?.session_title).toBe("T");
    // Per-session model lives on the slice snapshot only — no global SET_MODEL
    // is dispatched, so a model change on s1 never appears on other tabs.
    expect(slice.tuiStatus?.main_model).toBe("m1");
    expect(getState().model).toBeNull();
    expect(actions.some((a) => a.type === "SET_MODEL")).toBe(false);
    expect(getState().smallModel).toBe("sm");
  });

  it("status session_title updates the tab title for an open/inactive session", () => {
    // The live title broadcast must reach the tab strip for a tab that is not
    // the active one: routing is per open tab, not per active tab.
    const { router, projectActions } = makeRouter(["background"]);
    routeBusEnvelope(
      env("status", {
        session_id: "background",
        data: { session_id: "background", session_title: "Background title" },
      }),
      router,
    );
    expect(projectActions).toEqual([
      { type: "UPDATE_TAB_TITLE", id: "background", title: "Background title" },
    ]);
  });

  it("messages snapshot replaces the transcript and clears live parts", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("messages", { data: [{ role: "assistant", content: "done" }] }), router);
    const slice = getState().sessions["s1"];
    expect(slice.messages).toEqual([{ role: "assistant", content: "done" }]);
    expect(slice.initialized).toBe(true);
    expect(slice.live).toEqual([]);
  });

  it("paginated prefix is preserved when a live snapshot extends loaded history", () => {
    const { router, getState } = makeRouter(["s1"]);
    // Seed a session with hasMore via MERGE_SNAPSHOT on a paginated page.
    router.dispatch({
      type: "MERGE_SNAPSHOT",
      sessionId: "s1",
      messages: [{ role: "user", content: "old1" }],
      total: 5,
    });
    // Live snapshot extends the loaded prefix by one.
    routeBusEnvelope(
      env("messages", {
        data: [
          { role: "user", content: "old1" },
          { role: "assistant", content: "new1" },
        ],
      }),
      router,
    );
    const slice = getState().sessions["s1"];
    expect(slice.messages).toHaveLength(2);
    expect(slice.messages[0].content).toBe("old1");
    expect(slice.messages[1].content).toBe("new1");
  });
});

describe("closeSessionBackend", () => {
  beforeEach(() => {
    mockCloseSession.mockReset();
    mockCloseSession.mockResolvedValue({ cancelled: true });
  });

  it("calls the backend close endpoint for a real session id", () => {
    closeSessionBackend("sess-123");
    expect(mockCloseSession).toHaveBeenCalledWith("sess-123", undefined);
  });

  it("skips new-* draft tabs that have no server session yet", () => {
    closeSessionBackend("new-9");
    expect(mockCloseSession).not.toHaveBeenCalled();
  });

  it("skips empty ids and swallows backend failures (fire-and-forget)", () => {
    mockCloseSession.mockRejectedValue(new Error("boom"));
    closeSessionBackend("sess-123");
    expect(mockCloseSession).toHaveBeenCalledWith("sess-123", undefined);
  });
});

describe("reconcileOpenSessions", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
    clearCompaction("s1");
  });

  it("refetches state + transcript for every real open session, skipping new-* tabs", async () => {
    mockGetSessionState.mockResolvedValue({ bootstrap_stage: "ready", turn_active: false, last_seq: 10 });
    mockGetSession.mockResolvedValue({ messages: [{ role: "assistant", content: "rec" }], total: 1 });
    const { router, actions } = makeRouter(["s1"]);
    hydrate(router, "s1");
    await reconcileOpenSessions(new Set(["s1", "new-9"]), router);

    expect(mockGetSessionState).toHaveBeenCalledTimes(1);
    expect(mockGetSessionState).toHaveBeenCalledWith("s1", undefined);
    expect(mockGetSession).toHaveBeenCalledWith("s1", { limit: RECONCILE_PAGE_SIZE }, undefined);
    expect(actions.some((a) => a.type === "SET_TURN_STATE" && a.sessionId === "s1" && !a.turnActive)).toBe(true);
    expect(actions.some((a) => a.type === "MERGE_SNAPSHOT" && a.sessionId === "s1")).toBe(true);
  });

  it("hydrates an active compaction for a client that opened mid-operation", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "ready",
      turn_active: false,
      last_seq: 12,
      compacting: true,
      compaction_started_at: "2026-09-25T15:00:00Z",
    });
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });
    const { router } = makeRouter(["s1"]);
    await reconcileOpenSessions(new Set(["s1"]), router);
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });
  });

  it("does not let a stale false state clear a start event received mid-fetch", async () => {
    let resolveState!: (value: unknown) => void;
    mockGetSessionState.mockReturnValue(new Promise((resolve) => { resolveState = resolve; }));
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });
    const { router } = makeRouter(["s1"]);
    const reconciling = reconcileOpenSessions(new Set(["s1"]), router);

    routeBusEnvelope(
      env("compaction_started", { data: { started_at: "2026-09-25T15:00:00Z" } }),
      router,
    );
    resolveState({ bootstrap_stage: "ready", turn_active: false, last_seq: 13, compacting: false });
    await reconciling;

    expect(getCompactionState("s1")).toMatchObject({ status: "active" });
  });

  it("routes reconcile through the session's host", async () => {
    mockGetSessionState.mockResolvedValue({ bootstrap_stage: "ready", turn_active: false, last_seq: 11 });
    mockGetSession.mockResolvedValue({ messages: [{ role: "assistant", content: "rec" }], total: 1 });
    const { router } = makeRouter(["s1"], undefined, (id) => (id === "s1" ? "devbox" : undefined));
    hydrate(router, "s1");
    await reconcileOpenSessions(new Set(["s1"]), router);
    expect(mockGetSessionState).toHaveBeenCalledWith("s1", "devbox");
    expect(mockGetSession).toHaveBeenCalledWith("s1", { limit: RECONCILE_PAGE_SIZE }, "devbox");
  });

  it("applies the fetched title to every open tab, active or background", async () => {
    // A never-visited tab never mounts ChatPanel, so reconcile's detail fetch
    // is the only place its authoritative title can be applied.
    // The opened tab relabels from its transcript fetch; the never-opened
    // one from the state poll's persisted title (lazy tab hydration).
    mockGetSessionState.mockImplementation((id: string) =>
      Promise.resolve({
        bootstrap_stage: "ready",
        turn_active: false,
        last_seq: 1,
        title: id === "background" ? "Background session" : "Stale state title",
      }),
    );
    mockGetSession.mockResolvedValue({ title: "Active session", messages: [], total: 0 });
    const { router, projectActions } = makeRouter(["s1", "background"]);
    hydrate(router, "s1");
    await reconcileOpenSessions(new Set(["s1", "background"]), router);

    expect(mockGetSession).toHaveBeenCalledTimes(1);
    expect(mockGetSession).toHaveBeenCalledWith("s1", { limit: RECONCILE_PAGE_SIZE }, undefined);

    expect(projectActions).toHaveLength(2);
    expect(projectActions).toEqual(
      expect.arrayContaining([
        { type: "UPDATE_TAB_TITLE", id: "s1", title: "Active session" },
        { type: "UPDATE_TAB_TITLE", id: "background", title: "Background session" },
      ]),
    );
  });

  it("skips placeholder titles (the session id / \"New session\") from the detail fetch", async () => {
    mockGetSessionState.mockResolvedValue({ bootstrap_stage: "ready", turn_active: false, last_seq: 1 });
    mockGetSession
      .mockResolvedValueOnce({ title: "s1", messages: [], total: 0 })
      .mockResolvedValueOnce({ title: "New session", messages: [], total: 0 });
    const { router, projectActions } = makeRouter(["s1", "s2"]);
    await reconcileOpenSessions(new Set(["s1", "s2"]), router);
    expect(projectActions).toEqual([]);
  });

  it("hydrates the permission dialog from live pending_asks when the transcript has no sentinel", async () => {
    // A paused ask whose sentinel never reached disk: the fetched transcript
    // cannot derive it, so state.pending_asks is the only recovery source.
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 3,
      pending_asks: {
        permissions: [{ request_id: "call-1", tool: "bash", command: "rm -rf build" }],
      },
    });
    mockGetSession.mockResolvedValue({
      messages: [{ role: "assistant", content: "working" }],
      total: 1,
    });
    const { router, getState } = makeRouter(["s1"]);
    await reconcileOpenSessions(new Set(["s1"]), router);

    const slice = getState().sessions["s1"];
    expect(slice.pendingPermission?.request_id).toBe("call-1");
    // The turn is paused, not finished: it must still read as running.
    expect(slice.turnActive).toBe(true);
  });

  it("hydrates a never-opened tab from state only: turn state, live asks and title, no transcript fetch", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "ready",
      turn_active: true,
      last_seq: 4,
      title: "From state",
      live_frames: [{ event: "text", seq: 4, data: { delta: "buffered" } }],
    });
    const { router, actions, projectActions, getState } = makeRouter(["s1"]);
    await reconcileOpenSessions(new Set(["s1"]), router);

    expect(mockGetSessionState).toHaveBeenCalledWith("s1", undefined);
    expect(mockGetSession).not.toHaveBeenCalled();
    expect(actions.some((a) => a.type === "SET_TURN_STATE" && a.sessionId === "s1" && a.turnActive)).toBe(true);
    expect(actions.some((a) => a.type === "MERGE_SNAPSHOT")).toBe(false);
    expect(projectActions).toEqual([{ type: "UPDATE_TAB_TITLE", id: "s1", title: "From state" }]);
    // Buffered frames wait for the first activation (there is no transcript
    // to attach them to yet) — see hydrateSessionOnActivation.
    expect(getState().sessions["s1"]?.live ?? []).toEqual([]);
  });

  it("continues when one session's reconcile fails", async () => {
    mockGetSessionState.mockRejectedValueOnce(new Error("404")).mockResolvedValueOnce({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
    });
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { router, actions } = makeRouter(["bad", "good"]);
    hydrate(router, "bad", "good");
    await reconcileOpenSessions(new Set(["bad", "good"]), router);
    expect(actions.filter((a) => a.type === "MERGE_SNAPSHOT").length).toBe(1);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining("bad"), expect.any(Error));
  });

  it("replays buffered live_frames through routeBusEnvelope, deduped against frames already applied live", async () => {
    __resetLastAppliedSeqForTests();
    vi.useFakeTimers();
    const { router, getState } = makeRouter(["s1"]);
    hydrate(router, "s1");
    // A live envelope already landed for seq 1 during the reconnect race
    // (chatStore.tsx's MERGE_SNAPSHOT comment documents this ordering).
    routeBusEnvelope(env("text", { session_id: "s1", seq: 1, data: { delta: "hel" } }), router);
    vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);

    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: true,
      last_seq: 2,
      live_frames: [
        { event: "text", seq: 1, data: { delta: "hel" } }, // already applied — must not duplicate
        { event: "text", seq: 2, data: { delta: "lo" } },
      ],
    });
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });

    await reconcileOpenSessions(new Set(["s1"]), router);
    vi.advanceTimersByTime(LIVE_DELTA_FLUSH_MS);
    vi.useRealTimers();

    // Deduped: seq 1 skipped, so this is one merged bubble ("hel" + "lo"),
    // not "hel" replayed again ahead of "lo".
    expect(getState().sessions["s1"].live).toEqual([{ kind: "text", text: "hello" }]);
  });

  it("replays a buffered tool_start frame with no prior live activity", async () => {
    __resetLastAppliedSeqForTests();
    const { router, getState } = makeRouter(["s1"]);
    hydrate(router, "s1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: true,
      last_seq: 1,
      live_frames: [{ event: "tool_start", seq: 1, data: { tool: "bash", call_id: "c1" } }],
    });
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });

    await reconcileOpenSessions(new Set(["s1"]), router);

    const live = getState().sessions["s1"].live;
    expect(live).toEqual([{ kind: "tool", tool: "bash", callId: "c1", command: undefined, startedAt: expect.any(Number) }]);
  });
});

describe("tool output streaming events", () => {
  it("routes tool_output to the call that produced it, not the newest bubble", () => {
    const { router, getState } = makeRouter();
    // Two calls in flight. The positional fallback attaches to the LAST pending
    // tool, so output for the first one is the case that catches a lost call_id.
    routeBusEnvelope(
      env("tool_start", { data: { tool: "bash", call_id: "c1", command: "ls" } }),
      router,
    );
    routeBusEnvelope(
      env("tool_start", { data: { tool: "read", call_id: "c2" } }),
      router,
    );
    routeBusEnvelope(
      env("tool_output", { data: { call_id: "c1", chunk: "partial…" } }),
      router,
    );

    const live = getState().sessions["s1"].live;
    expect(live[0]).toMatchObject({ callId: "c1", stream: "partial…" });
    expect(live[1]).toMatchObject({ callId: "c2" });
    expect((live[1] as { stream?: string }).stream).toBeUndefined();
  });

  it("carries call_id from tool_start and tool_result through to the store", () => {
    const { router, getState } = makeRouter();
    routeBusEnvelope(
      env("tool_start", { data: { tool: "bash", call_id: "c1" } }),
      router,
    );
    routeBusEnvelope(
      env("tool_start", { data: { tool: "read", call_id: "c2" } }),
      router,
    );
    // Result for the OLDER call — the fallback would misfile this on c2.
    routeBusEnvelope(
      env("tool_result", { data: { call_id: "c1", output: "done" } }),
      router,
    );

    const live = getState().sessions["s1"].live;
    expect(live[0]).toMatchObject({ callId: "c1", output: "done" });
    expect((live[1] as { output?: string }).output).toBeUndefined();
  });
});

describe("browse_nav routing (Part 07/08 contract)", () => {
  it("routes browse_nav into the browser store", () => {
    browserStore.setState(() => ({
      byKey: {
        "tab:x": {
          url: "", status: 0, loading: true, mode: null, error: null,
          history: [], historyIndex: -1, navSeq: 0, panelOpen: true, collapsed: false, reader: false,
          consoleEvents: [], networkEvents: [], responseBodies: {}, pageTitle: null, scrollY: 0, scrollByUrl: {},
          perfMetrics: {}, perfRecording: true, zoom: 1, deviceId: null, landscape: false, networkId: null,
        },
      },
    }));
    const { router } = makeRouter(["s1"]);
    // browse_nav is global-scoped: empty session_id/project must still route.
    routeBusEnvelope(
      env("browse_nav", {
        project: "",
        session_id: "",
        data: { state_key: "tab:x", url: "https://done.com/", status: 200, mode: "chrome" },
      }),
      router,
    );
    expect(browserStore.state.byKey["tab:x"].url).toBe("https://done.com/");
    expect(browserStore.state.byKey["tab:x"].status).toBe(200);
    expect(browserStore.state.byKey["tab:x"].loading).toBe(false);
    browserStore.setState(() => ({ byKey: {} }));
  });
});

describe("browse_title routing", () => {
  it("routes browse_title into the browser store with URL guard", () => {
    browserStore.setState(() => ({
      byKey: {
        "tab:x": {
          url: "https://done.com/", status: 200, loading: false, mode: "chrome", error: null,
          history: ["https://done.com/"], historyIndex: 0, navSeq: 0, panelOpen: true, collapsed: false, reader: false,
          consoleEvents: [], networkEvents: [], responseBodies: {}, pageTitle: null, scrollY: 0, scrollByUrl: {},
          perfMetrics: {}, perfRecording: true, zoom: 1, deviceId: null, landscape: false, networkId: null,
        },
      },
    }));
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(
      env("browse_title", {
        project: "",
        session_id: "",
        data: { state_key: "tab:x", title: "Done Site", url: "https://done.com/" },
      }),
      router,
    );
    expect(browserStore.state.byKey["tab:x"].pageTitle).toBe("Done Site");
    // Stale URL must not overwrite.
    routeBusEnvelope(
      env("browse_title", {
        project: "",
        session_id: "",
        data: { state_key: "tab:x", title: "Stale", url: "https://old.com/" },
      }),
      router,
    );
    expect(browserStore.state.byKey["tab:x"].pageTitle).toBe("Done Site");
    // Empty title is an explicit clear, not a no-op.
    routeBusEnvelope(
      env("browse_title", {
        project: "",
        session_id: "",
        data: { state_key: "tab:x", title: "", url: "https://done.com/" },
      }),
      router,
    );
    expect(browserStore.state.byKey["tab:x"].pageTitle).toBeNull();
    browserStore.setState(() => ({ byKey: {} }));
  });

  it("applies a URL-less browse_title (the Chrome-mode title poll)", () => {
    browserStore.setState(() => ({
      byKey: {
        "tab:x": {
          url: "https://done.com/", status: 200, loading: false, mode: "chrome", error: null,
          history: ["https://done.com/"], historyIndex: 0, navSeq: 0, panelOpen: true, collapsed: false, reader: false,
          consoleEvents: [], networkEvents: [], responseBodies: {}, pageTitle: null, scrollY: 0, scrollByUrl: {},
          perfMetrics: {}, perfRecording: true, zoom: 1, deviceId: null, landscape: false, networkId: null,
        },
      },
    }));
    const { router } = makeRouter(["s1"]);
    // The per-target title poll reads the surface's own live document, so it
    // sends no URL: the event must apply without the stale-event guard (a
    // typed URL or a fragment would otherwise drop a real title).
    routeBusEnvelope(
      env("browse_title", {
        project: "",
        session_id: "",
        data: { state_key: "tab:x", title: "Polled Title" },
      }),
      router,
    );
    expect(browserStore.state.byKey["tab:x"].pageTitle).toBe("Polled Title");
    browserStore.setState(() => ({ byKey: {} }));
  });
});

describe("browse_newtab routing", () => {
  it("seeds browser state and bridges the tab id without requiring a DOM", () => {
    browserStore.setState(() => ({ byKey: {} }));
    const onNewTab = vi.fn();
    const { router } = makeRouter(["s1"], onNewTab);

    routeBusEnvelope(
      env("browse_newtab", {
        project: "",
        session_id: "",
        data: { state_key: "tab:new-tab", url: "https://example.com/" },
      }),
      router,
    );

    expect(browserStore.state.byKey["tab:new-tab"]).toMatchObject({
      url: "https://example.com/",
      panelOpen: true,
    });
    expect(onNewTab).toHaveBeenCalledWith("new-tab", undefined);
    browserStore.setState(() => ({ byKey: {} }));
  });

  it("routes the strip entry by data.project when the backend knows the owner", () => {
    browserStore.setState(() => ({ byKey: {} }));
    const onNewTab = vi.fn();
    const { router } = makeRouter(["s1"], onNewTab);

    routeBusEnvelope(
      env("browse_newtab", {
        project: "",
        session_id: "",
        data: { state_key: "tab:owned-tab", url: "https://example.com/", project: "/proj-a" },
      }),
      router,
    );

    expect(onNewTab).toHaveBeenCalledWith("owned-tab", "/proj-a");
    browserStore.setState(() => ({ byKey: {} }));
  });

  it("falls back to the envelope project when the payload carries none", () => {
    browserStore.setState(() => ({ byKey: {} }));
    const onNewTab = vi.fn();
    const { router } = makeRouter(["s1"], onNewTab);

    routeBusEnvelope(
      env("browse_newtab", {
        project: "/proj-b",
        session_id: "",
        data: { state_key: "tab:env-tab", url: "https://example.com/" },
      }),
      router,
    );

    expect(onNewTab).toHaveBeenCalledWith("env-tab", "/proj-b");
    browserStore.setState(() => ({ byKey: {} }));
  });

  it("logs and ignores a missing or malformed state_key", () => {
    browserStore.setState(() => ({ byKey: {} }));
    const onNewTab = vi.fn();
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    const { router } = makeRouter(["s1"], onNewTab);

    routeBusEnvelope(
      env("browse_newtab", {
        project: "",
        session_id: "",
        data: { state_key: "side:chat:s1", url: "https://example.com/" },
      }),
      router,
    );

    expect(error).toHaveBeenCalledWith(
      "browse_newtab event missing/malformed state_key:",
      expect.objectContaining({ state_key: "side:chat:s1" }),
    );
    expect(browserStore.state.byKey).toEqual({});
    expect(onNewTab).not.toHaveBeenCalled();
    error.mockRestore();
  });
});

describe("pending-ask recovery from the live error frame", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
  });

  // The web client always sends async:true, so a send refused because the
  // session is paused on a permission ask resolves 202; runTurn's refusal
  // arrives later as turn_error. Without this hydration the user sees only the
  // error text and no dialog on a session whose ask event was missed.
  const PENDING_MSG =
    "a permission decision is pending for this session; resolve it before sending a new message";

  it("hydrates the permission dialog when turn_error reports a pending ask", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      pending_asks: {
        permissions: [{ request_id: "call-1", tool: "bash", command: "rm -rf build" }],
      },
    });
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: PENDING_MSG } }), router);

    await vi.waitFor(() => {
      expect(getState().sessions["s1"].pendingPermission?.request_id).toBe("call-1");
    });
    expect(mockGetSessionState).toHaveBeenCalledWith("s1", undefined);
  });

  it("hydrates from the legacy error frame too", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      pending_asks: { questions: [{ request_id: "q-1", questions: [] }] },
    });
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("error", { data: { error: PENDING_MSG } }), router);

    await vi.waitFor(() => {
      expect(getState().sessions["s1"].pendingQuestion?.request_id).toBe("q-1");
    });
  });

  it("does not fetch session state for an unrelated turn_error", async () => {
    const { router } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "agent error: upstream" } }), router);
    await new Promise((r) => setTimeout(r, 0));
    expect(mockGetSessionState).not.toHaveBeenCalled();
  });
});

describe("revalidateSession", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
    resetSessionRevisions();
    clearCompaction("s1");
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => {
    vi.restoreAllMocks();
    resetSessionRevisions();
  });

  it("only polls state (no dispatch, no fetch) when the stored revision is unchanged", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      revision: "rev-1",
    });
    const { router, actions } = makeRouter(["s1"]);
    await revalidateSession("s1", router);

    expect(mockGetSessionState).toHaveBeenCalledWith("s1", undefined);
    expect(mockGetSession).not.toHaveBeenCalled();
    expect(actions).toEqual([]);
  });

  it("refetches and merges the transcript when the stored revision moved", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 2,
      revision: "rev-2",
    });
    mockGetSession.mockResolvedValue({
      messages: [{ role: "assistant", content: "compact summary" }],
      total: 1,
    });
    const { router, actions } = makeRouter(["s1"]);
    hydrate(router, "s1");
    await revalidateSession("s1", router);

    expect(mockGetSession).toHaveBeenCalledWith("s1", { limit: RECONCILE_PAGE_SIZE }, undefined);
    const merge = actions.find(
      (a): a is Extract<ChatAction, { type: "MERGE_SNAPSHOT" }> => a.type === "MERGE_SNAPSHOT",
    );
    expect(merge).toBeTruthy();
    expect(merge?.total).toBe(1);
    expect(merge?.messages[0].content).toBe("compact summary");
  });

  it("does nothing beyond the state poll when there is no recorded baseline", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      revision: "rev-1",
    });
    const { router } = makeRouter(["s1"]);
    await revalidateSession("s1", router);
    expect(mockGetSession).not.toHaveBeenCalled();
  });

  it("clears an active indicator when the authoritative state reports idle", async () => {
    setCompactionState("s1", { status: "active", startedAt: Date.now() });
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      compacting: false,
    });
    const { router } = makeRouter(["s1"]);
    await revalidateSession("s1", router);
    expect(getCompactionState("s1")).toBeUndefined();
  });

  it("preserves an active indicator when an older server omits compaction fields", async () => {
    setCompactionState("s1", { status: "active", startedAt: Date.now() });
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
    });
    const { router } = makeRouter(["s1"]);
    await revalidateSession("s1", router);
    expect(getCompactionState("s1")).toMatchObject({ status: "active" });
  });

  it("does not clear the initiating tab's optimistic state from a pre-begin poll", async () => {
    try {
      markLocalCompactionStart("s1");
      mockGetSessionState.mockResolvedValue({
        bootstrap_stage: "",
        turn_active: false,
        last_seq: 1,
        compacting: false,
      });
      const { router } = makeRouter(["s1"]);
      await revalidateSession("s1", router);
      expect(getCompactionState("s1")).toMatchObject({ status: "active" });

      markLocalCompactionEnd("s1");
      await revalidateSession("s1", router);
      expect(getCompactionState("s1")).toBeUndefined();
    } finally {
      markLocalCompactionEnd("s1");
      clearCompaction("s1");
    }
  });

  it("applies the authoritative title when the revision moved (cross-process title write)", async () => {
    // A title generated by another ocode process sharing the project never
    // reaches this client's event bus; the revision-moved refetch carries it.
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 2,
      revision: "rev-2",
    });
    mockGetSession.mockResolvedValue({
      title: "Renamed in another process",
      messages: [],
      total: 0,
    });
    const { router, projectActions } = makeRouter(["s1"]);
    hydrate(router, "s1");
    await revalidateSession("s1", router);

    expect(projectActions).toEqual([
      { type: "UPDATE_TAB_TITLE", id: "s1", title: "Renamed in another process" },
    ]);
  });

  it("skips entirely while this client's own turn is running (the live bus owns it)", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    const { router } = makeRouter(["s1"]);
    router.dispatch({ type: "SET_TURN_STATE", sessionId: "s1", turnActive: true });
    await revalidateSession("s1", router);

    expect(mockGetSessionState).not.toHaveBeenCalled();
    expect(mockGetSession).not.toHaveBeenCalled();
  });

  it("routes both fetches through the session's host", async () => {
    noteSessionRevision("s1", "devbox", "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      revision: "rev-2",
    });
    mockGetSession.mockResolvedValue({ messages: [], total: 0 });
    const { router } = makeRouter(["s1"], undefined, () => "devbox");
    hydrate(router, "s1");
    await revalidateSession("s1", router);

    expect(mockGetSessionState).toHaveBeenCalledWith("s1", "devbox");
    expect(mockGetSession).toHaveBeenCalledWith("s1", { limit: RECONCILE_PAGE_SIZE }, "devbox");
  });

  it("arms the spinner when another process reports the turn active", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: true,
      last_seq: 1,
      revision: "rev-1",
    });
    const { router, getState } = makeRouter(["s1"]);
    await revalidateSession("s1", router);

    expect(getState().sessions["s1"]?.turnActive).toBe(true);
    expect(mockGetSession).not.toHaveBeenCalled();
  });

  it("hydrates a live pending ask without a transcript refetch", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      revision: "rev-1",
      pending_asks: {
        permissions: [{ request_id: "call-1", tool: "bash", command: "rm -rf build" }],
      },
    });
    const { router, getState } = makeRouter(["s1"]);
    await revalidateSession("s1", router);

    expect(getState().sessions["s1"]?.pendingPermission?.request_id).toBe("call-1");
    expect(mockGetSession).not.toHaveBeenCalled();
  });
});

// The server-derived interrupted-turn flag (GET /state `interrupted`). It is a
// separate slice field from wasInterrupted on purpose: wasInterrupted is the
// live user-Stop signal that BLOCKS sending, so reusing it would disable the
// Continue action the notice offers.
describe("interrupted-turn flag", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
    resetSessionRevisions();
  });
  afterEach(() => {
    vi.restoreAllMocks();
    resetSessionRevisions();
  });

  it("maps state.interrupted onto that session's slice only, and back to false", () => {
    const { router, getState } = makeRouter(["s1", "s2"]);

    applyReconcileState(router.dispatch, "s1", {
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      interrupted: true,
    });
    expect(getState().sessions["s1"].interrupted).toBe(true);
    expect(getState().sessions["s2"]?.interrupted ?? false).toBe(false);

    // A later payload WITHOUT the flag (server cleared it) resets the slice.
    applyReconcileState(router.dispatch, "s1", {
      bootstrap_stage: "",
      turn_active: true,
      last_seq: 2,
    });
    expect(getState().sessions["s1"].interrupted).toBe(false);
  });

  it("lands the flag from reconcileOpenSessions and threads the remote host", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 3,
      interrupted: true,
    });
    mockGetSession.mockResolvedValue({ messages: [{ role: "assistant", content: "working" }], total: 1 });
    const { router, getState } = makeRouter(["s1"], undefined, (id) => (id === "s1" ? "devbox" : undefined));

    await reconcileOpenSessions(new Set(["s1"]), router);

    expect(mockGetSessionState).toHaveBeenCalledWith("s1", "devbox");
    expect(getState().sessions["s1"].interrupted).toBe(true);
  });

  it("applies the flag from the revalidation poll when the revision moved", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 4,
      revision: "rev-2",
      interrupted: true,
    });
    mockGetSession.mockResolvedValue({ messages: [{ role: "assistant", content: "x" }], total: 1 });
    const { router, getState } = makeRouter(["s1"]);

    await revalidateSession("s1", router);

    expect(getState().sessions["s1"].interrupted).toBe(true);
  });
});

describe("retryable turn errors (composer Retry)", () => {
  beforeEach(() => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => vi.restoreAllMocks());

  // The composer's Retry must be offered for an LLM-loop failure — a turn_error
  // bus frame — but NOT for a submit/validation failure, which sets `error`
  // directly in useChat and has no dispatched turn to re-run.
  it("marks an LLM turn_error as retryable and clears it when a new turn starts", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "boom" } }), router);
    expect(getState().sessions["s1"].error).toBe("boom");
    expect(getState().sessions["s1"].turnError).toBe(true);

    routeBusEnvelope(env("turn_started"), router);
    expect(getState().sessions["s1"].turnError).toBe(false);
  });

  it("marks a headless SSE error frame as retryable", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("error", { data: { error: "connection reset by peer" } }), router);
    expect(getState().sessions["s1"].turnError).toBe(true);
  });

  it("keeps the turn-error flag when a non-null error is set (submit failure)", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("turn_error", { data: { error: "boom" } }), router);
    // A submit failure replaces the message but must not fabricate a retry.
    router.dispatch({ type: "SET_ERROR", sessionId: "s1", error: "network down" });
    expect(getState().sessions["s1"].turnError).toBe(true);
    expect(getState().sessions["s1"].error).toBe("network down");
  });
});

describe("hydrateSessionOnActivation", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
    clearCompaction("s1");
  });

  it("replays buffered live_frames and live asks for a never-opened tab", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "ready",
      turn_active: true,
      last_seq: 4,
      live_frames: [
        { event: "text", seq: 3, data: { delta: "hel" } },
        { event: "text", seq: 4, data: { delta: "lo" } },
      ],
    });
    const { router, actions, getState } = makeRouter(["s1"]);
    await hydrateSessionOnActivation("s1", router);
    // LIVE_DELTA is buffered (LIVE_DELTA_FLUSH_MS); flush it.
    await new Promise((r) => setTimeout(r, 120));

    expect(mockGetSession).not.toHaveBeenCalled();
    expect(actions.some((a) => a.type === "SET_TURN_STATE" && a.turnActive)).toBe(true);
    expect(getState().sessions["s1"].live).toEqual([{ kind: "text", text: "hello" }]);
  });

  it("only syncs turn state for a tab that already holds a transcript", async () => {
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "ready",
      turn_active: false,
      last_seq: 4,
      live_frames: [{ event: "text", seq: 4, data: { delta: "stale" } }],
    });
    const { router, actions, getState } = makeRouter(["s1"]);
    hydrate(router, "s1");
    actions.length = 0;
    await hydrateSessionOnActivation("s1", router);
    await new Promise((r) => setTimeout(r, 120));

    expect(actions.some((a) => a.type === "SET_TURN_STATE" && !a.turnActive)).toBe(true);
    expect(getState().sessions["s1"].live).toEqual([]);
  });
});

describe("revalidateSession (never-opened tab)", () => {
  beforeEach(() => {
    mockGetSessionState.mockReset();
    mockGetSession.mockReset();
    resetSessionRevisions();
    clearCompaction("s1");
  });

  it("relabels and notes the moved revision without fetching a transcript", async () => {
    noteSessionRevision("s1", undefined, "rev-1");
    mockGetSessionState.mockResolvedValue({
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 2,
      revision: "rev-2",
      title: "Renamed elsewhere",
    });
    const { router, actions, projectActions } = makeRouter(["s1"]);
    await revalidateSession("s1", router);

    expect(mockGetSession).not.toHaveBeenCalled();
    expect(actions.some((a) => a.type === "MERGE_SNAPSHOT")).toBe(false);
    expect(projectActions).toEqual([{ type: "UPDATE_TAB_TITLE", id: "s1", title: "Renamed elsewhere" }]);

    // The revision is now noted: the next idle poll is a no-op.
    projectActions.length = 0;
    actions.length = 0;
    await revalidateSession("s1", router);
    expect(actions).toEqual([]);
    expect(projectActions).toEqual([]);
  });
});
