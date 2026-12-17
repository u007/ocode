package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/profileenv"
)

// Reuse keeps one claude CLI process between the turns of a server chat, so the
// CLI's own conversation and prompt cache carry over. A finished turn goes idle
// instead of closing stdin; the next turn takes the process over. Only server
// chats opt in (SetClaudeCodeReuse); every other caller closes its process after
// each turn, as before.

// claudeIdleTimeout ends an idle process that no turn has continued. A var so
// tests can shorten it.
var claudeIdleTimeout = 10 * time.Minute

// claudeInterruptTimeout bounds how long a stopped turn waits for the CLI's
// interrupted result before the process is killed. A var so tests can shorten it.
var claudeInterruptTimeout = 3 * time.Second

var claudeInterruptSeq atomic.Uint64

// claudeCodeApprovalRefused is the reason an approval gets when no turn is active.
const claudeCodeApprovalRefused = "ocode has no active turn for this Claude Code session, so the request was refused"

// claudeTurnState says whether a run may answer approvals.
type claudeTurnState int

const (
	// claudeTurnActive: a turn is running, so approvals are answered.
	claudeTurnActive claudeTurnState = iota
	// claudeTurnIdle: the CLI waits between turns, so approvals are refused.
	claudeTurnIdle
	// claudeTurnInterrupted: a Stop is draining the CLI, so approvals are refused.
	claudeTurnInterrupted
)

// externalCall is a tool call announced to the host that has no result yet.
type externalCall struct {
	id   string
	tool string
}

// SetClaudeCodeReuse turns on keeping the claude CLI process between turns. It is
// read at call time, so it applies to a client already bound to this agent.
func (a *Agent) SetClaudeCodeReuse(on bool) {
	a.claudeCodeReuse.Store(on)
}

// claudeReuseOn reports whether this client may keep its process between turns.
// A side query never does: its forked session must not be resumed.
func (c *GenericClient) claudeReuseOn() bool {
	return !c.claudeSideQuery && c.ClaudeCodeReuseFn != nil && c.ClaudeCodeReuseFn()
}

// claudeRunEnv is the working directory and environment a CLI start uses. The
// launch key compares them, so a reused run and a fresh start see the same ones.
func (c *GenericClient) claudeRunEnv() (string, []string) {
	cmd := &exec.Cmd{Dir: c.claudeRunDir()}
	// CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR makes the CLI return Bash to the
	// project dir after every command, so a `cd` cannot drift the cwd that ocode
	// judges commands against.
	cmd.Env = append(withLoginShellPath(cleanEnvForTerminal()), "CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR=1")
	profileenv.Apply(cmd)
	return cmd.Dir, cmd.Env
}

// claudeLaunchKey identifies what a CLI start depends on besides its session id:
// the permission mode, model, effort, working directory and full environment.
func claudeLaunchKey(mode, model string, budget int, dir string, env []string) string {
	return strings.Join(append([]string{mode, model, claudeCodeEffort(budget), dir}, env...), "\x00")
}

// claudeCanGoIdle reports whether a finished turn may leave its process running.
// An error or an empty result keeps the existing close-and-report path.
func (c *GenericClient) claudeCanGoIdle(ctx context.Context, seg *claudeCodeSegment) bool {
	return c.claudeReuseOn() && !seg.resultIsError && strings.TrimSpace(seg.content()) != "" && ctx.Err() == nil
}

// goIdleClaudeCodeSegment ends a finished turn without closing its process. The
// turn's changes are recorded now, so the edits the user makes before the next
// turn are not attributed to Claude.
func (c *GenericClient) goIdleClaudeCodeSegment(run *claudeCodeRun, seg *claudeCodeSegment) (*Message, error) {
	msg := c.buildClaudeCodeMessage(run, seg)
	run.finishChanges(0)
	c.parkClaudeCodeIdle(run)
	return msg, nil
}

// parkClaudeCodeIdle holds run as this client's idle process, and starts the
// watcher that drops it on anything the CLI does unprompted.
func (c *GenericClient) parkClaudeCodeIdle(run *claudeCodeRun) {
	run.idle = true
	run.turn.setState(claudeTurnIdle)
	run.watchStop = make(chan struct{})
	run.watchDone = make(chan struct{})
	c.claudeRunMu.Lock()
	stale := c.claudeRunIdle
	c.claudeRunIdle = run
	c.claudeRunMu.Unlock()
	if stale != nil {
		// Only one idle process can exist: a second would orphan the first.
		emitDebug("CLAUDE-CODE", "an idle run was still held; killing it")
		stale.kill()
	}
	c.watchIdleClaudeCodeRun(run, claudeIdleTimeout)
	// Shutdown can run while this turn was still interrupting. It turns reuse off
	// before it closes the slot, so a run parked after that close is closed here
	// instead of living out the idle timeout.
	if !c.claudeReuseOn() {
		c.closeIdleClaudeCodeRun()
	}
}

// watchIdleClaudeCodeRun is the single reader of an idle process's stdout. Output
// that belongs to no turn ends the run. So does the idle timeout. A taker stops it
// with watchStop and waits for watchDone before it reads the run.
func (c *GenericClient) watchIdleClaudeCodeRun(run *claudeCodeRun, idleTimeout time.Duration) {
	crashguard.Go(func() {
		defer close(run.watchDone)
		timer := time.NewTimer(idleTimeout)
		defer timer.Stop()
		for {
			select {
			case <-run.watchStop:
				c.noteIdleLinesOnHandOff(run)
				return
			case <-timer.C:
				c.dropIdleRun(run)
				return
			case line, ok := <-run.lines:
				if !ok || !claudeIdleIgnorable(line) {
					c.dropIdleRun(run)
					return
				}
			}
		}
	})
}

// noteIdleLinesOnHandOff reads the lines the CLI has already written, without
// waiting. An unprompted line means the process did work no turn asked for, so
// the run is marked stale and the next turn kills it.
func (c *GenericClient) noteIdleLinesOnHandOff(run *claudeCodeRun) {
	for {
		select {
		case line, ok := <-run.lines:
			if !ok || !claudeIdleIgnorable(line) {
				c.claudeRunMu.Lock()
				run.stale = true
				c.claudeRunMu.Unlock()
				return
			}
		default:
			return
		}
	}
}

// dropIdleRun ends an idle run the watcher or its timeout has condemned. It kills
// the run only when the run is still in the slot. Otherwise a taker owns it, and
// the taker kills it after the watcher exits.
func (c *GenericClient) dropIdleRun(run *claudeCodeRun) {
	c.claudeRunMu.Lock()
	owner := c.claudeRunIdle == run
	if owner {
		c.claudeRunIdle = nil
	} else {
		run.stale = true
	}
	c.claudeRunMu.Unlock()
	if owner {
		run.kill()
	}
}

// claudeIdleIgnorable reports whether an idle process's stdout line is one the
// CLI emits without a turn: control responses, rate notices, system events and a
// late hook result are dropped. A background task that started is not ignorable.
func claudeIdleIgnorable(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return true
	}
	var ev struct {
		Type    string            `json:"type"`
		Subtype string            `json:"subtype"`
		Tasks   []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return false
	}
	switch ev.Type {
	case "control_response", "rate_limit_event":
		return true
	case "system":
		if ev.Subtype == "background_tasks_changed" {
			return len(ev.Tasks) == 0
		}
		return true
	}
	return false
}

// takeIdleClaudeCodeRun returns the idle process for the next turn, or nil when
// the caller must start a fresh one. The process is returned only if it continues
// this conversation exactly as a --resume start would. Any other idle process is
// killed.
func (c *GenericClient) takeIdleClaudeCodeRun(claudeMode string, rewind bool) *claudeCodeRun {
	c.claudeRunMu.Lock()
	run := c.claudeRunIdle
	c.claudeRunIdle = nil
	c.claudeRunMu.Unlock()
	if run == nil {
		return nil
	}
	// The watcher must exit before this turn reads run.lines, or the two would
	// race for the same output.
	close(run.watchStop)
	<-run.watchDone
	c.claudeRunMu.Lock()
	stale := run.stale
	c.claudeRunMu.Unlock()
	if stale || rewind || !c.claudeReuseOn() || run.mode != claudeMode ||
		run.sessionID == "" || run.sessionID != c.claudeSessionIDValue() {
		run.kill()
		return nil
	}
	dir, env := c.claudeRunEnv()
	if run.launchKey != claudeLaunchKey(claudeMode, c.Model, c.ThinkingBudget, dir, env) {
		run.kill()
		return nil
	}
	return run
}

// resumeIdleClaudeCodeRun starts the next turn on an idle run. The turn gets its
// own per-turn state, and its file baseline is taken now, so the edits made while
// the process was idle are not recorded as Claude's.
func (c *GenericClient) resumeIdleClaudeCodeRun(run *claudeCodeRun, messages []Message) {
	run.idle = false
	run.toolNames = map[string]string{}
	run.toolInputs = map[string]map[string]any{}
	run.captures.clear()
	run.bgTasks = 0
	run.openTools = nil
	if run.recorder != nil {
		run.baseline = run.recorder.Pre()
	}
	run.turn.resumeActive(messages)
}

// closeIdleClaudeCodeRun kills the idle process, if any. The watcher notices the
// closed output and leaves without touching the run again.
func (c *GenericClient) closeIdleClaudeCodeRun() {
	c.claudeRunMu.Lock()
	run := c.claudeRunIdle
	c.claudeRunIdle = nil
	c.claudeRunMu.Unlock()
	if run != nil {
		run.kill()
	}
}

// closeIdleClaudeCodeRun kills the agent's idle claude-code process, if any.
func (a *Agent) closeIdleClaudeCodeRun() {
	if gc, ok := a.clientSnapshot().(*GenericClient); ok {
		gc.closeIdleClaudeCodeRun()
	}
}

// stopClaudeCodeSegment ends a call whose context was cancelled. With reuse on and
// the CLI free of background work, it asks the CLI to interrupt the turn and keeps
// the process if the interrupt lands. Otherwise it kills the run. Either way the
// open tool rows are closed first.
func (c *GenericClient) stopClaudeCodeSegment(ctx context.Context, run *claudeCodeRun, waiting bool) {
	canInterrupt := c.claudeReuseOn() && !waiting && run.bgTasks == 0 &&
		!errors.Is(ctx.Err(), context.DeadlineExceeded) && run.turn.beginInterrupt()
	c.cancelOpenExternalTools(run)
	if canInterrupt && c.interruptClaudeCodeRun(run) {
		run.finishChanges(1)
		c.parkClaudeCodeIdle(run)
		return
	}
	run.kill()
}

// interruptClaudeCodeRun asks the CLI to stop the turn in flight and waits for its
// result. It returns true when the process is ready for the next turn. It returns
// false when the run must be killed: no result in time, a background task started,
// or the pipe failed.
func (c *GenericClient) interruptClaudeCodeRun(run *claudeCodeRun) bool {
	if !run.stdinOpen {
		return false
	}
	payload, err := json.Marshal(map[string]any{
		"type":       "control_request",
		"request_id": fmt.Sprintf("ocode-interrupt-%d", claudeInterruptSeq.Add(1)),
		"request":    map[string]any{"subtype": "interrupt"},
	})
	if err != nil {
		return false
	}
	// The write runs aside, so a stuck pipe cannot hold the drain past its timeout.
	writeDone := make(chan error, 1)
	crashguard.Go(func() {
		_, werr := run.stdin.Write(append(payload, '\n'))
		writeDone <- werr
	})
	pendingWrite := (<-chan error)(writeDone)
	timer := time.NewTimer(claudeInterruptTimeout)
	defer timer.Stop()
	for {
		select {
		case werr := <-pendingWrite:
			if werr != nil {
				emitDebug("CLAUDE-CODE", fmt.Sprintf("interrupt: write failed: %v", werr))
				return false
			}
			pendingWrite = nil
		case <-timer.C:
			emitDebug("CLAUDE-CODE", "interrupt: no result in time; killing the run")
			return false
		case line, ok := <-run.lines:
			if !ok {
				return false
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var ev map[string]any
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			switch ev["type"] {
			case "system":
				switch ev["subtype"] {
				case "init":
					if sid, ok := ev["session_id"].(string); ok && sid != "" {
						run.sessionID = sid
						c.persistClaudeSessionID(sid)
					}
				case "background_tasks_changed":
					if tasks, _ := ev["tasks"].([]any); len(tasks) > 0 {
						return false
					}
				}
			case "user":
				msg, _ := ev["message"].(map[string]any)
				content, _ := msg["content"].([]any)
				for _, cb := range content {
					b, _ := cb.(map[string]any)
					if b["type"] == "tool_result" {
						id, _ := b["tool_use_id"].(string)
						run.captures.finish(id)
					}
				}
			case "result":
				if sid, ok := ev["session_id"].(string); ok && run.sessionID == "" {
					run.sessionID = sid
					c.persistClaudeSessionID(sid)
				}
				return true
			}
		}
	}
}

// cancelOpenExternalTools tells the host that each announced call with no result
// is over, so no live row stays "running".
func (c *GenericClient) cancelOpenExternalTools(run *claudeCodeRun) {
	for _, call := range run.openTools {
		c.sendExternalTool(ExternalToolEvent{CallID: call.id, Tool: call.tool, Output: "cancelled", Done: true})
	}
	run.openTools = nil
}

// closeExternalCall forgets an announced call once its result arrives.
func (r *claudeCodeRun) closeExternalCall(id string) {
	for i, call := range r.openTools {
		if call.id == id {
			r.openTools = append(r.openTools[:i], r.openTools[i+1:]...)
			return
		}
	}
}

// beginApproval counts an approval in flight. It refuses unless the turn is
// active, so a request that reaches an idle or interrupted process gets no answer.
func (t *claudeCodeTurn) beginApproval() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != claudeTurnActive {
		return false
	}
	t.approvals++
	return true
}

// endApproval releases an approval counted by beginApproval.
func (t *claudeCodeTurn) endApproval() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.approvals--
}

// beginInterrupt moves an active turn to interrupted, unless an approval is in
// flight. The check and the change are one step, so no approval can start after it.
func (t *claudeCodeTurn) beginInterrupt() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != claudeTurnActive || t.approvals > 0 {
		return false
	}
	t.state = claudeTurnInterrupted
	return true
}

// setState records whether the run is idle or active for approvals.
func (t *claudeCodeTurn) setState(state claudeTurnState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state = state
}

// resumeActive starts the next turn on this run. The messages, judge answers and
// notices are per turn, and the state becomes active in the same step, so an
// approval never sees a half-started turn.
func (t *claudeCodeTurn) resumeActive(messages []Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = messages
	t.judgeAnswers = 0
	t.judgeNotices = nil
	t.state = claudeTurnActive
}
