package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/tool"
)

// gwPort is the port the handler-only tests claim in their Host header. Those
// tests never bind it.
const gwPort = 19999

// ---- fakes and helpers -------------------------------------------------------

type gatewayRequest struct {
	Method           string
	Path             string
	Body             string
	Authorization    string
	APIKey           string
	ContentLength    int64
	TransferEncoding string
}

// gatewayCapture records every request the fake upstream receives.
type gatewayCapture struct {
	mu   sync.Mutex
	reqs []gatewayRequest
}

func (c *gatewayCapture) add(r gatewayRequest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqs = append(c.reqs, r)
}

func (c *gatewayCapture) last(t *testing.T) gatewayRequest {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reqs) == 0 {
		t.Fatal("upstream received no request")
	}
	return c.reqs[len(c.reqs)-1]
}

func (c *gatewayCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reqs)
}

// newGatewayUpstream runs a fake model server on a real loopback port. serve
// may be nil, in which case the upstream answers with a small JSON body.
func newGatewayUpstream(t *testing.T, capture *gatewayCapture, serve http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if capture != nil {
			capture.add(gatewayRequest{
				Method:           r.Method,
				Path:             r.URL.Path,
				Body:             string(body),
				Authorization:    r.Header.Get("Authorization"),
				APIKey:           r.Header.Get("x-api-key"),
				ContentLength:    r.ContentLength,
				TransferEncoding: strings.Join(r.TransferEncoding, ","),
			})
		}
		if serve != nil {
			r.Body = io.NopCloser(strings.NewReader(string(body)))
			serve(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// fakeGatewayManifest is a chat manifest for id that serves as a llama.cpp
// GGUF (ExpectedServeID "<name>.gguf") or as an MLX repo.
func fakeGatewayManifest(id, backend string) discovery.ServerManifest {
	name := strings.TrimPrefix(id, "local/")
	m := discovery.ServerManifest{ModelID: id, Kind: "chat", Backend: backend}
	if backend == discovery.BackendMLX {
		m.MLXRepo = "org/" + name
	} else {
		m.ModelPath = "/models/" + name + ".gguf"
	}
	return m
}

// newGatewayHandler is a Handler whose model seams never spawn a process. The
// gateway is stopped when the test ends.
func newGatewayHandler(t *testing.T) *Handler {
	t.Helper()
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, false }
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { return nil }
	h.localHub.ownsFn = func(string) bool { return false }
	h.localHub.stopFn = func(string) error { return nil }
	h.localGW.manifestFn = func(id string) (discovery.ServerManifest, bool) {
		return fakeGatewayManifest(id, discovery.BackendLlamaCpp), true
	}
	// A port counts as held exactly when the probe the test controls answers
	// for it, so the gateway's decisions follow the test's model state. The
	// busy-server test replaces this with a real dial.
	h.localGW.portHeldFn = func(id string, port int) bool {
		_, ok := h.localHub.probeFn(id, port)
		return ok
	}
	t.Cleanup(h.stopLocalGateway)
	return h
}

// registerGatewayModel registers id in the config and returns its persisted port.
func registerGatewayModel(t *testing.T, id string, maxParallel int) int {
	t.Helper()
	if err := config.SaveLocalModelConfig(id, true, maxParallel, 0); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
	lm, ok, err := config.LocalModelConfigFor(id)
	if err != nil || !ok {
		t.Fatalf("read back %s: ok=%v err=%v", id, ok, err)
	}
	return lm.Port
}

// setGatewayKey stores key as the gateway's credential and removes it at cleanup.
func setGatewayKey(t *testing.T, key string) {
	t.Helper()
	_ = auth.Remove(localGatewayKeyProvider)
	if err := auth.Set(localGatewayKeyProvider, auth.Credential{Kind: auth.KindAPIKey, Key: key}); err != nil {
		t.Fatalf("store gateway key: %v", err)
	}
	t.Cleanup(func() { _ = auth.Remove(localGatewayKeyProvider) })
}

// clearGatewayKey makes sure no key is configured, so inference is open.
func clearGatewayKey(t *testing.T) {
	t.Helper()
	_ = auth.Remove(localGatewayKeyProvider)
	t.Cleanup(func() { _ = auth.Remove(localGatewayKeyProvider) })
}

// serveGateway drives the guarded handler directly. It is safe to call from a
// goroutine, because it never calls t.
func serveGateway(gw http.Handler, port int, method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = fmt.Sprintf("127.0.0.1:%d", port)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	gw.ServeHTTP(w, req)
	return w
}

// freeLoopbackPort returns a loopback port nothing is listening on right now.
func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// startTestGateway enables the gateway on a free port through the settings
// path and returns that port. The listener is real.
func startTestGateway(t *testing.T, h *Handler, maxLoaded int) int {
	t.Helper()
	port := freeLoopbackPort(t)
	if err := config.SaveLocalAPIConfig(config.LocalAPIConfig{Enabled: true, Port: port, MaxLoaded: maxLoaded}); err != nil {
		t.Fatal(err)
	}
	h.applyLocalGateway()
	if s := h.localGW.snapshot(); s.status != localGatewayListening {
		t.Fatalf("gateway status = %q (%s), want listening", s.status, s.errMsg)
	}
	return port
}

func gatewayWaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func dialLoopbackOK(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func localServerMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/local/server", h.handleLocalServerGet)
	mux.HandleFunc("PUT /api/local/server", h.handleLocalServerPut)
	mux.HandleFunc("POST /api/local/server/key", h.handleLocalServerKeyCreate)
	mux.HandleFunc("DELETE /api/local/server/key", h.handleLocalServerKeyDelete)
	return mux
}

// ---- guard ------------------------------------------------------------------

func TestLocalGatewayGuardRejectsForeignHost(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	gw := h.localGatewayHandler(gwPort)
	for _, host := range []string{"evil.example:19999", "127.0.0.1", "127.0.0.1:19998", "[::1]:19999", ""} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Host = host
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("Host %q: status %d, want 403", host, w.Code)
		}
	}
	for _, host := range []string{"127.0.0.1:19999", "localhost:19999"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Host = host
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("Host %q: status %d, want 200", host, w.Code)
		}
	}
}

func TestLocalGatewayGuardRefusesBrowserRequestsAndCORS(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	gw := h.localGatewayHandler(gwPort)

	w := serveGateway(gw, gwPort, http.MethodGet, "/v1/models", map[string]string{"Origin": "https://evil.example"}, "")
	if w.Code != http.StatusForbidden {
		t.Errorf("GET with Origin: status %d, want 403", w.Code)
	}
	w = serveGateway(gw, gwPort, http.MethodPost, "/v1/chat/completions", map[string]string{"Origin": "null"}, `{"model":"x"}`)
	if w.Code != http.StatusForbidden {
		t.Errorf("POST with Origin: status %d, want 403", w.Code)
	}
	options := serveGateway(gw, gwPort, http.MethodOptions, "/v1/chat/completions", nil, "")
	if options.Code != http.StatusForbidden {
		t.Errorf("OPTIONS: status %d, want 403", options.Code)
	}
	for _, res := range []*httptest.ResponseRecorder{w, options} {
		for k := range res.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("CORS header %q sent", k)
			}
		}
	}
}

func TestLocalGatewayKeyGuardAndNoKeyUpstream(t *testing.T) {
	h := newGatewayHandler(t)
	var capture gatewayCapture
	up := newGatewayUpstream(t, &capture, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	port := registerGatewayModel(t, "local/alpha", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	setGatewayKey(t, "ocl_secret")
	gw := h.localGatewayHandler(port)
	const body = `{"model":"alpha","messages":[]}`

	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"no credential", nil, http.StatusUnauthorized},
		{"wrong bearer", map[string]string{"Authorization": "Bearer ocl_nope"}, http.StatusUnauthorized},
		{"wrong x-api-key", map[string]string{"x-api-key": "ocl_nope"}, http.StatusUnauthorized},
		{"bearer", map[string]string{"Authorization": "Bearer ocl_secret"}, http.StatusOK},
		{"lowercase bearer scheme", map[string]string{"Authorization": "bearer ocl_secret"}, http.StatusOK},
		{"x-api-key", map[string]string{"x-api-key": "ocl_secret"}, http.StatusOK},
	}
	for _, tc := range cases {
		w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", tc.headers, body)
		if w.Code != tc.want {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, w.Code, tc.want, w.Body.String())
		}
	}
	// A key-less GET is refused too: the guard covers every route.
	if w := serveGateway(gw, port, http.MethodGet, "/v1/models", nil, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("GET /v1/models without key: status %d, want 401", w.Code)
	}
	if capture.count() != 3 {
		t.Fatalf("upstream saw %d requests, want 3 (the three authorized ones)", capture.count())
	}
	for i := 0; i < capture.count(); i++ {
		capture.mu.Lock()
		got := capture.reqs[i]
		capture.mu.Unlock()
		if got.Authorization != "" || got.APIKey != "" || strings.Contains(got.Body, "ocl_secret") {
			t.Errorf("upstream request %d carried a credential: auth=%q x-api-key=%q", i, got.Authorization, got.APIKey)
		}
	}
}

func TestLocalGatewayUnauthorizedUsesEnvelopeForPath(t *testing.T) {
	h := newGatewayHandler(t)
	setGatewayKey(t, "ocl_secret")
	gw := h.localGatewayHandler(gwPort)

	w := serveGateway(gw, gwPort, http.MethodPost, "/v1/messages", nil, `{"model":"x"}`)
	var anthropic struct {
		Type  string `json:"type"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeGatewayJSON(t, w, &anthropic)
	if w.Code != http.StatusUnauthorized || anthropic.Type != "error" || anthropic.Error.Message == "" {
		t.Fatalf("/v1/messages 401 = %d %s, want Anthropic envelope", w.Code, w.Body.String())
	}
	w = serveGateway(gw, gwPort, http.MethodPost, "/v1/chat/completions", nil, `{"model":"x"}`)
	var openai struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	decodeGatewayJSON(t, w, &openai)
	if w.Code != http.StatusUnauthorized || openai.Error.Message == "" || openai.Error.Type == "" {
		t.Fatalf("/v1/chat/completions 401 = %d %s, want OpenAI envelope", w.Code, w.Body.String())
	}
}

func decodeGatewayJSON(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

// ---- models list -------------------------------------------------------------

func TestLocalGatewayModelsListShapeAndSort(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	h.localGW.manifestFn = func(id string) (discovery.ServerManifest, bool) {
		if id == "local/nomanifest" {
			return discovery.ServerManifest{}, false
		}
		return fakeGatewayManifest(id, discovery.BackendLlamaCpp), true
	}
	port := registerGatewayModel(t, "local/zeta", 1)
	registerGatewayModel(t, "local/alpha", 1)
	registerGatewayModel(t, "local/nomanifest", 1)
	gw := h.localGatewayHandler(port)

	w := serveGateway(gw, port, http.MethodGet, "/v1/models", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/models = %d %s", w.Code, w.Body.String())
	}
	var list struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	decodeGatewayJSON(t, w, &list)
	if list.Object != "list" || len(list.Data) != 2 {
		t.Fatalf("list = %+v, want object list with two models", list)
	}
	if list.Data[0].ID != "alpha" || list.Data[1].ID != "zeta" {
		t.Fatalf("ids = %q, %q; want alpha then zeta (no local/ prefix, sorted)", list.Data[0].ID, list.Data[1].ID)
	}
	for _, m := range list.Data {
		if m.Object != "model" || m.OwnedBy != "ocode" {
			t.Errorf("entry %+v, want object model owned_by ocode", m)
		}
	}
}

// ---- proxy -------------------------------------------------------------------

func TestLocalGatewayChatRewritesModelAndKeepsBody(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	var capture gatewayCapture
	up := newGatewayUpstream(t, &capture, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	port := registerGatewayModel(t, "local/alpha", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	gw := h.localGatewayHandler(port)

	for _, model := range []string{"local/alpha", "alpha"} {
		body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}],"temperature":0.5,"stream":false}`, model)
		w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, body)
		if w.Code != http.StatusOK {
			t.Fatalf("model %q: status %d %s", model, w.Code, w.Body.String())
		}
		got := capture.last(t)
		if got.Path != "/v1/chat/completions" {
			t.Errorf("upstream path %q", got.Path)
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(got.Body), &sent); err != nil {
			t.Fatalf("upstream body %q: %v", got.Body, err)
		}
		if sent["model"] != "alpha.gguf" {
			t.Errorf("upstream model = %v, want alpha.gguf (ExpectedServeID)", sent["model"])
		}
		if sent["temperature"] != 0.5 || sent["stream"] != false {
			t.Errorf("body fields not preserved: %v", sent)
		}
		msgs, _ := sent["messages"].([]any)
		if len(msgs) != 1 {
			t.Errorf("messages not preserved: %v", sent["messages"])
		}
	}
}

func TestLocalGatewayStreamsWithoutBuffering(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(closeRelease)

	up := newGatewayUpstream(t, nil, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		_, _ = fmt.Fprint(w, "data: two\n\n")
	})
	h.localGW.upstreamURL = func(int) string { return up }
	registerGatewayModel(t, "local/alpha", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	port := startTestGateway(t, h, 3)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port), "application/json", strings.NewReader(`{"model":"alpha","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(resp.Body).ReadString('\n')
		first <- line
	}()
	select {
	case line := <-first:
		if line != "data: one\n" {
			t.Fatalf("first chunk = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first chunk was not flushed while the upstream was still streaming")
	}
	closeRelease()
}

func TestLocalGatewayUnknownModelIs404InEachEnvelope(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	port := registerGatewayModel(t, "local/alpha", 1)
	gw := h.localGatewayHandler(port)

	w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, `{"model":"nope"}`)
	var openai struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	decodeGatewayJSON(t, w, &openai)
	if w.Code != http.StatusNotFound || openai.Error.Code != "model_not_found" || openai.Error.Message == "" {
		t.Fatalf("chat unknown model = %d %s, want OpenAI 404 envelope", w.Code, w.Body.String())
	}

	w = serveGateway(gw, port, http.MethodPost, "/v1/messages", nil, `{"model":"nope"}`)
	var anthropic struct {
		Type  string `json:"type"`
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	decodeGatewayJSON(t, w, &anthropic)
	if w.Code != http.StatusNotFound || anthropic.Type != "error" || anthropic.Error.Type != "not_found_error" {
		t.Fatalf("messages unknown model = %d %s, want Anthropic 404 envelope", w.Code, w.Body.String())
	}

	if w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, `{"messages":[]}`); w.Code != http.StatusBadRequest {
		t.Errorf("missing model: status %d, want 400", w.Code)
	}
	if w := serveGateway(gw, port, http.MethodGet, "/v1/chat/completions", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("wrong method: status %d, want 404", w.Code)
	}
}

func TestLocalGatewayMLXRefusesNonChatRoutes(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	var capture gatewayCapture
	up := newGatewayUpstream(t, &capture, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	h.localGW.manifestFn = func(id string) (discovery.ServerManifest, bool) {
		if id == "local/mlxm" {
			return fakeGatewayManifest(id, discovery.BackendMLX), true
		}
		return fakeGatewayManifest(id, discovery.BackendLlamaCpp), true
	}
	port := registerGatewayModel(t, "local/mlxm", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	gw := h.localGatewayHandler(port)

	w := serveGateway(gw, port, http.MethodPost, "/v1/responses", nil, `{"model":"mlxm"}`)
	if w.Code != http.StatusNotImplemented {
		t.Errorf("/v1/responses on MLX: status %d, want 501", w.Code)
	}
	w = serveGateway(gw, port, http.MethodPost, "/v1/messages", nil, `{"model":"mlxm"}`)
	if w.Code != http.StatusNotImplemented || !strings.Contains(w.Body.String(), `"type":"error"`) {
		t.Errorf("/v1/messages on MLX: status %d %s, want 501 Anthropic envelope", w.Code, w.Body.String())
	}
	w = serveGateway(gw, port, http.MethodPost, "/v1/messages/count_tokens", nil, `{"model":"mlxm"}`)
	if w.Code != http.StatusNotImplemented {
		t.Errorf("count_tokens on MLX: status %d, want 501", w.Code)
	}
	if capture.count() != 0 {
		t.Fatalf("a refused MLX route reached the upstream %d times", capture.count())
	}
	w = serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, `{"model":"mlxm"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("/v1/chat/completions on MLX: status %d %s, want 200", w.Code, w.Body.String())
	}
	if got := capture.last(t); !strings.Contains(got.Body, `"model":"org/mlxm"`) {
		t.Errorf("MLX upstream body %s, want model org/mlxm", got.Body)
	}
}

func TestLocalGatewayBusyModelIsProxiedNotRestarted(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	var capture gatewayCapture
	up := newGatewayUpstream(t, &capture, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	// Use the real dial, not the probe mirror: the server holds its port but
	// does not answer the probe, the way a single-threaded server does mid-generation.
	h.localGW.portHeldFn = nil
	port := registerGatewayModel(t, "local/busy", 1)
	busy, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Skipf("model port %d is in use on this machine: %v", port, err)
	}
	defer busy.Close()
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, false }
	var starts atomic.Int32
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error {
		starts.Add(1)
		return nil
	}
	gw := h.localGatewayHandler(gwPort)

	w := serveGateway(gw, gwPort, http.MethodPost, "/v1/chat/completions", nil, `{"model":"busy"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("busy model: status %d %s, want the request proxied (200)", w.Code, w.Body.String())
	}
	if starts.Load() != 0 {
		t.Fatalf("a request over a listening model port started the model %d time(s); that would reclaim a busy server", starts.Load())
	}
	if capture.count() != 1 {
		t.Fatalf("upstream saw %d requests, want 1", capture.count())
	}
}

func TestLocalGatewayChunkedRequestIsForwardedWithLength(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	var capture gatewayCapture
	up := newGatewayUpstream(t, &capture, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	port := registerGatewayModel(t, "local/alpha", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	gw := h.localGatewayHandler(port)

	const body = `{"model":"alpha","messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Host = fmt.Sprintf("127.0.0.1:%d", port)
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	w := httptest.NewRecorder()
	gw.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("chunked request: status %d %s", w.Code, w.Body.String())
	}
	got := capture.last(t)
	if got.TransferEncoding != "" || got.ContentLength <= 0 {
		t.Fatalf("upstream got transfer-encoding %q and content-length %d; want a Content-Length body (mlx_lm reads only Content-Length)", got.TransferEncoding, got.ContentLength)
	}
}

func TestLocalGatewayColdModelStartsOnce(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	up := newGatewayUpstream(t, nil, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	registerGatewayModel(t, "local/cold", 1)
	livePort := startTestGateway(t, h, 3)
	gw := h.localGatewayHandler(livePort)

	var starts atomic.Int32
	var started atomic.Bool
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(closeRelease)
	h.localHub.startFn = func(_ *tool.ProcessRegistry, id string, _, _ int) error {
		starts.Add(1)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		started.Store(true)
		return nil
	}
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) {
		return discovery.InstanceInfo{}, started.Load()
	}

	const n = 6
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = serveGateway(gw, livePort, http.MethodPost, "/v1/chat/completions", nil, `{"model":"cold"}`).Code
		}(i)
	}
	gatewayWaitFor(t, "the first request to claim the start", func() bool { return h.localStartingNow("local/cold") })
	time.Sleep(300 * time.Millisecond)
	closeRelease()
	wg.Wait()

	for i, code := range codes {
		if code != http.StatusOK {
			t.Errorf("request %d: status %d, want 200", i, code)
		}
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("start ran %d times for %d concurrent requests, want exactly 1", got, n)
	}
}

func TestLocalGatewayMaxLoadedRefusesWithoutStarting(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	up := newGatewayUpstream(t, nil, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	registerGatewayModel(t, "local/alpha", 1)
	registerGatewayModel(t, "local/beta", 1)
	h.localHub.probeFn = func(id string, _ int) (discovery.InstanceInfo, bool) {
		return discovery.InstanceInfo{}, id == "local/alpha"
	}
	var starts atomic.Int32
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error {
		starts.Add(1)
		return nil
	}
	livePort := startTestGateway(t, h, 1)
	gw := h.localGatewayHandler(livePort)

	w := serveGateway(gw, livePort, http.MethodPost, "/v1/chat/completions", nil, `{"model":"beta"}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503 (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "max_loaded") || !strings.Contains(w.Body.String(), "alpha") {
		t.Errorf("503 message %s should name the limit and the loaded model", w.Body.String())
	}
	if starts.Load() != 0 {
		t.Fatalf("a request over the cap started %d model(s)", starts.Load())
	}
	if h.localStartingNow("local/beta") {
		t.Error("refused request left a start claim behind")
	}
}

// Two cold requests for different models race for the one free slot
// (max_loaded 1). The first must take the slot and the second must be refused,
// because the first is counted. Before the cap check and the claim shared a
// lock, each request claimed its start before counting, so each counted the
// other and both were refused although a slot was free.
func TestLocalGatewayConcurrentColdStartsShareOneFreeSlot(t *testing.T) {
	h := newGatewayHandler(t)
	// parked is registered, so a cold request's loaded count probes it. The test
	// holds that probe open, which keeps the first request inside its count while
	// the second arrives.
	registerGatewayModel(t, "local/parked", 1)
	entered := make(chan struct{})
	var enterOnce sync.Once
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(closeRelease)

	var started sync.Map
	h.localHub.probeFn = func(id string, _ int) (discovery.InstanceInfo, bool) {
		if id == "local/parked" {
			enterOnce.Do(func() { close(entered) })
			<-release
			return discovery.InstanceInfo{}, false
		}
		_, ok := started.Load(id)
		return discovery.InstanceInfo{}, ok
	}
	var starts atomic.Int32
	h.localHub.startFn = func(_ *tool.ProcessRegistry, id string, _, _ int) error {
		starts.Add(1)
		started.Store(id, true)
		return nil
	}

	type outcome struct {
		status int
		err    error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	alphaCh := make(chan outcome, 1)
	betaCh := make(chan outcome, 1)
	go func() {
		s, err := h.ensureLocalGatewayModel(ctx, "local/alpha", 11500, 1)
		alphaCh <- outcome{s, err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first request never reached its loaded-model count")
	}
	go func() {
		s, err := h.ensureLocalGatewayModel(ctx, "local/beta", 11501, 1)
		betaCh <- outcome{s, err}
	}()
	// Give the second request time to reach the cap check. Its outcome must not
	// depend on this pause: it either waits for the first request's admission or
	// sees the first request counted.
	time.Sleep(200 * time.Millisecond)
	closeRelease()

	alpha := <-alphaCh
	beta := <-betaCh
	if alpha.err != nil || alpha.status != 0 {
		t.Fatalf("first request: status %d err %v, want admitted (0, nil)", alpha.status, alpha.err)
	}
	if beta.status != http.StatusServiceUnavailable || beta.err == nil || !strings.Contains(beta.err.Error(), "max_loaded") {
		t.Fatalf("second request: status %d err %v, want 503 naming max_loaded", beta.status, beta.err)
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("starts = %d, want exactly 1 (the admitted model)", got)
	}
	if h.localStartingNow("local/beta") {
		t.Error("refused request left a start claim behind")
	}
}

func TestLocalGatewayUpstreamDownIs502(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	h.localGW.upstreamURL = func(int) string { return deadURL }
	port := registerGatewayModel(t, "local/alpha", 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	gw := h.localGatewayHandler(port)

	w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, `{"model":"alpha"}`)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status %d, want 502", w.Code)
	}
	var openai struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	decodeGatewayJSON(t, w, &openai)
	if openai.Error.Type == "" {
		t.Errorf("502 body %s is not an OpenAI error envelope", w.Body.String())
	}
}

func TestLocalGatewayRemovingModelIs409(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	port := registerGatewayModel(t, "local/alpha", 1)
	h.localHub.removing = map[string]bool{"local/alpha": true}
	gw := h.localGatewayHandler(port)

	w := serveGateway(gw, port, http.MethodPost, "/v1/chat/completions", nil, `{"model":"alpha"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", w.Code)
	}
}

// ---- lifecycle ---------------------------------------------------------------

func TestLocalGatewayLifecycle(t *testing.T) {
	h := newGatewayHandler(t)
	p1 := freeLoopbackPort(t)
	p2 := freeLoopbackPort(t)
	apply := func(enabled bool, port int) {
		t.Helper()
		if err := config.SaveLocalAPIConfig(config.LocalAPIConfig{Enabled: enabled, Port: port, MaxLoaded: 3}); err != nil {
			t.Fatal(err)
		}
		h.applyLocalGateway()
	}

	apply(true, p1)
	if s := h.localGW.snapshot(); s.status != localGatewayListening || !dialLoopbackOK(p1) {
		t.Fatalf("enable: status %q, dial ok %v; want listening on %d", s.status, dialLoopbackOK(p1), p1)
	}

	apply(false, p1)
	if s := h.localGW.snapshot(); s.status != localGatewayStopped || dialLoopbackOK(p1) {
		t.Fatalf("disable: status %q, port still answering %v; want stopped and released", s.status, dialLoopbackOK(p1))
	}

	apply(true, p1)
	if s := h.localGW.snapshot(); s.status != localGatewayListening || !dialLoopbackOK(p1) {
		t.Fatalf("re-enable on the same port: status %q", s.status)
	}

	apply(true, p2)
	if s := h.localGW.snapshot(); s.status != localGatewayListening || !dialLoopbackOK(p2) || dialLoopbackOK(p1) {
		t.Fatalf("port change: status %q, new port %v, old port %v; want rebound to %d only", s.status, dialLoopbackOK(p2), dialLoopbackOK(p1), p2)
	}

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	p3 := taken.Addr().(*net.TCPAddr).Port
	apply(true, p3)
	s := h.localGW.snapshot()
	if s.status != localGatewayPortInUse || !strings.Contains(s.errMsg, "already in use") {
		t.Fatalf("taken port: status %q err %q, want port_in_use", s.status, s.errMsg)
	}
	cfg, err := config.LoadLocalAPIConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != p3 {
		t.Fatalf("taken port moved the saved port to %d, want %d kept", cfg.Port, p3)
	}
	if dialLoopbackOK(p2) {
		t.Error("the previous listener was not released when the bind failed")
	}

	apply(true, p2)
	if s := h.localGW.snapshot(); s.status != localGatewayListening {
		t.Fatalf("recovery after the port freed: status %q (%s)", s.status, s.errMsg)
	}
}

// ---- settings routes ---------------------------------------------------------

func TestLocalGatewaySettingsRoutes(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	mux := localServerMux(h)
	port := freeLoopbackPort(t)
	t.Cleanup(h.stopLocalGateway)

	for name, body := range map[string]map[string]any{
		"port below range": {"enabled": true, "port": 80, "max_loaded": 3},
		"port zero":        {"enabled": true, "port": 0, "max_loaded": 3},
		"max_loaded zero":  {"enabled": true, "port": port, "max_loaded": 0},
		"max_loaded high":  {"enabled": true, "port": port, "max_loaded": 17},
	} {
		if w := doLocalHub(t, mux, http.MethodPut, "/api/local/server", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: PUT status %d, want 400 (%s)", name, w.Code, w.Body.String())
		}
	}

	w := doLocalHub(t, mux, http.MethodPut, "/api/local/server", map[string]any{"enabled": true, "port": port, "max_loaded": 2})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body.String())
	}
	var view localServerView
	decodeLocalHub(t, w, &view)
	if !view.Enabled || view.Port != port || view.MaxLoaded != 2 || view.Status != localGatewayListening || view.APIKeySet {
		t.Fatalf("PUT view = %+v", view)
	}
	if view.BaseURL != fmt.Sprintf("http://127.0.0.1:%d", port) {
		t.Errorf("base_url = %q", view.BaseURL)
	}

	w = doLocalHub(t, mux, http.MethodPost, "/api/local/server/key", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("POST key = %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("POST key Cache-Control = %q, want no-store", w.Header().Get("Cache-Control"))
	}
	var created struct {
		APIKey string `json:"api_key"`
	}
	decodeLocalHub(t, w, &created)
	if !strings.HasPrefix(created.APIKey, "ocl_") || len(created.APIKey) != len("ocl_")+64 {
		t.Fatalf("key = %q, want ocl_ plus 64 hex characters", created.APIKey)
	}

	w = doLocalHub(t, mux, http.MethodGet, "/api/local/server", nil)
	if strings.Contains(w.Body.String(), created.APIKey) {
		t.Fatal("GET /api/local/server returned the key")
	}
	decodeLocalHub(t, w, &view)
	if !view.APIKeySet {
		t.Fatal("api_key_set = false after creating a key")
	}

	base := fmt.Sprintf("http://127.0.0.1:%d/v1/models", port)
	if resp, err := http.Get(base); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("live gateway without key: %d, want 401", resp.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, base, nil)
	req.Header.Set("Authorization", "Bearer "+created.APIKey)
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("live gateway with the key: %d, want 200", resp.StatusCode)
		}
	}

	if w := doLocalHub(t, mux, http.MethodDelete, "/api/local/server/key", nil); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE key = %d", w.Code)
	}
	w = doLocalHub(t, mux, http.MethodGet, "/api/local/server", nil)
	decodeLocalHub(t, w, &view)
	if view.APIKeySet {
		t.Fatal("api_key_set = true after deleting the key")
	}
}

// Two cold models, max_loaded=1. The first request holds its admission open
// inside its cap count, under admitMu and before its start claim, at the probe
// of the other model. A second request that arrives now must not claim a start,
// because the count and the claim are one serialized step under admitMu. Without
// that, the second request claims and counts while the first is undecided, so
// both can see each other as loaded and both get 503. With it, the first is
// admitted and the second is refused, naming the first.
func TestLocalGatewayConcurrentColdStartsAdmitOneUnderCap(t *testing.T) {
	h := newGatewayHandler(t)
	clearGatewayKey(t)
	up := newGatewayUpstream(t, nil, nil)
	h.localGW.upstreamURL = func(int) string { return up }
	registerGatewayModel(t, "local/alpha", 1)
	registerGatewayModel(t, "local/beta", 1)
	livePort := startTestGateway(t, h, 1)
	gw := h.localGatewayHandler(livePort)

	var readyMu sync.Mutex
	ready := map[string]bool{}
	var starts atomic.Int32
	h.localHub.startFn = func(_ *tool.ProcessRegistry, id string, _, _ int) error {
		starts.Add(1)
		readyMu.Lock()
		ready[id] = true
		readyMu.Unlock()
		return nil
	}
	alphaDeciding := make(chan struct{})
	releaseAlpha := make(chan struct{})
	var holdOnce sync.Once
	h.localHub.probeFn = func(id string, _ int) (discovery.InstanceInfo, bool) {
		// The undecided window is alpha's cap count, under admitMu and before alpha
		// takes its start claim: the count probes beta here. Hold that first probe of
		// beta so the test can send beta while alpha is undecided. Every other call,
		// and every later probe of beta, returns the ready map.
		if id == "local/beta" {
			holdOnce.Do(func() {
				close(alphaDeciding)
				select {
				case <-releaseAlpha:
				case <-time.After(5 * time.Second):
				}
			})
		}
		readyMu.Lock()
		defer readyMu.Unlock()
		return discovery.InstanceInfo{}, ready[id]
	}
	// Keep the port check deterministic: no real dial, and no port is held.
	h.localGW.portHeldFn = func(string, int) bool { return false }

	codes := make([]int, 2)
	bodies := make([]string, 2)
	var wg sync.WaitGroup
	send := func(i int, name string) {
		defer wg.Done()
		w := serveGateway(gw, livePort, http.MethodPost, "/v1/chat/completions", nil, `{"model":"`+name+`"}`)
		codes[i], bodies[i] = w.Code, w.Body.String()
	}
	wg.Add(1)
	go send(0, "alpha")
	select {
	case <-alphaDeciding:
	case <-time.After(5 * time.Second):
		t.Fatal("alpha's cap count never probed beta under admitMu")
	}
	wg.Add(1)
	go send(1, "beta")
	time.Sleep(300 * time.Millisecond)
	if h.localStartingNow("local/beta") {
		t.Error("beta claimed a start while alpha's admission was undecided; the cap check and the claim are not one step")
	}
	close(releaseAlpha)
	wg.Wait()

	if codes[0] != http.StatusOK {
		t.Fatalf("alpha (earlier claimant) status %d, want 200: %s", codes[0], bodies[0])
	}
	if codes[1] != http.StatusServiceUnavailable {
		t.Fatalf("beta status %d, want 503 with max_loaded=1: %s", codes[1], bodies[1])
	}
	if !strings.Contains(bodies[1], "max_loaded") || !strings.Contains(bodies[1], "alpha") {
		t.Errorf("beta's 503 %s should name the limit and alpha", bodies[1])
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("starts = %d, want exactly 1", got)
	}
}

// ---- idle unload --------------------------------------------------------------

// TestLocalGatewayIdleUnloadDecision pins the pure clock decision: a model the
// gateway started is due once its clock is at least localGatewayIdleUnload old
// (the threshold is inclusive); a model served recently is not due; and a model
// started elsewhere is simply absent from the map, so it can never be a
// candidate.
func TestLocalGatewayIdleUnloadDecision(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	started := map[string]time.Time{
		"local/idle":  now.Add(-16 * time.Minute),       // past the threshold
		"local/exact": now.Add(-localGatewayIdleUnload), // exactly at it: due
		"local/fresh": now.Add(-14 * time.Minute),       // under it: not due
	}
	got := idleUnloadDue(started, now)
	want := []string{"local/exact", "local/idle"}
	if !slices.Equal(got, want) {
		t.Fatalf("idleUnloadDue = %v, want %v", got, want)
	}
	// A model started elsewhere is never in the map, so it is never a candidate.
	if slices.Contains(got, "local/foreign") {
		t.Error("a model the gateway did not start became a candidate")
	}
	if got := idleUnloadDue(nil, now); len(got) != 0 {
		t.Errorf("nil map: got %v, want no candidates", got)
	}
}

// TestLocalGatewayIdleUnloadClaim pins the re-check and claim that gate the
// unload: an idle gateway-started model is claimed once and unmarked, while a
// model with a request in flight, a model whose clock a request just reset, or
// a model the gateway never started is refused.
func TestLocalGatewayIdleUnloadClaim(t *testing.T) {
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	g := &localGateway{}
	g.nowFn = func() time.Time { return base }

	g.markLocalGatewayStart("local/idle") // idle + gateway-started -> claimable
	g.markLocalGatewayStart("local/busy") // a request is in flight -> refused
	g.beginLocalGatewayRequest("local/busy")
	g.markLocalGatewayStart("local/fresh") // a request will end, resetting the clock

	// Age the clock past the threshold, then let "fresh"'s request end so its
	// clock resets to the current time.
	g.nowFn = func() time.Time { return base.Add(16 * time.Minute) }
	g.endLocalGatewayRequest("local/fresh")

	if !g.claimIdleUnload("local/idle") {
		t.Error("an idle gateway-started model was not claimed")
	}
	if g.claimIdleUnload("local/idle") {
		t.Error("a claimed mark was claimed twice")
	}
	if g.claimIdleUnload("local/busy") {
		t.Error("a model with a request in flight was claimed")
	}
	if g.claimIdleUnload("local/fresh") {
		t.Error("a model whose clock a request just reset was claimed")
	}
	// "local/foreign" was never marked (started elsewhere): never claimable.
	if g.claimIdleUnload("local/foreign") {
		t.Error("a model the gateway never started was claimed")
	}
}

// TestLocalGatewayIdleUnloadSweep drives the full sweep through the Handler's
// seams: a gateway-started model that has gone idle is stopped and unmarked, a
// model the gateway never started is never touched (even when asked directly),
// and a model with a request in flight is left loaded.
func TestLocalGatewayIdleUnloadSweep(t *testing.T) {
	h := newGatewayHandler(t)
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	h.localGW.nowFn = func() time.Time { return base }

	// Each model's server is up until it is stopped. The sweep below is
	// synchronous, so these maps need no lock.
	loaded := map[string]bool{"local/idle": true, "local/foreign": true, "local/busy": true}
	var stopped []string
	h.localHub.probeFn = func(id string, _ int) (discovery.InstanceInfo, bool) {
		return discovery.InstanceInfo{}, loaded[id]
	}
	h.localHub.ownsFn = func(string) bool { return true }
	h.localHub.stopFn = func(id string) error {
		stopped = append(stopped, id)
		loaded[id] = false
		return nil
	}
	// portHeldFn mirrors probeFn in newGatewayHandler.

	registerGatewayModel(t, "local/idle", 1)
	registerGatewayModel(t, "local/foreign", 1)
	registerGatewayModel(t, "local/busy", 1)

	// The gateway started "idle" and "busy"; "foreign" was started elsewhere
	// and is never marked.
	h.localGW.markLocalGatewayStart("local/idle")
	h.localGW.markLocalGatewayStart("local/busy")
	h.localGW.beginLocalGatewayRequest("local/busy") // a request is in flight

	// Age the clocks past the idle threshold, then sweep.
	h.localGW.nowFn = func() time.Time { return base.Add(16 * time.Minute) }
	h.sweepIdleLocalModels()

	if !slices.Contains(stopped, "local/idle") {
		t.Errorf("the idle gateway-started model was not stopped; stopped=%v", stopped)
	}
	if slices.Contains(stopped, "local/busy") {
		t.Errorf("a model with a request in flight was stopped; stopped=%v", stopped)
	}
	// Even asked directly, a model the gateway never started is refused.
	h.unloadIdleLocalModel("local/foreign")
	if slices.Contains(stopped, "local/foreign") {
		t.Errorf("a model the gateway never started was stopped; stopped=%v", stopped)
	}
	// "idle" was unmarked after being stopped; "busy" keeps its mark (refused).
	h.localGW.idleMu.Lock()
	_, idleMarked := h.localGW.gatewayStarted["local/idle"]
	_, busyMarked := h.localGW.gatewayStarted["local/busy"]
	h.localGW.idleMu.Unlock()
	if idleMarked {
		t.Error("an unloaded model kept its mark")
	}
	if !busyMarked {
		t.Error("a refused (in-flight) model lost its mark")
	}
}

// TestLocalGatewayIdleUnloadChatUse pins that a chat session's LLM requests keep
// a gateway-started model claimed. A chat talks to the model port directly, so
// the gateway never sees it; the request is read from the process-wide
// discovery registry instead. A request in flight, or one that just ended, is
// not idle; once a full window passes with no use the model is claimable.
func TestLocalGatewayIdleUnloadChatUse(t *testing.T) {
	const id = "local/chat-use-probe"
	now := time.Now()
	g := &localGateway{}
	g.nowFn = func() time.Time { return now.Add(-16 * time.Minute) }
	g.markLocalGatewayStart(id) // the gateway's own clock is 16 minutes old
	g.nowFn = func() time.Time { return now }

	end := discovery.BeginModelUse(id) // a chat request starts
	if g.claimIdleUnload(id) {
		t.Error("a model with a chat request in flight was claimed")
	}
	end() // the chat request ends and refreshes the clock
	if g.claimIdleUnload(id) {
		t.Error("a model a chat request just used was claimed")
	}
	g.nowFn = func() time.Time { return now.Add(16 * time.Minute) }
	if !g.claimIdleUnload(id) {
		t.Error("a model idle for a full window after its chat use was not claimed")
	}
}

// TestLocalGatewayIdleUnloadRestoresFailedStop pins that an idle unload whose
// stop fails gives the mark back, so a later sweep retries the stop instead of
// forgetting a model that is still running.
func TestLocalGatewayIdleUnloadRestoresFailedStop(t *testing.T) {
	h := newGatewayHandler(t)
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	const id = "local/stuck"
	registerGatewayModel(t, id, 1)
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	h.localHub.ownsFn = func(string) bool { return true }
	attempts := 0
	h.localHub.stopFn = func(string) error {
		attempts++
		return fmt.Errorf("process did not exit")
	}

	h.localGW.nowFn = func() time.Time { return base }
	h.localGW.markLocalGatewayStart(id)
	h.localGW.nowFn = func() time.Time { return base.Add(16 * time.Minute) }
	h.sweepIdleLocalModels()
	if attempts != 1 {
		t.Fatalf("first sweep: stop attempts = %d, want 1", attempts)
	}
	h.localGW.idleMu.Lock()
	_, marked := h.localGW.gatewayStarted[id]
	h.localGW.idleMu.Unlock()
	if !marked {
		t.Fatal("a failed stop dropped the mark; the model would never be retried")
	}

	// The restored clock makes the model due again one idle window later.
	h.localGW.nowFn = func() time.Time { return base.Add(32 * time.Minute) }
	h.sweepIdleLocalModels()
	if attempts != 2 {
		t.Errorf("second sweep: stop attempts = %d, want 2 (the failed stop was not retried)", attempts)
	}
}
