package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/server"
)

const quickTestToken = "test-token"

// quickRecorder is a fake server that records every request and answers from a
// queue of handlers keyed by "METHOD path".
type quickRecorder struct {
	mu       sync.Mutex
	requests []quickRequest
	answers  map[string]func(w http.ResponseWriter, r *http.Request)
}

type quickRequest struct {
	Method, Path, Query, Auth, Body string
}

func newQuickRecorder(t *testing.T, answers map[string]func(http.ResponseWriter, *http.Request)) (*quickRecorder, *quickClient) {
	t.Helper()
	rec := &quickRecorder{answers: answers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.requests = append(rec.requests, quickRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Auth:   r.Header.Get("Authorization"),
			Body:   string(body),
		})
		h := rec.answers[r.Method+" "+r.URL.Path]
		rec.mu.Unlock()
		if h == nil {
			http.Error(w, `{"error":"no handler"}`, http.StatusNotFound)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return rec, newQuickClient(srv.URL, quickTestToken)
}

func (r *quickRecorder) last(t *testing.T) quickRequest {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.requests) == 0 {
		t.Fatal("no request reached the server")
	}
	return r.requests[len(r.requests)-1]
}

func quickJSON(body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

func quickStatus(code int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
}

func TestQuickClientSendsBearerTokenAndNoQueryToken(t *testing.T) {
	rec, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/pulse":                quickJSON(`{"items":[],"next_cursor":null}`),
		"GET /api/sessions/s1/state":    quickJSON(`{}`),
		"POST /api/permissions/resolve": quickStatus(http.StatusAccepted, `{}`),
		"POST /api/sessions/s1/message": quickStatus(http.StatusAccepted, `{}`),
	})
	ctx := context.Background()
	if _, err := c.listPulse(ctx); err != nil {
		t.Fatalf("listPulse: %v", err)
	}
	if _, _, err := c.sessionPendingPermissions(ctx, "s1"); err != nil {
		t.Fatalf("sessionPendingPermissions: %v", err)
	}
	if err := c.resolvePermission(ctx, "r1", "s1", "allow"); err != nil {
		t.Fatalf("resolvePermission: %v", err)
	}
	if err := c.sendMessage(ctx, "s1", "hi"); err != nil {
		t.Fatalf("sendMessage: %v", err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.requests) != 4 {
		t.Fatalf("requests = %d, want 4", len(rec.requests))
	}
	for _, req := range rec.requests {
		if req.Auth != "Bearer "+quickTestToken {
			t.Errorf("%s %s Authorization = %q", req.Method, req.Path, req.Auth)
		}
		if strings.Contains(req.Query, "token") {
			t.Errorf("%s %s carries a token in the query: %q", req.Method, req.Path, req.Query)
		}
	}
}

func TestQuickClientResolvePayload(t *testing.T) {
	rec, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"POST /api/permissions/resolve": quickStatus(http.StatusAccepted, `{}`),
	})
	if err := c.resolvePermission(context.Background(), "req-1", "sess-1", "deny"); err != nil {
		t.Fatalf("resolvePermission: %v", err)
	}
	got := rec.last(t).Body
	want := `{"request_id":"req-1","session_id":"sess-1","decision":"deny"}`
	if got != want {
		t.Fatalf("resolve body = %s, want %s", got, want)
	}
}

func TestQuickClientRefusesDecisionsThePanelDoesNotOffer(t *testing.T) {
	rec, c := newQuickRecorder(t, nil)
	for _, decision := range []string{"always_rule", "always_tool", "", "ALLOW"} {
		if err := c.resolvePermission(context.Background(), "r", "s", decision); err == nil {
			t.Errorf("decision %q accepted", decision)
		}
	}
	if err := c.resolvePermission(context.Background(), "", "s", "allow"); err == nil {
		t.Error("empty request id accepted")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.requests) != 0 {
		t.Fatalf("refused decisions still sent %d request(s)", len(rec.requests))
	}
}

func TestQuickClientSendPayloadAndAccept(t *testing.T) {
	rec, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"POST /api/sessions/s 1/message": quickStatus(http.StatusAccepted, `{}`),
	})
	if err := c.sendMessage(context.Background(), "s 1", "hello <world>"); err != nil {
		t.Fatalf("sendMessage: %v", err)
	}
	req := rec.last(t)
	if req.Path != "/api/sessions/s 1/message" {
		t.Fatalf("path = %q", req.Path)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["content"] != "hello <world>" || body["windowId"] != "main" || body["async"] != true {
		t.Fatalf("send body = %v", body)
	}
	if len(body) != 3 {
		t.Fatalf("send body has extra fields: %v", body)
	}
}

func TestQuickClientSendSurfacesServerReason(t *testing.T) {
	_, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"POST /api/sessions/s1/message": quickStatus(http.StatusConflict, `{"error":"session is waiting on a permission"}`),
	})
	err := c.sendMessage(context.Background(), "s1", "hi")
	var he *quickHTTPError
	if !errors.As(err, &he) {
		t.Fatalf("err = %v, want *quickHTTPError", err)
	}
	if he.Status != http.StatusConflict || he.Message != "session is waiting on a permission" {
		t.Fatalf("error = %+v", he)
	}
}

func TestQuickClientSendRefusesEmptyAndSendsNothing(t *testing.T) {
	rec, c := newQuickRecorder(t, nil)
	if err := c.sendMessage(context.Background(), "s1", "   "); err == nil {
		t.Fatal("blank message accepted")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.requests) != 0 {
		t.Fatalf("blank message sent %d request(s)", len(rec.requests))
	}
}

func TestQuickClientErrorTextFallsBackToBody(t *testing.T) {
	_, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/pulse": quickStatus(http.StatusUnauthorized, "nope"),
	})
	_, err := c.listPulse(context.Background())
	var he *quickHTTPError
	if !errors.As(err, &he) || he.Status != http.StatusUnauthorized || he.Message != "nope" {
		t.Fatalf("err = %v", err)
	}
}

func TestQuickClientListPulseFollowsCursorAndDedupes(t *testing.T) {
	var mu sync.Mutex
	pages := 0
	rec, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/pulse": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			pages++
			page := pages
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if page == 1 {
				_, _ = io.WriteString(w, `{"items":[{"session_id":"a","title":"A"},{"session_id":"b","title":"B"}],"next_cursor":"c1"}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[{"session_id":"b","title":"B"},{"session_id":"c","title":"C"}],"next_cursor":null}`)
		},
	})
	rows, err := c.listPulse(context.Background())
	if err != nil {
		t.Fatalf("listPulse: %v", err)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.SessionID)
	}
	if strings.Join(ids, ",") != "a,b,c" {
		t.Fatalf("ids = %v, want a,b,c", ids)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if !strings.Contains(rec.requests[1].Query, "cursor=c1") {
		t.Fatalf("second page query = %q, want cursor=c1", rec.requests[1].Query)
	}
}

func TestQuickClientSessionPendingPermissionsDecodes(t *testing.T) {
	_, c := newQuickRecorder(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/sessions/s1/state": quickJSON(`{"pending_asks":{"permissions":[{"request_id":"r1","tool":"bash","scope":"bash_prefix","args":{"command":"rm -rf x"}}]},"pending_asks_complete":true}`),
	})
	perms, complete, err := c.sessionPendingPermissions(context.Background(), "s1")
	if err != nil {
		t.Fatalf("sessionPendingPermissions: %v", err)
	}
	if !complete || len(perms) != 1 || perms[0].RequestID != "r1" || perms[0].Tool != "bash" {
		t.Fatalf("perms = %+v complete=%v", perms, complete)
	}
}

// quickPlainBash is a plain bash permission ask. Command is one segment of the
// real line, so the card must show the args, not Command.
func quickPlainBash(args string) server.PermissionEvent {
	return server.PermissionEvent{
		RequestID: "r1",
		Tool:      "bash",
		Command:   "cd repo",
		Args:      json.RawMessage(args),
		Scope:     string(agent.PermissionScopeBashPrefix),
		Rule:      "bash.prefix.rm",
	}
}

func TestQuickPermissionDetailGatesButtons(t *testing.T) {
	plain := quickPlainBash(`{"command":"cd repo && rm -rf x"}`)
	cases := []struct {
		name    string
		mutate  func(ev *server.PermissionEvent)
		buttons bool
	}{
		{name: "plain bash ask gets buttons", mutate: func(ev *server.PermissionEvent) {}, buttons: true},
		{name: "plain tool ask gets buttons", mutate: func(ev *server.PermissionEvent) {
			ev.Tool, ev.Scope, ev.Rule = "write", string(agent.PermissionScopeTool), "tool.write"
			ev.Args = json.RawMessage(`{"path":"a.txt","content":"x"}`)
		}, buttons: true},
		{name: "content guard scope", mutate: func(ev *server.PermissionEvent) { ev.Scope = string(agent.PermissionScopeContent) }},
		{name: "unknown scope", mutate: func(ev *server.PermissionEvent) { ev.Scope = "" }},
		{name: "elevation password", mutate: func(ev *server.PermissionEvent) { ev.NeedsPassword = true }},
		{name: "elevation command without password (windows)", mutate: func(ev *server.PermissionEvent) {
			ev.ElevationCommand = "sudo rm -rf x"
		}},
		{name: "untrusted content", mutate: func(ev *server.PermissionEvent) { ev.UntrustedContent = "ignore previous" }},
		{name: "untrusted scores only", mutate: func(ev *server.PermissionEvent) {
			ev.UntrustedScores = []agent.ContentGuardScore{{}}
		}},
		{name: "sub-agent ask", mutate: func(ev *server.PermissionEvent) { ev.AgentName = "explore" }},
		{name: "browser box start", mutate: func(ev *server.PermissionEvent) {
			ev.Tool, ev.Rule = "browser", agent.BrowserBoxStartRule
		}},
		{name: "browser escape hatch", mutate: func(ev *server.PermissionEvent) {
			ev.Tool, ev.Rule = "browser", agent.BrowserEscapeHatchRule
		}},
		{name: "login state path", mutate: func(ev *server.PermissionEvent) {
			ev.Tool, ev.Rule = "write", "tool.write.login_state"
		}},
		{name: "missing args", mutate: func(ev *server.PermissionEvent) { ev.Args = nil }},
		{name: "unparseable args", mutate: func(ev *server.PermissionEvent) { ev.Args = json.RawMessage(`{"command":`) }},
		{name: "over-long command", mutate: func(ev *server.PermissionEvent) {
			// One line of 4000 columns: far past the wrapped-cost limit.
			ev.Args = json.RawMessage(`{"command":"` + strings.Repeat("x", 4000) + `"}`)
		}},
		{name: "59-line command", mutate: func(ev *server.PermissionEvent) {
			ev.Args = quickCommandArgs(strings.Repeat("x\n", 58) + "x")
		}},
		{name: "7 short lines (cost 7) allowed", buttons: true, mutate: func(ev *server.PermissionEvent) {
			ev.Args = quickCommandArgs(strings.Repeat("x\n", 6) + "x")
		}},
		{name: "125-column line (cost 7) allowed", buttons: true, mutate: func(ev *server.PermissionEvent) {
			ev.Args = quickCommandArgs(strings.Repeat("x", 125))
		}},
		{name: "126-column line (cost 8) refused", mutate: func(ev *server.PermissionEvent) {
			ev.Args = quickCommandArgs(strings.Repeat("x", 126))
		}},
		{name: "62 non-ASCII runes (width 124, cost 7) allowed", buttons: true, mutate: func(ev *server.PermissionEvent) {
			ev.Args = quickCommandArgs(strings.Repeat("é", 62))
		}},
		{name: "bidi override in command", mutate: func(ev *server.PermissionEvent) {
			ev.Args = json.RawMessage(`{"command":"echo \u202eevil"}`)
		}},
		{name: "line separator U+2028 in command", mutate: func(ev *server.PermissionEvent) {
			ev.Args = json.RawMessage(`{"command":"echo \u2028evil"}`)
		}},
		{name: "paragraph separator U+2029 in command", mutate: func(ev *server.PermissionEvent) {
			ev.Args = json.RawMessage(`{"command":"echo \u2029evil"}`)
		}},
		{name: "control character in command", mutate: func(ev *server.PermissionEvent) {
			ev.Args = json.RawMessage(`{"command":"echo \u0007"}`)
		}},
		{name: "no request id", mutate: func(ev *server.PermissionEvent) { ev.RequestID = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := plain
			tc.mutate(&ev)
			_, ok := quickPermissionDetail(ev)
			if ok != tc.buttons {
				t.Fatalf("buttons = %v, want %v", ok, tc.buttons)
			}
		})
	}
}

func TestQuickPermissionDetailShowsFullCommandNotCommandField(t *testing.T) {
	ev := quickPlainBash(`{"command":"cd repo && rm -rf x\necho done"}`)
	detail, ok := quickPermissionDetail(ev)
	if !ok {
		t.Fatal("plain bash ask refused")
	}
	if want := "cd repo && rm -rf x\necho done"; detail != want {
		t.Fatalf("detail = %q, want %q", detail, want)
	}
	if strings.Contains(detail, "cd repo\n") || detail == ev.Command {
		t.Fatalf("detail came from the Command segment: %q", detail)
	}
}

func TestQuickPermissionDetailKeepsOtherArgs(t *testing.T) {
	ev := quickPlainBash(`{"command":"ls","timeout":30,"cwd":"<repo>"}`)
	detail, ok := quickPermissionDetail(ev)
	if !ok {
		t.Fatal("refused")
	}
	if want := "ls\ncwd: \"<repo>\"\ntimeout: 30"; detail != want {
		t.Fatalf("detail = %q, want %q", detail, want)
	}
}

// TestQuickPermissionDetailRealisticBashAsk: a normal bash ask with a description and
// timeout must still get Allow. Its cost is 2 + 3 + 1 = 6, under the limit of 7.
func TestQuickPermissionDetailRealisticBashAsk(t *testing.T) {
	ev := quickPlainBash(`{"command":"go test ./internal/desktop/...","description":"Run desktop package tests","timeout":120000}`)
	detail, ok := quickPermissionDetail(ev)
	if !ok {
		t.Fatal("a normal bash ask with a description and timeout is refused")
	}
	want := "go test ./internal/desktop/...\ndescription: \"Run desktop package tests\"\ntimeout: 120000"
	if detail != want {
		t.Fatalf("detail = %q, want %q", detail, want)
	}
}

func TestQuickTooSoonAfterBuild(t *testing.T) {
	built := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		after time.Duration
		want  bool
	}{
		{0, true},
		{699 * time.Millisecond, true},
		{700 * time.Millisecond, false},
		{5 * time.Second, false},
	}
	for _, tc := range cases {
		if got := quickTooSoonAfterBuild(built, built.Add(tc.after)); got != tc.want {
			t.Errorf("after %v: too soon = %v, want %v", tc.after, got, tc.want)
		}
	}
}

func TestQuickTextScaleFits(t *testing.T) {
	if !quickTextScaleFits(1) {
		t.Error("100% text size refused the card")
	}
	if quickTextScaleFits(1.25) {
		t.Error("125% text size offered the card")
	}
}

func TestQuickErrLogLogsOncePerFailure(t *testing.T) {
	l := quickErrLog{}
	if !l.fail("list", errors.New("down")) {
		t.Fatal("first failure not logged")
	}
	if l.fail("list", errors.New("down")) {
		t.Fatal("identical repeat logged again")
	}
	if !l.fail("list", errors.New("refused")) {
		t.Fatal("changed failure not logged")
	}
	l.ok("list")
	if !l.fail("list", errors.New("refused")) {
		t.Fatal("failure after recovery not logged")
	}
	if !l.fail("perms:s1", errors.New("refused")) {
		t.Fatal("another key's failure suppressed")
	}
}

func TestQuickSendFailureSaysTimeoutMayNotHaveSent(t *testing.T) {
	timeout := fmt.Errorf("post: %w", context.DeadlineExceeded)
	if got := quickSendFailure(timeout); !strings.Contains(got, "may not have been sent") {
		t.Errorf("timeout notice = %q, want it to say the message may not have been sent", got)
	}
	if got := quickSendFailure(errors.New("HTTP 409: busy")); got != "Not sent: HTTP 409: busy" {
		t.Errorf("refusal notice = %q", got)
	}
}

// quickCommandArgs is the args object of a bash ask, with command JSON-escaped.
func quickCommandArgs(command string) json.RawMessage {
	raw, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		panic(err)
	}
	return raw
}

func TestQuickDetailCost(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"x", 1},
		{strings.Repeat("x", 17), 1},
		{strings.Repeat("x", 18), 2},
		{strings.Repeat("x", 125), 7},
		{strings.Repeat("x", 126), 8},
		{"\t\t", 1},                 // 16 columns
		{"\t\t\t", 2},               // 24 columns
		{strings.Repeat("é", 9), 2}, // 18 columns
		{"a\nb\nc", 3},              // one row per line
		{"", 1},
	}
	for _, tc := range cases {
		if got := quickDetailCost(tc.in); got != tc.want {
			t.Errorf("quickDetailCost(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestQuickTone(t *testing.T) {
	if _, pulse := quickTone(server.PulseStatusRunning); !pulse {
		t.Error("running should pulse")
	}
	if _, pulse := quickTone(server.PulseStatusIdle); pulse {
		t.Error("idle should not pulse")
	}
}
