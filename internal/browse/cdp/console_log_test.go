package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// newHeadlessCaptureTarget returns a sinkless target on a stub Chrome, so the
// capture buffers are tested without any FrameSink attached.
func newHeadlessCaptureTarget(t *testing.T, key string) (*Target, *stubChrome) {
	t.Helper()
	m, stub := newHeadlessTestManager(t)
	tgt, _, err := m.EnsureHeadless(context.Background(), key)
	if err != nil {
		t.Fatalf("EnsureHeadless: %v", err)
	}
	return tgt, stub
}

// waitCaptured polls cond until it holds. Handler goroutines consume injected
// events asynchronously, so tests wait for each event to land before the next.
func waitCaptured(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// consoleTotal is every console entry the target has recorded, kept or dropped.
func consoleTotal(tgt *Target) int {
	entries, dropped := tgt.ConsoleEntries(consoleReadLimit)
	return len(entries) + dropped
}

// injectConsole sends one event and waits until the target has recorded it.
// Pacing keeps the cross-goroutine handler order deterministic.
func injectConsole(t *testing.T, tgt *Target, stub *stubChrome, method string, params map[string]any) {
	t.Helper()
	before := consoleTotal(tgt)
	stub.InjectEvent(tgt.sessionID, method, params)
	waitCaptured(t, method, func() bool { return consoleTotal(tgt) > before })
}

func consoleAPIParams(level string, ts float64, args ...map[string]any) map[string]any {
	list := make([]any, len(args))
	for i, a := range args {
		list[i] = a
	}
	return map[string]any{"type": level, "args": list, "timestamp": ts}
}

func stringArg(s string) map[string]any {
	return map[string]any{"type": "string", "value": s}
}

// withStackTrace gives params a stack trace whose top frame is at url:line:column,
// the way CDP reports the script that made a console call.
func withStackTrace(params map[string]any, url string, line, col int) map[string]any {
	params["stackTrace"] = map[string]any{"callFrames": []any{
		map[string]any{"url": url, "lineNumber": line, "columnNumber": col},
	}}
	return params
}

// TestConsoleAPIEntryRecordsCallingScriptLocation pins that a console API entry
// carries the top call frame's URL, line and column as its Location, and that an
// entry with no stack trace, or a frame with no URL, keeps an empty Location.
func TestConsoleAPIEntryRecordsCallingScriptLocation(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:console-origin")
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", withStackTrace(
		consoleAPIParams("log", 2000, stringArg("from app")), "http://localhost:5173/src/App.tsx", 12, 5))
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("log", 2001, stringArg("no stack")))
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", withStackTrace(
		consoleAPIParams("log", 2002, stringArg("no url")), "", 1, 1))

	entries, _ := tgt.ConsoleEntries(10)
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if got := entries[0].Location; got != "http://localhost:5173/src/App.tsx:12:5" {
		t.Fatalf("calling-script location = %q, want the frame's url:line:column", got)
	}
	if entries[0].Kind != "console" {
		t.Fatalf("kind = %q, want console", entries[0].Kind)
	}
	if entries[1].Location != "" || entries[2].Location != "" {
		t.Fatalf("locations without a frame URL = %q, %q, want empty", entries[1].Location, entries[2].Location)
	}
}

func TestConsoleEntriesRecordsCallsAndExceptionsWithoutSink(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:console")
	if tgt.sink != nil {
		t.Fatal("headless target has a FrameSink")
	}

	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("log", 1000,
		stringArg("hello"),
		map[string]any{"type": "number", "value": 42, "description": "42"},
	))
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("warning", 1001,
		map[string]any{"type": "undefined"},
	))
	injectConsole(t, tgt, stub, "Runtime.exceptionThrown", map[string]any{
		"timestamp": 1002.0,
		"exceptionDetails": map[string]any{
			"text":         "Uncaught",
			"exception":    map[string]any{"type": "object", "subtype": "error", "description": "Error: boom"},
			"url":          "https://example.com/app.js",
			"lineNumber":   7,
			"columnNumber": 3,
		},
	})

	entries, dropped := tgt.ConsoleEntries(10)
	if dropped != 0 {
		t.Fatalf("dropped = %d, want 0", dropped)
	}
	want := []ConsoleEntry{
		{TS: 1000, Level: "log", Kind: "console", Text: "hello 42"},
		{TS: 1001, Level: "warn", Kind: "console", Text: "undefined"},
		{TS: 1002, Level: "error", Kind: "exception", Text: "Error: boom", Location: "https://example.com/app.js:7:3"},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries =\n%+v\nwant\n%+v", entries, want)
	}
}

func TestConsoleEntriesReturnsNewestLimitedAndClamped(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:ring")
	total := consoleLogCapacity + 5
	for i := 0; i < total; i++ {
		injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("log", float64(i), stringArg(fmt.Sprintf("m%d", i))))
	}

	all, dropped := tgt.ConsoleEntries(consoleReadLimit)
	if dropped != 5 {
		t.Fatalf("dropped = %d, want 5", dropped)
	}
	if len(all) != consoleLogCapacity {
		t.Fatalf("len = %d, want %d", len(all), consoleLogCapacity)
	}
	if all[0].Text != "m5" || all[len(all)-1].Text != "m204" {
		t.Fatalf("ring ends = %q..%q, want m5..m204", all[0].Text, all[len(all)-1].Text)
	}

	last3, dropped := tgt.ConsoleEntries(3)
	if dropped != 5 || len(last3) != 3 {
		t.Fatalf("ConsoleEntries(3) = %d entries, dropped %d", len(last3), dropped)
	}
	for i, want := range []string{"m202", "m203", "m204"} {
		if last3[i].Text != want {
			t.Fatalf("last3[%d] = %q, want %q", i, last3[i].Text, want)
		}
	}

	if none, _ := tgt.ConsoleEntries(0); len(none) != 0 {
		t.Fatalf("ConsoleEntries(0) returned %d entries", len(none))
	}
	if none, _ := tgt.ConsoleEntries(-4); len(none) != 0 {
		t.Fatalf("ConsoleEntries(-4) returned %d entries", len(none))
	}
	if clamped, _ := tgt.ConsoleEntries(consoleReadLimit + 1000); len(clamped) != consoleLogCapacity {
		t.Fatalf("ConsoleEntries(over limit) returned %d entries, want %d", len(clamped), consoleLogCapacity)
	}
}

func TestConsoleLongMessageIsTruncatedWithFlag(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:long")
	// Multi-byte runes make a byte cut and a rune cut differ; the cap is in runes.
	long := strings.Repeat("é", consoleTextRunes+50)
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("log", 1, stringArg(long)))
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", consoleAPIParams("log", 2, stringArg("short")))

	entries, _ := tgt.ConsoleEntries(10)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if got := utf8.RuneCountInString(entries[0].Text); got != consoleTextRunes {
		t.Fatalf("truncated text runes = %d, want %d", got, consoleTextRunes)
	}
	if !utf8.ValidString(entries[0].Text) {
		t.Fatal("truncation split a rune")
	}
	if !entries[0].TextTruncated {
		t.Fatal("TextTruncated = false for a capped message")
	}
	if entries[1].Text != "short" || entries[1].TextTruncated {
		t.Fatalf("short entry = %+v, want untruncated", entries[1])
	}
}

func TestConsoleCaptureKeepsSinkForwarding(t *testing.T) {
	m, stub := newHeadlessTestManager(t)
	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:sinked", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	stub.InjectEvent(tgt.sessionID, "Runtime.consoleAPICalled", consoleAPIParams("error", 5, stringArg("to sink")))
	waitCaptured(t, "sink console", func() bool { return len(sink.getConsoles()) == 1 })

	if got := sink.getConsoles()[0]; got.Level != "error" || len(got.Args) != 1 || got.Args[0] != "to sink" {
		t.Fatalf("sink event = %+v", got)
	}
	entries, _ := tgt.ConsoleEntries(10)
	if len(entries) != 1 || entries[0].Text != "to sink" {
		t.Fatalf("recorded entries = %+v", entries)
	}
}

// TestConsoleLevelMapping pins the closed level set shared by
// Runtime.consoleAPICalled and Log.entryAdded: the five passthrough levels,
// warning→warn, verbose→debug, and everything else→log.
func TestConsoleLevelMapping(t *testing.T) {
	cases := map[string]string{
		"log":     "log",
		"info":    "info",
		"warn":    "warn",
		"error":   "error",
		"debug":   "debug",
		"warning": "warn",
		"verbose": "debug",
		"dir":     "log",
		"table":   "log",
		"trace":   "log",
		"assert":  "log",
		"":        "log",
		"unknown": "log",
	}
	for in, want := range cases {
		if got := consoleLevel(in); got != want {
			t.Errorf("consoleLevel(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestLogEntryRecordsAndForwards pins that a Log.entryAdded event (a
// browser-generated message) is recorded with its mapped level, kind "log",
// exact text and url:line location, and forwarded to the sink.
func TestLogEntryRecordsAndForwards(t *testing.T) {
	m, stub := newHeadlessTestManager(t)
	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:log-sinked", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	stub.InjectEvent(tgt.sessionID, "Log.entryAdded", map[string]any{
		"entry": map[string]any{
			"level":     "warning",
			"text":      "Refused to load the script",
			"source":    "security",
			"url":       "http://localhost:5173/page",
			"line":      42,
			"timestamp": 7001,
		},
	})
	waitCaptured(t, "sink log entry", func() bool { return len(sink.getConsoles()) == 1 })

	got := sink.getConsoles()[0]
	if got.Level != "warn" || len(got.Args) != 1 || got.Args[0] != "Refused to load the script" {
		t.Fatalf("sink event = %+v, want warn with the exact text", got)
	}
	entries, _ := tgt.ConsoleEntries(10)
	if len(entries) != 1 {
		t.Fatalf("recorded entries = %d, want 1", len(entries))
	}
	e := entries[0]
	if e.Kind != "log" || e.Level != "warn" || e.Text != "Refused to load the script" {
		t.Fatalf("recorded entry = %+v", e)
	}
	if e.Location != "http://localhost:5173/page:42" {
		t.Fatalf("location = %q, want url:line", e.Location)
	}
}

func TestConsoleTruncateRunesAndBytes(t *testing.T) {
	if got, cut := truncateRunes("aéb", 2); got != "aé" || !cut {
		t.Fatalf("truncateRunes = (%q, %v), want (aé, true)", got, cut)
	}
	if got, cut := truncateRunes("ab", 2); got != "ab" || cut {
		t.Fatalf("truncateRunes at exact length = (%q, %v)", got, cut)
	}
	// "é" is two bytes; a 5-byte cap must back up to the boundary at 4.
	if got, cut := truncateBytes(strings.Repeat("é", 5), 5); got != "éé" || !cut {
		t.Fatalf("truncateBytes = (%q, %v), want (éé, true)", got, cut)
	}
}

func TestBoundedRingWrapsCountsDropsAndClamps(t *testing.T) {
	var r boundedRing[int]
	for i := 0; i < 2; i++ {
		if _, evicted := r.push(i, 3); evicted {
			t.Fatalf("push %d evicted before the ring was full", i)
		}
	}
	if evicted, did := r.push(2, 3); did || evicted != 0 {
		t.Fatalf("push filling the ring = (%d, %v)", evicted, did)
	}
	if evicted, did := r.push(3, 3); !did || evicted != 0 {
		t.Fatalf("first overwrite = (%d, %v), want (0, true)", evicted, did)
	}
	r.push(4, 3)

	got, dropped := r.newest(10, 10)
	if !reflect.DeepEqual(got, []int{2, 3, 4}) || dropped != 2 {
		t.Fatalf("newest(10) = %v dropped %d, want [2 3 4] dropped 2", got, dropped)
	}
	if got, _ := r.newest(2, 10); !reflect.DeepEqual(got, []int{3, 4}) {
		t.Fatalf("newest(2) = %v, want [3 4]", got)
	}
	if got, _ := r.newest(10, 1); !reflect.DeepEqual(got, []int{4}) {
		t.Fatalf("newest with limit 1 = %v, want [4]", got)
	}
	if got, _ := r.newest(0, 10); len(got) != 0 {
		t.Fatalf("newest(0) = %v, want empty", got)
	}
	var empty boundedRing[int]
	if got, dropped := empty.newest(5, 5); len(got) != 0 || dropped != 0 {
		t.Fatalf("empty ring newest = %v dropped %d", got, dropped)
	}
}

// inContext names the execution context an event came from, the way CDP does on
// Runtime.consoleAPICalled and on exceptionDetails.
func inContext(params map[string]any, id int64) map[string]any {
	params["executionContextId"] = id
	return params
}

// TestConsoleEntryCarriesExecutionContextOrigin pins that a console entry and an
// exception take the security origin of the execution context they came from,
// as announced by Runtime.executionContextCreated, and that an entry from a
// context the target never saw has an empty Origin.
func TestConsoleEntryCarriesExecutionContextOrigin(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:console-origin-ctx")
	stub.InjectEvent(tgt.sessionID, "Runtime.executionContextCreated", map[string]any{
		"context": map[string]any{
			"id":      7,
			"origin":  "http://localhost:5173",
			"auxData": map[string]any{"frameId": "F7", "isDefault": true},
		},
	})
	waitFor(t, func() bool { _, ok := tgt.frameCtx.originOf(7); return ok })

	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", inContext(consoleAPIParams("log", 3000, stringArg("from page")), 7))
	injectConsole(t, tgt, stub, "Runtime.consoleAPICalled", inContext(consoleAPIParams("log", 3001, stringArg("unknown realm")), 99))
	injectConsole(t, tgt, stub, "Runtime.exceptionThrown", map[string]any{
		"timestamp": 3002.0,
		"exceptionDetails": map[string]any{
			"text":               "Uncaught",
			"executionContextId": 7,
		},
	})

	entries, _ := tgt.ConsoleEntries(10)
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].Origin != "http://localhost:5173" {
		t.Fatalf("console origin = %q, want the context's origin", entries[0].Origin)
	}
	if entries[1].Origin != "" {
		t.Fatalf("unknown-context origin = %q, want empty", entries[1].Origin)
	}
	if entries[2].Origin != "http://localhost:5173" {
		t.Fatalf("exception origin = %q, want the context's origin", entries[2].Origin)
	}
}

// TestConsoleEvalRunsInMainWorldAndFormatsValues pins the DevTools prompt
// evaluation: expression sent to the tab's main session with await/gesture
// flags, values formatted for display, and a script exception reported as
// error text rather than a transport failure.
func TestConsoleEvalRunsInMainWorldAndFormatsValues(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:console-eval")
	expr := "const a = 1;\na + 1"
	stub.SetResult("Runtime.evaluate", map[string]any{
		"result": map[string]any{"type": "number", "value": 2},
	})
	text, isError, err := tgt.ConsoleEval(context.Background(), expr)
	if err != nil || isError || text != "2" {
		t.Fatalf("ConsoleEval = (%q, %v, %v), want (2, false, nil)", text, isError, err)
	}
	calls := stub.CallsFor("Runtime.evaluate")
	if len(calls) == 0 {
		t.Fatal("no Runtime.evaluate call recorded")
	}
	last := calls[len(calls)-1]
	if last.SessionID != tgt.sessionID {
		t.Fatalf("sessionId = %q, want main session %q", last.SessionID, tgt.sessionID)
	}
	var params struct {
		Expression    string `json:"expression"`
		ReturnByValue bool   `json:"returnByValue"`
		AwaitPromise  bool   `json:"awaitPromise"`
		UserGesture   bool   `json:"userGesture"`
		ReplMode      bool   `json:"replMode"`
	}
	if err := json.Unmarshal(last.Params, &params); err != nil {
		t.Fatalf("decode params: %v", err)
	}
	if params.Expression != expr || params.ReturnByValue || !params.AwaitPromise || !params.UserGesture || !params.ReplMode {
		t.Fatalf("params = %+v, want multiline expression with replMode and reference/await/gesture flags", params)
	}

	cases := []struct {
		name   string
		result map[string]any
		want   string
	}{
		{"string", map[string]any{"type": "string", "value": "hi"}, "hi"},
		{"null", map[string]any{"type": "object", "subtype": "null", "value": nil}, "null"},
		{"undefined", map[string]any{"type": "undefined"}, "undefined"},
		{"unserializable", map[string]any{"type": "number", "unserializableValue": "NaN"}, "NaN"},
		{"object-by-value", map[string]any{"type": "object", "value": map[string]any{"a": 1}}, `{"a":1}`},
		{"description-only", map[string]any{"type": "object", "description": "Array(3)"}, "Array(3)"},
		{"DOM node", map[string]any{"type": "object", "className": "HTMLBodyElement", "subtype": "node", "description": "body", "objectId": "n1"}, "body"},
		{"window", map[string]any{"type": "object", "className": "Window", "description": "Window", "objectId": "w1"}, "Window"},
		{"map", map[string]any{"type": "object", "className": "Map", "subtype": "map", "description": "Map(1)", "objectId": "m1"}, "Map(1)"},
	}
	for _, tc := range cases {
		stub.SetResult("Runtime.evaluate", map[string]any{"result": tc.result})
		got, isErr, cerr := tgt.ConsoleEval(context.Background(), "x")
		if cerr != nil || isErr || got != tc.want {
			t.Errorf("%s: ConsoleEval = (%q, %v, %v), want (%q, false, nil)", tc.name, got, isErr, cerr, tc.want)
		}
	}
	// A class other than Object/Array keeps its description and is never
	// walked by the JSON serialiser (walking window would be huge).
	if n := len(stub.CallsFor("Runtime.callFunctionOn")); n != 0 {
		t.Fatalf("callFunctionOn calls = %d, want 0 for DOM/window/map results", n)
	}

	// Plain objects and arrays are serialised with cycle handling through a
	// real RemoteObject handle, and the handle is released afterwards.
	stub.SetResult("Runtime.evaluate", map[string]any{"result": map[string]any{
		"type": "object", "className": "Object", "description": "Object", "objectId": "o1",
	}})
	stub.SetResult("Runtime.callFunctionOn", map[string]any{"result": map[string]any{
		"type": "string", "value": `{"self":"[Circular]"}`,
	}})
	text, isError, err = tgt.ConsoleEval(context.Background(), "cyclic")
	if err != nil || isError || text != `{"self":"[Circular]"}` {
		t.Fatalf("cyclic object = (%q, %v, %v), want serialized with circular marker", text, isError, err)
	}
	serCalls := stub.CallsFor("Runtime.callFunctionOn")
	if len(serCalls) != 1 {
		t.Fatalf("callFunctionOn calls = %d, want 1", len(serCalls))
	}
	var serParams struct {
		ObjectID            string `json:"objectId"`
		FunctionDeclaration string `json:"functionDeclaration"`
		ReturnByValue       bool   `json:"returnByValue"`
	}
	if uerr := json.Unmarshal(serCalls[0].Params, &serParams); uerr != nil {
		t.Fatalf("decode callFunctionOn params: %v", uerr)
	}
	if serParams.ObjectID != "o1" || serParams.FunctionDeclaration == "" || !serParams.ReturnByValue {
		t.Fatalf("callFunctionOn params = %+v, want objectId o1 with serializer and returnByValue", serParams)
	}
	releasedIDs := func() []string {
		var ids []string
		for _, c := range stub.CallsFor("Runtime.releaseObject") {
			var p struct {
				ObjectID string `json:"objectId"`
			}
			_ = json.Unmarshal(c.Params, &p)
			ids = append(ids, p.ObjectID)
		}
		return ids
	}
	if ids := releasedIDs(); !strings.Contains(strings.Join(ids, ","), "o1") {
		t.Fatalf("released objectIds = %v, want o1 released", ids)
	}

	// A serializer failure (null) falls back to the RemoteObject description.
	stub.SetResult("Runtime.callFunctionOn", map[string]any{"result": map[string]any{"type": "object", "subtype": "null", "value": nil}})
	stub.SetResult("Runtime.evaluate", map[string]any{"result": map[string]any{
		"type": "object", "className": "Array", "subtype": "array", "description": "Array(2)", "objectId": "a1",
	}})
	text, isError, err = tgt.ConsoleEval(context.Background(), "[1n]")
	if err != nil || isError || text != "Array(2)" {
		t.Fatalf("failed serialization = (%q, %v, %v), want Array(2)", text, isError, err)
	}

	// A promise result in REPL mode is awaited explicitly via Runtime.awaitPromise
	// and both the promise and result handles are released.
	stub.SetResult("Runtime.evaluate", map[string]any{"result": map[string]any{
		"type": "object", "className": "Promise", "subtype": "promise", "description": "Promise", "objectId": "p1",
	}})
	stub.SetResult("Runtime.awaitPromise", map[string]any{"result": map[string]any{"type": "number", "value": 42}})
	text, isError, err = tgt.ConsoleEval(context.Background(), "Promise.resolve(42)")
	if err != nil || isError || text != "42" {
		t.Fatalf("resolved promise = (%q, %v, %v), want 42", text, isError, err)
	}
	if ids := releasedIDs(); !strings.Contains(strings.Join(ids, ","), "p1") {
		t.Fatalf("released objectIds = %v, want promise p1 released", ids)
	}
	stub.SetResult("Runtime.awaitPromise", map[string]any{"exceptionDetails": map[string]any{
		"text": "Uncaught (in promise)",
		"exception": map[string]any{
			"type": "object", "subtype": "error", "description": "Error: nope", "objectId": "e1",
		},
	}})
	text, isError, err = tgt.ConsoleEval(context.Background(), "Promise.reject(new Error('nope'))")
	if err != nil || !isError || text != "Error: nope" {
		t.Fatalf("rejected promise = (%q, %v, %v), want Error: nope", text, isError, err)
	}
	if ids := releasedIDs(); !strings.Contains(strings.Join(ids, ","), "e1") {
		t.Fatalf("released objectIds = %v, want rejection e1 released", ids)
	}

	stub.SetResult("Runtime.evaluate", map[string]any{
		"exceptionDetails": map[string]any{
			"text": "Uncaught",
			"exception": map[string]any{
				"type":        "object",
				"subtype":     "error",
				"description": "ReferenceError: missing is not defined",
			},
		},
	})
	text, isError, err = tgt.ConsoleEval(context.Background(), "missing()")
	if err != nil || !isError || text != "ReferenceError: missing is not defined" {
		t.Fatalf("exception = (%q, %v, %v), want description with isError", text, isError, err)
	}

	stub.SetResult("Runtime.evaluate", map[string]any{
		"exceptionDetails": map[string]any{
			"text":      "Uncaught",
			"exception": map[string]any{"type": "string", "value": "oops"},
		},
	})
	text, isError, err = tgt.ConsoleEval(context.Background(), "throw 'oops'")
	if err != nil || !isError || text != "oops" {
		t.Fatalf("thrown value = (%q, %v, %v), want (oops, true, nil)", text, isError, err)
	}

	long := strings.Repeat("x", consoleTextRunes+50)
	stub.SetResult("Runtime.evaluate", map[string]any{"result": map[string]any{"type": "string", "value": long}})
	text, isError, err = tgt.ConsoleEval(context.Background(), "long")
	if err != nil || isError || utf8.RuneCountInString(text) != consoleTextRunes || !strings.HasSuffix(text, "…") {
		t.Fatalf("truncated eval = (%d runes, hasEllipsis=%v, %v, %v), want %d runes with an ellipsis", utf8.RuneCountInString(text), strings.HasSuffix(text, "…"), isError, err, consoleTextRunes)
	}

	stub.SetFailure("Runtime.evaluate", "evaluate boom")
	if _, isError, err = tgt.ConsoleEval(context.Background(), "x"); err == nil || !isError {
		t.Fatalf("CDP failure = (isError=%v, err=%v), want transport error", isError, err)
	}
}

// TestNavigationGenTracksMainFrameNavigations pins the generation the eval
// queue stamps at submission: main-frame navigation events and requested
// Navigate/Reload bump it, child-frame navigation does not.
func TestNavigationGenTracksMainFrameNavigations(t *testing.T) {
	tgt, stub := newHeadlessCaptureTarget(t, "tab:navgen")
	tgt.mu.Lock()
	tgt.mainFrameID = "mf"
	tgt.mu.Unlock()
	before := tgt.NavigationGen()
	stub.InjectEvent(tgt.sessionID, "Page.frameNavigated", map[string]any{
		"frame": map[string]any{"id": "mf", "url": "https://example.com/"},
	})
	waitFor(t, func() bool { return tgt.NavigationGen() > before })
	afterMain := tgt.NavigationGen()

	stub.InjectEvent(tgt.sessionID, "Page.frameNavigated", map[string]any{
		"frame": map[string]any{"id": "child", "parentId": "mf", "url": "https://example.com/frame"},
	})
	time.Sleep(30 * time.Millisecond)
	if got := tgt.NavigationGen(); got != afterMain {
		t.Fatalf("child-frame navigation bumped generation: %d -> %d", afterMain, got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	before = tgt.NavigationGen()
	if err := tgt.Navigate(ctx, "https://example.com/next"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if got := tgt.NavigationGen(); got <= before {
		t.Fatalf("Navigate did not bump generation: %d -> %d", before, got)
	}
	before = tgt.NavigationGen()
	if err := tgt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := tgt.NavigationGen(); got <= before {
		t.Fatalf("Reload did not bump generation: %d -> %d", before, got)
	}
}
