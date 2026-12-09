package agent

import (
	"math"
	"testing"
)

// A side-path message (sub-agent, advisor, compaction) from an OpenAI-shape
// provider reports cache reads INSIDE prompt_tokens. They must be billed once,
// at the cache-read rate, and reported apart from fresh input.
func TestRecordSideUsageFromMessage_BillsCachedPromptOnce(t *testing.T) {
	const model = "deepseek-v4-flash"
	prompt, completion, cacheRead := int64(1_000_000), int64(1_000), int64(990_000)
	msg := &Message{Model: model, Usage: &TokenUsage{
		PromptTokens:            &prompt,
		CompletionTokens:        &completion,
		CacheReadTokens:         &cacheRead,
		PromptIncludesCacheRead: true,
	}}
	want := msg.Usage.Spend(model)
	if want == nil {
		t.Fatalf("no pricing for %s", model)
	}

	var gotPrompt, gotRead int64
	var gotSpend *float64
	a := &Agent{}
	a.OnSideUsage = func(pt, _, crt, _ int64, spend *float64) {
		gotPrompt, gotRead, gotSpend = pt, crt, spend
	}
	a.RecordSideUsageFromMessage(msg)

	if gotSpend == nil || math.Abs(*gotSpend-*want) > 1e-9 {
		t.Fatalf("spend = %v, want %v (cache reads billed once)", gotSpend, *want)
	}
	if gotPrompt != prompt-cacheRead {
		t.Fatalf("prompt tokens = %d, want %d (cache reads excluded)", gotPrompt, prompt-cacheRead)
	}
	if gotRead != cacheRead {
		t.Fatalf("cache read tokens = %d, want %d", gotRead, cacheRead)
	}
}
