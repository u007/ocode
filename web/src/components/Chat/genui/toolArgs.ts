// Parsers for the ui_render and ui_ask tool call arguments and results. The
// constants mirror the Go strings in internal/tool/misc.go and
// internal/tool/ask_sentinel.go exactly. A changed server string fails here
// visibly (no inline view, a plain-text result) instead of rendering a wrong one.
import type { UIAskResult } from "@/api/types";

/** tool.UIRenderTool's success result. The inline card renders only on this. */
export const UI_RENDER_OK = "UI rendered in the chat.";

/** tool.UIAnswerHookRunningResult: the interim result while an answer hook runs. */
export const UI_ASK_HOOK_RUNNING =
  "The user submitted the form. Its answer hook is running; the result follows.";

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

/** The spec of a ui_render call, from its raw arguments JSON. Null when absent or unreadable. */
export function uiRenderSpecFromArgs(args: string | undefined): unknown {
  if (!args) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(args);
  } catch {
    // intentionally not logged: partial streaming arguments are a normal, unrenderable state
    return null;
  }
  return isRecord(parsed) && parsed.spec !== undefined ? parsed.spec : null;
}

/** The answered result of a ui_ask call, from its tool result. Null unless the result is the answered JSON. */
export function uiAskResultFromOutput(output: string | undefined): UIAskResult | null {
  if (!output || !output.trimStart().startsWith("{")) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(output);
  } catch {
    // intentionally not logged: a non-JSON result (dismissed, cancelled) is a normal outcome
    return null;
  }
  if (!isRecord(parsed) || !isRecord(parsed.answers)) return null;
  return parsed as unknown as UIAskResult;
}
