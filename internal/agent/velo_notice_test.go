package agent

import (
	"net/http"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// veloNoticeMessages returns the [ocode:velo] messages in prepared.
func veloNoticeMessages(prepared []Message) []Message {
	var out []Message
	for _, m := range prepared {
		if m.Role == "user" && strings.HasPrefix(strings.TrimSpace(m.Content), "[ocode:velo]") {
			out = append(out, m)
		}
	}
	return out
}

// TestVeloNotice_PrepareMessagesDoesNotConsume: PrepareMessages is called by
// compaction, the TUI pre-send path and Step. It must never drain the notice,
// or the real request would never see it.
func TestVeloNotice_PrepareMessagesDoesNotConsume(t *testing.T) {
	a := &Agent{workDir: t.TempDir()}
	a.SetVeloNotice("velo is now ENABLED for this project.")

	for i := 0; i < 2; i++ {
		if got := veloNoticeMessages(a.PrepareMessages(nil, "")); len(got) != 0 {
			t.Fatalf("PrepareMessages call %d injected %d [ocode:velo] messages, want 0", i+1, len(got))
		}
	}
	if a.veloNotice == "" {
		t.Fatal("PrepareMessages consumed the pending notice")
	}
}

// TestVeloNotice_NoNoticeWithoutSet: nothing is injected when no toggle
// happened, so the prepared prompt stays byte-identical.
func TestVeloNotice_NoNoticeWithoutSet(t *testing.T) {
	a := &Agent{workDir: t.TempDir()}
	if got := veloNoticeMessages(a.PrepareMessages(nil, "")); len(got) != 0 {
		t.Fatalf("notice injected without SetVeloNotice: %d", len(got))
	}
}

// TestVeloNotice_StepConsumesOnce: the pending notice rides exactly one Step
// request as a single user-role [ocode:velo] message, then is gone.
func TestVeloNotice_StepConsumesOnce(t *testing.T) {
	capc := &captureClient{}
	a := newTestAgent(capc, nil, nil, nil)
	a.SetVeloNotice("velo is now ENABLED for this project.")

	if _, err := a.Step([]Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("first Step: %v", err)
	}
	got := veloNoticeMessages(capc.Messages)
	if len(got) != 1 {
		t.Fatalf("first Step request has %d [ocode:velo] messages, want 1", len(got))
	}
	if got[0].Role != "user" || !strings.Contains(got[0].Content, "ENABLED") {
		t.Fatalf("notice = role %q body %q, want user-role with the new state", got[0].Role, got[0].Content)
	}

	if _, err := a.Step([]Message{{Role: "user", Content: "again"}}); err != nil {
		t.Fatalf("second Step: %v", err)
	}
	if got := veloNoticeMessages(capc.Messages); len(got) != 0 {
		t.Fatalf("second Step repeated the notice %d times, want 0", len(got))
	}
}

// TestVeloNotice_CompactionLeavesNoticePending: a compaction summary request
// must not carry the notice, and must not consume it. The next real Step still
// delivers it exactly once.
func TestVeloNotice_CompactionLeavesNoticePending(t *testing.T) {
	const notice = "velo is now DISABLED for this project."
	h, rt, seen := inlineTestHarness(t, func(inlineTestRequest) (int, string) {
		return http.StatusOK, inlineTestStream(t, inlineTestSummary)
	})
	// Rebuild the agent around the harness's stubbed GenericClient so Step has
	// its usual trackers; the bare harness agent has none.
	a := newTestAgent(h.client, nil, nil, nil)
	a.config = &config.Config{}
	a.SetVeloNotice(notice)

	res := a.runCompact(inlineTestMessages(), rt, "", true)
	if !res.OK {
		t.Fatalf("compaction failed: %v", res.Err)
	}
	if len(*seen) != 1 {
		t.Fatalf("compaction sent %d requests, want 1", len(*seen))
	}
	for _, m := range (*seen)[0].Messages {
		if strings.Contains(string(m.Content), "[ocode:velo]") {
			t.Fatal("compaction request carried the velo notice")
		}
	}
	if a.veloNotice != notice {
		t.Fatalf("compaction changed the pending notice to %q, want it left pending", a.veloNotice)
	}

	capc := &captureClient{}
	a.client = capc
	if _, err := a.Step([]Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("Step after compaction: %v", err)
	}
	if got := veloNoticeMessages(capc.Messages); len(got) != 1 {
		t.Fatalf("Step after compaction has %d [ocode:velo] messages, want 1", len(got))
	}
}
