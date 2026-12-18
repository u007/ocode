package agent

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/u007/ocode/internal/tool"
)

// A ui ask is a pending ask like a question: the advisor and goal gates must hold
// while the form is open, so the loop never steps past an unanswered dialog.
func TestUIAskCountsAsPendingForAdvisorAndGate(t *testing.T) {
	content, err := tool.UIAskTool{}.Execute(json.RawMessage(`{"spec":{"root":"r","elements":{"r":{"type":"Text"}}},"title":"Form"}`))
	if err != nil {
		t.Fatalf("ui_ask Execute: %v", err)
	}
	msgs := []Message{
		{Role: "user", Content: "fill the form"},
		{Role: "tool", ToolID: "ui-1", Content: content},
	}
	if !messagesHavePendingAsk(msgs) {
		t.Fatal("an open ui form is not treated as a pending ask; the advisor/goal gates would step past it")
	}
	answered := append(msgs, Message{Role: "assistant", Content: "thanks"})
	if messagesHavePendingAsk(answered) {
		t.Fatal("a turn after the form still reads as pending")
	}
}

// ui_render and ui_ask are the main agent's alone: a sub-agent has no dialog to own.
func TestUIToolsAreMainAgentOnlyAndExcludedFromBtw(t *testing.T) {
	for _, name := range []string{"ui_render", "ui_ask"} {
		if !mainAgentOnlyTools[name] {
			t.Errorf("%s is not in mainAgentOnlyTools; sub-agents could reach it", name)
		}
		if !slices.Contains(BtwExcludedTools, name) {
			t.Errorf("%s is not in BtwExcludedTools; /btw could reach it", name)
		}
	}
}
