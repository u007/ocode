// Pure helpers for a json-render flat spec: validation against the catalog, and
// the answer shape a ui ask submits. No React here, so these are unit-tested
// directly.
import type { StateStore } from "@json-render/core";
import { catalog } from "./catalog";

/** A flat spec as the model wrote it, before normalization. */
export interface RawGenUISpec {
  root?: unknown;
  elements?: unknown;
  state?: unknown;
}

/** A spec that passed validateGenUISpec: every element has children and props. */
export interface ValidGenUISpec {
  root: string;
  elements: Record<string, { type: string; props: Record<string, unknown>; children: string[]; on?: Record<string, unknown> }>;
  state: Record<string, unknown>;
}

export type GenUISpecResult =
  | { ok: true; spec: ValidGenUISpec }
  | { ok: false; reason: string };

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

/**
 * Fills the defaults the catalog schema requires but the model may omit: an
 * element without `children` or `props` gets empty ones, and a missing `state`
 * becomes {}. Anything else is left for validateGenUISpec to report.
 */
function normalize(raw: RawGenUISpec): unknown {
  if (!isRecord(raw.elements)) return raw;
  const elements: Record<string, unknown> = {};
  for (const [id, el] of Object.entries(raw.elements)) {
    if (!isRecord(el)) {
      elements[id] = el;
      continue;
    }
    elements[id] = {
      ...el,
      props: isRecord(el.props) ? el.props : el.props === undefined ? {} : el.props,
      children: el.children === undefined ? [] : el.children,
    };
  }
  return {
    root: raw.root,
    elements,
    state: raw.state === undefined ? {} : raw.state,
  };
}

/**
 * Validates a spec against the catalog and returns a normalized copy, or the
 * first reason it is unusable. The renderer shows the reason in an error card,
 * never a blank view.
 *
 * Checks, in order: root and elements shape; the catalog schema (component
 * names, children arrays); each element's props against its component's zod
 * schema (catalog.validate does not check props); every child id resolves; every
 * event's action is a catalog action; the root exists.
 */
export function validateGenUISpec(input: unknown): GenUISpecResult {
  if (!isRecord(input)) return { ok: false, reason: "The spec is not an object." };
  const raw = input as RawGenUISpec;
  if (typeof raw.root !== "string" || raw.root === "") {
    return { ok: false, reason: "The spec has no root element id." };
  }
  if (!isRecord(raw.elements)) {
    return { ok: false, reason: "The spec's elements must be an object keyed by element id." };
  }
  const known = new Set(catalog.componentNames);
  for (const [id, el] of Object.entries(raw.elements)) {
    const type = isRecord(el) ? el.type : undefined;
    if (typeof type === "string" && !known.has(type)) {
      return { ok: false, reason: `Element "${id}" uses unknown component "${type}".` };
    }
  }
  const normalized = normalize(raw);
  const shape = catalog.validate(normalized);
  if (!shape.success) {
    const first = shape.error?.issues[0];
    const where = first && first.path.length > 0 ? `${first.path.join(".")}: ` : "";
    return { ok: false, reason: `The spec does not match the catalog. ${where}${first?.message ?? "invalid spec"}` };
  }
  const elements = (normalized as { elements: Record<string, unknown> }).elements;
  const components = catalog.data.components as Record<string, { props: { safeParse: (v: unknown) => { success: boolean; error?: { issues: { path: PropertyKey[]; message: string }[] } } } }>;
  const actions = new Set(catalog.actionNames);
  for (const [id, el] of Object.entries(elements)) {
    const element = el as { type: string; props: Record<string, unknown>; children: string[]; on?: Record<string, unknown> };
    const def = components[element.type];
    if (!def) return { ok: false, reason: `Element "${id}" uses unknown component "${element.type}".` };
    const props = def.props.safeParse(element.props);
    if (!props.success) {
      const issue = props.error?.issues[0];
      const where = issue && issue.path.length > 0 ? issue.path.map(String).join(".") : "props";
      return { ok: false, reason: `Element "${id}" (${element.type}) has invalid ${where}: ${issue?.message ?? "invalid value"}.` };
    }
    for (const child of element.children) {
      if (!(child in elements)) return { ok: false, reason: `Element "${id}" lists child "${child}", which is not defined.` };
    }
    for (const [event, binding] of Object.entries(element.on ?? {})) {
      const bindings = Array.isArray(binding) ? binding : [binding];
      for (const b of bindings) {
        const name = isRecord(b) ? b.action : undefined;
        if (typeof name !== "string" || !actions.has(name)) {
          return { ok: false, reason: `Element "${id}" binds "${event}" to "${String(name)}", which is not a catalog action.` };
        }
      }
    }
  }
  if (!(raw.root in elements)) return { ok: false, reason: `The root "${raw.root}" is not a defined element.` };
  return { ok: true, spec: normalized as ValidGenUISpec };
}

/**
 * Every JSON pointer an answer may address: each `$bindState` string found at any
 * depth inside any element's props, plus "/<key>" for each top-level state key.
 * Mirrors uiBindingPaths in internal/server/handler_ui_ask.go, so the keys this
 * returns are exactly the keys the server accepts.
 */
export function bindingPointers(spec: ValidGenUISpec): string[] {
  const pointers = new Set<string>();
  for (const key of Object.keys(spec.state)) pointers.add(`/${key}`);
  const walk = (value: unknown): void => {
    if (Array.isArray(value)) {
      for (const child of value) walk(child);
    } else if (isRecord(value)) {
      if (typeof value.$bindState === "string") pointers.add(value.$bindState);
      for (const child of Object.values(value)) walk(child);
    }
  };
  for (const el of Object.values(spec.elements)) walk(el.props);
  return [...pointers].sort();
}

/**
 * The answers object a ui ask submits: each bound pointer mapped to its live
 * value. Pointers whose value is undefined are omitted, so the server keeps their
 * initial state. A null value is sent as null (the server accepts it).
 */
export function collectAnswers(spec: ValidGenUISpec, store: Pick<StateStore, "get">): Record<string, unknown> {
  const answers: Record<string, unknown> = {};
  for (const pointer of bindingPointers(spec)) {
    const value = store.get(pointer);
    if (value !== undefined) answers[pointer] = value;
  }
  return answers;
}
