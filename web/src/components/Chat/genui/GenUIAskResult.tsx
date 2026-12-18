// The transcript view of a ui_ask call once it has an answer: the submitted values,
// the answer hook's outcome, and the hook's result_spec rendered read-only. The
// interim "hook running" result gets its own line. Anything else (dismissed,
// cancelled) is not handled here; the caller falls back to the plain tool block.
import type { UIAskResult } from "@/api/types";
import { GenUIView } from "./GenUIView";
import { UI_ASK_HOOK_RUNNING, uiAskResultFromOutput } from "./toolArgs";

function formatValue(value: unknown): string {
  if (typeof value === "string") return value;
  return JSON.stringify(value);
}

function HookOutcome({ hook }: { hook: NonNullable<UIAskResult["hook"]> }) {
  if (hook.error) {
    return <p className="text-xs text-destructive">Hook failed: {hook.error}</p>;
  }
  if (hook.output) {
    return <p className="whitespace-pre-wrap text-xs text-muted-foreground">{hook.output}</p>;
  }
  return null;
}

/**
 * Renders a ui_ask tool result. Returns null when the output is neither the
 * interim hook-running text nor the answered JSON, so the caller can fall back.
 */
export function UIAskAnswerBlock({ output }: { output: string }) {
  if (output.trim() === UI_ASK_HOOK_RUNNING) {
    return (
      <p className="rounded-md border border-border bg-card/50 p-3 text-xs text-muted-foreground">
        Submitted. The answer hook is running.
      </p>
    );
  }
  const result = uiAskResultFromOutput(output);
  if (!result) return null;
  const entries = Object.entries(result.answers);
  return (
    <div className="space-y-2 rounded-md border border-border bg-card/50 p-3">
      <div className="text-xs font-semibold text-foreground">Submitted form</div>
      {entries.length === 0 ? (
        <p className="text-xs text-muted-foreground">No values were submitted.</p>
      ) : (
        <dl className="space-y-1 text-sm">
          {entries.map(([pointer, value]) => (
            <div key={pointer} className="flex flex-wrap gap-x-2">
              <dt className="font-mono text-xs text-muted-foreground">{pointer}</dt>
              <dd className="break-words text-foreground">{formatValue(value)}</dd>
            </div>
          ))}
        </dl>
      )}
      {result.hook && <HookOutcome hook={result.hook} />}
      {result.hook?.result_spec !== undefined && (
        <GenUIView spec={result.hook.result_spec} mode="view" />
      )}
    </div>
  );
}
