import { describe, expect, it } from "vitest";
import { DEFAULT_KINDS, matchesFilter, presentLangs, type UmlFilter } from "./umlFilter";
import type { UmlSymbol } from "../../api/types";

const sym = (over: Partial<UmlSymbol>): UmlSymbol => ({
  id: "x", name: "Name", kind: "struct", lang: "Go", pkg: "internal/agent",
  file: "internal/agent/agent.go", line: 10, end_line: 20,
  ...over,
});
const filter = (over: Partial<UmlFilter>): UmlFilter => ({
  query: "", langs: new Set(["Go"]), kinds: new Set(["struct", "interface"]), pkg: "all",
  ...over,
});

describe("matchesFilter", () => {
  it("matches nothing when the language is off", () => {
    expect(matchesFilter(sym({}), filter({ langs: new Set(["TS"]) }))).toBe(false);
  });
  it("matches nothing when the kind is off", () => {
    expect(matchesFilter(sym({ kind: "func" }), filter({}))).toBe(false);
  });
  it("scopes to the selected package", () => {
    expect(matchesFilter(sym({ pkg: "internal/server" }), filter({ pkg: "internal/agent" }))).toBe(false);
    expect(matchesFilter(sym({}), filter({ pkg: "internal/agent" }))).toBe(true);
  });
  it("requires every query token", () => {
    const s = sym({ name: "AgentSession", doc: "per-session runtime", sig: "" });
    expect(matchesFilter(s, filter({ query: "agent session" }))).toBe(true);
    expect(matchesFilter(s, filter({ query: "agent bogus" }))).toBe(false);
  });
  it("searches members, receiver and file path", () => {
    const s = sym({ members: [{ kind: "method", name: "Recap", sig: "" }] });
    expect(matchesFilter(s, filter({ query: "recap" }))).toBe(true);
    expect(matchesFilter(s, filter({ query: "agent.go" }))).toBe(true);
    expect(matchesFilter(sym({ receiver: "AgentSession" }), filter({ query: "agentsession" }))).toBe(true);
  });
  it("matches TS class symbols under the default kinds", () => {
    const s = sym({ kind: "class", lang: "TS", file: "src/App.tsx", pkg: "src" });
    const f: UmlFilter = { query: "", langs: new Set(["TS"]), kinds: new Set(DEFAULT_KINDS), pkg: "all" };
    expect(matchesFilter(s, f)).toBe(true);
    expect(DEFAULT_KINDS).toContain("class");
    expect(DEFAULT_KINDS).toContain("enum");
    expect(DEFAULT_KINDS).toContain("type");
  });
});

describe("presentLangs", () => {
  it("lists only languages the index actually contains", () => {
    expect(presentLangs({ symbols: [{ lang: "TS" }, { lang: "TS" }], packages: [] })).toEqual(["TS"]);
    expect(presentLangs({ symbols: [{ lang: "Go" }, { lang: "TS" }], packages: [] })).toEqual(["Go", "TS"]);
    expect(presentLangs({ symbols: [], packages: [] })).toEqual([]);
  });
  it("derives from symbols so a Mixed package cannot hide its TS symbols", () => {
    // Package lang is "Mixed" for a Go+TS folder; the TS symbol must still
    // surface TS as present or the widen effect never enables it.
    expect(presentLangs({
      symbols: [{ lang: "TS" }],
      packages: [{ lang: "Mixed" }],
    })).toEqual(["TS"]);
  });
  it("still lists a package-only language (empty-symbol package)", () => {
    expect(presentLangs({ symbols: [], packages: [{ lang: "Go" }] })).toEqual(["Go"]);
  });
});
