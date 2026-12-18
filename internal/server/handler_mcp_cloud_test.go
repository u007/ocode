package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	ocodesync "github.com/u007/ocode/internal/sync"
)

func doGetMCPCloud(t *testing.T, h *Handler) (int, mcpCloudStatus, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleGetMCPCloudConfig(rec, httptest.NewRequest(http.MethodGet, "/api/config/ocode/mcp-cloud", nil))
	var out mcpCloudStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.Bytes()
}

func doPutMCPCloud(t *testing.T, h *Handler, body string) (int, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleSetMCPCloudConfig(rec, httptest.NewRequest(http.MethodPut, "/api/config/ocode/mcp-cloud", strings.NewReader(body)))
	return rec.Code, rec.Body.Bytes()
}

func TestMCPCloudStatusDefaultsAndURL(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OCODE_SYNC_URL", "https://hub.example.test")
	h := &Handler{}

	code, status, raw := doGetMCPCloud(t, h)
	if code != http.StatusOK {
		t.Fatalf("GET status = %d %s", code, raw)
	}
	if status.Enabled {
		t.Fatalf("cloud connector must default off: %+v", status)
	}
	if status.Available {
		t.Fatalf("available must be false without a sync token: %+v", status)
	}
	if status.DeviceID == "" || status.DeviceName == "" {
		t.Fatalf("device identity missing: %+v", status)
	}
	wantURL := "https://hub.example.test/api/mcp/ocode/" + status.DeviceID
	if status.PublicURL != wantURL {
		t.Fatalf("public_url = %q, want %q", status.PublicURL, wantURL)
	}
	if status.Relay.DeviceID != status.DeviceID || status.Relay.DeviceName != status.DeviceName {
		t.Fatalf("relay status device = %+v, want %s/%s", status.Relay, status.DeviceID, status.DeviceName)
	}
}

func TestMCPCloudEnableRequiresAccessAndSyncLogin(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OCODE_SYNC_URL", "https://hub.example.test")
	h := &Handler{}

	// No sync token yet.
	code, body := doPutMCPCloud(t, h, `{"enabled": true}`)
	if code != http.StatusConflict || !strings.Contains(string(body), "not logged in to sync") {
		t.Fatalf("enable without login = %d %s, want 409 not logged in", code, body)
	}
	if err := ocodesync.SaveToken("sync-token"); err != nil {
		t.Fatal(err)
	}
	// MCP access off.
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	code, body = doPutMCPCloud(t, h, `{"enabled": true}`)
	if code != http.StatusConflict || !strings.Contains(string(body), config.MCPAccessOffMessage) {
		t.Fatalf("enable with access off = %d %s, want 409 refusal", code, body)
	}
	// Malformed body.
	if err := config.SaveMCPAccessEnabled(true); err != nil {
		t.Fatal(err)
	}
	code, body = doPutMCPCloud(t, h, `{}`)
	if code != http.StatusBadRequest {
		t.Fatalf("PUT without enabled = %d %s, want 400", code, body)
	}
	// Stored setting stays off after refusals.
	enabled, err := config.MCPCloudEnabled()
	if err != nil || enabled {
		t.Fatalf("MCPCloudEnabled after refusals = %v, %v; want false", enabled, err)
	}
}

func TestMCPCloudRelayRoundTrip(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	if err := ocodesync.SaveToken("sync-token"); err != nil {
		t.Fatal(err)
	}
	payload := `{"jsonrpc":"2.0","id":11,"method":"tools/list"}`
	var mu sync.Mutex
	var served atomic.Bool
	var authHeader string
	var gotID string
	var gotResponse json.RawMessage
	delivered := make(chan struct{})
	var once sync.Once
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeader = r.Header.Get("Authorization")
		mu.Unlock()
		switch r.URL.Path {
		case "/api/ocode/mcp/poll":
			var body struct {
				DeviceID    string `json:"device_id"`
				DeviceName  string `json:"device_name"`
				WaitSeconds int    `json:"wait_seconds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode poll: %v", err)
			}
			if served.CompareAndSwap(false, true) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"request": map[string]any{"id": "req-42", "payload": json.RawMessage(payload)},
				})
				return
			}
			select {
			case <-r.Context().Done():
			case <-time.After(80 * time.Millisecond):
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"request": nil})
		case "/api/ocode/mcp/reply":
			var body struct {
				DeviceID  string          `json:"device_id"`
				RequestID string          `json:"request_id"`
				Response  json.RawMessage `json:"response"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode reply: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			gotID = body.RequestID
			gotResponse = body.Response
			mu.Unlock()
			once.Do(func() { close(delivered) })
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()
	t.Setenv("OCODE_SYNC_URL", hub.URL)

	h := &Handler{}
	t.Cleanup(h.stopMCPCloudRelay)

	code, body := doPutMCPCloud(t, h, `{"enabled": true}`)
	if code != http.StatusOK {
		t.Fatalf("PUT enable = %d %s", code, body)
	}
	var status mcpCloudStatus
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatal(err)
	}
	if !status.Enabled || !status.Available || !status.Relay.Running {
		t.Fatalf("enabled status = %+v", status)
	}

	select {
	case <-delivered:
	case <-time.After(4 * time.Second):
		t.Fatalf("relay did not post a reply; status=%+v", h.currentMCPCloudRelay().Status())
	}

	mu.Lock()
	gotAuth := authHeader
	gotReplyID := gotID
	response := append([]byte(nil), gotResponse...)
	mu.Unlock()
	if gotAuth != "Bearer sync-token" {
		t.Fatalf("poll/reply Authorization = %q, want Bearer sync-token", gotAuth)
	}
	if gotReplyID != "req-42" {
		t.Fatalf("reply request_id = %q, want req-42", gotReplyID)
	}
	if !strings.Contains(string(response), `"tools"`) {
		t.Fatalf("reply response has no tools list: %s", response)
	}
	for _, forbidden := range []string{"resolve_permission", "answer_question", "dismiss_question"} {
		if strings.Contains(string(response), `"`+forbidden+`"`) {
			t.Fatalf("reply exposed ask resolver %q: %s", forbidden, response)
		}
	}

	// Disabling stops the relay and persists the setting.
	code, body = doPutMCPCloud(t, h, `{"enabled": false}`)
	if code != http.StatusOK {
		t.Fatalf("PUT disable = %d %s", code, body)
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatal(err)
	}
	if status.Enabled || status.Relay.Running {
		t.Fatalf("disabled status = %+v, want enabled=false running=false", status)
	}
	if enabled, err := config.MCPCloudEnabled(); err != nil || enabled {
		t.Fatalf("MCPCloudEnabled after disable = %v, %v", enabled, err)
	}
}

func TestMCPCloudRemoteModeRefused(t *testing.T) {
	s := &Server{remoteMode: true}
	rec := httptest.NewRecorder()
	s.handleGetMCPCloudConfig(rec, httptest.NewRequest(http.MethodGet, "/api/config/ocode/mcp-cloud", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("remote GET = %d, want 409", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleSetMCPCloudConfig(rec, httptest.NewRequest(http.MethodPut, "/api/config/ocode/mcp-cloud", strings.NewReader(`{"enabled":true}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("remote PUT = %d, want 409", rec.Code)
	}
}
