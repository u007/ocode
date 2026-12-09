import { pulseEventSink } from "../stores/pulseStore";
import { api } from "../api/client";
import { getSessionSlice, extractPendingFromMessages, serverListsQuestion, type ChatAction, type ChatState, type SessionSlice } from "../stores/chatStore";
import type { ProjectAction } from "../stores/projectStore";
import type { McpAppRef, Message, SSEPermissionEvent, TUIStatus, AgentActivityEvent, TodoUpdatedEvent } from "../api/types";
import type { BusEnvelope } from "./eventBus";
import { rekeyDraft } from "./tabDrafts";
import { rekeyQueue, removeDispatchedQueuedByText, dispatchQueueChanged } from "./tabQueue";
import { rekeyInputHistory } from "./tabInputHistory";
import { rekeySidePaneState } from "./sidePaneState";
import { clearPendingRewind, rekeyPendingRewind } from "./pendingRewindStore";
import { browserActions, type NavEvent, type TitleEvent, type NewTabEvent, type StateKey } from "./browserStore";
import { sessionRevisionMoved, clearSessionRevision, noteSessionRevision } from "./sessionRevision";
import { truncateTitle, MAX_TITLE_TOOLTIP_CHARS } from "./title";
import {
  clearCompaction,
  getCompactionEventVersion,
  getCompactionGeneration,
  compactionGenerationFinished,
  isLocalCompactionPending,
  noteCompactionFinishedGeneration,
  noteCompactionGeneration,
  setCompactionState,
} from "./compactionState";
import { clearSessionActivity, setSkillActivity } from "./commandActivity";
import { closeBtw, rekeyBtw } from "./btwStore";
import { rekeySessionPlan, forgetSessionPlan, setSessionPlan } from "./sessionPlan";
import { forgetPlanSeed } from "../hooks/useSessionPlanLive";
import { skillNameFromArgs } from "../components/Chat/toolHint";

/**
 * sessionEvents — pure routing of bus envelopes into chatStore/projectStore.
 *
 * Extracted from SessionTabSync so the routing logic (rekey, status patching,
 * per-session message/turn dispatch, unknown-session warnings, reconcile) is
 * unit-testable without mounting React. SessionTabSync is now a thin adapter
 * that feeds live envelopes from the event bus into `routeBusEnvelope`, and
 * fires `reconcileOpenSessions` on reconnect.
 *
 * Session-scoped events route into chatStore only for sessions this client
 * tracks: one with an open tab (any project), or one that already has a
 * slice (kept so late turn-tail events still land after a mid-turn close).
 * Unconditionally creating slices streamed every headless/cron/other-window
 * transcript into memory forever — unbounded growth in long-lived desktop
 * sessions. A tab opened later fetches its own history (ChatPanel initial
 * load) and turn state (SessionTabSync activation sync). Only a missing
 * session id (can't be routed at all) is a loud `console.warn`.
 */

export interface SessionEventRouter {
  /** Live set of open tab ids (any project). Mutated by the session_started
   *  rekey so the first `user_message` echo isn't dropped at the gate. */
  openSessionIds: Set<string>;
  dispatch: (action: ChatAction) => void;
  projectDispatch: (action: ProjectAction) => void;
  /** Read the current chat state (the router itself never holds stale
   *  state — the caller feeds it through a ref). */
  getState: () => ChatState;
  /** Bridge a newly discovered browser tab into the UI's tab-strip store.
   *  The optional project is the owning project root when the event carries
   *  one (data.project, else the envelope project); absent/empty means the
   *  caller files it under the active project. Single-arg callbacks keep
   *  working — the second arg is purely additive. */
  onNewTab?: (id: string, project?: string) => void;
  /** Resolve the SSH/WSL host for a session (undefined for local). Session
   *  reconcile/hydrate fetches must route through /api/remote/{host} or a
   *  remote session's request hits the local server and 404s. Optional so
   *  existing routers/tests keep compiling. */
  hostFor?: (sessionId: string) => string | undefined;
}

// Coalesces high-frequency "thinking"/"text" deltas into fixed-interval
// flushes instead of dispatching (and re-rendering the live stream) once per
// SSE frame. Reasoning streams in particular can emit many small deltas per
// second; without this, each one forces a full React render + reflow of the
// growing live block. 90ms mirrors the TUI's own fix for the identical
// problem (see TODO.md "TUI streaming render: residual O(N) viewport cost" —
// coalescing its streaming render cadence to 90ms halved in-flight CPU with
// no perceptible animation loss).
export const LIVE_DELTA_FLUSH_MS = 90;
interface PendingDelta {
  sessionId: string;
  kind: "thinking" | "text";
  text: string;
  timer: ReturnType<typeof setTimeout>;
}
const pendingDeltas = new Map<string, PendingDelta>();

function bufferLiveDelta(
  sessionId: string,
  kind: "thinking" | "text",
  delta: string,
  dispatch: (action: ChatAction) => void,
): void {
  const key = `${sessionId}:${kind}`;
  const existing = pendingDeltas.get(key);
  if (existing) {
    existing.text += delta;
    return;
  }
  const buf: PendingDelta = {
    sessionId,
    kind,
    text: delta,
    timer: setTimeout(() => {
      pendingDeltas.delete(key);
      dispatch({ type: "LIVE_DELTA", sessionId, kind, delta: buf.text });
    }, LIVE_DELTA_FLUSH_MS),
  };
  pendingDeltas.set(key, buf);
}

/** Cancel any buffered thinking/text deltas for a session without flushing
 *  them. Call when a session's slice is torn down (tab closed) — an
 *  unflushed buffer's timer would otherwise fire after RESET and recreate a
 *  phantom slice for a session nothing else references anymore. */
export function cancelLiveDeltas(sessionId: string): void {
  for (const [key, buf] of pendingDeltas) {
    if (buf.sessionId !== sessionId) continue;
    clearTimeout(buf.timer);
    pendingDeltas.delete(key);
  }
}

/** Terminate the backend for a chat session the user closed (session tab X,
 *  Cmd+W, SessionDialog close, project removal closing its tabs). Fire-and-
 *  forget: tells the server to cancel any in-flight turn/sub-agents AND
 *  release the resident agent, so a closed session is not left running
 *  server-side (burning tokens / executing tools) with no UI attached. The
 *  server no-ops on idle sessions, so calling unconditionally for real
 *  session ids is safe. Draft tabs (`new-*`) have no server session yet and
 *  are skipped. The session transcript persists server-side and can be
 *  reopened; its agent rebuilds on the next turn. */
export function closeSessionBackend(sessionId: string, host?: string): void {
  if (!sessionId || sessionId.startsWith("new-")) return;
  // The tab is gone: drop its cross-process revision baseline so the map does
  // not retain every session ever viewed over a long-lived desktop session.
  clearSessionRevision(sessionId, host);
  // A closed tab's /btw panel must not linger: its server-side run is cancelled
  // by HandleCloseSession, and a retained store entry would render a dead panel
  // if the id were ever reused.
  closeBtw(sessionId, host);
  // The plan (and any seed still in flight) follows the same rule.
  forgetSessionPlan(sessionId);
  forgetPlanSeed(sessionId);
  // A closed tab's pending rewind must not linger: reopening the session should
  // start from the persisted transcript, not a stale draft/capability pair.
  clearPendingRewind(host, sessionId);
  api.closeSession(sessionId, host).catch((err) => {
    console.warn("close session backend failed", err);
  });
}

/** Flush any buffered thinking/text deltas for a session immediately. Must be
 *  called before any dispatch that replaces or clears `live` (the "messages"
 *  turn-boundary snapshot, turn_done, turn_error) — otherwise a buffered
 *  delta's delayed flush would land after `live` was already reset, briefly
 *  reintroducing a stray live block after the turn visually completed.
 *
 *  Also required before any dispatch that APPENDS a new part to `live`
 *  (LIVE_TOOL_START, and the active variants of LIVE_PERMISSION_CHECK /
 *  LIVE_ADVISOR_CHECKPOINT): the reducer only continues the last part when
 *  kinds match, so a still-buffered text tail flushed after a tool block was
 *  appended renders as a separate bubble *below* the tools — splitting the
 *  sentence mid-word ("…and d" [tools] "esktop."). */
function flushLiveDeltas(sessionId: string, dispatch: (action: ChatAction) => void): void {
  for (const [key, buf] of pendingDeltas) {
    if (buf.sessionId !== sessionId) continue;
    clearTimeout(buf.timer);
    pendingDeltas.delete(key);
    dispatch({ type: "LIVE_DELTA", sessionId, kind: buf.kind, delta: buf.text });
  }
}

/** Session-scoped events that must carry a session id to be routed. */
const SESSION_SCOPED_EVENTS = new Set([
  "user_message",
  "thinking",
  "text",
  "tool_start",
  "tool_output",
  "tool_result",
  // Live agent-loop activity (llm_running / active_tools / active_agents) from
  // the headless server, mirroring the TUI's own live activity feed so the
  // status bar tracks the agent loop. Routed to SET_AGENT_ACTIVITY, which
  // MERGES into tuiStatus — unlike `status`, which replaces the snapshot.
  "agent_activity",
  "turn_started",
  "turn_heartbeat",
  "turn_done",
  "turn_error",
  "messages",
  "compaction_started",
  "compaction_done",
  "question",
  "question_resolved",
  "permission",
  "permission_resolved",
  "permission_check",
  "advisor_checkpoint",
  "discovery",
  "md_indexing",
  "error",
  "session_bootstrap",
  // /reset-id: the session id changed; open tabs rebind (see the handler in
  // routeBusEnvelope, which returns before the generic session-scoped path).
  "session_rekeyed",
  // A session's todo plan after a todowrite. Carries a session id, so it must
  // be in this set to reach routeSessionScoped at all — without it the Pulse
  // dashboard's todo progress bars would only ever appear on a full refetch.
  // Mirrors sessionScopedEvents in internal/server/event_bus.go; the two lists
  // must stay in step.
  "todo_updated",
  // The follow-up options the agent proposed at the end of its reply. Session
  // scoped, so the row is bound to the session that produced it. Mirrors
  // sessionScopedEvents in internal/server/event_bus.go.
  "suggestions",
  // An external agent paused or resumed this session (peer control socket).
  // Mirrors sessionScopedEvents in internal/server/event_bus.go. Not replayed
  // mid-turn: the pause outlives a turn, and reconcile reads /state's
  // peer_paused_by.
  "peer_pause",
]);

/** Every event name `routeBusEnvelope` handles — the two process-global ones
 *  (`session_started`, `status`) plus every session-scoped event above. The
 *  bus dispatches per-event-type (see eventBus.ts), so a consumer must
 *  subscribe to each of these individually; there's no wildcard. */
export const ROUTABLE_EVENTS = ["session_started", "status", "browse_nav", "browse_title", "browse_newtab", ...SESSION_SCOPED_EVENTS];

/** Highest bus seq already applied per session, via a live envelope or a
 *  reconcile replay (see reconcileOpenSessions). Lets a mid-turn reload's
 *  live_frames replay skip anything the live EventSource already delivered
 *  during the reconnect race — see the MERGE_SNAPSHOT comment in
 *  chatStore.tsx for why that race exists. */
const lastAppliedSeq = new Map<string, number>();

function markSeqApplied(sessionId: string, seq: number): void {
  if (!sessionId || seq == null) return;
  const prev = lastAppliedSeq.get(sessionId) ?? 0;
  if (seq > prev) lastAppliedSeq.set(sessionId, seq);
}

/** Test-only: clear the seq-dedup watermark. lastAppliedSeq is module-level
 *  (real usage is one page load), so replay tests need to reset it between
 *  cases that reuse the same session id. */
export function __resetLastAppliedSeqForTests(): void {
  lastAppliedSeq.clear();
}

function compactionStartedAt(value: unknown): number {
  if (typeof value !== "string") return Date.now();
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : Date.now();
}

function compactionGeneration(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function applyCompactionStarted(sessionId: string, data: unknown): void {
  const payload = data && typeof data === "object" ? data as { started_at?: unknown; generation?: unknown } : {};
  const generation = compactionGeneration(payload.generation);
  // The server publishes outside the session lock. A start can therefore be
  // delivered after its group's done; do not resurrect a completed group.
  if (compactionGenerationFinished(sessionId, generation)) return;
  noteCompactionGeneration(sessionId, generation);
  setCompactionState(sessionId, { status: "active", startedAt: compactionStartedAt(payload.started_at) });
}

function applyCompactionDone(sessionId: string, data: unknown): void {
  const payload = data && typeof data === "object"
    ? data as { ok?: unknown; error?: unknown; generation?: unknown }
    : {};
  const generation = compactionGeneration(payload.generation);
  noteCompactionFinishedGeneration(sessionId, generation);
  // A done from an older group can be published after a newer group's started
  // event; clearing here would hide the still-running group.
  if (generation > 0 && generation < getCompactionGeneration(sessionId)) return;
  if (payload.ok === false) {
    setCompactionState(sessionId, {
      status: "error",
      error: typeof payload.error === "string" && payload.error.trim()
        ? payload.error
        : "compaction failed",
    });
    return;
  }
  clearCompaction(sessionId);
}

function applyServerCompactionState(
  sessionId: string,
  state: {
    compacting?: boolean;
    compaction_started_at?: string;
    compaction_generation?: number;
    compaction_error?: string;
  },
  versionAtStart?: number,
): void {
  // A response fetched before a lifecycle event is stale. This matters most for
  // compacting:false, which would otherwise clear an indicator that the event
  // stream has already activated.
  if (versionAtStart !== undefined && getCompactionEventVersion(sessionId) !== versionAtStart) return;
  // Older servers do not include these fields; absence means "unknown", not
  // "idle", so preserve the current client state for compatibility.
  if (typeof state.compacting !== "boolean") return;
  if (state.compacting) {
    const generation = compactionGeneration(state.compaction_generation);
    if (compactionGenerationFinished(sessionId, generation)) return;
    noteCompactionGeneration(sessionId, generation);
    setCompactionState(sessionId, {
      status: "active",
      startedAt: compactionStartedAt(state.compaction_started_at),
    });
    return;
  }
  // The initiating request has an optimistic state that predates the server's
  // state transition. Do not let a pre-begin false response erase it; the
  // request's own terminal path (or a later poll) settles it.
  if (!isLocalCompactionPending(sessionId)) clearCompaction(sessionId);
}

export function routeBusEnvelope(env: BusEnvelope, r: SessionEventRouter): void {
  const { event, session_id: envSessionId, data } = env;
  // The envelope's session_id is authoritative (the server tags at source);
  // fall back to a payload-embedded session_id for legacy-shaped payloads
  // (e.g. status snapshots carrying session_id inside data).
  const payloadSessionId =
    data && typeof data === "object" && "session_id" in data
      ? String((data as { session_id?: unknown }).session_id || "")
      : "";
  const eventSessionId = envSessionId || payloadSessionId || null;

  if (event === "session_started") {
    const started = data as { session_id?: string; request_id?: string };
    // A `new-*` tab's first message correlates via request_id. Rekey it to the
    // real session id — idempotent, so it's safe even if the direct
    // api.chat() response (App.tsx's handleSessionCreated) wins this race.
    if (
      started.request_id &&
      started.request_id.startsWith("new-") &&
      eventSessionId &&
      r.openSessionIds.has(started.request_id) &&
      !r.openSessionIds.has(eventSessionId)
    ) {
      r.dispatch({ type: "REKEY_SESSION", oldId: started.request_id, newId: eventSessionId });
      rekeyDraft(started.request_id, eventSessionId);
      rekeyQueue(started.request_id, eventSessionId);
      rekeyInputHistory(started.request_id, eventSessionId);
      rekeySidePaneState(started.request_id, eventSessionId);
      rekeyPendingRewind(
        r.hostFor?.(started.request_id),
        started.request_id,
        r.hostFor?.(eventSessionId),
        eventSessionId,
      );
      r.projectDispatch({
        type: "UPDATE_TAB_ID",
        oldId: started.request_id,
        newId: eventSessionId,
        newTitle: "New session",
      });
      // Keep the routing set in sync immediately. The server broadcasts
      // `session_started` and the `user_message` echo back-to-back; the rekey
      // above is an async React state update, so the set still holds only the
      // temp `new-*` id when the echo arrives. Without this, the very first
      // message of a session is dropped at the routing gate below.
      r.openSessionIds.delete(started.request_id);
      r.openSessionIds.add(eventSessionId);
      // Fetch authoritative title for the new session so the "New session"
      // placeholder is replaced even when no LLM-generated status arrives yet
      // (auto fallback title derived from first user message). Use
      // Promise.resolve to tolerate mocked sync returns in tests.
      void Promise.resolve(api.getSession(eventSessionId, undefined, r.hostFor?.(eventSessionId))).then((detail: any) => {
        const t = detail?.title?.trim() || "";
        if (t && t !== "New session") {
          r.projectDispatch({ type: "UPDATE_TAB_TITLE", id: eventSessionId, title: t });
        }
      }).catch(() => {});
    }
    // Forward to Pulse explicitly. This branch returns before the generic
    // session-scoped path (which is where the sink call normally lives), so
    // without this forward the dashboard never learns a new session exists:
    // applyPulseEvent returns null for an unknown id, no debounced refetch
    // arms, and the card never appears. Mirrors the session_rekeyed branch above.
    pulseEventSink(event, eventSessionId ?? "", data, env.host ?? "");
    return;
  }

  if (event === "session_rekeyed") {
    // A chat was re-keyed to a new session id (server /reset-id). The initiating
    // tab rekeys from the command result; this handler covers every OTHER tab
    // and window: if we are tracking the old id, rebind to the new one with the
    // same store plumbing a `new-*` tab uses on first send.
    //
    // Forward to Pulse explicitly. This branch returns before the generic
    // session-scoped path (routeSessionScoped), which is where the sink call
    // normally lives, so the dashboard's rekey handling in pulseStore was
    // unreachable: the card kept the dead old id and its next click opened a
    // session that no longer exists on disk.
    pulseEventSink(event, eventSessionId ?? "", data, env.host ?? "");
    const rekeyed = data as { session_id?: string; old_id?: string };
    const oldId = rekeyed.old_id;
    const newId = rekeyed.session_id || eventSessionId || "";
    if (oldId && newId && oldId !== newId && r.openSessionIds.has(oldId)) {
      r.dispatch({ type: "REKEY_SESSION", oldId, newId });
      rekeyDraft(oldId, newId);
      rekeyQueue(oldId, newId);
      rekeyInputHistory(oldId, newId);
      rekeySidePaneState(oldId, newId);
      rekeyBtw(oldId, newId);
      rekeySessionPlan(oldId, newId);
      forgetPlanSeed(oldId);
      rekeyPendingRewind(r.hostFor?.(oldId), oldId, r.hostFor?.(newId), newId);
      r.projectDispatch({ type: "UPDATE_TAB_ID", oldId, newId });
      r.openSessionIds.delete(oldId);
      r.openSessionIds.add(newId);
      // The old id no longer resolves; its revision baseline is dead weight.
      clearSessionRevision(oldId, r.hostFor?.(oldId));
    }
    return;
  }

  if (event === "status") {
    const status = data as TUIStatus;
    if (eventSessionId && sessionIsTracked(r, eventSessionId)) {
      r.dispatch({ type: "SET_TUI_STATUS", sessionId: eventSessionId, status });
      if (status.session_title) {
        r.projectDispatch({
          type: "UPDATE_TAB_TITLE",
          id: eventSessionId,
          title: truncateTitle(status.session_title, MAX_TITLE_TOOLTIP_CHARS),
        });
      }
    }
    // Only a process-global snapshot seeds the shared fallback store. A
    // session-tagged status carries that chat's own advisor gate (per-session
    // since the toggle was scoped); writing it to the global store would leak
    // one chat's on/off into the pre-session/draft fallback. Mirrors the
    // deliberate main_model handling below.
    if (!eventSessionId && status.advisor_enabled !== undefined) {
      r.dispatch({ type: "SET_ADVISOR_ENABLED", enabled: !!status.advisor_enabled });
    }
    if (status.advisor_model !== undefined) {
      // Same rule for the advisor MODEL: a session-tagged snapshot reports
      // THAT chat's model (the server stamps it per session), so it must go to
      // the owning session only. Only an untagged snapshot may write the
      // global, which is the default new chats start with. Without the guard
      // one chat's advisor pick repainted every other tab's picker.
      if (eventSessionId && sessionIsTracked(r, eventSessionId)) {
        r.dispatch({
          type: "SET_SESSION_ADVISOR_CONFIG",
          sessionId: eventSessionId,
          model: status.advisor_model,
          checkpoints: status.advisor_checkpoints,
        });
      } else if (!eventSessionId) {
        r.dispatch({ type: "SET_ADVISOR_MODEL", model: status.advisor_model });
      }
    }
    if (status.small_model !== undefined) {
      r.dispatch({ type: "SET_SMALL_MODEL", model: status.small_model });
    }
    if (status.ocr_backend !== undefined) {
      r.dispatch({ type: "SET_OCR_BACKEND", backend: status.ocr_backend || "openai-compat" });
    }
    // NOTE: deliberately NOT dispatching the global SET_MODEL here. A status
    // snapshot's main_model is the *effective model of that one session*
    // (which may be a per-session override); seeding the process-global model
    // from it is what made one tab's model show up on every other tab. The
    // global fallback is seeded once from /api/config/model at startup.
    if (status.ocr_enabled !== undefined) {
      r.dispatch({ type: "SET_OCR_ENABLED", enabled: !!status.ocr_enabled });
    }
    if (status.ocr_model !== undefined) {
      r.dispatch({ type: "SET_OCR_MODEL", model: status.ocr_model || "" });
    }
    return;
  }

  // Server-authoritative browser navigation (browse panel, Part 07). Global
  // (no session id — keyed by payload state_key inside browserStore), so it
  // is handled BEFORE the session-scoped gate and is never added to
  // SESSION_SCOPED_EVENTS. The address bar renders ONLY these events, never
  // page-reported URLs (spoofing defense).
  if (event === "browse_nav") {
    const nav = data as NavEvent;
    if (nav && nav.state_key) {
      browserActions.applyNavEvent(nav.state_key, nav);
    } else {
      console.error("browse_nav event missing state_key:", data);
    }
    return;
  }

  // Server-authoritative page title (Chrome targetInfo, backend title probe).
  // Global like browse_nav: keyed by payload state_key, applied only when
  // the URL matches the surface (stale-event guard lives in setPageTitle).
  // The tab strip renders this; the address bar never does.
  if (event === "browse_title") {
    const t = data as TitleEvent;
    if (t && t.state_key && typeof t.title === "string") {
      browserActions.setPageTitle(t.state_key, t.title, t.url);
    } else if (t && !t.state_key) {
      console.error("browse_title event missing state_key:", data);
    }
    return;
  }

  // A page opened via Cmd/Ctrl+click, target="_blank", or window.open — a
  // stateKey this client has never seen. Seed its live page state here
  // (browserStore is a flat module store, reachable directly); the tab-strip
  // side (browserTabsStore, Context-scoped) is bridged through the injected
  // callback so this router remains environment-independent.
  if (event === "browse_newtab") {
    const nt = data as NewTabEvent;
    if (nt && nt.state_key?.startsWith("tab:")) {
      const id = nt.state_key.slice("tab:".length);
      browserActions.open(nt.state_key as StateKey, nt.url);
      // Prefer the owning project carried in the payload; fall back to the
      // envelope project (a future backend may publish project-scoped); empty
      // means unknown and the caller files under the active project.
      const project =
        (typeof nt.project === "string" && nt.project) || env.project || undefined;
      r.onNewTab?.(id, project);
    } else {
      console.error("browse_newtab event missing/malformed state_key:", data);
    }
    return;
  }

  // Turn lifecycle and bootstrap are per-session too — route them into that
  // session's slice (they set the streaming/turn state on the session).
  if (event === "turn_started") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      const started = data && typeof data === "object"
        ? data as { model?: unknown }
        : {};
      const model = typeof started.model === "string" ? started.model.trim() : "";
      if (model) {
        // The server resolves the model at dispatch time. Keep this separate
        // from tuiStatus.main_model, which remains the sidebar's selection.
        r.dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId, model });
      }
      r.dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: true });
      r.dispatch({ type: "SET_ERROR", sessionId, error: null });
      // A new turn invalidates any skill/command bar left by the previous one.
      clearSessionActivity(sessionId);
    });
  }
  if (event === "turn_heartbeat") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      r.dispatch({ type: "SET_TURN_HEARTBEAT", sessionId });
    });
  }
  if (event === "turn_done") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      flushLiveDeltas(sessionId, r.dispatch);
      r.dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: false });
      r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
      clearSessionActivity(sessionId);
    });
  }
  if (event === "turn_error") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      flushLiveDeltas(sessionId, r.dispatch);
      r.dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: false });
      clearSessionActivity(sessionId);
      const error = (data as { error?: string }).error || "turn failed";
      // A user cancellation (Stop / Esc) is an EXPECTED outcome of the user's
      // own action, not a failure. The server flags it explicitly
      // (internal/server/run_states.go::ErrTurnCancelled). Painting it as a
      // red error and offering "Retry the last message" makes a deliberate
      // Stop look like a crash, and it also blocks the composer (the error
      // state plus the interrupt barrier) right when the user wants to type
      // their next message. Clear the error surface instead and let the
      // composer return to its normal state.
      const cancelled = (data as { cancelled?: boolean }).cancelled === true;
      if (cancelled) {
        r.dispatch({ type: "SET_ERROR", sessionId, error: null });
        return;
      }
      r.dispatch({ type: "SET_ERROR", sessionId, error });
      // Mark this as a retryable LLM-loop failure so the composer offers Retry.
      // A submit/validation failure sets `error` directly via useChat and must
      // NOT set this flag (there is no dispatched turn to re-run).
      r.dispatch({ type: "SET_TURN_ERROR", sessionId, turnError: true });
      // A send refused because the session is paused on a permission ask must
      // open the dialog, not just show the error (see PENDING_ASK_ERROR).
      if (error.includes(PENDING_ASK_ERROR)) scheduleHydratePendingAsks(sessionId, r);
    });
  }
  if (event === "compaction_started") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      applyCompactionStarted(sessionId, data);
    });
  }
  if (event === "compaction_done") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      applyCompactionDone(sessionId, data);
    });
  }
  if (event === "session_bootstrap") {
    return routeSessionScoped(r, env, eventSessionId, (sessionId) => {
      const stage = (data as { stage?: string }).stage ?? null;
      r.dispatch({ type: "SET_BOOTSTRAP_STAGE", sessionId, stage });
      // A bootstrap with no open tab may still need the tab created — handled
      // by session_started, which follows bootstrap in turn order.
    });
  }

  // Every other event is per-session chat content — route it to that
  // session's slice.
  routeSessionScoped(r, env, eventSessionId, (sessionId) => {
    switch (event) {
      case "messages": {
        flushLiveDeltas(sessionId, r.dispatch);
        const snapshot = Array.isArray(data)
          ? (data as Message[])
          : ((data as { messages?: Message[] }).messages ?? []);
        const current = r.getState().sessions[sessionId];
        // When older history is paginated in (hasMore), a live snapshot only
        // ever carries the tail the server currently holds in memory — if it
        // extends what's already loaded, append just the new tail instead of
        // replacing, so the scrolled-back prefix isn't dropped.
        if (
          current?.hasMore &&
          current.messages.length > 0 &&
          snapshot.length > current.messages.length
        ) {
          let isPrefix = true;
          for (let i = 0; i < current.messages.length; i++) {
            if (
              current.messages[i].role !== snapshot[i]?.role ||
              current.messages[i].content !== snapshot[i]?.content
            ) {
              isPrefix = false;
              break;
            }
          }
          if (isPrefix) {
            snapshot.slice(current.messages.length).forEach((message) =>
              r.dispatch({ type: "ADD_MESSAGE", sessionId, message }),
            );
            r.dispatch({ type: "SET_TOTAL", sessionId, total: snapshot.length });
            return;
          }
        }
        r.dispatch({ type: "SET_MESSAGES", sessionId, messages: snapshot });
        r.dispatch({ type: "SET_TOTAL", sessionId, total: snapshot.length });
        return;
      }
      case "user_message": {
        const { content, user_seq } = data as { content: string; user_seq?: number };
        // Snapshot-before-SSE dedup: on a brand-new session POST /api/chat
        // persists the user message before its 202, and the tab rekey makes
        // ChatPanel fetch that snapshot while the agent still bootstraps — so
        // this echo can arrive after the same message already landed from
        // disk. Both copies carry the server-stamped user_seq; skip the
        // append when it is already present. Legacy echoes (no seq) are
        // never deduped, and identical consecutive messages keep distinct
        // seqs so they are both kept.
        const slice = r.getState().sessions[sessionId];
        const already =
          !!user_seq &&
          slice !== undefined &&
          (slice.messages.some((m) => m.role === "user" && m.user_seq === user_seq) ||
            slice.live.some((p) => p.kind === "user" && p.user_seq === user_seq));
        if (!already) {
          if (slice !== undefined && slice.live.length > 0) {
            // Mid-turn injection: assistant output already streamed into the
            // live buffer precedes this message, and live renders after
            // `messages`. Appending to `messages` would hoist the user line
            // above that output; keep it in the live buffer in order.
            r.dispatch({ type: "LIVE_USER", sessionId, content, user_seq });
          } else {
            r.dispatch({
              type: "ADD_MESSAGE",
              sessionId,
              message: { role: "user", content, user_seq },
            });
          }
        }
        r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
        // Mid-turn injection pickup: a message typed while the turn was
        // streaming is injected into the live loop AND kept in the client
        // tabQueue flagged `dispatched` (up-arrow recall + double-send
        // backstop). The TUI removes its queuedItems entry at the moment the
        // agent splices the message in (streamEvent's "user" branch,
        // removeQueuedInputByText); the server mirrors that pickup as a
        // user_message echo for injected messages, so drop the matching
        // dispatched entry here — otherwise the "N queued" line lingers until
        // the turn-end drain silently discards it. The echo for a turn's
        // own opening message has no queue entry (its submit removes it), so
        // the remove is a no-op there. Hidden/background tabs re-sync their
        // own count on activation.
        if (removeDispatchedQueuedByText(sessionId, content)) {
          dispatchQueueChanged(sessionId);
        }
        return;
      }
      case "thinking":
        bufferLiveDelta(sessionId, "thinking", (data as { delta: string }).delta, r.dispatch);
        if (!r.getState().sessions[sessionId]?.isStreaming) {
          r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
        }
        return;
      case "text":
        bufferLiveDelta(sessionId, "text", (data as { delta: string }).delta, r.dispatch);
        if (!r.getState().sessions[sessionId]?.isStreaming) {
          r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
        }
        return;
      case "peer_pause": {
        // An external agent paused (paused: true, by: name) or resumed this
        // session. "" means not paused, matching the server's own rule that an
        // empty name is no pause.
        const d = data as { paused?: boolean; by?: string };
        r.dispatch({ type: "SET_PEER_PAUSED_BY", sessionId, by: d.paused ? (d.by ?? "") : "" });
        return;
      }
      case "suggestions": {
        // The follow-up options the agent proposed at the end of its reply.
        // The server strips the raw block from the message content, so only
        // the parsed options travel here.
        const raw = (data as { suggestions?: unknown }).suggestions;
        if (!Array.isArray(raw)) return;
        const suggestions = raw.filter((s): s is string => typeof s === "string" && s.trim() !== "");
        if (suggestions.length === 0) return;
        r.dispatch({ type: "SET_SUGGESTIONS", sessionId, suggestions });
        return;
      }
      case "todo_updated":
        setSessionPlan(sessionId, data as TodoUpdatedEvent);
        return;
      case "discovery":
        // Discovery attach notice ("Discovered: …"), mirrored from the TUI's
        // transient transcript notice. Flush buffered deltas first so the
        // notice lands after the sentence that preceded it, not mid-sentence.
        flushLiveDeltas(sessionId, r.dispatch);
        r.dispatch({
          type: "LIVE_NOTICE",
          sessionId,
          text: `Discovered: ${(data as { delta: string }).delta}`,
        });
        return;
      case "md_indexing":
        // Project-doc summary generation ("Indexing: …"), same transient shape.
        flushLiveDeltas(sessionId, r.dispatch);
        r.dispatch({
          type: "LIVE_NOTICE",
          sessionId,
          text: `Indexing: ${(data as { delta: string }).delta}`,
        });
        return;
      case "tool_start": {
        // Flush first: LIVE_TOOL_START appends a part, and a buffered text
        // tail (the end of the sentence that introduced the call) must land
        // in the text bubble above it, not in a new one below.
        flushLiveDeltas(sessionId, r.dispatch);
        const tool = (data as { tool: string }).tool;
        const args = (data as { command?: string }).command;
        // `skill` returns instantly (it only reads SKILL.md), so a bar tied to
        // the tool's own pending state would vanish before any work happened.
        // Record it for the rest of the turn instead — cleared on turn_started
        // / turn_done / turn_error. `load_skill` is the registered alias some
        // models emit instead (internal/tool/misc.go SkillAliasTool).
        if (tool === "skill" || tool === "load_skill") {
          const name = skillNameFromArgs(args);
          if (name) setSkillActivity(sessionId, name);
        }
        r.dispatch({
          type: "LIVE_TOOL_START",
          sessionId,
          tool,
          callId: (data as { call_id?: string }).call_id,
          command: args,
          startedAt: Date.now(),
        });
        r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
        return;
      }
      case "tool_output":
        r.dispatch({
          type: "LIVE_TOOL_OUTPUT",
          sessionId,
          callId: (data as { call_id?: string }).call_id,
          chunk: (data as { chunk: string }).chunk,
        });
        return;
      case "agent_activity": {
        // Live agent-loop reading from the headless server. MERGE into the
        // existing tuiStatus (never replace): this payload carries only the
        // three activity fields, and SET_TUI_STATUS's wholesale replace would
        // otherwise be the only thing that could clear them.
        r.dispatch({
          type: "SET_AGENT_ACTIVITY",
          sessionId,
          activity: data as AgentActivityEvent,
        });
        return;
      }
      case "tool_result":
        r.dispatch({
          type: "LIVE_TOOL_RESULT",
          sessionId,
          callId: (data as { call_id?: string }).call_id,
          output: (data as { output: string }).output,
          durationMs: (data as { duration_ms?: number }).duration_ms,
          mcpApp: (data as { mcp_app?: McpAppRef }).mcp_app,
        });
        return;
      case "question": {
        const question = data as {
          request_id: string;
          questions: import("../api/types").QuestionPrompt[];
        };
        r.dispatch({
          type: "QUESTION_REQUEST",
          sessionId,
          question: { request_id: question.request_id, questions: question.questions },
        });
        return;
      }
      case "question_resolved":
        r.dispatch({
          type: "QUESTION_RESOLVED",
          sessionId,
          requestId: (data as { request_id?: string }).request_id,
        });
        return;
      case "permission":
        r.dispatch({
          type: "PERMISSION_REQUEST",
          sessionId,
          permission: data as SSEPermissionEvent,
        });
        return;
      case "permission_resolved": {
        const evData = data as { request_id?: string };
        r.dispatch({ type: "PERMISSION_RESOLVED", sessionId, requestId: evData.request_id });
        return;
      }
      case "permission_check": {
        const evData = data as { tool: string; model: string; active: boolean };
        // active=true appends a status part — flush buffered deltas first so
        // pending text isn't orphaned below it (same race as tool_start).
        if (evData.active) flushLiveDeltas(sessionId, r.dispatch);
        r.dispatch({
          type: "LIVE_PERMISSION_CHECK",
          sessionId,
          tool: evData.tool,
          model: evData.model,
          active: evData.active,
        });
        return;
      }
      case "advisor_checkpoint": {
        const evData = data as { kind: string; active: boolean };
        if (evData.active) flushLiveDeltas(sessionId, r.dispatch);
        r.dispatch({
          type: "LIVE_ADVISOR_CHECKPOINT",
          sessionId,
          kind: evData.kind,
          active: evData.active,
        });
        return;
      }
      case "error": {
        const error = (data as { error: string }).error;
        r.dispatch({ type: "SET_ERROR", sessionId, error });
        r.dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
        r.dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: false });
        // See the turn_error handler: this headless mirror frame reports an
        // LLM-loop/continuation failure, which is retryable in place.
        r.dispatch({ type: "SET_TURN_ERROR", sessionId, turnError: true });
        // See the turn_error handler: the async send path reports a refused
        // (pending-ask) send here, and the dialog must open.
        if (error?.includes(PENDING_ASK_ERROR)) scheduleHydratePendingAsks(sessionId, r);
        return;
      }
      default:
        return; // unrecognized event type — no routing, no warn
    }
  });
}

function routeSessionScoped(
  r: SessionEventRouter,
  env: BusEnvelope,
  eventSessionId: string | null,
  apply: (sessionId: string) => void,
): void {
  const { event } = env;
  // Not session-scoped by our table (e.g. process-global events like
  // git_status/spending/logs) — nothing to route here.
  if (!SESSION_SCOPED_EVENTS.has(event)) return;
  if (!eventSessionId) {
    console.warn(`eventBus: '${event}' event arrived without a session id — cannot route`);
    return;
  }
  // Pulse (the cross-project dashboard) watches sessions that have NO open tab,
  // so it must see the event before the tracked-session gate below. The sink is
  // a no-op when no PulseProvider is mounted, and it never routes into the chat
  // store — it only patches the dashboard's own row list.
  pulseEventSink(event, eventSessionId, env.data, env.host ?? "");

  // Tracked-session gate (see the module docstring): maintain slices only
  // for open tabs and already-known sessions — never create one for a
  // never-opened session.
  if (!sessionIsTracked(r, eventSessionId)) return;
  // Only advance the replay watermark for envelopes actually applied here —
  // marking it before this gate would let a dropped envelope (tab closed,
  // e.g.) silently suppress a reconcile replay of a frame the client never
  // applied. See reconcileOpenSessions.
  markSeqApplied(eventSessionId, env.seq);
  apply(eventSessionId);
}

/** True when routing may touch this session's chatStore slice: it has an
 *  open tab, or a slice already exists (late tail of a just-closed turn). */
function sessionIsTracked(r: SessionEventRouter, sessionId: string): boolean {
  return r.openSessionIds.has(sessionId) || r.getState().sessions[sessionId] !== undefined;
}

/** Apply a server-authoritative session title to the tab strip.
 *
 *  The live path is a `status` event (see routeBusEnvelope); this covers the
 *  paths where no live event arrives — a page load / reconnect (reconcile) or a
 *  title written by ANOTHER ocode process sharing the project (revalidate).
 *  Both already fetch the session detail, so the authoritative title rides
 *  along; without applying it, a tab that is NOT the active one and has never
 *  been visited (so ChatPanel never mounted to apply `detail.title`) keeps its
 *  stale placeholder.
 *
 *  Safe to call for any session: the reducer ignores an auto title over a
 *  manual rename, treats an unchanged title as a no-op, and a session with no
 *  open tab is a no-op. Placeholder titles ("New session" / the id itself) are
 *  skipped so an untitled session never clobbers a real label. */
function applySessionTabTitle(
  r: Pick<SessionEventRouter, "projectDispatch">,
  sessionId: string,
  title: string | undefined,
): void {
  const t = (title || "").trim();
  if (!t || t === sessionId || t === "New session") return;
  // Bound the label: an auto-title can mirror a multi-megabyte first user
  // message, and the tab strip lays out the whole string on every reflow.
  r.projectDispatch({ type: "UPDATE_TAB_TITLE", id: sessionId, title: truncateTitle(t, MAX_TITLE_TOOLTIP_CHARS) });
}

/**
 * Reconcile on reconnect: for every open tab with a real session id, fetch
 * the session's turn state (GET /api/sessions/:id/state) and refetch its
 * transcript. Placeholder `new-*` tabs are skipped. Recovery for the
 * persisted transcript is state fetch + transcript refetch; the one
 * deliberate exception is `live_frames` — whatever streaming text/thinking/
 * tool activity the server still has buffered from the session's current
 * turn — which is replayed through routeBusEnvelope (the same reducer path a
 * live envelope takes) so a mid-turn reload doesn't lose the in-progress
 * reply while waiting for turn_done. Frames already applied by a live
 * envelope during the reconnect race are skipped via lastAppliedSeq.
 */
export async function reconcileOpenSessions(
  openSessionIds: ReadonlySet<string>,
  router: SessionEventRouter,
): Promise<void> {
  const { dispatch } = router;
  const realIds = [...openSessionIds].filter((id) => !id.startsWith("new-"));
  await Promise.all(
    realIds.map(async (sessionId) => {
      try {
        const host = router.hostFor?.(sessionId);
        const compactionVersion = getCompactionEventVersion(sessionId);
        if (!sliceHydrated(getSessionSlice(router.getState(), sessionId))) {
          // Never-opened tab: its transcript is ChatPanel's job on first
          // activation (lazy tab hydration). Only the cheap state poll runs —
          // turn state, live asks, and the persisted title for the tab label.
          // Buffered live_frames are replayed when the tab is first opened
          // (hydrateSessionOnActivation), once there is a transcript to
          // attach them to.
          hydrateSessionStateOnly(sessionId, await api.getSessionState(sessionId, host), router, compactionVersion);
          return;
        }
        const [state, detail] = await Promise.all([
          api.getSessionState(sessionId, host),
          api.getSession(sessionId, { limit: RECONCILE_PAGE_SIZE }, host),
        ]);
        // Turn state from the authoritative server snapshot. Preserve the
        // client's running state when the turn is merely paused on a pending
        // permission/question (server reports turn_active=false then).
        const slice = getSessionSlice(router.getState(), sessionId);
        // A turn paused on a pending permission/question reports
        // turn_active=false server-side. The sentinel lives in the fetched
        // transcript, which may be the only signal after a reload/reconnect
        // that missed the ask event — derive the pending-ask status from the
        // transcript, not just the current (possibly empty) client slice.
        const transcriptPending = extractPendingFromMessages(detail.messages);
        // Live ask(s) the server's resident agent is paused on. The sentinel
        // may be absent from the persisted transcript (a paused pause whose
        // save failed/conflicted, or a pause that post-dated the last write),
        // so `transcriptPending` alone can miss the ask entirely. The server's
        // live transcript is the authoritative source then.
        const livePending = state.pending_asks;
        const hasLivePending =
          (livePending?.permissions?.length ?? 0) > 0 ||
          (livePending?.questions?.length ?? 0) > 0;
        // The server's list is authoritative only when the flag says so: it is
        // partial while a turn holds the lock (or when no live agent exists).
        // An authoritative list that omits a client question means it was
        // answered elsewhere; a partial one must not close anything.
        const liveQuestionIds = state.pending_asks_complete
          ? livePendingQuestionIdsOf(livePending)
          : undefined;
        const liveQuestion =
          slice.pendingQuestion && serverListsQuestion(slice.pendingQuestion, liveQuestionIds)
            ? slice.pendingQuestion
            : null;
        const hasPendingAsk = !!(
          slice.pendingPermission ||
          liveQuestion ||
          transcriptPending.pendingPermission ||
          transcriptPending.pendingQuestion ||
          hasLivePending
        );
        const wasActive = slice.turnActive;
        applyReconcileState(dispatch, sessionId, state, hasPendingAsk, wasActive, compactionVersion);
        dispatch({
          type: "MERGE_SNAPSHOT",
          sessionId,
          messages: detail.messages,
          total: detail.total,
          livePendingQuestionIds: liveQuestionIds,
        });
        // Keep the tab label authoritative for tabs this client never visited
        // (ChatPanel's own detail fetch is the only other title path, and it
        // only runs once a tab is mounted). See applySessionTabTitle.
        applySessionTabTitle(router, sessionId, detail.title);
        // Hydrate the dialog from the live ask(s) AFTER the merge: the
        // non-mid-turn MERGE_SNAPSHOT branch overwrites pendingPermission /
        // pendingQuestion from the (possibly sentinel-less) transcript, so a
        // dispatch before it would be clobbered. The reducer dedupes by
        // request_id, so an ask already set by the merge is unaffected.
        dispatchPendingAsks(sessionId, livePending, dispatch);
        replayLiveFrames(sessionId, state.live_frames, router);
      } catch (err) {
        console.warn(`eventBus: reconcile failed for session ${sessionId}`, err);
      }
    }),
  );
}

/** True once a session slice holds a transcript (its tab has been opened, or
 *  the bus mirrored committed messages into it). A slice that is not hydrated
 *  belongs to a tab the user has never visited this page load: ChatPanel is
 *  not mounted for it, so reconcile/revalidate must not fetch its transcript —
 *  that page would be parsed, merged, and rendered for nothing, and with a
 *  dozen open tabs it is what made the desktop boot stall. */
export function sliceHydrated(slice: SessionSlice): boolean {
  return slice.initialized || slice.messages.length > 0;
}

type SessionStateSnapshot = Awaited<ReturnType<typeof api.getSessionState>>;

/** Replays the server's buffered mid-turn frames through the same reducer path
 *  a live envelope takes, skipping anything already applied live. */
function replayLiveFrames(
  sessionId: string,
  frames: SessionStateSnapshot["live_frames"],
  router: SessionEventRouter,
): void {
  const watermark = lastAppliedSeq.get(sessionId) ?? 0;
  for (const frame of frames ?? []) {
    if (frame.seq <= watermark) continue;
    routeBusEnvelope({ event: frame.event, session_id: sessionId, seq: frame.seq, data: frame.data }, router);
  }
}

/** The transcript-free half of a reconcile: turn state, live pending asks and
 *  the persisted title. Used for never-opened tabs at boot/reconnect and by
 *  the revalidation poll when the stored transcript moved under such a tab. */
function hydrateSessionStateOnly(
  sessionId: string,
  state: SessionStateSnapshot,
  router: Pick<SessionEventRouter, "dispatch" | "getState" | "projectDispatch">,
  compactionVersion: number | undefined,
): void {
  const slice = getSessionSlice(router.getState(), sessionId);
  const livePending = state.pending_asks;
  const hasLivePending =
    (livePending?.permissions?.length ?? 0) > 0 ||
    (livePending?.questions?.length ?? 0) > 0;
  const hasPendingAsk = !!(slice.pendingPermission || slice.pendingQuestion || hasLivePending);
  applyReconcileState(router.dispatch, sessionId, state, hasPendingAsk, slice.turnActive, compactionVersion);
  applySessionTabTitle(router, sessionId, state.title);
  dispatchPendingAsks(sessionId, livePending, router.dispatch);
}

/** First activation of a tab this page load: sync its turn state and, when
 *  the slice had no transcript yet (a never-opened tab that reconcile
 *  hydrated from state only), replay the server's buffered mid-turn frames so
 *  the in-progress reply is not lost until turn_done. The transcript itself
 *  is fetched by the ChatPanel mount; MERGE_SNAPSHOT's mid-turn guard keeps
 *  the replayed live content whichever lands first. */
export async function hydrateSessionOnActivation(sessionId: string, router: SessionEventRouter): Promise<void> {
  const wasHydrated = sliceHydrated(getSessionSlice(router.getState(), sessionId));
  const compactionVersion = getCompactionEventVersion(sessionId);
  const state = await api.getSessionState(sessionId, router.hostFor?.(sessionId));
  const slice = getSessionSlice(router.getState(), sessionId);
  const hasPendingAsk = !!(slice.pendingPermission || slice.pendingQuestion);
  applyReconcileState(router.dispatch, sessionId, state, hasPendingAsk, slice.turnActive, compactionVersion);
  if (wasHydrated) return;
  dispatchPendingAsks(sessionId, state.pending_asks, router.dispatch);
  replayLiveFrames(sessionId, state.live_frames, router);
}

export const RECONCILE_PAGE_SIZE = 100;

// The server's ErrPermissionPending message (internal/server/run_states.go).
// The web client always sends async:true, so a refused send resolves 202 and
// the submit catch's `status === 409` recovery never runs; the turn_error /
// error frame is the only trigger then. Matching the message keeps this
// working for both frames (the legacy "error" frame carries only the string)
// without a server payload change.
const PENDING_ASK_ERROR = "permission decision is pending";

/** Sessions whose pending-ask hydration is already in flight — a burst of
 *  error frames (or an error replayed inside a reconcile) must not fan out
 *  into parallel /state fetches. */
const hydratingPendingAsks = new Set<string>();

type PendingAsks = Awaited<ReturnType<typeof api.getSessionState>>["pending_asks"];

/** Request ids of the server's pending questions. Call only with a successful
 *  /state payload: an absent `pending_asks` (omitempty) means none pending. */
function livePendingQuestionIdsOf(pending: PendingAsks): string[] {
  return (pending?.questions ?? []).map((q) => q.request_id);
}

/** Dispatch the ask dialogs for a `pending_asks` payload through the same
 *  reducer path a live permission/question frame takes. Shared by reconcile
 *  (which already holds the state) and hydratePendingAsks (which fetches it).
 *  The reducer dedupes by request_id, so re-dispatching an ask already on
 *  screen is a no-op. */
function dispatchPendingAsks(
  sessionId: string,
  pending: PendingAsks,
  dispatch: (action: ChatAction) => void,
): void {
  for (const permission of pending?.permissions ?? []) {
    dispatch({ type: "PERMISSION_REQUEST", sessionId, permission });
  }
  for (const question of pending?.questions ?? []) {
    dispatch({ type: "QUESTION_REQUEST", sessionId, question });
  }
}

/**
 * Open the permission/question dialog(s) for one session from the server's
 * live `pending_asks`. The live `permission`/`question` frame can be missed
 * (backgrounded tab, dropped SSE) and the sentinel may be absent from the
 * persisted transcript, so the server's resident-agent transcript is the only
 * recovery source. Reconcile does this on reconnect/load; the turn_error/error
 * handlers call it when a send is refused with ErrPermissionPending — the
 * async 202 path never returns the HTTP 409 the submit catch checks, so
 * without this the user sees the error and no dialog.
 */
export async function hydratePendingAsks(
  sessionId: string,
  router: SessionEventRouter,
): Promise<void> {
  if (!sessionId || sessionId.startsWith("new-")) return;
  try {
    const state = await api.getSessionState(sessionId, router.hostFor?.(sessionId));
    dispatchPendingAsks(sessionId, state.pending_asks, router.dispatch);
  } catch (err) {
    console.warn(`eventBus: hydrate pending asks failed for ${sessionId}`, err);
  }
}

/** Fire-and-forget, per-session-deduped hydration for a live error frame. */
function scheduleHydratePendingAsks(sessionId: string, router: SessionEventRouter): void {
  if (hydratingPendingAsks.has(sessionId)) return;
  hydratingPendingAsks.add(sessionId);
  void hydratePendingAsks(sessionId, router).finally(() => {
    hydratingPendingAsks.delete(sessionId);
  });
}

/**
 * applyReconcileState — pure application of a GET /api/sessions/:id/state
 * snapshot to the store. Exported for unit tests and reused by the
 * activation/load/reconnect reconcile (reconcileOpenSessions) so every
 * reconcile path shares one turn-state policy.
 *
 * `hasPendingAsk` preserves the client's running state when the turn is merely
 * paused on a permission/question ask: the server reports `turn_active: false`
 * then (runTurn has returned and is awaiting the answer), but the turn is NOT
 * finished. Clearing the client's turn state would make the running indicator
 * flicker to "stopped" during the pause — the pending dialog is still up, so we
 * keep the turn alive and only drop the stall marker.
 *
 * `wasActive` is the client's current turn-active flag. When the server reports
 * active but the client was inactive (fresh activation / missed turn_started),
 * we arm SET_TURN_STATE(true) so MERGE_SNAPSHOT preserves the in-flight live
 * buffer. When the client is already active we must NOT re-dispatch it — that
 * reducer action resets lastHeartbeatAt and clears turnStalled, which would
 * mask a genuine stall the watchdog is still waiting to confirm with a real
 * heartbeat.
 */
export function applyReconcileState(
  dispatch: (a: ChatAction) => void,
  sessionId: string,
  state: {
    bootstrap_stage: string;
    turn_active: boolean;
    last_seq: number;
    interrupted?: boolean;
    peer_paused_by?: string;
    compacting?: boolean;
    compaction_started_at?: string;
    compaction_generation?: number;
    compaction_error?: string;
  },
  hasPendingAsk = false,
  wasActive = false,
  compactionVersionAtStart?: number,
): void {
  applyServerCompactionState(sessionId, state, compactionVersionAtStart);
  // Peer pause: /state is the durable source, so a reload shows a pause set
  // while the session was idle (no live event would replay it).
  dispatch({ type: "SET_PEER_PAUSED_BY", sessionId, by: state.peer_paused_by ?? "" });
  // Server-derived interrupted flag: assigned verbatim from EVERY state
  // payload (idle or active) so it also clears when a turn starts or the tail
  // becomes a reply. The optimistic hide on Continue is the only client-side
  // clear — the server is otherwise authoritative.
  dispatch({ type: "SET_INTERRUPTED", sessionId, interrupted: state.interrupted === true });
  if (!state.turn_active) {
    if (hasPendingAsk) {
      // Paused on a pending ask — OR a reload/reconnect that missed the ask
      // event but whose persisted transcript carries the sentinel. The turn is
      // still running, so arm the indicator (never let it look stopped) and
      // keep the stall cleared; MERGE_SNAPSHOT will surface the dialog.
      dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: true });
      dispatch({ type: "SET_TURN_STALLED", sessionId, stalled: false });
      return;
    }
    // Server-side turn is done — clear streaming + turn state.
    dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: false });
    dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
    dispatch({ type: "SET_TURN_STALLED", sessionId, stalled: false });
  } else {
    // Turn active server-side. Only arm the running state when the client was
    // inactive (fresh activation / missed turn_started); when already active,
    // leave turn state alone so a pending stall survives until a real
    // heartbeat clears it.
    if (!wasActive) {
      dispatch({ type: "SET_TURN_STATE", sessionId, turnActive: true });
    }
    if (state.bootstrap_stage) {
      dispatch({ type: "SET_BOOTSTRAP_STAGE", sessionId, stage: state.bootstrap_stage });
    }
  }
}

/**
 * Revalidate one open session against the server's stored-transcript revision
 * (cross-process sync — see lib/sessionRevision).
 *
 * Cheap path: GET /state only. When the stored revision moved since this
 * session's transcript was last fetched — an out-of-process `/compact` or a
 * turn in another ocode process sharing this project — the transcript is
 * refetched and merged, so the client converges without a reconnect.
 *
 * Turn state is applied only when it actually differs from the client's, so an
 * idle poll of an unchanged session dispatches nothing (no render churn). A
 * session whose own turn is running is skipped entirely — the live bus owns it.
 */
export async function revalidateSession(
  sessionId: string,
  router: Pick<SessionEventRouter, "dispatch" | "getState" | "hostFor" | "projectDispatch">,
): Promise<void> {
  const slice = getSessionSlice(router.getState(), sessionId);
  // A locally running turn owns the transcript: the shared bus already streams
  // it, and a disk snapshot fetched mid-turn is staler than memory (the
  // reducer's mid-turn guard would discard it anyway). Revalidation resumes at
  // turn end — this also avoids a transcript fetch every interval during a
  // long local turn.
  if (slice.turnActive) return;
  const host = router.hostFor?.(sessionId);
  const compactionVersion = getCompactionEventVersion(sessionId);
  const state = await api.getSessionState(sessionId, host);
  const moved = sessionRevisionMoved(sessionId, host, state.revision);
  const livePending = state.pending_asks;
  const hasLivePending =
    (livePending?.permissions?.length ?? 0) > 0 ||
    (livePending?.questions?.length ?? 0) > 0;
  // Same rule as reconcileOpenSessions: only a complete list may close a
  // client question, and only an authoritative empty list proves none pending.
  const liveQuestionIds = state.pending_asks_complete
    ? livePendingQuestionIdsOf(livePending)
    : undefined;
  const hasClientAsk = !!(
    slice.pendingPermission ||
    (slice.pendingQuestion && serverListsQuestion(slice.pendingQuestion, liveQuestionIds))
  );
  // Converge a missed peer_pause event. Compared first: the reducer always
  // returns a new state object, so an unchanged poll must not dispatch.
  const pausedBy = state.peer_paused_by ?? "";
  if (pausedBy !== slice.peerPausedBy) {
    router.dispatch({ type: "SET_PEER_PAUSED_BY", sessionId, by: pausedBy });
  }

  if (!moved) {
    // Revalidation is also the recovery path for a client that missed a
    // compaction_done event. Apply this independently of turn state so an idle
    // session can clear a stale indicator without dispatching unrelated turn
    // actions on every poll.
    applyServerCompactionState(sessionId, state, compactionVersion);
    if (state.turn_active || (hasLivePending && !hasClientAsk)) {
      applyReconcileState(
        router.dispatch,
        sessionId,
        state,
        hasClientAsk || hasLivePending,
        false,
        compactionVersion,
      );
    }
    if (hasLivePending) dispatchPendingAsks(sessionId, livePending, router.dispatch);
    return;
  }

  if (!sliceHydrated(slice)) {
    // Never-opened tab (lazy tab hydration): no transcript to converge, so a
    // moved revision only relabels the tab and syncs turn/ask state. Note the
    // revision so the next idle poll is a no-op; ChatPanel's first-open fetch
    // reads the current transcript regardless.
    noteSessionRevision(sessionId, host, state.revision);
    hydrateSessionStateOnly(sessionId, state, router, compactionVersion);
    return;
  }
  const detail = await api.getSession(sessionId, { limit: RECONCILE_PAGE_SIZE }, host);
  // The fetched transcript notes the new revision (api.getSession), so the
  // next poll sees no movement unless another write lands.
  const transcriptPending = extractPendingFromMessages(detail.messages);
  const hasPendingAsk =
    hasClientAsk ||
    hasLivePending ||
    !!transcriptPending.pendingPermission ||
    !!transcriptPending.pendingQuestion;
  applyReconcileState(router.dispatch, sessionId, state, hasPendingAsk, false, compactionVersion);
  // MERGE_SNAPSHOT (not SET_MESSAGES): its mid-turn guard preserves whatever
  // live content this client already holds, and it carries the authoritative
  // `total` from the fetch rather than the paginated window's length.
  router.dispatch({
    type: "MERGE_SNAPSHOT",
    sessionId,
    messages: detail.messages,
    total: detail.total,
    livePendingQuestionIds: liveQuestionIds,
  });
  // A title generated by another process (the write that moved the revision)
  // never reached this client's bus — apply it from the transcript we just
  // refetched, so an inactive/background tab relabels too.
  applySessionTabTitle(router, sessionId, detail.title);
  if (hasLivePending) dispatchPendingAsks(sessionId, livePending, router.dispatch);
}
