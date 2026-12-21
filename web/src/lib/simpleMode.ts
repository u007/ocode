// Persisted "simple mode" for the web/desktop UI: a Claude-desktop-style layout
// with most chrome hidden. The user picks what stays visible, and can save the
// current choice as a named profile to switch back to later.
//
// Client-side and global (not per project): it only changes how the shell is
// laid out. Same shape as inlineParallelToolCalls.ts: module store + localStorage
// + useSyncExternalStore. Storage failures (private mode, quota) never break
// rendering: the in-memory value keeps applying for the session.

import { useSyncExternalStore } from "react";

export const SIMPLE_MODE_STORAGE_KEY = "ocode:simpleMode:v1";
const CHANGE_EVENT = "ocode:simpleModeChange";

/** Every piece of chrome that simple mode can keep or hide. */
export interface SimpleModeShow {
  /** Left project/session sidebar. */
  sidebar: boolean;
  /** Right "Cowork" panel and its status-bar toggle. */
  coworkPanel: boolean;
  /** Pills for open sessions and terminals above the chat. */
  sessionTabs: boolean;
  /** Chat / Status / Changes sub-tabs inside a session. */
  subTabs: boolean;
  /** Bottom status bar. */
  statusBar: boolean;
  /** Pulse badge, Models button and profile switcher in the header. */
  headerButtons: boolean;
  /** Top navigation tabs. Sessions and Settings always stay. */
  files: boolean;
  git: boolean;
  cron: boolean;
  assets: boolean;
  db: boolean;
  artifacts: boolean;
  /** Keep the advanced Settings sections in the Settings menu. */
  advancedSettings: boolean;
}

export type SimpleModeShowKey = keyof SimpleModeShow;

export interface SimpleModeLayout {
  /** Constrain the chat transcript and composer to one centered column. */
  centerChat: boolean;
  show: SimpleModeShow;
}

export interface SimpleModeConfig extends SimpleModeLayout {
  enabled: boolean;
  /** Saved layouts by name. */
  profiles: Record<string, SimpleModeLayout>;
  /** The profile last saved or applied, so the UI can show which one is in use. */
  activeProfile: string | null;
}

export const DEFAULT_SIMPLE_SHOW: SimpleModeShow = {
  sidebar: true,
  coworkPanel: false,
  sessionTabs: false,
  subTabs: false,
  statusBar: false,
  headerButtons: false,
  files: false,
  git: false,
  cron: false,
  assets: false,
  db: false,
  artifacts: false,
  advancedSettings: false,
};

export const DEFAULT_SIMPLE_MODE: SimpleModeConfig = {
  enabled: false,
  centerChat: true,
  show: DEFAULT_SIMPLE_SHOW,
  profiles: {},
  activeProfile: null,
};

const SHOW_KEYS = Object.keys(DEFAULT_SIMPLE_SHOW) as SimpleModeShowKey[];
const MAX_PROFILES = 50;
const MAX_NAME_LENGTH = 60;

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function sanitizeShow(raw: unknown): SimpleModeShow {
  const out = { ...DEFAULT_SIMPLE_SHOW };
  if (!isRecord(raw)) return out;
  for (const key of SHOW_KEYS) {
    if (typeof raw[key] === "boolean") out[key] = raw[key] as boolean;
  }
  return out;
}

function sanitizeLayout(raw: unknown): SimpleModeLayout {
  const r = isRecord(raw) ? raw : {};
  return {
    centerChat: typeof r.centerChat === "boolean" ? r.centerChat : DEFAULT_SIMPLE_MODE.centerChat,
    show: sanitizeShow(r.show),
  };
}

/** Parses whatever storage holds. Unknown or corrupt data falls back to defaults. */
export function parseSimpleModeConfig(raw: string | null): SimpleModeConfig {
  if (!raw) return DEFAULT_SIMPLE_MODE;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return DEFAULT_SIMPLE_MODE;
  }
  if (!isRecord(parsed)) return DEFAULT_SIMPLE_MODE;
  const profiles: Record<string, SimpleModeLayout> = {};
  if (isRecord(parsed.profiles)) {
    for (const [name, layout] of Object.entries(parsed.profiles).slice(0, MAX_PROFILES)) {
      if (name.trim() && name.length <= MAX_NAME_LENGTH) profiles[name] = sanitizeLayout(layout);
    }
  }
  const active =
    typeof parsed.activeProfile === "string" && parsed.activeProfile in profiles
      ? parsed.activeProfile
      : null;
  return {
    enabled: parsed.enabled === true,
    ...sanitizeLayout(parsed),
    profiles,
    activeProfile: active,
  };
}

let current: SimpleModeConfig = DEFAULT_SIMPLE_MODE;
let loaded = false;

function readStored(): SimpleModeConfig {
  try {
    return parseSimpleModeConfig(window.localStorage.getItem(SIMPLE_MODE_STORAGE_KEY));
  } catch {
    // Blocked storage: keep whatever this session already holds.
    return current;
  }
}

export function getSimpleModeConfig(): SimpleModeConfig {
  if (!loaded) {
    current = readStored();
    loaded = true;
  }
  return current;
}

function commit(next: SimpleModeConfig) {
  current = next;
  loaded = true;
  try {
    window.localStorage.setItem(SIMPLE_MODE_STORAGE_KEY, JSON.stringify(next));
  } catch {
    // The choice still applies for this session.
  }
  window.dispatchEvent(new Event(CHANGE_EVENT));
}

function subscribe(onChange: () => void): () => void {
  const onStorage = (e: StorageEvent) => {
    // Another tab wrote the key (or cleared storage): adopt it.
    if (e.key !== null && e.key !== SIMPLE_MODE_STORAGE_KEY) return;
    current = readStored();
    loaded = true;
    onChange();
  };
  window.addEventListener(CHANGE_EVENT, onChange);
  window.addEventListener("storage", onStorage);
  return () => {
    window.removeEventListener(CHANGE_EVENT, onChange);
    window.removeEventListener("storage", onStorage);
  };
}

export function useSimpleMode(): SimpleModeConfig {
  return useSyncExternalStore(subscribe, getSimpleModeConfig, () => DEFAULT_SIMPLE_MODE);
}

/** Whether one piece of chrome is visible. Everything is visible with simple mode off. */
export function isSimpleShown(config: SimpleModeConfig, key: SimpleModeShowKey): boolean {
  return !config.enabled || config.show[key];
}

export function setSimpleModeEnabled(enabled: boolean) {
  commit({ ...getSimpleModeConfig(), enabled });
}

export function setSimpleModeShow(key: SimpleModeShowKey, value: boolean) {
  const cfg = getSimpleModeConfig();
  // Editing a layout leaves the saved profile as it was; it no longer matches.
  commit({ ...cfg, show: { ...cfg.show, [key]: value }, activeProfile: null });
}

export function setSimpleModeCenterChat(centerChat: boolean) {
  commit({ ...getSimpleModeConfig(), centerChat, activeProfile: null });
}

function normalizeName(name: string): string {
  return name.trim().slice(0, MAX_NAME_LENGTH);
}

/** Saves the current layout under `name` (overwriting a profile of that name). Returns false if the name is empty or the profile limit is reached. */
export function saveSimpleModeProfile(name: string): boolean {
  const cfg = getSimpleModeConfig();
  const key = normalizeName(name);
  if (!key) return false;
  if (!(key in cfg.profiles) && Object.keys(cfg.profiles).length >= MAX_PROFILES) return false;
  commit({
    ...cfg,
    profiles: { ...cfg.profiles, [key]: { centerChat: cfg.centerChat, show: { ...cfg.show } } },
    activeProfile: key,
  });
  return true;
}

/** Applies a saved profile as the current layout. Does not change `enabled`. */
export function applySimpleModeProfile(name: string): boolean {
  const cfg = getSimpleModeConfig();
  const layout = cfg.profiles[name];
  if (!layout) return false;
  commit({ ...cfg, centerChat: layout.centerChat, show: { ...layout.show }, activeProfile: name });
  return true;
}

export function deleteSimpleModeProfile(name: string) {
  const cfg = getSimpleModeConfig();
  if (!(name in cfg.profiles)) return;
  const { [name]: _removed, ...rest } = cfg.profiles;
  commit({ ...cfg, profiles: rest, activeProfile: cfg.activeProfile === name ? null : cfg.activeProfile });
}

export function resetSimpleModeLayout() {
  const cfg = getSimpleModeConfig();
  commit({ ...cfg, centerChat: DEFAULT_SIMPLE_MODE.centerChat, show: { ...DEFAULT_SIMPLE_SHOW }, activeProfile: null });
}
