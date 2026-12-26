package mcpcli

import (
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sessionReadNames is every read tool this file serves.
var sessionReadNames = []string{
	"session_todo", "session_changes", "lsp_status", "lsp_diagnostics", "list_files",
	"read_file", "git_status", "git_diff", "git_log", "git_show", "session_state",
}

// TestMCPSessionReadToolsListed: every read tool is listed, sorted, both with
// and without the resolver tools hidden.
func TestMCPSessionReadToolsListed(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	for _, guarded := range []bool{false, true} {
		replies := serveLines(t, guarded, accessInit, accessToolsLst)
		names := toolNames(t, replies, "3")
		if !sort.StringsAreSorted(names) {
			t.Fatalf("guarded=%v: tools not sorted: %v", guarded, names)
		}
		have := map[string]bool{}
		for _, n := range names {
			have[n] = true
		}
		for _, want := range sessionReadNames {
			if !have[want] {
				t.Fatalf("guarded=%v: %s missing from tools/list %v", guarded, want, names)
			}
		}
	}
}

// TestMCPSessionReadNotCloudScoped: the cloud relay is an explicit allowlist.
// None of the read tools is in it, so none is served to a public connector.
func TestMCPSessionReadNotCloudScoped(t *testing.T) {
	for _, name := range sessionReadNames {
		if scope, ok := cloudRelayScopes[name]; ok {
			t.Fatalf("%s is in cloudRelayScopes with scope %q; read tools must stay off the relay", name, scope)
		}
	}
}

// TestMCPSessionReadArgumentChecks: an argument no read tool takes is a tool
// error, and nothing is forwarded to the app.
func TestMCPSessionReadArgumentChecks(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	accessTestPeer(t)

	bad := map[string]string{
		"unknown argument on git_status": `{"name":"git_status","arguments":{"project":"/x","bogus":true}}`,
		"unknown argument on read_file":  `{"name":"read_file","arguments":{"path":"a.go","bogus":true}}`,
	}
	id := 20
	for name, params := range bad {
		id++
		line := `{"jsonrpc":"2.0","id":` + strconv.Itoa(id) + `,"method":"tools/call","params":` + params + `}`
		replies := serveLines(t, false, accessInit, line)
		text, isErr := toolText(t, resultOf(t, replies, strconv.Itoa(id)))
		if !isErr {
			t.Fatalf("%s: expected a tool error, got %q", name, text)
		}
	}
}

// TestMCPSessionReadNearCapReplyCrossesSocket: a reply at the 256 KB text cap
// comes back intact through the real peer socket and the MCP reply. Nothing on
// the path cuts a reply at the request-size bound, which applies to requests only.
func TestMCPSessionReadNearCapReplyCrossesSocket(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)
	reply := `{"content":"` + strings.Repeat(`a\n`, 128<<10) + `"}`
	host.mu.Lock()
	host.reply = reply
	host.mu.Unlock()

	line := `{"jsonrpc":"2.0","id":40,"method":"tools/call","params":{"name":"read_file","arguments":{"project":"/x","path":"a.txt"}}}`
	replies := serveLines(t, false, accessInit, line)
	text, isErr := toolText(t, resultOf(t, replies, "40"))
	if isErr {
		t.Fatalf("near-cap read_file refused: %s", text)
	}
	if text != reply {
		t.Fatalf("reply of %d bytes came back as %d bytes", len(reply), len(text))
	}
}
