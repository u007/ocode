package agent

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// scriptedSideQueryClient returns a fixed sequence of responses: first a tool
// call (so the loop exercises tool execution), then plain text answers. It
// also records every received message so tests can assert the main agent's
// client was never touched.
type scriptedSideQueryClient struct {
	responses []*Message
	idx       int
	seen      [][]Message
}

func (c *scriptedSideQueryClient) Chat(messages []Message, tools []map[string]interface{}) (*Message, error) {
	c.seen = append(c.seen, append([]Message(nil), messages...))
	if c.idx >= len(c.responses) {
		return &Message{Role: "assistant", Content: "final"}, nil
	}
	r := c.responses[c.idx]
	c.idx++
	return r, nil
}

func (c *scriptedSideQueryClient) GetProvider() string { return "mock" }
func (c *scriptedSideQueryClient) GetModel() string    { return "mock-model" }

// TestAskLoopAsyncRunsIndependentToolCallLoop verifies the /btw side-query
// runs a REAL agent loop: a tool call is dispatched and executed, then the
// follow-up answer is concatenated and delivered — not a one-shot completion.
func TestAskLoopAsyncRunsIndependentToolCallLoop(t *testing.T) {
	var calls int32
	tc := ToolCall{ID: "call-1", Type: "function"}
	tc.Function.Name = "count"
	tc.Function.Arguments = `{}`
	childClient := &scriptedSideQueryClient{responses: []*Message{
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
	}}
	mainClient := &scriptedSideQueryClient{}

	main := newTestAgent(mainClient, []tool.Tool{countingTool{calls: &calls}}, nil, nil)
	// The count tool is ASK-level by default in normal mode; a side query
	// cannot show a permission dialog, so the loop needs an explicit allow
	// (mirrors auto-permission allowing read-only tools in the real flow).
	main.permissions.SetRule("count", PermissionAllow)

	var gotText string
	var gotErr error
	done := make(chan struct{})
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "run count twice"}},
		AskLoopOptions{
			Client:   childClient, // isolated from the main client
			Tools:    []tool.Tool{countingTool{calls: &calls}},
			MaxSteps: 8,
		},
		func(content string, err error) {
			gotText, gotErr = content, err
			close(done)
		},
	)
	defer cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("AskLoopAsync did not deliver a result")
	}
	if gotErr != nil {
		t.Fatalf("err = %v", gotErr)
	}
	if !strings.Contains(gotText, "final") {
		t.Fatalf("answer = %q, want the follow-up assistant text", gotText)
	}
	// The tool loop actually executed the tool call.
	if atomic.LoadInt32(&calls) == 0 {
		t.Fatal("tool call was never executed — the loop did not run")
	}
	// The main agent's client saw nothing: the side query ran on its own
	// client and its own message list.
	if len(mainClient.seen) != 0 {
		t.Fatalf("main client received %d chats, want 0 (side query must be isolated)", len(mainClient.seen))
	}
}

// TestAskLoopAsyncCancellation verifies cancel() stops the loop promptly and
// the result callback still fires (with whatever was produced before cancel).
func TestAskLoopAsyncCancellation(t *testing.T) {
	mkCall := func() ToolCall {
		tc := ToolCall{ID: "c1", Type: "function"}
		tc.Function.Name = "count"
		tc.Function.Arguments = `{}`
		return tc
	}
	client := &blockingToolCallClient{
		started: make(chan struct{}),
		release: make(chan struct{}),
		resp:    &Message{Role: "assistant", ToolCalls: []ToolCall{mkCall()}},
	}
	var calls int32
	main := newTestAgent(&MockClient{}, []tool.Tool{countingTool{calls: &calls}}, nil, nil)
	main.permissions.SetRule("count", PermissionAllow)

	done := make(chan struct{})
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "go"}},
		AskLoopOptions{Client: client, Tools: []tool.Tool{countingTool{calls: &calls}}},
		func(content string, err error) { close(done) },
	)

	<-client.started
	cancel() // must interrupt the loop, not hang
	close(client.release)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("AskLoopAsync did not return after cancel")
	}
}

// TestAskLoopAsyncPanicRecovered verifies a panicking client is recovered in
// the goroutine and surfaced as an error through onResult (no deadlock).
func TestAskLoopAsyncPanicRecovered(t *testing.T) {
	main := newTestAgent(&MockClient{}, nil, nil, nil)
	done := make(chan struct{})
	var gotErr error
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "boom"}},
		AskLoopOptions{Client: &panicClient{}},
		func(content string, err error) { gotErr = err; close(done) },
	)
	defer cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("AskLoopAsync hung on panic")
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "panic") {
		t.Fatalf("err = %v, want panic error", gotErr)
	}
}

// TestAskLoopAsyncPermissionAskDeniedNonBlocking verifies a tool call whose
// permission decision is ASK is denied by the child's non-blocking deny
// callback — the loop continues to the next step instead of pausing on a
// sentinel the popup cannot answer.
func TestAskLoopAsyncPermissionAskDeniedNonBlocking(t *testing.T) {
	tc := ToolCall{ID: "c1", Type: "function"}
	tc.Function.Name = "count"
	tc.Function.Arguments = `{}`
	// First chat asks for the ASK-level tool; second chat is the follow-up.
	childClient := &scriptedSideQueryClient{responses: []*Message{
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
	}}
	var calls int32
	main := newTestAgent(&MockClient{}, []tool.Tool{countingTool{calls: &calls}}, nil, nil)
	// Make the count tool ASK-level so Decide returns PermissionAsk.
	main.permissions.SetRule("count", PermissionAsk)

	var gotText string
	var gotErr error
	done := make(chan struct{})
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "use count"}},
		AskLoopOptions{Client: childClient, Tools: []tool.Tool{countingTool{calls: &calls}}},
		func(content string, err error) { gotText, gotErr = content, err; close(done) },
	)
	defer cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("AskLoopAsync hung on a permission ask — deny must be non-blocking")
	}
	if gotErr != nil {
		t.Fatalf("err = %v", gotErr)
	}
	if !strings.Contains(gotText, "final") {
		t.Fatalf("answer = %q, want the follow-up text after a denied tool call", gotText)
	}
	// The denied tool must not have executed.
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("denied tool executed %d times, want 0", atomic.LoadInt32(&calls))
	}
}

// TestAskLoopAsyncStreamsActivity verifies OnMessage (tool activity) fires
// during the loop. (OnDelta is only exercisable through a *GenericClient,
// which mocks do not implement; the TUI side covers live delta rendering.)
func TestAskLoopAsyncStreamsActivity(t *testing.T) {
	tc := ToolCall{ID: "c1", Type: "function"}
	tc.Function.Name = "count"
	tc.Function.Arguments = `{}`
	childClient := &scriptedSideQueryClient{responses: []*Message{
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
	}}
	var calls int32
	main := newTestAgent(&MockClient{}, []tool.Tool{countingTool{calls: &calls}}, nil, nil)
	main.permissions.SetRule("count", PermissionAllow)

	var activityMsgs int
	done := make(chan struct{})
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "run"}},
		AskLoopOptions{
			Client: childClient,
			Tools:  []tool.Tool{countingTool{calls: &calls}},
			OnMessage: func(am Message) {
				if am.Role == "assistant" && len(am.ToolCalls) > 0 {
					activityMsgs++
				}
			},
		},
		func(content string, err error) { close(done) },
	)
	defer cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	if activityMsgs == 0 {
		t.Fatal("OnMessage never fired for a tool-call assistant message")
	}
}

// TestAskLoopAsyncMaxStepsTerminates verifies the step cap ends a runaway
// loop instead of running forever.
func TestAskLoopAsyncMaxStepsTerminates(t *testing.T) {
	tc := ToolCall{ID: "c1", Type: "function"}
	tc.Function.Name = "count"
	tc.Function.Arguments = `{}`
	// Every response requests count again — an infinite tool loop.
	childClient := &scriptedSideQueryClient{responses: []*Message{
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
		{Role: "assistant", ToolCalls: []ToolCall{tc}},
	}}
	var calls int32
	main := newTestAgent(&MockClient{}, []tool.Tool{countingTool{calls: &calls}}, nil, nil)
	main.permissions.SetRule("count", PermissionAllow)

	done := make(chan struct{})
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "loop"}},
		AskLoopOptions{Client: childClient, Tools: []tool.Tool{countingTool{calls: &calls}}, MaxSteps: 3},
		func(content string, err error) { close(done) },
	)
	defer cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("step cap did not terminate the loop")
	}
}

// TestAskLoopAsyncExcludedToolsRemovedFromFinalMap verifies the advisor
// finding: NewAgent unconditionally registers the dispatch family (task,
// task_status, agent_status, task_cancel, wait) plus advisor/knowledge_lookup
// regardless of the Tools slice, so AskLoopOptions.ExcludedTools must delete
// them from the child's FINAL tool map — a slice filter alone is not enough.
func TestAskLoopAsyncExcludedToolsRemovedFromFinalMap(t *testing.T) {
	main := newTestAgent(&MockClient{}, nil, nil, nil)

	// Mirror the TUI: the builtin tool set is passed in (read/grep/glob/...),
	// and NewAgent unconditionally adds the dispatch family on top — which
	// ExcludedTools must then remove.
	builtins := tool.InitBuiltinTools(nil, nil, nil)
	child, err := main.newSideQueryAgent(AskLoopOptions{
		Client: &MockClient{Response: &Message{Role: "assistant", Content: "ok"}},
		Tools:  builtins,
		ExcludedTools: []string{
			"task", "task_status", "agent_status", "task_cancel", "wait",
			"advisor", "knowledge_lookup", "question",
		},
	})
	if err != nil {
		t.Fatalf("newSideQueryAgent err: %v", err)
	}
	defer child.shutdownTransient()

	// The model sees GetTools() (filtered by isToolAllowed) — the exclusion
	// must hold there, not just in the internal map.
	seen := map[string]bool{}
	for _, tt := range child.GetTools() {
		seen[tt.Name()] = true
	}
	for _, excluded := range []string{"task", "task_status", "agent_status", "task_cancel", "wait", "advisor", "knowledge_lookup", "question"} {
		if seen[excluded] {
			t.Errorf("side-query agent still exposes excluded tool %q", excluded)
		}
	}
	// And the internal map must not contain them either.
	for _, excluded := range []string{"task", "task_status", "agent_status", "task_cancel", "wait", "advisor", "knowledge_lookup", "question"} {
		if _, ok := child.tools[excluded]; ok {
			t.Errorf("side-query agent internal map still contains excluded tool %q", excluded)
		}
	}
	// The exploration core survives.
	for _, want := range []string{"read", "grep", "glob", "list", "bash", "webfetch"} {
		if _, ok := child.tools[want]; !ok {
			t.Errorf("side-query agent missing expected tool %q", want)
		}
	}
}

func TestAskLoopAsyncFreshClientFailureIsStartupError(t *testing.T) {
	// Provider "mock" is not keyed: NewClient returns nil for the derived
	// "mock/mock-model" id, so the fresh-client build fails fast.
	main := newTestAgent(&MockClient{}, nil, nil, nil)
	done := make(chan struct{})
	var gotErr error
	cancel := main.AskLoopAsync(
		[]Message{{Role: "user", Content: "hi"}},
		AskLoopOptions{}, // Client nil → fresh build path
		func(content string, err error) { gotErr = err; close(done) },
	)
	defer cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("no result")
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "side-query client") {
		t.Fatalf("err = %v, want a fresh-client build error", gotErr)
	}
}

// TestFormatSideQueryActivity pins the shared side-query activity formatter
// (the TUI popup and the web/desktop panel must render identical text).
// NOTE: ToolCall.Function is an anonymous struct (client.go), so it is set
// field-by-field rather than with a composite literal.
func TestFormatSideQueryActivity(t *testing.T) {
	m := Message{Role: "assistant"}
	m.ToolCalls = []ToolCall{{}}
	m.ToolCalls[0].Function.Name = "read"
	m.ToolCalls[0].Function.Arguments = `{"file":"a.go"}`
	if got := FormatSideQueryActivity(m); !strings.Contains(got, "→ read") {
		t.Fatalf("got %q", got)
	}
	if got := FormatSideQueryActivity(Message{Role: "assistant", Content: "hi"}); got != "" {
		t.Fatalf("want empty, got %q", got)
	}
	long := Message{Role: "assistant"}
	long.ToolCalls = []ToolCall{{}}
	long.ToolCalls[0].Function.Name = "bash"
	long.ToolCalls[0].Function.Arguments = strings.Repeat("x", 100)
	if got := FormatSideQueryActivity(long); !strings.HasSuffix(got, "...") {
		t.Fatalf("want truncated args, got %q", got)
	}
}

// TestBtwExcludedToolsComplete guards the shared side-query exclusion list
// against silent drift: every non-interactive tool must be named.
func TestBtwExcludedToolsComplete(t *testing.T) {
	want := []string{"question", "task", "task_status", "agent_status", "task_cancel", "wait", "todo_write", "todo_update", "plan_enter", "plan_exit", "discover_more", "knowledge_lookup", "advisor", "viewer_control", "ui_render", "ui_ask"}
	if len(BtwExcludedTools) != len(want) {
		t.Fatalf("len = %d, want %d", len(BtwExcludedTools), len(want))
	}
	have := map[string]bool{}
	for _, n := range BtwExcludedTools {
		have[n] = true
	}
	for _, n := range want {
		if !have[n] {
			t.Fatalf("BtwExcludedTools missing %q", n)
		}
	}
}

// TestSideQueryClientUsesAgentProfile guards the /btw 401 bug: the side query
// must build its client under the agent's own credential profile, not the
// process-global one NewClient falls back to.
func TestSideQueryClientUsesAgentProfile(t *testing.T) {
	var gotProfile, gotModel string
	prev := newClientWithProfileFn
	t.Cleanup(func() { newClientWithProfileFn = prev })
	newClientWithProfileFn = func(_ *config.Config, model, profile string) LLMClient {
		gotModel, gotProfile = model, profile
		return &MockClient{}
	}

	main := newTestAgent(&MockClient{}, nil, &config.Config{}, nil)
	main.SetProfile("work")
	child, err := main.newSideQueryAgent(AskLoopOptions{})
	if err != nil {
		t.Fatalf("newSideQueryAgent err: %v", err)
	}
	defer child.shutdownTransient()

	if gotProfile != "work" {
		t.Fatalf("side-query client profile = %q, want %q", gotProfile, "work")
	}
	if gotModel != "mock/mock-model" {
		t.Fatalf("side-query client model = %q, want the main client's model", gotModel)
	}
}

// TestAskLoopAsyncAllowedToolsIsFinalAllowlist: a peer's side query must end
// with exactly the allowlisted tools, even though NewAgent always registers
// the dispatch family and the caller passes the full builtin set (bash, write).
func TestAskLoopAsyncAllowedToolsIsFinalAllowlist(t *testing.T) {
	main := newTestAgent(&MockClient{}, nil, nil, nil)
	child, err := main.newSideQueryAgent(AskLoopOptions{
		Client:       &MockClient{Response: &Message{Role: "assistant", Content: "ok"}},
		Tools:        tool.InitBuiltinTools(nil, nil, nil),
		AllowedTools: PeerAskToolNames,
	})
	if err != nil {
		t.Fatalf("newSideQueryAgent err: %v", err)
	}
	defer child.shutdownTransient()
	allowed := map[string]bool{}
	for _, n := range PeerAskToolNames {
		allowed[n] = true
	}
	var names []string
	for name := range child.tools {
		names = append(names, name)
		if !allowed[name] {
			t.Errorf("peer side query keeps non-allowlisted tool %q", name)
		}
	}
	if len(names) == 0 {
		t.Fatal("allowlist removed every tool")
	}
}
