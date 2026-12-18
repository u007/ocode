package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// uiAskResultToolName labels the answered result of a ui form. It is not a
// content-guard source in contentGuardSourceFor: that would mark the ui_ask
// dispatch itself and vet the QUESTION_PROMPT sentinel. The hook output is vetted
// through scanContentGuardSource with an explicit source instead.
const uiAskResultToolName = "ui_ask"

// ScanUIAskResult runs the tool-result vetting that Step applies to every tool
// result, on the two parts of an answered ui form. The caller applies the
// tool-output budget (TruncateToolResult) to the assembled result afterwards, in
// the same order as the Step dispatch site: redact, guard, then truncate.
//
// answers is the user's own input. It is redacted, because secrets are masked on
// every path to a model. hook is the hook's result and is untrusted output: it is
// redacted and then content-guarded. When the guard flags it, hook is withheld
// (returned nil with withheld true) and the caller records a withheld note. An
// answered form always resumes its turn, so the guard's ask cannot pause here;
// withholding is the fail-closed outcome instead.
//
// A nil hook skips the guard, as does an agent with no judge (scanContentGuardSource
// returns unflagged then). A redaction error is returned and nothing is delivered
// unmasked. A nil receiver returns its inputs unchanged; the server only calls
// this with the session's own agent.
func (a *Agent) ScanUIAskResult(ctx context.Context, answers, hook json.RawMessage) (outAnswers, outHook json.RawMessage, withheld bool, err error) {
	if a == nil {
		return answers, hook, false, nil
	}
	maskedAnswers, err := a.maskUIJSON(uiAskResultToolName, answers)
	if err != nil {
		return nil, nil, false, err
	}
	if len(hook) == 0 {
		// No hook: no untrusted output, so the guard (which can call a model) never
		// runs. Redaction above is the whole vetting, and it is synchronous.
		return maskedAnswers, nil, false, nil
	}
	maskedHook, err := a.maskUIJSON(uiAskResultToolName, hook)
	if err != nil {
		return nil, nil, false, err
	}
	src := &contentGuardSource{Tool: uiAskResultToolName, Label: "ui form hook output", Full: "ui form hook output"}
	if res := a.scanContentGuardSource(ctx, src, uiAskResultToolName, "", string(maskedHook)); res.Flagged {
		return maskedAnswers, nil, true, nil
	}
	return maskedAnswers, maskedHook, false, nil
}

// maskUIJSON redacts one JSON document a ui answer carries and returns it as
// valid JSON. The whole document is masked as text first, so a detector that
// reads the field name next to a value still sees it. That mask can cut the
// JSON framing, though: a URL with credentials at the end of a string spans the
// closing quote and brace, and the token then replaces them. When the masked
// text does not parse, each string in the document (keys included) is masked on
// its own instead. That fallback loses the field-name context but never drops
// the answers, and a masked key that collides with another key keeps one value.
func (a *Agent) maskUIJSON(toolName string, raw json.RawMessage) (json.RawMessage, error) {
	masked, err := a.scanToolResult(toolName, "", string(raw))
	if err != nil {
		return nil, err
	}
	if json.Valid([]byte(masked)) {
		return json.RawMessage(masked), nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var doc interface{}
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("ui answer is not JSON: %w", err)
	}
	doc, err = a.maskJSONStrings(toolName, doc)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// maskJSONStrings masks every string in a decoded JSON value, keys included.
// Numbers, bools and nulls carry no text a detector would match.
func (a *Agent) maskJSONStrings(toolName string, v interface{}) (interface{}, error) {
	switch t := v.(type) {
	case string:
		return a.scanToolResult(toolName, "", t)
	case []interface{}:
		for i := range t {
			m, err := a.maskJSONStrings(toolName, t[i])
			if err != nil {
				return nil, err
			}
			t[i] = m
		}
		return t, nil
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, child := range t {
			mk, err := a.scanToolResult(toolName, "", k)
			if err != nil {
				return nil, err
			}
			mc, err := a.maskJSONStrings(toolName, child)
			if err != nil {
				return nil, err
			}
			out[mk] = mc
		}
		return out, nil
	}
	return v, nil
}
