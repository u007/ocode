package tui

import (
	"testing"

	"github.com/u007/ocode/internal/tool"
)

// TestParseQuestionPromptCutsAtLastMarker: a header that quotes the waiting
// marker must not cut the JSON at the quoted copy. The trailing marker is the
// sentinel; everything before it is the payload.
func TestParseQuestionPromptCutsAtLastMarker(t *testing.T) {
	content := tool.SentinelQuestionPrompt + "\n" +
		`[{"header":"Quoted WAITING_FOR_USER_RESPONSE in header","question":"Pick one","options":[{"label":"A","description":"a"}],"multiple":false}]` +
		"\n\n" + tool.SentinelWaitingForUser
	prompts, ok := parseQuestionPrompt(content)
	if !ok {
		t.Fatalf("parseQuestionPrompt refused a valid question whose header quotes the marker")
	}
	if len(prompts) != 1 || prompts[0].Header != "Quoted WAITING_FOR_USER_RESPONSE in header" {
		t.Fatalf("prompts = %+v, want the quoted header intact", prompts)
	}
}
