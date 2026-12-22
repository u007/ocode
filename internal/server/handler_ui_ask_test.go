package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// uiTestSpec binds one text field to /form/name, with an initial string value.
const uiTestSpec = `{"root":"form","elements":{"form":{"type":"Stack","children":["name"]},"name":{"type":"TextField","props":{"label":"Name","value":{"$bindState":"/form/name"}}}},"state":{"form":{"name":""}}}`

// uiAskContent is the ui_ask tool result, built by the real tool.
func uiAskContent(t *testing.T, spec, hook string) string {
	t.Helper()
	args := fmt.Sprintf(`{"spec":%s,"title":"Deploy form","hook":%q,"submit_label":"Send"}`, spec, hook)
	out, err := tool.UIAskTool{}.Execute(json.RawMessage(args))
	if err != nil {
		t.Fatalf("ui_ask Execute: %v", err)
	}
	return out
}

// stubUIHooks replaces the user's ui.hooks for one test and counts the loads.
func stubUIHooks(t *testing.T, hooks map[string]config.UIHookConfig) *int {
	t.Helper()
	loads := 0
	prev := loadUIHookConfig
	loadUIHookConfig = func() (map[string]config.UIHookConfig, error) {
		loads++
		return hooks, nil
	}
	t.Cleanup(func() { loadUIHookConfig = prev })
	return &loads
}

// uiSession registers a live session whose transcript pauses on one ui ask.
func uiSession(t *testing.T, h *Handler, sid, content string) *agentSession {
	t.Helper()
	as := &agentSession{
		agent: agent.NewAgent(questionFakeClient{}, nil, nil, nil),
		model: "fake-model",
		messages: []agent.Message{
			{Role: "user", Content: "fill the form"},
			{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "ui-1"}}},
			{Role: "tool", ToolID: "ui-1", Content: content},
		},
		childQuestions: newChildQuestionAsks(),
	}
	h.agents[sid] = as
	h.sessions.Register(sid, t.TempDir())
	return as
}

// waitForUIHookSettled waits until no turn job for sid is in flight: the hook
// stage and the continuation it hands off have both finished. It then waits for
// the session lock, which the continuation releases.
func waitForUIHookSettled(t *testing.T, h *Handler, as *agentSession, sid string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		h.cancelMu.Lock()
		n := h.turnInFlight[sid]
		h.cancelMu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitForAskContinuation(t, as)
}

func postAnswer(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/questions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleAnswerQuestion(rec, req)
	return rec
}

func TestUIAskSentinelCarriesSpecHookAndKind(t *testing.T) {
	content := uiAskContent(t, uiTestSpec, "slow")

	ev, ok := parseAskEvent("ui-1", content)
	if !ok || !isUIAskEvent(ev) {
		t.Fatalf("parseAskEvent: ok=%v ui=%v; want a ui ask", ok, isUIAskEvent(ev))
	}
	el := ev.Questions[0]
	if el.Kind != tool.AskKindUI || el.Hook != "slow" || el.Header != "Deploy form" || el.SubmitLabel != "Send" {
		t.Fatalf("ui element = %+v", el)
	}
	if !strings.Contains(string(el.Spec), `"$bindState":"/form/name"`) {
		t.Fatalf("spec not copied into the sentinel: %s", el.Spec)
	}
	if _, isQuestion := parseQuestionAsk(content); isQuestion {
		t.Fatal("parseQuestionAsk must refuse a ui element; a question-only consumer would open an empty dialog")
	}
	if !tool.UnansweredAsk(content) {
		t.Fatal("a ui ask must count as pending (advisor and goal gates key on UnansweredAsk)")
	}
	pending := pendingAsksFromMessages([]agent.Message{{Role: "tool", ToolID: "ui-1", Content: content}}, nil)
	if pending == nil || len(pending.Questions) != 1 || !isUIAskEvent(pending.Questions[0]) {
		t.Fatalf("pending asks = %+v; want one ui ask", pending)
	}
}

func TestQuestionAskPayloadIsByteUnchanged(t *testing.T) {
	// The question path must emit the same bytes it always has: a bare array with
	// no kind, spec or hook keys.
	out, err := tool.QuestionTool{}.Execute(json.RawMessage(`{"questions":[{"header":"Deploy target","question":"Where?","options":[{"label":"Staging","description":"s"}],"multiple":false}]}`))
	if err != nil {
		t.Fatalf("question Execute: %v", err)
	}
	if strings.Contains(out, `"kind"`) || strings.Contains(out, `"spec"`) || strings.Contains(out, `"hook"`) {
		t.Fatalf("question payload gained ui keys: %s", out)
	}
	ev, ok := parseAskEvent("call-1", out)
	if !ok || isUIAskEvent(ev) || len(ev.Questions) != 1 {
		t.Fatalf("parseAskEvent(question) = %+v, %v", ev, ok)
	}
}

func TestValidateUIAnswers(t *testing.T) {
	const spec = `{"root":"r","elements":{"r":{"type":"Stack","children":["a"]},"a":{"type":"Text","props":{"fields":[{"name":{"$bindState":"/form/name"}},{"age":{"$bindState":"/form/age"}},{"ok":{"$bindState":"/form/ok"}},{"note":{"$bindState":"/form/note"}},{"item":{"$bindState":"/list/0/x"}}],"top":{"$bindState":"/top"}}}},"state":{"form":{"name":"","age":0,"ok":false,"note":null},"top":"t","list":[{"x":""}]}}`
	cases := []struct {
		name    string
		answers string
		wantErr string
	}{
		{"nested pointer string", `{"/form/name":"Ann"}`, ""},
		{"top-level state key", `{"/top":"u"}`, ""},
		{"nested in a list binding", `{"/list/0/x":"v"}`, ""},
		{"null clears", `{"/form/name":null}`, ""},
		{"number into number", `{"/form/age":30}`, ""},
		{"bool into bool", `{"/form/ok":true}`, ""},
		{"null initial takes a scalar", `{"/form/note":"hi"}`, ""},
		{"unbound pointer refused", `{"/form/secret":"x"}`, "not bound"},
		{"whole object key takes a scalar", `{"/form":"x"}`, "must be a JSON object"},
		{"type mismatch", `{"/form/age":"thirty"}`, "must be a JSON number"},
		{"string into bool", `{"/form/ok":"yes"}`, "must be a JSON bool"},
		{"object into string", `{"/form/name":{"a":1}}`, "must be a JSON string"},
		{"array element path", `{"/list/0/x":7}`, "must be a JSON string"},
		{"not an object", `["/form/name"]`, "must be an object"},
		{"oversize", `{"/form/name":"` + strings.Repeat("a", uiAnswerMaxBytes) + `"}`, "limit is"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateUIAnswers(json.RawMessage(spec), json.RawMessage(tc.answers))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v; want one containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestUIAnswerShapeMustMatchKind(t *testing.T) {
	h := NewHandler()
	uiSession(t, h, testSessionID(t), uiAskContent(t, uiTestSpec, ""))
	// An array body for a ui ask is refused: the form answers with an object.
	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("array answer for ui ask: status %d, want 400 (%s)", rec.Code, rec.Body.String())
	}

	h2 := NewHandler()
	uiSession(t, h2, testSessionID(t), questionAskContent(t, sampleQuestion())) // tail row id is ui-1
	// An object body for a question is refused: the question answers with a list.
	if rec := postAnswer(t, h2, `{"request_id":"ui-1","answers":{"/form/name":"x"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("object answer for question: status %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestUIAnswerWithoutHookResumesWithAnswers(t *testing.T) {
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, ""))
	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	answered := as.messages[2].Content
	if isQuestionAsk(answered) || !strings.Contains(answered, `"/form/name":"Ann"`) {
		t.Fatalf("answer not recorded: %q", answered)
	}
	if strings.Contains(answered, `"hook"`) {
		t.Fatalf("no hook was named, but the result carries one: %q", answered)
	}
	if last := as.messages[len(as.messages)-1]; last.Role != "assistant" {
		t.Fatalf("expected the continuation's assistant turn, got %+v", last)
	}
}

func TestUIAnswerHookRunsOffLockAndHidesPendingAsk(t *testing.T) {
	stubUIHooks(t, map[string]config.UIHookConfig{
		"slow": {Command: `sleep 1; echo '{"output":"saved"}'`, TimeoutSeconds: 10},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "slow"))

	rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}

	// Mid-hook: the session lock is free (the hook holds no lock), the hook is
	// registered, and the ask is no longer pending, so GET /state shows no dialog.
	h.cancelMu.Lock()
	running := h.askHooks[sid] != nil
	h.cancelMu.Unlock()
	if !running {
		t.Fatal("hook not registered while it runs")
	}
	if !as.mu.TryLock() {
		t.Fatal("session lock held while the hook runs; the hook must run off-lock")
	}
	as.mu.Unlock()
	if asks, _ := h.pendingAsksSnapshot(sid); asks != nil && len(asks.Questions) > 0 {
		t.Fatalf("pending asks mid-hook = %+v; a stale dialog would reopen", asks)
	}
	if got := as.messages[2].Content; got != tool.UIAnswerHookRunningResult {
		t.Fatalf("interim row = %q, want the hook-running result", got)
	}

	waitForUIHookSettled(t, h, as, sid)
	final := as.messages[2].Content
	for _, want := range []string{`"/form/name":"Ann"`, `"output":"saved"`, `"ok":true`} {
		if !strings.Contains(final, want) {
			t.Fatalf("final result missing %s: %q", want, final)
		}
	}
	if last := as.messages[len(as.messages)-1]; last.Role != "assistant" {
		t.Fatalf("expected the continuation after the hook, got %+v", last)
	}
}

func TestUIHookStopKillsChildAndDoesNotResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-group kill is unix-only")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "hook.pid")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"hang": {Command: fmt.Sprintf(`echo $$ > %q; sleep 30`, pidFile), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "hang"))

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	var pid int
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && pid == 0 {
		if data, err := os.ReadFile(pidFile); err == nil {
			_, _ = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("hook never started")
	}

	h.interruptSessionWork(sid)
	waitForUIHookSettled(t, h, as, sid)

	if got := as.messages[2].Content; got != tool.ToolCancelledResult {
		t.Fatalf("row after Stop = %q, want ToolCancelledResult", got)
	}
	if len(as.messages) != 3 {
		t.Fatalf("Stop resumed the model: %d messages, want 3", len(as.messages))
	}
	// The hook's shell was the group leader; the cancel signalled the group.
	gone := false
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !processAlive(pid) {
			gone = true
			break
		}
	}
	if !gone {
		t.Fatalf("hook process %d still alive after Stop", pid)
	}
}

// processAlive reports whether pid still names a live process. Signal 0 only
// probes. os.Process keeps this compiling on Windows, where syscall.Kill does
// not exist; the callers skip on Windows.
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func TestUIHookRunnerOutcomes(t *testing.T) {
	cases := []struct {
		name    string
		hook    config.UIHookConfig
		wantOK  bool
		wantErr string
		wantOut string
		wantSpc bool
	}{
		{name: "json output", hook: config.UIHookConfig{Command: `echo '{"output":"done"}'`}, wantOK: true, wantOut: "done"},
		{name: "plain text output", hook: config.UIHookConfig{Command: `echo hello`}, wantOK: true, wantOut: "hello"},
		{name: "non-zero exit", hook: config.UIHookConfig{Command: `exit 3`}, wantErr: "exited with code 3"},
		{name: "timeout", hook: config.UIHookConfig{Command: `sleep 5`, TimeoutSeconds: 1}, wantErr: "did not complete"},
		{name: "valid result_spec", hook: config.UIHookConfig{Command: `echo '{"result_spec":{"root":"a","elements":{"a":{"type":"Text"}}}}'`}, wantOK: true, wantSpc: true},
		{name: "invalid result_spec", hook: config.UIHookConfig{Command: `echo '{"result_spec":{"root":"x","elements":{}}}'`}, wantErr: "result_spec rejected"},
		{name: "oversize output", hook: config.UIHookConfig{Command: `yes a | head -c 70000`}, wantErr: "wrote more than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("shell hooks are exercised on unix")
			}
			stubUIHooks(t, map[string]config.UIHookConfig{"h": tc.hook})
			h := NewHandler()
			res := h.runUIAskHook(context.Background(), "h", uiHookStdin{Hook: "h", Answers: map[string]json.RawMessage{}})
			if res.OK != tc.wantOK {
				t.Fatalf("OK = %v, want %v (%+v)", res.OK, tc.wantOK, res)
			}
			if tc.wantErr != "" && !strings.Contains(res.Error, tc.wantErr) {
				t.Fatalf("Error = %q, want it to contain %q", res.Error, tc.wantErr)
			}
			if tc.wantOut != "" && res.Output != tc.wantOut {
				t.Fatalf("Output = %q, want %q", res.Output, tc.wantOut)
			}
			if (len(res.ResultSpec) > 0) != tc.wantSpc {
				t.Fatalf("ResultSpec present = %v, want %v", len(res.ResultSpec) > 0, tc.wantSpc)
			}
		})
	}
}

func TestUIHookUnknownNameIsAHookError(t *testing.T) {
	stubUIHooks(t, map[string]config.UIHookConfig{})
	h := NewHandler()
	res := h.runUIAskHook(context.Background(), "missing", uiHookStdin{})
	if res.OK || !strings.Contains(res.Error, `no hook named "missing"`) {
		t.Fatalf("result = %+v; want a recorded hook error", res)
	}
}

func TestBadUIAnswerNeverReachesTheHook(t *testing.T) {
	loads := stubUIHooks(t, map[string]config.UIHookConfig{"slow": {Command: "echo ok"}})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "slow"))

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":7}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if *loads != 0 {
		t.Fatalf("hook config loaded %d times for a rejected answer; validation must come first", *loads)
	}
	if !isQuestionAsk(as.messages[2].Content) {
		t.Fatalf("rejected answer changed the row: %q", as.messages[2].Content)
	}
}

func TestParkedQuestionRefusesUIAsk(t *testing.T) {
	h := NewHandler()
	sid := testSessionID(t)
	as := &agentSession{childQuestions: newChildQuestionAsks()}
	ev, ok := parseAskEvent("ui-1", uiAskContent(t, uiTestSpec, ""))
	if !ok {
		t.Fatal("ui ask did not parse")
	}
	as.childQuestions.add("ui-1", &childQuestionAsk{event: ev})
	h.agents[sid] = as

	if _, _, parked, _ := h.parkedQuestionFor(sid, "ui-1"); parked != nil {
		t.Fatal("the parked-question bridge resolved a ui ask; it must refuse one")
	}
}

// TestPendingAskIsUIReportsKind is the unit test for the kind check the
// question-only answer paths use. The question row carries the same request id
// as the ui row, so the negative case is a real kind comparison and not a miss
// on the id.
func TestPendingAskIsUIReportsKind(t *testing.T) {
	h := NewHandler()
	sid := testSessionID(t)
	uiSession(t, h, sid, uiAskContent(t, uiTestSpec, ""))
	if isUI, busy := h.pendingAskIsUI(sid, "ui-1"); !isUI || busy {
		t.Fatalf("pendingAskIsUI(ui ask) = isUI %v busy %v; want isUI true, busy false", isUI, busy)
	}
	h2 := NewHandler()
	sid2 := testSessionID(t)
	uiSession(t, h2, sid2, questionAskContent(t, sampleQuestion()))
	if isUI, busy := h2.pendingAskIsUI(sid2, "ui-1"); isUI || busy {
		t.Fatalf("pendingAskIsUI(question) = isUI %v busy %v; want both false", isUI, busy)
	}
	// A held lock hides the transcript, so the kind is unknown: busy, not a pass.
	as := h.lookupAgentSession(sid)
	as.mu.Lock()
	isUI, busy := h.pendingAskIsUI(sid, "ui-1")
	as.mu.Unlock()
	if isUI || !busy {
		t.Fatalf("pendingAskIsUI with the lock held = isUI %v busy %v; want busy", isUI, busy)
	}
}

// TestUIAskRecordIsBounded: a lock that never frees makes claimUIAskTail give
// up busy, with no session returned, within its wait plus one findPendingSession
// window. The bound is what keeps a wedged session from holding the hook stage
// (and turnActive) forever.
func TestUIAskRecordIsBounded(t *testing.T) {
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "slow"))
	as.mu.Lock()
	defer as.mu.Unlock()
	const wait = 300 * time.Millisecond
	start := time.Now()
	got, busy := h.claimUIAskTail(sid, "ui-1", wait)
	elapsed := time.Since(start)
	if !busy || got != nil {
		t.Fatalf("claimUIAskTail on a held lock = (%v, busy %v); want (nil, busy)", got != nil, busy)
	}
	if limit := wait + pendingSessionLockWait + time.Second; elapsed > limit {
		t.Fatalf("claimUIAskTail took %s; the bound is %s", elapsed, limit)
	}
}

func TestAutoContinueJudgeNeverAnswersUIForm(t *testing.T) {
	ag := agent.NewAgent(questionFakeClient{}, nil, nil, nil)
	ev, ok := parseAskEvent("ui-1", uiAskContent(t, uiTestSpec, ""))
	if !ok {
		t.Fatal("ui ask did not parse")
	}
	dec, err := ag.AutoContinueQuestionJudgeSync(nil, ev.Questions, nil)
	if err != nil {
		t.Fatalf("judge returned an error: %v", err)
	}
	if !strings.Contains(dec.Detail, "ui forms") {
		t.Fatalf("judge did not refuse the ui form: %+v", dec)
	}
}

// waitForFile polls until path exists, bounded.
func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", path)
}

// drainErrorEvents reports whether any headless "error" frame is buffered on sub.
func drainErrorEvents(sub chan SSEEvent) bool {
	for {
		select {
		case ev := <-sub:
			if ev.Event == "error" {
				return true
			}
		default:
			return false
		}
	}
}

// TestUIHookResultSurvivesLongSessionLock holds the session lock past
// pendingSessionLockWait across the hook's finish. The result must still be
// recorded and the turn resumed, and the turn must stay active while it waits.
func TestUIHookResultSurvivesLongSessionLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hooks are exercised on unix")
	}
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	release := filepath.Join(dir, "release")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"gate": {Command: fmt.Sprintf(`touch %q; while [ ! -f %q ]; do sleep 0.02; done; echo '{"output":"saved"}'`, started, release), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "gate"))
	sub := h.subscribeHeadless()
	defer h.unsubscribeHeadless(sub)

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForFile(t, started)

	// The lock is taken before the hook is released, so the hook's finish lands
	// inside the lock hold and the first findPendingSession window closes busy.
	as.mu.Lock()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		as.mu.Unlock()
		t.Fatalf("release hook: %v", err)
	}
	time.Sleep(pendingSessionLockWait + time.Second)
	active := h.sessions.IsTurnActive(sid)
	as.mu.Unlock()
	if !active {
		t.Fatal("turn not active while the hook result waits for the session lock; a send could race the resume")
	}

	waitForUIHookSettled(t, h, as, sid)
	final := as.messages[2].Content
	for _, want := range []string{`"/form/name":"Ann"`, `"output":"saved"`, `"ok":true`} {
		if !strings.Contains(final, want) {
			t.Fatalf("final result missing %s (the result was dropped): %q", want, final)
		}
	}
	if last := as.messages[len(as.messages)-1]; last.Role != "assistant" {
		t.Fatalf("expected the continuation after the hook, got %+v", last)
	}
	if drainErrorEvents(sub) {
		t.Fatal("an error frame was broadcast although the result was recorded")
	}
}

// TestUIHookStopClearsPendingCancel guards an invariant, not a fix. A Stop during
// the hook sets pendingCancel, and no executeTurnJob runs to consume it. It is
// cleared by releaseTurnInFlight when the stage's in-flight unit ends. A flag
// that survived would make the next user turn publish a cancelled turn_error
// without running it.
func TestUIHookStopClearsPendingCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hooks are exercised on unix")
	}
	stubUIHooks(t, map[string]config.UIHookConfig{
		"hang": {Command: "sleep 30", TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "hang"))
	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	h.interruptSessionWork(sid)
	waitForUIHookSettled(t, h, as, sid)
	if h.isPendingCancel(sid) {
		t.Fatal("Stop during the hook left pendingCancel set; the next user turn would be cancelled before it runs")
	}
}

// appendUIAskRow puts a pending ui ask (assistant tool call plus its sentinel
// row) at the tail of a live session, the way a paused turn leaves it.
func appendUIAskRow(t *testing.T, as *agentSession, requestID string) {
	t.Helper()
	as.mu.Lock()
	defer as.mu.Unlock()
	as.messages = append(as.messages,
		agent.Message{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: requestID}}},
		agent.Message{Role: "tool", ToolID: requestID, Content: uiAskContent(t, uiTestSpec, "")},
	)
}

// TestPulseAndPeerQuestionAnswerRefuseUIAskByKind drives the real Pulse tool and
// the real peer socket path with a pending ui ask. The refusal must come from the
// ask's kind, so it holds for an object body (which the shape check would refuse
// with a different message) and when the session lock is busy.
func TestPulseAndPeerQuestionAnswerRefuseUIAskByKind(t *testing.T) {
	const refusal = "model-composed form"
	h, id, _ := writeTarget(t)
	appendUIAskRow(t, h.lookupAgentSession(id), "ui-1")
	args := func(answers string) string {
		return `{"session_id":"` + id + `","request_id":"ui-1","answers":` + answers + `}`
	}

	t.Run("pulse array body", func(t *testing.T) {
		_, err := runPulseTool(t, h, "question_answer", args(`[]`))
		if err == nil || !strings.Contains(err.Error(), refusal) {
			t.Fatalf("err = %v; want the ui refusal", err)
		}
	})
	t.Run("pulse object body", func(t *testing.T) {
		_, err := runPulseTool(t, h, "question_answer", args(`{"/form/name":"Ann"}`))
		if err == nil || !strings.Contains(err.Error(), refusal) {
			t.Fatalf("err = %v; want the ui refusal, not the shape error", err)
		}
	})
	t.Run("peer object body", func(t *testing.T) {
		ph, pid := peerTarget(t)
		appendUIAskRow(t, ph.lookupAgentSession(pid), "ui-1")
		_, err := peerCall(t, ph, "question_answer", `{"session_id":"`+pid+`","request_id":"ui-1","answers":{"/form/name":"Ann"}}`)
		if err == nil || !strings.Contains(err.Error(), refusal) {
			t.Fatalf("err = %v; want the ui refusal over the peer socket", err)
		}
	})
	t.Run("pulse busy lock", func(t *testing.T) {
		as := h.lookupAgentSession(id)
		as.mu.Lock()
		defer as.mu.Unlock()
		_, err := runPulseTool(t, h, "question_answer", args(`[]`))
		if err == nil || !strings.Contains(err.Error(), "busy") {
			t.Fatalf("err = %v; want a busy refusal (the kind is unknown while the lock is held), never a forwarded answer", err)
		}
	})
}

// TestRCBridgeRefusesUIAskAnswer: in /rc mode the answer is forwarded to the TUI
// bridge. A ui ask of a session the server runs must not be forwarded, because
// the TUI would apply a list to a form and the web answer would be lost.
func TestRCBridgeRefusesUIAskAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"with session id": `{"request_id":"ui-1","session_id":"SID","answers":[]}`,
		"without":         `{"request_id":"ui-1","answers":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := NewHandler()
			sid := testSessionID(t)
			uiSession(t, h, sid, uiAskContent(t, uiTestSpec, ""))
			resolveCh := make(chan RCResolution, 1)
			h.rc = &RCBridge{SessionID: "tui-sess", ResolveCh: resolveCh}
			rec := postAnswer(t, h, strings.ReplaceAll(body, "SID", sid))
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "model-composed form") {
				t.Fatalf("status = %d body %q; want a 400 ui refusal", rec.Code, rec.Body.String())
			}
			select {
			case res := <-resolveCh:
				t.Fatalf("ui answer forwarded to the TUI bridge: %+v", res)
			default:
			}
		})
	}
}
