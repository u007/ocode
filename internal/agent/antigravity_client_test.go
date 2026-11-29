package agent

import (
	"context"
	"os"
	"os/user"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// useRealGeminiHome points the gemini child at the developer's real home, where
// its sign-in lives (~/.gemini). The package TestMain replaces HOME and the XDG
// variables with an empty test home for every test; this live test is the one
// deliberate exception, and it touches only the child's environment, never the
// test process's own. It uses os/user so it does not read the replaced HOME.
func useRealGeminiHome(t *testing.T) {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatalf("resolve the real home directory: %v", err)
	}
	var env []string
	for _, kv := range withLoginShellPath(cleanEnvForTerminal()) {
		if strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "XDG_CONFIG_HOME=") ||
			strings.HasPrefix(kv, "XDG_DATA_HOME=") || strings.HasPrefix(kv, "XDG_STATE_HOME=") ||
			strings.HasPrefix(kv, "USERPROFILE=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+u.HomeDir)
	prev := antigravityLaunch
	antigravityLaunch = func(model, workDir string) (*antigravityConn, error) {
		return launchGeminiACPEnv(model, workDir, env)
	}
	t.Cleanup(func() { antigravityLaunch = prev })
}

// TestAntigravityLiveTwoTurns drives the real `gemini --experimental-acp` through
// GenericClient: two turns, then a cancel mid-stream. Gated on
// OCODE_ANTIGRAVITY_LIVE=1 because it needs an installed, signed-in Gemini CLI
// and makes a real model call. Turn 2 must be far faster than the ~14 s
// handshake, which shows the process was reused rather than respawned.
func TestAntigravityLiveTwoTurns(t *testing.T) {
	if os.Getenv("OCODE_ANTIGRAVITY_LIVE") != "1" {
		t.Skip("set OCODE_ANTIGRAVITY_LIVE=1 to run against the real gemini CLI")
	}
	t.Cleanup(resetAntigravityRegistry)
	useRealGeminiHome(t)

	c := newAntigravityTestClient(t, "live-antigravity-session", "gemini-2.5-flash", PermissionModeYOLO)
	var deltas deltaLog
	c.OnDelta = deltas.add

	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	history := []Message{{Role: "user", Content: "Reply with exactly the word OK and nothing else."}}
	start := time.Now()
	first, err := c.ChatWithContext(ctx, history, nil)
	turn1 := time.Since(start)
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	t.Logf("turn 1 took %s, content=%q", turn1.Round(time.Millisecond), first.Content)
	if !strings.Contains(first.Content, "OK") {
		t.Fatalf("turn 1 content = %q, want OK", first.Content)
	}

	antigravityRegistryMu.Lock()
	s1 := antigravityRegistry[c.claudeConversationID()]
	antigravityRegistryMu.Unlock()
	if s1 == nil {
		t.Fatal("no registered session after turn 1")
	}
	s1.mu.Lock()
	proc1 := s1.proc
	s1.mu.Unlock()

	history = append(history, Message{Role: "assistant", Content: first.Content},
		Message{Role: "user", Content: "Reply with exactly the word AGAIN and nothing else."})
	start = time.Now()
	second, err := c.ChatWithContext(ctx, history, nil)
	turn2 := time.Since(start)
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	t.Logf("turn 2 took %s, content=%q", turn2.Round(time.Millisecond), second.Content)
	if turn2 >= 14*time.Second {
		t.Fatalf("turn 2 took %s; the process was not reused (handshake is ~14 s)", turn2)
	}

	antigravityRegistryMu.Lock()
	s2 := antigravityRegistry[c.claudeConversationID()]
	antigravityRegistryMu.Unlock()
	s2.mu.Lock()
	proc2 := s2.proc
	s2.mu.Unlock()
	if proc1 == nil || proc1 != proc2 {
		t.Fatal("turn 2 started a new gemini process instead of reusing the first")
	}

	// Cancel mid-stream: a long answer, cancelled after the first streamed text.
	history = append(history, Message{Role: "assistant", Content: second.Content},
		Message{Role: "user", Content: "Count from 1 to 500, one number per line, with no other text."})
	cancelCtx, cancelTurn := context.WithCancel(ctx)
	defer cancelTurn()
	streaming := make(chan struct{})
	var once sync.Once
	c.OnDelta = func(kind, text string) {
		deltas.add(kind, text)
		if strings.TrimSpace(text) != "" {
			once.Do(func() { close(streaming) })
		}
	}
	type result struct {
		msg *Message
		err error
	}
	done := make(chan result, 1)
	crashguard.Go(func() {
		msg, err := c.ChatWithContext(cancelCtx, history, nil)
		done <- result{msg, err}
	})
	select {
	case <-streaming:
	case <-time.After(120 * time.Second):
		t.Fatal("cancel turn never streamed any text")
	}
	cancelStart := time.Now()
	cancelTurn()
	select {
	case r := <-done:
		cancelTook := time.Since(cancelStart)
		if r.err != nil {
			t.Fatalf("cancelled turn returned error: %v", r.err)
		}
		t.Logf("cancel returned in %s after cancel, partial content length=%d", cancelTook.Round(time.Millisecond), len(r.msg.Content))
	case <-time.After(30 * time.Second):
		t.Fatal("cancelled turn did not return within 30 s")
	}
}
