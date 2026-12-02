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
