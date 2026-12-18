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
