package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/server"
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
// busy guard: a permission dialog, a peer pause, or a running `!` shell
// command must defer the request like a streaming turn does.
func TestUpdateRCRequestDeferredWhileQueueDrainBlocked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*model)
	}{
		{"permission dialog", func(m *model) { m.showPermDialog = true }},
		{"peer pause", func(m *model) { m.peerPausedBy = "peer-1" }},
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
