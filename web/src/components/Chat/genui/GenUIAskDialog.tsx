// The dialog for a pending ui_ask. It mirrors QuestionDialog (same ScopedDialog
// shell, same hide/cancel/submit contract) and is mounted only for a question
// whose kind is "ui" (see the kind gate in App.tsx and PulseAssistantWindow.tsx).
//
// Submit reads the live state store and posts the answers keyed by $bindState
// JSON pointer, which is the shape the server validates (handler_ui_ask.go).
import { useMemo, useState } from "react";
import { createStateStore } from "@json-render/core";
import { Button } from "@/components/ui/button";
import {
  ScopedDialog,
  ScopedDialogContent,
  ScopedDialogHeader,
  ScopedDialogTitle,
  type ScopedDialogContainer,
} from "@/components/ui/scoped-dialog";
import { HelpCircle, Send } from "lucide-react";
import type { QuestionPrompt } from "@/api/types";
import type { AskContext } from "@/stores/chatStore";
import AskContextPreview from "../AskContextPreview";
import { GenUIView } from "./GenUIView";
import { collectAnswers, validateGenUISpec } from "./spec";

interface Props {
  open: boolean;
  /** Element the dialog is confined to (the session's chat surface). */
  container: ScopedDialogContainer;
  requestId: string;
  /** The one ui element of the ask (questions[0] with kind "ui"). */
  question: QuestionPrompt;
  /** Posts the answers object (pointer keyed). Resolves true when accepted. */
  onSubmit: (requestId: string, answers: Record<string, unknown>) => Promise<boolean>;
  /** Locally hide the pending ask without resolving it server-side. */
  onHide: (requestId: string) => void;
  /** Explicitly dismiss the ask on the server without answering it. */
  onCancel: (requestId: string) => Promise<boolean>;
  /** Assistant message (prose + reasoning) that led to this ask. */
  context?: AskContext | null;
}

export default function GenUIAskDialog({
  open,
  container,
  requestId,
  question,
  onSubmit,
  onHide,
  onCancel,
  context,
}: Props) {
  const checked = useMemo(() => validateGenUISpec(question.spec), [question.spec]);
  // One store per ask, keyed by requestId and never by spec identity. Every transcript
  // re-parse hands the dialog a new spec object, and rebuilding the store on that wiped
  // what the user had typed. A different requestId is a new ask, so it starts a fresh
  // store; the reset happens during render, the React-sanctioned pattern for a prop change.
  // The dialog reads the store at submit time, so the answers are the live values.
  const [slot, setSlot] = useState(() => ({
    requestId,
    store: createStateStore(checked.ok ? checked.spec.state : {}),
  }));
  let current = slot;
  if (slot.requestId !== requestId) {
    current = { requestId, store: createStateStore(checked.ok ? checked.spec.state : {}) };
    setSlot(current);
  }
  const store = current.store;
  const [loading, setLoading] = useState(false);

  const handleSubmit = async () => {
    if (loading || !checked.ok) return;
    setLoading(true);
    try {
      const ok = await onSubmit(requestId, collectAnswers(checked.spec, store));
      if (!ok) setLoading(false);
    } catch {
      // intentionally not logged: the parent callback owns the user-facing error; keep the dialog retryable.
      setLoading(false);
    }
  };

  // X and Escape hide locally, as QuestionDialog does. Suppressed while a submit or
  // cancel is in flight so an in-flight answer is never double-resolved.
  const handleHide = () => {
    if (loading) return;
    onHide(requestId);
  };

  const handleCancel = async () => {
    if (loading) return;
    setLoading(true);
    try {
      const ok = await onCancel(requestId);
      if (!ok) setLoading(false);
    } catch {
      // intentionally not logged: the parent callback owns the user-facing error; keep the dialog retryable.
      setLoading(false);
    }
  };

  return (
    <ScopedDialog container={container} open={open} onOpenChange={(isOpen) => !isOpen && handleHide()}>
      <ScopedDialogContent
        className="sm:max-w-lg bg-card border-border flex flex-col overflow-hidden"
        onInteractOutside={(e) => e.preventDefault()}
      >
        <ScopedDialogHeader className="shrink-0">
          <ScopedDialogTitle className="flex items-center gap-2 text-foreground">
            <HelpCircle className="w-5 h-5 text-blue-400" />
            {question.header || "Form"}
          </ScopedDialogTitle>
        </ScopedDialogHeader>

        <div className="flex-1 min-h-0 overflow-y-auto overflow-x-clip">
          <AskContextPreview context={context} />
          <GenUIView
            spec={question.spec}
            mode="ask"
            store={store}
            onSubmit={() => void handleSubmit()}
          />
        </div>

        {question.hook && (
          <p data-testid="genui-hook-notice" className="shrink-0 pt-2 text-xs text-muted-foreground">
            Submitting runs your configured answer hook &quot;{question.hook}&quot; with these answers.
          </p>
        )}

        <div className="flex shrink-0 justify-end gap-2 pt-2">
          <Button type="button" variant="ghost" onClick={() => void handleCancel()} disabled={loading}>
            Don&apos;t answer
          </Button>
          <Button
            type="button"
            onClick={() => void handleSubmit()}
            disabled={loading || !checked.ok}
            data-dialog-default-action
          >
            <Send className="w-4 h-4 mr-2" />
            {question.submit_label || "Submit"}
          </Button>
        </div>
      </ScopedDialogContent>
    </ScopedDialog>
  );
}
