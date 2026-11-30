package agent

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"testing"
	"time"
)

// TestClaudeCodeRewindLive drives the real `claude` CLI through one persisted
// conversation and one rewound conversation. It is gated because it spends real
// model tokens and needs a signed-in CLI: set OCODE_LIVE_CLAUDE=1.
func TestClaudeCodeRewindLive(t *testing.T) {
	if os.Getenv("OCODE_LIVE_CLAUDE") != "1" {
		t.Skip("set OCODE_LIVE_CLAUDE=1 to run the live Claude Code rewind test")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("`claude` is not on PATH")
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	// TestMain points HOME at a temp tree; the real CLI needs the signed-in home.
	setHomeTree(t, u.HomeDir)
	workDir := t.TempDir()

	// Turn 1 is kept by the rewind. Turn 2 is discarded and holds the secret.
	const kept = "Please acknowledge with OK."
	const secret = "ZEBRA7391"
	const discarded = "Also remember this second phrase exactly: " + secret + ". Reply with OK."
	const ask = "What phrase did I ask you to remember in my second message? Reply with the phrase, or 'none' if you were not given one."

	newClient := func() *GenericClient {
		return &GenericClient{
			Provider:         "claude-code",
			Model:            "claude-haiku-4-5",
			WorkDir:          workDir,
			PermissionModeFn: func() PermissionMode { return PermissionModeYOLO },
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	runTurn := func(c *GenericClient, msgs []Message) string {
		t.Helper()
		msg, err := c.chatClaudeCode(ctx, msgs, nil)
		if err != nil {
			t.Fatal(err)
		}
		return msg.Content
	}

	// Control: a plain --resume must recall the discarded turn. Without this,
	// the live test could pass just because the model never learned the phrase.
	ctl := newClient()
	a1 := runTurn(ctl, []Message{{Role: "user", Content: kept}})
	a2 := runTurn(ctl, []Message{
		{Role: "user", Content: kept},
		{Role: "assistant", Content: a1},
		{Role: "user", Content: discarded},
	})
	if (&Agent{client: ctl}).ClaudeCodeSessionID() == "" {
		t.Fatal("CLI did not report a session id")
	}
	ctlRecall := runTurn(ctl, []Message{
		{Role: "user", Content: kept},
		{Role: "assistant", Content: a1},
		{Role: "user", Content: discarded},
		{Role: "assistant", Content: a2},
		{Role: "user", Content: ask},
	})
	if !strings.Contains(ctlRecall, secret) {
		t.Fatalf("control --resume did not recall %q: %q", secret, ctlRecall)
	}
	t.Logf("control recall: %q", ctlRecall)

	// Fixed path: a committed rewind keeps only turn 1. The same question must
	// NOT see the discarded phrase in the model's context.
	fix := newClient()
	f1 := runTurn(fix, []Message{{Role: "user", Content: kept}})
	if !(&Agent{client: fix}).ResetClaudeCodeConversation() {
		t.Fatal("ResetClaudeCodeConversation returned false")
	}
	fixRecall := runTurn(fix, []Message{
		{Role: "user", Content: kept},
		{Role: "assistant", Content: f1},
		{Role: "user", Content: ask},
	})
	if strings.Contains(fixRecall, secret) {
		t.Fatalf("rewound session still recalled discarded phrase %q: %q", secret, fixRecall)
	}
	t.Logf("after rewind: %q", fixRecall)
}
