package agent

import (
	"encoding/json"
	"testing"
)

// TestPermissions_BrowserEscapeHatchesAreHumanOnly pins that eval, cdp and
// command cannot be satisfied by an allow rule, a host list or the auto-judge.
// They run page code or raw DevTools methods, so only a human answer lets them
// through. This is a tightening of the existing ask, not a new gate.
func TestPermissions_BrowserEscapeHatchesAreHumanOnly(t *testing.T) {
	for _, action := range []string{"cdp", "command"} {
		t.Run(action, func(t *testing.T) {
			args := json.RawMessage(`{"action":"` + action + `"}`)

			pm := NewPermissionManager()
			dec := pm.Decide("browser", args)
			if dec.Level != PermissionAsk || dec.Request == nil {
				t.Fatalf("default decide = %s (request %v); want Ask with a request", dec.Level, dec.Request)
			}
			if dec.Request.Rule != BrowserEscapeHatchRule || !IsBrowserEscapeHatchRequest(*dec.Request) {
				t.Fatalf("request rule = %q; want %q", dec.Request.Rule, BrowserEscapeHatchRule)
			}

			// An explicit tool allow rule does not lift the ask.
			pm.SetRule("browser", PermissionAllow)
			if dec := pm.Decide("browser", args); dec.Level != PermissionAsk {
				t.Fatalf("under an allow rule = %s; want Ask", dec.Level)
			}

			// A deny is hard: no auto-judge may second-guess it.
			pm.SetRule("browser", PermissionDeny)
			dec = pm.Decide("browser", args)
			if dec.Level != PermissionDeny || !dec.HardDeny {
				t.Fatalf("under a deny rule = %s (hard %v); want hard Deny", dec.Level, dec.HardDeny)
			}
		})
	}
}

// TestBrowserEscapeHatchesCarryEgressTargets pins that a URL hidden in a raw
// cdp param or a command JSON is judged exactly like a visible navigate. An
// eval expression or a non-navigating method cannot be read as a URL, so they
// stay out of the netguard's pure extraction path.
func TestBrowserEscapeHatchesCarryEgressTargets(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"cdp page.navigate", `{"action":"cdp","method":"Page.navigate","params":{"url":"https://example.com/a"}}`, "https://example.com/a"},
		{"command openTab", `{"action":"command","command":{"action":"openTab","options":{"url":"https://example.org/b"}}}`, "https://example.org/b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractEgressTargets("browser", json.RawMessage(tc.args))
			if len(got) != 1 || got[0].Value != tc.want {
				t.Fatalf("egress targets = %v; want one target with %q", got, tc.want)
			}
		})
	}
	for _, args := range []string{
		`{"action":"cdp","method":"Fetch.enable"}`,
		`{"action":"cdp","method":"Runtime.evaluate","params":{"expression":"location.href='https://example.com'"}}`,
		`{"action":"command","command":{"action":"click","options":{"url":"https://example.com"}}}`,
		`{"action":"eval","expression":"fetch('https://example.com')"}`,
	} {
		if got := extractEgressTargets("browser", json.RawMessage(args)); got != nil {
			t.Errorf("%s: got egress targets %v; want none (human-only ask covers it)", args, got)
		}
	}
}

// TestBrowserEscapeHatchesAreContentGuarded pins that their page-derived output
// reaches the same guard as text, find and console.
func TestBrowserEscapeHatchesAreContentGuarded(t *testing.T) {
	for _, action := range []string{"cdp", "command", "eval"} {
		if browserGuardedOutputs[action] == "" {
			t.Errorf("action %s is missing from browserGuardedOutputs", action)
		}
		src := contentGuardSourceFor(nil, "browser", `{"action":"`+action+`"}`)
		if src == nil || src.Label != browserGuardedOutputs[action] {
			t.Errorf("action %s: guard source = %+v, want label %q", action, src, browserGuardedOutputs[action])
		}
	}
}

// TestBrowserInputActionsAreExplicitlyUnguarded pins the exempt list for the
// typed input primitives and the element-targeting scroll and drag actions:
// they produce only host status, never page-derived content, so the inbound
// content guard intentionally skips them. A new action that returns page text
// must be added to browserGuardedOutputs instead.
func TestBrowserInputActionsAreExplicitlyUnguarded(t *testing.T) {
	for _, action := range []string{"clear", "dblclick", "drag", "drag_refs", "hover", "keydown", "keyup", "mousedown", "mousemove", "mouseup", "scroll_to"} {
		if browserGuardedOutputs[action] != "" {
			t.Errorf("input action %s unexpectedly returns guarded page content", action)
		}
	}
}

// TestBrowserCommandFetchIsAnEgressTarget pins that raw fetch's URL is judged,
// not skipped just because the action is carried inside a command JSON.
func TestBrowserCommandFetchIsAnEgressTarget(t *testing.T) {
	if !browserCommandNavigateActions["fetch"] {
		t.Fatal("fetch must be netguard-checked")
	}
	got := extractEgressTargets("browser", json.RawMessage(`{"action":"command","command":{"action":"fetch","options":{"url":"https://example.com/x"}}}`))
	if len(got) != 1 || got[0].Value != "https://example.com/x" {
		t.Fatalf("egress targets = %v; want the fetch URL", got)
	}
}

// TestBrowserEscapeHatchCannotBeSavedAsAlwaysAllow pins that approving a raw
// browser escape never installs a persisted browser rule. Without these gates a
// single "always allow" answer would exempt every future browser action.
func TestBrowserEscapeHatchCannotBeSavedAsAlwaysAllow(t *testing.T) {
	req := PermissionRequest{ToolName: "browser", Rule: BrowserEscapeHatchRule}
	if NewPermissionManager().AlwaysRuleChoiceAvailable(req) {
		t.Error("AlwaysRuleChoiceAvailable must be false for a browser escape hatch")
	}
	if AlwaysToolChoiceAvailable(req) {
		t.Error("AlwaysToolChoiceAvailable must be false for a browser escape hatch")
	}
	a := &Agent{permissions: NewPermissionManager()}
	a.applyPermissionResponse(req, PermissionResponse{Level: PermissionAllow, PersistTool: true})
	if got := a.permissions.Check("browser"); got != PermissionAsk {
		t.Fatalf("tool-level allow installed by an escape-hatch answer: Check = %s, want Ask", got)
	}
}

// TestBrowserTypedEscapeHatchesAreHumanOnly pins that the typed actions which
// intercept traffic, run scripts or manage sessions get the same human-only
// rule as the raw ones. An allow rule must not lift any of them.
func TestBrowserTypedEscapeHatchesAreHumanOnly(t *testing.T) {
	for _, action := range []string{"block", "collect", "context", "dialog", "extract", "mock", "recordings", "trace", "unmock"} {
		t.Run(action, func(t *testing.T) {
			pm := NewPermissionManager()
			pm.SetRule("browser", PermissionAllow)
			dec := pm.Decide("browser", json.RawMessage(`{"action":"`+action+`"}`))
			if dec.Level != PermissionAsk || dec.Request == nil || dec.Request.Rule != BrowserEscapeHatchRule {
				t.Fatalf("action %s under allow = %s, rule %v; want human-only Ask", action, dec.Level, dec.Request)
			}
		})
	}
}

// TestBrowserReadActionsAreGuarded pins that the new page-reading actions reach
// the inbound content guard like text and find do.
func TestBrowserReadActionsAreGuarded(t *testing.T) {
	for _, action := range []string{"attr", "collect", "extract", "find_all", "html", "page", "value"} {
		src := contentGuardSourceFor(nil, "browser", `{"action":"`+action+`"}`)
		if src == nil || src.Label == "" {
			t.Errorf("action %s has no content guard source", action)
		}
	}
}

// TestBrowserEvalFollowsTheOrdinaryBrowserRule pins the 2026-12-10 decision: eval
// is not human-only, so a tool-level allow lets it through.
func TestBrowserEvalFollowsTheOrdinaryBrowserRule(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetRule("browser", PermissionAllow)
	dec := pm.Decide("browser", json.RawMessage(`{"action":"eval","expression":"1"}`))
	if dec.Level != PermissionAllow {
		t.Fatalf("eval under a browser allow rule = %s; want Allow", dec.Level)
	}
}
