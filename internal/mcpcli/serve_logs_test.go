package mcpcli

import (
	"strconv"
	"strings"
	"testing"
)

// TestMCPReadLogsListedWhenResolversHidden: read_logs is not a resolver, so an
// agent-started (guarded) server still lists it.
func TestMCPReadLogsListedWhenResolversHidden(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	replies := serveLines(t, true, accessInit, accessToolsLst)
	names := toolNames(t, replies, "3")
	found := false
	for _, n := range names {
		if n == "read_logs" {
			found = true
		}
	}
	if !found {
		t.Fatalf("read_logs missing from guarded tools/list: %v", names)
	}
}

// TestMCPReadLogsArgumentChecks: bad arguments are tool errors, and nothing is
// forwarded to the app.
func TestMCPReadLogsArgumentChecks(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	bad := map[string]string{
		"missing source":        `{"name":"read_logs","arguments":{}}`,
		"unknown source":        `{"name":"read_logs","arguments":{"source":"stdout"}}`,
		"file with frontend":    `{"name":"read_logs","arguments":{"source":"frontend","file":"desktop.log"}}`,
		"limit above the max":   `{"name":"read_logs","arguments":{"source":"backend","limit":501}}`,
		"unknown argument name": `{"name":"read_logs","arguments":{"source":"backend","bogus":true}}`,
	}
	id := 10
	for name, params := range bad {
		id++
		line := `{"jsonrpc":"2.0","id":` + strconv.Itoa(id) + `,"method":"tools/call","params":` + params + `}`
		replies := serveLines(t, false, accessInit, line)
		text, isErr := toolText(t, resultOf(t, replies, strconv.Itoa(id)))
		if !isErr {
			t.Fatalf("%s: expected a tool error, got %q", name, text)
		}
	}
	if calls := host.toolCalls(); len(calls) != 0 {
		t.Fatalf("invalid read_logs arguments were forwarded to the app: %v", calls)
	}
}

// TestMCPReadLogsForwardsToToolHost: a valid call reaches the app's tool host
// through OpTool, with no session id.
func TestMCPReadLogsForwardsToToolHost(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	line := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_logs","arguments":{"source":"frontend","search":"boom","limit":5}}}`
	replies := serveLines(t, false, accessInit, line)
	text, isErr := toolText(t, resultOf(t, replies, "2"))
	if isErr {
		t.Fatalf("valid read_logs refused: %s", text)
	}
	calls := host.toolCalls()
	if len(calls) != 1 || !strings.Contains(calls[0], " read_logs ") {
		t.Fatalf("tool host calls = %v, want one read_logs call", calls)
	}
}
