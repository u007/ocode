import { describe, expect, it } from "vitest";
import { uiAskResultFromOutput, uiRenderSpecFromArgs } from "./toolArgs";

describe("uiRenderSpecFromArgs", () => {
  it("reads the spec from the call arguments", () => {
    const args = JSON.stringify({ title: "Status", spec: { root: "t", elements: {} } });
    expect(uiRenderSpecFromArgs(args)).toEqual({ root: "t", elements: {} });
  });

  it("returns null for missing or partial streaming arguments", () => {
    expect(uiRenderSpecFromArgs(undefined)).toBeNull();
    expect(uiRenderSpecFromArgs('{"spec": {"root"')).toBeNull();
    expect(uiRenderSpecFromArgs('{"title":"x"}')).toBeNull();
  });
});

describe("uiAskResultFromOutput", () => {
  it("parses the answered result", () => {
    const out = uiAskResultFromOutput('{"answers":{"/a":1},"hook":{"ok":true}}');
    expect(out).toEqual({ answers: { "/a": 1 }, hook: { ok: true } });
  });

  it("is null for dismissed, cancelled and non-object results", () => {
    expect(uiAskResultFromOutput("The user dismissed the question prompt without answering.")).toBeNull();
    expect(uiAskResultFromOutput("Cancelled by the user before this tool call finished.")).toBeNull();
    expect(uiAskResultFromOutput('{"other":1}')).toBeNull();
    expect(uiAskResultFromOutput(undefined)).toBeNull();
  });
});
