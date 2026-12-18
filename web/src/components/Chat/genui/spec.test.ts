import { describe, expect, it } from "vitest";
import { createStateStore } from "@json-render/core";
import { bindingPointers, collectAnswers, validateGenUISpec } from "./spec";

const form = {
  root: "root",
  elements: {
    root: { type: "Stack", props: {}, children: ["name", "agree", "submit"] },
    name: { type: "TextField", props: { label: "Name", value: { $bindState: "/form/name" } } },
    agree: { type: "Checkbox", props: { label: "Agree", checked: { $bindState: "/agree" } } },
    submit: { type: "Button", props: { label: "Send" }, on: { press: { action: "submit" } } },
  },
  state: { form: { name: "" }, agree: false },
};

describe("validateGenUISpec", () => {
  it("accepts a valid spec and normalizes missing children and state", () => {
    const result = validateGenUISpec({
      root: "t",
      elements: { t: { type: "Text", props: { text: "hi" } } },
    });
    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.spec.elements.t.children).toEqual([]);
      expect(result.spec.state).toEqual({});
    }
  });

  it("accepts a bound form spec", () => {
    expect(validateGenUISpec(form).ok).toBe(true);
  });

  it("rejects an unknown component with a reason naming it", () => {
    const result = validateGenUISpec({ root: "t", elements: { t: { type: "Table", props: {} } } });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toMatch(/unknown component "Table"|catalog/);
  });

  it("rejects an invalid prop and names the element and the prop", () => {
    const result = validateGenUISpec({ root: "t", elements: { t: { type: "Text", props: { text: 3 } } } });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toContain('Element "t" (Text) has invalid text');
  });

  it("rejects a child id that is not defined", () => {
    const result = validateGenUISpec({ root: "t", elements: { t: { type: "Stack", props: {}, children: ["ghost"] } } });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toContain('"ghost", which is not defined');
  });

  it("rejects a root that names no element", () => {
    const result = validateGenUISpec({ root: "nope", elements: { t: { type: "Text", props: { text: "x" } } } });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toContain('The root "nope"');
  });

  it("rejects an event bound to a non-catalog action", () => {
    const result = validateGenUISpec({
      root: "b",
      elements: { b: { type: "Button", props: { label: "x" }, on: { press: { action: "delete_all" } } } },
    });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toContain('"delete_all", which is not a catalog action');
  });

  it("rejects a non-object spec", () => {
    expect(validateGenUISpec("nope").ok).toBe(false);
    expect(validateGenUISpec(null).ok).toBe(false);
  });
});

describe("bindingPointers", () => {
  it("collects $bindState paths at any depth plus top-level state keys", () => {
    const result = validateGenUISpec(form);
    if (!result.ok) throw new Error(result.reason);
    expect(bindingPointers(result.spec)).toEqual(["/agree", "/form", "/form/name"]);
  });
});

describe("collectAnswers", () => {
  it("posts the live values keyed by pointer", () => {
    const result = validateGenUISpec(form);
    if (!result.ok) throw new Error(result.reason);
    const store = createStateStore(result.spec.state);
    store.set("/form/name", "Ada");
    store.set("/agree", true);
    expect(collectAnswers(result.spec, store)).toEqual({
      "/agree": true,
      "/form": { name: "Ada" },
      "/form/name": "Ada",
    });
  });

  it("omits a pointer whose value is undefined", () => {
    const spec = validateGenUISpec({
      root: "t",
      elements: { t: { type: "TextField", props: { value: { $bindState: "/gone" } }, children: [] } },
    });
    if (!spec.ok) throw new Error(spec.reason);
    expect(collectAnswers(spec.spec, createStateStore({}))).toEqual({});
  });
});
