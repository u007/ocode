package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

// uiCatalogSpec builds a one-form spec from a raw element map and state object, so
// each case names only what it varies.
func uiCatalogSpec(elements, state string) json.RawMessage {
	st := ""
	if state != "" {
		st = `,"state":` + state
	}
	return json.RawMessage(`{"root":"root","elements":` + elements + st + `}`)
}

func TestValidateUISpecRejectsUnknownComponentType(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Box","props":{}}}`, "")
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted a component outside the catalog")
	}
	for _, want := range []string{`"root"`, `"Box"`, "catalog component"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %s", err, want)
		}
	}
}

func TestValidateUISpecRejectsUnknownAction(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Button","props":{"label":"Go"},"on":{"press":{"action":"delete_all"}}}}`, "")
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted an action outside UICatalogActions")
	}
	for _, want := range []string{`"root"`, `"press"`, `"delete_all"`, "catalog action"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %s", err, want)
		}
	}
}

func TestValidateUISpecRejectsUnknownActionInList(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Button","props":{"label":"Go"},"on":{"press":[{"action":"submit"},{"action":"run_shell"}]}}}`, "")
	if err := ValidateUISpec(spec); err == nil || !strings.Contains(err.Error(), `"run_shell"`) {
		t.Fatalf("ValidateUISpec error = %v, want the unknown action in a list named", err)
	}
}

func TestValidateUISpecRejectsNonStringInitialForTextBinding(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"TextField","props":{"label":"Name","value":{"$bindState":"/name"}}}}`, `{"name":42}`)
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted a number as the initial value of a TextField binding")
	}
	for _, want := range []string{`"root"`, `"/name"`, "number", "string"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %s", err, want)
		}
	}
}

func TestValidateUISpecRejectsNonBooleanInitialForCheckbox(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Checkbox","props":{"label":"Agree","checked":{"$bindState":"/agree"}}}}`, `{"agree":"yes"}`)
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted a string as the initial value of a Checkbox binding")
	}
	for _, want := range []string{`"/agree"`, "string", "boolean"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %s", err, want)
		}
	}
}

func TestValidateUISpecRejectsWrongKindForSelectBinding(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Select","props":{"options":[],"value":{"$bindState":"/size"}}}}`, `{"size":true}`)
	if err := ValidateUISpec(spec); err == nil || !strings.Contains(err.Error(), "boolean") {
		t.Fatalf("ValidateUISpec error = %v, want a boolean initial for a Select rejected", err)
	}
}

// TestValidateUISpecAcceptsBindingsWithoutWrongKinds covers the allowed cases: a
// path with no initial value, a null initial, correctly typed initials, a nested
// pointer with an escaped token, and the catalog's submit and open_link actions.
func TestValidateUISpecAcceptsBindingsWithoutWrongKinds(t *testing.T) {
	elements := `{
		"root":{"type":"Stack","props":{"direction":"column"},"children":["name","agree","size","note","go","link"]},
		"name":{"type":"TextField","props":{"label":"Name","value":{"$bindState":"/name"}}},
		"agree":{"type":"Checkbox","props":{"label":"Agree","checked":{"$bindState":"/agree"}}},
		"size":{"type":"Select","props":{"options":[{"value":"s","label":"S"}],"value":{"$bindState":"/a~1b/0"}}},
		"note":{"type":"TextArea","props":{"value":{"$bindState":"/unset"}}},
		"go":{"type":"Button","props":{"label":"Send"},"on":{"press":[{"action":"submit"}]}},
		"link":{"type":"Link","props":{"label":"Docs","url":"https://example.com"},"on":{"press":{"action":"open_link"}}}
	}`
	state := `{"name":"Ada","agree":null,"a/b":["medium"]}`
	if err := ValidateUISpec(uiCatalogSpec(elements, state)); err != nil {
		t.Fatalf("ValidateUISpec rejected a valid spec: %v", err)
	}
}

func TestValidateUISpecRejectsTopLevelBindState(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Card","children":["name"]},"name":{"type":"TextField","props":{"$bindState":"/name"}}}`, `{"name":""}`)
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted a top-level props.$bindState")
	}
	if !strings.Contains(err.Error(), `props.value`) {
		t.Fatalf("error %q does not direct to props.value", err)
	}

}

func TestValidateUISpecRejectsTopLevelBindStateOnNonBindable(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Card","children":["heading"]},"heading":{"type":"Heading","props":{"text":"Hi","$bindState":"/x"}}}`, "")
	err := ValidateUISpec(spec)
	if err == nil {
		t.Fatal("ValidateUISpec accepted $bindState on a non-bindable component")
	}
}

func TestValidateUISpecRejectsUnboundInputWhenRequired(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Card","children":["name"]},"name":{"type":"TextField","props":{"label":"Name"}}}`, `{"name":""}`)
	if err := ValidateUISpec(spec, false); err != nil {
		t.Fatalf("ui_render should accept an unbound input: %v", err)
	}
	err := ValidateUISpec(spec, true)
	if err == nil {
		t.Fatal("ValidateUISpec accepted an unbound input for ui_ask")
	}
	if !strings.Contains(err.Error(), `props.value`) {
		t.Fatalf("error %q does not direct to props.value", err)
	}

}

func TestValidateUISpecAcceptsLiteralValueOnBindable(t *testing.T) {
	spec := uiCatalogSpec(`{"root":{"type":"Card","children":["name"]},"name":{"type":"TextField","props":{"label":"Name","value":"Ada"}}}`, `{"name":""}`)
	if err := ValidateUISpec(spec, false); err != nil {
		t.Fatalf("ui_render should accept a literal value on a bindable prop: %v", err)
	}
	if err := ValidateUISpec(spec, true); err == nil {
		t.Fatal("ValidateUISpec accepted a literal value for ui_ask; the answer would be lost")
	}
}

func TestValidateUISpecRejectsMalformedBindStatePointer(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"no leading slash", "name"},
	}
	for _, tc := range cases {
		spec := uiCatalogSpec(`{"root":{"type":"Card","children":["name"]},"name":{"type":"TextField","props":{"label":"Name","value":{"$bindState":"`+tc.value+`"}}}}`, `{"name":""}`)
		err := ValidateUISpec(spec, true)
		if err == nil {
			t.Fatalf("case %q: ValidateUISpec accepted malformed $bindState %q", tc.name, tc.value)
		}
		if !strings.Contains(err.Error(), `starting with '/'`) {
			t.Fatalf("case %q: error %q does not mention leading '/'", tc.name, err)
		}
	}
}

func TestUIAskExecuteAcceptsValidExample(t *testing.T) {
	example := `{"spec":{"root":"card","state":{"name":"","rating":"5"},"elements":{"card":{"type":"Card","children":["name","rating"]},"name":{"type":"TextField","children":[],"props":{"label":"Name","value":{"$bindState":"/name"}}},"rating":{"type":"Select","children":[],"props":{"label":"Rating","value":{"$bindState":"/rating"},"options":[{"value":"5","label":"5 stars"}]}}}},"title":"Feedback","submit_label":"Submit"}`
	out, err := UIAskTool{}.Execute(json.RawMessage(example))
	if err != nil {
		t.Fatalf("UIAskTool.Execute rejected the documented example: %v", err)
	}
	if !strings.Contains(out, SentinelQuestionPrompt) {
		t.Fatalf("output %q does not contain the question sentinel", out)
	}
}

func TestResolveUIStatePointerEscapesAndIndexes(t *testing.T) {
	state := map[string]json.RawMessage{
		"a/b": json.RawMessage(`["x","y"]`),
		"m~n": json.RawMessage(`{"k":true}`),
	}
	if v, ok := ResolveUIStatePointer(state, "/a~1b/1"); !ok || string(v) != `"y"` {
		t.Fatalf("/a~1b/1 = %s, %v; want \"y\", true", v, ok)
	}
	if v, ok := ResolveUIStatePointer(state, "/m~0n/k"); !ok || string(v) != `true` {
		t.Fatalf("/m~0n/k = %s, %v; want true, true", v, ok)
	}
	if _, ok := ResolveUIStatePointer(state, "/a~1b/9"); ok {
		t.Fatal("out-of-range index resolved")
	}
	if _, ok := ResolveUIStatePointer(state, "a/b"); ok {
		t.Fatal("a pointer without a leading slash resolved")
	}
}
