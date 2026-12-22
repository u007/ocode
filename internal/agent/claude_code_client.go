package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/profileenv"
)

// ClaudeCodeSessionMetadataKey is the session-metadata key holding the Claude
// Code CLI session id. It is persisted with the ocode transcript because
// ocode sends only the latest user turn on each call; losing the id silently
// loses the conversation inside Claude Code.
const ClaudeCodeSessionMetadataKey = "claude_code_session_id"

// ClaudeCodeConfigDirMetadataKey is the session-metadata key holding the
// CLAUDE_CONFIG_DIR that was in effect when the Claude Code session id was
// created. Used to detect config-folder changes across restarts.
const ClaudeCodeConfigDirMetadataKey = "claude_code_config_dir"

// ClaudeCodeRewindMetadataKey marks a committed rewind whose next turn must
// start a fresh CLI conversation. It is set with the transcript shrink and
// cleared when the new CLI session id is captured, so a restart between the
// two still starts fresh instead of resuming the abandoned session.
const ClaudeCodeRewindMetadataKey = "claude_code_rewind_pending"

// MarkClaudeCodeRewind arms the marker on a session metadata map; the next
// turn must start a fresh CLI conversation. ClearClaudeCodeRewind removes it
// when the fresh CLI session id is captured. Every writer of the marker goes
// through these two helpers so the rule changes in one place.
func MarkClaudeCodeRewind(md map[string]any) {
	md[ClaudeCodeRewindMetadataKey] = true
}

// ClearClaudeCodeRewind removes the rewind marker from session metadata: the
// captured CLI session id proves the rewind was consumed.
func ClearClaudeCodeRewind(md map[string]any) {
	delete(md, ClaudeCodeRewindMetadataKey)
}

// ArmClaudeCodeRewind drops the stored CLI session id and arms the rewind marker
// in one metadata edit, so the next Claude Code turn starts fresh and replays the
// kept transcript. Every writer that abandons a CLI conversation goes through it.
func ArmClaudeCodeRewind(md map[string]any) {
	delete(md, ClaudeCodeSessionMetadataKey)
	MarkClaudeCodeRewind(md)
}

// ClaudeCodeModelAliases are the model aliases the installed CLI accepts.
// Shared by the TUI advisor section and the main-model picker so the two lists
// cannot drift.
var ClaudeCodeModelAliases = []string{
	"claude-sonnet-4-6",
	"claude-sonnet-5",
	"claude-sonnet-5-5",
	"claude-sonnet-5-6",
	"claude-opus-4-8",
	"claude-opus-4-7",
	"claude-opus-5",
	"claude-opus-5-5",
	"claude-opus-5-6",
	"claude-haiku-4-5",
	"claude-haiku-5-5",
	"claude-fable-5",
	"claude-fable-5.2",
}

// ClaudeCodeAvailable reports whether the installed CLI can be resolved.
func ClaudeCodeAvailable() bool {
	_, err := exec.LookPath(claudeCLIPath())
	return err == nil
}

// IsClaudeCodeModel reports whether a qualified provider/model id selects the
// external Claude Code CLI harness. One predicate for every caller that must
// hide a control the CLI does not honour (currently temperature).
func IsClaudeCodeModel(modelID string) bool {
	return strings.HasPrefix(modelID, "claude-code/")
}

// ClaudeCodeMainModelIDs returns the selectable main-model ids when the CLI is
// installed. Empty when it is absent, so a picker never offers a model that
// cannot run.
func ClaudeCodeMainModelIDs() []string {
	if !ClaudeCodeAvailable() {
		return nil
	}
	ids := make([]string, 0, len(ClaudeCodeModelAliases))
	for _, model := range ClaudeCodeModelAliases {
		ids = append(ids, "claude-code/"+model)
	}
	return ids
}

// ClaudeCodeSessionStore persists and restores the Claude Code CLI session id
// for one ocode session. The session package registers the implementation
// through SetClaudeCodeSessionStore, keeping internal/agent free of a session
// import cycle (session already imports agent).
type ClaudeCodeSessionStore struct {
	Load func(projectRoot, sessionID string) (string, error)
	Save func(projectRoot, sessionID, claudeSessionID string) error
	// SaveClaudeConfigDir persists the CLAUDE_CONFIG_DIR that was in effect
	// when the session id was created. Nil means not supported.
	SaveClaudeConfigDir func(projectRoot, sessionID, claudeConfigDir string) error
	// LoadClaudeConfigDir returns the CLAUDE_CONFIG_DIR that was in effect
	// when the session id was created, or "" when unknown (ids saved before
	// this field existed). Nil means not supported.
	LoadClaudeConfigDir func(projectRoot, sessionID string) (string, error)
	// RewindPending reports whether a committed rewind awaits its next turn.
	// A nil function means no persisted rewind marker.
	RewindPending func(projectRoot, sessionID string) (bool, error)
}

var claudeCodeSessionStore atomic.Pointer[ClaudeCodeSessionStore]

// SetClaudeCodeSessionStore installs the process-wide session-id store. A nil
// store disables persistence (useful in package tests).
func SetClaudeCodeSessionStore(store *ClaudeCodeSessionStore) {
	claudeCodeSessionStore.Store(store)
}

func currentClaudeCodeSessionStore() *ClaudeCodeSessionStore {
	return claudeCodeSessionStore.Load()
}

// chatClaudeCode runs the Claude Code CLI (claude -p) in stream-json mode and
// streams assistant deltas through c.OnDelta. The Claude Code session id is
// captured from the init event and reused on later turns via --resume, so the
// conversation retains its own history inside Claude Code (ocode only forwards
// the latest user turn).
func (c *GenericClient) chatClaudeCode(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	// Refuse a remote project's path: WorkDir names a directory on the SSH/WSL
	// host, while the claude binary this process would start runs locally.
	if c.ProjectHost != "" {
		return nil, fmt.Errorf("claude-code: remote project %q is not supported; run the chat on its host", c.ProjectHost)
	}
	// A mode callback is mandatory: a background/side client that never received
	// one must not fall through to a permissive default.
	if c.PermissionModeFn == nil {
		return nil, fmt.Errorf("claude-code: permission mode is unavailable; refusing to run")
	}
	claudeMode, err := claudeCodePermissionMode(c.PermissionModeFn())
	if err != nil {
		return nil, err
	}
	// A side query may read the forked session but never edit or run commands,
	// whatever the main chat's mode (bypassPermissions would otherwise allow it).
	if c.claudeSideQuery {
		claudeMode = "plan"
	}

	// Concatenate every user message since the last assistant message so a
	// synthetic tail block ([ocode:todo], [ocode:discovery], ...) cannot be
	// mistaken for the human prompt.
	var userParts []string
	var userImages []Image
	lastUserStart := len(messages)
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "assistant" {
			break
		}
		if messages[i].Role != "user" {
			continue
		}
		if strings.TrimSpace(messages[i].Content) != "" {
			userParts = append([]string{messages[i].Content}, userParts...)
		}
		if len(messages[i].Images) > 0 {
			userImages = append(append([]Image(nil), messages[i].Images...), userImages...)
		}
		if strings.TrimSpace(messages[i].Content) != "" || len(messages[i].Images) > 0 {
			lastUserStart = i
		}
	}
	lastUser := strings.TrimSpace(strings.Join(userParts, "\n\n"))
	if lastUser == "" && len(userImages) == 0 {
		return nil, fmt.Errorf("claude-code: no user message to send")
	}

	// A run parked on a background task continues in place. A changed permission
	// mode ends it: the CLI keeps the mode it started with, so the bridge and the
	// CLI's own prompts must not be carried over silently.
	reusedIdle := false
	run := c.takeParkedClaudeCodeRun()
	if run != nil && run.mode != claudeMode {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("permission mode is now %s: ending the parked run", claudeMode))
		run.kill()
		run = nil
	}
	if run != nil {
		run.turn.setMessages(messages)
	} else {
		// Resolve the rewind marker BEFORE hydrating the stored id: a failed
		// metadata write at rewind time leaves the old id persisted, and
		// hydrating it first would clear the marker and resume the conversation
		// the rewind truncated away.
		rewind := c.takeClaudeRewindPending()
		if !rewind && c.claudeSessionIDValue() == "" {
			rewind = c.hydrateClaudeRewindPending()
		}
		if rewind {
			c.setClaudeSessionID("")
		} else {
			c.hydrateClaudeSessionID()
		}
		// A committed rewind intentionally drops CLI history: start fresh and
		// replay the kept turns. Without the marker a missing id with earlier
		// turns stays a hard error, so history is never lost silently — unless
		// the profile's claude_config_dir changed, in which case the stored id
		// is stale and starting fresh is correct.
		if c.claudeSessionIDValue() == "" && hasPriorClaudeConversation(messages) && !rewind {
			currentDir := profileenv.ClaudeConfigDir(c.WorkDir)
			if currentDir == c.claudeConfigDirValue() {
				return nil, fmt.Errorf("claude-code: the stored Claude session id is missing, so earlier turns cannot be resumed; start a new chat")
			}
			// claude_config_dir changed: the stored id is stale, start fresh.
			c.setClaudeSessionID("")
			c.setClaudeConfigDir("")
		}
		if rewind && lastUserStart > 0 {
			lastUser = claudeCodeRewindContext(messages[:lastUserStart]) + "\n\n" + lastUser
		}
		// A process a finished turn left idle continues the conversation when it can
		// take this turn exactly as a --resume start would. Otherwise start afresh.
		run = c.takeIdleClaudeCodeRun(claudeMode, rewind)
		reusedIdle = run != nil
		if run == nil {
			run, err = c.startClaudeCodeRun(claudeMode, messages)
			if err != nil {
				return nil, err
			}
		} else {
			c.resumeIdleClaudeCodeRun(run, messages)
		}
	}
	err = run.send(lastUser, userImages)
	if err != nil && reusedIdle {
		// The reused process refused the prompt, for example because it died while
		// idle. Start afresh and send once more; only a reused run gets this retry.
		emitDebug("CLAUDE-CODE", fmt.Sprintf("reused run refused the prompt, starting fresh: %v", err))
		run.kill()
		run, err = c.startClaudeCodeRun(claudeMode, messages)
		if err != nil {
			return nil, err
		}
		err = run.send(lastUser, userImages)
	}
	if err != nil {
		if !errors.Is(err, syscall.EPIPE) {
			run.kill()
			return nil, fmt.Errorf("claude-code: send prompt: %w", err)
		}
		// The CLI exited before it read its prompt. The stream and exit handling
		// below report the real outcome.
		emitDebug("CLAUDE-CODE", fmt.Sprintf("send prompt: %v", err))
		run.closeStdin()
	}
	return c.readClaudeCodeSegment(ctx, run)
}

// startClaudeCodeRun starts one Claude Code process for a new run. Prompts are
// written to its stdin (stream-json), so the process can outlive one call.
func (c *GenericClient) startClaudeCodeRun(claudeMode string, messages []Message) (*claudeCodeRun, error) {
	// One run state per process: the approval bridge reads the transcript and the
	// judge-answer cap from it, and its notice lines join the tool rows.
	run := &claudeCodeRun{
		mode:       claudeMode,
		turn:       newClaudeCodeTurn(messages),
		toolNames:  map[string]string{},
		toolInputs: map[string]map[string]any{},
		stop:       make(chan struct{}),
		lines:      make(chan string),
		readerDone: make(chan struct{}),
	}
	// Until the process starts, the run owns only the cleanup it has collected.
	started := false
	defer func() {
		if !started {
			run.runCleanup()
		}
	}()

	claudePath := c.claudeCLIPathOverride
	if claudePath == "" {
		claudePath = claudeCLIPath()
	}
	if _, err := exec.LookPath(claudePath); err != nil {
		return nil, fmt.Errorf("claude-code: `claude` was not found on PATH; install Claude Code and run `claude` to sign in: %w", err)
	}

	// The permission flags depend on the mode. Manual mode sends every prompt
	// to ocode through the approval bridge for the life of this run. Bypass
	// mode has no prompts to answer, so inside -p they are denied outright.
	var permissionArgs []string
	switch claudeMode {
	case "manual":
		if c.ClaudeCodeApproveFn == nil {
			return nil, fmt.Errorf("claude-code: no approval bridge is bound to this client; refusing to run in normal mode")
		}
		bridge, err := startClaudeCodeBridge(claudeCodeApproveForTurn(c.ClaudeCodeApproveFn, run.turn))
		if err != nil {
			return nil, fmt.Errorf("claude-code: start approval bridge: %w", err)
		}
		run.cleanup = append(run.cleanup, func() {
			if err := bridge.Close(); err != nil {
				emitDebug("CLAUDE-CODE", fmt.Sprintf("close approval bridge: %v", err))
			}
		})
		mcpConfig, err := writeClaudeCodeMCPConfig(bridge.URL, bridge.Token)
		if err != nil {
			return nil, fmt.Errorf("claude-code: %w", err)
		}
		run.cleanup = append(run.cleanup, func() {
			if err := os.Remove(mcpConfig); err != nil {
				emitDebug("CLAUDE-CODE", fmt.Sprintf("remove mcp config: %v", err))
			}
		})
		permissionArgs = []string{
			"--permission-prompts", "host",
			"--mcp-config", mcpConfig,
			"--permission-prompt-tool", claudeCodeApprovalTool,
			// The model must not call the prompt tool itself; the CLI still uses it
			// as --permission-prompt-tool.
			"--disallowedTools", claudeCodeApprovalTool,
		}
	case "bypassPermissions":
		permissionArgs = []string{"--permission-prompts", "none"}
	case "plan":
		// Read-only: "none" denies anything that would prompt, so a side query never waits on an answer.
		permissionArgs = []string{"--permission-prompts", "none"}
	default:
		return nil, fmt.Errorf("claude-code: unsupported CLI permission mode %q", claudeMode)
	}

	// Do NOT forward ocode's system messages: they describe ocode tools that
	// this path never exposes, and they duplicate the CLAUDE.md that the CLI
	// already loads from cmd.Dir. ocode's tool definitions are omitted on
	// purpose — Claude Code owns its own tool set.
	args := []string{
		"-p",
		"--verbose",
		"--output-format", "stream-json",
		"--input-format", "stream-json",
		// Partial messages carry text and thinking as they are generated. The thinking
		// deltas are empty unless the display is summarized (not in --help, but it works).
		"--include-partial-messages",
		"--include-hook-events",
		"--thinking-display", "summarized",
		"--model", c.Model,
		"--permission-mode", claudeMode,
	}
	if effort := claudeCodeEffort(c.ThinkingBudget); effort != "" {
		args = append(args, "--effort", effort)
	}
	args = append(args, permissionArgs...)
	if sid := c.claudeSessionIDValue(); sid != "" {
		args = append(args, "--resume", sid)
		if c.claudeSideQuery {
			args = append(args, "--fork-session")
		}
	}
	// A /btw aside is not kept: its CLI session is never written to disk, and
	// the tool allowlist stops it writing plan files or edits.
	if c.claudeSideQuery {
		args = append(args, "--no-session-persistence", "--tools", "Read,Glob,Grep")
	}

	// Reuse the bash pre/post stat hook: Claude Code writes files inside its own
	// process, so this is the only place its changes can enter ocode's change
	// tracking. The hook advances the advisor write watermark without creating
	// undo snapshots (there is no pre-image to restore).
	// shortcut: the stat diff cannot distinguish Claude Code writes from a
	// concurrent user/formatter/other-session write in WorkDir; detect by diff,
	// upgrade when the CLI exposes a tool-call file list.
	if c.Changes != nil && c.WorkDir != "" {
		run.recorder = changes.NewStatBashRecorder(c.WorkDir, c.Changes,
			// A file Claude Code edited through a tracked write is not an external
			// change: its snapshot already covers it.
			changes.WithTouchFilter(c.claudeCodeUntrackedTouches),
			changes.WithWriteHook(func(touches []changes.BashTouch) {
				if c.SnapshotStore == nil {
					return
				}
				for _, touch := range touches {
					c.SnapshotStore.RecordExternalWrite(touch.Path)
				}
			}))
		run.baseline = run.recorder.Pre()
	}

	// No shared process-spawn helper exists for a streamed CLI: this path needs
	// stdin and stdout pipes, its own process group, and a login-shell environment.
	// exec.Command, not CommandContext: the process can outlive one call. A
	// cancelled call kills it in readClaudeCodeSegment.
	cmd := exec.Command(claudePath, args...)
	// The CLI starts in the chat folder when one is set. A chat that moves folder
	// between turns passes a different cwd to --resume; nothing here recovers.
	cmd.Dir, cmd.Env = c.claudeRunEnv()
	run.launchKey = claudeLaunchKey(claudeMode, c.Model, c.ThinkingBudget, cmd.Dir, cmd.Env)
	// Start in its own process group where the platform supports it so Stop can
	// kill the whole tree.
	configureClaudeCodeCommand(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("claude-code: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("claude-code: stdout pipe: %w", err)
	}
	run.stderr = &strings.Builder{}
	cmd.Stderr = run.stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("claude-code: start: %w", err)
	}
	run.cmd = cmd
	run.stdin = stdin
	run.stdinOpen = true
	run.startReader(stdout)
	started = true
	return run, nil
}

// readClaudeCodeSegment reads the run's output for one chat call. It returns
// early, parking the run, when a user message is queued while the CLI waits on
// a background task. The next call then continues the same process.
func (c *GenericClient) readClaudeCodeSegment(ctx context.Context, run *claudeCodeRun) (*Message, error) {
	seg := &claudeCodeSegment{toolRows: map[string]int{}, executedRow: map[string]int{}}
	// waiting is set after a result while background tasks still run. The CLI
	// then waits for input, so a queued message can be delivered to it.
	waiting := false
	for {
		var wake <-chan struct{}
		if waiting {
			wake = c.ClaudeCodeInjectionSignal
		}
		select {
		case <-ctx.Done():
			c.stopClaudeCodeSegment(ctx, run, waiting)
			return nil, fmt.Errorf("claude-code: %w", ctx.Err())
		case <-wake:
			if c.canParkClaudeCodeSegment(seg) {
				return c.parkClaudeCodeSegment(ctx, run, seg)
			}
		case line, ok := <-run.lines:
			if !ok {
				return c.finishClaudeCodeRun(run, seg)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var ev map[string]any
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				emitDebug("CLAUDE-CODE", fmt.Sprintf("json parse error: %v (line=%s)", err, truncateCC(line, 200)))
				continue
			}
			// A judge answer lands between its tool_use row and its tool_result row,
			// so moving the queued lines here keeps the transcript in stream order.
			seg.toolNotices = c.appendClaudeJudgeNotices(seg.toolNotices, run.turn)
			typ, _ := ev["type"].(string)
			switch typ {
			case "system":
				sub, _ := ev["subtype"].(string)
				switch sub {
				case "init":
					if sid, ok := ev["session_id"].(string); ok && sid != "" {
						run.sessionID = sid
						c.persistClaudeSessionID(sid)
					}
				case "background_tasks_changed":
					// The list is the full set of running tasks, so its length is the
					// count the run waits for.
					tasks, _ := ev["tasks"].([]any)
					run.bgTasks = len(tasks)
				case "task_started":
					seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, c.redactClaudeNotice("⋯ background: "+claudeBackgroundLabel(ev)))
				case "task_notification":
					seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, c.redactClaudeNotice("← background "+claudeBackgroundSummary(ev)))
				case "hook_response":
					if row := claudeHookFailureNotice(ev); row != "" {
						seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, c.redactClaudeNotice(row))
					}
				}
			case "stream_event":
				// Partial messages are streamed only for the top level: a sub-agent's
				// deltas are internal detail, like its text.
				if parentToolUseID, _ := ev["parent_tool_use_id"].(string); parentToolUseID != "" {
					break
				}
				// The CLI is generating again, so a queued message must not be sent now.
				waiting = false
				c.streamClaudeCodeEvent(seg, ev["event"])
			case "assistant":
				waiting = false
				msg, _ := ev["message"].(map[string]any)
				content, _ := msg["content"].([]any)
				// Task sub-agent messages carry a parent_tool_use_id; their text is internal detail.
				parentToolUseID, _ := ev["parent_tool_use_id"].(string)
				// Each assistant event carries a snapshot of that API call's usage.
				// Keep the LAST one: turn-total usage in the result event re-counts
				// the cached prefix once per tool-loop iteration and would inflate
				// the context gauge.
				if parentToolUseID == "" {
					if msgUsage := claudeCodeUsage(msg["usage"]); msgUsage != nil {
						if n := anthropicContextOccupancy(msgUsage); n > 0 {
							seg.lastContextTokens = n
						}
					}
				}
				for _, cb := range content {
					b, _ := cb.(map[string]any)
					switch b["type"] {
					case "text":
						if parentToolUseID != "" {
							break
						}
						if t, ok := b["text"].(string); ok && t != "" {
							seg.textParts = append(seg.textParts, t)
							emitUnstreamed(c.onDelta(), "text", &seg.textStreamed, t)
						}
					case "thinking":
						if parentToolUseID != "" {
							break
						}
						if t, ok := b["thinking"].(string); ok && t != "" {
							seg.reasoningParts = append(seg.reasoningParts, t)
							emitUnstreamed(c.onDelta(), "reasoning", &seg.reasoningStreamed, t)
						}
					case "tool_use":
						name, _ := b["name"].(string)
						id, _ := b["id"].(string)
						input, _ := b["input"].(map[string]any)
						if id != "" && name != "" {
							run.toolNames[id] = name
							run.toolInputs[id] = input
							c.beginClaudeCodeCall(run, id, name, input)
							call := claudeCodeExecutedCall(c.WorkDir, c.claudeRunDir(), id, name, input)
							seg.noteExecuted(call, parentToolUseID != "")
							c.sendExternalTool(ExternalToolEvent{
								CallID: id,
								Tool:   call.Function.Name,
								Args:   c.externalToolArgs(call.Function.Arguments, input),
							})
							run.openTools = append(run.openTools, externalCall{id: id, tool: call.Function.Name})
						}
						if name != "" {
							line := c.redactClaudeNotice("→ " + name + claudeToolInputSummary(input))
							before := len(seg.toolNotices)
							seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, line)
							if id != "" && len(seg.toolNotices) > before {
								seg.toolRows[id] = before
							}
						}
					}
				}
			case "user":
				// Tool results are Claude Code's internal execution detail. They are
				// surfaced as display-only transcript notices; they must never become
				// ocode ToolCalls, which would be executed a second time by Step.
				waiting = false
				msg, _ := ev["message"].(map[string]any)
				content, _ := msg["content"].([]any)
				// A sub-agent's tool result carries parent_tool_use_id. It has no
				// tool_use_result, so the stat recorder is its only record.
				parentToolUseID, _ := ev["parent_tool_use_id"].(string)
				for _, cb := range content {
					b, _ := cb.(map[string]any)
					if b["type"] != "tool_result" {
						continue
					}
					id, _ := b["tool_use_id"].(string)
					name := run.toolNames[id]
					if name == "" {
						name = "tool"
					}
					isErr, _ := b["is_error"].(bool)
					seg.noteResult(id, !isErr)
					if id != "" {
						run.closeExternalCall(id)
						c.sendExternalTool(ExternalToolEvent{
							CallID: id,
							Tool:   claudeCodeToolName(name),
							Output: truncateCC(c.redactClaudeNotice(claudeToolResultText(b["content"])), externalToolCap),
							Done:   true,
						})
					}
					// Every result releases its call's capture, whatever the outcome.
					capture := run.captures.finish(id)
					if parentToolUseID == "" && !isErr && claudeCodeIsFileEdit(name) {
						// A failed edit reports its error as a string, not an object: there is
						// no pre-image and nothing to undo.
						if result, ok := ev["tool_use_result"].(map[string]any); ok {
							c.recordClaudeCodeFileEdit(run, name, id, result, capture)
						} else {
							emitDebug("CLAUDE-CODE", fmt.Sprintf("undo snapshot skipped for %s %s: successful result has no object tool_use_result", name, id))
						}
					}
					mark := "✓"
					if isErr {
						mark = "✗"
					}
					// The call's row is marked in place; a result whose call row is
					// not in this segment (a parked run) gets its own row.
					if row, ok := seg.toolRows[id]; ok {
						seg.toolNotices[row] = mark + " " + strings.TrimPrefix(seg.toolNotices[row], "→ ")
					} else {
						seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, mark+" "+name)
					}
				}
			case "result":
				if r, ok := ev["result"].(string); ok {
					seg.resultText = r
				}
				seg.resultIsError, _ = ev["is_error"].(bool)
				seg.usage = addClaudeCodeUsage(seg.usage, claudeCodeUsage(ev["usage"]))
				// The CLI reports the window it actually uses for THIS model.
				// modelUsage may also contain side models (e.g. Haiku), so match
				// the requested alias exactly instead of taking any entry.
				if window := claudeCodeContextWindow(ev["modelUsage"], c.Model); window > 0 {
					seg.lastWindow = window
				}
				if sid, ok := ev["session_id"].(string); ok && run.sessionID == "" {
					run.sessionID = sid
					c.persistClaudeSessionID(sid)
				}
				// Each result ends one stretch of the CLI's work. A queued message goes
				// to the CLI now. Background tasks keep it waiting for input. Otherwise
				// stdin closes, and the CLI exits once it is idle.
				switch {
				case c.canParkClaudeCodeSegment(seg):
					return c.parkClaudeCodeSegment(ctx, run, seg)
				case run.bgTasks > 0 && !seg.resultIsError:
					seg.toolNotices = appendClaudeToolNotice(seg.toolNotices, claudeWaitingNotice(run.bgTasks))
					waiting = true
				case c.claudeCanGoIdle(ctx, seg):
					return c.goIdleClaudeCodeSegment(run, seg)
				default:
					run.closeStdin()
				}
			}
		}
	}
}

// claudeBackgroundLabel names a background task for its start notice.
func claudeBackgroundLabel(ev map[string]any) string {
	if desc, _ := ev["description"].(string); strings.TrimSpace(desc) != "" {
		return desc
	}
	id, _ := ev["task_id"].(string)
	return "task " + id
}

// claudeBackgroundSummary is the completion line of a background task. The CLI
// summary is used when present; the fallback names the task and its status.
func claudeBackgroundSummary(ev map[string]any) string {
	if summary, _ := ev["summary"].(string); strings.TrimSpace(summary) != "" {
		return summary
	}
	id, _ := ev["task_id"].(string)
	status, _ := ev["status"].(string)
	return "task " + id + " " + status
}

// claudeWaitingNotice is the row shown while the CLI waits on background tasks.
func claudeWaitingNotice(tasks int) string {
	if tasks == 1 {
		return "… waiting for 1 background task"
	}
	return fmt.Sprintf("… waiting for %d background tasks", tasks)
}

// claudeCodeRun is one claude process and the state its calls share. A
// background task keeps the process alive between calls, so a run is parked
// between calls and then finished or killed exactly once.
type claudeCodeRun struct {
	// mode is the permission mode the process was started with.
	mode       string
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdinOpen  bool
	lines      chan string   // stdout lines; closed at EOF
	stop       chan struct{} // closed by kill so the reader stops sending
	readerDone chan struct{}
	stderr     *strings.Builder // read only after cmd.Wait
	turn       *claudeCodeTurn
	toolNames  map[string]string
	// toolInputs is each tool_use input by id. It is the fallback path of a
	// file-edit result that does not report one.
	toolInputs map[string]map[string]any
	// captures holds the pre-image of each file edit taken as it streamed, until
	// its result arrives. The run clears it when it ends.
	captures claudeCodeCaptures
	// bgTasks is the length of the latest background_tasks_changed list.
	bgTasks   int
	sessionID string
	recorder  changes.BashRecorder
	baseline  changes.BashBaseline
	// cleanup releases the approval bridge and the MCP config. It runs once,
	// when the run ends.
	cleanup []func()
	// idle marks a run waiting between turns. Killing it records no changes: the
	// user's edits since the last turn are not Claude's.
	idle bool
	// stale is set, under claudeRunMu, when an idle run produced output no turn
	// asked for. The next turn kills it instead of reusing it.
	stale bool
	// launchKey is claudeLaunchKey at start. A reused run must match it.
	launchKey string
	// watchStop and watchDone join the idle watcher to the turn that takes the run.
	watchStop chan struct{}
	watchDone chan struct{}
	// openTools are the tool calls announced to the host with no result yet.
	openTools []externalCall
}

// claudeCodeSegment is what one chat call has read from its run.
type claudeCodeSegment struct {
	textParts   []string
	toolNotices []string
	// textStreamed and reasoningStreamed hold the deltas the open block has already
	// streamed, so its full assistant block emits only the rest.
	textStreamed      string
	reasoningStreamed string
	// reasoningParts are the thinking blocks of top-level assistant events.
	reasoningParts []string
	// toolRows maps a tool_use id to its row in toolNotices, so the matching
	// tool_result marks that row instead of adding a second one.
	toolRows map[string]int
	// executed lists the calls this segment saw run in the CLI, in stream order.
	// executedRow maps a tool_use id to its index in executed.
	executed          []claudeCodeCall
	executedRow       map[string]int
	resultText        string
	resultIsError     bool
	usage             *TokenUsage
	lastContextTokens int64
	lastWindow        int64
}

// streamClaudeCodeEvent folds one top-level partial-message event into the
// segment and streams its text and thinking deltas as they arrive.
func (c *GenericClient) streamClaudeCodeEvent(seg *claudeCodeSegment, raw any) {
	ev, _ := raw.(map[string]any)
	switch ev["type"] {
	case "content_block_start":
		// Blocks are sequential, so a new block starts with empty accumulators.
		seg.textStreamed = ""
		seg.reasoningStreamed = ""
	case "content_block_delta":
		delta, _ := ev["delta"].(map[string]any)
		switch delta["type"] {
		case "text_delta":
			t, _ := delta["text"].(string)
			if t == "" {
				return
			}
			seg.textStreamed += t
			if fn := c.onDelta(); fn != nil {
				fn("text", t)
			}
		case "thinking_delta":
			t, _ := delta["thinking"].(string)
			if t == "" {
				return
			}
			seg.reasoningStreamed += t
			if fn := c.onDelta(); fn != nil {
				fn("reasoning", t)
			}
		}
	}
}

// emitUnstreamed emits the part of a completed block's full text that its partial
// deltas did not already stream, then clears the block's accumulator. A full text
// that does not start with what streamed is emitted whole.
func emitUnstreamed(fn func(kind, text string), kind string, streamed *string, full string) {
	rest := full
	if strings.HasPrefix(full, *streamed) {
		rest = full[len(*streamed):]
	}
	*streamed = ""
	if rest != "" && fn != nil {
		fn(kind, rest)
	}
}

// externalToolCap bounds the output and the arguments a display-only tool event
// carries, so one large result cannot flood the stream.
const externalToolCap = 4000

// externalToolArgs is the display form of a call's arguments. Over the cap it is
// the readable input summary; a cut JSON would not be.
func (c *GenericClient) externalToolArgs(rawJSON string, input map[string]any) string {
	args := c.redactClaudeNotice(rawJSON)
	if len(args) > externalToolCap {
		args = c.redactClaudeNotice(claudeToolInputSummary(input))
	}
	return args
}

// sendExternalTool hands a display-only tool event to the bound host, if any.
func (c *GenericClient) sendExternalTool(ev ExternalToolEvent) {
	if c.ExternalToolFn != nil {
		c.ExternalToolFn(ev)
	}
}

// claudeToolResultText is the text of a tool_result's content: a plain string,
// or the text blocks of an array joined with newlines.
func claudeToolResultText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, cb := range v {
			b, _ := cb.(map[string]any)
			if b["type"] != "text" {
				continue
			}
			if t, ok := b["text"].(string); ok {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// claudeHookFailureNotice is the row for a hook that did not succeed. It is ""
// for a success or a missing outcome. The first non-empty line of stderr names
// the failure, else the first line of output.
func claudeHookFailureNotice(ev map[string]any) string {
	outcome, _ := ev["outcome"].(string)
	if outcome == "" || outcome == "success" {
		return ""
	}
	name, _ := ev["hook_name"].(string)
	row := fmt.Sprintf("✗ hook %s (exit %v)", name, ev["exit_code"])
	stderr, _ := ev["stderr"].(string)
	output, _ := ev["output"].(string)
	detail := firstNonEmptyLine(stderr)
	if detail == "" {
		detail = firstNonEmptyLine(output)
	}
	if detail != "" {
		row += ": " + detail
	}
	return row
}

// firstNonEmptyLine is the first line of s with visible text, trimmed; "" if none.
func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// content is every assistant text block in stream order, not just the result
// event's text (which is only the last block). Live text already went through
// OnDelta, so it is not streamed a second time. A call with no assistant text
// (local slash commands such as /cost) uses the result text.
func (s *claudeCodeSegment) content() string {
	if len(s.textParts) > 0 {
		return strings.Join(s.textParts, "\n\n")
	}
	return s.resultText
}

// send writes one user message to the CLI's stdin in stream-json form. Images
// go first as base64 blocks, then the text; with no images the content stays a
// plain string.
func (r *claudeCodeRun) send(text string, images []Image) error {
	if !r.stdinOpen {
		return fmt.Errorf("stdin is closed")
	}
	var content any = text
	if len(images) > 0 {
		blocks := make([]map[string]any, 0, len(images)+1)
		for _, img := range images {
			blocks = append(blocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": img.MIMEType,
					"data":       img.Data,
				},
			})
		}
		if text != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": text})
		}
		content = blocks
	}
	line, err := json.Marshal(map[string]any{
		"type":    "user",
		"message": map[string]any{"role": "user", "content": content},
	})
	if err != nil {
		return err
	}
	_, err = r.stdin.Write(append(line, '\n'))
	return err
}

// closeStdin ends the CLI's input. The CLI exits once it is idle with no
// background task left.
func (r *claudeCodeRun) closeStdin() {
	if !r.stdinOpen {
		return
	}
	r.stdinOpen = false
	if err := r.stdin.Close(); err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("close claude stdin: %v", err))
	}
}

// startReader pumps stdout lines into r.lines until EOF or until kill closes
// r.stop. Both channels close on every exit path.
func (r *claudeCodeRun) startReader(stdout io.Reader) {
	crashguard.Go(func() {
		defer func() {
			close(r.lines)
			close(r.readerDone)
		}()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024*4)
		for scanner.Scan() {
			select {
			case r.lines <- scanner.Text():
			case <-r.stop:
				return
			}
		}
		if err := scanner.Err(); err != nil {
			emitDebug("CLAUDE-CODE", fmt.Sprintf("scanner error: %v", err))
		}
	})
}

// finishChanges records the changes made since the baseline.
func (r *claudeCodeRun) finishChanges(exitCode int) {
	if r.recorder != nil {
		r.recorder.Post(r.baseline, changes.ClaudeCodeCommand, exitCode)
	}
}

// rebaseline records the changes of one segment and starts a new baseline, so
// the next segment (or a background task's writes while parked) is measured
// from here.
func (r *claudeCodeRun) rebaseline() {
	if r.recorder == nil {
		return
	}
	r.finishChanges(0)
	r.baseline = r.recorder.Pre()
}

// runCleanup releases what the run holds, last acquired first.
func (r *claudeCodeRun) runCleanup() {
	for i := len(r.cleanup) - 1; i >= 0; i-- {
		r.cleanup[i]()
	}
	r.cleanup = nil
	r.captures.clear()
}

// kill stops a run that is not finishing normally: a cancelled call, a parked
// run whose Step ended, or a run replaced by a permission-mode change.
func (r *claudeCodeRun) kill() {
	r.closeStdin()
	close(r.stop)
	killClaudeCodeProcess(r.cmd)
	// Wait before the reader is joined: Wait closes the stdout read end, which
	// unblocks a reader stuck in Read even when a grandchild still holds the pipe.
	if err := r.cmd.Wait(); err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("killed claude run: %v", err))
	}
	<-r.readerDone
	// An idle run has already recorded its turn; the user's edits since then are not Claude's.
	if !r.idle {
		r.finishChanges(1)
	}
	r.runCleanup()
}

// canParkClaudeCodeSegment reports whether a queued message can go to the CLI
// now. It needs a queued message, content to hand back, and a successful
// result: an error result ends the run.
func (c *GenericClient) canParkClaudeCodeSegment(seg *claudeCodeSegment) bool {
	return c.ClaudeCodeInjectionPending != nil && c.ClaudeCodeInjectionPending() &&
		!seg.resultIsError && strings.TrimSpace(seg.content()) != ""
}

// parkClaudeCodeSegment hands this call's message back to Step and keeps the
// CLI running, waiting for the next message on stdin.
func (c *GenericClient) parkClaudeCodeSegment(ctx context.Context, run *claudeCodeRun, seg *claudeCodeSegment) (*Message, error) {
	// Cancellation wins over a park: the turn is ending, so the run is killed
	// here rather than handed back.
	if err := ctx.Err(); err != nil {
		run.kill()
		return nil, fmt.Errorf("claude-code: %w", err)
	}
	msg := c.buildClaudeCodeMessage(run, seg)
	run.rebaseline()
	c.parkClaudeCodeRun(run)
	return msg, nil
}

// finishClaudeCodeRun ends a run whose stream reached EOF and reports its outcome.
func (c *GenericClient) finishClaudeCodeRun(run *claudeCodeRun, seg *claudeCodeSegment) (*Message, error) {
	// The stream reached EOF, so the reader is done and Wait cannot race a read.
	run.closeStdin()
	waitErr := run.cmd.Wait()
	<-run.readerDone
	run.runCleanup()
	exitCode := 0
	var err error
	switch {
	case waitErr != nil || seg.resultIsError:
		exitCode = 1
		// The CLI reports most failures (e.g. "Not logged in") as an is_error
		// result on stdout with an empty stderr, so both are surfaced.
		detail := strings.TrimSpace(strings.TrimSpace(run.stderr.String()) + "\n" + strings.TrimSpace(seg.resultText))
		switch {
		case claudeCodeAuthError(detail):
			err = fmt.Errorf("claude-code: not authenticated; run `claude` and sign in again: %s", detail)
		case waitErr != nil:
			err = fmt.Errorf("claude-code: %w\n%s", waitErr, detail)
		default:
			err = fmt.Errorf("claude-code: %s", detail)
		}
	case strings.TrimSpace(seg.content()) == "":
		exitCode = 1
		err = fmt.Errorf("claude-code: empty result")
	}
	run.finishChanges(exitCode)
	if err != nil {
		return nil, err
	}
	return c.buildClaudeCodeMessage(run, seg), nil
}

// buildClaudeCodeMessage is the assistant message for one call's segment.
func (c *GenericClient) buildClaudeCodeMessage(run *claudeCodeRun, seg *claudeCodeSegment) *Message {
	modelID := "claude-code/" + c.Model
	usage := seg.usage
	if usage != nil {
		if seg.lastContextTokens > 0 {
			occupancy := seg.lastContextTokens
			usage.ContextOccupancy = &occupancy
		}
		if seg.lastWindow > 0 {
			window := seg.lastWindow
			usage.ContextWindow = &window
		}
		usage.DebugLog(modelID, c.emitDebug)
	}
	seg.toolNotices = c.appendClaudeJudgeNotices(seg.toolNotices, run.turn)
	msg := &Message{Role: "assistant", Content: seg.content(), Model: modelID, Usage: usage}
	if len(seg.reasoningParts) > 0 {
		msg.ReasoningContent = strings.Join(seg.reasoningParts, "\n\n")
	}
	msg.ExecutedTools = seg.ranCalls()
	if len(seg.toolNotices) > 0 {
		// Notice is UI-only, persisted with the transcript, and never sent to a
		// model. It gives the web/TUI a tool-activity row without creating
		// executable tool calls.
		msg.Notice = ClaudeToolNoticeHeader + "\n" + strings.Join(seg.toolNotices, "\n")
	}
	return msg
}

// parkClaudeCodeRun holds run for the next chat call. Only one run can be
// parked: a second one would orphan the first CLI, so it is killed.
func (c *GenericClient) parkClaudeCodeRun(run *claudeCodeRun) {
	c.claudeRunMu.Lock()
	stale := c.claudeRunParked
	c.claudeRunParked = run
	c.claudeRunMu.Unlock()
	if stale != nil {
		emitDebug("CLAUDE-CODE", "a parked run was still held; killing it")
		stale.kill()
	}
}

// takeParkedClaudeCodeRun removes and returns the parked run, nil when none.
func (c *GenericClient) takeParkedClaudeCodeRun() *claudeCodeRun {
	c.claudeRunMu.Lock()
	defer c.claudeRunMu.Unlock()
	run := c.claudeRunParked
	c.claudeRunParked = nil
	return run
}

// hasParkedClaudeCodeRun reports whether a run is parked between calls.
func (c *GenericClient) hasParkedClaudeCodeRun() bool {
	c.claudeRunMu.Lock()
	defer c.claudeRunMu.Unlock()
	return c.claudeRunParked != nil
}

// closeParkedClaudeCodeRun kills the parked run, if any.
func (c *GenericClient) closeParkedClaudeCodeRun() {
	if run := c.takeParkedClaudeCodeRun(); run != nil {
		run.kill()
	}
}

// claudeCodeRunParked reports whether the agent's claude-code client holds a
// run parked between calls.
func (a *Agent) claudeCodeRunParked() bool {
	gc, ok := a.client.(*GenericClient)
	return ok && gc.hasParkedClaudeCodeRun()
}

// closeParkedClaudeCodeRun kills the agent's parked claude-code run, if any.
// Step defers it, so Stop, an error or a limit ends the background tasks too.
func (a *Agent) closeParkedClaudeCodeRun() {
	if gc, ok := a.client.(*GenericClient); ok {
		gc.closeParkedClaudeCodeRun()
	}
}

// addClaudeCodeUsage sums the usage of two results of one run. Token counts
// add up; the context fields describe the latest call, so the newest wins.
func addClaudeCodeUsage(a, b *TokenUsage) *TokenUsage {
	if a == nil && b == nil {
		return nil
	}
	sum := &TokenUsage{}
	for _, u := range []*TokenUsage{a, b} {
		if u == nil {
			continue
		}
		sum.PromptTokens = addInt64Ptr(sum.PromptTokens, u.PromptTokens)
		sum.CompletionTokens = addInt64Ptr(sum.CompletionTokens, u.CompletionTokens)
		sum.TotalTokens = addInt64Ptr(sum.TotalTokens, u.TotalTokens)
		sum.CacheReadTokens = addInt64Ptr(sum.CacheReadTokens, u.CacheReadTokens)
		sum.CacheWriteTokens = addInt64Ptr(sum.CacheWriteTokens, u.CacheWriteTokens)
		sum.PromptIncludesCacheRead = u.PromptIncludesCacheRead
		if u.ContextOccupancy != nil {
			sum.ContextOccupancy = u.ContextOccupancy
		}
		if u.ContextWindow != nil {
			sum.ContextWindow = u.ContextWindow
		}
	}
	return sum
}

// addInt64Ptr adds two optional counts. The sum is nil only when both are nil.
func addInt64Ptr(x, y *int64) *int64 {
	if x == nil && y == nil {
		return nil
	}
	var total int64
	if x != nil {
		total += *x
	}
	if y != nil {
		total += *y
	}
	return &total
}

// ClaudeToolNoticeHeader opens a Claude Code tool-activity notice. The TUI uses
// it; the web mirrors the literal (pinned by TestClaudeToolNoticeHeaderMatchesWeb).
const ClaudeToolNoticeHeader = "Claude Code tools:"

// appendClaudeToolNotice bounds the display-only activity row. A long agent run
// can emit hundreds of tool events; the transcript should stay readable.
func appendClaudeToolNotice(list []string, line string) []string {
	const maxClaudeToolNotices = 40
	if len(list) >= maxClaudeToolNotices {
		return list
	}
	return append(list, truncateCC(strings.TrimSpace(line), 400))
}

// appendClaudeJudgeNotices moves the auto-continue judge's answer lines for this
// run into the tool-activity rows. Each line is redacted like the tool rows.
func (c *GenericClient) appendClaudeJudgeNotices(list []string, turn *claudeCodeTurn) []string {
	if turn == nil {
		return list
	}
	for _, line := range turn.takeJudgeNotices() {
		list = appendClaudeToolNotice(list, c.redactClaudeNotice(line))
	}
	return list
}

// redactClaudeNotice keeps tool input summaries (commands, URLs, paths) from
// persisting obvious secrets. The notice is display-only, but it is persisted
// with the transcript.
func (c *GenericClient) redactClaudeNotice(text string) string {
	if c == nil || c.Redaction == nil || c.Redaction.Registry == nil {
		return text
	}
	return redactText(text, c.Redaction.Registry)
}

func claudeToolInputSummary(input map[string]any) string {
	if len(input) == 0 {
		return ""
	}
	// description leads: it is the human label, and the command follows it.
	keys := []string{"description", "command", "file_path", "path", "pattern", "query", "url"}
	var parts []string
	for _, key := range keys {
		value, ok := input[key].(string)
		value = strings.TrimSpace(value)
		if !ok || value == "" {
			continue
		}
		// A multi-line command (a heredoc) shows only its first line.
		if i := strings.IndexByte(value, '\n'); i >= 0 {
			value = strings.TrimSpace(value[:i]) + " …"
		}
		parts = append(parts, fmt.Sprintf("%s=%q", key, truncateCC(value, 120)))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func claudeCodeUsage(raw any) *TokenUsage {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	usage, err := parseAnthropicUsage(encoded)
	if err != nil {
		return nil
	}
	return usage
}

// claudeCodeContextWindow reads the window the CLI reports for the requested
// model. The result event's modelUsage can carry several models (Claude Code
// uses Haiku for side work), so an unmatched key must not win.
func claudeCodeContextWindow(raw any, model string) int64 {
	entries, ok := raw.(map[string]any)
	if !ok {
		return 0
	}
	entry, ok := entries[model].(map[string]any)
	if !ok {
		return 0
	}
	window, _ := entry["contextWindow"].(float64)
	if window <= 0 {
		return 0
	}
	return int64(window)
}

// claudeCodeEffort maps ocode's reasoning budget to the CLI's --effort levels.
// An empty string means "off": the flag is omitted so the CLI uses its own
// default. The CLI accepts low|medium|high|xhigh|max.
func claudeCodeEffort(budget int) string {
	switch {
	case budget >= 65536:
		return "max"
	case budget >= 32000:
		return "xhigh"
	case budget >= 16000:
		return "high"
	case budget >= 8000:
		return "medium"
	case budget > 0:
		return "low"
	default:
		return ""
	}
}

// claudeCodePermissionMode maps ocode's permission mode to the CLI's mode.
// yolo lets Claude Code edit and run any command (bypassPermissions, with
// --permission-prompts none). Normal mode is always "manual": every tool call
// is asked through the approval bridge, where ocode's own permission pipeline
// and auto-permission judge decide. Claude's own "auto" classifier is never
// used.
func claudeCodePermissionMode(mode PermissionMode) (string, error) {
	switch mode {
	case PermissionModeLocked, PermissionModeSandbox:
		return "", fmt.Errorf("claude-code: refused in %s permission mode", mode)
	case PermissionModeYOLO:
		return "bypassPermissions", nil
	case PermissionModeNormal:
		return "manual", nil
	default:
		return "", fmt.Errorf("claude-code: unsupported permission mode %q", mode)
	}
}

// claudeRewindContextCharCap bounds the kept-turn replay a fresh CLI session
// receives after a rewind. The CLI exposes no resume-at-uuid cut, so an
// over-long replay is truncated (oldest turns dropped first) to stay safely
// under a typical context window instead of overflowing it on the first
// post-rewind turn.
const claudeRewindContextCharCap = 200_000

// claudeCodeRewindContext renders kept ocode turns as text for the first prompt
// of a fresh CLI session after a rewind. Claude Code owns its own history and
// the CLI has no resume-at-message flag, so a new session otherwise starts blind.
// An over-long replay keeps the most recent turns and drops the oldest.
// shortcut: tool calls and non-text blocks are dropped; upgrade to a native
// resume-at-uuid cut if the CLI exposes one.
func claudeCodeRewindContext(messages []Message) string {
	var blocks []string
	total := 0
	for _, m := range messages {
		var label string
		switch m.Role {
		case "user":
			if !isHumanPromptMessage(m) {
				continue
			}
			label = "User"
		case "assistant":
			label = "Assistant"
		default:
			continue
		}
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		block := label + ": " + text + "\n\n"
		blocks = append(blocks, block)
		total += len(block)
	}
	truncated := false
	// Drop the oldest turns until the replay fits; the newest turn always
	// survives, even when it alone exceeds the cap.
	for total > claudeRewindContextCharCap && len(blocks) > 1 {
		total -= len(blocks[0])
		blocks = blocks[1:]
		truncated = true
	}
	var b strings.Builder
	b.WriteString("[ocode:rewind-context] Kept turns before the restored message; context only, do not re-run them.\n")
	if truncated {
		b.WriteString("[... earlier turns truncated ...]\n\n")
	}
	for _, block := range blocks {
		b.WriteString(block)
	}
	b.WriteString("[/ocode:rewind-context]")
	return b.String()
}

// hasPriorClaudeConversation reports whether earlier turns exist. Synthetic
// user-role tail blocks ([ocode:todo], [ocode:discovery], ...) are not human
// turns: counting them made a brand-new chat look like a resumed one.
func hasPriorClaudeConversation(messages []Message) bool {
	humanCount := 0
	for _, m := range messages {
		switch m.Role {
		case "assistant":
			if strings.TrimSpace(m.Content) != "" {
				return true
			}
		case "user":
			if strings.TrimSpace(m.Content) == "" || !isHumanPromptMessage(m) {
				continue
			}
			humanCount++
			if humanCount > 1 {
				return true
			}
		}
	}
	return false
}

func claudeCodeAuthError(stderr string) bool {
	lower := strings.ToLower(stderr)
	for _, needle := range []string{
		"invalid api key",
		"not logged in",
		"please run /login",
		"oauth token has expired",
		"authentication_error",
		"unauthorized",
		"401",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func (c *GenericClient) claudeConversationID() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	if c.opencodeSessionIDOverride != "" {
		return c.opencodeSessionIDOverride
	}
	return c.sessionID
}

func (c *GenericClient) claudeSessionIDValue() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.claudeSessionID
}

func (c *GenericClient) setClaudeSessionID(id string) {
	c.sessionMu.Lock()
	c.claudeSessionID = id
	c.sessionMu.Unlock()
}

func (c *GenericClient) claudeConfigDirValue() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.claudeConfigDir
}

func (c *GenericClient) setClaudeConfigDir(dir string) {
	c.sessionMu.Lock()
	c.claudeConfigDir = dir
	c.sessionMu.Unlock()
}

// takeClaudeRewindPending consumes the in-memory rewind marker.
func (c *GenericClient) takeClaudeRewindPending() bool {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	pending := c.claudeRewindPending
	c.claudeRewindPending = false
	return pending
}

func (c *GenericClient) setClaudeRewindPending(pending bool) {
	c.sessionMu.Lock()
	c.claudeRewindPending = pending
	c.sessionMu.Unlock()
}

// claudeRewindPendingPeek reports the marker without consuming it.
func (c *GenericClient) claudeRewindPendingPeek() bool {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.claudeRewindPending
}

// claudeStoreKey resolves the persistence store and the session key shared by
// the session-id and rewind-marker paths. ok is false when there is no store
// or no key to persist under, so callers bail without repeating the guard.
func (c *GenericClient) claudeStoreKey() (store *ClaudeCodeSessionStore, sessionID string, ok bool) {
	store = currentClaudeCodeSessionStore()
	if store == nil {
		return nil, "", false
	}
	sessionID = c.claudeConversationID()
	if sessionID == "" || c.WorkDir == "" {
		return nil, "", false
	}
	return store, sessionID, true
}

// hydrateClaudeRewindPending reads the persisted marker. It is consulted only
// when no live marker exists, so a restart between rewind commit and the next
// send still starts a fresh CLI conversation.
func (c *GenericClient) hydrateClaudeRewindPending() bool {
	store, sessionID, ok := c.claudeStoreKey()
	if !ok || store.RewindPending == nil {
		return false
	}
	pending, err := store.RewindPending(c.WorkDir, sessionID)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("load rewind marker for %s: %v", sessionID, err))
		return false
	}
	return pending
}

func (c *GenericClient) hydrateClaudeSessionID() {
	if c.claudeSessionIDValue() != "" {
		return
	}
	store, sessionID, ok := c.claudeStoreKey()
	if !ok || store.Load == nil {
		return
	}
	id, err := store.Load(c.WorkDir, sessionID)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("load session id for %s: %v", sessionID, err))
		return
	}
	if id == "" {
		return
	}
	// Load the claude_config_dir that was in effect when the session id was
	// created. An empty stored value means the id predates this field: treat
	// it as "unchanged" so existing ids keep working.
	storedDir := ""
	if store.LoadClaudeConfigDir != nil {
		storedDir, err = store.LoadClaudeConfigDir(c.WorkDir, sessionID)
		if err != nil {
			emitDebug("CLAUDE-CODE", fmt.Sprintf("load claude_config_dir for %s: %v", sessionID, err))
			storedDir = ""
		}
	}
	currentDir := profileenv.ClaudeConfigDir(c.WorkDir)
	if storedDir != "" && currentDir != storedDir {
		// claude_config_dir changed: the stored id is stale, start fresh.
		emitDebug("CLAUDE-CODE", fmt.Sprintf("claude_config_dir changed for %s, starting fresh session", sessionID))
		return
	}
	c.setClaudeSessionID(id)
	c.setClaudeConfigDir(currentDir)
}

func (c *GenericClient) persistClaudeSessionID(id string) {
	if id == "" {
		return
	}
	// A side query's id names a fork that is never written to disk: keeping it
	// would make a later call resume a session that does not exist.
	if c.claudeSideQuery {
		return
	}
	c.setClaudeSessionID(id)
	// Resolve the store key early so we can persist both the id and the
	// claude_config_dir together.
	store, sessionID, ok := c.claudeStoreKey()
	if !ok || store.Save == nil {
		c.setClaudeRewindPending(false)
		return
	}
	// Record the claude_config_dir in effect so a later change forces a fresh
	// session instead of resuming under the old config dir. Persist it
	// alongside the id so a restart still detects the change.
	dir := profileenv.ClaudeConfigDir(c.WorkDir)
	c.setClaudeConfigDir(dir)
	if store.SaveClaudeConfigDir != nil {
		if err := store.SaveClaudeConfigDir(c.WorkDir, sessionID, dir); err != nil {
			emitDebug("CLAUDE-CODE", fmt.Sprintf("save claude_config_dir for %s: %v", sessionID, err))
		}
	}
	// A captured id proves the fresh session started: the rewind is consumed.
	c.setClaudeRewindPending(false)
	if err := store.Save(c.WorkDir, sessionID, id); err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("save session id for %s: %v", sessionID, err))
	}
}

func truncateCC(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// setActiveCwd records the chat folder claude-code runs in. It is guarded by
// sessionMu because Agent.SetActiveCwd can run while a turn is reading it.
func (c *GenericClient) setActiveCwd(dir string) {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	c.ActiveCwd = dir
}

// claudeRunDir is the directory the claude CLI starts in: the chat folder when
// one is set, else the project root. Its session store and change recorder stay
// on WorkDir.
func (c *GenericClient) claudeRunDir() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	if c.ActiveCwd != "" {
		return c.ActiveCwd
	}
	return c.WorkDir
}
