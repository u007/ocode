export interface ToolCall {
  id: string;
  type?: string;
  function: { name: string; arguments: string };
}

/** An image attached to a transcript message: a tool result's screenshot, or a
 *  user attachment. `data` is bare base64 (no data: prefix). */
export interface MessageImage {
  mime_type: string;
  data: string;
  path?: string;
}

/** An MCP tool whose result the host renders as an MCP Apps widget. Set on a
 *  `tool` message (and the live `tool_result` event) when the tool declared a
 *  `ui://` resource. `result` is the raw CallToolResult of that call. */
export interface McpAppRef {
  server: string;
  tool: string;
  resource_uri: string;
  result?: unknown;
}

/** Body of GET /api/sessions/{id}/mcp-app/resource: the widget's HTML and the
 *  CSP domains it may reach. */
export interface McpAppResource {
  html: string;
  csp?: { connectDomains?: string[]; resourceDomains?: string[] };
  prefers_border?: boolean;
}

export interface Message {
  role: "user" | "assistant" | "system" | "tool";
  content: string;
  tool_calls?: ToolCall[];
  tool_call_id?: string;
  /** Images the tool result carried for a vision model (e.g. a browser
   *  screenshot). Serialised from agent.Message.Images. */
  images?: MessageImage[];
  /** MCP Apps widget metadata for a tool result (see McpAppRef). */
  mcp_app?: McpAppRef;
  reasoning_content?: string;
  /** Display-only notice persisted with the transcript. Never sent to a model. */
  notice?: string;
  /** Durable per-session sequence stamped on user-role messages by the
   *  server, identical on the persisted copy and the `user_message` SSE echo.
   *  Dedup identity for the snapshot-before-SSE race; absent/0 on legacy
   *  messages, which are never deduplicated. */
  user_seq?: number;
  /** Wall-clock duration of the tool call, stamped by the agent on the
   *  tool-result message. UI-only; providers never see it. Absent on
   *  legacy transcripts and on calls that never ran. */
  tool_duration_ms?: number;
  /** The follow-up options the agent proposed at the end of this reply.
   *  The raw machine-readable block is stripped from `content` server-side, so
   *  the transcript shows only the human-readable reply. */
  suggestions?: string[];
}

export type PendingRewindStatus = "armed" | "committed" | "stale";

/** Client-safe durable rewind resource returned by prepare/status. */
export interface PendingRewind {
  token: string;
  session_id: string;
  status: PendingRewindStatus;
  expires_at: string;
  target_index: number;
  user_seq?: number;
  committed_user_seq: number;
}

export interface PreparePendingRewindRequest {
  targetIndex: number;
  targetContent: string;
  userSeq?: number;
}

// A part of the in-progress turn, streamed live before the authoritative
// snapshot lands at turn_done. Ordered as produced by the agent.
export type LivePart =
  | { kind: "thinking"; text: string }
  | { kind: "text"; text: string }
  | {
      kind: "tool";
      tool: string;
      /** The model's tool-call id, used to pair streamed output and the final
       *  result with this bubble. Absent on legacy events, which fall back to
       *  positional matching. */
      callId?: string;
      command?: string;
      /** Incremental output received while the tool is still running. Progress
       *  only — `output` carries the authoritative result. */
      stream?: string;
      output?: string;
      /** Client clock at the tool_start frame, for the live elapsed tick. */
      startedAt?: number;
      /** Wall-clock duration reported by the agent (tool_result frame), or
       *  measured client-side when the frame omits it. */
      durationMs?: number;
      /** MCP Apps widget metadata, from the `tool_result` event. */
      mcpApp?: McpAppRef;
    }
  | { kind: "status"; text: string }
  /** A user message injected mid-turn (queued input). It sits in the live
   *  buffer, not `messages`, so it renders AFTER the assistant parts that
   *  were produced before it; the turn-end snapshot supersedes it. */
  | { kind: "user"; content: string; user_seq?: number }
  /** A transient, informational notice (e.g. "Discovered: …" / "Indexing: …"
   *  mirrored from the TUI's discovery notices). Not LLM output and not
   *  persisted — cleared with the rest of the live buffer at the turn
   *  boundary. */
  | { kind: "notice"; text: string };

export interface ChatRequest {
  content: string;
  sessionId?: string;
  model?: string;
  rewindToken?: string;
  async?: boolean;
}

export interface ChatResponse {
  content: string;
  sessionId: string;
  /** Backend-resolved model used for this accepted dispatch. */
  model: string;
}

export interface SessionInfo {
  id: string;
  title: string;
  created_at: string;
  updated_at: string;
  /** Checkout root this session belongs to, on a project session row. Absent
   *  on an older server; a local row without it belongs to the project path. */
  project_path?: string;
}

export interface SessionDetail extends SessionInfo {
  messages: Message[];
  total: number;
  /** Opaque stored-transcript token (see lib/sessionRevision). Moves whenever
   *  any process writes this session, so the revalidation poll knows to
   *  refetch. Absent for bridged/in-memory sessions. */
  revision?: string;
}

export interface SessionListResponse {
  sessions: SessionInfo[];
  total: number;
}

export interface ModelInfo {
  name: string;
  model: string;
  provider: string;
  active: boolean;
  /** Human-readable name from the models.dev registry (e.g. "Ox Alpha Free" for codename ids). Absent when unknown. */
  display_name?: string;
  /** Raw membership in the shared favorites list (TUI picker ctrl+f). A model
   *  can be both favorite and recent; section placement then favors "recent". */
  favorite?: boolean;
  /** Raw membership in the shared recently-used list. */
  recent?: boolean;
  /** True when a model-specific custom prompt ({model}.OCODE.md or the
   *  embedded fallback) is injectable for this model — the picker badges it,
   *  mirroring the TUI's "◆ Model prompt" row. */
  has_model_prompt?: boolean;
  /** True when at least one force-injected Kaizen tuning directive
   *  (digest-bearing conduct skill) is admitted for this model in the current
   *  project. */
  has_kaizen?: boolean;
}

export type TTSEngineId = "browser-native" | "piper" | "paradee" | "kyutai" | "melo" | "kokoro";
export type TTSPlaybackMode = "manual" | "at-bottom" | "auto";

export interface TTSEngine {
  id: TTSEngineId;
  label: string;
  availability: "ready" | "installable" | "unavailable";
  reason?: string;
  browser_only: boolean;
  voice_id?: string;
  voices?: string[];
  manifest_version?: string;
  license_name?: string;
  license_url?: string;
  license_text?: string;
  license_hash?: string;
}

export type TTSInstallStatus =
  | "not-accepted"
  | "license-accepted"
  | "pinned"
  | "downloading"
  | "installed"
  | "failed"
  | "enabled";

export interface TTSInstallState {
  engine_id: string;
  state: TTSInstallStatus;
  progress: number;
  step?: string;
  error?: string;
  manifest_version?: string;
  pinned: boolean;
}

export interface TTSConfig {
  engine: TTSEngineId;
  voice: string;
  mode: TTSPlaybackMode;
  model_voice?: Record<string, string>;
}

export type ChatVerbosityPreset = "full" | "balanced" | "quiet";
export type ChatDisplayOverride = "preset" | "expanded" | "collapsed";
/** Latest thinking adds `auto`: expanded until the answer starts, then collapsed. */
export type ChatLatestThinkingOverride = ChatDisplayOverride | "auto";
/** How the chat's plan panel starts: folded, or open showing at most N rows (or all). */
export type ChatPlanPanelSetting = "collapsed" | "5" | "10" | "all";

export interface ChatVerbosityOverrides {
  older_thinking: ChatDisplayOverride;
  latest_thinking: ChatLatestThinkingOverride;
  tool_calls: ChatDisplayOverride;
  tool_output: ChatDisplayOverride;
  activity_notices: ChatDisplayOverride;
  plan_panel: ChatPlanPanelSetting;
}

export interface ChatVerbosityConfig {
  preset: ChatVerbosityPreset;
  overrides: ChatVerbosityOverrides;
}

export interface ChatDisplayPolicy {
  older_thinking: "expanded" | "collapsed";
  latest_thinking: "expanded" | "collapsed" | "auto";
  tool_calls: "expanded" | "collapsed";
  tool_output: "expanded" | "collapsed";
  notices: "expanded" | "collapsed";
  status: "expanded";
}

export type ChatVerbosityResponse = ChatVerbosityConfig;

/** Quick actions — the pill strip above the composer. Mirrors
 *  `internal/config.QuickActionChip`. `seed` is `omitempty` in Go, so the key
 *  is ABSENT (not empty) for a custom chip: it must stay optional here. */
export type QuickActionMode = "fill" | "append" | "send";
export type QuickActionSeed = "compact" | "continue" | "recap";

export interface QuickActionChip {
  id: string;
  label: string;
  icon: string;
  message: string;
  mode: QuickActionMode;
  seed?: QuickActionSeed;
}

export interface QuickActionsConfig {
  chips: QuickActionChip[];
}

export type QuickActionsResponse = QuickActionsConfig;

export interface TTSPlayback {
  generation: number;
  engine: TTSEngineId;
  status: string;
  text?: string;
  error?: string;
  audio_id?: string;
}

export interface TTSSampleResult {
  audio_id: string;
  engine: TTSEngineId;
  voice: string;
  text: string;
}

export interface TTSStatus {
  config: TTSConfig;
  engine: TTSEngine;
  host: string;
  state: string;
  hardware?: string;
  error?: string;
  playback: TTSPlayback;
  selection_generation: number;
}

export interface AgentInfo {
  name: string;
  description: string;
  mode: string;
}

export type CronScheduleKind = "at" | "every" | "cron";

export type CronPermissionMode = "normal" | "yolo" | "locked" | "sandbox";

export interface CronSchedule {
  kind: CronScheduleKind;
  at_ms?: number;
  every_ms?: number;
  expr?: string;
  tz?: string;
}

export interface CronPayload {
  message: string;
  notes?: string;
  owner?: string;
  deliver_to?: string;
  perm_mode?: CronPermissionMode;
}

export interface CronJobState {
  next_run_at_ms?: number;
  last_run_at_ms?: number;
  last_status?: string;
  last_error?: string;
  runs?: number;
}

export interface CronJob {
  id: string;
  name: string;
  schedule: CronSchedule;
  payload: CronPayload;
  state: CronJobState;
  created_at_ms: number;
  enabled: boolean;
}

export interface CronDelivery {
  job_id: string;
  job_name: string;
  owner: string;
  delivered_to?: string;
  result: string;
  error?: string;
  at: string;
}

export interface CronRunLog {
  at: string;
  level?: string;
  message: string;
}

export interface CronRun {
  id: string;
  job_id: string;
  job_name: string;
  started_at: string;
  finished_at: string;
  duration_ms: number;
  status: string;
  input: string;
  output?: string;
  error?: string;
  logs: CronRunLog[];
}

export interface CronRunsResponse {
  runs: CronRun[];
  total: number;
}

export interface CronJobsResponse {
  jobs: CronJob[];
}

export interface CronOutboxResponse {
  entries: CronDelivery[];
}

export interface CronTargetsResponse {
  targets: Record<string, number>;
}

export interface CronJobWriteRequest {
  name?: string;
  message: string;
  notes?: string;
  owner?: string;
  deliver_to?: string;
  perm_mode?: CronPermissionMode;
  schedule: CronSchedule;
}

export interface CronJobPatchRequest {
  enabled?: boolean;
  name?: string;
  message?: string;
  notes?: string;
  owner?: string;
  deliver_to?: string;
  perm_mode?: CronPermissionMode;
  schedule?: CronSchedule;
}

/**
 * Reminders and tasks live in their own store (`internal/reminders`) and their
 * own REST surface (`/api/reminders`, `/api/tasks`), but share the cron
 * delivery log and run history — so a fired reminder shows up in the Cron
 * tab's Outbox panel and gets the same history panel a job does.
 */

/** The kind is fixed by the collection the item lives in, not by a field. */
export type ReminderItemKind = "reminder" | "task";

/**
 * The accepted statuses. The transition table lives server-side
 * (`allowedTransitions` in internal/reminders/transition.go) and an illegal
 * move is a 409; `nextStatuses` below is the same table, served to the UI so
 * the buttons offered can never drift from what the server accepts.
 */
export type ReminderItemStatus = "pending" | "in_progress" | "completed" | "cancelled";

/** What a firing does: a plain notification, or a real agent turn. */
export type ReminderItemAction = "notify" | "agent";

export interface ReminderItem {
  id: string;
  kind: ReminderItemKind;
  title: string;
  message?: string;
  notes?: string;
  owner?: string;
  status: ReminderItemStatus;
  action: ReminderItemAction;
  /**
   * Task + agent only. A successful turn marks the task completed. Off by
   * default because a turn that returns cleanly is not proof the work was
   * finished.
   */
  auto_complete: boolean;
  /** 0 means "no due date" — legal for a task, never for a reminder. */
  due_at_ms?: number;
  perm_mode?: CronPermissionMode;
  created_at_ms: number;
  updated_at_ms: number;
  /**
   * The one-shot CLAIM, and the gate on re-firing. It is written at the START
   * of a firing, not the end, so a concurrent tick cannot double-fire the item
   * — which means a reader can legitimately see this set while `status` has not
   * settled yet. It means "claimed", not "finished".
   *
   * A reset to `pending` clears it, which re-arms the item.
   */
  fired_at_ms?: number;
  runs: number;
  last_status?: string;
  last_error?: string;
}

export interface ReminderItemListResponse {
  items: ReminderItem[];
  total: number;
  limit: number;
  offset: number;
}

export interface ReminderItemWriteRequest {
  title: string;
  message?: string;
  notes?: string;
  owner?: string;
  action?: ReminderItemAction;
  auto_complete?: boolean;
  due_at_ms?: number;
  perm_mode?: CronPermissionMode;
}

/** A PATCH: every field is optional and only the present ones are applied. */
export interface ReminderItemPatchRequest {
  title?: string;
  message?: string;
  notes?: string;
  owner?: string;
  action?: ReminderItemAction;
  auto_complete?: boolean;
  due_at_ms?: number;
  perm_mode?: CronPermissionMode;
  status?: ReminderItemStatus;
}

export interface ReminderItemListParams {
  status?: ReminderItemStatus;
  limit?: number;
  offset?: number;
}

/**
 * The status transition table, mirroring `allowedTransitions` in
 * internal/reminders/transition.go. It is duplicated here on purpose so the
 * status menu can disable an illegal move BEFORE the round trip — the server
 * still owns the decision and answers 409, so a drift between the two degrades
 * to "the button is offered and then refused", never to "a move is silently
 * allowed".
 *
 * If you change this, change the Go table in the same commit; the server test
 * `TestTransitionMatrix` restates it independently and will fail if the two
 * ever disagree about the shape of the machine.
 */
export const REMINDER_STATUS_TRANSITIONS: Record<ReminderItemStatus, ReminderItemStatus[]> = {
  pending: ["in_progress", "completed", "cancelled"],
  in_progress: ["completed", "cancelled", "pending"],
  completed: ["pending"],
  cancelled: ["pending"],
};

/** Human labels for the statuses, in lifecycle order. */
export const REMINDER_STATUS_LABELS: Record<ReminderItemStatus, string> = {
  pending: "Pending",
  in_progress: "In progress",
  completed: "Completed",
  cancelled: "Cancelled",
};

/** Returns the statuses reachable from `from`, or [] for an unknown value. */
export function nextReminderStatuses(from: ReminderItemStatus): ReminderItemStatus[] {
  return REMINDER_STATUS_TRANSITIONS[from] ?? [];
}

/** True when `from -> to` is a legal change per the table above. */
export function canTransitionReminder(
  from: ReminderItemStatus,
  to: ReminderItemStatus,
): boolean {
  return nextReminderStatuses(from).includes(to);
}


export interface SSETextEvent {
  delta: string;
}

export interface SSEToolStartEvent {
  tool: string;
  command?: string;
  content?: string;
}

export interface SSEToolResultEvent {
  tool: string;
  output: string;
}

export interface OcrConfig {
  enabled: boolean;
  backend: "openai-compat" | "paddle" | "lmstudio";
  openai: { base_url: string; model: string };
  paddle: { endpoint: string; variant: string };
}

/** Auto-share-on-start toggle plus the server's current share exposure.
 *  `url` is the cached exposure (empty until auto-share or the Share dialog
 *  starts one); `available` reports whether tailscale could serve at all.
 *
 *  `running`/`kind` describe the LIVE exposure: `kind` is "funnel" (public on
 *  the internet) or "serve" (tailnet-only). An unproven DNS-name URL is
 *  deliberately reported as not running with no url. */
export interface AutoShareConfig {
  enabled: boolean;
  available: boolean;
  running: boolean;
  kind?: ShareKind;
  url?: string;
  hint?: string;
}

/** Which tailscale exposure is live: public funnel or tailnet-only serve. */
export type ShareKind = "funnel" | "serve";

/** Status of the whole-desktop tailscale share. Reading it is side-effect
 *  free — STARTING is an explicit POST, never a GET. */
export interface ShareStatus {
  running: boolean;
  available: boolean;
  url?: string;
  kind?: ShareKind;
  hint?: string;
}

export interface ComputerUseConfig {
  enabled: boolean;
  status_lines: string[];
}

export interface ComputerUsePermissionReport {
  platform: string;
  granted: boolean;
  lines: string[];
}

// ── System Permissions (OS permission manager) ──
export type SystemPermissionStatus =
  "granted" | "denied" | "not_determined" | "unknown" | "not_required";

export interface SystemPermissionEntry {
  id: string;
  label: string;
  detail?: string;
  kind: "category" | "path";
  platform: string;
  supported: boolean;
  status: SystemPermissionStatus;
  enabled: boolean;
  requested: boolean;
  path?: string;
  source: "builtin" | "discovered" | "custom";
}

export interface SystemPermissionResult {
  id: string;
  status: SystemPermissionStatus;
  message: string;
  opened_settings: boolean;
}

export interface SystemPermissionsResponse {
  platform: string;
  supported: boolean;
  entries: SystemPermissionEntry[];
  /** Present on PUT when the entry was enabled and requested. */
  result?: SystemPermissionResult;
  /** Present on the reconcile/request-all endpoint. */
  results?: SystemPermissionResult[];
}

export interface OcrModelsResponse {
  backends: { name: string; models: string[]; error?: string }[];
}

export interface SSEToolErrorEvent {
  tool: string;
  error: string;
}

export interface SSEPermissionEvent {
  tool: string;
  command?: string;
  /** Complete execution parameters, separate from the command summary. */
  args?: unknown;
  rule?: string;
  summary?: string;
  deny_reason?: string;
  model_unavailable?: string;
  request_id: string;
  /** "tool" | "bash_prefix" — drives always-allow button availability. */
  scope?: string;
  /** Bash prefix for bash_prefix-scope asks (e.g. "rm", "git push"). */
  prefix?: string;
  /**
   * Bash word-prefix rules this ask can persist, narrowest first (e.g.
   * ["npm run build", "npm run", "npm"]). The dialog renders each as
   * `<prefix> *`; the chosen value goes back in the resolve body's `prefix`.
   * Empty/absent for non-bash asks and for asks with no safe prefix.
   */
  prefix_candidates?: string[];
  /** Out-of-workspace target path; "always" persists this root to extra_allowed_paths. */
  out_of_scope_path?: string;
  /** Server-computed gate for the "always allow this rule" choice. */
  always_rule_available?: boolean;
  /** Name of the sub-agent that raised the ask; absent for a main-agent ask. */
  agent_name?: string;
  /** Elevation ask (leading sudo/su): show a masked password field. The server
   *  sets this false on Windows, where UAC handles elevation. */
  needs_password?: boolean;
  /** Raw command that will run elevated, shown next to the password field. */
  elevation_command?: string;
}

/** Decisions accepted by POST /api/permissions/resolve (`decision` field). */
export type PermissionDecision =
  "allow" | "deny" | "always_rule" | "always_tool" | "always_content_url";

export interface SSEDoneEvent {
  session_id: string;
  model: string;
}

// ── Agent question prompts (mirrors internal/tool QuestionPrompt) ──
export interface QuestionOption {
  label: string;
  description?: string;
}

export interface QuestionPrompt {
  header: string;
  question: string;
  options: QuestionOption[];
  multiple?: boolean;
  /** "ui" for a model-composed form (ui_ask); absent or "question" for a question. */
  kind?: "question" | "ui";
  /** json-render flat spec of a ui element (mirrors tool.QuestionPrompt.Spec). */
  spec?: UISpec;
  /** Name of the answer hook a ui element declared (ui_ask). */
  hook?: string;
  /** Submit button text for a ui element (ui_ask). */
  submit_label?: string;
}

/** json-render flat spec: root id, elements keyed by id, initial state. */
export interface UISpec {
  root: string;
  elements: Record<string, { type: string; props?: Record<string, unknown>; children?: string[]; on?: Record<string, unknown> }>;
  state?: Record<string, unknown>;
}

/** Result a ui_ask tool call writes once the user submits: the answers keyed by
 *  $bindState JSON pointer, plus the optional answer hook's outcome. Mirrors the
 *  Go uiAnswerResult / uiHookResult in internal/server/handler_ui_ask.go. */
export interface UIAskResult {
  answers: Record<string, unknown>;
  hook?: {
    ok: boolean;
    output?: string;
    result_spec?: UISpec;
    error?: string;
  };
}

// `question` SSE frame emitted when the agent pauses on a question prompt.
export interface SSEQuestionEvent {
  request_id: string;
  questions: QuestionPrompt[];
}

// One selected answer sent back to POST /api/questions. `custom` marks the
// free-text "Something else" option, whose typed value rides in `text`.
export interface QuestionAnswerValue {
  label: string;
  text?: string;
  custom?: boolean;
}

export interface QuestionAnswerPayload {
  header?: string;
  question: string;
  answers: QuestionAnswerValue[];
}

export interface SSESessionEvent {
  session_id: string;
}

export interface AgentRunMessage {
  role: string;
  content: string;
  /** `id` matches the role-"tool" message's `toolCallId`, so the agent card can
   *  render a call together with its result like the chat transcript does. */
  toolCalls?: { id?: string; name: string; arguments: string }[];
  toolCallId?: string;
  reasoningContent?: string;
}

export type FileChangeStatus = "added" | "modified" | "deleted";

export interface ChangeAuthor {
  agentId: string;
  agentName: string;
  changes: number;
}

export interface FileChange {
  originalPath: string;
  status: FileChangeStatus;
  firstBackupPath: string;
  undoable: boolean;
  undoAllTcId: string;
  changeCount: number;
  authors: ChangeAuthor[];
  createdAt: string;
  updatedAt: string;
  lastBashCommand: string;
  lastBashExitCode: number;
}

export interface ChangeDiff {
  path: string;
  patch: string;
}

/** One unmerged path: git could not merge it and the user must choose a side. */
export interface GitConflict {
  path: string;
  /** Git's two-character porcelain XY for an unmerged entry (UU, AA, UD, ...). */
  code: string;
  /** Whether the stage-2 (ours) index entry exists. False means that side is
   *  a deletion, which the resolver must handle with `git rm`, not checkout. */
  ours: boolean;
  /** Whether the stage-3 (theirs) index entry exists. See `ours`. */
  theirs: boolean;
}

/** A git operation that stopped before completing and is waiting for the user. */
export interface GitOperation {
  kind:
    | "merge"
    | "rebase"
    | "rebase-interactive"
    | "am"
    | "cherry-pick"
    | "revert"
    | "bisect";
  label: string;
  step: number;
  total: number;
}

/** Body of POST /api/git/conflict/resolve. */
export interface GitConflictResolveRequest {
  /** Repo-relative path of the conflicted file. The server re-validates it. */
  path: string;
  /**
   * "ours" / "theirs" keep that side wholesale; "mark" stages the file as the
   * user edited it and is REFUSED by the server while conflict markers remain.
   *
   * During a rebase these names are inverted relative to intuition: git's
   * "ours" is the upstream branch and "theirs" is the commit being replayed.
   * The UI relabels them accordingly — see GitConflictSideLabels.
   */
  resolution: "ours" | "theirs" | "mark";
}

/** One `<<<<<<<` … `>>>>>>>` region of a conflicted file, as GET
 *  /api/git/conflict/chunks returns it. `ours`/`theirs` are the lines between
 *  the markers joined with "\n"; a diff3 base section is not included. */
export interface GitConflictChunk {
  /** 1-based line of the opening marker. */
  start_line: number;
  /** 1-based line of the closing marker. */
  end_line: number;
  /** Text after the opening marker, e.g. the branch name git printed. */
  ours_label: string;
  /** Text after the closing marker. */
  theirs_label: string;
  ours: string;
  theirs: string;
}

/** Response of GET /api/git/conflict/chunks. */
export interface GitConflictChunks {
  path: string;
  /** SHA-256 of the file the chunks were parsed from. Echo it back when
   *  resolving a chunk; the server answers 409 if the file has changed. Empty
   *  when the file is absent (a modify/delete conflict), which has no chunks. */
  fingerprint: string;
  chunks: GitConflictChunk[];
}

/** Which side of one chunk to keep. "both" keeps ours, then theirs. */
export type GitConflictChunkChoice = "ours" | "theirs" | "both";

/** Body of POST /api/git/conflict/chunks. */
export interface GitConflictChunkRequest {
  path: string;
  /** The fingerprint the chunk list was read with. */
  fingerprint: string;
  /** Position of the chunk in the list the client last read. */
  index: number;
  choice: GitConflictChunkChoice;
}

/** Body of POST /api/git/operation. */
export interface GitOperationRequest {
  action: "continue" | "abort" | "skip" | "good" | "bad";
  /** The operation the panel believes is running. The server re-detects and
   *  answers 409 on a mismatch, so this is a guard, never an instruction. */
  kind: GitOperation["kind"];
}

/** Response of POST /api/git/operation. */
export interface GitOperationResult {
  workspace: GitWorkspace;
  /** Combined git output. Continue/skip run commit hooks, so their output is
   *  meaningful and is shown rather than dropped. */
  output?: string;
}

export interface GitStatus {
  branch: string;
  staged_files: string[];
  changed_files: string[];
  /** Unmerged paths. Deliberately NOT also listed in staged_files or
   *  changed_files — a conflicted path used to be counted three times across
   *  those two lists. Always present (never null). */
  conflicts: GitConflict[];
  /** Present only while an operation is in progress; absent when idle. */
  operation?: GitOperation;
  has_changes: boolean;
  /** True when the directory is inside a git repo — even a clean one. The web
   *  editor uses this to distinguish "no unstaged changes" (repo, show no
   *  decorations) from "not a repo" (fall back to session diffs). */
  is_repo: boolean;
  /** Ahead: local commits not yet pushed. Behind: remote commits not yet pulled. */
  ahead: number;
  behind: number;
  has_upstream: boolean;
  /** Present only on a pull reply: upstream commits the pull integrated,
   *  counted by the server (`oldHEAD..@{u}`). The ahead/behind delta cannot
   *  report this, because behind is stale until a fetch runs. */
  pulled_commits?: number;
}

export interface GitDiffFile {
  path: string;
  status: string;
  patch: string;
}

/** One commit in the Git tab's commit list. */
export interface GitCommit {
  hash: string;
  short: string;
  message: string;
  author: string;
  email: string;
  /** ISO-8601 timestamp from git (--date=iso-strict). */
  date: string;
  /** Full parent hashes, first-parent first. Merge commits have two or more. */
  parents: string[];
  /** Branch, remote-branch and tag decorations on this commit. */
  refs: GitRef[];
}

/** One decoration on a commit in the history graph. */
export interface GitRef {
  name: string;
  kind: "head" | "remote" | "tag";
  /** True for the checked-out branch. */
  current: boolean;
}

/** Action the history view and the Branches view can run through
 *  POST /api/git/ref-action. The server owns this closed vocabulary. */
export type GitRefAction =
  | "checkout"
  | "branch"
  | "branch-checkout"
  | "branch-delete"
  | "branch-force-delete"
  | "branch-rename"
  | "merge"
  | "rebase"
  | "cherry-pick"
  | "revert"
  | "reset-soft"
  | "reset-mixed"
  | "reset-hard"
  | "tag"
  | "tag-delete"
  | "set-upstream"
  | "unset-upstream";

export interface GitRefActionRequest {
  action: GitRefAction;
  /** Commit hash, or a branch/remote-branch/tag name (or a full refname). */
  target: string;
  /** Required for branch, branch-checkout, tag, branch-rename and
   *  set-upstream (where it is the upstream ref, e.g. origin/main). */
  name?: string;
}

/** Body of POST /api/git/squash. Each commit folds into the commit before it. */
export interface GitSquashRequest {
  /** Full hashes on the current branch, newest or oldest order. */
  commits: string[];
  /** HEAD hash the dialog listed against; the server refuses if it moved. */
  head: string;
}

/** One row of GET /api/git/branches. */
export interface GitBranch {
  name: string;
  /** Full ref: refs/heads/x, refs/remotes/origin/x or refs/tags/x. */
  refname: string;
  hash: string;
  kind: "local" | "remote" | "tag";
  current: boolean;
  /** Short upstream ref ("origin/main"); absent when there is none. */
  upstream?: string;
  ahead: number;
  behind: number;
  /** The configured upstream was deleted from the remote ("[gone]"). */
  upstream_gone?: boolean;
  /** Remote name for a remote-tracking branch ("origin"). */
  remote?: string;
  subject: string;
  date: string;
}

/** Body of GET /api/git/branches. Lists are never null. */
export interface GitBranches {
  local: GitBranch[];
  remote: GitBranch[];
  tags: GitBranch[];
}

/** Body of POST /api/git/push. Empty fields keep the plain `git push`. */
export interface GitPushRequest {
  force?: boolean;
  /** A configured remote name ("origin"). */
  remote?: string;
  /** Branch to push, or the remote branch to delete. */
  branch?: string;
  delete?: boolean;
  set_upstream?: boolean;
}

/** Success body of POST /api/git/ref-action. */
export interface GitRefActionResult {
  workspace: GitWorkspace;
  output: string;
}

/** Full SourceTree-style snapshot: status + staged diffs + unstaged diffs. */
export interface GitWorkspace {
  status: GitStatus;
  staged: GitDiffFile[];
  unstaged: GitDiffFile[];
}

export type GitHunkAction = "stage" | "unstage" | "discard";

export interface GitHunkRequest {
  path: string;
  hunk_index: number;
  action: GitHunkAction;
  staged: boolean;
}

/** One entry from `git stash list`. `index` is the position in the stash
 *  reflog (stash@{index}) and is how the API addresses an entry. */
export interface GitStash {
  index: number;
  ref: string;
  hash: string;
  short: string;
  /** Reflog subject: "WIP on main: <base subject>" or "On main: <message>". */
  message: string;
  author: string;
  /** ISO-8601 timestamp from git. */
  date: string;
}

/** One checkout of the project's repository (`git worktree list`). */
export interface GitWorktree {
  path: string;
  head: string;
  /** Short branch name; "" when the checkout is detached. */
  branch: string;
  detached: boolean;
  locked: boolean;
  /** Git reports the checkout's directory as missing. */
  prunable: boolean;
  /** The main worktree. It can never be removed. */
  is_main: boolean;
  /** The checkout the project is open on. It can't be removed while open. */
  is_current: boolean;

  // Derived state, computed per request. Every field is OPTIONAL because a
  // desktop bundle can outlive its server and a remote host can run an older
  // build; `undefined` means "this server does not report it", which must
  // render as unknown and never as clean / merged / unowned.
  // `-1` and `null` mean "unknown" on a server that does report the field.
  /** False when the checkout directory is gone (git still lists it). */
  exists?: boolean;
  /** Changed/untracked path count; -1 = unknown. */
  dirty?: number;
  /** Commits ahead/behind `base_ref`; -1 = unknown. Always -1 for the main
   *  checkout, where "ahead of its own branch" is meaningless. */
  ahead?: number;
  behind?: number;
  /** True when every commit here is reachable from `base_ref`. This is
   *  CONTAINMENT, not "merged": squash/rebase merges read as not contained. */
  contained_in_base?: boolean | null;
  /** Ref used for the three fields above; "" when none resolved. */
  base_ref?: string;
  base_known?: boolean;
  /** Chat sessions rooted at this checkout (live + persisted on disk).
   *  Absent on an older server — never read absence as "no sessions". */
  owner_sessions?: { session_id: string; title?: string }[];
  /** Untruncated owner total; `owner_sessions` may be capped. */
  owner_session_count?: number;
  /** Committer date (RFC3339) of HEAD; "" when unknown. */
  last_commit?: string;
}

export interface ThemeColors {
  user: string;
  assistant: string;
  header: string;
  border: string;
  hint: string;
  text: string;
  background: string;
  status_bg: string;
  status_fg: string;
  selected_fg: string;
  selected_bg: string;
  success: string;
  error: string;
  accent: string;
  dim: string;
  thinking: string;
}

export interface ThemeResponse {
  name: string;
  colors: ThemeColors;
}

export interface SyncLoginStartResponse {
  deviceCode: string;
  userCode: string;
  verifyUrl: string;
  expiresIn: number;
}

export interface SyncLoginPollResponse {
  status: "pending" | "approved" | "expired";
}

export interface SyncBlobStatus {
  version: number;
  syncedAt: string;
  synced: boolean;
}

export interface SyncStatusResponse {
  loggedIn: boolean;
  syncEnabled: boolean;
  config: SyncBlobStatus;
  auth: SyncBlobStatus;
  authProfiles: SyncBlobStatus;
}

export interface AgentRun {
  id: string;
  name: string;
  status: "running" | "done" | "failed" | string;
  result?: string;
  err?: string;
  model?: string;
  startedAt: string;
  endedAt?: string;
  inputTokens: number;
  outputTokens: number;
  /** The task tool call that dispatched this run; absent when unknown. */
  toolCallId?: string;
  /** Plan item id this run is linked to (the task call's todo_item). */
  todoItem?: string;
  // Contract is the output-contract verdict, present only when the dispatch
  // carried an expected_output contract. satisfied=false means the result did
  // not meet the contract after the single retry. checkFailed distinguishes
  // the two reasons satisfied can be false: true means verification itself
  // failed (timeout / error / unparseable verdict) and the result was never
  // judged — NOT a contract failure. A shape check, not "verified correct".
  contract?: {
    checked: boolean;
    satisfied: boolean;
    checkFailed?: boolean;
    // timedOut is a subset of checkFailed: the check was abandoned because a
    // caller-configured deadline elapsed. Report it as a timeout, not a generic
    // verification failure.
    timedOut?: boolean;
    deficiency?: string;
  };
  messages: AgentRunMessage[];
  children: AgentRun[];
}

// TUIStatus is the consolidated snapshot pushed by the TUI whenever any
// tracked field changes (model toggle, IDE mode, file edit, agent rebuild,
// title gen, turn boundary, etc.). The web subscribes to the "status" SSE
// event and reflects every field in the status bar / drill-down panel.
export interface TUIStatus {
  main_model?: string;
  // Extended-thinking token budget for the main model (0 = off). Mirrors the
  // TUI's ctrl+d / /effort reasoning level so the sidebar can display and
  // change it.
  thinking_budget?: number;
  mode?: string;
  temperature?: number;
  permission_mode?: string;
  permission_auto_allow?: boolean;
  permission_model?: string;
  /** True when this OS has a real sandbox backend. Mirrors server/TUI. */
  permission_sandbox_supported?: boolean;
  /** Effective behavior: "confined" / "degraded_normal" / mode name. */
  permission_effective_behavior?: string;
  small_model?: string;
  small_model_enabled?: boolean;
  /** Advisor model for THIS session (per chat; the global config is only the
   *  default a new chat starts with). */
  advisor_model?: string;
  /** Advisor completion triggers for this session. */
  advisor_checkpoints?: string[];
  advisor_enabled?: boolean;
  recap_model?: string;
  recap_model_enabled?: boolean;
  /** Explorer agent (explore/scout) model. Off or unset falls back to the
   *  small model, then the main model. */
  explorer_model?: string;
  explorer_model_enabled?: boolean;
  /** Context agent (context/doc-sync) model. Off or unset falls back to the
   *  small model, then the main model. */
  context_agent_model?: string;
  context_agent_model_enabled?: boolean;
  /** Auto-continue: runtime on/off gate + optional judge model (mirrors the
   *  TUI's autocont sidebar row). No judge model = StepLimitHit-only resumes. */
  auto_continue_model?: string;
  auto_continue_enabled?: boolean;
  ide_mode?: string;
  ide_status?: string;
  ocr_backend?: string;
  ocr_model?: string;
  ocr_enabled?: boolean;
  image_gen_enabled?: boolean;
  image_gen_provider?: string;
  image_gen_model?: string;
  subagent_model?: string;
  // Agent activity — mirrors the TUI's activity row so the status bar can show
  // what the agent is doing right now. All empty when idle.
  llm_running?: boolean;
  active_tools?: ToolActivityStatus[];
  active_agents?: string[];
  session_id?: string;
  session_title?: string;
  /** The session's project root. */
  cwd?: string;
  /** The folder the chat works in, when it is a subfolder of `cwd`. Absent
   *  when the chat runs at the project root. */
  active_cwd?: string;
  context_current_tokens?: number;
  context_max_tokens?: number;
  context_model?: string;
  spending_usd?: number;
  input_tokens?: number;
  output_tokens?: number;
  cached_tokens?: number;
  total_tokens?: number;
  modified_files?: FileStatus[];
  lsp_servers?: LSPStatus[];
  extra_allowed_paths?: string[];
  // Model-prompt indicator (mirror of the TUI "◆ Model prompt" row): which
  // model-specific custom prompt is active plus the force-injected Kaizen
  // directives. Absent when the active model has neither.
  model_prompt?: ModelPromptInfo;
  // Turn timing — lets the web show elapsed for the current input and took for
  // the last turn.
  turn_started_at?: string;
  turn_elapsed_ms?: number;
  turn_ended_at?: string;
  turn_took_ms?: number;
  session_created_at?: string;
  updated_at?: string;
}

// Model-prompt indicator payload (TUIStatus.model_prompt). Kind is "file"
// (on-disk {model}.OCODE.md) or "embedded" (bundled fallback). Path is the
// absolute file path for "file", the embedded filename for "embedded". Tokens
// is the estimated prompt length (len/4, same as the TUI's estimateTok).
// Kaizen lists the force-injected tuning directives ("conduct-tuning-X → Y").
export interface ModelPromptInfo {
  kind?: string;
  path?: string;
  tokens?: number;
  kaizen?: KaizenDirective[];
  // Always-on project briefing loaded into the prompt, relative to the project root.
  briefing_file?: string;
}

export interface KaizenDirective {
  name: string;
  tuned_for: string;
  stack?: string;
}

export interface FileStatus {
  path: string;
  status?: string;
}

// One in-flight tool call, pushed in TUIStatus.active_tools. started_at is
// RFC3339 on the server clock; the status bar renders it as a local time.
export interface ToolActivityStatus {
  name: string;
  started_at?: string;
}

// Payload of the session-scoped `agent_activity` event: the agent-loop
// activity fields of TUIStatus and nothing else. Pushed by the headless
// server (web chat / desktop chat) on every ActivityTracker change so the
// status bar's `⟳ llm · ⚙ tool · @ agent` row tracks the agent loop live, the
// way it does when a TUI is attached. Merged into the session's tuiStatus —
// NOT a replacement, because a `status` event replaces the whole snapshot
// while this one only carries these three fields. Field names match
// TUIStatus on purpose so StatusBar reads one shape from either source.
export interface AgentActivityEvent {
  session_id: string;
  llm_running?: boolean;
  active_tools?: ToolActivityStatus[];
  active_agents?: string[];
}

export interface LSPStatus {
  cmd: string;
  lang_id?: string;
  root?: string;
  state: "running" | "starting" | "failed" | string;
  detail?: string;
  diagnostics_errors?: number;
  diagnostics_warnings?: number;
}

/** One row of GET /api/mcp-logs. Arguments and results are never returned. */
export interface MCPLogEntry {
  id: number;
  ts: string;
  direction: "inbound" | "outbound";
  transport: string;
  peer: string;
  method: string;
  tool: string;
  session_id: string;
  status: "ok" | "error" | "refused";
  duration_ms: number;
  scopes: string;
  detail: string;
  error: string;
}

/** Body of GET /api/mcp-logs, newest first. */
export interface MCPLogsPage {
  entries: MCPLogEntry[];
  total: number;
  limit: number;
  offset: number;
}

export interface MCPStatus {
  name: string;
  type: string;
  enabled: boolean;
}

export interface MCPClientStatus {
  id: "claude" | "chatgpt" | "gemini" | string;
  name: string;
  available: boolean;
  connected: boolean;
  detail: string;
}

export interface MCPClientConnectResult {
  client: MCPClientStatus;
  message: string;
  command?: string;
}

export interface MCPCloudStatus {
  enabled: boolean;
  available: boolean;
  device_id: string;
  device_name: string;
  public_url?: string;
  relay: {
    running: boolean;
    last_error?: string;
    last_poll_at?: string;
    device_id: string;
    device_name: string;
  };
}

export interface ThemesListResponse {
  current: string;
  themes: { name: string; label: string }[];
}

// ── Appearance: converted VS Code themes (GET /api/appearance/*) ──
//
// `source` distinguishes a palette compiled into ocode ("builtin"), one
// derived from the opencode desktop theme set ("opencode"), and one discovered
// in a VS Code-family extension ("vscode"). Only a VS Code entry carries
// `extension` / `has_icon_theme`.
export type AppearanceThemeSource = "builtin" | "opencode" | "vscode";
export type AppearanceThemeKind = "dark" | "light";

/** One row of the unified theme list (`GET /api/appearance/themes`). */
export interface ThemeRef {
  id: string;
  label: string;
  source: AppearanceThemeSource | string;
  kind: AppearanceThemeKind;
  extension?: string;
  has_icon_theme: boolean;
}

export interface AppearanceThemesResponse {
  themes: ThemeRef[];
  /** Size of the full list, not this page. */
  total: number;
  offset: number;
  limit: number;
  /** True when this page stops before `total`, so a client must request a
   *  later offset to see every theme. */
  truncated?: boolean;
  warnings?: string[];
}

/** Monaco token rule; `fontStyle` is a space-separated subset of
 *  "italic bold underline strikethrough". */
export interface MonacoTokenRule {
  token: string;
  foreground?: string;
  fontStyle?: string;
}

/** The subset of a VS Code theme Monaco can express. */
export interface MonacoTheme {
  base: "vs" | "vs-dark" | string;
  colors: Record<string, string>;
  rules: MonacoTokenRule[];
}

export interface TerminalPaletteColors {
  foreground?: string;
  background?: string;
  cursor?: string;
  cursor_text?: string;
  selection_background?: string;
  selection_foreground?: string;
  /** 16 entries in ANSI order (black, red, …, bright white). */
  palette?: string[];
}

/** Only the block matching the theme's polarity is present. */
export interface TerminalPalette {
  dark?: TerminalPaletteColors;
  light?: TerminalPaletteColors;
}

/**
 * A theme converted into all four palettes ocode renders with. Every `ui`
 * value is a flat 6-digit `#RRGGBB` (alpha is composited over the theme's
 * background) and every key is a CSS custom property. A palette with no `ui`
 * map falls back to the legacy 16-colour `colors` mapping.
 */
export interface ConvertedTheme {
  id: string;
  label: string;
  kind: AppearanceThemeKind;
  colors: ThemeColors;
  ui: Record<string, string>;
  monaco: MonacoTheme;
  terminal: TerminalPalette;
  warnings?: string[];
}

/**
 * `GET`/`PUT /api/appearance/settings`. `color_theme` is the stored id ("" is a
 * legitimate "use the fallback"); `effective_color_theme` is what a renderer
 * actually applies and may differ when the stored id no longer resolves.
 */
export interface AppearanceSettings {
  color_theme: string;
  icon_theme: string;
  /** Omitted by the server on a fresh install; treat as `[]`. */
  extra_extension_dirs?: string[];
  effective_color_theme: string;
  warnings?: string[];
}

/**
 * Body of `PUT /api/appearance/settings`. The server REPLACES the whole block,
 * so a write that only intends to change one field must still send every field
 * it wants to keep (`setColorThemeId` reads the current settings first).
 */
export interface AppearanceSettingsPatch {
  color_theme?: string;
  icon_theme?: string;
  extra_extension_dirs?: string[];
}

export interface Project {
  path: string;
  name: string;
  added_at: string;
  last_used_at: string;
  order: number;
  group: string;
  /** Config profile bound to this local project; empty = use the window's profile. */
  profile?: string;
  /** Optional remote host for ocode Remote SSH/WSL projects. Empty for local projects. */
  host?: string;
  remote_kind?: "ssh" | "wsl";
  remote_user?: string;
  remote_host?: string;
  remote_port?: number;
  remote_distro?: string;
  /** Main checkout path when this local project is a linked git worktree (server-derived). */
  worktree_of?: string;
}

/** One project's persisted open-session tabs (GET/PUT /api/tabs). */
export interface ServerProjectTabs {
  tabs: { id: string; title: string; sub_tab?: string; worktree_path?: string }[];
  active: string;
}

/** One terminal tab's persisted metadata, keyed by the server's
 *  `host::path` project key (GET/PUT /api/terminal-tabs).
 *
 *  The tab LIST is shared across clients; `activeId` deliberately is not (it is
 *  per-window focus state and can be the PROCESSES sentinel, which is not a
 *  terminal at all). */
export interface ServerTerminalTab {
  id: string;
  title: string;
  renamed?: boolean;
  osc_title?: string;
}

/** One project's persisted open-terminal tabs. */
export interface ServerProjectTerminals {
  terminals: ServerTerminalTab[];
}

/** One browser tab in a project's shared strip. Strip order is array order. */
export interface ServerBrowserTab {
  id: string;
  title: string;
  manual_title?: string;
}

/** One browser tab's shared navigation state. Absent optional fields are null
 *  on the client. */
export interface ServerBrowserSurface {
  url: string;
  history: string[];
  history_index: number;
  page_title?: string;
}

/** One project's shared browser state: strip, active tab, navigation per tab. */
export interface ServerProjectBrowsers {
  tabs: ServerBrowserTab[];
  active_id?: string;
  surfaces: Record<string, ServerBrowserSurface>;
  /** Visited URLs for the address bar's autocomplete and history menu, most
   *  recent first. Omitted by a writer that does not know it (the strip is then
   *  kept as stored). */
  url_history?: string[];
  /** Server-assigned optimistic-concurrency revision. Echo back the value read;
   *  0 for a project not yet stored. */
  revision: number;
}

export interface ProjectGroup {
  name: string;
  order: number;
  collapsed: boolean;
}

// ── Permissions ──
export interface PermissionRule {
  tool: string;
  level: string;
}

export interface AutoGrant {
  index: number;
  kind: string;
  language: string;
  source_mode: string;
  entrypoint_path: string;
  entrypoint_sha256: string;
  normalized_command: string;
  cwd: string;
  destructive: boolean;
}

export interface AutoGrantsResponse {
  grants: AutoGrant[];
}

export interface RevokeAutoGrantResponse {
  revoked: boolean;
  index: number;
}

export interface PermissionsResponse {
  mode: string;
  auto_allow: boolean;
  /** Whether this OS has a real sandbox backend (darwin/linux). */
  sandbox_supported?: boolean;
  /** Effective sandbox behavior: "confined", "degraded_normal" (unsupported
   * OS), or the plain mode name. Lets the web surface the Windows degrade. */
  effective_behavior?: string;
  rules: PermissionRule[];
  bash_rules: PermissionRule[];
}

/** The three levels a bash prefix rule (or a tool rule) can carry. */
export type PermissionLevelName = "allow" | "ask" | "deny";

/** A staged change to the bash prefix rule set. Deliberately a DELTA: `set`
 * carries added/changed rules, `remove` deleted keys. The server applies each
 * entry with a targeted load-modify-write, so a rule another surface added
 * between the editor's load and save is never clobbered. */
export interface BashRulesDelta {
  set?: Record<string, PermissionLevelName>;
  remove?: string[];
}

/** The persisted default permission mode new TUI/web/RC sessions start in —
 * distinct from the live mode in PermissionsResponse. */
export interface PermissionModeConfigResponse {
  mode: string;
}

// ── Memory status (GET /api/memory/status, backing /mem) ──
export interface MemoryScopeInfo {
  path: string;
  present: boolean;
  preview: string;
}

export interface MemoryStatusResponse {
  enabled: boolean;
  scopes: {
    user: MemoryScopeInfo;
    project: MemoryScopeInfo;
    global: MemoryScopeInfo;
  };
}

// ── Usage summary (GET /api/usage) ──
export interface UsageModelSummary {
  model: string;
  request_count: number;
  prompt_tokens: number;
  completion_tokens: number;
  cache_read_tokens: number;
  total_tokens: number;
  spend: number;
}

export interface UsageSummary {
  total_requests: number;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_cache_read_tokens: number;
  total_tokens: number;
  total_spend: number;
  by_model: UsageModelSummary[];
  start_time: string;
  end_time: string;
  days: number;
}

// ── Plugins ──
export interface PluginInfo {
  name: string;
  source: string;
  dir: string;
  enabled: boolean;
  description?: string;
}

/** Result of POST /api/plugins. A git source yields the installed plugin; a
 * bare name yields the bundled skill installed into ~/.claude/skills. */
export type InstallPluginResult =
  | { name: string; dir: string; source: string }
  | { skill: string; report: string };

/** The npm package behind `/plugin install @tanstack/intent` (TUI and web). */
export const INTENT_PACKAGE_NAME = "@tanstack/intent";

/** GET /api/skills/tanstack-intent: the latest @tanstack/intent release and
 * the maintainer skills it ships. */
export interface IntentPackageInfo {
  version: string;
  skills: { name: string; description: string }[];
}

/** A plugin installed by Claude Code (source "claude-code"). ocode can
 * enable/disable it (in ocode's config only) but never removes it. */
export const isClaudeCodePlugin = (p: PluginInfo): boolean => p.source === "claude-code";

// ── Dynamic commands / skills (GET /api/commands, /api/skills) ──
export interface CommandEntry {
  name: string;
  description?: string;
}

export interface SkillEntry {
  name: string;
  description?: string;
  status?: string;
  source?: string;
  /** Present on the manage listing: false means the skill is switched off for
   *  this project (still returned so it can be re-enabled). */
  enabled?: boolean;
}

/** One row of GET /api/skills/manage — every discoverable, non-Kaizen skill for
 *  a project with its effective enabled state. Enabled means DISCOVERABLE: it is
 *  advertised in the skill catalog / discovery corpus / slash list and the skill
 *  tool will load it. Already-attached skill bodies are never retracted. */
export interface ManageableSkill extends SkillEntry {
  when_to_use?: string;
  plugin?: string;
  enabled: boolean;
}

export interface ManageableSkillsResponse {
  project_root: string;
  skills: ManageableSkill[];
}

export interface DirectoryEntry {
  name: string;
  path: string;
}

export interface BrowseResponse {
  current_path: string;
  parent_path: string;
  directories: DirectoryEntry[];
}

/** One user-added SSH port forward, from GET/POST /api/portmaps* (a remote SSH
 *  project — see internal/server/handler_portmaps.go) or
 *  /api/desktop/portmaps* (the desktop remote-workspace's single tunnel — see
 *  internal/desktop/portmaps.go). live is the current session's forward
 *  process state; enabled is the persisted intent. */
export interface PortMapView {
  remote_port: number;
  local_port: number;
  enabled: boolean;
  /** ssh -R: the remote reaches the desktop's local port. Absent on older servers, which only ran -L. */
  reverse?: boolean;
  live: boolean;
  /** Local process squatting `local_port` after a -L forward failed to bind. */
  holder?: { pid: number; command: string };
}

/** State of the htrcli reverse forward (remote:port -> this machine's htrcli
 *  daemon) for one SSH host. auto_start is the global
 *  browser.htr_remote_autostart setting. */
export interface HtrForwardStatus {
  local_running: boolean;
  port: number;
  live: boolean;
  opening: boolean;
  auto_start: boolean;
  last_error: string;
  /** Remote process squatting `port` after a busy-port failure. Absent when
   *  unknown or not busy. */
  holder?: { pid: number; command: string };
}

/** The remote SSH project a port-forwards call is scoped to. Omit it to talk to
 *  the desktop remote-workspace's single-tunnel /api/desktop/portmaps family. */
export interface PortMapTarget {
  /** Canonical "[user@]host" (optionally ":port") the server stores on the
   *  project entry — the same string every other ?host= endpoint takes. */
  host: string;
  /** The remote project path, matched verbatim (remote separators). */
  path: string;
}

/** One row of the /context token-budget report (internal/contextbudget). Value
 *  is the pre-formatted right-hand side; lines are indented detail — a verbatim
 *  multi-line dump when raw is set. */
export interface ContextBudgetRow {
  label: string;
  value?: string;
  lines?: string[];
  raw?: boolean;
  subhead?: boolean;
}

export interface ContextBudgetSection {
  title: string;
  note?: string;
  rows: ContextBudgetRow[];
}

/** The full context-window breakdown, identical to the TUI's local `/context`.
 *  Returned by GET /api/sessions/:id/context as `report` when a live agent was
 *  available and not mid-turn. */
export interface ContextBudgetReport {
  model: string;
  sections: ContextBudgetSection[];
  notes?: string[];
}

/** Remote host server state, from the local server's lifecycle endpoints
 *  (GET/POST /api/remote/{host}/status|connect|restart). `outdated` marks a
 *  reused remote server whose version differs from the local build. */
export interface RemoteHostStatus {
  host: string;
  connected: boolean;
  version: string;
  local_version: string;
  outdated: boolean;
  pid: number;
  /** True while a connect attempt is running for this connection. */
  connecting?: boolean;
  /** Unix ms start of that attempt, absent when nothing is connecting. */
  connect_started_at?: number;
}

/** One live terminal session on a remote host, from GET /api/terminal. */
export interface RemoteTerminalEntry {
  id: string;
  title: string;
  pid: number;
  started_at: string;
  attached: boolean;
}

// ── Password vault (Phase 1: server-side store + Settings UI) ──────────────

/** Non-secret projection of a vault item (list + URL-match responses). */
export interface VaultItemMeta {
  id: string;
  site: string;
  url: string;
  title: string;
  username: string;
}

/** A full vault item, including its secret fields (reveal/create/update). */
export interface VaultItem extends VaultItemMeta {
  password: string;
  notes: string;
  created: string;
  updated: string;
}

/** GET /api/vault/status. `unlocked` is true only when the requesting surface
 *  holds an unlock grant, not merely when the process has a data key. */
export interface VaultStatus {
  exists: boolean;
  unlocked: boolean;
}

/** POST /api/vault/generate options. Omitted fields default to false/20. */
export interface VaultGenOptions {
  length?: number;
  upper?: boolean;
  digits?: boolean;
  symbols?: boolean;
}

// ── Upstash Box (Settings → Upstash Box) ─────────────────────────────────────

/** Default browser backend: the local browser or a box on an Upstash account. */
export type UpstashBackend = "local" | "upstash";

/** Box size. Wire values are the lowercase words. */
export type UpstashBoxSize = "small" | "medium" | "large";

/** One saved Upstash account. The raw API key is never returned; only the mask. */
export interface UpstashAccount {
  id: string;
  name: string;
  key_masked: string;
  size: UpstashBoxSize;
  idle_minutes: number;
  hard_cap_minutes: number;
  retain_days: number;
  is_default: boolean;
}

/** GET /api/upstash/accounts. */
export interface UpstashAccountsResponse {
  accounts: UpstashAccount[];
  default_backend: UpstashBackend;
  total: number;
}

/** POST /api/upstash/accounts and PUT /api/upstash/accounts/{id}. On PUT,
 *  omitting `api_key` keeps the stored key, so the field must be absent (not
 *  empty) when the user did not type one. */
export interface UpstashAccountInput {
  name: string;
  api_key?: string;
  size: UpstashBoxSize;
  idle_minutes: number;
  hard_cap_minutes: number;
  retain_days: number;
}

/** PUT /api/upstash/settings. Both fields optional; send only what changes. */
export interface UpstashSettingsInput {
  default_backend?: UpstashBackend;
  default_account_id?: string;
}

/** PUT /api/upstash/settings response. */
export interface UpstashSettings {
  default_backend: UpstashBackend;
  default_account_id: string;
}

/** Box lifetime: `persistent` boxes can be paused and resumed; `ephemeral` ones are not.
 *  `retained` is a persistent box this installation keeps per login state: paused when
 *  idle, and deleted if it stays unused until `expires_at`. */
export type UpstashBoxKind = "ephemeral" | "persistent" | "retained";

/** One box on an Upstash account, as listed by GET /api/upstash/boxes. */
export interface UpstashBox {
  id: string;
  name: string;
  status: string;
  size: string;
  kind: UpstashBoxKind;
  /** False when the box exists on the account but was not created by ocode here. */
  ours: boolean;
  session_id: string;
  /** RFC3339, or empty when the box has never been used. */
  last_used: string;
  /** RFC3339, or empty when the box does not expire. */
  expires_at: string;
  created_at: string;
  /** Login state the box was started with, or empty for none (or when not running here). */
  login_state: string;
}

/** GET /api/upstash/boxes. Newest first, as the server sorts them. */
export interface UpstashBoxesResponse {
  boxes: UpstashBox[];
  total: number;
  page: number;
  page_size: number;
  account_id: string;
}

/** One saved login state, as GET /api/upstash/login-states lists it. Counts
 *  only: the cookie and storage values never leave the server. */
export interface UpstashLoginState {
  name: string;
  /** RFC3339, or empty when unknown. */
  saved_at: string;
  cookies: number;
  origins: number;
  bytes: number;
  /** Session id holding the state right now, or empty when it is free. */
  in_use_by: string;
  /** The file cannot be read. Counts are zero and only Delete applies. */
  corrupt: boolean;
}

/** GET /api/upstash/login-states. Sorted by name; never null. */
export interface UpstashLoginStatesResponse {
  login_states: UpstashLoginState[];
}

/** GET and PUT /api/upstash/login-state. `name` is "" when the project has no
 *  login state assigned. */
export interface UpstashLoginStateAssignment {
  project: string;
  name: string;
}

// ── Pulse (cross-project live-sessions dashboard) ────────────────────────────
// Mirrors internal/server/pulse_rows.go. The status union and its precedence
// (needs_permission > needs_question > running > error > idle), the sort order
// (rank → updated_at desc → session_id asc) and the live/all inclusion windows
// are all defined server-side; `sortPulseRows` below re-implements ONLY the sort,
// because the client re-sorts after applying a live SSE event.

export type PulseStatus =
  "needs_permission" | "needs_question" | "running" | "error" | "idle";

export type PulseTaskKind = "todo" | "tool" | "text";
export type PulseTodoState = "pending" | "in_progress" | "done";
export type PulseAskKind = "permission" | "question";

export interface PulseTask {
  kind: PulseTaskKind;
  text: string;
}

export interface PulseTodoItem {
  id?: string;
  text: string;
  state: PulseTodoState;
  /** Ids of items that must be done first. */
  deps?: string[];
  /** Not done and at least one dep is not done; derived by the server. */
  blocked?: boolean;
  /** RFC 3339. */
  started?: string;
  /** RFC 3339. */
  finished?: string;
  /** Agent run the task tool linked to this item. */
  run_id?: string;
  /** One-line outcome. */
  result?: string;
}

export interface PulseTodo {
  /** Plan file revision of this snapshot. */
  revision: number;
  done: number;
  total: number;
  current: string;
  items: PulseTodoItem[];
}

export interface PulseAsk {
  kind: PulseAskKind;
  summary: string;
}

export interface PulseRow {
  session_id: string;
  project_path: string;
  title: string;
  status: PulseStatus;
  /** Null for needs-you rows: the pending ask already carries the text. */
  current_task: PulseTask | null;
  todo: PulseTodo | null;
  pending_ask: PulseAsk | null;
  /** RFC 3339. */
  turn_started_at: string;
  /** RFC 3339. */
  updated_at: string;
  child_count: number;
  /** The SSH/WSL host that runs this session; "" for the local server. The
   *  server never serializes this field (a locally-resident session has no
   *  remote project root, so it would only ever be ""): the CLIENT stamps it on
   *  every fetched page via `stampPulseHost`, "" included, so the field is
   *  always a string by the time a row reaches the store. */
  host: string;
}

export interface PulsePage {
  items: PulseRow[];
  /** Explicit null on the final page (the server sends the key, not omitempty). */
  next_cursor: string | null;
}

/** SSE `todo_updated` payload: a session's plan right after a todowrite. */
export interface TodoUpdatedEvent {
  session_id: string;
  /** Plan file revision; a frame older than the one already held is dropped. */
  revision: number;
  done: number;
  total: number;
  current: string;
  items: PulseTodoItem[];
}

/** GET /api/pulse/assistant: the global Pulse assistant session. `model` is the
 *  effective model (the pulse-model slot when set, else the server default). */
export interface PulseAssistantInfo {
  session_id: string;
  model: string;
}

/** One live terminal on the Pulse dashboard, from GET /api/pulse/terminals.
 *  `command` is the program running in it, or the bare shell name when idle;
 *  `running` is true only when a program other than the shell is in the foreground.
 *  `cols`/`rows` are the pty size the browser last reported; 0 until its first resize. */
export interface PulseTerminal {
  id: string;
  project: string;
  title: string;
  pid: number;
  command: string;
  running: boolean;
  cols: number;
  rows: number;
}

/** One page of GET /api/pulse/terminals, running programs first. */
export interface PulseTerminalPage {
  terminals: PulseTerminal[];
  total: number;
  limit: number;
  offset: number;
}

/** One chat of the Pulse assistant, from GET /api/pulse/assistant/chats. */
export interface PulseChatSummary {
  session_id: string;
  title: string;
  created_at: string;
  updated_at: string;
}

/** One page of GET /api/pulse/assistant/chats, newest first. `current` is the
 *  chat the drawer shows ("" before the first chat is minted). */
export interface PulseChatPage {
  chats: PulseChatSummary[];
  total: number;
  offset: number;
  limit: number;
  current: string;
}

/** GET /api/config/pulse-system-prompt. `prompt` is the operator's own
 *  instructions ("" when unset); `default` is the built-in prompt text;
 *  `effective` is exactly what the assistant's system prompt will be — the
 *  built-in prompt with `prompt` APPENDED as a final section. */
export interface PulseSystemPrompt {
  prompt: string;
  default: string;
  effective: string;
}

/** Where a built-in system prompt is used. Mirrors agent.PromptKind. */
export type PromptKind = "Sub-agent" | "Judge" | "Helper task" | "Main agent prompt";

/** One configurable built-in system prompt. The built-in text itself is not
 *  sent. `enabled` is the prompt itself: true is the default, and false means
 *  the prompt is not sent at all and the capability it drives is switched off.
 *  `text` is an add-on appended after the built-in prompt while it is enabled;
 *  it is kept but not applied while the prompt is off. */
export interface PromptOverrideEntry {
  key: string;
  label: string;
  description: string;
  kind: PromptKind;
  /** The exact text the runtime sends. Shown for review, never edited here. */
  builtin: string;
  /** Review only: no enable switch, no custom instructions, no save or reset. */
  read_only: boolean;
  enabled: boolean;
  text: string;
}

// Speech-to-text (voice input). Mirrors internal/stt's catalog JSON. `engine`
// is "local" (runs on this machine) or "openai" (hosted).
export type STTEngine = "local" | "openai";

export interface STTModel {
  id: string;
  label: string;
  engine: STTEngine;
  /** Human-readable language coverage, e.g. "English" or "99 languages". */
  languages: string;
  size_mb?: number;
  description: string;
  available: boolean;
  /** Why the model cannot be selected right now; set when available is false. */
  reason?: string;
  /** Available, but its Python dependencies need a one-time approved install first. */
  needs_install?: boolean;
}

/** GET /api/stt and PUT /api/stt both return this shape. */
export interface STTSettings {
  selected: string;
  models: STTModel[];
  /** Whether hesitation sounds ("um", "uh", "hmm") are stripped from a
   *  transcript after the engine returns it. Defaults to on. */
  remove_fillers: boolean;
}

/** POST /api/stt/transcribe response. An empty `text` means nothing was heard. */
export interface STTTranscribeResult {
  text: string;
  model: string;
}

// ── UML tab (AST symbol index) ──

export type UmlSymbolKind = "struct" | "interface" | "class" | "enum" | "type" | "func" | "method";

export interface UmlMember {
  kind: "field" | "method";
  name: string;
  sig: string;
  line?: number; // 1-based declaration line
  vis?: "public" | "private";
}

export interface UmlSymbol {
  id: string;
  name: string;
  kind: UmlSymbolKind;
  lang: string;
  pkg: string;
  file: string; // relative to the index root
  line: number;
  end_line: number;
  doc?: string;
  receiver?: string;
  sig?: string;
  members?: UmlMember[];
  is_test?: boolean;
}

export interface UmlPackage {
  id: string;
  label: string;
  lang: string;
  file_count: number;
  symbol_count: number;
}

export interface UmlEdge {
  from: string;
  to: string;
  kind: string; // import
}

export interface UmlIndex {
  version: number;
  root: string;
  generated_at: string;
  monorepo: string;
  truncated?: boolean;
  packages: UmlPackage[];
  symbols: UmlSymbol[];
  edges: UmlEdge[];
}

export interface UmlResponse {
  state: "ready" | "indexing" | "error";
  index?: UmlIndex;
  error?: string;
}

export interface UmlStatusResponse {
  state: "indexing" | "error" | "idle";
  error?: string;
  building: boolean;
}

// ── Local models (the app-wide Models view; contract: /api/local/*) ──

/** "gguf/mlx" lists both; the server keeps rows tagged gguf or mlx. */
export type LocalCatalogFormat = "gguf" | "mlx" | "gguf/mlx";
export type LocalCatalogSort = "downloads" | "likes" | "trending";
export type LocalCatalogTrust = "verified" | "official" | "converter";

export interface LocalCatalogQuery {
  q?: string;
  format?: LocalCatalogFormat;
  sort?: LocalCatalogSort;
  limit?: number;
  cursor?: string;
}

export interface CatalogModel {
  /** "owner/name" */
  id: string;
  author: string;
  downloads: number;
  likes: number;
  gated: boolean;
  trust: LocalCatalogTrust[];
  tags: string[];
  pipeline_tag: string;
  /** RFC 3339 */
  last_modified: string;
}

/** `next` is "" on the last page. */
export interface CatalogPage {
  models: CatalogModel[];
  next: string;
}

export interface CatalogFile {
  path: string;
  size: number;
  sha256: string;
  downloadable: boolean;
  installed: boolean;
  mmproj: boolean;
  /** Set only on downloadable model files. An estimate, never a guarantee. */
  fit?: "full" | "partial" | "too_large";
  /** Weights plus a 5% compute buffer: the least VRAM that loads the file. */
  required_bytes?: number;
  /** Full GPU offload at the default context. */
  ideal_bytes?: number;
  /** System RAM the model needs: the required figure on unified memory, else ideal. */
  ram_bytes?: number;
}

export interface CatalogFilesResponse {
  files: CatalogFile[];
  /** False where this platform has no llama-server, so a download could never start. */
  downloads_supported: boolean;
  /** Total physical memory of this machine. Absent or 0 when unknown. */
  memory_bytes?: number;
}

export interface CatalogCardResponse {
  /** The model card with its frontmatter removed. "" when the repo has no card. */
  markdown: string;
}

export interface CatalogArchResponse {
  /** The GGUF architecture, e.g. "qwen3moe". "" when the repo has none. */
  architecture: string;
  /** Whether llama.cpp builds that architecture as a mixture-of-experts model. */
  moe: boolean;
}

export type LocalDownloadState =
  | "queued"
  | "downloading"
  | "verifying"
  | "completed"
  | "failed"
  | "cancelled";

export interface LocalDownloadJob {
  id: string;
  repo: string;
  file: string;
  /** The vision projector downloaded with the model, or "" when there is none. */
  mmproj_file: string;
  done: number;
  total: number;
  state: LocalDownloadState;
  error: string;
  /** Set when the job completed. */
  model_id: string;
}

export interface LocalDownloadsResponse {
  /** Newest first. */
  jobs: LocalDownloadJob[];
}

export interface StartLocalDownloadRequest {
  repo: string;
  file: string;
  /** Omitted entirely (never "") when the repo has no single projector file. */
  mmproj_file?: string;
}

export type LocalModelState = "stopped" | "starting" | "ready";

export interface LocalModel {
  /** "local/..." */
  id: string;
  source: "builtin" | "installed";
  repo: string;
  file: string;
  size: number;
  engine: "llamacpp" | "mlx";
  registered: boolean;
  enabled: boolean;
  port: number;
  max_parallel: number;
  context_size: number;
  state: LocalModelState;
  error: string;
}

export interface LocalModelsResponse {
  /** Sorted by id. */
  models: LocalModel[];
}

/**
 * Payload of the `local_model_state` SSE event. `removed` is sent after a
 * model is removed; it is an event state only, not a LocalModel state.
 */
export interface LocalModelStateEvent {
  id: string;
  state: LocalModelState | "removed";
  error: string;
}

/** Whether the local OpenAI/Anthropic-compatible API server is running. */
export type LocalServerStatus = "stopped" | "listening" | "port_in_use" | "error";

/** GET/PUT /api/local/server. `api_key` itself is never part of this shape. */
export interface LocalServerInfo {
  enabled: boolean;
  /** 1024..65535. */
  port: number;
  /** 1..16. */
  max_loaded: number;
  api_key_set: boolean;
  status: LocalServerStatus;
  /** Set when status is "error"; empty otherwise. */
  error: string;
  /** Origin the server listens on, e.g. http://127.0.0.1:8080. Empty when not listening. */
  base_url: string;
}

/** PUT /api/local/server body. Exactly these three fields. */
export interface UpdateLocalServerRequest {
  enabled: boolean;
  port: number;
  max_loaded: number;
}

/** POST /api/local/server/key. The key is returned once and never again. */
export interface LocalServerKeyResponse {
  api_key: string;
}

/** Lifecycle state of a project's Velo snapshot watcher (the server's `state`). */
export type VeloState = "disabled" | "starting" | "running" | "external" | "error";

/** GET /api/velo/status and PUT /api/velo. Field names mirror the server's JSON,
 * including `last_snapshot` (not camelCase). */
export interface VeloStatus {
  enabled: boolean;
  state: VeloState;
  /** True while the watcher is starting or still taking its first snapshot. */
  initializing?: boolean;
  pid?: number;
  binary?: string;
  version?: string;
  store?: string;
  last_snapshot?: string;
  message?: string;
  /** The user-configured override ("" when automatic). Write this back, never
   *  `binary`, which is the resolved version-specific path. */
  configured_binary?: string;
}

/** One snapshot touching a file, from GET /api/velo/file-history. */
export interface VeloFileVersion {
  snapshot: string;
  date: string;
  /** A, M, D or R (rename). */
  status: string;
  tags?: string[];
}

export interface VeloFileHistory {
  enabled: boolean;
  versions: VeloFileVersion[];
  has_more: boolean;
}

export interface VeloDiffLine {
  kind: string; // context | delete | insert
  text: string;
  old_line?: number;
  new_line?: number;
}

/** Change ranges are 0-based half-open line ranges (old = snapshot, new = current). */
export interface VeloDiffHunk {
  old_start: number;
  old_end: number;
  new_start: number;
  new_end: number;
  lines: VeloDiffLine[];
}

export interface VeloFileDiff {
  snapshot: string;
  /** "current" (working file) or an earlier snapshot id. */
  against: string;
  status: "identical" | "diff" | "binary" | "too_large";
  /** The selected snapshot contains the file. */
  snapshot_exists: boolean;
  /** The against side (working file or earlier snapshot) contains the file. */
  against_exists: boolean;
  /** Working-tree hash; set only when against is "current". */
  current_hash: string;
  is_binary: boolean;
  message?: string;
  hunks: VeloDiffHunk[];
}
