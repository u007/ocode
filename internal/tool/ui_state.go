package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ResolveUIStatePointer returns the raw value a JSON pointer addresses inside a
// spec's state. It returns false when the pointer is not absolute, a token is
// missing, or a step lands on a scalar. Both the spec validator and the server's
// answer validation resolve pointers through this one function, so they cannot
// disagree on ~0/~1 escapes or array indexes.
func ResolveUIStatePointer(state map[string]json.RawMessage, pointer string) (json.RawMessage, bool) {
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	var cur json.RawMessage
	for i, raw := range strings.Split(pointer[1:], "/") {
		tok := strings.ReplaceAll(strings.ReplaceAll(raw, "~1", "/"), "~0", "~")
		if i == 0 {
			value, ok := state[tok]
			if !ok {
				return nil, false
			}
			cur = value
			continue
		}
		child, ok := uiChild(cur, tok)
		if !ok {
			return nil, false
		}
		cur = child
	}
	return cur, true
}

// uiChild returns one member of a JSON object or one element of a JSON array.
func uiChild(raw json.RawMessage, tok string) (json.RawMessage, bool) {
	switch uiJSONKind(raw) {
	case "object":
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, false
		}
		child, ok := obj[tok]
		return child, ok
	case "array":
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, false
		}
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 0 || idx >= len(arr) {
			return nil, false
		}
		return arr[idx], true
	}
	return nil, false
}

// uiJSONKind names the JSON kind of one raw value: string, number, boolean, null,
// object or array. Anything else is "invalid".
func uiJSONKind(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "invalid"
	}
	switch c := t[0]; {
	case c == '"':
		return "string"
	case c == '{':
		return "object"
	case c == '[':
		return "array"
	case c == 't' || c == 'f':
		return "boolean"
	case c == 'n':
		return "null"
	case c == '-' || (c >= '0' && c <= '9'):
		return "number"
	}
	return "invalid"
}

// uiBindableProps names, for each component that accepts a $bindState, the prop
// that carries the binding and the JSON kind its bound state must hold. It
// mirrors the bindable() props in web/src/components/Chat/genui/catalog.ts:
// Checkbox.checked is a boolean; Select, TextArea and TextField value are strings.
var uiBindableProps = map[string]struct{ prop, kind string }{
	"Checkbox":  {prop: "checked", kind: "boolean"},
	"Select":    {prop: "value", kind: "string"},
	"TextArea":  {prop: "value", kind: "string"},
	"TextField": {prop: "value", kind: "string"},
}

// checkUIElementBindings validates the $bindState wiring for bindable components.
// requireBinding (true for ui_ask) rejects a bindable component that carries no
// $bindState at all, since its answer would be lost. A top-level props.$bindState
// is always rejected: the binding belongs inside props.<prop>.
func checkUIElementBindings(id, typ string, props, state map[string]json.RawMessage, requireBinding bool) error {
	bind, ok := uiBindableProps[typ]

	// A top-level $bindState is the wrong shape: nest it inside props.<prop>.
	if _, topLevel := props["$bindState"]; topLevel {
		if ok {
			return fmt.Errorf("element %q (%s): put $bindState inside props.%s, not at the top level of props", id, typ, bind.prop)
		}
		return fmt.Errorf("element %q (%s): $bindState is not supported on this component", id, typ)
	}

	if !ok {
		return nil
	}

	raw, hasProp := props[bind.prop]
	if !hasProp {
		if requireBinding {
			return fmt.Errorf("element %q (%s): bind %s with props.%s.$bindState so the user's answer is captured", id, typ, bind.prop, bind.prop)
		}
		return nil
	}
	var b struct {
		Pointer *string `json:"$bindState"`
	}
	if json.Unmarshal(raw, &b) != nil || b.Pointer == nil {
		if requireBinding {
			return fmt.Errorf("element %q (%s): put $bindState inside props.%s so the user's answer is captured", id, typ, bind.prop)
		}
		return nil
	}
	if requireBinding && !strings.HasPrefix(*b.Pointer, "/") {
		return fmt.Errorf("element %q (%s): $bindState must be a JSON pointer starting with '/', got %q", id, typ, *b.Pointer)
	}
	initial, found := ResolveUIStatePointer(state, *b.Pointer)
	if !found {
		return nil
	}
	kind := uiJSONKind(initial)
	if kind == "null" || kind == bind.kind {
		return nil
	}
	return fmt.Errorf("element %q (%s) binds %s to %q, whose initial state is a %s; %s needs a %s", id, typ, bind.prop, *b.Pointer, kind, typ, bind.kind)
}

// checkUIElementActions rejects an event binding whose action is not in
// UICatalogActions. The event's value is one action object or a list of them, the
// shape web/src/components/Chat/genui/spec.ts accepts. Events are checked in name
// order, so the first error is the same on every run.
func checkUIElementActions(id string, on map[string]json.RawMessage) error {
	events := make([]string, 0, len(on))
	for event := range on {
		events = append(events, event)
	}
	slices.Sort(events)
	for _, event := range events {
		raw := on[event]
		var binds []struct {
			Action string `json:"action"`
		}
		if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
			if err := json.Unmarshal(raw, &binds); err != nil {
				return fmt.Errorf("element %q: on.%s must be an action object or a list of them", id, event)
			}
		} else {
			var one struct {
				Action string `json:"action"`
			}
			if err := json.Unmarshal(raw, &one); err != nil {
				return fmt.Errorf("element %q: on.%s must be an action object or a list of them", id, event)
			}
			binds = append(binds, one)
		}
		for _, b := range binds {
			if !slices.Contains(UICatalogActions, b.Action) {
				return fmt.Errorf("element %q binds %q to action %q, which is not a catalog action (%s)", id, event, b.Action, strings.Join(UICatalogActions, ", "))
			}
		}
	}
	return nil
}
