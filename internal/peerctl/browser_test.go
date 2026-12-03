package peerctl

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// browserHost is a Host whose Info is fixed and whose Browser records each call.
// It shows what dispatch lets through: a refused call never reaches Browser.
type browserHost struct {
	info  SessionInfo
	mu    sync.Mutex
	calls []BrowserCall
}

func (h *browserHost) Sessions() ([]SessionInfo, error) {
	return []SessionInfo{{ID: h.info.ID}}, nil
}
func (h *browserHost) Info(id string) (SessionInfo, error) { return h.info, nil }
func (h *browserHost) Ask(ctx context.Context, id, from, q string) (string, error) {
	return "", nil
}
func (h *browserHost) Queue(id, from, text string) error { return nil }
func (h *browserHost) Stop(id, from string) error        { return nil }
func (h *browserHost) Pause(id, from string) error       { return nil }
func (h *browserHost) Resume(id, from string) error      { return nil }
func (h *browserHost) Browser(ctx context.Context, id string, call BrowserCall) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, call)
	return "ran " + call.Action + " on " + call.Tab, nil
}
func (h *browserHost) browserCalls() []BrowserCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]BrowserCall(nil), h.calls...)
}

// readyInfo is a session that can take a browser call: it has an approver, no
// pending ask, no running turn, and a strip with tab t1.
func readyInfo(id string) SessionInfo {
	return SessionInfo{
		ID:         id,
		CanApprove: true,
		Browser:    []BrowserTab{{ID: "t1", Title: "Docs", URL: "https://a.dev/"}},
	}
}

func browserReq(action string, args map[string]string) Request {
	return Request{Op: OpBrowser, SessionID: "ses_b", From: "claude", Tab: "t1", Action: action, Args: args}
}

// refusedBrowserActions are actions the tool has that the peer allowlist must
// refuse, including the tool's own names for the allowed ones (text, tabs, key).
var refusedBrowserActions = []string{
	"eval", "cdp", "command", "upload", "collect", "extract", "dialog", "mock", "block",
	"unmock", "recordings", "context", "trace", "open", "navigate", "openTab", "fetch",
	"start", "terminate", "close", "back", "forward", "reload", "drag", "drag_refs",
	"key", "keydown", "keyup", "mousedown", "mousemove", "mouseup", "hover", "dblclick",
	"uncheck", "fill_form", "pick", "attr", "html", "value", "console", "network", "page",
	"tabs", "text", "find_all", "clear", "", "CLICK",
}

func TestBrowserAllowlistRefusesEveryOtherAction(t *testing.T) {
	for _, action := range refusedBrowserActions {
		req := browserReq(action, nil)
		if _, err := BrowserCallFor(req); err == nil || !strings.Contains(err.Error(), "browser_refused") {
			t.Fatalf("action %q: BrowserCallFor err = %v, want browser_refused", action, err)
		}
		h := &browserHost{info: readyInfo("ses_b")}
		resp := dispatch(context.Background(), []Host{h}, req)
		if resp.Error == "" || resp.Result != "" {
			t.Fatalf("action %q: dispatch = %+v, want an error and no result", action, resp)
		}
		if n := len(h.browserCalls()); n != 0 {
			t.Fatalf("action %q reached the host %d times", action, n)
		}
	}
}

func TestBrowserAllowlistPassesEachAllowedActionAsItsToolAction(t *testing.T) {
	want := map[string]string{
		"list": "tabs", "read": "text", "snapshot": "snapshot", "screenshot": "screenshot",
		"find": "find", "controls": "controls", "click": "click", "fill": "fill",
		"type": "type", "press": "key", "select": "select", "check": "check",
		"scroll_to": "scroll_to", "wait": "wait",
	}
	if got := BrowserActionNames(); len(got) != len(want) {
		t.Fatalf("BrowserActionNames = %v, want %d names", got, len(want))
	}
	for peerName, toolAction := range want {
		h := &browserHost{info: readyInfo("ses_b")}
		resp := dispatch(context.Background(), []Host{h}, browserReq(peerName, nil))
		if resp.Error != "" {
			t.Fatalf("action %q refused: %s", peerName, resp.Error)
		}
		if resp.Result != "ran "+toolAction+" on t1" {
			t.Fatalf("action %q result = %q", peerName, resp.Result)
		}
		calls := h.browserCalls()
		if len(calls) != 1 || calls[0].Action != toolAction || calls[0].Tab != "t1" || calls[0].Peer != "claude" {
			t.Fatalf("action %q calls = %+v", peerName, calls)
		}
	}
}

func TestBrowserArgsAreAllowlistedAndTyped(t *testing.T) {
	call, err := BrowserCallFor(browserReq("click", map[string]string{"target": "@e7", "x": "10", "timeout": "5"}))
	if err != nil {
		t.Fatal(err)
	}
	if call.Params["target"] != "@e7" || call.Params["x"] != 10 || call.Params["timeout"] != 5 {
		t.Fatalf("params = %#v", call.Params)
	}
	for _, key := range []string{"tab", "backend", "retain", "url", "command", "method", "params", "expression", "files", "fields", "options", "frames", "then_text", "action"} {
		if _, err := BrowserCallFor(browserReq("click", map[string]string{key: "x"})); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Fatalf("arg %q: err = %v, want refusal", key, err)
		}
	}
	if _, err := BrowserCallFor(browserReq("click", map[string]string{"x": "ten"})); err == nil {
		t.Fatal("a non-integer x was accepted")
	}
}

func TestBrowserCallNeedsTab(t *testing.T) {
	req := browserReq("snapshot", nil)
	req.Tab = "  "
	if _, err := BrowserCallFor(req); err == nil || !strings.Contains(err.Error(), "tab is required") {
		t.Fatalf("err = %v, want tab is required", err)
	}
}

// Refusal when no approver is wired: the action must not run, and the error
// names the session and the needs_approval reason.
func TestBrowserRefusedWithoutApprover(t *testing.T) {
	info := readyInfo("ses_b")
	info.CanApprove = false
	h := &browserHost{info: info}
	resp := dispatch(context.Background(), []Host{h}, browserReq("click", map[string]string{"target": "@e1"}))
	want := "needs_approval: ses_b has no interactive approver"
	if resp.Error != want {
		t.Fatalf("error = %q, want %q", resp.Error, want)
	}
	if n := len(h.browserCalls()); n != 0 {
		t.Fatalf("action ran %d times without an approver", n)
	}
}

// A tab that is not on the target's strip is refused, and an empty strip names why.
func TestBrowserRefusesTabOffTheStrip(t *testing.T) {
	h := &browserHost{info: readyInfo("ses_b")}
	req := browserReq("snapshot", nil)
	req.Tab = "t9"
	resp := dispatch(context.Background(), []Host{h}, req)
	if !strings.Contains(resp.Error, "tab t9 is not on session ses_b's browser strip") {
		t.Fatalf("error = %q", resp.Error)
	}
	if n := len(h.browserCalls()); n != 0 {
		t.Fatalf("off-strip tab reached the host %d times", n)
	}

	empty := readyInfo("ses_b")
	empty.Browser = nil
	empty.BrowserNote = "no_tabs: the project's browser has no tabs open"
	resp = dispatch(context.Background(), []Host{&browserHost{info: empty}}, browserReq("snapshot", nil))
	if !strings.HasPrefix(resp.Error, "no_tabs:") {
		t.Fatalf("empty strip error = %q", resp.Error)
	}
}

// A remote-hosted session's strip lives on that host. Its note comes back as the refusal.
func TestBrowserRefusesRemoteHostedSession(t *testing.T) {
	info := readyInfo("ses_b")
	info.Browser = nil
	info.BrowserNote = BrowserUnavailable("project is served by remote host ssh-box; its browser strip lives there")
	h := &browserHost{info: info}
	resp := dispatch(context.Background(), []Host{h}, browserReq("snapshot", nil))
	if !strings.HasPrefix(resp.Error, "browser_unavailable:") || !strings.Contains(resp.Error, "remote host ssh-box") {
		t.Fatalf("error = %q, want an explicit remote refusal", resp.Error)
	}
	if n := len(h.browserCalls()); n != 0 {
		t.Fatalf("remote session reached the host %d times", n)
	}
}

// Peers never answer asks, and a busy target is not interrupted by a second
// browser call: both are refused before the host is reached.
func TestBrowserRefusesPendingAskAndBusyTurn(t *testing.T) {
	pending := readyInfo("ses_b")
	pending.PendingAsk = "1 permission"
	if err := CheckBrowserTarget(pending, "t1"); err == nil || !strings.Contains(err.Error(), "pending 1 permission") {
		t.Fatalf("pending ask err = %v", err)
	}
	busy := readyInfo("ses_b")
	busy.TurnActive = true
	if err := CheckBrowserTarget(busy, "t1"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("busy err = %v", err)
	}
	if err := CheckBrowserTarget(readyInfo("ses_b"), "t1"); err != nil {
		t.Fatalf("ready target refused: %v", err)
	}
}

func TestBrowserDispatchValidatesFromAndSession(t *testing.T) {
	h := &browserHost{info: readyInfo("ses_b")}
	req := browserReq("snapshot", nil)
	req.From = "bad name!"
	if resp := dispatch(context.Background(), []Host{h}, req); !strings.Contains(resp.Error, "invalid from") {
		t.Fatalf("bad from: %+v", resp)
	}
	req = browserReq("snapshot", nil)
	req.SessionID = ""
	if resp := dispatch(context.Background(), []Host{h}, req); resp.Error != "session_id is required" {
		t.Fatalf("no session: %+v", resp)
	}
	if n := len(h.browserCalls()); n != 0 {
		t.Fatalf("invalid request reached the host %d times", n)
	}
}

func TestCapBrowserResultTruncatesOnARuneBoundary(t *testing.T) {
	short := "small"
	if got := CapBrowserResult(short); got != short {
		t.Fatalf("short result changed: %q", got)
	}
	long := strings.Repeat("é", MaxBrowserResultBytes) // two bytes per rune
	got := CapBrowserResult(long)
	if !strings.Contains(got, "[truncated: showing the first") {
		t.Fatal("truncation was not said")
	}
	body := got[:strings.Index(got, "\n[truncated")]
	if len(body) > MaxBrowserResultBytes || !utf8.ValidString(body) {
		t.Fatalf("body is %d bytes, valid utf8 = %v", len(body), utf8.ValidString(body))
	}
}

// The full path over the real socket: the client's op reaches the host and the
// text comes back in Result. Browser calls are never answered with Answer.
func TestBrowserRoundTripOverSocket(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })
	h := &browserHost{info: readyInfo("ses_b")}
	unregister, err := Register(h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)
	sock := dir + "/" + strconv.Itoa(os.Getpid()) + ".sock"

	resp, err := Call(context.Background(), sock, browserReq("read", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Result != "ran text on t1" || resp.Answer != "" {
		t.Fatalf("response = %+v", resp)
	}
	if _, err := Call(context.Background(), sock, browserReq("eval", nil)); err == nil || !strings.Contains(err.Error(), "browser_refused") {
		t.Fatalf("eval over the socket: err = %v", err)
	}
}
