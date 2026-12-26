package agent

import (
	"strings"
	"testing"
)

// A retained tail message keeps the Usage it carried BEFORE compaction. That
// reading describes the pre-compaction prompt size (here 150000 tokens), not
// the spliced transcript. The post-compaction estimate must not inherit it.
func TestCompactedEstimateIgnoresPreCompactionUsage(t *testing.T) {
	const staleTotal = int64(150000)

	client := &scriptedCaptureClient{Responses: []string{validSummaryText("summary")}}
	a := &Agent{client: client}

	rt := compactRuntime{
		Enabled:               true,
		KeepRecentTurns:       1,
		KeepRecentTokens:      4000,
		SummaryTimeoutSeconds: 5,
		SummaryMaxRetries:     0,
		MaxSummaryInputTokens: 50000,
	}
	stale := staleTotal
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "original ask"},
		{Role: "assistant", Content: "did work"},
		{Role: "assistant", ToolCalls: []ToolCall{tcCall("call1", "read")}},
		{Role: "tool", ToolID: "call1", Content: strings.Repeat("o", 3000)},
		{Role: "assistant", Content: "done1"},
		{Role: "user", Content: "recent tail"},
		{Role: "assistant", Content: "tail response", Usage: &TokenUsage{TotalTokens: &stale}},
	}

	res := a.runCompact(msgs, rt, "", false)
	if !res.OK {
		t.Fatalf("runCompact failed: %#v", res)
	}

	// Rebuild the spliced transcript the same way runCompact does, with every
	// Usage cleared: this is the pure heuristic the estimate must equal.
	spliced := make([]Message, 0, len(msgs))
	spliced = append(spliced, msgs[:res.ReplaceFrom]...)
	spliced = append(spliced, res.Summary)
	spliced = append(spliced, msgs[res.ReplaceTo:]...)
	for i := range spliced {
		spliced[i].Usage = nil
	}
	want := messagesTokens(spliced, a.CharsPerToken())

	got := a.CompactedContextTokens()
	if got >= staleTotal {
		t.Fatalf("CompactedContextTokens = %d, stale pre-compaction Usage %d leaked into the post-compaction estimate", got, staleTotal)
	}
	if got != int64(want) {
		t.Fatalf("CompactedContextTokens = %d, want heuristic %d over the spliced transcript", got, want)
	}
	if msgs[len(msgs)-1].Usage == nil {
		t.Fatalf("runCompact mutated the caller's tail Usage; it must only clear Usage on its copies")
	}
}
