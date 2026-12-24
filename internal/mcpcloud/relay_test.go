package mcpcloud

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
	scopes   [][]string
	reply    []byte
}

func (f *fakeHandler) Handle(_ context.Context, raw []byte, scopes []string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payloads = append(f.payloads, append([]byte(nil), raw...))
	f.scopes = append(f.scopes, append([]string(nil), scopes...))
	return append([]byte(nil), f.reply...), len(f.reply) > 0
}

// slowHandler holds every request until release is closed or the request
// context ends, like a wait_session that has not returned yet.
type slowHandler struct {
	release chan struct{}
}

func (h *slowHandler) Handle(ctx context.Context, _ []byte, _ []string) ([]byte, bool) {
	select {
	case <-h.release:
	case <-ctx.Done():
	}
	return []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`), true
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
		mu.Lock()
		authHeader = r.Header.Get("Authorization")
		mu.Unlock()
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
						"scopes":  []string{"ocode:read", "ocode:approve"},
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
	if len(handler.scopes) == 0 || !reflect.DeepEqual(handler.scopes[0], []string{"ocode:read", "ocode:approve"}) {
		t.Fatalf("handler scopes = %v, want the scopes the hub granted", handler.scopes)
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

// A failed poll must not leave its error on screen: the next successful poll
// clears it.
func TestRelayClearsErrorOnSuccessfulPoll(t *testing.T) {
	var mu sync.Mutex
	polls := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		polls++
		n := polls
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"request": nil})
	}))
	defer hub.Close()

	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "sync-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         &fakeHandler{},
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	defer relay.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && relay.Status().LastPollAt == nil {
		time.Sleep(5 * time.Millisecond)
	}
	status := relay.Status()
	if status.LastPollAt == nil {
		t.Fatal("relay never completed a successful poll")
	}
	mu.Lock()
	defer mu.Unlock()
	if polls < 2 {
		t.Fatalf("hub saw %d polls, want the failing poll and then a successful one", polls)
	}
	if status.LastError != "" {
		t.Fatalf("last error = %q after a successful poll, want it cleared", status.LastError)
	}
}

// A request that takes a long time must not stop the poll loop: polls keep
// coming while the handler is still running, and the reply goes out once it
// returns.
func TestRelaySlowHandlerDoesNotStopPolls(t *testing.T) {
	var mu sync.Mutex
	polls, replies := 0, 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ocode/mcp/poll":
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"request": map[string]any{
						"id":      "req-slow",
						"payload": json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`),
						"scopes":  []string{"ocode:read"},
					},
				})
				return
			}
			time.Sleep(5 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"request": nil})
		case "/api/ocode/mcp/reply":
			mu.Lock()
			replies++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()

	handler := &slowHandler{release: make(chan struct{})}
	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "sync-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         handler,
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	defer relay.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := polls
		mu.Unlock()
		if n >= 5 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	gotPolls, gotReplies := polls, replies
	mu.Unlock()
	if gotPolls < 5 {
		t.Fatalf("polls while the handler was blocked = %d, want at least 5", gotPolls)
	}
	if gotReplies != 0 {
		t.Fatalf("reply sent before the handler returned (%d replies)", gotReplies)
	}

	close(handler.release)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := replies
		mu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("reply was not sent after the handler returned")
}

// The relay's default client speaks HTTP/1.1 even against a server that offers
// HTTP/2. The control request proves the server does offer HTTP/2, so the
// HTTP/1.1 result is not just a server limit.
func TestRelayHTTPClientForcesHTTP1(t *testing.T) {
	hub := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	hub.EnableHTTP2 = true
	hub.StartTLS()
	defer hub.Close()

	control, err := hub.Client().Get(hub.URL)
	if err != nil {
		t.Fatalf("control request: %v", err)
	}
	_ = control.Body.Close()
	if control.ProtoMajor != 2 {
		t.Fatalf("control request used %s; the test server must offer HTTP/2 for this test to mean anything", control.Proto)
	}

	// Use the default transport first, as the rest of the process does: net/http
	// then adds "h2" to its TLS config, which the clone copies. The request fails
	// on purpose (closed port); only the setup side effect matters.
	if req, err := http.NewRequest(http.MethodGet, "https://127.0.0.1:1/", nil); err == nil {
		if resp, err := http.DefaultTransport.RoundTrip(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	pool := x509.NewCertPool()
	pool.AddCert(hub.Certificate())
	tr := newRelayTransport()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.RootCAs = pool
	client := &http.Client{Transport: tr}
	resp, err := client.Get(hub.URL)
	if err != nil {
		t.Fatalf("relay client request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.ProtoMajor != 1 || resp.ProtoMinor != 1 {
		t.Fatalf("relay client used %s, want HTTP/1.1", resp.Proto)
	}

	relay := New(Config{})
	if _, ok := relay.http.Transport.(*http.Transport); !ok || relay.http.Transport.(*http.Transport).Protocols == nil {
		t.Fatal("default relay client must use its own transport with explicit protocols")
	}
	if relay.http.Transport.(*http.Transport).Protocols.HTTP2() {
		t.Fatal("default relay client must not enable HTTP/2")
	}
}

// Stop must not wait on a request that is still running after the loop ended
// on a revoked token: leaving the loop cancels the requests in flight.
func TestRelayStopDoesNotWaitForInFlightAfter401(t *testing.T) {
	var mu sync.Mutex
	polls := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		polls++
		n := polls
		mu.Unlock()
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request": map[string]any{
					"id":      "req-held",
					"payload": json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`),
					"scopes":  []string{"ocode:read"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer hub.Close()

	// The handler is never released: only cancellation can end it.
	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "revoked-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         &slowHandler{release: make(chan struct{})},
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(relay.Status().LastError, "revoked") {
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(relay.Status().LastError, "revoked") {
		t.Fatalf("relay did not report the revoked token: %+v", relay.Status())
	}

	stopped := make(chan struct{})
	go func() {
		relay.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop waited on an in-flight request after the loop ended on a 401")
	}
}

// A rejected sync token on the reply ends the run too, not just the next poll.
func TestRelayReplyUnauthorizedStopsRun(t *testing.T) {
	var mu sync.Mutex
	polls, replies := 0, 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
						"payload": json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`),
						"scopes":  []string{"ocode:read"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"request": nil})
		case "/api/ocode/mcp/reply":
			mu.Lock()
			replies++
			mu.Unlock()
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()

	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "revoked-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         &fakeHandler{reply: []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`)},
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	defer relay.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && relay.Status().Running {
		time.Sleep(5 * time.Millisecond)
	}
	status := relay.Status()
	if status.Running {
		t.Fatalf("relay kept running after the reply was refused as unauthorized: %+v", status)
	}
	if !strings.Contains(status.LastError, "revoked") {
		t.Fatalf("last error = %q, want the revoked-token message", status.LastError)
	}
	mu.Lock()
	replyCount := replies
	mu.Unlock()
	if replyCount != 1 {
		t.Fatalf("replies = %d, want exactly the refused one", replyCount)
	}
	// A poll cancelled as the run ended can still reach the hub a moment later,
	// so let it land before taking the count, then check nothing new follows.
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	atStop := polls
	mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if polls != atStop {
		t.Fatalf("relay kept polling after the run stopped (%d -> %d)", atStop, polls)
	}
}

// The hub re-delivers a claimed request while it is unexpired. A copy of an id
// that is still being answered must not run the handler a second time.
func TestRelaySkipsRedeliveredInFlightRequest(t *testing.T) {
	var mu sync.Mutex
	polls, replies := 0, 0
	deliver := true
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ocode/mcp/poll":
			mu.Lock()
			polls++
			again := deliver
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			if !again {
				_ = json.NewEncoder(w).Encode(map[string]any{"request": nil})
				return
			}
			// The same unanswered request, delivered again on every poll.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request": map[string]any{
					"id":      "req-dup",
					"payload": json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`),
					"scopes":  []string{"ocode:read"},
				},
			})
		case "/api/ocode/mcp/reply":
			mu.Lock()
			replies++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()

	handler := &countingSlowHandler{release: make(chan struct{})}
	relay := New(Config{
		BaseURL:         func() (string, error) { return hub.URL, nil },
		Token:           func() (string, bool, error) { return "sync-token", true, nil },
		Device:          Device{ID: "dev-12345678", Name: "test-mac"},
		Handler:         handler,
		PollWaitSeconds: 1,
		RetryMin:        10 * time.Millisecond,
		RetryMax:        20 * time.Millisecond,
	})
	relay.Start()
	defer relay.Stop()

	waitPolls := func(n int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			got := polls
			mu.Unlock()
			if got >= n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("hub saw fewer than %d polls", n)
	}

	// The handler is blocked while the hub re-delivers the id on every poll.
	waitPolls(6)
	if calls := handler.Calls(); calls != 1 {
		t.Fatalf("handler ran %d times while the request was in flight, want 1", calls)
	}

	// Stop re-delivering. The relay polls one request at a time, so once the
	// hub has seen a few more polls, every earlier copy has been processed.
	mu.Lock()
	deliver = false
	target := polls + 3
	mu.Unlock()
	waitPolls(target)

	close(handler.release)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := replies
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	relay.Stop()
	mu.Lock()
	defer mu.Unlock()
	if replies != 1 {
		t.Fatalf("replies = %d, want exactly 1", replies)
	}
	if calls := handler.Calls(); calls != 1 {
		t.Fatalf("handler ran %d times, want exactly 1", calls)
	}
}

// countingSlowHandler counts calls and holds each one until release is closed
// or its context ends.
type countingSlowHandler struct {
	mu      sync.Mutex
	calls   int
	release chan struct{}
}

func (h *countingSlowHandler) Handle(ctx context.Context, _ []byte, _ []string) ([]byte, bool) {
	h.mu.Lock()
	h.calls++
	h.mu.Unlock()
	select {
	case <-h.release:
	case <-ctx.Done():
	}
	return []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`), true
}

func (h *countingSlowHandler) Calls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}
