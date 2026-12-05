package browse

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/u007/ocode/internal/browse/cdp"
)

func (f *fakeTarget) VaultFill(_ context.Context, username, password, origin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vaultFills = append(f.vaultFills, [2]string{username, password})
	f.vaultOrigins = append(f.vaultOrigins, origin)
	f.events = append(f.events, "vaultFill")
	return nil
}

func (f *fakeTarget) VaultCollect(_ context.Context) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.collectUser, f.collectPass, nil
}

// readVaultMessage reads SPA messages until one of type t arrives, or the
// deadline passes. A nil result means it did not come.
func readVaultMessage(t *testing.T, conn *websocket.Conn, typ string, wait time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return nil
		}
		if mt != websocket.TextMessage {
			continue
		}
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["t"] == typ {
			return m
		}
	}
	return nil
}

func dialVaultTab(t *testing.T, stateKey string) (*fakeManager, *fakeTarget, *websocket.Conn, *Server) {
	t.Helper()
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant(stateKey, "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, stateKey, grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor(stateKey)
	if target == nil {
		t.Fatal("no target")
	}
	return fake, target, conn, s
}

// vaultFill reaches the target with the values exactly as sent.
func TestCDP_VaultFillReachesTargetWithValues(t *testing.T) {
	fake, target, conn, _ := dialVaultTab(t, "tab:v")
	_ = fake
	user, pass := "alice@example.com", "p\"a</script>\\\u2028"
	const origin = "https://bank.example"
	msg, _ := json.Marshal(map[string]string{"t": "vaultFill", "username": user, "password": pass, "origin": origin})
	if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		target.mu.Lock()
		n := len(target.vaultFills)
		target.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	if len(target.vaultFills) != 1 || target.vaultFills[0] != [2]string{user, pass} {
		t.Fatalf("vaultFills = %v, want one fill with the sent values", target.vaultFills)
	}
	if len(target.vaultOrigins) != 1 || target.vaultOrigins[0] != origin {
		t.Fatalf("vaultOrigins = %q, want the origin the picker was opened for (%q)", target.vaultOrigins, origin)
	}
}

// A vaultFill is queued with the key input, so it runs between the key events
// around it, in the order the client sent them. Running it on the read loop
// let it overtake queued input.
func TestCDP_VaultFillKeepsInputOrder(t *testing.T) {
	_, target, conn, _ := dialVaultTab(t, "tab:order")
	for _, m := range []string{
		`{"t":"key","kind":"down","key":"a"}`,
		`{"t":"vaultFill","username":"u","password":"pass-1","origin":"http://example.com"}`,
		`{"t":"key","kind":"up","key":"a"}`,
	} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(m)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		target.mu.Lock()
		n := len(target.events)
		target.mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	want := []string{"key down", "vaultFill", "key up"}
	if strings.Join(target.events, "|") != strings.Join(want, "|") {
		t.Fatalf("dispatch order = %q, want %q", target.events, want)
	}
}

// vaultCollect replies vaultCaptured only when the page has a password. A read
// that times out leaves a gorilla connection unusable, so the test reads until
// the expected reply arrives and fails on any reply with an empty password.
func TestCDP_VaultCollectRepliesCapturedOnlyWithPassword(t *testing.T) {
	_, target, conn, _ := dialVaultTab(t, "tab:c")
	target.mu.Lock()
	target.collectUser, target.collectPass = "bob", ""
	target.mu.Unlock()
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultCollect"}`))
	target.mu.Lock()
	target.collectPass = "s3cret"
	target.mu.Unlock()
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultCollect"}`))

	deadline := time.Now().Add(2 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatal("no vaultCaptured reply to a collect with a password")
		}
		_ = conn.SetReadDeadline(deadline)
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if mt != websocket.TextMessage {
			continue
		}
		var m map[string]any
		if json.Unmarshal(data, &m) != nil || m["t"] != "vaultCaptured" {
			continue
		}
		if m["password"] == "" {
			t.Fatalf("a collect with no password replied vaultCaptured %v", m)
		}
		if m["username"] != "bob" || m["password"] != "s3cret" {
			t.Fatalf("vaultCaptured = %v", m)
		}
		return
	}
}

// The sink carries a capture to the SPA with no page URL, and a fill request as
// its own message.
func TestCDP_VaultSinkForwardsCaptureAndFillRequest(t *testing.T) {
	fake, _, conn, _ := dialVaultTab(t, "tab:s")
	fake.mu.Lock()
	sink := fake.sinks["tab:s"]
	fake.mu.Unlock()
	vs, ok := sink.(cdp.VaultSink)
	if !ok {
		t.Fatal("the socket sink does not implement cdp.VaultSink")
	}
	vs.VaultCaptured("carol", "pw-1")
	m := readVaultMessage(t, conn, "vaultCaptured", 2*time.Second)
	if m == nil {
		t.Fatal("no vaultCaptured from the sink")
	}
	if m["username"] != "carol" || m["password"] != "pw-1" {
		t.Fatalf("vaultCaptured = %v", m)
	}
	if _, has := m["url"]; has {
		t.Fatal("vaultCaptured carries a URL; the SPA must use its own")
	}
	vs.VaultRequestFill()
	if m := readVaultMessage(t, conn, "vaultRequestFill", 2*time.Second); m == nil {
		t.Fatal("no vaultRequestFill from the sink")
	}
}

// A malformed vault message is logged without its password. A SyntaxError
// quotes the byte it failed on, so the log keeps only the position.
func TestCDP_MalformedVaultMessageLogsNoPassword(t *testing.T) {
	var logBuf bytes.Buffer
	s := New("apitoken", log.New(&logBuf, "", 0))
	s.SetSPAOrigin("http://example.com")
	fake := newFakeManager()
	s.SetCDPManager(fake)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	grant := s.MintGrant("tab:m", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:m", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultFill","username":"dave","password":hunter2-secret}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultFill","username":"dave","password":hunter2-trunc`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultFill","username":"dave","password":42}`))
	// A valid message after the bad ones shows the reader has passed them.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"vaultFill","username":"dave","password":"marker-ok"}`))
	target := fake.targetFor("tab:m")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if target != nil {
			target.mu.Lock()
			n := len(target.vaultFills)
			target.mu.Unlock()
			if n > 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		target = fake.targetFor("tab:m")
	}
	logged := logBuf.String()
	for _, secret := range []string{"hunter2", "secret", "marker-ok", "dave"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("the log carries %q:\n%s", secret, logged)
		}
	}
	if !strings.Contains(logged, "malformed client JSON") {
		t.Fatalf("the malformed message was not logged at all:\n%s", logged)
	}
}
