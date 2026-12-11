package agent

import (
	"strings"
	"testing"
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

// TestVeloNotice_OneShotUserRole: a pending toggle notice rides exactly one
// prepared prompt as a single user-role [ocode:velo] message, then is gone.
func TestVeloNotice_OneShotUserRole(t *testing.T) {
	a := &Agent{workDir: t.TempDir()}
	a.SetVeloNotice("velo is now ENABLED for this project.")

	first := a.PrepareMessages(nil, "")
	got := veloNoticeMessages(first)
	if len(got) != 1 {
		t.Fatalf("first PrepareMessages has %d [ocode:velo] messages, want 1", len(got))
	}
	if !strings.Contains(got[0].Content, "ENABLED") {
		t.Fatalf("notice body missing new state: %q", got[0].Content)
	}

	second := a.PrepareMessages(nil, "")
	if got := veloNoticeMessages(second); len(got) != 0 {
		t.Fatalf("second PrepareMessages repeated the notice %d times, want 0", len(got))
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
