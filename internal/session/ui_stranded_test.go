package session

import (
	"os"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

// strandedUIMessages is a transcript whose ui form was submitted and whose hook
// result was never recorded: the row still holds the interim text.
func strandedUIMessages() []agent.Message {
	call := agent.ToolCall{ID: "ui-stranded", Type: "function"}
	call.Function.Name = "ui_ask"
	call.Function.Arguments = `{}`
	return []agent.Message{
		{Role: "user", Content: "fill the form"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{call}},
		{Role: "tool", ToolID: "ui-stranded", Content: tool.UIAnswerHookRunningResult},
	}
}

// TestLoadRecoversStrandedUIAnswer: after a restart the interim row must not read
// "the result follows" forever. The loaded transcript shows the lost text, and
// the tool call still has its (now terminal) result, so it is not dropped.
func TestLoadRecoversStrandedUIAnswer(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	os.Chdir(tmpDir)

	if err := Save("session-ui-stranded", "", strandedUIMessages(), nil); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	sess, err := Load("session-ui-stranded")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(sess.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d: %#v", len(sess.Messages), sess.Messages)
	}
	got := sess.Messages[2]
	if got.Role != "tool" || got.ToolID != "ui-stranded" {
		t.Fatalf("tool row lost its identity: %#v", got)
	}
	if tool.UIAnswerHookRunning(got.Content) || got.Content != tool.UIAnswerHookLostResult {
		t.Fatalf("stranded row = %q, want the lost-result text", got.Content)
	}
	if len(sess.Messages[1].ToolCalls) != 1 {
		t.Fatalf("the ui tool call lost its result pairing: %#v", sess.Messages[1].ToolCalls)
	}
}

// TestStrandedUIAnswerSavesWithoutConflict: a loaded session that was recovered
// is saved again with a new turn appended. The base row differs from what is
// stored (interim on disk, lost in memory) and must not read as a divergence.
func TestStrandedUIAnswerSavesWithoutConflict(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	os.Chdir(tmpDir)

	if err := Save("session-ui-resave", "", strandedUIMessages(), nil); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	sess, err := Load("session-ui-resave")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	next := append(append([]agent.Message(nil), sess.Messages...), agent.Message{Role: "user", Content: "next turn"})
	if err := Save("session-ui-resave", "", next, nil); err != nil {
		t.Fatalf("Save after recovery failed: %v", err)
	}
	reloaded, err := Load("session-ui-resave")
	if err != nil {
		t.Fatalf("Load after re-save failed: %v", err)
	}
	if len(reloaded.Messages) != 4 || reloaded.Messages[3].Content != "next turn" {
		t.Fatalf("re-saved transcript = %#v, want the new turn appended", reloaded.Messages)
	}
	if reloaded.Messages[2].Content != tool.UIAnswerHookLostResult {
		t.Fatalf("base row = %q after re-save", reloaded.Messages[2].Content)
	}
}

// TestRecoverStrandedUIAnswersCopiesOnlyWhenChanged: the input slice is not
// written to, and a transcript with no stranded row comes back as the same slice.
func TestRecoverStrandedUIAnswersCopiesOnlyWhenChanged(t *testing.T) {
	msgs := strandedUIMessages()
	out := recoverStrandedUIAnswers(msgs)
	if msgs[2].Content != tool.UIAnswerHookRunningResult {
		t.Fatalf("input row was rewritten in place: %q", msgs[2].Content)
	}
	if out[2].Content != tool.UIAnswerHookLostResult {
		t.Fatalf("output row = %q, want the lost-result text", out[2].Content)
	}

	plain := []agent.Message{{Role: "user", Content: "hi"}}
	if got := recoverStrandedUIAnswers(plain); &got[0] != &plain[0] {
		t.Fatal("a transcript with no stranded row must be returned as-is, not copied")
	}
}

// TestSameMessageTreatsInterimAndLostAsOneRow pins the identity rule the save
// path relies on: interim and lost text for the same tool call are one unresolved
// row, but a different tool call, or a different kind of tool result, is not.
func TestSameMessageTreatsInterimAndLostAsOneRow(t *testing.T) {
	interim := agent.Message{Role: "tool", ToolID: "ui-1", Content: tool.UIAnswerHookRunningResult}
	lost := agent.Message{Role: "tool", ToolID: "ui-1", Content: tool.UIAnswerHookLostResult}
	if !sameMessage(interim, lost) {
		t.Fatal("interim and lost rows for one tool call must compare equal")
	}
	if sameMessage(interim, agent.Message{Role: "tool", ToolID: "ui-2", Content: tool.UIAnswerHookLostResult}) {
		t.Fatal("rows for different tool calls must not compare equal")
	}
	if sameMessage(interim, agent.Message{Role: "tool", ToolID: "ui-1", Content: "a different result"}) {
		t.Fatal("a different tool result must not compare equal to the interim row")
	}
}
