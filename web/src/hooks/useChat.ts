import { useCallback } from "react";
import { recentUserInputs } from "../lib/recentInputs";
import {
  useChatSelector,
  useChatDispatch,
  useChatStateRef,
  getSessionSlice,
  extractAskContext,
} from "../stores/chatStore";
import { useProjectState, findTabForSession } from "../stores/projectStore";
import { tabRoot } from "../lib/tabRoot";
import { api, ApiError } from "../api/client";
import { resolveSessionHost } from "./useSessionHost";
import { clearPendingRewind, loadPendingRewind } from "../lib/pendingRewindStore";
import { reportActionError, reportActionErrorMessage } from "../lib/actionErrors";
import { clearSessionActivity } from "../lib/commandActivity";
import type { PermissionDecision, QuestionAnswerPayload } from "../api/types";
import type { PermissionDecideResult } from "../components/Chat/PermissionDialog";

interface UseChatOptions {
  /** Called when a new session is created (first message from an empty tab). */
  onNewSession?: (sessionId: string) => void;
}

/** The armed durable-rewind token for this session, when one exists. The store
 *  is keyed by host+session so a remote tab can never consume the local one. */
function armedRewindToken(host: string | undefined, sessionId: string): string | undefined {
  const record = loadPendingRewind(host, sessionId);
  if (!record) return undefined;
  return record.token;
}

function dispatchedModel(response: { model?: unknown } | null | undefined): string {
  return typeof response?.model === "string" ? response.model.trim() : "";
}

/** Stable empty list for the suggested-responses selector.
 *
 *  A module-level constant, NOT a fresh `[]` per call: the store's default
 *  comparator is Object.is, so a fresh array would fail the equality check on
 *  every unrelated store update and re-render every mounted composer. */
const EMPTY_SUGGESTIONS: string[] = [];

// sessionId is the tab this hook is scoped to — a real session id, a
// temporary `new-<ts>` tab id (before the first message creates a session),
// or null when no tab is active.
export function useChat(sessionId: string | null, options?: UseChatOptions) {
  const dispatch = useChatDispatch();
  const { state: projectState } = useProjectState();
  // Narrow, field-level subscriptions. Subscribing to the whole session slice
  // (`getSessionSlice(s, sessionId)`) used to re-render every consumer — HomeApp
  // and each mounted ChatInput — on every streamed token: `updateSession`
  // replaces the slice object on each LIVE_DELTA, which flushes every 90ms
  // (see LIVE_DELTA_FLUSH_MS in lib/sessionEvents.ts). Only the fields this
  // hook actually RETURNS should drive re-renders, so each gets its own
  // selector with the store's default Object.is comparison. Per-turn fields
  // that callbacks need (e.g. `model` for a draft tab's first send) are read
  // imperatively through stateRef at call time instead.
  const stateRef = useChatStateRef();
  const wasInterrupted = useChatSelector(
    (s) => getSessionSlice(s, sessionId).wasInterrupted,
  );
  // True only for an LLM-loop failure (SSE turn_error/error), never a submit
  // failure — so the composer's Retry is offered only when the server actually
  // has a turn to re-run. See SessionSlice.turnError.
  const turnError = useChatSelector(
    (s) => getSessionSlice(s, sessionId).turnError,
  );
  const isStreaming = useChatSelector((s) => {
    const slice = getSessionSlice(s, sessionId);
    return slice.isStreaming || slice.turnActive;
  });
  // Whether this session has any conversation content yet — committed messages
  // or an in-progress turn streaming into the live buffer. Drives the
  // composer's quick-action strip (Compact / Continue / Recap), which is
  // hidden on a brand-new (`new-*`) tab or an empty session: there is nothing
  // to compact, nothing to continue, and nothing to recap. A narrow boolean
  // selector so streamed deltas never re-render consumers.
  const hasConversation = useChatSelector((s) => {
    const slice = getSessionSlice(s, sessionId);
    return slice.messages.length > 0 || slice.live.length > 0;
  });
  const pendingPermission = useChatSelector(
    (s) => getSessionSlice(s, sessionId).pendingPermission,
  );
  const pendingQuestion = useChatSelector(
    (s) => getSessionSlice(s, sessionId).pendingQuestion,
  );
  const hiddenQuestionRequestId = useChatSelector(
    (s) => getSessionSlice(s, sessionId).hiddenQuestionRequestId,
  );
  const hiddenPermissionRequestId = useChatSelector(
    (s) => getSessionSlice(s, sessionId).hiddenPermissionRequestId,
  );
  // The follow-up options the agent proposed at the end of its last reply.
  // Shallow-compared for the same reason as `recentInputs`: the store replaces
  // the array on every new proposal, and a streamed token must not hand the
  // composer a fresh array and re-render it.
  const suggestions = useChatSelector(
    (s) => getSessionSlice(s, sessionId).suggestions ?? EMPTY_SUGGESTIONS,
    (a, b) => a.length === b.length && a.every((text, i) => text === b[i]),
  );
  // True while this session's transcript is scrolled away from its tail.
  // Written by ChatPanel's scroll handler (they are siblings under App.tsx, so
  // the per-session slice is the only channel between them).
  const transcriptScrolledUp = useChatSelector(
    (s) => getSessionSlice(s, sessionId).transcriptScrolledUp,
  );
  // The last couple of REAL typed inputs, oldest → newest, for the composer's
  // recall strip. `recentUserInputs` allocates a fresh array per call, so the
  // shallow comparator is load-bearing: without it every store update (a
  // streamed token, a status frame) would hand the composer a new array and
  // re-render it for unchanged text. The walk stops at 2, so the comparator is
  // O(1)-ish regardless of transcript length.
  const recentInputs = useChatSelector(
    (s) => recentUserInputs(getSessionSlice(s, sessionId).messages),
    (a, b) => a.length === b.length && a.every((text, i) => text === b[i]),
  );
  // The assistant message (prose + reasoning) behind the pending ask, shown
  // inside the permission/question dialogs. Shallow-compared so streamed
  // deltas elsewhere in the store do not re-render App; null whenever nothing
  // is pending, so the common case is an O(1) selector return.
  const askContext = useChatSelector(
    (s) => {
      const slice = getSessionSlice(s, sessionId);
      if (!slice.pendingPermission && !slice.pendingQuestion) return null;
      return extractAskContext(slice.messages, slice.live);
    },
    (a, b) =>
      (a?.thinking ?? "") === (b?.thinking ?? "") &&
      (a?.text ?? "") === (b?.text ?? ""),
  );
  // The SSH/WSL host for that path (undefined for a local project). A `!`
  // command must run on the machine that owns the project — sending it to a
  // remote host is what keeps the shell resolved there instead of the local
  // one producing `fork/exec /bin/zsh: no such file or directory`.
  // Resolved with the same single-match trust rule as the terminal: a path
  // registered for both a local and a remote project is ambiguous, and
  // picking whichever entry sorts first would run the command on the wrong
  // machine, so an ambiguous path sends no host (the server runs it locally).
  // useChat falls back to the active project for brand-new draft tabs.
  const projectHost = resolveSessionHost(projectState, sessionId ?? undefined, { fallbackToActive: true });
  // Session-scoped calls (new-session create, shell cwd, retry, rewind) run in
  // the tab's own checkout, not the owning project's main checkout.
  const tab = sessionId ? findTabForSession(projectState, sessionId) : undefined;
  const projectPath = tab ? tabRoot(tab) : projectState.activeProject?.path;
  // The folder a not-yet-started chat starts in. Sent only on the request that
  // creates the session (see the send below); it is the same value the status
  // bar shows for a draft, so both read it from this one tab.
  const chatFolder = tab?.chatFolder;

  // Recover the pending ask when a send is refused because the session is
  // already paused on one (HTTP 409 ErrPermissionPending). The live
  // `permission`/`question` event may have been missed while the tab was
  // backgrounded, and the sentinel may be absent from the persisted
  // transcript, so the server's live session state is the only place the ask
  // can be recovered from. Hydrating it opens the PermissionDialog (or the
  // question prompt) so the user can approve/reject instead of being stuck
  // with "resolve it before sending a new message".
  const hydratePendingAsks = useCallback(async () => {
    if (!sessionId || sessionId.startsWith("new-")) return;
    try {
      const state = await api.getSessionState(sessionId, projectHost);
      for (const permission of state.pending_asks?.permissions ?? []) {
        dispatch({ type: "PERMISSION_REQUEST", sessionId, permission });
      }
      for (const question of state.pending_asks?.questions ?? []) {
        dispatch({ type: "QUESTION_REQUEST", sessionId, question });
      }
    } catch (err) {
      console.warn("failed to recover pending permission ask", err);
    }
  }, [sessionId, dispatch, projectHost]);

  // Submit is fire-and-forget: the message is forwarded to the TUI's agent and
  // ALL rendering (the user echo, live thinking/text tokens, tool activity, and
  // the final answer) arrives over the persistent mirror stream in
  // SessionTabSync. This keeps a single source of truth and makes the view
  // identical whether the turn was started here or in the TUI.
  const sendMessage = useCallback(
    (content: string): Promise<boolean> => {
      if (!sessionId) return Promise.resolve(false);
      const isRealSession = !sessionId.startsWith("new-");
      dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
      dispatch({ type: "SET_ERROR", sessionId, error: null });

      // A `new-*` tab has no session yet — api.chat() creates one and the
      // request_id (this tab's id) lets SessionTabSync rekey the tab once the
      // "session_started" event (or this response, whichever wins the race)
      // reports the real session id.
      // Bind the new session to the project that owns this tab (not just the
      // currently active project — the send may come from a background tab).
      // Without an explicit project_path the server would fall back to its
      // own cwd, which for the desktop app is $HOME.
      if (!isRealSession && !projectPath) {
        dispatch({
          type: "SET_ERROR",
          sessionId,
          error: "Select a project before starting a chat.",
        });
        dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
        return Promise.resolve(false);
      }
      // A draft tab's locally-picked model and/or permission mode (sidebar
      // pickers) ride along with the first message; the server persists them
      // as the new session's overrides. Undefined when the tab never changed
      // them (server falls back to the global defaults). Read imperatively at
      // send time so they do not have to be reactive render dependencies.
      const draftSlice = getSessionSlice(stateRef.current, sessionId);
      const model = draftSlice.model;
      const permissionMode = draftSlice.permissionMode;
      const rewindToken = isRealSession ? armedRewindToken(projectHost, sessionId) : undefined;
      const submitPromise = isRealSession
        ? api.sendMessage(sessionId, content, projectHost, rewindToken, projectPath)
        : api.chat(content, undefined, model, sessionId, projectPath, projectHost, permissionMode, chatFolder);

      // The send endpoints resolve as soon as the server has *dispatched* the
      // turn (202), not when it finishes — they no longer hold a connection
      // open for the whole turn, which is what starved other sessions of the
      // browser's six-per-origin connection budget. So a resolved promise says
      // nothing about completion and must NOT clear the streaming flag: the
      // mirror's `turn_done` (or `error`) frame is the completion signal, and
      // both are handled in SessionTabSync. Only a failed submit is handled
      // here.
      // Resolve true once the server has *dispatched* the turn (202) — this is
      // the success/acceptance signal. A rejected submit (network/validation)
      // resolves false so the caller can roll back any queue bookkeeping.
      return submitPromise
        .then((res) => {
          if (!isRealSession) {
            options?.onNewSession?.(res.sessionId);
          }
          // The response carries the model resolved by the backend for this
          // dispatch, not the current sidebar selection. For a new session,
          // the callback above rekeys the temporary slice first; key the value
          // to the real session so an SSE-first rekey cannot create a ghost
          // temporary slice that later overwrites the live one.
          const targetSessionId = isRealSession ? sessionId : res.sessionId;
          const model = dispatchedModel(res);
          if (model) {
            dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId: targetSessionId, model });
          }
          if (rewindToken) clearPendingRewind(projectHost, sessionId);
          return true;
        })
        .catch(async (err) => {
          if (rewindToken) {
            // A busy TUI (503) committed nothing: the restore token is still
            // armed, so this is retryable, never a terminal state.
            if (err instanceof ApiError && err.status === 503) {
              reportActionErrorMessage("TUI is busy; your restore is still armed — try again in a moment.");
              dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
              return false;
            }
            const terminalRewindStatus =
              err instanceof ApiError &&
              (err.status === 404 || err.status === 409 || err.status === 410);
            if (terminalRewindStatus) {
              clearPendingRewind(projectHost, sessionId);
              reportActionErrorMessage("This restore is no longer valid because the conversation changed or it expired. Your draft is preserved; restore the message again.");
              dispatch({ type: "SET_ERROR", sessionId, error: "restore is no longer valid" });
              dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
              return false;
            }
            try {
              const state = await api.getRewind(sessionId, rewindToken, projectHost);
              if (state.status === "committed") {
                // The server committed the rewind but the response was lost.
                // The authoritative transcript event has already been sent.
                clearPendingRewind(projectHost, sessionId);
                reportActionErrorMessage("The restored message was accepted before the connection dropped.");
                dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
                return true;
              }
              if (state.status === "stale") {
                clearPendingRewind(projectHost, sessionId);
                reportActionErrorMessage("This restore is no longer valid because the conversation changed. Your draft is preserved; restore the message again.");
                dispatch({ type: "SET_ERROR", sessionId, error: "restore is no longer valid" });
                dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
                return false;
              }
            } catch (probe) {
              if (probe instanceof ApiError && (probe.status === 404 || probe.status === 409 || probe.status === 410)) {
                // The resume/reload state can no longer be consumed: the
                // conversation changed, it expired, or it was already used.
                // Keep the draft for the user, but drop the unusable capability.
                clearPendingRewind(projectHost, sessionId);
                reportActionErrorMessage("This restore is no longer valid because the conversation changed or it expired. Your draft is preserved; restore the message again.");
                dispatch({ type: "SET_ERROR", sessionId, error: "restore is no longer valid" });
                dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
                return false;
              }
            }
            reportActionError(err, "Send restored message");
            dispatch({ type: "SET_ERROR", sessionId, error: err?.message || "send failed" });
            dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
            return false;
          }
          // 409 = the session is paused on a permission/question ask the
          // server refused to step past. Recover the dialog from live state
          // so the user can resolve it (see hydratePendingAsks).
          if (err instanceof ApiError && err.status === 409) {
            void hydratePendingAsks();
          }
          dispatch({ type: "SET_ERROR", sessionId, error: err?.message || "send failed" });
          dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
          return false;
        });
    },
    [sessionId, dispatch, projectPath, projectHost, chatFolder, options?.onNewSession, stateRef, hydratePendingAsks],
  );

  // Stop: optimistically clears local streaming state and queues, then asks
  // the server to cancel the in-flight turn (Agent.Cancel). Queued messages
  // are preserved and auto-drain is suppressed until Resume, mirroring the
  // TUI's streamWasInterrupted behavior. The server's eventual turn_done or
  // turn_error becomes a no-op for UI state (already cleared) but still
  // syncs the persisted transcript.
  const stop = useCallback(() => {
    if (!sessionId) return;
    dispatch({ type: "INTERRUPT", sessionId });
    // A cancelled turn never emits turn_done/turn_error, so the skill/command
    // bar has to be dropped here or it would hang for the rest of the session.
    clearSessionActivity(sessionId);
    // Don't block UI on the cancel RPC; fire and forget. If the session is
    // a temp `new-*` id with no server session yet, skip the call.
    if (!sessionId.startsWith("new-")) {
      api.cancelSession(sessionId, projectHost).catch((err) => {
        console.warn("cancel session failed", err);
      });
    }
  }, [dispatch, sessionId, projectHost]);

  const resume = useCallback(() => {
    if (!sessionId) return;
    dispatch({ type: "SET_WAS_INTERRUPTED", sessionId, wasInterrupted: false });
  }, [dispatch, sessionId]);

  // Retry the last turn after a user Stop or an LLM-loop error: clear the stop
  // gate / error state, then ask the server to re-run the existing transcript
  // tail IN PLACE (POST /api/sessions/:id/retry). The server never appends a new
  // user row, so the user's message is not duplicated — see HandleRetrySession.
  // Mirrors the TUI's Ctrl+Y retry (model.retryLastLLMError). A draft (`new-*`)
  // tab has no server session and nothing to retry.
  const retryLastTurn = useCallback(async (): Promise<boolean> => {
    if (!sessionId || sessionId.startsWith("new-")) return false;
    dispatch({ type: "SET_WAS_INTERRUPTED", sessionId, wasInterrupted: false });
    // SET_ERROR(null) also clears the retryable `turnError` flag (see chatStore).
    dispatch({ type: "SET_ERROR", sessionId, error: null });
    dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
    try {
      const response = await api.retrySession(sessionId, projectHost, projectPath);
      const model = dispatchedModel(response);
      if (model) {
        dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId, model });
      }
      return true;
    } catch (err) {
      dispatch({
        type: "SET_ERROR",
        sessionId,
        error: err instanceof Error ? err.message : "retry failed",
      });
      dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
      return false;
    }
  }, [sessionId, dispatch, projectHost]);

  // Resolve a pending agent permission ask via the dedicated resolve endpoint
  // (NOT the config POST /api/permissions, which sets a tool rule).
  //
  // The dialog dismisses locally on dispatch, BEFORE the POST: the endpoint
  // now acknowledges with 202 as soon as the decision is recorded and runs the
  // approved tool + continuation in the background, but even that 202 can be
  // delayed (an unresponsive server, a slow network). Optimistic dismissal
  // matches the TUI (its modal closes the instant a choice is made) and makes
  // the dialog's own SSE frame a belt-and-braces signal rather than the only
  // one. A retryable failure (network, 5xx) re-hydrates the ask from the
  // server's live state so the user is not left without a dialog (the
  // continuation never ran). A 404/409 means the server no longer holds the
  // ask, so staying dismissed is correct.
  const resolvePermission = useCallback(
    async (
      requestId: string,
      decision: PermissionDecision,
      prefix?: string,
      password?: string,
    ): Promise<PermissionDecideResult> => {
      if (!sessionId) return { ok: false, error: "no active session" };
      dispatch({ type: "PERMISSION_RESOLVED", sessionId, requestId });
      try {
        const response = await api.resolvePermission(requestId, sessionId, decision, projectHost, prefix, password);
        const model = dispatchedModel(response);
        if (model) {
          dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId, model });
        }
        // Echo the decision into the transcript only after the server
        // confirmed it, so a failed resolve never leaves a false "denied" row.
        dispatch({ type: "PERMISSION_ANSWERED", sessionId, requestId, decision });
        return { ok: true };
      } catch (err) {
        console.error("Failed to resolve permission:", err);
        const message = err instanceof Error ? err.message : "permission resolve failed";
        const stale = err instanceof ApiError && (err.status === 404 || err.status === 409);
        if (!stale) {
          // Dismissed optimistically but the server never recorded it: recover
          // the live ask so the dialog reappears and the user can retry.
          void hydratePendingAsks();
        }
        dispatch({ type: "SET_ERROR", sessionId, error: message });
        return { ok: false, error: message };
      }
    },
    [dispatch, sessionId, projectHost, hydratePendingAsks],
  );

  // Submit answers to a pending agent question prompt. Mirrors the TUI's
  // submitQuestionAnswers: all answers go in one POST. The local echo (a
  // QUESTION_ANSWERED + QUESTION_RESOLVED dispatch) and the dialog dismissal
  // happen BEFORE the await: the endpoint acknowledges with 202 immediately
  // and runs the continuation in the background, so gating the visible result
  // on the response is what made the submit look hung. A retryable failure
  // re-hydrates the live ask so the user can retry (the continuation never
  // ran); a 404/409 means the server already moved past it, so staying
  // dismissed is correct.
  const submitQuestionAnswers = useCallback(
    async (requestId: string, answers: QuestionAnswerPayload[] | Record<string, unknown>) => {
      if (!sessionId) return false;
      // Echo the answers locally before dismissing the dialog so the chat
      // shows the questions + the selections that were sent to the LLM
      // immediately, without waiting for the continuation turn's snapshot
      // (see QUESTION_ANSWERED in chatStore). A ui ask's answers are a state
      // object, not a question list, so it has no echo: its result view
      // renders from the tool result once the continuation writes it.
      if (Array.isArray(answers)) {
        dispatch({ type: "QUESTION_ANSWERED", sessionId, requestId, answers });
      }
      dispatch({ type: "QUESTION_RESOLVED", sessionId, requestId });
      try {
        const response = await api.answerQuestion(requestId, sessionId, answers, projectHost);
        const model = dispatchedModel(response);
        if (model) {
          dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId, model });
        }
        return true;
      } catch (err) {
        console.error("Failed to answer question:", err);
        const stale = err instanceof ApiError && (err.status === 404 || err.status === 409);
        if (!stale) {
          void hydratePendingAsks();
        }
        dispatch({
          type: "SET_ERROR",
          sessionId,
          error: err instanceof Error ? err.message : "question answer failed",
        });
        return false;
      }
    },
    [dispatch, sessionId, projectHost, hydratePendingAsks],
  );

  // Explicitly dismiss a pending agent question without answering it. This is
  // the final server-side action behind the dialog's "Don't answer" button;
  // X and Escape use hideQuestion below and never call this endpoint.
  // Mirrors submitQuestionAnswers: only a confirmed success dismisses the
  // dialog. A 404/409 means the server no longer holds this ask (already
  // answered/dismissed elsewhere, or the agent was released) — retrying can
  // never succeed, so the dialog is dismissed locally instead of sticking.
  const cancelQuestion = useCallback(
    async (requestId: string): Promise<boolean> => {
      if (!sessionId) return false;
      // A reopened prompt exists only in this browser (the server already
      // dismissed it), so there is nothing to cancel server-side.
      if (pendingQuestion?.reopened && pendingQuestion.request_id === requestId) {
        dispatch({ type: "QUESTION_RESOLVED", sessionId, requestId });
        return true;
      }
      try {
        await api.cancelQuestion(requestId, sessionId, projectHost);
        dispatch({ type: "QUESTION_DISMISSED", sessionId, requestId });
        return true;
      } catch (err) {
        console.error("Failed to cancel question:", err);
        const stale = err instanceof ApiError && (err.status === 404 || err.status === 409);
        if (stale) {
          dispatch({ type: "QUESTION_RESOLVED", sessionId, requestId });
          return true;
        }
        dispatch({
          type: "SET_ERROR",
          sessionId,
          error: err instanceof Error ? err.message : "question cancel failed",
        });
        return false;
      }
    },
    [dispatch, sessionId, projectHost, pendingQuestion],
  );

  const hideQuestion = useCallback(
    (requestId: string) => {
      if (!sessionId) return;
      // Closing a reopened prompt clears it entirely: its transcript card then
      // shows the reopen button again, which is the way back to the question.
      if (pendingQuestion?.reopened && pendingQuestion.request_id === requestId) {
        dispatch({ type: "QUESTION_RESOLVED", sessionId, requestId });
        return;
      }
      dispatch({ type: "QUESTION_HIDE", sessionId, requestId });
    },
    [dispatch, sessionId, pendingQuestion],
  );

  const showQuestion = useCallback(
    (requestId: string) => {
      if (!sessionId) return;
      dispatch({ type: "QUESTION_SHOW", sessionId, requestId });
    },
    [dispatch, sessionId],
  );

  const hidePermission = useCallback(
    (requestId: string) => {
      if (!sessionId) return;
      dispatch({ type: "PERMISSION_HIDE", sessionId, requestId });
    },
    [dispatch, sessionId],
  );

  const showPermission = useCallback(
    (requestId: string) => {
      if (!sessionId) return;
      dispatch({ type: "PERMISSION_SHOW", sessionId, requestId });
    },
    [dispatch, sessionId],
  );

  // Execute a shell command directly (for ! prefix commands). A remote
  // project's command runs on its host through the host's own login shell;
  // `host` is omitted for local projects so the server keeps its local path.
  // The tab id is passed as `session` so a local command runs in the tab's
  // persistent shell, carrying env/aliases and cwd between commands; `cwd` in
  // the result is the directory the command actually ran in.
  const executeShell = useCallback(
    async (
      command: string,
    ): Promise<{ output: string; exitCode: number; error: string; cwd: string }> => {
      try {
        return await api.shellCommand(command, projectPath, projectHost, sessionId ?? undefined);
      } catch (err) {
        return {
          output: "",
          exitCode: 1,
          error:
            err instanceof Error ? err.message : "Failed to execute command",
          // No server response: report the directory the command would have run
          // in, so the client always has a cwd to show.
          cwd: projectPath ?? "",
        };
      }
    },
    [projectPath, projectHost, sessionId],
  );

  return {
    sendMessage,
    executeShell,
    stop,
    resume,
    retryLastTurn,
    wasInterrupted,
    turnError,
    resolvePermission,
    submitQuestionAnswers,
    cancelQuestion,
    hydratePendingAsks,
    projectHost,
    // isStreaming derives from the per-session turn state (Part 05): set
    // optimistically on 202 (SET_STREAMING), confirmed by turn_started
    // (turnActive), cleared by turn_done/turn_error or a rejected submit.
    isStreaming,
    hasConversation,
    pendingPermission,
    pendingQuestion,
    hiddenQuestionRequestId,
    hiddenPermissionRequestId,
    hidePermission,
    showPermission,
    askContext,
    // The composer's suggested-responses row. A narrow, shallow-compared
    // selector: it changes only when the agent proposes a new set.
    suggestions,
    // Consumed by the composer's "recent inputs" strip. Both are narrow
    // selectors: `transcriptScrolledUp` is a boolean that only flips when the
    // reader crosses the tail threshold, and `recentInputs` is shallow-compared
    // so streamed deltas never hand the composer a new array.
    transcriptScrolledUp,
    recentInputs,
    hideQuestion,
    showQuestion,
  };
}
