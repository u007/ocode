package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/u007/ocode/internal/mobile"
)

const mobileTestOrigin = "http://127.0.0.1:4096"

type mobileCall struct {
	kind      string
	action    int
	pointerID int64
	x, y      int32
	pressure  float32
	keycode   int32
	repeat    uint32
	metaState uint32
	text      string
	hScroll   float32
	vScroll   float32
	buttons   int32
	on        bool
	panel     string
}

type fakeMobileSubscription struct {
	sess     *fakeMobileSession
	packets  chan mobile.Packet
	audio    chan mobile.AudioPacket
	statusCh chan struct{}
	closed   bool
}

func (sub *fakeMobileSubscription) Packets() <-chan mobile.Packet { return sub.packets }

func (sub *fakeMobileSubscription) AudioPackets() <-chan mobile.AudioPacket { return sub.audio }

func (sub *fakeMobileSubscription) AudioStatusChanged() <-chan struct{} { return sub.statusCh }

// Close mirrors the real Subscription.Close contract: closing the active
// viewer tears the session down (releasing active pointers); closing a
// replaced subscription is a no-op.
func (sub *fakeMobileSubscription) Close() error {
	s := sub.sess
	s.mu.Lock()
	if sub.closed {
		s.mu.Unlock()
		return nil
	}
	sub.closed = true
	active := s.sub == sub
	if active {
		s.sub = nil
		s.releaseAllCount++
		s.state = mobile.SessionStateStopped
		close(sub.packets)
	}
	s.mu.Unlock()
	if active {
		s.closeDone()
	}
	return nil
}

type fakeMobileSession struct {
	mu           sync.Mutex
	serial       string
	state        mobile.SessionState
	err          error
	handshake    mobile.Handshake
	info         mobile.SessionInfo
	haveInfo     bool
	done         chan struct{}
	doneOnce     sync.Once
	sub          *fakeMobileSubscription
	subscribeErr error
	calls        []mobileCall
	sendErr      error

	releaseAllCount int
	subscribeCalls  int
	audioStatus     mobile.AudioStatus
	audioKnown      bool
}

func newFakeMobileSession(serial string) *fakeMobileSession {
	return &fakeMobileSession{
		serial:    serial,
		state:     mobile.SessionStateStreaming,
		handshake: mobile.Handshake{CodecID: mobile.CodecIDH264},
		info:      mobile.SessionInfo{Width: 1080, Height: 2400},
		haveInfo:  true,
		done:      make(chan struct{}),
	}
}

func (s *fakeMobileSession) closeDone() {
	s.doneOnce.Do(func() { close(s.done) })
}

func (s *fakeMobileSession) Serial() string { return s.serial }

func (s *fakeMobileSession) State() mobile.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *fakeMobileSession) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *fakeMobileSession) Done() <-chan struct{} { return s.done }

func (s *fakeMobileSession) Handshake() mobile.Handshake {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handshake
}

func (s *fakeMobileSession) SessionInfo() (mobile.SessionInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info, s.haveInfo
}

func (s *fakeMobileSession) AudioStatus() (mobile.AudioStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.audioStatus, s.audioKnown
}

// setAudioStatus stores the audio state and signals the current viewer, as the
// real session does.
func (s *fakeMobileSession) setAudioStatus(st mobile.AudioStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audioStatus = st
	s.audioKnown = true
	if sub := s.sub; sub != nil && !sub.closed {
		select {
		case sub.statusCh <- struct{}{}:
		default:
		}
	}
}

// pushAudio enqueues one raw audio chunk for the viewer; false when no viewer.
func (s *fakeMobileSession) pushAudio(pkt mobile.AudioPacket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sub == nil || s.sub.closed {
		return false
	}
	select {
	case s.sub.audio <- pkt:
		return true
	default:
		return false
	}
}

func (s *fakeMobileSession) Subscribe() (mobileSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribeErr != nil {
		return nil, s.subscribeErr
	}
	if s.state != mobile.SessionStateStreaming {
		return nil, mobile.ErrSessionStopped
	}
	if old := s.sub; old != nil && !old.closed {
		old.closed = true
		close(old.packets)
	}
	sub := &fakeMobileSubscription{
		sess:     s,
		packets:  make(chan mobile.Packet, 16),
		audio:    make(chan mobile.AudioPacket, 16),
		statusCh: make(chan struct{}, 1),
	}
	s.sub = sub
	s.subscribeCalls++
	if s.audioKnown {
		select {
		case sub.statusCh <- struct{}{}:
		default:
		}
	}
	return sub, nil
}

func (s *fakeMobileSession) record(c mobileCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, c)
	return s.sendErr
}

func (s *fakeMobileSession) SendTouch(action byte, pointerID int64, x, y, screenWidth, screenHeight int32, pressure float32, actionButton, buttons int32) error {
	return s.record(mobileCall{kind: "touch", action: int(action), pointerID: pointerID, x: x, y: y, pressure: pressure, buttons: buttons})
}

func (s *fakeMobileSession) SendKey(action byte, keycode int32, repeat uint32, metaState uint32) error {
	return s.record(mobileCall{kind: "key", action: int(action), keycode: keycode, repeat: repeat, metaState: metaState})
}

func (s *fakeMobileSession) SendText(text string) error {
	return s.record(mobileCall{kind: "text", text: text})
}

func (s *fakeMobileSession) SendScroll(x, y, screenWidth, screenHeight int32, hScroll, vScroll float32, buttons int32) error {
	return s.record(mobileCall{kind: "scroll", x: x, y: y, hScroll: hScroll, vScroll: vScroll, buttons: buttons})
}

func (s *fakeMobileSession) BackOrScreenOn(action byte) error {
	return s.record(mobileCall{kind: "back", action: int(action)})
}

func (s *fakeMobileSession) ResetVideo() error {
	return s.record(mobileCall{kind: "reset"})
}

func (s *fakeMobileSession) ExpandNotificationPanel() error {
	return s.record(mobileCall{kind: "panel", panel: "notifications"})
}

func (s *fakeMobileSession) ExpandSettingsPanel() error {
	return s.record(mobileCall{kind: "panel", panel: "settings"})
}

func (s *fakeMobileSession) CollapsePanels() error {
	return s.record(mobileCall{kind: "collapse"})
}

func (s *fakeMobileSession) SetDisplayPower(on bool) error {
	return s.record(mobileCall{kind: "power", on: on})
}

func (s *fakeMobileSession) RotateDevice() error {
	return s.record(mobileCall{kind: "rotate"})
}

func (s *fakeMobileSession) stop() error {
	s.mu.Lock()
	active := s.state == mobile.SessionStateStreaming || s.state == mobile.SessionStateStarting
	s.state = mobile.SessionStateStopped
	sub := s.sub
	s.sub = nil
	if sub != nil && !sub.closed {
		sub.closed = true
		close(sub.packets)
	}
	if active {
		s.releaseAllCount++
	}
	err := s.err
	s.mu.Unlock()
	s.closeDone()
	return err
}

func (s *fakeMobileSession) fail(err error) {
	s.mu.Lock()
	active := s.state == mobile.SessionStateStreaming || s.state == mobile.SessionStateStarting
	s.err = err
	s.state = mobile.SessionStateFailed
	sub := s.sub
	s.sub = nil
	if sub != nil && !sub.closed {
		sub.closed = true
		close(sub.packets)
	}
	if active {
		s.releaseAllCount++
	}
	s.mu.Unlock()
	s.closeDone()
}

func (s *fakeMobileSession) push(packet mobile.Packet) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sub == nil || s.sub.closed {
		return false
	}
	select {
	case s.sub.packets <- packet:
		return true
	default:
		return false
	}
}

func (s *fakeMobileSession) setInfo(info mobile.SessionInfo) {
	s.mu.Lock()
	s.info = info
	s.haveInfo = true
	s.mu.Unlock()
}

func (s *fakeMobileSession) callsSnapshot() []mobileCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]mobileCall(nil), s.calls...)
}

func (s *fakeMobileSession) waitForCalls(t *testing.T, n int) []mobileCall {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		calls := s.callsSnapshot()
		if len(calls) >= n {
			return calls
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d control calls (have %d)", n, len(calls))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (s *fakeMobileSession) waitForRelease(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s.mu.Lock()
		n := s.releaseAllCount
		subClosed := s.sub == nil
		s.mu.Unlock()
		if n > 0 && subClosed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for viewer close (releaseAll=%d, subClosed=%v)", n, subClosed)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type fakeMobileManager struct {
	mu           sync.Mutex
	sessions     map[string]*fakeMobileSession
	startCalls   []string
	stopCalls    []string
	startErr     error
	stopErr      error
	startEntered chan string
	startRelease chan struct{}
	startSession func(serial string) *fakeMobileSession
}

func newFakeMobileManager(sessions ...*fakeMobileSession) *fakeMobileManager {
	m := &fakeMobileManager{sessions: make(map[string]*fakeMobileSession)}
	for _, s := range sessions {
		m.sessions[s.serial] = s
	}
	return m
}

func (m *fakeMobileManager) Start(ctx context.Context, serial string, opts mobile.StartOptions) (mobileSession, error) {
	m.mu.Lock()
	m.startCalls = append(m.startCalls, serial)
	entered := m.startEntered
	release := m.startRelease
	startErr := m.startErr
	mk := m.startSession
	m.mu.Unlock()
	if entered != nil {
		entered <- serial
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if startErr != nil {
		return nil, startErr
	}
	var sess *fakeMobileSession
	if mk != nil {
		sess = mk(serial)
	} else {
		sess = newFakeMobileSession(serial)
	}
	m.mu.Lock()
	if m.sessions == nil {
		m.sessions = make(map[string]*fakeMobileSession)
	}
	if _, exists := m.sessions[serial]; exists {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", mobile.ErrSessionExists, serial)
	}
	m.sessions[serial] = sess
	m.mu.Unlock()
	return sess, nil
}

func (m *fakeMobileManager) Get(serial string) mobileSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[serial]; ok {
		return s
	}
	return nil
}

func (m *fakeMobileManager) Stop(serial string) error {
	m.mu.Lock()
	m.stopCalls = append(m.stopCalls, serial)
	s := m.sessions[serial]
	delete(m.sessions, serial)
	stopErr := m.stopErr
	m.mu.Unlock()
	if s != nil {
		_ = s.stop()
	}
	return stopErr
}

func (m *fakeMobileManager) startCallsSnapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.startCalls...)
}

func (m *fakeMobileManager) stopCallsSnapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.stopCalls...)
}

func (m *fakeMobileManager) add(s *fakeMobileSession) {
	m.mu.Lock()
	if m.sessions == nil {
		m.sessions = make(map[string]*fakeMobileSession)
	}
	m.sessions[s.serial] = s
	m.mu.Unlock()
}

func newMobileTestServer(t *testing.T, mgr *fakeMobileManager) (*Server, *httptest.Server) {
	t.Helper()
	srv := New("127.0.0.1:4096", "", "", nil)
	if mgr != nil {
		srv.handler.mobileManager = mgr
	}
	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return []mobile.Device{}, nil
	}
	ts := httptest.NewServer(srv.mux)
	t.Cleanup(ts.Close)
	return srv, ts
}

func doMobileRequest(t *testing.T, ts *httptest.Server, method, path, body, origin string, headers ...[2]string) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, ts.URL+path, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, data
}

func decodeErrorField(t *testing.T, data []byte) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("decode error body %q: %v", data, err)
	}
	return body["error"]
}

func mobileWSURL(ts *httptest.Server, serial string) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/mobile/sessions/" + url.PathEscape(serial) + "/stream"
}

func dialMobileWS(t *testing.T, ts *httptest.Server, serial, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	headers := http.Header{}
	if origin != "" {
		headers.Set("Origin", origin)
	}
	conn, resp, err := websocket.DefaultDialer.Dial(mobileWSURL(ts, serial), headers)
	if conn != nil {
		t.Cleanup(func() { _ = conn.Close() })
	}
	return conn, resp, err
}

func mustDialMobileWS(t *testing.T, ts *httptest.Server, serial string) *websocket.Conn {
	t.Helper()
	conn, resp, err := dialMobileWS(t, ts, serial, mobileTestOrigin)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial mobile ws: %v (status %d)", err, status)
	}
	return conn
}

func writeMobileWS(t *testing.T, conn *websocket.Conn, msg string) {
	t.Helper()
	if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
		t.Fatalf("write ws %s: %v", msg, err)
	}
}

func readMobileWSJSON(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws json: %v", err)
	}
	if messageType != websocket.TextMessage {
		t.Fatalf("ws message type = %d, want text", messageType)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode ws json %q: %v", data, err)
	}
	return out
}

func readMobileWSBinary(t *testing.T, conn *websocket.Conn) []byte {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws binary: %v", err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("ws message type = %d, want binary", messageType)
	}
	return data
}

func expectMobileWSError(t *testing.T, conn *websocket.Conn, contains string) {
	t.Helper()
	msg := readMobileWSJSON(t, conn)
	if msg["type"] != "error" {
		t.Fatalf("ws message = %v, want error", msg)
	}
	text, _ := msg["message"].(string)
	if text == "" {
		t.Fatalf("error message is empty: %v", msg)
	}
	if contains != "" && !strings.Contains(text, contains) {
		t.Fatalf("error message %q does not contain %q", text, contains)
	}
}

func expectMobileWSMeta(t *testing.T, conn *websocket.Conn, codec string, width, height float64, clientResized bool) {
	t.Helper()
	msg := readMobileWSJSON(t, conn)
	if msg["type"] != "video_meta" || msg["codec"] != codec ||
		msg["width"] != width || msg["height"] != height ||
		msg["sessionCount"] != float64(1) || msg["clientResized"] != clientResized {
		t.Fatalf("video_meta = %v, want codec=%s %gx%g resized=%v", msg, codec, width, height, clientResized)
	}
}

func TestMobileOriginCanonicalizationAndServerOrigins(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"http://localhost:4096", "http://localhost:4096", true},
		{"http://LOCALHOST:4096", "http://localhost:4096", true},
		{"https://[::1]:443", "https://[::1]", true},
		{"http://127.0.0.1:80", "http://127.0.0.1", true},
		{"https://example.ts.net", "https://example.ts.net", true},
		{"", "", false},
		{"null", "", false},
		{"http://localhost:4096/", "", false},
		{"http://localhost:4096/path", "", false},
		{"http://user@localhost:4096", "", false},
		{"http://localhost", "http://localhost", true},
		{"ftp://localhost:4096", "", false},
		{"http://localhost:0", "", false},
		{"http://localhost:99999", "", false},
	}
	for _, tc := range cases {
		got, ok := canonicalOrigin(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("canonicalOrigin(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}

	srv := New("127.0.0.1:4096", "", "", nil)
	want := map[string]bool{
		"http://localhost:4096":  true,
		"http://127.0.0.1:4096":  true,
		"http://[::1]:4096":      true,
		"https://localhost:4096": false,
	}
	origins := srv.mobileOrigins()
	seen := map[string]bool{}
	for _, o := range origins {
		seen[o] = true
	}
	for o, present := range want {
		if seen[o] != present {
			t.Errorf("mobileOrigins contains %q = %v, want %v (all: %v)", o, seen[o], present, origins)
		}
	}

	srv.localTLS = &LocalCert{}
	srv.tsShare = &tailscaleShare{started: true, url: "https://mirror.tailnet.ts.net/desktop/", kind: "serve"}
	origins = srv.mobileOrigins()
	joined := strings.Join(origins, ",")
	if !strings.Contains(joined, "https://localhost:4096") || !strings.Contains(joined, "https://[::1]:4096") {
		t.Errorf("TLS origins missing from %v", origins)
	}
	if !strings.Contains(joined, "https://mirror.tailnet.ts.net") {
		t.Errorf("tailscale origin missing from %v", origins)
	}
}

func TestMobileAuthGate(t *testing.T) {
	mgr := newFakeMobileManager(newFakeMobileSession("dev1"))
	srv, ts := newMobileTestServer(t, mgr)

	// Direct Handler default: loopback bind allows, auth policy set by New.
	status, _ := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusOK {
		t.Fatalf("devices with loopback policy = %d, want 200", status)
	}

	srv.handler.SetTerminalAccessPolicy(false, false)
	for _, tc := range []struct {
		method, path, body, origin string
	}{
		{http.MethodGet, "/api/mobile/devices", "", ""},
		{http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, mobileTestOrigin},
		{http.MethodDelete, "/api/mobile/sessions/dev1", "", mobileTestOrigin},
		{http.MethodGet, "/api/mobile/sessions/dev1/state", "", ""},
		{http.MethodGet, "/api/mobile/sessions/dev1/stream", "", mobileTestOrigin},
	} {
		status, _ := doMobileRequest(t, ts, tc.method, tc.path, tc.body, tc.origin)
		if status != http.StatusForbidden {
			t.Errorf("%s %s with access denied = %d, want 403", tc.method, tc.path, status)
		}
	}
	if calls := mgr.startCallsSnapshot(); len(calls) != 0 {
		t.Fatalf("Start called while access denied: %v", calls)
	}
}

func TestMobileProxyGateWhenAuthOff(t *testing.T) {
	mgr := newFakeMobileManager(newFakeMobileSession("dev1"))
	_, ts := newMobileTestServer(t, mgr)
	for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "Tailscale-User-Login"} {
		status, _ := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "", [2]string{header, "1.2.3.4"})
		if status != http.StatusForbidden {
			t.Errorf("GET devices with %s = %d, want 403", header, status)
		}
		status, _ = doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, mobileTestOrigin, [2]string{header, "proxy"})
		if status != http.StatusForbidden {
			t.Errorf("POST sessions with %s = %d, want 403", header, status)
		}
	}
	if calls := mgr.startCallsSnapshot(); len(calls) != 0 {
		t.Fatalf("Start called through proxy with auth off: %v", calls)
	}
}

func TestMobileAuthMiddlewareRequiresCredentials(t *testing.T) {
	mgr := newFakeMobileManager()
	srv := New("127.0.0.1:4096", "user", "pass", nil)
	srv.handler.mobileManager = mgr
	ts := httptest.NewServer(srv.mux)
	t.Cleanup(ts.Close)

	status, _ := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("devices without credentials = %d, want 401", status)
	}
	status, _ = doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, mobileTestOrigin)
	if status != http.StatusUnauthorized {
		t.Fatalf("start without credentials = %d, want 401", status)
	}

	// Authenticated proxy-fronted request is allowed (auth is configured).
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mobile/sessions", strings.NewReader(`{"serial":"dev1"}`))
	req.SetBasicAuth("user", "pass")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", mobileTestOrigin)
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated start: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated proxy start = %d, want 200", resp.StatusCode)
	}
}

func TestMobileOriginGate(t *testing.T) {
	mgr := newFakeMobileManager()
	_, ts := newMobileTestServer(t, mgr)

	// GET routes do not require an Origin.
	status, _ := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusOK {
		t.Fatalf("devices without Origin = %d, want 200", status)
	}

	// Missing Origin on state-changing REST and WS is rejected.
	status, body := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, "")
	if status != http.StatusForbidden {
		t.Fatalf("start without Origin = %d, want 403", status)
	}
	if strings.Contains(string(body), "dev1") && strings.Contains(string(body), "session") {
		t.Fatalf("unexpected body: %s", body)
	}
	status, _ = doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/dev1", "", "")
	if status != http.StatusForbidden {
		t.Fatalf("stop without Origin = %d, want 403", status)
	}
	if _, resp, err := dialMobileWS(t, ts, "dev1", ""); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("ws without Origin: err=%v resp=%v, want 403", err, resp)
	}

	// Wrong scheme/host/port/cross-origin all rejected, including a wrong
	// loopback port and an Origin derived from a forged Host header.
	badOrigins := []string{
		"https://127.0.0.1:4096",
		"http://evil.example:4096",
		"http://localhost:3000",
		"http://127.0.0.1:3000",
		"http://127.0.0.1:5555",
		"http://localhost:4096/path",
		"null",
	}
	for _, origin := range badOrigins {
		status, _ := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, origin)
		if status != http.StatusForbidden {
			t.Errorf("POST with Origin %q = %d, want 403", origin, status)
		}
	}
	status, _ = doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, "http://evil.example:4096", [2]string{"Host", "evil.example:4096"})
	if status != http.StatusForbidden {
		t.Fatalf("Host-derived Origin = %d, want 403", status)
	}
	if calls := mgr.startCallsSnapshot(); len(calls) != 0 {
		t.Fatalf("Start called with bad origins: %v", calls)
	}

	// Exact allowlisted origins accepted (IPv4, localhost alias, IPv6 alias).
	for _, origin := range []string{mobileTestOrigin, "http://localhost:4096", "http://[::1]:4096"} {
		status, body := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, origin)
		if status != http.StatusOK {
			t.Errorf("POST with Origin %q = %d body=%s, want 200", origin, status, body)
			continue
		}
		if err := mgr.Stop("dev1"); err != nil {
			t.Fatalf("stop: %v", err)
		}
	}

	// Configured HTTPS origin (tailscale / local TLS) is accepted.
	srv2Mgr := newFakeMobileManager()
	srv2, ts2 := newMobileTestServer(t, srv2Mgr)
	srv2.tsShare = &tailscaleShare{started: true, url: "https://mirror.tailnet.ts.net/desktop/", kind: "serve"}
	status, _ = doMobileRequest(t, ts2, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, "https://mirror.tailnet.ts.net")
	if status != http.StatusOK {
		t.Fatalf("POST with configured HTTPS origin = %d, want 200", status)
	}
	status, _ = doMobileRequest(t, ts2, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, "https://mirror.tailnet.ts.net:444")
	if status != http.StatusForbidden {
		t.Fatalf("POST with wrong-port HTTPS origin = %d, want 403", status)
	}

	srv2.localTLS = &LocalCert{}
	status, _ = doMobileRequest(t, ts2, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev2"}`, "https://127.0.0.1:4096")
	if status != http.StatusOK {
		t.Fatalf("POST with local HTTPS origin = %d, want 200", status)
	}

	// Origin provider nil fails closed.
	srv2.handler.SetMobileOriginsProvider(nil)
	status, _ = doMobileRequest(t, ts2, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev3"}`, mobileTestOrigin)
	if status != http.StatusForbidden {
		t.Fatalf("POST with nil origin provider = %d, want 403", status)
	}

	// DELETE requires Origin and leaves the session intact when rejected.
	mgr2 := newFakeMobileManager(newFakeMobileSession("dev1"))
	_, ts3 := newMobileTestServer(t, mgr2)
	status, _ = doMobileRequest(t, ts3, http.MethodDelete, "/api/mobile/sessions/dev1", "", "http://localhost:3000")
	if status != http.StatusForbidden {
		t.Fatalf("DELETE bad Origin = %d, want 403", status)
	}
	if mgr2.Get("dev1") == nil {
		t.Fatal("session stopped despite bad Origin")
	}
	status, body = doMobileRequest(t, ts3, http.MethodDelete, "/api/mobile/sessions/dev1", "", mobileTestOrigin)
	if status != http.StatusOK {
		t.Fatalf("DELETE good Origin = %d body=%s, want 200", status, body)
	}
}

func TestMobileDevicesRoute(t *testing.T) {
	mgr := newFakeMobileManager()
	srv, ts := newMobileTestServer(t, mgr)
	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return []mobile.Device{
			{Serial: "zz-serial", State: mobile.DeviceStateUnauthorized, Model: "Pixel"},
			{Serial: "aa-serial", State: mobile.DeviceStateDevice, Product: "munch", Device: "munch", USB: true},
			{Serial: "192.168.1.5:5555", State: mobile.DeviceStateOffline},
		}, nil
	}
	status, body := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusOK {
		t.Fatalf("devices status = %d body=%s", status, body)
	}
	var resp struct {
		Devices []struct {
			Serial  string `json:"serial"`
			State   string `json:"state"`
			Model   string `json:"model"`
			Product string `json:"product"`
			Device  string `json:"device"`
			USB     bool   `json:"usb"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode devices: %v (%s)", err, body)
	}
	if len(resp.Devices) != 3 {
		t.Fatalf("devices len = %d, want 3", len(resp.Devices))
	}
	if resp.Devices[0].Serial != "192.168.1.5:5555" || resp.Devices[1].Serial != "aa-serial" || resp.Devices[2].Serial != "zz-serial" {
		t.Fatalf("devices not sorted: %+v", resp.Devices)
	}
	if !resp.Devices[1].USB || resp.Devices[1].Model != "" || resp.Devices[1].Product != "munch" || resp.Devices[1].Device != "munch" {
		t.Fatalf("device fields wrong: %+v", resp.Devices[1])
	}
	if resp.Devices[2].Model != "Pixel" || resp.Devices[2].State != "unauthorized" {
		t.Fatalf("device fields wrong: %+v", resp.Devices[2])
	}

	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return []mobile.Device{}, nil
	}
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusOK || strings.TrimSpace(string(body)) != `{"devices":[]}` {
		t.Fatalf("empty devices = %d body=%q, want devices:[]", status, body)
	}

	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return nil, fmt.Errorf("locate: %w", mobile.ErrADBNotFound)
	}
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("missing adb status = %d body=%s, want 503", status, body)
	}
	if !strings.Contains(decodeErrorField(t, body), "adb") {
		t.Fatalf("missing adb error should mention adb: %s", body)
	}

	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return nil, fmt.Errorf("%w: /usr/local/bin/adb bad", mobile.ErrADBCommand)
	}
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("adb command status = %d, want 503", status)
	}
	if strings.Contains(decodeErrorField(t, body), "/usr/local/bin") {
		t.Fatalf("adb command error leaked path: %s", body)
	}

	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) {
		return nil, errors.New("boom /private/tmp/secret")
	}
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/devices", "", "")
	if status != http.StatusInternalServerError {
		t.Fatalf("generic list error status = %d, want 500", status)
	}
	if strings.Contains(string(body), "/private/tmp/secret") {
		t.Fatalf("list error leaked local path: %s", body)
	}
}

func TestMobileStartSessionRoute(t *testing.T) {
	mgr := newFakeMobileManager()
	_, ts := newMobileTestServer(t, mgr)

	status, body := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, mobileTestOrigin)
	if status != http.StatusOK {
		t.Fatalf("start status = %d body=%s, want 200", status, body)
	}
	var resp map[string]string
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	if resp["session_id"] != "dev1" {
		t.Fatalf("session_id = %q, want dev1", resp["session_id"])
	}
	if calls := mgr.startCallsSnapshot(); len(calls) != 1 || calls[0] != "dev1" {
		t.Fatalf("start calls = %v", calls)
	}
	if mgr.Get("dev1") == nil {
		t.Fatal("session not registered on manager")
	}

	// Wi-Fi serial with a colon is accepted; serial is the session id.
	status, body = doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"192.168.1.5:5555"}`, mobileTestOrigin)
	if status != http.StatusOK || !strings.Contains(string(body), `"session_id":"192.168.1.5:5555"`) {
		t.Fatalf("wifi start = %d body=%s", status, body)
	}

	badBodies := []string{
		`{`,
		`not json`,
		`{"serial":"dev9"} {}`,
		`{"serial":"dev9","extra":1}`,
		`{}`,
		`{"serial":null}`,
		`{"serial":""}`,
		`{"serial":123}`,
		`{"serial":"bad serial"}`,
		`{"serial":"-dev"}`,
		`{"serial":"dev;rm -rf /"}`,
		`{"serial":"dev/child"}`,
		`{"serial":"dev\n"}`,
		`{"serial":"` + strings.Repeat("a", 257) + `"}`,
	}
	before := len(mgr.startCallsSnapshot())
	for _, b := range badBodies {
		status, body := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", b, mobileTestOrigin)
		if status != http.StatusBadRequest {
			t.Errorf("start body %q = %d body=%s, want 400", b, status, body)
		}
	}
	if len(mgr.startCallsSnapshot()) != before {
		t.Fatalf("Start called for invalid bodies: %v", mgr.startCallsSnapshot())
	}

	// Error mappings, with safe public messages.
	errCases := []struct {
		name   string
		err    error
		status int
		must   string
		forbid string
	}{
		{"exists", fmt.Errorf("%w: dev1", mobile.ErrSessionExists), http.StatusConflict, "already active", ""},
		{"not found", fmt.Errorf("%w: dev1", mobile.ErrDeviceNotFound), http.StatusNotFound, "device not found", ""},
		{"unauthorized", mobile.ErrDeviceUnauthorized, http.StatusConflict, "unauthorized", ""},
		{"offline", fmt.Errorf("%w: dev1", mobile.ErrDeviceOffline), http.StatusConflict, "offline", ""},
		{"no permissions", mobile.ErrDeviceNoPermissions, http.StatusConflict, "permissions", ""},
		{"unavailable", mobile.ErrDeviceUnavailable, http.StatusConflict, "not ready", ""},
		{"no adb", fmt.Errorf("list: %w", mobile.ErrADBNotFound), http.StatusServiceUnavailable, "adb", ""},
		{"no jar", fmt.Errorf("%w: run make", mobile.ErrServerJarUnavailable), http.StatusServiceUnavailable, "prepare-mobile-assets", "/tmp"},
		{"server start", fmt.Errorf("%w: push /tmp/x.jar", mobile.ErrServerStart), http.StatusServiceUnavailable, "start the mirror", "/tmp"},
		{"adb cmd", fmt.Errorf("%w: /usr/bin/adb failed", mobile.ErrADBCommand), http.StatusServiceUnavailable, "adb", "/usr/bin"},
		{"codec", mobile.ErrUnexpectedCodec, http.StatusServiceUnavailable, "codec", ""},
		{"unknown", errors.New("internal: /Users/secret/path.jar"), http.StatusInternalServerError, "failed to start", "/Users/secret"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			mgr.mu.Lock()
			mgr.startErr = tc.err
			mgr.mu.Unlock()
			status, body := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"devx"}`, mobileTestOrigin)
			if status != tc.status {
				t.Fatalf("status = %d body=%s, want %d", status, body, tc.status)
			}
			msg := decodeErrorField(t, body)
			if tc.must != "" && !strings.Contains(msg, tc.must) {
				t.Fatalf("error %q does not contain %q", msg, tc.must)
			}
			if tc.forbid != "" && strings.Contains(msg, tc.forbid) {
				t.Fatalf("error %q leaked %q", msg, tc.forbid)
			}
		})
	}
	// Ensure origin gate runs before Start when it is missing.
	mgr.mu.Lock()
	mgr.startErr = nil
	mgr.mu.Unlock()
	before = len(mgr.startCallsSnapshot())
	status, _ = doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev9"}`, "")
	if status != http.StatusForbidden {
		t.Fatalf("start without Origin = %d, want 403", status)
	}
	if len(mgr.startCallsSnapshot()) != before {
		t.Fatal("Start called without Origin")
	}
}

func TestMobileStartDoesNotHoldHandlerLock(t *testing.T) {
	mgr := newFakeMobileManager()
	mgr.startEntered = make(chan string, 1)
	mgr.startRelease = make(chan struct{})
	srv, ts := newMobileTestServer(t, mgr)

	done := make(chan int, 1)
	go func() {
		status, _ := doMobileRequest(t, ts, http.MethodPost, "/api/mobile/sessions", `{"serial":"dev1"}`, mobileTestOrigin)
		done <- status
	}()
	select {
	case serial := <-mgr.startEntered:
		if serial != "dev1" {
			t.Fatalf("started serial = %q", serial)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Start was never entered")
	}
	if !srv.handler.mu.TryLock() {
		t.Fatal("Handler.mu was held across mobile Manager.Start")
	}
	srv.handler.mu.Unlock()
	close(mgr.startRelease)
	select {
	case status := <-done:
		if status != http.StatusOK {
			t.Fatalf("start status = %d, want 200", status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("start request did not finish")
	}
}

func TestMobileStopSessionRoute(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	mgr := newFakeMobileManager(sess)
	srv, ts := newMobileTestServer(t, mgr)
	srv.handler.mobileListDevices = func(context.Context) ([]mobile.Device, error) { return nil, nil }

	// Unknown sessions are 404.
	status, _ := doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/missing", "", mobileTestOrigin)
	if status != http.StatusNotFound {
		t.Fatalf("stop unknown = %d, want 404", status)
	}
	status, _ = doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/bad%20serial", "", mobileTestOrigin)
	if status != http.StatusNotFound {
		t.Fatalf("stop invalid serial = %d, want 404", status)
	}

	status, body := doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/dev1", "", mobileTestOrigin)
	if status != http.StatusOK {
		t.Fatalf("stop = %d body=%s, want 200", status, body)
	}
	if strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("stop body = %q, want {}", body)
	}
	if calls := mgr.stopCallsSnapshot(); len(calls) != 1 || calls[0] != "dev1" {
		t.Fatalf("stop calls = %v", calls)
	}
	if sess.State() != mobile.SessionStateStopped {
		t.Fatalf("session state = %s, want stopped", sess.State())
	}
	// A repeated delete finds no session and returns 404 (idempotent-ish).
	status, _ = doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/dev1", "", mobileTestOrigin)
	if status != http.StatusNotFound {
		t.Fatalf("second stop = %d, want 404", status)
	}

	// Wi-Fi serial with an encoded colon in the path is decoded and stopped.
	wifi := newFakeMobileSession("192.168.1.5:5555")
	mgr.add(wifi)
	status, body = doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/192.168.1.5%3A5555", "", mobileTestOrigin)
	if status != http.StatusOK {
		t.Fatalf("stop wifi session = %d body=%s, want 200", status, body)
	}
	if wifi.State() != mobile.SessionStateStopped {
		t.Fatalf("wifi session state = %s, want stopped", wifi.State())
	}
}

func TestMobileSessionStateRoute(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	sess.info = mobile.SessionInfo{Width: 1080, Height: 2400, ClientResized: true}
	wifi := newFakeMobileSession("192.168.1.5:5555")
	wifi.info = mobile.SessionInfo{Width: 720, Height: 1600}
	mgr := newFakeMobileManager(sess, wifi)
	_, ts := newMobileTestServer(t, mgr)

	status, body := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/dev1/state", "", "")
	if status != http.StatusOK {
		t.Fatalf("state = %d body=%s, want 200", status, body)
	}
	var state map[string]any
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if state["session_id"] != "dev1" || state["serial"] != "dev1" ||
		state["width"] != float64(1080) || state["height"] != float64(2400) ||
		state["codec"] != "h264" || state["active"] != true {
		t.Fatalf("state = %v", state)
	}
	if _, hasErr := state["error"]; hasErr {
		t.Fatalf("state unexpectedly has error: %v", state)
	}

	// Wi-Fi serial with an encoded colon is decoded by ServeMux PathValue.
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/192.168.1.5%3A5555/state", "", "")
	if status != http.StatusOK {
		t.Fatalf("wifi state = %d body=%s, want 200", status, body)
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode wifi state: %v", err)
	}
	if state["session_id"] != "192.168.1.5:5555" || state["serial"] != "192.168.1.5:5555" {
		t.Fatalf("wifi state = %v", state)
	}

	// Failed session reports active=false and a safe error message.
	failed := newFakeMobileSession("baddev")
	failed.state = mobile.SessionStateFailed
	failed.err = fmt.Errorf("%w: /tmp/device.sock", mobile.ErrDeviceDisconnected)
	failed.haveInfo = false
	mgr.add(failed)
	status, body = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/baddev/state", "", "")
	if status != http.StatusOK {
		t.Fatalf("failed state = %d body=%s, want 200", status, body)
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode failed state: %v", err)
	}
	if state["active"] != false || state["error"] != "device disconnected" || state["width"] != float64(0) {
		t.Fatalf("failed state = %v", state)
	}

	for _, path := range []string{"/api/mobile/sessions/nope/state", "/api/mobile/sessions/bad%20serial/state"} {
		status, _ = doMobileRequest(t, ts, http.MethodGet, path, "", "")
		if status != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, status)
		}
	}
}

// A zero Session has no control connection, so the exported control senders
// return the package's own ErrControlNotReady.
func TestMobileControlSendersReportControlNotReady(t *testing.T) {
	sess := &mobile.Session{}
	for name, err := range map[string]error{
		"rotate":        sess.RotateDevice(),
		"collapse":      sess.CollapsePanels(),
		"notifications": sess.ExpandNotificationPanel(),
		"settings":      sess.ExpandSettingsPanel(),
		"power":         sess.SetDisplayPower(true),
	} {
		if !errors.Is(err, mobile.ErrControlNotReady) {
			t.Errorf("%s error = %v, want ErrControlNotReady", name, err)
		}
	}
}

func TestMobileWSRelayBinaryAndMeta(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	sess.info = mobile.SessionInfo{Width: 1080, Height: 2400}
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)

	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

	// Keyframe media packet: 12-byte header + payload, with keyframe bit 61.
	keyPayload := []byte{0, 0, 0, 1, 0x65, 0x88, 0x84, 0x00, 1, 2, 3}
	if !sess.push(mobile.Packet{Media: &mobile.MediaPacket{PTS: 123, KeyFrame: true, Payload: keyPayload}}) {
		t.Fatal("push keyframe packet failed")
	}
	raw := readMobileWSBinary(t, conn)
	if len(raw) != 12+len(keyPayload) {
		t.Fatalf("binary packet len = %d, want %d", len(raw), 12+len(keyPayload))
	}
	flags := binary.BigEndian.Uint64(raw[0:8])
	size := binary.BigEndian.Uint32(raw[8:12])
	wantFlags := uint64(123) | uint64(1<<61)
	if flags != wantFlags {
		t.Errorf("keyframe header flags = 0x%x, want 0x%x", flags, wantFlags)
	}
	if size != uint32(len(keyPayload)) {
		t.Errorf("header size = %d, want %d", size, len(keyPayload))
	}
	if string(raw[12:]) != string(keyPayload) {
		t.Errorf("payload mismatch: %x", raw[12:])
	}

	// Config packet: config bit 62, payload SPS/PPS bytes.
	configPayload := []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x68, 0xce}
	if !sess.push(mobile.Packet{Media: &mobile.MediaPacket{Config: true, Payload: configPayload}}) {
		t.Fatal("push config packet failed")
	}
	raw = readMobileWSBinary(t, conn)
	flags = binary.BigEndian.Uint64(raw[0:8])
	if flags != uint64(1<<62) {
		t.Errorf("config header flags = 0x%x, want 0x%x", flags, uint64(1<<62))
	}
	if string(raw[12:]) != string(configPayload) {
		t.Errorf("config payload mismatch: %x", raw[12:])
	}

	// Delta packet: PTS only, no flags.
	deltaPayload := []byte{0, 0, 0, 1, 0x41, 0x9a}
	if !sess.push(mobile.Packet{Media: &mobile.MediaPacket{PTS: 456, Payload: deltaPayload}}) {
		t.Fatal("push delta packet failed")
	}
	raw = readMobileWSBinary(t, conn)
	flags = binary.BigEndian.Uint64(raw[0:8])
	if flags != 456 {
		t.Errorf("delta header flags = 0x%x, want 456", flags)
	}
	if string(raw[12:]) != string(deltaPayload) {
		t.Errorf("delta payload mismatch: %x", raw[12:])
	}

	// Session packet triggers an updated video_meta (size + clientResized).
	if !sess.push(mobile.Packet{Session: &mobile.SessionInfo{Width: 720, Height: 1600, ClientResized: true}}) {
		t.Fatal("push session packet failed")
	}
	expectMobileWSMeta(t, conn, "h264", 720, 1600, true)
}

func TestMobileWSControlTouchPressure(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

	count := 0
	sendTouch := func(msg string, want mobileCall) {
		t.Helper()
		writeMobileWS(t, conn, msg)
		count++
		calls := sess.waitForCalls(t, count)
		got := calls[count-1]
		if got.kind != "touch" || got.action != want.action || got.pointerID != want.pointerID ||
			got.x != want.x || got.y != want.y || math.Abs(float64(got.pressure-want.pressure)) > 1e-6 {
			t.Fatalf("touch call %d = %+v, want %+v", count, got, want)
		}
	}

	// Absent pressure defaults: 1.0 for DOWN/MOVE, 0 for UP.
	sendTouch(`{"type":"touch","action":0,"pointerId":1,"x":100,"y":200,"screenWidth":1080,"screenHeight":2400}`,
		mobileCall{action: 0, pointerID: 1, x: 100, y: 200, pressure: 1.0})
	sendTouch(`{"type":"touch","action":2,"pointerId":1,"x":110,"y":210,"screenWidth":1080,"screenHeight":2400}`,
		mobileCall{action: 2, pointerID: 1, x: 110, y: 210, pressure: 1.0})
	sendTouch(`{"type":"touch","action":1,"pointerId":1,"x":110,"y":210,"screenWidth":1080,"screenHeight":2400}`,
		mobileCall{action: 1, pointerID: 1, x: 110, y: 210, pressure: 0.0})

	// Explicit pressure: valid values pass; UP must be 0.
	sendTouch(`{"type":"touch","action":0,"pointerId":2,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":0.5}`,
		mobileCall{action: 0, pointerID: 2, x: 1, y: 2, pressure: 0.5})
	sendTouch(`{"type":"touch","action":1,"pointerId":2,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":0}`,
		mobileCall{action: 1, pointerID: 2, x: 1, y: 2, pressure: 0.0})

	invalid := []string{
		`{"type":"touch","action":1,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":1}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":1.5}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":-0.1}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":"0.5"}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"pressure":null}`,
		`{"type":"touch","action":3,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":-1,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":0,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":0,"pointerId":-1,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":0,"pointerId":3,"x":-1,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1.5,"y":2,"screenWidth":1080,"screenHeight":2400}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":0,"screenHeight":2400}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":70000}`,
		`{"type":"touch","action":0,"pointerId":3,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"extra":1}`,
	}
	before := len(sess.callsSnapshot())
	for _, msg := range invalid {
		writeMobileWS(t, conn, msg)
		expectMobileWSError(t, conn, "")
	}
	if got := len(sess.callsSnapshot()); got != before {
		t.Fatalf("invalid touches dispatched %d session calls", got-before)
	}
	// Connection is still usable after rejected frames.
	sendTouch(`{"type":"touch","action":0,"pointerId":4,"x":5,"y":6,"screenWidth":1080,"screenHeight":2400}`,
		mobileCall{action: 0, pointerID: 4, x: 5, y: 6, pressure: 1.0})
}

func TestMobileWSControlMessagesAndValidation(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

	count := 0
	sendOK := func(msg string) mobileCall {
		t.Helper()
		writeMobileWS(t, conn, msg)
		count++
		calls := sess.waitForCalls(t, count)
		return calls[count-1]
	}
	sendBad := func(msg string) {
		t.Helper()
		writeMobileWS(t, conn, msg)
		expectMobileWSError(t, conn, "")
	}

	// Scroll with and without optional buttons.
	got := sendOK(`{"type":"scroll","x":540,"y":1200,"screenWidth":1080,"screenHeight":2400,"hScroll":-0.25,"vScroll":0.5,"buttons":2}`)
	if got.kind != "scroll" || got.x != 540 || got.y != 1200 ||
		math.Abs(float64(got.hScroll-(-0.25))) > 1e-6 || math.Abs(float64(got.vScroll-0.5)) > 1e-6 ||
		got.buttons != 2 {
		t.Fatalf("scroll call = %+v", got)
	}
	got = sendOK(`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":0,"vScroll":-1}`)
	if got.kind != "scroll" || got.buttons != 0 {
		t.Fatalf("scroll default buttons = %+v", got)
	}

	// Keycode down/up and optional repeat/metaState.
	got = sendOK(`{"type":"keycode","action":0,"keycode":4}`)
	if got.kind != "key" || got.action != 0 || got.keycode != 4 || got.repeat != 0 || got.metaState != 0 {
		t.Fatalf("keycall = %+v", got)
	}
	got = sendOK(`{"type":"keycode","action":1,"keycode":3,"repeat":2,"metaState":1}`)
	if got.kind != "key" || got.action != 1 || got.keycode != 3 || got.repeat != 2 || got.metaState != 1 {
		t.Fatalf("keycall = %+v", got)
	}

	// Text input, including exact byte limit and multibyte limit.
	got = sendOK(`{"type":"text","text":"hello"}`)
	if got.kind != "text" || got.text != "hello" {
		t.Fatalf("text call = %+v", got)
	}
	got = sendOK(`{"type":"text","text":""}`)
	if got.kind != "text" || got.text != "" {
		t.Fatalf("empty text call = %+v", got)
	}
	exact := strings.Repeat("a", mobile.InjectTextMaxLength)
	got = sendOK(fmt.Sprintf(`{"type":"text","text":%q}`, exact))
	if got.kind != "text" || got.text != exact {
		t.Fatalf("300-byte text call wrong length %d", len(got.text))
	}
	exactUTF8 := strings.Repeat("é", mobile.InjectTextMaxLength/2)
	got = sendOK(fmt.Sprintf(`{"type":"text","text":%q}`, exactUTF8))
	if got.kind != "text" || got.text != exactUTF8 {
		t.Fatalf("300-byte utf8 text call wrong length %d", len(got.text))
	}
	before := len(sess.callsSnapshot())
	sendBad(fmt.Sprintf(`{"type":"text","text":%q}`, strings.Repeat("a", mobile.InjectTextMaxLength+1)))
	sendBad(fmt.Sprintf(`{"type":"text","text":%q}`, strings.Repeat("é", mobile.InjectTextMaxLength/2+1)))
	if len(sess.callsSnapshot()) != before {
		t.Fatal("over-limit text dispatched to session")
	}

	// Remaining simple messages.
	if got = sendOK(`{"type":"back_or_screen_on","action":1}`); got.kind != "back" || got.action != 1 {
		t.Fatalf("back call = %+v", got)
	}
	if got = sendOK(`{"type":"panel","panel":"notifications"}`); got.kind != "panel" || got.panel != "notifications" {
		t.Fatalf("panel call = %+v", got)
	}
	if got = sendOK(`{"type":"panel","panel":"settings"}`); got.kind != "panel" || got.panel != "settings" {
		t.Fatalf("panel call = %+v", got)
	}
	if got = sendOK(`{"type":"collapse_panels"}`); got.kind != "collapse" {
		t.Fatalf("collapse call = %+v", got)
	}
	if got = sendOK(`{"type":"set_power","on":true}`); got.kind != "power" || !got.on {
		t.Fatalf("power on call = %+v", got)
	}
	if got = sendOK(`{"type":"set_power","on":false}`); got.kind != "power" || got.on {
		t.Fatalf("power off call = %+v", got)
	}
	if got = sendOK(`{"type":"rotate"}`); got.kind != "rotate" {
		t.Fatalf("rotate call = %+v", got)
	}
	if got = sendOK(`{"type":"reset_video"}`); got.kind != "reset" {
		t.Fatalf("reset call = %+v", got)
	}

	// Validation failures: none may dispatch a call.
	before = len(sess.callsSnapshot())
	bad := []string{
		`not json`,
		`[]`,
		`{"type":5}`,
		`{}`,
		`{"type":"unknown"}`,
		`{"type":"rotate","extra":1}`,
		`{"type":"collapse_panels","extra":1}`,
		`{"type":"reset_video","x":1}`,
		`{"type":"panel"}`,
		`{"type":"panel","panel":"other"}`,
		`{"type":"set_power"}`,
		`{"type":"set_power","on":"yes"}`,
		`{"type":"back_or_screen_on"}`,
		`{"type":"back_or_screen_on","action":2}`,
		`{"type":"keycode","action":2,"keycode":4}`,
		`{"type":"keycode","action":0}`,
		`{"type":"keycode","action":0,"keycode":-1}`,
		`{"type":"keycode","action":0,"keycode":4,"repeat":-1}`,
		`{"type":"keycode","action":0,"keycode":4,"repeat":1.5}`,
		`{"type":"keycode","action":0,"keycode":4,"metaState":-1}`,
		`{"type":"keycode","action":0,"keycode":4,"extra":true}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":0}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":0,"screenHeight":2400,"hScroll":0,"vScroll":0}`,
		`{"type":"scroll","x":-1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":0,"vScroll":0}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":"x","vScroll":0}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":0,"vScroll":0,"buttons":1.5}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":0,"vScroll":0,"buttons":null}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":1e400,"vScroll":0}`,
		`{"type":"scroll","x":1,"y":2,"screenWidth":1080,"screenHeight":2400,"hScroll":1e39,"vScroll":0}`,
		`{"type":"text"}`,
		`{"type":"text","text":123}`,
		`{"type":"text","text":"ok","extra":1}`,
	}
	for _, msg := range bad {
		sendBad(msg)
	}
	if len(sess.callsSnapshot()) != before {
		t.Fatalf("invalid control messages dispatched %d calls", len(sess.callsSnapshot())-before)
	}

	// Binary client frames and malformed frames get an error and the loop lives.
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	expectMobileWSError(t, conn, "text")
	if got = sendOK(`{"type":"rotate"}`); got.kind != "rotate" {
		t.Fatalf("rotate after errors = %+v", got)
	}
}

func TestMobileWSControlErrorContinues(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	sess.sendErr = mobile.ErrPointerNotActive
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

	writeMobileWS(t, conn, `{"type":"touch","action":1,"pointerId":9,"x":1,"y":2,"screenWidth":1080,"screenHeight":2400}`)
	expectMobileWSError(t, conn, "pointer")
	if calls := sess.waitForCalls(t, 1); calls[0].kind != "touch" {
		t.Fatalf("call = %+v", calls[0])
	}
	// Clear the injected session error and confirm the connection still works.
	sess.mu.Lock()
	sess.sendErr = nil
	sess.mu.Unlock()
	writeMobileWS(t, conn, `{"type":"rotate"}`)
	calls := sess.waitForCalls(t, 2)
	if calls[1].kind != "rotate" {
		t.Fatalf("second call = %+v", calls[1])
	}
}

func TestMobileWSViewerDisconnectReleasesPointers(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)
	if err := conn.Close(); err != nil {
		t.Fatalf("close ws: %v", err)
	}
	sess.waitForRelease(t)
	if sess.State() != mobile.SessionStateStopped {
		t.Fatalf("session state after viewer drop = %s, want stopped", sess.State())
	}
}

func TestMobileWSClosedOnStopAndFailure(t *testing.T) {
	t.Run("stop via DELETE", func(t *testing.T) {
		sess := newFakeMobileSession("dev1")
		mgr := newFakeMobileManager(sess)
		_, ts := newMobileTestServer(t, mgr)
		conn := mustDialMobileWS(t, ts, "dev1")
		expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

		status, body := doMobileRequest(t, ts, http.MethodDelete, "/api/mobile/sessions/dev1", "", mobileTestOrigin)
		if status != http.StatusOK {
			t.Fatalf("DELETE = %d body=%s", status, body)
		}
		msg := readMobileWSJSON(t, conn)
		if msg["type"] != "closed" || msg["reason"] != "session stopped" {
			t.Fatalf("closed message = %v", msg)
		}
	})

	t.Run("session failure", func(t *testing.T) {
		sess := newFakeMobileSession("dev1")
		mgr := newFakeMobileManager(sess)
		_, ts := newMobileTestServer(t, mgr)
		conn := mustDialMobileWS(t, ts, "dev1")
		expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)

		sess.fail(fmt.Errorf("%w: /dev/secret", mobile.ErrDeviceDisconnected))
		msg := readMobileWSJSON(t, conn)
		if msg["type"] != "closed" || msg["reason"] != "device disconnected" {
			t.Fatalf("closed message = %v", msg)
		}
	})
}

func TestMobileWSReplacement(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)

	conn1 := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSMeta(t, conn1, "h264", 1080, 2400, false)

	conn2 := mustDialMobileWS(t, ts, "dev1")
	msg := readMobileWSJSON(t, conn1)
	if msg["type"] != "closed" || msg["reason"] != "replaced by another viewer" {
		t.Fatalf("old viewer message = %v, want replaced closed", msg)
	}
	expectMobileWSMeta(t, conn2, "h264", 1080, 2400, false)

	// The old viewer's cleanup must NOT release pointers or tear down the new
	// viewer's session.
	if !sess.push(mobile.Packet{Media: &mobile.MediaPacket{PTS: 7, KeyFrame: true, Payload: []byte{1, 2, 3}}}) {
		t.Fatal("push to new viewer failed")
	}
	raw := readMobileWSBinary(t, conn2)
	if len(raw) != 15 || binary.BigEndian.Uint32(raw[8:12]) != 3 {
		t.Fatalf("new viewer binary = %x", raw)
	}
	sess.mu.Lock()
	release := sess.releaseAllCount
	state := sess.state
	sess.mu.Unlock()
	if release != 0 || state != mobile.SessionStateStreaming {
		t.Fatalf("after replacement releaseAll=%d state=%s, want 0/streaming", release, state)
	}

	// Closing the active viewer does release pointers and stop the session.
	if err := conn2.Close(); err != nil {
		t.Fatalf("close conn2: %v", err)
	}
	sess.waitForRelease(t)
	sess.mu.Lock()
	release = sess.releaseAllCount
	sess.mu.Unlock()
	if release != 1 {
		t.Fatalf("releaseAll after active viewer close = %d, want 1", release)
	}
}

func TestMobileWSErrorsAndUnknownSession(t *testing.T) {
	sess := newFakeMobileSession("dev1")
	failed := newFakeMobileSession("failed")
	failed.state = mobile.SessionStateFailed
	mgr := newFakeMobileManager(sess, failed)
	srv, ts := newMobileTestServer(t, mgr)

	// Unknown / invalid / non-streaming sessions return HTTP statuses before
	// upgrading.
	status, _ := doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/missing/stream", "", mobileTestOrigin)
	if status != http.StatusNotFound {
		t.Fatalf("unknown stream = %d, want 404", status)
	}
	status, _ = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/bad%20serial/stream", "", mobileTestOrigin)
	if status != http.StatusNotFound {
		t.Fatalf("invalid serial stream = %d, want 404", status)
	}
	status, _ = doMobileRequest(t, ts, http.MethodGet, "/api/mobile/sessions/failed/stream", "", mobileTestOrigin)
	if status != http.StatusConflict {
		t.Fatalf("failed session stream = %d, want 409", status)
	}

	// Access denied for WS.
	srv.handler.SetTerminalAccessPolicy(false, false)
	if _, resp, err := dialMobileWS(t, ts, "dev1", mobileTestOrigin); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("ws access denied: err=%v resp=%v", err, resp)
	}
	srv.handler.SetTerminalAccessPolicy(false, true)

	// Wrong origins rejected for WS.
	for _, origin := range []string{"https://127.0.0.1:4096", "http://localhost:3000", "http://evil.example:4096"} {
		if _, resp, err := dialMobileWS(t, ts, "dev1", origin); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("ws origin %q: err=%v resp=%v, want 403", origin, err, resp)
		}
	}

	// A Subscribe failure after upgrade sends an error frame and closes without
	// tearing down the still-streaming session.
	sess.mu.Lock()
	sess.subscribeErr = errors.New("subscribe boom")
	sess.mu.Unlock()
	conn := mustDialMobileWS(t, ts, "dev1")
	expectMobileWSError(t, conn, "mobile session failed")
	if sess.State() != mobile.SessionStateStreaming {
		t.Fatalf("session state changed on subscribe failure: %s", sess.State())
	}

	// An unreported session info defers video_meta until the first session packet.
	sess.mu.Lock()
	sess.subscribeErr = nil
	sess.haveInfo = false
	sess.mu.Unlock()
	conn2 := mustDialMobileWS(t, ts, "dev1")
	if !sess.push(mobile.Packet{Session: &mobile.SessionInfo{Width: 800, Height: 1280}}) {
		t.Fatal("push session packet failed")
	}
	expectMobileWSMeta(t, conn2, "h264", 800, 1280, false)
}
