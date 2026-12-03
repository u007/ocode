package commandctx

import (
	"strings"
	"testing"
)

const sampleDiff = `diff --git a/foo.go b/foo.go
index 1111111..2222222 100644
--- a/foo.go
+++ b/foo.go
@@ -1,3 +1,4 @@
 package foo
+import "bar"
 func X() {
 }
`

// TestBuildReviewPromptSummaryPlaceholder pins the overall-summary
// placeholder that review-changes/SKILL.md asks for: it must sit above
// the two count lines under ### Summary, and the counts must follow it.
func TestBuildReviewPromptSummaryPlaceholder(t *testing.T) {
	prompt := BuildReviewPrompt(ReviewWorkingDir, sampleDiff, "uncommitted changes")

	summary := strings.Index(prompt, "### Summary\n")
	if summary < 0 {
		t.Fatalf("prompt missing ### Summary section")
	}
	findings := strings.Index(prompt, "### Findings\n")
	if findings < 0 || findings < summary {
		t.Fatalf("### Findings must follow ### Summary")
	}
	section := prompt[summary:findings]

	placeholder := strings.Index(section, "[Overall summary of findings")
	reversal := strings.Index(section, "Reversal-related: K of M findings.")
	logic := strings.Index(section, "Logic-related: N of M findings.")
	if placeholder < 0 {
		t.Fatalf("### Summary missing overall-summary placeholder:\n%s", section)
	}
	if reversal < 0 || logic < 0 {
		t.Fatalf("### Summary missing count lines:\n%s", section)
	}
	if !(placeholder < reversal && reversal < logic) {
		t.Errorf("want placeholder, then Reversal-related, then Logic-related:\n%s", section)
	}
	if !strings.Contains(section, "UNREVIEWED") {
		t.Errorf("summary placeholder must ask for any UNREVIEWED partition:\n%s", section)
	}
}

// TestBuildReviewPromptPinsSpeedBehaviour pins the three processing-speed
// additions to the grouped fan-out prompt, and confirms the removed
// tie-breaker label does not leak into the prompt.
func TestBuildReviewPromptPinsSpeedBehaviour(t *testing.T) {
	prompt := BuildReviewPrompt(ReviewWorkingDir, sampleDiff, "uncommitted changes")

	want := []string{
		// Item 1: hunk pre-staging in the shared brief.
		"file:start-end",
		"`logic`/`non-logic` tag",
		"When unsure, tag `logic`.",
		"Agents must still re-read the cited lines before reporting",
		// Item 2: route agents by hunk tag.
		"style and API consistency agent",
		"grouping files by the caller map so no agent scans every file",
		// Item 3: evidence-carrying notes.
		"file:line",
		"the concrete case it proves",
		// Reconcile untouched (item 4).
		"spawn ONE focused verify agent",
	}
	for _, w := range want {
		if !strings.Contains(prompt, w) {
			t.Errorf("prompt missing %q", w)
		}
	}

	// The "tie-breaker 2" label exists only in the skill doc; it must not
	// appear in the prompt.
	if strings.Contains(prompt, "tie-breaker") {
		t.Errorf("prompt should not contain the tie-breaker label")
	}
}
