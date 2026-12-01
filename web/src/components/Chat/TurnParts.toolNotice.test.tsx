import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ChatDisplayTestProvider } from "./chatDisplayTestUtils";
import { MessageNoticeBlock } from "./TurnParts";

const TOOL_NOTICE = [
  "Claude Code tools:",
  '✓ Bash description="Run tests" command="go test ./..."',
  '✗ Edit file_path="a.go"',
  "→ Read file_path=\"b.go\"",
].join("\n");

describe("MessageNoticeBlock", () => {
  it("renders Claude Code tool rows inline when the activity-notices policy is expanded", () => {
    render(
      <ChatDisplayTestProvider preset="full">
        <MessageNoticeBlock text={TOOL_NOTICE} groupKey="msg:0:notice" />
      </ChatDisplayTestProvider>,
    );
    expect(screen.queryByRole("button", { name: /activity notices/ })).not.toBeInTheDocument();
    expect(screen.getByText('✓ Bash description="Run tests" command="go test ./..."')).toBeInTheDocument();
    expect(screen.getByText('✗ Edit file_path="a.go"')).toBeInTheDocument();
    expect(screen.getByText('→ Read file_path="b.go"')).toBeInTheDocument();
  });

  it("collapses Claude Code tool rows into one group when the policy is collapsed", () => {
    render(
      <ChatDisplayTestProvider overrides={{ activity_notices: "collapsed" }}>
        <MessageNoticeBlock text={TOOL_NOTICE} groupKey="msg:0:notice" />
      </ChatDisplayTestProvider>,
    );
    expect(screen.getByText("3 activity notices")).toBeInTheDocument();
    expect(screen.queryByText(/^✓ Bash/)).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /3 activity notices/ }));
    expect(screen.getByText('✓ Bash description="Run tests" command="go test ./..."')).toBeInTheDocument();
    expect(screen.getByText('✗ Edit file_path="a.go"')).toBeInTheDocument();
    expect(screen.getByText('→ Read file_path="b.go"')).toBeInTheDocument();
  });

  it("renders nothing for a header with no rows", () => {
    const { container } = render(
      <ChatDisplayTestProvider>
        <MessageNoticeBlock text={"Claude Code tools:\n"} groupKey="msg:2:notice" />
      </ChatDisplayTestProvider>,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("keeps any other notice as one line", () => {
    render(
      <ChatDisplayTestProvider>
        <MessageNoticeBlock text="Discovered: 2 skills" groupKey="msg:1:notice" />
      </ChatDisplayTestProvider>,
    );
    expect(screen.getByText("Discovered: 2 skills")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /activity notices/ })).not.toBeInTheDocument();
  });
});
