import { beforeEach, describe, expect, it, vi } from "vitest";
import { applyReconcileState, routeBusEnvelope, type SessionEventRouter } from "./sessionEvents";
import type { BusEnvelope } from "./eventBus";
import type { ChatAction, ChatState } from "../stores/chatStore";
import { chatReducer, getSessionSlice, initialState } from "../stores/chatStore";

vi.mock("../api/client", () => ({
  api: {
    getSessionState: vi.fn(),
    getSession: vi.fn(),
    closeSession: vi.fn(),
    resumePeerSession: vi.fn(),
  },
  apiPath: (p: string) => p,
}));

function env(event: string, over: Partial<BusEnvelope> = {}): BusEnvelope {
  return { event, project: "/proj", session_id: "s1", seq: 1, data: {}, ...over };
}

function makeRouter(openIds: string[] = ["s1"]) {
  const actions: ChatAction[] = [];
  let state: ChatState = initialState;
  const router: SessionEventRouter = {
    openSessionIds: new Set(openIds),
    dispatch: (a) => {
      actions.push(a);
      state = chatReducer(state, a);
    },
    projectDispatch: () => {},
    getState: () => state,
  };
  return { router, actions, getState: () => state };
}

describe("peer_pause bus event", () => {
  beforeEach(() => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });

  it("stores who paused the session and clears on resume", () => {
    const { router, getState } = makeRouter(["s1"]);
    routeBusEnvelope(env("peer_pause", { data: { paused: true, by: "cc" } }), router);
    expect(getSessionSlice(getState(), "s1").peerPausedBy).toBe("cc");

    routeBusEnvelope(env("peer_pause", { data: { paused: false } }), router);
    expect(getSessionSlice(getState(), "s1").peerPausedBy).toBe("");
  });

  it("does not route the event to a session this client does not track", () => {
    const { router, getState } = makeRouter(["other"]);
    routeBusEnvelope(env("peer_pause", { data: { paused: true, by: "cc" } }), router);
    expect(getSessionSlice(getState(), "s1").peerPausedBy).toBe("");
  });
});

describe("applyReconcileState peer pause", () => {
  it("restores the pause from /state so a reload shows it", () => {
    const { router, getState } = makeRouter(["s1"]);
    applyReconcileState(router.dispatch, "s1", {
      bootstrap_stage: "",
      turn_active: false,
      last_seq: 1,
      peer_paused_by: "cc",
    });
    expect(getSessionSlice(getState(), "s1").peerPausedBy).toBe("cc");

    applyReconcileState(router.dispatch, "s1", { bootstrap_stage: "", turn_active: false, last_seq: 2 });
    expect(getSessionSlice(getState(), "s1").peerPausedBy).toBe("");
  });
});
