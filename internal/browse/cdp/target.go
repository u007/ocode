package cdp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// DeviceViewport is one emulated mobile device: the CSS viewport, its pixel
// ratio and whether the page sees a mobile (touch) device. The SPA sends it
// from its preset list; a zero value (or nil on the Target) means responsive
// mode, where the panel size is the viewport.
type DeviceViewport struct {
	W, H   int
	DPR    float64
	Mobile bool
	// ScreenW/ScreenH are the device's physical screen in CSS px (usually equal
	// to W/H in portrait and swapped when rotated).
	ScreenW, ScreenH int
	// Orientation is "portrait" or "landscape"; empty when unknown.
	Orientation string
	// UserAgent overrides the browser's user agent while the preset is active
	// ("" keeps the browser default).
	UserAgent string
	// Platform is the navigator.platform the page should see ("" keeps it).
	Platform string
}

// NetworkConditions is one network throttling preset: added round-trip
// latency in ms and max throughputs in bytes/s. A nil on the Target means no
// throttling. The SPA sends it from its preset list.
type NetworkConditions struct {
	Latency            float64
	DownloadThroughput float64
	UploadThroughput   float64
}

// Target represents one browser context + page target for a stateKey.
// NodeLocation is the result of DOM.getNodeForLocation.
type NodeLocation struct {
	NodeId        int    `json:"nodeId"`
	BackendNodeId int    `json:"backendNodeId,omitempty"`
	FrameId       string `json:"frameId,omitempty"`
	Href          string `json:"href,omitempty"`
	Src           string `json:"src,omitempty"`
}

// DOM error codes for node lookup / describe failures.
const (
	ErrTargetUnavailable = "target_unavailable"
	ErrTimeout           = "timeout"
	ErrDisconnected      = "disconnected"
	ErrProtocolError     = "protocol_error"
	ErrNoNode            = "no_node"
)

// GetNodeForLocation asks Chrome for the deepest visible node at (x,y).
func (t *Target) GetNodeForLocation(ctx context.Context, x, y int) (*NodeLocation, error) {
	var res struct {
		NodeId        int    `json:"nodeId"`
		BackendNodeId int    `json:"backendNodeId,omitempty"`
		FrameId       string `json:"frameId,omitempty"`
	}
	if err := t.conn.Call(ctx, t.sessionID, "DOM.getNodeForLocation", map[string]any{
		"x": float64(x),
		"y": float64(y),
	}, &res); err != nil {
		if errors.Is(err, ErrConnClosed) {
			return nil, errors.New(ErrDisconnected)
		}
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New(ErrTimeout)
		}
		if ce, ok := err.(*CDPError); ok && ce != nil {
			return nil, errors.New(ErrProtocolError + ": " + ce.Message)
		}
		return nil, errors.New(ErrTargetUnavailable + ": " + err.Error())
	}
	// Chrome omits nodeId until the document has been requested, but always
	// returns backendNodeId: that is the identifier callers can rely on.
	if res.BackendNodeId == 0 {
		return nil, errors.New(ErrNoNode)
	}
	return &NodeLocation{
		NodeId:        res.NodeId,
		BackendNodeId: res.BackendNodeId,
		FrameId:       res.FrameId,
	}, nil
}

// GetDocument returns the page's DOM tree, as DOM.getDocument does. depth -1
// asks for the whole document in one reply; the caller bounds what it renders.
// The raw map is forwarded untransformed so the wire shape stays Chrome's.
func (t *Target) GetDocument(ctx context.Context, depth int) (map[string]any, error) {
	var res map[string]any
	if err := t.conn.Call(ctx, t.sessionID, "DOM.getDocument", map[string]any{
		"depth":  depth,
		"pierce": false,
	}, &res); err != nil {
		return nil, t.domError(ctx, err)
	}
	return res, nil
}

// GetBoxModel returns the node's layout boxes (content, padding, border,
// margin) in CSS pixels, relative to the main frame viewport. The inspector
// draws its own highlight from these coordinates instead of enabling the
// Overlay domain, so no extra CDP event plumbing is needed.
func (t *Target) GetBoxModel(ctx context.Context, nodeId int) (map[string]any, error) {
	var res map[string]any
	if err := t.conn.Call(ctx, t.sessionID, "DOM.getBoxModel", map[string]any{
		"nodeId": nodeId,
	}, &res); err != nil {
		return nil, t.domError(ctx, err)
	}
	return res, nil
}

// PushNodesByBackendIdsToFrontend maps stable backendNodeIds to the nodeIds
// valid in the current document tree (DOM.pushNodesByBackendIdsToFrontend).
// Chrome requires the document to have been requested first, and the ids it
// returns are invalidated by a later DOM.getDocument. The raw reply is
// forwarded untransformed, so the caller reads its "nodeIds" array.
func (t *Target) PushNodesByBackendIdsToFrontend(ctx context.Context, backendNodeIds []int) (map[string]any, error) {
	var res map[string]any
	if err := t.conn.Call(ctx, t.sessionID, "DOM.pushNodesByBackendIdsToFrontend", map[string]any{
		"backendNodeIds": backendNodeIds,
	}, &res); err != nil {
		return nil, t.domError(ctx, err)
	}
	return res, nil
}

// domError maps a conn.Call failure to the DOM error vocabulary shared with
// the node-lookup calls above.
func (t *Target) domError(ctx context.Context, err error) error {
	if errors.Is(err, ErrConnClosed) {
		return errors.New(ErrDisconnected)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return errors.New(ErrTimeout)
	}
	if ce, ok := err.(*CDPError); ok && ce != nil {
		return errors.New(ErrProtocolError + ": " + ce.Message)
	}
	return errors.New(ErrTargetUnavailable + ": " + err.Error())
}

// DescribeNode asks Chrome to describe a node. nodeId 0 is omitted so a node
// known only by backendNodeId (passed in opts) is addressed by that alone.
func (t *Target) DescribeNode(ctx context.Context, nodeId int, opts any) (map[string]any, error) {
	params := map[string]any{}
	if nodeId != 0 {
		params["nodeId"] = nodeId
	}
	if opts != nil {
		if o, ok := opts.(map[string]any); ok {
			for k, v := range o {
				params[k] = v
			}
		}
	}
	var res map[string]any
	if err := t.conn.Call(ctx, t.sessionID, "DOM.describeNode", params, &res); err != nil {
		if errors.Is(err, ErrConnClosed) {
			return nil, errors.New(ErrDisconnected)
		}
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New(ErrTimeout)
		}
		if ce, ok := err.(*CDPError); ok && ce != nil {
			return nil, errors.New(ErrProtocolError + ": " + ce.Message)
		}
		return nil, errors.New(ErrTargetUnavailable + ": " + err.Error())
	}
	return res, nil
}

type Target struct {
	manager  *Manager
	stateKey string
	// partition is the project login pool this tab's browser context
	// belongs to ("" = unpartitioned: fresh context per tab).
	partition        string
	browserContextID string
	// sharedContext is set for tabs Chrome opened from one of ours (popup,
	// middle-click): they live in the opener's browser context, which must
	// not be disposed when this tab alone goes away.
	sharedContext bool
	targetID      string
	sessionID     string
	conn          *Conn

	mu   sync.Mutex
	sink FrameSink

	// viewport state
	vpW, vpH int
	vpDPR    float64
	// zoom is the page zoom factor (1 = 100%). Applied like browser zoom:
	// layout viewport shrinks by zoom, device scale grows by zoom, so the
	// screencast stays the same pixel size.
	zoom float64
	// zoomApplied is set once device metrics were actually accepted at some
	// zoom; until then the page is still laid out at 100%.
	zoomApplied bool
	// touchEmulated is set once Emulation.setTouchEmulationEnabled ran; only
	// hosts that actually send touch contacts turn it on.
	touchEmulated bool
	// device is the mobile device preset the panel selected (nil = responsive:
	// the panel size is the viewport). Applied in place of vpW/vpH/vpDPR and
	// kept across resize/zoom, so a panel drag never clears it.
	device *DeviceViewport
	// uaOverride is the mobile user agent currently installed by a device
	// preset ("" = none). Clearing the preset restores the browser default.
	uaOverride string
	// netThrottle is the throttling preset in force (nil = unthrottled). Chrome
	// keeps it for the session across navigations, so it is only sent when the
	// preset changes.
	netThrottle *NetworkConditions

	// main frame tracking
	mainFrameID string
	// mainFrameGen changes on every main-frame document navigation (observed
	// or requested). DevConsole evals stamp it at submission so a queued
	// script cannot run on a page the user navigated to afterwards.
	mainFrameGen uint64

	// proxy credentials for Fetch.authRequired (Chrome does not honor userinfo
	// in Target.createBrowserContext proxyServer). proxyUser is the SCOPED
	// username (EgressProxy.ScopedUser(scope)) of this tab's browser context,
	// so the context authenticates as its own scope and nothing else.
	proxyUser string
	proxyPass string
	// scope is this tab's egress scope (tabScope): the partition or state key
	// its browser context was created for. Fixed at creation. Every
	// AllowHost/ReleaseHost for this tab is keyed on it.
	scope string

	// pending requests for correlation: requestID → in-flight details
	pendingReqs map[string]*pendingReq
	pendingMu   sync.Mutex
	// networkJoinWait is copied from networkResponseJoinWait when handlers
	// start. A background handler must not read the package var a later test
	// may change.
	networkJoinWait time.Duration
	// recentlyEmitted holds ids whose row already went out, so a late event
	// cannot create a placeholder that nothing completes.
	recentlyEmitted map[string]time.Time

	// completed requests for on-demand body lookup: requestID → completed metadata
	completedReqs map[string]*completedReq
	completedMu   sync.Mutex

	// performance metrics from CDP Performance.metrics events
	perfMetrics map[string]float64
	perfMu      sync.Mutex

	// perfRecording is the authoritative collection state. The Performance
	// domain is session-scoped: attach enables it (recording starts on),
	// PerfStop disables it. Guarded by mu alongside sink.
	perfRecording bool

	// handler cancels
	cancels []func()
	// titleStop ends the page-title poll loop (see watchTitle). Closed by
	// stopHandlers, nil once it has run.
	titleStop chan struct{}
	// titleStopped gates emitTitleIfChanged: stopHandlers sets it, so a probe
	// already in flight when stop ran (revoked tab, Manager.Close) never emits
	// a title event after teardown.
	titleStopped bool
	// lastTitle/lastURL are the last page identity forwarded to the tab strip,
	// so the poll emits only on a change. The URL is part of the gate because
	// the SPA drops pageTitle on every URL change: navigating between pages
	// that share a title ("Dashboard" on most SPA routes) must re-emit that
	// title or the strip stays on its fallback. Guarded by titleMu, not mu: the
	// poll must never queue behind a renderer-bound command holding mu.
	titleMu   sync.Mutex
	lastTitle string
	lastURL   string

	// navHost is the canonical host:port of the current top-level page,
	// registered with the egress proxy under this tab's scope (AllowHost) so a
	// user-chosen loopback/LAN dev server is dialable in Chrome mode, and so
	// that page's subrequests to its own loopback/LAN host are. Empty when none.
	navHost string
	// registeredHost is the host:port this target registered with the egress
	// proxy under its scope ("" when none). It is the only host this target
	// releases, so a refused commit can never drop another tab's reference.
	// Guarded by regMu.
	registeredHost string
	// regMu serializes registration and release for this target. regClosed is
	// set by releaseTopLevelHost, and a registration after it is a no-op.
	// Lock order: manager.mu is read and released before regMu is taken, and
	// t.mu is never held with either.
	regMu     sync.Mutex
	regClosed bool

	// chooser is the intercepted <input type=file> waiting for files (see
	// startFileChooser / SetFiles). nil when none is pending.
	chooserMu sync.Mutex
	chooser   *pendingChooser

	// console and network are always-on bounded capture buffers behind
	// ConsoleEntries/NetworkEntries. They record before and regardless of sink,
	// so a headless target (nil sink) keeps its history.
	console consoleLog
	network networkLog

	// frameCtx maps each child frame to its main-world execution context, for
	// the page-DOM helpers' --frame-style calls (see pagedom_frame.go).
	frameCtx frameContexts
}

// pendingChooser is one intercepted Page.fileChooserOpened.
type pendingChooser struct {
	backendNodeID int
	multiple      bool
}

// pendingReq tracks an in-flight request for correlation.
type pendingReq struct {
	Method          string
	URL             string
	RequestHeaders  map[string]string
	PostData        string // bounded request body from requestWillBeSent
	StartTime       time.Time
	ResponseStatus  int
	ResponseHeaders map[string]string
	ContentType     string
	Blocked         string
	// Finished is set by loadingFinished or loadingFailed. Events run on
	// separate goroutines, so the row is emitted once Sent, Finished and
	// Responded (or Failed) are all known, whichever arrived first.
	Sent      bool
	Responded bool
	Finished  bool
	Failed    bool
	// FailBlocked is the block reason from loadingFailed.
	FailBlocked string
	Size        int64
	// startTS and finishTS are CDP MonotonicTime seconds, for DurationMs.
	startTS  float64
	finishTS float64
}

// durationMs is the CDP-timed duration in ms, or 0 when a timestamp is
// missing or out of order. The caller holds pendingMu.
func (pr *pendingReq) durationMs() int64 {
	if pr.startTS <= 0 || pr.finishTS <= 0 || pr.finishTS < pr.startTS {
		return 0
	}
	return int64((pr.finishTS - pr.startTS) * 1000)
}

// pendingForLocked returns the tracked request for id, creating a placeholder
// when a terminal or response event arrived before requestWillBeSent. The
// caller holds pendingMu. StartTime bounds the placeholder's lifetime in the
// stale-entry sweep, same as a real request.
func (t *Target) pendingForLocked(requestID string) *pendingReq {
	pr := t.pendingReqs[requestID]
	if pr == nil {
		now := time.Now()
		pr = &pendingReq{StartTime: now}
		t.pendingReqs[requestID] = pr
		if len(t.pendingReqs) > 200 {
			for id, r := range t.pendingReqs {
				if now.Sub(r.StartTime) > 60*time.Second {
					delete(t.pendingReqs, id)
				}
			}
		}
	}
	return pr
}

// markEmittedLocked records an id whose row was sent. Later events for it are
// dropped, so they cannot leave a placeholder behind after the fallback fired.
func (t *Target) markEmittedLocked(requestID string, now time.Time) {
	if t.recentlyEmitted == nil {
		t.recentlyEmitted = make(map[string]time.Time)
	}
	t.recentlyEmitted[requestID] = now
	if len(t.recentlyEmitted) > 200 {
		for id, ts := range t.recentlyEmitted {
			if now.Sub(ts) > 60*time.Second {
				delete(t.recentlyEmitted, id)
			}
		}
	}
}

// recentlyEmittedLocked reports whether a row already went out for id.
func (t *Target) recentlyEmittedLocked(requestID string) bool {
	_, ok := t.recentlyEmitted[requestID]
	return ok
}

// takeIfReadyLocked deletes and returns the request once it is sent, finished,
// and has a response or a failure. Deleting under the same lock that decides to
// emit prevents two handlers from emitting the same row.
func (t *Target) takeIfReadyLocked(requestID string, pr *pendingReq) bool {
	if !pr.Sent || !pr.Finished || !(pr.Responded || pr.Failed) || t.pendingReqs[requestID] != pr {
		return false
	}
	delete(t.pendingReqs, requestID)
	t.markEmittedLocked(requestID, time.Now())
	return true
}

// completedReq holds metadata after loadingFinished for on-demand body lookup.
type completedReq struct {
	Method          string
	URL             string
	RequestHeaders  map[string]string
	PostData        string
	ResponseStatus  int
	ResponseHeaders map[string]string
	ContentType     string
	Size            int64
}

// maxPostDataLen is the maximum characters to capture from request postData.
const maxPostDataLen = 64 * 1024

// maxResponseBodyLen is the maximum characters to fetch for response bodies.
const maxResponseBodyLen = 256 * 1024

// maxCompletedReqs is the maximum number of completed requests to retain for body lookup.
const maxCompletedReqs = 200

// maxHeaderCount is the maximum number of headers to forward per side.
const maxHeaderCount = 20

// maxHeaderValueLen is the maximum character length for a single header value.
const maxHeaderValueLen = 200

// sensitiveHeaderPrefixes are header names (lowercased) that must be redacted.
var sensitiveHeaderPrefixes = []string{
	"authorization", "proxy-authorization", "cookie", "set-cookie",
	"x-api-key", "x-auth-token", "x-csrf-token",
}

// redactHeaders copies headers, capping count/value length and redacting
// sensitive entries. Returns nil if input is nil.
func redactHeaders(h map[string]string) map[string]string {
	if h == nil {
		return nil
	}
	out := make(map[string]string, min(len(h), maxHeaderCount))
	n := 0
	for k, v := range h {
		if n >= maxHeaderCount {
			break
		}
		lk := strings.ToLower(k)
		redact := false
		for _, prefix := range sensitiveHeaderPrefixes {
			if lk == prefix || strings.HasPrefix(lk, prefix+"-") {
				redact = true
				break
			}
		}
		if redact {
			out[k] = "[redacted]"
		} else if len(v) > maxHeaderValueLen {
			out[k] = v[:maxHeaderValueLen] + "…"
		} else {
			out[k] = v
		}
		n++
	}
	return out
}

// setTopLevelHost records rawURL's host as the target's top-level page for an
// explicit navigation (Navigate: a user or agent action). The host is always
// registered under the tab's scope. Page-started commits go through
// commitTopLevelHost instead. Cert policy follows the host either way.
func (t *Target) setTopLevelHost(ctx context.Context, rawURL string) {
	t.applyTopLevelHost(ctx, rawURL, false)
}

// commitTopLevelHost is setTopLevelHost for a commit the page started itself
// (frameNavigated: a redirect, a link, a history move). Chrome commits a URL
// even when the proxy refused its request, so a commit registers the host only
// when the scope already admits it (EgressProxy.commitAdmitted). A refused
// commit registers nothing, but still updates navHost and the cert policy.
func (t *Target) commitTopLevelHost(ctx context.Context, rawURL string) {
	t.applyTopLevelHost(ctx, rawURL, true)
}

// applyTopLevelHost is the shared body of setTopLevelHost and commitTopLevelHost.
// It updates the page host and the proxy registration, then applies Chrome's
// certificate check, ignored only while the page is on a loopback host
// (self-signed dev certs, parity with local mode's auto-allow) and enforced
// everywhere else. The cert policy runs only when the page host changed.
func (t *Target) applyTopLevelHost(ctx context.Context, rawURL string, pageStarted bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	hostport := net.JoinHostPort(strings.ToLower(u.Hostname()), port)

	t.mu.Lock()
	prev := t.navHost
	t.navHost = hostport
	t.mu.Unlock()

	// The proxy pointer is read under manager.mu and released before regMu.
	t.manager.mu.Lock()
	proxy := t.manager.proxy
	t.manager.mu.Unlock()
	if proxy != nil {
		t.registerTopLevel(proxy, hostport, pageStarted)
	}

	if prev == hostport {
		return
	}
	if err := t.applyCertPolicy(ctx); err != nil && t.manager.opts.Log != nil {
		t.manager.opts.Log.Printf("browse cdp: Security.setIgnoreCertificateErrors for %s: %v", hostport, err)
	}
}

// registerTopLevel makes this target's registration follow hostport. An
// explicit navigation is always admitted. A page-started commit is admitted
// only when the scope already admits it. The admission check runs BEFORE the
// previous registration is released, so a move inside one private literal
// (10.0.0.5:3000 to 10.0.0.5:8080) is admitted by the rule it replaces. A
// commit that is not admitted still releases the previous host, because the
// tab has left that page. That release is what starts the loopback return
// window for a login round trip. Only a host this target registered is released.
func (t *Target) registerTopLevel(proxy *EgressProxy, hostport string, pageStarted bool) {
	t.regMu.Lock()
	defer t.regMu.Unlock()
	if t.regClosed || t.registeredHost == hostport {
		return
	}
	admit := !pageStarted || proxy.commitAdmitted(t.scope, hostport)
	if t.registeredHost != "" {
		proxy.ReleaseHost(t.scope, t.registeredHost)
		t.registeredHost = ""
	}
	if !admit {
		return
	}
	proxy.AllowHost(t.scope, hostport)
	t.registeredHost = hostport
}

// applyCertPolicy tells Chrome whether to enforce certificates for the
// current top-level host: ignored on loopback (self-signed dev certs, parity
// with local mode's auto-allow) and on hosts the user explicitly trusted via
// the "Continue anyway" interstitial; enforced everywhere else.
func (t *Target) applyCertPolicy(ctx context.Context) error {
	t.mu.Lock()
	hostport := t.navHost
	t.mu.Unlock()
	hostname := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		hostname = h
	}
	ignore := isLoopbackHostname(hostname) || t.manager.isTrusted(t.stateKey, hostname, hostport)
	return t.conn.Call(ctx, t.sessionID, "Security.setIgnoreCertificateErrors", map[string]bool{"ignore": ignore}, nil)
}

// releaseTopLevelHost drops the egress registration when the target goes away.
// It releases only the host this target registered, and sets regClosed so that
// a later registration (an event racing the teardown) is a no-op.
func (t *Target) releaseTopLevelHost() {
	t.mu.Lock()
	t.navHost = ""
	t.mu.Unlock()

	t.manager.mu.Lock()
	proxy := t.manager.proxy
	t.manager.mu.Unlock()

	t.regMu.Lock()
	defer t.regMu.Unlock()
	t.regClosed = true
	host := t.registeredHost
	t.registeredHost = ""
	if host != "" && proxy != nil {
		proxy.ReleaseHost(t.scope, host)
	}
}

// isLoopbackHostname: "localhost", "*.localhost", or a loopback IP literal.
func isLoopbackHostname(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil && ip.IsLoopback()
}

// titlePollInterval is how often a target's page title is re-read. Chrome no
// longer emits Target.targetInfoChanged for a document.title change (measured
// on Chrome 157 headless: the event fires for a URL change, never for a title
// change, while Target.getTargetInfo still returns the live title), so the
// poll is the only live source. A var so tests can shorten it.
var titlePollInterval = 2 * time.Second

// startHandlers subscribes the tab's event handlers and enables request
// interception. In attach mode an error means the request guard is not on, so
// the caller must not use the tab: the subscriptions are already torn down.
func (t *Target) startHandlers() error {
	if t.conn == nil {
		return nil
	}
	// Screencast frames
	chFrame, c1 := t.conn.Subscribe(t.sessionID, "Page.screencastFrame")
	chNav, c2 := t.conn.Subscribe(t.sessionID, "Page.frameNavigated")
	chWithin, c3 := t.conn.Subscribe(t.sessionID, "Page.navigatedWithinDocument")
	chResp, c4 := t.conn.Subscribe(t.sessionID, "Network.responseReceived")
	chFail, c5 := t.conn.Subscribe(t.sessionID, "Network.loadingFailed")
	chReq, c6 := t.conn.Subscribe(t.sessionID, "Network.requestWillBeSent")
	chConsole, c7 := t.conn.Subscribe(t.sessionID, "Runtime.consoleAPICalled")
	chExc, c8 := t.conn.Subscribe(t.sessionID, "Runtime.exceptionThrown")
	chLog, c16 := t.conn.Subscribe(t.sessionID, "Log.entryAdded")
	// The proxy auth handler is launch-only: an attached browser's own proxy
	// answers its own challenges.
	var chAuth <-chan json.RawMessage
	c9 := func() {}
	if !t.attachMode() {
		chAuth, c9 = t.conn.SubscribeLossless(t.sessionID, "Fetch.authRequired")
	}
	chPaused, c10 := t.conn.SubscribeLossless(t.sessionID, "Fetch.requestPaused")
	chFinished, c11 := t.conn.Subscribe(t.sessionID, "Network.loadingFinished")
	chPerf, c12 := t.conn.Subscribe(t.sessionID, "Performance.metrics")
	chDialog, c13 := t.conn.SubscribeLossless(t.sessionID, "Page.javascriptDialogOpening")
	// Page.loadEventFired carries no frame id: it is the top document's load,
	// the first moment a freshly parsed <title> can be read. Probing there makes
	// a loaded page's title land immediately instead of at the next poll tick.
	chLoad, c14 := t.conn.Subscribe(t.sessionID, "Page.loadEventFired")
	// The login-state restore script reports each origin it applied through
	// this binding. Lossless, so a report is never dropped (attach_storage.go).
	// The vault observer's bindings arrive on this same subscription, routed
	// by name in handleBindingCalled.
	chBind, c15 := t.conn.SubscribeLossless(t.sessionID, "Runtime.bindingCalled")
	t.cancels = append(t.cancels, c1, c2, c3, c4, c5, c6, c7, c8, c9, c10, c11, c12, c13, c14, c15, c16)
	stop := make(chan struct{})
	t.mu.Lock()
	t.titleStop = stop
	t.mu.Unlock()
	go t.watchTitle(stop, titlePollInterval)
	t.networkJoinWait = networkResponseJoinWait
	t.pendingReqs = make(map[string]*pendingReq)
	t.completedReqs = make(map[string]*completedReq)
	t.perfMetrics = make(map[string]float64)
	t.startContextTracking()

	go t.handleScreencast(chFrame)
	go t.handleFrameNavigated(chNav)
	go t.handleNavigatedWithinDocument(chWithin)
	go t.handleResponseReceived(chResp)
	go t.handleLoadingFailed(chFail)
	go t.handleRequestWillBeSent(chReq)
	go t.handleLoadingFinished(chFinished)
	go t.handlePerformanceMetrics(chPerf)
	go t.handleConsole(chConsole)
	go t.handleLogEntry(chLog)
	go t.handleException(chExc)
	if !t.attachMode() {
		go t.handleAuthRequired(chAuth)
	}
	go t.handleRequestPaused(chPaused)
	go t.handleJavaScriptDialog(chDialog)
	go t.handleLoadEvent(chLoad)
	go t.handleBindingCalled(chBind)

	// Enable Fetch auth handling (proxy 407). Must be after the subscriptions
	// above so no auth challenge is missed before the handler is live. Also
	// handle requestPaused for any patterns Chrome may emit (the handler just
	// continues the request).
	if t.attachMode() {
		// Attach mode guards the page and every child session. Fetch failing
		// means requests would run unjudged, so the attach fails.
		if err := t.enableGuard(t.sessionID); err != nil {
			t.stopHandlers()
			return err
		}
	} else {
		_ = t.conn.Call(context.Background(), t.sessionID, "Fetch.enable", map[string]any{"handleAuthRequests": true}, nil)
	}

	// Learn main frame via getFrameTree async
	go func() {
		var res struct {
			FrameTree struct {
				Frame struct {
					ID string `json:"id"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		_ = t.conn.Call(context.Background(), t.sessionID, "Page.getFrameTree", nil, &res)
		if res.FrameTree.Frame.ID != "" {
			t.mu.Lock()
			if t.mainFrameID == "" {
				t.mainFrameID = res.FrameTree.Frame.ID
			}
			t.mu.Unlock()
		}
	}()
	return nil
}

func (t *Target) handleScreencast(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			Data      string `json:"data"`
			SessionID int    `json:"sessionId"`
			Metadata  struct {
				DeviceWidth  uint32 `json:"deviceWidth"`
				DeviceHeight uint32 `json:"deviceHeight"`
			} `json:"metadata"`
		}
		_ = json.Unmarshal(raw, &ev)
		data, err := base64.StdEncoding.DecodeString(ev.Data)
		if err != nil {
			// try raw bytes as fallback
			data = []byte(ev.Data)
		}
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Frame(ev.Metadata.DeviceWidth, ev.Metadata.DeviceHeight, data)
		}
		// Ack after sink returns
		_ = t.conn.Call(context.Background(), t.sessionID, "Page.screencastFrameAck", map[string]int{"sessionId": ev.SessionID}, nil)
	}
}

func (t *Target) handleFrameNavigated(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		_ = json.Unmarshal(raw, &ev)
		isMain := ev.Frame.ParentID == ""
		if isMain {
			t.mu.Lock()
			if t.mainFrameID == "" {
				t.mainFrameID = ev.Frame.ID
			}
			isMainKnown := t.mainFrameID == ev.Frame.ID
			if isMainKnown {
				t.mainFrameGen++
			}
			t.mu.Unlock()
			if !isMainKnown {
				continue
			}
			// Check scheme. Allow Chrome's internal navigation-error page
			// (chrome-error://chromewebdata/) through: it is what Chrome renders
			// when a load fails (proxy/TLS/DNS error). The real error is already
			// emitted via Network.loadingFailed; blanking the page here would
			// both hide that error and misreport it as "unsupported URL scheme".
			if isHTTPSScheme(ev.Frame.URL) {
				// Redirect / link click / history: Chrome moved the top-level
				// page itself; keep the egress + cert policy in step.
				t.commitTopLevelHost(context.Background(), ev.Frame.URL)
			}
			if ev.Frame.URL != "" && !isHTTPSScheme(ev.Frame.URL) && !strings.HasPrefix(ev.Frame.URL, "about:") && !strings.HasPrefix(ev.Frame.URL, "chrome-error://") {
				// Navigate to about:blank and emit error
				_ = t.conn.Call(context.Background(), t.sessionID, "Page.navigate", map[string]string{"url": "about:blank"}, nil)
				t.manager.emitNav(NavEvent{StateKey: t.stateKey, Error: "unsupported URL scheme"})
			}
		}
	}
}

func (t *Target) handleNavigatedWithinDocument(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			FrameID string `json:"frameId"`
			URL     string `json:"url"`
		}
		_ = json.Unmarshal(raw, &ev)
		t.mu.Lock()
		mainID := t.mainFrameID
		t.mu.Unlock()
		if mainID != "" && ev.FrameID != mainID {
			continue
		}
		t.manager.emitNav(NavEvent{StateKey: t.stateKey, URL: ev.URL, Status: 200, Kind: "same-document"})
	}
}

func (t *Target) handleResponseReceived(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.onResponseReceived(raw)
	}
}

// onResponseReceived stores the response on the tracked request, creating a
// placeholder if the response was processed before requestWillBeSent. The
// recording and main-frame nav run even for an already emitted id.
func (t *Target) onResponseReceived(raw json.RawMessage) {
	var ev struct {
		RequestID string `json:"requestId"`
		Type      string `json:"type"`
		FrameID   string `json:"frameId"`
		Response  struct {
			URL     string            `json:"url"`
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
		} `json:"response"`
	}
	_ = json.Unmarshal(raw, &ev)
	t.recordResponseReceived(raw)
	t.mu.Lock()
	mainID := t.mainFrameID
	t.mu.Unlock()
	if ev.Type == "Document" && (mainID == "" || ev.FrameID == mainID) {
		if mainID == "" {
			t.mu.Lock()
			t.mainFrameID = ev.FrameID
			t.mu.Unlock()
		}
		t.manager.emitNav(NavEvent{StateKey: t.stateKey, URL: ev.Response.URL, Status: ev.Response.Status})
	}
	blocked := ""
	for k, v := range ev.Response.Headers {
		if strings.EqualFold(k, "X-Ocode-Blocked") {
			blocked = v
			break
		}
	}
	t.pendingMu.Lock()
	if t.recentlyEmittedLocked(ev.RequestID) {
		t.pendingMu.Unlock()
		return
	}
	pr := t.pendingForLocked(ev.RequestID)
	pr.ResponseStatus = ev.Response.Status
	pr.ResponseHeaders = redactHeaders(ev.Response.Headers)
	pr.Blocked = blocked
	for k, v := range ev.Response.Headers {
		if strings.EqualFold(k, "content-type") {
			pr.ContentType = v
			break
		}
	}
	pr.Responded = true
	ready := t.takeIfReadyLocked(ev.RequestID, pr)
	durMs := pr.durationMs()
	t.pendingMu.Unlock()
	if ready {
		t.emitNetworkRow(ev.RequestID, pr, durMs)
	}
}

// onLoadingFailed joins the failure like loadingFinished, so the row waits for
// requestWillBeSent and a late response cannot leave an orphan.
func (t *Target) onLoadingFailed(raw json.RawMessage) {
	t.recordLoadingFailed(raw)
	var ev struct {
		RequestID     string  `json:"requestId"`
		Timestamp     float64 `json:"timestamp"`
		Type          string  `json:"type"`
		FrameID       string  `json:"frameId"`
		ErrorText     string  `json:"errorText"`
		BlockedReason string  `json:"blockedReason"`
		Canceled      bool    `json:"canceled"`
	}
	_ = json.Unmarshal(raw, &ev)
	t.mu.Lock()
	mainID := t.mainFrameID
	t.mu.Unlock()
	isMain := ev.Type == "Document" && (mainID == "" || ev.FrameID == mainID)
	if isMain {
		errText := ev.ErrorText
		if strings.Contains(errText, "ERR_TUNNEL_CONNECTION_FAILED") || strings.Contains(errText, "ERR_PROXY_CONNECTION_FAILED") {
			errText = errText + " not reachable from Chrome mode — open externally"
		}
		if strings.Contains(errText, "ERR_CERT_") || strings.Contains(errText, "ERR_SSL_") {
			errText = "TLS certificate not trusted — " + errText
		}
		t.manager.emitNav(NavEvent{StateKey: t.stateKey, Error: errText, Status: 0})
	}
	blocked := ""
	if strings.Contains(ev.ErrorText, "ERR_TUNNEL_CONNECTION_FAILED") || ev.BlockedReason != "" {
		if strings.Contains(ev.ErrorText, "ERR_TUNNEL") || strings.Contains(ev.ErrorText, "ERR_PROXY") {
			blocked = "private address"
		} else if ev.BlockedReason != "" {
			blocked = ev.BlockedReason
		}
	}
	t.pendingMu.Lock()
	if t.recentlyEmittedLocked(ev.RequestID) {
		t.pendingMu.Unlock()
		return
	}
	pr := t.pendingForLocked(ev.RequestID)
	pr.Finished = true
	pr.Failed = true
	pr.FailBlocked = blocked
	pr.finishTS = ev.Timestamp
	ready := t.takeIfReadyLocked(ev.RequestID, pr)
	durMs := pr.durationMs()
	t.pendingMu.Unlock()
	if ready {
		t.emitNetworkRow(ev.RequestID, pr, durMs)
		return
	}
	time.AfterFunc(t.networkJoinWait, func() {
		t.emitPendingWithoutResponse(ev.RequestID, pr)
	})
}

func (t *Target) handleLoadingFailed(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.onLoadingFailed(raw)
	}
}

func (t *Target) handleRequestWillBeSent(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.onRequestWillBeSent(raw)
	}
}

// onRequestWillBeSent merges request details into the entry for the id. A
// redirect reuses the id, so the merge also covers an entry whose final-hop
// response and finish already arrived.
func (t *Target) onRequestWillBeSent(raw json.RawMessage) {
	t.recordRequestWillBeSent(raw)
	var ev struct {
		RequestID string  `json:"requestId"`
		Timestamp float64 `json:"timestamp"`
		Request   struct {
			URL      string            `json:"url"`
			Method   string            `json:"method"`
			Headers  map[string]string `json:"headers"`
			PostData string            `json:"postData"`
		} `json:"request"`
	}
	_ = json.Unmarshal(raw, &ev)
	now := time.Now()
	postData := ev.Request.PostData
	if len(postData) > maxPostDataLen {
		postData = postData[:maxPostDataLen] + "…"
	}
	t.pendingMu.Lock()
	if t.recentlyEmittedLocked(ev.RequestID) {
		t.pendingMu.Unlock()
		return
	}
	pr := t.pendingForLocked(ev.RequestID)
	pr.Method = ev.Request.Method
	pr.URL = ev.Request.URL
	pr.RequestHeaders = redactHeaders(ev.Request.Headers)
	pr.PostData = postData
	pr.StartTime = now
	pr.startTS = ev.Timestamp
	pr.Sent = true
	ready := t.takeIfReadyLocked(ev.RequestID, pr)
	durMs := pr.durationMs()
	t.pendingMu.Unlock()
	if ready {
		t.emitNetworkRow(ev.RequestID, pr, durMs)
	}
}

func (t *Target) handleLoadingFinished(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.onLoadingFinished(raw)
	}
}

// onLoadingFinished marks the request complete. The row is emitted only when
// the request and response events are also known, whichever order they
// arrived in; a bounded fallback covers a dropped event.
func (t *Target) onLoadingFinished(raw json.RawMessage) {
	t.recordLoadingFinished(raw)
	var ev struct {
		RequestID         string  `json:"requestId"`
		Timestamp         float64 `json:"timestamp"`
		EncodedDataLength int64   `json:"encodedDataLength"`
	}
	_ = json.Unmarshal(raw, &ev)
	t.pendingMu.Lock()
	if t.recentlyEmittedLocked(ev.RequestID) {
		t.pendingMu.Unlock()
		return
	}
	pr := t.pendingForLocked(ev.RequestID)
	pr.Finished = true
	pr.finishTS = ev.Timestamp
	pr.Size = ev.EncodedDataLength
	ready := t.takeIfReadyLocked(ev.RequestID, pr)
	durMs := pr.durationMs()
	t.pendingMu.Unlock()
	if ready {
		t.emitNetworkRow(ev.RequestID, pr, durMs)
		return
	}
	time.AfterFunc(t.networkJoinWait, func() {
		t.emitPendingWithoutResponse(ev.RequestID, pr)
	})
}

// networkResponseJoinWait bounds how long a completed request waits for a
// response event. Subscribe is lossy, so a missing response must not leave the
// row unemitted forever. A var so tests can shorten it.
// shortcut: a response later than this arrives after the row is emitted with
// status 0; upgrade to a per-request wait when CDP event order is guaranteed.
var networkResponseJoinWait = 100 * time.Millisecond

// emitPendingWithoutResponse is the bounded fallback for a finished request
// whose response event was lost. The pointer check stops it from acting on an
// entry that was already emitted and recreated under the same id.
func (t *Target) emitPendingWithoutResponse(requestID string, pr *pendingReq) {
	t.pendingMu.Lock()
	current, ok := t.pendingReqs[requestID]
	if !ok || current != pr || !pr.Finished {
		t.pendingMu.Unlock()
		return
	}
	delete(t.pendingReqs, requestID)
	t.markEmittedLocked(requestID, time.Now())
	durMs := pr.durationMs()
	t.pendingMu.Unlock()
	t.emitNetworkRow(requestID, pr, durMs)
}

// emitNetworkRow sends one completed-request row. A failed request keeps the
// failed shape (status 0, no response fields) and is not kept for body lookup.
func (t *Target) emitNetworkRow(requestID string, pr *pendingReq, durMs int64) {
	t.mu.Lock()
	sink := t.sink
	t.mu.Unlock()
	if sink == nil {
		return
	}
	ne := NetworkEvent{
		RequestID:      requestID,
		TS:             time.Now().UnixMilli(),
		Method:         pr.Method,
		URL:            pr.URL,
		DurationMs:     durMs,
		RequestHeaders: pr.RequestHeaders,
	}
	if pr.Failed {
		ne.Blocked = pr.FailBlocked
		sink.Network(ne)
		return
	}
	ne.Size = pr.Size
	ne.Status = pr.ResponseStatus
	ne.ResponseHeaders = pr.ResponseHeaders
	ne.ContentType = pr.ContentType
	ne.Blocked = pr.Blocked
	ne.PostData = pr.PostData
	t.completedMu.Lock()
	t.completedReqs[requestID] = &completedReq{
		Method:          pr.Method,
		URL:             pr.URL,
		RequestHeaders:  pr.RequestHeaders,
		PostData:        pr.PostData,
		ResponseStatus:  pr.ResponseStatus,
		ResponseHeaders: pr.ResponseHeaders,
		ContentType:     pr.ContentType,
		Size:            pr.Size,
	}
	if len(t.completedReqs) > maxCompletedReqs {
		for id := range t.completedReqs {
			delete(t.completedReqs, id)
			break
		}
	}
	t.completedMu.Unlock()
	sink.Network(ne)
}

// GetResponseBody fetches the response body for a completed request on demand.
// Returns the body text, whether it's base64-encoded, and whether it was truncated.
// Must be called from the target's goroutine context (has access to conn).
func (t *Target) GetResponseBody(ctx context.Context, requestID string) (body string, isBase64 bool, truncated bool, err error) {
	// Check completed cache first.
	t.completedMu.Lock()
	cr, ok := t.completedReqs[requestID]
	t.completedMu.Unlock()
	if !ok {
		return "", false, false, fmt.Errorf("request %s not found or expired", requestID)
	}
	// Skip body fetch for non-text content types.
	ct := cr.ContentType
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "font/") ||
		strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "application/octet-stream") {
		return "", false, false, nil
	}
	// Fetch via CDP.
	t.mu.Lock()
	conn := t.conn
	sid := t.sessionID
	t.mu.Unlock()
	if conn == nil {
		return "", false, false, fmt.Errorf("no CDP connection")
	}
	var result struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	err = conn.Call(ctx, sid, "Network.getResponseBody", map[string]any{
		"requestId": requestID,
	}, &result)
	if err != nil {
		return "", false, false, fmt.Errorf("getResponseBody: %w", err)
	}
	body = result.Body
	isBase64 = result.Base64Encoded
	if len(body) > maxResponseBodyLen {
		body = body[:maxResponseBodyLen] + "…"
		truncated = true
	}
	return body, isBase64, truncated, nil
}

// handlePerformanceMetrics processes CDP Performance.metrics events.
func (t *Target) handlePerformanceMetrics(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			Metrics []struct {
				Name  string  `json:"name"`
				Value float64 `json:"value"`
			} `json:"metrics"`
		}
		_ = json.Unmarshal(raw, &ev)
		t.perfMu.Lock()
		for _, m := range ev.Metrics {
			t.perfMetrics[m.Name] = m.Value
		}
		t.perfMu.Unlock()
		// Forward to sink for frontend consumption.
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Performance(t.getPerformanceSnapshot())
		}
	}
}

// PerfSnapshot returns a copy of the current performance metrics
// (JSHeapUsedSize, TaskDuration, ...). Safe for concurrent use.
func (t *Target) PerfSnapshot() map[string]float64 { return t.getPerformanceSnapshot() }

// getPerformanceSnapshot returns a copy of the current performance metrics.
func (t *Target) getPerformanceSnapshot() map[string]float64 {
	t.perfMu.Lock()
	defer t.perfMu.Unlock()
	snap := make(map[string]float64, len(t.perfMetrics))
	for k, v := range t.perfMetrics {
		snap[k] = v
	}
	return snap
}

func (t *Target) handleConsole(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.recordConsoleAPI(raw)
		var ev struct {
			Type string `json:"type"`
			Args []struct {
				Value       *string `json:"value"`
				Description *string `json:"description"`
			} `json:"args"`
			Timestamp float64 `json:"timestamp"`
		}
		_ = json.Unmarshal(raw, &ev)
		level := ev.Type
		switch level {
		case "warning":
			level = "warn"
		case "log", "info", "error", "debug", "warn":
		default:
			level = "log"
		}
		args := make([]string, 0, len(ev.Args))
		for _, a := range ev.Args {
			if a.Value != nil {
				args = append(args, *a.Value)
			} else if a.Description != nil {
				args = append(args, *a.Description)
			}
		}
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Console(ConsoleEvent{Level: level, Args: args, TS: int64(ev.Timestamp)})
		}
	}
}

// handleLogEntry forwards Log.entryAdded entries (browser-generated messages)
// to the sink under the same closed level set as page console calls.
func (t *Target) handleLogEntry(ch <-chan json.RawMessage) {
	for raw := range ch {
		e, ok := t.recordLogEntry(raw)
		if !ok || e.Text == "" {
			continue
		}
		level := consoleLevel(e.Level)
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Console(ConsoleEvent{Level: level, Args: []string{e.Text}, TS: int64(e.Timestamp)})
		}
	}
}

func (t *Target) handleException(ch <-chan json.RawMessage) {
	for raw := range ch {
		t.recordException(raw)
		var ev struct {
			ExceptionDetails struct {
				Text      string `json:"text"`
				Exception *struct {
					Description string `json:"description"`
				} `json:"exception"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
			} `json:"exceptionDetails"`
			Timestamp float64 `json:"timestamp"`
		}
		_ = json.Unmarshal(raw, &ev)
		text := ev.ExceptionDetails.Text
		if ev.ExceptionDetails.Exception != nil && ev.ExceptionDetails.Exception.Description != "" {
			text = ev.ExceptionDetails.Exception.Description
		}
		if ev.ExceptionDetails.URL != "" {
			text = fmt.Sprintf("%s (%s:%d)", text, ev.ExceptionDetails.URL, ev.ExceptionDetails.LineNumber)
		}
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Console(ConsoleEvent{Level: "error", Args: []string{text}, TS: int64(ev.Timestamp)})
		}
	}
}

// handleAuthRequired answers a proxy challenge with this tab's SCOPED username
// (proxyUser), never the base one, so the browser context authenticates as its
// own scope. Launch mode only: no other path answers Fetch.authRequired.
func (t *Target) handleAuthRequired(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			RequestID     string `json:"requestId"`
			AuthChallenge struct {
				Source string `json:"source"` // "Server" | "Proxy"
			} `json:"authChallenge"`
		}
		_ = json.Unmarshal(raw, &ev)
		_ = json.Unmarshal(raw, &ev)
		if ev.AuthChallenge.Source == "Proxy" && t.proxyUser != "" {
			_ = t.conn.Call(context.Background(), t.sessionID, "Fetch.continueWithAuth", map[string]any{
				"requestId": ev.RequestID,
				"authChallengeResponse": map[string]string{
					"response": "ProvideCredentials",
					"username": t.proxyUser,
					"password": t.proxyPass,
				},
			}, nil)
		} else {
			_ = t.conn.Call(context.Background(), t.sessionID, "Fetch.continueWithAuth", map[string]any{
				"requestId":             ev.RequestID,
				"authChallengeResponse": map[string]string{"response": "Default"},
			}, nil)
		}
	}
}

func (t *Target) handleRequestPaused(ch <-chan json.RawMessage) {
	t.answerPaused(t.sessionID, ch)
}

// answerPaused answers each Fetch.requestPaused on sid. Launch mode answers in
// order, as it always has. Attach mode answers each request on its own
// goroutine, so one slow decision cannot hold up the requests behind it.
func (t *Target) answerPaused(sid string, ch <-chan json.RawMessage) {
	for raw := range ch {
		if !t.attachMode() {
			continuePaused(t.conn, sid, raw)
			continue
		}
		raw := raw
		crashguard.Go(func() { t.judgePaused(sid, raw) })
	}
}

// pausedRequest is the part of a Fetch.requestPaused event the handler reads.
type pausedRequest struct {
	RequestID string `json:"requestId"`
	Request   struct {
		URL string `json:"url"`
	} `json:"request"`
}

func continuePaused(conn *Conn, sid string, raw json.RawMessage) {
	var ev pausedRequest
	_ = json.Unmarshal(raw, &ev)
	_ = conn.Call(context.Background(), sid, "Fetch.continueRequest", map[string]string{"requestId": ev.RequestID}, nil)
}

// judgePaused answers one paused request in attach mode: failed when
// blockedRequest says so, continued otherwise. Every path sends exactly one
// answer, and blockedRequest never errors, so a request is never left paused.
func (t *Target) judgePaused(sid string, raw json.RawMessage) {
	var ev pausedRequest
	_ = json.Unmarshal(raw, &ev)
	if ev.RequestID == "" {
		return
	}
	if blockedRequest(context.Background(), t.manager.resolveHost, ev.Request.URL) {
		_ = t.conn.Call(context.Background(), sid, "Fetch.failRequest",
			map[string]string{"requestId": ev.RequestID, "errorReason": "BlockedByClient"}, nil)
		return
	}
	_ = t.conn.Call(context.Background(), sid, "Fetch.continueRequest", map[string]string{"requestId": ev.RequestID}, nil)
}

// enableGuard turns on request interception and auto-attach for sid in attach
// mode. The child subscription is taken first, so no child attachment is
// missed. Auto-attach holds each child (waitForDebuggerOnStart) until
// guardChild has enabled it.
func (t *Target) enableGuard(sid string) error {
	children, cancel := t.conn.SubscribeLossless(sid, "Target.attachedToTarget")
	t.addCancel(cancel)
	crashguard.Go(func() { t.handleChildAttached(children) })
	bg := context.Background()
	if err := t.conn.Call(bg, sid, "Fetch.enable", map[string]any{"patterns": []map[string]string{{"urlPattern": "*"}}}, nil); err != nil {
		return fmt.Errorf("cdp: attach: Fetch.enable on %s: %w", sid, err)
	}
	if err := t.conn.Call(bg, sid, "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}, nil); err != nil {
		return fmt.Errorf("cdp: attach: Target.setAutoAttach on %s: %w", sid, err)
	}
	return nil
}

func (t *Target) handleChildAttached(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(raw, &ev)
		if ev.SessionID != "" {
			t.guardChild(ev.SessionID)
		}
	}
}

// guardChild gives an auto-attached child (iframe, worker) the same guard as
// the page, then lets it run. A child that cannot be guarded is detached
// instead, so it never runs unjudged.
func (t *Target) guardChild(sid string) {
	paused, cancelPaused := t.conn.SubscribeLossless(sid, "Fetch.requestPaused")
	t.addCancel(cancelPaused)
	crashguard.Go(func() { t.answerPaused(sid, paused) })
	if err := t.enableGuard(sid); err != nil {
		cancelPaused()
		_ = t.conn.Call(context.Background(), "", "Target.detachFromTarget", map[string]string{"sessionId": sid}, nil)
		return
	}
	_ = t.conn.Call(context.Background(), sid, "Runtime.runIfWaitingForDebugger", nil, nil)
}

// addCancel records a subscription cancel for stopHandlers. A subscription
// taken after the target has stopped is cancelled at once.
func (t *Target) addCancel(c func()) {
	t.mu.Lock()
	stopped := t.titleStopped
	if !stopped {
		t.cancels = append(t.cancels, c)
	}
	t.mu.Unlock()
	if stopped {
		c()
	}
}

// Navigation and input methods

func (t *Target) Navigate(ctx context.Context, url string) error {
	if !isHTTPSScheme(url) {
		return ErrBadScheme
	}
	t.bumpNavigationGen()
	t.setTopLevelHost(ctx, url)
	// Emit "loading" BEFORE the call: Chrome answers Page.navigate only once
	// the navigation commits, which can be after Network.responseReceived has
	// already emitted the document status. Emitting afterwards would land the
	// Status 0 last and pin the SPA on loading=true forever.
	t.manager.emitNav(NavEvent{StateKey: t.stateKey, URL: url, Status: 0})
	if err := t.conn.Call(ctx, t.sessionID, "Page.navigate", map[string]string{"url": url}, nil); err != nil {
		t.manager.emitNav(NavEvent{StateKey: t.stateKey, URL: url, Error: err.Error()})
		return err
	}
	return nil
}

func (t *Target) Back(ctx context.Context) error {
	return t.navHistory(ctx, -1)
}
func (t *Target) Forward(ctx context.Context) error {
	return t.navHistory(ctx, 1)
}
func (t *Target) navHistory(ctx context.Context, delta int) error {
	var res struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID  int    `json:"id"`
			URL string `json:"url"`
		} `json:"entries"`
	}
	if err := t.conn.Call(ctx, t.sessionID, "Page.getNavigationHistory", nil, &res); err != nil {
		return err
	}
	targetIdx := res.CurrentIndex + delta
	if targetIdx < 0 || targetIdx >= len(res.Entries) {
		return nil
	}
	t.bumpNavigationGen()
	return t.conn.Call(ctx, t.sessionID, "Page.navigateToHistoryEntry", map[string]int{"entryId": res.Entries[targetIdx].ID}, nil)
}

func (t *Target) Reload(ctx context.Context) error {
	t.bumpNavigationGen()
	return t.conn.Call(ctx, t.sessionID, "Page.reload", nil, nil)
}

// NavigationGen returns a counter that changes whenever the top-level document
// changes (or a navigation is requested). The DevConsole eval queue stamps it
// at submission so a queued script does not run after the page changed.
func (t *Target) NavigationGen() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mainFrameGen
}

func (t *Target) bumpNavigationGen() {
	t.mu.Lock()
	t.mainFrameGen++
	t.mu.Unlock()
}

// ScrollY reports the page's current vertical scroll offset in CSS pixels.
func (t *Target) ScrollY(ctx context.Context) (float64, error) {
	var res struct {
		Result struct {
			Value float64 `json:"value"`
		} `json:"result"`
	}
	if err := t.conn.Call(ctx, t.sessionID, "Runtime.evaluate",
		map[string]any{"expression": "window.scrollY", "returnByValue": true}, &res); err != nil {
		return 0, err
	}
	return res.Result.Value, nil
}

// ScrollTo sets the page's scroll offset in CSS pixels.
func (t *Target) ScrollTo(ctx context.Context, x, y float64) error {
	expr := fmt.Sprintf("window.scrollTo(%f, %f)", x, y)
	return t.conn.Call(ctx, t.sessionID, "Runtime.evaluate",
		map[string]any{"expression": expr, "returnByValue": true}, nil)
}

// PerfStart resumes performance-metrics collection (Performance.enable).
// Attach enables the domain by default; this re-enables after a PerfStop.
// Stop means "stop collecting events" — the last snapshot is kept, nothing
// is erased or finalized (these are live counters, not a trace recording).
func (t *Target) PerfStart(ctx context.Context) error {
	if err := t.conn.Call(ctx, t.sessionID, "Performance.enable", nil, nil); err != nil {
		return err
	}
	t.mu.Lock()
	t.perfRecording = true
	t.mu.Unlock()
	return nil
}

// PerfStop pauses performance-metrics collection (Performance.disable).
// The last snapshot is kept so the panel still shows data while paused.
func (t *Target) PerfStop(ctx context.Context) error {
	if err := t.conn.Call(ctx, t.sessionID, "Performance.disable", nil, nil); err != nil {
		return err
	}
	t.mu.Lock()
	t.perfRecording = false
	t.mu.Unlock()
	return nil
}

// PerfRecording reports the authoritative collection state.
func (t *Target) PerfRecording() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.perfRecording
}

func (t *Target) Resize(ctx context.Context, w, h int, dpr float64) error {
	t.mu.Lock()
	t.vpW = w
	t.vpH = h
	t.vpDPR = dpr
	zoom := t.zoom
	t.mu.Unlock()
	return t.applyViewportAt(ctx, zoom)
}

// SetZoom applies a page zoom factor (clamped to 25%–500%) to the stored
// viewport and re-emits device metrics. An unsized target stores the factor for
// the next Resize; a factor the layout already has is a no-op.
func (t *Target) SetZoom(ctx context.Context, factor float64) error {
	factor = math.Min(5, math.Max(0.25, factor))
	t.mu.Lock()
	if t.zoomApplied && t.zoom == factor {
		// The SPA re-sends its zoom on every socket open; re-applying an
		// unchanged factor would restart the screencast for nothing.
		t.mu.Unlock()
		return nil
	}
	if (t.vpW == 0 || t.vpH == 0) && t.device == nil {
		// Nothing is laid out yet; Resize applies this factor later.
		t.zoom = factor
		t.mu.Unlock()
		return nil
	}
	t.mu.Unlock()
	return t.applyViewportAt(ctx, factor)
}

// SetDevice selects a mobile device preset (nil clears it back to responsive
// mode) and re-applies the viewport. A preset survives resize and zoom; the
// touch emulation and the user agent follow it: a mobile preset turns both on,
// clearing it turns both off. A failed metrics call rolls the preset back. A
// failed touch or user-agent call keeps the new layout and preset and returns
// the error; the next SetDevice with the same preset retries that step.
func (t *Target) SetDevice(ctx context.Context, dev *DeviceViewport) error {
	t.mu.Lock()
	if t.deviceAppliedLocked(dev) {
		// The SPA re-sends its device on every socket open. Re-applying an
		// unchanged preset would restart the screencast, and clearing it would
		// switch off touch emulation that a touch host turned on.
		t.mu.Unlock()
		return nil
	}
	prev := t.device
	t.device = dev
	zoom := t.zoom
	t.mu.Unlock()
	if err := t.applyViewportAt(ctx, zoom); err != nil {
		t.mu.Lock()
		t.device = prev
		t.mu.Unlock()
		return err
	}
	return t.applyDeviceExtras(ctx, dev)
}

// deviceAppliedLocked reports whether dev is already fully in force: the same
// preset, the user agent it wants, and, for a mobile preset, touch emulation on.
// A nil dev does not check touch emulation, since a touch host may have turned
// it on. Caller holds t.mu.
func (t *Target) deviceAppliedLocked(dev *DeviceViewport) bool {
	if (t.device == nil) != (dev == nil) {
		return false
	}
	wantUA := ""
	if dev != nil {
		if *t.device != *dev {
			return false
		}
		wantUA = dev.UserAgent
		if t.touchEmulated != dev.Mobile {
			return false
		}
	}
	return t.uaOverride == wantUA
}

// applyDeviceExtras turns touch emulation and the user-agent override on for
// a mobile preset and off when it is cleared. They are separate CDP commands
// from device metrics, so a failure here does not undo the layout.
func (t *Target) applyDeviceExtras(ctx context.Context, dev *DeviceViewport) error {
	mobile := dev != nil && dev.Mobile
	if err := t.SetTouchEmulation(ctx, mobile); err != nil {
		return err
	}
	t.mu.Lock()
	prevUA := t.uaOverride
	nextUA, platform := "", ""
	if dev != nil {
		nextUA, platform = dev.UserAgent, dev.Platform
	}
	t.mu.Unlock()
	if nextUA == "" && prevUA == "" {
		return nil
	}
	params := map[string]any{"userAgent": nextUA}
	if nextUA != "" {
		// Chrome rejects a PARTIAL userAgentMetadata (-32602 Invalid
		// parameters) and only the full shape updates
		// navigator.userAgentData.mobile, so every field is sent. The
		// top-level platform is separate: it is what navigator.platform reads
		// (metadata.platform does not change it). Verified against real Chrome.
		meta := map[string]any{
			"mobile": mobile, "brands": []any{}, "fullVersion": "120.0.0.0",
			"platform": "", "platformVersion": "", "architecture": "", "model": "",
		}
		if platform != "" {
			meta["platform"] = platform
			params["platform"] = platform
		}
		params["userAgentMetadata"] = meta
	}
	if err := t.conn.Call(ctx, t.sessionID, "Emulation.setUserAgentOverride", params, nil); err != nil {
		// Commit the override only once Chrome accepted it, so uaOverride keeps
		// describing what the page really has and a retry is not skipped.
		return err
	}
	t.mu.Lock()
	t.uaOverride = nextUA
	t.mu.Unlock()
	return nil
}

// SetTouchEmulation enables or disables touch emulation. Disabling also clears
// the "already enabled" flag, so a later touch re-enables it.
func (t *Target) SetTouchEmulation(ctx context.Context, enabled bool) error {
	t.mu.Lock()
	changed := t.touchEmulated != enabled
	t.touchEmulated = enabled
	t.mu.Unlock()
	if !changed {
		return nil
	}
	params := map[string]any{"enabled": enabled}
	if enabled {
		params["maxTouchPoints"] = 5
	}
	if err := t.conn.Call(ctx, t.sessionID, "Emulation.setTouchEmulationEnabled", params, nil); err != nil {
		t.mu.Lock()
		t.touchEmulated = !enabled
		t.mu.Unlock()
		return err
	}
	return nil
}

// applyViewportAt lays the stored viewport out at zoom and keeps the screencast
// at full pixel size. It commits the factor the moment device metrics are
// accepted, so InputScale matches the layout even if the screencast restart
// afterwards fails. A device preset replaces the panel size as the layout.
func (t *Target) applyViewportAt(ctx context.Context, zoom float64) error {
	t.mu.Lock()
	w, h, dpr := t.vpW, t.vpH, t.vpDPR
	var dev *DeviceViewport
	if t.device != nil {
		d := *t.device
		dev = &d
		w, h, dpr = d.W, d.H, d.DPR
	}
	t.mu.Unlock()
	if zoom == 0 {
		zoom = 1
	}
	maxW := int(float64(w) * dpr)
	maxH := int(float64(h) * dpr)
	if maxW == 0 {
		maxW = w
	}
	if maxH == 0 {
		maxH = h
	}
	params := map[string]any{
		"width":             int(math.Round(float64(w) / zoom)),
		"height":            int(math.Round(float64(h) / zoom)),
		"deviceScaleFactor": dpr * zoom,
		"mobile":            dev != nil && dev.Mobile,
	}
	if dev != nil {
		sw, sh := dev.ScreenW, dev.ScreenH
		if sw == 0 || sh == 0 {
			sw, sh = dev.W, dev.H
		}
		params["screenWidth"] = sw
		params["screenHeight"] = sh
		if dev.Orientation != "" {
			params["screenOrientation"] = screenOrientation(dev.Orientation)
		}
	}
	if err := t.conn.Call(ctx, t.sessionID, "Emulation.setDeviceMetricsOverride", params, nil); err != nil {
		return err
	}
	t.mu.Lock()
	t.zoom = zoom
	t.zoomApplied = true
	t.mu.Unlock()
	return t.restartScreencastWith(ctx, maxW, maxH)
}

// SetNetworkConditions applies a network throttling preset (nil clears it) and
// keeps it for the target's lifetime: Chrome holds the conditions across
// navigations, so only a changed preset is sent. A failed call keeps the old
// preset, and the next call with the same preset retries it.
// shortcut: throttles the page session only, auto-attached child sessions
// (iframes, workers) keep full speed; apply per child if their traffic must
// be throttled too.
func (t *Target) SetNetworkConditions(ctx context.Context, nc *NetworkConditions) error {
	t.mu.Lock()
	if (t.netThrottle == nil) == (nc == nil) && (nc == nil || *t.netThrottle == *nc) {
		t.mu.Unlock()
		return nil
	}
	t.mu.Unlock()
	var params map[string]any
	if nc == nil {
		params = map[string]any{"offline": false, "latency": 0, "downloadThroughput": -1, "uploadThroughput": -1}
	} else {
		params = map[string]any{
			"offline":            false,
			"latency":            nc.Latency,
			"downloadThroughput": nc.DownloadThroughput,
			"uploadThroughput":   nc.UploadThroughput,
		}
	}
	if err := t.conn.Call(ctx, t.sessionID, "Network.emulateNetworkConditions", params, nil); err != nil {
		return err
	}
	// Commit only once Chrome accepted it, so a retry is not skipped by the guard.
	t.mu.Lock()
	t.netThrottle = nc
	t.mu.Unlock()
	return nil
}

// screenOrientation is the CDP ScreenOrientation for an orientation name.
func screenOrientation(orientation string) map[string]any {
	if orientation == "landscape" {
		return map[string]any{"type": "landscapePrimary", "angle": 90}
	}
	return map[string]any{"type": "portraitPrimary", "angle": 0}
}

// Touch forwards touch contacts (Input.dispatchTouchEvent), enabling touch
// emulation on first use so Chrome accepts them and the page sees a
// touch-capable device.
func (t *Target) Touch(ctx context.Context, ev TouchEvent) error {
	if err := t.SetTouchEmulation(ctx, true); err != nil {
		return err
	}
	var typ string
	switch ev.Kind {
	case "start":
		typ = "touchStart"
	case "move":
		typ = "touchMove"
	case "end":
		typ = "touchEnd"
	case "cancel":
		typ = "touchCancel"
	default:
		typ = ev.Kind
	}
	points := make([]map[string]any, 0, len(ev.Points))
	for _, p := range ev.Points {
		points = append(points, map[string]any{"x": p.X, "y": p.Y, "id": p.ID})
	}
	return t.conn.Call(ctx, t.sessionID, "Input.dispatchTouchEvent", map[string]any{
		"type": typ, "touchPoints": points, "modifiers": ev.Modifiers,
	}, nil)
}

func (t *Target) Mouse(ctx context.Context, ev MouseEvent) error {
	var typ string
	switch ev.Kind {
	case "move":
		typ = "mouseMoved"
	case "down":
		typ = "mousePressed"
	case "up":
		typ = "mouseReleased"
	case "wheel":
		typ = "mouseWheel"
	default:
		typ = ev.Kind
	}
	params := map[string]any{
		"type": typ, "x": ev.X, "y": ev.Y, "button": ev.Button, "buttons": ev.Buttons, "clickCount": ev.ClickCount, "modifiers": ev.Modifiers,
	}
	if ev.Kind == "wheel" {
		params["deltaX"] = ev.DeltaX
		params["deltaY"] = ev.DeltaY
	}
	return t.conn.Call(ctx, t.sessionID, "Input.dispatchMouseEvent", params, nil)
}

// InputScale converts the SPA's canvas CSS px into the layout px Input.* takes
// (1/zoom once a viewport is applied, 1 before). DOM-quad callers are already
// layout px and must not apply it.
func (t *Target) InputScale() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.zoomApplied {
		return 1
	}
	return 1 / t.zoom
}

func (t *Target) Key(ctx context.Context, ev KeyEvent) error {
	return t.conn.Call(ctx, t.sessionID, "Input.dispatchKeyEvent", keyEventParams(runtime.GOOS, ev), nil)
}

// InsertText inserts text at the page's caret as an IME commit would
// (Input.insertText). Used for host-clipboard paste and composed input.
func (t *Target) InsertText(ctx context.Context, text string) error {
	return t.conn.Call(ctx, t.sessionID, "Input.insertText", map[string]string{"text": text}, nil)
}

// selectionTextExpr reads the page's selected text, honouring the caret
// selection inside a focused <input>/<textarea> (getSelection() alone reports
// "" for those in some Chrome versions).
const selectionTextExpr = `(() => {
	const el = document.activeElement;
	if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') && typeof el.selectionStart === 'number') {
		return el.value.slice(el.selectionStart, el.selectionEnd);
	}
	const s = window.getSelection();
	return s ? s.toString() : '';
})()`

// SelectionText returns the page's current selected text.
func (t *Target) SelectionText(ctx context.Context) (string, error) {
	var res struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := t.conn.Call(ctx, t.sessionID, "Runtime.evaluate",
		map[string]any{"expression": selectionTextExpr, "returnByValue": true}, &res); err != nil {
		return "", err
	}
	return res.Result.Value, nil
}

// FindResult is the outcome of one find-in-page step for the Chrome canvas
// surface. The headless screencast has no native find UI, so the SPA renders
// its own find bar and drives the page via window.find (selection + scroll
// show up in the next screencast frames). Found reports whether window.find
// matched; total/active are best-effort and may be 0 when counting fails.
type FindResult struct {
	Found  bool `json:"found"`
	Active int  `json:"active"`
	Total  int  `json:"total"`
}

// findExprTemplate evaluates one find step. queryJSON is the JSON-encoded
// query (safe JS string literal), caseSensitive/backwards are JS booleans.
// State lives on window.__ocodeFind ({key, total, index}) so consecutive
// next/prev steps keep a stable "i of N" without the SPA tracking it.
const findExprTemplate = `(() => {
	const q = %s;
	const caseSensitive = %s;
	const backwards = %s;
	const key = (caseSensitive ? "S:" : "I:") + q;
	const prev = window.__ocodeFind;
	const isNew = !prev || prev.key !== key;
	function countTotal(query, cs) {
		if (!query) return 0;
		try {
			if (!document.body) return 0;
			const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
			let total = 0;
			let node;
			const needle = cs ? query : query.toLowerCase();
			while ((node = walker.nextNode())) {
				const parent = node.parentElement;
				if (parent && (parent.tagName === "SCRIPT" || parent.tagName === "STYLE" || parent.tagName === "NOSCRIPT")) continue;
				const hay = cs ? (node.nodeValue || "") : (node.nodeValue || "").toLowerCase();
				if (!hay || hay.indexOf(needle) === -1) continue;
				let idx = 0;
				const step = needle.length || 1;
				while ((idx = hay.indexOf(needle, idx)) !== -1) { total++; idx += step; if (total > 10000) return total; }
			}
			return total;
		} catch (e) { return 0; }
	}
	if (!q) {
		try { const s = window.getSelection(); if (s) s.removeAllRanges(); } catch (e) {}
		window.__ocodeFind = null;
		return {found: false, active: 0, total: 0};
	}
	let total;
	if (isNew) { total = countTotal(q, caseSensitive); window.__ocodeFind = {key: key, total: total, index: 0}; }
	else { total = prev.total; }
	let found = false;
	try { found = window.find(q, caseSensitive, backwards, true, false, true, false); } catch (e) { found = false; }
	const st = window.__ocodeFind;
	if (found) {
		if (total <= 0) { st.total = 1; total = 1; }
		if (isNew) { st.index = 1; }
		else if (!backwards) { st.index = (st.index %% Math.max(1, total)) + 1; }
		else { st.index = ((st.index - 2 + total) %% Math.max(1, total)) + 1; }
	}
	return {found: found, active: st.index, total: total};
})()`

// findClearExpr removes the find selection and drops the remembered query so
// the next find starts fresh at "1 of N".
const findClearExpr = `(() => { try { const s = window.getSelection(); if (s) s.removeAllRanges(); } catch (e) {} window.__ocodeFind = null; return true; })()`

// findExpr builds the Runtime.evaluate expression for one find step.
// queryJSON is the JSON-encoded query (safe JS string literal).
func findExpr(query string, backwards, caseSensitive bool) (string, error) {
	qJSON, err := json.Marshal(query)
	if err != nil {
		return "", err
	}
	cs := "false"
	if caseSensitive {
		cs = "true"
	}
	bw := "false"
	if backwards {
		bw = "true"
	}
	return fmt.Sprintf(findExprTemplate, string(qJSON), cs, bw), nil
}

// Find runs one find-in-page step in the remote page.
func (t *Target) Find(ctx context.Context, query string, backwards, caseSensitive bool) (FindResult, error) {
	var out FindResult
	expr, err := findExpr(query, backwards, caseSensitive)
	if err != nil {
		return out, err
	}
	var res struct {
		Result struct {
			Value FindResult `json:"value"`
		} `json:"result"`
	}
	if err := t.conn.Call(ctx, t.sessionID, "Runtime.evaluate",
		map[string]any{"expression": expr, "returnByValue": true}, &res); err != nil {
		return out, err
	}
	return res.Result.Value, nil
}

// FindClear clears the find selection/state in the remote page.
func (t *Target) FindClear(ctx context.Context) error {
	return t.conn.Call(ctx, t.sessionID, "Runtime.evaluate",
		map[string]any{"expression": findClearExpr, "returnByValue": true}, nil)
}

func (t *Target) Detach() {
	t.mu.Lock()
	sink := t.sink
	t.sink = nil
	t.mu.Unlock()
	if sink != nil {
		_ = t.conn.Call(context.Background(), t.sessionID, "Page.stopScreencast", nil, nil)
	}
}

// stopHandlers cancels every event subscription startHandlers/startFileChooser
// registered, which closes their channels and lets the handler goroutines
// exit. Without this a revoked tab's handlers outlived it forever, still
// fanned-out to by the read loop and still issuing commands to a dead session.
func (t *Target) stopHandlers() {
	t.mu.Lock()
	cancels := t.cancels
	t.cancels = nil
	stop := t.titleStop
	t.titleStop = nil
	t.titleStopped = true
	t.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	for _, c := range cancels {
		c()
	}
}

// watchTitle forwards the target's page title to the tab strip: one probe now
// (a restored tab navigates immediately after Attach) and then one per
// titlePollInterval. See titlePollInterval for why this is a poll.
func (t *Target) watchTitle(stop chan struct{}, interval time.Duration) {
	if t.conn == nil || t.targetID == "" {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// Only a target with a live panel sink feeds a tab-strip title; agent
		// headless tabs (EnsureHeadless/OpenHeadless attach with nil) are not
		// rendered in the strip, so probing them is pure CDP traffic on the
		// shared browser connection. A sink attached later re-arms the loop at
		// the next tick, so a panel opened onto an existing tab still gets
		// titles.
		t.mu.Lock()
		hasSink := t.sink != nil
		t.mu.Unlock()
		if hasSink {
			t.probeTitle()
		}
		select {
		case <-stop:
			return
		case <-t.conn.Done():
			return
		case <-ticker.C:
		}
	}
}

// probeTitle reads Target.getTargetInfo and emits a TitleEvent when the page
// title changed. An empty title is emitted once as an explicit clear, so the
// strip falls back to the manual rename instead of sticking on a stale title;
// the empty title of a fresh about:blank is not emitted at all.
func (t *Target) probeTitle() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var res struct {
		TargetInfo struct {
			Type  string `json:"type"`
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"targetInfo"`
	}
	if err := t.conn.Call(ctx, "", "Target.getTargetInfo", map[string]string{"targetId": t.targetID}, &res); err != nil {
		return
	}
	if res.TargetInfo.Type != "page" {
		return
	}
	// No URL on the emitted event (see emitTitleIfChanged).
	t.emitTitleIfChanged(res.TargetInfo.Title, res.TargetInfo.URL)
}

// handleLoadEvent probes the title once per top-document load. A probe at
// Page.frameNavigated would race the document's own <title> parse, so the load
// event — after which the title is final — is the one that matters.
func (t *Target) handleLoadEvent(ch <-chan json.RawMessage) {
	for range ch {
		t.probeTitle()
	}
}

// emitTitleIfChanged forwards a page identity to the tab strip when it differs
// from the last one, with its URL for the SPA's stale-event guard. The event carries
// no URL when url is empty: the SPA drops a title whose URL does not match the
// surface, and the per-target poll already reads that surface's own live
// document, so a mismatch (typed URL before the canonical nav event, or a
// fragment the rendered URL carries and the surface does not) would only lose a
// real title. A URL-less event is applied without that guard.
func (t *Target) emitTitleIfChanged(title, url string) {
	t.mu.Lock()
	stopped := t.titleStopped
	t.mu.Unlock()
	if stopped {
		return
	}
	t.titleMu.Lock()
	changed := title != t.lastTitle || url != t.lastURL
	t.lastTitle = title
	t.lastURL = url
	t.titleMu.Unlock()
	if !changed {
		return
	}
	t.manager.emitTitle(TitleEvent{StateKey: t.stateKey, Title: title})
}

// handleJavaScriptDialog answers alert/confirm/prompt/beforeunload. With the
// Page domain enabled Chrome blocks the renderer until the client replies to
// Page.handleJavaScriptDialog — every renderer-bound command (input, evaluate,
// navigate) hangs meanwhile. There is no UI for dialogs yet, so they are
// auto-accepted and surfaced as a console line so the user can see what the
// page asked.
func (t *Target) handleJavaScriptDialog(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			Type          string `json:"type"`
			Message       string `json:"message"`
			DefaultPrompt string `json:"defaultPrompt"`
		}
		_ = json.Unmarshal(raw, &ev)
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if sink != nil {
			sink.Console(ConsoleEvent{
				Level: "warning",
				Args:  []string{fmt.Sprintf("[dialog %s auto-accepted] %s", ev.Type, ev.Message)},
				TS:    time.Now().UnixMilli(),
			})
		}
		params := map[string]any{"accept": true}
		if ev.Type == "prompt" {
			params["promptText"] = ev.DefaultPrompt
		}
		_ = t.conn.Call(context.Background(), t.sessionID, "Page.handleJavaScriptDialog", params, nil)
	}
}

// DetachSink clears the target's sink only if it is still sink, so a socket
// that reconnected and replaced the sink (Attach reuses the target for the
// same stateKey) is not silently blanked when the earlier socket's cleanup
// runs after the replacement has already taken over.
func (t *Target) DetachSink(sink FrameSink) {
	t.mu.Lock()
	if t.sink != sink {
		t.mu.Unlock()
		return
	}
	t.sink = nil
	t.mu.Unlock()
	_ = t.conn.Call(context.Background(), t.sessionID, "Page.stopScreencast", nil, nil)
}

func (t *Target) restartScreencast(ctx context.Context) error {
	t.mu.Lock()
	w, h, dpr := t.vpW, t.vpH, t.vpDPR
	if t.device != nil {
		w, h, dpr = t.device.W, t.device.H, t.device.DPR
	}
	t.mu.Unlock()
	maxW, maxH := 1280, 800
	if w > 0 && h > 0 {
		if dpr > 0 {
			maxW = int(float64(w) * dpr)
			maxH = int(float64(h) * dpr)
		} else {
			maxW = w
			maxH = h
		}
	}
	return t.restartScreencastWith(ctx, maxW, maxH)
}

func (t *Target) restartScreencastWith(ctx context.Context, maxW, maxH int) error {
	// Frames go only to a FrameSink. A headless target (no panel) has none, so
	// a resize or zoom must not start a screencast that nothing reads.
	t.mu.Lock()
	hasSink := t.sink != nil
	t.mu.Unlock()
	if !hasSink {
		return nil
	}
	quality := DefaultScreencastQuality
	if t.manager != nil {
		quality = t.manager.effectiveQuality()
	}
	_ = t.conn.Call(ctx, t.sessionID, "Page.stopScreencast", nil, nil)
	return t.conn.Call(ctx, t.sessionID, "Page.startScreencast", map[string]any{
		"format": "jpeg", "quality": quality, "maxWidth": maxW, "maxHeight": maxH, "everyNthFrame": 1,
	}, nil)
}

// FileChooserSink is implemented by sinks that can ask the user for files
// when the page opens a file chooser. Optional: sinks without it simply
// leave the chooser pending (the page's input never fires change).
type FileChooserSink interface {
	FileChooser(multiple bool)
}

// ErrNoFileChooser is returned by SetFiles when the page has no file chooser
// waiting — the user picked files after the page moved on, or nothing asked.
var ErrNoFileChooser = errors.New("no file chooser pending")

// startFileChooser makes Chrome report file-chooser opens as events instead
// of showing a native dialog (the screencast has no UI for one) and forwards
// them to the sink so the SPA can open its own picker.
func (t *Target) startFileChooser() {
	ch, cancel := t.conn.Subscribe(t.sessionID, "Page.fileChooserOpened")
	t.cancels = append(t.cancels, cancel)
	go t.handleFileChooserOpened(ch)
	if err := t.conn.Call(context.Background(), t.sessionID, "Page.setInterceptFileChooserDialog",
		map[string]bool{"enabled": true}, nil); err != nil && t.manager.opts.Log != nil {
		t.manager.opts.Log.Printf("browse cdp: Page.setInterceptFileChooserDialog: %v", err)
	}
}

func (t *Target) handleFileChooserOpened(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			Mode          string `json:"mode"` // selectSingle | selectMultiple
			BackendNodeID int    `json:"backendNodeId"`
		}
		if err := json.Unmarshal(raw, &ev); err != nil || ev.BackendNodeID == 0 {
			if t.manager.opts.Log != nil {
				t.manager.opts.Log.Printf("browse cdp: Page.fileChooserOpened without backendNodeId: %s (err=%v)", raw, err)
			}
			continue
		}
		multiple := ev.Mode == "selectMultiple"
		t.chooserMu.Lock()
		t.chooser = &pendingChooser{backendNodeID: ev.BackendNodeID, multiple: multiple}
		t.chooserMu.Unlock()
		t.mu.Lock()
		sink := t.sink
		t.mu.Unlock()
		if fs, ok := sink.(FileChooserSink); ok {
			fs.FileChooser(multiple)
		}
	}
}

// SetFiles answers the pending file chooser with local paths (DOM.
// setFileInputFiles fires the input's change event). An empty paths means
// the user cancelled: the chooser is dropped and the input left empty.
func (t *Target) SetFiles(ctx context.Context, paths []string) error {
	t.chooserMu.Lock()
	pc := t.chooser
	t.chooser = nil
	t.chooserMu.Unlock()
	if pc == nil {
		return ErrNoFileChooser
	}
	if len(paths) == 0 {
		return nil
	}
	if !pc.multiple && len(paths) > 1 {
		paths = paths[:1]
	}
	return t.conn.Call(ctx, t.sessionID, "DOM.setFileInputFiles", map[string]any{
		"files": paths, "backendNodeId": pc.backendNodeID,
	}, nil)
}
