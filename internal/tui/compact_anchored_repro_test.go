package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/server"
	"github.com/u007/ocode/internal/tui/fastviewport"
)

type fakeCompactSummaryClient struct{}

func (fakeCompactSummaryClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	return &agent.Message{Role: "assistant", Content: "fresh compressed summary"}, nil
}
func (fakeCompactSummaryClient) GetProvider() string { return "" }
func (fakeCompactSummaryClient) GetModel() string    { return "fake-compact-model" }

func compactCfg() *config.Config {
	cfg := &config.Config{}
	cfg.Ocode.Compact.Enabled = true
	cfg.Ocode.Compact.KeepRecentTurns = 3
	cfg.Ocode.Compact.MinMessages = 1
	cfg.Ocode.Compact.SummaryTimeoutSeconds = 5
	cfg.Ocode.Compact.SummaryMaxRetries = 0
	cfg.Ocode.Compact.MaxSummaryInputTokens = 100000
	cfg.Ocode.Compact.TokenThreshold = 0.0001
	return cfg
}

// Reproduces the reported bug: a session that already contains a prior
// compaction summary banner. buildAgentMessagesSnapshot -> Compact -> apply
// should reduce the transcript again (anchored re-compaction). If apply
// returns false, compaction silently fails forever after the first pass.
func TestAnchoredReCompactionAppliesToTranscript(t *testing.T) {
	prevSummary := &agent.Message{
		Role:    "system",
		Content: "[ocode:compaction-summary]\nCompacted summary covering 4 messages\n\n## Goal\n- earlier work",
	}
	m := model{
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
		agent:    newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		messages: []message{
			{role: roleAssistant, text: "──────────────────────────────────────────────────"},
			{role: roleAssistant, text: "▣ Compacted 4 earlier messages", raw: prevSummary},
			{role: roleUser, text: "task two please"},
			{role: roleAssistant, text: "did task two"},
			{role: roleUser, text: "task three please"},
			{role: roleAssistant, text: "did task three"},
			{role: roleUser, text: "task four please"},
			{role: roleAssistant, text: "did task four"},
			{role: roleUser, text: "task five please"},
			{role: roleAssistant, text: "did task five"},
		},
	}

	before := len(m.messages)
	snap, uiIdx := m.buildAgentMessagesSnapshot()
	result, enabled := m.agent.Compact(snap)
	if !enabled {
		t.Fatal("compaction unexpectedly disabled")
	}
	if !result.OK {
		t.Fatalf("compaction did not produce a result: %+v", result)
	}
	t.Logf("result: ReplaceFrom=%d ReplaceTo=%d len(uiIdx)=%d len(m.messages)=%d",
		result.ReplaceFrom, result.ReplaceTo, len(uiIdx), len(m.messages))

	ok, _ := m.applyCompactionResult(result, uiIdx)
	if !ok {
		t.Fatalf("applyCompactionResult returned false — transcript NOT reduced (this is the bug). "+
			"ReplaceFrom=%d ReplaceTo=%d len(uiIdx)=%d len(m.messages)=%d",
			result.ReplaceFrom, result.ReplaceTo, len(uiIdx), before)
	}
	if len(m.messages) >= before {
		t.Fatalf("transcript not reduced: before=%d after=%d", before, len(m.messages))
	}
	joined := ""
	for _, mm := range m.messages {
		joined += mm.text + "\n"
	}
	if !strings.Contains(joined, "▣ Compacted") {
		t.Fatalf("expected a compaction banner after apply, got:\n%s", joined)
	}
}

// After a successful compaction, the kept tail messages still carry real
// Usage data from before compaction ran (their TotalTokens reflects the old,
// larger pre-compaction prompt). buildAgentMessagesSnapshot must not let that
// stale Usage leak into CurrentContextEstimate, or the sidebar (and
// shouldCompact) keep reporting the pre-compaction context size forever.
func TestCompactionMarksKeptTailUsageStale(t *testing.T) {
	staleTotal := int64(80000)
	tailUsage := &agent.TokenUsage{TotalTokens: &staleTotal}
	m := model{
		viewport: fastviewport.New(80, 20),
		styles:   ApplyThemeColors("tokyonight"),
		agent:    newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		messages: []message{
			{role: roleUser, text: "task one please"},
			{role: roleAssistant, text: "did task one"},
			{role: roleUser, text: "task two please"},
			{role: roleAssistant, text: "did task two", raw: &agent.Message{Role: "assistant", Content: "did task two", Usage: tailUsage}},
		},
	}

	snap, uiIdx := m.buildAgentMessagesSnapshot()
	result, enabled := m.agent.Compact(snap)
	if !enabled {
		t.Fatal("compaction unexpectedly disabled")
	}
	if !result.OK {
		t.Fatalf("compaction did not produce a result: %+v", result)
	}
	ok, _ := m.applyCompactionResult(result, uiIdx)
	if !ok {
		t.Fatal("applyCompactionResult returned false")
	}

	postSnap, _ := m.buildAgentMessagesSnapshot()
	tokens, source := agent.CurrentContextEstimate(postSnap, 4)
	if source != "estimated" {
		t.Fatalf("expected context estimate to fall back to heuristic after compaction, got source=%q tokens=%d (leaked stale pre-compaction Usage)", source, tokens)
	}
}

// Reproduces the root cause of the "log says done, chat shows nothing" bug:
// a background job completing WHILE a compaction is in flight must NOT start a
// new turn/compaction. If it does, it overwrites pendingCompactUIIdx and the
// in-flight compaction's result is applied against the wrong (or nil) mapping,
// silently discarding the compaction. Job completions during compaction must
// be deferred to pendingJobMsgs, exactly like completions during streaming.
func TestBackgroundJobDuringCompactionIsDeferred(t *testing.T) {
	m := model{
		viewport:            fastviewport.New(80, 20),
		styles:              ApplyThemeColors("tokyonight"),
		agent:               newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		compacting:          true,               // a compaction is in flight
		pendingCompactUIIdx: []int{-1, 0, 1, 2}, // its captured mapping — must survive
		messages: []message{
			{role: roleUser, text: "start the migration"},
			{role: roleAssistant, text: "running it in the background"},
		},
	}
	uiIdxBefore := len(m.pendingCompactUIIdx)
	msgsBefore := len(m.messages)

	ev := agent.JobEvent{Kind: "process", ID: "p1", Name: "npm run build", Status: "exited", Result: "build ok"}
	updated, _ := m.Update(jobCompletedMsg{agent: m.agent, ev: ev})
	got := updated.(model)

	if len(got.pendingJobMsgs) == 0 {
		t.Fatalf("job completing during compaction must be deferred to pendingJobMsgs, got 0 deferred")
	}
	if len(got.pendingCompactUIIdx) != uiIdxBefore {
		t.Fatalf("pendingCompactUIIdx must not change while a compaction is pending: before=%d after=%d",
			uiIdxBefore, len(got.pendingCompactUIIdx))
	}
	// The job body must NOT have been injected into the live transcript as a
	// new turn (that path calls askAgent and races the pending compaction).
	if len(got.messages) != msgsBefore {
		t.Fatalf("job completion must not append to transcript during compaction: before=%d after=%d",
			msgsBefore, len(got.messages))
	}
}

func TestStreamDoneCompactionIsABarrier(t *testing.T) {
	m := model{
		viewport:          fastviewport.New(80, 20),
		styles:            ApplyThemeColors("tokyonight"),
		agent:             newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		streaming:         true,
		recapModelEnabled: true,
		messages: []message{
			{role: roleUser, text: "one"}, {role: roleAssistant, text: "two"},
			{role: roleUser, text: "three"}, {role: roleAssistant, text: "four"},
		},
		queuedItems:    []queuedItem{{kind: queueItemInput, text: "queued"}},
		pendingJobMsgs: []message{{role: roleAssistant, text: "job result"}},
	}

	updated, cmd := m.Update(streamDoneMsg{})
	got := updated.(model)
	if !got.pendingCompactResume {
		t.Fatal("expected compaction completion to record deferred resume")
	}
	if len(got.queuedItems) != 1 || len(got.pendingJobMsgs) != 1 {
		t.Fatal("stream completion drained work before compaction finished")
	}
	if got.recapGen != 0 {
		t.Fatal("stream completion started recap before compaction finished")
	}

	snapshot, uiIdx := got.buildAgentMessagesSnapshot()
	result, enabled := got.agent.Compact(snapshot)
	if !enabled || !result.OK {
		t.Fatalf("expected a compactable result, enabled=%v result=%+v", enabled, result)
	}
	got.pendingCompactUIIdx = uiIdx
	got.skipCompactPreflight = true
	updated, cmd = got.Update(compactFinishedMsg{result: result})
	resumed := updated.(model)
	if cmd == nil {
		t.Fatal("expected deferred work to resume after compaction")
	}
	if len(resumed.pendingJobMsgs) != 0 {
		t.Fatal("deferred background work was not released after compaction")
	}
	if resumed.pendingCompactResume {
		t.Fatal("deferred resume was not consumed")
	}
}

// TestCompactionRefreshesContextGauge pins the sidebar Context gauge after a
// compaction. The agent clears its provider reading and records the spliced
// transcript's estimate, so the gauge must report that estimate rather than the
// stale pre-compaction m.lastInputTokens, and the compaction must push the
// refreshed snapshot to the status store without waiting for the next message.
func TestCompactionRefreshesContextGauge(t *testing.T) {
	m := model{
		viewport:        fastviewport.New(80, 20),
		styles:          ApplyThemeColors("tokyonight"),
		agent:           newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		rcBridge:        &server.RCBridge{SessionID: "gauge-test"},
		lastInputTokens: 987654,
		messages: []message{
			{role: roleUser, text: "one"}, {role: roleAssistant, text: "two"},
			{role: roleUser, text: "three"}, {role: roleAssistant, text: "four"},
		},
	}

	snapshot, uiIdx := m.buildAgentMessagesSnapshot()
	result, enabled := m.agent.Compact(snapshot)
	if !enabled || !result.OK {
		t.Fatalf("expected a compactable result, enabled=%v result=%+v", enabled, result)
	}
	m.pendingCompactUIIdx = uiIdx
	m.skipCompactPreflight = true
	updated, _ := m.Update(compactFinishedMsg{result: result})
	got := updated.(model)

	want := int(got.agent.CompactedContextTokens())
	if want <= 0 {
		t.Fatalf("CompactedContextTokens = %d, want > 0 after compaction", want)
	}
	if want >= 987654 {
		t.Fatalf("CompactedContextTokens = %d, want below the seeded pre-compaction reading 987654", want)
	}
	if snap := got.buildTUIStatusSnapshot(); snap.ContextCurrentTokens != want {
		t.Fatalf("context gauge = %d, want post-compaction estimate %d (stale pre-compaction reading is 987654)", snap.ContextCurrentTokens, want)
	}
	if pushed := got.rcBridge.TUIStatus(); pushed.ContextCurrentTokens != want {
		t.Fatalf("status store after compaction = %d, want %d: compaction must broadcast the refreshed snapshot", pushed.ContextCurrentTokens, want)
	}
}

// Reproduces the streaming->compacting race window: pendingCompactUIIdx is
// set synchronously the instant MaybeCompactAsync starts a compaction
// goroutine, but m.compacting only flips true later, when the async
// compactStartedMsg is processed by the Update loop. A message submitted via
// Enter in that gap must still be queued (like a message submitted while
// m.compacting is already true) instead of falling through to askAgent and
// racing the in-flight compaction.
func TestEnterDuringPendingCompactApplyIsQueued(t *testing.T) {
	m := newTestModel()
	m.ready = true
	upd, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = upd.(model)

	m.agent = newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil)
	m.streaming = false
	m.compacting = false                       // not yet flipped by compactStartedMsg
	m.pendingCompactUIIdx = []int{-1, 0, 1, 2} // set synchronously at compaction start
	m.input.SetValue("next task")

	next, cmd := m.handleChatKeys(tea.KeyPressMsg{Code: tea.KeyEnter}, nil, nil)
	got := next.(model)

	if len(got.queuedItems) != 1 {
		t.Fatalf("expected input submitted during the pending-compact race window to be queued, "+
			"got queuedItems=%d (cmd=%v)", len(got.queuedItems), cmd)
	}
	if got.queuedItems[0].kind != queueItemCompactInput {
		t.Fatalf("expected queueItemCompactInput, got kind=%v", got.queuedItems[0].kind)
	}
	if got.input.Value() != "" {
		t.Fatalf("input should be reset after queueing, got %q", got.input.Value())
	}
}

// A turn that ends with a provider error (e.g. a context-length rejection
// after a runaway completion pushed the prompt past the window) is exactly
// when compaction is needed most. The stream-done handler used to skip the
// compaction check whenever msg.err != nil, so every retry re-sent the same
// oversized prompt until the user ran /compact by hand.
func TestStreamDoneWithProviderErrorStillTriggersCompaction(t *testing.T) {
	m := model{
		viewport:          fastviewport.New(80, 20),
		styles:            ApplyThemeColors("tokyonight"),
		agent:             newTestAgent(fakeCompactSummaryClient{}, nil, compactCfg(), nil),
		streaming:         true,
		recapModelEnabled: true,
		messages: []message{
			{role: roleUser, text: "one"}, {role: roleAssistant, text: "two"},
			{role: roleUser, text: "three"}, {role: roleAssistant, text: "four"},
		},
	}

	err := errors.New("novita-ai returned 400: This model's maximum context length is 262144 tokens")
	updated, _ := m.Update(streamDoneMsg{err: err})
	got := updated.(model)
	if !got.pendingCompactResume || len(got.pendingCompactUIIdx) == 0 {
		t.Fatal("expected compaction to start after a provider error")
	}
	last := got.messages[len(got.messages)-1]
	if !last.skipLLM || !strings.Contains(last.text, "maximum context length") {
		t.Fatalf("error should still be rendered as a skipLLM transcript message, got %+v", last)
	}

	// A user cancel is not an error the model can compact its way out of.
	m.pendingCompactUIIdx = nil
	m.pendingCompactResume = false
	m.streaming = true
	updated, _ = m.Update(streamDoneMsg{err: context.Canceled})
	got = updated.(model)
	if got.pendingCompactResume || len(got.pendingCompactUIIdx) != 0 {
		t.Fatal("cancel must not start a compaction")
	}
}
