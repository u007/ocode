package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/server"
	"github.com/u007/ocode/internal/session"
)

// rcDeferredTestClient is a fake LLM client for the deferral tests: it answers
// immediately so a replayed turn's stream goroutine completes without
// blocking the test.
type rcDeferredTestClient struct{}

func (rcDeferredTestClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	return &agent.Message{Role: "assistant", Content: "ok"}, nil
}
func (rcDeferredTestClient) GetProvider() string { return "test" }
func (rcDeferredTestClient) GetModel() string    { return "test-model" }

// newRCDeferredTestModel returns a minimal idle model wired with a fake agent
// and an empty workDir (no briefing/kaizen announcements to perturb the
// transcript assertions). The agent is shut down with the test.
func newRCDeferredTestModel(t *testing.T) model {
	t.Helper()
	m := replacementTestModel()
	m.workDir = t.TempDir()
	a := newTestAgent(rcDeferredTestClient{}, nil, nil, nil)
	t.Cleanup(func() { a.Shutdown() })
	m.agent = a
	return m
}

// TestUpdateRCRequestDeferredWhileStreaming is the regression test for the
// pre-existing "/rc message during a turn" bug: the rcRequestMsg handler
// called askAgent with no m.streaming check, so a web message arriving
// mid-turn started a second concurrent agent loop. The request must be
// deferred instead — no user row, no pendingRC, no turn.
func TestUpdateRCRequestDeferredWhileStreaming(t *testing.T) {
	m := replacementTestModel()
	m.streaming = true

	updated, _ := m.Update(rcRequestMsg{req: server.RCRequest{
		Content:  "web message mid-turn",
		ResultCh: make(chan server.RCResult, 1),
	}})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 1 || got.deferredRCRequests[0].Content != "web message mid-turn" {
		t.Fatalf("deferred requests = %+v, want one 'web message mid-turn'", got.deferredRCRequests)
	}
	if got.pendingRC != nil {
		t.Fatal("mid-turn /rc request must not claim pendingRC — no turn may start")
	}
	if len(got.messages) != 0 {
		t.Fatalf("transcript grew mid-turn to %d rows; the user row belongs to the replayed turn", len(got.messages))
	}
}

// TestUpdateRCRequestDeferredWhileQueueDrainBlocked covers the rest of the
// busy guard: a permission dialog or a running `!` shell command must defer
// the request like a streaming turn does. A peer pause is NOT busy (see
// TestUpdateRCRequestIdlePeerPausedRuns).
func TestUpdateRCRequestDeferredWhileQueueDrainBlocked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*model)
	}{
		{"permission dialog", func(m *model) { m.showPermDialog = true }},
		{"shell command", func(m *model) { m.shellStreamCmd = func() tea.Msg { return nil } }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := replacementTestModel()
			tc.setup(&m)

			updated, _ := m.Update(rcRequestMsg{req: server.RCRequest{
				Content:  "web message while busy",
				ResultCh: make(chan server.RCResult, 1),
			}})
			got := asReplacementModel(t, updated)

			if len(got.deferredRCRequests) != 1 || got.deferredRCRequests[0].Content != "web message while busy" {
				t.Fatalf("deferred requests = %+v, want one 'web message while busy'", got.deferredRCRequests)
			}
			if got.pendingRC != nil {
				t.Fatal("busy /rc request must not claim pendingRC")
			}
			if len(got.messages) != 0 {
				t.Fatalf("transcript grew while busy to %d rows", len(got.messages))
			}
		})
	}
}

// TestUpdateRCRequestRunsWhenIdle verifies the guard does not over-defer: an
// idle session runs the request as its own turn immediately (the pre-fix
// behavior is preserved when nothing is in flight).
func TestUpdateRCRequestRunsWhenIdle(t *testing.T) {
	m := newRCDeferredTestModel(t)

	updated, _ := m.Update(rcRequestMsg{req: server.RCRequest{
		Content:  "idle web message",
		ResultCh: make(chan server.RCResult, 1),
	}})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("idle /rc request must run, not defer: %+v", got.deferredRCRequests)
	}
	if got.pendingRC == nil {
		t.Fatal("idle /rc request must claim pendingRC so its result is delivered at turn end")
	}
	if len(got.messages) != 1 || got.messages[0].role != roleUser || got.messages[0].text != "idle web message" {
		t.Fatalf("transcript = %+v, want one user row 'idle web message'", got.messages)
	}
}

// TestDeferredRCRequestReplayedAtStreamDone verifies the drain half: when the
// in-flight turn ends, the deferred request is replayed as its own /rc turn
// (user row appended, pendingRC claimed so the result reaches the web client).
func TestDeferredRCRequestReplayedAtStreamDone(t *testing.T) {
	m := newRCDeferredTestModel(t)
	m.streaming = true
	m.deferredRCRequests = []server.RCRequest{{
		Content:  "deferred web message",
		ResultCh: make(chan server.RCResult, 1),
	}}
	m.layout()

	updated, _ := m.Update(streamDoneMsg{})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("deferred requests were not replayed: %+v", got.deferredRCRequests)
	}
	if got.pendingRC == nil {
		t.Fatal("replayed /rc request must claim pendingRC so its result is delivered at turn end")
	}
	if len(got.messages) != 1 || got.messages[0].role != roleUser || got.messages[0].text != "deferred web message" {
		t.Fatalf("transcript = %+v, want one user row 'deferred web message'", got.messages)
	}
}

// TestDeferredRCRequestReplayedAtShellFinished covers the second busy->idle
// transition: a request deferred while a `!` command runs is replayed when
// the command finishes, before the queued-items drain.
func TestDeferredRCRequestReplayedAtShellFinished(t *testing.T) {
	m := newRCDeferredTestModel(t)
	m.shellStreamCmd = func() tea.Msg { return nil }
	m.cmdRunningCount = 1
	m.deferredRCRequests = []server.RCRequest{{
		Content:  "deferred during shell",
		ResultCh: make(chan server.RCResult, 1),
	}}
	m.layout()

	updated, _ := m.Update(shellFinishedMsg{command: "echo hi", output: "hi", toolCallID: "tc-rc-1"})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("deferred requests were not replayed: %+v", got.deferredRCRequests)
	}
	if got.pendingRC == nil {
		t.Fatal("replayed /rc request must claim pendingRC")
	}
	if got.messages[len(got.messages)-1].role != roleUser || got.messages[len(got.messages)-1].text != "deferred during shell" {
		t.Fatalf("tail = %+v, want user 'deferred during shell' (after the shell tool row)", got.messages[len(got.messages)-1])
	}
}

// TestUpdateRCRequestIdlePeerPausedRuns is the regression test for the busy
// guard using queueDrainBlocked, which is true for a peer pause. An idle,
// peer-paused session must take the web request as its own turn (the human
// turn clears the pause) instead of deferring it, since nothing would replay it.
func TestUpdateRCRequestIdlePeerPausedRuns(t *testing.T) {
	m := newRCDeferredTestModel(t)
	m.peerPausedBy = "peer-1"

	updated, _ := m.Update(rcRequestMsg{req: server.RCRequest{
		Content:  "web message on paused session",
		ResultCh: make(chan server.RCResult, 1),
	}})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("idle peer-paused /rc request must run, not defer: %+v", got.deferredRCRequests)
	}
	if got.pendingRC == nil {
		t.Fatal("idle peer-paused /rc request must claim pendingRC")
	}
	if got.peerPausedBy != "" {
		t.Fatalf("human /rc turn must clear the peer pause, got %q", got.peerPausedBy)
	}
}

// TestUpdateRCRewindRequestWhileBusyRefusedNotQueued is the regression test for
// a rewind request that arrives mid-turn. The server handler waits only 10 s
// for the AckCh answer, so the request must be refused on AckCh now and never
// queued: a later replay would commit a rewind the client already timed out on.
// The refusal consumed the listener, so it must re-arm it.
func TestUpdateRCRewindRequestWhileBusyRefusedNotQueued(t *testing.T) {
	m := replacementTestModel()
	m.streaming = true
	m.rcCh = make(chan server.RCRequest, 4)
	ack := make(chan error, 1)

	updated, cmd := m.Update(rcRequestMsg{req: server.RCRequest{
		Content:     "rewound message",
		RewindToken: "rewind-token",
		AckCh:       ack,
		ResultCh:    make(chan server.RCResult, 1),
	}})
	got := asReplacementModel(t, updated)

	select {
	case err := <-ack:
		// The sentinel is what the server maps to 503; a plain error would be
		// reported as a 500 server fault.
		if !errors.Is(err, session.ErrPendingRewindBusy) {
			t.Fatalf("busy rewind ack = %v, want ErrPendingRewindBusy", err)
		}
	default:
		t.Fatal("busy rewind request was not acked; the handler would time out with 504")
	}
	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("busy rewind request must not be queued: %+v", got.deferredRCRequests)
	}
	if got.pendingRC != nil {
		t.Fatal("refused rewind request must not claim pendingRC")
	}
	if cmd == nil {
		t.Fatal("refused rewind request consumed the listener; it must re-arm it")
	}
}

// TestUpdateRCRequestDeferralLeavesListenerUnarmed verifies that deferring
// does not re-arm the /rc listener. The request consumed the listener; the
// settle of the turn that replays it re-arms it. Re-arming on deferral would
// leave two listeners armed once that replayed turn settled.
func TestUpdateRCRequestDeferralLeavesListenerUnarmed(t *testing.T) {
	m := replacementTestModel()
	m.streaming = true
	m.rcCh = make(chan server.RCRequest, 4)

	updated, cmd := m.Update(rcRequestMsg{req: server.RCRequest{
		Content:  "web message mid-turn",
		ResultCh: make(chan server.RCResult, 1),
	}})
	got := asReplacementModel(t, updated)

	if len(got.deferredRCRequests) != 1 {
		t.Fatalf("deferred requests = %+v, want one", got.deferredRCRequests)
	}
	if cmd != nil {
		t.Fatal("deferral re-armed the /rc listener; the replayed turn's settle must re-arm it, not the deferral")
	}
}

// TestDeferredRCRequestsReplayInOrderWithOneListener covers two requests
// deferred during one busy window. Each RC turn's settle must replay the next
// one (in order, not dropping it), and only the final settle re-arms the
// listener. A message waiting in rcCh must reach that single listener.
func TestDeferredRCRequestsReplayInOrderWithOneListener(t *testing.T) {
	m := newRCDeferredTestModel(t)
	m.rcCh = make(chan server.RCRequest, 4)
	m.streaming = true
	resA := make(chan server.RCResult, 1)
	resB := make(chan server.RCResult, 1)
	m.deferredRCRequests = []server.RCRequest{
		{Content: "A", ResultCh: resA},
		{Content: "B", ResultCh: resB},
	}
	m.layout()
	waiting := server.RCRequest{Content: "C", ResultCh: make(chan server.RCResult, 1)}
	m.rcCh <- waiting

	// The generic turn ends: A replays as an RC turn.
	updated, _ := m.Update(streamDoneMsg{})
	gotA := asReplacementModel(t, updated)
	if gotA.pendingRC == nil || gotA.pendingRC.Content != "A" {
		t.Fatalf("first deferred request must replay as A, pendingRC = %+v", gotA.pendingRC)
	}

	// The RC turn for A settles: A gets its result, and B replays next.
	gotA.streaming = true
	updated, _ = gotA.Update(streamDoneMsg{})
	gotB := asReplacementModel(t, updated)
	select {
	case <-resA:
	default:
		t.Fatal("A's RC turn settled without delivering its result")
	}
	if gotB.pendingRC == nil || gotB.pendingRC.Content != "B" {
		t.Fatalf("second deferred request B was not replayed after A settled, pendingRC = %+v", gotB.pendingRC)
	}
	if len(gotB.deferredRCRequests) != 0 {
		t.Fatalf("deferred requests not drained: %+v", gotB.deferredRCRequests)
	}

	// The RC turn for B settles with nothing left: it re-arms the one listener,
	// which receives the waiting message C.
	gotB.streaming = true
	_, cmd := gotB.Update(streamDoneMsg{})
	if cmd == nil {
		t.Fatal("final settle must re-arm the /rc listener")
	}
	msg := cmd()
	req, ok := msg.(rcRequestMsg)
	if !ok {
		t.Fatalf("final settle cmd yielded %T, want a single rcRequestMsg (one listener)", msg)
	}
	if req.req.Content != "C" {
		t.Fatalf("listener received %q, want the waiting request C", req.req.Content)
	}
}

// A goal-judge settle is also an RC-chain settle. With a request deferred
// during the chain, it must replay that request, not arm a bare listener
// (which would leave the request queued until an unrelated transition and put a
// second listener on the channel once the replayed turn settled).
func TestGoalJudgeSettleReplaysDeferredRCRequest(t *testing.T) {
	m := newRCDeferredTestModel(t)
	m.rcCh = make(chan server.RCRequest, 4)
	if err := m.agent.SetGoal("all tests pass"); err != nil {
		t.Fatalf("SetGoal: %v", err)
	}
	m.goalGen = 5
	m.goalJudgeForRC = true
	m.pendingRCAutoContinue = true
	m.deferredRCRequests = []server.RCRequest{
		{Content: "queued during the goal chain", ResultCh: make(chan server.RCResult, 1)},
	}

	updated, _ := m.Update(goalJudgeFinishedMsg{
		gen:    5,
		result: agent.GoalJudgeResult{Gen: 5, Verdict: "impossible", Status: agent.GoalImpossible, Detail: "judge"},
	})
	got := asReplacementModel(t, updated)
	if len(got.deferredRCRequests) != 0 {
		t.Fatalf("goal settle left the deferred request queued: %+v", got.deferredRCRequests)
	}
	if got.pendingRC == nil || got.pendingRC.Content != "queued during the goal chain" {
		t.Fatalf("goal settle must replay the deferred request, pendingRC = %+v", got.pendingRC)
	}
}
