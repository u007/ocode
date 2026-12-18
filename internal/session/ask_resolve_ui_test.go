package session

import (
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

// An answered ui ask holds tool.UIAnswerHookRunningResult while its answer hook
// runs. That interim text is plain prose: it must round-trip through the sqlite
// store, load as a completed tool result and never as a pending ask, and then be
// replaced by the final result without a transcript conflict.
func TestRewriteAskResultUIHookInterimRoundTrips(t *testing.T) {
	projectRoot, sessionsDir := isolatedProjectRoot(t)
	id := "ses_ui-hook-interim"
	if err := SaveForDir(projectRoot, id, "", askTranscript(tool.SentinelQuestionPrompt+"\n[]"), nil); err != nil {
		t.Fatalf("seed: %v", err)
	}

	interim := agent.Message{Role: "tool", ToolID: "call_1", Content: tool.UIAnswerHookRunningResult}
	if err := RewriteAskResultForDir(projectRoot, id, 2, interim); err != nil {
		t.Fatalf("rewrite sentinel to the interim hook result: %v", err)
	}
	assertContents(t, readStoredContents(t, sessionsDir, id), "do it", "", tool.UIAnswerHookRunningResult)

	// Load through the public path: the interim row and the assistant tool call
	// that owns it must both survive, and the row must not read as a pending ask.
	// The stored row is still the interim text (asserted above). The load shows
	// the lost text instead, because a load means nothing will ever replace the
	// interim row (recoverStrandedUIAnswers); the row stays a completed result.
	loaded, err := LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("LoadForDir: %v", err)
	}
	if len(loaded.Messages) != 3 {
		t.Fatalf("loaded %d messages, want 3: the interim row or its tool call was dropped", len(loaded.Messages))
	}
	row := loaded.Messages[2]
	if row.ToolID != "call_1" || row.Content != tool.UIAnswerHookLostResult {
		t.Fatalf("loaded row = %+v, want the lost hook result for call_1", row)
	}
	if tool.UnansweredAsk(row.Content) {
		t.Fatal("the interim hook result loads as a pending ask; a dialog would reopen on reload")
	}

	// The final {answers, hook} result replaces the interim row.
	final := `{"answers":{"/form/name":"Ann"},"hook":{"ok":true,"output":"saved"}}`
	if err := RewriteAskResultForDir(projectRoot, id, 2, agent.Message{Role: "tool", ToolID: "call_1", Content: final}); err != nil {
		t.Fatalf("rewrite interim to the final result: %v", err)
	}
	assertContents(t, readStoredContents(t, sessionsDir, id), "do it", "", final)

	// The final row is neither a sentinel nor interim, so it can no longer be
	// rewritten: a second answer cannot overwrite a recorded result.
	if err := RewriteAskResultForDir(projectRoot, id, 2, agent.Message{Role: "tool", ToolID: "call_1", Content: "again"}); err == nil {
		t.Fatal("expected a recorded final result to refuse a second rewrite")
	}

	continued := append(askTranscript(final), agent.Message{Role: "assistant", Content: "done"})
	if err := SaveForDir(projectRoot, id, "", continued, nil); err != nil {
		t.Fatalf("continuation save after the final result: %v", err)
	}
	assertContents(t, readStoredContents(t, sessionsDir, id), "do it", "", final, "done")
}
