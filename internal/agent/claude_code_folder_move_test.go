package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// claudeFolderMoveStore serves the session store from md, the metadata map the
// server writes on a folder move. A client built after a switch back reads the
// stored id and the rewind marker from here on its first Claude Code turn.
func claudeFolderMoveStore(t *testing.T, md map[string]any) {
	t.Helper()
	SetClaudeCodeSessionStore(&ClaudeCodeSessionStore{
		Load: func(string, string) (string, error) {
			id, _ := md[ClaudeCodeSessionMetadataKey].(string)
			return id, nil
		},
		Save: func(string, string, string) error { return nil },
		RewindPending: func(string, string) (bool, error) {
			armed, _ := md[ClaudeCodeRewindMetadataKey].(bool)
			return armed, nil
		},
	})
	t.Cleanup(func() { SetClaudeCodeSessionStore(nil) })
}

// TestClaudeCodeSwitchBackAfterFolderMoveStartsFresh: the metadata a folder move
// leaves behind (stored id dropped, marker armed) makes the next Claude Code turn
// start without --resume and replay the kept transcript.
func TestClaudeCodeSwitchBackAfterFolderMoveStartsFresh(t *testing.T) {
	md := map[string]any{ClaudeCodeSessionMetadataKey: "cli-old", "active_cwd": "/elsewhere"}
	ArmClaudeCodeRewind(md)
	claudeFolderMoveStore(t, md)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "" {
		t.Fatalf("switch back after a folder move resumed %q, want a fresh start", got)
	}
	content := readStdinUserLine(t, os.Getenv("FAKE_CLAUDE_STDIN")).Message.Content
	for _, want := range []string{"[ocode:rewind-context]", "User: earlier question", "Assistant: earlier answer"} {
		if !strings.Contains(content, want) {
			t.Fatalf("prompt = %q, want the replayed prefix to contain %q", content, want)
		}
	}
}

// TestClaudeCodeStoredIDWithoutRewindResumesOldSession: the same stored id with no
// marker resumes the old CLI session. This is the failure a folder move without
// the marker would cause.
func TestClaudeCodeStoredIDWithoutRewindResumesOldSession(t *testing.T) {
	md := map[string]any{ClaudeCodeSessionMetadataKey: "cli-old"}
	claudeFolderMoveStore(t, md)
	c := claudeRewindClient(t)
	c.setSessionID("ses_test")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.chatClaudeCode(ctx, rewindMessages(), nil); err != nil {
		t.Fatal(err)
	}
	if got := argValue(readFakeArgs(t), "--resume"); got != "cli-old" {
		t.Fatalf("--resume = %q, want the stored id cli-old", got)
	}
}
