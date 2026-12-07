package cdp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
)

// vaultSinkFake records the vault events a Target forwards to its sink.
type vaultSinkFake struct {
	mu       sync.Mutex
	captured [][2]string
	fills    int
}

func (s *vaultSinkFake) Frame(uint32, uint32, []byte)   {}
func (s *vaultSinkFake) Console(ConsoleEvent)           {}
func (s *vaultSinkFake) Network(NetworkEvent)           {}
func (s *vaultSinkFake) Performance(map[string]float64) {}
func (s *vaultSinkFake) Error(string)                   {}

func (s *vaultSinkFake) VaultCaptured(username, password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.captured = append(s.captured, [2]string{username, password})
}

func (s *vaultSinkFake) VaultRequestFill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fills++
}

// hostileVaultValues carry every character that could break out of a JavaScript
// string literal: quotes, backslashes, a closing script tag, line breaks, and
// the two code points JSON leaves raw but JavaScript once rejected.
var hostileVaultValues = []string{
	`x"); alert(1); //`,
	`back\slash\"and\\`,
	"</script><script>alert(1)</script>",
	"line one\nline two\r\n",
	"sep para end",
	"`${process.exit()}`",
}

// The fill expression carries the values only as JSON literals: the literal
// round-trips to the exact values, holds no raw breakout character, and the
// text around it is the same for every value.
func TestVaultFillExprKeepsHostileValuesInsideJSONLiterals(t *testing.T) {
	template := ""
	for i, u := range hostileVaultValues {
		p := hostileVaultValues[(i+1)%len(hostileVaultValues)]
		expr, err := scopedExpr(vaultObserverAPI+".fill", []any{u, p})
		if err != nil {
			t.Fatalf("scopedExpr: %v", err)
		}
		args, err := json.Marshal([]any{u, p})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(expr, string(args)) {
			t.Fatalf("expression does not carry the values as the JSON argument list %s", args)
		}
		for _, bad := range []string{"</script>", " ", " ", "\n", "\r", "\x00"} {
			if strings.Contains(string(args), bad) {
				t.Fatalf("argument literal %s holds raw %q", args, bad)
			}
		}
		var back []string
		if err := json.Unmarshal(args, &back); err != nil || len(back) != 2 || back[0] != u || back[1] != p {
			t.Fatalf("argument literal does not round-trip: %v (err %v)", back, err)
		}
		shape := strings.Replace(expr, string(args), "ARGS", 1)
		if template == "" {
			template = shape
		} else if shape != template {
			t.Fatal("the text around the values changed with the values")
		}
	}
}

// The fill and collect calls run in the top frame's vault world only. A context
// of another world or frame is refused, and so is a tab with no top frame yet.
func TestVaultFillAndCollectUseTopFrameVaultWorld(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := attachTestManager(t, stub)
	ctx := context.Background()
	tab, _, err := m.EnsureHeadless(ctx, "tab:1")
	if err != nil {
		t.Fatalf("EnsureHeadless: %v", err)
	}

	if err := tab.VaultFill(ctx, "u", "p", "http://example.test"); !errors.Is(err, errVaultNotReady) {
		t.Fatalf("fill before the top frame is known = %v, want errVaultNotReady", err)
	}

	tab.mu.Lock()
	tab.mainFrameID = "main"
	tab.mu.Unlock()
	tab.frameCtx.recordMeta(42, "main", vaultWorldName)
	tab.frameCtx.recordMeta(43, "child", vaultWorldName)
	tab.frameCtx.recordMeta(44, "main", "")

	var mu sync.Mutex
	var evalContexts []float64
	var evalExprs []string
	stub.SetResponder(func(method, _ string, params json.RawMessage) (any, string, bool) {
		if method != "Runtime.evaluate" {
			return nil, "", false
		}
		var p struct {
			Expression string  `json:"expression"`
			ContextID  float64 `json:"contextId"`
		}
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		evalContexts = append(evalContexts, p.ContextID)
		evalExprs = append(evalExprs, p.Expression)
		mu.Unlock()
		value := map[string]any{"ok": map[string]any{"filled": true}}
		if strings.Contains(p.Expression, ".collect") {
			value = map[string]any{"ok": map[string]any{"username": "u", "password": "p"}}
		}
		return map[string]any{"result": map[string]any{"value": value}}, "", true
	})

	if err := tab.VaultFill(ctx, "alice", "hunter2", "http://example.test"); err != nil {
		t.Fatalf("VaultFill: %v", err)
	}
	user, pass, err := tab.VaultCollect(ctx)
	if err != nil || user != "u" || pass != "p" {
		t.Fatalf("VaultCollect = %q, %q, %v", user, pass, err)
	}
	if err := tab.VaultFill(ctx, "alice", "", "http://example.test"); err == nil {
		t.Fatal("VaultFill with an empty password succeeded")
	}
	// An empty origin is refused before anything is evaluated in the page.
	if err := tab.VaultFill(ctx, "alice", "hunter2", ""); !errors.Is(err, ErrVaultOriginMismatch) {
		t.Fatalf("VaultFill with no origin = %v, want ErrVaultOriginMismatch", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(evalContexts) != 2 {
		t.Fatalf("Runtime.evaluate calls = %d, want 2 (fill and collect)", len(evalContexts))
	}
	for i, id := range evalContexts {
		if id != 42 {
			t.Fatalf("call %d ran in context %v, want the top frame's vault world (42)", i, id)
		}
	}
	if !strings.Contains(evalExprs[0], vaultObserverAPI+".fill") || !strings.Contains(evalExprs[0], `"alice"`) || !strings.Contains(evalExprs[0], `"http://example.test"`) {
		t.Fatalf("fill expression = %s", evalExprs[0])
	}
}

// The page's own origin check is the authority: a refusal reply maps to
// ErrVaultOriginMismatch, and a reply that does not confirm the fill is an error
// rather than a silent success.
func TestVaultFillReplyMustConfirmOrRefuse(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := attachTestManager(t, stub)
	ctx := context.Background()
	tab, _, err := m.EnsureHeadless(ctx, "tab:reply")
	if err != nil {
		t.Fatalf("EnsureHeadless: %v", err)
	}
	tab.mu.Lock()
	tab.mainFrameID = "main"
	tab.mu.Unlock()
	tab.frameCtx.recordMeta(42, "main", vaultWorldName)

	var mu sync.Mutex
	var reply any
	stub.SetResponder(func(method, _ string, _ json.RawMessage) (any, string, bool) {
		if method != "Runtime.evaluate" {
			return nil, "", false
		}
		mu.Lock()
		defer mu.Unlock()
		return map[string]any{"result": map[string]any{"value": map[string]any{"ok": reply}}}, "", true
	})

	mu.Lock()
	reply = map[string]any{"filled": false, "refused": "origin"}
	mu.Unlock()
	if err := tab.VaultFill(ctx, "alice", "hunter2", "http://example.test"); !errors.Is(err, ErrVaultOriginMismatch) {
		t.Fatalf("refused reply = %v, want ErrVaultOriginMismatch", err)
	}

	mu.Lock()
	reply = map[string]any{}
	mu.Unlock()
	err = tab.VaultFill(ctx, "alice", "hunter2", "http://example.test")
	if err == nil || errors.Is(err, ErrVaultOriginMismatch) {
		t.Fatalf("a reply that does not confirm the fill = %v, want a plain error", err)
	}
}

// A tab's vault world context is refused while only a child frame has one.
func TestVaultWorldContextNeedsTheTopFrame(t *testing.T) {
	tab := &Target{}
	tab.mainFrameID = "main"
	tab.frameCtx.recordMeta(7, "child", vaultWorldName)
	if _, err := tab.vaultWorldContext(); !errors.Is(err, errVaultNotReady) {
		t.Fatalf("vaultWorldContext with only a child-frame world = %v, want errVaultNotReady", err)
	}
}

// The observer is installed on the tab in the vault world: both bindings are
// scoped to that world, the script runs there for future documents, and the
// current document gets it through one explicit isolated world, after the
// bindings exist.
func TestAttachInstallsVaultObserverOnEveryTab(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	stub.SetResult("Page.getFrameTree", map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "main"}}})
	stub.SetResult("Page.createIsolatedWorld", map[string]any{"executionContextId": 9})
	m := attachTestManager(t, stub)
	ctx := context.Background()
	tab, _, err := m.EnsureHeadless(ctx, "tab:1")
	if err != nil {
		t.Fatalf("EnsureHeadless: %v", err)
	}

	bindings := map[string]bool{}
	firstBinding, isolated := -1, -1
	for i, c := range stub.Calls() {
		if c.SessionID != tab.sessionID {
			continue
		}
		switch c.Method {
		case "Runtime.addBinding":
			if paramOf(c, "executionContextName") == vaultWorldName {
				bindings[paramOf(c, "name")] = true
			}
			if firstBinding < 0 {
				firstBinding = i
			}
		case "Page.createIsolatedWorld":
			isolated = i
			if paramOf(c, "frameId") != "main" || paramOf(c, "worldName") != vaultWorldName {
				t.Fatalf("createIsolatedWorld params = %s", c.Params)
			}
		}
	}
	for _, name := range []string{vaultCaptureBinding, vaultRequestFillBinding} {
		if !bindings[name] {
			t.Fatalf("binding %s was not added in the vault world", name)
		}
	}
	scripts := 0
	for _, c := range stub.CallsFor("Page.addScriptToEvaluateOnNewDocument") {
		if c.SessionID == tab.sessionID && paramOf(c, "worldName") == vaultWorldName {
			scripts++
			if !strings.Contains(paramOf(c, "source"), "__ocodeVaultObserver") {
				t.Fatal("the vault world script is not the observer")
			}
		}
	}
	if scripts != 1 {
		t.Fatalf("vault world scripts = %d, want 1", scripts)
	}
	if isolated < 0 || firstBinding < 0 || isolated < firstBinding {
		t.Fatalf("the current document was set up before the bindings (binding at %d, world at %d)", firstBinding, isolated)
	}
	evaluated := false
	for _, c := range stub.CallsFor("Runtime.evaluate") {
		if c.SessionID == tab.sessionID && strings.Contains(string(c.Params), `"contextId":9`) {
			evaluated = true
		}
	}
	if !evaluated {
		t.Fatal("the observer was not run in the current document's vault world")
	}
}

// A binding from a context that is not the top frame's vault world is dropped,
// and so is a malformed or empty capture. Only the valid capture reaches the
// sink, and the log never carries the password or the username.
func TestVaultBindingsRouteOnlyFromTopFrameVaultWorld(t *testing.T) {
	var logBuf bytes.Buffer
	m := NewAttachManager(ManagerOptions{Log: log.New(&logBuf, "", 0)},
		func(context.Context) (*Conn, error) { return nil, errors.New("unused") })
	tab := &Target{manager: m, sessionID: "s1", mainFrameID: "main"}
	tab.frameCtx.recordMeta(1, "main", vaultWorldName)
	tab.frameCtx.recordMeta(2, "child", vaultWorldName)
	tab.frameCtx.recordMeta(3, "main", "")
	sink := &vaultSinkFake{}
	tab.sink = sink

	event := func(name, payload string, ctx int64) json.RawMessage {
		b, err := json.Marshal(map[string]any{"name": name, "payload": payload, "executionContextId": ctx})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	good := `{"username":"alice","password":"hunter2"}`
	ch := make(chan json.RawMessage, 32)
	ch <- event(vaultCaptureBinding, good, 2)                                                    // child frame's vault world
	ch <- event(vaultCaptureBinding, good, 3)                                                    // top frame, main world
	ch <- event(vaultCaptureBinding, good, 99)                                                   // unknown context
	ch <- event(vaultRequestFillBinding, "{}", 2)                                                // child frame fill request
	ch <- event(vaultCaptureBinding, `{"username":"alice","password":""}`, 1)                    // empty password
	ch <- event(vaultCaptureBinding, `{"username":"alice","password":"hunter2"`, 1)              // truncated
	ch <- event(vaultCaptureBinding, `{"username":"alice","password":5}`, 1)                     // wrong type
	ch <- event(vaultCaptureBinding, `{"username":"alice","password":"hunter2","extra":"x"}`, 1) // unknown key
	ch <- event(vaultCaptureBinding, `{"username":"alice","password":"hunter2"}trailing`, 1)     // trailing data
	ch <- event("someOtherBinding", good, 1)                                                     // not a vault name
	ch <- event(vaultCaptureBinding, good, 1)                                                    // valid
	ch <- event(vaultRequestFillBinding, "{}", 1)                                                // valid fill request
	close(ch)
	tab.handleBindingCalled(ch)

	sink.mu.Lock()
	captured, fills := sink.captured, sink.fills
	sink.mu.Unlock()
	if len(captured) != 1 || captured[0] != [2]string{"alice", "hunter2"} {
		t.Fatalf("captured = %v, want exactly the one valid capture", captured)
	}
	if fills != 1 {
		t.Fatalf("fill requests = %d, want 1", fills)
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "dropped") {
		t.Fatal("dropped bindings were not logged")
	}
	for _, secret := range []string{"hunter2", "alice"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("the log carries %q", secret)
		}
	}
}

func TestParseVaultCapture(t *testing.T) {
	cases := []struct {
		name, payload string
		ok            bool
		user, pass    string
	}{
		{"valid", `{"username":"alice","password":"p1"}`, true, "alice", "p1"},
		{"empty username is allowed", `{"username":"","password":"p1"}`, true, "", "p1"},
		{"empty password", `{"username":"alice","password":""}`, false, "", ""},
		{"missing password", `{"username":"alice"}`, false, "", ""},
		{"missing username", `{"password":"p1"}`, false, "", ""},
		{"number password", `{"username":"alice","password":1}`, false, "", ""},
		{"unknown key", `{"username":"alice","password":"p1","x":1}`, false, "", ""},
		{"trailing data", `{"username":"alice","password":"p1"} {}`, false, "", ""},
		{"not an object", `["alice","p1"]`, false, "", ""},
		{"null", `null`, false, "", ""},
		{"empty", ``, false, "", ""},
		{"truncated", `{"username":"alice","password":"p1"`, false, "", ""},
	}
	for _, c := range cases {
		user, pass, ok := parseVaultCapture(c.payload)
		if ok != c.ok || user != c.user || pass != c.pass {
			t.Errorf("%s: parseVaultCapture = (%q, %q, %v), want (%q, %q, %v)", c.name, user, pass, ok, c.user, c.pass, c.ok)
		}
	}
	big := `{"username":"a","password":"` + strings.Repeat("x", vaultPayloadMax) + `"}`
	if _, _, ok := parseVaultCapture(big); ok {
		t.Error("an oversize capture was accepted")
	}
}

// The observer reports only through the vault bindings, and its API is a frozen
// global on the isolated world. The source must name both bindings it calls.
func TestVaultObserverSourceNamesItsBindings(t *testing.T) {
	for _, name := range []string{vaultCaptureBinding, vaultRequestFillBinding} {
		if !strings.Contains(vaultObserverSource, name) {
			t.Fatalf("observer source does not call %s", name)
		}
	}
	if !strings.Contains(vaultObserverSource, "window.top !== window") {
		t.Fatal("observer source does not limit itself to the top frame")
	}
	if !strings.Contains(vaultObserverSource, `"__ocodeVaultObserver"`) {
		t.Fatal("observer source does not publish the vault API the Go side calls")
	}
}
