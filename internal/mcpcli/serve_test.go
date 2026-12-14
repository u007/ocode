package mcpcli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// shortPeerDir is a socket directory short enough for a Unix socket path on
// macOS (about 104 bytes); t.TempDir embeds the test name and can overflow it.
func shortPeerDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ocm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	peerctl.SetDirForTest(dir)
	t.Cleanup(func() { peerctl.SetDirForTest("") })
	return dir
}

// serveLines runs the MCP server over the given request lines and returns the
// replies keyed by their id. A reply without an id is keyed by "".
func serveLines(t *testing.T, guarded bool, lines ...string) map[string]map[string]any {
	t.Helper()
	in := strings.NewReader(strings.Join(lines, "\n") + "\n")
	var out strings.Builder
	if err := serveMCP(context.Background(), in, &out, guarded); err != nil {
		t.Fatalf("serveMCP: %v", err)
	}
	replies := map[string]map[string]any{}
	dec := json.NewDecoder(strings.NewReader(out.String()))
	for dec.More() {
		var r map[string]any
		if err := dec.Decode(&r); err != nil {
			t.Fatalf("reply is not JSON: %v\n%s", err, out.String())
		}
		key := ""
		if id, ok := r["id"]; ok && id != nil {
			b, _ := json.Marshal(id)
			key = string(b)
		}
		replies[key] = r
	}
	return replies
}

// resultOf returns the result object of the reply to id, failing if it has an
// error instead.
func resultOf(t *testing.T, replies map[string]map[string]any, id string) map[string]any {
	t.Helper()
	r, ok := replies[id]
	if !ok {
		t.Fatalf("no reply for id %s in %v", id, replies)
	}
	if e, bad := r["error"]; bad {
		t.Fatalf("reply %s is an error: %v", id, e)
	}
	res, ok := r["result"].(map[string]any)
	if !ok {
		t.Fatalf("reply %s has no result object: %v", id, r)
	}
	return res
}

// toolText returns the text and isError of a tools/call result.
func toolText(t *testing.T, res map[string]any) (string, bool) {
	t.Helper()
	content, ok := res["content"].([]any)
	if !ok || len(content) != 1 {
		t.Fatalf("content = %v", res["content"])
	}
	item := content[0].(map[string]any)
	if item["type"] != "text" {
		t.Fatalf("content type = %v", item["type"])
	}
	isErr, _ := res["isError"].(bool)
	return item["text"].(string), isErr
}

func toolNames(t *testing.T, replies map[string]map[string]any, id string) []string {
	t.Helper()
	res := resultOf(t, replies, id)
	var names []string
	for _, raw := range res["tools"].([]any) {
		tool := raw.(map[string]any)
		if _, ok := tool["inputSchema"].(map[string]any); !ok {
			t.Fatalf("tool %v has no inputSchema", tool["name"])
		}
		names = append(names, tool["name"].(string))
	}
	return names
}

func TestServeInitializeAndNotifications(t *testing.T) {
	shortPeerDir(t)
	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"Claude Code","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
	)
	if len(replies) != 2 {
		t.Fatalf("a notification got a reply: %v", replies)
	}
	init := resultOf(t, replies, "1")
	if init["protocolVersion"] != "2024-11-05" {
		t.Fatalf("protocolVersion = %v, want the client's", init["protocolVersion"])
	}
	caps := init["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Fatalf("capabilities = %v, want tools", caps)
	}
	if got := resultOf(t, replies, "2"); len(got) != 0 {
		t.Fatalf("ping result = %v, want an empty object", got)
	}
}

func TestServeToolsListSortedAndGuarded(t *testing.T) {
	shortPeerDir(t)
	cases := []struct {
		name    string
		guarded bool
		hidden  bool
	}{
		{name: "agent-free server lists the resolvers", guarded: false, hidden: false},
		{name: "server started by an agent hides them", guarded: true, hidden: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			replies := serveLines(t, c.guarded, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
			names := toolNames(t, replies, "1")
			if !sort.StringsAreSorted(names) {
				t.Fatalf("tools not sorted: %v", names)
			}
			have := map[string]bool{}
			for _, n := range names {
				have[n] = true
			}
			for _, must := range []string{"list_sessions", "open_tabs", "read_session", "pending_asks", "send_message"} {
				if !have[must] {
					t.Fatalf("tool %s missing from %v", must, names)
				}
			}
			for _, resolver := range []string{"resolve_permission", "answer_question", "dismiss_question"} {
				if have[resolver] == c.hidden {
					t.Fatalf("%s listed=%v with guarded=%v", resolver, have[resolver], c.guarded)
				}
			}
		})
	}
}

func TestServeErrorsAndFraming(t *testing.T) {
	shortPeerDir(t)
	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":7,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"session_info","arguments":{"session_id":"x","extra":1}}}`,
		`not json`,
		`[{"jsonrpc":"2.0","id":10,"method":"ping"}]`,
	)
	for _, id := range []string{"7", "8"} {
		r := replies[id]
		if e, ok := r["error"].(map[string]any); !ok || e["code"] == nil {
			t.Fatalf("reply %s = %v, want a JSON-RPC error", id, r)
		}
	}
	if code := replies["7"]["error"].(map[string]any)["code"]; code != float64(rpcMethodNotFound) {
		t.Fatalf("unknown method code = %v, want %d", code, rpcMethodNotFound)
	}
	// A reply with a null id is keyed "" by serveLines.
	if _, ok := replies[""]; !ok {
		t.Fatalf("a malformed line got no null-id reply: %v", replies)
	}
	// Strict argument decode: an extra field is a tool error, not a silent drop.
	text, isErr := toolText(t, resultOf(t, replies, "9"))
	if !isErr || !strings.Contains(text, "invalid arguments") {
		t.Fatalf("extra argument: %q isError=%v", text, isErr)
	}
}

// TestServeLargeLineAndConcurrentPing sends a request line far past 64 KB and a
// ping after it. The ping must be answered, and the large line must not stop
// the server reading.
func TestServeLargeLineAndConcurrentPing(t *testing.T) {
	shortPeerDir(t)
	big := strings.Repeat("a", 300<<10)
	req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"session_id":"ses_none","content":"` + big + `"}}}`
	replies := serveLines(t, false, req, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if _, ok := replies["2"]; !ok {
		t.Fatal("ping after a large line got no reply")
	}
	if _, isErr := toolText(t, resultOf(t, replies, "1")); !isErr {
		t.Fatal("a send to a session that is not live must be a tool error")
	}
}

func TestSanitizeFrom(t *testing.T) {
	cases := map[string]string{
		"Claude Code":           "Claude-Code",
		"":                      "mcp",
		"cursor":                "cursor",
		"a.b_c-1":               "a.b_c-1",
		"ü":                     "-",
		"x[y]":                  "x-y-",
		strings.Repeat("z", 60): strings.Repeat("z", 40),
	}
	for in, want := range cases {
		if got := sanitizeFrom(in); got != want {
			t.Errorf("sanitizeFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestListSessionsEmptyIsAnArray: with no session on the socket the page is an
// empty JSON array, not null, so a client can iterate it.
func TestListSessionsEmptyIsAnArray(t *testing.T) {
	dir := shortPeerDir(t)
	fakeSocket(t, dir, "1.sock", func(req peerctl.Request) peerctl.Response {
		return peerctl.Response{}
	})
	replies := serveLines(t, false, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`)
	text, isErr := toolText(t, resultOf(t, replies, "1"))
	if isErr || text != `{"sessions":[],"total":0}` {
		t.Fatalf("empty list = %q isError=%v", text, isErr)
	}
}

func TestServeArgsRefused(t *testing.T) {
	if err := runServe([]string{"extra"}); err == nil {
		t.Fatal("runServe with arguments must fail")
	}
}

// fakePeer is a peerctl.Host that also serves tools. It records every call.
type fakePeer struct {
	mu       sync.Mutex
	sessions []peerctl.SessionInfo
	queued   []string
	tools    []string
	reply    string
}

func (p *fakePeer) Sessions() ([]peerctl.SessionInfo, error) { return p.sessions, nil }
func (p *fakePeer) Info(id string) (peerctl.SessionInfo, error) {
	for _, s := range p.sessions {
		if s.ID == id {
			return s, nil
		}
	}
	return peerctl.SessionInfo{}, io.EOF
}
func (p *fakePeer) Ask(_ context.Context, _, from, q string) (string, error) {
	return "answer from " + from + " to " + q, nil
}
func (p *fakePeer) Queue(id, from, marked string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queued = append(p.queued, id+"|"+marked)
	return nil
}
func (p *fakePeer) Stop(string, string) error   { return nil }
func (p *fakePeer) Pause(string, string) error  { return nil }
func (p *fakePeer) Resume(string, string) error { return nil }
func (p *fakePeer) Browser(context.Context, string, peerctl.BrowserCall) (string, error) {
	return "", nil
}
func (p *fakePeer) CallTool(_ context.Context, from, tool string, args json.RawMessage) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tools = append(p.tools, from+" "+tool+" "+string(args))
	return p.reply, nil
}
func (p *fakePeer) toolCalls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.tools...)
}

// TestServeRoundTripOverSocket drives the MCP server against a real peer socket
// served by peerctl.Register: list, info, send, ask, the tool routing, the
// requester name, and the resolver refusal for a session that is not live.
func TestServeRoundTripOverSocket(t *testing.T) {
	shortPeerDir(t)
	host := &fakePeer{
		sessions: []peerctl.SessionInfo{
			{ID: "ses_b", Title: "second", Kind: peerctl.KindServe, PID: 1},
			{ID: "ses_a", Title: "first", Kind: peerctl.KindServe, PID: 1},
		},
		reply: `{"tabs":[],"total":0}`,
	}
	unregister, err := peerctl.Register(host)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	// Unguarded, so the resolver calls reach the live check.
	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"Cursor IDE"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_sessions","arguments":{"limit":1,"offset":1}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"session_info","arguments":{"session_id":"ses_a"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_message","arguments":{"session_id":"ses_a","content":"hello"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"ask_session","arguments":{"session_id":"ses_a","question":"why?"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"open_tabs","arguments":{"limit":5}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"resolve_permission","arguments":{"session_id":"ses_gone","request_id":"c1","decision":"allow"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"resolve_permission","arguments":{"session_id":"ses_a","request_id":"c1","decision":"maybe"}}}`,
	)

	list := resultOf(t, replies, "2")
	text, isErr := toolText(t, list)
	if isErr {
		t.Fatalf("list_sessions: %s", text)
	}
	var page struct {
		Sessions []peerctl.SessionInfo `json:"sessions"`
		Total    int                   `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"sessions":[`) {
		t.Fatalf("a page must be a JSON array, got %s", text)
	}
	if page.Total != 2 || len(page.Sessions) != 1 || page.Sessions[0].ID != "ses_b" {
		t.Fatalf("list page = %+v, want the second of two sorted sessions", page)
	}

	if text, isErr := toolText(t, resultOf(t, replies, "3")); isErr || !strings.Contains(text, `"id":"ses_a"`) {
		t.Fatalf("session_info = %q isError=%v", text, isErr)
	}

	if text, isErr := toolText(t, resultOf(t, replies, "4")); isErr || !strings.Contains(text, "queued") {
		t.Fatalf("send_message = %q isError=%v", text, isErr)
	}
	host.mu.Lock()
	queued := append([]string(nil), host.queued...)
	host.mu.Unlock()
	if len(queued) != 1 || !strings.HasPrefix(queued[0], "ses_a|[external-agent:Cursor-IDE]\nhello") {
		t.Fatalf("queued = %v, want the external-agent marker with the sanitized name", queued)
	}

	if text, isErr := toolText(t, resultOf(t, replies, "5")); isErr || !strings.Contains(text, "answer from Cursor-IDE to why?") {
		t.Fatalf("ask_session = %q isError=%v", text, isErr)
	}

	if text, isErr := toolText(t, resultOf(t, replies, "6")); isErr || text != `{"tabs":[],"total":0}` {
		t.Fatalf("open_tabs = %q isError=%v", text, isErr)
	}
	calls := host.toolCalls()
	if len(calls) != 1 || calls[0] != `Cursor-IDE open_tabs {"limit":5}` {
		t.Fatalf("tool calls = %v, want one open_tabs call with the client's paging", calls)
	}

	if text, isErr := toolText(t, resultOf(t, replies, "7")); !isErr || !strings.Contains(text, "no live ocode session matches") {
		t.Fatalf("resolve on a session that is not live = %q isError=%v", text, isErr)
	}
	if _, isErr := toolText(t, resultOf(t, replies, "8")); !isErr {
		t.Fatal("a decision other than allow or deny must be refused")
	}
	for _, c := range host.toolCalls() {
		if strings.Contains(c, "permission_resolve") {
			t.Fatalf("a refused resolve reached the server: %s", c)
		}
	}
}

// fakeSocket serves one peer socket that answers OpList with sessions and every
// OpTool with noToolHost. It answers the way a TUI does: sessions, no tools.
func fakeSocket(t *testing.T, dir, name string, handle func(peerctl.Request) peerctl.Response) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				line, err := bufio.NewReader(c).ReadBytes('\n')
				if err != nil {
					return
				}
				var req peerctl.Request
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				b, _ := json.Marshal(handle(req))
				_, _ = c.Write(append(b, '\n'))
			}(conn)
		}
	}()
}

// TestToolRoutingSkipsSocketsWithoutTools pins the fallthrough: a socket with
// no tool host is passed over, the next one answers, and a tool error from the
// answering socket is final (it is not retried elsewhere).
func TestToolRoutingSkipsSocketsWithoutTools(t *testing.T) {
	dir := shortPeerDir(t)
	tuiSessions := []peerctl.SessionInfo{{ID: "ses_tui", Title: "tui"}}
	// "1.sock" sorts first: a TUI-like socket that lists the session but has no tools.
	fakeSocket(t, dir, "1.sock", func(req peerctl.Request) peerctl.Response {
		if req.Op == peerctl.OpList {
			return peerctl.Response{Sessions: tuiSessions}
		}
		return peerctl.Response{Error: peerctl.NoToolHostError}
	})
	served := 0
	var mu sync.Mutex
	fakeSocket(t, dir, "2.sock", func(req peerctl.Request) peerctl.Response {
		if req.Op == peerctl.OpList {
			return peerctl.Response{}
		}
		mu.Lock()
		served++
		mu.Unlock()
		if req.Tool == "session_read" {
			return peerctl.Response{Error: "session \"ses_tui\" is not found"}
		}
		return peerctl.Response{Result: `{"sessions":[],"total":0}`}
	})

	replies := serveLines(t, true,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_sessions","arguments":{"query":"x"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_session","arguments":{"session_id":"ses_tui"}}}`,
	)
	if text, isErr := toolText(t, resultOf(t, replies, "1")); isErr || text != `{"sessions":[],"total":0}` {
		t.Fatalf("search_sessions = %q isError=%v, want the second socket's answer", text, isErr)
	}
	// The owner (1.sock) has no tools, so the call moves to 2.sock, which
	// answers with an error. That error is returned and not retried.
	text, isErr := toolText(t, resultOf(t, replies, "2"))
	if !isErr || !strings.Contains(text, "is not found") {
		t.Fatalf("read_session = %q isError=%v, want the answering socket's error", text, isErr)
	}
	mu.Lock()
	defer mu.Unlock()
	if served != 2 {
		t.Fatalf("the tool socket served %d calls, want 2 (search, then read)", served)
	}
}

// TestToolRoutingWithoutAnyToolHost reports the no-tool case in words, not a
// protocol error.
func TestToolRoutingWithoutAnyToolHost(t *testing.T) {
	dir := shortPeerDir(t)
	fakeSocket(t, dir, "1.sock", func(req peerctl.Request) peerctl.Response {
		if req.Op == peerctl.OpList {
			return peerctl.Response{}
		}
		return peerctl.Response{Error: peerctl.NoToolHostError}
	})
	replies := serveLines(t, true,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_sessions","arguments":{}}}`,
	)
	text, isErr := toolText(t, resultOf(t, replies, "1"))
	if !isErr || !strings.Contains(text, "no running ocode process exposes tools") {
		t.Fatalf("no tool host: %q isError=%v", text, isErr)
	}
}

// TestNoAppRunningIsSaidPlainly: with no peer socket at all, a tool says so.
func TestNoAppRunningIsSaidPlainly(t *testing.T) {
	shortPeerDir(t)
	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`,
	)
	text, isErr := toolText(t, resultOf(t, replies, "1"))
	if !isErr || !strings.Contains(text, "no ocode app is running") {
		t.Fatalf("no app: %q isError=%v", text, isErr)
	}
}

// TestPeerDirWithZeroSessionsIsKept: a process that lists no sessions still
// answers the tool calls that do not name a session.
func TestPeerDirWithZeroSessionsIsKept(t *testing.T) {
	dir := shortPeerDir(t)
	fakeSocket(t, dir, "1.sock", func(req peerctl.Request) peerctl.Response {
		if req.Op == peerctl.OpList {
			return peerctl.Response{}
		}
		return peerctl.Response{Result: `{"sessions":[],"total":0}`}
	})
	replies := serveLines(t, true,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_sessions","arguments":{}}}`,
	)
	if _, isErr := toolText(t, resultOf(t, replies, "1")); isErr {
		t.Fatal("a server with zero sessions was dropped")
	}
}

// TestAgentStartedFromEnvironment pins the self-escalation guard's input: either
// variable, set to any value (even empty), marks the server as agent-started.
func TestAgentStartedFromEnvironment(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"none":             {},
		"session id":       {"OCODE_SESSION_ID": "ses_x"},
		"session id empty": {"OCODE_SESSION_ID": ""},
		"mcp child":        {"OCODE_MCP_CHILD": "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("OCODE_SESSION_ID", "")
			t.Setenv("OCODE_MCP_CHILD", "")
			os.Unsetenv("OCODE_SESSION_ID")
			os.Unsetenv("OCODE_MCP_CHILD")
			for k, v := range env {
				t.Setenv(k, v)
			}
			want := len(env) > 0
			if got := agentStarted(); got != want {
				t.Fatalf("agentStarted() = %v with env %v, want %v", got, env, want)
			}
		})
	}
}
