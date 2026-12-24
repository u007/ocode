package cdp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testSink records calls.
type testSink struct {
	mu     sync.Mutex
	frames []struct {
		w, h uint32
		data []byte
	}
	consoles []ConsoleEvent
	networks []NetworkEvent
	errors   []string
}

func (s *testSink) Frame(w, h uint32, jpeg []byte) {
	s.mu.Lock()
	s.frames = append(s.frames, struct {
		w, h uint32
		data []byte
	}{w, h, jpeg})
	s.mu.Unlock()
}
func (s *testSink) Console(e ConsoleEvent) {
	s.mu.Lock()
	s.consoles = append(s.consoles, e)
	s.mu.Unlock()
}
func (s *testSink) Network(e NetworkEvent) {
	s.mu.Lock()
	s.networks = append(s.networks, e)
	s.mu.Unlock()
}
func (s *testSink) Performance(metrics map[string]float64) {
	// Record for test assertions if needed.
}
func (s *testSink) Error(msg string) {
	s.mu.Lock()
	s.errors = append(s.errors, msg)
	s.mu.Unlock()
}
func (s *testSink) getErrors() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]string, len(s.errors))
	copy(cp, s.errors)
	return cp
}
func (s *testSink) getFrames() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.frames)
}
func (s *testSink) getConsoles() []ConsoleEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]ConsoleEvent, len(s.consoles))
	copy(cp, s.consoles)
	return cp
}

type navCollector struct {
	mu sync.Mutex
	v  []NavEvent
}

func (n *navCollector) emit(e NavEvent) { n.mu.Lock(); n.v = append(n.v, e); n.mu.Unlock() }
func (n *navCollector) get() []NavEvent {
	n.mu.Lock()
	defer n.mu.Unlock()
	cp := make([]NavEvent, len(n.v))
	copy(cp, n.v)
	return cp
}
func (n *navCollector) reset() { n.mu.Lock(); n.v = nil; n.mu.Unlock() }

func TestManager_MaybeRegisterNewTabIgnoresAttachEcho(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := NewManager(ManagerOptions{EmitNewTab: func(NewTabEvent) { t.Error("unexpected new-tab event") }})
	m.pending["target-pending"] = "tab:pending"
	m.targets["tab:registered"] = &Target{targetID: "target-registered"}

	m.maybeRegisterNewTab("target-pending", "page", "https://pending.example", "ctx", "sess", stub.Conn())
	m.maybeRegisterNewTab("target-registered", "page", "https://registered.example", "ctx", "sess", stub.Conn())

	if got := len(m.targets); got != 1 {
		t.Fatalf("target count changed for Attach echoes: got %d, want 1", got)
	}
	if got := len(m.pending); got != 1 {
		t.Fatalf("pending target count changed for Attach echoes: got %d, want 1", got)
	}
}

func TestManager_MaybeRegisterNewTabEmitsSpontaneousPageOnce(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()

	var events []NewTabEvent
	m := NewManager(ManagerOptions{EmitNewTab: func(event NewTabEvent) {
		events = append(events, event)
	}})
	timerFired := make(chan struct{})
	m.idleTimer = time.AfterFunc(time.Hour, func() { close(timerFired) })

	const (
		targetID  = "target-spontaneous"
		sessionID = "sess-spontaneous"
		pageURL   = "https://example.com/new"
	)
	m.maybeRegisterNewTab(targetID, "page", pageURL, "ctx-spontaneous", sessionID, stub.Conn())
	m.maybeRegisterNewTab(targetID, "page", pageURL, "ctx-spontaneous", sessionID, stub.Conn())

	if len(events) != 1 {
		t.Fatalf("new-tab event count: got %d, want 1", len(events))
	}
	if !strings.HasPrefix(events[0].StateKey, "tab:") {
		t.Errorf("state key = %q, want tab: prefix", events[0].StateKey)
	}
	if events[0].URL != pageURL {
		t.Errorf("event URL = %q, want %q", events[0].URL, pageURL)
	}
	if got := len(m.targets); got != 1 {
		t.Fatalf("target count: got %d, want 1", got)
	}
	if got := len(m.pending); got != 0 {
		t.Fatalf("pending target count: got %d, want 0", got)
	}
	m.mu.Lock()
	idleTimerCleared := m.idleTimer == nil
	m.mu.Unlock()
	if !idleTimerCleared {
		t.Error("spontaneous tab did not clear the idle timer")
	}

	for _, method := range []string{"Page.enable", "Runtime.enable", "Network.enable", "Performance.enable", "Page.addScriptToEvaluateOnNewDocument"} {
		var calls []stubCall
		for _, c := range stub.CallsFor(method) {
			// The vault observer registers its own script under a worldName; this
			// check counts only the select picker's document script.
			if method == "Page.addScriptToEvaluateOnNewDocument" && paramOf(c, "worldName") != "" {
				continue
			}
			calls = append(calls, c)
		}
		if len(calls) != 1 {
			t.Errorf("%s call count: got %d, want 1", method, len(calls))
			continue
		}
		if calls[0].SessionID != sessionID {
			t.Errorf("%s session ID = %q, want %q", method, calls[0].SessionID, sessionID)
		}
	}
}

func TestManager_MaybeRegisterNewTabIgnoresNonPageOrEmptyTarget(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()

	var events []NewTabEvent
	m := NewManager(ManagerOptions{EmitNewTab: func(event NewTabEvent) {
		events = append(events, event)
	}})
	tests := []struct {
		name       string
		targetID   string
		targetType string
		sessionID  string
	}{
		{name: "non-page", targetID: "target-iframe", targetType: "iframe", sessionID: "sess-iframe"},
		{name: "empty target ID", targetType: "page", sessionID: "sess-empty-target"},
		{name: "empty session ID", targetID: "target-no-session", targetType: "page"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m.maybeRegisterNewTab(tt.targetID, tt.targetType, "https://example.com", "ctx", tt.sessionID, stub.Conn())
		})
	}

	if len(events) != 0 {
		t.Fatalf("new-tab event count: got %d, want 0", len(events))
	}
	if len(m.targets) != 0 {
		t.Fatalf("target count: got %d, want 0", len(m.targets))
	}
	if len(m.pending) != 0 {
		t.Fatalf("pending target count: got %d, want 0", len(m.pending))
	}
}

func (s *testSink) getNetworks() []NetworkEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]NetworkEvent, len(s.networks))
	copy(cp, s.networks)
	return cp
}

func newTestManager(t *testing.T, stub *stubChrome, emit func(NavEvent), lg *log.Logger) *Manager {
	t.Helper()
	m := NewManager(ManagerOptions{EmitNav: emit, Log: lg})
	exited := make(chan int)
	m.SetLauncher(func(ctx context.Context) (*Conn, <-chan int, func(), error) {
		return stub.Conn(), exited, func() {}, nil
	})
	return m
}

func TestManager_LazyLaunch(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	lg := log.New(&bytes.Buffer{}, "", 0)
	m := newTestManager(t, stub, nc.emit, lg)
	defer m.Close(context.Background())

	// NewManager should not have launched (no calls yet)
	if len(stub.Calls()) != 0 {
		t.Fatalf("expected no calls before Attach, got %d", len(stub.Calls()))
	}

	sink := &testSink{}
	ctx := context.Background()
	_, err := m.Attach(ctx, "k1", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	// Wait for async calls to be processed
	time.Sleep(50 * time.Millisecond)
	calls := stub.Calls()
	has := func(method string) bool {
		for _, c := range calls {
			if c.Method == method {
				return true
			}
		}
		return false
	}
	if !has("Target.createBrowserContext") {
		t.Error("missing createBrowserContext")
	}
	if !has("Target.createTarget") {
		t.Error("missing createTarget")
	}
	if !has("Target.attachToTarget") {
		t.Error("missing attachToTarget")
	}
	if !has("Target.setAutoAttach") {
		t.Error("missing setAutoAttach")
	}
	if !has("Page.enable") {
		t.Error("missing Page.enable")
	}
	if !has("Page.addScriptToEvaluateOnNewDocument") {
		t.Error("missing Page.addScriptToEvaluateOnNewDocument (in-page select picker)")
	}
	// Check proxyServer param
	for _, c := range calls {
		if c.Method == "Target.createBrowserContext" {
			var p map[string]string
			_ = json.Unmarshal(c.Params, &p)
			if p["proxyServer"] == "" {
				t.Error("proxyServer empty")
			}
			if p["proxyBypassList"] != "<-loopback>" {
				t.Errorf("proxyBypassList %q", p["proxyBypassList"])
			}
		}
	}
}

func TestManager_SecondAttachSameKeyReplacesSink(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	sink1 := &testSink{}
	_, err := m.Attach(ctx, "k1", sink1)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	before := len(stub.CallsFor("Target.createBrowserContext"))
	sink2 := &testSink{}
	_, err = m.Attach(ctx, "k1", sink2)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	after := len(stub.CallsFor("Target.createBrowserContext"))
	if after != before {
		t.Errorf("second Attach same key should not create new context: before %d after %d", before, after)
	}
	// Old sink should not receive frames; new sink should
	// Inject a frame for the session
	calls := stub.CallsFor("Target.attachToTarget")
	if len(calls) == 0 {
		t.Fatal("no attach")
	}
	// Find session via stub seq — we can inject on any session, but target's session is sess-<n>
	// Retrieve manager target's session
	m.mu.Lock()
	tgt := m.targets["k1"]
	m.mu.Unlock()
	if tgt == nil {
		t.Fatal("missing target")
	}
	stub.InjectEvent(tgt.sessionID, "Page.screencastFrame", map[string]any{
		"data": "aGVsbG8=", "sessionId": 1, "metadata": map[string]any{"deviceWidth": 10, "deviceHeight": 20},
	})
	time.Sleep(30 * time.Millisecond)
	sink1.mu.Lock()
	f1 := len(sink1.frames)
	sink1.mu.Unlock()
	if f1 != 0 {
		t.Error("old sink should not receive frames")
	}
	sink2.mu.Lock()
	f2 := len(sink2.frames)
	sink2.mu.Unlock()
	if f2 != 1 {
		t.Errorf("new sink frames %d want 1", f2)
	}
}

func TestManager_TwoKeysTwoContexts(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	_, _ = m.Attach(ctx, "k1", &testSink{})
	_, _ = m.Attach(ctx, "k2", &testSink{})
	time.Sleep(40 * time.Millisecond)
	if n := len(stub.CallsFor("Target.createBrowserContext")); n != 2 {
		t.Errorf("expected 2 contexts, got %d", n)
	}
}

func TestManager_Revoke(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	_, _ = m.Attach(ctx, "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	m.Revoke("k1")
	time.Sleep(30 * time.Millisecond)
	if !containsCall(stub.Calls(), "Target.closeTarget") {
		t.Error("Revoke should call closeTarget")
	}
	if !containsCall(stub.Calls(), "Target.disposeBrowserContext") {
		t.Error("Revoke should call disposeBrowserContext")
	}
	// revoke unknown no-op
	m.Revoke("unknown")
}

func TestManager_FindChromeFailure(t *testing.T) {
	var buf bytes.Buffer
	lg := log.New(&buf, "", 0)
	var nc navCollector
	m := NewManager(ManagerOptions{EmitNav: nc.emit, Log: lg})
	m.SetLauncher(func(ctx context.Context) (*Conn, <-chan int, func(), error) {
		return nil, nil, nil, ErrChromeNotFound
	})
	ctx := context.Background()
	_, err := m.Attach(ctx, "k1", &testSink{})
	if err == nil {
		t.Fatal("expected error")
	}
	if !containsNavError(nc.get(), "k1") {
		t.Error("expected EmitNav for k1")
	}
	// Second attach should not log second line
	_, _ = m.Attach(ctx, "k2", &testSink{})
	lines := bytes.Count(buf.Bytes(), []byte("\n"))
	if lines != 1 {
		t.Errorf("expected 1 log line, got %d: %q", lines, buf.String())
	}
}

func containsCall(calls []stubCall, method string) bool {
	for _, c := range calls {
		if c.Method == method {
			return true
		}
	}
	return false
}
func containsNavError(navs []NavEvent, key string) bool {
	for _, n := range navs {
		if n.StateKey == key && n.Error != "" {
			return true
		}
	}
	return false
}

// --- Task 4 tests ---

func TestManager_Navigate(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, err := m.Attach(ctx, "k1", &testSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	nc.reset()
	if err := tgt.Navigate(ctx, "https://example.com/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if !containsCall(stub.Calls(), "Page.navigate") {
		t.Error("expected Page.navigate")
	}
	// Immediate nav Status 0
	found := false
	for _, n := range nc.get() {
		if n.URL == "https://example.com/" && n.Status == 0 {
			found = true
		}
	}
	if !found {
		t.Errorf("expected immediate nav Status 0, got %v", nc.get())
	}
	// Simulate responseReceived for main document
	nc.reset()
	// Need main frame id; use target's mainFrameID or inject with any frame
	mm := tgt
	mm.mu.Lock()
	mf := mm.mainFrameID
	mm.mu.Unlock()
	if mf == "" {
		mf = "frame-main"
		// set it so handler matches
		mm.mu.Lock()
		mm.mainFrameID = mf
		mm.mu.Unlock()
	}
	stub.InjectEvent(tgt.sessionID, "Network.responseReceived", map[string]any{
		"requestId": "r1", "type": "Document", "frameId": mf,
		"response": map[string]any{"url": "https://example.com/", "status": 200},
	})
	time.Sleep(30 * time.Millisecond)
	found = false
	for _, n := range nc.get() {
		if n.URL == "https://example.com/" && n.Status == 200 {
			found = true
		}
	}
	if !found {
		t.Errorf("expected nav 200 after responseReceived, got %v", nc.get())
	}
}

// Chrome replies to Page.navigate only once the navigation commits, which
// can be AFTER Network.responseReceived for the document. The "loading"
// nav (Status 0) must still precede the 200 — otherwise the SPA applies
// them in arrival order and ends on loading=true forever.
func TestManager_NavigateEmitsLoadingBeforeResponse(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, err := m.Attach(ctx, "k1", &testSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	tgt.mu.Lock()
	tgt.mainFrameID = "frame-main"
	tgt.mu.Unlock()
	nc.reset()
	stub.beforeReply = func(method, sessionID string) {
		if method != "Page.navigate" {
			return
		}
		stub.InjectEvent(sessionID, "Network.responseReceived", map[string]any{
			"requestId": "r1", "type": "Document", "frameId": "frame-main",
			"response": map[string]any{"url": "https://example.com/", "status": 200},
		})
		time.Sleep(30 * time.Millisecond) // let the event be dispatched before the reply
	}
	if err := tgt.Navigate(ctx, "https://example.com/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	evs := nc.get()
	var statuses []int
	for _, e := range evs {
		if e.URL == "https://example.com/" {
			statuses = append(statuses, e.Status)
		}
	}
	if len(statuses) != 2 || statuses[0] != 0 || statuses[1] != 200 {
		t.Fatalf("expected nav statuses [0 200] in order, got %v (events %+v)", statuses, evs)
	}
}

func TestManager_LoadingFailed(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, _ := m.Attach(ctx, "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	// set main frame
	tgt.mu.Lock()
	tgt.mainFrameID = "mf1"
	tgt.mu.Unlock()
	nc.reset()
	stub.InjectEvent(tgt.sessionID, "Network.loadingFailed", map[string]any{
		"requestId": "r1", "type": "Document", "frameId": "mf1", "errorText": "net::ERR_NAME_NOT_RESOLVED",
	})
	time.Sleep(30 * time.Millisecond)
	if len(nc.get()) == 0 || nc.get()[0].Error == "" {
		t.Fatalf("expected nav error, got %v", nc.get())
	}
	if !containsStr(nc.get()[0].Error, "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("error %q", nc.get()[0].Error)
	}
	// Tunnel error maps to not reachable
	nc.reset()
	stub.InjectEvent(tgt.sessionID, "Network.loadingFailed", map[string]any{
		"requestId": "r2", "type": "Document", "frameId": "mf1", "errorText": "net::ERR_TUNNEL_CONNECTION_FAILED",
	})
	time.Sleep(30 * time.Millisecond)
	if len(nc.get()) == 0 || !containsStr(nc.get()[0].Error, "not reachable from Chrome mode") {
		t.Errorf("expected tunnel mapping, got %v", nc.get())
	}
}

func TestManager_NavigateBadScheme(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	before := len(stub.Calls())
	for _, url := range []string{"file:///etc/passwd", "javascript:1", "data:text/html,hi", "chrome://settings"} {
		if err := tgt.Navigate(context.Background(), url); err == nil {
			t.Errorf("expected ErrBadScheme for %q", url)
		}
	}
	if len(stub.Calls()) != before {
		t.Error("bad scheme should not call CDP")
	}
}

func TestManager_FrameNavigatedBadScheme(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	tgt.mu.Lock()
	tgt.mainFrameID = "mf1"
	tgt.mu.Unlock()
	stub.InjectEvent(tgt.sessionID, "Page.frameNavigated", map[string]any{
		"frame": map[string]any{"id": "mf1", "url": "file:///etc/passwd"},
	})
	time.Sleep(40 * time.Millisecond)
	if !containsCall(stub.Calls(), "Page.navigate") {
		t.Error("expected navigate to about:blank")
	}
	// Check that nav error emitted
	found := false
	for _, n := range nc.get() {
		if n.Error != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected nav error for bad scheme")
	}
}

// Chrome renders its internal navigation-error page at
// chrome-error://chromewebdata/ when a load fails (proxy/TLS/DNS error). That
// must NOT be treated as an unsupported user scheme: the real error is already
// emitted via Network.loadingFailed, and blanking the page would hide it.
// Covers both event orderings (loadingFailed before/after frameNavigated)
// since CDP does not guarantee their relative arrival order.
func TestManager_FrameNavigatedChromeError(t *testing.T) {
	tryOrder := func(t *testing.T, loadingFailedFirst bool) {
		t.Helper()
		stub := newStubChrome()
		defer stub.Close()
		var nc navCollector
		m := newTestManager(t, stub, nc.emit, nil)
		defer m.Close(context.Background())
		tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
		time.Sleep(30 * time.Millisecond)
		tgt.mu.Lock()
		tgt.mainFrameID = "mf1"
		tgt.mu.Unlock()
		if err := tgt.Navigate(context.Background(), "https://yahoo.com"); err != nil {
			t.Fatalf("Navigate: %v", err)
		}
		navBefore := len(stub.CallsFor("Page.navigate"))

		loadingFailed := func() {
			stub.InjectEvent(tgt.sessionID, "Network.loadingFailed", map[string]any{
				"requestId": "r1", "type": "Document", "frameId": "mf1", "errorText": "net::ERR_PROXY_CONNECTION_FAILED",
			})
		}
		frameNavigated := func() {
			stub.InjectEvent(tgt.sessionID, "Page.frameNavigated", map[string]any{
				"frame": map[string]any{"id": "mf1", "url": "chrome-error://chromewebdata/"},
			})
		}
		if loadingFailedFirst {
			loadingFailed()
			frameNavigated()
		} else {
			frameNavigated()
			loadingFailed()
		}
		time.Sleep(40 * time.Millisecond)

		if got := len(stub.CallsFor("Page.navigate")); got != navBefore {
			t.Errorf("chrome-error page must not be blanked via Page.navigate: got %d calls, want %d", got, navBefore)
		}
		for _, n := range nc.get() {
			if containsStr(n.Error, "unsupported URL scheme") {
				t.Errorf("chrome-error page must not emit unsupported URL scheme, got error %q", n.Error)
			}
		}
		// The genuine loadingFailed error must still be observable.
		found := false
		for _, n := range nc.get() {
			if containsStr(n.Error, "ERR_PROXY_CONNECTION_FAILED") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected real loadingFailed error to survive, got %v", nc.get())
		}
	}

	t.Run("loadingFailed_first", func(t *testing.T) { tryOrder(t, true) })
	t.Run("frameNavigated_first", func(t *testing.T) { tryOrder(t, false) })
}

func TestManager_NavigatedWithinDocument(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	tgt.mu.Lock()
	tgt.mainFrameID = "mf1"
	tgt.mu.Unlock()
	stub.InjectEvent(tgt.sessionID, "Page.navigatedWithinDocument", map[string]any{
		"frameId": "mf1", "url": "https://example.com/#hash",
	})
	time.Sleep(30 * time.Millisecond)
	found := false
	for _, n := range nc.get() {
		if n.URL == "https://example.com/#hash" && n.Status == 200 && n.Kind == "same-document" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected navigatedWithinDocument nav, got %v", nc.get())
	}
}

func TestManager_BackForwardReload(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	// Our stub for getNavigationHistory returns empty; Back should not error
	if err := tgt.Back(context.Background()); err != nil {
		t.Fatalf("Back: %v", err)
	}
	if err := tgt.Forward(context.Background()); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if err := tgt.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	// Check calls
	if !containsCall(stub.Calls(), "Page.getNavigationHistory") {
		t.Error("missing getNavigationHistory")
	}
	if !containsCall(stub.Calls(), "Page.reload") {
		t.Error("missing reload")
	}
}

func containsStr(s, sub string) bool { return bytes.Contains([]byte(s), []byte(sub)) }

// --- Task 5 tests ---

func TestManager_ScreencastStart(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	_, _ = m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(40 * time.Millisecond)
	calls := stub.Calls()
	// Find order of stop then start
	var stopIdx, startIdx = -1, -1
	for i, c := range calls {
		if c.Method == "Page.stopScreencast" && stopIdx == -1 {
			stopIdx = i
		}
		if c.Method == "Page.startScreencast" && startIdx == -1 {
			startIdx = i
		}
	}
	if stopIdx == -1 || startIdx == -1 {
		t.Fatalf("missing screencast calls: stop %d start %d", stopIdx, startIdx)
	}
	if stopIdx > startIdx {
		t.Error("stop should come before start")
	}
	// Check defaults
	for _, c := range calls {
		if c.Method == "Page.startScreencast" {
			var p map[string]any
			_ = json.Unmarshal(c.Params, &p)
			if p["format"] != "jpeg" {
				t.Errorf("format %v", p["format"])
			}
			if p["quality"] != float64(DefaultScreencastQuality) {
				t.Errorf("quality %v", p["quality"])
			}
			if p["maxWidth"] != float64(1280) || p["maxHeight"] != float64(800) {
				t.Errorf("max dims %v %v", p["maxWidth"], p["maxHeight"])
			}
		}
	}
}

func TestManager_ScreencastQualityOption(t *testing.T) {
	m := NewManager(ManagerOptions{})
	if got := m.effectiveQuality(); got != DefaultScreencastQuality {
		t.Fatalf("default quality = %d, want %d", got, DefaultScreencastQuality)
	}
	m = NewManager(ManagerOptions{ScreencastQuality: 95})
	if got := m.effectiveQuality(); got != 95 {
		t.Fatalf("quality = %d, want 95", got)
	}
	m = NewManager(ManagerOptions{ScreencastQuality: 500})
	if got := m.effectiveQuality(); got != 100 {
		t.Fatalf("clamped quality = %d, want 100", got)
	}
	m.SetScreencastQuality(60)
	if got := m.effectiveQuality(); got != 60 {
		t.Fatalf("live quality = %d, want 60", got)
	}
	m.SetScreencastQuality(0)
	if got := m.effectiveQuality(); got != DefaultScreencastQuality {
		t.Fatalf("reset quality = %d, want %d", got, DefaultScreencastQuality)
	}
}

func TestManager_ScreencastFrame(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	sink := &testSink{}
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", sink)
	time.Sleep(30 * time.Millisecond)
	// clear calls after attach
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	stub.InjectEvent(tgt.sessionID, "Page.screencastFrame", map[string]any{
		"data": "aGVsbG8=", "sessionId": 7, "metadata": map[string]any{"deviceWidth": 1280, "deviceHeight": 800},
	})
	time.Sleep(40 * time.Millisecond)
	sink.mu.Lock()
	f := append([]struct {
		w, h uint32
		data []byte
	}(nil), sink.frames...)
	sink.mu.Unlock()
	if len(f) != 1 {
		t.Fatalf("frames %d", len(f))
	}
	if f[0].w != 1280 || f[0].h != 800 {
		t.Errorf("dims %d %d", f[0].w, f[0].h)
	}
	// Ack should have been sent after sink
	found := false
	for _, c := range stub.Calls() {
		if c.Method == "Page.screencastFrameAck" {
			var p map[string]int
			_ = json.Unmarshal(c.Params, &p)
			if p["sessionId"] == 7 {
				found = true
			}
		}
	}
	if !found {
		t.Error("missing screencastFrameAck")
	}
}

func TestManager_Resize(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	// clear
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	if err := tgt.Resize(context.Background(), 1000, 600, 2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if !containsCall(stub.Calls(), "Emulation.setDeviceMetricsOverride") {
		t.Error("missing setDeviceMetricsOverride")
	}
	// check params
	for _, c := range stub.Calls() {
		if c.Method == "Emulation.setDeviceMetricsOverride" {
			var p map[string]any
			_ = json.Unmarshal(c.Params, &p)
			if p["width"] != float64(1000) || p["height"] != float64(600) || p["deviceScaleFactor"] != float64(2) {
				t.Errorf("metrics %v", p)
			}
		}
		if c.Method == "Page.startScreencast" {
			var p map[string]any
			_ = json.Unmarshal(c.Params, &p)
			if p["maxWidth"] != float64(2000) || p["maxHeight"] != float64(1200) {
				t.Errorf("resize screencast dims %v", p)
			}
		}
	}
}

func TestManager_MouseKey(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	_ = tgt.Mouse(context.Background(), MouseEvent{Kind: "down", X: 10, Y: 20, Button: "left", ClickCount: 1})
	time.Sleep(20 * time.Millisecond)
	if !containsCall(stub.Calls(), "Input.dispatchMouseEvent") {
		t.Error("missing mouse")
	}
	for _, c := range stub.Calls() {
		if c.Method == "Input.dispatchMouseEvent" {
			var p map[string]any
			_ = json.Unmarshal(c.Params, &p)
			if p["type"] != "mousePressed" {
				t.Errorf("type %v", p["type"])
			}
		}
	}
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	_ = tgt.Key(context.Background(), KeyEvent{Kind: "down", Key: "a", Code: "KeyA", Text: "a"})
	time.Sleep(20 * time.Millisecond)
	found := false
	for _, c := range stub.Calls() {
		if c.Method == "Input.dispatchKeyEvent" {
			var p map[string]any
			_ = json.Unmarshal(c.Params, &p)
			// keyDown carrying "text" makes Chromium insert the character
			// itself; the frontend sends no separate "char" event. VK code
			// must ride along or Chrome treats the key as unnamed.
			if p["type"] == "keyDown" && p["text"] == "a" && p["windowsVirtualKeyCode"] == float64(65) {
				found = true
			}
		}
	}
	if !found {
		t.Error("missing keyDown with text and VK 65")
	}
}

func TestManager_Detach(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	sink := &testSink{}
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", sink)
	time.Sleep(30 * time.Millisecond)
	tgt.Detach()
	time.Sleep(20 * time.Millisecond)
	if !containsCall(stub.Calls(), "Page.stopScreencast") {
		t.Error("detach should stop screencast")
	}
	// After detach, frames not delivered
	stub.InjectEvent(tgt.sessionID, "Page.screencastFrame", map[string]any{
		"data": "aGVsbG8=", "sessionId": 1, "metadata": map[string]any{"deviceWidth": 10, "deviceHeight": 10},
	})
	time.Sleep(20 * time.Millisecond)
	sink.mu.Lock()
	fc := len(sink.frames)
	sink.mu.Unlock()
	if fc != 0 {
		t.Errorf("frames after detach %d", fc)
	}
}

// --- Task 6 tests ---

func TestManager_Console(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	sink := &testSink{}
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", sink)
	time.Sleep(30 * time.Millisecond)
	stub.InjectEvent(tgt.sessionID, "Runtime.consoleAPICalled", map[string]any{
		"type": "warning", "args": []any{map[string]any{"value": "x"}, map[string]any{"description": "Object"}}, "timestamp": 1234,
	})
	time.Sleep(30 * time.Millisecond)
	sink.mu.Lock()
	cc := append([]ConsoleEvent(nil), sink.consoles...)
	sink.mu.Unlock()
	if len(cc) != 1 || cc[0].Level != "warn" {
		t.Fatalf("console %v", cc)
	}
	if len(cc[0].Args) != 2 || cc[0].Args[0] != "x" {
		t.Errorf("args %v", cc[0].Args)
	}
	// exception
	stub.InjectEvent(tgt.sessionID, "Runtime.exceptionThrown", map[string]any{
		"exceptionDetails": map[string]any{"text": "oops", "url": "https://x.com/app.js", "lineNumber": 10},
		"timestamp":        1235,
	})
	time.Sleep(30 * time.Millisecond)
	sink.mu.Lock()
	cc2 := append([]ConsoleEvent(nil), sink.consoles...)
	sink.mu.Unlock()
	if len(cc2) != 2 || cc2[1].Level != "error" {
		t.Fatalf("exception %v", cc2)
	}
	if !containsStr(cc2[1].Args[0], "oops") {
		t.Errorf("exception text %v", sink.consoles[1].Args)
	}
}

func TestManager_NetworkTelemetry(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	sink := &testSink{}
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", sink)
	time.Sleep(30 * time.Millisecond)
	stub.InjectEvent(tgt.sessionID, "Network.requestWillBeSent", map[string]any{
		"requestId": "r1", "request": map[string]any{"url": "https://example.com/a", "method": "GET"},
	})
	time.Sleep(20 * time.Millisecond)
	stub.InjectEvent(tgt.sessionID, "Network.responseReceived", map[string]any{
		"requestId": "r1", "type": "Other", "frameId": "f1",
		"response": map[string]any{"url": "https://example.com/a", "status": 200, "headers": map[string]any{"content-type": "text/html"}},
	})
	time.Sleep(20 * time.Millisecond)
	// loadingFinished triggers the correlated emission.
	stub.InjectEvent(tgt.sessionID, "Network.loadingFinished", map[string]any{
		"requestId": "r1", "encodedDataLength": 1234,
	})
	time.Sleep(30 * time.Millisecond)
	sink.mu.Lock()
	nn := append([]NetworkEvent(nil), sink.networks...)
	sink.mu.Unlock()
	if len(nn) < 1 {
		t.Fatalf("networks %d", len(nn))
	}
	found := false
	for _, n := range nn {
		if n.URL == "https://example.com/a" && n.Status == 200 {
			if n.DurationMs < 0 {
				t.Error("duration negative")
			}
			if n.Size != 1234 {
				t.Errorf("size = %d, want 1234", n.Size)
			}
			if n.ContentType != "text/html" {
				t.Errorf("contentType = %q, want text/html", n.ContentType)
			}
			if n.RequestID != "r1" {
				t.Errorf("requestId = %q, want r1", n.RequestID)
			}
			if n.Method != "GET" {
				t.Errorf("method = %q, want GET", n.Method)
			}
			found = true
		}
	}
	if !found {
		t.Error("missing network 200")
	}
	// loadingFailed tunnel → blocked
	stub.InjectEvent(tgt.sessionID, "Network.requestWillBeSent", map[string]any{
		"requestId": "r2", "request": map[string]any{"url": "http://10.0.0.1/", "method": "GET"},
	})
	time.Sleep(10 * time.Millisecond)
	stub.InjectEvent(tgt.sessionID, "Network.loadingFailed", map[string]any{
		"requestId": "r2", "type": "Other", "errorText": "net::ERR_TUNNEL_CONNECTION_FAILED",
	})
	time.Sleep(30 * time.Millisecond)
	sink.mu.Lock()
	nn2 := append([]NetworkEvent(nil), sink.networks...)
	sink.mu.Unlock()
	found = false
	for _, n := range nn2 {
		if n.Blocked == "private address" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected blocked private address, got %v", nn2)
	}
}

func TestManager_AutoAttach(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	_, _ = m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(40 * time.Millisecond)
	// Inject attachedToTarget waitingForDebugger
	stub.InjectEvent("", "Target.attachedToTarget", map[string]any{
		"sessionId": "W1", "waitingForDebugger": true,
	})
	time.Sleep(40 * time.Millisecond)
	if !containsCall(stub.Calls(), "Runtime.runIfWaitingForDebugger") {
		t.Error("missing runIfWaitingForDebugger")
	}
}

func TestManager_TargetCrashed(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	sink := &testSink{}
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", sink)
	time.Sleep(30 * time.Millisecond)
	stub.InjectEvent("", "Target.targetCrashed", map[string]any{
		"targetId": tgt.targetID, "status": "crashed",
	})
	time.Sleep(40 * time.Millisecond)
	sink.mu.Lock()
	errCopy := append([]string(nil), sink.errors...)
	sink.mu.Unlock()
	if len(errCopy) == 0 || errCopy[0] != "target crashed" {
		t.Errorf("sink errors %v", errCopy)
	}
	ng := nc.get()
	if len(ng) == 0 || ng[len(ng)-1].Error != "target crashed" {
		t.Errorf("navs %v", ng)
	}
	// Next attach for same key should create fresh target
	before := len(stub.CallsFor("Target.createBrowserContext"))
	_, _ = m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	after := len(stub.CallsFor("Target.createBrowserContext"))
	if after != before+1 {
		t.Errorf("expected fresh context after crash: before %d after %d", before, after)
	}
}

func TestManager_ChromeExit(t *testing.T) {
	stub1 := newStubChrome()
	stub2 := newStubChrome()
	var launchCount int
	var currentStub *stubChrome = stub1
	m := NewManager(ManagerOptions{EmitNav: func(e NavEvent) {}, Log: log.New(&bytes.Buffer{}, "", 0)})
	exited := make(chan int)
	m.SetLauncher(func(ctx context.Context) (*Conn, <-chan int, func(), error) {
		launchCount++
		if launchCount == 1 {
			currentStub = stub1
		} else {
			currentStub = stub2
			exited = make(chan int)
		}
		return currentStub.Conn(), exited, func() {}, nil
	})
	// Attach two keys via first stub
	sink1 := &testSink{}
	sink2 := &testSink{}
	_, _ = m.Attach(context.Background(), "k1", sink1)
	_, _ = m.Attach(context.Background(), "k2", sink2)
	time.Sleep(40 * time.Millisecond)
	// Simulate exit by closing conn and firing exited
	_ = stub1.Conn().Close()
	close(exited)
	time.Sleep(60 * time.Millisecond)
	sink1.mu.Lock()
	e1 := append([]string(nil), sink1.errors...)
	sink1.mu.Unlock()
	if len(e1) == 0 || e1[0] != "chrome exited" {
		t.Errorf("sink1 %v", e1)
	}
	sink2.mu.Lock()
	e2 := append([]string(nil), sink2.errors...)
	sink2.mu.Unlock()
	if len(e2) == 0 {
		t.Errorf("sink2 %v", e2)
	}
	// Next attach should relaunch (launcher called twice)
	_, _ = m.Attach(context.Background(), "k3", &testSink{})
	time.Sleep(30 * time.Millisecond)
	if launchCount != 2 {
		t.Errorf("launchCount %d want 2", launchCount)
	}
	_ = m.Close(context.Background())
	stub1.Close()
	stub2.Close()
}

func TestManager_IdleReaper(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := NewManager(ManagerOptions{IdleTimeout: 50 * time.Millisecond, Log: log.New(&bytes.Buffer{}, "", 0)})
	exited := make(chan int)
	var cleanupCalled atomic.Bool
	m.SetLauncher(func(ctx context.Context) (*Conn, <-chan int, func(), error) {
		return stub.Conn(), exited, func() { cleanupCalled.Store(true) }, nil
	})
	_, _ = m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	m.Revoke("k1")
	time.Sleep(120 * time.Millisecond)
	if !cleanupCalled.Load() {
		t.Error("expected cleanup after idle timeout")
	}
	// Next attach should relaunch
	stub2 := newStubChrome()
	defer stub2.Close()
	exited2 := make(chan int)
	m.SetLauncher(func(ctx context.Context) (*Conn, <-chan int, func(), error) {
		return stub2.Conn(), exited2, func() {}, nil
	})
	_, err := m.Attach(context.Background(), "k2", &testSink{})
	if err != nil {
		t.Fatalf("relaunch after idle: %v", err)
	}
	_ = m.Close(context.Background())
}

// A policy 403 from the egress proxy carries X-Ocode-Blocked (readable by
// CDP even though CORS hides it from page JS for cross-origin fetches with
// ACAO:*): the network drawer row must surface it as Blocked.
func TestNetworkRowMarksProxyBlockedResponses(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())

	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:blk", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	stub.InjectEvent(tgt.sessionID, "Network.requestWillBeSent", map[string]any{
		"requestId": "R1", "request": map[string]any{"url": "http://10.0.0.1/", "method": "GET"},
	})
	stub.InjectEvent(tgt.sessionID, "Network.responseReceived", map[string]any{
		"requestId": "R1", "type": "Fetch",
		"response": map[string]any{
			"url": "http://10.0.0.1/", "status": 403,
			"headers": map[string]any{"X-Ocode-Blocked": "private address"},
		},
	})
	// loadingFinished triggers the correlated emission.
	stub.InjectEvent(tgt.sessionID, "Network.loadingFinished", map[string]any{
		"requestId": "R1", "encodedDataLength": 0,
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		var got *NetworkEvent
		for _, n := range sink.getNetworks() {
			if n.URL == "http://10.0.0.1/" && n.Status == 403 {
				nn := n
				got = &nn
				break
			}
		}
		if got != nil {
			if got.Blocked != "private address" {
				t.Fatalf("Blocked = %q, want %q; ev=%+v", got.Blocked, "private address", *got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no 403 network row for http://10.0.0.1/; rows=%+v", sink.getNetworks())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestNetworkRowMarksBlockedResponseInNormalOrder pins that the ordinary
// response-before-finish sequence still emits one complete row.
func TestNetworkRowMarksBlockedResponseInNormalOrder(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())

	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:blk-normal", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	chReq := make(chan json.RawMessage)
	chResp := make(chan json.RawMessage)
	chFinished := make(chan json.RawMessage)
	go tgt.handleRequestWillBeSent(chReq)
	go tgt.handleResponseReceived(chResp)
	go tgt.handleLoadingFinished(chFinished)

	chReq <- json.RawMessage(`{"requestId":"R2","request":{"url":"http://10.0.0.1/","method":"GET"}}`)
	waitPendingReq(t, tgt, "R2", func(pr *pendingReq) bool { return pr.URL != "" })
	chResp <- json.RawMessage(`{"requestId":"R2","type":"Fetch","response":{"url":"http://10.0.0.1/","status":403,"headers":{"X-Ocode-Blocked":"private address"}}}`)
	waitPendingReq(t, tgt, "R2", func(pr *pendingReq) bool { return pr.ResponseStatus == 403 })
	chFinished <- json.RawMessage(`{"requestId":"R2","encodedDataLength":0}`)

	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		var count int
		for _, n := range sink.getNetworks() {
			if n.RequestID == "R2" {
				count++
				if n.Status != 403 || n.Blocked != "private address" {
					t.Fatalf("row = %+v, want status 403 blocked private address", n)
				}
			}
		}
		if count == 1 {
			return
		}
		if count > 1 {
			t.Fatalf("emitted %d rows for R2, want one", count)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no network row for R2; rows=%+v", sink.getNetworks())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// newNetworkJoinTarget attaches a sink-backed target for direct join tests.
func newNetworkJoinTarget(t *testing.T, key string) (*Target, *testSink) {
	t.Helper()
	stub := newStubChrome()
	t.Cleanup(stub.Close)
	m := newTestManager(t, stub, nil, nil)
	t.Cleanup(func() { m.Close(context.Background()) })
	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), key, sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	return tgt, sink
}

const (
	joinRequest  = `{"requestId":"R1","request":{"url":"http://10.0.0.1/","method":"GET"}}`
	joinResponse = `{"requestId":"R1","type":"Fetch","response":{"url":"http://10.0.0.1/","status":403,"headers":{"X-Ocode-Blocked":"private address"}}}`
	joinFinished = `{"requestId":"R1","encodedDataLength":0}`
)

// TestNetworkRowJoinAllOrderings feeds all six event orders directly to the
// join handlers. Each must emit exactly one complete blocked-403 row.
func TestNetworkRowJoinAllOrderings(t *testing.T) {
	type step struct {
		name string
		run  func(*Target)
	}
	steps := []step{
		{"request", func(tg *Target) { tg.onRequestWillBeSent(json.RawMessage(joinRequest)) }},
		{"response", func(tg *Target) { tg.onResponseReceived(json.RawMessage(joinResponse)) }},
		{"finished", func(tg *Target) { tg.onLoadingFinished(json.RawMessage(joinFinished)) }},
	}
	var permute func(n int, used []bool, order []step, visit func([]step))
	permute = func(n int, used []bool, order []step, visit func([]step)) {
		if len(order) == n {
			cp := append([]step(nil), order...)
			visit(cp)
			return
		}
		for i, st := range steps {
			if used[i] {
				continue
			}
			used[i] = true
			permute(n, used, append(order, st), visit)
			used[i] = false
		}
	}
	permute(3, make([]bool, 3), nil, func(order []step) {
		name := order[0].name + "-" + order[1].name + "-" + order[2].name
		t.Run(name, func(t *testing.T) {
			tgt, sink := newNetworkJoinTarget(t, "tab:join-"+name)
			for _, st := range order {
				st.run(tgt)
			}
			rows := sink.getNetworks()
			var matching []NetworkEvent
			for _, n := range rows {
				if n.RequestID == "R1" {
					matching = append(matching, n)
				}
			}
			if len(matching) != 1 {
				t.Fatalf("rows=%+v, want exactly one for R1", rows)
			}
			got := matching[0]
			if got.URL != "http://10.0.0.1/" || got.Method != "GET" || got.Status != 403 || got.Blocked != "private address" {
				t.Fatalf("row = %+v", got)
			}
			tgt.pendingMu.Lock()
			left := len(tgt.pendingReqs)
			tgt.pendingMu.Unlock()
			if left != 0 {
				t.Fatalf("%d pending requests left behind", left)
			}
		})
	})
}

// TestNetworkRowDropsLateResponseAfterFallback pins that a response arriving
// after the bounded fallback cannot create a placeholder that never completes.
func TestNetworkRowDropsLateResponseAfterFallback(t *testing.T) {
	oldWait := networkResponseJoinWait
	networkResponseJoinWait = 20 * time.Millisecond
	defer func() { networkResponseJoinWait = oldWait }()

	tgt, sink := newNetworkJoinTarget(t, "tab:join-late")
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onLoadingFinished(json.RawMessage(joinFinished))

	deadline := time.Now().Add(500 * time.Millisecond)
	for len(sink.getNetworks()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	time.Sleep(50 * time.Millisecond)
	if n := len(sink.getNetworks()); n != 1 {
		t.Fatalf("rows = %d, want one after a late response", n)
	}
	tgt.pendingMu.Lock()
	left := len(tgt.pendingReqs)
	tgt.pendingMu.Unlock()
	if left != 0 {
		t.Fatalf("%d pending requests left behind", left)
	}
}

// TestNetworkRowFailedBeforeSent pins that loadingFailed before requestWillBeSent
// emits one failed row and drops the late request instead of leaving an orphan.
func TestNetworkRowFailedBeforeSent(t *testing.T) {
	tgt, sink := newNetworkJoinTarget(t, "tab:join-failed")
	tgt.onLoadingFailed(json.RawMessage(`{"requestId":"R1","type":"Fetch","errorText":"net::ERR_TUNNEL_CONNECTION_FAILED"}`))
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	rows := sink.getNetworks()
	if len(rows) != 1 || rows[0].Blocked != "private address" {
		t.Fatalf("rows = %+v, want one failed row blocked private address", rows)
	}
	if rows[0].URL != "http://10.0.0.1/" || rows[0].Method != "GET" {
		t.Fatalf("row = %+v, want URL http://10.0.0.1/ and method GET", rows[0])
	}
	tgt.pendingMu.Lock()
	left := len(tgt.pendingReqs)
	tgt.pendingMu.Unlock()
	if left != 0 {
		t.Fatalf("%d pending requests left behind", left)
	}
}

// TestNetworkRowRedirectUsesSecondURL pins that a redirect reusing the request
// id emits the final hop's URL.
func TestNetworkRowRedirectUsesSecondURL(t *testing.T) {
	tgt, sink := newNetworkJoinTarget(t, "tab:join-redirect")
	tgt.onRequestWillBeSent(json.RawMessage(`{"requestId":"R1","request":{"url":"http://first.test/","method":"GET"}}`))
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	tgt.onLoadingFinished(json.RawMessage(joinFinished))
	rows := sink.getNetworks()
	if len(rows) != 1 || rows[0].URL != "http://10.0.0.1/" || rows[0].Status != 403 {
		t.Fatalf("rows = %+v, want one row for the second hop", rows)
	}
}

// TestNetworkRowRedirectMergesFinishBeforeSecondRequest pins the redirect merge
// when the final hop's finish is handled before the redirect's requestWillBeSent.
func TestNetworkRowRedirectMergesFinishBeforeSecondRequest(t *testing.T) {
	tgt, sink := newNetworkJoinTarget(t, "tab:join-redirect-finish")
	tgt.onRequestWillBeSent(json.RawMessage(`{"requestId":"R1","request":{"url":"http://first.test/","method":"GET"}}`))
	tgt.onLoadingFinished(json.RawMessage(joinFinished))
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	assertOneRedirectRow(t, tgt, sink)
}

// TestNetworkRowRedirectMergesResponseBeforeSecondRequest pins the redirect
// merge when the final hop's response is handled before the redirect's
// requestWillBeSent.
func TestNetworkRowRedirectMergesResponseBeforeSecondRequest(t *testing.T) {
	tgt, sink := newNetworkJoinTarget(t, "tab:join-redirect-resp")
	tgt.onRequestWillBeSent(json.RawMessage(`{"requestId":"R1","request":{"url":"http://first.test/","method":"GET"}}`))
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onLoadingFinished(json.RawMessage(joinFinished))
	assertOneRedirectRow(t, tgt, sink)
}

// assertOneRedirectRow checks that a merged redirect emitted exactly one row
// for the final hop and left no pending entry behind.
func assertOneRedirectRow(t *testing.T, tgt *Target, sink *testSink) {
	t.Helper()
	rows := sink.getNetworks()
	if len(rows) != 1 || rows[0].URL != "http://10.0.0.1/" || rows[0].Status != 403 {
		t.Fatalf("rows = %+v, want one 403 row for the final hop", rows)
	}
	tgt.pendingMu.Lock()
	left := len(tgt.pendingReqs)
	tgt.pendingMu.Unlock()
	if left != 0 {
		t.Fatalf("%d pending requests left behind", left)
	}
}

// TestNetworkRowDurationFromCDPTimestamps pins DurationMs from the CDP
// timestamps, whichever of the request and the finish arrives first.
func TestNetworkRowDurationFromCDPTimestamps(t *testing.T) {
	reqTS := json.RawMessage(`{"requestId":"D1","timestamp":10.0,"request":{"url":"http://10.0.0.2/","method":"GET"}}`)
	resp := json.RawMessage(`{"requestId":"D1","type":"Fetch","response":{"url":"http://10.0.0.2/","status":200}}`)
	finTS := json.RawMessage(`{"requestId":"D1","timestamp":10.25,"encodedDataLength":0}`)
	orders := []struct {
		name  string
		steps []func(*Target)
	}{
		{"request-first", []func(*Target){
			func(tg *Target) { tg.onRequestWillBeSent(reqTS) },
			func(tg *Target) { tg.onResponseReceived(resp) },
			func(tg *Target) { tg.onLoadingFinished(finTS) },
		}},
		{"finished-first", []func(*Target){
			func(tg *Target) { tg.onLoadingFinished(finTS) },
			func(tg *Target) { tg.onResponseReceived(resp) },
			func(tg *Target) { tg.onRequestWillBeSent(reqTS) },
		}},
	}
	for _, o := range orders {
		t.Run(o.name, func(t *testing.T) {
			tgt, sink := newNetworkJoinTarget(t, "tab:dur-"+o.name)
			for _, st := range o.steps {
				st(tgt)
			}
			rows := sink.getNetworks()
			if len(rows) != 1 || rows[0].DurationMs != 250 {
				t.Fatalf("rows = %+v, want one row with DurationMs 250", rows)
			}
		})
	}
}

// TestNetworkRowLateMainDocumentStillNavs pins that a main-frame document
// response still drives the nav after its row was already emitted.
func TestNetworkRowLateMainDocumentStillNavs(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, log.New(&bytes.Buffer{}, "", 0))
	defer m.Close(context.Background())
	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:late-nav", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	tgt.mu.Lock()
	tgt.mainFrameID = "mf1"
	tgt.mu.Unlock()
	tgt.onRequestWillBeSent(json.RawMessage(joinRequest))
	tgt.onResponseReceived(json.RawMessage(joinResponse))
	tgt.onLoadingFinished(json.RawMessage(joinFinished))
	nc.reset()
	tgt.onResponseReceived(json.RawMessage(`{"requestId":"R1","type":"Document","frameId":"mf1","response":{"url":"http://10.0.0.1/","status":403}}`))
	found := false
	for _, n := range nc.get() {
		if n.URL == "http://10.0.0.1/" && n.Status == 403 {
			found = true
		}
	}
	if !found {
		t.Fatalf("nav events = %v, want a 403 nav after the row was emitted", nc.get())
	}
}

// TestPendingSweepRunsOnRequestPath pins that requestWillBeSent alone, with no
// terminal event, runs the stale-entry sweep.
func TestPendingSweepRunsOnRequestPath(t *testing.T) {
	tgt, _ := newNetworkJoinTarget(t, "tab:sweep-req")
	for i := 0; i < 250; i++ {
		tgt.onRequestWillBeSent(json.RawMessage(fmt.Sprintf(`{"requestId":"S%d","request":{"url":"http://10.0.0.4/","method":"GET"}}`, i)))
	}
	tgt.pendingMu.Lock()
	for _, pr := range tgt.pendingReqs {
		pr.StartTime = pr.StartTime.Add(-61 * time.Second)
	}
	tgt.pendingMu.Unlock()
	tgt.onRequestWillBeSent(json.RawMessage(`{"requestId":"S-last","request":{"url":"http://10.0.0.4/","method":"GET"}}`))
	tgt.pendingMu.Lock()
	left := len(tgt.pendingReqs)
	tgt.pendingMu.Unlock()
	if left > 1 {
		t.Fatalf("%d pending requests after the sweep, want only the newest", left)
	}
}

// waitPendingReq waits for a handler to reach a visible state instead of
// sleeping a fixed time, which is too short under -race.
func waitPendingReq(t *testing.T, tgt *Target, id string, check func(*pendingReq) bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		tgt.pendingMu.Lock()
		pr := tgt.pendingReqs[id]
		ok := pr != nil && check(pr)
		tgt.pendingMu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending request %s did not reach the expected state", id)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestNetworkRowEmittedOnceWhenResponseEventIsLost pins the bounded fallback:
// a finished request whose response event was dropped still emits one row.
func TestNetworkRowEmittedOnceWhenResponseEventIsLost(t *testing.T) {
	oldWait := networkResponseJoinWait
	networkResponseJoinWait = 20 * time.Millisecond
	defer func() { networkResponseJoinWait = oldWait }()

	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())

	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:blk-lost", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	chReq := make(chan json.RawMessage)
	chFinished := make(chan json.RawMessage)
	go tgt.handleRequestWillBeSent(chReq)
	go tgt.handleLoadingFinished(chFinished)

	chReq <- json.RawMessage(`{"requestId":"R3","request":{"url":"http://10.0.0.1/","method":"GET"}}`)
	waitPendingReq(t, tgt, "R3", func(pr *pendingReq) bool { return pr.URL != "" })
	chFinished <- json.RawMessage(`{"requestId":"R3","encodedDataLength":0}`)

	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		count := 0
		for _, n := range sink.getNetworks() {
			if n.RequestID == "R3" {
				count++
			}
		}
		if count == 1 {
			return
		}
		if count > 1 {
			t.Fatalf("emitted %d rows for R3, want one", count)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no network row for R3 after the fallback; rows=%+v", sink.getNetworks())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestNetworkRowMarksBlockedResponseWhenLoadingFinishesFirst pins the ordering
// bug that made the full-package test flaky: Network.loadingFinished can be
// handled before Network.responseReceived, and the terminal handler must not
// emit a status-0 row and drop the pending request before the 403 arrives.
func TestNetworkRowMarksBlockedResponseWhenLoadingFinishesFirst(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())

	sink := &testSink{}
	tgt, err := m.Attach(context.Background(), "tab:blk-order", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	chReq := make(chan json.RawMessage)
	chResp := make(chan json.RawMessage)
	chFinished := make(chan json.RawMessage)
	go tgt.handleRequestWillBeSent(chReq)
	go tgt.handleResponseReceived(chResp)
	go tgt.handleLoadingFinished(chFinished)

	chReq <- json.RawMessage(`{"requestId":"R1","request":{"url":"http://10.0.0.1/","method":"GET"}}`)
	waitPendingReq(t, tgt, "R1", func(pr *pendingReq) bool { return pr.URL != "" })
	chFinished <- json.RawMessage(`{"requestId":"R1","encodedDataLength":0}`)
	waitPendingReq(t, tgt, "R1", func(pr *pendingReq) bool { return pr.Finished })
	chResp <- json.RawMessage(`{"requestId":"R1","type":"Fetch","response":{"url":"http://10.0.0.1/","status":403,"headers":{"X-Ocode-Blocked":"private address"}}}`)

	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		var got *NetworkEvent
		for _, n := range sink.getNetworks() {
			if n.URL == "http://10.0.0.1/" && n.Status == 403 {
				nn := n
				got = &nn
				break
			}
		}
		if got != nil {
			if got.Blocked != "private address" {
				t.Fatalf("Blocked = %q, want %q", got.Blocked, "private address")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no 403 network row after the response arrived; rows=%+v", sink.getNetworks())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Navigating a target registers its top-level host with the egress proxy and
// toggles Security.setIgnoreCertificateErrors: on for loopback (self-signed
// dev servers, parity with local mode), off for everything else. Moving to a
// new host releases the previous one; Revoke releases the last.
func TestManager_NavigateLoopbackAllowsHostAndIgnoresCertErrors(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, err := m.Attach(ctx, "k1", &testSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)

	ignoreCalls := func() []bool {
		var out []bool
		for _, c := range stub.CallsFor("Security.setIgnoreCertificateErrors") {
			var p struct {
				Ignore bool `json:"ignore"`
			}
			_ = json.Unmarshal(c.Params, &p)
			out = append(out, p.Ignore)
		}
		return out
	}

	if err := tgt.Navigate(ctx, "https://localhost:3510/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := ignoreCalls(); len(got) != 1 || !got[0] {
		t.Fatalf("loopback nav: want [true], got %v", got)
	}
	if !m.proxy.hostAllowed(tabScope("", "k1"), "localhost", 3510) {
		t.Fatal("localhost:3510 should be allowed after nav")
	}

	if err := tgt.Navigate(ctx, "https://example.com/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := ignoreCalls(); len(got) != 2 || got[1] {
		t.Fatalf("public nav: want [true false], got %v", got)
	}
	if m.proxy.hostAllowed(tabScope("", "k1"), "localhost", 3510) {
		t.Fatal("localhost:3510 must be released after leaving it")
	}
	if !m.proxy.hostAllowed(tabScope("", "k1"), "example.com", 443) {
		t.Fatal("example.com:443 should be allowed while it is the top-level page")
	}

	// A main-frame navigation Chrome performs itself (redirect / link click)
	// updates the registration too.
	tgt.mu.Lock()
	mf := tgt.mainFrameID
	if mf == "" {
		mf = "frame-main"
		tgt.mainFrameID = mf
	}
	tgt.mu.Unlock()
	stub.InjectEvent(tgt.sessionID, "Page.frameNavigated", map[string]any{
		"frame": map[string]any{"id": mf, "url": "https://127.0.0.1:8443/app"},
	})
	time.Sleep(30 * time.Millisecond)
	if !m.proxy.hostAllowed(tabScope("", "k1"), "127.0.0.1", 8443) || m.proxy.hostAllowed(tabScope("", "k1"), "example.com", 443) {
		t.Fatal("frameNavigated must move the allowed host to 127.0.0.1:8443")
	}
	if got := ignoreCalls(); len(got) != 3 || !got[2] {
		t.Fatalf("loopback redirect: want trailing true, got %v", got)
	}

	m.Revoke("k1")
	if m.proxy.hostAllowed(tabScope("", "k1"), "127.0.0.1", 8443) {
		t.Fatal("Revoke must release the target's host")
	}
}

// chooserSink records file-chooser requests (FileChooserSink).
type chooserSink struct {
	testSink
	mu2      sync.Mutex
	choosers []bool
}

func (c *chooserSink) FileChooser(multiple bool) {
	c.mu2.Lock()
	c.choosers = append(c.choosers, multiple)
	c.mu2.Unlock()
}

func TestManager_FileChooserRoundTrip(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	sink := &chooserSink{}
	tgt, err := m.Attach(ctx, "k1", sink)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if !containsCall(stub.Calls(), "Page.setInterceptFileChooserDialog") {
		t.Fatal("expected Page.setInterceptFileChooserDialog on attach")
	}
	// Nothing pending yet.
	if err := m.SetFiles(ctx, "k1", []string{"/tmp/a"}); !errors.Is(err, ErrNoFileChooser) {
		t.Fatalf("SetFiles without chooser: err = %v, want ErrNoFileChooser", err)
	}
	if err := m.SetFiles(ctx, "nope", nil); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("SetFiles unknown key: err = %v, want ErrNoTarget", err)
	}

	stub.InjectEvent(tgt.sessionID, "Page.fileChooserOpened", map[string]any{
		"frameId": "f1", "mode": "selectMultiple", "backendNodeId": 42,
	})
	time.Sleep(30 * time.Millisecond)
	sink.mu2.Lock()
	got := append([]bool(nil), sink.choosers...)
	sink.mu2.Unlock()
	if len(got) != 1 || !got[0] {
		t.Fatalf("sink.FileChooser calls = %v, want [true]", got)
	}

	if err := m.SetFiles(ctx, "k1", []string{"/tmp/a.png", "/tmp/b.png"}); err != nil {
		t.Fatalf("SetFiles: %v", err)
	}
	calls := stub.CallsFor("DOM.setFileInputFiles")
	if len(calls) != 1 {
		t.Fatalf("DOM.setFileInputFiles calls = %d, want 1", len(calls))
	}
	var params struct {
		Files         []string `json:"files"`
		BackendNodeID int      `json:"backendNodeId"`
	}
	if err := json.Unmarshal(calls[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.BackendNodeID != 42 || len(params.Files) != 2 {
		t.Fatalf("params = %+v", params)
	}
	// Answered: a second answer has nothing to attach to.
	if err := m.SetFiles(ctx, "k1", []string{"/tmp/c"}); !errors.Is(err, ErrNoFileChooser) {
		t.Fatalf("second SetFiles: err = %v, want ErrNoFileChooser", err)
	}

	// selectSingle truncates to one file; cancel (nil) drops the chooser.
	stub.InjectEvent(tgt.sessionID, "Page.fileChooserOpened", map[string]any{
		"frameId": "f1", "mode": "selectSingle", "backendNodeId": 43,
	})
	time.Sleep(30 * time.Millisecond)
	if err := m.SetFiles(ctx, "k1", []string{"/tmp/a", "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	calls = stub.CallsFor("DOM.setFileInputFiles")
	_ = json.Unmarshal(calls[len(calls)-1].Params, &params)
	if len(params.Files) != 1 || params.BackendNodeID != 43 {
		t.Fatalf("selectSingle params = %+v", params)
	}
	stub.InjectEvent(tgt.sessionID, "Page.fileChooserOpened", map[string]any{
		"frameId": "f1", "mode": "selectSingle", "backendNodeId": 44,
	})
	time.Sleep(30 * time.Millisecond)
	if err := m.SetFiles(ctx, "k1", nil); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if n := len(stub.CallsFor("DOM.setFileInputFiles")); n != 2 {
		t.Fatalf("cancel must not call DOM.setFileInputFiles (calls=%d)", n)
	}
}

// A dev-server page (Vite module graph) fires hundreds of requests in one
// burst. Every Fetch.requestPaused MUST be answered with Fetch.continueRequest,
// or Chrome holds that request forever and the page never finishes loading.
// Regression: the paused-event subscription used to drop oldest-on-full while
// the handler did one blocking round trip per event, so a burst lost requests.
func TestManager_RequestPausedBurstContinuesEveryRequest(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, err := m.Attach(ctx, "k1", &testSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)

	const n = 300
	for i := 0; i < n; i++ {
		stub.InjectEvent(tgt.sessionID, "Fetch.requestPaused", map[string]any{
			"requestId": fmt.Sprintf("req-%d", i),
			"request":   map[string]any{"url": fmt.Sprintf("https://localhost:3510/src/mod%d.ts", i)},
		})
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(stub.CallsFor("Fetch.continueRequest")) >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := map[string]bool{}
	for _, c := range stub.CallsFor("Fetch.continueRequest") {
		var p struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(c.Params, &p)
		got[p.RequestID] = true
	}
	var missing []string
	for i := 0; i < n; i++ {
		if id := fmt.Sprintf("req-%d", i); !got[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("%d/%d paused requests never continued (first: %v); dropped=%d",
			len(missing), n, missing[:min(5, len(missing))], tgt.conn.Dropped(tgt.sessionID, "Fetch.requestPaused"))
	}
}

// TestManager_EmitTargetTitle_ResolvesRegisteredTarget pins the page-target
// lookup: a targetInfoChanged title for a known targetID reaches EmitTitle
// with the owning stateKey, and the EmitTitle call happens without holding
// the manager lock (verified implicitly — the callback re-enters TargetKeys,
// which would deadlock on a held mu).
func TestManager_EmitTargetTitle_ResolvesRegisteredTarget(t *testing.T) {
	var got []TitleEvent
	m := NewManager(ManagerOptions{EmitTitle: func(ev TitleEvent) { got = append(got, ev) }})
	m.targets["tab:abc"] = &Target{stateKey: "tab:abc", targetID: "T1"}
	m.emitTargetTitle("T1", "page", "Example Domain", "https://example.com/")
	if len(got) != 1 {
		t.Fatalf("emitted %d events, want 1", len(got))
	}
	if got[0] != (TitleEvent{StateKey: "tab:abc", Title: "Example Domain", URL: "https://example.com/"}) {
		t.Fatalf("event = %+v", got[0])
	}
}

// TestManager_EmitTargetTitle_PendingWindow covers the Attach race:
// attachedToTarget/targetInfoChanged can arrive after attachToTarget but
// before the m.targets insert. The pending map carries those titles.
func TestManager_EmitTargetTitle_PendingWindow(t *testing.T) {
	var got []TitleEvent
	m := NewManager(ManagerOptions{EmitTitle: func(ev TitleEvent) { got = append(got, ev) }})
	m.pending["T9"] = "tab:pending"
	m.emitTargetTitle("T9", "page", "Late Title", "https://late.example/")
	if len(got) != 1 || got[0].StateKey != "tab:pending" || got[0].Title != "Late Title" {
		t.Fatalf("pending-window events = %+v", got)
	}
}

// TestManager_EmitTargetTitle_DropsNoise pins the filters: iframe/child
// targets must never overwrite the tab title, and stale events for unknown
// targetIDs (post-Revoke echoes) are dropped silently.
func TestManager_EmitTargetTitle_DropsNoise(t *testing.T) {
	var got []TitleEvent
	m := NewManager(ManagerOptions{EmitTitle: func(ev TitleEvent) { got = append(got, ev) }})
	m.targets["tab:abc"] = &Target{stateKey: "tab:abc", targetID: "T1"}
	m.emitTargetTitle("T1", "iframe", "Ad Frame", "https://ads.example/")
	m.emitTargetTitle("T1", "worker", "Worker", "https://example.com/")
	m.emitTargetTitle("T-gone", "page", "Stale", "https://stale.example/")
	m.emitTargetTitle("", "page", "Empty", "https://example.com/")
	if len(got) != 0 {
		t.Fatalf("noise events = %+v, want none", got)
	}
}

func lastParams(calls []stubCall, method string) map[string]any {
	var p map[string]any
	for _, c := range calls {
		if c.Method == method {
			p = nil
			_ = json.Unmarshal(c.Params, &p)
		}
	}
	return p
}

func TestManager_ZoomScalesDeviceMetricsNotScreencast(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	if err := tgt.Resize(context.Background(), 1000, 600, 2); err != nil {
		t.Fatal(err)
	}
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	if err := tgt.SetZoom(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	// Browser-zoom semantics: layout viewport halves, device scale doubles,
	// the screencast keeps its pixel size.
	p := lastParams(stub.Calls(), "Emulation.setDeviceMetricsOverride")
	if p == nil || p["width"] != float64(500) || p["height"] != float64(300) || p["deviceScaleFactor"] != float64(4) {
		t.Fatalf("zoomed metrics %v", p)
	}
	sc := lastParams(stub.Calls(), "Page.startScreencast")
	if sc == nil || sc["maxWidth"] != float64(2000) || sc["maxHeight"] != float64(1200) {
		t.Fatalf("screencast dims %v", sc)
	}
	// A later resize keeps the zoom.
	if err := tgt.Resize(context.Background(), 800, 400, 1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	p = lastParams(stub.Calls(), "Emulation.setDeviceMetricsOverride")
	if p["width"] != float64(400) || p["deviceScaleFactor"] != float64(2) {
		t.Fatalf("metrics after resize %v", p)
	}
	// Clamped to the 25%–500% range Chrome offers.
	_ = tgt.SetZoom(context.Background(), 50)
	time.Sleep(30 * time.Millisecond)
	if p = lastParams(stub.Calls(), "Emulation.setDeviceMetricsOverride"); p["deviceScaleFactor"] != float64(5) {
		t.Fatalf("clamped metrics %v", p)
	}
}

func TestManager_TouchEnablesEmulationOnceAndDispatches(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	tgt, _ := m.Attach(context.Background(), "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	_ = tgt.Touch(context.Background(), TouchEvent{Kind: "start", Points: []TouchPoint{{ID: 1, X: 10, Y: 20}}})
	_ = tgt.Touch(context.Background(), TouchEvent{Kind: "end", Points: []TouchPoint{{ID: 1, X: 10, Y: 20}}})
	time.Sleep(30 * time.Millisecond)
	if n := len(stub.CallsFor("Emulation.setTouchEmulationEnabled")); n != 1 {
		t.Fatalf("touch emulation enabled %d times, want 1", n)
	}
	touches := stub.CallsFor("Input.dispatchTouchEvent")
	if len(touches) != 2 {
		t.Fatalf("dispatchTouchEvent calls = %d", len(touches))
	}
	var p map[string]any
	_ = json.Unmarshal(touches[0].Params, &p)
	pts, _ := p["touchPoints"].([]any)
	if p["type"] != "touchStart" || len(pts) != 1 || pts[0].(map[string]any)["id"] != float64(1) {
		t.Fatalf("touchStart params %v", p)
	}
	_ = json.Unmarshal(touches[1].Params, &p)
	if p["type"] != "touchEnd" {
		t.Fatalf("touchEnd params %v", p)
	}
}

func TestManager_CertErrorClassifiedAndTrustHostLiftsEnforcement(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	var nc navCollector
	m := newTestManager(t, stub, nc.emit, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	tgt, _ := m.Attach(ctx, "k1", &testSink{})
	time.Sleep(30 * time.Millisecond)
	tgt.mu.Lock()
	tgt.mainFrameID = "mf1"
	tgt.mu.Unlock()
	// A private host is enforced by default (only loopback auto-ignores).
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	_ = tgt.Navigate(ctx, "https://192.168.1.5:8443/")
	time.Sleep(30 * time.Millisecond)
	if p := lastParams(stub.Calls(), "Security.setIgnoreCertificateErrors"); p == nil || p["ignore"] != false {
		t.Fatalf("private host should be enforced: %v", p)
	}
	nc.reset()
	stub.InjectEvent(tgt.sessionID, "Network.loadingFailed", map[string]any{
		"requestId": "r1", "type": "Document", "frameId": "mf1", "errorText": "net::ERR_CERT_AUTHORITY_INVALID",
	})
	time.Sleep(30 * time.Millisecond)
	if evs := nc.get(); len(evs) == 0 || !containsStr(evs[0].Error, "TLS certificate not trusted") || !containsStr(evs[0].Error, "ERR_CERT_AUTHORITY_INVALID") {
		t.Fatalf("expected classified cert error, got %v", evs)
	}
	// "Continue anyway" for that host flips enforcement off immediately…
	stub.callsMu.Lock()
	stub.calls = nil
	stub.callsMu.Unlock()
	if err := m.TrustHost(ctx, "k1", "192.168.1.5:8443"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if p := lastParams(stub.Calls(), "Security.setIgnoreCertificateErrors"); p == nil || p["ignore"] != true {
		t.Fatalf("trusted host should be ignored: %v", p)
	}
	// …stays off across a re-navigation to it, and does not leak to others.
	_ = tgt.Navigate(ctx, "https://example.com/")
	time.Sleep(30 * time.Millisecond)
	if p := lastParams(stub.Calls(), "Security.setIgnoreCertificateErrors"); p["ignore"] != false {
		t.Fatalf("other host must be enforced: %v", p)
	}
	_ = tgt.Navigate(ctx, "https://192.168.1.5:8443/again")
	time.Sleep(30 * time.Millisecond)
	if p := lastParams(stub.Calls(), "Security.setIgnoreCertificateErrors"); p["ignore"] != true {
		t.Fatalf("trusted host forgotten: %v", p)
	}
	// Trust is per stateKey.
	if m.isTrusted("k2", "192.168.1.5", "192.168.1.5:8443") {
		t.Fatal("trust leaked across stateKeys")
	}
}
