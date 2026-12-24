package browse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"github.com/u007/ocode/internal/browse/cdp"
	"github.com/u007/ocode/internal/tool"
)

// NavEvent is the server-authoritative address-bar / status update. The SPA
// renders these and NEVER page-reported URLs (spoofing defense).
type NavEvent struct {
	StateKey string `json:"state_key"`
	URL      string `json:"url"`
	Status   int    `json:"status"`
	Mode     string `json:"mode"` // "local" | "chrome"
	Error    string `json:"error,omitempty"`
	// Kind is set for same-document navigations (Chrome pushState/replaceState/
	// hashchange). Empty = full page load. The SPA trusts chrome-mode URLs by
	// Mode === "chrome" (server-stamped), not by Kind presence. Same-document
	// chrome nav updates the URL but preserves title/scroll/history so the
	// back/forward stack is never corrupted by a guessed push/replace/traverse.
	Kind string `json:"kind,omitempty"`
}

// TitleEvent is a page-title update for one browser surface. Titles change
// without navigation (JS document.title), so they travel on a dedicated
// channel, never inside NavEvent. The SPA renders the title in the tab strip
// only — never in the address bar (spoofing defense) — and applies it only
// when URL matches the surface's current URL (stale-event guard). An event
// with no URL is applied unguarded: the per-target title poll emits that way,
// because it reads the surface's own live document.
type TitleEvent struct {
	StateKey string `json:"state_key"`
	Title    string `json:"title"`
	URL      string `json:"url,omitempty"`
}

// NewTabEvent announces a page opened via Cmd/Ctrl+click, target="_blank",
// or window.open — a stateKey the SPA has never seen before. The SPA opens a
// background browser tab for it (mirrors a real browser's new-background-tab
// behavior for a modified-click) rather than treating it as a nav update.
// Project is the owning project root when known (opener attribution); it is
// omitempty so current emissions (backend has no opener→project mapping yet)
// stay exactly {state_key, url} on the wire. The SPA files a project-less
// event under the active project (documented active-project-scoped fallback).
type NewTabEvent struct {
	StateKey string `json:"state_key"`
	URL      string `json:"url"`
	Project  string `json:"project,omitempty"`
}

// Options configures the headless Chrome subsystem. ChromePath overrides
// discovery; IdleTimeout is how long the shared Chrome process idles before
// shutdown. Supervisor is the server-owned process supervisor.
// ScreencastQuality is the CDP screencast JPEG quality (1-100, 0 = default).
// HTR carries the HTR NControl companion (supervised `htrcli serve` daemon
// + extension preload); zero value disables it. See cdp.HTROptions.
type Options struct {
	ChromePath        string
	IdleTimeout       time.Duration
	ScreencastQuality int
	Supervisor        *tool.ProcessSupervisor
	HTR               cdp.HTROptions
	HTRNotice         string
	// ProfileDir is the persistent Chrome --user-data-dir ("" = ephemeral).
	ProfileDir string
	// NoSandbox passes --no-sandbox to Chrome (browser.no_sandbox config).
	NoSandbox bool
	// RemoteDebugging exposes Chrome's loopback-only DevTools port (browser.remote_debugging).
	RemoteDebugging bool
	// RemoteMode is true when this server backs a `ocode serve --remote`
	// workspace: there is no guarantee Chrome is even installed on this host,
	// and the whole point of a remote workspace is that browsing should
	// egress from here rather than the desktop. External (non-private) hosts
	// are routed through the same reverse-proxy/rewrite pipeline as private
	// dev servers instead of handed off to CDP/chrome mode.
	RemoteMode bool
}

// Optional interface: DOM.getNodeForLocation (used by context-menu lookup).
// Tests that inject a fake chromeTarget are NOT required to implement it.
type nodeLocationTarget interface {
	GetNodeForLocation(ctx context.Context, x, y int) (*cdp.NodeLocation, error)
}

// Optional interface: DOM.describeNode (used by context-menu lookup).
// Tests that inject a fake chromeTarget are NOT required to implement it.
type describeNodeTarget interface {
	DescribeNode(ctx context.Context, nodeId int, opts any) (map[string]any, error)
}

// Optional interface: DOM.getDocument (used by the DOM inspector tab).
type getDocumentTarget interface {
	GetDocument(ctx context.Context, depth int) (map[string]any, error)
}

// Optional interface: DOM.getBoxModel (used by the DOM inspector highlight).
type getBoxModelTarget interface {
	GetBoxModel(ctx context.Context, nodeId int) (map[string]any, error)
}

// chromeTarget is the subset of cdp.Target used by the browse WS. Defined
// as an interface so tests can inject a fake without a real Chrome.
type chromeTarget interface {
	Navigate(ctx context.Context, url string) error
	Back(ctx context.Context) error
	Forward(ctx context.Context) error
	Reload(ctx context.Context) error
	Resize(ctx context.Context, w, h int, dpr float64) error
	Mouse(ctx context.Context, ev cdp.MouseEvent) error
	Key(ctx context.Context, ev cdp.KeyEvent) error
	SetFiles(ctx context.Context, paths []string) error
	GetResponseBody(ctx context.Context, requestID string) (body string, isBase64 bool, truncated bool, err error)
	PerfStart(ctx context.Context) error
	PerfStop(ctx context.Context) error
	PerfRecording() bool
	DetachSink(sink cdp.FrameSink)
}

// chromeManager is the subset of cdp.Manager used by the browse server.
type chromeManager interface {
	Attach(ctx context.Context, stateKey string, sink cdp.FrameSink) (chromeTarget, error)
	AttachPartition(ctx context.Context, partition, stateKey string, sink cdp.FrameSink) (chromeTarget, error)
	Revoke(stateKey string)
	RevokePartition(partition string)
	SetFiles(ctx context.Context, stateKey string, paths []string) error
	SetScreencastQuality(quality int)
	Close(ctx context.Context) error
}

// realManagerAdapter wraps *cdp.Manager to satisfy chromeManager.
type realManagerAdapter struct{ *cdp.Manager }

func (r *realManagerAdapter) SetScreencastQuality(quality int) {
	r.Manager.SetScreencastQuality(quality)
}

func (r *realManagerAdapter) Attach(ctx context.Context, stateKey string, sink cdp.FrameSink) (chromeTarget, error) {
	t, err := r.Manager.Attach(ctx, stateKey, sink)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *realManagerAdapter) AttachPartition(ctx context.Context, partition, stateKey string, sink cdp.FrameSink) (chromeTarget, error) {
	t, err := r.Manager.AttachPartition(ctx, partition, stateKey, sink)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *realManagerAdapter) RevokePartition(partition string) {
	r.Manager.RevokePartition(partition)
}

// wsOut is one outbound WS message queued to the single writer goroutine.
type wsOut struct {
	isBinary  bool
	data      []byte
	closeCode int
	closeText string
	isClose   bool
}

// cdpSocketEntry tracks one active __cdp WebSocket per stateKey.
type cdpSocketEntry struct {
	// send is the single FIFO writer channel (frames + JSON). It is never
	// closed; done is closed once (writer exit or connection teardown) so
	// blocking senders wake without a send-on-closed race.
	send chan wsOut
	// done is closed when the writer has stopped or teardown wants it to.
	done chan struct{}

	mu     sync.Mutex
	closed bool

	// wsConn is the underlying gorilla connection (for pings and direct closes).
	wsConn  interface{ Close() error }
	closeFn func(code int, text string) error
}

func (e *cdpSocketEntry) connClose(code int, text string) error {
	if e.closeFn != nil {
		return e.closeFn(code, text)
	}
	if e.wsConn != nil {
		return e.wsConn.Close()
	}
	return nil
}

// trySend enqueues v if the entry hasn't been closed yet, dropping it
// (rather than blocking or panicking) if the channel is full or closed.
func (e *cdpSocketEntry) trySend(v wsOut) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	select {
	case e.send <- v:
	default:
	}
}

// sendBlocking enqueues v on the single FIFO writer channel, waiting for a
// slot instead of dropping it. The writer flushes buffered messages before
// exiting. It returns false when the entry is already finished.
func (e *cdpSocketEntry) sendBlocking(v wsOut) bool {
	e.mu.Lock()
	done := e.done
	closed := e.closed
	e.mu.Unlock()
	if closed || done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
	}
	select {
	case e.send <- v:
		return true
	case <-done:
		return false
	}
}

// closeDone wakes the writer and any blocked sender exactly once. The send
// channel itself is never closed, so a concurrent trySend cannot panic.
func (e *cdpSocketEntry) closeDone() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	done := e.done
	e.mu.Unlock()
	if done != nil {
		close(done)
	}
}

// Server is the isolated browse origin. Proxied content is served only here,
// cross-origin to the ocode SPA, so page scripts cannot reach the SPA DOM,
// token, or /api/*.
type Server struct {
	apiToken string
	auth     *authStore
	log      *log.Logger
	mux      *http.ServeMux
	publish  func(stateKey string, ev NavEvent)

	// titlePublish fans TitleEvents to the main server's SSE bus.
	// Installed via SetTitlePublisher; nil in tests that don't need it.
	titlePublish func(stateKey string, ev TitleEvent)

	// newTabPublish fans NewTabEvents to the main server's SSE bus.
	// Installed via SetNewTabPublisher; nil in tests that don't need it.
	newTabPublish func(stateKey string, ev NewTabEvent)

	// spaOrigin is the main (SPA) origin, set via EnableBrowse wiring; the
	// server-wide default postMessage targetOrigin for the capture script.
	// Real traffic uses the per-stateKey origin recorded at grant mint
	// (see spaOriginFor) — the bound address ("127.0.0.1:4096") is not
	// necessarily the origin the user opened ("localhost:4096").
	spaOrigin string

	// localTransport caches the allowPrivate transport used ONLY by
	// handleLocal (Part 06). Guarded by Once; never used for external mode.
	localTransportOnce         sync.Once
	localTransportVal          *http.Transport
	localInsecureTransportOnce sync.Once
	localInsecureTransportVal  *http.Transport
	// externalTransport caches the SSRF-safe transport for genuine public
	// hosts reaching handleLocal via remote-workspace mode. See chooseLocalTransport.
	externalTransportOnce sync.Once
	externalTransportVal  *http.Transport

	// bypass tracks per-stateKey hosts the user has explicitly allowed
	// after seeing a TLS “not trusted” interstitial (RFC1918 LAN hosts).
	// Loopback hosts (localhost, 127.0.0.1, ::1) are auto-allowed without
	// prompting, so they never need an entry here. Cleared on Revoke.
	bypassMu sync.Mutex
	bypass   map[string]map[string]bool // stateKey -> host -> true

	// cookies holds upstream site cookies per stateKey (local mode); see
	// cookiejar.go. Cleared on Revoke.
	cookies *cookieJar

	// conns enforces the per-stateKey concurrent upstream connection cap
	// (spec § External mode limits: 32). External and local traffic for one
	// stateKey share a single semaphore — they consume the same upstream
	// resource, so the cap is per-stateKey, not per-mode.
	conns *connLimiter

	cdp      chromeManager
	cdpMu    sync.Mutex
	cdpSocks map[string]*cdpSocketEntry

	// procMeta tracks the last known page title/URL per stateKey (from
	// chrome targetInfo events and local navigations) so BrowserProcesses
	// can label rows and match Chrome renderers to tabs. Guarded by
	// procMu, as is the renderer cpuTime cache below.
	procMu    sync.Mutex
	procTitle map[string]string
	procURL   map[string]string
	// cpuLast/cpuAt attribute renderer cpuTime deltas as CPU% across
	// BrowserProcesses polls (same pattern as the terminal emitter's
	// Percent cache). procCache holds gopsutil handles for RSS reads.
	cpuLast   map[int32]float64
	cpuAt     time.Time
	procCache map[int32]*process.Process

	// remoteMode mirrors Options.RemoteMode: external hosts route through
	// the reverse-proxy pipeline instead of CDP/chrome mode. See handleBrowse.
	remoteMode bool

	// tabs holds the root-mounted per-tab listeners (ListenTab), keyed by their
	// immutable binding. Guarded by tabsMu; closed by Revoke and Close.
	tabsMu sync.Mutex
	tabs   map[tabKey]*tabServer
}

func New(apiToken string, logger *log.Logger, opts ...Options) *Server {
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{apiToken: apiToken, auth: newAuthStore(), log: logger, mux: http.NewServeMux(), cdpSocks: make(map[string]*cdpSocketEntry), bypass: make(map[string]map[string]bool), cookies: newCookieJar(), tabs: make(map[tabKey]*tabServer)}
	s.conns = newConnLimiter(maxUpstreamConnsPerKey)
	s.mux.HandleFunc("/b/", s.handleBrowse)
	s.mux.HandleFunc("GET /__ocode_capture.js", s.serveCapture)
	s.mux.HandleFunc("GET "+captureLibPath, s.serveCaptureLib)
	s.mux.HandleFunc("GET /b/{stateKey}/__cdp", s.handleCDP)
	s.mux.HandleFunc("POST /b/{stateKey}/__bypass", s.handleBypass)
	// Everything else is a root-relative subresource escaping the /b/ mount
	// (dev-server module imports); redirected onto the route it belongs to.
	s.mux.HandleFunc("/", s.handleRootRelative)
	if len(opts) > 0 {
		s.remoteMode = opts[0].RemoteMode
		s.initManager(opts[0])
	}
	return s
}

// initManager creates the CDP manager from Options. No-op if manager already set
// (tests inject a fake). Called from New and from Configure.
func (s *Server) initManager(opts Options) {
	if s.cdp != nil {
		return
	}
	htrExtensionDir, htrSocketPath, htrNativeHostName, htrSharedMode := "", "", "", ""
	if opts.HTR.Enabled {
		htrExtensionDir = opts.HTR.ExtensionDir
		htrSocketPath = opts.HTR.SocketPath
		htrNativeHostName = opts.HTR.NativeHostName
		// Empty when the mode was never resolved, which the launcher reads as
		// private/legacy behaviour.
		htrSharedMode = opts.HTR.Shared.Mode
	}
	mgrOpts := cdp.ManagerOptions{
		ChromePath:        opts.ChromePath,
		IdleTimeout:       opts.IdleTimeout,
		ScreencastQuality: opts.ScreencastQuality,
		HTRExtensionDir:   htrExtensionDir,
		HTRSocketPath:     htrSocketPath,
		HTRNativeHostName: htrNativeHostName,
		HTRSharedMode:     htrSharedMode,
		ProfileDir:        opts.ProfileDir,
		NoSandbox:         opts.NoSandbox,
		RemoteDebugging:   opts.RemoteDebugging,
		Supervisor:        opts.Supervisor,
		Dialer:            NewSafeDialer(false),
		Log:               s.log,
		EmitNav: func(ev cdp.NavEvent) {
			s.emitNav(NavEvent{StateKey: ev.StateKey, URL: ev.URL, Status: ev.Status, Mode: "chrome", Error: ev.Error, Kind: ev.Kind})
		},
		EmitTitle: func(ev cdp.TitleEvent) {
			s.emitTitle(TitleEvent{StateKey: ev.StateKey, Title: ev.Title, URL: ev.URL})
		},
		EmitNewTab: func(ev cdp.NewTabEvent) {
			s.emitNewTab(NewTabEvent{StateKey: ev.StateKey, URL: ev.URL})
		},
	}
	m := cdp.NewManager(mgrOpts)
	s.cdp = &realManagerAdapter{Manager: m}
}

// Configure installs or replaces the CDP manager options after construction.
// Used by StartBrowse when opts are known after New.
func (s *Server) Configure(opts Options) { s.initManager(opts) }

// SetCDPManager installs a fake manager for tests.
func (s *Server) SetCDPManager(m chromeManager) { s.cdp = m }

// headlessAttacher is the attach the real Chrome manager provides for agent
// tools. It is deliberately not part of chromeManager, so test fakes need not
// implement it; a manager without it makes the agent accessors fail loudly.
type headlessAttacher interface {
	EnsureHeadless(ctx context.Context, stateKey string) (*cdp.Target, bool, error)
	EnsureHeadlessPartition(ctx context.Context, partition, stateKey string) (*cdp.Target, bool, error)
	OpenHeadless(ctx context.Context) (*cdp.Target, string, error)
	OpenHeadlessPartition(ctx context.Context, partition string) (*cdp.Target, string, error)
	CloseTarget(ctx context.Context, stateKey string) error
}

// agentLoadCap bounds the wait for a navigated page to reach readyState
// "complete". A var so the timeout path is testable without a full 10s wait.
var agentLoadCap = 10 * time.Second

// agentLoadPoll is the readyState poll interval while a page loads.
const agentLoadPoll = 100 * time.Millisecond

// agentCleanupTimeout bounds the CloseTarget that discards a blank tab whose
// first navigation failed.
const agentCleanupTimeout = 5 * time.Second

// discardAttachedTarget closes the headless target an AgentTarget call
// attached when the call will not return it. The caller's ctx is frequently the
// reason the call failed (Stop, a turn deadline), so the close runs on a fresh
// bounded context; otherwise it would be cancelled before it could run.
func discardAttachedTarget(ctx context.Context, ha headlessAttacher, stateKey string) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentCleanupTimeout)
	defer cancel()
	if err := ha.CloseTarget(cctx, stateKey); err != nil {
		return fmt.Errorf("browse: discard blank tab %s: %w", stateKey, err)
	}
	return nil
}

// AgentTarget returns the live Chrome target for stateKey, attaching it
// headless when no target exists yet (a tab restored after a restart, or one
// never shown in Chrome mode). url is the tab's stored URL; it is loaded only
// into a target this call attaches, so a page the user is already viewing is
// never navigated. The attach never replaces an existing target's FrameSink.
//
// After a load, the call waits for the document to reach readyState
// "complete", up to agentLoadCap. A page still loading at the cap is not an
// error: the returned note says so, and the target is returned anyway. If the
// navigation itself fails, the blank tab is closed again and an error returned.
func (s *Server) AgentTarget(ctx context.Context, stateKey, url string) (*cdp.Target, string, error) {
	ha, err := s.headlessAttacher()
	if err != nil {
		return nil, "", err
	}
	// The caller's project pool (cdp.WithPartition on ctx, set by the
	// browser tool from its projectKey) decides the Chrome context for a
	// newly attached target, so the agent shares the user's project
	// login. An existing target keeps its original context.
	partition := cdp.PartitionFromContext(ctx)
	var t *cdp.Target
	var created bool
	if partition != "" {
		t, created, err = ha.EnsureHeadlessPartition(ctx, partition, stateKey)
	} else {
		t, created, err = ha.EnsureHeadless(ctx, stateKey)
	}
	if err != nil {
		return nil, "", err
	}
	if !created || !(strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")) {
		return t, "", nil
	}
	if err := t.Navigate(ctx, url); err != nil {
		navErr := fmt.Errorf("browse: load stored url into %s: %w", stateKey, err)
		if cerr := discardAttachedTarget(ctx, ha, stateKey); cerr != nil {
			return nil, "", errors.Join(navErr, cerr)
		}
		return nil, "", navErr
	}
	loaded, err := waitForLoad(ctx, t)
	if err != nil {
		waitErr := fmt.Errorf("browse: wait for %s to load %s: %w", stateKey, url, err)
		// The load never completed — Stop, a turn deadline, or a CDP error —
		// so the target this call attached has no sink and no owner. Leaving it
		// registered would keep Chrome alive for the rest of the process
		// (armIdleLocked never fires while a target exists).
		if cerr := discardAttachedTarget(ctx, ha, stateKey); cerr != nil {
			return nil, "", errors.Join(waitErr, cerr)
		}
		return nil, "", waitErr
	}
	if !loaded {
		return t, fmt.Sprintf("the page did not finish loading within %s; take a screenshot to check it", agentLoadCap), nil
	}
	return t, "", nil
}

// waitForLoad polls the top document's readyState until it is "complete". When
// agentLoadCap passes first it reports false with no error. A cancelled ctx
// ends the wait with ctx's error.
func waitForLoad(ctx context.Context, t *cdp.Target) (bool, error) {
	capCtx, cancel := context.WithTimeout(ctx, agentLoadCap)
	defer cancel()
	for {
		state, err := t.ReadyState(capCtx)
		if err != nil {
			if capCtx.Err() != nil && ctx.Err() == nil {
				return false, nil
			}
			return false, err
		}
		if state == "complete" {
			return true, nil
		}
		select {
		case <-capCtx.Done():
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, nil
		case <-time.After(agentLoadPoll):
		}
	}
}

// CloseAgentTab closes an agent-opened tab for good: its Chrome target, and its
// browser context unless the tab shares its opener's. A later AgentTarget for
// the key attaches a fresh tab.
func (s *Server) CloseAgentTab(ctx context.Context, stateKey string) error {
	ha, err := s.headlessAttacher()
	if err != nil {
		return err
	}
	if err := ha.CloseTarget(ctx, stateKey); err != nil {
		return fmt.Errorf("browse: close %s: %w", stateKey, err)
	}
	return nil
}

// OpenAgentTab opens a new headless tab for an agent, navigated to url when it
// is non-empty, and returns its stateKey. No panel shows it.
func (s *Server) OpenAgentTab(ctx context.Context, url string) (string, error) {
	ha, err := s.headlessAttacher()
	if err != nil {
		return "", err
	}
	var t *cdp.Target
	var stateKey string
	if partition := cdp.PartitionFromContext(ctx); partition != "" {
		t, stateKey, err = ha.OpenHeadlessPartition(ctx, partition)
	} else {
		t, stateKey, err = ha.OpenHeadless(ctx)
	}
	if err != nil {
		return "", err
	}
	if url != "" {
		if err := t.Navigate(ctx, url); err != nil {
			return stateKey, fmt.Errorf("browse: open %s at %s: %w", stateKey, url, err)
		}
	}
	return stateKey, nil
}

func (s *Server) headlessAttacher() (headlessAttacher, error) {
	if s.cdp == nil {
		return nil, errors.New("browse: chrome manager is not configured")
	}
	ha, ok := s.cdp.(headlessAttacher)
	if !ok {
		return nil, errors.New("browse: chrome manager does not support headless attach")
	}
	return ha, nil
}

// SetScreencastQuality updates the CDP screencast JPEG quality live.
// Existing targets pick it up on their next restartScreencast (resize,
// zoom, or re-attach). No-op before the manager exists.
func (s *Server) SetScreencastQuality(quality int) {
	if s.cdp != nil {
		s.cdp.SetScreencastQuality(quality)
	}
}

// SetSPAOrigin records the main (SPA) origin so local HTML can carry the
// exact postMessage targetOrigin for capture-script telemetry.
// Called once from the main server's EnableBrowse wiring at boot.
func (s *Server) SetSPAOrigin(o string) { s.spaOrigin = o }

// spaOriginFor returns the postMessage targetOrigin for stateKey's capture
// script: the SPA origin recorded when its grant was minted, or the
// server-wide default when no grant has recorded one.
func (s *Server) spaOriginFor(stateKey string) string {
	if o, ok := s.auth.originFor(stateKey); ok {
		return o
	}
	return s.spaOrigin
}

func (s *Server) Handler() http.Handler { return s.mux }

// MintGrant issues a one-time grant for stateKey. spaOrigin is the origin
// of the SPA page requesting it (its Origin header); "" keeps the
// server-wide default from SetSPAOrigin.
func (s *Server) MintGrant(stateKey, spaOrigin string) string {
	return s.auth.mint(stateKey, spaOrigin)
}

// MintGrantPartition issues a one-time grant whose session joins the given
// server-validated project login pool. partition must come from the main
// server's project validation (allowedProjectRoots / saved-project host),
// never from a raw client string.
func (s *Server) MintGrantPartition(stateKey, partition, spaOrigin string) string {
	return s.auth.mintPartition(stateKey, partition, spaOrigin)
}

// PartitionKeyForCookie resolves a session cookie value to its pool key:
// the session's partition when set, else its stateKey. Used by local mode
// to pick the shared cookie jar.
func (s *Server) PartitionKeyForCookie(cookie string) (string, bool) {
	return s.auth.partitionForCookie(cookie)
}

// JarKeyForRequest resolves the jar key for an authenticated serveBoundTarget
// request: the session's partition pool when it has one, else the surface's
// stateKey (legacy behaviour).
func (s *Server) JarKeyForRequest(r *http.Request, cookieName, stateKey string) string {
	if c, err := r.Cookie(cookieName); err == nil {
		if k, ok := s.auth.partitionForCookie(c.Value); ok {
			return k
		}
	}
	return stateKey
}

// partitionForRequest is JarKeyForRequest for handleLocal, which serves both
// prefix mode (browseCookie) and tab listeners (per-tab cookie name) and is
// not handed cookieName. It tries both names, then the surface's own key.
func (s *Server) partitionForRequest(r *http.Request, stateKey string) string {
	for _, name := range []string{browseCookie, tabCookieName(stateKey)} {
		if c, err := r.Cookie(name); err == nil {
			if k, ok := s.auth.partitionForCookie(c.Value); ok {
				return k
			}
		}
	}
	return stateKey
}

// SetFiles answers stateKey's pending Chrome-mode file chooser with local
// file paths (already saved by the main server's upload endpoint).
func (s *Server) SetFiles(ctx context.Context, stateKey string, paths []string) error {
	if s.cdp == nil {
		return errors.New("chrome mode not configured")
	}
	return s.cdp.SetFiles(ctx, stateKey, paths)
}

// Revoke tears down ONE surface: its sessions, its CDP target, its socket,
// bypass, titles and tab listeners. It deliberately does NOT clear a shared
// project cookie jar or Chrome context: signing in on one tab of a project
// must keep the login for its sibling tabs. The pool dies only via
// RevokePartition (project removal or an explicit sign-out). A legacy
// per-surface session (no partition) still clears its own jar here.
func (s *Server) Revoke(stateKey string) {
	// Capture the surface's pools BEFORE its sessions die: a legacy session
	// (partition "") still clears its own stateKey jar; a pooled session
	// leaves the shared jar for its sibling tabs.
	pools := s.auth.partitionsForStateKey(stateKey)
	s.auth.revoke(stateKey)
	for _, p := range pools {
		if p == "" {
			s.cookies.Clear(stateKey)
		}
	}
	if s.cdp != nil {
		s.cdp.Revoke(stateKey)
	}
	// Close any active __cdp socket for this stateKey.
	s.cdpMu.Lock()
	if e, ok := s.cdpSocks[stateKey]; ok {
		_ = e.connClose(1011, "revoked")
		delete(s.cdpSocks, stateKey)
	}
	s.cdpMu.Unlock()
	s.bypassMu.Lock()
	delete(s.bypass, stateKey)
	s.bypassMu.Unlock()
	s.procMu.Lock()
	delete(s.procTitle, stateKey)
	delete(s.procURL, stateKey)
	s.procMu.Unlock()
	s.closeTabListeners(func(k tabKey) bool { return k.stateKey == stateKey })
}

// RevokePartition wipes one whole project login pool: every session in it,
// its cookie jar, and its pooled Chrome context (with that context's
// targets). Called on project removal and by an explicit sign-out; never by
// an ordinary tab close. partition must be the server-derived pool key.
func (s *Server) RevokePartition(partition string) {
	if partition == "" {
		return
	}
	s.auth.revokePartition(partition)
	s.cookies.ClearJar(partition)
	if s.cdp != nil {
		s.cdp.RevokePartition(partition)
	}
}

func (s *Server) Close(ctx context.Context) error {
	s.closeTabListeners(func(tabKey) bool { return true })
	if s.cdp != nil {
		return s.cdp.Close(ctx)
	}
	return nil
}

func (s *Server) SetNavPublisher(fn func(stateKey string, ev NavEvent)) { s.publish = fn }

func (s *Server) SetTitlePublisher(fn func(stateKey string, ev TitleEvent)) { s.titlePublish = fn }

func (s *Server) SetNewTabPublisher(fn func(stateKey string, ev NewTabEvent)) { s.newTabPublish = fn }

func (s *Server) emitNewTab(ev NewTabEvent) {
	if s.newTabPublish != nil {
		s.newTabPublish(ev.StateKey, ev)
	}
}

func (s *Server) emitTitle(ev TitleEvent) {
	s.procMu.Lock()
	if s.procTitle == nil {
		s.procTitle = make(map[string]string)
	}
	if s.procURL == nil {
		s.procURL = make(map[string]string)
	}
	if ev.Title != "" {
		s.procTitle[ev.StateKey] = ev.Title
	}
	if ev.URL != "" {
		s.procURL[ev.StateKey] = ev.URL
	}
	s.procMu.Unlock()
	if s.titlePublish != nil {
		s.titlePublish(ev.StateKey, ev)
	}
}

func (s *Server) emitNav(ev NavEvent) {
	if ev.URL != "" {
		s.procMu.Lock()
		if s.procURL == nil {
			s.procURL = make(map[string]string)
		}
		s.procURL[ev.StateKey] = ev.URL
		s.procMu.Unlock()
	}
	if s.publish != nil {
		s.publish(ev.StateKey, ev)
	}
}

// isBypassed reports whether stateKey has explicitly bypassed TLS verification for host.
func (s *Server) isBypassed(stateKey, host string) bool {
	s.bypassMu.Lock()
	defer s.bypassMu.Unlock()
	if m, ok := s.bypass[stateKey]; ok {
		return m[host]
	}
	return false
}

// setBypassed records that stateKey has approved host's self-signed cert.
func (s *Server) setBypassed(stateKey, host string) {
	s.bypassMu.Lock()
	if s.bypass == nil {
		s.bypass = make(map[string]map[string]bool)
	}
	if s.bypass[stateKey] == nil {
		s.bypass[stateKey] = make(map[string]bool)
	}
	s.bypass[stateKey][host] = true
	s.bypassMu.Unlock()
	// Chrome mode: the same decision lifts Chrome's certificate enforcement
	// for that tab's host. Optional method — test fakes need not grow it.
	// Runs outside bypassMu: it is a CDP round trip, and every local-mode
	// HTTPS request takes the same lock via isBypassed.
	if th, ok := s.cdp.(interface {
		TrustHost(context.Context, string, string) error
	}); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := th.TrustHost(ctx, stateKey, host); err != nil {
			s.log.Printf("browse: trust host %s for %s in chrome mode: %v", host, stateKey, err)
		}
	}
}

// AllowBypass is the exported wrapper for setBypassed (used by the main
// server's /api/browse/bypass endpoint).
func (s *Server) AllowBypass(stateKey, host string) { s.setBypassed(stateKey, host) }

// handleBypass records an explicit user “Continue anyway” for a TLS failure.
// POST /b/{stateKey}/__bypass  { "host": "192.168.1.5:3000" }
func (s *Server) handleBypass(w http.ResponseWriter, r *http.Request) {
	stateKey := r.PathValue("stateKey")
	cookieVal := ""
	if c, err := r.Cookie(browseCookie); err == nil {
		cookieVal = c.Value
	}
	if !s.auth.isValidSession(cookieVal, stateKey) {
		http.Error(w, "browse: unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		Host string `json:"host"`
	}
	if r.Header.Get("Content-Type") == "application/json" {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Host == "" {
		body.Host = r.URL.Query().Get("host")
	}
	if body.Host == "" {
		http.Error(w, "browse: missing host", http.StatusBadRequest)
		return
	}
	host := strings.TrimSpace(body.Host)
	if !IsPrivateHost(host) {
		http.Error(w, "bypass only allowed for private hosts", http.StatusBadRequest)
		return
	}
	s.setBypassed(stateKey, host)
	w.WriteHeader(http.StatusNoContent)
}

// Listen binds addr and returns the listener plus the base URL the SPA uses.
func (s *Server) Listen(addr string) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	return ln, "http://" + ln.Addr().String(), nil
}

// handleBrowse is the single entrypoint. Part 01 authenticates and returns a
// stub 200 for a valid target; Parts 03/06 replace the stub with real
// external/local proxying.
func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	if isRootModeRequest(r) {
		s.handleRootModeBrowse(w, r)
		return
	}
	// The mount prefix under which this origin is reached ("" = root-mounted).
	// A reverse proxy in front of the origin sets it; every absolute path the
	// origin emits (redirect, cookie path, body rewrite, capture script) is
	// prefixed with it. See basepath.go.
	basePath := basePathFor(r)
	// parseTarget is pure, so it runs first: a grant redeemed here enters local
	// mode only for a local target (t.Local is false when the parse failed).
	t, perr := parseTarget(r.URL.Path, r.URL.RawQuery)
	stateKey, redirect, ok := s.auth.authenticate(w, r, basePath, browseCookie, t.Local)
	if !ok {
		http.Error(w, "browse: unauthorized", http.StatusUnauthorized)
		return
	}
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	if perr != nil {
		s.log.Printf("browse: parseTarget failed for %q: %v", r.URL.Path, perr)
		http.Error(w, "browse: bad target", http.StatusBadRequest)
		return
	}
	s.serveBoundTarget(w, r, t, stateKey, browseCookie, basePath)
}

// serveBoundTarget runs the checks every browse origin shares once a request's
// target is known: the cookie-vs-target state-key binding, the local-mode gate
// and the local/chrome dispatch. Prefix mode (handleBrowse) and a root-mounted
// tab listener (serveTab) both call it; only how t and stateKey were obtained
// differs. cookieName is the session cookie this origin reads.
func (s *Server) serveBoundTarget(w http.ResponseWriter, r *http.Request, t target, stateKey, cookieName, basePath string) {
	if t.StateKey != stateKey {
		// Cookie belongs to a different panel; never cross state keys.
		http.Error(w, "browse: state key mismatch", http.StatusForbidden)
		return
	}
	// Authenticate has already validated the session against this request, so
	// the cookie is present unless this is the grant-redeem request (which
	// redirects before this runs). Guard nonetheless.
	cookieVal := ""
	if c, err := r.Cookie(cookieName); err == nil {
		cookieVal = c.Value
	}
	// effectiveLocal additionally routes external hosts through the local-mode
	// reverse proxy in remote-workspace mode (Server.remoteMode) — see
	// Options.RemoteMode — and every foreign route (t.Foreign), whose
	// subresources reach the page only through the proxy. t.Local itself (the
	// literal-private-host check) never changes.
	effectiveLocal := t.Local || s.remoteMode || t.Foreign
	// Server-authoritative local-mode gate (spec § Local mode). External pages
	// must never navigate (or fetch) the panel into local mode: local upstreams
	// are only reachable while this session is marked local, and a session is
	// only ever marked local by a fresh SPA grant whose target was a private
	// upstream (see auth.authenticate). The gate keys off session state, NOT
	// the Referer header — a suppressed, missing, or malicious Referer must not
	// widen the surface. It applies to ALL local-mode requests, documents and
	// subresources alike, so an external page cannot probe the local network
	// through <img>/<script>/fetch either.
	if t.Local {
		if !s.auth.sessionLocalDoc(cookieVal) {
			// Entering local mode requires a fresh grant minted by the
			// authenticated SPA (typed / back-forward / /rc address-bar
			// navigation). Without one, the session is either brand new (no
			// earlier local document) or sat on an external document — both
			// mean an external page could be driving this request.
			s.emitNav(NavEvent{
				StateKey: t.StateKey,
				URL:      upstreamOrigin(t) + t.Path,
				Status:   http.StatusForbidden,
				Mode:     "local",
				Error:    "local navigation requires user action",
			})
			http.Error(w, "browse: local navigation requires user action", http.StatusForbidden)
			return
		}
	} else if isDocumentRequest(r) && !t.Foreign {
		// Serving an external document moves the session BACK out of local
		// mode: the next local-mode request from this session is refused until
		// a fresh local grant re-enters it. Subresources do not flip the mode —
		// an external <img> on a local page is still local traffic. A foreign
		// document is never served here, so it leaves the session's mode as it is.
		s.auth.setLocalDoc(cookieVal, false)
	}
	urlStr := t.Scheme + "://" + t.Host + t.Path
	if t.RawQuery != "" {
		urlStr += "?" + t.RawQuery
	}
	if t.Foreign && isDocumentRequest(r) {
		// A foreign upstream's document is never served on the tab origin. The
		// SPA navigates to it instead, through that upstream's own tab origin.
		s.emitNav(NavEvent{StateKey: t.StateKey, URL: urlStr, Status: 0, Mode: foreignNavMode(t.Local)})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if effectiveLocal {
		s.handleLocal(w, r, t, basePath)
		return
	}
	// Non-local (chrome) mode: never proxy. The SPA switches to ChromeViewport
	// and the target navigates via the CDP socket. No upstream fetch happens here.
	if isDocumentRequest(r) {
		s.emitNav(NavEvent{StateKey: t.StateKey, URL: urlStr, Status: 0, Mode: "chrome"})
	}
	w.WriteHeader(http.StatusNoContent)
}

// BrowserProcessStat is one Processes-tab row for a Chrome-mode browser tab.
// MemBytes is the renderer's OS RSS when the tab maps to a renderer pid,
// else the page's JS heap (always real, never estimated). CPUPercent derives
// from renderer cpuTime deltas across polls (0 on the first sample).
// Shared marks rows whose renderer hosts multiple tabs (same-site pages
// coalesce into one renderer) or could not be uniquely mapped — CPU/RSS on
// such rows covers the shared renderer, not the tab alone.
type BrowserProcessStat struct {
	StateKey    string  `json:"state_key"`
	TabID       string  `json:"tab_id"`
	Title       string  `json:"title"`
	URL         string  `json:"url"`
	PID         int32   `json:"pid"`
	CPUPercent  float64 `json:"cpu_percent"`
	MemBytes    uint64  `json:"mem_bytes"`
	JSHeapBytes uint64  `json:"js_heap_bytes"`
	Shared      bool    `json:"shared"`
}

// cdpProcessProvider is the optional capability the real CDP manager offers
// for per-tab process stats. Fake managers in tests don't implement it —
// BrowserProcesses then returns nil and the panel keeps its estimate rows.
type cdpProcessProvider interface {
	TargetKeys() []string
	TargetPerf() map[string]map[string]float64
	RendererProcesses(ctx context.Context) ([]cdp.RendererProcess, error)
}

// BrowserProcesses snapshots per-tab CPU/memory for live Chrome targets.
// Local-mode surfaces have no OS process and are never included — the panel
// keeps showing their JS-state estimates.
func (s *Server) BrowserProcesses(ctx context.Context) []BrowserProcessStat {
	prov, ok := s.cdp.(cdpProcessProvider)
	if !ok || prov == nil {
		return nil
	}
	keys := prov.TargetKeys()
	if len(keys) == 0 {
		return nil
	}
	perf := prov.TargetPerf()
	renderers, _ := prov.RendererProcesses(ctx)

	s.procMu.Lock()
	titles := make(map[string]string, len(keys))
	urls := make(map[string]string, len(keys))
	for _, k := range keys {
		titles[k] = s.procTitle[k]
		urls[k] = s.procURL[k]
	}
	now := time.Now()
	dt := now.Sub(s.cpuAt).Seconds()
	first := s.cpuAt.IsZero()
	if s.cpuLast == nil {
		s.cpuLast = make(map[int32]float64)
	}
	if s.procCache == nil {
		s.procCache = make(map[int32]*process.Process)
	}
	// Match each tab to at most one renderer: exact page-title match wins;
	// a single renderer with a single target maps directly. Anything else
	// stays pid 0 (JS heap only) and is flagged shared when ambiguous.
	pidByKey := make(map[string]int32, len(keys))
	claims := make(map[int32]int)
	for _, k := range keys {
		var pid int32
		if t := titles[k]; t != "" {
			for _, r := range renderers {
				if r.Title == t {
					pid = r.PID
					break
				}
			}
		}
		if pid == 0 && len(renderers) == 1 && len(keys) == 1 {
			pid = renderers[0].PID
		}
		if pid != 0 {
			pidByKey[k] = pid
			claims[pid]++
		}
	}
	cpuByPID := make(map[int32]float64, len(renderers))
	for _, r := range renderers {
		if !first && dt > 0 {
			if last, seen := s.cpuLast[r.PID]; seen {
				if d := (r.CPUTime - last) / dt * 100; d > 0 {
					cpuByPID[r.PID] = d
				}
			}
		}
		s.cpuLast[r.PID] = r.CPUTime
	}
	seen := make(map[int32]bool, len(renderers))
	for _, r := range renderers {
		seen[r.PID] = true
	}
	for pid := range s.cpuLast {
		if !seen[pid] {
			delete(s.cpuLast, pid)
			delete(s.procCache, pid)
		}
	}
	s.cpuAt = now
	rssByPID := make(map[int32]uint64, len(pidByKey))
	for _, pid := range pidByKey {
		if _, done := rssByPID[pid]; done {
			continue
		}
		h, ok := s.procCache[pid]
		if !ok {
			var err error
			h, err = process.NewProcess(pid)
			if err != nil {
				continue
			}
			s.procCache[pid] = h
		}
		if mi, err := h.MemoryInfo(); err == nil && mi != nil {
			rssByPID[pid] = mi.RSS
		}
	}
	s.procMu.Unlock()

	out := make([]BrowserProcessStat, 0, len(keys))
	for _, k := range keys {
		var jsHeap uint64
		if m := perf[k]; m != nil {
			jsHeap = uint64(m["JSHeapUsedSize"])
		}
		row := BrowserProcessStat{
			StateKey:    k,
			TabID:       strings.TrimPrefix(k, "tab:"),
			Title:       titles[k],
			URL:         urls[k],
			JSHeapBytes: jsHeap,
			MemBytes:    jsHeap,
		}
		if pid, mapped := pidByKey[k]; mapped {
			row.PID = pid
			row.CPUPercent = cpuByPID[pid]
			if rss, ok := rssByPID[pid]; ok && rss > 0 {
				row.MemBytes = rss
			}
			row.Shared = claims[pid] > 1
		} else if len(renderers) > 0 {
			// Chrome renderers exist but this tab couldn't be uniquely
			// mapped — say so rather than attributing a stranger's RSS.
			row.Shared = true
		}
		out = append(out, row)
	}
	return out
}
