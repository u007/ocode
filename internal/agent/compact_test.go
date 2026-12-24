package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

func tcCall(id, name string) ToolCall {
	tc := ToolCall{ID: id, Type: "function"}
	tc.Function.Name = name
	tc.Function.Arguments = "{}"
	return tc
}

// safeCut should never split an assistant{ToolCalls} from its matching tool
// reply: cuts that would orphan a tool message must move backward.
func TestSafeCutRespectsToolPairs(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "ask"},
		{Role: "assistant", ToolCalls: []ToolCall{tcCall("call1", "read")}},
		{Role: "tool", ToolID: "call1", Content: "result1"},
		{Role: "assistant", Content: "done"},
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "ok"},
	}

	// Cut between assistant{ToolCalls} and tool reply is unsafe — should move down.
	got := safeCut(msgs, 3)
	if got >= 3 {
		t.Fatalf("safeCut(3) returned %d, expected < 3 (must include assistant{call1} when its tool result is in suffix)", got)
	}
	if got > 2 {
		t.Fatalf("safeCut(3) returned %d, expected ≤ 2", got)
	}

	// Cut at clean boundary (between assistant{done} and user{next}) is safe.
	got = safeCut(msgs, 5)
	if got != 5 {
		t.Fatalf("safeCut(5) returned %d, expected 5 (clean turn boundary)", got)
	}
}

func TestSafeCutReverseDirection(t *testing.T) {
	// Test that safeCut also walks back when an assistant with tool_calls in
	// the suffix is missing its matching tool result (the reverse of the
	// existing check which guards against orphaned tool results).

	t.Run("orphaned_result_in_suffix", func(t *testing.T) {
		// Cut between assistant(call2) and its tool result: the tool result
		// in the suffix has no matching assistant — must walk back.
		msgs := []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "ask"},
			{Role: "assistant", ToolCalls: []ToolCall{tcCall("call1", "read")}},
			{Role: "tool", ToolID: "call1", Content: "result1"},
			{Role: "assistant", Content: "done"},
			{Role: "user", Content: "followup"},
			{Role: "assistant", ToolCalls: []ToolCall{tcCall("call2", "write")}},
			{Role: "tool", ToolID: "call2", Content: "result2"},
			{Role: "assistant", Content: "finished"},
		}
		// Cut between assistant(call2) and tool(call2) — tool result orphaned in suffix.
		got := safeCut(msgs, 7)
		if got == 7 {
			t.Errorf("safeCut(7) = %d, must not equal 7 (would orphan tool result call2 in suffix)", got)
		}
		// Clean cut after the full pair is safe.
		got = safeCut(msgs, 8)
		if got != 8 {
			t.Errorf("safeCut(8) = %d, want 8 (clean boundary after tool pair)", got)
		}
	})

	t.Run("orphaned_call_in_suffix", func(t *testing.T) {
		// Cut between tool(call1) and user: the assistant(call1) in the
		// suffix has no matching tool result — must walk back.
		msgs := []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "ask"},
			{Role: "assistant", ToolCalls: []ToolCall{tcCall("call1", "read")}},
			{Role: "tool", ToolID: "call1", Content: "result1"},
			{Role: "user", Content: "next"},
		}
		// Cut at index 4 (the user "next"): suffix = [user(next)]
		// No tool pairs in suffix → safe. Assistant(call1) with its result
		// are both in the prefix, which is fine.
		got := safeCut(msgs, 4)
		if got != 4 {
			t.Errorf("safeCut(4) = %d, want 4 (no tool pairs in suffix)", got)
		}
	})

	t.Run("orphaned_call_in_suffix_requires_walkback", func(t *testing.T) {
		// Assistant(call2) has no matching tool result in the conversation.
		// The cut at the user boundary would put assistant(call2) in the
		// suffix without its result — must walk back to exclude it.
		msgs := []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "ask"},
			{Role: "assistant", ToolCalls: []ToolCall{tcCall("call1", "read")}},
			{Role: "tool", ToolID: "call1", Content: "result1"},
			{Role: "assistant", Content: "done"},
			{Role: "user", Content: "followup"},
			{Role: "assistant", ToolCalls: []ToolCall{tcCall("call2", "write")}},
			// No tool result for call2!
		}
		// findTurnBoundary(1) would give index 5 (user "followup").
		// safeCut(5): suffix=[user(followup), assistant(call2)]
		//   suffixCallIDs = {"call2"}, suffixResultIDs = {}
		//   Reverse check: "call2" not in suffixResultIDs → unsafe!
		got := safeCut(msgs, 5)
		if got == 5 {
			t.Errorf("safeCut(5) = %d, must not equal 5 (would orphan assistant tool_call call2 in suffix)", got)
		}
		if got > 5 {
			t.Errorf("safeCut(5) = %d, must not exceed 5 (cut beyond len would be invalid)", got)
		}
	})
}

func TestSafeCutNoToolCalls(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
		{Role: "user", Content: "c"},
	}
	for _, cut := range []int{0, 1, 2, 3, 4} {
		if got := safeCut(msgs, cut); got != cut {
			t.Errorf("safeCut(%d) returned %d, expected %d (no tool pairs to protect)", cut, got, cut)
		}
	}
}

func TestFindTurnBoundary(t *testing.T) {
	msgs := []Message{
		{Role: "system"},
		{Role: "user", Content: "u1"},    // 1
		{Role: "assistant", Content: ""}, // 2
		{Role: "user", Content: "u2"},    // 3
		{Role: "assistant", Content: ""}, // 4
		{Role: "user", Content: "u3"},    // 5
		{Role: "assistant", Content: ""}, // 6
	}
	if got := findTurnBoundary(msgs, 1); got != 5 {
		t.Errorf("findTurnBoundary(1) = %d, want 5", got)
	}
	if got := findTurnBoundary(msgs, 2); got != 3 {
		t.Errorf("findTurnBoundary(2) = %d, want 3", got)
	}
	if got := findTurnBoundary(msgs, 5); got != 0 {
		t.Errorf("findTurnBoundary(5) = %d, want 0 (only 3 user turns exist)", got)
	}
}

func TestFindPrefixEnd(t *testing.T) {
	cases := []struct {
		name string
		msgs []Message
		want int
	}{
		{"only system", []Message{{Role: "system"}}, 1},
		{"system then user", []Message{{Role: "system"}, {Role: "user"}}, 2},
		{"system+system+user", []Message{{Role: "system"}, {Role: "system"}, {Role: "user"}}, 3},
		{"no system, starts with user", []Message{{Role: "user"}}, 1},
		{"no system, starts with assistant", []Message{{Role: "assistant"}}, 0},
		{"empty", nil, 0},
		{"base systems then compaction summary", []Message{
			{Role: "system", Content: "base-prompt-1"},
			{Role: "system", Content: "base-prompt-2"},
			{Role: "system", Content: compactionSummaryMarker + "\nsome summary"},
			{Role: "user", Content: "hello"},
		}, 2},
		{"compaction summary at start", []Message{
			{Role: "system", Content: compactionSummaryMarker + "\nsome summary"},
			{Role: "user", Content: "hello"},
		}, 0},
	}
	for _, c := range cases {
		if got := findPrefixEnd(c.msgs); got != c.want {
			t.Errorf("%s: findPrefixEnd = %d, want %d", c.name, got, c.want)
		}
	}
}

type fakeCompactClient struct{}

func (fakeCompactClient) Chat(messages []Message, tools []map[string]interface{}) (*Message, error) {
	return &Message{Role: "assistant", Content: "compressed summary"}, nil
}

func (fakeCompactClient) GetProvider() string { return "" }

func (fakeCompactClient) GetModel() string { return "fake-compact-model" }

func TestForceCompactAsyncIgnoresDisabledAutoCompaction(t *testing.T) {
	cfg := &config.Config{}
	cfg.Ocode.Compact.Enabled = false
	cfg.Ocode.Compact.KeepRecentTurns = 3
	cfg.Ocode.Compact.MinMessages = 1
	cfg.Ocode.Compact.SummaryTimeoutSeconds = 1
	cfg.Ocode.Compact.SummaryMaxRetries = 0
	cfg.Ocode.Compact.MaxSummaryInputTokens = 1000

	a := newTestAgent(fakeCompactClient{}, nil, cfg, nil)
	results := make(chan CompactResult, 1)
	a.OnCompact = func(res CompactResult) {
		results <- res
	}

	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "u2"},
		{Role: "assistant", Content: "a2"},
		{Role: "user", Content: "u3"},
		{Role: "assistant", Content: "a3"},
		{Role: "user", Content: "u4"},
		{Role: "assistant", Content: "a4"},
	}

	if !a.CompactAsync(msgs, "") {
		t.Fatal("expected manual compaction to start even when auto compaction is disabled")
	}

	select {
	case res := <-results:
		if !res.OK {
			t.Fatalf("expected compaction to succeed, got result: %+v", res)
		}
		if res.ReplaceTo <= res.ReplaceFrom {
			t.Fatalf("expected a positive splice range, got from=%d to=%d", res.ReplaceFrom, res.ReplaceTo)
		}
		if res.Summary.Role != "system" {
			t.Fatalf("expected summary role system, got %q", res.Summary.Role)
		}
		if !strings.Contains(res.Summary.Content, compactionSummaryMarker) {
			t.Fatalf("expected summary marker in content, got %q", res.Summary.Content)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for manual compaction result")
	}
}

func TestBuildSummaryPromptIncludesToolInfo(t *testing.T) {
	middle := []Message{
		{Role: "user", Content: "edit foo.go"},
		{Role: "assistant", ToolCalls: []ToolCall{tcCall("c1", "edit_file")}},
		{Role: "tool", ToolID: "c1", Content: "wrote 12 lines"},
		{Role: "assistant", Content: "done"},
	}
	prompt, dropped := buildSummaryPrompt(middle, 50000, "", "")
	if dropped != 0 {
		t.Errorf("did not expect drops; got %d", dropped)
	}
	if !strings.Contains(prompt, "tool_call edit_file") {
		t.Errorf("prompt missing tool_call info: %s", prompt)
	}
	if !strings.Contains(prompt, "tool_result") {
		t.Errorf("prompt missing tool_result info: %s", prompt)
	}
	if !strings.Contains(prompt, "edit foo.go") {
		t.Errorf("prompt missing user content")
	}
}

func TestBuildSummaryPromptDropsOldestWhenOverCap(t *testing.T) {
	long := strings.Repeat("x", 8000)
	middle := []Message{
		{Role: "user", Content: long},
		{Role: "user", Content: long},
		{Role: "user", Content: long},
		{Role: "user", Content: "keepme"},
	}
	// maxInputTokens=1000 → maxChars=4000, so most fragments must be dropped.
	prompt, dropped := buildSummaryPrompt(middle, 1000, "", "")
	if dropped == 0 {
		t.Errorf("expected drops; got 0")
	}
	if !strings.Contains(prompt, "keepme") {
		t.Errorf("most recent message must always be kept")
	}
}

func TestShouldCompactRespectsMinMessages(t *testing.T) {
	rt := compactRuntime{
		Enabled:        true,
		TokenThreshold: 0.5,
		MinMessages:    8,
		WindowTokens:   100,
	}
	short := []Message{{Role: "user", Content: strings.Repeat("x", 1000)}}
	if need, _ := shouldCompact(short, rt); need {
		t.Errorf("should not compact when below MinMessages floor")
	}
}

func TestShouldCompactUsesUsageOverEstimate(t *testing.T) {
	rt := compactRuntime{
		Enabled:        true,
		TokenThreshold: 0.5,
		MinMessages:    2,
		WindowTokens:   1000,
	}
	tokens := int64(800)
	msgs := []Message{
		{Role: "user", Content: "x"},
		{Role: "assistant", Content: "y", Usage: &TokenUsage{PromptTokens: &tokens}},
	}
	need, used := shouldCompact(msgs, rt)
	if !need {
		t.Errorf("expected compaction: used=%d, threshold=%d", used, int(float64(rt.WindowTokens)*rt.TokenThreshold))
	}
	if used != 800 {
		t.Errorf("used tokens=%d, want 800 (from Usage, not estimate)", used)
	}
}

// TestCompactTriggerLimitPicksSmallerOfAbsoluteAndPercentage pins the
// "whichever is reached first" auto-compaction rule: min(max_input_tokens,
// token_threshold * model window).
func TestCompactTriggerLimitPicksSmallerOfAbsoluteAndPercentage(t *testing.T) {
	cases := []struct {
		name           string
		window         int
		threshold      float64
		maxInputTokens int
		want           int
	}{
		{"percentage wins on 200k window", 200_000, 0.8, 400_000, 160_000},
		{"absolute wins on 1m window", 1_000_000, 0.8, 400_000, 400_000},
		{"no absolute cap", 200_000, 0.8, 0, 160_000},
		{"unknown window falls back to 100k", 0, 0.8, 400_000, 80_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := compactRuntime{
				Enabled:        true,
				TokenThreshold: tc.threshold,
				MaxInputTokens: tc.maxInputTokens,
				WindowTokens:   tc.window,
				MinMessages:    1,
			}
			if got := compactTriggerLimit(rt); got != tc.want {
				t.Fatalf("compactTriggerLimit = %d, want %d", got, tc.want)
			}
			tokens := int64(tc.want - 1)
			msgs := []Message{
				{Role: "user", Content: "x"},
				{Role: "assistant", Content: "y", Usage: &TokenUsage{PromptTokens: &tokens}},
			}
			if need, used := shouldCompact(msgs, rt); need {
				t.Fatalf("should not compact at %d < limit %d (used=%d)", tc.want-1, tc.want, used)
			}
			tokens = int64(tc.want)
			if need, used := shouldCompact(msgs, rt); !need {
				t.Fatalf("should compact at %d >= limit %d (used=%d)", tc.want, tc.want, used)
			}
		})
	}
}

func TestResolveCompactRuntimeDefaults(t *testing.T) {
	cfg := &config.Config{}
	cfg.Ocode.Compact.Enabled = true
	a := newTestAgent(fakeCompactClient{}, nil, cfg, nil)
	rt := a.resolveCompactRuntime(false)
	if rt.TokenThreshold != 0.80 {
		t.Errorf("default TokenThreshold = %v, want 0.80", rt.TokenThreshold)
	}
	if rt.MaxInputTokens != 400000 {
		t.Errorf("default MaxInputTokens = %d, want 400000", rt.MaxInputTokens)
	}
	if got := compactTriggerLimit(rt); got != 80_000 {
		t.Errorf("default limit with unknown window = %d, want 80000", got)
	}
}

func TestShouldCompactDisabled(t *testing.T) {
	rt := compactRuntime{Enabled: false}
	msgs := []Message{
		{Role: "user", Content: strings.Repeat("x", 100000)},
	}
	if need, _ := shouldCompact(msgs, rt); need {
		t.Errorf("should not compact when disabled")
	}
}

// TestTokenEstimateHandlesExtendedThinking verifies that reasoning content
// is counted at a higher rate (2 chars/token) than regular text (4 chars/token).
// This documents the per-provider tokenization difference.
func TestTokenEstimateHandlesExtendedThinking(t *testing.T) {
	// Message with only reasoning content (e.g., extended thinking before response)
	m := Message{
		Role:             "assistant",
		Content:          "",                         // no regular content
		ReasoningContent: strings.Repeat("x", 10000), // 10k chars of thinking
	}
	est := tokenEstimate(m, 4)

	// Expected: (10000 / 2) + framingOverheadPerMessage = 5000 + 75 = 5075
	// Old behavior would calculate: (10000 / 4) + 75 = 2500 + 75 = 2575
	// This test ensures new logic is 2x more accurate for reasoning content.
	if est < 4500 {
		t.Errorf("reasoning content underestimated: got %d tokens, expected ~5000+", est)
	}
}

// TestTokenEstimateIncludesFramingOverhead verifies that each message's
// framing overhead (role, JSON structure) is accounted for.
func TestTokenEstimateIncludesFramingOverhead(t *testing.T) {
	m := Message{Role: "user", Content: "hello"}
	est := tokenEstimate(m, 4)

	// Expected: (5 chars / 4) + framingOverheadPerMessage = 1 + 75 = 76
	if est < framingOverheadPerMessage {
		t.Errorf("framing overhead missing: got %d tokens, expected >= %d", est, framingOverheadPerMessage)
	}
}

// TestShouldCompactUsesLatestUsage verifies that shouldCompact uses the most
// recent Usage.PromptTokens value (which represents cumulative tokens at that point).
func TestShouldCompactUsesLatestUsage(t *testing.T) {
	rt := compactRuntime{
		Enabled:        true,
		TokenThreshold: 0.6,
		MinMessages:    3,
		WindowTokens:   1000, // threshold: 600 tokens
	}

	t200 := int64(200)
	t700 := int64(700)

	msgs := []Message{
		{Role: "user", Content: "x", Usage: &TokenUsage{PromptTokens: &t200}},
		{Role: "assistant", Content: "y"},
		{Role: "user", Content: "z", Usage: &TokenUsage{PromptTokens: &t700}},
	}

	need, used := shouldCompact(msgs, rt)
	if used != 700 {
		t.Errorf("used tokens=%d, want 700 (most recent Usage.PromptTokens)", used)
	}
	if !need {
		t.Errorf("expected compaction (700 >= threshold %d)", int(float64(rt.WindowTokens)*rt.TokenThreshold))
	}
}

// TestCurrentContextEstimateSkipsZeroUsage verifies that a Usage struct with
// all-zero fields is not treated as real data and falls through to heuristic.
func TestCurrentContextEstimateSkipsZeroUsage(t *testing.T) {
	t0 := int64(0)
	msgs := []Message{
		{Role: "assistant", Usage: &TokenUsage{PromptTokens: &t0}},
		{Role: "user", Content: strings.Repeat("x", 400)},
	}
	_, source := CurrentContextEstimate(msgs, 4)
	if source != "estimated" {
		t.Errorf("expected source=%q for zero Usage, got %q", "estimated", source)
	}
}

// TestShouldCompactFallbackWhenUsageMissing verifies that when no message has
// Usage data, we fall back to character estimation with a safety margin.
func TestShouldCompactFallbackWhenUsageMissing(t *testing.T) {
	rt := compactRuntime{
		Enabled:        true,
		TokenThreshold: 0.5,
		MinMessages:    2,
		WindowTokens:   1000,
	}

	msgs := []Message{
		{Role: "user", Content: strings.Repeat("x", 2000)},      // No Usage
		{Role: "assistant", Content: strings.Repeat("y", 1000)}, // No Usage
	}

	need, used := shouldCompact(msgs, rt)
	// With fallback estimate and safety margin (15%), we should get a reasonable estimate.
	// Without proper handling, this would use inaccurate char/token ratio.
	if used < 500 {
		t.Errorf("fallback estimate too low: %d tokens (likely underestimating)", used)
	}
	// Trigger threshold is 500, so with ~900+ estimated tokens, compaction should trigger
	if !need {
		t.Logf("fallback estimate: %d tokens, threshold: %d", used, int(float64(rt.WindowTokens)*rt.TokenThreshold))
		t.Errorf("expected compaction to trigger with fallback estimate")
	}
}

// TestShouldCompactFallbackWithSafetyMargin verifies that when no Usage data
// is available, we use the character heuristic with a 15% safety margin.
func TestShouldCompactFallbackWithSafetyMargin(t *testing.T) {
	rt := compactRuntime{
		Enabled:        true,
		TokenThreshold: 0.3, // 300 tokens threshold
		MinMessages:    3,
		WindowTokens:   1000,
	}

	msgs := []Message{
		{Role: "user", Content: "x"},
		{Role: "assistant", Content: strings.Repeat("y", 3000)}, // ~750 tokens
		{Role: "user", Content: "z"},
	}

	need, used := shouldCompact(msgs, rt)
	// With no Usage data: estimate is ~860 tokens (3000 chars / 4 + framing + safety),
	// with 15% margin applied. This should exceed the 300 token threshold.
	if !need {
		t.Errorf("fallback estimate should trigger: used=%d, threshold=%d", used, int(float64(rt.WindowTokens)*rt.TokenThreshold))
	}
}

func TestBuildSummaryPromptIncludesStructuredTemplate(t *testing.T) {
	middle := []Message{{Role: "user", Content: "hi"}}
	prompt, _ := buildSummaryPrompt(middle, 50000, "", "")
	wantSections := append([]string{"### Done", "### In Progress", "### Blocked"}, requiredSummarySections...)
	for _, s := range wantSections {
		if !strings.Contains(prompt, s) {
			t.Errorf("structured template missing section %q", s)
		}
	}
}

func TestBuildSummaryPromptIncludesPreviousSummaryWhenProvided(t *testing.T) {
	middle := []Message{{Role: "user", Content: "new turn"}}
	prev := "## Goal\n- prior task summary\n\n## Progress\n### Done\n- read foo.go"
	prompt, _ := buildSummaryPrompt(middle, 50000, prev, "")
	if !strings.Contains(prompt, "<previous-summary>") {
		t.Errorf("anchor tag missing")
	}
	if !strings.Contains(prompt, "prior task summary") {
		t.Errorf("previous summary body missing")
	}
	if !strings.Contains(prompt, "Update the summary above") {
		t.Errorf("update instruction missing")
	}
}

func TestBuildSummaryPromptCreateInstructionWhenNoPrevious(t *testing.T) {
	prompt, _ := buildSummaryPrompt([]Message{{Role: "user", Content: "x"}}, 50000, "", "")
	if !strings.Contains(prompt, "Create a new summary") {
		t.Errorf("create instruction missing")
	}
	// The instruction text references <previous-summary> in passing; only
	// the multi-line opening tag (followed by a newline) signals an active anchor.
	if strings.Contains(prompt, "<previous-summary>\n") {
		t.Errorf("anchor block should not be active without previous summary")
	}
}

func TestBuildSummaryPromptRespectsCapWithPreviousSummary(t *testing.T) {
	prev := strings.Repeat("p", 6000)
	middle := []Message{
		{Role: "user", Content: strings.Repeat("x", 4000)},
		{Role: "user", Content: "keepme"},
	}
	prompt, dropped := buildSummaryPrompt(middle, 1000, prev, "")
	if len(prompt) > 1000*charsPerToken {
		t.Fatalf("prompt exceeded cap: got %d want <= %d", len(prompt), 1000*charsPerToken)
	}
	if !strings.Contains(prompt, "keepme") {
		t.Fatalf("most recent message must remain after fitting prompt")
	}
	if dropped == 0 {
		t.Fatalf("expected oldest message to drop when previous summary consumes budget")
	}
	if !strings.Contains(prompt, "<previous-summary>") {
		t.Fatalf("anchored prompt missing previous-summary block")
	}
	if !strings.Contains(prompt, "chars truncated") {
		t.Fatalf("expected previous summary or conversation segment to be truncated to fit cap")
	}
	if !strings.Contains(prompt, "[NOTE: 1 earlier messages omitted") {
		t.Fatalf("expected omission note after dropping oldest fragment")
	}
}

func TestFindPreviousSummary(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "[ocode:environment]\nenv"},
		{Role: "user", Content: "ask"},
		{Role: "assistant", Content: "ok"},
		{Role: "system", Content: compactionSummaryMarker + "\nheader\n\nbody-1"},
		{Role: "user", Content: "more"},
		{Role: "assistant", Content: "yep"},
	}
	body, idx := findPreviousSummary(msgs)
	if idx != 3 {
		t.Errorf("expected idx=3, got %d", idx)
	}
	if !strings.Contains(body, "body-1") {
		t.Errorf("body missing content: %q", body)
	}
	if strings.HasPrefix(body, compactionSummaryMarker) {
		t.Errorf("marker not stripped from returned body")
	}
}

func TestFindPreviousSummaryReturnsLatest(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: compactionSummaryMarker + "\n\nfirst"},
		{Role: "user", Content: "x"},
		{Role: "system", Content: compactionSummaryMarker + "\n\nsecond"},
	}
	body, idx := findPreviousSummary(msgs)
	if idx != 2 {
		t.Errorf("expected idx=2 (latest), got %d", idx)
	}
	if !strings.Contains(body, "second") {
		t.Errorf("expected latest 'second', got %q", body)
	}
}

func TestFindPreviousSummaryNone(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "[ocode:environment]\nenv"},
		{Role: "user", Content: "ask"},
		{Role: "assistant", Content: "ok"},
	}
	body, idx := findPreviousSummary(msgs)
	if idx != -1 {
		t.Errorf("expected idx=-1, got %d", idx)
	}
	if body != "" {
		t.Errorf("expected empty body, got %q", body)
	}
}

func TestPruneToolResultsShrinksLargeOutputs(t *testing.T) {
	big := strings.Repeat("y", 5000)
	middle := []Message{
		{Role: "user", Content: "ask"},
		{Role: "assistant", ToolCalls: []ToolCall{tcCall("c1", "read")}},
		{Role: "tool", ToolID: "c1", Content: big},
		{Role: "assistant", Content: "done"},
	}
	pruned := pruneToolResults(middle, 2000)
	if len(pruned) != len(middle) {
		t.Fatalf("length changed: got %d want %d", len(pruned), len(middle))
	}
	if len(pruned[2].Content) >= len(big) {
		t.Errorf("tool content not pruned: len=%d", len(pruned[2].Content))
	}
	if !strings.Contains(pruned[2].Content, "pruned") {
		t.Errorf("pruned tool content missing pruned marker: %q", pruned[2].Content)
	}
	// Originals must not be mutated.
	if len(middle[2].Content) != len(big) {
		t.Errorf("pruneToolResults mutated original slice")
	}
}

func TestPruneToolResultsLeavesSmallContentAlone(t *testing.T) {
	middle := []Message{
		{Role: "tool", ToolID: "c1", Content: "small output"},
		{Role: "assistant", Content: "ok"},
	}
	pruned := pruneToolResults(middle, 2000)
	if pruned[0].Content != "small output" {
		t.Errorf("small content was modified: %q", pruned[0].Content)
	}
}

func TestChunkMiddleByBudgetSplitsAndPreservesOrder(t *testing.T) {
	var middle []Message
	for i := 0; i < 6; i++ {
		middle = append(middle, Message{Role: "user", Content: strings.Repeat("x", 2000)})
	}
	chunks := chunkMiddleByBudget(middle, 3000) // budget ≈ 3000*4*0.65 = 7800 chars
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		total += len(c)
	}
	if total != len(middle) {
		t.Fatalf("chunking lost messages: got %d, want %d", total, len(middle))
	}
}

func TestRunCompactChunksLargeMiddleInsteadOfDropping(t *testing.T) {
	client := &scriptedCaptureClient{Responses: []string{validSummaryText("batch1"), validSummaryText("batch2")}}
	a := &Agent{client: client}
	rt := compactRuntime{
		Enabled:               true,
		KeepRecentTurns:       1,
		SummaryTimeoutSeconds: 5,
		SummaryMaxRetries:     0,
		MaxSummaryInputTokens: 3000,
	}
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "original ask"},
	}
	for i := 0; i < 6; i++ {
		msgs = append(msgs, Message{Role: "assistant", Content: strings.Repeat("x", 2000)})
	}
	msgs = append(msgs,
		Message{Role: "user", Content: "recent tail"},
		Message{Role: "assistant", Content: "tail response"},
	)

	res := a.runCompact(msgs, rt, "", false)
	if !res.OK {
		t.Fatalf("expected compaction success, got %#v", res)
	}
	if len(client.Prompts) < 2 {
		t.Fatalf("expected multiple batch prompts, got %d", len(client.Prompts))
	}
	if !strings.Contains(client.Prompts[1], "<previous-summary>") || !strings.Contains(client.Prompts[1], "batch1") {
		t.Fatalf("second batch prompt should anchor on first batch summary")
	}
	if !strings.Contains(res.Note, "batches") {
		t.Fatalf("Note should report batch count, got %q", res.Note)
	}
	if !strings.Contains(res.Summary.Content, "batch2") {
		t.Fatalf("final summary should be the last batch output")
	}
}

func TestShrinkSummarySectionsKeepsAllHeaders(t *testing.T) {
	prev := validSummaryText("keep") + "\n## Critical Context\n- " + strings.Repeat("z", 6000)
	identity := func(s string) string { return s }
	out := shrinkSummarySections(prev, 3000, identity)
	if len(out) > 3000 {
		t.Fatalf("shrunk summary still too large: %d chars", len(out))
	}
	for _, h := range requiredSummarySections {
		if !strings.Contains(out, h) {
			t.Errorf("shrink dropped section header %q", h)
		}
	}
}

func TestBuildSummaryPromptIncludesFocus(t *testing.T) {
	prompt, _ := buildSummaryPrompt([]Message{{Role: "user", Content: "x"}}, 50000, "", "the auth refactor")
	if !strings.Contains(prompt, "pay particular attention to: the auth refactor") {
		t.Fatalf("prompt missing focus instruction: %q", prompt)
	}
}

func TestRenderMiddleFragmentsContextAndToolNames(t *testing.T) {
	middle := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{tcCall("call9", "grep")}},
		{Role: "tool", ToolID: "call9", Content: "match found"},
		{Role: "system", Content: "injected hook note"},
	}
	joined := strings.Join(renderMiddleFragments(middle), "\n\n")
	if !strings.Contains(joined, "[tool_result grep]") {
		t.Errorf("tool result should be labelled with tool name, got %q", joined)
	}
	if !strings.Contains(joined, "[context]: injected hook note") {
		t.Errorf("system message should render as [context], got %q", joined)
	}
}

func TestRunSummaryRetriesMalformedThenAcceptsValid(t *testing.T) {
	client := &scriptedCaptureClient{Responses: []string{"not a template", validSummaryText("good")}}
	out, err := runSummary(t.Context(), client, "prompt", 0, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "good") {
		t.Fatalf("expected retried valid summary, got %q", out)
	}
	if client.CallCount != 2 {
		t.Fatalf("expected 2 attempts (malformed retry), got %d", client.CallCount)
	}
}

func TestRunSummaryFallsBackToMalformedAfterRetries(t *testing.T) {
	client := &scriptedCaptureClient{Responses: []string{"malformed one", "malformed two"}}
	out, err := runSummary(t.Context(), client, "prompt", 0, nil)
	if err != nil {
		t.Fatalf("malformed summary should still be returned, got error: %v", err)
	}
	if out != "malformed two" {
		t.Fatalf("expected last malformed response, got %q", out)
	}
}

// TestCurrentContextEstimateAfterCompaction verifies that Usage data from the
// pre-compaction prefix is ignored once a compaction summary is present.
func TestCurrentContextEstimateAfterCompaction(t *testing.T) {
	bigTokens := int64(50000)
	// Simulate a message list that still contains a stale pre-compaction
	// assistant Usage entry before the synthetic summary.
	msgs := []Message{
		{
			Role:    "assistant",
			Content: "we did X",
			Usage: &TokenUsage{
				// This Usage was recorded before compaction — reflects the old large context.
				PromptTokens: &bigTokens,
			},
		},
		{
			Role:    "system",
			Content: compactionSummaryMarker + "\nCompacted summary covering 30 messages\n\nsome summary text",
		},
		{Role: "user", Content: "what did we do?"},
	}

	tokens, source := CurrentContextEstimate(msgs, 4)

	// Should NOT use the stale 50k Usage value.
	if source == "actual" || source == "actual+tail" {
		t.Errorf("expected heuristic estimate after compaction, got source=%q (tokens=%d)", source, tokens)
	}
	if tokens >= 50000 {
		t.Errorf("context estimate should be much smaller after compaction, got %d (stale pre-compaction Usage is leaking)", tokens)
	}
}

// TestCurrentContextEstimateUsesFreshUsageAfterCompaction verifies that a
// usage-bearing message after the latest compaction summary is still trusted.
func TestCurrentContextEstimateUsesFreshUsageAfterCompaction(t *testing.T) {
	freshTokens := int64(1200)
	msgs := []Message{
		{Role: "system", Content: compactionSummaryMarker + "\nCompacted summary covering 30 messages\n\nsummary text"},
		{Role: "user", Content: "what changed?"},
		{Role: "assistant", Content: "we did X", Usage: &TokenUsage{TotalTokens: &freshTokens}},
		{Role: "user", Content: "follow up"},
	}

	tokens, source := CurrentContextEstimate(msgs, 4)
	if source != "actual+tail" {
		t.Fatalf("expected fresh usage to be trusted after compaction, got source=%q (tokens=%d)", source, tokens)
	}

	want := int(freshTokens) + messagesTokens(msgs[3:], 4)
	if tokens != want {
		t.Fatalf("tokens=%d, want %d", tokens, want)
	}
}

// TestRunCompactSingleUserTurnAgenticRun verifies the headline fix: a long
// agentic run with a SINGLE user message (the initial request) followed by a
// long assistant<->tool loop must still compact. Before the token-budget tail
// was added, findTurnBoundary(..., KeepRecentTurns) resolved to index 0 and the
// whole conversation was kept verbatim, so compaction was silently skipped even
// when the context far exceeded the threshold.
func TestRunCompactSingleUserTurnAgenticRun(t *testing.T) {
	client := &scriptedCaptureClient{Responses: []string{validSummaryText("single-turn")}}
	a := &Agent{client: client}
	rt := compactRuntime{
		Enabled:               true,
		KeepRecentTurns:       3,
		KeepRecentTokens:      4000, // small budget so the long run is trimmed
		SummaryTimeoutSeconds: 5,
		SummaryMaxRetries:     0,
		MaxSummaryInputTokens: 50000,
	}
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "build the feature"},
	}
	// One long agentic loop: many assistant tool calls + tool results.
	for i := 0; i < 20; i++ {
		msgs = append(msgs,
			Message{Role: "assistant", ToolCalls: []ToolCall{tcCall(fmt.Sprintf("c%d", i), "bash")}, Content: "running step"},
			Message{Role: "tool", ToolID: fmt.Sprintf("c%d", i), Content: strings.Repeat("o", 3000)},
		)
	}

	res := a.runCompact(msgs, rt, "", false)
	if !res.OK {
		t.Fatalf("expected single-turn agentic run to compact, got skipped result %#v", res)
	}
	// The splice must drop a meaningful chunk of the middle (not just 1 message).
	if res.ReplaceTo-res.ReplaceFrom < 10 {
		t.Fatalf("expected a large middle to be compacted, got range %d:%d", res.ReplaceFrom, res.ReplaceTo)
	}
	if !strings.Contains(res.Summary.Content, "single-turn") {
		t.Fatalf("summary should carry the model output, got %q", res.Summary.Content)
	}
	// A recent suffix must remain (the token budget kept the tail).
	if res.ReplaceTo >= len(msgs) {
		t.Fatalf("suffix must be retained, ReplaceTo=%d len=%d", res.ReplaceTo, len(msgs))
	}
}

// TestFindTokenTailBoundsSuffix verifies the helper returns a later (smaller)
// boundary as the token budget shrinks, and never returns below start.
func TestFindTokenTailBoundsSuffix(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "start"},
	}
	for i := 0; i < 10; i++ {
		msgs = append(msgs, Message{Role: "assistant", Content: strings.Repeat("x", 1000)})
	}
	start := 1

	// Budget of 0 disables the tail (returns start).
	if got := findTokenTail(msgs, start, 0, 4); got != start {
		t.Fatalf("budget 0 should return start, got %d", got)
	}
	// A tiny budget keeps only the last message.
	if got := findTokenTail(msgs, start, 50, 4); got != len(msgs)-1 {
		t.Fatalf("tiny budget should keep only the last message, got %d want %d", got, len(msgs)-1)
	}
	// A huge budget keeps everything from start.
	if got := findTokenTail(msgs, start, 1_000_000, 4); got != start {
		t.Fatalf("huge budget should keep everything from start, got %d", got)
	}
}

// TestCharsPerTokenForCoversSOTAModels verifies the ratio table resolves every
// major SOTA family (including the "-free" suffix some providers append) and
// falls back to the conservative default for unknown models instead of failing.
func TestCharsPerTokenForCoversSOTAModels(t *testing.T) {
	cases := []struct {
		provider, model string
		want            float64
	}{
		{"anthropic", "claude-3-5-sonnet-free", 3.4},
		{"anthropic", "claude-opus-4", 3.4},
		{"openai", "gpt-4o-free", 4.0},
		{"openai", "gpt-4o", 4.0},
		{"openai", "o3-mini", 4.0},
		{"", "o4-mini", 4.0},
		{"google", "gemini-2.5-pro", 4.0},
		{"", "gemini-1.5-flash", 4.0},
		{"", "deepseek-chat-free", 3.8},
		{"opencode-go", "deepseek-v4-flash", 3.8},
		{"", "minimax-m2.1", 3.5},
		{"", "abab-7", 3.5},
		{"", "glm-4-plus", 3.6},
		{"z.ai", "glm-4", 3.6},
		{"", "qwen2.5-coder-free", 3.6},
		{"alibaba", "qwen-max", 3.6},
		{"moonshot", "kimi-k2", 3.6},
		{"moonshot", "kimi-k2.5", 3.6},
		{"", "kimi-k2-7-code", 3.6},
		{"tencent", "hunyuan-t1", 3.6},
		{"", "hy3", 3.6},
		{"tencent", "hy3-pro", 3.6},
		{"xiaomi", "MiMo-V2.5", 3.8},
		{"", "mimo-v2.5-free", 3.8},
		{"opencode", "mimo-v2.5-free", 3.8},
		{"", "llama-3.1-70b", 3.8},
		{"", "mistral-large", 3.8},
		{"", "grok-2", 3.8},
		{"x-ai", "grok-3", 3.8},
		{"", "yi-1.5-34b", 3.8},
		{"", "phi-3-mini", 3.8},
	}
	for _, c := range cases {
		if got := charsPerTokenFor(c.provider, c.model); got != c.want {
			t.Errorf("charsPerTokenFor(%q,%q) = %v, want %v", c.provider, c.model, got, c.want)
		}
	}
}

// Unknown provider AND unknown model must fall back to the conservative default
// rather than 0 (which would divide-by-zero) or panic.
func TestCharsPerTokenForUnknownFallsBack(t *testing.T) {
	if got := charsPerTokenFor("", ""); got != defaultCharsPerToken {
		t.Errorf("unknown model should fall back to default %v, got %v", defaultCharsPerToken, got)
	}
	if got := charsPerTokenFor("some-future-provider", "some-future-model-x"); got != defaultCharsPerToken {
		t.Errorf("future unknown model should fall back to default %v, got %v", defaultCharsPerToken, got)
	}
}

func TestResolveCompactRuntimeDefaultsKeepRecentTokens(t *testing.T) {
	// Sandbox the models cache and swap in a fresh synthetic snapshot so this
	// test never depends on the developer's real cache or network access.
	home := t.TempDir()
	setHomeTree(t, home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("APPDATA", home)
	t.Setenv(envModelsPath, "")
	wrapped := registryFile{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Providers: map[string]providerEntry{
			"openai": {ID: "openai", Models: map[string]modelEntry{
				"gpt-4o": {ID: "gpt-4o", Limit: modelLimit{Context: 128000}},
			}},
		},
	}
	snap, _ := json.Marshal(wrapped)
	withSnapshotBytes(t, snap)
	if ModelWindow("openai/gpt-4o") <= 0 {
		t.Skip("model registry unavailable for openai/gpt-4o")
	}
	client := &GenericClient{Provider: "openai", Model: "gpt-4o"}
	a := &Agent{
		client: client,
		config: &config.Config{Ocode: config.OcodeConfig{Compact: config.CompactConfig{Enabled: true}}},
	}
	rt := a.resolveCompactRuntime(false)
	if rt.WindowTokens <= 0 {
		t.Fatalf("expected positive window tokens, got %d", rt.WindowTokens)
	}
	if rt.KeepRecentTokens <= 0 {
		t.Fatalf("expected default keep_recent_tokens to be set, got %d", rt.KeepRecentTokens)
	}
	if rt.KeepRecentTokens > rt.WindowTokens {
		t.Fatalf("expected keep_recent_tokens to stay within window, got %d > %d", rt.KeepRecentTokens, rt.WindowTokens)
	}
}

// TestTokenEstimateCJK verifies that CJK text is estimated at ~2 chars/token
// while Latin text uses the family ratio, so mixed content is not skewed.
func TestTokenEstimateCJK(t *testing.T) {
	latin := Message{Content: strings.Repeat("a", 100)}
	// 100 latin chars / 4 = 25 tokens + 75 framing overhead = 100.
	if got := tokenEstimate(latin, 4); got < 90 || got > 110 {
		t.Errorf("latin estimate out of expected band: %d", got)
	}
	cjk := Message{Content: strings.Repeat("中", 100)}
	// 100 CJK chars / 2 = 50 tokens + 75 framing overhead = 125.
	if got := tokenEstimate(cjk, 4); got < 115 || got > 140 {
		t.Errorf("cjk estimate out of expected band: %d", got)
	}
}
