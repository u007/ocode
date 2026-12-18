package server

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

// uiAskRowWithTitle is a pending ui_ask tool row built by the real tool with the
// given title ("" omits it, so the form has no header).
func uiAskRowWithTitle(t *testing.T, title string) string {
	t.Helper()
	spec := `{"root":"r","elements":{"r":{"type":"Text","props":{"text":"hi"}}}}`
	args := fmt.Sprintf(`{"spec":%s,"title":%q}`, spec, title)
	out, err := tool.UIAskTool{}.Execute(json.RawMessage(args))
	if err != nil {
		t.Fatalf("ui_ask Execute: %v", err)
	}
	return out
}

// TestPulseTailAskUISummaryShape pins the board summary of a pending form: "form"
// when it has no title, "form: <title>" otherwise. The empty-title case must not
// end in a bare colon.
func TestPulseTailAskUISummaryShape(t *testing.T) {
	cases := []struct {
		name  string
		title string
		want  string
	}{
		{name: "untitled form has no colon", title: "", want: "form"},
		{name: "titled form", title: "Deploy form", want: "form: Deploy form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := uiAskRowWithTitle(t, tc.title)
			ask := pulseTailAsk([]agent.Message{{Role: "tool", ToolID: "call_ui", Content: row}})
			if ask == nil {
				t.Fatalf("pulseTailAsk returned nil for a pending ui ask")
			}
			if ask.Kind != PulseAskKindQuestion {
				t.Fatalf("kind = %q, want %q", ask.Kind, PulseAskKindQuestion)
			}
			if ask.Summary != tc.want {
				t.Fatalf("summary = %q, want %q", ask.Summary, tc.want)
			}
		})
	}
}
