package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
)

// newRunsHandler builds a Handler with one session whose agent owns a "worker"
// run that has a nested "helper" sub-agent run.
func newRunsHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	a := agent.NewAgent(nil, nil, nil, nil)
	worker := a.Runs().New("worker")

	// Sub-agents always have a real client in production; give the test one so
	// ModelLabel() (which reads Sub.Client().GetModel()) behaves realistically.
	sub := agent.NewAgent(&agent.GenericClient{Model: "test-model"}, nil, nil, nil)
	sub.Runs().New("helper")
	worker.Sub = sub

	h := NewHandler()
	sessionID := testSessionID(t)
	h.agents[sessionID] = &agentSession{agent: a}
	return h, sessionID
}

func TestHandleListRunsReturnsNestedTree(t *testing.T) {
	h, sessionID := newRunsHandler(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/agents/runs?session="+sessionID, nil)
	h.HandleListRuns(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var runs []agentRunDTO
	if err := json.Unmarshal(w.Body.Bytes(), &runs); err != nil {
		t.Fatalf("decode runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected 1 top-level run, got %d", len(runs))
	}
	if runs[0].Name != "worker" || runs[0].Status != "running" {
		t.Fatalf("unexpected top run: %+v", runs[0])
	}
	if len(runs[0].Children) != 1 || runs[0].Children[0].Name != "helper" {
		t.Fatalf("expected nested helper child, got %+v", runs[0].Children)
	}
}

func TestHandleListRunsEmptyWhenNoSession(t *testing.T) {
	h := NewHandler()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/agents/runs", nil)
	h.HandleListRuns(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	// Must be an empty JSON array, never null, so the web can map over it.
	if got := strings.TrimSpace(w.Body.String()); got != "[]" {
		t.Fatalf("expected empty array for unknown session, got %q", got)
	}
}

func TestHandleListRunsScopesRCBridgeToItsSession(t *testing.T) {
	h, sessionID := newRunsHandler(t)

	rcAgent := agent.NewAgent(nil, nil, nil, nil)
	rcAgent.Runs().New("rc-worker")
	bridge := &RCBridge{SessionID: "rc-session"}
	bridge.SetAgent(rcAgent)
	h.rc = bridge

	for _, tc := range []struct {
		name       string
		query      string
		wantRun    string
		wantLength int
	}{
		{name: "bridge session", query: "rc-session", wantRun: "rc-worker", wantLength: 1},
		{name: "server session", query: sessionID, wantRun: "worker", wantLength: 1},
		{name: "unknown session", query: "missing", wantLength: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/api/agents/runs?session="+tc.query, nil)
			h.HandleListRuns(w, r)

			var runs []agentRunDTO
			if err := json.Unmarshal(w.Body.Bytes(), &runs); err != nil {
				t.Fatalf("decode runs: %v", err)
			}
			if len(runs) != tc.wantLength {
				t.Fatalf("got %d runs, want %d: %+v", len(runs), tc.wantLength, runs)
			}
			if tc.wantRun != "" && runs[0].Name != tc.wantRun {
				t.Fatalf("got run %q, want %q", runs[0].Name, tc.wantRun)
			}
		})
	}
}

func TestHandleRunsStreamEmitsInitialFrame(t *testing.T) {
	h, sessionID := newRunsHandler(t)

	ctx, cancel := context.WithCancel(context.Background())
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/agents/runs/stream?session="+sessionID, nil).WithContext(ctx)

	done := make(chan struct{})
	go func() {
		h.HandleRunsStream(w, r)
		close(done)
	}()

	// Give the handler time to write the initial snapshot, then close it.
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream handler did not return after context cancel")
	}

	body := w.Body.String()
	if !strings.Contains(body, "event: runs") {
		t.Fatalf("expected an initial runs frame, got: %q", body)
	}
	if !strings.Contains(body, "\"name\":\"worker\"") {
		t.Fatalf("expected worker run in stream frame, got: %q", body)
	}
}

// The web agent card renders run messages through the chat transcript's own
// components, which group a tool call with its result by id and show reasoning.
func TestRunMessagesDTOKeepsEmptyToolResultWithCallID(t *testing.T) {
	call := agent.ToolCall{ID: "call_empty"}
	call.Function.Name = "bash"
	call.Function.Arguments = `{"command":"true"}`

	msgs := runMessagesDTO([]agent.Message{
		{Role: "assistant", ToolCalls: []agent.ToolCall{call}},
		// A tool that legitimately returns "" must still answer its call.
		{Role: "tool", ToolID: "call_empty", Content: ""},
		// An empty non-tool entry stays dropped.
		{Role: "assistant", Content: ""},
	})

	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages (empty tool result kept, empty assistant dropped), got %d: %+v", len(msgs), msgs)
	}
	if msgs[1].Role != "tool" || msgs[1].ToolID != "call_empty" {
		t.Fatalf("empty tool result lost its call id: %+v", msgs[1])
	}
}

func TestRunMessagesDTOCarriesToolCallIDAndKeepsReasoningOnlyEntries(t *testing.T) {
	call := agent.ToolCall{ID: "call_1"}
	call.Function.Name = "bash"
	call.Function.Arguments = `{"command":"ls"}`

	msgs := runMessagesDTO([]agent.Message{
		{Role: "assistant", ReasoningContent: "thinking only"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{call}},
		{Role: "tool", ToolID: "call_1", Content: "file.go"},
		// Empty entries stay dropped.
		{Role: "assistant", Content: ""},
	})

	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages (reasoning-only kept, empty dropped), got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].ReasoningContent != "thinking only" {
		t.Fatalf("reasoning-only entry lost: %+v", msgs[0])
	}
	if len(msgs[1].ToolCalls) != 1 || msgs[1].ToolCalls[0].ID != "call_1" {
		t.Fatalf("tool call id not carried: %+v", msgs[1].ToolCalls)
	}
	if msgs[2].ToolID != "call_1" {
		t.Fatalf("tool message lost its call id: %+v", msgs[2])
	}
}
