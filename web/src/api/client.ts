import type {
  AutoShareConfig,
  ShareStatus,
  ChatResponse,
  SessionInfo,
  SessionDetail,
  SessionListResponse,
  ModelInfo,
  AgentInfo,
  AgentRun,
  TodoUpdatedEvent,
  GitStatus,
  GitDiffFile,
  GitCommit,
  GitConflictChunkRequest,
  GitConflictChunks,
  GitConflictResolveRequest,
  GitOperationRequest,
  GitOperationResult,
  GitWorkspace,
  GitHunkRequest,
  GitRefActionRequest,
  GitRefActionResult,
  GitSquashRequest,
  GitBranches,
  GitPushRequest,
  GitStash,
  GitWorktree,
  ThemeResponse,
  TUIStatus,
  LSPStatus,
  MCPStatus,
  MCPClientStatus,
  MCPClientConnectResult,
  MCPCloudStatus,
  ThemesListResponse,
  AppearanceThemesResponse,
  AppearanceSettings,
  AppearanceSettingsPatch,
  ConvertedTheme,
  FileStatus,
  Project,
  ProjectGroup,
  ServerProjectTabs,
  ServerProjectBrowsers,
  ServerProjectTerminals,
  BrowseResponse,
  DirectoryEntry,
  PermissionsResponse,
  PermissionModeConfigResponse,
  PermissionRule,
  AutoGrantsResponse,
  RevokeAutoGrantResponse,
  BashRulesDelta,
  MemoryStatusResponse,
  UsageSummary,
  PluginInfo,
  InstallPluginResult,
  IntentPackageInfo,
  CommandEntry,
  SkillEntry,
  ManageableSkillsResponse,
  CronJob,
  CronJobsResponse,
  CronJobPatchRequest,
  CronJobWriteRequest,
  CronOutboxResponse,
  CronRunsResponse,
  CronRun,
  CronTargetsResponse,
  ReminderItem,
  ReminderItemKind,
  ReminderItemListParams,
  ReminderItemListResponse,
  ReminderItemPatchRequest,
  ReminderItemWriteRequest,
  FileChange,
  ChangeDiff,
  SyncStatusResponse,
  SyncLoginStartResponse,
  SyncLoginPollResponse,
  PermissionDecision,
  TTSEngine,
  TTSConfig,
  TTSStatus,
  TTSPlayback,
  TTSSampleResult,
  STTSettings,
  STTTranscribeResult,
  TTSInstallState,
  PortMapView,
  HtrForwardStatus,
  PortMapTarget,
  ContextBudgetReport,
  VaultItem,
  VaultItemMeta,
  VaultStatus,
  VeloStatus,
  VeloFileHistory,
  VeloFileDiff,
  VaultGenOptions,
  UpstashAccount,
  UpstashAccountInput,
  UpstashAccountsResponse,
  UpstashBoxesResponse,
  UpstashLoginStateAssignment,
  UpstashLoginStatesResponse,
  UpstashSettings,
  UpstashSettingsInput,
  ChatVerbosityConfig,
  ChatVerbosityResponse,
  QuickActionsConfig,
  QuickActionsResponse,
  PendingRewind,
  PreparePendingRewindRequest,
  PulsePage,
  McpAppResource,
  UmlResponse,
  UmlStatusResponse,
  LocalCatalogQuery,
  CatalogPage,
  CatalogCardResponse,
  CatalogArchResponse,
  CatalogFilesResponse,
  LocalDownloadJob,
  LocalDownloadsResponse,
  StartLocalDownloadRequest,
  LocalModelsResponse,
  LocalServerInfo,
  LocalServerKeyResponse,
  UpdateLocalServerRequest,
} from "./types";

import { isEnvTemplateURL } from "../lib/dbConnectTemplate";
import { noteSessionRevision } from "../lib/sessionRevision";
import type { ViewerState } from "../lib/viewerContext";

/** Speech summarising: shortens assistant text before TTS reads it aloud.
 *  `model` empty resolves at call time to small -> main. `enabled` is ALWAYS
 *  serialised (never omitted), so the UI never has to guess between "off" and
 *  "not loaded yet". */
/** One window's open file tabs, as PUT to /api/editor-tabs. Paths and flags
 *  only: never file contents. */
export interface EditorTabsPayload {
  viewer_id: string;
  tabs: { project: string; path: string; active: boolean; dirty: boolean }[];
}

export interface SpeechSummaryConfig {
  model: string;
  enabled: boolean;
}

/**
 * A well-known Microsoft Office add-in directory offered as a permission
 * preset in Settings -> Paths & Uploads. Granting one appends `path` to
 * `extra_allowed_paths`; there is no separate Office permission store.
 */
export interface OfficeAddinPath {
  /** Stable id ("excel", "word", ...) used as a React key. */
  app: string;
  label: string;
  path: string;
  /** The directory is present right now (Office creates `wef` on first sideload). */
  exists: boolean;
  /** The preset can be granted: its parent directory exists. */
  available: boolean;
  /** Already present in extra_allowed_paths (root-normalized server-side). */
  allowed: boolean;
  /** Raw extra_allowed_paths entry that matched, e.g. a "~/..." or trailing-slash form. */
  allowed_path?: string;
  /** Platform caveat, e.g. the Windows shared-folder catalog note. */
  note?: string;
}

/**
 * One Office add-in folder's OS access report, returned after a save. On macOS
 * the server's folder read is what raises the "access data from other apps"
 * consent dialog; Windows and Linux report filesystem access instead.
 */
export interface OfficeAddinAccessResult {
  app: string;
  path: string;
  status: "granted" | "denied" | "not_required" | "not_determined" | "missing" | "unknown";
  message?: string;
  /** The server opened the relevant System Settings pane for the user. */
  opened_settings?: boolean;
}

export interface CompactConfig {
  enabled: boolean;
  summary_provider: string;
  summary_model: string;
  token_threshold: number;
  max_input_tokens: number;
  keep_recent_turns: number;
  keep_recent_tokens: number;
  min_messages: number;
  summary_timeout_seconds: number;
  summary_first_token_timeout_seconds: number;
  summary_max_retries: number;
  max_summary_input_tokens: number;
}

/**
 * Speech-summary settings. The model rewrites an assistant message into spoken
 * prose (code described, not read aloud) before TTS synthesises it, and
 * `enabled` gates that entirely. It defaults to TRUE — unlike every other model
 * gate in this file — so a fresh install speaks summaries.
 */
export interface SpeechSummaryConfig {
  model: string;
  enabled: boolean;
}

export interface AutoPermissionConfig {
  enabled?: boolean;
  model?: string;
  allow_destructive?: boolean;
  prompt?: string;
  max_context_bytes?: number;
  max_context_sources?: number;
  max_context_lines_per_source?: number;
  min_confidence?: number;
  grants?: unknown[];
  /** Concern categories the user has switched OFF enforcing — see
   *  {@link RelaxableConcern}. Absent or empty means every category is
   *  enforced (the default), so the field is a negative set on purpose. */
  relaxed_concerns?: string[];
}

/** One judge concern category that can be switched off in Settings → Permissions.
 *  Served by GET /api/config/ocode/permissions-concerns so the checkbox list can
 *  never drift from the Go rubric; `note` carries the caveat for categories a
 *  deterministic Go guard already covers. */
export interface RelaxableConcern {
  key: string;
  label: string;
  note?: string;
}

export interface DiscoveryConfig {
  enabled: boolean;
  embedding_model: string;
  embedding_backend: string;
  local_model_status: string;
  local_server_url: string;
  pinned_skills: string[];
  ignore_paths: string[];
}

/** Discovery settings plus live runtime status (GET /api/sessions/:id/discovery).
 *  The config half always arrives; the runtime half is meaningful only when
 *  `live` is true (no agent reachable, or a turn is mid-flight and the unsafe
 *  read was skipped). Mirrors the TUI's /discover status. */
export interface DiscoveryStatus extends DiscoveryConfig {
  live: boolean;
  active: boolean;
  init_error?: string;
  judge?: string;
  judge_vetoed: number;
  mcp_total: number;
  skill_total: number;
  attached_skills: string[];
  attached_mcp: string[];
  attached_md: string[];
  all_skills: string[];
  all_mcp: string[];
  all_md: string[];
  md_pending: number;
}

export interface TUISettings {
  theme: string;
  mouse: boolean | null;
  scroll_speed: number;
  keybinds: Record<string, string>;
  leader_timeout: number;
  branchless: boolean;
}

export interface ImageGenConfig {
  enabled: boolean;
  provider: string;
  model: string;
  output_path?: string;
  timeout?: number;
}

// VideoGenConfig / AudioGenConfig mirror the Go structs behind
// /api/config/ocode/{videogen,audiogen}.
export interface VideoGenConfig {
  enabled: boolean;
  model: string;
  output_path?: string;
  timeout?: number;
  aspect_ratio?: string;
  resolution?: string;
}

export interface AudioGenConfig {
  enabled: boolean;
  model: string;
  voice?: string;
  output_path?: string;
  timeout?: number;
}

// HtrStatus is the managed `htrcli serve` daemon snapshot (Settings > Browser).
// Field names mirror the Go `htrStatusResponse` tags exactly — a mismatch here
// renders as `undefined` in the UI rather than as a type error, because the
// payload arrives as parsed JSON.
export interface HtrStatus {
  enabled: boolean;
  running: boolean;
  managed: boolean;
  addr: string;
  port: number;
  socket: string;
  binary: string;
  /** "shared" = htrcli's own singleton, "private" = legacy ocode-managed, "" = HTR off. */
  mode?: string;
  /** ocode may use this daemon but must never start one. */
  adopt_only?: boolean;
  /** Why adopt-only is in effect, naming the file to fix or the command to run. */
  notice?: string;
  /** "htrcli-config" | "ocode-config" | "none" | "generated" | "". Never the token. */
  token_source?: string;
  /** htrcli's own config, the source of the shared coordinates. */
  config_path?: string;
  /** Live daemon pid from ocode's owner marker; 0 unless `running`. */
  daemon_pid?: number;
  /**
   * True only when ocode itself spawned the daemon and may therefore stop it.
   * The Stop button must be gated on this: a daemon ocode did not start (a
   * second ocode instance's, or the user's own `htrcli serve`) is never killed
   * on ocode's initiative.
   */
  started_by_ocode?: boolean;
  error?: string;
  /** Present only on a stop response: false is a refusal, not a failure. */
  stopped?: boolean;
  reason?: string;
}

// BrowserConfig is the embedded-browser settings, including the HTR companion.
// htr_shared/htr_token_set are REPORT-ONLY: config.SaveOcodeHTRConfig takes no
// parameter for browser.htr_shared or browser.htr_token, so neither key can be
// written through this API. They are shown as provenance for values the user
// edits in ocodeconfig.json — never as inputs, which would look editable and
// then silently fail to persist. htr_token_set is a boolean for the same reason
// the value is absent: the bearer token must not cross the wire.
export interface BrowserConfig {
  chrome_path: string;
  idle_timeout_minutes: number;
  screencast_quality: number;
  htr_enabled?: boolean;
  htr_extension_path?: string;
  htrcli_path?: string;
  /** Configured legacy private-daemon port. Shared mode ignores it. */
  htr_port?: number;
  /** Configured legacy private-daemon socket. Shared mode ignores it. */
  htr_socket_path?: string;
  htr_native_host_name?: string;
  htr_shared?: boolean;
  htr_token_set?: boolean;
  /** The port ocode actually uses, resolved from htrcli's config in shared mode. */
  effective_port?: number;
  effective_socket?: string;
  token_source?: string;
  adopt_only?: boolean;
  config_path?: string;
}

// BrowserConfigSaveResult is the PUT /api/config/ocode/browser reply. It is NOT
// a full BrowserConfig: only what the save actually wrote comes back, so every
// derived field (effective_port, effective_socket, token_source, config_path,
// htr_shared, htr_token_set) is absent and must be re-read with a GET.
export interface BrowserConfigSaveResult {
  chrome_path: string;
  idle_timeout_minutes: number;
  screencast_quality: number;
  htr_enabled?: boolean;
  htr_port?: number;
  htr_socket_path?: string;
  htr_native_host_name?: string;
  /** A live start/stop triggered by htr_enabled failed; HTTP is still 200. */
  htr_error?: string;
}

// HtrTab is one browser tab connected to the managed HTR daemon.
export interface HtrTab {
  id: number;
  url: string;
  title: string;
  active: boolean;
  browser?: string;
  /** Embedding-host label the daemon stamped from the owning connection
   *  ("ocode" for ocode's managed Chrome). Absent for standalone browsers
   *  and for daemons/extensions that predate the field. */
  origin?: string;
}

// Base path for API calls. When the SPA is served under a tailscale --set-path
// prefix (e.g. /<sessionID>), API calls must include the prefix or the tailscale
// proxy routes them to whichever session owns the root path. The /rc command
// embeds the same prefix in the opened URL, so derive BASE from the current
// location: everything before the trailing "/session/<id>" is the prefix.
// Any other path is a mount root (the desktop share lands on /desktop/, the
// only other SPA route is "*" = home), so the whole path minus its trailing
// slash is the prefix; plain "/" yields "". web/index.html applies the same
// rule to inject <base href> before the relative asset tags are parsed, and
// the value is passed to <BrowserRouter basename=...> in main.tsx so client
// navigation stays in sync.
export const _basePath = (() => {
  const path = window.location.pathname;
  const m = path.match(/^(.*?)\/session\/[^/]+$/);
  return m ? m[1] : path.replace(/\/+$/, "");
})();
const BASE = _basePath;

// Configurable backend origin (same-origin by default). When set via
// /api/config/ocode/backend, all API/SSE calls are routed to that origin.
// Empty means same-origin (existing behavior). Allowed values are
// http://localhost[:port] or http://127.0.0.1[:port] — local dev origins
// only. Config/auth sync is a separate flow (/api/sync/*) and never uses
// this override.
let backendBase: string | null = null;

export function getApiBackendBase(): string | null {
  return backendBase;
}

export function setApiBackendBase(url: string | null): void {
  if (!url || url.trim() === "") {
    backendBase = null;
    return;
  }
  backendBase = url.trim().replace(/\/+$/, "");
}

export async function initBackendBase(): Promise<string | null> {
  try {
    // Fetch via same-origin (backendBase is still null here) to discover the
    // configured backend without creating a circular dependency on the switch.
    const headers = new Headers();
    headers.set("Content-Type", "application/json");
    for (const [k, v] of Object.entries(authHeaders())) headers.set(k, v);
    const res = await fetch(`${BASE}/api/config/ocode/backend`, { headers });
    if (!res.ok) return backendBase;
    const data = (await res.json()) as { backend_url?: string };
    if (data.backend_url) {
      setApiBackendBase(data.backend_url);
    } else {
      setApiBackendBase(null);
    }
    return backendBase;
  } catch {
    return backendBase;
  }
}

// Auth token resolution, in priority order:
//   1. URL fragment (#token=...) — set by `ocode remote --web`'s one-time
//      browser-open URL. Read once, cached to sessionStorage, then the
//      fragment is stripped via history.replaceState so it never survives
//      a copy-paste of the URL or shows up in browser history.
//   2. sessionStorage (ocode.remoteToken) — the fragment token, cached
//      across reloads within the same tab session.
//   3. A persistent "this tab is a remote session" marker with no token —
//      set alongside (1)/(2) and never cleared by reportAuthFailure's token
//      wipe, so a reload after the server invalidates the cached token still
//      resolves isRemoteSession()=true (and authToken()="", which the App
//      guard below already treats as "show RemoteReconnect") instead of
//      silently falling through to the legacy /rc path.
//   4. ?token=... query string — the existing /rc (remote control) path.
// Fragments are never sent in HTTP requests, so (1)/(2)/(3) never reach
// server or proxy logs; (4) is a weaker, pre-existing mechanism kept for /rc.
const REMOTE_TOKEN_STORAGE_KEY = "ocode.remoteToken";
const REMOTE_SESSION_MARKER_KEY = "ocode.remoteSessionMarker";

function markRemoteSession(): void {
  try {
    sessionStorage.setItem(REMOTE_SESSION_MARKER_KEY, "1");
  } catch {
    // sessionStorage unavailable — the marker only helps a reload survive a
    // cleared token, which needs sessionStorage anyway. Not fatal.
  }
}

function resolveInitialToken(): { token: string; isRemote: boolean } {
  const hashParams = new URLSearchParams(
    window.location.hash.replace(/^#/, ""),
  );
  const fragmentToken = hashParams.get("token");
  if (fragmentToken) {
    try {
      sessionStorage.setItem(REMOTE_TOKEN_STORAGE_KEY, fragmentToken);
    } catch {
      // sessionStorage unavailable (privacy mode, etc.) — the token still
      // works for this page load via the returned value; it just won't
      // survive a reload. Not fatal.
    }
    markRemoteSession();
    const url = new URL(window.location.href);
    url.hash = "";
    window.history.replaceState(null, "", url.toString());
    return { token: fragmentToken, isRemote: true };
  }

  let cached: string | null = null;
  try {
    cached = sessionStorage.getItem(REMOTE_TOKEN_STORAGE_KEY);
  } catch {
    cached = null;
  }
  if (cached) {
    markRemoteSession();
    return { token: cached, isRemote: true };
  }

  let hasMarker = false;
  try {
    hasMarker = sessionStorage.getItem(REMOTE_SESSION_MARKER_KEY) === "1";
  } catch {
    hasMarker = false;
  }
  if (hasMarker) {
    return { token: "", isRemote: true };
  }

  const queryToken =
    new URLSearchParams(window.location.search).get("token") ?? "";
  return { token: queryToken, isRemote: false };
}

const { token: _token, isRemote: _isRemoteSession } = resolveInitialToken();

// Registered by App.tsx for a remote session only. Fired by reportAuthFailure
// so the app can render RemoteReconnect immediately on a 401, without
// waiting for the user to reload the tab.
let onAuthFailure: (() => void) | null = null;

/** Registers (or clears, with null) the handler reportAuthFailure calls. */
export function setAuthFailureHandler(fn: (() => void) | null): void {
  onAuthFailure = fn;
}

/**
 * Called with a response's HTTP status after any remote-mode API call. A 401
 * means the server likely restarted (a fresh random token) and this tab's
 * cached token is now stale/invalid — every further call would 401 forever
 * with no explanation. Clears the cached token (the persistent marker above
 * keeps isRemoteSession() true regardless) and notifies the registered
 * handler so the app can switch to RemoteReconnect right away.
 *
 * `_isRemoteSession` never changes after module load — a genuinely fresh
 * non-remote server also returning 401 (wrong password) must not trip this;
 * gating on it (not just the status code) keeps that case a plain
 * unauthorized error instead of a false "reconnect" prompt.
 *
 * Exported so eventBus's long-lived SSE stream (which doesn't go through
 * fetchJSON/fetchEmpty/authedFetch below) can report its own non-2xx
 * responses too — after a server restart, the SSE stream is often the
 * *first* thing to 401, since it's the one connection every page keeps
 * open continuously.
 */
export function reportAuthFailure(status: number): void {
  if (status !== 401 || !_isRemoteSession) return;
  try {
    sessionStorage.removeItem(REMOTE_TOKEN_STORAGE_KEY);
  } catch (err) {
    console.error(
      "client: failed to clear stale remote token from sessionStorage",
      err,
    );
  }
  // Purge offline cache on auth failure (best-effort, non-blocking).
  import("../lib/offlineDb")
    .then(({ OfflineDB }) => new OfflineDB().clearAll())
    .catch(() => {});
  onAuthFailure?.();
}

/** True when this tab's token came from a `--remote` server's URL fragment
 *  (or its sessionStorage cache) rather than the legacy /rc ?token= path.
 *  Used to pick stricter, header-only auth for endpoints that also accept
 *  query-string tokens today (see TerminalPanel's WS connection). */
export function isRemoteSession(): boolean {
  return _isRemoteSession;
}

/** Returns auth headers for fetch() calls. Exported for components that use raw
 *  fetch or EventSource (which cannot set headers). */
// Streams an authenticated file/archive response without reading the body, so
// saveResponseAsFile can forward it (desktop) or turn it into a blob (browser).
async function fileStreamResponse(url: string): Promise<Response> {
  const res = await fetch(apiPath(url), { headers: authHeaders() });
  if (!res.ok) {
    const err = (await res.json().catch(() => ({ error: res.statusText }))) as { error?: string };
    throw new Error(err.error || res.statusText);
  }
  return res;
}

export function authHeaders(): Record<string, string> {
  return _token ? { Authorization: `Bearer ${_token}` } : {};
}

/** Returns the auth token string. Useful for EventSource URLs. */
export function authToken(): string {
  return _token;
}

/**
 * fetch() wrapper for API calls. Injects the auth bearer token (when the SPA
 * was opened with ?token=... or behind an authenticated server) and the SPA
 * base path (when served under a proxy prefix). Always use this instead of a
 * raw fetch() for any /api call — raw fetches hit the auth middleware with no
 * credentials, which returns 401 "unauthorized", trips the rate limiter
 * (429 "too many requests"), and makes the non-JSON error body fail .json().
 */
export async function authedFetch(
  path: string,
  init: RequestInit = {},
): Promise<Response> {
  const headers = new Headers(init.headers);
  if (!headers.has("Content-Type"))
    headers.set("Content-Type", "application/json");
  for (const [k, v] of Object.entries(authHeaders())) headers.set(k, v);
  const res = await fetch(apiPath(path), { ...init, headers });
  if (!res.ok) reportAuthFailure(res.status);
  return res;
}

/** Prepends the current SPA base path to an API or SSE path.
 *  When a backend origin is configured, the absolute origin is prepended
 *  (e.g. http://localhost:4096/api/...), otherwise same-origin relative.
 *  SSE/EventSource URLs and upload URLs all flow through here. */
export function apiPath(path: string): string {
  const withBase = `${BASE}${path}`;
  if (backendBase) {
    return `${backendBase}${withBase}`;
  }
  return withBase;
}

/** Returns the URL prefix for proxying API calls to a remote host's
 *  `ocode serve --remote` instance. Empty for local (no host); otherwise
 *  `/api/remote/<encoded-host>` so the local server reverse-proxies the
 *  request to the correct remote. The host string is URI-component-encoded
 *  (e.g. `user@host` → `user%40host`, `wsl:Ubuntu` → `wsl%3AUbuntu`). */
export function remoteApiBase(host?: string): string {
  if (!host) return "";
  return `/api/remote/${encodeURIComponent(host)}`;
}

/** Returns a WebSocket URL for the given API path, respecting the configured
 *  backend origin. Handles both same-origin (uses window.location.host) and
 *  absolute backendBase (derives host/protocol from the backend URL). */
export function apiWsPath(path: string): string {
  const httpUrl = apiPath(path);
  if (httpUrl.startsWith("http://") || httpUrl.startsWith("https://")) {
    const u = new URL(httpUrl);
    u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
    return u.toString();
  }
  const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${window.location.host}${httpUrl}`;
}

/** Shared browse-URL normalization (see lib/browseURL.ts). Re-exported here so
 *  existing imports from "@/api/client" keep working; the store and the proxy
 *  path share the same function via lib/browseURL to avoid drift. */
import { normalizeBrowseURL } from "../lib/browseURL";
export { normalizeBrowseURL };

/** Per-window id shared with the ProfileSwitcher (see lib/windowId.ts). Chat
 *  requests must bind to the same window whose active profile the pill set, or
 *  a profile switch is invisible to the session. */
import { getWindowId } from "../lib/windowId";
import { decodeRemoteFileContent, loadRemoteFile } from "../lib/remoteFileLoad";

// projQuery appends ?project=<root> for endpoints that select a registered
// project root via the query string (git + fs mutation endpoints).
function projQuery(
  project?: string,
  host?: string,
  extra?: Record<string, string>,
): string {
  const params = new URLSearchParams();
  if (project) params.set("project", project);
  if (host) params.set("host", host);
  for (const [k, v] of Object.entries(extra ?? {})) params.set(k, v);
  const q = params.toString();
  return q ? `?${q}` : "";
}

/** projQuery for a URL that ALREADY carries a query string: the separator has
 *  to be "&", not a second "?". */
function projQueryAppend(project?: string, host?: string): string {
  const q = projQuery(project, host);
  return q ? `&${q.slice(1)}` : "";
}

/** Non-2xx response from fetchJSON. Carries the HTTP status so callers can
 *  tell a terminal answer (404/409: the thing no longer exists / already
 *  changed) from a retryable failure (network, 5xx). `body` is the parsed
 *  error JSON, so a 409 from setBrowserTabs exposes its `projects`. */
export class ApiError extends Error {
  readonly status: number;
  readonly body: unknown;
  constructor(message: string, status: number, body?: unknown) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

/**
 * Reads a non-2xx body without assuming it is JSON. Many Go handlers answer
 * with http.Error (plain text), where res.json() would throw and lose the
 * server's reason, and res.statusText is "" over HTTP/2 and in WKWebView.
 * Returns the parsed object when the body is a JSON object, else
 * `{ error: <trimmed text> }`.
 */
async function readErrorBody(
  res: Response,
): Promise<{ message?: string; error?: string }> {
  // A body that fails to read falls back to statusText, as res.json().catch did.
  const text = await res.text().catch(() => "");
  try {
    const parsed: unknown = JSON.parse(text);
    if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as { message?: string; error?: string };
    }
  } catch {
    // intentionally not logged: plain-text error body is the expected case
  }
  const trimmed = text.trim();
  return { error: trimmed !== "" ? trimmed : res.statusText };
}

export async function fetchJSON<T>(
  path: string,
  init?: RequestInit,
  host?: string,
  projectPath?: string,
): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type"))
    headers.set("Content-Type", "application/json");
  for (const [k, v] of Object.entries(authHeaders())) headers.set(k, v);
  if (host && projectPath) headers.set("X-Ocode-Project", projectPath);
  const prefixed = host ? `${remoteApiBase(host)}${path}` : path;
  const res = await fetch(apiPath(prefixed), { ...init, headers });
  if (!res.ok) {
    reportAuthFailure(res.status);
    const err = await readErrorBody(res);
    throw new ApiError(err.message || err.error || res.statusText, res.status, err);
  }
  // Guard the success path: a 2xx response with an empty or non-JSON body
  // (server bug, proxy misconfig, HTML SPA fallback for an unknown /api
  // route) makes bare res.json() throw WebKit's cryptic
  // "SyntaxError: The string did not match the expected pattern" in the
  // desktop WKWebView (Chrome says "Unexpected token ... in JSON").
  // Parse defensively so callers get a readable ApiError naming the route.
  // NOTE: an empty body resolves undefined (cast to T). Every current
  // empty-2xx endpoint routes through fetchEmpty/authedFetch instead, so no
  // caller depends on this — but a future fetchJSON caller doing
  // `const s = await api.x(); s.field` on an empty body would get a
  // runtime TypeError with no compiler warning. Prefer fetchEmpty for
  // empty-body endpoints; treat a fetchJSON undefined as a server bug.
  const text = await res.text();
  if (text.trim() === "") return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new ApiError(
      `Non-JSON response from ${path} (status ${res.status}, content-type ${res.headers.get("content-type") ?? "none"})`,
      res.status,
    );
  }
}

/**
 * A 204-style call. `host` mirrors `fetchJSON`'s third argument so a DELETE can
 * be routed to a remote project's server like every other verb — without it, a
 * project-scoped delete would silently hit the LOCAL server for a remote
 * project, which is the exact class of bug the host threading exists to prevent.
 * A non-2xx answer throws the same ApiError as fetchJSON, so the status survives.
 */
async function fetchEmpty(
  path: string,
  init?: RequestInit,
  host?: string,
  projectPath?: string,
): Promise<void> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type"))
    headers.set("Content-Type", "application/json");
  for (const [k, v] of Object.entries(authHeaders())) headers.set(k, v);
  if (host && projectPath) headers.set("X-Ocode-Project", projectPath);
  const prefixed = host ? `${remoteApiBase(host)}${path}` : path;
  const res = await fetch(apiPath(prefixed), { ...init, headers });
  if (!res.ok) {
    reportAuthFailure(res.status);
    const err = await readErrorBody(res);
    throw new ApiError(err.message || err.error || res.statusText, res.status, err);
  }
}

/**
 * Reads an SSE stream from an already-open fetch Response and dispatches each
 * frame's data to the handler registered for its event name (frames without an
 * `event:` line dispatch to `message`). Handles LF and CRLF frame separators,
 * multi-line `data:` fields, comment lines, and frames split across network
 * chunks; JSON `data:` payloads are parsed, anything else passes through as a
 * raw string. Resolves when the stream ends, rejects on network/parse errors
 * or when the request's AbortSignal aborts (abort the *fetch* itself — the
 * underlying body read rejects with AbortError and propagates here).
 *
 * This is the fetch-based counterpart to EventSource: it works for one-shot
 * request-scoped streams (file search, exports) that must carry Authorization
 * headers, must not auto-reconnect, and need abort-on-demand.
 */
export async function readSSEStream<T = unknown>(
  res: Response,
  handlers: Record<string, (data: T) => void>,
): Promise<void> {
  if (!res.body) throw new Error("response has no readable body");
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let eventName = "";
  let dataLines: string[] = [];

  const dispatch = () => {
    if (dataLines.length === 0 && !eventName) return; // comment-only frame
    const name = eventName || "message";
    const raw = dataLines.join("\n");
    dataLines = [];
    eventName = "";
    const handler = handlers[name];
    if (!handler) return;
    let payload: T;
    try {
      payload = JSON.parse(raw) as T;
    } catch {
      payload = raw as unknown as T;
    }
    handler(payload);
  };

  const dispatchFrame = (frame: string) => {
    for (const line of frame.split("\n")) {
      if (line.startsWith(":")) continue; // comment / keepalive
      if (line.startsWith("data:"))
        dataLines.push(line.slice(5).replace(/^ /, ""));
      else if (line.startsWith("event:")) eventName = line.slice(6).trim();
    }
    dispatch();
  };

  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    buffer = buffer.replace(/\r\n/g, "\n");
    let sep: number;
    while ((sep = buffer.indexOf("\n\n")) !== -1) {
      const frame = buffer.slice(0, sep);
      buffer = buffer.slice(sep + 2);
      dispatchFrame(frame);
    }
  }
  // Trailing frame without a final blank-line separator.
  if (buffer) dispatchFrame(buffer);
}

/** Calls one remote-host lifecycle endpoint (status/connect/restart). Those
 *  live at /api/remote/{host}/<action> on the LOCAL server, so the path is
 *  built here rather than via the host-prefixing fetchJSON. On a non-2xx the
 *  thrown Error carries the body's `error` and `stage` so the UI can say which
 *  stage failed (remote-connect / remote-kill / remote-register). */
async function remoteLifecycleRequest<T>(
  path: string,
  method: "GET" | "POST",
): Promise<T> {
  const res = await fetch(apiPath(path), { method, headers: authHeaders() });
  if (!res.ok) {
    reportAuthFailure(res.status);
    const body = (await res.json().catch((err: unknown) => {
      console.error(
        `remote lifecycle: non-JSON error body from ${path} (status ${res.status}):`,
        err,
      );
      return {};
    })) as { error?: string; stage?: string };
    const message = body.error || res.statusText || `HTTP ${res.status}`;
    throw new ApiError(body.stage ? `${message} (stage: ${body.stage})` : message, res.status);
  }
  const text = await res.text();
  if (!text.trim()) return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new Error(`Non-JSON response from ${path} (status ${res.status})`);
  }
}

// ── Connectors (web/desktop parity with the TUI /connect dialog) ──
// One method per route the Connectors settings section drives, all taking a
// trailing `host`. Credentials live in a per-machine auth store, so a connect
// call that silently dropped `host` would save the key on the wrong machine
// when the user is looking at a remote (SSH/WSL) project.
export type ConnectMethodKind = "apikey" | "oauth" | "plugin" | "remove";

export interface ConnectMethod {
  id: string;
  label: string;
  kind: ConnectMethodKind;
  /**
   * Completion modes the server honours for this method, when it has a choice
   * (["auto","manual"] for the OpenAI loopback login). Absent means exactly one
   * shape, so a client MUST NOT render a mode chooser — the server would ignore
   * the answer. Set by the server from oauthFlowTakesMode; see
   * handler_connect.go.
   */
  modes?: ("auto" | "manual")[];
}

export interface ConnectProvider {
  id: string;
  label: string;
  /** Symbol from auth.Status: a check/tick/cross plus an optional detail. */
  status: string;
  statusDetail: string;
  methods: ConnectMethod[];
  hasCredential: boolean;
  /** Credential kind (e.g. "api_key", "oauth"); absent when nothing is stored. */
  kind?: string;
  /** Masked credential, e.g. "sk-a••••b123". Never the real secret. */
  masked?: string;
}

export interface ConnectFlow {
  flowId: string;
  provider?: string;
  method?: string;
  /** "paste-code" | "local-callback" | "device-code" | "cookies" | "plugin" */
  kind: string;
  /** "waiting_input" | "waiting_browser" | "running" | "complete" | "failed" | "cancelled" */
  state: string;
  url?: string;
  userCode?: string;
  verificationUri?: string;
  instructions?: string;
  error?: string;
  account?: string;
}

export interface ConnectSetPayload {
  apiKey?: string;
  key?: string;
  accountId?: string;
  baseUrl?: string;
}

export interface ConnectFlowInput {
  code?: string;
  authToken?: string;
  ct0?: string;
}


// ── SQLite browser types (GET /api/db/info, /api/db/table, POST /api/db/query).

export interface DBTableInfo {
  name: string;
  type: "table" | "view";
  /** ANALYZE row estimate, or -1 when unknown. */
  rows: number;
}

export interface DBInfo {
  is_sqlite: boolean;
  path: string;
  tables?: DBTableInfo[];
}

export interface DBColumn {
  name: string;
  decl_type: string;
  not_null: boolean;
  default?: string;
  /** True when the database supplies a value on INSERT even without a `default`
   *  expression: an identity column has no pg_attrdef row. Absent for SQLite. */
  has_default?: boolean;
  /** Client-only hint for the row editor: the sampled rows prove this textual
   *  primary key holds UUIDv4 values (or its declared type is `uuid`). The
   *  editor pre-fills a fresh v4 id when the field is empty on insert. */
  uuid_like?: boolean;
  /** 1-based position in the primary key; 0 when not part of it. */
  pk: number;
  generated: boolean;
}

export interface DBIndex {
  name: string;
  unique: boolean;
  columns: string[];
  origin: string;
}

export interface DBForeignKey {
  from: string;
  table: string;
  to: string;
  /** The constraint spans several columns, so a single value cannot pick a parent row. */
  composite?: boolean;
}

export interface DBTableSchema {
  name: string;
  type: string;
  columns: DBColumn[];
  indexes: DBIndex[];
  foreign_keys: DBForeignKey[];
  ddl: string;
  rowid: boolean;
}

export interface DBResultColumn {
  name: string;
  decl_type: string;
}

export interface DBBlob {
  $blob: true;
  bytes: number;
  preview: string;
  data?: string;
  truncated?: boolean;
}

export type DBCell = null | number | string | boolean | DBBlob;

/**
 * A BLOB value being SENT to the server.
 *
 * Deliberately narrower than DBBlob: `bytes`, `preview` and `truncated` are
 * response-only (the server derives them from the stored bytes). A request that
 * claimed a `preview` would be describing data it does not have.
 */
export interface DBBlobInput {
  $blob: true;
  data: string;
}

/** A value as sent in a row insert/update. */
export type DBCellInput = DBCell | DBBlobInput;

export interface DBResultSet {
  columns: DBResultColumn[];
  rows: DBCell[][];
  row_count: number;
  truncated: boolean;
  elapsed_ms: number;
}

/** A saved Postgres connection. Its URL is never sent to the client. */
export interface DBConnectConnection {
  name: string;
  driver: string;
  /** True when the caller's surface holds an unlock grant for this connection. */
  unlocked: boolean;
  /** True when the connection's URL comes from an environment template
   *  ("${DATABASE_URL}") rather than a stored secret. */
  fromEnv: boolean;
  /** The dotenv file this connection reads, when one was selected. */
  envFile?: string;
  /** The saved SSH tunnel, when the connection has one. */
  tunnel?: DBConnectTunnelInfo;
}

/** A saved tunnel as the server reports it. The SSH password is never sent:
 *  `passwordSet` says whether one is stored, and an edit must re-enter it. */
export interface DBConnectTunnelInfo extends Omit<DBConnectTunnel, "password" | "auth_method"> {
  auth_method: "key" | "password" | "auto";
  passwordSet: boolean;
}

/** The wire shape of a saved tunnel: `password_set` is mapped to `passwordSet`. */
type DBConnectTunnelWire = Omit<DBConnectTunnelInfo, "passwordSet"> & {
  password_set: boolean;
};

/** The wire shape of a saved connection. The server spells the env flag
 *  `from_env`; `dbConnectList` maps it to `fromEnv` exactly once, here. */
type DBConnectConnectionWire = Omit<DBConnectConnection, "fromEnv" | "envFile" | "tunnel"> & {
  from_env?: boolean;
  env_file?: string;
  tunnel?: DBConnectTunnelWire;
};

/** The outcome of a connection test. A failure carries the server's message verbatim. */
export type DBConnectTestResult =
  | { ok: true; elapsedMs: number }
  | { ok: false; error: string; elapsedMs: number };

/** Maps a wire tunnel to its client shape, moving `password_set` to `passwordSet`. */
function mapTunnelInfo(t: DBConnectTunnelWire): DBConnectTunnelInfo {
  const { password_set, ...fields } = t;
  return { ...fields, passwordSet: password_set };
}

/** One connection that could not be unlocked. The message names a variable or
 *  a parameter, never a value. */
export interface DBConnectUnlockFailure {
  name: string;
  error: string;
}

export interface DBConnectUnlockResult {
  /** Connections now granted to this surface. */
  unlocked: string[];
  /** Connections this attempt could not grant; the rest may still have been
   *  granted (an obsolete template no longer blocks the others). */
  failed: DBConnectUnlockFailure[];
}

/** A Postgres query result. Values are JSON scalars, or objects for json/array columns. */
export interface DBConnectQueryResult {
  columns: string[];
  rows: unknown[][];
  truncated: boolean;
  /** Set only for a committed write; the rows are then empty. */
  rowsAffected: number | null;
}

/** One page of public table names. */
export interface DBConnectTablePage {
  tables: string[];
  hasMore: boolean;
}

/** A column of a Postgres table. `type` is the catalog type text; `pk` is the 1-based primary-key position, 0 when not part of it. */
export interface DBConnectColumn {
  name: string;
  type: string;
  pk: number;
  /** Optional: an older remote server omits these. The row editor treats an
   *  absent flag as false and an absent default as none, so a stale host keeps
   *  working instead of marking every column generated or required. */
  not_null?: boolean;
  default?: string;
  has_default?: boolean;
  generated?: boolean;
}

/** One page of a table's rows. Each row is in column order. */
export interface DBConnectBrowsePage {
  columns: DBConnectColumn[];
  rows: unknown[][];
  hasMore: boolean;
  primaryKey: string[];
}

export interface DBConnectBrowseOptions {
  sort: string;
  dir: "asc" | "desc";
  filter: string;
  limit: number;
  offset: number;
}

/** Where a dbconnect call runs. Omit it for a local project. For a remote project
 *  `host` and `projectPath` route the call through that host's server. */
export interface DBConnectTarget {
  host?: string;
  projectPath?: string;
}

export interface DBConnectTunnel {
  host: string;
  port?: number;
  /** A "${VAR}" reference for the ssh port; the server resolves it at unlock. */
  port_env?: string;
  local_port?: number;
  /** A "${VAR}" reference for the local port; the form does not edit it, so an edit carries it through. */
  local_port_env?: string;
  remote_host: string;
  remote_port?: number;
  /** A "${VAR}" reference for the remote DB port. */
  remote_port_env?: string;
  identity_file?: string;
  auth_method?: "key" | "password" | "auto";
  password?: string;
}

/** A remote project's host and its path. The path travels with the host: the
 *  host validates it against its own allowed roots. */
export interface DBRemoteTarget {
  host: string;
  projectPath: string;
}

/** The project an unlock resolves environment templates for. No project: `[]`.
 *  A local project: its path alone. A remote project: its path AND its host, as
 *  one unit, so the path can never reach the wrong server. */
export type DBUnlockScope = [] | [projectPath: string] | [projectPath: string, target: DBRemoteTarget];

export interface DBTableResponse {
  schema: DBTableSchema;
  result: DBResultSet;
  /**
   * Total rows matching the current filter, present only when the request asked
   * for a count (or a filter/sort), so the grid can say "1–100 of 4,231" instead
   * of guessing from the ANALYZE estimate. Undefined means "not counted".
   */
  total?: number;
  /**
   * Exact row keys, index-aligned with `result.rows`, for addressing a row in a
   * mutation.
   *
   * The values are STRINGS because `JSON.parse` turns a JSON integer into a
   * float64, and past 2^53 two adjacent ids collapse into the same number — so a
   * key rebuilt from the grid's cells can silently address the neighbouring row.
   * A `null` value is a NULL key component (an `IS NULL` predicate, not an empty
   * string), and a `null` ENTRY means that row's key could not be expressed
   * exactly, so the caller must fall back to building one from the cells.
   *
   * Absent entirely when the table has no addressable key (a view), or when the
   * server is older than this field.
   */
  row_keys?: (Record<string, string | null> | null)[];
  /**
   * Parent label for each foreign-key cell, keyed by the child column name and
   * index-aligned with `result.rows`. A `null` entry means no label: a NULL cell,
   * a dangling reference, or a parent with no label column. A column with no
   * label column is absent. Absent entirely when the server is older than this field.
   */
  fk_labels?: Record<string, (string | null)[]>;
}

/** One parent row offered by the foreign-key picker. */
export interface DBFKOption {
  /** Exact key as a string: store it unchanged, never round it through a number. */
  key: string;
  /** Null when the parent has no label column or the label is NULL. */
  label: string | null;
}

/** One page of the parent rows a foreign-key column can reference. */
export interface DBFKOptions {
  key_column: string;
  /** Empty when the parent has no label column. */
  label_column: string;
  rows: DBFKOption[];
  total: number;
}

/**
 * Wire normalization for the /api/db/* payloads.
 *
 * Every list field on these responses is an ARRAY by contract — the server
 * allocates empty slices rather than nil so `encoding/json` cannot emit null
 * (pinned by internal/dbbrowse's wire_contract_test.go). These normalizers exist
 * for the one case the server fix cannot cover: `/api/db/*` for a REMOTE
 * project is proxied to that machine's own `ocode serve --remote` binary, so a
 * freshly built bundle can be talking to a host still running an older server
 * that emits `"foreign_keys": null`. The SQLite preview dereferences these
 * fields unguarded (`schema.foreign_keys.length`), which surfaced to users as
 * "null is not an object (evaluating 'e.foreign_keys.length')" — a crash of the
 * whole preview pane, not a degraded section.
 *
 * Applied once here at the fetch boundary rather than with `?? []` at each
 * dereference, so no call site can forget it and no new one has to remember.
 */
function normalizeDBInfo(res: DBInfo): DBInfo {
  return res.tables ? res : { ...res, tables: [] };
}

function normalizeDBResult(res: DBResultSet): DBResultSet {
  return { ...res, columns: res.columns ?? [], rows: res.rows ?? [] };
}

function normalizeDBTableSchema(schema: DBTableSchema): DBTableSchema {
  return {
    ...schema,
    columns: schema.columns ?? [],
    indexes: (schema.indexes ?? []).map((ix) => (ix.columns ? ix : { ...ix, columns: [] })),
    foreign_keys: schema.foreign_keys ?? [],
  };
}

function normalizeDBTable(res: DBTableResponse): DBTableResponse {
  return { ...res, schema: normalizeDBTableSchema(res.schema), result: normalizeDBResult(res.result) };
}

/** Result of a confirmed write (row op, SQL write, or DDL). */
export interface DBExecResult {
  rows_affected: number;
  last_insert_id?: number;
  elapsed_ms: number;
}

/** One column in a guided CREATE TABLE / ADD COLUMN. */
export interface DBColumnDef {
  name: string;
  type?: string;
  not_null?: boolean;
  pk?: boolean;
  default?: string | null;
}

/** Query string for a BLOB-cell request: the row key travels as JSON, matching
 *  the shape the grid already builds for row edits. */
function dbBlobQuery(
  path: string,
  table: string,
  column: string,
  key: Record<string, DBCell>,
  projectRoot?: string,
): string {
  const q = new URLSearchParams({ path, table, column, key: JSON.stringify(key) });
  if (projectRoot) q.set("project_root", projectRoot);
  return q.toString();
}

/** Thrown when the local speech engine needs a one-time dependency install the
 *  user has not approved yet (HTTP 409, code `stt_install_required`). Retry
 *  `transcribeSpeech(..., { installApproved: true })` after confirming. */
export class STTInstallRequiredError extends ApiError {
  constructor(message: string) {
    super(message, 409);
    this.name = "STTInstallRequiredError";
  }
}

/** Message for a failed transcribe request: the JSON `error`, else the raw body. */
function sttErrorMessage(body: string, res: Response): string {
  if (body) {
    try {
      const parsed = JSON.parse(body) as { error?: unknown; message?: unknown };
      const msg = parsed.error ?? parsed.message;
      if (typeof msg === "string" && msg.trim()) return msg;
    } catch {
      // not JSON: the plain-text body is the message
    }
    return body;
  }
  return res.statusText || `request failed (${res.status})`;
}

async function transcribeAudio(
  audio: Blob,
  filename: string,
  installApproved = false,
): Promise<STTTranscribeResult> {
  const form = new FormData();
  form.append("audio", audio, filename);
  const path = installApproved ? "/api/stt/transcribe?install=1" : "/api/stt/transcribe";
  const res = await fetch(apiPath(path), {
    method: "POST",
    headers: authHeaders(),
    body: form,
  });
  if (!res.ok) {
    reportAuthFailure(res.status);
    const body = (await res.text().catch(() => "")).trim();
    if (res.status === 409) {
      // Only the speech endpoint's own code means "ask to install"; any other 409
      // (a proxy, a conflict) is an ordinary error.
      try {
        const parsed = JSON.parse(body) as { code?: unknown; error?: unknown };
        if (parsed.code === "stt_install_required" && typeof parsed.error === "string") {
          throw new STTInstallRequiredError(parsed.error);
        }
      } catch (e) {
        if (e instanceof STTInstallRequiredError) throw e;
      }
    }
    throw new ApiError(sttErrorMessage(body, res), res.status);
  }
  return (await res.json()) as STTTranscribeResult;
}

/** A session's goal (/goal). `active` is true only while the goal is still
 *  pursued; a met or impossible goal reports `active: false` with its status. */
export interface SessionGoal {
  active: boolean;
  condition: string;
  status: string;
  turns: number;
  last_reason: string;
  status_text: string;
}

/**
 * `/api/appearance/theme/{id...}` takes the whole id as one wildcard, so a
 * theme id's slashes belong to the path. Encode each segment, but keep the
 * `vscode:` scheme readable so server logs and errors show the id the theme
 * list returned.
 */
function appearanceThemePath(id: string): string {
  const encoded = id
    .split("/")
    .map((segment) => encodeURIComponent(segment).replace(/%3A/gi, ":"))
    .join("/");
  return `/api/appearance/theme/${encoded}`;
}

/** Hub routes read `host` from the query; fetchJSON's host only routes the request. */
function hubQuery(project: string, host?: string): string {
  return `project=${encodeURIComponent(project)}${host ? `&host=${encodeURIComponent(host)}` : ""}`;
}

/**
 * A cloud connector route with its query. `project` is added ONLY for kakiit
 * hub connections (their tokens are registered in that project's manager); a
 * local connector omits it and uses the default manager. Host routing is the
 * caller's `host` argument, as for every other fetchJSON call.
 */
function cloudRoute(route: string, params: Record<string, string>, project?: string): string {
  const q = new URLSearchParams(params);
  if (project) q.set("project", project);
  const query = q.toString();
  return query ? `${route}?${query}` : route;
}

/**
 * Raw cloud call for the two bodies fetchJSON cannot take: file bytes (read and
 * download) and multipart upload. fetchJSON always sets a JSON Content-Type and
 * rejects non-JSON bodies. Host routing mirrors fetchJSON's prefix.
 */
async function cloudRawFetch(path: string, init: RequestInit, host?: string): Promise<Response> {
  const res = await fetch(apiPath(host ? `${remoteApiBase(host)}${path}` : path), {
    ...init,
    headers: authHeaders(),
  });
  if (!res.ok) {
    reportAuthFailure(res.status);
    const message = (await res.text().catch(() => "")).trim();
    throw new ApiError(message || res.statusText, res.status);
  }
  return res;
}

/** `/api/upstash/boxes/{id}[/action]?account=` for the box row actions. */
function upstashBoxPath(boxId: string, action: "pause" | "resume" | "", accountId: string): string {
  const base = `/api/upstash/boxes/${encodeURIComponent(boxId)}`;
  const path = action ? `${base}/${action}` : base;
  return `${path}?${new URLSearchParams({ account: accountId }).toString()}`;
}

export const api = {
  listSessions: (opts?: { limit?: number; offset?: number }, host?: string) => {
    const params = new URLSearchParams();
    if (opts?.limit) params.set("limit", String(opts.limit));
    if (opts?.offset) params.set("offset", String(opts.offset));
    const qs = params.toString();
    return fetchJSON<SessionListResponse>(
      `/api/sessions${qs ? `?${qs}` : ""}`,
      undefined,
      host,
    );
  },
  getSession: (
    id: string,
    opts?: { limit?: number; offset?: number; noteRevision?: boolean },
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (opts?.limit) params.set("limit", String(opts.limit));
    if (opts?.offset) params.set("offset", String(opts.offset));
    const qs = params.toString();
    return fetchJSON<SessionDetail>(
      `/api/sessions/${id}${qs ? `?${qs}` : ""}`,
      undefined,
      host,
    ).then((detail) => {
      // Record the stored-transcript revision this transcript was fetched at,
      // so the cross-process revalidation poll can detect an out-of-process
      // write (see lib/sessionRevision). Centralized here because every
      // transcript load path must leave the same baseline.
      //
      // `noteRevision: false` opts a read out of it. A baseline is only
      // meaningful for a session an OPEN TAB is showing: it answers "has this
      // tab's transcript changed since it loaded?". A speculative read — the
      // Pulse dashboard hovering a card, say — would otherwise stamp a FRESH
      // revision over an open tab that is still showing older content, and the
      // poll would then see "no change" and never repair it.
      if (opts?.noteRevision !== false) {
        noteSessionRevision(id, host, detail.revision);
      }
      // Write-through cache for offline read access (best-effort). Only a read
      // that holds the whole transcript is cached: it starts at the head
      // (offset 0) and `messages` covers `total`. A window that starts past the
      // head, or stops short of `total`, is a fragment, and caching it would
      // overwrite a fuller cached copy. A limited read that reaches the whole
      // transcript still counts, so the normal open path (which passes a limit)
      // stays cached.
      // The check must never throw: it runs inside the read, so a response
      // without a message array or a numeric total is skipped, not fatal.
      const holdsWholeTranscript =
        Array.isArray(detail.messages) &&
        typeof detail.total === "number" &&
        detail.messages.length >= detail.total;
      if ((opts?.offset ?? 0) === 0 && holdsWholeTranscript) {
        import("../lib/offlineSync")
          .then(({ syncSessionToCache }) => {
            void syncSessionToCache(detail as any);
          })
          .catch((err: unknown) => {
            console.warn("client: offline cache write-through failed to load:", err);
          });
      }
      return detail;
    });
  },
  prepareRewind: (
    id: string,
    request: PreparePendingRewindRequest,
    host?: string,
  ) =>
    fetchJSON<PendingRewind>(
      `/api/sessions/${id}/rewinds`,
      {
        method: "POST",
        body: JSON.stringify(request),
      },
      host,
    ),
  getRewind: (id: string, token: string, host?: string) =>
    fetchJSON<PendingRewind>(
      `/api/sessions/${id}/rewinds/${encodeURIComponent(token)}`,
      {
        method: "GET",
      },
      host,
    ),
  cancelRewind: (id: string, token: string, host?: string) =>
    fetchJSON<{ cancelled: boolean }>(
      `/api/sessions/${id}/rewinds/${encodeURIComponent(token)}`,
      {
        method: "DELETE",
      },
      host,
    ),
  truncateSession: (id: string, keepUntil: number, host?: string) =>
    fetchJSON<SessionDetail>(
      `/api/sessions/${id}/truncate`,
      {
        method: "POST",
        body: JSON.stringify({ keepUntil }),
      },
      host,
    ),
  // Full-transcript message search (/search, Ctrl/Cmd+F). Returns matching
  // message INDICES in the server's post-load array — the same positions
  // `getSession` paginates, so the find bar can jump to an off-window hit.
  // See internal/server/handler_session_search.go for why this is server-side.
  searchSession: (
    id: string,
    q: string,
    opts?: { limit?: number },
    host?: string,
  ) => {
    const params = new URLSearchParams({ q });
    if (opts?.limit) params.set("limit", String(opts.limit));
    return fetchJSON<{
      total: number;
      indices: number[];
      truncated: boolean;
      scanned: number;
    }>(`/api/sessions/${id}/search?${params.toString()}`, undefined, host);
  },
  /**
   * Authoritative indices of the user's own messages, for the alt+up/alt+down
   * transcript jump. Server-side so the web "msg 3/17" readout agrees with the
   * TUI's on the same session — the client only holds a tail window of the
   * transcript, so a client-side count would under-report on long sessions.
   *
   * Indices are positions in the same post-load array that the paged
   * /api/sessions/{id} response slices, so they double as pagination targets.
   */
  userMessages: (
    id: string,
    opts?: { limit?: number },
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (opts?.limit) params.set("limit", String(opts.limit));
    const query = params.toString();
    return fetchJSON<{
      total: number;
      indices: number[];
      truncated: boolean;
      scanned: number;
    }>(
      `/api/sessions/${id}/user-messages${query ? `?${query}` : ""}`,
      undefined,
      host,
    );
  },
  listModels: async (
    opts?: { provider?: string; refresh?: boolean; configured?: boolean },
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (opts?.provider) params.set("provider", opts.provider);
    if (opts?.refresh) params.set("refresh", "true");
    // configured=true trims the response to providers with credentials/config on
    // the server that answers (the host's own state for a remote session).
    if (opts?.configured) params.set("configured", "true");
    const qs = params.toString();
    const rows = await fetchJSON<ModelInfo[]>(
      `/api/models${qs ? `?${qs}` : ""}`,
      undefined,
      host,
    );
    // The server omits `active` when false; decode it back to a definite boolean.
    return rows.map((m) => ({ ...m, active: m.active === true }));
  },
  listAgents: (host?: string) =>
    fetchJSON<AgentInfo[]>("/api/config/agents", undefined, host),
  listAgentRuns: (session?: string, host?: string) =>
    fetchJSON<AgentRun[]>(
      `/api/agents/runs${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      undefined,
      host,
    ),
  // `host` routes a session-scoped config read/write to a remote project's
  // server (/api/remote/<host>/…). The agent that consumes these process-global
  // gates runs on the session's own host, so omitting it writes the LOCAL
  // config and the remote session's sidebar refetch then shows no change at
  // all — the "toggle does nothing" symptom on remote SSH.
  getConfigModel: (host?: string) =>
    fetchJSON<{ model: string; context_max_tokens?: number }>(
      "/api/config/model",
      undefined,
      host,
    ),
  setConfigModel: (model: string, host?: string) =>
    fetchJSON<{ model: string }>(
      "/api/config/model",
      {
        method: "PUT",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  // Per-session model override (Part: per-chat-session model). Sets the model
  // for one session only — persisted in its transcript metadata and reflected
  // in that session's status snapshot — without touching the global config
  // model or any other session.
  setSessionModel: (sessionId: string, model: string, host?: string) =>
    fetchJSON<{ model: string; session_id: string }>(
      `/api/sessions/${sessionId}/model`,
      { method: "PUT", body: JSON.stringify({ model }) },
      host,
    ),
  // Clears a session's per-session model override so it falls back to the
  // global config model.
  clearSessionModel: (sessionId: string, host?: string) =>
    fetchJSON<{ model: string; session_id: string }>(
      `/api/sessions/${sessionId}/model`,
      { method: "DELETE" },
      host,
    ),
  // Add/remove a "provider/model" from the favorites list shared with the
  // TUI model picker (ctrl+f). Idempotent; responds with the full favorites
  // list so the dialog can resync star states without a model refetch.
  setModelFavorite: (model: string, favorited: boolean, host?: string) =>
    fetchJSON<{ model: string; favorite: boolean; favorites: string[] }>(
      "/api/models/favorite",
      {
        method: favorited ? "PUT" : "DELETE",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  // Remove a "provider/model" from the recently used list (web/desktop context
  // menu). Idempotent; responds with the full recents list so the picker can
  // resynchronize its Recently Used section without a model refetch.
  removeModelRecent: (model: string, host?: string) =>
    fetchJSON<{ model: string; recent: boolean; recents: string[] }>(
      "/api/models/recent",
      { method: "DELETE", body: JSON.stringify({ model }) },
      host,
    ),
  // Extended-thinking (reasoning effort) budget for the main model. budget 0 =
  // off; levels list the canonical off/low/med/high/xhigh/max options shared
  // with the TUI's /effort command.
  getThinkingBudget: (host?: string) =>
    fetchJSON<{
      budget: number;
      level: string;
      levels: { level: string; budget: number }[];
    }>("/api/config/thinking-budget", undefined, host),
  setThinkingBudget: (level: string, host?: string) =>
    fetchJSON<{
      budget: number;
      level: string;
      levels: { level: string; budget: number }[];
    }>(
      "/api/config/thinking-budget",
      { method: "PUT", body: JSON.stringify({ level }) },
      host,
    ),
  // Per-session reasoning level: persisted in that session's transcript
  // metadata and reflected in its status snapshot, without touching the
  // global config budget or any other session.
  setSessionThinkingBudget: (sessionId: string, level: string, host?: string) =>
    fetchJSON<{ budget: number; level: string; session_id: string }>(
      `/api/sessions/${sessionId}/thinking-budget`,
      { method: "PUT", body: JSON.stringify({ level }) },
      host,
    ),
  // Session goal (/goal): a condition the session keeps working toward. PUT
  // returns the kickoff prompt that starts the first turn; the server rejects
  // an empty or overlong (>4000 chars) condition with a 400.
  getSessionTodo: (sessionId: string, host?: string) =>
    fetchJSON<TodoUpdatedEvent>(
      `/api/sessions/${encodeURIComponent(sessionId)}/todo`,
      undefined,
      host,
    ),
  getSessionGoal: (sessionId: string, host?: string) =>
    fetchJSON<SessionGoal>(
      `/api/sessions/${encodeURIComponent(sessionId)}/goal`,
      undefined,
      host,
    ),
  setSessionGoal: (sessionId: string, condition: string, host?: string) =>
    fetchJSON<SessionGoal & { kickoff_prompt: string }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/goal`,
      { method: "PUT", body: JSON.stringify({ condition }) },
      host,
    ),
  clearSessionGoal: (sessionId: string, host?: string) =>
    fetchEmpty(
      `/api/sessions/${encodeURIComponent(sessionId)}/goal`,
      { method: "DELETE" },
      host,
    ),
  // The chat's viewer record (what the user is looking at), mirrored to the
  // server so a Go tool can read it mid-turn. PUT replaces it; DELETE clears it.
  putSessionViewer: (sessionId: string, state: ViewerState, host?: string) =>
    fetchEmpty(
      `/api/sessions/${encodeURIComponent(sessionId)}/viewer`,
      { method: "PUT", body: JSON.stringify(state) },
      host,
    ),
  deleteSessionViewer: (sessionId: string, host?: string) =>
    fetchEmpty(
      `/api/sessions/${encodeURIComponent(sessionId)}/viewer`,
      { method: "DELETE" },
      host,
    ),
  /** Pushes this window's open file tabs to the local server (paths and
   *  flags only; see hooks/useEditorTabsSync.ts). Local only: no host. */
  putEditorTabs: (state: EditorTabsPayload) =>
    fetchEmpty("/api/editor-tabs", { method: "PUT", body: JSON.stringify(state) }),
  getSmallModel: (host?: string) =>
    fetchJSON<{ model: string; priority: string }>(
      "/api/config/small-model",
      undefined,
      host,
    ),
  setSmallModel: (model: string, host?: string) =>
    fetchJSON<{ model: string; source: string }>(
      "/api/config/small-model",
      {
        method: "PUT",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  // Flip the runtime small-model on/off gate (persisted, mirrors the TUI's
  // small-model sidebar toggle).
  setSmallModelEnabled: (enabled: boolean, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean; source: string }>(
      "/api/config/small-model",
      {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      },
      host,
    ),

  // ── Pulse assistant (local-only, never host-routed) ──
  // The one global assistant session behind the Pulse dashboard's chat drawer.
  // Created on first call; the same id afterwards. It is an ordinary session
  // for every other endpoint (transcript, sendMessage, SSE, model override).
  getPulseAssistant: () =>
    fetchJSON<import("./types").PulseAssistantInfo>("/api/pulse/assistant"),
  // Chat history. A new chat becomes current and the old transcript stays on
  // disk; a select makes an earlier chat current. Both are refused (409) while
  // the current chat is mid-turn or paused on an ask.
  newPulseChat: () =>
    fetchJSON<import("./types").PulseAssistantInfo>("/api/pulse/assistant/new", {
      method: "POST",
    }),
  selectPulseChat: (sessionId: string) =>
    fetchJSON<import("./types").PulseAssistantInfo>("/api/pulse/assistant", {
      method: "PUT",
      body: JSON.stringify({ session_id: sessionId }),
    }),
  /** Live terminals for the Pulse dashboard, running programs first. */
  listPulseTerminals: (offset: number, limit: number) =>
    fetchJSON<import("./types").PulseTerminalPage>(
      `/api/pulse/terminals?offset=${offset}&limit=${limit}`,
    ),
  listPulseChats: (offset: number, limit: number) =>
    fetchJSON<import("./types").PulseChatPage>(
      `/api/pulse/assistant/chats?offset=${offset}&limit=${limit}`,
    ),
  // The assistant's model slot. Empty = unset (the server default applies);
  // a PUT with an empty model clears it. Takes effect on the next turn.
  getPulseModel: () => fetchJSON<{ model: string }>("/api/config/pulse-model"),
  setPulseModel: (model: string) =>
    fetchJSON<{ model: string }>("/api/config/pulse-model", {
      method: "PUT",
      body: JSON.stringify({ model }),
    }),
  // The assistant's system prompt override. `prompt` is empty when unset (the
  // built-in `default` applies); a PUT with an empty prompt clears it. Takes
  // effect on the assistant's next turn.
  getPulseSystemPrompt: () =>
    fetchJSON<import("./types").PulseSystemPrompt>("/api/config/pulse-system-prompt"),
  setPulseSystemPrompt: (prompt: string) =>
    fetchJSON<unknown>("/api/config/pulse-system-prompt", {
      method: "PUT",
      body: JSON.stringify({ prompt }),
    }),
  // System-prompt overrides for every configurable built-in prompt. `text` is
  // appended after the built-in when `enabled` is on and `text` is non-empty.
  getPromptOverrides: () =>
    fetchJSON<{ prompts: import("./types").PromptOverrideEntry[] }>("/api/config/prompts"),
  setPromptOverride: (key: string, body: { enabled: boolean; text: string }) =>
    fetchJSON<import("./types").PromptOverrideEntry>(
      `/api/config/prompts/${encodeURIComponent(key)}`,
      { method: "PUT", body: JSON.stringify(body) },
    ),
  // Pulse auto-receive: when on, the assistant automatically receives stop
  // indicators (turn done, permission ask, question ask, task complete) from
  // other sessions. Default off.
  getPulseAutoReceive: () =>
    fetchJSON<{ enabled: boolean }>("/api/config/pulse-auto-receive"),
  setPulseAutoReceive: (enabled: boolean) =>
    fetchJSON<{ enabled: boolean }>("/api/config/pulse-auto-receive", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  // Pulse auto-gap: quiet gap (ms) after the last stop indicator before the
  // assistant processes it. Default 2000.
  getPulseAutoGapMs: () => fetchJSON<{ gap_ms: number }>("/api/config/pulse-auto-gap-ms"),
  setPulseAutoGapMs: (gapMs: number) =>
    fetchJSON<{ gap_ms: number }>("/api/config/pulse-auto-gap-ms", {
      method: "PUT",
      body: JSON.stringify({ gap_ms: gapMs }),
    }),
  // Pulse auto-compact: when on, auto-comacts the assistant's own context when
  // it hits the token or pct threshold. Default off.
  getPulseAutoCompact: () =>
    fetchJSON<{ enabled: boolean }>("/api/config/pulse-auto-compact"),
  setPulseAutoCompact: (enabled: boolean) =>
    fetchJSON<{ enabled: boolean }>("/api/config/pulse-auto-compact", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  // Pulse compact thresholds: token_threshold (default 250000) and pct_threshold
  // (default 80). Auto-compaction fires when either is reached first.
  getPulseCompactThresholds: () =>
    fetchJSON<{ token_threshold: number; pct_threshold: number }>(
      "/api/config/pulse-compact-thresholds",
    ),
  setPulseCompactThresholds: (tokenThreshold: number, pctThreshold: number) =>
    fetchJSON<{ token_threshold: number; pct_threshold: number }>(
      "/api/config/pulse-compact-thresholds",
      {
        method: "PUT",
        body: JSON.stringify({ token_threshold: tokenThreshold, pct_threshold: pctThreshold }),
      },
    ),

  getPermissionModel: (host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/permission-model",
      undefined,
      host,
    ),
  setPermissionModel: (model: string, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/permission-model",
      {
        method: "PUT",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  setPermissionModelEnabled: (enabled: boolean, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/permission-model",
      {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      },
      host,
    ),

  // Explorer agent (explore/scout) model. Off or unset falls back to the
  // small model, then the main model — see agent.injectPurposeModelIfEligible.
  getExplorerModel: (host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/explorer-model",
      undefined,
      host,
    ),
  setExplorerModel: (model: string, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/explorer-model",
      {
        method: "PUT",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  setExplorerModelEnabled: (enabled: boolean, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/explorer-model",
      {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      },
      host,
    ),

  // Context agent (context/doc-sync) model. Off or unset falls back to the
  // small model, then the main model — see agent.injectPurposeModelIfEligible.
  getContextModel: (host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/context-model",
      undefined,
      host,
    ),
  setContextModel: (model: string, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/context-model",
      {
        method: "PUT",
        body: JSON.stringify({ model }),
      },
      host,
    ),
  setContextModelEnabled: (enabled: boolean, host?: string) =>
    fetchJSON<{ model: string; enabled: boolean }>(
      "/api/config/context-model",
      {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      },
      host,
    ),

  // --- New/extended OcodeConfig endpoints (Plan 1: configuration-api-backend) ---

  getRecapConfig: (host?: string) =>
    fetchJSON<{
      recap_model: string;
      recap_model_enabled: boolean;
      recap_timeout_seconds: number;
    }>("/api/config/ocode/recap", undefined, host),
  setRecapConfig: (
    recap_model: string,
    recap_model_enabled: boolean,
    recap_timeout_seconds: number,
    host?: string,
  ) =>
    fetchJSON<{
      recap_model: string;
      recap_model_enabled: boolean;
      recap_timeout_seconds: number;
    }>(
      "/api/config/ocode/recap",
      {
        method: "PUT",
        body: JSON.stringify({
          recap_model,
          recap_model_enabled,
          recap_timeout_seconds,
        }),
      },
      host,
    ),

  getCommitMsgConfig: () =>
    fetchJSON<{ commit_msg_model: string; commit_msg_prompt: string }>(
      "/api/config/ocode/commit-msg",
    ),
  setCommitMsgConfig: (commit_msg_model: string, commit_msg_prompt: string) =>
    fetchJSON<{ commit_msg_model: string; commit_msg_prompt: string }>(
      "/api/config/ocode/commit-msg",
      {
        method: "PUT",
        body: JSON.stringify({ commit_msg_model, commit_msg_prompt }),
      },
    ),

  // Host-threaded like every other config read: a remote SSH project's
  // compaction settings live on the host that runs the session, so reading the
  // local server's block would show and write the wrong summary model.
  getCompactConfig: (host?: string) =>
    fetchJSON<CompactConfig>("/api/config/ocode/compact", undefined, host),
  // PARTIAL write: only the keys present in `patch` are applied, merged onto the
  // block the server reads fresh from disk, so concurrent writers cannot lose
  // each other's field. Responds with the merged block as saved, NOT an echo of
  // the request — callers refresh from it.
  setCompactConfig: (patch: Partial<CompactConfig>, host?: string) =>
    fetchJSON<CompactConfig>(
      "/api/config/ocode/compact",
      { method: "PUT", body: JSON.stringify(patch) },
      host,
    ),

  // Host-threaded like every other config read: a remote SSH project's
  // speech-summary settings live on the host that would run the summariser, so
  // reading the local server's block would show and write the wrong model.
  getSpeechSummaryConfig: (host?: string) =>
    fetchJSON<SpeechSummaryConfig>("/api/config/ocode/speech-summary", undefined, host),
  // PARTIAL write: only the keys present in `patch` are applied, merged onto the
  // block the server reads fresh from disk. This is what lets the on/off toggle
  // and the model picker coexist -- neither can clobber the other's field.
  // Responds with the merged block as saved, NOT an echo of the request.
  setSpeechSummaryConfig: (patch: Partial<SpeechSummaryConfig>, host?: string) =>
    fetchJSON<SpeechSummaryConfig>(
      "/api/config/ocode/speech-summary",
      { method: "PUT", body: JSON.stringify(patch) },
      host,
    ),

  // Shorten `text` for reading aloud. Session-scoped so it reuses that
  // session's agent (credentials, profile, model) rather than the local
  // server's. A summariser failure resolves with an EMPTY summary rather than
  // an error, so callers fall back to the full text: speech must never be
  // blocked because a side task could not run.
  summarizeSpeech: (sessionId: string, text: string, host?: string, signal?: AbortSignal) =>
    fetchJSON<{ summary: string }>(
      `/api/sessions/${sessionId}/speech-summary`,
      { method: "POST", body: JSON.stringify({ text }), signal },
      host,
    ),

  // Explain a PENDING tool call in plain prose for the ask dialog. Session-scoped
  // so the digest reuses that session's agent (credentials, profile, model) and
  // runs on the host that owns it. `request_id` is authoritative while the ask
  // is live (the server reads the ask from its own transcript); the posted
  // tool/command/args are the fallback for a stale or sub-agent ask. A failure
  // is a real HTTP error: the button surfaces it instead of pretending the model
  // had nothing to say.
  explainToolCall: (
    sessionId: string,
    payload: {
      request_id?: string;
      tool?: string;
      command?: string;
      args?: unknown;
      rule?: string;
      scope?: string;
    },
    host?: string,
    signal?: AbortSignal,
  ) =>
    fetchJSON<{ summary: string; model: string }>(
      `/api/sessions/${sessionId}/tool-call-digest`,
      { method: "POST", body: JSON.stringify(payload), signal },
      host,
    ),

  // MCP Apps widget: the HTML resource a `ui://` tool declared. 409 = the
  // session's agent is not loaded in the server right now.
  fetchMcpAppResource: (
    sessionId: string,
    server: string,
    uri: string,
    host?: string,
    signal?: AbortSignal,
  ) =>
    fetchJSON<McpAppResource>(
      `/api/sessions/${encodeURIComponent(sessionId)}/mcp-app/resource?server=${encodeURIComponent(server)}&uri=${encodeURIComponent(uri)}`,
      { signal },
      host,
    ),

  // MCP Apps widget: forward a tools/call from the widget to its MCP server.
  callMcpAppTool: (
    sessionId: string,
    payload: { server: string; name: string; arguments: Record<string, unknown> },
    host?: string,
    signal?: AbortSignal,
  ) =>
    fetchJSON<{ result: unknown }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/mcp-app/tools/call`,
      { method: "POST", body: JSON.stringify(payload), signal },
      host,
    ),

  // Advisor model + backend + trigger set. With a sessionId these read/write
  // THAT chat's own pinned values (persisted to its transcript metadata by the
  // server, never to global config); without one they are the process-wide
  // default that seeds NEW chats — never a value pushed onto existing ones.
  // `host` routes a session-scoped call to a remote project's server
  // (/api/remote/<host>/…), otherwise the local server cannot resolve that
  // session and 404s.
  getAdvisorFull: (host?: string, sessionId?: string) =>
    fetchJSON<{
      model: string;
      provider: string;
      claude_code: boolean;
      checkpoints: string[];
    }>(
      sessionId
        ? `/api/config/advisor?session_id=${encodeURIComponent(sessionId)}`
        : "/api/config/advisor",
      undefined,
      host,
    ),
  setAdvisorFull: (
    fields: Partial<{
      model: string;
      provider: string;
      claude_code: boolean;
      checkpoints: string[];
    }>,
    host?: string,
    sessionId?: string,
  ) =>
    fetchJSON<{
      model: string;
      provider: string;
      claude_code: boolean;
      checkpoints: string[];
    }>(
      "/api/config/advisor",
      {
        method: "PUT",
        body: JSON.stringify(
          sessionId ? { ...fields, session_id: sessionId } : fields,
        ),
      },
      host,
    ),

  getAutoPermissionConfig: () =>
    fetchJSON<AutoPermissionConfig>("/api/config/ocode/permissions-auto"),
  setAutoPermissionConfig: (cfg: AutoPermissionConfig) =>
    fetchJSON<AutoPermissionConfig>("/api/config/ocode/permissions-auto", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  getAllowedHosts: () =>
    fetchJSON<{ hosts: string[] }>("/api/config/ocode/permissions-hosts"),
  setAllowedHosts: (hosts: string[]) =>
    fetchJSON<{ hosts: string[] }>("/api/config/ocode/permissions-hosts", {
      method: "PUT",
      body: JSON.stringify({ hosts }),
    }),
  getPermissionContentGuard: () =>
    fetchJSON<{ allowed_urls: string[]; browser_enabled: boolean }>(
      "/api/config/ocode/permissions-content-guard",
    ),
  setPermissionContentGuard: (cfg: { allowed_urls: string[]; browser_enabled: boolean }) =>
    fetchJSON<{ allowed_urls: string[]; browser_enabled: boolean }>(
      "/api/config/ocode/permissions-content-guard",
      {
        method: "PUT",
        body: JSON.stringify(cfg),
      },
    ),
  getPermissionConcerns: () =>
    fetchJSON<{ concerns: RelaxableConcern[] }>(
      "/api/config/ocode/permissions-concerns",
    ),

  getMaskAdvanced: () =>
    fetchJSON<{
      enabled: boolean;
      mode: string;
      model: string;
      base_url: string;
      fail_mode: string;
      allow_remote_tier2: boolean;
      custom_words: string[];
      pii_categories: string[];
    }>("/api/config/mask"),
  setMaskAdvanced: (fields: {
    base_url: string;
    fail_mode: string;
    allow_remote_tier2: boolean;
    custom_words: string[];
    pii_categories: string[];
  }) =>
    fetchJSON<typeof fields>("/api/config/mask/advanced", {
      method: "PUT",
      body: JSON.stringify(fields),
    }),

  getDiscoveryConfig: (host?: string) =>
    fetchJSON<DiscoveryConfig>("/api/config/ocode/discovery", undefined, host),
  setDiscoveryConfig: (cfg: DiscoveryConfig, host?: string) =>
    fetchJSON<DiscoveryConfig>(
      "/api/config/ocode/discovery",
      { method: "PUT", body: JSON.stringify(cfg) },
      host,
    ),
  /** Config + live runtime status for one session (/discover status). */
  getDiscoveryStatus: (id: string, host?: string) =>
    fetchJSON<DiscoveryStatus>(
      `/api/sessions/${id}/discovery`,
      undefined,
      host,
    ),

  getTTSEngines: () => fetchJSON<{ engines: TTSEngine[] }>("/api/tts/engines"),
  getTTSStatus: () => fetchJSON<TTSStatus>("/api/tts/status"),
  getTTSState: () =>
    fetchJSON<Record<string, TTSInstallState>>("/api/tts/state"),
  ttsAcceptLicense: (
    engine: string,
    license_hash: string,
    license_name: string,
  ) =>
    fetchJSON<{ state: string }>("/api/tts/license", {
      method: "POST",
      body: JSON.stringify({ engine, license_hash, license_name }),
    }),
  ttsPin: (engine: string, manifest_version: string) =>
    fetchJSON<{ state: string }>("/api/tts/pin", {
      method: "POST",
      body: JSON.stringify({ engine, manifest_version }),
    }),
  ttsDownload: (engine: string) =>
    fetchJSON<{ state: string }>("/api/tts/download", {
      method: "POST",
      body: JSON.stringify({ engine }),
    }),
  ttsEnable: (engine: string, model?: string) =>
    fetchJSON<TTSStatus>("/api/tts/enable", {
      method: "POST",
      body: JSON.stringify({ engine, model }),
    }),
  ttsModelVoice: (engine: string, model: string, voice?: string) =>
    fetchJSON<{ engine: string; model: string; voice: string }>(
      "/api/tts/model-voice",
      { method: "POST", body: JSON.stringify({ engine, model, voice }) },
    ),
  ttsAudioBlob: async (audioId: string): Promise<Blob> => {
    const res = await fetch(
      apiPath(`/api/tts/audio/${encodeURIComponent(audioId)}`),
      { headers: authHeaders() },
    );
    if (!res.ok) throw new Error(`audio fetch failed (${res.status})`);
    return res.blob();
  },
  /** Synthesises a one-off sample for an installed local engine and returns
   *  the audio id to fetch from /api/tts/sample-audio. Does not change the
   *  active TTS config or interrupt current playback. */
  ttsSample: (engine: string, voice?: string, text?: string) =>
    fetchJSON<TTSSampleResult>("/api/tts/sample", {
      method: "POST",
      body: JSON.stringify({ engine, voice, text }),
    }),
  ttsSampleAudioBlob: async (audioId: string): Promise<Blob> => {
    const res = await fetch(
      apiPath(`/api/tts/sample-audio/${encodeURIComponent(audioId)}`),
      { headers: authHeaders() },
    );
    if (!res.ok) throw new Error(`sample audio fetch failed (${res.status})`);
    return res.blob();
  },
  getTTSConfig: () => fetchJSON<TTSConfig>("/api/config/ocode/tts"),
  setTTSConfig: (cfg: TTSConfig) =>
    fetchJSON<TTSStatus>("/api/config/ocode/tts", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  ttsSpeak: (text: string, model?: string) =>
    fetchJSON<TTSPlayback>("/api/tts/speak", {
      method: "POST",
      body: JSON.stringify({ text, model }),
    }),
  ttsStop: () => fetchJSON<TTSPlayback>("/api/tts/stop", { method: "POST" }),

  // Speech-to-text (voice input). The selected model is server config; PUT
  // returns the refreshed list so the form never shows a stale selection.
  getSTT: () => fetchJSON<STTSettings>("/api/stt"),
  setSTTModel: (model: string) =>
    fetchJSON<STTSettings>("/api/stt", {
      method: "PUT",
      body: JSON.stringify({ model }),
    }),
  /** Toggles hesitation-word cleanup. Sends only the setting: the server keeps
   *  the selected model it already has. */
  setSTTFillers: (remove: boolean) =>
    fetchJSON<STTSettings>("/api/stt", {
      method: "PUT",
      body: JSON.stringify({ remove_fillers: remove }),
    }),
  /** Uploads one recording as multipart field `audio`. No Content-Type header:
   *  the browser must set the multipart boundary itself. */
  transcribeSpeech: (
    audio: Blob,
    filename: string,
    opts?: { installApproved?: boolean },
  ) => transcribeAudio(audio, filename, opts?.installApproved),

  /** Starts loading the local speech model in the background so the first
   *  transcription does not wait for the model load. Best-effort: the server
   *  answers as soon as the load is scheduled, and a failure is not fatal
   *  (the transcription starts the worker itself). */
  prewarmSpeech: async () => {
    try {
      const res = await fetch(apiPath("/api/stt/prewarm"), {
        method: "POST",
        headers: authHeaders(),
      });
      if (!res.ok) return false;
      return true;
    } catch {
      return false;
    }
  },

  /** Cancels an in-flight speech-model prewarm (best-effort). Used when the
   *  recording is discarded before the model finishes loading, so ~2 GB does
   *  not stay resident for a clip nobody will transcribe. A finished prewarm
   *  is a no-op. */
  cancelPrewarmSpeech: async () => {
    try {
      const res = await fetch(apiPath("/api/stt/prewarm/cancel"), {
        method: "POST",
        headers: authHeaders(),
      });
      return res.ok;
    } catch {
      return false;
    }
  },

  getTUISettings: () => fetchJSON<TUISettings>("/api/config/ocode/tui"),

  setTUISettings: (cfg: TUISettings) =>
    fetchJSON<TUISettings>("/api/config/ocode/tui", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),

  getEditorConfig: () =>
    fetchJSON<{ editor: string; editor_mode: string; ide_mode: string }>(
      "/api/config/ocode/editor",
    ),
  setEditorConfig: (editor: string, editor_mode: string, ide_mode: string) =>
    fetchJSON<{ editor: string; editor_mode: string; ide_mode: string }>(
      "/api/config/ocode/editor",
      {
        method: "PUT",
        body: JSON.stringify({ editor, editor_mode, ide_mode }),
      },
    ),

  getImageGenConfig: () =>
    fetchJSON<ImageGenConfig>("/api/config/ocode/imagegen"),
  setImageGenConfig: (cfg: ImageGenConfig) =>
    fetchJSON<ImageGenConfig>("/api/config/ocode/imagegen", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  getVideoGenConfig: () =>
    fetchJSON<VideoGenConfig>("/api/config/ocode/videogen"),
  setVideoGenConfig: (cfg: VideoGenConfig) =>
    fetchJSON<VideoGenConfig>("/api/config/ocode/videogen", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  getAudioGenConfig: () =>
    fetchJSON<AudioGenConfig>("/api/config/ocode/audiogen"),
  setAudioGenConfig: (cfg: AudioGenConfig) =>
    fetchJSON<AudioGenConfig>("/api/config/ocode/audiogen", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),

  getPathsConfig: (host?: string) =>
    fetchJSON<{
      extra_allowed_paths: string[];
      upload_dir: string;
      platform?: string;
      /** Known Microsoft Office add-in folders for the SERVER's platform. */
      office_addin_paths?: OfficeAddinPath[];
    }>("/api/config/ocode/paths", undefined, host),
  setPathsConfig: (extra_allowed_paths: string[], upload_dir: string) =>
    fetchJSON<{ extra_allowed_paths: string[]; upload_dir: string }>(
      "/api/config/ocode/paths",
      {
        method: "PUT",
        body: JSON.stringify({ extra_allowed_paths, upload_dir }),
      },
    ),
  // Single-root add/remove for the sidebar's Extra Dirs section. Unlike the
  // PUT above these change one entry on the server, so they cannot erase a root
  // another writer saved in the meantime. Both return the effective list.
  addExtraAllowedPath: (path: string, host?: string) =>
    fetchJSON<{ extra_allowed_paths: string[] }>(
      "/api/config/ocode/paths/extra",
      { method: "POST", body: JSON.stringify({ path }) },
      host,
    ),
  removeExtraAllowedPath: (path: string, host?: string) =>
    fetchJSON<{ extra_allowed_paths: string[] }>(
      `/api/config/ocode/paths/extra?path=${encodeURIComponent(path)}`,
      { method: "DELETE" },
      host,
    ),
  // Requests OS access for the named Office add-in folders. Runs after the
  // save so a denied consent dialog never undoes the persisted grant.
  requestOfficeAddinAccess: (apps: string[]) =>
    fetchJSON<{
      platform: string;
      supported: boolean;
      results: OfficeAddinAccessResult[];
    }>("/api/config/ocode/paths/request", {
      method: "POST",
      body: JSON.stringify({ apps }),
    }),

  getLimitsConfig: () =>
    fetchJSON<{
      max_steps: number;
      image_max_dim: number;
      max_concurrent_agents: number;
      undo_max_age_delta: number;
      loop_stuck_threshold_minutes: number;
    }>("/api/config/ocode/limits"),
  setLimitsConfig: (fields: {
    max_steps: number;
    image_max_dim: number;
    max_concurrent_agents: number;
    undo_max_age_delta: number;
    loop_stuck_threshold_minutes: number;
  }) =>
    fetchJSON<typeof fields>("/api/config/ocode/limits", {
      method: "PUT",
      body: JSON.stringify(fields),
    }),

  getBrowserConfig: () => fetchJSON<BrowserConfig>("/api/config/ocode/browser"),
  setBrowserConfig: (fields: {
    chrome_path: string;
    idle_timeout_minutes: number;
    screencast_quality: number;
    // The legacy private-daemon fields. The server writes htr_port only when it
    // is > 0 and htr_socket_path only when non-empty, so clearing either is a
    // no-op there; the form says so rather than pretending otherwise.
    htr_port?: number;
    htr_socket_path?: string;
  }) =>
    // Deliberately NOT BrowserConfig: the save reply echoes only what was
    // written, so effective_port and the shared provenance are absent from it.
    // Typing it as the full config would let a caller read undefined and blame
    // the resolution instead of the narrower reply.
    fetchJSON<BrowserConfigSaveResult>("/api/config/ocode/browser", {
      method: "PUT",
      body: JSON.stringify(fields),
    }),

  // Managed `htrcli serve` daemon lifecycle (Settings > Browser). start/stop
  // also persist htr_enabled; a failure is reported in status.error at HTTP 200.
  // `host` routes to a registered remote host's own server (its daemon), the
  // same way other host-routed config reads do; undefined = this machine.
  getHtrStatus: (host?: string) =>
    fetchJSON<HtrStatus>("/api/config/ocode/htr", undefined, host),
  startHtr: (host?: string) =>
    fetchJSON<HtrStatus>("/api/config/ocode/htr/start", { method: "POST" }, host),
  stopHtr: (host?: string) =>
    fetchJSON<HtrStatus>("/api/config/ocode/htr/stop", { method: "POST" }, host),
  listHtrTabs: (host?: string) =>
    fetchJSON<{ tabs: HtrTab[]; error?: string }>("/api/config/ocode/htr/tabs", undefined, host),

  getGitConfig: () =>
    fetchJSON<{ pull_strategy: "rebase" | "merge" }>("/api/config/ocode/git"),
  setGitConfig: (pull_strategy: "rebase" | "merge") =>
    fetchJSON<{ pull_strategy: "rebase" | "merge" }>("/api/config/ocode/git", {
      method: "PUT",
      body: JSON.stringify({ pull_strategy }),
    }),

  getMCPAccessConfig: () =>
    fetchJSON<{ enabled: boolean }>("/api/config/ocode/mcp-access"),
  setMCPAccessConfig: (enabled: boolean) =>
    fetchJSON<{ enabled: boolean }>("/api/config/ocode/mcp-access", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  getMCPClients: () =>
    fetchJSON<{ clients: MCPClientStatus[] }>("/api/config/ocode/mcp-clients"),
  connectMCPClient: (client: string) =>
    fetchJSON<MCPClientConnectResult>(
      `/api/config/ocode/mcp-clients/${encodeURIComponent(client)}/connect`,
      { method: "POST" },
    ),
  getMCPCloudConfig: () =>
    fetchJSON<MCPCloudStatus>("/api/config/ocode/mcp-cloud"),
  setMCPCloudConfig: (enabled: boolean) =>
    fetchJSON<MCPCloudStatus>("/api/config/ocode/mcp-cloud", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),

  getFeaturesConfig: () =>
    fetchJSON<{
      memory_enabled: boolean;
      doc_prompt_enabled: boolean;
      suggested_responses_enabled: boolean;
      communication_style_enabled: boolean;
      preference_memory_enabled: boolean;
    }>("/api/config/ocode/features"),
  setFeaturesConfig: (
    memory_enabled: boolean,
    doc_prompt_enabled: boolean,
    suggested_responses_enabled?: boolean,
    communication_style_enabled?: boolean,
    preference_memory_enabled?: boolean,
  ) =>
    fetchJSON<{
      memory_enabled: boolean;
      doc_prompt_enabled: boolean;
      suggested_responses_enabled: boolean;
      communication_style_enabled: boolean;
      preference_memory_enabled: boolean;
    }>("/api/config/ocode/features", {
      method: "PUT",
      body: JSON.stringify({
        memory_enabled,
        doc_prompt_enabled,
        // Omitted when the caller does not care: the server keeps the stored
        // value for an absent key, so a 2-arg call (e.g. the /mem and /docs
        // slash commands) does not silently reset these toggles.
        ...(suggested_responses_enabled === undefined
          ? {}
          : { suggested_responses_enabled }),
        ...(communication_style_enabled === undefined
          ? {}
          : { communication_style_enabled }),
        ...(preference_memory_enabled === undefined
          ? {}
          : { preference_memory_enabled }),
      }),
    }),
  getChatVerbosityConfig: () =>
    fetchJSON<ChatVerbosityResponse>("/api/config/ocode/chat-verbosity"),
  setChatVerbosityConfig: (cfg: ChatVerbosityConfig) =>
    fetchJSON<ChatVerbosityResponse>("/api/config/ocode/chat-verbosity", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  // Quick actions take NO `host`: like the other ocodeconfig endpoints, this is
  // a GLOBAL Settings surface, not a session- or project-scoped one. Threading a
  // host through would make the Settings panel read a remote machine's config.
  getQuickActionsConfig: () =>
    fetchJSON<QuickActionsResponse>("/api/config/ocode/quick-actions"),
  setQuickActionsConfig: (cfg: QuickActionsConfig) =>
    fetchJSON<QuickActionsResponse>("/api/config/ocode/quick-actions", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),

  getProfileDebugConfig: () =>
    fetchJSON<{ profile_debug: boolean }>("/api/config/ocode/profile-debug"),
  setProfileDebugConfig: (profile_debug: boolean) =>
    fetchJSON<{ profile_debug: boolean }>("/api/config/ocode/profile-debug", {
      method: "PUT",
      body: JSON.stringify({ profile_debug }),
    }),

  getPluginsEnabledConfig: () =>
    fetchJSON<{ ast: boolean }>("/api/config/ocode/plugins-enabled"),
  setPluginsEnabledConfig: (ast: boolean) =>
    fetchJSON<{ ast: boolean }>("/api/config/ocode/plugins-enabled", {
      method: "PUT",
      body: JSON.stringify({ ast }),
    }),

  getLocalModelsConfig: (host?: string) =>
    fetchJSON<Record<string, { enabled: boolean; max_parallel: number }>>(
      "/api/config/ocode/local-models",
      undefined,
      host,
    ),
  setLocalModelsConfig: (
    models: Record<string, { enabled: boolean; max_parallel: number }>,
    host?: string,
  ) =>
    fetchJSON<Record<string, { enabled: boolean; max_parallel: number }>>(
      "/api/config/ocode/local-models",
      {
        method: "PUT",
        body: JSON.stringify(models),
      },
      host,
    ),
  /** POST /api/config/ocode/local-models/enabled: flips one model's enabled
   *  flag on the server, which saves only that key, so models added since the
   *  caller last read the map are kept. Returns the full saved map. */
  setLocalModelEnabled: (
    id: string,
    enabled: boolean,
    host?: string,
  ) =>
    fetchJSON<Record<string, { enabled: boolean; max_parallel: number }>>(
      "/api/config/ocode/local-models/enabled",
      {
        method: "POST",
        body: JSON.stringify({ id, enabled }),
      },
      host,
    ),

  // ── Local models (the app-wide Models view). Never host-routed. ──
  // Catalog reads take a signal so the view can abort a superseded query.
  // start/stop/remove/cancel answer 202/204 with no body, so they use
  // fetchEmpty; the remaining calls parse JSON.
  listLocalCatalog: (query: LocalCatalogQuery, signal?: AbortSignal) => {
    const params = new URLSearchParams();
    if (query.q) params.set("q", query.q);
    if (query.format) params.set("format", query.format);
    if (query.sort) params.set("sort", query.sort);
    if (query.limit !== undefined) params.set("limit", String(query.limit));
    if (query.cursor) params.set("cursor", query.cursor);
    return fetchJSON<CatalogPage>(`/api/local/catalog?${params.toString()}`, { signal });
  },
  getLocalCatalogFiles: (repo: string, signal?: AbortSignal) =>
    fetchJSON<CatalogFilesResponse>(
      `/api/local/catalog/files?repo=${encodeURIComponent(repo)}`,
      { signal },
    ),
  getLocalCatalogCard: (repo: string, signal?: AbortSignal) =>
    fetchJSON<CatalogCardResponse>(`/api/local/catalog/card?repo=${encodeURIComponent(repo)}`, { signal }),
  getLocalCatalogArch: (repo: string, signal?: AbortSignal) =>
    fetchJSON<CatalogArchResponse>(`/api/local/catalog/arch?repo=${encodeURIComponent(repo)}`, { signal }),
  startLocalDownload: (req: StartLocalDownloadRequest) =>
    fetchJSON<{ job: LocalDownloadJob }>("/api/local/downloads", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  listLocalDownloads: () => fetchJSON<LocalDownloadsResponse>("/api/local/downloads"),
  /** Cancels a download. Partial data is kept so a retry can resume. */
  cancelLocalDownload: (id: string) =>
    fetchEmpty(`/api/local/downloads/${encodeURIComponent(id)}`, { method: "DELETE" }),
  listLocalModels: (host?: string) => fetchJSON<LocalModelsResponse>("/api/local/models", undefined, host),
  startLocalModel: (id: string) =>
    fetchEmpty("/api/local/models/start", { method: "POST", body: JSON.stringify({ id }) }),
  stopLocalModel: (id: string) =>
    fetchEmpty("/api/local/models/stop", { method: "POST", body: JSON.stringify({ id }) }),
  /** Stops the model, forgets it, and deletes its installed files. */
  removeLocalModel: (id: string) =>
    fetchEmpty("/api/local/models/remove", { method: "POST", body: JSON.stringify({ id }) }),
  /** Selects an installed model's file in the OS file manager (server-side; no path is sent). */
  revealLocalModel: (id: string) =>
    fetchEmpty("/api/local/models/reveal", { method: "POST", body: JSON.stringify({ id }) }),

  // The OpenAI/Anthropic-compatible API server for local models (the Models
  // view's Server tab). The body is exactly enabled/port/max_loaded.
  getLocalServer: () => fetchJSON<LocalServerInfo>("/api/local/server"),
  updateLocalServer: (req: UpdateLocalServerRequest) =>
    fetchJSON<LocalServerInfo>("/api/local/server", {
      method: "PUT",
      body: JSON.stringify({
        enabled: req.enabled,
        port: req.port,
        max_loaded: req.max_loaded,
      }),
    }),
  /** Creates or replaces the server key. The key comes back once; it is never readable again. */
  createLocalServerKey: () =>
    fetchJSON<LocalServerKeyResponse>("/api/local/server/key", { method: "POST" }),
  removeLocalServerKey: () =>
    fetchEmpty("/api/local/server/key", { method: "DELETE" }),

  getBackendConfig: () =>
    fetchJSON<{ backend_url: string }>("/api/config/ocode/backend"),
  setBackendConfig: (backend_url: string) =>
    fetchJSON<{ backend_url: string }>("/api/config/ocode/backend", {
      method: "PUT",
      body: JSON.stringify({ backend_url }),
    }),

  // Config/auth sync server (kakiit) override — separate from backend_url
  // above. Empty sync_url means "use the default" (resolved_url reports
  // what that resolves to: OCODE_SYNC_URL, then the production hub).
  getSyncURLConfig: () =>
    fetchJSON<{ sync_url: string; resolved_url: string }>(
      "/api/config/ocode/sync-url",
    ),
  setSyncURLConfig: (sync_url: string) =>
    fetchJSON<{ sync_url: string; resolved_url: string }>(
      "/api/config/ocode/sync-url",
      {
        method: "PUT",
        body: JSON.stringify({ sync_url }),
      },
    ),
  getFakeAgentConfig: () =>
    fetchJSON<{ fake_agent: string; active: string; options: string[] }>(
      "/api/config/ocode/fake-agent",
    ),
  setFakeAgentConfig: (fake_agent: string) =>
    fetchJSON<{ fake_agent: string; active: string; options: string[] }>(
      "/api/config/ocode/fake-agent",
      {
        method: "PUT",
        body: JSON.stringify({ fake_agent }),
      },
    ),

  getGitDiff: (
    path?: string,
    project?: string,
    staged?: boolean,
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (path) params.set("path", path);
    if (project) params.set("project", project);
    if (host) params.set("host", host);
    if (staged) params.set("staged", "true");
    const query = params.toString();
    return fetchJSON<GitDiffFile[]>(`/api/git/diff${query ? `?${query}` : ""}`);
  },

  /** Working-tree status of the repo at `project` (or the server workdir).
   *  host selects a registered remote project (SSH/WSL) — the git pipeline
   *  then runs on that host (see the terminal endpoint's ?host= contract). */
  getGitStatus: (project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/status${projQuery(project, host)}`),

  /** One-shot SourceTree-style snapshot: status + staged + unstaged diffs. */
  getGitWorkspace: (project?: string, host?: string) =>
    fetchJSON<GitWorkspace>(`/api/git/workspace${projQuery(project, host)}`),

  /** Local branches, remote-tracking branches and tags, with upstream and
   *  ahead/behind. Read-only. */
  gitBranches: (project?: string, host?: string) =>
    fetchJSON<GitBranches>(`/api/git/branches${projQuery(project, host)}`),

  /** Recent commits, newest first. `all` lists every branch, remote and tag
   *  (the history graph's "All branches" scope); `skip` pages past the first
   *  `skip` commits. */
  gitLog: (
    project?: string,
    opts?: { limit?: number; skip?: number; all?: boolean },
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (project) params.set("project", project);
    if (host) params.set("host", host);
    params.set("limit", String(opts?.limit ?? 50));
    if (opts?.skip) params.set("skip", String(opts.skip));
    if (opts?.all) params.set("all", "1");
    return fetchJSON<GitCommit[]>(`/api/git/log?${params.toString()}`);
  },

  /** Diff of a single commit (for the commit detail pane). */
  gitShow: (commit: string, project?: string, host?: string) => {
    const params = new URLSearchParams({ commit });
    if (project) params.set("project", project);
    if (host) params.set("host", host);
    return fetchJSON<GitDiffFile[]>(`/api/git/show?${params.toString()}`);
  },

  /** Stage / unstage / discard a single hunk; returns the refreshed workspace. */
  gitHunk: (req: GitHunkRequest, project?: string, host?: string) =>
    fetchJSON<GitWorkspace>(`/api/git/hunk${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(req),
    }),

  /** Branch / commit actions from the history graph (checkout, merge,
   *  cherry-pick, reset, tag, …). A git refusal comes back as a 409 whose
   *  message is git's own text. reset-hard is sent with confirm:true: the
   *  history panel asks the user before it calls this. */
  gitRefAction: (req: GitRefActionRequest, project?: string, host?: string) =>
    fetchJSON<GitRefActionResult>(`/api/git/ref-action${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(req.action === "reset-hard" ? { ...req, confirm: true } : req),
    }),

  /** Fold selected commits on the current branch into the commit before each
   *  one. A git refusal comes back as a 409 whose message is git's own text. */
  gitSquash: (req: GitSquashRequest, project?: string, host?: string) =>
    fetchJSON<GitRefActionResult>(`/api/git/squash${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(req),
    }),

  // ── Git file actions (driven by the web file-tree context menu) ──
  // The target project is passed as ?project= (the same convention the GET
  // git endpoints use); paths/message travel in the JSON body.
  gitStage: (paths: string[], project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/stage${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
  gitUnstage: (paths: string[], project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/unstage${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
  gitDiscard: (paths: string[], project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/discard${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
  /** Append repo-relative paths to the repository's root .gitignore. Only
   *  meaningful for untracked paths (gitignore does not untrack a tracked
   *  file); the server dedupes and returns the refreshed status. */
  gitIgnore: (paths: string[], project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/ignore${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
  /** Resolve one conflicted file: resolution is "ours" | "theirs" | "mark".
   *  `mark` stages the file as-is and the server refuses while conflict
   *  markers remain, so the user cannot half-resolve. */
  gitResolveConflict: (
    req: GitConflictResolveRequest,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<GitWorkspace>(
      `/api/git/conflict/resolve${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify(req),
      },
    ),

  /** Chunks (conflict regions) of one conflicted file, in file order. Local
   *  projects only; the server answers 501 for a remote host. */
  gitConflictChunks: (path: string, project?: string) => {
    const params = new URLSearchParams({ path });
    if (project) params.set("project", project);
    return fetchJSON<GitConflictChunks>(
      `/api/git/conflict/chunks?${params.toString()}`,
    );
  },

  /** Keep one side of one chunk. The server applies it to the file it reads
   *  now, and refuses with 409 when `fingerprint` no longer matches. The file
   *  is staged once its last chunk is resolved. */
  gitResolveConflictChunk: (
    req: GitConflictChunkRequest,
    project?: string,
  ) =>
    fetchJSON<GitWorkspace>(
      `/api/git/conflict/chunks${projQuery(project)}`,
      {
        method: "POST",
        body: JSON.stringify(req),
      },
    ),

  /** Continue / abort / skip an operation that halted mid-flight. `kind` is
   *  the operation the panel currently shows; the server re-detects it and
   *  rejects a mismatch with 409, so a stale panel cannot abort a different
   *  operation. Which actions are valid depends on the kind — a merge has no
   *  skip, a bisect has no continue. */
  gitOperation: (req: GitOperationRequest, project?: string, host?: string) =>
    fetchJSON<GitOperationResult>(
      `/api/git/operation${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify(req),
      },
    ),

  gitStash: (
    message: string,
    paths: string[],
    project?: string,
    host?: string,
    includeUntracked = false,
  ) =>
    fetchJSON<GitStatus>(`/api/git/stash${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({
        paths,
        message,
        include_untracked: includeUntracked,
      }),
    }),

  /** Stash entries of the repo, newest first. */
  gitStashList: (project?: string, host?: string) =>
    fetchJSON<GitStash[]>(`/api/git/stash/list${projQuery(project, host)}`),

  /** Per-file diff of one stash entry (index = position in the stash list). */
  gitStashShow: (index: number, project?: string, host?: string) => {
    const params = new URLSearchParams({ index: String(index) });
    if (project) params.set("project", project);
    if (host) params.set("host", host);
    return fetchJSON<GitDiffFile[]>(`/api/git/stash/show?${params.toString()}`);
  },

  /** Restore selected files from a stash entry into the working tree
   *  (unstaged). The stash entry is kept. Returns the refreshed workspace. */
  gitStashApply: (
    index: number,
    paths: string[],
    project?: string,
    host?: string,
  ) =>
    fetchJSON<GitWorkspace>(`/api/git/stash/apply${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ index, paths }),
    }),

  /** Delete one stash entry. Returns the refreshed stash list. */
  gitStashDrop: (index: number, project?: string, host?: string) =>
    fetchJSON<GitStash[]>(`/api/git/stash/drop${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ index }),
    }),

  /** Checkouts of the project's repository, main first. `host` set routes the
   *  call through /api/remote/<host> to that host's own server (the host runs
   *  the local handlers); `?host=` is never sent.
   *  `limit`/`offset` page the list; omit both for the server's default page. */
  gitWorktrees: (
    project?: string,
    opts: { limit?: number; offset?: number; host?: string } = {},
  ) => {
    const extra: Record<string, string> = {};
    if (opts.limit !== undefined) extra.limit = String(opts.limit);
    if (opts.offset !== undefined) extra.offset = String(opts.offset);
    return fetchJSON<GitWorktree[]>(
      `/api/git/worktrees${projQuery(project, undefined, extra)}`,
      undefined,
      opts.host,
      project,
    );
  },

  /** Check out `branch` into .worktrees/<branch>: an existing local branch is
   *  reused, otherwise a new branch is created from HEAD. Returns the list.
   *  `host` routes through the remote proxy, as for gitWorktrees. */
  gitWorktreeCreate: (branch: string, project?: string, host?: string) =>
    fetchJSON<GitWorktree[]>(
      `/api/git/worktree${projQuery(project)}`,
      {
        method: "POST",
        body: JSON.stringify({ branch }),
      },
      host,
      project,
    ),

  /** Remove one linked worktree. Git refuses a dirty or locked checkout
   *  (409); the message carries git's reason. `force` passes --force, which
   *  discards uncommitted and untracked changes. Returns the refreshed list.
   *  `host` routes through the remote proxy, as for gitWorktrees. */
  gitWorktreeRemove: (
    path: string,
    force: boolean,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<GitWorktree[]>(
      `/api/git/worktree/remove${projQuery(project)}`,
      {
        method: "POST",
        body: JSON.stringify({ path, force }),
      },
      host,
      project,
    ),
  gitCommit: (
    message: string,
    paths: string[],
    project?: string,
    host?: string,
  ) =>
    fetchJSON<GitStatus>(`/api/git/commit${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths, message }),
    }),

  /**
   * Generate a commit message from a unified diff. The server prefers the
   * small model, else the main model, and never retries on another model
   * (see agent.ResolveCommitMessageModel).
   * Generation runs on the server serving the UI, so the diff is sent in the
   * body rather than fetched from a (possibly remote) project.
   */
  gitCommitMessage: (diff: string, project?: string) =>
    fetchJSON<{ message: string; model: string }>("/api/git/commit-message", {
      method: "POST",
      headers: { "X-Window-Id": getWindowId() },
      body: JSON.stringify({ diff, project }),
    }),

  // ── Git network actions ──
  gitFetch: (project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/fetch${projQuery(project, host)}`, {
      method: "POST",
    }),
  gitPull: (project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/pull${projQuery(project, host)}`, {
      method: "POST",
    }),
  gitPush: (project?: string, force = false, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/push${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ force }),
    }),
  /** Push one branch, set its upstream, or delete a remote branch. The
   *  Branches view uses this; the header's Push button keeps gitPush. */
  gitPushBranch: (req: GitPushRequest, project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/push${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(req),
    }),
  gitResetRemote: (project?: string, host?: string) =>
    fetchJSON<GitStatus>(`/api/git/reset-remote${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ force: true }),
    }),

  // ── File-system actions (web file-tree context menu) ──
  fsCopy: (paths: string[], destDir: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean }>(`/api/fs/copy${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths, dest_dir: destDir }),
    }),
  fsMove: (paths: string[], destDir: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean }>(`/api/fs/move${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths, dest_dir: destDir }),
    }),
  fsDelete: (paths: string[], project?: string, host?: string) =>
    fetchJSON<{ success: boolean }>(
      `/api/fs/delete${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify({ paths }),
      },
    ),
  fsRename: (path: string, newName: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean; path: string }>(
      `/api/fs/rename${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify({ path, new_name: newName }),
      },
    ),
  fsNewFile: (path: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean; path: string }>(
      `/api/fs/new-file${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify({ path }),
      },
    ),
  fsNewFolder: (path: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean; path: string }>(
      `/api/fs/new-folder${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify({ path }),
      },
    ),
  fsDuplicate: (path: string, project?: string, host?: string) =>
    fetchJSON<{ success: boolean; path: string }>(
      `/api/fs/duplicate${projQuery(project, host)}`,
      {
        method: "POST",
        body: JSON.stringify({ path }),
      },
    ),
  /**
   * Write one pasted OS file (Finder/Explorer) into a project directory.
   * The body is the RAW file, not JSON: pasted files can be binary, and the
   * JSON content-save endpoint takes a string. The server never overwrites —
   * a name collision yields a Finder-style "copy" name. `signal` aborts the
   * in-flight request (the fetch rejects with an AbortError).
   */
  fsUpload: async (
    destDir: string,
    file: File,
    project?: string,
    host?: string,
    signal?: AbortSignal,
  ): Promise<{ success: boolean; path: string }> => {
    const query = projQuery(project, host, { dest_dir: destDir, name: file.name });
    const res = await fetch(apiPath(`/api/fs/upload${query}`), {
      method: "POST",
      headers: { ...authHeaders(), "Content-Type": "application/octet-stream" },
      body: file,
      signal,
    });
    if (!res.ok) {
      const err = (await res.json().catch(() => ({ error: res.statusText }))) as { error?: string };
      throw new Error(err.error || res.statusText);
    }
    const text = await res.text();
    // A 200 with no body means the route answered something that is not this
    // endpoint (proxy/SPA fallback). Fail loudly instead of reporting a
    // successful paste that wrote nothing.
    if (text.trim() === "") throw new Error("upload returned an empty response");
    return JSON.parse(text) as { success: boolean; path: string };
  },
  // GET /api/fs/download: one project file as a stream for a Files-tree save.
  // Auth headers are required, so the caller saves the body itself
  // (saveResponseAsFile) instead of pointing an <a href> at the URL. On the
  // desktop shell the body streams into the native save panel; browsers use a blob.
  fsDownloadStream: async (path: string, project?: string, host?: string): Promise<Response> => {
    return fileStreamResponse(`/api/fs/download${projQuery(project, host, { path })}`);
  },
  // POST /api/fs/compress: write an archive of the selected paths into the
  // project next to the selection (Finder "Compress" style).
  fsCompress: (paths: string[], format: "zip" | "tgz", project?: string, host?: string) =>
    fetchJSON<{ success: boolean; path: string }>(`/api/fs/compress${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ paths, format }),
    }),
  // GET /api/fs/archive: one or more project paths bundled as a zip or tgz.
  fsArchiveStream: async (
    paths: string[],
    format: "zip" | "tgz",
    project?: string,
    host?: string,
  ): Promise<Response> => {
    const q = projQuery(project, host);
    const parts: string[] = [];
    if (q) parts.push(q.slice(1));
    parts.push(`format=${encodeURIComponent(format)}`);
    for (const p of paths) parts.push(`path=${encodeURIComponent(p)}`);
    return fileStreamResponse(`/api/fs/archive?${parts.join("&")}`);
  },
  // --- Cron (jobs, outbox, runs, targets) + reminders and tasks ------------
  //
  // Every method on this surface is PROJECT-SCOPED, and every one therefore
  // takes `project` (and `host`, for a remote project). The panel is already
  // keyed per project (`tabLoadKey(host, path, "cron")`), so before this the Cron
  // tab reset its loading state on a project switch while continuing to show the
  // previous project's jobs and reminders. Both args are optional so an
  // uncalled site still resolves to the server's default project rather than
  // 403-ing — but a caller in the web UI should always pass them.
  listCronJobs: (project?: string, host?: string) =>
    fetchJSON<CronJobsResponse>(`/api/cron${projQuery(project, host)}`, undefined, host),
  getCronJob: (id: string, project?: string, host?: string) =>
    fetchJSON<CronJob>(
      `/api/cron/${encodeURIComponent(id)}${projQuery(project, host)}`,
      undefined,
      host,
    ),
  addCronJob: (job: CronJobWriteRequest, project?: string, host?: string) =>
    fetchJSON<{ id: string }>(`/api/cron${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(job),
    }, host),
  updateCronJob: (
    id: string,
    patch: CronJobPatchRequest,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<CronJob>(
      `/api/cron/${encodeURIComponent(id)}${projQuery(project, host)}`,
      { method: "PATCH", body: JSON.stringify(patch) },
      host,
    ),
  deleteCronJob: (id: string, project?: string, host?: string) =>
    fetchEmpty(
      `/api/cron/${encodeURIComponent(id)}${projQuery(project, host)}`,
      { method: "DELETE" },
      host,
      project,
    ),
  getCronOutbox: (project?: string, host?: string) =>
    fetchJSON<CronOutboxResponse>(`/api/cron/outbox${projQuery(project, host)}`, undefined, host),
  drainCronOutbox: (project?: string, host?: string) =>
    fetchJSON<CronOutboxResponse>(
      `/api/cron/outbox${projQuery(project, host, { drain: "true" })}`,
      undefined,
      host,
    ),
  getCronRuns: (jobId: string, limit = 50, offset = 0, project?: string, host?: string) =>
    fetchJSON<CronRunsResponse>(
      `/api/cron/${encodeURIComponent(jobId)}/runs?limit=${limit}&offset=${offset}${projQueryAppend(project, host)}`,
      undefined,
      host,
    ),
  getCronRun: (jobId: string, runId: string, project?: string, host?: string) =>
    fetchJSON<CronRun>(
      `/api/cron/${encodeURIComponent(jobId)}/runs/${encodeURIComponent(runId)}${projQuery(project, host)}`,
      undefined,
      host,
    ),
  getCronTargets: (project?: string, host?: string) =>
    fetchJSON<CronTargetsResponse>(`/api/cron/targets${projQuery(project, host)}`, undefined, host),
  setCronTarget: (workdir: string, chatId: number, project?: string, host?: string) =>
    fetchJSON<{ ok: boolean }>(`/api/cron/targets${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify({ workdir, chat_id: chatId }),
    }, host),

  // --- Reminders and tasks -------------------------------------------------
  //
  // One implementation, two base paths: the server derives the kind from the
  // collection, so `kind` never travels on the wire. The paging params are
  // always explicit (offset is never omitted) so paging cannot silently
  // restart at 0 when a caller forgets one of them. Project scoping matches the
  // cron methods above.
  listReminderItems: (
    kind: ReminderItemKind,
    params: ReminderItemListParams = {},
    project?: string,
    host?: string,
  ) => {
    const q = new URLSearchParams();
    if (params.status) q.set("status", params.status);
    q.set("limit", String(params.limit ?? 0));
    q.set("offset", String(params.offset ?? 0));
    if (project) q.set("project", project);
    return fetchJSON<ReminderItemListResponse>(`/api/${kind}s?${q.toString()}`, undefined, host);
  },
  getReminderItem: (kind: ReminderItemKind, id: string, project?: string, host?: string) =>
    fetchJSON<ReminderItem>(
      `/api/${kind}s/${encodeURIComponent(id)}${projQuery(project, host)}`,
      undefined,
      host,
    ),
  addReminderItem: (
    kind: ReminderItemKind,
    item: ReminderItemWriteRequest,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<ReminderItem>(`/api/${kind}s${projQuery(project, host)}`, {
      method: "POST",
      body: JSON.stringify(item),
    }, host),
  updateReminderItem: (
    kind: ReminderItemKind,
    id: string,
    patch: ReminderItemPatchRequest,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<ReminderItem>(
      `/api/${kind}s/${encodeURIComponent(id)}${projQuery(project, host)}`,
      { method: "PATCH", body: JSON.stringify(patch) },
      host,
    ),
  deleteReminderItem: (
    kind: ReminderItemKind,
    id: string,
    project?: string,
    host?: string,
  ) =>
    fetchEmpty(
      `/api/${kind}s/${encodeURIComponent(id)}${projQuery(project, host)}`,
      { method: "DELETE" },
      host,
      project,
    ),
  /** Fire an item now, bypassing the due-time gate. */
  runReminderItem: (
    kind: ReminderItemKind,
    id: string,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<ReminderItem>(
      `/api/${kind}s/${encodeURIComponent(id)}/run${projQuery(project, host)}`,
      { method: "POST" },
      host,
    ),
  /**
   * Run history for a reminder/task. It is the SAME runs.jsonl cron writes, so
   * the caller passes the BARE item id and this prefixes it — the server keys
   * those rows by "<kind>:<id>", and making every caller remember that
   * invariant is how a history panel ends up silently empty.
   */
  getReminderItemRuns: (
    kind: ReminderItemKind,
    id: string,
    limit = 20,
    offset = 0,
    project?: string,
    host?: string,
  ) =>
    fetchJSON<CronRunsResponse>(
      `/api/${kind}s/${encodeURIComponent(`${kind}:${id}`)}/runs?limit=${limit}&offset=${offset}${projQueryAppend(project, host)}`,
      undefined,
      host,
    ),
  /** The delivery-log id the server writes for an item: "<kind>:<id>". */
  reminderDeliveryId: (kind: ReminderItemKind, id: string) => `${kind}:${id}`,

  getTheme: (name?: string) =>
    fetchJSON<ThemeResponse>(
      name ? `/api/theme?name=${encodeURIComponent(name)}` : "/api/theme",
    ),
  getThemes: () => fetchJSON<ThemesListResponse>("/api/themes"),
  // Appearance is local-only (spec §12): these never take a `host`. The list
  // is paginated server-side; walk every page so the picker cannot silently
  // hide the themes past the server's hard cap.
  getAppearanceThemes: async () => {
    const pageSize = 1000;
    const first = await fetchJSON<AppearanceThemesResponse>(
      `/api/appearance/themes?limit=${pageSize}&offset=0`,
    );
    const total = Number.isFinite(first.total) ? first.total : 0;
    const themes = Array.isArray(first.themes) ? [...first.themes] : [];
    while (themes.length < total) {
      const page = await fetchJSON<AppearanceThemesResponse>(
        `/api/appearance/themes?limit=${pageSize}&offset=${themes.length}`,
      );
      if (!Array.isArray(page.themes) || page.themes.length === 0) break;
      themes.push(...page.themes);
    }
    return {
      ...first,
      themes,
      offset: 0,
      limit: total,
      total,
      truncated: themes.length < total,
    };
  },
  getAppearanceTheme: (id: string) =>
    fetchJSON<ConvertedTheme>(appearanceThemePath(id)),
  getAppearanceSettings: () =>
    fetchJSON<AppearanceSettings>("/api/appearance/settings"),
  // The server REPLACES the stored block, so callers that mean to change one
  // field must include the current values of the others.
  setAppearanceSettings: (patch: AppearanceSettingsPatch) =>
    fetchJSON<AppearanceSettings>("/api/appearance/settings", {
      method: "PUT",
      body: JSON.stringify(patch),
    }),
  getSyncStatus: () => fetchJSON<SyncStatusResponse>("/api/sync/status"),
  syncLoginStart: () =>
    fetchJSON<SyncLoginStartResponse>("/api/sync/login/start", {
      method: "POST",
    }),
  syncLoginPoll: (deviceCode: string) =>
    fetchJSON<SyncLoginPollResponse>("/api/sync/login/poll", {
      method: "POST",
      body: JSON.stringify({ deviceCode }),
    }),
  syncLogout: () => fetchEmpty("/api/sync/logout", { method: "POST" }),
  // Trigger an immediate pull of both config and auth blobs (server -> local)
  // and return the refreshed sync status. Backs the manual "Sync now" button
  // and the auto-sync catch-up for blobs that are "not synced yet".
  syncNow: () => fetchJSON<SyncStatusResponse>("/api/sync/sync", { method: "POST" }),
  // Persist this machine's automatic-sync intent and start/stop the
  // background watcher to match. "Sync now" still works when off.
  setSyncEnabled: (enabled: boolean) =>
    fetchJSON<SyncStatusResponse>("/api/sync/enabled", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  getMCP: (host?: string, sessionId?: string) =>
    fetchJSON<MCPStatus[]>(
      sessionId
        ? `/api/mcp?session_id=${encodeURIComponent(sessionId)}`
        : "/api/mcp",
      undefined,
      host,
    ),
  // Short form of getAdvisorFull for the per-chat picker. Session-scoped for
  // the same reason as getAdvisorFull: a chat reads its OWN model.
  getAdvisor: (host?: string, sessionId?: string) =>
    fetchJSON<{ model: string; checkpoints: string[] }>(
      sessionId
        ? `/api/config/advisor?session_id=${encodeURIComponent(sessionId)}`
        : "/api/config/advisor",
      undefined,
      host,
    ),
  setAdvisor: (model: string, host?: string, sessionId?: string) =>
    fetchJSON<{ model: string; checkpoints: string[] }>(
      "/api/config/advisor",
      {
        method: "PUT",
        body: JSON.stringify(sessionId ? { model, session_id: sessionId } : { model }),
      },
      host,
    ),
  // Advisor on/off gate. With a sessionId it reads/writes that chat session's
  // own override (persisted to the session transcript metadata by the server,
  // never to global config); without one it is the process-wide default used
  // by the Settings form and the pre-session sidebar fallback. `host` routes a
  // session-scoped call to a remote project's server (/api/remote/<host>/…) —
  // without it the PUT hits the local server, which cannot resolve that
  // session and 404s, leaving a remote tab's toggle silently inert.
  getAdvisorEnabled: (sessionId?: string, host?: string) =>
    fetchJSON<{ enabled: boolean }>(
      sessionId
        ? `/api/config/advisor-enabled?session_id=${encodeURIComponent(sessionId)}`
        : "/api/config/advisor-enabled",
      undefined,
      host,
    ),
  setAdvisorEnabled: (enabled: boolean, sessionId?: string, host?: string) =>
    fetchJSON<{ enabled: boolean }>(
      "/api/config/advisor-enabled",
      {
        method: "PUT",
        body: JSON.stringify(
          sessionId ? { enabled, session_id: sessionId } : { enabled },
        ),
      },
      host,
    ),
  // Interactive pty terminal configuration for the server's single workdir.
  // The terminal itself is always enabled; these are availability/scrollback.
  // Pass a remote project's host+path to describe THAT host's shells instead
  // of this machine's (the server probes the remote and reports `remote: true`).
  getTerminalConfig: (host?: string, project?: string) => {
    const params = new URLSearchParams();
    if (host) params.set("host", host);
    if (host && project) params.set("project", project);
    const query = params.toString();
    return fetchJSON<{
      available?: boolean;
      scrollback_lines: number;
      font_family: string;
      font_size: number;
      shell: string;
      default_shell: string;
      available_shells: string[];
      work_dir: string;
      /** Present and true when the response describes a remote host. */
      remote?: boolean;
      /** Resolved font/colour source. Absent for a remote host: appearance is
       *  always answered by the LOCAL server (see terminalAppearance.ts). */
      appearance?: import("@/components/Terminal/terminalAppearance").TerminalAppearance;
      /** What was read from this machine's Ghostty config. */
      ghostty?: import("@/components/Terminal/terminalAppearance").GhosttyReport;
      appearance_scope?: "local" | "remote";
    }>(`/api/config/terminal${query ? `?${query}` : ""}`);
  },
  setTerminalScrollbackLines: (scrollback_lines: number) =>
    fetchJSON<{ scrollback_lines: number }>("/api/config/terminal", {
      method: "PUT",
      body: JSON.stringify({ scrollback_lines }),
    }),
  setTerminalFontConfig: (font_family: string, font_size: number) =>
    fetchJSON<{ font_family: string; font_size: number }>(
      "/api/config/terminal",
      {
        method: "PUT",
        body: JSON.stringify({ font_family, font_size }),
      },
    ),
  setTerminalShell: (shell: string) =>
    fetchJSON<{ shell: string }>("/api/config/terminal", {
      method: "PUT",
      body: JSON.stringify({ shell }),
    }),
  // Appearance is a whole block: `appearance_source` picks either the resolved
  // Ghostty configuration or ocode's own font/cell/theme settings. Percentages
  // are ABSOLUTE (100 = the font's natural cell), unlike the API's deltas.
  setTerminalAppearance: (appearance: {
    appearance_source: string;
    font_family: string;
    font_size: number;
    cell_width_percent: number;
    cell_height_percent: number;
    theme: string;
  }) =>
    fetchJSON<{
      font_family: string;
      font_size: number;
      appearance?: import("@/components/Terminal/terminalAppearance").TerminalAppearance;
      ghostty?: import("@/components/Terminal/terminalAppearance").GhosttyReport;
    }>("/api/config/terminal", {
      method: "PUT",
      body: JSON.stringify(appearance),
    }),
  getTerminalProcesses: () =>
    fetchJSON<
      { id: string; pid: number; cpu_percent: number; mem_bytes: number }[]
    >("/api/terminal/processes"),
  getBrowseProcesses: () =>
    fetchJSON<
      {
        state_key: string;
        tab_id: string;
        title: string;
        url: string;
        pid: number;
        cpu_percent: number;
        mem_bytes: number;
        js_heap_bytes: number;
        shared: boolean;
      }[]
    >("/api/browse/processes"),
  // TUI status (consolidated snapshot pushed by the TUI on every state
  // change). The web also subscribes to the "status" SSE event so the bar
  // updates live without polling.
  getTUIStatus: () => fetchJSON<TUIStatus>("/api/tui-status"),
  getSpending: (host?: string) =>
    fetchJSON<{ spending_usd: number; records: number }>(
      "/api/spending",
      undefined,
      host,
    ),
  getLSPStatuses: (host?: string) =>
    fetchJSON<{ lsp_servers: LSPStatus[] }>(
      "/api/lsp/statuses",
      undefined,
      host,
    ),
  getModifiedFiles: (host?: string) =>
    fetchJSON<{ modified_files: FileStatus[] }>(
      "/api/files/modified",
      undefined,
      host,
    ),
  getSessionContext: (id: string, host?: string) =>
    fetchJSON<{
      session_id: string;
      message_count: number;
      /** Provider-reported context occupancy from the backend (0 = none
       *  recorded yet). Never a client-side estimate. */
      current_tokens: number;
      max_tokens?: number;
      model?: string;
      /** Full token-budget breakdown shared with the TUI's local /context.
       *  Present only when a live agent existed and was not mid-turn. */
      report?: ContextBudgetReport;
    }>(`/api/sessions/${id}/context`, undefined, host),
  // Reconcile endpoint (Parts 03–05): authoritative turn state + the bus seq
  // watermark. Reconcile = state fetch + transcript refetch, never event
  // replay. The watchdog and the reconnect path use this to clear a stuck
  // streaming spinner.
  getSessionState: (id: string, host?: string) =>
    fetchJSON<{
      bootstrap_stage: string;
      turn_active: boolean;
      last_seq: number;
      // Persisted session title, read server-side without the transcript.
      // Lets a never-opened tab relabel from this poll alone (lazy tab
      // hydration — see reconcileOpenSessions). Absent for legacy sessions.
      title?: string;
      // Opaque stored-transcript token (see lib/sessionRevision). The
      // revalidation poll compares it against the revision the tab's
      // transcript was fetched at and refetches when it moved — the
      // cross-process sync signal for a write made by another ocode server
      // sharing this project. Absent for bridged/in-memory sessions.
      revision?: string;
      // Streaming text/thinking/tool_* frames still buffered from the
      // session's current turn (see appendLiveFrame server-side), replayed
      // by reconcileOpenSessions so a mid-turn reload doesn't lose the
      // in-progress reply. Absent/empty once the turn ends.
      live_frames?: { event: string; data: unknown; seq: number }[];
      // Unresolved asks the session's resident agent is paused on, read from
      // its live transcript. The authoritative recovery source when the
      // paused tool result never reached disk (so the fetched transcript
      // carries no sentinel to derive the pending dialog from). Absent when
      // the session is idle or has no live agent.
      pending_asks?: {
        permissions?: import("../api/types").SSEPermissionEvent[];
        questions?: {
          request_id: string;
          questions: import("../api/types").QuestionPrompt[];
        }[];
      };
      // Whether pending_asks was read from every source (the turn lock was
      // available, so the main-agent transcript was scanned). Absent/false
      // means the list is partial: an absent question id proves nothing.
      pending_asks_complete?: boolean;
      // The session has SETTLED on an unfinished turn (idle, unattended, and
      // the transcript tail is not a reply) — see the server's
      // Handler.sessionInterrupted. Drives the chat's interrupted-turn notice.
      // Absent when false, so a missing flag never invents an interruption.
      interrupted?: boolean;
      // Server-authoritative compaction lifecycle. Absent on older servers;
      // callers must preserve their local state when the field is missing.
      compacting?: boolean;
      compaction_started_at?: string;
      compaction_generation?: number;
      compaction_error?: string;
      // Name of the external agent that paused this session (peer control
      // socket). Absent when the session is not paused.
      peer_paused_by?: string;
    }>(`/api/sessions/${id}/state`, undefined, host),
  // Moves a session's working folder (`active_cwd`) inside its project. `path`
  // is an absolute folder, or "" to return to the project root. The server
  // answers 409 while a turn runs, a question is pending or the chat is a
  // Claude Code chat, and its message is shown to the user as is.
  setSessionCwd: (id: string, path: string, host?: string) =>
    fetchJSON<{ cwd: string; active_cwd: string }>(
      `/api/sessions/${encodeURIComponent(id)}/cwd`,
      { method: "PUT", body: JSON.stringify({ path }) },
      host,
    ),
  // Per-session status snapshot (Part 03): superset of /api/tui-status with
  // session_id populated and context_* included, so each tab renders its own
  // status without a TUI bridge.
  getSessionStatus: (id: string, host?: string) =>
    fetchJSON<TUIStatus>(`/api/sessions/${id}/status`, undefined, host),
  // ── Remote host lifecycle (local server, never proxied) ──
  // These hit /api/remote/{host}/<action> on the local server. status never
  // connects; connect brings the host up; restart kills and restarts its
  // `ocode serve --remote` (unguarded — running turns and terminals die).
  getRemoteHostStatus: (host: string) =>
    remoteLifecycleRequest<import("../api/types").RemoteHostStatus>(
      `/api/remote/${encodeURIComponent(host)}/status`,
      "GET",
    ),
  connectRemoteHost: (host: string, opts?: { force?: boolean }) =>
    remoteLifecycleRequest<import("../api/types").RemoteHostStatus>(
      `/api/remote/${encodeURIComponent(host)}/connect${opts?.force ? "?force=1" : ""}`,
      "POST",
    ),
  restartRemoteHost: (host: string) =>
    remoteLifecycleRequest<import("../api/types").RemoteHostStatus>(
      `/api/remote/${encodeURIComponent(host)}/restart`,
      "POST",
    ),
  // Live terminals on a remote host, via the existing reverse proxy. The
  // project header lets the proxy register the project on first use.
  listRemoteTerminals: (host: string, projectPath: string) =>
    fetchJSON<{ terminals: import("../api/types").RemoteTerminalEntry[] }>(
      `/api/terminal?project_path=${encodeURIComponent(projectPath)}`,
      undefined,
      host,
      projectPath,
    ).then((r) => r.terminals),
  getSmallModelWithEnabled: (host?: string) =>
    fetchJSON<{ model: string; enabled: boolean; priority: string }>(
      "/api/config/small-model",
      undefined,
      host,
    ),
  // ── OCR (new structured API) ──
  getOcrConfig: () =>
    fetchJSON<import("../api/types").OcrConfig>("/api/config/ocr"),
  setOcrConfig: (cfg: import("../api/types").OcrConfig) =>
    fetchJSON<import("../api/types").OcrConfig>("/api/config/ocr", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  getOcrModels: () =>
    fetchJSON<import("../api/types").OcrModelsResponse>("/api/ocr/models"),

  // ── Computer use ──
  // Auto-share-on-start. Reading is side-effect free: the server reports the
  // cached exposure only, never starts one, so this is safe to call on mount.
  getAutoShareConfig: () =>
    fetchJSON<AutoShareConfig>("/api/config/ocode/auto-share"),
  setAutoShareConfig: (enabled: boolean) =>
    fetchJSON<AutoShareConfig>("/api/config/ocode/auto-share", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),

  // ── Tailscale share (whole desktop) ──
  // Reading the share status is side-effect free; STARTING and STOPPING are
  // explicit POSTs so opening the Share dialog / Settings can never publish the
  // instance by itself.
  getShareStatus: () => fetchJSON<ShareStatus>("/api/tailscale-share"),
  startShare: () =>
    fetchJSON<ShareStatus>("/api/tailscale-share/start", { method: "POST" }),
  stopShare: () =>
    fetchJSON<ShareStatus>("/api/tailscale-share/stop", { method: "POST" }),
  getComputerUseConfig: () =>
    fetchJSON<import("../api/types").ComputerUseConfig>(
      "/api/config/computer-use",
    ),
  setComputerUseConfig: (enabled: boolean) =>
    fetchJSON<import("../api/types").ComputerUseConfig>(
      "/api/config/computer-use",
      {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      },
    ),
  // Triggers the operating-system permission prompts the computer tool needs
  // (macOS: Accessibility + Screen Recording + Automation). Informational and
  // no-op on Windows/Linux, which require no explicit grant.
  requestComputerUsePermissions: () =>
    fetchJSON<import("../api/types").ComputerUsePermissionReport>(
      "/api/config/computer-use/permissions",
      { method: "POST" },
    ),

  // ── System Permissions (OS permission manager) ──
  getSystemPermissions: () =>
    fetchJSON<import("../api/types").SystemPermissionsResponse>(
      "/api/config/system-permissions",
    ),
  // Toggle one entry, or add a custom path (send {path, label?}).
  setSystemPermission: (payload: {
    id?: string;
    enabled?: boolean;
    path?: string;
    label?: string;
  }) =>
    fetchJSON<import("../api/types").SystemPermissionsResponse>(
      "/api/config/system-permissions",
      { method: "PUT", body: JSON.stringify(payload) },
    ),
  deleteSystemPermission: (id: string) =>
    fetchJSON<import("../api/types").SystemPermissionsResponse>(
      `/api/config/system-permissions?id=${encodeURIComponent(id)}`,
      { method: "DELETE" },
    ),
  // With no id, reconciles every enabled-but-not-granted entry.
  requestSystemPermissions: (id?: string) =>
    fetchJSON<import("../api/types").SystemPermissionsResponse>(
      "/api/config/system-permissions/request",
      { method: "POST", body: JSON.stringify(id ? { id } : {}) },
    ),

  // ── OCR (legacy API, deprecated) ──
  getOcrEnabled: () =>
    fetchJSON<{ enabled: boolean; model: string }>("/api/config/ocr-enabled"),
  setOcrEnabled: (enabled: boolean) =>
    fetchJSON<{ enabled: boolean }>("/api/config/ocr-enabled", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  setOcrModel: (model: string) =>
    fetchJSON<{ model: string }>("/api/config/ocr-model", {
      method: "PUT",
      body: JSON.stringify({ model }),
    }),
  // Both send endpoints are called with async:true: the server acknowledges
  // with 202 as soon as the turn is dispatched instead of holding the request
  // open until the agent finishes. A browser allows only six concurrent
  // connections per origin over HTTP/1.1 (no TLS here, so no h2 multiplexing),
  // and a connection pinned for every running turn starved the other sessions'
  // requests — a second session would just sit there doing nothing. The turn's
  // output arrives over the session mirror (see SessionTabSync), which is where
  // the UI renders it from anyway.
  sendMessage: (
    sessionId: string,
    content: string,
    host?: string,
    rewindToken?: string,
    // Remote sends carry the project so the proxy can apply its bound profile.
    projectPath?: string,
  ) => {
    // Must be the same window id the ProfileSwitcher wrote its active profile
    // to (see getWindowId); re-deriving it here is what let the two diverge.
    const windowId = getWindowId();
    return fetchJSON<ChatResponse>(
      `/api/sessions/${sessionId}/message`,
      {
        method: "POST",
        headers: { "X-Window-Id": windowId },
        body: JSON.stringify({
          content,
          windowId,
          async: true,
          ...(rewindToken ? { rewindToken } : {}),
        }),
      },
      host,
      projectPath,
    );
  },
  // `activeCwd` is the folder a NOT-yet-started chat starts in (a draft's
  // `chatFolder`). The server honours it only on the request that creates the
  // session, so callers pass it on the first send and never on an existing one.
  // `projectPath` stays the project/checkout root.
  chat: (
    content: string,
    sessionId?: string,
    model?: string,
    requestId?: string,
    projectPath?: string,
    host?: string,
    permissionMode?: string,
    activeCwd?: string,
  ) => {
    const windowId = getWindowId();
    return fetchJSON<ChatResponse>(
      "/api/chat",
      {
        method: "POST",
        headers: { "X-Window-Id": windowId },
        body: JSON.stringify({
          content,
          sessionId,
          model,
          request_id: requestId,
          project_path: projectPath,
          windowId,
          // A draft ("new-*") tab has no server session id yet, so its permission
          // mode rides along with the first message; the server persists it as
          // the new session's override. Ignored for an existing session.
          permission_mode: permissionMode,
          active_cwd: activeCwd,
          async: true,
        }),
      },
      host,
      projectPath,
    );
  },
  // Run a shell command via POST /api/shell (the `!` prefix). `host` targets a
  // registered ocode Remote project: the server runs the command on that host
  // through the host's own login shell instead of locally. Omitted (or empty)
  // keeps the historical local execution.
  // `session` is the tab id: for a LOCAL project the server keeps a persistent
  // per-session shell keyed by it, so env/aliases/functions are present and
  // state (cwd, exports) persists between `!` commands. `cwd` comes back on
  // every server path.
  shellCommand: (
    command: string,
    workDir?: string,
    host?: string,
    session?: string,
  ) =>
    fetchJSON<{ output: string; exitCode: number; error: string; cwd: string }>(
      "/api/shell",
      {
        method: "POST",
        body: JSON.stringify({ command, workDir, host, session }),
      },
    ),
  /** `signal` aborts the request (the offline retry uses it so a hung attempt does
   *  not stay open). The write-through cache below runs only on a successful answer. */
  listProjects: (signal?: AbortSignal) => fetchJSON<Project[]>("/api/projects", { signal }).then((projects) => {
    // Write-through cache for offline read access (best-effort, non-blocking).
    import("../lib/offlineSync")
      .then(({ syncProjectToCache }) => {
        projects.forEach((p, i) => void syncProjectToCache(p, i));
      })
      .catch(() => {});
    return projects;
  }),
  /** The saved project root matching the server's working directory (auto-added
   *  when the cwd is a real project root), or null. Used to auto-select the
   *  sidebar project on startup. */
  getCurrentProject: () =>
    fetchJSON<{ project: Project | null; cwd?: string }>(
      "/api/projects/current",
    ),
  addProject: (path: string) =>
    fetchJSON<{ status: string }>("/api/projects", {
      method: "POST",
      body: JSON.stringify({ path }),
    }),
  /** Add a remote (SSH/WSL) project. Host is `[user@]host` or `wsl:<distro>`. */
  addRemoteProject: (host: string, path: string, port?: number) =>
    fetchJSON<{ status: string }>("/api/projects", {
      method: "POST",
      body: JSON.stringify({ host, path, ...(port ? { port } : {}) }),
    }),
  /** Create a NEW remote (SSH/WSL) project reusing an existing project's path,
   *  display name and group ("duplicate as remote"). Unlike addRemoteProject,
   *  a target that is already saved fails with HTTP 409 (ApiError) instead of
   *  silently reusing the existing row. */
  duplicateProjectAsRemote: (input: {
    host: string;
    path: string;
    port?: number;
    name?: string;
    group?: string;
  }) =>
    fetchJSON<Project>("/api/projects/duplicate", {
      method: "POST",
      body: JSON.stringify({
        host: input.host,
        path: input.path,
        ...(input.port ? { port: input.port } : {}),
        ...(input.name ? { name: input.name } : {}),
        ...(input.group ? { group: input.group } : {}),
      }),
    }),
  updateRemoteProject: (input: {
    old_host: string;
    old_path: string;
    path: string;
    kind: "ssh" | "wsl";
    user?: string;
    host?: string;
    port?: number;
    distro?: string;
  }) =>
    fetchJSON<Project>("/api/projects/remote", {
      method: "PATCH",
      body: JSON.stringify(input),
    }),
  removeProject: (path: string) =>
    fetchJSON<{ status: string }>("/api/projects/" + encodeURIComponent(path), {
      method: "DELETE",
    }),
  /** Remove with explicit host scope (for remote projects). */
  removeRemoteProject: (path: string, host: string) =>
    fetchJSON<{ status: string }>(
      `/api/projects/${encodeURIComponent(path)}?host=${encodeURIComponent(host)}`,
      { method: "DELETE" },
    ),
  listProjectSessions: (path: string, host?: string) =>
    fetchJSON<SessionInfo[]>(
      `${remoteApiBase(host)}/api/projects/sessions?path=${encodeURIComponent(path)}`,
    ),
  renameProject: (path: string, name: string, host?: string) =>
    fetchJSON<{ status: string }>("/api/projects/rename", {
      method: "POST",
      body: JSON.stringify(host ? { path, host, name } : { path, name }),
    }),
  reorderProjects: (refs: Array<{ path: string; host?: string }>) =>
    fetchJSON<{ status: string }>("/api/projects/reorder", {
      method: "POST",
      // Scoped form: remote entries are keyed by (host, verbatim path) so
      // the same path on two hosts (or local vs remote) keeps its own
      // position. Local entries omit host, preserving legacy semantics.
      body: JSON.stringify({
        projects: refs.map((r) => ({ path: r.path, host: r.host ?? "" })),
      }),
    }),
  setProjectGroup: (path: string, group: string, host?: string) =>
    fetchJSON<{ status: string }>("/api/projects/group", {
      method: "POST",
      body: JSON.stringify(host ? { path, host, group } : { path, group }),
    }),
  setProjectProfile: (path: string, profile: string, host?: string) =>
    fetchJSON<{ status: string }>("/api/projects/profile", {
      method: "POST",
      body: JSON.stringify(host ? { path, host, profile } : { path, profile }),
    }),
  listProfiles: () =>
    fetchJSON<{ profiles: { name: string }[] }>("/api/profiles"),
  listGroups: () => fetchJSON<ProjectGroup[]>("/api/projects/groups"),
  /** Every project's open-session tabs, server-side so every window/origin
   *  sees the same tab bar. */
  getTabs: () =>
    fetchJSON<{ projects: Record<string, ServerProjectTabs> }>("/api/tabs"),
  /** Full replacement of every project's open-session tabs. */
  setTabs: (projects: Record<string, ServerProjectTabs>) =>
    fetchJSON<{ status: string }>("/api/tabs", {
      method: "PUT",
      body: JSON.stringify({ projects }),
    }),
  /** Every project's open-terminal tabs, server-side so a terminal started in
   *  one client (the desktop app) is visible in another (a second browser).
   *  The shell was always shared — a remote project's pty lives on the host's
   *  `serve --remote` — but the tab LIST used to be per-origin localStorage,
   *  which is the only reason a second browser saw an empty strip. */
  getTerminalTabs: () =>
    fetchJSON<{ projects: Record<string, ServerProjectTerminals> }>("/api/terminal-tabs"),
  /** Merge of the projects the caller knows about. A key with an empty
   *  `terminals` list DELETES it (how a client persists "I closed this
   *  project's last tab"); keys absent from the body are preserved, so a client
   *  that has never seen another client's projects cannot wipe them. */
  setTerminalTabs: (projects: Record<string, ServerProjectTerminals>) =>
    fetchJSON<{ status: string }>("/api/terminal-tabs", {
      method: "PUT",
      body: JSON.stringify({ projects }),
    }),
  /** Every project's embedded-browser tab strip and navigation state, shared
   *  so every client on this server shows the same browser tabs and URLs. */
  getBrowserTabs: () =>
    fetchJSON<{ projects: Record<string, ServerProjectBrowsers> }>("/api/browser-tabs"),
  /** Merge of the projects the caller knows about. A project with an empty
   *  `tabs` list is deleted; projects absent from the body are preserved.
   *  Each entry must echo the `revision` it was read at. A stale entry makes
   *  the whole PUT fail with an ApiError whose `status` is 409 and whose
   *  `body` is `{ error, projects }`: `projects` is the current server state,
   *  so the caller re-merges its edit onto it and retries. Nothing was written. */
  setBrowserTabs: (projects: Record<string, ServerProjectBrowsers>) =>
    fetchJSON<{ status: string }>("/api/browser-tabs", {
      method: "PUT",
      body: JSON.stringify({ projects }),
    }),
  createGroup: (name: string) =>
    fetchJSON<{ status: string }>("/api/projects/groups", {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  deleteGroup: (name: string) =>
    fetchJSON<{ status: string }>(
      "/api/projects/groups/" + encodeURIComponent(name),
      {
        method: "DELETE",
      },
    ),
  renameGroup: (oldName: string, newName: string) =>
    fetchJSON<Project[]>("/api/projects/groups/rename", {
      method: "POST",
      body: JSON.stringify({ old_name: oldName, new_name: newName }),
    }),
  reorderGroups: (names: string[]) =>
    fetchJSON<{ status: string }>("/api/projects/groups/reorder", {
      method: "POST",
      body: JSON.stringify({ names }),
    }),
  setGroupCollapsed: (name: string, collapsed: boolean) =>
    fetchJSON<{ status: string }>("/api/projects/groups/collapse", {
      method: "POST",
      body: JSON.stringify({ name, collapsed }),
    }),
  // Monaco editor settings and extensions
  getMonacoSettings: () =>
    fetchJSON<{
      theme: string;
      font_size: number;
      tab_size: number;
      word_wrap: boolean;
      minimap: boolean;
      line_numbers: boolean;
    }>("/api/monaco/settings"),
  setMonacoSettings: (settings: Record<string, unknown>) =>
    fetchJSON<{ status: string }>("/api/monaco/settings", {
      method: "PUT",
      body: JSON.stringify(settings),
    }),
  listMonacoExtensions: () =>
    fetchJSON<
      Array<{ name: string; label: string; enabled: boolean; builtin: boolean }>
    >("/api/monaco/extensions"),
  toggleMonacoExtension: (name: string) =>
    fetchJSON<
      { name: string; label: string; enabled: boolean; builtin: boolean }[]
    >("/api/monaco/extensions/" + encodeURIComponent(name) + "/toggle", {
      method: "PUT",
    }),
  // Directory browser for the project sidebar folder picker.
  // On a remote host, `projectPath` (the saved project the browse belongs to)
  // is required: it rides in X-Ocode-Project, which the host proxy reads ahead
  // of ?path=, so the browse is admitted against that saved project.
  browseDirectory: async (path?: string, host?: string, projectPath?: string): Promise<BrowseResponse> => {
    const res = await fetchJSON<Omit<BrowseResponse, "directories"> & { directories: DirectoryEntry[] | null }>(
      "/api/browse" + (path ? "?path=" + encodeURIComponent(path) : ""),
      undefined,
      host,
      projectPath,
    );
    // Older remote servers send `directories: null` for a folder with no subfolders; normalise it once here.
    return { ...res, directories: res.directories ?? [] };
  },
  // Session operations
  compactSession: (id: string, host?: string, focus?: string) =>
    fetchJSON<{ original_len: number; compacted_len: number; cancelled?: boolean }>(
      `/api/sessions/${encodeURIComponent(id)}/compact`,
      { method: "POST", body: JSON.stringify(focus ? { focus } : {}) },
      host,
    ),
  /** Interrupt an in-flight compaction (manual or automatic) for the session.
   *  Idempotent: cancelled:false when nothing is compacting. */
  cancelCompaction: (id: string, host?: string) =>
    fetchJSON<{ cancelled: boolean }>(
      `/api/sessions/${encodeURIComponent(id)}/compact/cancel`,
      { method: "POST" },
      host,
    ),
  recapSession: (id: string, host?: string) =>
    fetchJSON<{ recap: string }>(
      `/api/sessions/${encodeURIComponent(id)}/recap`,
      undefined,
      host,
    ),
  shareSession: (id: string, host?: string) =>
    fetchJSON<{ markdown: string }>(
      `/api/sessions/${encodeURIComponent(id)}/share`,
      undefined,
      host,
    ),
  btwSession: (id: string, content: string, host?: string) =>
    fetchJSON<{ status: string }>(
      `/api/sessions/${encodeURIComponent(id)}/btw`,
      {
        method: "POST",
        body: JSON.stringify({ content }),
      },
      host,
    ),
  cancelBtw: (id: string, host?: string) =>
    fetchJSON<{ status: string }>(
      `/api/sessions/${encodeURIComponent(id)}/btw`,
      { method: "DELETE" },
      host,
    ),

  // Mask (secret redaction) config
  getMaskConfig: () =>
    fetchJSON<{ enabled: boolean; mode: string; model: string }>(
      "/api/config/mask",
    ),
  setMaskEnabled: (enabled: boolean) =>
    fetchJSON<{ enabled: boolean }>("/api/config/mask/enabled", {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  setMaskMode: (mode: string) =>
    fetchJSON<{ mode: string }>("/api/config/mask/mode", {
      method: "PUT",
      body: JSON.stringify({ mode }),
    }),
  setMaskModel: (model: string) =>
    fetchJSON<{ model: string }>("/api/config/mask/model", {
      method: "PUT",
      body: JSON.stringify({ model }),
    }),

  // ── File edit history ──
  undoFileChange: (session?: string, host?: string) =>
    fetchJSON<{ path: string; action: string }>(
      `/api/files/undo${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      { method: "POST" },
      host,
    ),
  redoFileChange: (session?: string, host?: string) =>
    fetchJSON<{ path: string; action: string }>(
      `/api/files/redo${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      { method: "POST" },
      host,
    ),

  // ── File content save (PUT) ──
  // host selects a registered remote project: it travels in the ?host=
  // query string (the server dispatches on hostParam(r) only — a host
  // field in the JSON body is ignored and the save would take the LOCAL
  // branch against a remote project_root).
  saveFileContent: (
    path: string,
    content: string,
    projectRoot?: string,
    expectedHash?: string,
    force?: boolean,
    host?: string,
  ) =>
    fetchJSON<{ path: string; saved: boolean }>(
      `/api/files/content${host ? `?host=${encodeURIComponent(host)}` : ""}`,
      {
        method: "PUT",
        body: JSON.stringify({
          path,
          content,
          project_root: projectRoot,
          expected_hash: expectedHash,
          force,
        }),
      },
    ),

  // ── File content load (GET) for the sidebar PreviewHost text/markdown
  // viewer (same endpoint the editor tabs use). host selects a registered
  // remote project — the read runs on that host.
  getFileContent: async (
    path: string,
    projectRoot?: string,
    host?: string,
  ): Promise<{ content: string; is_binary: boolean }> => {
    // Remote reads stream through the resumable loader (raw bytes, decoded here).
    if (host) return decodeRemoteFileContent(await loadRemoteFile("content", path, projectRoot, host));
    const query = new URLSearchParams({ path });
    if (projectRoot) query.set("project_root", projectRoot);
    const res = await fetch(apiPath(`/api/files/content?${query.toString()}`), {
      headers: authHeaders(),
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new Error(err.error || res.statusText);
    }
    const data = await res.json();
    return { content: data.content as string, is_binary: !!data.is_binary };
  },

  // ── Editor grant: allow the file editor/preview to open a path OUTSIDE
  // any project root.
  //
  // The server keeps these grants in memory, per server process, and NEVER
  // exposes them to the agent's permission scope — granting a directory here
  // does not let the agent read or write it without asking. The response root
  // is the canonical directory that was granted (the path itself when it is a
  // directory, its parent when it is a file) and is what the caller must pass
  // back as `project_root` so every later read of that file is anchored to
  // it. The response path is the requested file in that same canonical root
  // spelling (symlinks resolved), so it can be placed relative to the root.
  //
  // host routes the grant to a remote project's host — the grant then lives in
  // the remote server's own grant list (the remote runs the same code).
  grantFilePath: async (
    path: string,
    host?: string,
  ): Promise<{ root: string; path: string; granted: boolean; roots: string[] }> => {
    // A remote project's grant must land in the REMOTE server's grant list
    // (the remote runs the same code, with its own roots). The proxy prefix
    // routes the request there.
    const prefix = remoteApiBase(host);
    return fetchJSON<{ root: string; path: string; granted: boolean; roots: string[] }>(
      `${prefix}/api/files/grant`,
      { method: "POST", body: JSON.stringify({ path }) },
    );
  },

  // ── Editor grant: revoke a previously granted directory.
  revokeFileGrant: async (
    path: string,
    host?: string,
  ): Promise<{ root: string; revoked: boolean; roots: string[] }> => {
    const prefix = remoteApiBase(host);
    return fetchJSON<{ root: string; revoked: boolean; roots: string[] }>(
      `${prefix}/api/files/grant`,
      { method: "DELETE", body: JSON.stringify({ path }) },
    );
  },

  // ── Editor grant: list the currently granted directories.
  listFileGrants: async (host?: string): Promise<{ roots: string[] }> => {
    const prefix = remoteApiBase(host);
    return fetchJSON<{ roots: string[] }>(`${prefix}/api/files/grants`);
  },

  // ── Sidebar preview: open with the OS default app (native-fidelity
  // playback for pptx/docx) — forces the system opener, never the editor.
  openFileWithOS: (path: string, projectRoot?: string) =>
    fetchJSON<{ path: string; status: string }>("/api/files/open", {
      method: "POST",
      body: JSON.stringify({ path, mode: "os", project_root: projectRoot }),
    }),

  // ── Files tab: reveal a file/folder in the OS-native file manager (Finder
  // on macOS, Explorer on Windows, the desktop file manager on Linux). The
  // server runs the reveal command on its own host — there is no remote
  // branch, so callers must not use this for a remote project (it would
  // reveal an unrelated path on the local machine). A directory opens
  // directly; a file is selected in its containing folder.
  revealInFileManager: (path: string, projectRoot?: string) =>
    fetchJSON<{ path: string; status: string }>("/api/files/open", {
      method: "POST",
      body: JSON.stringify({ path, mode: "reveal", project_root: projectRoot }),
    }),

  // ── Sidebar preview: fetch raw bytes for pdf/docx/pptx/image/audio/video/mmd via
  // GET /api/files/raw (auth headers required — plain <img>/<iframe> tags
  // can't attach them, so callers use fetch + blob URLs). host selects a
  // registered remote project — the read runs on that host.
  //
  // `signal` ends the read: a viewer passes its effect's controller so an
  // unmount or file switch stops the download instead of holding a connection.
  fetchFileRaw: async (
    path: string,
    projectRoot?: string,
    host?: string,
    signal?: AbortSignal,
  ): Promise<ArrayBuffer> => {
    if (host) {
      // Remote reads stream through the resumable loader; copy into an
      // ArrayBuffer of exactly the received length.
      const bytes = await loadRemoteFile("raw", path, projectRoot, host, signal);
      const out = new ArrayBuffer(bytes.byteLength);
      new Uint8Array(out).set(bytes);
      return out;
    }
    const q = `path=${encodeURIComponent(path)}${projectRoot ? `&project_root=${encodeURIComponent(projectRoot)}` : ""}`;
    const res = await fetch(apiPath(`/api/files/raw?${q}`), {
      headers: authHeaders(),
      signal,
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new Error(err.error || res.statusText);
    }
    return res.arrayBuffer();
  },

  // ── Sidebar preview: save raw .xlsx bytes via PUT /api/files/raw (editable
  // ExcelViewer). Body is octet-stream, never JSON.
  //
  // A remote project's save travels in the ?host= query, exactly like
  // fetchFileRaw / saveFileContent / checkFileAccess: HandleSaveFileRaw
  // dispatches on hostParam(r) and writes on the host through the transport.
  // It must NOT use the /api/remote/{host} proxy prefix. That prefix is for
  // endpoints with no local remote branch, and its admission treats ?path= as
  // the PROJECT path — here ?path= is the FILE and ?project_root= is the
  // project, so the proxied form 403s with "unknown host or unregistered
  // project path" and every Excel save fails.
  //
  // A 409 (hash mismatch) throws an ApiError whose message holds the server's
  // "changed on disk" text so the viewer can show a reload hint.
  saveFileRaw: async (
    path: string,
    bytes: ArrayBuffer,
    opts: { projectRoot?: string; expectedHash?: string; force?: boolean; host?: string } = {},
  ): Promise<{ path: string; saved: boolean }> => {
    const q = new URLSearchParams({ path });
    if (opts.projectRoot) q.set("project_root", opts.projectRoot);
    if (opts.expectedHash) q.set("expected_hash", opts.expectedHash);
    if (opts.force) q.set("force", "1");
    if (opts.host) q.set("host", opts.host);
    const res = await fetch(apiPath(`/api/files/raw?${q.toString()}`), {
      method: "PUT",
      headers: { ...authHeaders(), "Content-Type": "application/octet-stream" },
      body: bytes,
    });
    if (!res.ok) {
      reportAuthFailure(res.status);
      const err = (await res.json().catch(() => ({ error: res.statusText }))) as { error?: string; message?: string };
      throw new ApiError(err.message || err.error || res.statusText, res.status, err);
    }
    const text = await res.text();
    if (text.trim() === "") return { path, saved: true };
    return JSON.parse(text) as { path: string; saved: boolean };
  },

  // Containment probe for preview-only tabs: resolves when the server would
  // serve path to the editor (same rules as fetchFileRaw), without reading it.
  // Rejects with the server's message, e.g. "path is outside the project root".
  checkFileAccess: async (path: string, projectRoot?: string, host?: string): Promise<void> => {
    const q = `path=${encodeURIComponent(path)}${projectRoot ? `&project_root=${encodeURIComponent(projectRoot)}` : ""}${host ? `&host=${encodeURIComponent(host)}` : ""}`;
    const res = await fetch(apiPath(`/api/files/access?${q}`), {
      headers: authHeaders(),
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new Error(err.error || res.statusText);
    }
  },

  // ── SQLite browser (read-only in this phase). host routes to a registered
  // remote project's server through the /api/remote/{host} proxy (the remote
  // server reads its own filesystem); projectRoot scopes path containment.
  dbInfo: (path: string, projectRoot?: string, host?: string) => {
    const q = new URLSearchParams({ path });
    if (projectRoot) q.set("project_root", projectRoot);
    return fetchJSON<DBInfo>(`/api/db/info?${q.toString()}`, undefined, host).then(normalizeDBInfo);
  },

  dbTable: (
    path: string,
    table: string,
    opts: {
      projectRoot?: string;
      limit?: number;
      offset?: number;
      /** SQL boolean expression, without the WHERE keyword. Server-validated. */
      filter?: string;
      /** Column to order by; the server refuses a column the table lacks. */
      sort?: string;
      dir?: "asc" | "desc";
      /** Ask for the total row count matching the filter. */
      count?: boolean;
      host?: string;
    } = {},
  ) => {
    const q = new URLSearchParams({ path, table });
    if (opts.projectRoot) q.set("project_root", opts.projectRoot);
    if (opts.limit != null) q.set("limit", String(opts.limit));
    if (opts.offset != null) q.set("offset", String(opts.offset));
    if (opts.filter) q.set("filter", opts.filter);
    if (opts.sort) q.set("sort", opts.sort);
    if (opts.dir) q.set("dir", opts.dir);
    if (opts.count) q.set("count", "1");
    return fetchJSON<DBTableResponse>(`/api/db/table?${q.toString()}`, undefined, opts.host).then(
      normalizeDBTable,
    );
  },

  /** One page of the parent rows a foreign-key column can reference, for the picker. */
  dbFKOptions: (
    path: string,
    table: string,
    column: string,
    opts: { projectRoot?: string; query?: string; limit?: number; offset?: number; host?: string } = {},
  ) => {
    const q = new URLSearchParams({ path, table, column });
    if (opts.projectRoot) q.set("project_root", opts.projectRoot);
    if (opts.query) q.set("q", opts.query);
    if (opts.limit != null) q.set("limit", String(opts.limit));
    if (opts.offset != null) q.set("offset", String(opts.offset));
    return fetchJSON<DBFKOptions>(`/api/db/fk-options?${q.toString()}`, undefined, opts.host);
  },

  /**
   * Download one BLOB cell's full bytes.
   *
   * The grid only ever carries the first 8 KB of a blob (`Blob.data` is a
   * prefix), so this is the only way to obtain the real value. The response is
   * raw bytes rather than JSON, and a NULL cell answers 204 — reported as
   * `isNull` so the caller does not save a zero-byte file for a cell that holds
   * nothing at all.
   */
  dbBlobDownload: async (
    path: string,
    table: string,
    column: string,
    key: Record<string, DBCell>,
    opts: { projectRoot?: string; host?: string } = {},
  ): Promise<{ data: ArrayBuffer | null; mediaType: string; byteLength: number; isNull: boolean }> => {
    const q = dbBlobQuery(path, table, column, key, opts.projectRoot);
    // Mirrors fetchJSON's host handling: a remote host is reached through the
    // /api/remote/{host} proxy, where the host's own server reads its own disk.
    const res = await fetch(apiPath(`${remoteApiBase(opts.host)}/api/db/blob?${q}`), {
      headers: authHeaders(),
    });
    if (res.status === 204) {
      return { data: null, mediaType: "", byteLength: 0, isNull: true };
    }
    if (!res.ok) {
      reportAuthFailure(res.status);
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new ApiError(err.message || err.error || res.statusText, res.status);
    }
    const data = await res.arrayBuffer();
    return {
      data,
      mediaType: (res.headers.get("Content-Type") ?? "").split(";")[0]!.trim().toLowerCase(),
      byteLength: data.byteLength,
      isNull: false,
    };
  },

  /**
   * Replace one BLOB cell from raw bytes.
   *
   * The bytes are the request body (not base64 in JSON), so the stored value is
   * exactly what the user picked and a 64 MB file does not inflate to 85 MB on
   * the wire.
   */
  dbBlobUpload: (
    path: string,
    table: string,
    column: string,
    key: Record<string, DBCell>,
    bytes: Uint8Array,
    opts: { projectRoot?: string; host?: string } = {},
  ) => {
    const q = dbBlobQuery(path, table, column, key, opts.projectRoot);
    // The bytes ARE the body (a BufferSource), not a Blob wrapping them: one
    // less copy for a 64 MB upload, and the caller's Uint8Array goes out
    // verbatim. The explicit Content-Type stops fetchJSON defaulting a binary
    // body to application/json.
    return fetchJSON<DBExecResult>(
      `/api/db/blob?${q}`,
      {
        method: "POST",
        body: bytes as unknown as BodyInit,
        headers: { "Content-Type": "application/octet-stream" },
      },
      opts.host,
    );
  },

  /** Run a maintenance operation: "analyze", "vacuum" or "integrity_check". */
  dbMaintenance: (
    path: string,
    op: "analyze" | "vacuum" | "integrity_check",
    opts: { projectRoot?: string; host?: string } = {},
  ) =>
    fetchJSON<{ rows?: string[]; rows_affected?: number; elapsed_ms?: number }>(
      "/api/db/maintenance",
      {
        method: "POST",
        body: JSON.stringify({ path, op, project_root: opts.projectRoot }),
      },
      opts.host,
    ),

  dbQuery: (
    path: string,
    sql: string,
    opts: { projectRoot?: string; limit?: number; host?: string } = {},
  ) =>
    fetchJSON<DBResultSet>(
      "/api/db/query",
      {
        method: "POST",
        body: JSON.stringify({
          path,
          sql,
          project_root: opts.projectRoot,
          limit: opts.limit,
        }),
      },
      opts.host,
    ).then(normalizeDBResult),

  /** Run a SQL statement the user has explicitly confirmed as a write. */
  dbExec: (
    path: string,
    sql: string,
    opts: { projectRoot?: string; host?: string } = {},
  ) =>
    fetchJSON<DBExecResult>(
      "/api/db/query",
      {
        method: "POST",
        body: JSON.stringify({ path, sql, project_root: opts.projectRoot, confirm: true }),
      },
      opts.host,
    ),

  /** Insert, update or delete one row. `key` identifies the row; `values` is the
   * new/inserted data. A key matching zero or many rows throws ApiError 409. */
  dbRow: (
    path: string,
    op: "insert" | "update" | "delete",
    table: string,
    opts: {
      projectRoot?: string;
      host?: string;
      key?: Record<string, DBCell>;
      values?: Record<string, DBCellInput>;
    } = {},
  ) =>
    fetchJSON<DBExecResult>(
      "/api/db/row",
      {
        method: "POST",
        body: JSON.stringify({
          path,
          op,
          table,
          key: opts.key,
          values: opts.values,
          project_root: opts.projectRoot,
        }),
      },
      opts.host,
    ),

  /** One guided DDL operation (add column / create or drop table / create or
   * drop index). The server builds the SQL from validated parts. */
  dbSchema: (
    path: string,
    op: "add_column" | "create_table" | "drop_table" | "create_index" | "drop_index",
    opts: {
      projectRoot?: string;
      host?: string;
      table?: string;
      index?: string;
      column?: DBColumnDef;
      columns?: DBColumnDef[];
      indexColumns?: string[];
      unique?: boolean;
    } = {},
  ) =>
    fetchJSON<DBExecResult>(
      "/api/db/schema",
      {
        method: "POST",
        body: JSON.stringify({
          path,
          op,
          table: opts.table,
          index: opts.index,
          column: opts.column,
          columns: opts.columns,
          index_columns: opts.indexColumns,
          unique: opts.unique,
          project_root: opts.projectRoot,
        }),
      },
      opts.host,
    ),

  // ── Sidebar preview (audio/video): exchange the bearer for a short-lived,
  // single-file capability the browser's media element can carry in the URL.
  // <video>/<audio> cannot set an Authorization header, and the master
  // ?token= form is forbidden in remote mode; the capability is scoped to this
  // one path. POST is authed normally, so the capability never leaves the
  // browser except as the media URL.
  getMediaToken: (path: string, projectRoot?: string) =>
    fetchJSON<{ token: string }>("/api/files/media-token", {
      method: "POST",
      body: JSON.stringify({ path, project_root: projectRoot }),
    }),

  // ── Session title / export ──
  setSessionTitle: (id: string, title: string, host?: string) =>
    fetchJSON<{ title: string }>(
      `/api/sessions/${encodeURIComponent(id)}/title`,
      { method: "PUT", body: JSON.stringify({ title }) },
      host,
    ),
  generateSessionTitle: (id: string, host?: string) =>
    fetchJSON<{ title: string }>(
      `/api/sessions/${encodeURIComponent(id)}/title/generate`,
      { method: "POST" },
      host,
    ),
  // The server returns raw markdown (text/markdown), not JSON, so this uses a
  // raw fetch and reads the body as text.
  exportSessionMarkdown: async (id: string, host?: string): Promise<string> => {
    const prefix = remoteApiBase(host);
    const res = await fetch(
      apiPath(`${prefix}/api/sessions/${encodeURIComponent(id)}/export`),
      { headers: authHeaders() },
    );
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new Error(err.error || res.statusText);
    }
    return res.text();
  },
  exportClaudeSession: (id: string, host?: string) =>
    fetchJSON<{ path: string }>(
      `${remoteApiBase(host)}/api/sessions/${encodeURIComponent(id)}/export-claude`,
    ),

  // ── Usage ──
  // `sessionId` scopes the summary to that chat's attributed ledger rows
  // (per-session spend history); `host` routes a remote session's read to its
  // own server.
  getUsage: (range?: string, sessionId?: string, host?: string) => {
    const params = new URLSearchParams();
    if (range) params.set("range", range);
    if (sessionId) params.set("session_id", sessionId);
    const q = params.toString();
    return fetchJSON<UsageSummary>(
      `/api/usage${q ? `?${q}` : ""}`,
      undefined,
      host,
    );
  },

  // ── Pulse ──
  /** GET /api/pulse — the cross-project live-sessions dashboard.
   *  `scope` is "live" (24h idle window) or "all" (7d). `cursor` comes from a
   *  previous page's `next_cursor`.
   *
   *  `host` routes the same request through the `/api/remote/{host}` reverse
   *  proxy so the remote host's own server answers for ITS sessions — the
   *  dashboard is local-host-blind by design, so the client fans the same call
   *  out to every host the SSE stream already relays (see pulseStore). Omit it
   *  for the local server. */
  getPulse: (scope: "live" | "all", cursor: string | null, limit: number, host?: string) => {
    const params = new URLSearchParams();
    params.set("scope", scope);
    if (cursor) params.set("cursor", cursor);
    params.set("limit", String(limit));
    return fetchJSON<PulsePage>(`/api/pulse?${params.toString()}`, undefined, host);
  },

  // ── Init ──
  initProject: (project?: string, host?: string) =>
    fetchJSON<{ path: string; status: string }>(
      "/api/init",
      {
        method: "POST",
        body: JSON.stringify({ project: project || undefined }),
      },
      host,
    ),

  // ── Permissions ──
  // Permission modes are PER CHAT SESSION. Every read/write takes an optional
  // sessionId so a yolo/sandbox toggle on one tab never leaks into another
  // chat or project. Omitting it (settings form) reports/inspects the
  // persisted config default. `host` routes a remote session's call to its
  // own server so the toggle applies to the session that actually lives there.
  getPermissions: (sessionId?: string, host?: string) =>
    fetchJSON<PermissionsResponse>(
      `/api/permissions${sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ""}`,
      undefined,
      host,
    ),
  getYolo: (sessionId?: string, host?: string) =>
    fetchJSON<{ yolo: boolean }>(
      `/api/permissions/yolo${sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ""}`,
      undefined,
      host,
    ),
  setYolo: (enabled: boolean, sessionId?: string, host?: string) =>
    fetchJSON<{ yolo: boolean }>(
      "/api/permissions/yolo",
      {
        method: "PUT",
        body: JSON.stringify({ enabled, session_id: sessionId }),
      },
      host,
    ),
  /** Set one chat session's live permission mode: normal|yolo|locked|sandbox.
   *  The override is persisted in that session's metadata so it survives
   *  resume and restart; it never affects any other session. */
  setPermissionMode: (mode: string, sessionId?: string, host?: string) =>
    fetchJSON<{ mode: string; session_id?: string }>(
      "/api/permissions/mode",
      {
        method: "PUT",
        body: JSON.stringify({ mode, session_id: sessionId }),
      },
      host,
    ),
  /** The persisted default permission mode new TUI/web/RC sessions start in. */
  getPermissionModeConfig: (host?: string) =>
    fetchJSON<PermissionModeConfigResponse>(
      "/api/config/ocode/permissions-mode",
      undefined,
      host,
    ),
  /** Persist the default permission mode: normal|yolo|locked|sandbox. */
  setPermissionModeConfig: (mode: string, host?: string) =>
    fetchJSON<PermissionModeConfigResponse>(
      "/api/config/ocode/permissions-mode",
      {
        method: "PUT",
        body: JSON.stringify({ mode }),
      },
      host,
    ),


  // ── Agent selection ──
  setAgent: (name: string, sessionId?: string, host?: string) =>
    fetchJSON<{ name: string; description: string }>(
      "/api/config/agent",
      {
        method: "PUT",
        body: JSON.stringify({ name, session_id: sessionId }),
      },
      host,
    ),

  // ── MCP enable/disable ──
  // Passing a sessionId scopes the toggle to that chat: the server persists the
  // global config (matching /mcp) but also records a per-session override and
  // rebuilds only that session's agent, so the change takes effect in the
  // current chat without disturbing others. host routes remote projects.
  setMCPEnabled: (
    name: string,
    enabled: boolean,
    host?: string,
    sessionId?: string,
  ) =>
    fetchJSON<{ name: string; status: string }>(
      `/api/mcp/${encodeURIComponent(name)}/${enabled ? "enable" : "disable"}${
        sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ""
      }`,
      { method: "PUT" },
      host,
    ),
  /** Start an async MCP reload. The server answers 202 and finishes in the
   *  background; poll getMCPReloadStatus (or use reloadMCPAndWait). */
  reloadMCP: (host?: string) =>
    fetchJSON<{ status: string; generation?: number }>(
      "/api/mcp/reload",
      { method: "POST" },
      host,
    ),
  getMCPReloadStatus: (host?: string) =>
    fetchJSON<{
      status: string;
      generation: number;
      tools: number;
      errors: string[];
    }>("/api/mcp/reload", undefined, host),
  /** Reload and poll until the server reports reloaded/failed. A throwing POST
   *  is fatal; a throwing poll is not retried (it surfaces as-is). */
  reloadMCPAndWait: async (
    host?: string,
  ): Promise<{ status: "reloaded" | "failed"; tools: number; errors: string[] }> => {
    await api.reloadMCP(host);
    const startedAt = Date.now();
    for (;;) {
      const s = await api.getMCPReloadStatus(host);
      if (s.status === "reloaded" || s.status === "failed") {
        return { status: s.status, tools: s.tools, errors: s.errors ?? [] };
      }
      if (Date.now() - startedAt >= 35_000) {
        throw new Error("MCP reload timed out after 35s");
      }
      await new Promise((resolve) => setTimeout(resolve, 250));
    }
  },

  // ── MCP OAuth (/mcp-auth) ──
  // The server refuses non-loopback callers (the browser callback only reaches
  // the machine running ocode), so a remote session surfaces a 403 explanation.
  startMCPAuth: (name: string, host?: string) =>
    fetchJSON<{
      job_id: string;
      server: string;
      status: string;
      browser_note?: string;
    }>(`/api/mcp/${encodeURIComponent(name)}/auth`, { method: "POST" }, host),
  getMCPAuthStatus: (jobId: string, host?: string) =>
    fetchJSON<{
      job_id: string;
      server: string;
      status: string;
      error?: string;
    }>(`/api/mcp/auth/${encodeURIComponent(jobId)}`, undefined, host),
  /** Install the ElevenLabs MCP preset (Streamable HTTP + OAuth via a hosted
   *  client-metadata document) and start the browser sign-in. Poll
   *  getMCPAuthStatus with the returned job id. Loopback-only: the OAuth
   *  callback must reach the machine running ocode. */
  connectElevenLabs: (host?: string) =>
    fetchJSON<{
      job_id: string;
      server: string;
      status: string;
      browser_note?: string;
    }>("/api/mcp/elevenlabs/connect", { method: "POST" }, host),

  connectOcodeMCP: (host?: string) =>
    fetchJSON<{ name: string; type: string; enabled: boolean }>(
      "/api/mcp/ocode/connect",
      { method: "POST" },
      host,
    ),

  // ── Plugins ──
  listPlugins: () => fetchJSON<PluginInfo[]>("/api/plugins"),
  setPluginEnabled: (name: string, enabled: boolean) =>
    fetchJSON<{ name: string; status: string }>(
      `/api/plugins/${encodeURIComponent(name)}/${enabled ? "enable" : "disable"}`,
      { method: "PUT" },
    ),
  installPlugin: (source: string) =>
    fetchJSON<InstallPluginResult>("/api/plugins", {
      method: "POST",
      body: JSON.stringify({ source }),
    }),
  /** Skills of the latest @tanstack/intent on npm (fetched server-side). */
  listIntentSkills: (signal?: AbortSignal) =>
    fetchJSON<IntentPackageInfo>("/api/skills/tanstack-intent", { signal }),
  /** Install the named @tanstack/intent skills into ~/.claude/skills. */
  installIntentSkills: (names: string[]) =>
    fetchJSON<{ report: string }>("/api/skills/tanstack-intent/install", {
      method: "POST",
      body: JSON.stringify({ names }),
    }),
  removePlugin: async (name: string): Promise<void> => {
    const res = await fetch(
      apiPath(`/api/plugins/${encodeURIComponent(name)}`),
      { method: "DELETE", headers: authHeaders() },
    );
    // 204 No Content on success; any 2xx is acceptable.
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new Error(err.error || res.statusText);
    }
  },

  // ── Dynamic commands / skills ──
  listCommands: () => fetchJSON<CommandEntry[]>("/api/commands"),
  // `projectPath` scopes the list to one project (its own disables apply too);
  // without it the shared, project-agnostic list is returned.
  listSkills: (host?: string, projectPath?: string) => {
    const qs = new URLSearchParams();
    if (projectPath) qs.set("path", projectPath);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return fetchJSON<SkillEntry[]>(`/api/skills${suffix}`, undefined, host);
  },

  // ── Skill enable/disable (chat sidebar) ──────────────────────────────────
  // "Enabled" means DISCOVERABLE: advertised in the skill catalog, discovery
  // corpus, Kaizen digest and slash list, and loadable by the skill tool. A
  // disabled skill is still returned by the manage listing so the UI can switch
  // it back on; an already-attached body is never retracted.
  //
  // `projectPath` selects the project whose .ocode/settings.json holds the
  // preference (the sidebar writes project scope). `sessionId` asks the server
  // to rebuild that chat's agent so the change lands without a restart.
  //
  // `global: true` writes the GLOBAL layer (the machine-wide ocodeconfig.json)
  // instead of a project's layer. It is an EXPLICIT selector, not an omission:
  // the server's default workDir is never empty in a real deployment, so
  // omitting the scope would silently write the PROJECT layer of whatever
  // project the server last used — which is what made the Settings → Skills
  // form's "disabled in every new chat on this machine" promise false.
  getManageableSkills: (
    host?: string,
    projectPath?: string,
    global?: boolean,
  ) => {
    const qs = new URLSearchParams();
    if (global) qs.set("scope", "global");
    if (projectPath) qs.set("path", projectPath);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return fetchJSON<ManageableSkillsResponse>(`/api/skills/manage${suffix}`, undefined, host);
  },

  setSkillEnabled: (
    name: string,
    enabled: boolean,
    host?: string,
    projectPath?: string,
    sessionId?: string,
    global?: boolean,
  ) => {
    const qs = new URLSearchParams();
    if (global) qs.set("scope", "global");
    if (projectPath) qs.set("path", projectPath);
    if (sessionId) qs.set("session_id", sessionId);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return fetchJSON<{ name: string; enabled: boolean; project_root: string }>(
      `/api/skills/${encodeURIComponent(name)}/${enabled ? "enable" : "disable"}${suffix}`,
      { method: "PUT" },
      host,
    );
  },

  // ── Velo snapshot watcher (/api/velo) ──
  // `project` is the project root the server resolves against its registry;
  // `host` routes the call to a remote project's own server. Never build the
  // /api/remote URL here — fetchJSON prefixes it.
  getVeloStatus: (project: string, host?: string) =>
    fetchJSON<VeloStatus>(
      `/api/velo/status?project=${encodeURIComponent(project)}`,
      undefined,
      host,
    ),
  // Returns as soon as the save is recorded. When enabling, the response can
  // already be state "starting" while the watcher launches in the background;
  // callers poll getVeloStatus until the state leaves "starting".
  setVelo: (
    input: { project: string; enabled: boolean; binary?: string },
    host?: string,
  ) =>
    fetchJSON<VeloStatus>("/api/velo", {
      method: "PUT",
      body: JSON.stringify(input),
    }, host),

  // ── Velo file history (/api/velo/file-history, file-diff, restore) ──
  // Same project + host contract as getVeloStatus: remote projects route to
  // the host's own server through fetchJSON's remote base.
  getVeloFileHistory: (
    project: string,
    path: string,
    opts?: { skip?: number; limit?: number },
    host?: string,
  ) => {
    const qs = new URLSearchParams({ project, path });
    if (opts?.skip !== undefined) qs.set("skip", String(opts.skip));
    if (opts?.limit !== undefined) qs.set("limit", String(opts.limit));
    return fetchJSON<VeloFileHistory>(`/api/velo/file-history?${qs.toString()}`, undefined, host);
  },
  getVeloFileDiff: (
    project: string,
    path: string,
    snapshot: string,
    opts?: { against?: string },
    host?: string,
  ) => {
    const qs = new URLSearchParams({ project, path, snapshot });
    if (opts?.against) qs.set("against", opts.against);
    return fetchJSON<VeloFileDiff>(`/api/velo/file-diff?${qs.toString()}`, undefined, host);
  },
  restoreVeloFile: (
    input: { project: string; path: string; snapshot: string; current_hash: string },
    host?: string,
  ) =>
    fetchJSON<{ restored: boolean }>("/api/velo/restore", {
      method: "POST",
      body: JSON.stringify(input),
    }, host),
  restoreVeloChunk: (
    input: {
      project: string;
      path: string;
      snapshot: string;
      current_hash: string;
      old_start: number;
      old_end: number;
      new_start: number;
      new_end: number;
    },
    host?: string,
  ) =>
    fetchJSON<{ restored: boolean }>("/api/velo/restore-chunk", {
      method: "POST",
      body: JSON.stringify(input),
    }, host),

  // ── Command context (repo-analysis prompts for /review, /learn, ...) ──
  // `project` selects which registered repo root the prompt is assembled from
  // (the server resolves it against its registry); `host` routes the call to a
  // remote project's server. Without both, a remote/multi-project tab got the
  // server's default workdir instead of its own repo.
  getCommandContext: (
    name: string,
    args?: string,
    project?: string,
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (args) params.set("args", args);
    if (project) params.set("project", project);
    const qs = params.toString();
    return fetchJSON<{ prompt: string }>(
      `/api/command-context/${encodeURIComponent(name)}${qs ? `?${qs}` : ""}`,
      undefined,
      host,
    );
  },

  // ── Slash-command parity (/paths, /mem, /ban, /autocontinue, /connect, /docs) ──
  getPathsInfo: (project?: string) => {
    const query = project ? `?project=${encodeURIComponent(project)}` : "";
    return fetchJSON<{
      work_dir: string;
      extra_allowed_paths: string[];
      upload_dir: string;
      active_opencode_path: string;
      text: string;
    }>(`/api/paths${query}`);
  },
  getMemoryStatus: (project?: string) => {
    const query = project ? `?project=${encodeURIComponent(project)}` : "";
    return fetchJSON<MemoryStatusResponse>(`/api/memory/status${query}`);
  },
  setBashRule: (prefix: string, level: "allow" | "deny" | "ask", host?: string) =>
    fetchJSON<{ prefix: string; level: string }>("/api/permissions/bash-rule", {
      method: "POST",
      body: JSON.stringify({ prefix, level }),
    }, host),
  // Batch write behind the Settings → Permissions rule editor. The body is a
  // DELTA, never a replacement map: a rule another surface added between the
  // editor's load and its save (TUI /ban, the /ban slash command) must survive.
  setBashRules: (delta: BashRulesDelta, host?: string) =>
    fetchJSON<{ bash_rules: PermissionRule[] }>("/api/permissions/bash-rules", {
      method: "PUT",
      body: JSON.stringify(delta),
    }, host),
  // ── Durable interpreter grants (whitelisted scripts) ──
  // Settings forms are global (no host threading) per project convention.
  listAutoGrants: () =>
    fetchJSON<AutoGrantsResponse>("/api/permissions/grants"),
  revokeAutoGrant: (index: number) =>
    fetchJSON<RevokeAutoGrantResponse>(
      `/api/permissions/grants?index=${encodeURIComponent(String(index))}`,
      { method: "DELETE" },
    ),
  getAutoContinue: (sessionId?: string, host?: string) =>
    fetchJSON<{ enabled: boolean; model: string }>(
      sessionId
        ? `/api/config/ocode/autocontinue?session_id=${encodeURIComponent(sessionId)}`
        : "/api/config/ocode/autocontinue",
      undefined,
      host,
    ),
  setAutoContinue: (
    fields: { enabled?: boolean; model?: string; clear?: boolean },
    sessionId?: string,
    host?: string,
  ) =>
    fetchJSON<{ enabled: boolean; model: string }>(
      "/api/config/ocode/autocontinue",
      {
        method: "PUT",
        body: JSON.stringify(sessionId ? { ...fields, session_id: sessionId } : fields),
      },
      host,
    ),
  connectProvider: (provider: string, api_key: string) =>
    fetchJSON<{ provider: string; key: string }>("/api/auth/connect", {
      method: "POST",
      body: JSON.stringify({ provider, api_key }),
    }),
  // ── Connectors: the /connect routes behind Settings → Connectors ──
  // NOTE `connectProvider` above is a DIFFERENT, older server route
  // (POST /api/auth/connect, `s.handleConnectProvider`). The list endpoint
  // below is GET on the same path. They must not be merged.
  listConnectProviders: (host?: string) =>
    fetchJSON<{ providers: ConnectProvider[] }>("/api/auth/connect", undefined, host),
  setConnectCredential: (provider: string, payload: ConnectSetPayload, host?: string) =>
    fetchJSON<{ ok: boolean; provider: ConnectProvider }>(
      `/api/auth/connect/${encodeURIComponent(provider)}`,
      { method: "PUT", body: JSON.stringify(payload) },
      host,
    ),
  removeConnectCredential: (provider: string, host?: string) =>
    fetchJSON<{ ok: boolean; provider: ConnectProvider }>(
      `/api/auth/connect/${encodeURIComponent(provider)}`,
      { method: "DELETE" },
      host,
    ),
  testConnectCredential: (provider: string, host?: string) =>
    fetchJSON<{ ok: boolean; error?: string }>(
      `/api/auth/connect/${encodeURIComponent(provider)}/test`,
      { method: "POST" },
      host,
    ),
  // `mode` picks how a loopback OAuth flow completes. "auto" (the default when
  // omitted) binds the callback port on the SERVER and finishes when the
  // provider redirects the browser back there — only correct when the browser
  // and ocode share a machine. Pass "manual" when they do not (a
  // `serve --remote` host, or a second device): nothing is bound and the user
  // pastes the redirect back, which surfaces as a paste box because the flow
  // comes back in state "waiting_input".
  startConnectFlow: (provider: string, method: string, host?: string, mode?: "auto" | "manual") =>
    fetchJSON<ConnectFlow & { note?: string }>(
      `/api/auth/connect/${encodeURIComponent(provider)}/oauth/start`,
      { method: "POST", body: JSON.stringify({ method, ...(mode ? { mode } : {}) }) },
      host,
    ),
  getConnectFlow: (flowId: string, host?: string) =>
    fetchJSON<ConnectFlow>(`/api/auth/connect/flows/${encodeURIComponent(flowId)}`, undefined, host),
  submitConnectFlowInput: (flowId: string, input: ConnectFlowInput, host?: string) =>
    fetchJSON<ConnectFlow>(
      `/api/auth/connect/flows/${encodeURIComponent(flowId)}/input`,
      { method: "POST", body: JSON.stringify(input) },
      host,
    ),
  cancelConnectFlow: (flowId: string, host?: string) =>
    fetchJSON<ConnectFlow>(
      `/api/auth/connect/flows/${encodeURIComponent(flowId)}`,
      { method: "DELETE" },
      host,
    ),
  getDocsStatus: (project?: string, host?: string) => {
    const query = project ? `?project=${encodeURIComponent(project)}` : "";
    return fetchJSON<{ enabled: boolean; text: string }>(
      `/api/docs/status${query}`,
      undefined,
      host,
    );
  },
  docsInit: (project?: string, host?: string) => {
    const query = project ? `?project=${encodeURIComponent(project)}` : "";
    return fetchJSON<{ result: string; annotate_prompt?: string }>(
      `/api/docs/init${query}`,
      {
        method: "POST",
      },
      host,
    );
  },
  docsUpdate: (
    sessionId: string,
    focus: string,
    project?: string,
    host?: string,
  ) => {
    const params = new URLSearchParams();
    if (project) params.set("project", project);
    const query = params.toString();
    return fetchJSON<{ result: string }>(
      `/api/docs/update${query ? `?${query}` : ""}`,
      {
        method: "POST",
        body: JSON.stringify({ session_id: sessionId, focus }),
      },
      host,
    );
  },
  docsCleanup: (confirm: boolean, project?: string, host?: string) => {
    const params = new URLSearchParams();
    if (project) params.set("project", project);
    const query = params.toString();
    return fetchJSON<{ result: string; cleanup_prompt?: string }>(
      `/api/docs/cleanup${query ? `?${query}` : ""}`,
      {
        method: "POST",
        body: JSON.stringify({ confirm }),
      },
      host,
    );
  },

  // ── GitHub (backing /github pr|issue) ──
  getGithubPR: (owner: string, repo: string, number: number) =>
    fetchJSON<{ pr: Record<string, unknown>; diff?: string }>(
      `/api/github/pr/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${number}`,
    ),
  getGithubIssues: (owner: string, repo: string, state?: string) =>
    fetchJSON<Record<string, unknown>[]>(
      `/api/github/issues/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}${state ? `?state=${encodeURIComponent(state)}` : ""}`,
    ),

  // ── Agent question prompts ──
  // Answer a pending `question` prompt raised by the agent. Resolves with 202
  // as soon as the answer is recorded — the continuation turn runs in the
  // background — so callers must NOT gate the visible result on this promise.
  // Throws on 404/409 so callers can dismiss a stale dialog.
  // A ui ask (kind "ui") takes an object of state values keyed by $bindState
  // JSON pointer instead of a list of question answers; the server decides by
  // the transcript row's kind and refuses a body of the wrong shape.
  answerQuestion: (
    requestId: string,
    sessionId: string | null,
    answers: import("./types").QuestionAnswerPayload[] | Record<string, unknown>,
    host?: string,
  ) =>
    fetchJSON<ChatResponse>(
      "/api/questions",
      {
        method: "POST",
        body: JSON.stringify({
          request_id: requestId,
          session_id: sessionId ?? undefined,
          answers,
        }),
      },
      host,
    ),

  // Explicitly dismiss a pending `question` prompt without answering it. This
  // is the final server-side action behind the dialog's "Don't answer" button;
  // X and Escape only hide the dialog locally. The server rewrites the sentinel
  // tool result in place with a dismissal notice, persists it, and broadcasts
  // `question_resolved`; no continuation turn runs, so the session goes idle
  // and the next user message starts an ordinary turn.
  cancelQuestion: (
    requestId: string,
    sessionId: string | null,
    host?: string,
  ) =>
    fetchJSON<ChatResponse>(
      "/api/questions/cancel",
      {
        method: "POST",
        body: JSON.stringify({
          request_id: requestId,
          session_id: sessionId ?? undefined,
        }),
      },
      host,
    ),

  // ── Agent permission prompts ──
  // Resolve a pending PERMISSION_ASK raised by the agent (headless serve mode).
  // Distinct from the config POST /api/permissions (which sets a tool rule).
  // `decision` is allow | deny | always_rule | always_tool; the legacy boolean
  // `approved` is still accepted by the server for old clients. Resolves with
  // 202 as soon as the decision is recorded — the approved tool execution and
  // the continuation round run in the background — so callers must NOT gate the
  // visible result on this promise. Throws on 404/409 so callers can dismiss a
  // stale dialog.
  resolvePermission: (
    requestId: string,
    sessionId: string | null,
    decision: PermissionDecision,
    host?: string,
    // For always_rule on a bash ask: the prefix rule the user picked from the
    // ask's candidates. Omitted means "use the narrowest derived rule".
    prefix?: string,
    // Elevation approval only: the masked password, sent in the body to the
    // server that owns the pending ask so it can be stored before re-execution.
    // Omitted for ordinary asks; never echoed back in a response.
    password?: string,
  ) =>
    fetchJSON<ChatResponse>(
      "/api/permissions/resolve",
      {
        method: "POST",
        body: JSON.stringify({
          request_id: requestId,
          session_id: sessionId ?? undefined,
          decision,
          prefix,
          ...(password ? { password } : {}),
        }),
      },
      host,
    ),
  // ── Changes tab (session file changes) ──
  // `host` routes a remote (SSH/WSL) project's session-scoped request through
  // /api/remote/{host}; without it the local server answers (and returns an
  // empty list / 404) for a remote session.
  listChanges: (session?: string, host?: string) =>
    fetchJSON<FileChange[]>(
      `/api/changes${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      undefined,
      host,
    ),
  getChangeDiff: (session: string | undefined, path: string, host?: string, projectRoot?: string) =>
    fetchJSON<ChangeDiff>(
      `/api/changes/diff?${session ? `session=${encodeURIComponent(session)}&` : ""}path=${encodeURIComponent(path)}`,
      undefined,
      host,
      projectRoot,
    ),
  undoChangeFile: (session: string | undefined, path: string, host?: string, projectRoot?: string) =>
    fetchJSON<Record<string, never>>(
      `/api/changes/undo-file${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      { method: "POST", body: JSON.stringify({ path }) },
      host,
      projectRoot,
    ),
  undoChangeBlock: (session: string | undefined, path: string, host?: string, projectRoot?: string) =>
    fetchJSON<Record<string, never>>(
      `/api/changes/undo-block${session ? `?session=${encodeURIComponent(session)}` : ""}`,
      { method: "POST", body: JSON.stringify({ path }) },
      host,
      projectRoot,
    ),

  // ── UML tab (AST symbol index) ──
  // `project` is the session's project root. The server validates it
  // against its local allowed roots and refuses remote `host` in v1.
  uml: (project: string, host?: string) =>
    fetchJSON<UmlResponse>(`/api/uml?project=${encodeURIComponent(project)}`, undefined, host),
  umlStatus: (project: string, host?: string) =>
    fetchJSON<UmlStatusResponse>(`/api/uml/status?project=${encodeURIComponent(project)}`, undefined, host),

  // ── Session logs (Logs tab) ──
  // Session-scoped; `host` routes a remote project's logs to that host's
  // server instead of showing the local server's ring buffer.
  getLogs: (sessionId: string, host?: string) =>
    fetchJSON<{ kind: string; message: string; session_id?: string }[]>(
      `/api/logs?session_id=${encodeURIComponent(sessionId)}`,
      undefined,
      host,
    ),
  clearLogs: (sessionId: string, host?: string) =>
    fetchJSON<{ status: string }>(
      `/api/logs?session_id=${encodeURIComponent(sessionId)}`,
      { method: "DELETE" },
      host,
    ),

  // ── Secret (age-encrypted file/dir) management ──
  secretInit: (path: string, passphrase: string, confirmPassphrase: string) =>
    fetchJSON<{ key_path: string }>("/api/secret/init", {
      method: "POST",
      body: JSON.stringify({
        path,
        passphrase,
        confirm_passphrase: confirmPassphrase,
      }),
    }),
  secretScan: (path: string, mode: "encrypt" | "decrypt") =>
    fetchJSON<SecretScanResponse>(
      `/api/secret/scan?path=${encodeURIComponent(path)}&mode=${mode}`,
    ),
  // CLI-utility detection/install — the `/tools` command's data source. These
  // hit the local server; a remote project's SPA routes them through
  // /api/remote/<host>/… so the probe runs on the remote host's PATH.
  getCliTools: (host?: string) =>
    fetchJSON<CliToolsResponse>("/api/cli-tools", undefined, host),
  startCliToolsInstall: (tool: string, host?: string) =>
    fetchJSON<CliToolInstallStartResponse>(
      "/api/cli-tools/install",
      { method: "POST", body: JSON.stringify({ tool }) },
      host,
    ),
  getCliToolsInstallStatus: (jobId: string, host?: string) =>
    fetchJSON<CliToolInstallStatusResponse>(
      `/api/cli-tools/install/${encodeURIComponent(jobId)}`,
      undefined,
      host,
    ),
  secretEncrypt: (
    path: string,
    passphrase: string,
    confirmPassphrase: string,
  ) =>
    fetchJSON<SecretTransformResponse>("/api/secret/encrypt", {
      method: "POST",
      body: JSON.stringify({
        path,
        passphrase,
        confirm_passphrase: confirmPassphrase,
      }),
    }),
  secretDecrypt: (path: string, passphrase: string) =>
    fetchJSON<SecretTransformResponse>("/api/secret/decrypt", {
      method: "POST",
      body: JSON.stringify({ path, passphrase }),
    }),
  secretRekey: (
    path: string,
    oldPassphrase: string,
    newPassphrase: string,
    confirmNewPassphrase: string,
  ) =>
    fetchJSON<{ key_path: string }>("/api/secret/rekey", {
      method: "POST",
      body: JSON.stringify({
        path,
        old_passphrase: oldPassphrase,
        new_passphrase: newPassphrase,
        confirm_new_passphrase: confirmNewPassphrase,
      }),
    }),
  secretCancel: (jobId: string) =>
    fetchJSON<{ cancelled: boolean }>("/api/secret/cancel", {
      method: "POST",
      body: JSON.stringify({ job_id: jobId }),
    }),
  cancelSession: (sessionId: string, host?: string) =>
    fetchJSON<{ cancelled: boolean }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/cancel`,
      {
        method: "POST",
      },
      host,
    ),
  /** Re-run the last turn in place (the composer's Retry after a Stop or an
   *  LLM-loop error). Unlike sendMessage, the server does NOT append a new user
   *  row — it re-steps the existing transcript tail — so the user's message is
   *  not duplicated. `host` routes remote (SSH/WSL) sessions to their server. */
  retrySession: (sessionId: string, host?: string, projectPath?: string) =>
    fetchJSON<ChatResponse>(
      `/api/sessions/${encodeURIComponent(sessionId)}/retry`,
      {
        method: "POST",
        headers: { "X-Window-Id": getWindowId() },
      },
      host,
      projectPath,
    ),
  /** Terminate the backend for a closed session (web/desktop tab close):
   *  cancels in-flight work AND releases the resident agent. Fire-and-forget
   *  safe on idle sessions (server no-ops). */
  closeSession: (sessionId: string, host?: string) =>
    fetchJSON<{ cancelled: boolean }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/close`,
      {
        method: "POST",
      },
      host,
    ),
  /** Human Resume of a session an external agent paused. Clears the pause
   *  server-side; the resulting `peer_pause` event clears the chat banner. */
  resumePeerSession: (sessionId: string, host?: string) =>
    fetchJSON<{ resumed: boolean }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/peer-resume`,
      {
        method: "POST",
      },
      host,
    ),
  /** Re-key a chat with a fresh session id, keeping the transcript (/reset-id).
   *  The provider's X-Opencode-Session / x-session-id header derives from the
   *  session id, so this busts provider-side cache/rate-limit/sticky-routing
   *  grouping. `host` routes remote (SSH/WSL) sessions to their own server. */
  resetSessionId: (sessionId: string, host?: string) =>
    fetchJSON<{ old_id: string; new_id: string }>(
      `/api/sessions/${encodeURIComponent(sessionId)}/reset-id`,
      {
        method: "POST",
      },
      host,
    ),
  // Port forwards. With a target, these hit the project-scoped family served by
  // internal/server (`/api/portmaps?host=&project=`) so the panel follows the
  // active remote SSH project. Without one they hit the desktop
  // remote-workspace's single-tunnel family (internal/desktop/portmaps.go) —
  // reached only in desktop remote-workspace mode, where /api/* is proxied to
  // the remote and only the local desktop mux can answer.
  listPortMaps: (target?: PortMapTarget) =>
    fetchJSON<PortMapView[]>(portMapsPath(target)),
  addPortMap: (
    remotePort: number,
    localPort: number,
    target?: PortMapTarget,
    reverse = false,
  ) =>
    fetchJSON<PortMapView[]>(portMapsPath(target), {
      method: "POST",
      body: JSON.stringify({
        remote_port: remotePort,
        local_port: localPort,
        // Direction: false = `-L` (this machine reaches the remote's port),
        // true = `-R` (the remote reaches this machine's port). Sent
        // explicitly rather than omitted so the server's answer is
        // unambiguous, and so an old server that predates the field simply
        // ignores it (Go's decoder skips unknown fields).
        reverse,
      }),
    }),
  removePortMap: (remotePort: number, target?: PortMapTarget) =>
    fetchJSON<PortMapView[]>(portMapsPath(target, `/${remotePort}`), {
      method: "DELETE",
    }),
  setPortMapEnabled: (
    remotePort: number,
    enabled: boolean,
    target?: PortMapTarget,
  ) =>
    fetchJSON<PortMapView[]>(
      portMapsPath(target, `/${remotePort}/${enabled ? "enable" : "disable"}`),
      {
        method: "POST",
      },
    ),

  reclaimPortMap: (remotePort: number, pid: number, target: PortMapTarget) =>
    fetchJSON<PortMapView[]>(portMapsPath(target, `/${remotePort}/reclaim`), {
      method: "POST",
      body: JSON.stringify({ pid }),
    }),

  // htrcli reverse forward for the target's SSH host (project-scoped family
  // only: there is no desktop-family equivalent).
  getHtrForward: (target: PortMapTarget) =>
    fetchJSON<HtrForwardStatus>(portMapsPath(target, "/htr")),
  startHtrForward: (target: PortMapTarget) =>
    fetchJSON<HtrForwardStatus>(portMapsPath(target, "/htr/start"), {
      method: "POST",
    }),
  reclaimHtrForward: (pid: number, target: PortMapTarget) =>
    fetchJSON<HtrForwardStatus>(portMapsPath(target, "/htr/reclaim"), {
      method: "POST",
      body: JSON.stringify({ pid }),
    }),
  setHtrForwardAutoStart: (enabled: boolean, target: PortMapTarget) =>
    fetchJSON<HtrForwardStatus>(portMapsPath(target, "/htr/autostart"), {
      method: "POST",
      body: JSON.stringify({ enabled }),
    }),

  // ── Postgres connector ──
  // Local projects hit this server. A remote project is routed to the host's
  // server (/api/remote/<host>/...), whose saved connections, unlock grants and
  // pools they are: the host resolves its own .env, so a DATABASE_URL of
  // localhost is the host's database. Unlock is per client surface, like the vault.
  // Null lists are normalised here, once, at the fetch boundary.
  dbConnectList: (surface: string, target?: DBConnectTarget) =>
    fetchJSON<{ connections: DBConnectConnectionWire[] | null }>(
      `/api/dbconnect/connections?surface=${encodeURIComponent(surface)}${
        target?.projectPath ? `&project_path=${encodeURIComponent(target.projectPath)}` : ""
      }`,
      undefined,
      target?.host,
      target?.projectPath,
    ).then((r) => ({
      connections: (r.connections ?? []).map((c) => ({
        name: c.name,
        driver: c.driver,
        unlocked: c.unlocked,
        // `from_env` is the server's key. Reading `fromEnv` off the raw payload
        // was silently undefined, which disabled the whole no-password flow and
        // made an env connection demand a master password.
        fromEnv: c.from_env === true,
        ...(c.env_file ? { envFile: c.env_file } : {}),
        ...(c.tunnel ? { tunnel: mapTunnelInfo(c.tunnel) } : {}),
      })),
    })),
  /** `password` is required only for a literal (sealed) URL. An environment
   *  template ("${DATABASE_URL}") carries no secret and is saved without one.
   *  `project_path` is sent only for a template: the server saves a template into
   *  the project's .ocode/db.json and refuses a literal URL there. A literal URL on
   *  a remote project still routes to that host (fetchJSON below) and is saved to
   *  the host's global config. */
  /** Env files in the project that a `${VAR}` connection can read, sorted (for
   *  example [".env", ".env.local", ".env.production"]). The server needs a project
   *  path and refuses the call without one, so callers skip it when there is none. */
  dbConnectEnvFiles: (target?: DBConnectTarget) =>
    fetchJSON<{ files: string[] | null }>(
      `/api/dbconnect/env-files${
        target?.projectPath ? `?project_path=${encodeURIComponent(target.projectPath)}` : ""
      }`,
      undefined,
      target?.host,
      target?.projectPath,
    ).then((r) => r.files ?? []),
  dbConnectAdd: (name: string, url: string, password: string, target?: DBConnectTarget, tunnel?: DBConnectTunnel, envFile?: string) =>
    fetchJSON<{ name: string }>(
      "/api/dbconnect/connections",
      {
        method: "POST",
        body: JSON.stringify({
          name,
          url,
          password,
          project_path: isEnvTemplateURL(url) ? target?.projectPath : undefined,
          env_file: envFile,
          tunnel,
        }),
      },
      target?.host,
      target?.projectPath,
    ),
  /** Replaces a saved connection. Same body as dbConnectAdd, with the name in the
   *  path. The URL is never returned by the server, so the caller re-enters it.
   *  `password` seals a literal URL; `envFile` must be the saved value (the server
   *  refuses a change). The server drops the unlock grant on success. */
  dbConnectUpdate: (
    name: string,
    input: { url: string; password: string; tunnel?: DBConnectTunnel; envFile?: string },
    target?: DBConnectTarget,
  ) =>
    fetchJSON<{ name: string }>(
      `/api/dbconnect/connections/${encodeURIComponent(name)}`,
      {
        method: "PUT",
        body: JSON.stringify({
          url: input.url,
          password: input.password,
          project_path: isEnvTemplateURL(input.url) ? target?.projectPath : undefined,
          env_file: input.envFile,
          tunnel: input.tunnel,
        }),
      },
      target?.host,
      target?.projectPath,
    ),
  /** Tests the unlocked connection. A rejected test resolves with `ok: false` and
   *  the server's message; only a refused call (locked, unknown) throws. */
  dbConnectTest: (surface: string, connection: string, target?: DBConnectTarget) =>
    fetchJSON<{ ok: boolean; error?: string; elapsed_ms: number }>(
      "/api/dbconnect/test",
      {
        method: "POST",
        body: JSON.stringify({ surface, connection }),
      },
      target?.host,
      target?.projectPath,
    ).then((r): DBConnectTestResult => {
      if (r.ok) return { ok: true, elapsedMs: r.elapsed_ms };
      if (typeof r.error !== "string") {
        throw new Error("dbConnectTest: a failed test came back without an error message");
      }
      return { ok: false, error: r.error, elapsedMs: r.elapsed_ms };
    }),
  dbConnectRemove: (name: string, target?: DBConnectTarget) =>
    fetchEmpty(
      `/api/dbconnect/connections/${encodeURIComponent(name)}${
        target?.projectPath ? `?project_path=${encodeURIComponent(target.projectPath)}` : ""
      }`,
      { method: "DELETE" },
      target?.host,
      target?.projectPath,
    ),
  /** `scope` names the project whose .env / .env.local files provide the URL for
   *  an environment-backed connection: `[projectPath]` for a local project, or
   *  `[projectPath, { host, projectPath }]` for a remote one (see DBUnlockScope;
   *  a remote path without its host, or a host without its path, is a type error
   *  and a runtime throw). An empty password unlocks only those connections;
   *  sealed connections still need the master password. A template that fails is
   *  reported in `failed`; the others are still granted. */
  dbConnectUnlock: (surface: string, password: string, tunnelPassword?: string, ...scope: DBUnlockScope) => {
    const [projectPath, target] = scope;
    // Untyped callers (JS, casts) can still pass a half-specified remote scope.
    if (target && !target.host)
      throw new Error(`dbConnectUnlock: remote project path ${target.projectPath} was given without its host`);
    if (target && !projectPath)
      throw new Error(`dbConnectUnlock: remote host ${target.host} was given without its project path`);
    return fetchJSON<{ unlocked: string[] | null; failed: DBConnectUnlockFailure[] | null }>(
      "/api/dbconnect/unlock",
      {
        method: "POST",
        body: JSON.stringify({ surface, password, tunnel_password: tunnelPassword, project_path: projectPath }),
      },
      target?.host,
      target?.projectPath,
    ).then(
      (r): DBConnectUnlockResult => ({
        unlocked: r.unlocked ?? [],
        failed: r.failed ?? [],
      }),
    );
  },
  dbConnectLock: (surface: string, target?: DBConnectTarget) =>
    fetchEmpty(
      "/api/dbconnect/lock",
      {
        method: "POST",
        body: JSON.stringify({ surface }),
      },
      target?.host,
      target?.projectPath,
    ),
  dbConnectTables: (
    surface: string,
    connection: string,
    limit: number,
    offset: number,
    target?: DBConnectTarget,
  ) =>
    fetchJSON<{ tables: string[] | null; has_more: boolean }>(
      `/api/dbconnect/tables?surface=${encodeURIComponent(surface)}&connection=${encodeURIComponent(connection)}&limit=${limit}&offset=${offset}`,
      undefined,
      target?.host,
      target?.projectPath,
    ).then((r): DBConnectTablePage => ({ tables: r.tables ?? [], hasMore: r.has_more })),
  /** One page of a table. Sort and filter are validated by the server; the filter is a read-only predicate. */
  dbConnectRows: (
    surface: string,
    connection: string,
    table: string,
    opts: DBConnectBrowseOptions,
    target?: DBConnectTarget,
  ) => {
    const q = new URLSearchParams({
      surface,
      connection,
      table,
      dir: opts.dir,
      limit: String(opts.limit),
      offset: String(opts.offset),
    });
    if (opts.sort) q.set("sort", opts.sort);
    if (opts.filter.trim()) q.set("filter", opts.filter);
    return fetchJSON<{
      columns: DBConnectColumn[] | null;
      rows: unknown[][] | null;
      has_more: boolean;
      primary_key: string[] | null;
    }>(`/api/dbconnect/rows?${q.toString()}`, undefined, target?.host, target?.projectPath).then(
      (r): DBConnectBrowsePage => ({
        columns: r.columns ?? [],
        rows: r.rows ?? [],
        hasMore: r.has_more,
        primaryKey: r.primary_key ?? [],
      }),
    );
  },
  /** Insert, update or delete one row. Update and delete match exactly one row by primary key on the server. */
  dbConnectRow: (
    surface: string,
    connection: string,
    op: "insert" | "update" | "delete",
    table: string,
    key: Record<string, unknown>,
    values: Record<string, unknown>,
    target?: DBConnectTarget,
  ) =>
    fetchJSON<{ rows_affected: number }>(
      "/api/dbconnect/row",
      {
        method: "POST",
        body: JSON.stringify({ surface, connection, op, table, key, values }),
      },
      target?.host,
      target?.projectPath,
    ).then((r) => ({ rowsAffected: r.rows_affected })),
  /** `confirmed` must be true only after the user has approved a write (a 409 asked for it). */
  dbConnectQuery: (
    surface: string,
    connection: string,
    sql: string,
    confirmed: boolean,
    target?: DBConnectTarget,
  ) =>
    fetchJSON<{
      columns: string[] | null;
      rows: unknown[][] | null;
      truncated: boolean;
      rows_affected?: number;
    }>(
      "/api/dbconnect/query",
      {
        method: "POST",
        body: JSON.stringify({ surface, connection, sql, confirm: confirmed }),
      },
      target?.host,
      target?.projectPath,
    ).then(
      (r): DBConnectQueryResult => ({
        columns: r.columns ?? [],
        rows: r.rows ?? [],
        truncated: r.truncated,
        rowsAffected: r.rows_affected ?? null,
      }),
    ),

  // ── Password vault ──
  // Server-side, per-surface-unlocked credential store. Settings uses the
  // fixed surface id "settings"; the vault is process-wide state, so these are
  // deliberately NOT host-threaded (like the other Settings forms).
  vaultStatus: (surface: string) =>
    fetchJSON<VaultStatus>(
      `/api/vault/status?surface=${encodeURIComponent(surface)}`,
    ),
  vaultInit: (master: string, surface: string) =>
    fetchJSON<{ unlocked: boolean }>("/api/vault/init", {
      method: "POST",
      body: JSON.stringify({ master, surface }),
    }),
  vaultUnlock: (master: string, surface: string) =>
    fetchJSON<{ unlocked: boolean }>("/api/vault/unlock", {
      method: "POST",
      body: JSON.stringify({ master, surface }),
    }),
  vaultLock: (surface?: string) =>
    fetchEmpty("/api/vault/lock", {
      method: "POST",
      body: JSON.stringify(surface ? { surface } : {}),
    }),
  vaultList: (
    surface: string,
    opts: { sort?: string; limit?: number; offset?: number },
  ) => {
    const params = new URLSearchParams();
    params.set("surface", surface);
    // Send a value whenever the caller supplied one — the server rejects
    // malformed input rather than coercing a default, so dropping it here
    // would silently change behaviour.
    if (opts.sort !== undefined) params.set("sort", opts.sort);
    if (opts.limit !== undefined) params.set("limit", String(opts.limit));
    if (opts.offset !== undefined) params.set("offset", String(opts.offset));
    return fetchJSON<{ items: VaultItemMeta[]; total: number }>(
      `/api/vault/items?${params.toString()}`,
    );
  },
  vaultReveal: (id: string, surface: string) =>
    fetchJSON<VaultItem>(
      `/api/vault/items/${encodeURIComponent(id)}/reveal?surface=${encodeURIComponent(surface)}`,
    ),
  vaultCreate: (item: Partial<VaultItem>, surface: string) =>
    fetchJSON<VaultItem>(
      `/api/vault/items?surface=${encodeURIComponent(surface)}`,
      {
        method: "POST",
        body: JSON.stringify(item),
      },
    ),
  vaultUpdate: (id: string, item: Partial<VaultItem>, surface: string) =>
    fetchJSON<VaultItem>(
      `/api/vault/items/${encodeURIComponent(id)}?surface=${encodeURIComponent(surface)}`,
      { method: "PUT", body: JSON.stringify(item) },
    ),
  vaultDelete: (id: string, surface: string) =>
    fetchEmpty(
      `/api/vault/items/${encodeURIComponent(id)}?surface=${encodeURIComponent(surface)}`,
      { method: "DELETE" },
    ),
  vaultMatch: (url: string, surface: string) =>
    fetchJSON<{ items: VaultItemMeta[] }>("/api/vault/match", {
      method: "POST",
      body: JSON.stringify({ url, surface }),
    }),
  vaultChangeMaster: (oldMaster: string, newMaster: string) =>
    fetchEmpty("/api/vault/change-master", {
      method: "POST",
      body: JSON.stringify({ old: oldMaster, new: newMaster }),
    }),
  vaultGenerate: (opts: VaultGenOptions) =>
    fetchJSON<{ password: string }>("/api/vault/generate", {
      method: "POST",
      body: JSON.stringify(opts),
    }),
  // Upstash Box accounts (Settings → Upstash Box). The server never returns a
  // raw key; `key_masked` is the only key material the UI ever shows.
  upstashListAccounts: () =>
    fetchJSON<UpstashAccountsResponse>("/api/upstash/accounts"),
  upstashCreateAccount: (body: UpstashAccountInput) =>
    fetchJSON<UpstashAccount>("/api/upstash/accounts", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  upstashUpdateAccount: (id: string, body: Partial<UpstashAccountInput>) =>
    fetchJSON<UpstashAccount>(`/api/upstash/accounts/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  upstashDeleteAccount: (id: string) =>
    fetchEmpty(`/api/upstash/accounts/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  upstashUpdateSettings: (body: UpstashSettingsInput) =>
    fetchJSON<UpstashSettings>("/api/upstash/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  // Boxes on one Upstash account (Settings → Upstash Box). Every call names the
  // account, because the same box id can exist on two accounts.
  upstashListBoxes: (accountId: string, page: number, pageSize: number) => {
    const params = new URLSearchParams({
      account: accountId,
      page: String(page),
      page_size: String(pageSize),
    });
    return fetchJSON<UpstashBoxesResponse>(`/api/upstash/boxes?${params.toString()}`);
  },
  upstashPauseBox: (boxId: string, accountId: string) =>
    fetchEmpty(upstashBoxPath(boxId, "pause", accountId), { method: "POST" }),
  upstashResumeBox: (boxId: string, accountId: string) =>
    fetchEmpty(upstashBoxPath(boxId, "resume", accountId), { method: "POST" }),
  upstashDeleteBox: (boxId: string, accountId: string) =>
    fetchEmpty(upstashBoxPath(boxId, "", accountId), { method: "DELETE" }),
  // Login states (Settings → Upstash Box → Login states). Stored on this
  // machine; the list carries counts only. A 409 on delete names the holder.
  upstashListLoginStates: () =>
    fetchJSON<UpstashLoginStatesResponse>("/api/upstash/login-states"),
  upstashDeleteLoginState: (name: string) =>
    fetchEmpty(`/api/upstash/login-states/${encodeURIComponent(name)}`, { method: "DELETE" }),
  upstashGetLoginState: (project: string) =>
    fetchJSON<UpstashLoginStateAssignment>(
      `/api/upstash/login-state?${new URLSearchParams({ project }).toString()}`,
    ),
  /** name "" or "none" clears the project's assignment. */
  upstashSetLoginState: (project: string, name: string) =>
    fetchJSON<UpstashLoginStateAssignment>("/api/upstash/login-state", {
      method: "PUT",
      body: JSON.stringify({ project, name }),
    }),
  listArtifacts: (opts: any, host: any) => {
    const params = new URLSearchParams();
    if (opts && opts.limit) params.set("limit", String(opts.limit));
    if (opts && opts.offset) params.set("offset", String(opts.offset));
    const qs = params.toString();
    return fetchJSON<any>(`/api/artifacts${qs ? `?${qs}` : ""}`, undefined, host);
  },
  createArtifact: (body: any, host: any) =>
    fetchJSON<any>("/api/artifacts", { method: "POST", body: JSON.stringify(body || {}) }, host),
  getArtifact: (id: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}`, undefined, host),
  publishArtifact: (id: any, body: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/publish`, { method: "POST", body: JSON.stringify(body || {}) }, host),
  unpublishArtifact: (id: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/unpublish`, { method: "POST" }, host),
  deleteArtifact: (id: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}`, { method: "DELETE" }, host),
  mintArtifactToken: (id: any, body: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/tokens`, { method: "POST", body: JSON.stringify(body || {}) }, host),
  revokeArtifactToken: (id: any, tid: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/tokens/${encodeURIComponent(tid)}`, { method: "DELETE" }, host),
  addArtifactAllowlist: (id: any, email: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/allowlist`, { method: "POST", body: JSON.stringify({ email }) }, host),
  removeArtifactAllowlist: (id: any, email: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/allowlist/${encodeURIComponent(email)}`, { method: "DELETE" }, host),
  getArtifactAccessLog: (id: any, host: any) =>
    fetchJSON<any>(`/api/artifacts/${encodeURIComponent(id)}/access-log`, undefined, host),
  // ── Cloud storage connectors (Phase 1) ──
  listCloudConnectors: (host?: string) =>
    fetchJSON<any>("/api/cloud/connectors", undefined, host),
  registerCloudConnector: (payload: any, host?: string) =>
    fetchJSON<any>("/api/cloud/connectors", { method: "POST", body: JSON.stringify(payload) }, host),
  removeCloudConnector: (id: string, host?: string) =>
    fetchJSON<any>(`/api/cloud/connectors?id=${encodeURIComponent(id)}`, { method: "DELETE" }, host),
  // File routes take `project` ONLY for kakiit hub connections (see cloudRoute).
  browseCloudConnector: (id: string, path: string, host?: string, project?: string) =>
    fetchJSON<any>(cloudRoute("/api/cloud/browse", { id, path }, project), undefined, host),
  // Raw bytes, never JSON-parsed: a file's content is not JSON in general.
  downloadCloudConnector: (id: string, path: string, host?: string, project?: string): Promise<Response> =>
    cloudRawFetch(cloudRoute("/api/cloud/read", { id, path }, project), {}, host),
  cloudConnectorMetadata: (id: string, path: string, host?: string) =>
    fetchJSON<any>(`/api/cloud/metadata?id=${encodeURIComponent(id)}&path=${encodeURIComponent(path)}`, undefined, host),
  writeCloudConnector: (id: string, path: string, content: string, host?: string, project?: string) =>
    fetchJSON<any>(cloudRoute("/api/cloud/write", {}, project), { method: "POST", body: JSON.stringify({ connector_id: id, path, content }) }, host),
  // Multipart through cloudRawFetch: no JSON Content-Type, so the browser sets
  // the multipart boundary.
  uploadCloudConnector: async (id: string, path: string, file: File, host?: string, project?: string): Promise<void> => {
    const form = new FormData();
    form.append("connector_id", id);
    form.append("path", path);
    form.append("file", file);
    await cloudRawFetch(cloudRoute("/api/cloud/upload", {}, project), { method: "POST", body: form }, host);
  },
  deleteCloudConnector: (id: string, path: string, host?: string, project?: string) =>
    fetchJSON<any>(cloudRoute("/api/cloud/delete", { connector_id: id, path }, project), { method: "DELETE" }, host),
  startCloudOAuth: (payload: any, host?: string) =>
    fetchJSON<any>("/api/cloud/oauth/start", { method: "POST", body: JSON.stringify(payload) }, host),
  // ── Central cloud connectors via kakiit ──
  // `project` is validated server-side against allowedProjectRoots(); `host`
  // routes remote projects to the server that owns them. Both are threaded
  // into every call — dropping either routes token work to the wrong machine.
  // A machine not logged in to kakiit answers 409 (it contacts no server). That is
  // an empty list, not a failure: the tree shows no hub rows and Settings shows
  // "Not logged in". Other conflicts still reject.
  listHubCloudConnections: (project: string, host?: string) =>
    fetchJSON<any>(`/api/cloud/connections?${hubQuery(project, host)}`, undefined, host).catch((err: unknown) => {
      if (err instanceof ApiError && err.status === 409 && /not logged in to kakiit/.test(err.message)) {
        return [];
      }
      throw err;
    }),
  registerHubCloudCallback: (
    project: string,
    installID: string,
    callbackURL: string,
    host?: string,
  ) =>
    fetchJSON<any>(
      `/api/cloud/oauth/kakiit/callback/register?${hubQuery(project, host)}`,
      { method: "PUT", body: JSON.stringify({ install_id: installID, callback_url: callbackURL }) },
      host,
    ),
  startHubCloudOAuth: (
    project: string,
    payload: {
      provider: string;
      connector_id: string;
      install_id: string;
      client_state: string;
      code_challenge: string;
    },
    host?: string,
  ) =>
    fetchJSON<any>(
      `/api/cloud/oauth/kakiit/start?${hubQuery(project, host)}`,
      { method: "POST", body: JSON.stringify(payload) },
      host,
    ),
  redeemHubCloudCode: (
    project: string,
    payload: { code: string; code_verifier: string; client_state: string },
    host?: string,
  ) =>
    fetchJSON<any>(
      `/api/cloud/oauth/kakiit/return?${hubQuery(project, host)}`,
      { method: "POST", body: JSON.stringify(payload) },
      host,
    ),
  refreshHubCloudToken: (project: string, connectionID: string, host?: string) =>
    fetchJSON<any>(
      `/api/cloud/token/refresh?${hubQuery(project, host)}`,
      { method: "POST", body: JSON.stringify({ connection_id: connectionID }) },
      host,
    ),
  disconnectHubCloud: (project: string, connectionID: string, host?: string) =>
    fetchJSON<any>(
      `/api/cloud/oauth/kakiit/disconnect?${hubQuery(project, host)}&connection_id=${encodeURIComponent(connectionID)}`,
      { method: "DELETE" },
      host,
    ),
};

/** Port-forwards route for a target: the project-scoped family when a remote
 *  project is given, else the desktop single-workspace family.
 *
 *  `suffix` is the path segment that follows the route (`/{port}`,
 *  `/{port}/enable`). It MUST be inserted before the target query string —
 *  appending it to the returned URL instead lands the port inside the query
 *  (`/api/portmaps?host=…&project=~/www/app/3510/disable`), which the server
 *  reads as project path `~/www/app/3510/disable` and rejects with
 *  "host/project_path is not a remote project registered with this server"
 *  (and the POST lands on the add route, not the enable route). The desktop
 *  family has no query, so its suffix appends directly. */
function portMapsPath(target?: PortMapTarget, suffix = ""): string {
  if (!target) return `/api/desktop/portmaps${suffix}`;
  const params = new URLSearchParams();
  params.set("host", target.host);
  params.set("project", target.path);
  return `/api/portmaps${suffix}?${params.toString()}`;
}

/** True when the Port forwards panel should be offered for target (or, with no
 *  target, for the desktop remote-workspace's single tunnel).
 *
 *  Unavailable means the route does not exist here — a plain server without the
 *  project-scoped family, or a local/desktop session with no remote workspace.
 *  Treat a non-array response as "unavailable" too: a 200 whose body is not a
 *  portmaps JSON array means the route is actually missing (SPA fallback or
 *  proxy) and every panel action would fail anyway. 400 is unavailable as well —
 *  the server answered but does not accept this project (unregistered host, or
 *  a WSL target, which never needs forwards).
 *
 *  Every other failure is unavailable too. The button gates on "did the server
 *  hand me a list?", so a 5xx or a transport error is not evidence the feature
 *  exists — it only proves the probe could not confirm it, and offering the
 *  button on a guess makes every action behind it fail. The old code returned
 *  true for those, which is how a 500 rendered a button whose every click
 *  errored. */
export async function isPortMapsAvailable(
  target?: PortMapTarget,
): Promise<boolean> {
  try {
    const maps = await api.listPortMaps(target);
    return Array.isArray(maps);
  } catch {
    // intentionally not logged: this is a capability probe whose whole result is
    // the boolean below, and it runs on every project switch — logging each
    // failure would bury real errors. A failure the user acts on is surfaced by
    // the panel's own list call, which reports the same error readably.
    return false;
  }
}

export interface SecretScanResponse {
  path: string;
  is_dir: boolean;
  file_count?: number;
}

/** GET /api/cli-tools — the `/tools` command's status payload. */
export interface CliToolsResponse {
  platform: string;
  package_manager: string;
  /** Present only when no supported package manager is on PATH. */
  manager_hint?: string;
  tools: CliToolStatus[];
}

export interface CliToolStatus {
  name: string;
  aliases?: string[];
  description: string;
  project?: string;
  found: boolean;
  /** Resolved binary name (an alias of `name`); absent when not found. */
  command?: string;
}

/** POST /api/cli-tools/install — the started background install job. */
export interface CliToolInstallStartResponse {
  job_id: string;
  tool: string;
  status: "running";
}

/** GET /api/cli-tools/install/{id} — one poll of an install job. */
export interface CliToolInstallStatusResponse {
  job_id: string;
  tool: string;
  status: "running" | "done" | "error";
  manager?: string;
  /** Captured package-manager output (tail). */
  output?: string;
  error?: string;
  no_manager?: boolean;
  /** Remediation shown when `no_manager` is true. */
  hint?: string;
}

export interface SecretTransformResponse {
  status: "done" | "started";
  job_id?: string;
  total?: number;
}

export interface SecretProgressEvent {
  job_id: string;
  done: number;
  total: number;
  current?: string;
}

export type SSEEventHandler = (
  event: string,
  data: unknown,
  sessionId?: string,
) => void;

// The legacy per-session SSE connectors (connectSessionMirror,
// connectAgentRunsSSE) were deleted in Part 04: every event type they carried
// now flows over the single /api/events stream consumed by `lib/eventBus`.

// ---- Embedded browser (see internal/browse) --------------------------------

/** One browse origin: this machine's own (host "") or a remote project host's
 *  (`ocode serve --remote` on that host). */
interface BrowseOriginState {
  base: string;
  htrNotice: string;
  remoteMode: boolean;
  /** True when this SPA is not on the server's machine: pages are rendered by
   *  the server's Chrome and streamed over the main origin, never loaded
   *  through the separate browse listener. */
  streamViaMain: boolean;
}

/** Last-read browse origin by host ("" = this machine). A remote host's origin
 *  runs on that host, so each host keeps its own base and its grants live there. */
const _browseOrigins = new Map<string, BrowseOriginState>();
/** In-flight origin reads by host, so panels mounting together share one request. */
const _browseOriginReads = new Map<string, Promise<string>>();

/** Hosts whose tab-origin call answered 409 "tab origin unavailable" (a client
 *  on another device, a stream-via-main client, or a remote-mode server). Like
 *  streamViaMain, this is remembered for the session: such a host is loaded in
 *  prefix mode from then on, without asking again. */
const _tabOriginUnavailable = new Set<string>();

/** Test-only: clear the browse origin state. */
export function __resetBrowseBaseCache(): void {
  _browseOrigins.clear();
  _browseOriginReads.clear();
  _tabOriginUnavailable.clear();
}

/** Browse config for a host. Local is `/api/browse/config`; a remote host asks
 *  this machine, which answers with the host's browse origin over the tunnel. */
function browseConfigPath(host: string): string {
  return host ? `/api/browse/config?host=${encodeURIComponent(host)}` : "/api/browse/config";
}

/** Browse API call for a host. A remote host's grant, revoke and bypass run on
 *  that host through its proxy, so the grant records the browser's own Origin
 *  (the capture script's postMessage target) and the host's local-mode gate
 *  sees a grant it minted. */
function browseApiPath(host: string, action: string): string {
  return host ? `${remoteApiBase(host)}/api/browse/${action}` : `/api/browse/${action}`;
}

/** Resolves the browse-origin base URL for a host. The browse origin is a
 *  SEPARATE loopback listener so proxied pages are cross-origin to this SPA.
 *
 *  This machine's listener lives as long as this server process, so the local
 *  origin is read once. A remote host's listener binds an ephemeral port that
 *  changes whenever `ocode serve --remote` restarts there, so a remote origin
 *  is re-read on every call; the server-side workspace registry is the cache
 *  and answers without a new SSH connect. Concurrent callers for one host
 *  share a single request. A failed remote lookup rejects; it never falls
 *  back to local. */
export function getBrowseBase(host: string): Promise<string> {
  if (!host) {
    const cached = _browseOrigins.get("");
    if (cached) return Promise.resolve(cached.base);
  }
  const inFlight = _browseOriginReads.get(host);
  if (inFlight) return inFlight;
  const read = readBrowseOrigin(host).finally(() => _browseOriginReads.delete(host));
  _browseOriginReads.set(host, read);
  return read;
}

async function readBrowseOrigin(host: string): Promise<string> {
  const res = await authedFetch(browseConfigPath(host), { method: "GET" });
  if (!res.ok) throw new Error(`browse config: ${res.status}`);
  const body = (await res.json()) as {
    base_url: string;
    htr_notice?: string;
    remote_mode?: boolean;
    stream_via_main?: boolean;
  };
  _browseOrigins.set(host, {
    base: body.base_url,
    htrNotice: body.htr_notice ?? "",
    remoteMode: body.remote_mode ?? false,
    streamViaMain: body.stream_via_main ?? false,
  });
  return body.base_url;
}

export function getBrowseHTRNotice(host: string): string {
  return _browseOrigins.get(host)?.htrNotice ?? "";
}

/** True when the page must be rendered by the server's Chrome and streamed over
 *  the main origin (the SPA is on another device). */
export function getBrowseStreamViaMain(host: string): boolean {
  return _browseOrigins.get(host)?.streamViaMain ?? false;
}

/** URL and subprotocols for the Chrome-mode screencast socket on the MAIN
 *  origin (`/api/browse/cdp/{key}`). Auth mirrors the terminal socket: query
 *  token normally, `ocode.bearer.<token>` subprotocol in remote mode. `host` is
 *  the tab's project host ("" = this machine), sent so the server can route a
 *  remote project's stream. */
export function browseCdpWsConnection(stateKey: string, grant: string, host: string): { url: string; protocols: string[] | undefined } {
  const params = new URLSearchParams({ __grant: grant });
  if (host) params.set("host", host);
  let protocols: string[] | undefined;
  const token = authToken();
  if (token) {
    if (isRemoteSession()) protocols = [`ocode.bearer.${token}`];
    else {
      // Browser WebSockets cannot set headers, so the token rides the query string.
      params.set("token", token);
    }
  }
  return { url: apiWsPath(`/api/browse/cdp/${encodeURIComponent(stateKey)}?${params.toString()}`), protocols };
}

/** True when the browse origin backs a remote-workspace server (`ocode serve
 *  --remote`): every host, not just private ones, routes through the
 *  reverse-proxy pipeline, so the panel should never select chrome/CDP mode. */
export function getBrowseRemoteMode(host: string): boolean {
  return _browseOrigins.get(host)?.remoteMode ?? false;
}

/** Mints a one-time grant for a stateKey on the origin's host; the first iframe
 *  navigation carries it and the browse origin exchanges it for an HttpOnly
 *  cookie. */
export async function mintBrowseGrant(stateKey: string, host: string, projectPath?: string): Promise<string> {
  const res = await authedFetch(browseApiPath(host, "grant"), {
    method: "POST",
    body: JSON.stringify({ state_key: stateKey, ...(projectPath ? { project_path: projectPath } : {}) }),
  });
  if (!res.ok) throw new Error(`browse grant: ${res.status}`);
  const body = (await res.json()) as { grant: string };
  return body.grant;
}

/** Answer of the tab-origin call. `tab` is the tab's root-mounted origin and the
 *  URL to load in the iframe (grant included). `unavailable` means this client
 *  cannot use a root-mounted origin for the host: load in prefix mode. `connecting`
 *  means the remote host is still connecting; retry after `retryAfterMs`. */
export type BrowseTabOrigin =
  | { kind: "tab"; origin: string; url: string }
  | { kind: "unavailable" }
  | { kind: "connecting"; retryAfterMs: number };

/** The server's error text from a failed browse call: its JSON `error` field,
 *  or the raw body (a proxy's plain-text page) when it is not JSON. */
function browseErrorMessage(status: number, raw: string): string {
  try {
    const body = JSON.parse(raw) as { error?: unknown };
    if (typeof body.error === "string") return body.error;
  } catch {
    // intentionally not logged: a non-JSON error body is shown as it is
  }
  return raw.trim() || `HTTP ${status}`;
}

/** Opens the root-mounted origin for one tab's upstream URL. `host` is the tab's
 *  project host ("" = this machine); it travels in the body, because this call is
 *  always answered by the local server. A 409 "tab origin unavailable" is the
 *  capability answer: it is remembered for the host and returned as `unavailable`.
 *  Every other failure throws with the server's message; a 503 with Retry-After is
 *  `connecting`. Nothing is cached beyond the unavailable memory. */
export async function openBrowseTabOrigin(
  stateKey: string,
  url: string,
  host: string,
  projectPath?: string,
): Promise<BrowseTabOrigin> {
  if (_tabOriginUnavailable.has(host)) return { kind: "unavailable" };
  const res = await authedFetch("/api/browse/tab-origin", {
    method: "POST",
    body: JSON.stringify({ state_key: stateKey, url, host, ...(projectPath ? { project_path: projectPath } : {}) }),
  });
  if (res.ok) {
    const body = (await res.json()) as { origin: string; url: string };
    return { kind: "tab", origin: body.origin, url: body.url };
  }
  const raw = await res.text();
  const message = browseErrorMessage(res.status, raw);
  if (res.status === 409 && message.startsWith("tab origin unavailable")) {
    _tabOriginUnavailable.add(host);
    return { kind: "unavailable" };
  }
  const retryAfter = res.headers.get("Retry-After");
  if (res.status === 503 && retryAfter !== null) {
    const seconds = Number(retryAfter);
    if (Number.isFinite(seconds) && seconds >= 0) {
      return { kind: "connecting", retryAfterMs: seconds * 1000 };
    }
  }
  throw new ApiError(`tab origin: ${message}`, res.status, raw);
}

/** Best-effort revoke of a browse session (called on panel close). */
/** Answers a Chrome-mode file chooser: uploads the picked files so headless
 *  Chrome can attach them to the page's <input type=file>. 409 means the
 *  page no longer has a chooser waiting. */
export async function uploadBrowseFiles(
  stateKey: string,
  files: File[],
  host: string,
): Promise<void> {
  const form = new FormData();
  form.append("state_key", stateKey);
  for (const f of files) form.append("files", f, f.name);
  // No Content-Type: the browser sets the multipart boundary itself.
  const res = await fetch(apiPath(browseApiPath(host, "upload")), {
    method: "POST",
    headers: authHeaders(),
    body: form,
  });
  if (!res.ok && res.status !== 204) {
    throw new Error(`browse upload: ${res.status}`);
  }
}

/** Revokes a stateKey's browse session on the host that minted it: the tab's
 *  project host ("" = this machine). The caller supplies it because the grant
 *  may have been minted before an SPA reload, so no in-memory record of the
 *  minting host can be relied on. */
export async function revokeBrowseSession(stateKey: string, host: string): Promise<void> {
  const res = await authedFetch(browseApiPath(host, "revoke"), {
    method: "POST",
    body: JSON.stringify({ state_key: stateKey }),
  });
  if (!res.ok && res.status !== 204) {
    throw new Error(`browse revoke: ${res.status}`);
  }
}

/** Explicit TLS bypass for a self-signed local host after the user clicks “Continue anyway”. */
export async function bypassBrowseTLS(
  stateKey: string,
  tlsHost: string,
  originHost: string,
): Promise<void> {
  const res = await authedFetch(browseApiPath(originHost, "bypass"), {
    method: "POST",
    body: JSON.stringify({ state_key: stateKey, host: tlsHost }),
  });
  if (!res.ok && res.status !== 204) {
    throw new Error(`browse bypass: ${res.status}`);
  }
}

/** Builds the iframe src pointing at the browse origin's stateless route:
 *  {base}/b/{stateKey}/{scheme}/{host}/{path}?{query}[&__grant=...].
 *  Only http/https targets are supported. */
export function browseSrc(
  base: string,
  grant: string | null,
  stateKey: string,
  url: string,
): string {
  const u = new URL(normalizeBrowseURL(url));
  const scheme = u.protocol.replace(":", "");
  const host = u.host; // host:port
  const path = u.pathname === "/" ? "/" : u.pathname;
  let out = `${base}/b/${stateKey}/${scheme}/${host}${path}`;
  const params = u.search ? u.search.slice(1) : "";
  const parts: string[] = [];
  if (params) parts.push(params);
  if (grant) parts.push(`__grant=${encodeURIComponent(grant)}`);
  if (parts.length) out += `?${parts.join("&")}`;
  return out;
}
