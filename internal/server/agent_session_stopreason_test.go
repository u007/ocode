package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
)

// awaitUserEndVerdictJSON is the end-class verdict for "the reply itself ends
// by waiting on the user": choice await_user, high confidence.
const awaitUserEndVerdictJSON = `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"await_user","probabilities":{"await_user":0.9,"end":0.1},"confidence":0.95},"reason":{"type":"choice","choice":"awaiting_decision","probabilities":{},"confidence":0.9}},"usage":{"input_tokens":5,"output_tokens":1}}`

// lowConfidenceContinueJSON mirrors the production decline this change makes
// visible: Jev leans continue with a legitimate mid-task reason but under the
// 0.60 floor (observed live at 0.45 in ses_2026-12-10-124118-66abd196).
const lowConfidenceContinueJSON = `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"continue","probabilities":{"continue":0.7,"end":0.3},"confidence":0.45},"reason":{"type":"choice","choice":"truncated","probabilities":{},"confidence":0.8}},"usage":{"input_tokens":5,"output_tokens":1}}`

// TestAutoContinueShouldResumeStopReasons pins the gate → stop_reason mapping:
// an outstanding ask stamps open_ask, an exhausted chain stamps chain_cap, a
// disabled auto-continue stamps NOTHING (the default state of every chat that
// never opted in must not label ordinary idle turns), and the judge's verdict
// class decides between completed, awaiting_user and judge_declined.
func TestAutoContinueShouldResumeStopReasons(t *testing.T) {
	t.Run("outstanding ask", func(t *testing.T) {
		h, id, _ := autoContinueTestServer(t, "")
		as := h.lookupAgentSession(id)
		as.messages = append(as.messages, agent.Message{Role: "tool", ToolID: "t1", Content: toolSentinelPermissionAsk()})
		fire, _, reason := h.autoContinueShouldResume(id, as, 0, nil)
		if fire.Prompt != "" || reason != stopReasonOpenAsk {
			t.Fatalf("pending ask: fire=%+v reason=%q, want open_ask", fire, reason)
		}
	})

	t.Run("disabled leaves reason unstamped", func(t *testing.T) {
		h, id, _ := autoContinueTestServer(t, "")
		h.mu.Lock()
		h.cfg.Ocode.AutoContinueEnabled = false
		h.mu.Unlock()
		as := h.lookupAgentSession(id)
		as.agent.SetAutoContinueEnabled(false)
		fire, detail, reason := h.autoContinueShouldResume(id, as, 0, nil)
		if fire.Prompt != "" || detail != "" || reason != "" {
			t.Fatalf("disabled: fire=%+v detail=%q reason=%q, want all empty", fire, detail, reason)
		}
	})

	t.Run("chain cap", func(t *testing.T) {
		h, id, _ := autoContinueTestServer(t, "")
		as := h.lookupAgentSession(id)
		fire, detail, reason := h.autoContinueShouldResume(id, as, autoContinueChainCap, nil)
		if fire.Prompt != "" || detail != "" || reason != stopReasonChainCap {
			t.Fatalf("cap: fire=%+v detail=%q reason=%q, want chain_cap", fire, detail, reason)
		}
	})

	for _, tc := range []struct {
		name string
		resp string
		want string
	}{
		{"end verdict", endVerdictJSON, stopReasonCompleted},
		{"await_user verdict", awaitUserEndVerdictJSON, stopReasonAwaitingUser},
		{"below-floor continue", lowConfidenceContinueJSON, stopReasonJudgeDeclined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := newSystemoneStub(t, tc.resp)
			h, id, cl := autoContinueTestServer(t, url)
			h.mu.Lock()
			h.cfg.Ocode.MaxSteps = 0
			h.mu.Unlock()
			as := h.lookupAgentSession(id)
			as.agent.SetMaxSteps(0)
			cl.handler = func(call int) string { return "some reply" }
			fire, _, reason := h.autoContinueShouldResume(id, as, 0, nil)
			if fire.Prompt != "" {
				t.Fatalf("%s: unexpected resume %+v", tc.name, fire)
			}
			if reason != tc.want {
				t.Fatalf("%s: reason=%q want %q", tc.name, reason, tc.want)
			}
		})
	}
}

// TestRunTurnChainCapStopsWithNoticeAndReason is the regression for the
// reported failure: a chain that exhausts its 4 consecutive resumes used to
// end SILENTLY — no notice, nothing in the session state — so a stalled chat
// was indistinguishable from a finished one. The cap now stamps chain_cap on
// the registry entry (visible through GET /api/sessions/:id/state) and
// appends an actionable transcript notice.
func TestRunTurnChainCapStopsWithNoticeAndReason(t *testing.T) {
	url, bodies := newSystemoneStub(t, continueVerdictJSON)
	h, id, cl := autoContinueTestServer(t, url)
	h.mu.Lock()
	h.cfg.Ocode.MaxSteps = 0
	h.mu.Unlock()
	as := h.lookupAgentSession(id)
	as.agent.SetMaxSteps(0)
	cl.handler = func(call int) string { return "mid-task work continues" }

	if _, err := h.runTurn(id, as, "hello", turnOptions{}); err != nil {
		t.Fatalf("runTurn: %v", err)
	}
	if len(bodies()) < 2 {
		t.Fatalf("triage judge consulted %d times, want the chain to run", len(bodies()))
	}

	resumes := 0
	sawCapNotice := false
	for _, m := range as.messages {
		if m.Role == "user" && m.Content == agent.AutoContinueResumePrompt {
			resumes++
		}
		if m.Role == "assistant" && strings.Contains(m.Notice, "chain limit") {
			sawCapNotice = true
		}
	}
	if resumes != autoContinueChainCap {
		t.Fatalf("resume prompts = %d, want the chain cap %d", resumes, autoContinueChainCap)
	}
	if !sawCapNotice {
		t.Fatal("chain-cap stop left no transcript notice")
	}
	st, ok := h.sessions.State(id)
	if !ok {
		t.Fatal("session state missing")
	}
	if st.StopReason != stopReasonChainCap {
		t.Fatalf("state StopReason = %q, want %q", st.StopReason, stopReasonChainCap)
	}
	if st.TurnActive {
		t.Fatal("turn_active still set after runTurn returned")
	}
}

// TestRunTurnEndVerdictStampsCompleted covers the happy path: the judge
// confirms the reply finished → completed, no resume.
func TestRunTurnEndVerdictStampsCompleted(t *testing.T) {
	url, _ := newSystemoneStub(t, endVerdictJSON)
	h, id, cl := autoContinueTestServer(t, url)
	h.mu.Lock()
	h.cfg.Ocode.MaxSteps = 0
	h.mu.Unlock()
	as := h.lookupAgentSession(id)
	as.agent.SetMaxSteps(0)
	cl.handler = func(call int) string { return "all done" }

	if _, err := h.runTurn(id, as, "hello", turnOptions{}); err != nil {
		t.Fatalf("runTurn: %v", err)
	}
	if st, _ := h.sessions.State(id); st.StopReason != stopReasonCompleted {
		t.Fatalf("state StopReason = %q, want %q", st.StopReason, stopReasonCompleted)
	}
}

// TestNewTurnClearsStopReason: a fresh turn must not inherit the previous
// turn's stall state (the badge would keep showing a stale gate).
func TestNewTurnClearsStopReason(t *testing.T) {
	h, id, _ := autoContinueTestServer(t, "")
	h.sessions.setStopReason(id, stopReasonChainCap)
	if got := h.sessions.TurnStopReason(id); got != stopReasonChainCap {
		t.Fatalf("TurnStopReason = %q, want %q", got, stopReasonChainCap)
	}
	h.sessions.setTurnActive(id, true)
	if got := h.sessions.TurnStopReason(id); got != "" {
		t.Fatalf("stop reason survived turn start: %q", got)
	}
	h.sessions.setTurnActive(id, false)
}

// TestPublishTurnErrorStampsStopReason: a dead turn records WHY — cancellation
// is its own class, anything else is a turn-level error. Both must land on the
// registry entry so /state can explain the stall.
func TestPublishTurnErrorStampsStopReason(t *testing.T) {
	h, id, _ := autoContinueTestServer(t, "")
	h.publishTurnError(id, errors.New("upstream exploded"), "")
	if got := h.sessions.TurnStopReason(id); got != stopReasonProviderError {
		t.Fatalf("error stop reason = %q, want %q", got, stopReasonProviderError)
	}
	h.publishTurnError(id, ErrTurnCancelled, "")
	if got := h.sessions.TurnStopReason(id); got != stopReasonCancelled {
		t.Fatalf("cancel stop reason = %q, want %q", got, stopReasonCancelled)
	}
}
