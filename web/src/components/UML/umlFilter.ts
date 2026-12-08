import type { UmlSymbol } from "../../api/types";

export interface UmlFilter {
  query: string;
  langs: Set<string>;
  kinds: Set<string>;
  pkg: string; // "all" or a package id
}

export const DEFAULT_KINDS = ["struct", "interface", "class", "enum", "type", "func", "method"] as const;
export const DEFAULT_LANGS = ["Go", "TS"] as const;

/** Every language the panel can filter by, in chip/cluster order. */
export const UML_LANG_ORDER = ["Go", "TS", "Python"] as const;

/** Languages actually present in an index, in chip order. Derived from
 *  symbols (per-file Lang), not packages: a mixed Go+TS folder's package
 *  Lang is "Mixed", which would hide its TS symbols from the list. */
export function presentLangs(index: { symbols: { lang: string }[]; packages: { lang: string }[] }): string[] {
  const seen = new Set<string>();
  for (const s of index.symbols) seen.add(s.lang);
  for (const p of index.packages) if (p.lang !== "Mixed") seen.add(p.lang);
  return UML_LANG_ORDER.filter((l) => seen.has(l));
}

/** Cap on class-view nodes rendered per package cluster. Beyond this the
 *  overflow is labelled instead of materialising tens of thousands of SVG
 *  nodes (the list already caps at LIST_RENDER_CAP). */
export const CLASS_VIEW_NODE_CAP = 400;

/** Kinds the class diagram draws as nodes (Go structs + TS classes). */
export function isDrawableKind(kind: string): boolean {
  return kind === "struct" || kind === "interface" || kind === "class" || kind === "enum";
}

export function matchesFilter(s: UmlSymbol, f: UmlFilter): boolean {
  if (!f.langs.has(s.lang)) return false;
  if (!f.kinds.has(s.kind)) return false;
  if (f.pkg !== "all" && s.pkg !== f.pkg) return false;
  const q = f.query.trim().toLowerCase();
  if (!q) return true;
  const hay = [s.name, s.file, s.pkg, s.sig ?? "", s.doc ?? "", s.receiver ?? "", ...(s.members ?? []).map((m) => m.name)]
    .join(" ")
    .toLowerCase();
  return q.split(/\s+/).every((tok) => hay.includes(tok));
}

/** Cap rendered rows; virtualization is unnecessary below this size. */
export const LIST_RENDER_CAP = 400;
