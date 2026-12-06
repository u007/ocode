package server

// Local compatible-API gateway: an OpenAI- and Anthropic-compatible HTTP
// listener bound to 127.0.0.1 that routes requests to this machine's
// registered local chat models (the model hub lives in handler_localhub.go).
//
// It is its own http.Server, never mounted on the main mux, so the main
// server's auth and CORS wrappers do not apply. The guard in
// localGatewayHandler is its whole perimeter.
//
// Locking: applyMu serialises applyLocalGateway (settings read, bind, shutdown)
// and no request path takes it. mu guards the status fields and is held only to
// read or set them. Neither is held across a model start, a probe or a proxied
// request, and h.mu and the hub mutexes are never held across that work.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/discovery"
)

const (
	localGatewayBodyLimit   = 32 << 20
	localGatewayStopTimeout = 2 * time.Second
	localGatewayWaitPoll    = 200 * time.Millisecond
	localGatewayDialTimeout = 15 * time.Second
	// localGatewayPortDialTimeout bounds the "is something listening" dial. A
	// loopback connect answers in microseconds, so this only ever matters when
	// the port is firewalled.
	localGatewayPortDialTimeout = 500 * time.Millisecond
	// localGatewayHeaderTimeout matches the agent's llmRequestTimeout. A
	// non-streaming completion sends no response headers until generation ends,
	// so a short header timeout would fail every long non-streamed reply.
	localGatewayHeaderTimeout = 5 * time.Minute
	localGatewayIdleTimeout   = 90 * time.Second

	localGatewayKeyProvider = "local-api"
	localGatewayKeyPrefix   = "ocl_"
	localGatewayModelPrefix = "local/"

	localGatewayStopped    = "stopped"
	localGatewayListening  = "listening"
	localGatewayPortInUse  = "port_in_use"
	localGatewayErrStatus  = "error"
	localGatewayMessagesAt = "/v1/messages"
)

// localGateway is the gateway state the Handler owns. The zero value is a
// stopped gateway.
type localGateway struct {
	// applyMu serialises applyLocalGateway and stopLocalGateway. No request
	// path takes it, so a settings save never blocks an inference request.
	applyMu sync.Mutex

	// mu guards the fields below. It is held only to read or set them.
	mu        sync.Mutex
	srv       *http.Server
	port      int
	maxLoaded int
	status    string
	errMsg    string

	// upstreamURL, manifestFn and portHeldFn are test seams. nil means
	// production: the model's own loopback port, discovery.ChatManifestForHost,
	// and a TCP dial to the port.
	upstreamURL func(port int) string
	manifestFn  func(id string) (discovery.ServerManifest, bool)
	portHeldFn  func(id string, port int) bool

	upstreamOnce sync.Once
	upstream     http.RoundTripper
}

// localGatewaySnapshot is a consistent copy of the status fields.
type localGatewaySnapshot struct {
	status    string
	errMsg    string
	port      int
	maxLoaded int
}

func (g *localGateway) snapshot() localGatewaySnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := localGatewaySnapshot{status: g.status, errMsg: g.errMsg, port: g.port, maxLoaded: g.maxLoaded}
	if s.status == "" {
		s.status = localGatewayStopped
	}
	return s
}

func (g *localGateway) setStatus(status, errMsg string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status = status
	g.errMsg = errMsg
}

// stopLocked shuts the current listener down gracefully within a short
// deadline, then closes whatever is left, since streams never go idle. The
// caller holds applyMu.
func (g *localGateway) stopLocked() {
	g.mu.Lock()
	srv := g.srv
	g.srv = nil
	g.port = 0
	g.maxLoaded = 0
	g.mu.Unlock()
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), localGatewayStopTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}

// applyLocalGateway reads the local API settings from disk and makes the
// listener match them: started when enabled, stopped when disabled, rebound
// when the port changed. A port that cannot be bound is reported as
// port_in_use (or error) and the server keeps running without the gateway. The
// port is never moved. Called at server start and after every settings change.
func (h *Handler) applyLocalGateway() {
	g := &h.localGW
	g.applyMu.Lock()
	defer g.applyMu.Unlock()

	cfg, err := config.LoadLocalAPIConfig()
	if err != nil {
		log.Printf("local API gateway: read settings: %v", err)
		g.stopLocked()
		g.setStatus(localGatewayErrStatus, "could not read settings: "+err.Error())
		return
	}
	if !cfg.Enabled {
		g.stopLocked()
		g.setStatus(localGatewayStopped, "")
		return
	}
	if err := cfg.Validate(); err != nil {
		g.stopLocked()
		g.setStatus(localGatewayErrStatus, err.Error())
		return
	}

	g.mu.Lock()
	if g.srv != nil && g.port == cfg.Port {
		// Same port: only max_loaded can have changed, and it is read per request.
		g.maxLoaded = cfg.MaxLoaded
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()

	g.stopLocked()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		status, msg := localGatewayErrStatus, err.Error()
		if errors.Is(err, syscall.EADDRINUSE) {
			status = localGatewayPortInUse
			msg = fmt.Sprintf("port %d is already in use", cfg.Port)
		}
		log.Printf("local API gateway: cannot listen on %s: %v", addr, err)
		g.setStatus(status, msg)
		return
	}

	srv := &http.Server{Handler: h.localGatewayHandler(cfg.Port), ReadHeaderTimeout: 30 * time.Second}
	g.mu.Lock()
	g.srv = srv
	g.port = cfg.Port
	g.maxLoaded = cfg.MaxLoaded
	g.status = localGatewayListening
	g.errMsg = ""
	g.mu.Unlock()
	crashguard.Go(func() {
		err := srv.Serve(ln)
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		log.Printf("local API gateway: serve stopped: %v", err)
		g.mu.Lock()
		defer g.mu.Unlock()
		// A stale goroutine must not overwrite the status of a newer listener.
		if g.srv == srv {
			g.srv = nil
			g.port = 0
			g.maxLoaded = 0
			g.status = localGatewayErrStatus
			g.errMsg = err.Error()
		}
	})
}

// stopLocalGateway stops the gateway at server shutdown.
func (h *Handler) stopLocalGateway() {
	g := &h.localGW
	g.applyMu.Lock()
	defer g.applyMu.Unlock()
	g.stopLocked()
	g.setStatus(localGatewayStopped, "")
}

// localGatewayHandler returns the whole HTTP surface of the listener bound to
// port. Every request passes the guard first:
//  1. Host must name this listener, which defeats DNS rebinding.
//  2. Any Origin header, and OPTIONS, is refused. No browser page may drive the
//     gateway, and no CORS is ever granted.
//  3. With a key configured, Bearer or x-api-key must match it, compared in
//     constant time.
func (h *Handler) localGatewayHandler(port int) http.Handler {
	hostIP := fmt.Sprintf("127.0.0.1:%d", port)
	hostName := fmt.Sprintf("localhost:%d", port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, hostIP) && !strings.EqualFold(r.Host, hostName) {
			writeLocalGatewayError(w, r.URL.Path, http.StatusForbidden, "invalid_request_error", "forbidden_host", "the Host header must be 127.0.0.1 or localhost on the gateway port")
			return
		}
		if len(r.Header.Values("Origin")) > 0 || r.Method == http.MethodOptions {
			writeLocalGatewayError(w, r.URL.Path, http.StatusForbidden, "invalid_request_error", "forbidden_origin", "browser requests are not accepted by the local API")
			return
		}
		if status, msg := localGatewayAuthorize(r); status != 0 {
			writeLocalGatewayError(w, r.URL.Path, status, "authentication_error", "invalid_api_key", msg)
			return
		}
		h.serveLocalGatewayRoute(w, r)
	})
}

// localGatewayAuthorize is guard step 3. It fails closed: an unreadable
// credential store refuses the request rather than reading as "no key".
func localGatewayAuthorize(r *http.Request) (int, string) {
	cred, ok, err := auth.GetChecked(localGatewayKeyProvider)
	if err != nil {
		log.Printf("local API gateway: credential store unreadable: %v", err)
		return http.StatusServiceUnavailable, "the credential store is unreadable, so the local API refuses requests"
	}
	if !ok || cred.Key == "" {
		return 0, ""
	}
	var presented []string
	if authz := r.Header.Get("Authorization"); len(authz) > len("Bearer ") && strings.EqualFold(authz[:len("Bearer ")], "Bearer ") {
		presented = append(presented, strings.TrimSpace(authz[len("Bearer "):]))
	}
	if k := r.Header.Get("x-api-key"); k != "" {
		presented = append(presented, k)
	}
	for _, got := range presented {
		if localGatewayKeysEqual(got, cred.Key) {
			return 0, ""
		}
	}
	return http.StatusUnauthorized, "missing or invalid API key"
}

// localGatewayKeysEqual compares two keys in constant time. Both are hashed
// first, so the comparison does not leak the key's length either.
func localGatewayKeysEqual(got, want string) bool {
	a := sha256.Sum256([]byte(got))
	b := sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// shortcut: embeddings and rerank routes are not exposed, LM Studio's native
// /api/v1/* is not implemented, and a model the gateway started is never
// unloaded when idle. Each is a TODO.md bullet under "local compatible-API
// gateway follow-ups"; add it here when one is needed.
func (h *Handler) serveLocalGatewayRoute(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/v1/models":
		h.localGatewayListModels(w, r)
	case r.Method == http.MethodPost && path == "/v1/chat/completions":
		h.localGatewayProxy(w, r, false)
	case r.Method == http.MethodPost && path == "/v1/responses":
		h.localGatewayProxy(w, r, true)
	case r.Method == http.MethodPost && path == "/v1/messages":
		h.localGatewayProxy(w, r, true)
	case r.Method == http.MethodPost && path == "/v1/messages/count_tokens":
		h.localGatewayProxy(w, r, true)
	default:
		writeLocalGatewayError(w, path, http.StatusNotFound, "not_found_error", "not_found", "no such route on the local API")
	}
}

// localGatewayListModels answers GET /v1/models with every registered local
// chat model that has a manifest on this host, sorted by public id.
func (h *Handler) localGatewayListModels(w http.ResponseWriter, r *http.Request) {
	regs, err := config.LocalModelConfigs()
	if err != nil {
		log.Printf("local API gateway: read local model config: %v", err)
		writeLocalGatewayError(w, r.URL.Path, http.StatusInternalServerError, "api_error", "internal_error", "could not read the local model registry")
		return
	}
	type modelEntry struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
	}
	data := make([]modelEntry, 0, len(regs))
	for id := range regs {
		if _, ok := h.localGatewayManifest(id); !ok {
			continue
		}
		data = append(data, modelEntry{ID: localGatewayPublicID(id), Object: "model", OwnedBy: "ocode"})
	}
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

// localGatewayProxy serves one POST. It resolves the model, makes sure its
// server is answering (starting it through the hub's start path if needed),
// then reverse-proxies the request to that server with the model field
// rewritten to the id the server reports.
func (h *Handler) localGatewayProxy(w http.ResponseWriter, r *http.Request, llamaOnly bool) {
	path := r.URL.Path
	body, err := io.ReadAll(io.LimitReader(r.Body, localGatewayBodyLimit+1))
	if err != nil {
		writeLocalGatewayError(w, path, http.StatusBadRequest, "invalid_request_error", "unreadable_body", "could not read the request body")
		return
	}
	if len(body) > localGatewayBodyLimit {
		writeLocalGatewayError(w, path, http.StatusRequestEntityTooLarge, "invalid_request_error", "body_too_large", "the request body exceeds 32 MiB")
		return
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		writeLocalGatewayError(w, path, http.StatusBadRequest, "invalid_request_error", "invalid_json", "the request body must be a JSON object")
		return
	}
	var model string
	if raw, ok := fields["model"]; !ok || json.Unmarshal(raw, &model) != nil || model == "" {
		writeLocalGatewayError(w, path, http.StatusBadRequest, "invalid_request_error", "model_required", "the request must name a model")
		return
	}
	id := localGatewayModelPrefix + strings.TrimPrefix(model, localGatewayModelPrefix)

	regs, err := config.LocalModelConfigs()
	if err != nil {
		log.Printf("local API gateway: read local model config: %v", err)
		writeLocalGatewayError(w, path, http.StatusInternalServerError, "api_error", "internal_error", "could not read the local model registry")
		return
	}
	lm, registered := regs[id]
	man, hasManifest := h.localGatewayManifest(id)
	if !registered || !hasManifest {
		writeLocalGatewayError(w, path, http.StatusNotFound, "not_found_error", "model_not_found", fmt.Sprintf("model %q is not a registered local model on this machine", localGatewayPublicID(id)))
		return
	}
	// shortcut: MLX models serve only /v1/chat/completions. A translation layer
	// would open /v1/responses and /v1/messages to them. See TODO.md.
	if llamaOnly && man.Backend == discovery.BackendMLX {
		writeLocalGatewayError(w, path, http.StatusNotImplemented, "invalid_request_error", "not_implemented", "this endpoint is not available for MLX models yet; use /v1/chat/completions")
		return
	}

	if status, err := h.ensureLocalGatewayModel(r.Context(), id, lm.Port, h.localGW.snapshot().maxLoaded); err != nil {
		typ, code := "overloaded_error", "model_unavailable"
		if status == http.StatusConflict {
			typ, code = "conflict_error", "model_removing"
		}
		writeLocalGatewayError(w, path, status, typ, code, err.Error())
		return
	}

	served, err := json.Marshal(man.ExpectedServeID())
	if err != nil {
		writeLocalGatewayError(w, path, http.StatusInternalServerError, "api_error", "internal_error", "could not rewrite the model field")
		return
	}
	fields["model"] = served
	rewritten, err := json.Marshal(fields)
	if err != nil {
		writeLocalGatewayError(w, path, http.StatusInternalServerError, "api_error", "internal_error", "could not rewrite the request body")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(rewritten))
	r.ContentLength = int64(len(rewritten))
	// The body is fully buffered, so send Content-Length, not chunked framing. A
	// chunked request reaches mlx_lm.server, which reads Content-Length only.
	r.TransferEncoding = nil
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(rewritten)), nil }

	target, err := url.Parse(h.localGatewayUpstream(lm.Port))
	if err != nil {
		writeLocalGatewayError(w, path, http.StatusInternalServerError, "api_error", "internal_error", "invalid upstream address")
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// The client's credential is for this gateway only; the model server never sees it.
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("X-Api-Key")
		},
		Transport:     h.localGatewayTransport(),
		FlushInterval: -1,
		ModifyResponse: func(resp *http.Response) error {
			// No CORS is ever granted, even if the model server sends it.
			for k := range resp.Header {
				if strings.HasPrefix(strings.ToLower(k), "access-control-") {
					resp.Header.Del(k)
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) {
				log.Printf("local API gateway: upstream for %s: %v", localGatewayPublicID(id), err)
			}
			writeLocalGatewayError(w, r.URL.Path, http.StatusBadGateway, "api_error", "upstream_error", "the local model server did not answer")
		},
	}
	proxy.ServeHTTP(w, r)
}

// ensureLocalGatewayModel decides whether a request goes straight to the
// model's server or waits for a start.
//
// A port that accepts a connection is never restarted from here, even when its
// health probe does not answer. A busy single-threaded server (mlx_lm) can miss
// the probe while it generates, and the start path would reclaim the port and
// kill its stream. The request is proxied instead, and the limiter queues it.
// A dead server refuses the connection and is started. A hung server that still
// listens is recovered from the Models view, which re-probes before it reclaims.
//
// A start in flight is joined before the port is checked, because the server
// a start spawns holds the port while it loads. Otherwise the loaded-model cap
// is checked and the start claimed in one step (admitLocalGatewayStart), which
// refuses with 503 when the cap is full. The request then waits for readiness,
// bounded by ctx. On failure it returns the HTTP status to report.
func (h *Handler) ensureLocalGatewayModel(ctx context.Context, id string, port, maxLoaded int) (int, error) {
	// A start in flight is joined without the admission lock. Only a request that
	// may claim a start takes it.
	if !h.localStartingNow(id) {
		if h.localGatewayPortHeld(id, port) {
			return 0, nil
		}
		admission, status, err := h.admitLocalGatewayStart(id, port, maxLoaded)
		if err != nil {
			return status, err
		}
		switch admission {
		case admitServing:
			return 0, nil
		case admitLaunch:
			if status, err := h.launchClaimedLocalModelStart(id); err != nil {
				return status, err
			}
		}
	}
	if err := h.waitLocalModelReady(ctx, id, port); err != nil {
		return http.StatusServiceUnavailable, fmt.Errorf("model %q did not start: %w", localGatewayPublicID(id), err)
	}
	return 0, nil
}

// localGatewayAdmission is what admitLocalGatewayStart decided for a request.
type localGatewayAdmission int

const (
	// admitServing: the port already accepts connections, so the request is
	// proxied straight through.
	admitServing localGatewayAdmission = iota + 1
	// admitJoin: a start for the model is already in flight, so the request
	// waits on it.
	admitJoin
	// admitLaunch: this request took the start claim and must launch the start.
	admitLaunch
)

// admitLocalGatewayStart is the loaded-model cap check and the start claim, as
// one step under admitMu. The loaded count includes every other model with a
// start in flight. Because the count and the claim share the lock, the first of
// two cold requests for different models takes the free slot and counts itself
// for the second, which is refused. Neither request can count an unclaimed slot
// the other is about to take. A refused request takes no claim, so nothing can
// join a refusal.
//
// The count probes the other models, so admitMu is held for up to one probe
// deadline per cold admission. ensureLocalGatewayModel joins a start in flight
// and proxies to a live port before it reaches this function, so neither takes
// the lock.
//
// On a refusal the reason is recorded as the model's start error, so the Models
// view and any request that later waits on the model report why it is not
// loaded. The error is cleared by the next start.
func (h *Handler) admitLocalGatewayStart(id string, port, maxLoaded int) (localGatewayAdmission, int, error) {
	h.localHub.admitMu.Lock()
	defer h.localHub.admitMu.Unlock()
	if h.localStartingNow(id) {
		return admitJoin, 0, nil
	}
	if h.localGatewayPortHeld(id, port) {
		return admitServing, 0, nil
	}
	// A remove refuses a start before any cap applies, as claimLocalModelStart does.
	h.localHub.modelsMu.Lock()
	removing := h.localHub.removing[id]
	h.localHub.modelsMu.Unlock()
	if removing {
		return 0, http.StatusConflict, fmt.Errorf("%s is being removed", id)
	}
	if maxLoaded <= 0 {
		// The listener is shutting down, so its cap is no longer set. Starting a
		// model now would outlive the gateway.
		return 0, http.StatusServiceUnavailable, errors.New("the local API is stopping")
	}
	loaded, err := h.localGatewayLoaded(id)
	if err != nil {
		return 0, http.StatusInternalServerError, err
	}
	if len(loaded) >= maxLoaded {
		msg := fmt.Sprintf("the local API keeps at most %d models loaded (max_loaded) and %d are loaded now (%s); stop one or raise max_loaded", maxLoaded, len(loaded), strings.Join(loaded, ", "))
		h.recordLocalStartError(id, msg)
		return 0, http.StatusServiceUnavailable, errors.New(msg)
	}
	joined, status, err := h.claimLocalModelStart(id)
	if err != nil {
		return 0, status, err
	}
	if joined {
		return admitJoin, 0, nil
	}
	return admitLaunch, 0, nil
}

// recordLocalStartError keeps msg as id's last start error.
func (h *Handler) recordLocalStartError(id, msg string) {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	if h.localHub.startErr == nil {
		h.localHub.startErr = map[string]string{}
	}
	h.localHub.startErr[id] = msg
}

// localGatewayPortHeld reports whether something accepts TCP connections on
// port. It is a cheap dial with a short deadline, and it never sends a request.
func (h *Handler) localGatewayPortHeld(id string, port int) bool {
	if fn := h.localGW.portHeldFn; fn != nil {
		return fn(id, port)
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), localGatewayPortDialTimeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// waitLocalModelReady polls until id answers on port. It returns early with the
// start's error once the start has ended, or with ctx's error when the request
// is abandoned.
func (h *Handler) waitLocalModelReady(ctx context.Context, id string, port int) error {
	ticker := time.NewTicker(localGatewayWaitPoll)
	defer ticker.Stop()
	for {
		if h.probeLocalModel(id, port) {
			return nil
		}
		h.localHub.modelsMu.Lock()
		starting := h.localHub.starting[id]
		startErr := h.localHub.startErr[id]
		h.localHub.modelsMu.Unlock()
		if !starting {
			if h.probeLocalModel(id, port) {
				return nil
			}
			if startErr != "" {
				return errors.New(startErr)
			}
			return errors.New("the start ended without the model answering (it may have been stopped)")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// localGatewayLoaded returns the public ids of the registered models other than
// self that answer now or have a start in flight. The in-flight ones count too,
// so a burst of requests for different cold models cannot overshoot the cap.
func (h *Handler) localGatewayLoaded(self string) ([]string, error) {
	regs, err := config.LocalModelConfigs()
	if err != nil {
		return nil, fmt.Errorf("read local model config: %w", err)
	}
	targets := map[string]int{}
	for id, lm := range regs {
		if id != self && lm.Port > 0 {
			targets[id] = lm.Port
		}
	}
	busy := h.probeLocalModels(targets)
	// A busy server can miss the probe, but it still holds its port. Count it too,
	// or a loaded model would be missed and the cap overshot.
	for id, port := range targets {
		if !busy[id] && h.localGatewayPortHeld(id, port) {
			busy[id] = true
		}
	}
	h.localHub.modelsMu.Lock()
	for id, on := range h.localHub.starting {
		if on && id != self {
			busy[id] = true
		}
	}
	h.localHub.modelsMu.Unlock()
	names := make([]string, 0, len(busy))
	for id, on := range busy {
		if on {
			names = append(names, localGatewayPublicID(id))
		}
	}
	sort.Strings(names)
	return names, nil
}

// localGatewayManifest returns the chat manifest that serves id on this host.
func (h *Handler) localGatewayManifest(id string) (discovery.ServerManifest, bool) {
	if fn := h.localGW.manifestFn; fn != nil {
		return fn(id)
	}
	return discovery.ChatManifestForHost(id)
}

func (h *Handler) localGatewayUpstream(port int) string {
	if fn := h.localGW.upstreamURL; fn != nil {
		return fn(port)
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// localGatewayTransport is the one upstream transport the gateway shares. It
// bounds dialing and the wait for response headers, with no overall timeout,
// since a stream may run for minutes. It is wrapped in the per-model
// max_parallel gate, so gateway traffic and agent traffic share one limit.
func (h *Handler) localGatewayTransport() http.RoundTripper {
	g := &h.localGW
	g.upstreamOnce.Do(func() {
		base := &http.Transport{
			// Proxy stays nil: loopback model traffic never goes through an environment proxy.
			DialContext:           (&net.Dialer{Timeout: localGatewayDialTimeout, KeepAlive: 30 * time.Second}).DialContext,
			ResponseHeaderTimeout: localGatewayHeaderTimeout,
			IdleConnTimeout:       localGatewayIdleTimeout,
			MaxIdleConnsPerHost:   16,
		}
		g.upstream = agent.NewLocalConcurrencyTransport(base)
	})
	return g.upstream
}

// localGatewayPublicID is the id a client uses: the config id without local/.
func localGatewayPublicID(id string) string {
	return strings.TrimPrefix(id, localGatewayModelPrefix)
}

// writeLocalGatewayError writes an error in the envelope its route family
// expects: Anthropic's for /v1/messages*, OpenAI's everywhere else.
func writeLocalGatewayError(w http.ResponseWriter, path string, status int, typ, code, msg string) {
	var body any
	if strings.HasPrefix(path, localGatewayMessagesAt) {
		body = map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}}
	} else {
		body = map[string]any{"error": map[string]any{"message": msg, "type": typ, "code": code}}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("local API gateway: write error response: %v", err)
	}
}

// ---- settings routes (main server, behind authMiddleware) -------------------

// localServerView is the body of GET and PUT /api/local/server. The key itself
// is never part of it.
type localServerView struct {
	Enabled   bool   `json:"enabled"`
	Port      int    `json:"port"`
	MaxLoaded int    `json:"max_loaded"`
	APIKeySet bool   `json:"api_key_set"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	BaseURL   string `json:"base_url"`
}

func (h *Handler) localServerView() (localServerView, error) {
	cfg, err := config.LoadLocalAPIConfig()
	if err != nil {
		return localServerView{}, err
	}
	cred, keySet, err := auth.GetChecked(localGatewayKeyProvider)
	if err != nil {
		log.Printf("local API gateway: credential store unreadable: %v", err)
		keySet = false
	}
	snap := h.localGW.snapshot()
	return localServerView{
		Enabled:   cfg.Enabled,
		Port:      cfg.Port,
		MaxLoaded: cfg.MaxLoaded,
		APIKeySet: keySet && cred.Key != "",
		Status:    snap.status,
		Error:     snap.errMsg,
		BaseURL:   fmt.Sprintf("http://127.0.0.1:%d", cfg.Port),
	}, nil
}

// handleLocalServerGet returns the gateway settings. GET /api/local/server
func (h *Handler) handleLocalServerGet(w http.ResponseWriter, r *http.Request) {
	view, err := h.localServerView()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read local API settings: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleLocalServerPut saves the gateway settings, then applies them.
// PUT /api/local/server
func (h *Handler) handleLocalServerPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled   bool `json:"enabled"`
		Port      int  `json:"port"`
		MaxLoaded int  `json:"max_loaded"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, localRequestBodyLimit)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	cfg := config.LocalAPIConfig{Enabled: body.Enabled, Port: body.Port, MaxLoaded: body.MaxLoaded}
	if err := config.SaveLocalAPIConfig(cfg); err != nil {
		if errors.Is(err, config.ErrLocalAPIInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "save local API settings: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.LocalAPI = cfg
	}
	h.mu.Unlock()
	h.applyLocalGateway()
	h.handleLocalServerGet(w, r)
}

// handleLocalServerKeyCreate generates a new key, stores it and returns it once.
// POST /api/local/server/key
func (h *Handler) handleLocalServerKeyCreate(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		writeError(w, http.StatusInternalServerError, "generate key: "+err.Error())
		return
	}
	key := localGatewayKeyPrefix + hex.EncodeToString(raw)
	if err := auth.Set(localGatewayKeyProvider, auth.Credential{Kind: auth.KindAPIKey, Key: key}); err != nil {
		writeError(w, http.StatusInternalServerError, "store key: "+err.Error())
		return
	}
	h.applyLocalGateway()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"api_key": key})
}

// handleLocalServerKeyDelete removes the key. DELETE /api/local/server/key
func (h *Handler) handleLocalServerKeyDelete(w http.ResponseWriter, r *http.Request) {
	if err := auth.Remove(localGatewayKeyProvider); err != nil {
		writeError(w, http.StatusInternalServerError, "remove key: "+err.Error())
		return
	}
	h.applyLocalGateway()
	w.WriteHeader(http.StatusNoContent)
}
