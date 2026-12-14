package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/browsertabs"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/termtabs"
	"github.com/u007/ocode/internal/tool"
)

// peerTarget is writeTarget with the target's project registered, so the peer
// socket's project check admits it. Without the registration the guard under
// test is never reached.
func peerTarget(t *testing.T) (*Handler, string) {
	t.Helper()
	h, id, _ := writeTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	h.projects = newTestProjectStore(t, root)
	return h, id
}

func peerCall(t *testing.T, h *Handler, tool, args string) (string, error) {
	t.Helper()
	return peerHost{h: h}.CallTool(context.Background(), "cc", tool, json.RawMessage(args))
}

// TestPeerToolCallRefusals is the table for what CallTool never lets through:
// a tool outside the allowlist, a host argument, a missing session id, a
// session whose project is not registered, the Pulse assistant's own session,
// and a resolver aimed at a session that is not live.
func TestPeerToolCallRefusals(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(h *Handler, id string)
		tool    string
		args    func(id string) string
		wantErr string
	}{
		{name: "tool outside the allowlist", tool: "bash", args: func(string) string { return `{}` }, wantErr: "not served on the peer socket"},
		{name: "session_send is not served", tool: "session_send", args: func(id string) string { return `{"session_id":"` + id + `"}` }, wantErr: "not served on the peer socket"},
		{name: "host argument refused", tool: "session_read", args: func(id string) string { return `{"session_id":"` + id + `","host":"box"}` }, wantErr: "host is not accepted"},
		{name: "missing session id", tool: "permission_resolve", args: func(string) string { return `{"request_id":"c1","decision":"deny"}` }, wantErr: "session_id is required"},
		{name: "blank session id", tool: "session_read", args: func(string) string { return `{"session_id":"   "}` }, wantErr: "session_id is required"},
		{name: "pulse assistant session", tool: "session_read", args: func(string) string { return `{"session_id":"pulse_abc"}` }, wantErr: "Pulse assistant's own session"},
		{
			name:    "unregistered project",
			prepare: func(h *Handler, _ string) { h.projects = newTestProjectStore(t) },
			tool:    "session_read",
			args:    func(id string) string { return `{"session_id":"` + id + `"}` },
			wantErr: "not a registered project root",
		},
		{
			name: "resolver on a session that is not live",
			prepare: func(h *Handler, id string) {
				h.sessions.Register("ses_idle", h.sessions.Lookup(id).ProjectRoot)
			},
			tool:    "permission_resolve",
			args:    func(string) string { return `{"session_id":"ses_idle","request_id":"c1","decision":"deny"}` },
			wantErr: "is not live here",
		},
		{name: "unknown field reaches the strict decode", tool: "session_read", args: func(id string) string { return `{"session_id":"` + id + `","bogus":1}` }, wantErr: "invalid arguments"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, id := peerTarget(t)
			if c.prepare != nil {
				c.prepare(h, id)
			}
			_, err := peerCall(t, h, c.tool, c.args(id))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("%s: err = %v, want it to contain %q", c.tool, err, c.wantErr)
			}
		})
	}
}

// TestPeerResolverCannotApproveHumanOnlyAsks pins that the socket inherits the
// Pulse guards: an elevation, box start or login-state ask is refused for an
// allow and stays pending, while a deny still goes through.
func TestPeerResolverCannotApproveHumanOnlyAsks(t *testing.T) {
	boxStart := agent.PermissionRequest{
		ToolName: "browser",
		Args:     json.RawMessage(`{"action":"start","backend":"upstash"}`),
		Scope:    agent.PermissionScopeTool,
		Rule:     agent.BrowserBoxStartRule,
		Command:  "start",
	}
	loginState := agent.PermissionRequest{
		ToolName: "browser",
		Args:     json.RawMessage(`{"action":"start","backend":"upstash"}`),
		Scope:    agent.PermissionScopeTool,
		Rule:     "tool.browser.login_state",
		Command:  "login-state",
	}
	elevation := agent.PermissionRequest{
		ToolName:         "bash",
		Command:          "sudo systemctl restart app",
		Args:             json.RawMessage(`{"command":"sudo systemctl restart app"}`),
		Scope:            agent.PermissionScopeBashPrefix,
		ElevationCommand: "sudo",
	}
	cases := []struct {
		name      string
		requestID string
		req       agent.PermissionRequest
		wantErr   string
		// denyPasses reports whether a deny is admitted. A box start or login
		// state may be denied; an elevation ask may not, by the Pulse guard.
		denyPasses bool
	}{
		// An elevation ask is human-only for every decision, so a deny is refused too.
		{name: "elevation", requestID: "el1", req: elevation, wantErr: "requires an interactive session", denyPasses: false},
		{name: "box start", requestID: "bs1", req: boxStart, wantErr: "must be approved by the user in that session", denyPasses: true},
		{name: "login state", requestID: "ls1", req: loginState, wantErr: "a login-state access must be approved by the user in that session", denyPasses: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, id := peerTarget(t)
			as := h.lookupAgentSession(id)
			as.mu.Lock()
			as.messages = append(as.messages, toolCallMessage(c.req.ToolName, string(c.req.Args)),
				permissionAskMessage(c.requestID, c.req))
			as.mu.Unlock()

			allow := `{"session_id":"` + id + `","request_id":"` + c.requestID + `","decision":"allow"}`
			_, err := peerCall(t, h, "permission_resolve", allow)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("allow on %s: err = %v, want %q", c.name, err, c.wantErr)
			}
			if !askStillPending(as, c.requestID) {
				t.Fatalf("the refused %s ask is no longer pending: the allow reached the resolver", c.name)
			}
			deny := `{"session_id":"` + id + `","request_id":"` + c.requestID + `","decision":"deny"}`
			_, err = peerCall(t, h, "permission_resolve", deny)
			if c.denyPasses && err != nil {
				t.Fatalf("deny on %s must still pass: %v", c.name, err)
			}
			if !c.denyPasses && err == nil {
				t.Fatalf("deny on %s was admitted; the Pulse guard refuses every decision", c.name)
			}
		})
	}
}

func askStillPending(as *agentSession, requestID string) bool {
	as.mu.Lock()
	defer as.mu.Unlock()
	for _, m := range as.messages {
		if m.ToolID == requestID && strings.HasPrefix(m.Content, tool.SentinelPermissionAsk) {
			return true
		}
	}
	return false
}

// TestPeerSessionAskReadsRegisteredSession checks the read path works for a
// registered session: session_ask returns the session's shape, not an error.
func TestPeerSessionAskReadsRegisteredSession(t *testing.T) {
	h, id := peerTarget(t)
	out, err := peerCall(t, h, "session_ask", `{"session_id":"`+id+`"}`)
	if err != nil {
		t.Fatalf("session_ask: %v", err)
	}
	if !strings.Contains(out, `"session_id"`) {
		t.Fatalf("session_ask result = %s", out)
	}
}

// TestPeerSessionSearch covers the filter, the sort, the page bounds and the
// argument checks of session_search.
func TestPeerSessionSearch(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	root := t.TempDir()
	h.workDir = root
	h.projects = newTestProjectStore(t, root)
	for _, s := range []struct{ id, title string }{
		{"ses_alpha", "Refactor the parser"},
		{"ses_beta", "Fix login redirect"},
		{"ses_gamma", "Login copy"},
		{"pulse_board", "Pulse chat"},
		{"ses_delta_child_x", "child task"},
	} {
		if err := session.SaveForDir(root, s.id, s.title, []agent.Message{{Role: "user", Content: "hi"}}, nil); err != nil {
			t.Fatalf("save %s: %v", s.id, err)
		}
	}

	t.Run("empty query lists registered sessions only", func(t *testing.T) {
		got := mustSearchIDs(t, h, `{}`)
		if len(got) != 3 {
			t.Fatalf("got %v, want the three ordinary sessions", got)
		}
		for _, id := range got {
			if strings.HasPrefix(id, pulseSessionPrefix) || strings.Contains(id, childSessionInfix) {
				t.Fatalf("session %s must never be listed", id)
			}
		}
		if total := mustSearchTotal(t, h, `{}`); total != 3 {
			t.Fatalf("total = %d, want 3", total)
		}
	})

	t.Run("query matches title and id, case-insensitively", func(t *testing.T) {
		for query, want := range map[string]int{
			"LOGIN":      2,
			"ses_alpha":  1,
			"parser":     1,
			"no-such-id": 0,
		} {
			args := `{"query":"` + query + `"}`
			if got := mustSearchTotal(t, h, args); got != want {
				t.Fatalf("%s: total %d, want %d", args, got, want)
			}
		}
	})

	t.Run("paging", func(t *testing.T) {
		all := mustSearchIDs(t, h, `{}`)
		page := mustSearchIDs(t, h, `{"limit":1,"offset":1}`)
		if len(page) != 1 || page[0] != all[1] {
			t.Fatalf("page 2 = %v, want %v", page, all[1:2])
		}
		if past := mustSearchIDs(t, h, `{"offset":50}`); len(past) != 0 {
			t.Fatalf("offset past the end returned %v", past)
		}
		if total := mustSearchTotal(t, h, `{"offset":50}`); total != 3 {
			t.Fatalf("total must not depend on the page: %d", total)
		}
	})

	t.Run("sorted by updated, then id", func(t *testing.T) {
		out, err := peerCall(t, h, "session_search", `{}`)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Sessions []peerSearchHit `json:"sessions"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(got.Sessions); i++ {
			a, b := got.Sessions[i-1], got.Sessions[i]
			if a.Updated < b.Updated || (a.Updated == b.Updated && a.ID > b.ID) {
				t.Fatalf("out of order: %+v before %+v", a, b)
			}
		}
	})

	for name, args := range map[string]string{
		"limit zero":      `{"limit":0}`,
		"limit too large": `{"limit":101}`,
		"negative offset": `{"offset":-1}`,
		"unknown field":   `{"bogus":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := peerCall(t, h, "session_search", args); err == nil {
				t.Fatalf("session_search %s must fail", args)
			}
		})
	}
}

func mustSearchTotal(t *testing.T, h *Handler, args string) int {
	t.Helper()
	out, err := peerCall(t, h, "session_search", args)
	if err != nil {
		t.Fatalf("session_search %s: %v", args, err)
	}
	var got struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	return got.Total
}

func mustSearchIDs(t *testing.T, h *Handler, args string) []string {
	t.Helper()
	out, err := peerCall(t, h, "session_search", args)
	if err != nil {
		t.Fatalf("session_search %s: %v", args, err)
	}
	var got struct {
		Sessions []peerSearchHit `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got.Sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

// TestEditorTabsRoute covers PUT /api/editor-tabs: the validation, a remote
// tab being dropped, an empty list clearing the window, and the expiry.
func TestEditorTabsRoute(t *testing.T) {
	put := func(h *Handler, body string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		h.HandlePutEditorTabs(rec, httptest.NewRequest(http.MethodPut, "/api/editor-tabs", strings.NewReader(body)))
		return rec.Code
	}
	cases := []struct {
		name string
		body string
		want int
	}{
		{name: "accepted", body: `{"viewer_id":"w1","tabs":[{"project":"/p","path":"a.go","active":true,"dirty":false}]}`, want: http.StatusNoContent},
		{name: "missing viewer id", body: `{"tabs":[]}`, want: http.StatusBadRequest},
		{name: "bad viewer id charset", body: `{"viewer_id":"w 1","tabs":[]}`, want: http.StatusBadRequest},
		{name: "tabs missing", body: `{"viewer_id":"w1"}`, want: http.StatusBadRequest},
		{name: "unknown field", body: `{"viewer_id":"w1","tabs":[],"content":"secret"}`, want: http.StatusBadRequest},
		{name: "tab without path", body: `{"viewer_id":"w1","tabs":[{"project":"/p","path":""}]}`, want: http.StatusBadRequest},
		{name: "too many tabs", body: `{"viewer_id":"w1","tabs":[` + strings.Repeat(`{"project":"/p","path":"a"},`, maxEditorTabsPerWindow) + `{"project":"/p","path":"a"}]}`, want: http.StatusBadRequest},
		{name: "over the body cap", body: `{"viewer_id":"w1","tabs":[{"project":"/p","path":"` + strings.Repeat("x", maxEditorTabsBody) + `"}]}`, want: http.StatusRequestEntityTooLarge},
		{name: "empty list clears", body: `{"viewer_id":"w1","tabs":[]}`, want: http.StatusNoContent},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := NewHandler()
			if got := put(h, c.body); got != c.want {
				t.Fatalf("status %d, want %d", got, c.want)
			}
		})
	}

	t.Run("remote tab dropped, local kept", func(t *testing.T) {
		h := NewHandler()
		put(h, `{"viewer_id":"w1","tabs":[{"project":"/p","path":"a.go"},{"project":"box::/r","path":"b.go","host":"box"}]}`)
		live := h.editorTabs.live(time.Now())
		tabs := live["w1"].Tabs
		if len(tabs) != 1 || tabs[0].Path != "a.go" {
			t.Fatalf("stored tabs = %+v, want only the local a.go", tabs)
		}
	})

	t.Run("empty list clears the window", func(t *testing.T) {
		h := NewHandler()
		put(h, `{"viewer_id":"w1","tabs":[{"project":"/p","path":"a.go"}]}`)
		put(h, `{"viewer_id":"w1","tabs":[]}`)
		if _, ok := h.editorTabs.live(time.Now())["w1"]; ok {
			t.Fatal("an empty push left the window in place")
		}
	})

	t.Run("expired windows drop out", func(t *testing.T) {
		var s editorTabsStore
		now := time.Now()
		s.put("old", []editorTabRecord{{Project: "/p", Path: "a.go"}}, now.Add(-editorTabsMaxAge-time.Second))
		s.put("fresh", []editorTabRecord{{Project: "/p", Path: "b.go"}}, now)
		live := s.live(now)
		if _, ok := live["old"]; ok {
			t.Fatal("a window older than editorTabsMaxAge is still live")
		}
		if _, ok := live["fresh"]; !ok {
			t.Fatal("a fresh window was dropped")
		}
	})

	t.Run("window cap evicts the stalest", func(t *testing.T) {
		var s editorTabsStore
		now := time.Now()
		for i := 0; i <= maxEditorWindows; i++ {
			id := "w" + string(rune('A'+i%26)) + string(rune('a'+i/26))
			s.put(id, []editorTabRecord{{Project: "/p", Path: "a"}}, now.Add(time.Duration(i)*time.Millisecond))
		}
		if got := len(s.live(now)); got != maxEditorWindows {
			t.Fatalf("%d windows kept, want %d", got, maxEditorWindows)
		}
		if _, ok := s.live(now)["wAa"]; ok {
			t.Fatal("the stalest window survived the cap")
		}
	})
}

// TestOpenTabsTool reads the lists open_tabs reports, and checks the filters:
// registered roots only, no remote keys, no pulse previews, and a preview
// reduced to path, kind and location.
func TestOpenTabsTool(t *testing.T) {
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	h.termTabsStore = mustTermStore(t)
	h.browserTabsStore = mustBrowserStore(t)
	if err := h.termTabsStore.ApplyBulk(map[string]termtabs.ProjectTerminals{
		root:           {Terminals: []termtabs.Terminal{{ID: "t1", Title: "zsh"}}},
		"box::/remote": {Terminals: []termtabs.Terminal{{ID: "t9", Title: "remote"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.browserTabsStore.ApplyBulk(map[string]browsertabs.ProjectBrowsers{
		root: {
			Tabs:     []browsertabs.Tab{{ID: "b1", Title: "Docs"}},
			ActiveID: "b1",
			Surfaces: map[string]browsertabs.Surface{"b1": {URL: "https://docs.example/"}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	put := func(path string, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/editor-tabs", strings.NewReader(body))
		h.HandlePutEditorTabs(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
	}
	put("editor", `{"viewer_id":"w1","tabs":[{"project":"`+root+`","path":"main.go","active":true,"dirty":true},{"project":"/elsewhere","path":"x.go"}]}`)

	// The preview carries sensitive text on purpose; none of it may come back.
	rec := httptest.NewRecorder()
	h.HandlePutSessionViewer(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(
		`{"path":"report.pdf","kind":"pdf","location":{"page":3,"pageCount":9},"selection":"SECRET-SELECTION","visibleText":"SECRET-VISIBLE"}`)), id)
	h.HandlePutSessionViewer(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/", strings.NewReader(
		`{"path":"pulse.md","kind":"markdown"}`)), "pulse_board")

	out, err := peerCall(t, h, "open_tabs", `{}`)
	if err != nil {
		t.Fatalf("open_tabs: %v", err)
	}
	for _, leak := range []string{"SECRET-SELECTION", "SECRET-VISIBLE", "/elsewhere", "box::/remote", "pulse.md", "remote"} {
		if strings.Contains(out, leak) {
			t.Fatalf("open_tabs leaked %q: %s", leak, out)
		}
	}
	var got struct {
		Tabs  []map[string]any `json:"tabs"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, tab := range got.Tabs {
		kinds[tab["kind"].(string)]++
	}
	if kinds["editor"] != 1 || kinds["terminal"] != 1 || kinds["browser"] != 1 || kinds["preview"] != 1 || got.Total != 4 {
		t.Fatalf("kinds = %v total = %d in %s", kinds, got.Total, out)
	}
	if !strings.Contains(out, `"path":"report.pdf"`) || !strings.Contains(out, `"page":3`) {
		t.Fatalf("preview path or location missing: %s", out)
	}

	t.Run("project filter", func(t *testing.T) {
		filtered, err := peerCall(t, h, "open_tabs", `{"project":"`+root+`"}`)
		if err != nil || filtered != out {
			t.Fatalf("filter by the only project changed the result: %v", err)
		}
		if _, err := peerCall(t, h, "open_tabs", `{"project":"/not/registered"}`); err == nil || !strings.Contains(err.Error(), "not a registered project root") {
			t.Fatalf("unregistered project: err = %v", err)
		}
	})

	t.Run("paging", func(t *testing.T) {
		page, err := peerCall(t, h, "open_tabs", `{"limit":1,"offset":2}`)
		if err != nil {
			t.Fatal(err)
		}
		var p struct {
			Tabs  []map[string]any `json:"tabs"`
			Total int              `json:"total"`
		}
		if err := json.Unmarshal([]byte(page), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Tabs) != 1 || p.Total != 4 {
			t.Fatalf("page = %s", page)
		}
	})
}

func mustTermStore(t *testing.T) *termtabs.Store {
	t.Helper()
	s, err := termtabs.NewStoreAt(filepath.Join(t.TempDir(), "terminals.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustBrowserStore(t *testing.T) *browsertabs.Store {
	t.Helper()
	s, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
