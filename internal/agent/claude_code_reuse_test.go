//go:build !windows

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/snapshot"
)

// persistentClaudeBody is a fake CLI that serves every turn on one process. It
// appends its pid to FAKE_CLAUDE_STARTS when it starts, so a test can count
// starts. A plain user line gets "turn N" (N counts the lines this process has
// read). A line containing SLOW streams "partial" and waits for the next line.
// TOOLSLOW announces a Bash tool call with no result, and BGSLOW reports a
// running background task first. An interrupt control request gets a
// control_response and an error_during_execution result, unless
// FAKE_IGNORE_INTERRUPT is set. With FAKE_HOLD_INTERRUPT set it touches
// FAKE_INTERRUPT_SEEN and waits for that path before it answers. After a result the fake prints the lines in
// FAKE_CLAUDE_EXTRA, once, then removes the file.
const persistentClaudeBody = copyMCPConfigBody + `echo $$ >> "$FAKE_CLAUDE_STARTS"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
n=0
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"interrupt"'*)
      if [ -z "$FAKE_IGNORE_INTERRUPT" ]; then
        if [ -n "$FAKE_HOLD_INTERRUPT" ]; then
          touch "$FAKE_INTERRUPT_SEEN"
          while [ ! -f "$FAKE_HOLD_INTERRUPT" ]; do sleep 0.01; done
        fi
        printf '%s\n' '{"type":"control_response","response":{"subtype":"success"}}'
        printf '%s\n' '{"type":"result","subtype":"error_during_execution","result":"","is_error":false,"session_id":"sess-1"}'
      fi
      continue ;;
  esac
  n=$((n+1))
  case "$line" in
    *BGSLOW*) printf '%s\n' '{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","description":"watch"}]}' ;;
  esac
  case "$line" in
    *TOOLSLOW*) printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t7","name":"Bash","input":{"command":"sleep 9"}}]}}' ;;
  esac
  case "$line" in
    *SLOW*)
      printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"partial"}]}}'
      continue ;;
  esac
  printf '%s\n' "{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"turn $n\"}]}}"
  printf '%s\n' "{\"type\":\"result\",\"result\":\"turn $n\",\"session_id\":\"sess-1\"}"
  if [ -f "$FAKE_CLAUDE_EXTRA" ]; then cat "$FAKE_CLAUDE_EXTRA"; rm -f "$FAKE_CLAUDE_EXTRA"; fi
done
`

// reuseClient is a claude-code client wired to the persistent fake, with reuse
// on. It returns the client and the file the fake logs its starts to.
func reuseClient(t *testing.T) (*GenericClient, string) {
	t.Helper()
	startsFile := filepath.Join(t.TempDir(), "starts")
	t.Setenv("FAKE_CLAUDE_STARTS", startsFile)
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	t.Setenv("FAKE_CLAUDE_MCP", filepath.Join(t.TempDir(), "mcp.json"))
	t.Setenv("FAKE_CLAUDE_EXTRA", filepath.Join(t.TempDir(), "extra"))
	t.Setenv("FAKE_IGNORE_INTERRUPT", "")
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               t.TempDir(),
		claudeCLIPathOverride: fakeClaude(t, persistentClaudeBody),
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
		ClaudeCodeReuseFn:     func() bool { return true },
	}
	return c, startsFile
}

// turnOf runs one chat turn whose prompt is content.
func turnOf(t *testing.T, c *GenericClient, content string) *Message {
	t.Helper()
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: content}})
	if err != nil {
		t.Fatalf("turn %q: %v", content, err)
	}
	return msg
}

// startPIDs returns the pid of each process the fake has started, in order.
func startPIDs(t *testing.T, file string) []int {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var pids []int
	for _, line := range strings.Fields(string(data)) {
		pid, err := strconv.Atoi(line)
		if err != nil {
			t.Fatalf("starts file has a non-pid line %q", line)
		}
		pids = append(pids, pid)
	}
	return pids
}

// idleRun reads the client's idle slot under its lock.
func idleRun(c *GenericClient) *claudeCodeRun {
	c.claudeRunMu.Lock()
	defer c.claudeRunMu.Unlock()
	return c.claudeRunIdle
}

// waitIdleSlot waits, up to a deadline, until the idle slot is empty.
func waitIdleSlot(t *testing.T, c *GenericClient) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for idleRun(c) != nil {
		if time.Now().After(deadline) {
			t.Fatal("idle process was not dropped")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitProcessGone waits, up to a deadline, until pid has been killed and reaped.
func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("process %d is still alive", pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestClaudeCodeReuseKeepsOneProcessAcrossTurns: two turns share one process.
func TestClaudeCodeReuseKeepsOneProcessAcrossTurns(t *testing.T) {
	c, starts := reuseClient(t)
	if got := turnOf(t, c, "one").Content; got != "turn 1" {
		t.Fatalf("turn 1 = %q", got)
	}
	if got := turnOf(t, c, "two").Content; got != "turn 2" {
		t.Fatalf("turn 2 = %q, want the same process's second turn", got)
	}
	if n := len(startPIDs(t, starts)); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

// TestClaudeCodeWithoutReuseStartsEachTurn: with reuse off the process closes
// after every turn, as before.
func TestClaudeCodeWithoutReuseStartsEachTurn(t *testing.T) {
	c, starts := reuseClient(t)
	c.ClaudeCodeReuseFn = nil
	turnOf(t, c, "one")
	turnOf(t, c, "two")
	if n := len(startPIDs(t, starts)); n != 2 {
		t.Fatalf("starts = %d, want 2", n)
	}
	if idleRun(c) != nil {
		t.Fatal("a process was left idle with reuse off")
	}
}

// TestClaudeCodeReuseStartsFreshOnChangedLaunch: a changed permission mode, model
// or working directory cannot continue the old process.
func TestClaudeCodeReuseStartsFreshOnChangedLaunch(t *testing.T) {
	cases := map[string]func(c *GenericClient){
		"permission mode": func(c *GenericClient) {
			c.PermissionModeFn = func() PermissionMode { return PermissionModeYOLO }
		},
		"model": func(c *GenericClient) { c.Model = "opus" },
		"directory": func(c *GenericClient) {
			c.setActiveCwd(t.TempDir())
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			c, starts := reuseClient(t)
			turnOf(t, c, "one")
			change(c)
			turnOf(t, c, "two")
			if n := len(startPIDs(t, starts)); n != 2 {
				t.Fatalf("starts = %d, want 2 after a changed %s", n, name)
			}
		})
	}
}

// TestClaudeCodeReuseStartsFreshOnSessionMismatch: a stored session id that is
// not the process's own starts a fresh process.
func TestClaudeCodeReuseStartsFreshOnSessionMismatch(t *testing.T) {
	c, starts := reuseClient(t)
	turnOf(t, c, "one")
	c.setClaudeSessionID("some-other-session")
	if got := turnOf(t, c, "two").Content; got != "turn 1" {
		t.Fatalf("turn after mismatch = %q, want a fresh process", got)
	}
	if n := len(startPIDs(t, starts)); n != 2 {
		t.Fatalf("starts = %d, want 2", n)
	}
}

// TestClaudeCodeReuseStartsFreshAfterRewind: a pending rewind drops the CLI history,
// so the idle process must not continue it.
func TestClaudeCodeReuseStartsFreshAfterRewind(t *testing.T) {
	c, starts := reuseClient(t)
	turnOf(t, c, "one")
	c.setClaudeRewindPending(true)
	if got := turnOf(t, c, "two").Content; got != "turn 1" {
		t.Fatalf("turn after rewind = %q, want a fresh process", got)
	}
	if n := len(startPIDs(t, starts)); n != 2 {
		t.Fatalf("starts = %d, want 2", n)
	}
}

// TestClaudeCodeIdleTimeoutKillsProcess: an idle process nobody continues is
// killed after claudeIdleTimeout.
func TestClaudeCodeIdleTimeoutKillsProcess(t *testing.T) {
	old := claudeIdleTimeout
	claudeIdleTimeout = 50 * time.Millisecond
	t.Cleanup(func() { claudeIdleTimeout = old })
	c, starts := reuseClient(t)
	turnOf(t, c, "one")
	pids := startPIDs(t, starts)
	waitIdleSlot(t, c)
	waitProcessGone(t, pids[0])
}

// TestClaudeCodeShutdownKillsIdleProcess: Agent.Shutdown, which /new, /clear and
// eviction all run, closes the idle process.
func TestClaudeCodeShutdownKillsIdleProcess(t *testing.T) {
	c, starts := reuseClient(t)
	a := newTestAgent(nil, nil, nil, nil)
	a.client = c
	a.bindClaudeCodeClientHooks(c)
	a.SetClaudeCodeReuse(true)
	turnOf(t, c, "one")
	pids := startPIDs(t, starts)
	if idleRun(c) == nil {
		t.Fatal("no idle process after the turn")
	}
	a.Shutdown()
	if idleRun(c) != nil {
		t.Fatal("Shutdown left an idle process in the slot")
	}
	waitProcessGone(t, pids[0])
}

// TestClaudeCodeUnsolicitedOutputKillsIdleProcess: output the CLI produces with no
// turn behind it is never handed to the next turn. The process is dropped, and the
// next turn gets a correct reply from a fresh one.
func TestClaudeCodeUnsolicitedOutputKillsIdleProcess(t *testing.T) {
	c, starts := reuseClient(t)
	extra := os.Getenv("FAKE_CLAUDE_EXTRA")
	if err := os.WriteFile(extra, []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"STALE"}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turnOf(t, c, "one")
	waitIdleSlot(t, c)
	if got := turnOf(t, c, "two").Content; got != "turn 1" {
		t.Fatalf("turn 2 = %q, want a fresh reply", got)
	}
	if n := len(startPIDs(t, starts)); n != 2 {
		t.Fatalf("starts = %d, want 2", n)
	}
}

// TestClaudeCodeLateHookWhileIdleIsHarmless: a hook result that lands after the
// result is dropped or shown with the next turn, and the process is still reused.
func TestClaudeCodeLateHookWhileIdleIsHarmless(t *testing.T) {
	c, starts := reuseClient(t)
	extra := os.Getenv("FAKE_CLAUDE_EXTRA")
	if err := os.WriteFile(extra, []byte(`{"type":"system","subtype":"hook_response","hook_name":"Stop:Command","hook_event":"Stop","output":"","stdout":"","stderr":"","exit_code":0,"outcome":"success"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turnOf(t, c, "one")
	if got := turnOf(t, c, "two").Content; got != "turn 2" {
		t.Fatalf("turn 2 = %q, want the reused process", got)
	}
	if n := len(startPIDs(t, starts)); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

// TestClaudeCodeStopInterruptsAndReusesProcess: Stop interrupts the turn, the
// process survives, and the next turn runs in it.
func TestClaudeCodeStopInterruptsAndReusesProcess(t *testing.T) {
	c, starts := reuseClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	c.SetOnDelta(func(kind, text string) {
		if kind == "text" && text == "partial" {
			once.Do(cancel)
		}
	})
	_, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "SLOW"}}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped turn err = %v, want context.Canceled", err)
	}
	c.SetOnDelta(nil)
	if idleRun(c) == nil {
		t.Fatal("the interrupted process was not kept")
	}
	if got := turnOf(t, c, "two").Content; got != "turn 2" {
		t.Fatalf("turn after interrupt = %q, want the reused process", got)
	}
	if n := len(startPIDs(t, starts)); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

// stopAfterPartial runs a turn whose prompt is content and cancels it once the
// partial text has streamed. It returns the error and the external tool events.
func stopAfterPartial(t *testing.T, c *GenericClient, content string) (error, []ExternalToolEvent) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	c.SetOnDelta(func(kind, text string) {
		if kind == "text" && text == "partial" {
			once.Do(cancel)
		}
	})
	var events []ExternalToolEvent
	c.ExternalToolFn = func(ev ExternalToolEvent) { events = append(events, ev) }
	_, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: content}}, nil)
	c.SetOnDelta(nil)
	return err, events
}

// TestClaudeCodeShutdownDuringInterruptClosesProcess: Shutdown lands while the
// turn is still waiting for the CLI's interrupt result. The result arrives only
// after Shutdown has returned, and the process must still be closed then.
func TestClaudeCodeShutdownDuringInterruptClosesProcess(t *testing.T) {
	old := claudeInterruptTimeout
	claudeInterruptTimeout = 30 * time.Second
	t.Cleanup(func() { claudeInterruptTimeout = old })
	c, starts := reuseClient(t)
	seen := filepath.Join(t.TempDir(), "seen")
	release := filepath.Join(t.TempDir(), "release")
	t.Setenv("FAKE_HOLD_INTERRUPT", release)
	t.Setenv("FAKE_INTERRUPT_SEEN", seen)
	a := newTestAgent(nil, nil, nil, nil)
	a.client = c
	a.bindClaudeCodeClientHooks(c)
	a.SetClaudeCodeReuse(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	c.SetOnDelta(func(kind, text string) {
		if kind == "text" && text == "partial" {
			once.Do(cancel)
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "SLOW"}}, nil)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(seen); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the CLI never received the interrupt")
		}
		time.Sleep(5 * time.Millisecond)
	}
	pids := startPIDs(t, starts)
	a.Shutdown()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitErr(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if idleRun(c) != nil {
		t.Fatal("a process parked after Shutdown was left in the idle slot")
	}
	waitProcessGone(t, pids[0])
}

// TestClaudeCodeStopWithBackgroundTaskKills: a background task still running
// cannot be interrupted, so Stop kills the process.
func TestClaudeCodeStopWithBackgroundTaskKills(t *testing.T) {
	c, starts := reuseClient(t)
	err, _ := stopAfterPartial(t, c, "BGSLOW")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if idleRun(c) != nil {
		t.Fatal("a process with a background task was kept")
	}
	waitProcessGone(t, startPIDs(t, starts)[0])
}

// TestClaudeCodeStopWithoutInterruptReplyKills: a CLI that never answers the
// interrupt is killed after claudeInterruptTimeout.
func TestClaudeCodeStopWithoutInterruptReplyKills(t *testing.T) {
	old := claudeInterruptTimeout
	claudeInterruptTimeout = 100 * time.Millisecond
	t.Cleanup(func() { claudeInterruptTimeout = old })
	c, starts := reuseClient(t)
	t.Setenv("FAKE_IGNORE_INTERRUPT", "1")
	err, _ := stopAfterPartial(t, c, "SLOW")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if idleRun(c) != nil {
		t.Fatal("a process that ignored the interrupt was kept")
	}
	waitProcessGone(t, startPIDs(t, starts)[0])
}

// TestClaudeCodeStopWithApprovalInFlightKills: an approval still waiting for the
// user blocks the interrupt, so Stop kills the process instead.
func TestClaudeCodeStopWithApprovalInFlightKills(t *testing.T) {
	c, starts := reuseClient(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	t.Cleanup(func() { close(release) })
	c.ClaudeCodeApproveFn = func(ctx context.Context, toolName string, input json.RawMessage, toolUseID string) (bool, json.RawMessage, string) {
		startOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
		}
		return false, nil, "not now"
	}
	mcpCfg := os.Getenv("FAKE_CLAUDE_MCP")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	partial := make(chan struct{})
	var partialOnce sync.Once
	c.SetOnDelta(func(kind, text string) {
		if kind == "text" && text == "partial" {
			partialOnce.Do(func() { close(partial) })
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := c.chatClaudeCode(ctx, []Message{{Role: "user", Content: "APPROVE SLOW"}}, nil)
		done <- err
	}()
	waitChan(t, partial, "partial text")
	// The bridge's own config names its URL and token, so the test can ask the
	// approval question the way the CLI would.
	raw, err := os.ReadFile(mcpCfg)
	if err != nil {
		t.Fatalf("mcp config copy: %v", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	server := cfg.MCPServers["ocode"]
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"approve","arguments":{"tool_name":"Bash","input":{"command":"ls"},"tool_use_id":"t9"}}}`
	req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", server.Headers["Authorization"])
	go func() {
		if resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	waitChan(t, started, "the approval to start")
	cancel()
	err = waitErr(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if idleRun(c) != nil {
		t.Fatal("a process with an approval in flight was kept")
	}
	waitProcessGone(t, startPIDs(t, starts)[0])
}

// TestClaudeCodeStopClosesOpenToolRows: a tool row the turn announced with no
// result gets a cancelled Done event, on the interrupt path and on the kill path.
func TestClaudeCodeStopClosesOpenToolRows(t *testing.T) {
	t.Run("interrupt", func(t *testing.T) {
		c, _ := reuseClient(t)
		err, events := stopAfterPartial(t, c, "TOOLSLOW")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		assertCancelledRow(t, events)
		if idleRun(c) == nil {
			t.Fatal("the interrupt path did not keep the process")
		}
	})
	t.Run("kill", func(t *testing.T) {
		c, _ := reuseClient(t)
		err, events := stopAfterPartial(t, c, "BGSLOW TOOLSLOW")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		assertCancelledRow(t, events)
	})
}

func assertCancelledRow(t *testing.T, events []ExternalToolEvent) {
	t.Helper()
	var started, cancelled bool
	for _, ev := range events {
		if ev.CallID != "t7" {
			continue
		}
		if !ev.Done {
			started = true
			continue
		}
		if ev.Output == "cancelled" {
			cancelled = true
		}
	}
	if !started || !cancelled {
		t.Fatalf("tool t7 started=%v cancelled=%v in %+v", started, cancelled, events)
	}
}

// TestClaudeCodeReuseLeavesEditsBetweenTurnsUnrecorded: a file the user edits
// between turns is not recorded as a change Claude made.
func TestClaudeCodeReuseLeavesEditsBetweenTurnsUnrecorded(t *testing.T) {
	c, _ := reuseClient(t)
	registry := changes.NewRegistry()
	store := snapshot.NewStore(snapshot.NewAgentID(), t.TempDir())
	if err := registry.AttachSnapshotStore("main", store); err != nil {
		t.Fatal(err)
	}
	c.Changes = registry
	c.SnapshotStore = store
	turnOf(t, c, "one")
	if err := os.WriteFile(filepath.Join(c.WorkDir, "user.txt"), []byte("typed by the user\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turnOf(t, c, "two")
	for _, change := range registry.List() {
		if strings.HasSuffix(change.OriginalPath, "user.txt") {
			t.Fatalf("the user's edit was recorded as Claude's: %+v", change)
		}
	}
}

// TestClaudeCodeReusedRunThatRefusesPromptIsRestarted: a process that cannot take
// the prompt is replaced, and the prompt is sent once more to the fresh one.
func TestClaudeCodeReusedRunThatRefusesPromptIsRestarted(t *testing.T) {
	c, starts := reuseClient(t)
	turnOf(t, c, "one")
	run := idleRun(c)
	if run == nil {
		t.Fatal("no idle process to break")
	}
	if err := run.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if got := turnOf(t, c, "two").Content; got != "turn 1" {
		t.Fatalf("turn after refused prompt = %q, want a fresh process", got)
	}
	if n := len(startPIDs(t, starts)); n != 2 {
		t.Fatalf("starts = %d, want 2", n)
	}
}

// TestClaudeCodeApprovalRefusedWhileIdle: an approval that reaches an idle run is
// refused, not answered.
func TestClaudeCodeApprovalRefusedWhileIdle(t *testing.T) {
	turn := newClaudeCodeTurn(nil)
	turn.setState(claudeTurnIdle)
	asked := false
	wrapped := claudeCodeApproveForTurn(func(context.Context, string, json.RawMessage, string) (bool, json.RawMessage, string) {
		asked = true
		return true, nil, ""
	}, turn)
	allowed, _, message := wrapped(context.Background(), "Bash", nil, "t1")
	if allowed || asked || message != claudeCodeApprovalRefused {
		t.Fatalf("allowed=%v asked=%v message=%q", allowed, asked, message)
	}
}

func waitChan(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func waitErr(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the chat turn to return")
		return nil
	}
}
