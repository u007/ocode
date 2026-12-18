// Drift guard: the TS catalog must list exactly the component and action names in
// internal/tool/misc.go (UICatalogComponents, UICatalogActions), in both
// directions. Those slices are the source of truth; the ui_ask description the
// model reads is built from them. Fails when either side gains or loses a name.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { catalog } from "./catalog";

// This file sits at web/src/components/Chat/genui/, five levels below the repo root.
const MISC_GO = join(__dirname, "../../../../../internal/tool/misc.go");

function goStringSlice(source: string, name: string): string[] {
  const match = new RegExp(`${name}\\s*=\\s*\\[\\]string\\{([^}]*)\\}`).exec(source);
  if (!match) throw new Error(`${name} was not found in internal/tool/misc.go`);
  return [...match[1].matchAll(/"([^"]*)"/g)].map((m) => m[1]);
}

const goSource = readFileSync(MISC_GO, "utf8");

describe("genui catalog drift", () => {
  it("parses non-empty Go catalog lists", () => {
    expect(goStringSlice(goSource, "UICatalogComponents").length).toBeGreaterThan(0);
    expect(goStringSlice(goSource, "UICatalogActions").length).toBeGreaterThan(0);
  });

  it("the TS components are exactly the Go UICatalogComponents", () => {
    expect([...catalog.componentNames].sort()).toEqual(
      [...goStringSlice(goSource, "UICatalogComponents")].sort(),
    );
  });

  it("the TS actions are exactly the Go UICatalogActions", () => {
    expect([...catalog.actionNames].sort()).toEqual(
      [...goStringSlice(goSource, "UICatalogActions")].sort(),
    );
  });
});
