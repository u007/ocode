import { describe, expect, it } from "vitest";
import type { Message } from "@/api/types";
import { extractPendingFromMessages, parseQuestionFromMessage } from "@/stores/chatStore";

// The sentinel a ui_ask writes: the question tool's JSON array, one element of
// kind "ui", then the waiting marker (tool.UIAskTool.Execute).
const uiSentinel = [
  "QUESTION_PROMPT:",
  JSON.stringify([
    {
      kind: "ui",
      header: "Book a room",
      options: [],
      spec: { root: "t", elements: { t: { type: "Text", props: { text: "hi" }, children: [] } } },
      hook: "book",
    },
  ]),
  "",
  "WAITING_FOR_USER_RESPONSE",
].join("\n");

const toolMsg = (content: string): Message =>
  ({ role: "tool", content, tool_call_id: "call-ui-1" }) as unknown as Message;

describe("pending ui_ask reload", () => {
  it("keeps a kind ui element as the pending question, so the GenUI dialog can open", () => {
    const pending = extractPendingFromMessages([toolMsg(uiSentinel)]).pendingQuestion;
    expect(pending).not.toBeNull();
    expect(pending?.request_id).toBe("call-ui-1");
    expect(pending?.questions[0].kind).toBe("ui");
    expect(pending?.questions[0].hook).toBe("book");
  });

  it("parseQuestionFromMessage returns the ui element, not null", () => {
    expect(parseQuestionFromMessage(toolMsg(uiSentinel))?.questions[0].kind).toBe("ui");
  });
});
