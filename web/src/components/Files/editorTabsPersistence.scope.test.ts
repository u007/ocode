import { describe, expect, it } from "vitest";
import {
  bucketContextPaths,
  contextToggleHidden,
  editorTabProjectKey,
  resolveVisibleEditorTabId,
  tabIncludedInContext,
  visibleEditorTabs,
  visibleEditorTabsWithGrants,
} from "./editorTabsPersistence";
import { projectSessionKey } from "../../stores/projectStore";

type Tab = { id: string; path: string; projectRoot?: string; projectHost?: string };

const remote: Tab = { id: "editor-me@ssh::/proj::a.ts", path: "a.ts", projectRoot: "/proj", projectHost: "me@ssh" };
const local: Tab = { id: "editor-/proj::a.ts", path: "a.ts", projectRoot: "/proj" };
const otherLocal: Tab = { id: "editor-/other::b.ts", path: "b.ts", projectRoot: "/other" };

describe("editorTabProjectKey", () => {
  it("matches the session-cache key convention (host-qualified)", () => {
    for (const [path, host] of [
      ["/proj", undefined],
      ["/proj", ""],
      ["/proj", "me@ssh"],
      ["", "me@ssh"],
      ["/proj", "host:2222"],
    ] as const) {
      expect(editorTabProjectKey({ projectRoot: path, projectHost: host })).toBe(
        projectSessionKey(path, host),
      );
    }
  });
});

describe("visibleEditorTabs", () => {
  const tabs = [remote, local, otherLocal];

  it("returns only the active project's tabs (host-qualified)", () => {
    expect(visibleEditorTabs(tabs, { path: "/proj", host: "me@ssh" })).toEqual([remote]);
    expect(visibleEditorTabs(tabs, { path: "/proj" })).toEqual([local]);
    expect(visibleEditorTabs(tabs, { path: "/other" })).toEqual([otherLocal]);
  });

  it("does not confuse a remote and a local project that share the same path", () => {
    const visible: Tab[] = visibleEditorTabs(tabs, { path: "/proj" });
    expect(visible).not.toContain(remote);
  });

  it("returns every tab when no project is active yet (boot/deep-link)", () => {
    expect(visibleEditorTabs(tabs, null)).toEqual(tabs);
    expect(visibleEditorTabs(tabs, undefined)).toEqual(tabs);
    expect(visibleEditorTabs(tabs, { path: "" })).toEqual(tabs);
  });
});

describe("tabIncludedInContext", () => {
  it("counts only an explicit true, so a legacy tab stays excluded", () => {
    expect(tabIncludedInContext({})).toBe(false);
    expect(tabIncludedInContext({ includeInContext: false })).toBe(false);
    expect(tabIncludedInContext({ includeInContext: true })).toBe(true);
  });
});

describe("resolveVisibleEditorTabId", () => {
  it("keeps the requested id when it is visible", () => {
    expect(resolveVisibleEditorTabId([remote, local], local.id)).toBe(local.id);
  });

  it("falls back to the most recent visible tab when the active id is hidden", () => {
    // Active tab belongs to the remote project; the visible set is local only.
    expect(resolveVisibleEditorTabId([otherLocal, local], remote.id)).toBe(local.id);
  });

  it("returns null when nothing is visible", () => {
    expect(resolveVisibleEditorTabId([], remote.id)).toBeNull();
  });
});

describe("visibleEditorTabsWithGrants", () => {
  // A granted file's tab is rooted at the granted folder, not the project.
  const granted: Tab = { id: "editor-/grant::shot.png", path: "shot.png", projectRoot: "/grant" };

  it("keeps a granted folder's tab visible under the active project", () => {
    const grants = new Set(["/grant"]);
    expect(visibleEditorTabsWithGrants([local, granted, otherLocal], { path: "/proj" }, grants)).toEqual([local, granted]);
  });

  it("hides a granted tab when its folder is not granted", () => {
    expect(visibleEditorTabsWithGrants([local, granted], { path: "/proj" }, new Set())).toEqual([local]);
  });

  it("shows another project's tab that shares a granted root (grants are server-global)", () => {
    // Same host as the active project, different project root: the project key
    // differs, but the tab's projectRoot is granted, so it stays visible.
    const sameHostGranted: Tab = { ...granted, id: "editor-me@ssh::/grant::shot.png", projectHost: "me@ssh" };
    const grants = new Set(["/grant"]);
    expect(
      visibleEditorTabsWithGrants([remote, sameHostGranted, otherLocal], { path: "/proj", host: "me@ssh" }, grants),
    ).toEqual([remote, sameHostGranted]);
  });

  it("shows another host's tab that shares a granted root (grants are server-global)", () => {
    // Different host from the active project: grants carry no host, so the
    // granted root alone is enough to keep the tab visible.
    const otherHostGranted: Tab = { ...granted, id: "editor-other@ssh::/grant::shot.png", projectHost: "other@ssh" };
    const grants = new Set(["/grant"]);
    expect(visibleEditorTabsWithGrants([local, otherHostGranted, otherLocal], { path: "/proj" }, grants)).toEqual([
      local,
      otherHostGranted,
    ]);
  });
});

describe("contextToggleHidden", () => {
  const active = { path: "/proj" };
  const granted = new Set(["/grant"]);

  it("shows the toggle for a tab of the active project", () => {
    expect(contextToggleHidden(local, active, granted)).toBe(false);
  });

  it("shows the toggle for a granted tab outside the active project", () => {
    expect(contextToggleHidden({ projectRoot: "/grant" }, active, granted)).toBe(false);
  });

  it("hides the toggle for a non-granted tab of another project", () => {
    expect(contextToggleHidden(otherLocal, active, granted)).toBe(true);
  });

  it("hides a remote tab on the active root when the hosts differ and the root is not granted", () => {
    // The project key includes the host, so this is a different project.
    expect(contextToggleHidden(remote, { path: "/proj", host: undefined }, new Set())).toBe(true);
  });

  it("hides nothing when no project is active", () => {
    expect(contextToggleHidden(otherLocal, null, granted)).toBe(false);
    expect(contextToggleHidden(otherLocal, { path: "" }, granted)).toBe(false);
  });

  it("hides the toggle for a granted image, since the server embeds images without a prompt", () => {
    expect(contextToggleHidden({ path: "shot.PNG", projectRoot: "/grant" }, active, granted)).toBe(true);
    expect(contextToggleHidden({ path: "notes.md", projectRoot: "/grant" }, active, granted)).toBe(false);
  });

  it("hides the toggle for a granted path whose reference would not parse as one token", () => {
    expect(contextToggleHidden({ path: "my notes.md", projectRoot: "/grant" }, active, granted)).toBe(true);
    expect(contextToggleHidden({ path: "a@b.md", projectRoot: "/grant" }, active, granted)).toBe(true);
    expect(contextToggleHidden({ path: "x.md", projectRoot: "/my grant" }, active, new Set(["/my grant"]))).toBe(true);
  });
});

describe("bucketContextPaths", () => {
  it("keeps same-project entries under their root, unchanged", () => {
    const out = bucketContextPaths(
      [{ path: "src/a.ts", projectRoot: "/proj" }, { path: "src/b.ts", projectRoot: "/proj" }],
      "/proj",
      new Set(),
    );
    expect(out).toEqual({ "/proj": ["src/a.ts", "src/b.ts"] });
  });

  it("adds a granted entry to the active bucket as an absolute path", () => {
    const out = bucketContextPaths(
      [{ path: "notes.md", projectRoot: "/grant" }],
      "/proj",
      new Set(["/grant"]),
    );
    expect(out).toEqual({ "/grant": ["notes.md"], "/proj": ["/grant/notes.md"] });
  });

  it("does not double the slash when the granted root ends with one", () => {
    const out = bucketContextPaths(
      [{ path: "notes.md", projectRoot: "/grant/" }],
      "/proj",
      new Set(["/grant/"]),
    );
    expect(out["/proj"]).toEqual(["/grant/notes.md"]);
  });

  it("adds nothing extra when there is no active project", () => {
    const out = bucketContextPaths([{ path: "notes.md", projectRoot: "/grant" }], undefined, new Set(["/grant"]));
    expect(out).toEqual({ "/grant": ["notes.md"] });
  });

  it("does not list a granted entry twice under the active project", () => {
    const out = bucketContextPaths(
      [{ path: "a.md", projectRoot: "/grant" }, { path: "a.md", projectRoot: "/grant/" }],
      "/proj",
      new Set(["/grant", "/grant/"]),
    );
    expect(out["/proj"]).toEqual(["/grant/a.md"]);
  });

  it("never sends a granted image as a reference", () => {
    const out = bucketContextPaths(
      [{ path: "shot.png", projectRoot: "/grant" }, { path: "notes.md", projectRoot: "/grant" }],
      "/proj",
      new Set(["/grant"]),
    );
    expect(out).toEqual({ "/grant": ["notes.md"], "/proj": ["/grant/notes.md"] });
  });

  it("never sends a granted path that would split into several references", () => {
    const out = bucketContextPaths(
      [{ path: "x @/etc/hosts.md", projectRoot: "/grant" }, { path: "ok.md", projectRoot: "/grant" }],
      "/proj",
      new Set(["/grant"]),
    );
    expect(out["/proj"]).toEqual(["/grant/ok.md"]);
  });
});

describe("local cloud tabs", () => {
  // A local connector lives in the default manager, so its tab has no project.
  const localCloud = { id: "editor-cloud://gdrive-main/notes.md", path: "cloud://gdrive-main/notes.md" };
  // A kakiit hub file belongs to the project it was opened from.
  const hubCloud = { id: "editor-/other::cloud://9f3a/a.md", path: "cloud://9f3a/a.md", projectRoot: "/other" };

  it("stays visible under an active project", () => {
    expect(visibleEditorTabs([localCloud, local, otherLocal], { path: "/proj" })).toEqual([localCloud, local]);
    expect(visibleEditorTabsWithGrants([localCloud, otherLocal], { path: "/proj" }, new Set())).toEqual([localCloud]);
  });

  it("keeps a hub cloud tab with its own project, hidden from another", () => {
    expect(visibleEditorTabsWithGrants([hubCloud], { path: "/proj" }, new Set())).toEqual([]);
    expect(visibleEditorTabsWithGrants([hubCloud], { path: "/other" }, new Set())).toEqual([hubCloud]);
  });
});

describe("images outside the project root never reach the chat (grant or not)", () => {
  const active = { path: "/proj" };

  it("hides the toggle for a non-granted image opened from outside the active project", () => {
    // The file editor opens an absolute path outside the project with no grant:
    // the tab is keyed to the active project, so only the image rule can hide it.
    expect(contextToggleHidden({ path: "/home/x/shot.png", projectRoot: "/proj" }, active, new Set())).toBe(true);
    expect(contextToggleHidden({ path: "/home/x/SHOT.JPEG", projectRoot: "/proj" }, active, new Set())).toBe(true);
  });

  it("keeps the toggle for an image inside the active project", () => {
    expect(contextToggleHidden({ path: "assets/shot.png", projectRoot: "/proj" }, active, new Set())).toBe(false);
    expect(contextToggleHidden({ path: "/proj/assets/shot.png", projectRoot: "/proj" }, active, new Set())).toBe(false);
  });

  it("keeps the toggle for a non-image file outside the project (only images are gated here)", () => {
    expect(contextToggleHidden({ path: "/home/x/notes.md", projectRoot: "/proj" }, active, new Set())).toBe(false);
  });

  it("never buckets a non-granted image outside the project root", () => {
    const out = bucketContextPaths(
      [{ path: "/home/x/shot.png", projectRoot: "/proj" }, { path: "assets/ok.png", projectRoot: "/proj" }],
      "/proj",
      new Set(),
    );
    expect(out).toEqual({ "/proj": ["assets/ok.png"] });
  });

  it("does not let a sibling directory that shares a prefix count as inside the root", () => {
    const out = bucketContextPaths([{ path: "/proj-evil/shot.png", projectRoot: "/proj" }], "/proj", new Set());
    expect(out).toEqual({});
  });

  it("buckets a non-image outside file unchanged (the image rule is the only one here)", () => {
    const out = bucketContextPaths([{ path: "/home/x/notes.md", projectRoot: "/proj" }], "/proj", new Set());
    expect(out).toEqual({ "/proj": ["/home/x/notes.md"] });
  });
});

describe("outside-root references are only sent when they parse as one token (granted or not)", () => {
  const active = { path: "/proj" };

  it("hides the toggle for a home-relative image: it is not provably inside the project", () => {
    expect(contextToggleHidden({ path: "~/shot.png", projectRoot: "/proj" }, active, new Set())).toBe(true);
  });

  it("never buckets a home-relative image, even though it has no slash-root", () => {
    expect(bucketContextPaths([{ path: "~/shot.png", projectRoot: "/proj" }], "/proj", new Set())).toEqual({});
  });

  it("hides the toggle for an ungranted outside file whose path would split into several references", () => {
    expect(contextToggleHidden({ path: "/tmp/a @/etc/x.md", projectRoot: "/proj" }, active, new Set())).toBe(true);
    expect(contextToggleHidden({ path: "/tmp/a b.md", projectRoot: "/proj" }, active, new Set())).toBe(true);
  });

  it("never buckets an ungranted outside file whose path would split into several references", () => {
    expect(bucketContextPaths([{ path: "/tmp/a @/etc/x.md", projectRoot: "/proj" }], "/proj", new Set())).toEqual({});
  });

  it("keeps an in-project file unchanged, spaces included (only outside references are gated here)", () => {
    expect(bucketContextPaths([{ path: "src/a b.md", projectRoot: "/proj" }], "/proj", new Set())).toEqual({
      "/proj": ["src/a b.md"],
    });
  });
});
