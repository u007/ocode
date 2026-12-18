package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/plugins"
	"github.com/u007/ocode/internal/tool"
)

// A ui ask (tool.AskKindUI) is answered through the same pipeline as a question:
// one sentinel, one pending-ask scan, one continuation. What is specific to ui
// lives here: the answer is a set of state values checked against the spec's
// $bindState paths, and an optional answer hook runs between the answer and the
// model's next step.
//
// Hook stage, in order:
//  1. HandleAnswerQuestion validates the answer, then calls startUIAskHook under
//     as.mu. That call rewrites the sentinel SYNCHRONOUSLY to
//     tool.UIAnswerHookRunningResult, mirrors it to disk and releases as.mu. The
//     ask is therefore no longer pending, so GET /state during the hook shows no
//     dialog, and a second answer finds nothing to resolve.
//  2. spawnAskWork runs runUIAskHookStage with no session lock held. A slow hook
//     never blocks /state or any other request for this session.
//  3. The stage re-locks through claimUIAskTail, which retries findPendingSession
//     while the session stays busy, for at most uiAskRecordWait, and checks that
//     the same interim row is still the tail. It then writes {answers, hook} into
//     the row and resumes the turn. Stop (cancelAskHookLocked) writes
//     tool.ToolCancelledResult instead and does not resume the model. turnActive
//     and the heartbeat cover the whole of step 3, so a send is refused busy
//     until the result is recorded.

// uiAskRecordWait bounds how long the hook stage keeps retrying the session lock
// after its hook has finished. One findPendingSession call waits only
// pendingSessionLockWait, and a turn can hold as.mu longer than that (the
// auto-continue judge runs under the lock). The result must not be dropped for
// that. Each attempt can overshoot by one pendingSessionLockWait. It is a var
// only so a test can shorten the busy path.
var uiAskRecordWait = 30 * time.Second

// uiAskClaimedHook runs as soon as the hook stage holds the session lock. It is a
// var only so a test can panic right after the claim and prove the lock is
// released. Production leaves it empty.
var uiAskClaimedHook = func() {}

// uiAskRecordBackoff is the pause between claimUIAskTail attempts. No lock is
// held during it.
const uiAskRecordBackoff = 250 * time.Millisecond

// loadUIHookConfig reads the user's ui.hooks on every answer. It is a variable
// only so tests can inject hooks; production always reads the user's global
// config (config.LoadUIHooks).
var loadUIHookConfig = config.LoadUIHooks

// uiAnswerMaxBytes caps one ui answer. The form's state is small by design.
const uiAnswerMaxBytes = 16 << 10

// uiHookOutputMaxBytes caps what a hook may write to stdout. It is the same as
// the largest spec, since a hook may answer with a result_spec.
const uiHookOutputMaxBytes = tool.UISpecMaxBytes

// askHookRun is the answer hook running for one session's ui ask.
type askHookRun struct {
	requestID string
	cancel    context.CancelFunc
}

// uiHookResult is the hook outcome recorded in an answered ui ask.
type uiHookResult struct {
	OK         bool            `json:"ok"`
	Output     string          `json:"output,omitempty"`
	ResultSpec json.RawMessage `json:"result_spec,omitempty"`
	Error      string          `json:"error,omitempty"`
}

// uiHookStdin is the JSON a hook reads on stdin.
type uiHookStdin struct {
	Hook        string                     `json:"hook"`
	SessionID   string                     `json:"session_id"`
	ProjectRoot string                     `json:"project_root"`
	ToolCallID  string                     `json:"tool_call_id"`
	Answers     map[string]json.RawMessage `json:"answers"`
	SpecTitle   string                     `json:"spec_title"`
}

// uiHookStdout is the JSON a hook may write on stdout. Anything else on stdout
// is taken as plain output text.
type uiHookStdout struct {
	Output     string          `json:"output,omitempty"`
	ResultSpec json.RawMessage `json:"result_spec,omitempty"`
	Error      string          `json:"error,omitempty"`
}

// uiAnswerResult is the tool result an answered ui ask becomes. Answers is keyed
// by JSON pointer (the $bindState path), not by top-level state key.
type uiAnswerResult struct {
	Answers map[string]json.RawMessage `json:"answers"`
	Hook    *uiHookResult              `json:"hook,omitempty"`
}

// uiAnswerJSON encodes the tool result of an answered ui ask. hook is nil when
// the ask named no hook, so the key is omitted.
func uiAnswerJSON(values map[string]json.RawMessage, hook *uiHookResult) (string, error) {
	data, err := json.Marshal(uiAnswerResult{Answers: values, Hook: hook})
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// uiHookWithheldError is the hook.error recorded in place of a hook result the
// content guardrail flagged. The model is told why, and never sees the output.
const uiHookWithheldError = "hook output withheld: the content guardrail flagged it, so it was not delivered to the model"

// recordUIAskResult is the answered row the model reads, in Step's order: redact
// and guard (finalizeUIAskResult), then the tool-output budget. display is the
// full text when the budget cut it, and "" otherwise. A finalize error is
// returned with the "Error: ..." text the model reads, as on the Step path.
func recordUIAskResult(ctx context.Context, ag *agent.Agent, requestID string, values map[string]json.RawMessage, hook *uiHookResult) (recorded, display string, err error) {
	full, err := finalizeUIAskResult(ctx, ag, values, hook)
	if err != nil {
		full = "Error: " + err.Error()
	}
	recorded = agent.TruncateToolResult(requestID, full)
	if recorded != full {
		display = full
	}
	return recorded, display, err
}

// finalizeUIAskResult builds the answered result the model sees, before the
// tool-output budget is applied. The answers and the hook result go through
// ScanUIAskResult (redaction, then the content guard on the hook output). A
// withheld hook is replaced by a plain hook.error. The result is the same shape as
// uiAnswerJSON: {"answers": {...}, "hook": {...}}, with hook omitted when nil.
func finalizeUIAskResult(ctx context.Context, ag *agent.Agent, values map[string]json.RawMessage, hook *uiHookResult) (string, error) {
	answers, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	var hookRaw json.RawMessage
	if hook != nil {
		if hookRaw, err = json.Marshal(hook); err != nil {
			return "", err
		}
	}
	outAnswers, outHook, withheld, err := ag.ScanUIAskResult(ctx, answers, hookRaw)
	if err != nil {
		return "", err
	}
	if withheld {
		if outHook, err = json.Marshal(uiHookResult{Error: uiHookWithheldError}); err != nil {
			return "", err
		}
	}
	data, err := json.Marshal(struct {
		Answers json.RawMessage `json:"answers"`
		Hook    json.RawMessage `json:"hook,omitempty"`
	}{Answers: outAnswers, Hook: outHook})
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// jsonKindOf names the JSON kind of one raw value: string, number, bool, null,
// object or array. Anything else is "invalid".
func jsonKindOf(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "invalid"
	}
	switch c := t[0]; {
	case c == '"':
		return "string"
	case c == '{':
		return "object"
	case c == '[':
		return "array"
	case c == 't' || c == 'f':
		return "bool"
	case c == 'n':
		return "null"
	case c == '-' || (c >= '0' && c <= '9'):
		return "number"
	}
	return "invalid"
}

// uiBindingPaths collects every JSON pointer an answer may address. A pointer is
// a $bindState string found anywhere inside any element's props, nested at any
// depth. Each top-level state key is also a pointer ("/<key>"), so a bare state
// entry stays addressable even when no element binds it.
func uiBindingPaths(spec json.RawMessage) (map[string]bool, map[string]json.RawMessage, error) {
	var shape struct {
		Elements map[string]struct {
			Props json.RawMessage `json:"props"`
		} `json:"elements"`
		State map[string]json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(spec, &shape); err != nil {
		return nil, nil, fmt.Errorf("the spec of this form is unreadable: %w", err)
	}
	paths := make(map[string]bool)
	for key := range shape.State {
		paths["/"+key] = true
	}
	var walk func(v interface{})
	walk = func(v interface{}) {
		switch t := v.(type) {
		case map[string]interface{}:
			if ptr, ok := t["$bindState"].(string); ok {
				paths[ptr] = true
			}
			for _, child := range t {
				walk(child)
			}
		case []interface{}:
			for _, child := range t {
				walk(child)
			}
		}
	}
	for _, el := range shape.Elements {
		if len(el.Props) == 0 {
			continue
		}
		var props interface{}
		if err := json.Unmarshal(el.Props, &props); err != nil {
			return nil, nil, fmt.Errorf("the props of an element in this form are unreadable: %w", err)
		}
		walk(props)
	}
	return paths, shape.State, nil
}

// validateUIAnswers checks a ui answer against the spec it answers. The answer
// must be a JSON object of at most uiAnswerMaxBytes. Every key must be a
// $bindState path the spec declares (or a top-level state key). A non-null value
// must match the JSON kind of the state value at that pointer. A null initial
// value, or a pointer the state does not define yet, accepts a string, number or
// bool. Keys absent from the answer keep their state. Errors name the pointer,
// never the value, because a form's values can be sensitive.
func validateUIAnswers(spec json.RawMessage, raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) > uiAnswerMaxBytes {
		return nil, fmt.Errorf("answers are %d bytes; the limit is %d", len(raw), uiAnswerMaxBytes)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, fmt.Errorf("answers must be an object keyed by $bindState path for this form")
	}
	paths, state, err := uiBindingPaths(spec)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !paths[key] {
			return nil, fmt.Errorf("answer path %q is not bound by any element of this form", key)
		}
		got := jsonKindOf(values[key])
		if got == "null" {
			continue
		}
		initial, defined := tool.ResolveUIStatePointer(state, key)
		if !defined || jsonKindOf(initial) == "null" {
			if got == "string" || got == "number" || got == "bool" {
				continue
			}
			return nil, fmt.Errorf("answer for %q must be a string, number, boolean or null", key)
		}
		if want := jsonKindOf(initial); got != want {
			return nil, fmt.Errorf("answer for %q must be a JSON %s, the form's value there is one", key, want)
		}
	}
	return values, nil
}

// cancelAskHookLocked cancels the answer hook running in sessionID, if any. The
// caller holds cancelMu. Stop calls it, so a hook never outlives its turn.
func (h *Handler) cancelAskHookLocked(sessionID string) {
	if run := h.askHooks[sessionID]; run != nil {
		run.cancel()
	}
}

// startUIAskHook begins the answer hook stage for a validated ui answer. The
// caller holds as.mu, and this function releases it on every path. The sentinel
// becomes the interim result before the lock is released, so the ask is never
// visible as pending while the hook runs. Once it returns nil, the caller writes
// 202.
func (h *Handler) startUIAskHook(sessID string, as *agentSession, requestID string, ui tool.QuestionPrompt, values map[string]json.RawMessage) error {
	ctx, cancel := context.WithCancel(context.Background())
	h.cancelMu.Lock()
	if h.askHooks == nil {
		h.askHooks = make(map[string]*askHookRun)
	}
	if h.askHooks[sessID] != nil {
		h.cancelMu.Unlock()
		cancel()
		as.mu.Unlock()
		return errors.New("another ask's answer hook is still running for this session")
	}
	h.askHooks[sessID] = &askHookRun{requestID: requestID, cancel: cancel}
	h.cancelMu.Unlock()

	tail := len(as.messages) - 1
	working := append([]agent.Message(nil), as.messages...)
	working[tail].Content = tool.UIAnswerHookRunningResult
	h.rewriteAskResult(sessID, working, tail)
	as.messages = working
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "question_resolved", Data: map[string]string{"request_id": requestID}})
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "messages", Data: as.messages})

	projectRoot := as.agent.WorkDir()
	// The agent is read here, under as.mu, and handed to the stage: the stage runs
	// with no lock, so it must not read as.agent itself. It vets the hook output.
	ag := as.agent
	model := as.model
	as.mu.Unlock()

	h.spawnAskWork(sessID, nil, func() {
		h.runUIAskHookStage(ctx, cancel, sessID, requestID, ui, values, projectRoot, model, ag)
	})
	return nil
}

// runUIAskHookStage is the body of the hook goroutine. It holds no session lock
// while the hook runs.
func (h *Handler) runUIAskHookStage(ctx context.Context, cancel context.CancelFunc, sessID, requestID string, ui tool.QuestionPrompt, values map[string]json.RawMessage, projectRoot, model string, ag *agent.Agent) {
	defer h.endAskHook(sessID, cancel)

	// turnActive and the heartbeat cover the hook AND the wait for the session
	// lock below, so a send from the user is refused busy until the result is
	// recorded. endWait releases them. It runs explicitly on every path before a
	// hand-off, because the continuation sets turnActive itself on its own
	// goroutine and a late release would clear it mid-Step. The defer is only a
	// backstop for a panic; OnceFunc makes it a no-op after the explicit call.
	h.sessions.setTurnActive(sessID, true)
	stopHeartbeat := h.startTurnHeartbeat(sessID)
	h.publishTurnStarted(sessID, model)
	endWait := sync.OnceFunc(func() {
		stopHeartbeat()
		h.sessions.setTurnActive(sessID, false)
	})
	defer endWait()

	result := h.runUIAskHook(ctx, ui.Hook, uiHookStdin{
		Hook:        ui.Hook,
		SessionID:   sessID,
		ProjectRoot: projectRoot,
		ToolCallID:  requestID,
		Answers:     values,
		SpecTitle:   ui.Header,
	})

	as, busy := h.claimUIAskTail(sessID, requestID, uiAskRecordWait)
	endWait()
	if as == nil && !busy {
		// findPendingSession finds a session only while the ask is still in its
		// trailing round. A session that is in memory but whose transcript moved
		// past the interim row is the superseded case, and it needs its lock to
		// rewrite that row. Only a session that is not in memory is gone.
		as, busy = h.claimUIAskSession(sessID, uiAskRecordWait)
	}
	// From the claim on, this stage owns as.mu until it hands the lock to the
	// continuation. The ui stage is spawned with held == nil, so spawnAskWork's
	// recover does not unlock for it: a panic on any path below would leave the
	// session locked for good. release is the only unlock on those paths, and the
	// hand-off clears held first, because the continuation owns the lock after it.
	held := as != nil
	release := func() {
		if held {
			held = false
			as.mu.Unlock()
		}
	}
	defer release()
	uiAskClaimedHook()

	// Every return below publishes a terminal turn event (publishTurnError): the
	// stage announced turn_started at its top, and the web clears its running
	// state only on a terminal event.
	//
	// A Stop cancels ctx (cancelAskHookLocked), so it is seen here whether it
	// arrived during the hook or during the lock wait. pendingCancel needs no
	// handling on this path: releaseTurnInFlight clears it when this stage's
	// in-flight unit ends.
	cancelled := ctx.Err() != nil
	if busy {
		log.Printf("serve error: ui ask %s: session still busy after %s; result not recorded", requestID, uiAskRecordWait)
		h.publishTurnError(sessID, errors.New("the form's hook finished but its result could not be recorded; the session stayed busy"), "")
		return
	}
	if as == nil {
		log.Printf("serve: ui ask %s: session gone before its hook finished; result dropped", requestID)
		h.publishTurnError(sessID, errors.New("the form's hook finished after its session was closed; its result was dropped"), "")
		return
	}
	tail := len(as.messages) - 1
	if tail < 0 || as.messages[tail].ToolID != requestID || !tool.UIAnswerHookRunning(as.messages[tail].Content) {
		// The transcript moved on past the interim row. If that row still says
		// "the result follows", it is rewritten to the lost-result text, so the
		// transcript never keeps a promise nothing will keep.
		h.loseSupersededUIAnswer(sessID, as, requestID, values, ag)
		release()
		log.Printf("serve: ui ask %s: superseded while its hook ran; result dropped", requestID)
		h.publishTurnError(sessID, errors.New("the session moved on while the form's hook ran; its result was dropped"), "")
		return
	}
	if cancelled {
		// Stop arrived while the hook ran. Record the cancellation rather than
		// resume: the user stopped the turn, and the model must not continue on a
		// half-finished form.
		working := append([]agent.Message(nil), as.messages...)
		working[tail].Content = tool.ToolCancelledResult
		h.rewriteAskResult(sessID, working, tail)
		as.messages = working
		h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "messages", Data: as.messages})
		release()
		log.Printf("serve: ui ask %s: stopped while its hook ran; not resumed", requestID)
		h.publishTurnError(sessID, ErrTurnCancelled, "")
		return
	}
	// The recorded result follows the Step dispatch order: redact, guard the
	// untrusted hook output, then apply the tool-output budget. A failure in the
	// first step is the tool's result, as it is on the Step path.
	recorded, display, err := recordUIAskResult(ctx, ag, requestID, values, &result)
	if err != nil {
		log.Printf("serve error: ui ask %s: finalize result: %v", requestID, err)
	}
	working := append([]agent.Message(nil), as.messages...)
	working[tail].Content = recorded
	if display != "" {
		// The model reads the truncated Content. The web shows the whole result.
		working[tail].DisplayContent = display
	}
	held = false
	h.publishAndContinue(sessID, as, working, requestID)
}

// loseSupersededUIAnswer rewrites the interim row of requestID to
// tool.UIAnswerHookLostResult when the session still holds that row, followed by
// the answers, redacted and budgeted the same way as a recorded result (no hook,
// so no guard call). The caller holds as.mu. If the row is gone, nothing changes.
func (h *Handler) loseSupersededUIAnswer(sessID string, as *agentSession, requestID string, values map[string]json.RawMessage, ag *agent.Agent) {
	idx := -1
	for i := range as.messages {
		if as.messages[i].ToolID == requestID && tool.UIAnswerHookRunning(as.messages[i].Content) {
			idx = i
		}
	}
	if idx < 0 {
		return
	}
	text := tool.UIAnswerHookLostResult
	if recorded, _, err := recordUIAskResult(context.Background(), ag, requestID, values, nil); err != nil {
		log.Printf("serve error: ui ask %s: finalize lost answers: %v", requestID, err)
	} else {
		text += " Answers: " + recorded
	}
	working := append([]agent.Message(nil), as.messages...)
	working[idx].Content = text
	h.rewriteAskResult(sessID, working, idx)
	as.messages = working
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "messages", Data: as.messages})
}

// isUIHookRunningRow matches the interim row an answered ui ask holds while its
// hook runs. It is the only row claimUIAskTail looks for.
func isUIHookRunningRow(m agent.Message) bool {
	return m.Role == "tool" && tool.UIAnswerHookRunning(m.Content)
}

// claimUIAskTail takes the session lock for the hook stage and returns the session
// with it held, or busy when the lock stayed held for the whole wait. A busy
// lock is retried every uiAskRecordBackoff until wait has passed. The retry
// stops early on server shutdown, because shutdown joins this work. It does not
// stop on a cancelled context: a Stop must still reach the row, or the row stays
// on the interim text with nothing left to finish it. No lock is held while it
// waits.
func (h *Handler) claimUIAskTail(sessID, requestID string, wait time.Duration) (as *agentSession, busy bool) {
	deadline := time.Now().Add(wait)
	for {
		found, _, locked := h.findPendingSession(sessID, requestID, isUIHookRunningRow)
		if !locked {
			return found, false
		}
		if !time.Now().Before(deadline) || h.shutdownBegun() {
			return nil, true
		}
		time.Sleep(uiAskRecordBackoff)
	}
}

// claimUIAskSession takes the lock of sessID's in-memory session, for the hook
// stage's superseded path: the session is there, but its trailing round no longer
// holds the interim row, so claimUIAskTail cannot find it. It returns nil when the
// session is not in memory. A busy lock is polled like claimUIAskTail, for at most
// wait.
func (h *Handler) claimUIAskSession(sessID string, wait time.Duration) (as *agentSession, busy bool) {
	deadline := time.Now().Add(wait)
	for {
		found := h.lookupAgentSession(sessID)
		if found == nil {
			return nil, false
		}
		if found.mu.TryLock() {
			return found, false
		}
		if !time.Now().Before(deadline) || h.shutdownBegun() {
			return nil, true
		}
		time.Sleep(uiAskRecordBackoff)
	}
}

// endAskHook clears the hook registration for sessID and cancels its context.
func (h *Handler) endAskHook(sessID string, cancel context.CancelFunc) {
	h.cancelMu.Lock()
	delete(h.askHooks, sessID)
	h.cancelMu.Unlock()
	cancel()
}

// runUIAskHook runs the named hook from the user's config. Every failure, a missing
// name, bad config, a non-zero exit, a timeout, oversize output or a rejected
// result_spec, becomes hook.error. The turn still resumes so the model sees it.
func (h *Handler) runUIAskHook(ctx context.Context, name string, in uiHookStdin) uiHookResult {
	hooks, err := loadUIHookConfig()
	if err != nil {
		return uiHookResult{Error: err.Error()}
	}
	hook, ok := hooks[name]
	if !ok {
		return uiHookResult{Error: fmt.Sprintf("no hook named %q is configured under ui.hooks", name)}
	}
	stdin, err := json.Marshal(in)
	if err != nil {
		return uiHookResult{Error: fmt.Sprintf("encode hook input: %v", err)}
	}
	timeout := time.Duration(config.UIHookDefaultTimeoutSeconds) * time.Second
	if hook.TimeoutSeconds > 0 {
		timeout = time.Duration(hook.TimeoutSeconds) * time.Second
	}
	// An empty cwd runs in the session's project root, never the server's process
	// directory: a Finder-launched desktop app starts in "/".
	dir := hook.Cwd
	if dir == "" {
		dir = in.ProjectRoot
	}
	run, err := plugins.RunCommandHook(ctx, plugins.CommandHook{Command: hook.Command, Dir: dir, Timeout: timeout}, stdin, uiHookOutputMaxBytes)
	if err != nil {
		if run.ExitCode < 0 {
			return uiHookResult{Error: fmt.Sprintf("hook %q did not complete: %v", name, err)}
		}
		return uiHookResult{Error: fmt.Sprintf("hook %q exited with code %d", name, run.ExitCode)}
	}
	if run.Truncated {
		return uiHookResult{Error: fmt.Sprintf("hook %q wrote more than %d bytes of output", name, uiHookOutputMaxBytes)}
	}

	out := strings.TrimSpace(run.Stdout)
	res := uiHookResult{OK: true}
	var parsed uiHookStdout
	if strings.HasPrefix(out, "{") && json.Unmarshal([]byte(out), &parsed) == nil {
		res.Output = parsed.Output
		res.ResultSpec = parsed.ResultSpec
		res.Error = parsed.Error
	} else {
		res.Output = out
	}
	// A null result_spec is the same as an absent one. Without this, the literal
	// "null" is validated as a spec and turns a successful hook into a hook error.
	if strings.TrimSpace(string(res.ResultSpec)) == "null" {
		res.ResultSpec = nil
	}
	if len(res.ResultSpec) > 0 {
		if err := tool.ValidateUISpec(res.ResultSpec); err != nil {
			res.ResultSpec = nil
			res.Error = joinHookErrors(res.Error, "result_spec rejected: "+err.Error())
		}
	}
	res.OK = res.Error == ""
	return res
}

// joinHookErrors appends a second hook error to the first, keeping both.
func joinHookErrors(first, second string) string {
	if first == "" {
		return second
	}
	return first + "; " + second
}

// uiAskAnswerRefusal is what a question-only answer path (Pulse, the peer
// socket, the /rc bridge) says when asked to answer a ui ask. Only the user
// answers a form, in the web app.
const uiAskAnswerRefusal = "this is a model-composed form, not a question; it can only be answered by the user in the web app"

// pendingAskIsUI reports whether requestID is a pending ui ask of sessionID,
// read from the ask's own transcript row under the session lock (findPendingSession
// waits for it). It is the explicit kind check for the question-only answer paths,
// so it never infers the kind from the answer's shape.
//
// busy reports that the lock stayed held past pendingSessionLockWait, so the
// kind could not be read. A caller must refuse for a retry, never forward. The
// live asks snapshot is not used here: it reads nothing while a turn holds the
// lock, which is exactly when a refusal is needed.
//
// A parked child question (answered without as.mu) is never ui, and it must not
// wait on a busy turn, so the parked registry is consulted first.
func (h *Handler) pendingAskIsUI(sessionID, requestID string) (isUI, busy bool) {
	if _, _, parked, stale := h.parkedQuestionFor(sessionID, requestID); parked != nil || stale {
		return false, false
	}
	as, _, locked := h.findPendingSession(sessionID, requestID, func(m agent.Message) bool {
		if m.Role != "tool" || !tool.UnansweredAsk(m.Content) {
			return false
		}
		ev, ok := parseAskEvent(requestID, m.Content)
		isUI = ok && isUIAskEvent(ev)
		return true
	})
	if as != nil {
		as.mu.Unlock()
	}
	return isUI, locked
}
