package agent

import (
	"context"
	"encoding/json"
	"testing"
)

// TestContentGuardWebfetchHonoursAllowedURLs pins that the dedicated content-guard
// allowlist (permissions.content_guard.allowed_urls) skips the content scan for a
// webfetch URL it covers, exactly like permissions.allowed_hosts already does, and
// that neither list covers an unlisted host. Path-prefix entries keep their
// boundary rules: the prefix sibling and the host root are still judged.
func TestContentGuardWebfetchHonoursAllowedURLs(t *testing.T) {
	h := &contentGuardHarness{verdict: contentGuardVerdictClean, confidence: 0.95, concern: contentGuardConcernNone}
	a := newContentGuardAgent(t, h)
	a.Permissions().SetContentGuardAllowedURLs([]string{"docs.example.com", "guide.example/section"})

	cases := []struct {
		name, url string
		wantScan  bool
	}{
		{"listed host", "https://docs.example.com/x", false},
		{"listed path prefix", "https://guide.example/section/a?b=1", false},
		{"root of a path-prefix host", "https://guide.example/", true},
		{"sibling of the path prefix", "https://guide.example/sectionx", true},
		{"unlisted host", "https://other.test/x", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := `{"url":"` + tc.url + `"}`
			if got := a.contentGuardApplies("webfetch", args); got != tc.wantScan {
				t.Fatalf("contentGuardApplies(webfetch %s) = %v, want %v", tc.url, got, tc.wantScan)
			}
		})
	}

	// The judge really is skipped for a listed URL and really runs for another.
	body := "# Docs\nSee the guide."
	before := h.requests
	if got := a.guardToolResult(context.Background(), "webfetch", `{"url":"https://docs.example.com/x"}`, body); got != body {
		t.Fatalf("listed webfetch result changed: %q", got)
	}
	if h.requests != before {
		t.Fatalf("judge requests for a listed URL = %d, want 0", h.requests-before)
	}
	if got := a.guardToolResult(context.Background(), "webfetch", `{"url":"https://other.test/x"}`, body); got != body {
		t.Fatalf("unlisted clean webfetch result changed: %q", got)
	}
	if h.requests != before+1 {
		t.Fatalf("judge requests for an unlisted URL = %d, want 1", h.requests-before)
	}
}

// TestContentAllowlistChoiceAvailable pins the availability rule for the
// "always skip content check for host" choice: content ask, webfetch, and a
// parseable http(s) URL in the args. Everything else is refused, and the two
// existing always choices stay unavailable for every content ask.
func TestContentAllowlistChoiceAvailable(t *testing.T) {
	content := func(tool, args string) PermissionRequest {
		return PermissionRequest{ToolName: tool, Args: json.RawMessage(args), Scope: PermissionScopeContent, Rule: "content." + tool}
	}
	cases := []struct {
		name string
		req  PermissionRequest
		want bool
	}{
		{"webfetch https", content("webfetch", `{"url":"https://docs.example.com/x"}`), true},
		{"webfetch http", content("webfetch", `{"url":"http://docs.example.com/x"}`), true},
		{"mcp tool", content("github_create_issue", `{"title":"x"}`), false},
		{"webfetch without a url", content("webfetch", `{}`), false},
		{"webfetch non-http scheme", content("webfetch", `{"url":"ftp://docs.example.com/x"}`), false},
		{"webfetch malformed url", content("webfetch", `{"url":"://bad"}`), false},
		{"tool scope", PermissionRequest{ToolName: "webfetch", Args: json.RawMessage(`{"url":"https://x.test/"}`), Scope: PermissionScopeTool}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ContentAllowlistChoiceAvailable(tc.req); got != tc.want {
				t.Fatalf("ContentAllowlistChoiceAvailable(%+v) = %v, want %v", tc.req, got, tc.want)
			}
			// The new choice must never reopen the blanket always-allow buttons.
			if tc.req.Scope == PermissionScopeContent {
				if NewPermissionManager().AlwaysRuleChoiceAvailable(tc.req) {
					t.Error("AlwaysRuleChoiceAvailable = true for a content ask")
				}
				if AlwaysToolChoiceAvailable(tc.req) {
					t.Error("AlwaysToolChoiceAvailable = true for a content ask")
				}
			}
		})
	}

	hostCases := []struct {
		args, want string
	}{
		{`{"url":"https://Docs.Example.com/x"}`, "docs.example.com"},
		{`{"url":"https://Example.COM./x"}`, "example.com"},
		{`{"url":"http://[::1]:8080/"}`, "::1"},
		{`{"url":"ftp://docs.example.com/x"}`, ""},
		{`{"url":""}`, ""},
		{`not json`, ""},
	}
	for _, tc := range hostCases {
		if got := WebfetchHostFromArgs(json.RawMessage(tc.args)); got != tc.want {
			t.Errorf("WebfetchHostFromArgs(%s) = %q, want %q", tc.args, got, tc.want)
		}
	}

	// The saved entry must match the URL it came from through the same matcher
	// the guard uses, or the dialog would save an entry that exempts nothing.
	const rawURL = "https://Example.COM./guide"
	host := WebfetchHostFromArgs(json.RawMessage(`{"url":"` + rawURL + `"}`))
	if !urlAllowedBy(map[string]bool{host: true}, rawURL) {
		t.Fatalf("saved host %q does not cover %s", host, rawURL)
	}
}
