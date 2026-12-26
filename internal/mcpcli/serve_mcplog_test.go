package mcpcli

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcplog"
)

// useTestMCPLog gives the test its own empty log. Background MCP work from an
// earlier test can still append, so counts are read from this store only.
func useTestMCPLog(t *testing.T) {
	t.Helper()
	s, err := mcplog.Open(filepath.Join(t.TempDir(), "mcp-logs.db"), func() (int, error) { return 5, nil })
	if err != nil {
		t.Fatalf("mcplog.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	t.Cleanup(mcplog.UseStoreForTest(s))
}

// mcplogRows returns every row in the test's log, newest first.
func mcplogRows(t *testing.T) []mcplog.Entry {
	t.Helper()
	store, err := mcplog.Default()
	if err != nil {
		t.Fatalf("mcplog.Default: %v", err)
	}
	page, err := store.Search("", 100, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	return page.Entries
}

// TestMCPLogCloudScopeDeniedRecordsRefused: a relayed tools/call without its
// scope is refused before handleLine runs, and that refusal is still logged.
func TestMCPLogCloudScopeDeniedRecordsRefused(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"stop_session","arguments":{"session_id":"abc"}}}`)
	reply, ok := NewCloudRelay().Handle(context.Background(), raw, []string{"ocode:read"})
	if !ok || !strings.Contains(string(reply), "needs the ocode:control permission") {
		t.Fatalf("Handle = %q, %v; want the scope refusal", reply, ok)
	}
	rows := mcplogRows(t)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1: %+v", len(rows), rows)
	}
	e := rows[0]
	if e.Status != mcplog.StatusRefused || e.Transport != mcplog.TransportCloud ||
		e.Tool != "stop_session" || e.Scopes != "ocode:read" || e.SessionID != "abc" ||
		e.Direction != mcplog.DirectionInbound || e.Method != "tools/call" {
		t.Fatalf("row = %+v, want a refused cloud stop_session row with scopes ocode:read", e)
	}
}

// TestMCPLogToolErrorRecordsError: a tool that answers isError:true with a nil Go
// error is logged as error, not ok.
func TestMCPLogToolErrorRecordsError(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	var out bytes.Buffer
	s := newMCPServer(&out, false)
	s.handleLine(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_session","arguments":{}}}`))
	if !strings.Contains(out.String(), `"isError":true`) {
		t.Fatalf("reply = %s, want an isError result", out.String())
	}
	rows := mcplogRows(t)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Status != mcplog.StatusError || rows[0].Tool != "read_session" || rows[0].Error == "" {
		t.Fatalf("row = %+v, want an error row for read_session with error text", rows[0])
	}
}

// TestMCPLogAccessOffRecordsRefused: the access-off refusal is refused, not error.
func TestMCPLogAccessOffRecordsRefused(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := newMCPServer(&out, false)
	s.handleLine(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_session","arguments":{"session_id":"s1"}}}`))
	rows := mcplogRows(t)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Status != mcplog.StatusRefused || rows[0].Tool != "read_session" ||
		rows[0].SessionID != "s1" || rows[0].Error != config.MCPAccessOffMessage {
		t.Fatalf("row = %+v, want a refused read_session row carrying the access-off message", rows[0])
	}
}

// TestMCPLogInitializeNamesPeerAndPingIsNotLogged: initialize is logged with the
// client name it just set; ping is not logged; tools/list is logged as a count.
func TestMCPLogInitializeNamesPeerAndPingIsNotLogged(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	var out bytes.Buffer
	s := newMCPServer(&out, false)
	ctx := context.Background()
	s.handleLine(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"my client"}}}`))
	s.handleLine(ctx, []byte(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	s.handleLine(ctx, []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`))

	rows := mcplogRows(t)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (initialize and tools/list, no ping): %+v", len(rows), rows)
	}
	list, init := rows[0], rows[1]
	if list.Method != "tools/list" || list.Detail != strconv.Itoa(len(s.names))+" tools" {
		t.Fatalf("tools/list row = %+v, want detail %q", list, strconv.Itoa(len(s.names))+" tools")
	}
	if init.Method != "initialize" || init.Peer != "my-client" || init.Transport != mcplog.TransportStdio {
		t.Fatalf("initialize row = %+v, want peer my-client on stdio", init)
	}
}
