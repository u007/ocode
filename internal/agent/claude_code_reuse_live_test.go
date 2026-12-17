//go:build !windows

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// liveTurnResult is what one live turn returned, with the timing needed to judge
// a Stop.
type liveTurnResult struct {
	Msg        *Message
	Err        error
	Elapsed    time.Duration
	Returned   time.Time
	Deltas     int
	CancelAt   time.Time
	ToolEvents []ExternalToolEvent
}

// TestClaudeCodeReuseLive drives the real claude CLI with reuse on, the way a
// server chat does: one process across turns, a Stop that interrupts a streaming
// reply, a Stop that interrupts a running Bash call, and a final idle close. It is
// gated like TestClaudeCodeBridgeLive: it runs only with OCODE_LIVE_CLAUDE=1 and a
// `claude` binary on PATH, because it spends real model tokens.
func TestClaudeCodeReuseLive(t *testing.T) {
	if os.Getenv("OCODE_LIVE_CLAUDE") != "1" {
		t.Skip("set OCODE_LIVE_CLAUDE=1 to run the live Claude Code reuse test")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("`claude` is not on PATH")
	}
	// TestMain points HOME at a temp tree, where the CLI finds no login. The live
	// CLI must read the real sign-in, so restore the real home for this test.
	u, err := user.Current()
	if err != nil {
		t.Fatalf("current user: %v", err)
	}
	setHomeTree(t, u.HomeDir)

	workDir := t.TempDir()
	if out, err := exec.Command("git", "init", workDir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	var (
		mu       sync.Mutex
		deltas   int
		stop     func(text string, tool *ExternalToolEvent) bool
		cancelFn context.CancelFunc
		cancelAt time.Time
		tools    []ExternalToolEvent
	)
	// fire cancels the running turn once its stop predicate matches. It runs on
	// the CLI reader goroutine, so it only records and cancels.
	fire := func(text string, tool *ExternalToolEvent) {
		mu.Lock()
		defer mu.Unlock()
		if stop == nil || !cancelAt.IsZero() || !stop(text, tool) {
			return
		}
		cancelAt = time.Now()
		cancelFn()
	}

	c := &GenericClient{
		Provider:          "claude-code",
		Model:             "claude-haiku-4-5",
		WorkDir:           workDir,
		PermissionModeFn:  func() PermissionMode { return PermissionModeYOLO },
		ClaudeCodeReuseFn: func() bool { return true },
		ClaudeCodeApproveFn: func(_ context.Context, _ string, _ json.RawMessage, _ string) (bool, json.RawMessage, string) {
			return true, nil, ""
		},
	}
	c.SetOnDelta(func(kind, text string) {
		if kind != "text" {
			return
		}
		mu.Lock()
		deltas++
		mu.Unlock()
		fire(text, nil)
	})
	c.ExternalToolFn = func(ev ExternalToolEvent) {
		mu.Lock()
		tools = append(tools, ev)
		mu.Unlock()
		if !ev.Done {
			fire("", &ev)
		}
	}
	t.Cleanup(c.closeIdleClaudeCodeRun)

	var transcript []Message
	// turn sends prompt as the next user message. stopOn, when set, cancels the
	// turn at the first text delta or tool event it matches.
	turn := func(prompt string, stopOn func(text string, tool *ExternalToolEvent) bool) liveTurnResult {
		transcript = append(transcript, Message{Role: "user", Content: prompt})
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		mu.Lock()
		deltas, stop, cancelFn, cancelAt, tools = 0, stopOn, cancel, time.Time{}, nil
		mu.Unlock()

		start := time.Now()
		msg, err := c.chatClaudeCode(ctx, transcript, nil)
		res := liveTurnResult{Msg: msg, Err: err, Elapsed: time.Since(start), Returned: time.Now()}
		mu.Lock()
		res.Deltas, res.CancelAt, res.ToolEvents = deltas, cancelAt, tools
		stop = nil
		mu.Unlock()
		if err == nil && msg != nil {
			transcript = append(transcript, Message{Role: "assistant", Content: msg.Content})
		}
		return res
	}
	// idlePID returns the pid of the idle process, or 0 when none is idle.
	idlePID := func() int {
		if run := idleRun(c); run != nil {
			return run.cmd.Process.Pid
		}
		return 0
	}

	// (a) A short reply streams as several text deltas, and its process goes idle.
	a := turn("Reply with about 60 words about the color blue. Plain text, no tools.", nil)
	t.Logf("turn a: elapsed=%s deltas=%d pid=%d", a.Elapsed, a.Deltas, idlePID())
	if a.Err != nil {
		t.Fatalf("turn a: %v", a.Err)
	}
	if a.Deltas < 2 {
		t.Errorf("turn a: %d text deltas, want at least 2", a.Deltas)
	}
	pid := idlePID()
	if pid == 0 {
		t.Fatal("turn a: no idle process after a finished turn")
	}

	// (b) The next turn continues the same process and the same conversation.
	b := turn("What was your previous reply about? Answer in one short sentence.", nil)
	if b.Err != nil {
		t.Fatalf("turn b: %v", b.Err)
	}
	t.Logf("turn b: elapsed=%s reply=%q pid=%d", b.Elapsed, b.Msg.Content, idlePID())
	if got := idlePID(); got != pid {
		t.Errorf("turn b: pid %d, want the turn-a process %d", got, pid)
	}
	if !strings.Contains(strings.ToLower(b.Msg.Content), "blue") {
		t.Errorf("turn b: reply %q does not mention the earlier topic", b.Msg.Content)
	}

	// (c) Stop during a long streamed reply: the CLI answers the interrupt, and
	// the same process stays idle.
	c1 := turn("Write a 600-word story about a lighthouse keeper.", func(text string, tool *ExternalToolEvent) bool {
		return tool == nil && text != ""
	})
	latencyC := c1.Returned.Sub(c1.CancelAt)
	t.Logf("turn c: elapsed=%s cancel_to_return=%s deltas=%d err=%v pid=%d", c1.Elapsed, latencyC, c1.Deltas, c1.Err, idlePID())
	if c1.CancelAt.IsZero() {
		t.Fatal("turn c: the reply ended before the first delta could cancel it")
	}
	if !errors.Is(c1.Err, context.Canceled) {
		t.Errorf("turn c: err = %v, want context.Canceled", c1.Err)
	}
	if latencyC > 3*time.Second {
		t.Errorf("turn c: returned %s after Stop, want within 3s", latencyC)
	}
	if got := idlePID(); got != pid {
		t.Fatalf("turn c: idle pid %d, want the same process %d (interrupt not kept)", got, pid)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("turn c: process %d is not alive after the interrupt", pid)
	}

	// (d) Stop while a Bash call runs `sleep 47`. The call must get a Done event,
	// the turn must return, and no sleep may be left behind.
	d := turn("Run the bash command `sleep 47` and tell me when it finishes.", func(_ string, tool *ExternalToolEvent) bool {
		return tool != nil && !tool.Done
	})
	t.Logf("turn d: elapsed=%s cancel_to_return=%s err=%v idle_pid=%d tool_events=%d", d.Elapsed, d.Returned.Sub(d.CancelAt), d.Err, idlePID(), len(d.ToolEvents))
	if d.CancelAt.IsZero() {
		t.Fatal("turn d: the Bash call never started, so Stop was never sent")
	}
	if !errors.Is(d.Err, context.Canceled) {
		t.Errorf("turn d: err = %v, want context.Canceled", d.Err)
	}
	if latency := d.Returned.Sub(d.CancelAt); latency > 3*time.Second {
		t.Errorf("turn d: returned %s after Stop, want within 3s", latency)
	}
	var started ExternalToolEvent
	for _, ev := range d.ToolEvents {
		if !ev.Done {
			started = ev
			break
		}
	}
	doneSent := false
	for _, ev := range d.ToolEvents {
		if ev.Done && ev.CallID == started.CallID && started.CallID != "" {
			doneSent = true
		}
	}
	if !doneSent {
		t.Errorf("turn d: no Done event for the Bash call %q; events=%+v", started.CallID, d.ToolEvents)
	}
	if left := waitForNoSleep47(5 * time.Second); left != "" {
		t.Errorf("turn d: a `sleep 47` process is still running after Stop:\n%s", left)
	}

	// (e) A final turn succeeds, whether or not the process was reused.
	e := turn("Reply with only the word ok.", nil)
	reused := idlePID() == pid
	t.Logf("turn e: elapsed=%s reply=%q pid=%d reused_from_turn_a=%v", e.Elapsed, func() string {
		if e.Msg != nil {
			return e.Msg.Content
		}
		return ""
	}(), idlePID(), reused)
	if e.Err != nil {
		t.Fatalf("turn e: %v", e.Err)
	}
	if e.Msg == nil || strings.TrimSpace(e.Msg.Content) == "" {
		t.Errorf("turn e: empty reply")
	}

	// (f) Closing the idle run kills its process.
	ePID := idlePID()
	if ePID == 0 {
		t.Fatal("turn e: no idle process to close")
	}
	closeAt := time.Now()
	c.closeIdleClaudeCodeRun()
	waitProcessGone(t, ePID)
	t.Logf("turn f: closed pid=%d, gone after %s", ePID, time.Since(closeAt))
}

// waitForNoSleep47 polls for a `sleep 47` process for up to timeout. It returns
// the matching process lines when one is still running at the deadline, or ""
// once none is. The pattern `[s]leep 47` does not match this poll's own command.
func waitForNoSleep47(timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	for {
		out, err := exec.Command("pgrep", "-fl", "[s]leep 47").CombinedOutput()
		if err != nil {
			// pgrep exits 1 when nothing matches.
			return ""
		}
		if time.Now().After(deadline) {
			return strings.TrimSpace(string(out))
		}
		time.Sleep(100 * time.Millisecond)
	}
}
