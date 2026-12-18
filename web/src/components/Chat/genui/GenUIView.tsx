// Renders one model-composed spec. The spec is validated first (validateGenUISpec):
// an unusable spec shows an error card with the reason, never a blank view.
//
// Actions are a closed set, supplied here per view: `submit` (ask mode only) and
// `open_link`. Nothing else is registered, so a spec cannot run a free-form handler.
import { useMemo } from "react";
import { JSONUIProvider, Renderer } from "@json-render/react";
import { createStateStore, type Spec, type StateStore } from "@json-render/core";
import { AlertTriangle } from "lucide-react";
import { requestURLOpen } from "@/lib/externalLinks";
import { useURLOpenOwner } from "@/lib/urlOpenContext";
import { GenUIModeContext, registry } from "./registry";
import { validateGenUISpec, type ValidGenUISpec } from "./spec";

export interface GenUIViewProps {
  /** The raw spec from the tool call (validated here, never trusted). */
  spec: unknown;
  /**
   * "ask": interactive; submit posts through onSubmit. "view": read-only, for an
   * inline ui_render card or a submitted ui_ask result.
   */
  mode: "ask" | "view";
  /**
   * The state store the ask reads and writes. An ask owns its store so the
   * dialog can read the live values at submit time. Omit it in view mode.
   */
  store?: StateStore;
  /** Called by a spec's `submit` action. Only wired in ask mode. */
  onSubmit?: () => void;
}

export function GenUIView({ spec, mode, store, onSubmit }: GenUIViewProps) {
  const checked = useMemo(() => validateGenUISpec(spec), [spec]);
  if (!checked.ok) return <GenUIErrorCard reason={checked.reason} />;
  return (
    <GenUIRendered spec={checked.spec} mode={mode} store={store} onSubmit={onSubmit} />
  );
}

/** An unusable spec, shown in place of the view. */
export function GenUIErrorCard({ reason }: { reason: string }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-foreground"
    >
      <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0 text-destructive" />
      <span>Could not show this UI. {reason}</span>
    </div>
  );
}

function GenUIRendered({
  spec,
  mode,
  store,
  onSubmit,
}: {
  spec: ValidGenUISpec;
  mode: "ask" | "view";
  store?: StateStore;
  onSubmit?: () => void;
}) {
  const owner = useURLOpenOwner();
  // A view owns a fresh store per spec. An ask passes its own store, so this
  // memo only runs for views.
  const liveStore = useMemo(
    () => store ?? createStateStore(spec.state),
    [store, spec],
  );
  const handlers = useMemo(
    () => ({
      submit: async () => {
        if (mode === "ask") onSubmit?.();
      },
      open_link: async (params: Record<string, unknown>) => {
        const url = typeof params.url === "string" ? params.url : "";
        try {
          requestURLOpen(url, owner ?? undefined);
        } catch (err) {
          console.error("genui: URL chooser request failed", err);
        }
      },
    }),
    [mode, onSubmit, owner],
  );
  return (
    <GenUIModeContext.Provider value={{ readOnly: mode !== "ask" }}>
      <JSONUIProvider registry={registry} store={liveStore} handlers={handlers}>
        <Renderer spec={spec as unknown as Spec} registry={registry} />
      </JSONUIProvider>
    </GenUIModeContext.Provider>
  );
}
