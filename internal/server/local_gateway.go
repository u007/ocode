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
// read or set them. idleMu guards the idle-unload bookkeeping the same way.
// None of them is held across a model start, a probe or a proxied request, the
// idle sweeper sleeps on a ticker holding no lock, and h.mu and the hub mutexes
// are never held across that work.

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

	// localGatewayIdleUnload is how long a model the gateway itself started
	// stays loaded after its last request ends before the idle sweeper
	// unloads it. Models started elsewhere (Models view, /localmodel,
	// discovery) are never unloaded. There is no config field for it: the
	// gateway settings carry enabled, port and max_loaded only, and idle
	// unload is a resource policy, not a user knob.
	localGatewayIdleUnload = 15 * time.Minute
	// localGatewaySweepInterval is how often the idle sweeper wakes. An idle
	// unload lands within one interval after localGatewayIdleUnload elapses.
	localGatewaySweepInterval = 1 * time.Minute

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

	// idleMu guards the idle-unload bookkeeping below. It is held only to read
	// or write them, never across a probe, a model stop or a wait: the sweeper
	// snapshots the due ids under it and unloads them outside it.
	idleMu sync.Mutex
	// gatewayStarted maps a model id to the time its last request ended. Only
	// ids the gateway itself started (a request took the start claim) are ever
	// in it, so a model started elsewhere is never an idle-unload candidate.
	gatewayStarted map[string]time.Time
	// active counts the requests in flight per model id, so a model serving a
	// request — a stream can run for minutes — is never unloaded under it.
	active map[string]int
	// sweepStop is non-nil while the idle sweeper goroutine runs.
	sweepStop chan struct{}
	// nowFn is a test seam: nil means time.Now.
	nowFn func() time.Time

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

// now reports the current time, or the test seam's.
func (g *localGateway) now() time.Time {
	if g.nowFn != nil {
		return g.nowFn()
	}
	return time.Now()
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
	// The sweeper belongs to the listener: it stops with it. The idle marks
	// outlive it — a model the gateway started stays the gateway's
	// responsibility across a rebind or a disable/enable cycle, and the next
	// running sweeper picks the bookkeeping up.
	g.stopIdleSweeper()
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
	g.startIdleSweeper(h)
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

// shortcut: embeddings and rerank routes are not exposed. Checked against the
// pinned llama-server (b9777) on 2026-12-08: a chat GGUF answers
// /v1/embeddings and /v1/rerank with 501 not_supported_error unless it is
// launched with --embeddings/--reranking, which ocode's chat manifests do not
// pass, and even with those flags a causal chat model returns degenerate
// vectors and scores. The MLX backend serves neither. The only local
// embeddings provider is the shared embed server (discovery.EnsureLocalServer,
// fixed port), which is started outside this gateway and is not a model of its
// registry. LM Studio's native /api/v1/* is not implemented. Both remain
// TODO.md bullets under "local compatible-API gateway follow-ups".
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

	// The request counts against the model from here on, so the idle sweeper
	// never unloads it while a request waits on its start or is still being
	// served — a stream can run for minutes. Ending the request also resets
	// its idle clock (a no-op unless the gateway itself started it).
	h.localGW.beginLocalGatewayRequest(id)
	defer h.localGW.endLocalGatewayRequest(id)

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
			// This request took the start claim: from here the gateway is
			// responsible for unloading the model when it goes idle. A start
			// claimed elsewhere (Models view, /localmodel) is never marked.
			h.localGW.markLocalGatewayStart(id)
			if status, err := h.launchClaimedLocalModelStart(id); err != nil {
				h.localGW.forgetLocalGatewayStart(id)
				return status, err
			}
		}
	}
	if err := h.waitLocalModelReady(ctx, id, port); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			// The start ended without the model answering: it will not load,
			// so the gateway's responsibility for it ends here. A ctx error
			// means the request was abandoned while the start may still be in
			// flight; keep the mark and let the sweeper decide once it
			// settles.
			h.localGW.forgetLocalGatewayStart(id)
		}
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

// ---- idle unload -------------------------------------------------------------

// markLocalGatewayStart records that this gateway started id — a request took
// the start claim — and is therefore responsible for unloading it when it goes
// idle. The clock starts now; the first request to end resets it.
func (g *localGateway) markLocalGatewayStart(id string) {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	if g.gatewayStarted == nil {
		g.gatewayStarted = map[string]time.Time{}
	}
	g.gatewayStarted[id] = g.now()
}

// forgetLocalGatewayStart ends the gateway's responsibility for id.
func (g *localGateway) forgetLocalGatewayStart(id string) {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	delete(g.gatewayStarted, id)
}

// beginLocalGatewayRequest counts a request against id before it ensures the
// model, so the sweeper never unloads a model a request is waiting on or is
// still serving.
func (g *localGateway) beginLocalGatewayRequest(id string) {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	if g.active == nil {
		g.active = map[string]int{}
	}
	g.active[id]++
}

// endLocalGatewayRequest lowers the in-flight count and resets the idle clock.
// Only marked ids have a clock, so a request over a model started elsewhere
// extends nothing.
func (g *localGateway) endLocalGatewayRequest(id string) {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	if g.active != nil {
		if n := g.active[id]; n > 1 {
			g.active[id] = n - 1
		} else {
			delete(g.active, id)
		}
	}
	if _, ok := g.gatewayStarted[id]; ok {
		g.gatewayStarted[id] = g.now()
	}
}

// idleUnloadDue is the idle-unload decision: the ids in started whose last
// ended request is at least localGatewayIdleUnload before now. Only ids the
// gateway itself started are ever in started, so a model started elsewhere is
// never a candidate. Pure: no locking, no probing, deterministic order.
func idleUnloadDue(started map[string]time.Time, now time.Time) []string {
	var due []string
	for id, last := range started {
		if now.Sub(last) >= localGatewayIdleUnload {
			due = append(due, id)
		}
	}
	sort.Strings(due)
	return due
}

// idleUnloadCandidates snapshots the due ids under idleMu.
func (g *localGateway) idleUnloadCandidates(now time.Time) []string {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	return idleUnloadDue(g.gatewayStarted, now)
}

// claimIdleUnload re-decides under idleMu that id is still due — no request
// refreshed its clock or is in flight since the snapshot — and takes its mark,
// so a request arriving during the stop cannot resurrect it: ending a request
// is a no-op once the mark is gone. A request that arrives while the stop runs
// gets a 502 at worst, and the next request restarts the model (admitLaunch
// marks it again).
//
// A chat session never goes through the gateway, so its requests are read from
// discovery.BeginModelUse instead: a request in flight, or one that started or
// ended within the window, keeps the model claimed.
func (g *localGateway) claimIdleUnload(id string) bool {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	last, ok := g.gatewayStarted[id]
	if !ok {
		return false
	}
	if g.active[id] > 0 || discovery.ModelUseInFlight(id) {
		return false
	}
	if used, ok := discovery.LastModelUse(id); ok && used.After(last) {
		last = used
	}
	if g.now().Sub(last) < localGatewayIdleUnload {
		return false
	}
	delete(g.gatewayStarted, id)
	return true
}

// restoreIdleUnload gives id's mark back after an unload that did not stop the
// model (a failed config read or stop), so the next sweeps retry it. The clock
// restarts from now rather than the old value: a request that ended during the
// failed stop could not reset the clock (its mark was gone), so retrying on the
// old clock could stop a model in use moments ago. The retry lands one idle
// window later. A mark a start wrote meanwhile is newer and is kept.
func (g *localGateway) restoreIdleUnload(id string) {
	g.idleMu.Lock()
	defer g.idleMu.Unlock()
	if _, ok := g.gatewayStarted[id]; ok {
		return
	}
	if g.gatewayStarted == nil {
		g.gatewayStarted = map[string]time.Time{}
	}
	g.gatewayStarted[id] = g.now()
}

// startIdleSweeper starts the idle sweeper unless it is already running.
// applyLocalGateway calls it after every successful bind; a re-apply on the
// same port does not double it. The goroutine sleeps on a ticker holding no
// lock; each tick snapshots the due ids and unloads them outside every lock.
// stopLocked closes the channel without waiting: a stop in progress finishes
// on its own, which can take as long as one model stop.
func (g *localGateway) startIdleSweeper(h *Handler) {
	g.idleMu.Lock()
	if g.sweepStop != nil {
		g.idleMu.Unlock()
		return
	}
	stop := make(chan struct{})
	g.sweepStop = stop
	g.idleMu.Unlock()
	crashguard.Go(func() {
		ticker := time.NewTicker(localGatewaySweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				h.sweepIdleLocalModels()
			}
		}
	})
}

// stopIdleSweeper stops the sweeper if it runs.
func (g *localGateway) stopIdleSweeper() {
	g.idleMu.Lock()
	stop := g.sweepStop
	g.sweepStop = nil
	g.idleMu.Unlock()
	if stop != nil {
		close(stop)
	}
}

// sweepIdleLocalModels unloads every model the gateway started that has been
// idle for localGatewayIdleUnload. It runs on the sweeper's ticker: the due
// ids are snapshotted under idleMu and every probe and stop happens outside
// it, so no lock is held across slow work.
func (h *Handler) sweepIdleLocalModels() {
	for _, id := range h.localGW.idleUnloadCandidates(h.localGW.now()) {
		h.unloadIdleLocalModel(id)
	}
}

// unloadIdleLocalModel stops the server of one idle, gateway-started model
// through the hub's stop path (which stops only an instance this process owns
// and verifies the port is released). The model's config is never touched:
// enabled is a user setting — leaving it alone keeps local-model sessions
// working and lets the next API request start the model again on demand.
//
// shortcut: a model the user stops and starts again by hand within one sweep
// interval keeps the gateway's stale mark and can be idle-unloaded; the same
// holds across a gateway disable/enable cycle. Closing those windows needs a
// start-origin record in the hub (handler_localhub.go), which this file does
// not reach. The consequence is mild: the model is restartable on demand.
func (h *Handler) unloadIdleLocalModel(id string) {
	// A start or a remove in flight: the next sweep decides. Checked before
	// claiming so the mark survives for it.
	if h.localStartingNow(id) {
		return
	}
	h.localHub.modelsMu.Lock()
	removing := h.localHub.removing[id]
	h.localHub.modelsMu.Unlock()
	if removing {
		return
	}
	// Re-check the decision under idleMu and take the mark.
	if !h.localGW.claimIdleUnload(id) {
		return
	}
	lm, registered, err := config.LocalModelConfigFor(id)
	if err != nil {
		log.Printf("local API gateway: idle unload of %s: read config: %v", localGatewayPublicID(id), err)
		h.localGW.restoreIdleUnload(id)
		return
	}
	if !registered {
		return
	}
	// A marked model that is no longer loaded has ended the gateway's
	// responsibility: whoever loads it next starts it fresh, and the gateway
	// marks only its own starts. Dropping the mark here is also what keeps a
	// model the user stopped from coming back as an unload candidate.
	if !h.localGatewayModelLoaded(id, lm.Port) {
		return
	}
	status, err := h.stopLocalModelProcess(id, lm.Port)
	if err != nil {
		if status == http.StatusConflict {
			// Another ocode process owns the server now; the gateway must
			// never unload it. The mark stays taken (gone) on purpose.
			log.Printf("local API gateway: idle unload of %s deferred: %v", localGatewayPublicID(id), err)
		} else {
			log.Printf("local API gateway: idle unload of %s failed: %v", localGatewayPublicID(id), err)
			h.localGW.restoreIdleUnload(id)
		}
		return
	}
	h.publishLocalModelState(id, "stopped", "")
}

// localGatewayModelLoaded reports whether id's server is up now: a live
// probe, or — for a busy server that can miss the probe — its port still held.
func (h *Handler) localGatewayModelLoaded(id string, port int) bool {
	if h.probeLocalModel(id, port) {
		return true
	}
	return h.localGatewayPortHeld(id, port)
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
