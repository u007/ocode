import { useState, useEffect, useLayoutEffect, useMemo, useCallback, useDeferredValue, useRef } from "react";
import { api } from "../../api/client";
import { useChatDispatch, useChatSelector, getSessionSlice } from "../../stores/chatStore";
import type { ModelInfo } from "../../api/types";
import { advisorModelId, advisorSelectionPayload, capProviderGroups, claudeCodeAdvisorModelInfos, CLAUDE_CODE_MAIN_SECTION_TITLE, CLAUDE_CODE_PROVIDER, CLAUDE_CODE_SECTION_TITLE, LOCAL_MODELS_PROVIDER, LOCAL_MODELS_UNCAPPED, partitionModelSections } from "./modelSelection";
import { reportActionError } from "../../lib/actionErrors";
import { finishUiTimingAfterPaint, markUiTiming } from "../../lib/debug/uiTiming";
import { setCompactConfig, summaryModelPatch } from "../../lib/compactConfig";
import { setSpeechSummaryConfig } from "../../lib/speechSummaryConfig";
import { useSpeechOptional } from "../Speech/SpeechProvider";
import { useListNavigation } from "../../hooks/useListNavigation";
import { Search, Check, Star, X, RefreshCw, Trash2 } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";

/** The single model-selection purpose this dialog is opened for. Each settings
 *  field opens the dialog for exactly one purpose — there are no tabs. */
export type ModelDialogTab = "main" | "small" | "advisor" | "recap" | "ocr" | "mask" | "commit" | "summary" | "speechsummary" | "permission" | "explorer" | "context" | "autocontinue" | "pulse";

const PURPOSE_TITLES: Record<ModelDialogTab, string> = {
  main: "Select Model",
  small: "Select Small Model",
  advisor: "Select Advisor Model",
  recap: "Select Recap Model",
  ocr: "Select OCR Model",
  mask: "Select Mask Model",
  commit: "Select Commit Message Model",
  summary: "Select Summary Model",
  speechsummary: "Select Speech Summary Model",
  permission: "Select Permission Model",
  explorer: "Select Explorer Model",
  context: "Select Context Model",
  autocontinue: "Select Auto-Continue Judge Model",
  pulse: "Select Assistant Model",
};

// Stable empty identity for the deferred first render: the navigation model must
// not expose ids for rows that are not mounted yet.
const NO_NAV_IDS: readonly string[] = [];

interface Props {
  open: boolean;
  onClose: () => void;
  /** The single field this dialog selects a model for. Defaults to "main". */
  purpose?: ModelDialogTab;
  /** Called when a form-owned purpose's model is picked (recap/ocr/mask/commit/summary).
   *  The owning form persists it via its own Save; the dialog never writes
   *  these itself (writing would bypass the form's other fields and desync it). */
  onPick?: (purpose: ModelDialogTab, modelId: string, model?: ModelInfo) => void;
  /** Current value for form-owned purposes, used to highlight the active model. */
  currentValues?: Partial<Record<ModelDialogTab, string>>;
  /** Active session id. When set, a "main" model pick is scoped to that
   *  session (persisted as a per-session override) instead of the global
   *  config model, so each chat tab keeps its own model. */
  sessionId?: string;
  /** SSH/WSL host of the session's project. When set, the model list and every
   *  session-scoped call go to that host's server (`/api/remote/<host>/…`) —
   *  a remote session's model registry and context live there, not locally.
   *  Resolved by the caller via `useSessionHost(sessionId)`. */
  host?: string;
}

const LM_STUDIO_OCR_PROVIDER = "LM Studio";

export default function ModelDialog({ open, onClose, purpose = "main", onPick, currentValues, sessionId, host }: Props) {
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [search, setSearch] = useState("");
  const searchInputRef = useRef<HTMLInputElement>(null);
  // Model id whose favorite toggle request is in flight; its star is disabled
  // until the response resyncs, so double-clicks can't race the shared file.
  const [pendingFavorite, setPendingFavorite] = useState<string | null>(null);
  // Model id whose "remove from recently used" request is in flight; its row
  // stays in place until the response resyncs, so double-clicks can't race.
  const [pendingRecent, setPendingRecent] = useState<string | null>(null);
  // True while the explicit Refresh action is fetching live provider lists.
  const [refreshing, setRefreshing] = useState(false);
  // "All providers" toggle (default off): off requests configured=true, so
  // only providers with credentials/config are listed. On requests the full
  // registry (~8k models). Reset to off each time the dialog opens.
  const [showAllProviders, setShowAllProviders] = useState(false);
  // Monotonic load token: a late cached/refresh response must not overwrite a
  // newer open (e.g. the dialog was closed and reopened for another purpose).
  const loadSeqRef = useRef(0);
  const [permissionModelState, setPermissionModelState] = useState("");
  const [explorerModelState, setExplorerModelState] = useState("");
  const [contextModelState, setContextModelState] = useState("");
  const [autoContinueModelState, setAutoContinueModelState] = useState("");
  // Compaction summary model. Unlike the session-scoped rows above, the compact
  // block is a persisted global config, so this only seeds the picker; the
  // sidebar row renders the authoritative value from its own fetch.
  const [summaryModelState, setSummaryModelState] = useState("");
  const [speechSummaryModelState, setSpeechSummaryModelState] = useState("");
  const activeModel = useChatSelector((s) => s.model);
  const smallModel = useChatSelector((s) => s.smallModel);
  const advisorModel = useChatSelector((s) => s.advisorModel);
  // The advisor model is PER CHAT. For a real session the server stamps that
  // chat's own model into its status snapshot (advisor_model), and a just-made
  // pick lives in the slice override until the snapshot confirms it. Falling
  // back to the global only makes sense when no real session is in scope —
  // that global is the default a NEW chat starts with, not this chat's value.
  const realSessionId =
    sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
  const sessionAdvisorModel = useChatSelector((s) => {
    if (!realSessionId) return "";
    const slice = getSessionSlice(s, realSessionId);
    return slice.advisorModel ?? slice.tuiStatus?.advisor_model ?? "";
  });
  const effectiveAdvisorModel = realSessionId
    ? sessionAdvisorModel
    : advisorModel || "";
  // Per-session main model used to highlight the active model in the picker
  // when a session is scoped. For a real session the status snapshot's
  // main_model (the server's effective model) wins; for a draft tab the
  // locally-picked SessionSlice.model is shown until the session exists.
  const sessionMainModel = useChatSelector((s) => {
    if (!sessionId) return "";
    const slice = getSessionSlice(s, sessionId);
    return slice.tuiStatus?.main_model || slice.model || "";
  });
  const dispatch = useChatDispatch();
  // The speech-summary config is owned at runtime by SpeechProvider (the speak
  // path reads it). Persist a pick through the provider when it is present so
  // the provider's copy updates immediately; fall back to the direct endpoint
  // when this dialog is mounted without one.
  const speech = useSpeechOptional();

  // Fire-and-forget persistence with VISIBLE failure reporting. This dialog
  // closes immediately on pick (handleSelect/handleClear end with onClose), so
  // a dialog-local error banner would unmount before the user could read it —
  // failures route to the app-wide ActionErrorToast instead. Without this a
  // rejected write (404/500) was console.error-only, leaving the picker looking
  // like it accepted a model that never took effect.
  const persist = (
    what: string,
    fn: () => Promise<unknown>,
    onError?: () => void,
  ) => {
    fn().catch((err) => {
      console.error(`${what} failed`, err);
      onError?.();
      reportActionError(err, what);
    });
  };

  // A failed optimistic session write clears only while it is still the
  // override, then reloads the authoritative value (skipping a newer pick).
  const rollbackSessionAdvisor = (sessionId: string, attemptedModel: string) => {
    dispatch({
      type: "ROLLBACK_SESSION_ADVISOR_CONFIG",
      sessionId,
      expectedModel: attemptedModel,
    });
    api.getAdvisor(host, sessionId)
      .then((res) => {
        dispatch({
          type: "HYDRATE_SESSION_ADVISOR_CONFIG",
          sessionId,
          model: advisorModelId(res.provider, res.model),
          checkpoints: res.checkpoints,
        });
      })
      .catch(console.error);
  };

  // Pass `host` only when present so a local call stays byte-identical — an
  // explicit trailing `undefined` would change every local request's arity.
  const hostArgs = useMemo<[] | [string]>(() => (host ? [host] : []), [host]);

  // Augment the registry list for the MAIN chat and advisor pickers (and the
  // permission, Security & Redaction (mask) and auto-continue judge purposes)
  // with the user's local/LM Studio models — mirroring the TUI's permission-model, redaction-model and
  // autocontinue-model pickers, which list enabled LocalModels. The permission
  // judge and auto-continue judge are typically local models, so they must be
  // selectable here. Shared by the initial cached load and the Refresh action.
  const withLocalModels = useCallback(
    async (base: ModelInfo[]): Promise<ModelInfo[]> => {
      if (purpose === "ocr") {
        // The OCR endpoint is LM Studio (localhost): list its live models,
        // mirroring the TUI OCR picker. The server names that backend "lmstudio".
        let resp;
        try {
          resp = await api.getOcrModels();
        } catch (err) {
          // The registry list still works without the OCR endpoint, so keep it and report why LM Studio is missing.
          console.error("load OCR models failed", err);
          reportActionError(err, "Loading LM Studio OCR models");
          return base;
        }
        const lmstudio = resp.backends.find((b) => b.name === "lmstudio");
        if (lmstudio?.error) {
          // The handler returns 200 with a per-backend error when the endpoint is
          // unreachable, so the catch above never sees it; surface it here.
          reportActionError(new Error(lmstudio.error), "Loading LM Studio OCR models");
          return base;
        }
        if (!lmstudio || lmstudio.models.length === 0) return base;
        const extra = lmstudio.models.map((m) => ({ name: m, model: m, provider: LM_STUDIO_OCR_PROVIDER, active: false }));
        return [...extra, ...base];
      }
      if (purpose === "main" || purpose === "advisor") {
        // Main: only a RUNNING local model is offered. The web pick has no
        // warm step (unlike the TUI's handleModelCmd), so a stopped pick would
        // rebuild the agent into a dead client; the server refuses it too.
        // Advisor: every enabled model, because AdvisorTool warms a local
        // advisor before building its client.
        const runningOnly = purpose === "main";
        try {
          // The host matters: a remote project's local models live on ITS
          // server, and a pick is sent there (the other calls in this dialog
          // thread hostArgs for the same reason).
          const resp = await api.listLocalModels(...hostArgs);
          const extra: ModelInfo[] = resp.models
            .filter((m) => m.registered && m.enabled && (!runningOnly || m.state === "ready"))
            .map((m) => ({ name: m.id, model: m.id, provider: LOCAL_MODELS_PROVIDER, active: false }));
          return extra.length > 0 ? [...base, ...extra] : base;
        } catch (err) {
          // The registry list still works without the local models, but a
          // swallowed failure would look like "no local models exist".
          console.error("load local models failed", err);
          reportActionError(err, "Loading local models");
          return base;
        }
      }
      if (purpose !== "mask" && purpose !== "permission" && purpose !== "autocontinue") {
        return base;
      }
      try {
        const local = await api.getLocalModelsConfig(...hostArgs);
        const extra: ModelInfo[] = Object.entries(local)
          .filter(([, v]) => v.enabled)
          .map(([id]) => ({ name: id, model: id, provider: LOCAL_MODELS_PROVIDER, active: false }));
        return extra.length > 0 ? [...base, ...extra] : base;
      } catch {
        return base;
      }
    },
    // `hostArgs` is REQUIRED here: the body reads it, and `purpose` does not
    // change when the session's host resolves (undefined → "devbox") or the
    // active tab switches. Without it useCallback returns the stale closure,
    // so `loadList` (which does depend on hostArgs) reruns and augments the
    // list from the LOCAL server — the permission/mask/auto-continue pickers
    // then silently omit the remote host's enabled local models.
    [purpose, hostArgs],
  );

  // Loads the model list (cached, or live-refreshed when `refresh` is set) and
  // augments it. `showAll` selects the full registry vs configured providers
  // only. Guarded by loadSeqRef so a late response from a previous open or
  // toggle cannot clobber newer state.
  const loadList = useCallback(
    async (opts: { refresh?: boolean; showAll: boolean }) => {
      const seq = ++loadSeqRef.current;
      const apiOpts: { refresh?: boolean; configured?: boolean } = {};
      if (opts.refresh) apiOpts.refresh = true;
      if (!opts.showAll) apiOpts.configured = true;
      let base: ModelInfo[];
      try {
        base = await api.listModels(apiOpts, ...hostArgs);
      } catch (err) {
        // A failed list leaves the picker blank — surface it, or the dialog
        // looks like the registry is simply empty (e.g. a remote session whose
        // request reached a server that does not know it).
        console.error("load models failed", err);
        reportActionError(err, "Loading the model list");
        return;
      }
      // Only the main and advisor pickers may offer the external harness.
      // Filter it before grouping so permission/small/recap pickers cannot
      // select a row they cannot run.
      const claudeCodePurpose = purpose === "main" || purpose === "advisor";
      const baseForPurpose = claudeCodePurpose
        ? base
        : base.filter((m) => m.provider !== CLAUDE_CODE_PROVIDER);
      const next = await withLocalModels(baseForPurpose);
      // The advisor picker prepends the Claude Code CLI section, mirroring the
      // TUI (prependClaudeCodeSection in internal/tui/picker.go): Prepended —
      // not appended — so the group renders first and is never the tail the
      // 500-row render cap trims. Purpose-scoped, so no other picker ever
      // offers a provider that only the advisor understands. The synthetic
      // rows are part of `models`, so search filters them like any other row.
      const rows =
        purpose === "advisor"
          ? [
              ...claudeCodeAdvisorModelInfos(),
              ...next.filter((m) => m.provider !== CLAUDE_CODE_PROVIDER),
            ]
          : next;
      if (loadSeqRef.current === seq) setModels(rows);
    },
    // `purpose` is REQUIRED: the Claude Code rows are prepended only for the
    // advisor picker, and a stale closure would leak (or omit) them.
    [purpose, hostArgs, withLocalModels],
  );

  // Explicit live refresh (web counterpart of the TUI picker's ctrl+r). Only
  // this path passes `refresh: true`, which makes the server fetch live
  // provider lists over the network and can take several seconds — never put
  // it on the open path.
  const refreshModels = useCallback(async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      await loadList({ refresh: true, showAll: showAllProviders });
    } catch (err) {
      console.error("refresh models failed", err);
      reportActionError(err, "Refreshing the model list");
    } finally {
      setRefreshing(false);
    }
  }, [refreshing, showAllProviders, loadList]);

  // Flip between configured-only and the full registry (no refetch of the
  // config fields, so search text is preserved). loadList's seq guard drops the
  // in-flight response from the previous mode. The state updater stays pure —
  // StrictMode double-invokes it, so the fetch must not live inside.
  const toggleShowAllProviders = useCallback(() => {
    const next = !showAllProviders;
    setShowAllProviders(next);
    loadList({ showAll: next }).catch(console.error);
  }, [showAllProviders, loadList]);

  useEffect(() => {
    if (!open) return;
    setSearch("");
    // Default off: every open starts from configured providers only.
    setShowAllProviders(false);
    // Late responses from a previous open (or from a Refresh) must not clobber
    // the current dialog state (loadList's seq guard).
    // Cached list first so the picker renders immediately. The registry can be
    // thousands of models and a live refresh takes seconds, so opening never
    // blocks on the network; the Refresh action below is the live path.
    // configured=true keeps only providers with credentials/config — the
    // hundreds of other registry providers are unusable noise.
    loadList({ showAll: false }).catch(console.error);
    api.getConfigModel(...hostArgs).then((res) => {
      dispatch({ type: "SET_MODEL", model: res.model });
    }).catch(console.error);
    api.getSmallModel(...hostArgs).then((res) => {
      dispatch({ type: "SET_SMALL_MODEL", model: res.model });
    }).catch(console.error);
    api.getAdvisor(host, realSessionId).then((res) => {
      if (realSessionId) {
        dispatch({
          type: "HYDRATE_SESSION_ADVISOR_CONFIG",
          sessionId: realSessionId,
          model: advisorModelId(res.provider, res.model),
          checkpoints: res.checkpoints,
        });
      } else {
        dispatch({ type: "SET_ADVISOR_MODEL", model: res.model });
      }
    }).catch(console.error);
    if (purpose === "permission") {
      api.getPermissionModel(...hostArgs).then((res) => {
        setPermissionModelState(res.model ?? "");
      }).catch(console.error);
    }
    if (purpose === "explorer" && !currentValues?.explorer) {
      api.getExplorerModel(...hostArgs).then((res) => {
        setExplorerModelState(res.model ?? "");
      }).catch(console.error);
    }
    if (purpose === "context" && !currentValues?.context) {
      api.getContextModel(...hostArgs).then((res) => {
        setContextModelState(res.model ?? "");
      }).catch(console.error);
    }
    if (purpose === "autocontinue" && !currentValues?.autocontinue) {
      api.getAutoContinue(undefined, ...hostArgs).then((res) => {
        setAutoContinueModelState(res.model ?? "");
      }).catch(console.error);
    }
    if (purpose === "speechsummary" && !currentValues?.speechsummary) {
      // Same rationale as the compact block below: a failed read leaves the
      // "no model / auto" state rather than blocking the list.
      api.getSpeechSummaryConfig(...hostArgs).then((cfg) => {
        setSpeechSummaryModelState(cfg?.model ?? "");
      }).catch(console.error);
    }
    if (purpose === "summary" && !currentValues?.summary) {
      // The compact block is a whole-config PUT, so a failure here is surfaced
      // by the caller's own error handling; keep the dialog usable and just
      // leave the "no model" state rather than blocking the list.
      api.getCompactConfig(...hostArgs).then((cfg) => {
        setSummaryModelState(cfg?.summary_model ?? "");
      }).catch(console.error);
    }
  }, [open, dispatch, purpose, currentValues?.explorer, currentValues?.context, currentValues?.autocontinue, currentValues?.summary, currentValues?.speechsummary, loadList, hostArgs]);

  // The input shows `search` immediately; the list follows `deferredSearch` so a
  // keystroke never blocks on filtering the full registry (~10k rows).
  const deferredSearch = useDeferredValue(search);
  // The rows mount one render after the dialog shell, at deferred priority, so
  // a reopen paints the dialog at once instead of blocking on ~540 rows.
  const listReady = useDeferredValue(open);
  // Debug timing for the open/close lag (lib/debug/uiTiming): commit, rows mounted, then painted.
  useLayoutEffect(() => {
    markUiTiming("commit");
    if (!open) finishUiTimingAfterPaint();
  }, [open]);
  useLayoutEffect(() => {
    if (!listReady) return;
    markUiTiming("rows");
    finishUiTimingAfterPaint();
  }, [listReady]);
  const filteredModels = useMemo(() => {
    const query = deferredSearch.toLowerCase();
    if (query === "") return models;
    return models.filter(
      (m) =>
        m.name.toLowerCase().includes(query) ||
        m.model.toLowerCase().includes(query) ||
        m.provider.toLowerCase().includes(query) ||
        (m.display_name ?? "").toLowerCase().includes(query),
    );
  }, [models, deferredSearch]);

  // Mirror the TUI model picker's section capability with one web convention:
  // every purpose that can use the shared registry renders Recently Used →
  // ★ Favorites → provider groups. The advisor deliberately keeps that web
  // order even though the TUI prepends Claude Code above the sections; here
  // Claude Code is the first provider group.
  //
  // 1. Sections: "model", "small-model", "recap-model", "permission-model",
  //    "redaction-model", "autocontinue-model", "image-model", and the advisor
  //    reuse openModelPicker. The dialog purposes mapping onto a sections-bearing
  //    kind are main/small/recap/permission/advisor/mask (commit has no TUI picker
  //    at all; summary and autocontinue are sidebar-owned and group with the
  //    sections bearers — see supportsSections; image-model lives in
  //    ImageGenForm).
  // 2. The favorite TOGGLE (star): the ctrl+f handler only acts on
  //    "model" / "permission-model" / "image-model", so the star is offered
  //    on main + permission here.
  const supportsSections =
    purpose === "main" ||
    purpose === "advisor" ||
    purpose === "small" ||
    purpose === "recap" ||
    purpose === "permission" ||
    purpose === "mask" ||
    purpose === "explorer" ||
    purpose === "context" ||
    // TUI's autocontinue-model picker reuses openModelPicker (recents +
    // favorites sections render; the ctrl+f star does not act on it).
    purpose === "autocontinue" ||
    // The TUI has NO summary-model picker at all, so there is no TUI behaviour
    // to mirror here. Since the CoworkSidebar row started owning this purpose
    // it behaves like every other sidebar-owned picker (autocontinue included):
    // the sections-bearing layout, minus the favorite star, which the TUI's
    // ctrl+f handler also never acts on for a non-"model" kind.
    purpose === "summary" ||
    // Speech summary is sidebar-owned for the same reason: the TUI has no
    // speech-summary picker, so there is no TUI behaviour to mirror.
    purpose === "speechsummary";
  const supportsFavoriteToggle = purpose === "main" || purpose === "permission";
  // Derived lists are memoised on the filtered list: the navigation memo below
  // keys on `cappedProviders` and `sections`, so unstable objects here would
  // rebuild the nav rows and re-render the list on every arrow-key move.
  const sections = useMemo(
    () => (supportsSections ? partitionModelSections(filteredModels) : null),
    [supportsSections, filteredModels],
  );
  // Flat provider grouping for purposes without favorites sections. Must NOT
  // reuse partitionModelSections here: that dedupes recent/favorite models
  // out of the provider groups, which would make them invisible when the
  // sections aren't rendered. Every model stays reachable.
  const groupedModels = useMemo(
    () =>
      filteredModels.reduce((acc, m) => {
        const provider = m.provider || "Other";
        (acc[provider] ??= []).push(m);
        return acc;
      }, {} as Record<string, ModelInfo[]>),
    [filteredModels],
  );
  // Mounting every provider row makes the dialog's first paint slow on the
  // full registry (~8k models). Cap the unfiltered render and point at the
  // search box; search filters the full list, so nothing becomes unreachable.
  // The client-appended Local Models group is exempt: those rows are the
  // typically-local judge models, and must not be pushed out by a large
  // configured registry.
  const cappedProviders = useMemo(
    () =>
      capProviderGroups(
        sections ? sections.providers : groupedModels,
        undefined,
        LOCAL_MODELS_UNCAPPED,
      ),
    [sections, groupedModels],
  );

  // Navigation identity follows rendered order, not just ModelInfo.name: a
  // recent/favorite model can also be present in a provider group in a
  // future/alternate registry ordering. Section-qualified ids keep those rows
  // independent without changing the existing section/row-cap behavior.
  const modelNavRows = useMemo(() => {
    const rows: Array<{ id: string; section: string; model: ModelInfo }> = [];
    if (sections) {
      for (const model of sections.recents) {
        rows.push({ id: `recents:${model.name}`, section: "recents", model });
      }
      for (const model of sections.favorites) {
        rows.push({ id: `favorites:${model.name}`, section: "favorites", model });
      }
    }
    for (const [provider, providerModels] of Object.entries(cappedProviders.groups)) {
      for (const model of providerModels) {
        rows.push({ id: `${provider}:${model.name}`, section: provider, model });
      }
    }
    return rows;
  }, [cappedProviders, sections]);
  const modelNavIndex = useMemo(
    () => new Map(modelNavRows.map((row, index) => [row.id, index])),
    [modelNavRows],
  );
  const modelNavIds = useMemo(() => modelNavRows.map((row) => row.id), [modelNavRows]);

  const getCurrentModel = () => {
    switch (purpose) {
      case "small":
        return smallModel;
      case "advisor":
        return effectiveAdvisorModel;
      case "permission":
        return currentValues?.permission ?? permissionModelState;
      case "explorer":
        return currentValues?.explorer ?? explorerModelState;
      case "context":
        return currentValues?.context ?? contextModelState;
      case "autocontinue":
        return currentValues?.autocontinue ?? autoContinueModelState;
      case "summary":
        return currentValues?.summary ?? summaryModelState;
      case "speechsummary":
        return currentValues?.speechsummary ?? speechSummaryModelState;
      default:
        // "main": when a session is scoped, highlight that session's own
        // effective model (from its per-session status snapshot) rather than
        // the global config model.
        return currentValues?.[purpose] ?? (sessionId ? sessionMainModel : activeModel);
    }
  };

  const handleSelect = (selectedModel: ModelInfo) => {
    const modelId = selectedModel.name;
    switch (purpose) {
      case "small":
        dispatch({ type: "SET_SMALL_MODEL", model: modelId });
        persist("Changing the small model", () => api.setSmallModel(modelId, ...hostArgs));
        break;
      case "advisor":
        {
          const selection = advisorSelectionPayload(selectedModel);
          const claudeCode = selectedModel.provider === CLAUDE_CODE_PROVIDER;
          onPick?.(purpose, selection.model, selectedModel);
          // Mirror the TUI (`/advisor <provider/model>` → SaveAdvisorModel):
          // the Claude Code CLI backend is ON exactly when the picked provider
          // is the claude-code sentinel. Deriving it from the pick — rather
          // than carrying the previous toggle through — is what makes the
          // picker's "Claude Code (Read-Only CLI)" rows self-contained, and
          // prevents claude_code from staying true after a registry pick (the
          // advisor would otherwise shell out to `claude -p --model <non-claude
          // -model>` instead of calling the picked provider's API).
          if (realSessionId) {
            // This chat's own advisor model. The server pins it to the session
            // and pushes a session-tagged status snapshot, so no other chat
            // moves — the same scoping the main-model pick uses.
            const optimisticModel = advisorModelId(
              selection.provider,
              selection.model,
            );
            dispatch({
              type: "SET_SESSION_ADVISOR_CONFIG",
              sessionId: realSessionId,
              // Qualified id: the server's session snapshot carries
              // "provider/model", and SET_TUI_STATUS confirms by equality.
              model: optimisticModel,
            });
            persist(
              "Changing this session's advisor model",
              () =>
                api.setAdvisorFull(
                  { ...selection, claude_code: claudeCode },
                  host,
                  realSessionId,
                ),
              () => rollbackSessionAdvisor(realSessionId, optimisticModel),
            );
            break;
          }
          // Draft tab or no session: move the default that NEW chats start
          // with. Existing chats keep their own pinned model.
          dispatch({ type: "SET_ADVISOR_MODEL", model: selection.model });
          persist("Changing the default advisor model", () =>
            api.setAdvisorFull({ ...selection, claude_code: claudeCode }, host),
          );
        }
        break;
      case "main": {
        // A main-model pick on a real session is scoped to that session ONLY.
        // Every session without an override resolves through
        // effectiveSessionModel → cfg.Model, so also writing the global
        // default here made the pick show up on every existing chat across
        // every project. The global default moves only from a draft tab or
        // when no session is in context.
        if (sessionId && sessionId.startsWith("new-")) {
          // Draft tab — the session doesn't exist server-side yet. Keep the
          // pick local to this tab's slice; the first message sends it as the
          // request model, and the server persists it with the transcript.
          dispatch({ type: "SET_SESSION_MODEL", sessionId, model: modelId });
        } else if (sessionId) {
          // Scope the pick to this session too: persist a per-session override
          // and let the server's session-tagged status broadcast update this
          // tab's sidebar. No optimistic local write: SET_TUI_STATUS replaces
          // the whole snapshot, and the authoritative push from
          // pushSessionStatusSnapshot lands on the same tab within one frame.
          api.setSessionModel(sessionId, modelId, ...hostArgs).catch((err) => {
            console.error("set session model failed", err);
            reportActionError(err, "Changing this session's model");
            // On failure, refetch this session's status so the sidebar shows
            // the model actually in effect rather than a stale value.
            api
              .getSessionStatus(sessionId, ...hostArgs)
              .then((st) => dispatch({ type: "SET_TUI_STATUS", sessionId, status: st }))
              .catch(console.error);
          });
          break;
        }
        // Draft tab or no session: move the global default so the next new
        // session starts on it. Routed to the session's host so a remote
        // project's new sessions pick it up from that host's config.
        dispatch({ type: "SET_MODEL", model: modelId });
        persist("Changing the default model", () => api.setConfigModel(modelId, ...hostArgs));
        break;
      }
      case "permission":
        onPick?.(purpose, modelId, selectedModel);
        // If no form owns this pick (sidebar direct trigger), persist directly.
        if (!onPick) {
          persist("Changing the permission model", () => api.setPermissionModel(modelId, ...hostArgs));
        }
        break;
      case "explorer":
        onPick?.(purpose, modelId, selectedModel);
        if (!onPick) {
          setExplorerModelState(modelId);
          persist("Changing the explorer model", () => api.setExplorerModel(modelId, ...hostArgs));
        }
        break;
      case "context":
        onPick?.(purpose, modelId, selectedModel);
        if (!onPick) {
          setContextModelState(modelId);
          persist("Changing the context model", () => api.setContextModel(modelId, ...hostArgs));
        }
        break;
      case "autocontinue":
        onPick?.(purpose, modelId, selectedModel);
        if (!onPick) {
          // No form owns this pick (sidebar direct trigger): persist the judge
          // model directly. Leave the on/off gate untouched — mirroring the
          // TUI's `/autocontinue model <name>`, which never toggles the gate.
          setAutoContinueModelState(modelId);
          persist("Changing the auto-continue model", () => api.setAutoContinue({ model: modelId }, undefined, ...hostArgs));
        }
        break;
      case "speechsummary":
        // Sidebar-owned: no owning form, so the dialog persists the pick
        // itself. Only `model` is sent, so the on/off gate the sidebar row owns
        // survives the write.
        onPick?.(purpose, modelId, selectedModel);
        if (!onPick) {
          setSpeechSummaryModelState(modelId);
          persist("Changing the speech summary model", () =>
            speech ? speech.setSummaryModel(modelId) : setSpeechSummaryConfig({ model: modelId }, host),
          );
        }
        break;
      case "summary":
        onPick?.(purpose, modelId, selectedModel);
        if (!onPick) {
          // Sidebar direct trigger: persist just these two keys — the endpoint
          // merges them onto the block read fresh from disk, so the compaction
          // tuning the Settings form owns survives. summary_provider is cleared
          // alongside the model (summaryModelPatch) because an explicit
          // provider outranks the model id's own prefix server-side, so a stale
          // one would keep routing summaries at the old backend.
          setSummaryModelState(modelId);
          persist("Changing the summary model", () =>
            setCompactConfig(summaryModelPatch(modelId), host),
          );
        }
        break;
      default:
        // Form-owned purpose (recap/ocr/mask/commit, and the Pulse assistant's
        // drawer, which persists through api.setPulseModel): hand the pick to
        // the owning form, which persists it via its own Save.
        onPick?.(purpose, modelId, selectedModel);
        break;
    }
    onClose();
  };

  // Gate the ids with the rows: while `listReady` is false the DOM has no rows,
  // so a nav model that could focus one would silently lose the focus request.
  const navIds = listReady ? modelNavIds : NO_NAV_IDS;
  const modelNavigation = useListNavigation({
    itemIds: navIds,
    onActivate: (index) => {
      const row = modelNavRows[index];
      if (row) handleSelect(row.model);
    },
    inputRef: searchInputRef,
    resetKey: `${open}|${purpose}|${showAllProviders}|${sessionId ?? ""}|${host ?? ""}`,
  });

  // Star toggle — the web/desktop counterpart of the TUI picker's ctrl+f.
  // Optimistically flips the row, then resyncs every star from the canonical
  // favorites list the endpoint returns; reverts on failure.
  const toggleFavorite = async (m: ModelInfo) => {
    if (pendingFavorite) return;
    const next = !m.favorite;
    setPendingFavorite(m.name);
    // Optimistic flip; resync every star from the canonical favorites list
    // the endpoint returns, and revert to the pre-click state on failure.
    setModels((prev) =>
      prev.map((x) => (x.name === m.name ? { ...x, favorite: next } : x)),
    );
    try {
      const res = await api.setModelFavorite(m.name, next, ...hostArgs);
      const favSet = new Set(res.favorites);
      setModels((prev) => prev.map((x) => ({ ...x, favorite: favSet.has(x.name) })));
    } catch (err) {
      console.error(err);
      setModels((prev) =>
        prev.map((x) =>
          x.name === m.name ? { ...x, favorite: m.favorite ?? false } : x,
        ),
      );
    } finally {
      setPendingFavorite(null);
    }
  };

  // Remove a model from the Recently Used list (web/desktop counterpart of the
  // TUI picker only offering recents as a read-only section). Optimistically
  // drops the row from the section, then resyncs the recent flags from the
  // canonical recents list the endpoint returns; reverts on failure.
  const removeFromRecents = async (m: ModelInfo) => {
    if (pendingRecent) return;
    setPendingRecent(m.name);
    // Optimistic removal: the row leaves the Recently Used section immediately.
    setModels((prev) =>
      prev.map((x) => (x.name === m.name ? { ...x, recent: false } : x)),
    );
    try {
      const res = await api.removeModelRecent(m.name, ...hostArgs);
      const recentsSet = new Set(res.recents);
      setModels((prev) =>
        prev.map((x) => ({ ...x, recent: recentsSet.has(x.name) })),
      );
    } catch (err) {
      console.error(err);
      setModels((prev) =>
        prev.map((x) =>
          x.name === m.name ? { ...x, recent: m.recent ?? false } : x,
        ),
      );
      reportActionError(err, "Removing from recently used");
    } finally {
      setPendingRecent(null);
    }
  };

  const handleClear = () => {
    switch (purpose) {
      case "small":
        dispatch({ type: "SET_SMALL_MODEL", model: "" });
        persist("Clearing the small model", () => api.setSmallModel("auto", ...hostArgs));
        break;
      case "advisor": {
        onPick?.(purpose, "");
        // Clearing provider too makes the server derive claude_code=false, so
        // "not set" really reverts to the built-in default advisor (deepseek)
        // rather than silently staying on the Claude Code CLI backend with its
        // own default model. Mirrors the TUI's `/advisor default` reset.
        if (realSessionId) {
          dispatch({
            type: "SET_SESSION_ADVISOR_CONFIG",
            sessionId: realSessionId,
            model: "",
          });
          persist(
            "Clearing this session's advisor model",
            () =>
              api.setAdvisorFull(
                { model: "", provider: "", claude_code: false },
                host,
                realSessionId,
              ),
            () => rollbackSessionAdvisor(realSessionId, ""),
          );
          break;
        }
        dispatch({ type: "SET_ADVISOR_MODEL", model: "" });
        persist("Clearing the advisor model", () => api.setAdvisorFull({ model: "", provider: "" }, ...hostArgs));
        break;
      }
      case "main":
        if (sessionId && sessionId.startsWith("new-")) {
          dispatch({ type: "SET_SESSION_MODEL", sessionId, model: undefined });
        } else if (sessionId) {
          api.clearSessionModel(sessionId, ...hostArgs).catch((err) => {
            console.error("clear session model failed", err);
            reportActionError(err, "Clearing this session's model");
            api
              .getSessionStatus(sessionId, ...hostArgs)
              .then((st) => dispatch({ type: "SET_TUI_STATUS", sessionId, status: st }))
              .catch(console.error);
          });
        } else {
          dispatch({ type: "SET_MODEL", model: "" });
          persist("Clearing the model", () => api.setConfigModel("", ...hostArgs));
        }
        break;
      case "permission":
        onPick?.(purpose, "");
        if (!onPick) {
          persist("Clearing the permission model", () => api.setPermissionModel("", ...hostArgs));
        }
        break;
      case "explorer":
        onPick?.(purpose, "");
        if (!onPick) {
          setExplorerModelState("");
          persist("Clearing the explorer model", () => api.setExplorerModel("auto", ...hostArgs));
        }
        break;
      case "context":
        onPick?.(purpose, "");
        if (!onPick) {
          setContextModelState("");
          persist("Clearing the context model", () => api.setContextModel("auto", ...hostArgs));
        }
        break;
      case "autocontinue":
        onPick?.(purpose, "");
        if (!onPick) {
          // Clear = judge model cleared, gate untouched (TUI parity: "auto"/
          // "none" clears the model, meaning StepLimitHit-only resumes).
          setAutoContinueModelState("");
          persist("Clearing the auto-continue model", () => api.setAutoContinue({ clear: true }, undefined, ...hostArgs));
        }
        break;
      case "speechsummary":
        // Clear = back to the auto fallback (small model, then main). An
        // explicit empty string, not an absent key: JSON.stringify would drop
        // undefined and the stored model would survive the write.
        onPick?.(purpose, "");
        if (!onPick) {
          setSpeechSummaryModelState("");
          persist("Clearing the speech summary model", () =>
            speech ? speech.setSummaryModel("") : setSpeechSummaryConfig({ model: "" }, host),
          );
        }
        break;
      case "summary":
        onPick?.(purpose, "");
        if (!onPick) {
          // Clear = back to the auto fallback (small model when its gate is on,
          // else the main model). summary_provider is cleared too: a provider
          // with no model would otherwise be joined onto the main model's name.
          setSummaryModelState("");
          persist("Clearing the summary model", () =>
            setCompactConfig(summaryModelPatch(""), host),
          );
        }
        break;
      default:
        // Form-owned purpose: hand empty string to the owning form.
        onPick?.(purpose, "");
        break;
    }
    onClose();
  };

  // One model row: the select button plus, on favorites-toggle purposes
  // (main/permission — the TUI kinds whose ctrl+f handler acts), the favorite
  // star. The star is a sibling of the select button — clicking it toggles
  // the favorite without selecting the model, mirroring ctrl+f in the TUI.
  // `withProvider` mirrors the TUI's modelPickerLabel(id) which shows the full
  // "provider/model" id in the Recently Used / Favorites sections where there
  // is no per-provider header to disambiguate.
  const renderRow = (m: ModelInfo, section: string, opts?: { withProvider?: boolean }) => {
    const navIndex = modelNavIndex.get(`${section}:${m.name}`) ?? -1;
    const navProps = navIndex >= 0 ? modelNavigation.getItemProps(navIndex) : null;
    // Advisor: a real session compares the qualified id derived exactly as
    // the pick writes it; the process default / draft store keeps the bare
    // model name (matches m.model).
    const currentModel = getCurrentModel();
    const rowSelection =
      purpose === "advisor" ? advisorSelectionPayload(m) : null;
    const advisorId = rowSelection
      ? advisorModelId(rowSelection.provider, rowSelection.model)
      : "";
    const selected =
      (purpose === "advisor"
        ? realSessionId
          ? currentModel === advisorId
          : currentModel === m.model
        : currentModel === m.name) || m.active;
    // Only canonical "provider/model" ids can enter the shared favorites
    // state (the server validates the same way); pseudo-rows like the
    // locally-added LM Studio entries never show a star.
    const canFavorite = supportsFavoriteToggle && m.name.includes("/");
    const withProvider = opts?.withProvider ?? false;
    const baseLabel = withProvider ? m.name : m.model;
    // Match TUI display-name decoration but keep the provider prefix when
    // withProvider is true. Guard against display_name that is just the bare
    // model or the full id restated.
    const label =
      m.display_name && m.display_name !== m.model && m.display_name !== m.name
        ? `${m.display_name} (${baseLabel})`
        : baseLabel;
    const isRecent = section === "recents";
    // Only canonical "provider/model" ids can be removed from recents (the
    // server validates the same way); pseudo-rows like locally-added LM Studio
    // entries never show the option. Advisor history is shared read-only.
    const canRemove = isRecent && m.name.includes("/") && purpose !== "advisor";

    // Only a removable recents row gets a Radix ContextMenu. Wrapping all ~540
    // rows mounted a menu root per row and made open and close visibly slow.
    const row = (
          <div
            key={m.name}
            className="flex items-start gap-1"
            // Same as the ContextMenu trigger: no native menu on a model row.
            onContextMenu={canRemove ? undefined : (e) => e.preventDefault()}
          >
            <button
              {...(navProps ?? {})}
              type="button"
              onClick={() => handleSelect(m)}
          className={`w-full min-w-0 flex items-start justify-between gap-2 px-3 py-2 rounded-md text-sm text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background ${
            selected ? "bg-blue-600/20 text-blue-400" : "text-foreground hover:bg-muted"
          } ${navIndex >= 0 && modelNavigation.isActive(navIndex) ? "ring-2 ring-inset ring-blue-400" : ""}`}
        >
          <span className="min-w-0 flex-1 whitespace-normal break-words [overflow-wrap:anywhere]">
            {label}
          </span>
          {(m.has_model_prompt || m.has_kaizen) && (
            <span
              title={
                (m.has_model_prompt ? "Custom model prompt (OCODE.md) active" : "") +
                (m.has_model_prompt && m.has_kaizen ? " + " : "") +
                (m.has_kaizen ? "Kaizen conduct directives active" : "")
              }
              className="mt-0.5 shrink-0 rounded border border-blue-400/40 bg-blue-500/10 px-1 py-0 text-[10px] leading-4 text-blue-400"
            >
              tuned
            </span>
          )}
          {selected && <Check className="mt-0.5 h-4 w-4 shrink-0 text-blue-400" />}
        </button>
        {canFavorite && (
          <button
            onClick={() => toggleFavorite(m)}
            disabled={pendingFavorite === m.name}
            aria-label={m.favorite ? `Unfavorite ${m.name}` : `Favorite ${m.name}`}
            title={m.favorite ? "Remove from favorites" : "Add to favorites"}
            className={`mt-1.5 shrink-0 p-1 rounded-md transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring ${
              m.favorite
                ? "text-yellow-400 hover:text-yellow-300"
                : "text-muted-foreground/50 hover:text-yellow-400"
            }`}
          >
            <Star className="h-4 w-4" fill={m.favorite ? "currentColor" : "none"} />
          </button>
        )}
          </div>
    );
    if (!canRemove) return row;
    return (
      <ContextMenu key={m.name}>
        <ContextMenuTrigger asChild>{row}</ContextMenuTrigger>
        <ContextMenuContent>
          <ContextMenuItem
            onClick={() => removeFromRecents(m)}
            disabled={pendingRecent === m.name}
          >
            <Trash2 className="mr-2 h-4 w-4 shrink-0" />
            Remove from recently used
          </ContextMenuItem>
        </ContextMenuContent>
      </ContextMenu>
    );
  };

  return (
    <Dialog open={open} onOpenChange={(isOpen) => !isOpen && onClose()}>
      <DialogContent
        className="sm:max-w-2xl bg-card border-border"
        onKeyDown={modelNavigation.onKeyDown}
      >
        <DialogHeader>
          <DialogTitle className="text-foreground">{PURPOSE_TITLES[purpose]}</DialogTitle>
        </DialogHeader>

        {/* Search + live refresh. The list opens from the cached registry
            instantly; Refresh fetches live provider lists (TUI ctrl+r). */}
        <div className="flex items-center gap-2">
          <div className="relative flex-1">
            <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 h-4 w-4 text-muted-foreground" />
            <input
              type="text"
              placeholder="Search models..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              ref={searchInputRef}
              className="w-full pl-10 pr-4 py-2 bg-muted border border-border rounded-md text-sm text-foreground placeholder-muted-foreground focus:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
              autoFocus
            />
          </div>
          <button
            type="button"
            onClick={refreshModels}
            disabled={refreshing}
            aria-label="Refresh model list"
            title="Fetch live provider model lists (may take a few seconds)"
            className="shrink-0 flex items-center gap-1.5 px-3 py-2 rounded-md text-sm text-muted-foreground hover:text-foreground hover:bg-muted transition-colors disabled:opacity-60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <RefreshCw className={`h-4 w-4 ${refreshing ? "animate-spin" : ""}`} />
            {refreshing ? "Refreshing" : "Refresh"}
          </button>
        </div>

        {/* Default off: only providers with credentials/config are listed. On
            fetches the full registry (~8k models), which is what makes the
            default list fast. Reset to off on every open. */}
        <label className="flex items-center gap-2 text-xs text-muted-foreground select-none cursor-pointer">
          <input
            type="checkbox"
            checked={showAllProviders}
            onChange={toggleShowAllProviders}
            aria-label="Show all providers"
            className="h-3.5 w-3.5 accent-blue-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          />
          All providers (including unconfigured)
        </label>

        {/* Clear button */}
        <button
          onClick={handleClear}
          className="w-full flex items-center justify-center gap-2 px-3 py-2 rounded-md text-sm text-muted-foreground hover:text-foreground hover:bg-muted transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
        >
          <X className="h-4 w-4" />
          Clear (not set)
        </button>

        {/* Model list — for section-bearing purposes: Recently Used,
            ★ Favorites, then provider groups, mirroring the web picker
            convention. Others: provider groups. */}
        <div className="max-h-96 overflow-y-auto">
          {listReady && (<>
          {sections && sections.recents.length > 0 && (
            <div className="mb-4">
              <div className="px-2 py-1 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                Recently Used
              </div>
              {sections.recents.map((m) => renderRow(m, "recents", { withProvider: true }))}
            </div>
          )}
          {sections && sections.favorites.length > 0 && (
            <div className="mb-4">
              <div className="px-2 py-1 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                ★ Favorites
              </div>
              {sections.favorites.map((m) => renderRow(m, "favorites", { withProvider: true }))}
            </div>
          )}
          {Object.entries(cappedProviders.groups).map(([provider, providerModels]) => (
            <div key={provider} className="mb-4">
              <div className="px-2 py-1 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                {provider === CLAUDE_CODE_PROVIDER
                  ? purpose === "advisor" ? CLAUDE_CODE_SECTION_TITLE : CLAUDE_CODE_MAIN_SECTION_TITLE
                  : provider}
              </div>
              {providerModels.map((m) =>
                // The Claude Code rows show the full "claude-code/<model>" id,
                // exactly as the TUI's section does (there is no real registry
                // provider header to disambiguate them).
                renderRow(m, provider, provider === CLAUDE_CODE_PROVIDER ? { withProvider: true } : undefined),
              )}
            </div>
          ))}
          {cappedProviders.hidden > 0 && (
            <div className="px-3 py-2 text-xs text-muted-foreground">
              {cappedProviders.hidden.toLocaleString()} more models not shown — type to refine your search.
            </div>
          )}
          {filteredModels.length === 0 && (
            <div className="text-center py-8 text-muted-foreground text-sm">
              No models found
            </div>
          )}
          </>)}
        </div>
      </DialogContent>
    </Dialog>
  );
}
