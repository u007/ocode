package mcpcloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

func TestLoadOrCreateDevicePersistsIdentity(t *testing.T) {
	setHomeTree(t, t.TempDir())
	first, err := LoadOrCreateDevice()
	if err != nil {
		t.Fatalf("LoadOrCreateDevice: %v", err)
	}
	if !deviceIDPattern.MatchString(first.ID) {
		t.Fatalf("device id %q does not match the URL-safe pattern", first.ID)
	}
	if first.Name == "" {
		t.Fatal("device name must not be empty")
	}
	second, err := LoadOrCreateDevice()
	if err != nil {
		t.Fatalf("second LoadOrCreateDevice: %v", err)
	}
	if second != first {
		t.Fatalf("device changed between loads: %+v -> %+v", first, second)
	}
	path, err := DeviceFilePath()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("device file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestLoadOrCreateDeviceRefusesCorruptFile(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	path, err := DeviceFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"id":"bad id","name":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateDevice(); err == nil {
		t.Fatal("LoadOrCreateDevice must refuse an invalid stored identity")
	}
}

type fakeHandler struct {
	mu       sync.Mutex
	payloads [][]byte
	reply    []byte
}

func (f *fakeHandler) Handle(_ context.Context, raw []byte) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payloads = append(f.payloads, append([]byte(nil), raw...))
	return append([]byte(nil), f.reply...), len(f.reply) > 0
}

func TestRelayPollsHandlesAndReplies(t *testing.T) {
	payload := `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`
	reply := `{"jsonrpc":"2.0","id":7,"result":{"tools":[]}}`
	var polls, replies int
	var mu sync.Mutex
	var gotID string
	var gotResponse json.RawMessage
	var authHeader string
	delivered := make(chan struct{})
	var once sync.Once
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/ocode/mcp/poll":
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"request": map[string]any{
						"id":      "req-1",
						"payload": json.RawMessage(payload),
					},
				})
				return
			}
			time.Sleep(20 * time.Millisecond)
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
			replies++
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

	handler := &fakeHandler{reply: []byte(reply)}
	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "sync-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         handler,
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        50 * time.Millisecond,
	})
	relay.Start()
	defer relay.Stop()

	select {
	case <-delivered:
	case <-time.After(3 * time.Second):
		t.Fatal("relay did not deliver a reply")
	}

	mu.Lock()
	defer mu.Unlock()
	if authHeader != "Bearer sync-token" {
		t.Fatalf("Authorization = %q, want Bearer sync-token", authHeader)
	}
	if gotID != "req-1" {
		t.Fatalf("reply request_id = %q, want req-1", gotID)
	}
	if strings.TrimSpace(string(gotResponse)) != reply {
		t.Fatalf("reply response = %s, want %s", gotResponse, reply)
	}
	if len(handler.payloads) == 0 || strings.TrimSpace(string(handler.payloads[0])) != payload {
		t.Fatalf("handler payload = %q, want %s", handler.payloads, payload)
	}
	status := relay.Status()
	if status.DeviceID != "dev-12345678" || status.DeviceName != "test-mac" {
		t.Fatalf("status = %+v", status)
	}
}

func TestRelayStopsOnRejectedSyncToken(t *testing.T) {
	var polls, pollsAfter int
	var mu sync.Mutex
	stopped := make(chan struct{})
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		polls++
		mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"Invalid or revoked sync token"}`)
	}))
	defer hub.Close()

	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "revoked-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         &fakeHandler{},
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		reset := relay.Status()
		if !reset.Running && reset.LastError != "" {
			close(stopped)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-stopped:
	default:
		t.Fatalf("relay did not stop after a 401: %+v", relay.Status())
	}
	mu.Lock()
	pollsAfter = polls
	mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	if polls != pollsAfter {
		t.Fatalf("relay kept polling after a revoked token (%d -> %d)", pollsAfter, polls)
	}
	mu.Unlock()
	if !strings.Contains(relay.Status().LastError, "revoked") {
		t.Fatalf("last error = %q, want revoked-token message", relay.Status().LastError)
	}
	relay.Stop()
}

func TestRelayReportsNotLoggedInWithoutCallingHub(t *testing.T) {
	var polls int
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polls++
		w.WriteHeader(http.StatusOK)
	}))
	defer hub.Close()
	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "", false, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         &fakeHandler{},
		PollWaitSeconds: 1,
	})
	relay.Start()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(relay.Status().LastError, "not logged in") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	relay.Stop()
	if polls != 0 {
		t.Fatalf("poll endpoint called %d times without a token", polls)
	}
	if !strings.Contains(relay.Status().LastError, "not logged in") {
		t.Fatalf("last error = %q, want not logged in", relay.Status().LastError)
	}
}
