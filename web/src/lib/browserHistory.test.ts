import { describe, it, expect, beforeEach } from "vitest";
import {
  URL_HISTORY_CAP,
  acknowledgeURLHistorySave,
  clearURLHistory,
  hydrateURLHistory,
  matchURLHistory,
  recordURLInHistory,
  recordURLVisit,
  removeURLFromHistory,
  removeURLHistoryEntry,
  resetURLHistory,
  sanitizeURLHistory,
  urlHistoryOf,
} from "./browserHistory";

beforeEach(() => {
  resetURLHistory();
});

describe("history list helpers", () => {
  it("records a visit at the front, deduped, keeping the newest order", () => {
    let list: string[] = [];
    list = recordURLInHistory(list, "https://a.example/");
    list = recordURLInHistory(list, "https://b.example/");
    list = recordURLInHistory(list, "https://a.example/");
    expect(list).toEqual(["https://a.example/", "https://b.example/"]);
  });

  it("normalizes an entry, and ignores one that is not web", () => {
    expect(recordURLInHistory([], "example.com")).toEqual(["https://example.com"]);
    expect(recordURLInHistory(["https://a.example/"], "javascript:alert(1)")).toEqual(["https://a.example/"]);
  });

  it("caps the list at the server's bound", () => {
    let list: string[] = [];
    for (let i = 0; i <= URL_HISTORY_CAP; i++) list = recordURLInHistory(list, `https://a.example/${i}`);
    expect(list).toHaveLength(URL_HISTORY_CAP);
    expect(list[0]).toBe(`https://a.example/${URL_HISTORY_CAP}`);
  });

  it("sanitizes a server list: web URLs only, first occurrence wins, capped", () => {
    expect(
      sanitizeURLHistory(["https://b.example/", "javascript:alert(1)", "https://b.example/", 42, "https://a.example/"]),
    ).toEqual(["https://b.example/", "https://a.example/"]);
    expect(sanitizeURLHistory("not a list")).toEqual([]);
    expect(sanitizeURLHistory(Array.from({ length: URL_HISTORY_CAP + 10 }, (_, i) => `https://a.example/${i}`))).toHaveLength(URL_HISTORY_CAP);
  });

  it("drops an entry over the server's UTF-8 byte cap, counted in bytes", () => {
    // 1100 characters of two bytes each: under a 2048 UTF-16 length check,
    // over the 2048-byte cap the server enforces.
    const long = `https://a.example/${"é".repeat(1100)}`;
    expect(sanitizeURLHistory([long, "https://a.example/"])).toEqual(["https://a.example/"]);
    expect(recordURLInHistory(["https://a.example/"], long)).toEqual(["https://a.example/"]);
  });

  it("removes one entry and leaves the list identity when it is absent", () => {
    const list = ["https://a.example/", "https://b.example/"];
    expect(removeURLFromHistory(list, "https://a.example/")).toEqual(["https://b.example/"]);
    expect(removeURLFromHistory(list, "https://c.example/")).toBe(list);
  });

  it("matches a query case-insensitively, most recent first, capped", () => {
    const list = ["https://docs.example/guide", "https://app.example/", "https://docs.example/api"];
    expect(matchURLHistory(list, "DOCS")).toEqual(["https://docs.example/guide", "https://docs.example/api"]);
    expect(matchURLHistory(list, "")).toEqual(list);
    expect(matchURLHistory(list, "example", 1)).toEqual(["https://docs.example/guide"]);
    expect(matchURLHistory(list, "nothing")).toEqual([]);
  });
});

describe("per-project store", () => {
  it("keeps each project's history separate", () => {
    recordURLVisit("/proj/a", "https://a.example/");
    recordURLVisit("/proj/b", "https://b.example/");
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/"]);
    expect(urlHistoryOf("/proj/b")).toEqual(["https://b.example/"]);
    expect(urlHistoryOf("/proj/c")).toEqual([]);
  });

  it("hydrates from a server read, without churning on an identical read", () => {
    hydrateURLHistory("/proj/a", ["https://a.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/"]);
    const before = urlHistoryOf("/proj/a");
    hydrateURLHistory("/proj/a", ["https://a.example/"]);
    expect(urlHistoryOf("/proj/a")).toBe(before);
  });

  it("removes one entry, and clears a project", () => {
    hydrateURLHistory("/proj/a", ["https://b.example/", "https://a.example/"]);
    removeURLHistoryEntry("/proj/a", "https://b.example/");
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/"]);
    clearURLHistory("/proj/a");
    expect(urlHistoryOf("/proj/a")).toEqual([]);
  });

  it("keeps a local visit recorded before a server read, merging it in front", () => {
    recordURLVisit("/proj/a", "https://local.example/");
    hydrateURLHistory("/proj/a", ["https://server.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://local.example/", "https://server.example/"]);
  });

  it("replays several unsent visits newest first", () => {
    recordURLVisit("/proj/a", "https://a.example/");
    recordURLVisit("/proj/a", "https://b.example/");
    hydrateURLHistory("/proj/a", ["https://server.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://b.example/", "https://a.example/", "https://server.example/"]);
  });

  it("does not keep a revisit of the first URL pending, so another client's removal wins", () => {
    hydrateURLHistory("/proj/a", ["https://a.example/"]);
    // Already first: no list change, so nothing is pending.
    recordURLVisit("/proj/a", "https://a.example/");
    // The other client removed it and its save landed.
    hydrateURLHistory("/proj/a", []);
    expect(urlHistoryOf("/proj/a")).toEqual([]);
  });

  it("does not resurrect a removed entry on the next server read, until the save lands", () => {
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    removeURLHistoryEntry("/proj/a", "https://a.example/");
    // A read that still lists the removed URL (the save has not been applied yet).
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://b.example/"]);
    // Once the save is acknowledged the server's word is trusted again.
    acknowledgeURLHistorySave("/proj/a", ["https://b.example/"]);
    hydrateURLHistory("/proj/a", ["https://b.example/", "https://c.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://b.example/", "https://c.example/"]);
  });

  it("does not let one client's removal come back from another client's stale copy", () => {
    // Both clients start from the server's list.
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    // This client removes a URL and the read that follows still lists it
    // (another client's save has not happened yet).
    removeURLHistoryEntry("/proj/a", "https://a.example/");
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://b.example/"]);
    // A local visit recorded meanwhile is also not lost, and the merged list a
    // save sends never carries the removed URL back.
    recordURLVisit("/proj/a", "https://c.example/");
    expect(urlHistoryOf("/proj/a")).toEqual(["https://c.example/", "https://b.example/"]);
  });

  it("keeps a removal made while a save was in flight", () => {
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    // The save sends the list as it was, WITHOUT the URL removed afterwards.
    const sent = ["https://a.example/", "https://b.example/"];
    removeURLHistoryEntry("/proj/a", "https://b.example/");
    // Its ack must not confirm that later removal...
    acknowledgeURLHistorySave("/proj/a", sent);
    // ...so the read-back (which still lists it) cannot restore it.
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/"]);
    // Once a save carrying the removal is acked, nothing is pending, so the
    // server's word is trusted again for everything it lists.
    acknowledgeURLHistorySave("/proj/a", ["https://a.example/"]);
    hydrateURLHistory("/proj/a", ["https://a.example/", "https://b.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/", "https://b.example/"]);
  });

  it("lifts a pending removal when the URL is visited again", () => {
    hydrateURLHistory("/proj/a", ["https://a.example/"]);
    removeURLHistoryEntry("/proj/a", "https://a.example/");
    recordURLVisit("/proj/a", "https://a.example/");
    hydrateURLHistory("/proj/a", ["https://a.example/"]);
    expect(urlHistoryOf("/proj/a")).toEqual(["https://a.example/"]);
  });

  it("ignores a visit with no project key", () => {
    recordURLVisit("", "https://a.example/");
    expect(urlHistoryOf("")).toEqual([]);
  });
});
