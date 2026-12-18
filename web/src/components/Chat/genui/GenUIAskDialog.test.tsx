import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import GenUIAskDialog from "./GenUIAskDialog";
import type { QuestionPrompt } from "@/api/types";

/** Mirrors production: the dialog portals into the session's chat surface. */
function Scoped(props: Omit<Parameters<typeof GenUIAskDialog>[0], "container">) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null);
  return (
    <div ref={setContainer} data-testid="chat-surface">
      <GenUIAskDialog {...props} container={container} />
    </div>
  );
}

const form: QuestionPrompt = {
  header: "Book a room",
  question: "",
  options: [],
  kind: "ui",
  submit_label: "Save answers",
  hook: "book",
  spec: {
    root: "root",
    elements: {
      root: { type: "Stack", props: {}, children: ["name", "agree", "send"] },
      name: { type: "TextField", props: { label: "Guest name", value: { $bindState: "/form/name" } }, children: [] },
      agree: { type: "Checkbox", props: { label: "I agree", checked: { $bindState: "/agree" } }, children: [] },
      send: { type: "Button", props: { label: "Send" }, on: { press: { action: "submit" } }, children: [] },
    },
    state: { form: { name: "" }, agree: false },
  },
};

function renderAsk(overrides: Partial<Parameters<typeof GenUIAskDialog>[0]> = {}, question: QuestionPrompt = form) {
  const onSubmit = vi.fn(async (_requestId: string, _answers: Record<string, unknown>) => true);
  const onHide = vi.fn();
  const onCancel = vi.fn(async () => true);
  render(
    <Scoped
      open={true}
      requestId="req-1"
      question={question}
      onSubmit={onSubmit}
      onHide={onHide}
      onCancel={onCancel}
      {...overrides}
    />,
  );
  return { onSubmit, onHide, onCancel };
}

describe("GenUIAskDialog", () => {
  it("submits the live state as answers keyed by $bindState pointer", async () => {
    const { onSubmit } = renderAsk();
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Ada" } });
    fireEvent.click(screen.getByRole("checkbox"));
    fireEvent.click(screen.getByRole("button", { name: "Save answers" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(onSubmit).toHaveBeenCalledWith("req-1", {
      "/agree": true,
      "/form": { name: "Ada" },
      "/form/name": "Ada",
    });
  });

  it("submits when the spec's own submit action fires", async () => {
    const { onSubmit } = renderAsk();
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Grace" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(onSubmit.mock.calls[0][1]).toMatchObject({ "/form/name": "Grace" });
  });

  it("Don't answer dismisses the ask on the server", async () => {
    const { onCancel, onSubmit } = renderAsk();
    fireEvent.click(screen.getByRole("button", { name: "Don't answer" }));
    await waitFor(() => expect(onCancel).toHaveBeenCalledWith("req-1"));
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("renders an error card with the reason and disables submit for an invalid spec", () => {
    const broken: QuestionPrompt = {
      ...form,
      spec: { root: "t", elements: { t: { type: "Table", props: {} } } },
    };
    const { onSubmit } = renderAsk({}, broken);
    expect(screen.getByRole("alert").textContent).toMatch(/Could not show this UI/);
    expect(screen.getByRole("button", { name: "Save answers" })).toBeDisabled();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("names the configured hook next to Submit", () => {
    renderAsk();
    const notice = screen.getByTestId("genui-hook-notice");
    expect(notice.textContent).toContain('"book"');
  });

  it("shows no hook notice when the ask names no hook", () => {
    renderAsk({}, { ...form, hook: undefined });
    expect(screen.queryByTestId("genui-hook-notice")).toBeNull();
  });
});

describe("GenUIAskDialog form state lifetime", () => {
  function ask(requestId: string, question: QuestionPrompt, onSubmit: (r: string, a: Record<string, unknown>) => Promise<boolean>) {
    return (
      <Scoped
        open={true}
        requestId={requestId}
        question={question}
        onSubmit={onSubmit}
        onHide={vi.fn()}
        onCancel={vi.fn(async () => true)}
      />
    );
  }

  it("keeps typed text when the same ask re-renders with a new but equal spec object", async () => {
    const onSubmit = vi.fn(async (_requestId: string, _answers: Record<string, unknown>) => true);
    const view = render(ask("req-1", form, onSubmit));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Ada" } });
    // A transcript re-parse hands the dialog a fresh object with identical content.
    view.rerender(ask("req-1", JSON.parse(JSON.stringify(form)) as QuestionPrompt, onSubmit));
    expect(screen.getByRole("textbox")).toHaveValue("Ada");
    fireEvent.click(screen.getByRole("button", { name: "Save answers" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(onSubmit.mock.calls[0][1]).toMatchObject({ "/form/name": "Ada" });
  });

  it("starts a fresh form when the request id changes", () => {
    const onSubmit = vi.fn(async (_requestId: string, _answers: Record<string, unknown>) => true);
    const view = render(ask("req-1", form, onSubmit));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Ada" } });
    view.rerender(ask("req-2", form, onSubmit));
    expect(screen.getByRole("textbox")).toHaveValue("");
  });
});
