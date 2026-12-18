package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/tool"
)

// redactingUISession is uiSession with the session agent's redaction on, so the
// answer path masks secrets exactly as a live session does.
func redactingUISession(t *testing.T, h *Handler, sid, content string) *agentSession {
	t.Helper()
	as := uiSession(t, h, sid, content)
	as.agent.SetRedactionEnabled(true)
	as.agent.SetRedactionRegistry(redact.NewRegistry("testnonce"))
	return as
}

// waitForTurnError waits on the event bus for the turn_error of sid and returns
// its data. The hook stage publishes it through publishTurnError, which goes to
// the bus, not to the headless channel.
func waitForTurnError(t *testing.T, sub chan Envelope, sid string, limit time.Duration) map[string]any {
	t.Helper()
	deadline := time.After(limit)
	for {
		select {
		case env := <-sub:
			if env.Event == "turn_error" && env.SessionID == sid {
				data, _ := env.Data.(map[string]any)
				return data
			}
		case <-deadline:
			t.Fatalf("no turn_error for %s within %s: the web would keep its running state", sid, limit)
			return nil
		}
	}
}

// waitForHookStageEnd polls until no answer-hook stage or turn job is in flight for
// sid. It does not take as.mu, so it can observe a session whose lock is held.
func waitForHookStageEnd(t *testing.T, h *Handler, sid string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		h.cancelMu.Lock()
		n := h.turnInFlight[sid]
		h.cancelMu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("hook stage for %s still in flight after 20s", sid)
}

// gateHookCommand is a shell hook that blocks until release exists, then prints
// its output. started is touched once the hook is running.
func gateHookCommand(started, release string) string {
	return fmt.Sprintf(`touch %q; while [ ! -f %q ]; do sleep 0.02; done; echo '{"output":"saved"}'`, started, release)
}

// TestUIAnswerWithoutHookIsRedacted: a form with no hook records its answers
// through the same vetting as a hook answer. A URL with credentials at the end of
// the answer is the case where the mask cut the JSON framing; the recorded row
// must hold no secret and must stay valid JSON.
func TestUIAnswerWithoutHookIsRedacted(t *testing.T) {
	stubUIHooks(t, nil)
	h := NewHandler()
	sid := testSessionID(t)
	as := redactingUISession(t, h, sid, uiAskContent(t, uiTestSpec, ""))

	rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"https://bob:hunter2pass@example.com"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	answered := as.messages[2].Content
	if strings.Contains(answered, "hunter2pass") {
		t.Fatalf("no-hook answer recorded unmasked: %s", answered)
	}
	if !strings.Contains(answered, "OCSEC") {
		t.Fatalf("no-hook answer has no redaction token: %s", answered)
	}
	if !json.Valid([]byte(answered)) {
		t.Fatalf("no-hook answer is not valid JSON: %s", answered)
	}
}

// TestUIAnswerWithoutHookIsBudgeted: the no-hook answer goes through the same
// tool-output budget as a hook answer. Above the budget the model reads the cut
// Content and the web reads the whole answer in DisplayContent.
func TestUIAnswerWithoutHookIsBudgeted(t *testing.T) {
	stubUIHooks(t, nil)
	h := NewHandler()
	sid := testSessionID(t)
	as := redactingUISession(t, h, sid, uiAskContent(t, uiTestSpec, ""))

	long := strings.Repeat("a", 13000)
	body, _ := json.Marshal(map[string]any{"request_id": "ui-1", "answers": map[string]string{"/form/name": long}})
	if rec := postAnswer(t, h, string(body)); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForAskContinuation(t, as)

	row := as.messages[2]
	if len(row.Content) >= len(long) {
		t.Fatalf("model-facing content was not truncated: %d bytes", len(row.Content))
	}
	if !strings.Contains(row.DisplayContent, long) {
		t.Fatalf("display content does not carry the whole answer (%d bytes)", len(row.DisplayContent))
	}
}

// TestUIHookPanicReleasesSessionLock: a panic after the hook stage claims the
// session must not leave as.mu held. spawnAskWork's recover does not unlock for
// the ui stage, so without the deferred release the session is wedged for good.
func TestUIHookPanicReleasesSessionLock(t *testing.T) {
	stubUIHooks(t, map[string]config.UIHookConfig{
		"quick": {Command: `echo '{"output":"saved"}'`, TimeoutSeconds: 10},
	})
	prev := uiAskClaimedHook
	uiAskClaimedHook = func() { panic("injected after the claim") }
	t.Cleanup(func() { uiAskClaimedHook = prev })

	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "quick"))

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForHookStageEnd(t, h, sid)

	if !as.mu.TryLock() {
		t.Fatal("session lock still held after the hook stage panicked: the session is wedged")
	}
	as.mu.Unlock()
	if h.sessions.IsTurnActive(sid) {
		t.Fatal("turnActive is still set after the hook stage panicked")
	}
	if _, ok := h.pendingAsksSnapshot(sid); !ok {
		t.Fatal("session no longer reachable after the panic")
	}
}

// TestUIHookBusyEndsTurn: when the session stays busy past the wait, the stage
// gives up, and the web must still get a terminal turn event (turn_error) so its
// running state clears.
func TestUIHookBusyEndsTurn(t *testing.T) {
	prevWait := uiAskRecordWait
	uiAskRecordWait = 300 * time.Millisecond
	t.Cleanup(func() { uiAskRecordWait = prevWait })

	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"gate": {Command: gateHookCommand(started, release), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "gate"))
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForFile(t, started)

	// Hold the lock across the hook's finish, so every claim attempt is busy.
	as.mu.Lock()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		as.mu.Unlock()
		t.Fatalf("release hook: %v", err)
	}
	data := waitForTurnError(t, sub, sid, 20*time.Second)
	as.mu.Unlock()

	if msg, _ := data["error"].(string); !strings.Contains(msg, "could not be recorded") {
		t.Fatalf("busy turn_error = %q, want the could-not-be-recorded text", msg)
	}
	waitForHookStageEnd(t, h, sid)
	if h.sessions.IsTurnActive(sid) {
		t.Fatal("turnActive still set after the busy path")
	}
}

// TestUIHookSessionGoneEndsTurn: a session removed from memory while its hook
// runs still ends the turn for the web.
func TestUIHookSessionGoneEndsTurn(t *testing.T) {
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"gate": {Command: gateHookCommand(started, release), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "gate"))
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForFile(t, started)
	h.mu.Lock()
	delete(h.agents, sid)
	h.mu.Unlock()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatalf("release hook: %v", err)
	}

	data := waitForTurnError(t, sub, sid, 20*time.Second)
	if msg, _ := data["error"].(string); !strings.Contains(msg, "session was closed") {
		t.Fatalf("gone turn_error = %q", msg)
	}
	waitForHookStageEnd(t, h, sid)
}

// TestUIHookSupersededRecordsLostResult: when the transcript moved past the
// interim row while the hook ran, the row still says "the result follows". It is
// rewritten to the lost-result text, followed by the vetted answers, and the turn
// ends with a terminal event.
func TestUIHookSupersededRecordsLostResult(t *testing.T) {
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"gate": {Command: gateHookCommand(started, release), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "gate"))
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForFile(t, started)
	as.mu.Lock()
	as.messages = append(as.messages, agent.Message{Role: "assistant", Content: "moved on"})
	as.mu.Unlock()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatalf("release hook: %v", err)
	}

	data := waitForTurnError(t, sub, sid, 20*time.Second)
	if msg, _ := data["error"].(string); !strings.Contains(msg, "moved on") {
		t.Fatalf("superseded turn_error = %q", msg)
	}
	waitForHookStageEnd(t, h, sid)

	row := as.messages[2].Content
	if tool.UIAnswerHookRunning(row) || strings.Contains(row, "result follows") {
		t.Fatalf("superseded row still promises a result: %q", row)
	}
	if !strings.HasPrefix(row, tool.UIAnswerHookLostResult) {
		t.Fatalf("superseded row = %q, want the lost-result text", row)
	}
	if !strings.Contains(row, `"/form/name":"Ann"`) {
		t.Fatalf("superseded row dropped the answers: %q", row)
	}
}

// TestUIHookStopEndsTurnAsCancelled: Stop during the hook records the
// cancellation and must end the turn as cancelled (no error banner).
func TestUIHookStopEndsTurnAsCancelled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-group kill is unix-only")
	}
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	stubUIHooks(t, map[string]config.UIHookConfig{
		"gate": {Command: gateHookCommand(started, release), TimeoutSeconds: 60},
	})
	h := NewHandler()
	sid := testSessionID(t)
	as := uiSession(t, h, sid, uiAskContent(t, uiTestSpec, "gate"))
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if rec := postAnswer(t, h, `{"request_id":"ui-1","answers":{"/form/name":"Ann"}}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	waitForFile(t, started)
	h.interruptSessionWork(sid)

	data := waitForTurnError(t, sub, sid, 20*time.Second)
	if cancelled, _ := data["cancelled"].(bool); !cancelled {
		t.Fatalf("Stop ended the turn without cancelled=true: %v", data)
	}
	waitForHookStageEnd(t, h, sid)
	if got := as.messages[2].Content; got != tool.ToolCancelledResult {
		t.Fatalf("row after Stop = %q, want ToolCancelledResult", got)
	}
}

// TestUIHookResultSpecNullIsAbsent: a hook that writes "result_spec": null means
// no result spec. It must not turn a successful hook into a hook error.
func TestUIHookResultSpecNullIsAbsent(t *testing.T) {
	stubUIHooks(t, map[string]config.UIHookConfig{
		"nulled": {Command: `echo '{"output":"ok","result_spec":null}'`, TimeoutSeconds: 10},
	})
	h := NewHandler()
	res := h.runUIAskHook(context.Background(), "nulled", uiHookStdin{Hook: "nulled", ProjectRoot: t.TempDir()})
	if !res.OK || res.Error != "" {
		t.Fatalf("null result_spec made the hook fail: ok=%t error=%q", res.OK, res.Error)
	}
	if res.Output != "ok" {
		t.Fatalf("output = %q, want ok", res.Output)
	}
	if res.ResultSpec != nil {
		t.Fatalf("null result_spec kept as a spec: %s", res.ResultSpec)
	}
}
