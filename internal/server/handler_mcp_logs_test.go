package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcplog"
)

// useTestMCPLog gives the test its own empty log. Background MCP work from an
// earlier test can still append, so counts are read from this store only.
func useTestMCPLog(t *testing.T) {
	t.Helper()
	s, err := mcplog.Open(filepath.Join(t.TempDir(), "mcp-logs.db"), config.MCPLogRetentionDays)
	if err != nil {
		t.Fatalf("mcplog.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	t.Cleanup(mcplog.UseStoreForTest(s))
}

// mcpLogRequest runs one handler against a fresh request and returns the recorder.
func mcpLogRequest(t *testing.T, handler func(http.ResponseWriter, *http.Request), method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// TestMCPLogsListContract: GET /api/mcp-logs returns the documented shape, newest
// first, with the default and clamped limits, the offset and q behaviour, and
// 400s for bad paging values.
func TestMCPLogsListContract(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	h := &Handler{}

	// An empty log still answers entries as [], never null.
	rec := mcpLogRequest(t, h.HandleListMCPLogs, http.MethodGet, "/api/mcp-logs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries":[]`) {
		t.Fatalf("empty list = %d %s, want 200 with entries []", rec.Code, rec.Body.String())
	}

	store, err := mcplog.Default()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i, tool := range []string{"open_tabs", "read_session", "send_message"} {
		if err := store.Append(mcplog.Entry{TS: base.Add(time.Duration(i) * time.Second),
			Direction: mcplog.DirectionInbound, Transport: mcplog.TransportStdio, Peer: "claude-code",
			Method: "tools/call", Tool: tool, Status: mcplog.StatusOK, DurationMS: 3}); err != nil {
			t.Fatal(err)
		}
	}

	rec = mcpLogRequest(t, h.HandleListMCPLogs, http.MethodGet, "/api/mcp-logs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entries []map[string]any `json:"entries"`
		Total   int64            `json:"total"`
		Limit   int              `json:"limit"`
		Offset  int              `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 3 || body.Limit != 50 || body.Offset != 0 || len(body.Entries) != 3 {
		t.Fatalf("list body = %+v, want total 3 limit 50 offset 0", body)
	}
	if body.Entries[0]["tool"] != "send_message" {
		t.Fatalf("first entry tool = %v, want newest (send_message)", body.Entries[0]["tool"])
	}
	for _, key := range []string{"id", "ts", "direction", "transport", "peer", "method", "tool",
		"session_id", "status", "duration_ms", "scopes", "detail", "error"} {
		if _, ok := body.Entries[0][key]; !ok {
			t.Fatalf("entry is missing %q: %v", key, body.Entries[0])
		}
	}
	if ts, _ := body.Entries[0]["ts"].(string); !strings.HasSuffix(ts, "Z") {
		t.Fatalf("ts = %q, want RFC3339Nano UTC", ts)
	}

	// q: an underscore matches only the tool that contains it.
	rec = mcpLogRequest(t, h.HandleListMCPLogs, http.MethodGet, "/api/mcp-logs?q=_tabs", "")
	if !strings.Contains(rec.Body.String(), `"tool":"open_tabs"`) || strings.Contains(rec.Body.String(), `"tool":"read_session"`) {
		t.Fatalf("q=_tabs = %s, want only open_tabs", rec.Body.String())
	}

	// limit is clamped to 200 and echoed.
	rec = mcpLogRequest(t, h.HandleListMCPLogs, http.MethodGet, "/api/mcp-logs?limit=500&offset=1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"limit":200`) || !strings.Contains(rec.Body.String(), `"offset":1`) {
		t.Fatalf("limit=500 = %d %s, want limit 200 offset 1", rec.Code, rec.Body.String())
	}

	for _, target := range []string{
		"/api/mcp-logs?limit=0", "/api/mcp-logs?limit=abc",
		"/api/mcp-logs?offset=-1", "/api/mcp-logs?offset=abc",
	} {
		if rec := mcpLogRequest(t, h.HandleListMCPLogs, http.MethodGet, target, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", target, rec.Code)
		}
	}
}

// TestMCPLogRetentionContract: the retention setting reads back, rejects a
// missing or sub-1 value, persists a valid one, and prunes rows past the new window.
func TestMCPLogRetentionContract(t *testing.T) {
	setHomeTree(t, t.TempDir())
	useTestMCPLog(t)
	h := &Handler{}

	rec := mcpLogRequest(t, h.HandleGetMCPLogRetention, http.MethodGet, "/api/config/ocode/mcp-log-retention", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"days":5}` {
		t.Fatalf("default GET = %d %s, want {\"days\":5}", rec.Code, rec.Body.String())
	}

	for name, body := range map[string]string{
		"days zero":    `{"days":0}`,
		"days missing": `{}`,
		"not json":     `{"days":`,
	} {
		rec := mcpLogRequest(t, h.HandleSetMCPLogRetention, http.MethodPut, "/api/config/ocode/mcp-log-retention", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	if days, err := config.MCPLogRetentionDays(); err != nil || days != 5 {
		t.Fatalf("stored days after refusals = %d, %v; want 5", days, err)
	}

	// A row four days old is inside the default window but outside a 3-day one.
	store, err := mcplog.Default()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(mcplog.Entry{TS: time.Now().Add(-4 * 24 * time.Hour),
		Direction: mcplog.DirectionOutbound, Transport: mcplog.TransportOutboundHTTP,
		Peer: "srv", Method: "tools/list", Status: mcplog.StatusOK}); err != nil {
		t.Fatal(err)
	}
	if page, _ := store.Search("", 10, 0); page.Total != 1 {
		t.Fatalf("seeded total = %d, want 1 inside the default window", page.Total)
	}

	rec = mcpLogRequest(t, h.HandleSetMCPLogRetention, http.MethodPut, "/api/config/ocode/mcp-log-retention", `{"days":3}`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"days":3}` {
		t.Fatalf("PUT days 3 = %d %s, want {\"days\":3}", rec.Code, rec.Body.String())
	}
	if days, err := config.MCPLogRetentionDays(); err != nil || days != 3 {
		t.Fatalf("stored days = %d, %v; want 3", days, err)
	}
	if page, _ := store.Search("", 10, 0); page.Total != 0 {
		t.Fatalf("total after PUT days 3 = %d, want the 4-day row pruned", page.Total)
	}
}
