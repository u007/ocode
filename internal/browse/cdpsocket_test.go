package browse

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/u007/ocode/internal/browse/cdp"
)

// fakeTarget records calls for assertions.
type fakeTarget struct {
	mu        sync.Mutex
	navigates []string
	backs     int
	forwards  int
	reloads   int
	resizes   []struct {
		w, h int
		dpr  float64
	}
	mouses        []cdp.MouseEvent
	keys          []cdp.KeyEvent
	detachCalled  bool
	setFiles      [][]string
	bodies        map[string]fakeResponseBody
	perfStarts    int
	perfStops     int
	perfRecording bool
	perfErr       error
	scrollToys    []float64
	scrollY       float64
	inserted      []string
	selection     string
	evals         []string
	evalText      string
	evalIsError   bool
	evalErr       error
	evalGate      chan struct{}
	evalHook      func()
	evalCancelled bool
	navGen        uint64
	zooms         []float64
	touches       []cdp.TouchEvent
	devices       []*cdp.DeviceViewport
	networks      []*cdp.NetworkConditions
	// inputScale simulates an applied page zoom (1 = 100%).
	inputScale float64
	// DOM inspector requests (DOM.getDocument / DOM.getBoxModel).
	docDepths      []int
	boxModelNodeID []int
	pushCalls      [][]int
	// Vault autofill (vaultFill / vaultCollect).
	vaultFills   [][2]string
	vaultOrigins []string
	collectUser  string
	collectPass  string
	// events is one log, in arrival order, of the input and vault calls the
	// socket dispatched to the target (queue ordering tests read it).
	events []string
}

type fakeResponseBody struct {
	body      string
	isBase64  bool
	truncated bool
}

func (f *fakeTarget) Navigate(_ context.Context, url string) error {
	f.mu.Lock()
	f.navigates = append(f.navigates, url)
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) Back(_ context.Context) error { f.mu.Lock(); f.backs++; f.mu.Unlock(); return nil }
func (f *fakeTarget) Forward(_ context.Context) error {
	f.mu.Lock()
	f.forwards++
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) Reload(_ context.Context) error {
	f.mu.Lock()
	f.reloads++
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) Resize(_ context.Context, w, h int, dpr float64) error {
	f.mu.Lock()
	f.resizes = append(f.resizes, struct {
		w, h int
		dpr  float64
	}{w, h, dpr})
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) Mouse(_ context.Context, ev cdp.MouseEvent) error {
	f.mu.Lock()
	f.mouses = append(f.mouses, ev)
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) Key(_ context.Context, ev cdp.KeyEvent) error {
	f.mu.Lock()
	f.keys = append(f.keys, ev)
	f.events = append(f.events, "key "+ev.Kind)
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) SetFiles(_ context.Context, paths []string) error {
	f.mu.Lock()
	f.setFiles = append(f.setFiles, paths)
	f.mu.Unlock()
	return nil
}
func (f *fakeTarget) DetachSink(_ cdp.FrameSink) { f.mu.Lock(); f.detachCalled = true; f.mu.Unlock() }

func (f *fakeTarget) PerfStart(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.perfStarts++
	if f.perfErr != nil {
		return f.perfErr
	}
	f.perfRecording = true
	return nil
}
func (f *fakeTarget) PerfStop(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.perfStops++
	if f.perfErr != nil {
		return f.perfErr
	}
	f.perfRecording = false
	return nil
}
func (f *fakeTarget) PerfRecording() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.perfRecording }

func (f *fakeTarget) ScrollTo(_ context.Context, _, y float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scrollToys = append(f.scrollToys, y)
	return nil
}
func (f *fakeTarget) ScrollY(_ context.Context) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scrollY, nil
}
func (f *fakeTarget) InsertText(_ context.Context, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inserted = append(f.inserted, text)
	return nil
}
func (f *fakeTarget) ConsoleEval(ctx context.Context, expression string) (string, bool, error) {
	f.mu.Lock()
	f.evals = append(f.evals, expression)
	gate := f.evalGate
	hook := f.evalHook
	text, isError, err := f.evalText, f.evalIsError, f.evalErr
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			f.mu.Lock()
			f.evalCancelled = true
			f.mu.Unlock()
			return "", true, ctx.Err()
		}
	}
	return text, isError, err
}
func (f *fakeTarget) NavigationGen() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.navGen
}
func (f *fakeTarget) SetZoom(_ context.Context, factor float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.zooms = append(f.zooms, factor)
	return nil
}
func (f *fakeTarget) Touch(_ context.Context, ev cdp.TouchEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.touches = append(f.touches, ev)
	return nil
}
func (f *fakeTarget) SetDevice(_ context.Context, dev *cdp.DeviceViewport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devices = append(f.devices, dev)
	return nil
}
func (f *fakeTarget) SetNetworkConditions(_ context.Context, nc *cdp.NetworkConditions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks = append(f.networks, nc)
	return nil
}

// InputScale simulates an applied page zoom.
func (f *fakeTarget) InputScale() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inputScale
}
func (f *fakeTarget) SelectionText(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.selection, nil
}

func (f *fakeTarget) GetNodeForLocation(_ context.Context, x, y int) (*cdp.NodeLocation, error) {
	if x < 0 || y < 0 {
		return nil, errors.New(cdp.ErrNoNode)
	}
	return &cdp.NodeLocation{NodeId: 7, BackendNodeId: 8, FrameId: "frame-1"}, nil
}

func (f *fakeTarget) DescribeNode(_ context.Context, nodeID int, opts any) (map[string]any, error) {
	return map[string]any{
		"node": map[string]any{
			"nodeId":     nodeID,
			"nodeName":   "A",
			"attributes": []string{"href", "https://example.com/linked"},
			"opts":       opts,
		},
	}, nil
}

func (f *fakeTarget) GetDocument(_ context.Context, depth int) (map[string]any, error) {
	f.mu.Lock()
	f.docDepths = append(f.docDepths, depth)
	f.mu.Unlock()
	return map[string]any{"root": map[string]any{"nodeId": 1, "nodeName": "HTML"}}, nil
}

func (f *fakeTarget) GetBoxModel(_ context.Context, nodeID int) (map[string]any, error) {
	f.mu.Lock()
	f.boxModelNodeID = append(f.boxModelNodeID, nodeID)
	f.mu.Unlock()
	return map[string]any{"model": map[string]any{"width": 16, "height": 8}}, nil
}

func (f *fakeTarget) docDepthCalls() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.docDepths...)
}

// PushNodesByBackendIdsToFrontend records the backendNodeIds it was asked to
// map and answers with nodeId = backendNodeId + 100, so a test can see the
// mapping was applied rather than echoed.
func (f *fakeTarget) PushNodesByBackendIdsToFrontend(_ context.Context, backendNodeIds []int) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushCalls = append(f.pushCalls, append([]int(nil), backendNodeIds...))
	nodeIDs := make([]int, 0, len(backendNodeIds))
	for _, id := range backendNodeIds {
		nodeIDs = append(nodeIDs, id+100)
	}
	return map[string]any{"nodeIds": nodeIDs}, nil
}

func (f *fakeTarget) pushCallsSnapshot() [][]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]int(nil), f.pushCalls...)
}

func (f *fakeTarget) boxModelNodeIDCalls() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.boxModelNodeID...)
}

func (f *fakeTarget) GetResponseBody(_ context.Context, requestID string) (body string, isBase64 bool, truncated bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bodies[requestID]
	if !ok {
		return "", false, false, errors.New("no response body for request")
	}
	return b.body, b.isBase64, b.truncated, nil
}

// fakeManager implements chromeManager without Chrome.
type fakeManager struct {
	mu          sync.Mutex
	attachCalls []string
	sinks       map[string]cdp.FrameSink
	targets     map[string]*fakeTarget
	attachErr   error
	revoked     []string
	closeCalled bool
	trusted     []string // "stateKey host"
}

func (m *fakeManager) TrustHost(_ context.Context, stateKey, host string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trusted = append(m.trusted, stateKey+" "+host)
	return nil
}

func newFakeManager() *fakeManager {
	return &fakeManager{sinks: make(map[string]cdp.FrameSink), targets: make(map[string]*fakeTarget)}
}

func (m *fakeManager) Attach(_ context.Context, stateKey string, sink cdp.FrameSink) (chromeTarget, error) {
	if m.attachErr != nil {
		return nil, m.attachErr
	}
	m.mu.Lock()
	m.attachCalls = append(m.attachCalls, stateKey)
	m.sinks[stateKey] = sink
	t := &fakeTarget{perfRecording: true, inputScale: 1}
	m.targets[stateKey] = t
	m.mu.Unlock()
	return t, nil
}
func (m *fakeManager) AttachPartition(_ context.Context, partition, stateKey string, sink cdp.FrameSink) (chromeTarget, error) {
	return m.Attach(context.Background(), stateKey, sink)
}
func (m *fakeManager) RevokePartition(_ string) {}
func (m *fakeManager) Revoke(stateKey string) {
	m.mu.Lock()
	m.revoked = append(m.revoked, stateKey)
	m.mu.Unlock()
}
func (m *fakeManager) SetFiles(ctx context.Context, stateKey string, paths []string) error {
	m.mu.Lock()
	t := m.targets[stateKey]
	m.mu.Unlock()
	if t == nil {
		return cdp.ErrNoTarget
	}
	return t.SetFiles(ctx, paths)
}
func (m *fakeManager) Close(_ context.Context) error {
	m.mu.Lock()
	m.closeCalled = true
	m.mu.Unlock()
	return nil
}

func (m *fakeManager) SetScreencastQuality(_ int) {}

func (m *fakeManager) sinkFor(key string) cdp.FrameSink {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sinks[key]
}
func (m *fakeManager) targetFor(key string) *fakeTarget {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.targets[key]
}

func newBrowseWithFake(t *testing.T, spaOrigin string) (*Server, *fakeManager, *httptest.Server) {
	t.Helper()
	s := New("apitoken", nil)
	s.SetSPAOrigin(spaOrigin)
	fake := newFakeManager()
	s.SetCDPManager(fake)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, fake, ts
}

func wsURL(ts *httptest.Server, stateKey, grant string) string {
	u := "ws" + strings.TrimPrefix(ts.URL, "http") + "/b/" + stateKey + "/__cdp?__grant=" + grant
	return u
}

func TestCDP_NoGrant401(t *testing.T) {
	_, _, ts := newBrowseWithFake(t, "http://example.com")
	u := "ws" + strings.TrimPrefix(ts.URL, "http") + "/b/tab:x/__cdp"
	dialer := websocket.Dialer{}
	_, resp, err := dialer.Dial(u, http.Header{"Origin": []string{"http://example.com"}})
	if err == nil {
		t.Fatal("expected dial error for missing grant")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401, got resp %v err %v", resp, err)
	}
}

func TestCDP_UsedGrant401(t *testing.T) {
	s, _, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	u := wsURL(ts, "tab:x", grant)
	dialer := websocket.Dialer{}
	header := http.Header{"Origin": []string{"http://example.com"}}
	conn, _, err := dialer.Dial(u, header)
	if err != nil {
		t.Fatalf("first dial failed: %v", err)
	}
	_ = conn.Close()
	// second use of same grant should 401
	_, resp, err2 := dialer.Dial(u, header)
	if err2 == nil {
		t.Fatal("second dial with used grant should fail")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second dial want 401, got %v", resp)
	}
}

func TestCDP_WrongOrigin403(t *testing.T) {
	s, _, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	u := wsURL(ts, "tab:x", grant)
	dialer := websocket.Dialer{}
	_, resp, err := dialer.Dial(u, http.Header{"Origin": []string{"http://evil.com"}})
	if err == nil {
		t.Fatal("expected dial error for wrong origin")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %v err %v", resp, err)
	}
}

func TestCDP_ValidUpgrade101AndAttach(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	u := wsURL(ts, "tab:x", grant)
	dialer := websocket.Dialer{}
	header := http.Header{"Origin": []string{"http://example.com"}}
	conn, resp, err := dialer.Dial(u, header)
	if err != nil {
		t.Fatalf("dial failed: %v resp=%v", err, resp)
	}
	defer conn.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("want 101, got %d", resp.StatusCode)
	}
	// Give handler time to Attach
	time.Sleep(50 * time.Millisecond)
	fake.mu.Lock()
	if len(fake.attachCalls) != 1 || fake.attachCalls[0] != "tab:x" {
		t.Fatalf("Attach calls = %v, want [tab:x]", fake.attachCalls)
	}
	fake.mu.Unlock()
}

// drainAttachPerfState reads and verifies the authoritative perfState pushed
// on every socket attach. Tests asserting on later messages must drain it
// first — it is always the first frame after upgrade.
func drainAttachPerfState(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read attach perfState: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["t"] != "perfState" || got["recording"] != true {
		t.Fatalf("attach frame = %s, want perfState recording=true", string(data))
	}
}

func TestCDP_ContextMenuRequests(t *testing.T) {
	s, _, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var msg map[string]any
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Fatalf("decode %q: %v", data, err)
		}
		return msg
	}
	if msg := readJSON(); msg["t"] != "perfState" {
		t.Fatalf("initial message = %v, want perfState", msg)
	}

	if err := conn.WriteJSON(map[string]any{
		"t": "cdp_request", "method": "DOM.getNodeForLocation",
		"params": map[string]any{"x": 12, "y": 34}, "requestId": "node:1",
	}); err != nil {
		t.Fatalf("write getNodeForLocation: %v", err)
	}
	if msg := readJSON(); msg["t"] != "cdp_response" || msg["requestId"] != "node:1" {
		t.Fatalf("node response = %v", msg)
	} else if result, ok := msg["result"].(map[string]any); !ok || result["nodeId"] != float64(7) {
		t.Fatalf("node result = %v, want nodeId 7", msg["result"])
	}

	if err := conn.WriteJSON(map[string]any{
		"t": "cdp_request", "method": "DOM.describeNode",
		"params": map[string]any{"nodeId": 7}, "requestId": "node:2",
	}); err != nil {
		t.Fatalf("write describeNode: %v", err)
	}
	if msg := readJSON(); msg["t"] != "cdp_response" || msg["requestId"] != "node:2" {
		t.Fatalf("describe response = %v", msg)
	} else if result, ok := msg["result"].(map[string]any); !ok || result["node"] == nil {
		t.Fatalf("describe result = %v, want node payload", msg["result"])
	}
}

func TestCDP_SinkFrameBinary(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	u := wsURL(ts, "tab:x", grant)
	conn, _, err := (&websocket.Dialer{}).Dial(u, http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	sink := fake.sinkFor("tab:x")
	if sink == nil {
		t.Fatal("no sink after attach")
	}
	jpeg := []byte{0xFF, 0xD8, 0xFF}
	drainAttachPerfState(t, conn)
	sink.Frame(2, 3, jpeg)
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	mt, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read binary: %v", err)
	}
	if mt != websocket.BinaryMessage {
		t.Fatalf("message type = %d, want Binary", mt)
	}
	if len(data) < 8 {
		t.Fatalf("binary too short: %d", len(data))
	}
	w := binary.BigEndian.Uint32(data[0:4])
	h := binary.BigEndian.Uint32(data[4:8])
	if w != 2 || h != 3 {
		t.Fatalf("header w=%d h=%d want 2,3", w, h)
	}
	if string(data[8:]) != string(jpeg) {
		t.Fatalf("jpeg mismatch")
	}
}

func TestCDP_SinkConsoleNetwork(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	sink := fake.sinkFor("tab:x")
	drainAttachPerfState(t, conn)
	sink.Console(cdp.ConsoleEvent{Level: "log", Args: []string{"hi"}, TS: 123})
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read console: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["t"] != "console" || got["level"] != "log" {
		t.Fatalf("console frame = %s", string(data))
	}
	sink.Network(cdp.NetworkEvent{
		RequestID:       "req-1",
		Method:          "GET",
		URL:             "https://example.com/",
		Status:          200,
		DurationMs:      10,
		TS:              456,
		RequestHeaders:  map[string]string{"Host": "example.com"},
		ResponseHeaders: map[string]string{"Content-Type": "text/html"},
	})
	_, data, _ = conn.ReadMessage()
	_ = json.Unmarshal(data, &got)
	if got["t"] != "network" || got["method"] != "GET" {
		t.Fatalf("network frame = %s", string(data))
	}
}

func TestCDP_SinkErrorCloses1011(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	sink := fake.sinkFor("tab:x")
	drainAttachPerfState(t, conn)
	sink.Error("boom")
	// First message is error JSON
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read error json: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["t"] != "error" || got["message"] != "boom" {
		t.Fatalf("error frame = %s", string(data))
	}
	// Next should be close 1011
	_, _, err = conn.ReadMessage()
	if err == nil {
		t.Fatal("expected close after error")
	}
	if ce, ok := err.(*websocket.CloseError); ok {
		if ce.Code != 1011 {
			t.Fatalf("close code = %d want 1011", ce.Code)
		}
	}
}

func TestCDP_ClientNavResizeMouseKey(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	// nav
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"nav","url":"https://example.com/foo"}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.navigates) != 1 || target.navigates[0] != "https://example.com/foo" {
		t.Fatalf("navigates = %v", target.navigates)
	}
	target.mu.Unlock()
	// resize
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"resize","w":800,"h":600,"dpr":2}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.resizes) != 1 || target.resizes[0].w != 800 || target.resizes[0].h != 600 || target.resizes[0].dpr != 2 {
		t.Fatalf("resizes = %v", target.resizes)
	}
	target.mu.Unlock()
	// back/forward/reload
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"back"}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"forward"}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"reload"}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if target.backs != 1 || target.forwards != 1 || target.reloads != 1 {
		t.Fatalf("backs=%d forwards=%d reloads=%d", target.backs, target.forwards, target.reloads)
	}
	target.mu.Unlock()
	// mouse
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"mouse","kind":"down","x":10,"y":20,"button":"left","clickCount":1,"modifiers":2}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.mouses) != 1 || target.mouses[0].Kind != "down" || target.mouses[0].X != 10 {
		t.Fatalf("mouses = %+v", target.mouses)
	}
	target.mu.Unlock()
	// key
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"key","kind":"down","key":"a","code":"KeyA","text":"a","modifiers":0}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.keys) != 1 || target.keys[0].Key != "a" {
		t.Fatalf("keys = %+v", target.keys)
	}
	target.mu.Unlock()
}

func TestCDP_PerfStartStopAck(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var m map[string]any
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("unmarshal %q: %v", data, uerr)
		}
		return m
	}
	// Authoritative state is pushed on every attach.
	if m := readJSON(); m["t"] != "perfState" || m["recording"] != true {
		t.Fatalf("initial perfState = %v, want recording=true", m)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	// Stop: backend disables, ack carries the authoritative state.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"perfStop"}`))
	if m := readJSON(); m["t"] != "perfState" || m["recording"] != false || m["error"] != nil {
		t.Fatalf("perfStop ack = %v, want recording=false no error", m)
	}
	target.mu.Lock()
	if target.perfStops != 1 {
		t.Fatalf("perfStops = %d, want 1", target.perfStops)
	}
	target.mu.Unlock()
	// Start: backend re-enables.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"perfStart"}`))
	if m := readJSON(); m["t"] != "perfState" || m["recording"] != true || m["error"] != nil {
		t.Fatalf("perfStart ack = %v, want recording=true no error", m)
	}
	target.mu.Lock()
	if target.perfStarts != 1 {
		t.Fatalf("perfStarts = %d, want 1", target.perfStarts)
	}
	target.mu.Unlock()
}

func TestCDP_PerfToggleErrorReported(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	// Drain the initial perfState.
	if _, _, rerr := conn.ReadMessage(); rerr != nil {
		t.Fatalf("read initial: %v", rerr)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	target.mu.Lock()
	target.perfErr = errors.New("cdp boom")
	target.mu.Unlock()
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"perfStop"}`))
	_, data, rerr := conn.ReadMessage()
	if rerr != nil {
		t.Fatalf("read ack: %v", rerr)
	}
	var m map[string]any
	if uerr := json.Unmarshal(data, &m); uerr != nil {
		t.Fatalf("unmarshal %q: %v", data, uerr)
	}
	// The failure is reported, and `recording` stays the authoritative
	// backend value (true) instead of the requested one.
	if m["t"] != "perfState" || m["recording"] != true {
		t.Fatalf("error ack = %v, want recording=true", m)
	}
	if _, ok := m["error"]; !ok {
		t.Fatalf("error ack = %v, want error field", m)
	}
}

func TestCDP_MalformedJSONIgnored(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`not json`))
	time.Sleep(50 * time.Millisecond)
	// socket should still be open: send valid nav
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"nav","url":"https://example.com/ok"}`))
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	target.mu.Lock()
	if len(target.navigates) != 1 {
		t.Fatalf("after malformed, navigates = %v, want 1", target.navigates)
	}
	target.mu.Unlock()
}

func TestCDP_ClientCloseDetachesNotRevoke(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	_ = conn.Close()
	time.Sleep(100 * time.Millisecond)
	target.mu.Lock()
	detached := target.detachCalled
	target.mu.Unlock()
	if !detached {
		t.Fatal("Detach not called on client close")
	}
	fake.mu.Lock()
	if len(fake.revoked) != 0 {
		t.Fatalf("Revoke called unexpectedly: %v", fake.revoked)
	}
	fake.mu.Unlock()
}

func TestCDP_SecondSocketDetachesFirst(t *testing.T) {
	s, _, ts := newBrowseWithFake(t, "http://example.com")
	grant1 := s.MintGrant("tab:x", "http://example.com")
	grant2 := s.MintGrant("tab:x", "http://example.com")
	dialer := websocket.Dialer{}
	c1, _, err := dialer.Dial(wsURL(ts, "tab:x", grant1), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial1: %v", err)
	}
	defer c1.Close()
	time.Sleep(50 * time.Millisecond)
	// Drain c1's attach state so the next read sees the detach frame.
	drainAttachPerfState(t, c1)
	c2, _, err := dialer.Dial(wsURL(ts, "tab:x", grant2), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial2: %v", err)
	}
	defer c2.Close()
	// c1 must be told it was DETACHED (not "error"): an error is fatal in the
	// client, so a shared tab opened on a second device would permanently kill
	// the first viewer instead of offering "Take over".
	c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := c1.ReadMessage()
	if err != nil {
		t.Fatalf("c1 read detach frame: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["t"] != "detached" || got["reason"] != "superseded" {
		t.Fatalf("c1 detach frame = %s", string(data))
	}
	_, _, err = c1.ReadMessage()
	if err == nil {
		t.Fatal("c1 should be closed after the detach frame")
	}
}

func TestCDP_AttachChromeNotFound(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	fake.attachErr = cdp.ErrChromeNotFound
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["t"] != "error" {
		t.Fatalf("want error t, got %s", string(data))
	}
	msg, _ := got["message"].(string)
	if !strings.Contains(msg, "chrome not found") {
		t.Fatalf("message = %q want contains chrome not found", msg)
	}
	_, _, err = conn.ReadMessage()
	if err == nil {
		t.Fatal("expected close after chrome not found")
	}
	if ce, ok := err.(*websocket.CloseError); ok && ce.Code != 1011 {
		t.Fatalf("close code %d want 1011", ce.Code)
	}
}

func TestCDP_AttachUnsupportedPlatform(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	fake.attachErr = cdp.ErrUnsupportedPlatform
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	msg, _ := got["message"].(string)
	if msg != "Chrome mode is not supported on Windows yet" {
		t.Fatalf("message = %q want Chrome mode not supported", msg)
	}
}

// A Chrome file-chooser open is forwarded to the SPA as {"t":"fileChooser"};
// the SPA's cancel comes back as {"t":"fileChooserCancel"} and drops the
// pending chooser (SetFiles(nil)).
func TestCDP_FileChooserForwardAndCancel(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	u := wsURL(ts, "tab:x", grant)
	conn, _, err := (&websocket.Dialer{}).Dial(u, http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	sink, ok := fake.sinkFor("tab:x").(cdp.FileChooserSink)
	if !ok {
		t.Fatal("cdpSink must implement cdp.FileChooserSink")
	}
	drainAttachPerfState(t, conn)
	sink.FileChooser(true)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var msg struct {
		T        string `json:"t"`
		Multiple bool   `json:"multiple"`
	}
	if err := json.Unmarshal(data, &msg); err != nil || msg.T != "fileChooser" || !msg.Multiple {
		t.Fatalf("got %s (err=%v), want fileChooser multiple=true", data, err)
	}

	if err := conn.WriteJSON(map[string]any{"t": "fileChooserCancel"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	ft := fake.targetFor("tab:x")
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.setFiles) != 1 || len(ft.setFiles[0]) != 0 {
		t.Fatalf("SetFiles calls = %v, want one empty (cancel)", ft.setFiles)
	}
}

func TestServerSetFilesRoutesToManager(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	defer ts.Close()
	if err := s.SetFiles(context.Background(), "tab:none", []string{"/tmp/x"}); !errors.Is(err, cdp.ErrNoTarget) {
		t.Fatalf("no target: err = %v", err)
	}
	if _, err := fake.Attach(context.Background(), "tab:y", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFiles(context.Background(), "tab:y", []string{"/tmp/x"}); err != nil {
		t.Fatal(err)
	}
	ft := fake.targetFor("tab:y")
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.setFiles) != 1 || ft.setFiles[0][0] != "/tmp/x" {
		t.Fatalf("SetFiles calls = %v", ft.setFiles)
	}
}

// TestCDP_ScrollToGetScroll pins the scroll save/restore wire commands:
// scrollTo forwards the persisted offset to the target (best-effort, no
// ack), getScroll replies with the live offset for SPA persistence.
func TestCDP_ScrollToGetScroll(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	// Drain the attach perfState message so the next read is ours.
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("drain perfState: %v", err)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	target.mu.Lock()
	target.scrollY = 321
	target.mu.Unlock()
	// scrollTo: forwarded, no reply.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"scrollTo","y":321}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.scrollToys) != 1 || target.scrollToys[0] != 321 {
		t.Fatalf("scrollToys = %v, want [321]", target.scrollToys)
	}
	target.mu.Unlock()
	// getScroll: replies {t:scroll, y}.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"getScroll"}`))
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read scroll reply: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal %q: %v", data, err)
	}
	if m["t"] != "scroll" || m["y"] != 321.0 {
		t.Fatalf("scroll reply = %v, want {scroll 321}", m)
	}
}

func TestCDP_InsertTextGetSelection(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("drain perfState: %v", err)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	target.mu.Lock()
	target.selection = "hello"
	target.mu.Unlock()
	// insertText: forwarded to Input.insertText, no reply.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"insertText","text":"pasted 日本"}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.inserted) != 1 || target.inserted[0] != "pasted 日本" {
		t.Fatalf("inserted = %v", target.inserted)
	}
	target.mu.Unlock()
	// getSelection: replies {t:selection, text}.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"getSelection"}`))
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read selection reply: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal %q: %v", data, err)
	}
	if m["t"] != "selection" || m["text"] != "hello" {
		t.Fatalf("selection reply = %v", m)
	}
}

func TestCDP_MouseButtonsAndKeyAutoRepeatForwarded(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"mouse","kind":"move","x":5,"y":6,"button":"left","buttons":1}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"key","kind":"down","key":"Backspace","code":"Backspace","autoRepeat":true}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	defer target.mu.Unlock()
	if len(target.mouses) != 1 || target.mouses[0].Buttons != 1 || target.mouses[0].Button != "left" {
		t.Fatalf("mouses = %+v", target.mouses)
	}
	if len(target.keys) != 1 || !target.keys[0].AutoRepeat || target.keys[0].Code != "Backspace" {
		t.Fatalf("keys = %+v", target.keys)
	}
}

func TestCDP_ZoomAndTouchForwarded(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"zoom","factor":1.25}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"touch","kind":"start","points":[{"id":1,"x":10,"y":20},{"id":2,"x":30,"y":40}],"modifiers":0}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	defer target.mu.Unlock()
	if len(target.zooms) != 1 || target.zooms[0] != 1.25 {
		t.Fatalf("zooms = %v", target.zooms)
	}
	if len(target.touches) != 1 || target.touches[0].Kind != "start" || len(target.touches[0].Points) != 2 || target.touches[0].Points[1].ID != 2 || target.touches[0].Points[1].X != 30 {
		t.Fatalf("touches = %+v", target.touches)
	}
}

// TestCDP_DevicePresetForwardedAndCleared pins the device wire message: a
// preset reaches the target with every field, and an absent device clears it
// back to responsive mode (nil, not a zero-value preset).
func TestCDP_DevicePresetForwardedAndCleared(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"device","device":{"w":393,"h":852,"dpr":3,"mobile":true,"screenW":393,"screenH":852,"orientation":"portrait","userAgent":"Mozilla/5.0 (iPhone)","platform":"iPhone"}}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.devices) != 1 || target.devices[0] == nil {
		target.mu.Unlock()
		t.Fatalf("devices = %+v", target.devices)
	}
	got := *target.devices[0]
	target.mu.Unlock()
	if got.W != 393 || got.H != 852 || got.DPR != 3 || !got.Mobile || got.Orientation != "portrait" || got.UserAgent != "Mozilla/5.0 (iPhone)" || got.Platform != "iPhone" {
		t.Fatalf("device = %+v", got)
	}
	// A resize after the preset keeps it (the panel size is separate).
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"resize","w":800,"h":600,"dpr":2}`))
	// No device field clears it.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"device"}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	defer target.mu.Unlock()
	if len(target.devices) != 2 || target.devices[1] != nil {
		t.Fatalf("devices after clear = %+v", target.devices)
	}
}

// TestCDP_NetworkPresetForwardedAndCleared pins the network wire message: a
// preset reaches the target with every field, and an absent network clears it
// back to unthrottled (nil, not a zero-value preset).
func TestCDP_NetworkPresetForwardedAndCleared(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"network","network":{"latency":400,"downloadThroughput":50000,"uploadThroughput":25000}}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.networks) != 1 || target.networks[0] == nil {
		target.mu.Unlock()
		t.Fatalf("networks = %+v", target.networks)
	}
	got := *target.networks[0]
	target.mu.Unlock()
	if got.Latency != 400 || got.DownloadThroughput != 50000 || got.UploadThroughput != 25000 {
		t.Fatalf("network = %+v", got)
	}
	// No network field clears it.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"network"}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	defer target.mu.Unlock()
	if len(target.networks) != 2 || target.networks[1] != nil {
		t.Fatalf("networks after clear = %+v", target.networks)
	}
}

func TestAllowBypassTrustsHostInChromeMode(t *testing.T) {
	s, fake, _ := newBrowseWithFake(t, "http://example.com")
	s.AllowBypass("tab:x", "192.168.1.5:8443")
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.trusted) != 1 || fake.trusted[0] != "tab:x 192.168.1.5:8443" {
		t.Fatalf("trusted = %v", fake.trusted)
	}
}

// TestCDP_InputScaledFromCanvasToLayout pins the zoom correction at the socket
// boundary: the SPA sends canvas CSS pixels, Chrome takes layout CSS pixels.
func TestCDP_InputScaledFromCanvasToLayout(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:z", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:z", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	target := fake.targetFor("tab:z")
	if target == nil {
		t.Fatal("no target")
	}
	target.mu.Lock()
	target.inputScale = 0.5 // zoom 2
	target.mu.Unlock()

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"mouse","kind":"wheel","x":100,"y":50,"deltaX":30,"deltaY":40}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.mouses) != 1 {
		t.Fatalf("mouses = %+v", target.mouses)
	}
	m := target.mouses[0]
	target.mu.Unlock()
	if m.X != 50 || m.Y != 25 || m.DeltaX != 15 || m.DeltaY != 20 {
		t.Fatalf("mouse = %+v, want x=50 y=25 dx=15 dy=20", m)
	}

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"touch","kind":"start","points":[{"id":1,"x":100,"y":50}]}`))
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	if len(target.touches) != 1 || len(target.touches[0].Points) != 1 {
		t.Fatalf("touches = %+v", target.touches)
	}
	p := target.touches[0].Points[0]
	target.mu.Unlock()
	if p.X != 50 || p.Y != 25 {
		t.Fatalf("touch point = %+v, want (50,25)", p)
	}
}

func TestCDP_EvalRunsScriptAndReportsResults(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var m map[string]any
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("unmarshal %q: %v", data, uerr)
		}
		return m
	}
	if m := readJSON(); m["t"] != "perfState" {
		t.Fatalf("initial message = %v, want perfState", m)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	wantResult := func(m map[string]any, requestID, level, text string) {
		t.Helper()
		if m["t"] != "evalResult" || m["requestId"] != requestID || m["level"] != level {
			t.Fatalf("eval result = %v, want requestId %q level %q", m, requestID, level)
		}
		if m["text"] != text {
			t.Fatalf("eval text = %v, want %q", m["text"], text)
		}
		if _, ok := m["ts"].(float64); !ok {
			t.Fatalf("eval result has no numeric ts: %v", m)
		}
	}

	expr := "const a = 1;\na + 1"
	target.mu.Lock()
	target.evalText = "2"
	target.mu.Unlock()
	payload, _ := json.Marshal(map[string]any{"t": "eval", "requestId": "r1", "expression": expr})
	_ = conn.WriteMessage(websocket.TextMessage, payload)
	wantResult(readJSON(), "r1", "log", "2")
	target.mu.Lock()
	if len(target.evals) != 1 || target.evals[0] != expr {
		t.Fatalf("evals = %q, want the exact multiline expression", target.evals)
	}
	target.evalText, target.evalIsError = "boom", true
	target.mu.Unlock()

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r2","expression":"boom()"}`))
	wantResult(readJSON(), "r2", "error", "boom")

	target.mu.Lock()
	target.evalText, target.evalIsError, target.evalErr = "", false, errors.New("target gone")
	target.mu.Unlock()
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r3","expression":"x"}`))
	wantResult(readJSON(), "r3", "error", "target gone")
}

// TestCDP_EvalsRunInSubmissionOrder pins the single eval worker: a second
// script does not start until the first finishes, and results keep submission
// order even when the first is a slow promise.
func TestCDP_EvalsRunInSubmissionOrder(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var m map[string]any
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("unmarshal %q: %v", data, uerr)
		}
		return m
	}
	if m := readJSON(); m["t"] != "perfState" {
		t.Fatalf("initial message = %v, want perfState", m)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	gate := make(chan struct{})
	var gateOnce sync.Once
	release := func() { gateOnce.Do(func() { close(gate) }) }
	defer release()
	target.mu.Lock()
	target.evalGate = gate
	target.evalText = "ok"
	target.mu.Unlock()

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r1","expression":"slow()"}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r2","expression":"fast()"}`))
	// Wait for the first eval to start, then give the worker a moment to show
	// whether it also started the second.
	deadline := time.Now().Add(2 * time.Second)
	for {
		target.mu.Lock()
		n := len(target.evals)
		target.mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first eval never started")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	target.mu.Lock()
	started := append([]string(nil), target.evals...)
	target.mu.Unlock()
	if len(started) != 1 || started[0] != "slow()" {
		t.Fatalf("evals started while slow() blocked = %q, want only slow()", started)
	}

	release()
	m1 := readJSON()
	if m1["t"] != "evalResult" || m1["requestId"] != "r1" || m1["text"] != "ok" {
		t.Fatalf("first result = %v, want evalResult r1", m1)
	}
	m2 := readJSON()
	if m2["t"] != "evalResult" || m2["requestId"] != "r2" || m2["text"] != "ok" {
		t.Fatalf("second result = %v, want evalResult r2", m2)
	}
	target.mu.Lock()
	order := append([]string(nil), target.evals...)
	target.mu.Unlock()
	if len(order) != 2 || order[0] != "slow()" || order[1] != "fast()" {
		t.Fatalf("eval order = %q, want [slow() fast()]", order)
	}
}

// TestCDP_QueuedEvalSkipsAfterNavigation pins that a script queued before the
// page navigated does not run on the new document: the first (already
// running) eval completes, the queued one gets an error, and a script
// submitted after the navigation still runs.
func TestCDP_QueuedEvalSkipsAfterNavigation(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var m map[string]any
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("unmarshal %q: %v", data, uerr)
		}
		return m
	}
	if m := readJSON(); m["t"] != "perfState" {
		t.Fatalf("initial message = %v, want perfState", m)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	gate := make(chan struct{})
	var gateOnce sync.Once
	release := func() { gateOnce.Do(func() { close(gate) }) }
	defer release()
	target.mu.Lock()
	target.evalGate = gate
	target.evalText = "ok"
	target.mu.Unlock()

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r1","expression":"slow()"}`))
	deadline := time.Now().Add(2 * time.Second)
	for {
		target.mu.Lock()
		n := len(target.evals)
		target.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first eval never started")
		}
		time.Sleep(time.Millisecond)
	}
	// Queue the second while the first is still blocked, then navigate.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r2","expression":"queued()"}`))
	time.Sleep(20 * time.Millisecond)
	target.mu.Lock()
	target.navGen++
	target.mu.Unlock()

	release()
	m1 := readJSON()
	if m1["t"] != "evalResult" || m1["requestId"] != "r1" || m1["level"] != "log" || m1["text"] != "ok" {
		t.Fatalf("first result = %v, want evalResult r1 ok", m1)
	}
	m2 := readJSON()
	text2, _ := m2["text"].(string)
	if m2["t"] != "evalResult" || m2["requestId"] != "r2" || m2["level"] != "error" || !strings.Contains(text2, "Page navigated") {
		t.Fatalf("queued result = %v, want evalResult r2 navigation error", m2)
	}
	target.mu.Lock()
	before := append([]string(nil), target.evals...)
	target.mu.Unlock()
	if len(before) != 1 || before[0] != "slow()" {
		t.Fatalf("evals run = %q, queued() must not reach ConsoleEval after navigation", before)
	}

	// A script submitted after the navigation stamps the new generation and runs.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r3","expression":"after()"}`))
	m3 := readJSON()
	if m3["t"] != "evalResult" || m3["requestId"] != "r3" || m3["level"] != "log" || m3["text"] != "ok" {
		t.Fatalf("post-navigation result = %v, want evalResult r3 ok", m3)
	}
}

// TestCDP_EvalResultFollowsScriptConsoleLogs pins the socket FIFO order once
// both messages are queued (a synthetic console event enqueued during eval
// precedes the evalResult). Real page console rows reach the socket through
// Target.handleConsole's own goroutine and a lossy subscription, so they are
// best-effort and not guaranteed to precede or even arrive with the result.
func TestCDP_EvalResultFollowsScriptConsoleLogs(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant := s.MintGrant("tab:x", "http://example.com")
	conn, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	readJSON := func() map[string]any {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v", rerr)
		}
		var m map[string]any
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("unmarshal %q: %v", data, uerr)
		}
		return m
	}
	if m := readJSON(); m["t"] != "perfState" {
		t.Fatalf("initial message = %v, want perfState", m)
	}
	target := fake.targetFor("tab:x")
	sink := fake.sinkFor("tab:x")
	if target == nil || sink == nil {
		t.Fatal("missing target or sink")
	}
	var once sync.Once
	target.mu.Lock()
	target.evalText = "done"
	target.evalHook = func() {
		once.Do(func() {
			sink.Console(cdp.ConsoleEvent{Level: "log", Args: []string{"from script"}, TS: 7})
		})
	}
	target.mu.Unlock()

	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r1","expression":"x"}`))
	first := readJSON()
	if first["t"] != "console" {
		t.Fatalf("first message = %v, want the script's console log before evalResult", first)
	}
	args, _ := first["args"].([]any)
	if len(args) != 1 || args[0] != "from script" {
		t.Fatalf("console args = %v, want [from script]", first["args"])
	}
	second := readJSON()
	if second["t"] != "evalResult" || second["requestId"] != "r1" || second["text"] != "done" {
		t.Fatalf("second message = %v, want evalResult r1 done", second)
	}
}

// TestCDPSocketEntryBlockingSendWaitsForSpace pins the reliable send path: a
// full shared buffer makes the sender wait rather than drop, a racing frame
// trySend cannot steal the freed slot, and the waiter is served next.
func TestCDPSocketEntryBlockingSendWaitsForSpace(t *testing.T) {
	send := make(chan wsOut, 1)
	entry := &cdpSocketEntry{send: send, done: make(chan struct{})}
	entry.trySend(wsOut{data: []byte("first")})
	if len(send) != 1 {
		t.Fatalf("buffer = %d, want the frame queued", len(send))
	}
	blocked := make(chan bool, 1)
	go func() { blocked <- entry.sendBlocking(wsOut{data: []byte("evalResult")}) }()
	select {
	case ok := <-blocked:
		t.Fatalf("sendBlocking returned %v while the buffer was full", ok)
	case <-time.After(30 * time.Millisecond):
	}
	if first := <-send; string(first.data) != "first" {
		t.Fatalf("first message = %q, want first", first.data)
	}
	// The blocked sender now owns the freed slot; a frame trySend must drop
	// instead of overtaking it.
	entry.trySend(wsOut{data: []byte("frame")})
	select {
	case ok := <-blocked:
		if !ok {
			t.Fatal("sendBlocking returned false after space freed")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked sender never completed")
	}
	if got := <-send; string(got.data) != "evalResult" {
		t.Fatalf("next message = %q, want evalResult", got.data)
	}
	select {
	case extra := <-send:
		t.Fatalf("unexpected extra message %q: frame overtook the blocked sender", extra.data)
	default:
	}
}

// TestCDPSocketEntryBlockingSendWakesOnClose pins teardown of a blocked sender:
// closeDone unblocks it with false and never closes send, so a racing trySend
// cannot panic.
func TestCDPSocketEntryBlockingSendWakesOnClose(t *testing.T) {
	send := make(chan wsOut, 1)
	entry := &cdpSocketEntry{send: send, done: make(chan struct{})}
	send <- wsOut{data: []byte("full")}
	result := make(chan bool, 1)
	go func() { result <- entry.sendBlocking(wsOut{data: []byte("blocked")}) }()
	time.Sleep(20 * time.Millisecond)
	entry.closeDone()
	select {
	case ok := <-result:
		if ok {
			t.Fatal("blocked send reported success after closeDone")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked send did not wake on closeDone")
	}
	// trySend after teardown is a safe drop (send is never closed).
	entry.trySend(wsOut{data: []byte("late")})
	entry.closeDone() // idempotent
}

// TestCDP_SupersedeCancelsBlockedEval pins that a superseding socket waking the
// old writer cancels the old socket's in-flight evaluation instead of leaving
// it blocked until the eval timeout.
func TestCDP_SupersedeCancelsBlockedEval(t *testing.T) {
	s, fake, ts := newBrowseWithFake(t, "http://example.com")
	grant1 := s.MintGrant("tab:x", "http://example.com")
	c1, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant1), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial1: %v", err)
	}
	defer c1.Close()
	_ = c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, rerr := c1.ReadMessage(); rerr != nil { // drain initial perfState
		t.Fatalf("read initial: %v", rerr)
	}
	target := fake.targetFor("tab:x")
	if target == nil {
		t.Fatal("no target")
	}
	gate := make(chan struct{})
	var gateOnce sync.Once
	release := func() { gateOnce.Do(func() { close(gate) }) }
	defer release()
	target.mu.Lock()
	target.evalGate = gate
	target.evalText = "slow"
	target.mu.Unlock()
	_ = c1.WriteMessage(websocket.TextMessage, []byte(`{"t":"eval","requestId":"r1","expression":"slow()"}`))
	deadline := time.Now().Add(2 * time.Second)
	for {
		target.mu.Lock()
		n := len(target.evals)
		target.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("eval did not start")
		}
		time.Sleep(time.Millisecond)
	}

	grant2 := s.MintGrant("tab:x", "http://example.com")
	c2, _, err := (&websocket.Dialer{}).Dial(wsURL(ts, "tab:x", grant2), http.Header{"Origin": []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("dial2: %v", err)
	}
	defer c2.Close()
	_ = c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	sawDetached := false
	for {
		_, data, rerr := c1.ReadMessage()
		if rerr != nil {
			break
		}
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["t"] == "detached" {
			sawDetached = true
		}
	}
	if !sawDetached {
		t.Fatal("old socket never received detached")
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		target.mu.Lock()
		cancelled := target.evalCancelled
		target.mu.Unlock()
		if cancelled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("blocked eval was not cancelled when the socket was superseded")
		}
		time.Sleep(time.Millisecond)
	}
	release()
}
