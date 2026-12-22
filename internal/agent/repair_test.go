package agent

import (
	"strings"
	"testing"
)

func TestRepairToolCallSequence_InsertsStub(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []ToolCall{
			{ID: "a"}, {ID: "b"},
		}},
		{Role: "tool", ToolID: "a", Content: "ok"},
		{Role: "user", Content: "next"},
	}
	out := repairToolCallSequence(msgs)
	if len(out) != 5 {
		t.Fatalf("want 5 messages, got %d", len(out))
	}
	foundB := false
	for _, m := range out {
		if m.Role == "tool" && m.ToolID == "b" {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("expected stub tool result for id=b, got %+v", out)
	}
}

func TestRepairToolCallSequence_NoOpWhenComplete(t *testing.T) {
	msgs := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "a"}}},
		{Role: "tool", ToolID: "a", Content: "ok"},
	}
	out := repairToolCallSequence(msgs)
	if len(out) != 2 {
		t.Fatalf("want 2 messages, got %d", len(out))
	}
}

func TestRepairToolCallSequence_ReordersInterleavedSystemBeforeToolResult(t *testing.T) {
	msgs := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "task-1"}}},
		{Role: "system", Content: "[Background agent agent-1 done]"},
		{Role: "tool", ToolID: "task-1", Content: "subagent result"},
		{Role: "user", Content: "continue"},
	}
	out := repairToolCallSequence(msgs)
	if len(out) != 4 {
		t.Fatalf("want 4 messages, got %d", len(out))
	}
	if out[0].Role != "assistant" {
		t.Fatalf("want assistant first, got %q", out[0].Role)
	}
	if out[1].Role != "tool" || out[1].ToolID != "task-1" {
		t.Fatalf("want tool result immediately after assistant, got role=%q tool=%q", out[1].Role, out[1].ToolID)
	}
	if out[2].Role != "system" {
		t.Fatalf("want background system note preserved after tool result, got %q", out[2].Role)
	}
}

func TestRepairToolCallSequence_DowngradesStrayToolResult(t *testing.T) {
	msgs := []Message{{Role: "tool", ToolID: "lost-call", Content: "orphan output"}}
	out := repairToolCallSequence(msgs)
	if len(out) != 1 {
		t.Fatalf("want 1 message, got %d", len(out))
	}
	if out[0].Role != "system" {
		t.Fatalf("want stray tool downgraded to system note, got %q", out[0].Role)
	}
	if out[0].Content == "orphan output" {
		t.Fatalf("want downgraded note content, got raw tool output only")
	}
}

// TestRepairToolCallSequence_RoutesNotesToDebugSink guards the fix for the TUI
// "hairwire" overlap: the repair path used to fmt.Fprintf raw to os.Stderr,
// which painted directly onto the bubbletea alt-screen and corrupted the frame.
// Repair notes must flow through the DebugAppend sink the TUI installs.
func TestRepairToolCallSequence_RoutesNotesToDebugSink(t *testing.T) {
	prev := DebugAppend
	t.Cleanup(func() { DebugAppend = prev })

	var captured []string
	DebugAppend = func(kind, msg string) { captured = append(captured, msg) }

	msgs := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "missing"}}},
		{Role: "user", Content: "next"},
		{Role: "tool", ToolID: "stray", Content: "orphan output"},
	}
	repairToolCallSequence(msgs)

	var sawSynthesise, sawDowngrade bool
	for _, m := range captured {
		if strings.Contains(m, "synthesising missing tool result for tool_call_id=missing") {
			sawSynthesise = true
		}
		if strings.Contains(m, "downgrading stray tool result for tool_call_id=stray") {
			sawDowngrade = true
		}
	}
	if !sawSynthesise {
		t.Fatalf("expected synthesise note routed to debug sink, got %v", captured)
	}
	if !sawDowngrade {
		t.Fatalf("expected downgrade note routed to debug sink, got %v", captured)
	}
}

func TestRepairToolCallSequence_DoesNotPullToolResultAcrossUserTurn(t *testing.T) {
	call := ToolCall{ID: "task-1"}
	call.Function.Name = "bash"
	msgs := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{call}},
		{Role: "user", Content: "continue without waiting"},
		{Role: "tool", ToolID: "task-1", Content: "late result"},
	}
	out := repairToolCallSequence(msgs)
	if len(out) != 4 {
		t.Fatalf("want 4 messages, got %d", len(out))
	}
	if out[0].Role != "assistant" {
		t.Fatalf("want assistant first, got %q", out[0].Role)
	}
	if out[1].Role != "tool" || out[1].ToolID != "task-1" {
		t.Fatalf("want synthesized tool result immediately after assistant, got role=%q tool=%q", out[1].Role, out[1].ToolID)
	}
	if out[2].Role != "user" {
		t.Fatalf("want user turn preserved before late tool result note, got %q", out[2].Role)
	}
	if out[3].Role != "system" || !strings.Contains(out[3].Content, "late result") {
		t.Fatalf("want late tool result downgraded to system note, got %#v", out[3])
	}
}

func duplicateCall(id string) ToolCall {
	call := ToolCall{ID: id, Type: "function"}
	call.Function.Name = "write"
	call.Function.Arguments = `{"path":"/tmp/x"}`
	return call
}

// TestRepairToolCallSequence_KeepsReusedIDOnADifferentMessage guards against
// providers that reuse an ID across turns: a later call with the same ID but
// different arguments is a real call, kept with a fresh unique ID and its
// result remapped so the payload never repeats an ID.
func TestRepairToolCallSequence_KeepsReusedIDOnADifferentMessage(t *testing.T) {
	second := duplicateCall("call_reused")
	second.Function.Arguments = `{"path":"/tmp/y"}`
	msgs := []Message{
		{Role: "user", Content: "one"},
		duplicateAssistantCall("call_reused", "first reply"),
		{Role: "tool", ToolID: "call_reused", Content: "first result"},
		{Role: "user", Content: "two"},
		{Role: "assistant", Content: "second reply", ToolCalls: []ToolCall{second}},
		{Role: "tool", ToolID: "call_reused", Content: "second result"},
	}
	assertUniquePairingPayload(t, msgs, 2, []string{"first result", "second result"})
}

func assertUniquePairingPayload(t *testing.T, msgs []Message, wantCalls int, wantResultContents []string) {
	t.Helper()
	c := &GenericClient{Provider: "opencode-go", Model: "deepseek-v4-flash"}
	payload, err := c.convertToOpenAIMessages(msgs)
	if err != nil {
		t.Fatalf("convertToOpenAIMessages: %v", err)
	}
	callIDs := map[string]int{}
	resultIDs := map[string]int{}
	resultContents := map[string]bool{}
	for _, raw := range payload {
		switch raw["role"] {
		case "assistant":
			calls, _ := raw["tool_calls"].([]map[string]interface{})
			for _, call := range calls {
				id, _ := call["id"].(string)
				callIDs[id]++
			}
		case "tool":
			id, _ := raw["tool_call_id"].(string)
			resultIDs[id]++
			content, _ := raw["content"].(string)
			resultContents[content] = true
		}
	}
	total := 0
	for id, n := range callIDs {
		total += n
		if n != 1 {
			t.Fatalf("tool call ID %q appears %d times in payload", id, n)
		}
		if resultIDs[id] != 1 {
			t.Fatalf("tool call ID %q has %d results in payload", id, resultIDs[id])
		}
	}
	if total != wantCalls {
		t.Fatalf("want %d unique tool calls, got %d (%v)", wantCalls, total, callIDs)
	}
	for _, want := range wantResultContents {
		if !resultContents[want] {
			t.Fatalf("missing real tool result %q in payload", want)
		}
	}
}

// TestRepairToolCallSequence_RepeatedIDAfterResultIsRekeyed covers a model
// that reuses the same call ID and arguments across turns: both pairs survive
// and the second gets a fresh ID rather than repeating the old one.
func TestRepairToolCallSequence_RepeatedIDAfterResultIsRekeyed(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "one"},
		duplicateAssistantCall("call_keep", "same text"),
		{Role: "tool", ToolID: "call_keep", Content: "result one"},
		{Role: "user", Content: "two"},
		duplicateAssistantCall("call_keep", "same text"),
		{Role: "tool", ToolID: "call_keep", Content: "result two"},
	}
	assertUniquePairingPayload(t, msgs, 2, []string{"result one", "result two"})
}

// TestRepairToolCallSequence_DropsThreeIdenticalAssistantRows keeps one call
// and its result when the same assistant row was persisted three times.
func TestRepairToolCallSequence_DropsThreeIdenticalAssistantRows(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "continue"},
		duplicateAssistantCall("call_triple", "Continuing"),
		duplicateAssistantCall("call_triple", "Continuing"),
		duplicateAssistantCall("call_triple", "Continuing"),
		{Role: "tool", ToolID: "call_triple", Content: "ok"},
	}
	assertUniquePairingPayload(t, msgs, 1, []string{"ok"})
}

// TestRepairToolCallSequence_DropsOnlyDuplicateCallsInOneMessage keeps the
// unique call of a message that repeats only one of its calls.
func TestRepairToolCallSequence_DropsOnlyDuplicateCallsInOneMessage(t *testing.T) {
	first := duplicateAssistantCall("call_one", "step")
	second := duplicateAssistantCall("call_one", "step")
	second.ToolCalls = append(second.ToolCalls, duplicateCall("call_two"))
	msgs := []Message{
		{Role: "user", Content: "go"},
		first,
		second,
		{Role: "tool", ToolID: "call_one", Content: "one"},
		{Role: "tool", ToolID: "call_two", Content: "two"},
	}
	assertUniquePairingPayload(t, msgs, 2, []string{"two"})
}

// TestRepairToolCallSequence_DropsDuplicateCopyOfReusedIDMessage covers a
// reused ID whose message was then stored twice: the duplicate copy is dropped
// and the kept pair gets a fresh ID with its result.
func TestRepairToolCallSequence_DropsDuplicateCopyOfReusedIDMessage(t *testing.T) {
	second := duplicateCall("call_copy")
	second.Function.Arguments = `{"path":"/tmp/y"}`
	secondMsg := Message{Role: "assistant", Content: "two", ToolCalls: []ToolCall{second}}
	msgs := []Message{
		{Role: "user", Content: "one"},
		duplicateAssistantCall("call_copy", "one"),
		{Role: "tool", ToolID: "call_copy", Content: "result one"},
		{Role: "user", Content: "two"},
		secondMsg,
		secondMsg,
		{Role: "tool", ToolID: "call_copy", Content: "result two"},
	}
	assertUniquePairingPayload(t, msgs, 2, []string{"result one", "result two"})
}

// TestRepairToolCallSequence_GoogleStepsDropDuplicateAssistantRows ensures the
// Google converter also repairs duplicate persisted assistant rows.
func TestRepairToolCallSequence_GoogleStepsDropDuplicateAssistantRows(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "continue"},
		duplicateAssistantCall("call_google", "Continuing"),
		duplicateAssistantCall("call_google", "Continuing"),
		{Role: "tool", ToolID: "call_google", Content: "ok"},
	}
	c := &GenericClient{Provider: "google", Model: "gemini-test"}
	steps, err := c.convertToGoogleSteps(msgs)
	if err != nil {
		t.Fatalf("convertToGoogleSteps: %v", err)
	}
	calls, results := 0, 0
	for _, step := range steps {
		switch step["type"] {
		case "function_call":
			calls++
		case "function_result":
			results++
		}
	}
	if calls != 1 || results != 1 {
		t.Fatalf("want one function_call and one function_result, got calls=%d results=%d", calls, results)
	}
}

// duplicateAssistantCall builds the one-call assistant message used by the
// duplicate tool-call ID repair tests.
func duplicateAssistantCall(id, content string) Message {
	return Message{Role: "assistant", Content: content, ToolCalls: []ToolCall{duplicateCall(id)}}
}

// TestRepairToolCallSequence_DuplicateAssistantRowsKeepsUniquePayload pins the
// opencode-go 400 "duplicate tool call ID": a duplicate persisted assistant row
// put the same tool_call ID in the outgoing payload twice. The repair must
// emit unique IDs and keep exactly one tool result per call.
func TestRepairToolCallSequence_DuplicateAssistantRowsKeepsUniquePayload(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "continue"},
		duplicateAssistantCall("call_dup", "Continuing"),
		duplicateAssistantCall("call_dup", "Continuing"),
		{Role: "tool", ToolID: "call_dup", Content: "ok"},
		{Role: "user", Content: "next"},
	}
	repaired := repairToolCallSequence(msgs)
	callCounts := map[string]int{}
	resultCounts := map[string]int{}
	for _, m := range repaired {
		for _, tc := range m.ToolCalls {
			callCounts[tc.ID]++
		}
		if m.Role == "tool" {
			resultCounts[m.ToolID]++
		}
	}
	if callCounts["call_dup"] != 1 || resultCounts["call_dup"] != 1 {
		t.Fatalf("want one call and one result for call_dup, got calls=%v results=%v", callCounts, resultCounts)
	}

	c := &GenericClient{Provider: "opencode-go", Model: "deepseek-v4-flash"}
	payload, err := c.convertToOpenAIMessages(msgs)
	if err != nil {
		t.Fatalf("convertToOpenAIMessages: %v", err)
	}
	payloadCalls := map[string]int{}
	payloadResults := map[string]int{}
	for _, raw := range payload {
		switch raw["role"] {
		case "assistant":
			calls, _ := raw["tool_calls"].([]map[string]interface{})
			for _, call := range calls {
				id, _ := call["id"].(string)
				payloadCalls[id]++
			}
		case "tool":
			id, _ := raw["tool_call_id"].(string)
			payloadResults[id]++
		}
	}
	if payloadCalls["call_dup"] != 1 || payloadResults["call_dup"] != 1 {
		t.Fatalf("payload must carry unique tool_call ID and one result, got calls=%v results=%v", payloadCalls, payloadResults)
	}
}

// TestRepairToolCallSequence_DuplicateIDWithinOneAssistantMessage covers two
// tool_calls sharing an ID inside a single assistant message: the payload must
// keep one of them with its single tool result.
func TestRepairToolCallSequence_DuplicateIDWithinOneAssistantMessage(t *testing.T) {
	a := duplicateAssistantCall("call_same", "Doing it")
	a.ToolCalls = append(a.ToolCalls, duplicateCall("call_same"))
	msgs := []Message{
		{Role: "user", Content: "go"},
		a,
		{Role: "tool", ToolID: "call_same", Content: "ok"},
	}
	c := &GenericClient{Provider: "opencode-go", Model: "deepseek-v4-flash"}
	payload, err := c.convertToOpenAIMessages(msgs)
	if err != nil {
		t.Fatalf("convertToOpenAIMessages: %v", err)
	}
	calls, results := 0, 0
	for _, raw := range payload {
		if tc, _ := raw["tool_calls"].([]map[string]interface{}); len(tc) > 0 {
			for _, call := range tc {
				if call["id"] == "call_same" {
					calls++
				}
			}
		}
		if raw["role"] == "tool" && raw["tool_call_id"] == "call_same" {
			results++
		}
	}
	if calls != 1 || results != 1 {
		t.Fatalf("want one call and one result for call_same, got calls=%d results=%d", calls, results)
	}
}
