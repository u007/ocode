package mcpcloud

import (
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/mcplog"
)

// useTestMCPLog gives the test its own empty log. Background relay work from an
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

// TestMCPLogRelayErrorRecordsOneRowPerChange: the poll loop retries a steady
// failure every few seconds, so a repeated error is logged once; a new error
// text is logged again.
func TestMCPLogRelayErrorRecordsOneRowPerChange(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	r := &Relay{}
	r.setError("hub URL: boom")
	r.setError("hub URL: boom")
	r.setError("hub URL: boom")
	r.setError("load sync token: other")

	store, err := mcplog.Default()
	if err != nil {
		t.Fatalf("mcplog.Default: %v", err)
	}
	page, err := store.Search("", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 2 {
		t.Fatalf("rows = %d, want 2 (one per distinct error): %+v", page.Total, page.Entries)
	}
	for _, e := range page.Entries {
		if e.Direction != mcplog.DirectionInbound || e.Transport != mcplog.TransportCloud ||
			e.Method != "relay" || e.Status != mcplog.StatusError {
			t.Fatalf("row = %+v, want an inbound cloud relay error row", e)
		}
	}
	if page.Entries[0].Error != "load sync token: other" || page.Entries[1].Error != "hub URL: boom" {
		t.Fatalf("errors = %q, %q; want newest first", page.Entries[0].Error, page.Entries[1].Error)
	}
}
