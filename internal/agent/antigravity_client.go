package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/changes"
)

// AntigravityModelAliases are the model ids the Gemini CLI accepts for ACP
// (`gemini --experimental-acp --model <id>`), taken from the Gemini CLI model
// constants. Sorted. Shared by the picker wiring so the lists cannot drift.
var AntigravityModelAliases = []string{
	"auto-gemini-2.5",
	"auto-gemini-3",
	"gemini-2.5-flash",
	"gemini-2.5-flash-lite",
	"gemini-2.5-pro",
	"gemini-3-flash-preview",
	"gemini-3-pro-preview",
}

// AntigravityMainModelIDs returns the selectable main-model ids when the Gemini
// CLI resolves. Empty when it is absent, so a picker never offers a model that
// cannot run.
func AntigravityMainModelIDs() []string {
	if _, err := geminiCLIPath(); err != nil {
		return nil
	}
	ids := make([]string, 0, len(AntigravityModelAliases))
	for _, model := range AntigravityModelAliases {
		ids = append(ids, "antigravity/"+model)
	}
	return ids
}

// errAntigravityCancelTimeout means the agent never acknowledged session/cancel.
// Its process has been killed; the turn still returns cleanly.
var errAntigravityCancelTimeout = errors.New("antigravity: gemini did not acknowledge cancel; process killed")

// antigravityTurn collects one prompt's output. apply runs on the reader
// goroutine, finish on the turn goroutine; the mutex covers the window where a
// late frame races the turn's end.
type antigravityTurn struct {
	onDelta func(kind, text string)
	redact  func(string) string

	mu       sync.Mutex
	finished bool
	text     strings.Builder
	notices  []string
	titles   map[string]string
}

func newAntigravityTurn(onDelta func(kind, text string), redact func(string) string) *antigravityTurn {
	return &antigravityTurn{onDelta: onDelta, redact: redact, titles: map[string]string{}}
}

// apply folds one session/update into the turn. Message text streams to
// onDelta and is accumulated for the final content. Tool events become display
// notices only: Gemini runs its own tool loop, so they must never become
// ocode ToolCalls, which Step would execute a second time.
func (t *antigravityTurn) apply(u acpUpdate) {
	var delta string
	t.mu.Lock()
	if t.finished {
		t.mu.Unlock()
		return
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		delta = antigravityChunkText(u.Content)
		t.text.WriteString(delta)
	case "agent_thought_chunk":
		// Reasoning is not streamed or persisted. Shortcut: the UI has no
		// thinking row for this transport yet, so it is only logged.
		emitDebug("ANTIGRAVITY", "thought chunk (not shown)")
	case "tool_call":
		if u.ToolCallID != "" {
			t.titles[u.ToolCallID] = u.Title
		}
		t.notices = appendClaudeToolNotice(t.notices, t.redact("→ "+u.Title))
	case "tool_call_update":
		name := t.titles[u.ToolCallID]
		if name == "" {
			name = u.Title
		}
		if u.Status != "" {
			t.notices = appendClaudeToolNotice(t.notices, t.redact("← "+name+" "+u.Status))
		}
	default:
		emitDebug("ANTIGRAVITY", "ignored session/update "+u.SessionUpdate)
	}
	t.mu.Unlock()
	if delta != "" && t.onDelta != nil {
		t.onDelta("text", delta)
	}
}

// finish seals the turn and returns its content and notices. Idempotent.
func (t *antigravityTurn) finish() (string, []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.finished = true
	return t.text.String(), append([]string(nil), t.notices...)
}

// antigravityChunkText reads the text of a content block. Non-text blocks give "".
func antigravityChunkText(raw json.RawMessage) string {
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &block) != nil || block.Type != "text" {
		return ""
	}
	return block.Text
}

// antigravityStopReason extracts stopReason from a session/prompt response.
func antigravityStopReason(f acpFrame) (string, error) {
	if f.Error != nil {
		return "", fmt.Errorf("antigravity: session/prompt failed: %s", f.Error.Message)
	}
	var res struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(f.Result, &res); err != nil {
		return "", fmt.Errorf("antigravity: prompt result: %w", err)
	}
	return res.StopReason, nil
}

// prompt sends one session/prompt and waits for its response. On ctx end it
// sends session/cancel and waits up to antigravityCancelGrace for the agent to
// answer. A silent agent is reported as errAntigravityCancelTimeout after its
// process is killed.
func (p *antigravityProc) prompt(ctx context.Context, policy antigravityPolicy, turn *antigravityTurn, text string) (string, error) {
	p.mu.Lock()
	sid := p.acpSessionID
	p.policy = policy
	p.active = turn
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.active = nil
		p.mu.Unlock()
		turn.finish()
	}()

	ch, err := p.request("session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    []map[string]any{{"type": "text", "text": text}},
	}, nil)
	if err != nil {
		return "", err
	}
	select {
	case f := <-ch:
		return antigravityStopReason(f)
	case <-p.done:
		select {
		case f := <-ch:
			return antigravityStopReason(f)
		default:
		}
		return "", p.exitError()
	case <-ctx.Done():
	}

	if err := p.notify("session/cancel", map[string]any{"sessionId": sid}); err != nil {
		emitDebug("ANTIGRAVITY", "session/cancel write failed: "+err.Error())
	}
	timer := time.NewTimer(antigravityCancelGrace)
	defer timer.Stop()
	select {
	case f := <-ch:
		return antigravityStopReason(f)
	case <-p.done:
		// The process went away while cancelling. Nothing more will arrive, so
		// the turn ends as cancelled instead of surfacing an exit error.
		return "cancelled", nil
	case <-timer.C:
		emitDebug("ANTIGRAVITY", "cancel not acknowledged within grace; killing gemini")
		p.kill()
		return "", errAntigravityCancelTimeout
	}
}

// antigravitySplitTurn splits a transcript into the earlier conversation (up to
// and including the last assistant message) and the current request (the user
// messages after it). The same rule as chatClaudeCode: a synthetic tail block
// cannot be mistaken for the human prompt.
func antigravitySplitTurn(messages []Message) ([]Message, string) {
	last := len(messages) - 1
	for last >= 0 && messages[last].Role != "assistant" {
		last--
	}
	var parts []string
	for _, m := range messages[last+1:] {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			parts = append(parts, m.Content)
		}
	}
	return messages[:last+1], strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// antigravityTranscript renders the earlier user and assistant text as plain
// lines, for resending after a restart. Tool messages and empty turns are skipped.
// Shortcut: unbounded. A long conversation is sent whole; see TODO.md.
func antigravityTranscript(earlier []Message) string {
	var b strings.Builder
	for _, m := range earlier {
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		switch m.Role {
		case "user":
			b.WriteString("User: " + text + "\n\n")
		case "assistant":
			b.WriteString("Assistant: " + text + "\n\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// antigravityRestartNotice is the visible Notice on a turn that resent the
// transcript. It tells the user the agent's own memory is gone.
const antigravityRestartNotice = "agent process restarted; earlier conversation resent, agent-side memory lost"

// antigravityRestartPrompt wraps the resent transcript so the agent treats it as
// context and answers only the current request.
func antigravityRestartPrompt(transcript, request string) string {
	return "The agent process restarted, so your memory of this conversation is gone. " +
		"The earlier conversation is below for context only. Do not repeat it; answer the current request.\n\n" +
		"<earlier_conversation>\n" + transcript + "\n</earlier_conversation>\n\n" +
		"Current request:\n" + request
}

// chatAntigravity runs one turn through the Gemini CLI's ACP agent. The process
// is long-lived per conversation (see antigravitySession), so only the first turn
// pays the start-up cost. Gemini runs its own tool loop, like the claude-code path.
func (c *GenericClient) chatAntigravity(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	// Refuse a remote project: WorkDir names a path on the SSH/WSL host, while
	// the gemini process started here runs locally.
	if c.ProjectHost != "" {
		return nil, fmt.Errorf("antigravity: remote project %q is not supported; run the chat on its host", c.ProjectHost)
	}
	// A nil mode callback marks a background/side client. Refusing it keeps side
	// calls out of the live Gemini session: bindSideClient never sets this callback.
	if c.PermissionModeFn == nil {
		return nil, fmt.Errorf("antigravity: permission mode is unavailable; refusing to run")
	}
	// ACP requires an absolute cwd, so a turn with no project directory cannot run.
	if c.WorkDir == "" {
		return nil, fmt.Errorf("antigravity: no project directory; the ACP session needs a cwd")
	}
	// The conversation id keys the process. Without one, two conversations
	// could share a process and each other's history.
	key := c.claudeConversationID()
	if key == "" {
		return nil, fmt.Errorf("antigravity: no session id; refusing to run without one to key the gemini process")
	}
	earlier, request := antigravitySplitTurn(messages)
	if request == "" {
		return nil, fmt.Errorf("antigravity: no user message to send")
	}

	s := acquireAntigravitySession(key, c.Model)
	if err := s.lockTurn(ctx); err != nil {
		return nil, err
	}
	defer s.unlockTurn()

	// Same pre/post stat hook as claude-code: Gemini writes files in its own
	// process, so this is the only way its changes reach ocode's tracking.
	var recorder changes.BashRecorder
	var baseline changes.BashBaseline
	if c.Changes != nil && c.WorkDir != "" {
		recorder = changes.NewStatBashRecorder(c.WorkDir, c.Changes,
			changes.WithWriteHook(func(touches []changes.BashTouch) {
				if c.SnapshotStore == nil {
					return
				}
				for _, touch := range touches {
					c.SnapshotStore.RecordExternalWrite(touch.Path)
				}
			}))
		baseline = recorder.Pre()
	}

	msg, err := c.runAntigravityTurn(ctx, s, antigravityTranscript(earlier), request)
	if recorder != nil {
		exitCode := 0
		if err != nil {
			exitCode = 1
		}
		recorder.Post(baseline, "antigravity", exitCode)
	}
	return msg, err
}

// runAntigravityTurn sends one prompt. A fresh process has no memory of the
// conversation, so when there is earlier conversation the transcript is resent
// ahead of the request and the turn carries the restart Notice.
func (c *GenericClient) runAntigravityTurn(ctx context.Context, s *antigravitySession, transcript, request string) (*Message, error) {
	p, fresh, err := s.ensureProc(ctx, c.WorkDir)
	if err != nil {
		return nil, err
	}
	text := request
	resent := fresh && transcript != ""
	if resent {
		text = antigravityRestartPrompt(transcript, request)
	}
	turn := newAntigravityTurn(c.onDelta(), c.redactClaudeNotice)
	policy := antigravityPolicy{mode: c.PermissionModeFn, auto: c.AutoPermissionEnabledFn}
	stop, err := p.prompt(ctx, policy, turn, text)
	if errors.Is(err, errAntigravityCancelTimeout) {
		dropAntigravitySession(s)
		stop, err = "cancelled", nil
	}
	if err != nil {
		return nil, err
	}
	content, notices := turn.finish()
	// A cancelled turn may legitimately have no text yet; anything else must.
	if strings.TrimSpace(content) == "" && stop != "cancelled" {
		return nil, fmt.Errorf("antigravity: empty result (stopReason %q)", stop)
	}
	// Usage is left empty: the ACP prompt result carries no token counts, and
	// inventing them would corrupt the spend ledger. See TODO.md.
	msg := &Message{Role: "assistant", Content: content, Model: "antigravity/" + c.Model}
	var parts []string
	if resent {
		parts = append(parts, antigravityRestartNotice)
	}
	if len(notices) > 0 {
		// Display-only, like the claude-code tool rows: never sent to a model.
		parts = append(parts, "Antigravity tools:\n"+strings.Join(notices, "\n"))
	}
	msg.Notice = strings.Join(parts, "\n")
	return msg, nil
}

// antigravityConversationKey is the key the active client's gemini process is
// registered under ("" when the client is not a GenericClient).
func (a *Agent) antigravityConversationKey() string {
	if a == nil {
		return ""
	}
	if gc, ok := a.client.(*GenericClient); ok {
		return gc.claudeConversationID()
	}
	return ""
}

// closeAntigravityOnRekey kills the gemini process registered under prevKey
// when the conversation identity has moved away from it (/reset-id, /new).
// Call it after the identity change.
func (a *Agent) closeAntigravityOnRekey(prevKey string) {
	if prevKey != "" && prevKey != a.antigravityConversationKey() {
		closeAntigravitySession(prevKey)
	}
}

// closeAntigravityOnSwap kills the gemini process when the client is replaced
// by one that cannot reuse it: another provider, another model, or another
// conversation. Replacing a client with an identical antigravity one keeps the process.
func closeAntigravityOnSwap(prev, next LLMClient) {
	pg, ok := prev.(*GenericClient)
	if !ok || pg.Provider != "antigravity" {
		return
	}
	key := pg.claudeConversationID()
	if key == "" {
		return
	}
	if ng, ok := next.(*GenericClient); ok && ng.Provider == "antigravity" && ng.Model == pg.Model && ng.claudeConversationID() == key {
		return
	}
	closeAntigravitySession(key)
}
