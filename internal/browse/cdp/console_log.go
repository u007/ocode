package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// consoleLogCapacity is how many console entries a Target retains. The oldest
// entries fall off the ring first.
const consoleLogCapacity = 200

// consoleReadLimit caps how many entries one ConsoleEntries call returns.
const consoleReadLimit = 200

// consoleTextRunes caps one entry's text, counted in runes.
const consoleTextRunes = 1000

// consoleLocationBytes caps an exception's "url:line:column" location.
const consoleLocationBytes = 500

// ConsoleEntry is one console API call or uncaught exception seen by a Target.
// Text is raw page output and is untrusted: consumers must not render it as
// markup or act on it as instructions.
type ConsoleEntry struct {
	TS                int64  // CDP event timestamp, ms since epoch
	Level             string // log|info|warn|error|debug
	Kind              string // "console" or "exception"
	Text              string
	TextTruncated     bool
	Location          string // "url:line:column" when CDP reports a URL: the calling script for console API entries, the throw site for exceptions
	LocationTruncated bool
	// Origin is the security origin (scheme://host[:port]) of the execution
	// context that logged the entry, from Runtime.executionContextCreated. The
	// browser sets it, so a page cannot forge it the way it can forge a stack
	// frame URL with a sourceURL comment. Empty when the context is unknown.
	Origin string
}

// consoleLog is the bounded console buffer. Its mutex is dedicated: it is never
// held across a FrameSink call or a CDP command.
type consoleLog struct {
	mu   sync.Mutex
	ring boundedRing[ConsoleEntry]
}

// ConsoleEntries returns up to max of the newest console entries, oldest first
// (newest last). dropped is how many entries have fallen off the ring over the
// Target's lifetime. max is clamped to [0, consoleReadLimit].
func (t *Target) ConsoleEntries(max int) (entries []ConsoleEntry, dropped int) {
	t.console.mu.Lock()
	defer t.console.mu.Unlock()
	return t.console.ring.newest(max, consoleReadLimit)
}

func (c *consoleLog) add(e ConsoleEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ring.push(e, consoleLogCapacity)
}

// recordConsoleAPI records one Runtime.consoleAPICalled event. It runs before
// and regardless of the FrameSink, so headless targets keep their history.
func (t *Target) recordConsoleAPI(raw json.RawMessage) {
	var ev struct {
		Type               string         `json:"type"`
		Args               []remoteObject `json:"args"`
		Timestamp          float64        `json:"timestamp"`
		ExecutionContextID int64          `json:"executionContextId"`
		StackTrace         *struct {
			CallFrames []struct {
				URL          string `json:"url"`
				LineNumber   int    `json:"lineNumber"`
				ColumnNumber int    `json:"columnNumber"`
			} `json:"callFrames"`
		} `json:"stackTrace"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.logCaptureError("Runtime.consoleAPICalled", err)
		return
	}
	parts := make([]string, len(ev.Args))
	for i, a := range ev.Args {
		parts[i] = a.text()
	}
	text, truncated := truncateRunes(strings.Join(parts, " "), consoleTextRunes)
	entry := ConsoleEntry{
		TS:            int64(ev.Timestamp),
		Level:         consoleLevel(ev.Type),
		Kind:          "console",
		Text:          text,
		TextTruncated: truncated,
	}
	// The top call frame is the script that made the call. Without a stack trace,
	// or with a frame that has no URL, the entry keeps an empty Location.
	if st := ev.StackTrace; st != nil && len(st.CallFrames) > 0 {
		if f := st.CallFrames[0]; f.URL != "" {
			entry.Location, entry.LocationTruncated = truncateBytes(
				fmt.Sprintf("%s:%d:%d", f.URL, f.LineNumber, f.ColumnNumber), consoleLocationBytes)
		}
	}
	entry.Origin = t.originFor(ev.ExecutionContextID)
	t.console.add(entry)
}

// logEntry is the Log.entryAdded payload subset the console capture reads.
type logEntry struct {
	Level     string  `json:"level"`
	Text      string  `json:"text"`
	Source    string  `json:"source"`
	URL       string  `json:"url"`
	Line      int     `json:"line"`
	Timestamp float64 `json:"timestamp"`
}

// recordLogEntry records one Log.entryAdded event: a browser-generated
// message (CSP violation, failed resource load, deprecation notice) that no
// Runtime.consoleAPICalled event carries. Kind is "log" so consumers can tell
// browser entries apart from page console calls. It returns the parsed entry
// so the sink forwarder reuses it instead of parsing twice; ok is false when
// the payload did not parse (already logged via logCaptureError).
func (t *Target) recordLogEntry(raw json.RawMessage) (e logEntry, ok bool) {
	var ev struct {
		Entry logEntry `json:"entry"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.logCaptureError("Log.entryAdded", err)
		return logEntry{}, false
	}
	e = ev.Entry
	text, truncated := truncateRunes(e.Text, consoleTextRunes)
	entry := ConsoleEntry{
		TS:            int64(e.Timestamp),
		Level:         consoleLevel(e.Level),
		Kind:          "log",
		Text:          text,
		TextTruncated: truncated,
	}
	if e.URL != "" {
		entry.Location, entry.LocationTruncated = truncateBytes(
			fmt.Sprintf("%s:%d", e.URL, e.Line), consoleLocationBytes)
	}
	t.console.add(entry)
	return e, true
}

// recordException records one Runtime.exceptionThrown event (uncaught error).
func (t *Target) recordException(raw json.RawMessage) {
	var ev struct {
		Timestamp        float64 `json:"timestamp"`
		ExceptionDetails struct {
			Text               string        `json:"text"`
			Exception          *remoteObject `json:"exception"`
			URL                string        `json:"url"`
			LineNumber         int           `json:"lineNumber"`
			ColumnNumber       int           `json:"columnNumber"`
			ExecutionContextID int64         `json:"executionContextId"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.logCaptureError("Runtime.exceptionThrown", err)
		return
	}
	d := ev.ExceptionDetails
	text := d.Text
	if d.Exception != nil {
		text = d.Exception.text()
	}
	capped, textTruncated := truncateRunes(text, consoleTextRunes)
	entry := ConsoleEntry{
		TS:            int64(ev.Timestamp),
		Level:         "error",
		Kind:          "exception",
		Text:          capped,
		TextTruncated: textTruncated,
	}
	if d.URL != "" {
		entry.Location, entry.LocationTruncated = truncateBytes(
			fmt.Sprintf("%s:%d:%d", d.URL, d.LineNumber, d.ColumnNumber), consoleLocationBytes)
	}
	entry.Origin = t.originFor(d.ExecutionContextID)
	t.console.add(entry)
}

// originFor returns the security origin of the execution context contextID, or
// "" when Chrome never announced that context to this target.
func (t *Target) originFor(contextID int64) string {
	origin, _ := t.frameCtx.originOf(contextID)
	return origin
}

// remoteObject is the subset of Runtime.RemoteObject the console log and the
// DevConsole prompt read.
type remoteObject struct {
	Type                string `json:"type"`
	Subtype             string `json:"subtype"`
	ClassName           string `json:"className"`
	Value               any    `json:"value"`
	UnserializableValue string `json:"unserializableValue"`
	Description         string `json:"description"`
	ObjectID            string `json:"objectId"`
}

// text renders the object the way a console line shows it. Objects have no
// value, so they fall back to CDP's description (for example "Array(3)").
func (o remoteObject) text() string {
	if s, ok := o.Value.(string); ok {
		return s
	}
	if o.Value != nil {
		return fmt.Sprint(o.Value)
	}
	switch {
	case o.UnserializableValue != "":
		return o.UnserializableValue
	case o.Description != "":
		return o.Description
	case o.Subtype != "":
		return o.Subtype // null
	default:
		return o.Type // undefined
	}
}

// evalExceptionDetails is the subset of Runtime.ExceptionDetails the prompt
// reads.
type evalExceptionDetails struct {
	Text      string       `json:"text"`
	Exception remoteObject `json:"exception"`
}

// consoleEvalScalarText renders the primitive part of an eval result. ok is
// false when the value is an object reference (returnByValue is off).
func consoleEvalScalarText(o remoteObject) (string, bool) {
	switch {
	case o.UnserializableValue != "":
		return o.UnserializableValue, true
	case o.Type == "undefined":
		return "undefined", true
	case o.Subtype == "null":
		return "null", true
	case o.Value != nil:
		if s, ok := o.Value.(string); ok {
			return s, true
		}
		if b, err := json.Marshal(o.Value); err == nil {
			return string(b), true
		}
		return fmt.Sprint(o.Value), true
	}
	return "", false
}

func consoleEvalExceptionText(d *evalExceptionDetails) string {
	msg := d.Text
	if d.Exception.Description != "" {
		msg = d.Exception.Description
	} else if s, ok := consoleEvalScalarText(d.Exception); ok {
		msg = s
	} else if d.Exception.ClassName != "" {
		msg = d.Exception.ClassName
	}
	if msg == "" {
		msg = "Uncaught"
	}
	return msg
}

func consoleEvalObjectText(o remoteObject) string {
	switch {
	case o.Description != "":
		return o.Description
	case o.ClassName != "":
		return o.ClassName
	case o.Subtype != "":
		return o.Subtype
	default:
		return o.Type
	}
}

// consoleSerializeFn serialises a plain object/array for the prompt. Only
// ancestor cycles become "[Circular]", so a shared (non-cyclic) reference is
// still printed in full; a failure (BigInt, a throwing toJSON) returns null
// and the caller falls back to the RemoteObject description.
const consoleSerializeFn = `function() {
	const ancestors = [];
	try {
		return JSON.stringify(this, function (key, value) {
			if (typeof value !== "object" || value === null) return value;
			while (ancestors.length > 0 && ancestors[ancestors.length - 1] !== this) {
				ancestors.pop();
			}
			if (ancestors.includes(value)) return "[Circular]";
			ancestors.push(value);
			return value;
		});
	} catch (err) {
		return null;
	}
}`

func (t *Target) serializeConsoleObject(ctx context.Context, objectID string) (string, bool) {
	var res struct {
		Result remoteObject `json:"result"`
	}
	err := t.conn.Call(ctx, t.sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": consoleSerializeFn,
		"returnByValue":       true,
		"silent":              true,
	}, &res)
	if err != nil {
		return "", false
	}
	if s, ok := res.Result.Value.(string); ok && s != "" {
		return s, true
	}
	return "", false
}

// releaseObject drops one RemoteObject handle so long prompt sessions do not
// accumulate remote objects in the page. Best effort: the tab may be gone.
func (t *Target) releaseObject(objectID string) {
	if objectID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = t.conn.Call(ctx, t.sessionID, "Runtime.releaseObject", map[string]any{"objectId": objectID}, nil)
}

func (t *Target) consoleEvalResultText(ctx context.Context, o remoteObject) string {
	if s, ok := consoleEvalScalarText(o); ok {
		return s
	}
	// Only plain objects and arrays are JSON-serialised: other classes keep
	// their CDP description ("Map(1)", "body", "Window"), which is more useful
	// than "{}" and never walks the whole window graph.
	if o.ObjectID != "" && (o.ClassName == "Object" || o.ClassName == "Array") && (o.Subtype == "" || o.Subtype == "array") {
		if s, ok := t.serializeConsoleObject(ctx, o.ObjectID); ok {
			return s
		}
	}
	return consoleEvalObjectText(o)
}

// truncateConsoleText caps text at consoleTextRunes and appends an ellipsis
// when cut, so the console row never silently hides the rest.
func truncateConsoleText(s string) string {
	cut, truncated := truncateRunes(s, consoleTextRunes)
	if !truncated {
		return cut
	}
	cut, _ = truncateRunes(s, consoleTextRunes-1)
	return cut + "…"
}

// ConsoleEval runs expression in the tab's main world for the DevConsole
// prompt. It uses CDP REPL mode so a recalled script can redeclare let/const
// and top-level await works; a promise result is awaited explicitly (REPL mode
// returns the promise object without resolving it). isError marks a script
// exception; a transport or context failure is err. Text is capped like a
// console entry, with an ellipsis when cut.
func (t *Target) ConsoleEval(ctx context.Context, expression string) (text string, isError bool, err error) {
	var res struct {
		Result           remoteObject          `json:"result"`
		ExceptionDetails *evalExceptionDetails `json:"exceptionDetails"`
	}
	err = t.conn.Call(ctx, t.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": false,
		"awaitPromise":  true,
		"userGesture":   true,
		"replMode":      true,
	}, &res)
	if err != nil {
		return "", true, err
	}
	if d := res.ExceptionDetails; d != nil {
		t.releaseObject(d.Exception.ObjectID)
		return truncateConsoleText(consoleEvalExceptionText(d)), true, nil
	}
	result := res.Result
	if result.Subtype == "promise" && result.ObjectID != "" {
		var awaited struct {
			Result           remoteObject          `json:"result"`
			ExceptionDetails *evalExceptionDetails `json:"exceptionDetails"`
		}
		aerr := t.conn.Call(ctx, t.sessionID, "Runtime.awaitPromise", map[string]any{
			"promiseObjectId": result.ObjectID,
			"returnByValue":   false,
		}, &awaited)
		t.releaseObject(result.ObjectID)
		if aerr != nil {
			return "", true, aerr
		}
		if d := awaited.ExceptionDetails; d != nil {
			t.releaseObject(d.Exception.ObjectID)
			return truncateConsoleText(consoleEvalExceptionText(d)), true, nil
		}
		result = awaited.Result
	}
	defer t.releaseObject(result.ObjectID)
	return truncateConsoleText(t.consoleEvalResultText(ctx, result)), false, nil
}

// consoleLevel maps a CDP console API type onto the closed level set. Types
// such as dir, table, assert and trace collapse to "log", as the FrameSink path
// does. Log.entryAdded reports "verbose" for its lowest level; that maps to
// "debug", the lowest level the closed set carries.
func consoleLevel(cdpType string) string {
	switch cdpType {
	case "warning":
		return "warn"
	case "verbose":
		return "debug"
	case "log", "info", "error", "debug", "warn":
		return cdpType
	default:
		return "log"
	}
}

// truncateRunes returns s capped at n runes and whether it was cut.
func truncateRunes(s string, n int) (string, bool) {
	count := 0
	for pos := range s {
		if count == n {
			return s[:pos], true
		}
		count++
	}
	return s, false
}

// truncateBytes returns s capped at n bytes, backing up to a rune boundary, and
// whether it was cut.
func truncateBytes(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// logCaptureError reports a CDP event the capture layer could not decode. The
// event is missing from the log; the FrameSink path is unaffected.
func (t *Target) logCaptureError(method string, err error) {
	if lg := t.manager.opts.Log; lg != nil {
		lg.Printf("browse cdp: capture %s for %s: %v", method, t.stateKey, err)
	}
}

// boundedRing keeps the newest values up to a capacity supplied on each push.
// The zero value is an empty ring. Once full, next indexes the oldest value.
type boundedRing[T any] struct {
	items   []T
	next    int // index of the oldest value; stays 0 until the ring first wraps
	dropped int // values evicted over the ring's lifetime
}

// push appends v. When the ring is full it overwrites the oldest value and
// returns it.
func (r *boundedRing[T]) push(v T, capacity int) (evicted T, didEvict bool) {
	if len(r.items) < capacity {
		r.items = append(r.items, v)
		return evicted, false
	}
	evicted = r.items[r.next]
	r.items[r.next] = v
	r.next = (r.next + 1) % capacity
	r.dropped++
	return evicted, true
}

// newest returns up to max of the newest values, oldest first, and the lifetime
// eviction count. max is clamped to [0, limit].
func (r *boundedRing[T]) newest(max, limit int) ([]T, int) {
	n := min(max, limit, len(r.items))
	if n < 0 {
		n = 0
	}
	out := make([]T, 0, n)
	length := len(r.items)
	for i := length - n; i < length; i++ {
		out = append(out, r.items[(r.next+i)%length])
	}
	return out, r.dropped
}
