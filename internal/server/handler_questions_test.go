package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// questionFakeClientAsk: first call returns a `question` tool call, second
// returns a plain assistant message ending the loop. Drives a real agent Step
// so the question-tool sentinel, OnMessage emission and turn pause all run
// for real (unlike the static-transcript tests).
type questionFakeClientAsk struct{ calls int }

func (f *questionFakeClientAsk) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	f.calls++
	if f.calls == 1 {
		return &agent.Message{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "q-call-1", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "question", Arguments: `{"questions":[{"header":"Deploy target","question":"Where should I deploy?","options":[{"label":"Staging","description":"Push to staging"},{"label":"Production","description":"Push to production"}]}]}`}}}}, nil
	}
	return &agent.Message{Role: "assistant", Content: "thanks, deploying to staging"}, nil
}
func (f *questionFakeClientAsk) GetProvider() string { return "fake" }
func (f *questionFakeClientAsk) GetModel() string    { return "fake-model" }

// questionAskContent builds the tool-result content the `question` tool emits
// for one prompt, matching tool.QuestionTool.Execute.
func questionAskContent(t *testing.T, prompts ...tool.QuestionPrompt) string {
	t.Helper()
	data, err := json.Marshal(prompts)
	if err != nil {
		t.Fatalf("marshal prompts: %v", err)
	}
	return tool.SentinelQuestionPrompt + "\n" + string(data) + "\n\n" + tool.SentinelWaitingForUser
}

func sampleQuestion() tool.QuestionPrompt {
	return tool.QuestionPrompt{
		Header:   "Deploy target",
		Question: "Where should I deploy?",
		Options: []tool.QuestionOption{
			{Label: "Staging", Description: "Push to staging"},
			{Label: "Production", Description: "Push to production"},
		},
	}
}

// qdDrainHeadless empties the buffered headless subscription and groups frames
// by event name. broadcastEvent sends synchronously, so draining after the
// handler returns sees every frame the dismissal emitted.
func qdDrainHeadless(sub chan SSEEvent) map[string][]SSEEvent {
	got := map[string][]SSEEvent{}
	for {
		select {
		case ev := <-sub:
			got[ev.Event] = append(got[ev.Event], ev)
		default:
			return got
		}
	}
}

func eventNames(events map[string][]SSEEvent) []string {
	names := make([]string, 0, len(events))
	for name := range events {
		names = append(names, name)
	}
	return names
}

// qdHasDismissalSnapshot looks for the messages frame dismissQuestionsAt emits
// BEFORE the new user row is appended. Later turn snapshots include that row,
// so they cannot stand in for the frame that clears the dialog on screen.
func qdHasDismissalSnapshot(events map[string][]SSEEvent, wantRows int, wantIDs ...string) bool {
	for _, ev := range events["messages"] {
		msgs, ok := ev.Data.([]agent.Message)
		if !ok || len(msgs) != wantRows {
			continue
		}
		hasUserRow := false
		for _, m := range msgs {
			if m.Role == "user" && m.Content == "continue" {
				hasUserRow = true
			}
		}
		if hasUserRow {
			continue
		}
		matched := 0
		for _, m := range msgs {
			for _, id := range wantIDs {
				if m.ToolID == id && m.Content == tool.QuestionDismissedResult {
					matched++
				}
			}
		}
		if matched == len(wantIDs) {
			return true
		}
	}
	return false
}

func TestParseQuestionAsk(t *testing.T) {
	content := questionAskContent(t, sampleQuestion())
	prompts, ok := parseQuestionAsk(content)
	if !ok {
		t.Fatalf("parseQuestionAsk returned ok=false for a valid prompt")
	}
	if len(prompts) != 1 || prompts[0].Header != "Deploy target" || len(prompts[0].Options) != 2 {
		t.Fatalf("unexpected parse result: %+v", prompts)
	}

	if _, ok := parseQuestionAsk("just a normal tool result"); ok {
		t.Fatalf("parseQuestionAsk should reject non-question content")
	}
	if _, ok := parseQuestionAsk(tool.SentinelQuestionPrompt + "\nnot-json\n\n" + tool.SentinelWaitingForUser); ok {
		t.Fatalf("parseQuestionAsk should reject malformed JSON payload")
	}
}

func TestTailIsQuestionAsk(t *testing.T) {
	ask := agent.Message{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())}

	if !tailIsQuestionAsk([]agent.Message{{Role: "user", Content: "hi"}, ask}) {
		t.Fatalf("expected tail question ask to be detected")
	}
	// Resolved: a message follows the ask.
	if tailIsQuestionAsk([]agent.Message{ask, {Role: "assistant", Content: "done"}}) {
		t.Fatalf("resolved ask should not count as pending")
	}
	// A permission ask is not a question ask.
	perm := agent.Message{Role: "tool", Content: tool.SentinelPermissionAsk + `{"toolName":"bash"}`}
	if tailIsQuestionAsk([]agent.Message{perm}) {
		t.Fatalf("permission ask should not be a question ask")
	}
	if tailIsQuestionAsk(nil) {
		t.Fatalf("empty history should not be pending")
	}
}

func TestApplyQuestionAnswer(t *testing.T) {
	msgs := []agent.Message{
		{Role: "user", Content: "deploy"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
	}

	if applyQuestionAnswer(msgs, "wrong-id", `[]`) {
		t.Fatalf("mismatched request_id should not apply")
	}

	answer := `[{"question":"Where should I deploy?","answers":[{"label":"Staging"}]}]`
	if !applyQuestionAnswer(msgs, "call-1", answer) {
		t.Fatalf("expected answer to apply")
	}
	last := msgs[len(msgs)-1]
	if last.Content != answer {
		t.Fatalf("tool result not replaced in place: %q", last.Content)
	}
	if isQuestionAsk(last.Content) {
		t.Fatalf("replaced content should no longer be a pending ask")
	}
	// Second apply is a no-op: the ask is already resolved.
	if applyQuestionAnswer(msgs, "call-1", `[]`) {
		t.Fatalf("already-answered ask should not re-apply")
	}
}

func TestHandleAnswerQuestionValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"bad json", `{`, http.StatusBadRequest},
		{"missing request_id", `{"answers":[]}`, http.StatusBadRequest},
		{"missing answers", `{"request_id":"call-1"}`, http.StatusBadRequest},
		{"no pending question", `{"request_id":"call-1","answers":[]}`, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler()
			req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			h.HandleAnswerQuestion(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestHandleAnswerQuestionForwardsToBridgeWhenBridged(t *testing.T) {
	resolveCh := make(chan RCResolution, 1)
	h := NewHandler()
	h.rc = &RCBridge{SessionID: "tui-sess", ResolveCh: resolveCh}

	// Guard the no-broadcast invariant: in bridge mode the server must NOT
	// emit question_resolved on headlessSubs — the bridged web client listens
	// on the TUI's bridge channel, and the TUI broadcasts the dismissal itself
	// once it applies the answers.
	evCh := h.subscribeHeadless()
	defer h.unsubscribeHeadless(evCh)

	body := `{"request_id":"call-1","answers":[{"question":"q","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	select {
	case res := <-resolveCh:
		if res.RequestID != "call-1" || len(res.Answers) != 1 || len(res.Answers[0].Answers) != 1 || res.Answers[0].Answers[0].Label != "Staging" {
			t.Fatalf("unexpected resolution: %+v", res)
		}
	case <-time.After(time.Second):
		t.Fatalf("no resolution forwarded to the bridge")
	}
	select {
	case ev := <-evCh:
		if ev.Event == "question_resolved" {
			t.Fatalf("server must not broadcast question_resolved in bridge mode (got SessionID=%q)", ev.SessionID)
		}
	case <-time.After(100 * time.Millisecond):
		// Expected: no headless-channel event for the bridged resolution.
	}
}

// questionFakeClient is a minimal LLMClient that always returns a plain
// assistant message, ending the agent loop after the answer is injected.
type questionFakeClient struct{}

func (questionFakeClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	return &agent.Message{Role: "assistant", Content: "thanks, deploying to staging"}, nil
}
func (questionFakeClient) GetProvider() string { return "fake" }
func (questionFakeClient) GetModel() string    { return "fake-model" }

func TestHandleAnswerQuestionResolvesAndContinues(t *testing.T) {
	h := NewHandler()
	ag := agent.NewAgent(questionFakeClient{}, nil, nil, nil)
	as := &agentSession{
		agent: ag,
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir()) // keep test saves out of the real sessions dir

	// Subscribe to the mirror so we can assert the question_resolved frame fires.
	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)

	// The endpoint acknowledges the answer with 202 immediately; the
	// continuation runs in the background.
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	// The pending ask must have been replaced with the answer JSON (no sentinel).
	answered := as.messages[2]
	if isQuestionAsk(answered.Content) {
		t.Fatalf("question ask was not resolved: %q", answered.Content)
	}
	if !strings.Contains(answered.Content, `"label":"Staging"`) {
		t.Fatalf("answer JSON not injected: %q", answered.Content)
	}
	// The agent's follow-up assistant message must be appended.
	if last := as.messages[len(as.messages)-1]; last.Role != "assistant" || last.Content == "" {
		t.Fatalf("expected assistant continuation, got %+v", last)
	}

	// A question_resolved event should have been broadcast.
	sawResolved := false
	for drained := false; !drained; {
		select {
		case ev := <-sub:
			if ev.Event == "question_resolved" {
				sawResolved = true
			}
		default:
			drained = true
		}
	}
	if !sawResolved {
		t.Fatalf("expected a question_resolved mirror event")
	}
}

// blockingStepClient blocks every Chat call until release is closed, letting a
// test observe a continuation Step in flight (and the heartbeats it must
// publish) before it completes.
type blockingStepClient struct{ release chan struct{} }

func (c *blockingStepClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	<-c.release
	return &agent.Message{Role: "assistant", Content: "continued"}, nil
}
func (c *blockingStepClient) GetProvider() string { return "fake" }
func (c *blockingStepClient) GetModel() string    { return "fake-model" }

// waitForBusEvent drains sub until it sees event or the timeout elapses.
func waitForBusEvent(sub chan Envelope, event string, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		select {
		case env := <-sub:
			if env.Event == event {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// TestHandleAnswerQuestionReturns202BeforeContinuation is the regression guard
// for the ask-dialog submit hang: the answer endpoint used to run the whole
// continuation Step inline on the request goroutine, so the POST stayed open
// (and the browser's await + local echo + dialog dismissal never settled) for
// the entire model round. It must now acknowledge with 202 and return while
// the background continuation is still blocked in its Step.
func TestHandleAnswerQuestionReturns202BeforeContinuation(t *testing.T) {
	h := NewHandler()
	client := &blockingStepClient{release: make(chan struct{})}
	as := &agentSession{
		agent: agent.NewAgent(client, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.HandleAnswerQuestion(rec, req)
	}()

	// The continuation is blocked; the handler must still return promptly.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HandleAnswerQuestion blocked while the continuation Step was still running")
	}
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}
	// The continuation is genuinely still in flight (as.mu held by its goroutine).
	if as.mu.TryLock() {
		as.mu.Unlock()
		t.Fatal("continuation finished before the Step was released — test did not exercise the hang")
	}
	close(client.release)
	waitForAskContinuation(t, as)
}

// TestHandleResolvePermissionReturns202BeforeContinuation is the permission-side
// twin of TestHandleAnswerQuestionReturns202BeforeContinuation. The resolve
// endpoint runs the approved tool + continuation, both of which can be slow;
// the POST must acknowledge with 202 before either runs.
func TestHandleResolvePermissionReturns202BeforeContinuation(t *testing.T) {
	h := NewHandler()
	client := &blockingStepClient{release: make(chan struct{})}
	as := &agentSession{
		agent: agent.NewAgent(client, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "clean the build"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: permissionAskContent(t, samplePermissionRequest())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	body := `{"request_id":"call-1","approved":false}`
	req := httptest.NewRequest("POST", "/api/permissions/resolve", strings.NewReader(body))
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.HandleResolvePermission(rec, req)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HandleResolvePermission blocked while the continuation Step was still running")
	}
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}
	if as.mu.TryLock() {
		as.mu.Unlock()
		t.Fatal("continuation finished before the Step was released — test did not exercise the hang")
	}
	close(client.release)
	waitForAskContinuation(t, as)
}

// waitForAskContinuation blocks until the background continuation started by
// HandleAnswerQuestion / HandleResolvePermission has finished and released
// as.mu. The lock is held continuously from findPendingSession through the
// continuation, so a successful TryLock means the goroutine is done (or no
// continuation was ever dispatched). Fails the test on timeout.
func waitForAskContinuation(t *testing.T, as *agentSession) {
	t.Helper()
	// A liveness bound, not a performance one: the continuation's first Step
	// in a fresh process builds the prompt cold (context files, runtime
	// probes), which under -race took longer than the 3s this used to allow
	// about one run in five.
	const limit = 20 * time.Second
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if as.mu.TryLock() {
			as.mu.Unlock()
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("ask continuation did not finish within %s", limit)
}

// TestHandleAnswerQuestionContinuationEmitsHeartbeats is the regression guard
// for the false "stalled" project badge. The question-answer continuation holds
// turnActive=true while its Step runs, so it must publish turn_heartbeat for the
// client stall watchdog (which keeps a server-reported turn_active:true marked
// stopped until a real heartbeat clears it). Before the fix the continuation set
// turnActive without ever starting the heartbeat ticker.
func TestHandleAnswerQuestionContinuationEmitsHeartbeats(t *testing.T) {
	h := NewHandler()
	h.turnHeartbeatInterval = 5 * time.Millisecond
	client := &blockingStepClient{release: make(chan struct{})}
	as := &agentSession{
		agent: agent.NewAgent(client, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}

	if !waitForBusEvent(sub, "turn_heartbeat", 2*time.Second) {
		t.Fatal("question continuation published no turn_heartbeat while its Step was running")
	}
	close(client.release)
	waitForAskContinuation(t, as)
}

// TestHandleAnswerQuestionContinuationEmitsTurnStarted is the question-side twin
// of TestHandleResolvePermissionContinuationEmitsTurnStarted: the answer
// continuation runs a fresh Step but never announced the turn, so a client
// whose turnActive flag was cleared had no running indicator until the terminal
// frames landed. turn_started must precede Step, and turn_done must follow.
func TestHandleAnswerQuestionContinuationEmitsTurnStarted(t *testing.T) {
	h := NewHandler()
	client := &blockingStepClient{release: make(chan struct{})}
	as := &agentSession{
		agent: agent.NewAgent(client, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}

	if !waitForBusEvent(sub, "turn_started", 2*time.Second) {
		t.Fatal("question continuation published no turn_started while its Step was blocked")
	}
	close(client.release)
	if !waitForBusEvent(sub, "turn_done", 2*time.Second) {
		t.Fatal("question continuation published turn_started but no matching turn_done")
	}
	waitForAskContinuation(t, as)
}

// TestHandleAnswerQuestionForwardsMultipleSelection verifies the RC bridge keeps
// every selected answer for a multi-select question (it must not collapse to the
// first selection as the old code did).
func TestHandleAnswerQuestionForwardsMultipleSelection(t *testing.T) {
	resolveCh := make(chan RCResolution, 1)
	h := NewHandler()
	h.rc = &RCBridge{SessionID: "tui-sess", ResolveCh: resolveCh}

	body := `{"request_id":"call-1","answers":[{"question":"q","answers":[{"label":"A","text":"A"},{"label":"B","text":"B"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	select {
	case res := <-resolveCh:
		if len(res.Answers) != 1 || len(res.Answers[0].Answers) != 2 {
			t.Fatalf("multi-select collapsed: %+v", res)
		}
		if res.Answers[0].Answers[0].Label != "A" || res.Answers[0].Answers[1].Label != "B" {
			t.Fatalf("unexpected multi-select answers: %+v", res.Answers[0].Answers)
		}
	case <-time.After(time.Second):
		t.Fatalf("no resolution forwarded to the bridge")
	}
}

// TestQuestionEventEmittedOnRealTurn reproduces the live web question flow end to
// end: a real async agent turn (the path web/desktop uses) whose model returns a
// `question` tool call. The agent must execute the real QuestionTool, emit a
// `question` SSE frame on the unified bus carrying the tool-call id and the
// decoded prompts, and pause (the model's second call must NOT happen until an
// answer is submitted). This is the contract a connected browser relies on to
// render the question dialog.
func TestQuestionEventEmittedOnRealTurn(t *testing.T) {
	h := NewHandler()
	proj := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, proj)
	// Completed MCP cache so bootstrap does not stall.
	ready := make(chan struct{})
	close(ready)
	h.mcpCache = &mcpCache{ready: ready, tools: []tool.Tool{}, errs: nil}
	if h.cfg != nil {
		h.cfg.Model = "fake-model"
	}

	// Register the real question tool so the fake tool call actually executes.
	ag := agent.NewAgent(&questionFakeClientAsk{}, []tool.Tool{&tool.QuestionTool{}}, nil, nil)
	defer ag.Shutdown()
	as := &agentSession{agent: ag, model: "fake-model"}
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	// Subscribe to the unified bus BEFORE dispatching the turn so we are
	// guaranteed to see the question frame (a late subscriber can miss it).
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	turnDone := make(chan error, 1)
	go func() {
		_, err := h.runTurn(id, as, "where should I deploy?", turnOptions{})
		turnDone <- err
	}()

	// Wait for the question frame on the bus. The turn must pause on it, so the
	// second model call must not occur beforehand.
	deadline := time.After(10 * time.Second)
	var gotQuestion *Envelope
	secondCallSeen := false
	for gotQuestion == nil {
		select {
		case env := <-sub:
			if env.SessionID != id {
				continue
			}
			if env.Event == "question" {
				ev := env
				gotQuestion = &ev
			}
			if env.Event == "text" || env.Event == "turn_done" {
				secondCallSeen = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for question event on the bus")
		}
	}

	if secondCallSeen {
		t.Fatalf("turn continued past the question ask (model second call ran); the agent must pause")
	}

	data, ok := gotQuestion.Data.(QuestionEvent)
	if !ok {
		t.Fatalf("question frame payload was %T, want QuestionEvent", gotQuestion.Data)
	}
	if data.RequestID != "q-call-1" {
		t.Fatalf("question request_id = %q, want q-call-1 (the tool-call id)", data.RequestID)
	}
	if len(data.Questions) != 1 {
		t.Fatalf("question has %d prompts, want 1", len(data.Questions))
	}
	if data.Questions[0].Header != "Deploy target" || data.Questions[0].Question != "Where should I deploy?" {
		t.Fatalf("unexpected question prompt: %+v", data.Questions[0])
	}
	if len(data.Questions[0].Options) != 2 {
		t.Fatalf("question has %d options, want 2", len(data.Questions[0].Options))
	}

	as.mu.Lock()
	tail := as.messages[len(as.messages)-1]
	as.mu.Unlock()
	if !strings.HasPrefix(tail.Content, tool.SentinelQuestionPrompt) {
		t.Fatalf("transcript tail = %q, want question sentinel", tail.Content)
	}
	if tail.ToolID != "q-call-1" {
		t.Fatalf("question tool-call id = %q, want q-call-1", tail.ToolID)
	}

	select {
	case <-turnDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("runTurn did not return after the question pause")
	}
}

// gatedQuestionClient blocks the model round until release is closed, so a
// test can prove an SSE frame was broadcast BEFORE the continuation ran.
type gatedQuestionClient struct{ release <-chan struct{} }

func (c gatedQuestionClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	<-c.release
	return &agent.Message{Role: "assistant", Content: "thanks, deploying to staging"}, nil
}
func (gatedQuestionClient) GetProvider() string { return "fake" }
func (gatedQuestionClient) GetModel() string    { return "fake-model" }

// The question_resolved frame must be broadcast BEFORE the continuation round
// runs, so the web dialog dismisses the instant the answer is applied rather
// than lingering for the whole model round-trip. Mirrors the permission path
// (TestHandleResolvePermissionBroadcastsResolvedBeforeContinuation).
func TestHandleAnswerQuestionBroadcastsResolvedBeforeContinuation(t *testing.T) {
	h := NewHandler()
	release := make(chan struct{})
	ag := agent.NewAgent(gatedQuestionClient{release: release}, nil, nil, nil)
	as := &agentSession{
		agent: ag,
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir()) // keep test saves out of the real sessions dir

	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}

	// The model round is blocked; question_resolved must still arrive now.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-sub:
			if ev.Event == "question_resolved" {
				goto released
			}
		case <-deadline:
			t.Fatalf("question_resolved not broadcast before the continuation round")
		}
	}
released:
	close(release)
	waitForAskContinuation(t, as)
}

// Regression for ses_2026-09-10-153254-b55bec37: answering a question rewrote
// the sentinel row in memory only, so the continuation's saves conflicted
// with the stored sentinel and the disk transcript froze at the ask. Every
// disk-backed reload/reconcile then replayed the already-answered question
// and the continuation (including a second question) never surfaced.
func TestHandleAnswerQuestionPersistsContinuationToDisk(t *testing.T) {
	h := NewHandler()
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	ask := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
	}
	if err := session.SaveForDir(projectRoot, id, "", ask, nil); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	as := &agentSession{
		agent:    agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model:    "fake-model",
		messages: append([]agent.Message(nil), ask...),
	}
	h.agents[id] = as

	body := `{"request_id":"call-1","session_id":"` + id + `","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	loaded, err := session.LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Messages) != 4 {
		t.Fatalf("stored transcript has %d messages, want 4 (answer + continuation persisted): %v", len(loaded.Messages), messageContents(loaded.Messages))
	}
	if isQuestionAsk(loaded.Messages[2].Content) || !strings.Contains(loaded.Messages[2].Content, `"label":"Staging"`) {
		t.Fatalf("stored ask row not rewritten with the answer: %q", loaded.Messages[2].Content)
	}
	if got := loaded.Messages[3].Content; got != "thanks, deploying to staging" {
		t.Fatalf("continuation not persisted: %q", got)
	}
}

// ---------------------------------------------------------------------------
// HandleDismissQuestion (POST /api/questions/cancel): cancel a pending
// `question` prompt without answering it. Regression for "question ask on web
// cannot cancel" — the web dialog previously had no way out but answering.
// ---------------------------------------------------------------------------

func TestHandleDismissQuestionValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"bad json", `{`, http.StatusBadRequest},
		{"missing request_id", `{}`, http.StatusBadRequest},
		{"no pending question", `{"request_id":"call-1"}`, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler()
			req := httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			h.HandleDismissQuestion(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestHandleDismissQuestionForwardsToBridgeWhenBridged(t *testing.T) {
	resolveCh := make(chan RCResolution, 1)
	h := NewHandler()
	h.rc = &RCBridge{SessionID: "tui-sess", ResolveCh: resolveCh}

	// Same no-broadcast invariant as the answer path: in bridge mode the TUI
	// broadcasts question_resolved itself once it applies the dismissal.
	evCh := h.subscribeHeadless()
	defer h.unsubscribeHeadless(evCh)

	req := httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(`{"request_id":"call-1"}`))
	rec := httptest.NewRecorder()
	h.HandleDismissQuestion(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	select {
	case res := <-resolveCh:
		if res.RequestID != "call-1" || !res.Dismiss {
			t.Fatalf("expected a dismiss resolution for call-1, got %+v", res)
		}
	case <-time.After(time.Second):
		t.Fatalf("no dismissal forwarded to the bridge")
	}
	select {
	case ev := <-evCh:
		if ev.Event == "question_resolved" {
			t.Fatalf("server must not broadcast question_resolved in bridge mode (got SessionID=%q)", ev.SessionID)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

// dismissing the pending ask must clear the pending state, rewrite the sentinel
// in place, persist it, and NOT run a continuation Step.
func TestHandleDismissQuestionClearsPendingAndDoesNotStep(t *testing.T) {
	h := NewHandler()
	ag := agent.NewAgent(questionFakeClient{}, nil, nil, nil)
	as := &agentSession{
		agent: ag,
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	req := httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(`{"request_id":"call-1"}`))
	rec := httptest.NewRecorder()
	h.HandleDismissQuestion(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// The sentinel must be gone so no dialog reopens and tailIsQuestionAsk is
	// false (the session is no longer paused).
	if len(as.messages) != 3 {
		t.Fatalf("dismissal must not append messages, got %d: %v", len(as.messages), messageContents(as.messages))
	}
	if isQuestionAsk(as.messages[2].Content) {
		t.Fatalf("sentinel still pending after dismissal: %q", as.messages[2].Content)
	}
	if as.messages[2].Content != tool.QuestionDismissedResult {
		t.Fatalf("dismissal result not written in place: %q", as.messages[2].Content)
	}
	if tailIsQuestionAsk(as.messages) || tailIsPermissionAsk(as.messages) {
		t.Fatalf("session still reads as paused after dismissal")
	}
	// No continuation Step: the transcript has no new assistant message.
	for _, m := range as.messages {
		if m.Role == "assistant" && m.Content != "" {
			t.Fatalf("dismissal must not run a continuation Step, found assistant: %q", m.Content)
		}
	}

	sawResolved, sawMessages := false, false
	for drained := false; !drained; {
		select {
		case ev := <-sub:
			switch ev.Event {
			case "question_resolved":
				sawResolved = true
				if got := ev.Data.(map[string]string)["request_id"]; got != "call-1" {
					t.Fatalf("question_resolved request_id = %q, want call-1", got)
				}
			case "messages":
				sawMessages = true
			}
		default:
			drained = true
		}
	}
	if !sawResolved {
		t.Fatalf("expected a question_resolved mirror event")
	}
	if !sawMessages {
		t.Fatalf("expected a messages mirror event so the transcript drops the prompt")
	}
}

// The dismissal must be persisted so a reload/reconcile does not resurrect the
// dialog from the on-disk sentinel.
func TestHandleDismissQuestionPersistsToDisk(t *testing.T) {
	h := NewHandler()
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	ask := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
	}
	if err := session.SaveForDir(projectRoot, id, "", ask, nil); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	as := &agentSession{
		agent:    agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model:    "fake-model",
		messages: append([]agent.Message(nil), ask...),
	}
	h.agents[id] = as

	body := `{"request_id":"call-1","session_id":"` + id + `"}`
	req := httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleDismissQuestion(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	loaded, err := session.LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Messages) != 3 {
		t.Fatalf("stored transcript has %d messages, want 3: %v", len(loaded.Messages), messageContents(loaded.Messages))
	}
	if isQuestionAsk(loaded.Messages[2].Content) {
		t.Fatalf("stored row still holds the sentinel: %q", loaded.Messages[2].Content)
	}
	if loaded.Messages[2].Content != tool.QuestionDismissedResult {
		t.Fatalf("stored dismissal not persisted: %q", loaded.Messages[2].Content)
	}
}

// Dismissing twice is a conflict, not a silent success — the ask is gone.
func TestHandleDismissQuestionTwiceIsConflict(t *testing.T) {
	h := NewHandler()
	as := &agentSession{
		agent: agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	for i, want := range []int{http.StatusOK, http.StatusNotFound} {
		req := httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(`{"request_id":"call-1"}`))
		rec := httptest.NewRecorder()
		h.HandleDismissQuestion(rec, req)
		if rec.Code != want {
			t.Fatalf("call %d: status = %d, want %d (body=%s)", i+1, rec.Code, want, rec.Body.String())
		}
	}
}

// After a dismissal the session must be tailable again: a new user turn must
// not be refused (ErrPermissionPending) and the transcript the model sees must
// carry the dismissal result instead of the raw sentinel — otherwise the user
// is freed from the dialog but the session stays wedged.
func TestDismissQuestionAllowsNextTurnAndHidesSentinel(t *testing.T) {
	h := NewHandler()
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	ask := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
	}
	if err := session.SaveForDir(projectRoot, id, "", ask, nil); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	// The follow-up client returns plain text on every call, so the next turn
	// completes without raising another ask.
	as := &agentSession{
		agent:    agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model:    "fake-model",
		messages: append([]agent.Message(nil), ask...),
		// buildAgentSession always snapshots this; a bare literal leaves 0,
		// which reconcileProfileAgent reads as "credentials changed" and tries
		// to rebuild — impossible for a fake-model session. See newTestSession.
		credVersion: auth.CredentialVersion(),
	}
	h.agents[id] = as

	body := `{"request_id":"call-1","session_id":"` + id + `"}`
	rec := httptest.NewRecorder()
	h.HandleDismissQuestion(rec, httptest.NewRequest("POST", "/api/questions/cancel", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// A fresh user message must be accepted (no ErrPermissionPending).
	rec = httptest.NewRecorder()
	h.HandleSendMessage(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/messages",
		strings.NewReader(`{"content":"ok, forget it","async":false}`)), id)
	if rec.Code != http.StatusOK {
		t.Fatalf("follow-up send status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// The model must never be fed the raw sentinel: no persisted row still reads
	// as a pending question ask.
	loaded, err := session.LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for i, m := range loaded.Messages {
		if isQuestionAsk(m.Content) {
			t.Fatalf("row %d still a pending question ask: %q", i, m.Content)
		}
	}
	foundDismissal := false
	for _, m := range loaded.Messages {
		if m.Content == tool.QuestionDismissedResult {
			foundDismissal = true
		}
	}
	if !foundDismissal {
		t.Fatalf("dismissal result not present in persisted transcript: %v", messageContents(loaded.Messages))
	}
}

// A typed message while a question prompt is open dismisses that prompt before
// the user row is appended after it. Otherwise the sentinel is stranded as
// "unanswered" (the user row moves it off the tail) and a later answer hangs.
func TestSendMessageWhileQuestionPendingDismissesIt(t *testing.T) {
	h := NewHandler()
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	ask := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
	}
	if err := session.SaveForDir(projectRoot, id, "", ask, nil); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	as := &agentSession{
		agent:       agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model:       "fake-model",
		messages:    append([]agent.Message(nil), ask...),
		credVersion: auth.CredentialVersion(),
	}
	h.agents[id] = as

	// The browser settles a dismissed dialog from these frames, not from the
	// transcript poll: a resolved frame per ask plus a messages snapshot.
	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	rec := httptest.NewRecorder()
	h.HandleSendMessage(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/messages",
		strings.NewReader(`{"content":"continue","async":false}`)), id)
	if rec.Code != http.StatusOK {
		t.Fatalf("send status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	events := qdDrainHeadless(sub)
	resolved := events["question_resolved"]
	if len(resolved) != 1 {
		t.Fatalf("question_resolved frame count = %d, want 1 (events: %v)", len(resolved), eventNames(events))
	}
	data, ok := resolved[0].Data.(map[string]string)
	if !ok {
		t.Fatalf("question_resolved data type = %T, want map[string]string", resolved[0].Data)
	}
	if got := data["request_id"]; got != "call-1" {
		t.Fatalf("question_resolved request_id = %q, want call-1", got)
	}
	if !qdHasDismissalSnapshot(events, 3, "call-1") {
		t.Fatalf("no dismissal messages snapshot so the transcript drops the prompt (events: %v)", eventNames(events))
	}

	loaded, err := session.LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for i, m := range loaded.Messages {
		if isQuestionAsk(m.Content) {
			t.Fatalf("row %d still a pending question ask: %q", i, m.Content)
		}
	}
	askRow := -1
	for i, m := range loaded.Messages {
		if m.ToolID == "call-1" {
			askRow = i
			if m.Content != tool.QuestionDismissedResult {
				t.Fatalf("call-1 row content = %q, want dismissed result", m.Content)
			}
		}
	}
	if askRow < 0 {
		t.Fatalf("call-1 row missing from persisted transcript: %v", messageContents(loaded.Messages))
	}
	continueRow := -1
	for i, m := range loaded.Messages {
		if m.Role == "user" && m.Content == "continue" {
			continueRow = i
		}
	}
	if continueRow <= askRow {
		t.Fatalf("user row \"continue\" (index %d) not after call-1 row (index %d): %v",
			continueRow, askRow, messageContents(loaded.Messages))
	}

	as.mu.Lock()
	msgs := append([]agent.Message(nil), as.messages...)
	as.mu.Unlock()
	if tailIsQuestionAsk(msgs) {
		t.Fatalf("in-memory tail still reads as a question ask: %v", messageContents(msgs))
	}
	if len(msgs) < 3 {
		t.Fatalf("in-memory transcript too short: %v", messageContents(msgs))
	}
	if msgs[2].Content != tool.QuestionDismissedResult {
		t.Fatalf("in-memory index 2 = %q, want dismissed result", msgs[2].Content)
	}

	// The superseded ask is cleanly stale: answering it must be refused, not hang.
	answerBody := `{"request_id":"call-1","session_id":"` + id + `","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	rec = httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, httptest.NewRequest("POST", "/api/questions", strings.NewReader(answerBody)))
	if rec.Code == http.StatusOK {
		t.Fatalf("answer for superseded ask status = 200, want non-200 (body=%s)", rec.Body.String())
	}
}

// A single tool round can pause on more than one question (parallel dispatch).
// A typed message must rewrite EVERY ask in the trailing tool run and emit one
// resolved frame per request id, or a browser showing two dialogs settles only
// one and the stranded sentinel reopens on reload.
func TestSendMessageWhileTwoQuestionsPendingDismissesBoth(t *testing.T) {
	h := NewHandler()
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	ask := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}, {ID: "call-2"}}},
		{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		{Role: "tool", ToolID: "call-2", Content: questionAskContent(t, sampleQuestion())},
	}
	if err := session.SaveForDir(projectRoot, id, "", ask, nil); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	as := &agentSession{
		agent:       agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model:       "fake-model",
		messages:    append([]agent.Message(nil), ask...),
		credVersion: auth.CredentialVersion(),
	}
	h.agents[id] = as

	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	rec := httptest.NewRecorder()
	h.HandleSendMessage(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/messages",
		strings.NewReader(`{"content":"continue","async":false}`)), id)
	if rec.Code != http.StatusOK {
		t.Fatalf("send status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	as.mu.Lock()
	msgs := append([]agent.Message(nil), as.messages...)
	as.mu.Unlock()
	if len(msgs) < 4 {
		t.Fatalf("in-memory transcript too short: %v", messageContents(msgs))
	}
	for _, idx := range []int{2, 3} {
		if msgs[idx].Content != tool.QuestionDismissedResult {
			t.Fatalf("in-memory row %d content = %q, want dismissed result", idx, msgs[idx].Content)
		}
	}
	if tailIsQuestionAsk(msgs) {
		t.Fatalf("trailing tool round still has an unresolved ask: %v", messageContents(msgs))
	}

	loaded, err := session.LoadForDir(projectRoot, id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for i, m := range loaded.Messages {
		if isQuestionAsk(m.Content) {
			t.Fatalf("persisted row %d still a pending question ask: %q", i, m.Content)
		}
	}
	for _, wantID := range []string{"call-1", "call-2"} {
		found := false
		for _, m := range loaded.Messages {
			if m.ToolID == wantID {
				found = true
				if m.Content != tool.QuestionDismissedResult {
					t.Fatalf("persisted %s row content = %q, want dismissed result", wantID, m.Content)
				}
			}
		}
		if !found {
			t.Fatalf("persisted %s row missing: %v", wantID, messageContents(loaded.Messages))
		}
	}

	events := qdDrainHeadless(sub)
	resolved := events["question_resolved"]
	if len(resolved) != 2 {
		t.Fatalf("question_resolved frame count = %d, want 2 (events: %v)", len(resolved), eventNames(events))
	}
	ids := map[string]int{}
	for _, ev := range resolved {
		data, ok := ev.Data.(map[string]string)
		if !ok {
			t.Fatalf("question_resolved data type = %T, want map[string]string", ev.Data)
		}
		ids[data["request_id"]]++
	}
	if ids["call-1"] != 1 || ids["call-2"] != 1 {
		t.Fatalf("question_resolved request ids = %v, want one each for call-1 and call-2", ids)
	}
	if !qdHasDismissalSnapshot(events, 4, "call-1", "call-2") {
		t.Fatalf("no dismissal messages snapshot so the transcript drops both prompts (events: %v)", eventNames(events))
	}
}

// ---------------------------------------------------------------------------
// Answering a dismissed question: the dismissal result is answerable from the
// transcript card while it is still the trailing tool round.
// ---------------------------------------------------------------------------

func TestApplyQuestionAnswerAcceptsDismissedPrompt(t *testing.T) {
	msgs := []agent.Message{
		{Role: "user", Content: "deploy"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: tool.QuestionDismissedResult},
	}
	answer := `[{"question":"Where should I deploy?","answers":[{"label":"Staging"}]}]`
	if !applyQuestionAnswer(msgs, "call-1", answer) {
		t.Fatalf("dismissed prompt at the tail should accept an answer")
	}
	if last := msgs[len(msgs)-1]; last.Content != answer {
		t.Fatalf("dismissal not replaced in place: %q", last.Content)
	}

	plain := []agent.Message{
		{Role: "user", Content: "deploy"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: "some other tool output"},
	}
	if applyQuestionAnswer(plain, "call-1", answer) {
		t.Fatalf("plain tool output must not accept an answer")
	}
}

func TestHandleAnswerQuestionAfterDismissResolvesAndContinues(t *testing.T) {
	h := NewHandler()
	ag := agent.NewAgent(questionFakeClient{}, nil, nil, nil)
	as := &agentSession{
		agent: ag,
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: tool.QuestionDismissedResult},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	answered := as.messages[2]
	if tool.QuestionDismissed(answered.Content) {
		t.Fatalf("dismissal was not replaced by the answer: %q", answered.Content)
	}
	if !strings.Contains(answered.Content, `"label":"Staging"`) {
		t.Fatalf("answer JSON not injected: %q", answered.Content)
	}
	if last := as.messages[len(as.messages)-1]; last.Role != "assistant" || last.Content == "" {
		t.Fatalf("expected assistant continuation, got %+v", last)
	}

	sawResolved := false
	for drained := false; !drained; {
		select {
		case ev := <-sub:
			if ev.Event == "question_resolved" {
				sawResolved = true
			}
		default:
			drained = true
		}
	}
	if !sawResolved {
		t.Fatalf("expected a question_resolved mirror event")
	}
}

// A message after the dismissed round means the question is superseded: it is
// no longer the trailing round, so the answer is refused as not found.
func TestHandleAnswerQuestionAfterDismissSupersededIs404(t *testing.T) {
	h := NewHandler()
	as := &agentSession{
		agent: agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: tool.QuestionDismissedResult},
			{Role: "user", Content: "something else"},
		},
	}
	h.agents[testSessionID(t)] = as
	h.sessions.Register(testSessionID(t), t.TempDir())

	body := `{"request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
	if as.messages[2].Content != tool.QuestionDismissedResult {
		t.Fatalf("superseded dismissal was rewritten: %q", as.messages[2].Content)
	}
}

// After a restart the session is only on disk. The answer path must load it
// before looking for the question. The request_id is deliberately wrong so no
// continuation Step runs (a real one would call the configured provider). The
// 404 is expected; the assertion is that the persisted session is now live.
func TestHandleAnswerQuestionAfterDismissLoadsSessionFromDisk(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	h := newPulseAssistantHandler(t, home)
	projectRoot := t.TempDir()
	id := session.NewSessionID()
	h.sessions.Register(id, projectRoot)

	dismissed := []agent.Message{
		{Role: "user", Content: "deploy", UserSeq: 1},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
		{Role: "tool", ToolID: "call-1", Content: tool.QuestionDismissedResult},
	}
	if err := session.SaveForDir(projectRoot, id, "", dismissed, map[string]any{"model": pulseTestModel}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if h.lookupAgentSession(id) != nil {
		t.Fatal("precondition: persisted session must not be live")
	}

	body := `{"request_id":"no-such-call","session_id":"` + id + `","answers":[]}`
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for the wrong request_id (body=%s)", rec.Code, rec.Body.String())
	}
	if h.lookupAgentSession(id) == nil {
		t.Fatal("answer path did not load the persisted session into h.agents")
	}
}

// newBusyQuestionSession registers one session whose tail is an open question
// ask, the shape a dialog answer or dismiss looks up.
func newBusyQuestionSession(t *testing.T, h *Handler) *agentSession {
	t.Helper()
	as := &agentSession{
		agent: agent.NewAgent(gatedQuestionClient{release: make(chan struct{})}, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "deploy"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "call-1"}}},
			{Role: "tool", ToolID: "call-1", Content: questionAskContent(t, sampleQuestion())},
		},
	}
	h.agents["sess-busy"] = as
	return as
}

// A session whose as.mu stays held (runTurn holds it across the question
// judge) must report busy, not not-found: the question may still be pending.
// The wait is bounded by pendingSessionLockWait.
func TestFindPendingSessionReportsBusyWithinBound(t *testing.T) {
	h := NewHandler()
	as := newBusyQuestionSession(t, h)
	isAsk := func(m agent.Message) bool { return m.Role == "tool" && isQuestionAsk(m.Content) }

	as.mu.Lock()
	start := time.Now()
	got, _, busy := h.findPendingSession("sess-busy", "call-1", isAsk)
	elapsed := time.Since(start)
	as.mu.Unlock()

	if got != nil || !busy {
		t.Fatalf("held lock: session found=%v busy=%v, want busy and no session", got != nil, busy)
	}
	if elapsed < pendingSessionLockWait || elapsed > pendingSessionLockWait+2*time.Second {
		t.Fatalf("lookup took %s with the lock held, want about %s", elapsed, pendingSessionLockWait)
	}

	// Once the lock is free the ask is found, and the lock comes back held.
	got, _, busy = h.findPendingSession("sess-busy", "call-1", isAsk)
	if got == nil || busy {
		t.Fatalf("free lock: session found=%v busy=%v, want the session", got != nil, busy)
	}
	got.mu.Unlock()

	// An id that is not pending on a free session is a real not-found.
	got, _, busy = h.findPendingSession("sess-busy", "call-x", isAsk)
	if got != nil || busy {
		t.Fatalf("unknown request id: session found=%v busy=%v, want neither", got != nil, busy)
	}
}

// HandleAnswerQuestion must answer 503 with Retry-After while the session is
// busy. A 404 or 409 would make the web dialog dismiss a question that is
// still pending.
func TestHandleAnswerQuestionBusySessionIs503(t *testing.T) {
	h := NewHandler()
	as := newBusyQuestionSession(t, h)

	body := `{"session_id":"sess-busy","request_id":"call-1","answers":[{"header":"Deploy target","question":"Where should I deploy?","answers":[{"label":"Staging"}]}]}`
	as.mu.Lock()
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	as.mu.Unlock()

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
	if !strings.Contains(rec.Body.String(), "session is busy; retry") {
		t.Fatalf("body = %s, want the busy error", rec.Body.String())
	}
}
