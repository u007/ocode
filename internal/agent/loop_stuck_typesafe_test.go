package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

// loopStuckStubDecider is a scripted Decider for the stuck-loop detector. It
// embeds the goal stub for the interface plumbing and serves one canned
// verdict answer.
type loopStuckStubDecider struct {
	LLMClient
	resp  *TypesafeResponse
	err   error
	calls int
}

func (s *loopStuckStubDecider) Decide(_ any, _ map[string]TypesafeQuestion) (*TypesafeResponse, error) {
	s.calls++
	return s.resp, s.err
}

func (s *loopStuckStubDecider) DecideCtx(_ context.Context, state any, questions map[string]TypesafeQuestion) (*TypesafeResponse, error) {
	return s.Decide(state, questions)
}

func (s *loopStuckStubDecider) GetProvider() string { return "typesafe" }
func (s *loopStuckStubDecider) GetModel() string    { return "jev-latest" }

// newLoopStuckTestAgent wires stub as the loop_stuck judge. A nil stub means
// "no judge credential". Must not run in parallel: newClientFn is a package var.
func newLoopStuckTestAgent(t *testing.T, stub *loopStuckStubDecider) *Agent {
	t.Helper()
	cfg := &config.Config{}
	cfg.Ocode.LoopStuck.JudgeModel = "typesafe/jev-latest"
	a := newTestAgent(nil, nil, cfg, nil)
	prev := newClientFn
	t.Cleanup(func() { newClientFn = prev })
	newClientFn = func(_ *config.Config, _ string) LLMClient {
		if stub == nil {
			return nil
		}
		return stub
	}
	return a
}

func loopStuckResp(verdict string, confidence, prob float64, reason string) *TypesafeResponse {
	other := "progressing"
	if verdict == other {
		other = "stuck"
	}
	return &TypesafeResponse{
		Model: "jev-latest",
		Answers: map[string]TypesafeAnswer{
			loopStuckVerdictKey: {
				Type:          "choice",
				Choice:        verdict,
				Confidence:    confidence,
				Probabilities: map[string]float64{verdict: prob, other: 1 - prob},
			},
			loopStuckReasonKey: {Type: "choice", Choice: reason, Confidence: 0.9},
		},
		Usage: TypesafeUsage{InputTokens: 11, OutputTokens: 3},
	}
}

func loopStuckTranscript() []Message {
	return []Message{
		{Role: "user", Content: "fix the flaky test"},
		{Role: "assistant", Content: "Running the test again.", ToolCalls: []ToolCall{{ID: "t1", Type: "function"}}},
		{Role: "tool", Content: "FAIL: TestX still failing", ToolID: "t1"},
		{Role: "assistant", Content: "Running the test again."},
	}
}

// TestLoopStuckCheckDue_CadenceAndThreshold pins the two gates: only every
// 10th completed loop, and only once the turn's lapsed time reaches the
// threshold. The threshold is per-turn (elapsed), never session age.
func TestLoopStuckCheckDue_CadenceAndThreshold(t *testing.T) {
	a := newLoopStuckTestAgent(t, nil)
	a.SetLoopStuckThresholdMinutes(30)
	now := time.Now()
	a.turnStartedAtUnixNano.Store(now.Add(-31 * time.Minute).UnixNano())

	// Cadence: indices 8 (9th loop) and 10 (11th) are not boundaries.
	if a.loopStuckCheckDue(8, now) {
		t.Error("loop 8 (9th): want not due")
	}
	if a.loopStuckCheckDue(10, now) {
		t.Error("loop 10 (11th): want not due")
	}
	// Boundaries at 9 and 19 are due once past the threshold.
	if !a.loopStuckCheckDue(9, now) {
		t.Error("loop 9 (10th) past threshold: want due")
	}
	if !a.loopStuckCheckDue(19, now) {
		t.Error("loop 19 (20th) past threshold: want due")
	}

	// Below the threshold: never due, even on a boundary.
	a.turnStartedAtUnixNano.Store(now.Add(-29 * time.Minute).UnixNano())
	if a.loopStuckCheckDue(9, now) {
		t.Error("29m elapsed < 30m threshold: want not due")
	}

	// Exactly at the threshold counts.
	a.turnStartedAtUnixNano.Store(now.Add(-30 * time.Minute).UnixNano())
	if !a.loopStuckCheckDue(9, now) {
		t.Error("exactly 30m elapsed: want due")
	}

	// Disabled (0) never checks.
	a.SetLoopStuckThresholdMinutes(0)
	if a.loopStuckCheckDue(9, now) {
		t.Error("threshold 0 (disabled): want not due")
	}
}

// TestLoopStuckStuckVerdict: a confident stuck answer stops the turn, and the
// detail carries the elapsed time, the judge label and the reason.
func TestLoopStuckStuckVerdict(t *testing.T) {
	stub := &loopStuckStubDecider{resp: loopStuckResp("stuck", 0.92, 0.94, "repeating_tool_calls")}
	a := newLoopStuckTestAgent(t, stub)
	now := time.Now()
	a.turnStartedAtUnixNano.Store(now.Add(-35 * time.Minute).UnixNano())

	v := a.judgeLoopStuck(loopStuckTranscript(), now)
	if !v.Stuck {
		t.Fatalf("want Stuck, got %+v", v)
	}
	for _, want := range []string{"35m0s", "typesafe/jev-latest", "92%", "same tool calls"} {
		if !strings.Contains(v.Detail, want) {
			t.Errorf("detail %q missing %q", v.Detail, want)
		}
	}
	if stub.calls != 1 {
		t.Errorf("judge calls = %d, want 1", stub.calls)
	}
}

// TestLoopStuckProgressingKeepsGoing: a progressing verdict never stops.
func TestLoopStuckProgressingKeepsGoing(t *testing.T) {
	stub := &loopStuckStubDecider{resp: loopStuckResp("progressing", 0.95, 0.97, "progressing")}
	a := newLoopStuckTestAgent(t, stub)
	now := time.Now()
	a.turnStartedAtUnixNano.Store(now.Add(-40 * time.Minute).UnixNano())

	v := a.judgeLoopStuck(loopStuckTranscript(), now)
	if v.Stuck {
		t.Fatalf("progressing verdict must not stop: %+v", v)
	}
	if !strings.Contains(v.Detail, "progressing") {
		t.Errorf("detail should say progressing: %q", v.Detail)
	}
}

// TestLoopStuckBelowFloorFailsOpen: stuck below either floor keeps the turn
// running. Confidence below 0.85, and chosen-option probability below 0.85.
func TestLoopStuckBelowFloorFailsOpen(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		resp *TypesafeResponse
	}{
		{"low confidence", loopStuckResp("stuck", 0.70, 0.95, "repeating_tool_calls")},
		{"low probability", loopStuckResp("stuck", 0.95, 0.60, "repeating_tool_calls")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &loopStuckStubDecider{resp: tc.resp}
			a := newLoopStuckTestAgent(t, stub)
			a.turnStartedAtUnixNano.Store(now.Add(-35 * time.Minute).UnixNano())
			v := a.judgeLoopStuck(loopStuckTranscript(), now)
			if v.Stuck {
				t.Fatalf("below-floor stuck must fail open: %+v", v)
			}
			if !strings.Contains(v.Detail, "turn continues") {
				t.Errorf("detail should explain the downgrade: %q", v.Detail)
			}
		})
	}
}

// TestLoopStuckFailuresFailOpen: no judge, a judge error and an invalid
// answer all keep the turn running.
func TestLoopStuckFailuresFailOpen(t *testing.T) {
	now := time.Now()

	a := newLoopStuckTestAgent(t, nil)
	a.turnStartedAtUnixNano.Store(now.Add(-35 * time.Minute).UnixNano())
	if v := a.judgeLoopStuck(loopStuckTranscript(), now); v.Stuck {
		t.Fatalf("no judge configured must fail open: %+v", v)
	}

	stub := &loopStuckStubDecider{err: context.DeadlineExceeded}
	a = newLoopStuckTestAgent(t, stub)
	a.turnStartedAtUnixNano.Store(now.Add(-35 * time.Minute).UnixNano())
	if v := a.judgeLoopStuck(loopStuckTranscript(), now); v.Stuck {
		t.Fatalf("judge error must fail open: %+v", v)
	}

	bad := &TypesafeResponse{Model: "jev-latest", Answers: map[string]TypesafeAnswer{
		loopStuckVerdictKey: {Type: "choice", Choice: "banana", Confidence: 0.99},
	}}
	stub = &loopStuckStubDecider{resp: bad}
	a = newLoopStuckTestAgent(t, stub)
	a.turnStartedAtUnixNano.Store(now.Add(-35 * time.Minute).UnixNano())
	if v := a.judgeLoopStuck(loopStuckTranscript(), now); v.Stuck {
		t.Fatalf("invalid answer must fail open: %+v", v)
	}
}

// TestLoopStuckHitDetail pins the host-facing accessor pair: empty when the
// last Step was not stopped, the recorded detail when it was.
func TestLoopStuckHitDetail(t *testing.T) {
	a := newLoopStuckTestAgent(t, nil)
	if a.LoopStuckHit() {
		t.Fatal("fresh agent: LoopStuckHit must be false")
	}
	if got := a.LoopStuckHitDetail(); got != "" {
		t.Fatalf("fresh agent: detail = %q, want empty", got)
	}
	detail := "stopped — the stuck-loop detector judged this turn stuck in a loop"
	a.loopStuckDetail.Store(&detail)
	a.loopStuckHit.Store(true)
	if got := a.LoopStuckHitDetail(); got != detail {
		t.Fatalf("detail = %q, want %q", got, detail)
	}
	if !a.LoopStuckHit() {
		t.Fatal("LoopStuckHit must be true after store")
	}
}
