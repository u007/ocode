package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestBrowserEscapeActionsAreSortedAndPinned guards the tools-array prefix: the
// enum must stay sorted and the three escape hatches must stay in it.
func TestBrowserEscapeActionsAreSortedAndPinned(t *testing.T) {
	if !slices.IsSorted(browserActions) {
		t.Fatalf("browserActions is not sorted: %v", browserActions)
	}
	for _, action := range []string{"cdp", "command", "eval"} {
		if !slices.Contains(browserActions, action) {
			t.Errorf("browserActions lacks %s", action)
		}
	}
	for _, action := range []string{"eval", "cdp", "command"} {
		if !slices.Contains(browserMutatingActions, action) {
			t.Errorf("escape action %s is not in the mutating policy list", action)
		}
	}
}

// TestBrowserEscapeActionShapes pins the argument checks that keep raw power
// explicit: an unallowlisted CDP method or command action never reaches a tab.
func TestBrowserEscapeActionShapes(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"cdp unlisted method", `{"action":"cdp","method":"Fetch.enable"}`, "not allowlisted"},
		{"cdp needs method", `{"action":"cdp"}`, "not allowlisted"},
		{"cdp bad params", `{"action":"cdp","method":"Page.reload","params":{`, "invalid arguments"},
		{"command unlisted action", `{"action":"command","command":{"action":"wipe"}}`, "not allowlisted"},
		{"command upload bypasses containment", `{"action":"command","command":{"action":"upload"}}`, "not allowlisted"},
		{"command needs json", `{"action":"command"}`, "needs a JSON object"},
		{"eval needs expression", `{"action":"eval"}`, "needs expression"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := newTestBrowserTool(t, &fakeSurface{}, 1568)
			_, err := b.Execute(json.RawMessage(tc.args))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v; want one containing %q", err, tc.want)
			}
		})
	}
}

// TestBrowserEscapeActionsRejectFakeSurface pins that a surface without the raw
// capability returns an explicit error, not a fallback to another transport.
func TestBrowserEscapeActionsRejectFakeSurface(t *testing.T) {
	b, _ := newTestBrowserTool(t, &fakeSurface{}, 1568)
	for _, args := range []string{
		`{"action":"cdp","method":"Page.reload"}`,
		`{"action":"command","command":{"action":"click"}}`,
		`{"action":"eval","expression":"1+1"}`,
	} {
		_, err := b.Execute(json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), "not supported by this surface") {
			t.Fatalf("%s: error = %v; want an explicit surface refusal", args, err)
		}
	}
}

// TestRawCommandActionReadsTheActionName pins that netguard and the tool agree
// on which raw commands navigate: the name is read from the JSON, not inferred.
func TestRawCommandActionReadsTheActionName(t *testing.T) {
	if got := rawCommandAction(json.RawMessage(`{"action":"openTab","options":{"url":"https://example.com"}}`)); got != "openTab" {
		t.Fatalf("rawCommandAction = %q, want openTab", got)
	}
	if got := rawCommandAction(json.RawMessage(`{"options":{}}`)); got != "" {
		t.Fatalf("rawCommandAction without an action = %q, want empty", got)
	}
	for _, action := range []string{"open", "openTab", "navigate"} {
		if !browserCommandNavigateActionsMap[action] {
			t.Errorf("%s must be netguard-checked", action)
		}
	}
	if browserCommandNavigateActionsMap["click"] {
		t.Error("click must not be netguard-checked as a navigation")
	}
}

// TestBrowserTypedInputShapes pins the argument checks for the P2a input
// primitives. Each one must fail before any tab is attached when it lacks the
// coordinates or target it needs.
func TestBrowserTypedInputShapes(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"clear needs target", `{"action":"clear"}`, "needs target"},
		{"keydown needs key", `{"action":"keydown"}`, "needs key"},
		{"mousemove needs coords", `{"action":"mousemove"}`, "needs x and y"},
		{"drag needs source", `{"action":"drag","options":{"x2":2,"y2":3}}`, "needs x and y"},
		{"drag needs destination", `{"action":"drag","x":1,"y":2}`, "x2 and y2"},
		{"scroll_to needs target", `{"action":"scroll_to"}`, "needs target"},
		{"drag_refs needs target", `{"action":"drag_refs"}`, "needs target"},
		{"drag_refs needs destination", `{"action":"drag_refs","target":"@e3"}`, "needs options.to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := newTestBrowserTool(t, &fakeSurface{}, 1568)
			_, err := b.Execute(json.RawMessage(tc.args))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v; want one containing %q", err, tc.want)
			}
		})
	}
}

// TestBrowserTypedInputReachesTheSurface pins that a surface implementing the
// typed capability receives each action. A surface lacking it still gets the
// explicit error from typedAction; the fake here implements it.
func TestBrowserTypedInputReachesTheSurface(t *testing.T) {
	for _, args := range []string{
		`{"action":"clear","target":"#q"}`,
		`{"action":"keydown","key":"Shift"}`,
		`{"action":"mousemove","x":1,"y":2}`,
		`{"action":"drag","x":1,"y":2,"options":{"x2":3,"y2":4}}`,
		`{"action":"scroll_to","target":"@e3"}`,
		`{"action":"drag_refs","target":"@e3","options":{"to":"@e7"}}`,
		`{"action":"value","target":"#q"}`,
		`{"action":"page"}`,
	} {
		surf := &fakeSurface{}
		b, _ := newTestBrowserTool(t, surf, 1568)
		out, err := b.Execute(json.RawMessage(args))
		if err != nil || !strings.Contains(out, " ok") {
			t.Fatalf("%s: out = %q, err = %v; want the surface result", args, out, err)
		}
	}
}

// TestBrowserP2Shapes pins the argument checks for the extraction and advanced
// actions. Each fails before a tab is attached when its required argument is
// absent, and a navigating command with no visible URL is refused outright.
func TestBrowserP2Shapes(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"attr needs name", `{"action":"attr","target":"#q"}`, "needs attr"},
		{"extract needs fields", `{"action":"extract","target":"#q"}`, "needs options.fields"},
		{"command navigate needs URL", `{"action":"command","command":{"action":"navigate"}}`, "needs options.url"},
		{"command fetch needs URL", `{"action":"command","command":{"action":"fetch"}}`, "needs options.url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := newTestBrowserTool(t, &fakeSurface{}, 1568)
			_, err := b.Execute(json.RawMessage(tc.args))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v; want one containing %q", err, tc.want)
			}
		})
	}
}
