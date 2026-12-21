import { beforeEach, describe, expect, it } from "vitest";
import {
  DEFAULT_SIMPLE_MODE,
  SIMPLE_MODE_STORAGE_KEY,
  applySimpleModeProfile,
  deleteSimpleModeProfile,
  getSimpleModeConfig,
  isSimpleShown,
  parseSimpleModeConfig,
  resetSimpleModeLayout,
  saveSimpleModeProfile,
  setSimpleModeCenterChat,
  setSimpleModeEnabled,
  setSimpleModeShow,
} from "./simpleMode";

describe("parseSimpleModeConfig", () => {
  it("falls back to defaults for missing or corrupt storage", () => {
    expect(parseSimpleModeConfig(null)).toEqual(DEFAULT_SIMPLE_MODE);
    expect(parseSimpleModeConfig("{not json")).toEqual(DEFAULT_SIMPLE_MODE);
    expect(parseSimpleModeConfig("[]")).toEqual(DEFAULT_SIMPLE_MODE);
  });

  it("keeps valid booleans, ignores wrong types, and drops a dangling active profile", () => {
    const cfg = parseSimpleModeConfig(
      JSON.stringify({
        enabled: true,
        show: { statusBar: true, git: "yes" },
        activeProfile: "gone",
        profiles: { Work: { centerChat: false, show: { git: true } } },
      }),
    );
    expect(cfg.enabled).toBe(true);
    expect(cfg.show.statusBar).toBe(true);
    expect(cfg.show.git).toBe(false);
    expect(cfg.activeProfile).toBeNull();
    expect(cfg.profiles.Work.centerChat).toBe(false);
    expect(cfg.profiles.Work.show.git).toBe(true);
  });
});

describe("simple mode store", () => {
  beforeEach(() => {
    window.localStorage.clear();
    // Reset the module store to defaults.
    setSimpleModeEnabled(false);
    resetSimpleModeLayout();
    for (const name of Object.keys(getSimpleModeConfig().profiles)) deleteSimpleModeProfile(name);
    window.localStorage.clear();
  });

  it("shows everything while disabled, and only chosen chrome while enabled", () => {
    expect(isSimpleShown(getSimpleModeConfig(), "statusBar")).toBe(true);
    setSimpleModeEnabled(true);
    expect(isSimpleShown(getSimpleModeConfig(), "statusBar")).toBe(false);
    setSimpleModeShow("statusBar", true);
    expect(isSimpleShown(getSimpleModeConfig(), "statusBar")).toBe(true);
  });

  it("persists the choice to localStorage", () => {
    setSimpleModeEnabled(true);
    setSimpleModeShow("git", true);
    const stored = parseSimpleModeConfig(window.localStorage.getItem(SIMPLE_MODE_STORAGE_KEY));
    expect(stored.enabled).toBe(true);
    expect(stored.show.git).toBe(true);
  });

  it("saves, applies and deletes a named profile", () => {
    setSimpleModeShow("files", true);
    setSimpleModeCenterChat(false);
    expect(saveSimpleModeProfile("  Coding  ")).toBe(true);
    expect(getSimpleModeConfig().activeProfile).toBe("Coding");

    resetSimpleModeLayout();
    expect(getSimpleModeConfig().show.files).toBe(false);
    expect(getSimpleModeConfig().centerChat).toBe(true);

    expect(applySimpleModeProfile("Coding")).toBe(true);
    expect(getSimpleModeConfig().show.files).toBe(true);
    expect(getSimpleModeConfig().centerChat).toBe(false);
    expect(getSimpleModeConfig().activeProfile).toBe("Coding");

    deleteSimpleModeProfile("Coding");
    expect(getSimpleModeConfig().profiles.Coding).toBeUndefined();
    expect(getSimpleModeConfig().activeProfile).toBeNull();
  });

  it("rejects an empty profile name and an unknown profile", () => {
    expect(saveSimpleModeProfile("   ")).toBe(false);
    expect(applySimpleModeProfile("nope")).toBe(false);
  });

  it("clears the active profile when the layout is edited", () => {
    saveSimpleModeProfile("A");
    setSimpleModeShow("cron", true);
    expect(getSimpleModeConfig().activeProfile).toBeNull();
  });
});
