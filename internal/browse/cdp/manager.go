package cdp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// newTabID mints an opaque id for a spontaneously-opened tab's "tab:<id>"
// stateKey. crypto/rand failure is unrecoverable, mirroring browse.randToken.
func newTabID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic("cdp: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// NavEvent is cdp-local nav event (Part 05 maps to browse.NavEvent).
type NavEvent struct {
	StateKey string
	URL      string
	Status   int
	Error    string
	// Kind marks a same-document navigation (pushState/replaceState/hashchange).
	// Empty means a full page load. Chrome cannot reliably report push vs
	// replace from Page.navigatedWithinDocument alone, so a single sentinel is
	// used and the SPA treats any same-document chrome nav as "URL changes,
	// preserve title/scroll/history" — never a guessed push/replace/traverse
	// that could corrupt the back/forward stack.
	Kind string
}

// TitleEvent is a cdp-local page-title update (maps to browse.TitleEvent).
// Titles change without navigation (JS document.title), so they travel on a
// dedicated channel, never inside NavEvent. URL is the page URL from the same
// targetInfo payload — the SPA applies the title only when it matches the
// surface's current URL (stale-event guard).
type TitleEvent struct {
	StateKey string
	Title    string
	URL      string
}

// NewTabEvent announces a page target Chrome attached to on its own —
// Cmd/Ctrl+click, target="_blank", window.open — rather than one this
// Manager created via Attach. StateKey is freshly minted; the SPA opens a
// background browser tab for it (mirrors a real browser's new-tab-in-
// background behavior for a modified-click).
type NewTabEvent struct {
	StateKey string
	URL      string
}

// ConsoleEvent is delivered to FrameSink.Console.
type ConsoleEvent struct {
	Level string
	Args  []string
	TS    int64
}

// NetworkEvent is delivered to FrameSink.Network.
type NetworkEvent struct {
	RequestID       string // CDP request ID for correlation
	Method          string
	URL             string
	Status          int
	DurationMs      int64
	TS              int64
	Blocked         string
	RequestHeaders  map[string]string // bounded: top headers from request
	ResponseHeaders map[string]string // bounded: top headers from response
	ContentType     string            // shortcut from response headers
	Size            int64             // encoded body length if available
	PostData        string            // bounded request body (capped at maxPostDataLen)
}

// FrameSink receives frames and telemetry for one stateKey.
type FrameSink interface {
	Frame(width, height uint32, jpeg []byte)
	Console(ConsoleEvent)
	Network(NetworkEvent)
	Performance(metrics map[string]float64)
	Error(msg string)
}

// MouseEvent describes a mouse action.
type MouseEvent struct {
	Kind           string // move|down|up|wheel
	X, Y           float64
	Button         string
	Buttons        int // CDP bitmask of buttons held: left=1, right=2, middle=4
	ClickCount     int
	DeltaX, DeltaY float64
	Modifiers      int
}

// KeyEvent describes a keyboard action.
// TouchPoint is one active contact in CSS pixels.
type TouchPoint struct {
	ID   int
	X, Y float64
}

// TouchEvent carries the changed contacts of one Input.dispatchTouchEvent.
type TouchEvent struct {
	Kind      string // start|move|end|cancel
	Points    []TouchPoint
	Modifiers int
}

type KeyEvent struct {
	Kind            string // down|up|char
	Key, Code, Text string
	Modifiers       int
	AutoRepeat      bool
}

var (
	ErrBadScheme            = errors.New("unsupported URL scheme")
	ErrChromeNotFound2      = ErrChromeNotFound
	ErrUnsupportedPlatform2 = ErrUnsupportedPlatform
)

// ManagerOptions configures the Manager.
type ManagerOptions struct {
	ChromePath  string
	IdleTimeout time.Duration
	// ScreencastQuality is the JPEG quality (1-100) for Page.startScreencast.
	// 0 means DefaultScreencastQuality (85): sharper text than the old hardcoded 70.
	ScreencastQuality int
	// HTRExtensionDir is an optional unpacked-extension directory loaded
	// into ocode's headless Chrome via Extensions.loadUnpacked (see
	// loadHTRExtension in launch.go).
	// Empty preserves the default --disable-extensions behavior. Resolved
	// cross-platform (absolute or ~-relative path); validated at launch.
	HTRExtensionDir string
	HTRSocketPath   string
	// HTRNativeHostName is the namespaced native-messaging host ocode writes a
	// manifest for. It is NOT passed to Chrome in shared mode (see
	// htrLaunchConfig.NativeHostName); the manifest is what the preload
	// resolves.
	HTRNativeHostName string
	// HTRSharedMode is SharedDaemon.Mode ("shared" or "private"). In shared
	// mode the launcher withholds HTR_SOCKET_PATH from Chrome so the preload's
	// relay falls back to htrcli's own default socket and reaches the same
	// daemon the user's browser extension attaches to. Empty means private /
	// today's behaviour, so a caller that never threads it keeps the legacy
	// path.
	HTRSharedMode string
	// ProfileDir is Chrome's --user-data-dir. When set it is created and
	// reused across launches so cookies/logins survive an ocode restart.
	// Empty launches with an ephemeral temp profile (removed on exit).
	ProfileDir string
	// NoSandbox passes --no-sandbox to Chrome (browser.no_sandbox config).
	NoSandbox bool
	// RemoteDebugging adds --remote-debugging-port=0 so Chrome exposes a
	// loopback-only DevTools port next to the pipe (browser.remote_debugging).
	RemoteDebugging bool
	Supervisor      *tool.ProcessSupervisor
	Dialer          *net.Dialer
	EmitNav         func(NavEvent)
	EmitTitle       func(TitleEvent)
	EmitNewTab      func(NewTabEvent)
	Log             *log.Logger
}

// DefaultScreencastQuality is the CDP screencast JPEG quality used when
// ManagerOptions.ScreencastQuality is 0.
const DefaultScreencastQuality = 85

// Manager owns the single Chrome process and per-stateKey targets.
type Manager struct {
	opts ManagerOptions

	// attachMu serializes target creation: the panel's Attach (which may replace
	// a target's FrameSink) and the headless attaches an agent tool makes. It is
	// held across target creation and sink replacement, so an EnsureHeadless and
	// an Attach for the same stateKey can never both create a target or let the
	// headless path touch the panel's sink. It is NOT held across a Chrome
	// launch: each entry point runs ensureChrome first (launchMu serializes the
	// launch itself), so a slow launch for one project does not block every
	// attach in the process. Lock order: attachMu before mu, never the reverse.
	attachMu sync.Mutex

	mu sync.Mutex
	// launchMu serializes concurrent ensureChrome callers so two Attach
	// requests that both find m.conn == nil do not launch two unmanaged
	// Chrome processes. The second caller blocks until the first launch
	// completes, then reuses the newly-established connection.
	launchMu sync.Mutex

	// Chrome process state
	conn    *Conn
	exited  <-chan int
	cleanup func()
	proxy   *EgressProxy
	// debugPort is the DevTools port of the live Chrome (0 when
	// RemoteDebugging is off or no Chrome is running). Guarded by mu.
	debugPort int

	// attachMode is set by NewAttachManager. The browser belongs to someone
	// else: no proxyServer, no proxy auth handler, one shared browser context,
	// request blocking, and Close never sends Browser.close.
	attachMode bool
	// sharedBC is attach mode's single browser context, created on first use.
	// It is remembered across a dropped connection, so the next connection can
	// ask the browser whether it still exists (browserContextFor). sharedBCOwner
	// is the connection it is live on, nil once that connection ends. Close
	// clears sharedBC. attachContexts lists every context this Manager created,
	// so a replacement and Close can dispose them. attachHad is set once a
	// shared context has existed, and never cleared. contextLost is set when a
	// replacement had no restore hook, and is never cleared. contextRestore is
	// the hook that fills a replacement (SetContextRestore). All are guarded by mu.
	sharedBC       string
	sharedBCOwner  *Conn
	attachContexts []string
	attachHad      bool
	contextLost    bool
	contextRestore func(ctx context.Context) ([]json.RawMessage, map[string]map[string]string, error)
	// resolveHost judges name-based request hosts in attach mode. Set by
	// NewAttachManager; tests replace it.
	resolveHost resolveFunc
	// login is attach mode's localStorage restore state (attach_storage.go).
	login loginSeedState

	// launch injection for tests
	launchFn func(context.Context) (*Conn, <-chan int, func(), error)

	targets map[string]*Target
	// partitionCtxs pools one Chrome browser context per project partition
	// (launch mode): every tab of a project shares its login cookies, and
	// the context is disposed only by RevokePartition. Guarded by mu. The
	// "" key is never used here: unpartitioned tabs keep today's fresh
	// context per tab.
	partitionCtxs map[string]string
	// partitionOf records which pool each stateKey's target lives in (""
	// = unpartitioned). Guarded by mu.
	partitionOf map[string]string
	// trusted holds hosts the user explicitly accepted a bad certificate
	// for ("Continue anyway"), per stateKey. Kept on the manager, not the
	// target, so a revoke/re-attach cycle does not forget the decision.
	trusted map[string]map[string]bool

	// pending maps a freshly created Chrome targetID to its stateKey between
	// Target.attachToTarget and the m.targets[stateKey] insert at the end of
	// Attach. Browser-level events (attachedToTarget, targetInfoChanged) can
	// arrive in that window; without this map their titles would be dropped.
	// Guarded by mu. Entries are removed on insert, Revoke, and target crash.
	pending map[string]string

	// for "log once" on chrome not found
	chromeNotFoundLogged bool

	closed bool

	idleTimer *time.Timer

	// browser-level subscription cancel
	browserCancel []func()
}

// NewManager creates a Manager. Does not launch Chrome.
func NewManager(opts ManagerOptions) *Manager {
	m := &Manager{
		opts:          opts,
		targets:       make(map[string]*Target),
		pending:       make(map[string]string),
		partitionCtxs: make(map[string]string),
		partitionOf:   make(map[string]string),
	}
	m.launchFn = m.defaultLaunch
	return m
}

// SetLauncher overrides the launcher (test only).
func (m *Manager) SetLauncher(fn func(context.Context) (*Conn, <-chan int, func(), error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.launchFn = fn
}

// effectiveQuality returns the screencast JPEG quality clamped to Chrome's
// accepted 1-100 range, mapping 0 (unset) to DefaultScreencastQuality.
func (m *Manager) effectiveQuality() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return normalizeQuality(m.opts.ScreencastQuality)
}

func normalizeQuality(q int) int {
	if q == 0 {
		return DefaultScreencastQuality
	}
	if q < 1 {
		return 1
	}
	if q > 100 {
		return 100
	}
	return q
}

// SetScreencastQuality updates the screencast JPEG quality live: existing
// targets pick it up on their next restartScreencast (resize, zoom, or
// re-attach). Out-of-range values are clamped, 0 restores the default.
func (m *Manager) SetScreencastQuality(q int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if q == 0 {
		m.opts.ScreencastQuality = DefaultScreencastQuality
		return
	}
	m.opts.ScreencastQuality = normalizeQuality(q)
}

// ensureChrome launches Chrome if not already running.
func (m *Manager) ensureChrome(ctx context.Context) error {
	m.launchMu.Lock()
	defer m.launchMu.Unlock()

	m.mu.Lock()
	if m.conn != nil {
		// Check if conn is still alive (Done not closed)
		select {
		case <-m.conn.Done():
			// died, need relaunch
		default:
			m.mu.Unlock()
			return nil
		}
	}
	m.mu.Unlock()

	// Find chrome binary (for real launcher); stub launcher bypasses this.
	// For stub tests, FindChrome failure is simulated via launchFn returning ErrChromeNotFound.
	// We still need to handle ErrChromeNotFound from launchFn.
	conn, exited, cleanup, err := m.launchFn(ctx)
	if err != nil {
		// Handle not-found / unsupported specially: emit nav and log once.
		if errors.Is(err, ErrChromeNotFound) || errors.Is(err, ErrUnsupportedPlatform) {
			m.mu.Lock()
			shouldLog := !m.chromeNotFoundLogged
			m.chromeNotFoundLogged = true
			m.mu.Unlock()
			if shouldLog && m.opts.Log != nil {
				m.opts.Log.Printf("chrome not found: %v", err)
			}
		}
		return err
	}

	m.mu.Lock()
	m.conn = conn
	m.exited = exited
	m.cleanup = cleanup
	// Create egress proxy lazily if not exists. Attach mode never proxies.
	if m.proxy == nil && !m.attachMode {
		p, perr := NewEgressProxy(m.opts.Dialer)
		if perr != nil {
			m.debugPort = 0
			m.mu.Unlock()
			// cleanup chrome
			_ = conn.Close()
			if cleanup != nil {
				cleanup()
			}
			return perr
		}
		m.proxy = p
	}
	// Start browser-level event handling + exit watcher.
	m.startBrowserHandlersLocked()
	m.mu.Unlock()

	// Watch for exit
	go m.watchExited(conn, exited)

	return nil
}

func (m *Manager) defaultLaunch(ctx context.Context) (*Conn, <-chan int, func(), error) {
	path, err := FindChrome(m.opts.ChromePath)
	if err != nil {
		return nil, nil, nil, err
	}
	conn, exited, cleanup, port, err := launchChromeWithOptions(ctx, path, m.opts.Supervisor, m.opts.Log, htrLaunchConfig{
		ExtensionDir:   resolveExtensionDir(m.opts.HTRExtensionDir),
		SocketPath:     m.opts.HTRSocketPath,
		NativeHostName: m.opts.HTRNativeHostName,
		SharedMode:     m.opts.HTRSharedMode,
	}, m.opts.ProfileDir, m.opts.NoSandbox, m.opts.RemoteDebugging)
	if err != nil {
		return nil, nil, nil, err
	}
	m.mu.Lock()
	m.debugPort = port
	m.mu.Unlock()
	return conn, exited, cleanup, nil
}

// DebugPort returns the loopback DevTools port of the running Chrome, or 0
// when remote debugging is off or Chrome is not running.
func (m *Manager) DebugPort() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.debugPort
}

func (m *Manager) watchExited(conn *Conn, exited <-chan int) {
	_, ok := <-exited
	if !ok {
		// channel closed without value — treat as exit
	}
	m.handleChromeExit(conn)
}

// handleChromeExit clears the state of conn when it is still the current
// connection. An exit notice for a connection that was already replaced by a
// redial is stale: acting on it would clear the new connection's targets and
// shared context.
func (m *Manager) handleChromeExit(conn *Conn) {
	m.mu.Lock()
	if m.conn != conn {
		m.mu.Unlock()
		return
	}
	// Collect targets to notify
	targets := make([]*Target, 0, len(m.targets))
	for _, t := range m.targets {
		targets = append(targets, t)
	}
	// Clear state so next Attach relaunches
	if m.cleanup != nil {
		cfn := m.cleanup
		m.cleanup = nil
		// run cleanup outside lock to avoid deadlock
		m.mu.Unlock()
		cfn()
		m.mu.Lock()
	}
	m.conn = nil
	m.exited = nil
	m.debugPort = 0
	// sharedBC is kept: the next connection checks whether the browser still
	// has it. Only its owner is cleared.
	m.sharedBCOwner = nil
	// Do not clear proxy — keep it for next launch? Spec says Close closes proxy.
	// Keep proxy alive across relaunches; only Close() closes it.

	// Notify sinks
	for _, t := range targets {
		if t.sink != nil {
			t.sink.Error("chrome exited")
		}
		if m.opts.EmitNav != nil {
			m.opts.EmitNav(NavEvent{StateKey: t.stateKey, Error: "chrome exited"})
		}
	}
	// Remove targets? Spec: chrome crashes → all targets get error; next Attach creates fresh.
	// We keep map entries but mark them as crashed so next Attach replaces?
	// Simpler: clear map so next Attach creates new.
	m.targets = make(map[string]*Target)
	m.pending = make(map[string]string)
	// Pooled contexts died with this browser; drop them so the next launch
	// creates fresh ones instead of reusing ids Chrome no longer knows.
	m.partitionCtxs = make(map[string]string)
	m.partitionOf = make(map[string]string)
	// Cancel browser subs
	for _, fn := range m.browserCancel {
		fn()
	}
	m.browserCancel = nil
	m.mu.Unlock()
	// The dropped targets' registrations go too. Released after m.mu is
	// unlocked: releaseTopLevelHost takes manager.mu itself. A scope partition
	// keeps its name across a relaunch, so a stale loopback rule would survive it.
	for _, t := range targets {
		t.releaseTopLevelHost()
	}
}

func (m *Manager) startBrowserHandlersLocked() {
	if m.conn == nil {
		return
	}
	conn := m.conn
	ch1, cancel1 := conn.Subscribe("", "Target.targetCrashed")
	ch2, cancel2 := conn.Subscribe("", "Target.attachedToTarget")
	ch3, cancel3 := conn.Subscribe("", "Target.targetInfoChanged")
	ch4, cancel4 := conn.Subscribe("", "Target.targetCreated")
	ch5, cancel5 := conn.Subscribe("", "Target.targetDestroyed")
	m.browserCancel = append(m.browserCancel, cancel1, cancel2, cancel3, cancel4, cancel5)
	go m.handleTargetCrashed(ch1, conn)
	go m.handleAttachedToTarget(ch2, conn)
	go m.handleTargetInfoChanged(ch3)
	go m.handleTargetCreated(ch4, conn)
	go m.handleTargetDestroyed(ch5)
	// Page-level setAutoAttach (Attach step 4) only covers a page's own
	// frames and workers. A popup — window.open, target="_blank",
	// middle-click — is a sibling page with openerId set, and Chrome never
	// auto-attaches to it, so discover targets at the browser level and
	// attach to opened pages ourselves (handleTargetCreated).
	go func() {
		_ = conn.Call(context.Background(), "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil)
	}()
	go func(c *Conn) {
		<-c.Done()
		m.handleChromeExit(c)
	}(conn)
}

func (m *Manager) handleTargetCrashed(ch <-chan json.RawMessage, conn *Conn) {
	for raw := range ch {
		var ev struct {
			TargetID  string `json:"targetId"`
			Status    string `json:"status"`
			ErrorCode int    `json:"errorCode"`
		}
		_ = json.Unmarshal(raw, &ev)
		m.mu.Lock()
		var matched *Target
		var key string
		for k, t := range m.targets {
			if t.targetID == ev.TargetID {
				matched = t
				key = k
				break
			}
		}
		m.mu.Unlock()
		if matched != nil {
			if matched.sink != nil {
				matched.sink.Error("target crashed")
			}
			if m.opts.EmitNav != nil {
				m.opts.EmitNav(NavEvent{StateKey: key, Error: "target crashed"})
			}
			m.mu.Lock()
			delete(m.targets, key)
			delete(m.pending, ev.TargetID)
			m.mu.Unlock()
			matched.stopHandlers()
			matched.releaseTopLevelHost()
			_ = conn.Call(context.Background(), "", "Target.closeTarget", map[string]string{"targetId": ev.TargetID}, nil)
			if !matched.sharedContext {
				_ = conn.Call(context.Background(), "", "Target.disposeBrowserContext", map[string]string{"browserContextId": matched.browserContextID}, nil)
			}
		}
	}
}

// handleTargetDestroyed drops a tab whose page went away underneath us —
// window.close(), a popup closing itself, Chrome tearing the target down.
// Without this the Target kept its dead sessionID, every command to it
// ran into the default deadline, and the SPA showed a frozen tab. Targets
// we close ourselves (Revoke) are already out of m.targets by the time the
// event arrives, so they do not match here.
func (m *Manager) handleTargetDestroyed(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(raw, &ev)
		m.mu.Lock()
		var matched *Target
		var key string
		for k, t := range m.targets {
			if t.targetID == ev.TargetID {
				matched = t
				key = k
				break
			}
		}
		if matched != nil {
			delete(m.targets, key)
		}
		delete(m.pending, ev.TargetID)
		m.mu.Unlock()
		if matched == nil {
			continue
		}
		matched.stopHandlers()
		matched.Detach()
		matched.releaseTopLevelHost()
		if m.opts.EmitNav != nil {
			m.opts.EmitNav(NavEvent{StateKey: key, Error: "tab closed"})
		}
	}
}

func (m *Manager) handleAttachedToTarget(ch <-chan json.RawMessage, conn *Conn) {
	for raw := range ch {
		var ev struct {
			SessionID          string `json:"sessionId"`
			WaitingForDebugger bool   `json:"waitingForDebugger"`
			TargetInfo         struct {
				TargetID         string `json:"targetId"`
				Type             string `json:"type"`
				Title            string `json:"title"`
				URL              string `json:"url"`
				BrowserContextID string `json:"browserContextId"`
			} `json:"targetInfo"`
		}
		_ = json.Unmarshal(raw, &ev)
		if ev.WaitingForDebugger {
			_ = conn.Call(context.Background(), ev.SessionID, "Runtime.runIfWaitingForDebugger", nil, nil)
		}
		m.emitTargetTitle(ev.TargetInfo.TargetID, ev.TargetInfo.Type, ev.TargetInfo.Title, ev.TargetInfo.URL)
		m.maybeRegisterNewTab(ev.TargetInfo.TargetID, ev.TargetInfo.Type, ev.TargetInfo.URL, ev.TargetInfo.BrowserContextID, ev.SessionID, conn)
	}
}

// handleTargetCreated attaches to page targets Chrome opened on behalf of
// one of ours and registers them as new tabs. Two shapes: window.open /
// target="_blank" carry openerId; a browser-initiated open (middle-click,
// Cmd/Ctrl+click) carries no opener but lands in the opener's browser
// context. Targets this Manager creates via Attach always get a fresh
// browser context first, so they match neither test and are ignored here,
// as are Chrome's own internal targets (browser_ui, service_worker, ...).
func (m *Manager) handleTargetCreated(ch <-chan json.RawMessage, conn *Conn) {
	for raw := range ch {
		var ev struct {
			TargetInfo struct {
				TargetID         string `json:"targetId"`
				Type             string `json:"type"`
				URL              string `json:"url"`
				OpenerID         string `json:"openerId"`
				Attached         bool   `json:"attached"`
				BrowserContextID string `json:"browserContextId"`
			} `json:"targetInfo"`
		}
		_ = json.Unmarshal(raw, &ev)
		ti := ev.TargetInfo
		if ti.Type != "page" || ti.Attached {
			continue
		}
		if ti.OpenerID == "" && !m.ownsBrowserContext(ti.BrowserContextID) {
			continue
		}
		var res struct {
			SessionID string `json:"sessionId"`
		}
		if err := conn.Call(context.Background(), "", "Target.attachToTarget", map[string]any{"targetId": ti.TargetID, "flatten": true}, &res); err != nil {
			continue
		}
		m.maybeRegisterNewTab(ti.TargetID, ti.Type, ti.URL, ti.BrowserContextID, res.SessionID, conn)
	}
}

// ownsBrowserContext reports whether a live target already lives in bcID.
func (m *Manager) ownsBrowserContext(bcID string) bool {
	if bcID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.targets {
		if t.browserContextID == bcID {
			return true
		}
	}
	return false
}

// popupAuthFor returns the egress scope and proxy credentials of the browser
// context bcID, the context a popup was opened in. The scope comes from a live
// target in that context, else from the pooled partition that owns it. It
// never mints a scope from the popup's own state key: the context already
// authenticates as its opener's scope. Empty results mean no owner is known.
func (m *Manager) popupAuthFor(bcID string) (scope, user, pass string) {
	if bcID == "" {
		return "", "", ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.targets {
		if t.browserContextID == bcID && t.scope != "" {
			scope = t.scope
			break
		}
	}
	if scope == "" {
		for partition, id := range m.partitionCtxs {
			if id == bcID {
				scope = tabScope(partition, "")
				break
			}
		}
	}
	if scope == "" || m.proxy == nil {
		return scope, "", ""
	}
	_, pass = m.proxy.UserPass()
	return scope, m.proxy.ScopedUser(scope), pass
}

// maybeRegisterNewTab turns a spontaneous "page" target — one Chrome
// attached to on its own — into a fresh browsable tab. Attach() records its
// own targetID in m.pending before Chrome can echo the matching
// attachedToTarget event back at us, so a pending (or already-registered)
// targetID means this event is just the tail of a normal Attach() and is
// left alone; only a targetID neither tracks is a genuine unsolicited tab
// (Cmd/Ctrl+click, target="_blank", window.open).
func (m *Manager) maybeRegisterNewTab(targetID, targetType, url, browserContextID, sessionID string, conn *Conn) {
	if targetType != "page" || targetID == "" || sessionID == "" {
		return
	}
	// Barrier: wait out any attach in flight. Chrome can announce an attach's
	// target before its createTarget reply, so the pending/targets checks below
	// can run while the attach has not registered yet. Taking attachMu once
	// (never held here) lets that attach finish its registration first.
	m.attachMu.Lock()
	m.attachMu.Unlock()
	m.mu.Lock()
	if _, pending := m.pending[targetID]; pending {
		m.mu.Unlock()
		return
	}
	for _, t := range m.targets {
		if t.targetID == targetID {
			m.mu.Unlock()
			return
		}
	}
	stateKey := "tab:" + newTabID()
	m.pending[targetID] = stateKey
	m.mu.Unlock()

	// Same domain set Attach() enables for a target it creates itself. No
	// screencast yet — that starts lazily (Attach's "existing target" branch)
	// only once a viewer actually opens this tab.
	_ = conn.Call(context.Background(), sessionID, "Page.enable", nil, nil)
	_ = conn.Call(context.Background(), sessionID, "Runtime.enable", nil, nil)
	_ = conn.Call(context.Background(), sessionID, "Network.enable", nil, nil)
	_ = conn.Call(context.Background(), sessionID, "Performance.enable", nil, nil)
	_ = conn.Call(context.Background(), sessionID, "Log.enable", nil, nil)
	m.injectInPageSelectPicker(context.Background(), conn, sessionID)

	// A popup is discovered at creation with an empty URL and usually has
	// already issued its document request by the time Network is enabled
	// above, so no responseReceived (and no NavEvent) will follow for it.
	// Ask Chrome where the target is now; if the navigation is still in
	// flight this stays empty and the Network handlers report it normally.
	if url == "" {
		var info struct {
			TargetInfo struct {
				URL string `json:"url"`
			} `json:"targetInfo"`
		}
		_ = conn.Call(context.Background(), "", "Target.getTargetInfo", map[string]string{"targetId": targetID}, &info)
		url = info.TargetInfo.URL
	}

	// A popup shares its opener's browser context, so it authenticates as the
	// opener's egress scope. Its scope and credentials must be in place before
	// startHandlers (the auth handler reads them) and before its first
	// navigation registers a host.
	scope, proxyUser, proxyPass := m.popupAuthFor(browserContextID)
	if scope == "" && m.opts.Log != nil {
		m.opts.Log.Printf("browse cdp: popup %s in context %s has no owning scope; its loopback navigations will be refused", targetID, browserContextID)
	}
	t := &Target{
		manager:          m,
		stateKey:         stateKey,
		browserContextID: browserContextID,
		targetID:         targetID,
		sessionID:        sessionID,
		conn:             conn,
		sharedContext:    true,
		scope:            scope,
		proxyUser:        proxyUser,
		proxyPass:        proxyPass,
	}
	t.perfRecording = true
	if err := t.startHandlers(); err != nil {
		m.abandonTarget(t, targetID)
		return
	}
	// The login-state seed goes on before the popup's first navigation can be
	// judged; a popup that cannot take it is closed, never opened without it.
	if err := m.registerLoginSeed(context.Background(), conn, sessionID, targetID, stateKey); err != nil {
		m.abandonTarget(t, targetID)
		if m.opts.Log != nil {
			m.opts.Log.Printf("browse: login-state seed on a new tab failed; the tab was closed: %v", err)
		}
		return
	}
	m.installVaultObserver(context.Background(), conn, sessionID)
	if m.attachMode && m.popupBlocked(conn, targetID, url) {
		m.abandonTarget(t, targetID)
		return
	}
	t.startFileChooser()

	m.mu.Lock()
	if _, still := m.pending[targetID]; !still {
		// handleTargetDestroyed dropped the pending entry while setup ran: the
		// page is gone, so the tab is abandoned (its registration released too),
		// never inserted or announced.
		m.mu.Unlock()
		m.abandonTarget(t, targetID)
		return
	}
	m.targets[stateKey] = t
	delete(m.pending, targetID)
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	m.mu.Unlock()

	if m.opts.EmitNewTab != nil {
		m.opts.EmitNewTab(NewTabEvent{StateKey: stateKey, URL: url})
	}
	if url != "" && url != "about:blank" {
		m.emitNav(NavEvent{StateKey: stateKey, URL: url, Status: 200})
	}
}

// handleTargetInfoChanged forwards target changes (URL, and a title on Chrome
// builds that still report one there) to the owning stateKey. Child targets
// (iframes — type "iframe") are ignored so embedded frames can never overwrite
// the tab title. Title changes are ALSO polled per target (Target.watchTitle),
// because current Chrome no longer reports document.title through this event.
func (m *Manager) handleTargetInfoChanged(ch <-chan json.RawMessage) {
	for raw := range ch {
		var ev struct {
			TargetInfo struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				Title    string `json:"title"`
				URL      string `json:"url"`
			} `json:"targetInfo"`
		}
		_ = json.Unmarshal(raw, &ev)
		m.emitTargetTitle(ev.TargetInfo.TargetID, ev.TargetInfo.Type, ev.TargetInfo.Title, ev.TargetInfo.URL)
	}
}

// emitTargetTitle resolves a Chrome targetID to its stateKey (registered
// targets first, then the Attach pending window) and invokes EmitTitle
// outside the manager lock. Unknown targetIDs (stale events after Revoke)
// and non-page types are dropped silently.
func (m *Manager) emitTargetTitle(targetID, targetType, title, url string) {
	if targetID == "" || targetType != "page" {
		return
	}
	m.mu.Lock()
	var key string
	for k, t := range m.targets {
		if t.targetID == targetID {
			key = k
			break
		}
	}
	if key == "" {
		key = m.pending[targetID]
	}
	m.mu.Unlock()
	if key == "" {
		return
	}
	m.emitTitle(TitleEvent{StateKey: key, Title: title, URL: url})
}

// preflightChrome launches Chrome before attachMu is taken, so a slow launch for
// one project does not serialize every attach in the process. The launch itself
// is still serialized by launchMu. attachLocked keeps its own ensureChrome call:
// with the pre-flight it is a fast no-op that still guarantees m.conn is set
// under attachMu when a target is created.
func (m *Manager) preflightChrome(ctx context.Context, stateKey string) error {
	if err := m.ensureChrome(ctx); err != nil {
		if errors.Is(err, ErrChromeNotFound) || errors.Is(err, ErrUnsupportedPlatform) {
			if m.opts.EmitNav != nil {
				m.opts.EmitNav(NavEvent{StateKey: stateKey, Error: err.Error()})
			}
		}
		return err
	}
	return nil
}

// Attach lazily launches Chrome, creates context+target for the key if absent,
// replaces sink, restarts screencast.
func (m *Manager) Attach(ctx context.Context, stateKey string, sink FrameSink) (*Target, error) {
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	return m.attachLocked(ctx, stateKey, sink)
}

// EnsureHeadless returns the live target for stateKey, attaching one with no
// FrameSink when none exists. created reports whether this call attached it.
// An existing target is returned untouched: its sink, and so the panel's
// screencast, is never replaced. The check and the attach happen under
// attachMu, so a concurrent Attach for the same key cannot race it.
func (m *Manager) EnsureHeadless(ctx context.Context, stateKey string) (t *Target, created bool, err error) {
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, false, err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	if existing, ok := m.LookupTarget(stateKey); ok {
		return existing, false, nil
	}
	t, err = m.attachLocked(ctx, stateKey, nil)
	if err != nil {
		return nil, false, err
	}
	return t, true, nil
}

// EnsureHeadlessPartition is EnsureHeadless in the project's pooled
// context. An existing target is returned untouched.
func (m *Manager) EnsureHeadlessPartition(ctx context.Context, partition, stateKey string) (t *Target, created bool, err error) {
	if partition == "" {
		return m.EnsureHeadless(ctx, stateKey)
	}
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, false, err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	if existing, ok := m.LookupTarget(stateKey); ok {
		return existing, false, nil
	}
	t, err = m.attachLockedBody(ctx, partition, stateKey, nil)
	if err != nil {
		return nil, false, err
	}
	return t, true, nil
}

// OpenHeadlessPartition creates a new headless tab under a fresh stateKey in
// the project's pooled context.
func (m *Manager) OpenHeadlessPartition(ctx context.Context, partition string) (*Target, string, error) {
	stateKey := "tab:" + newTabID()
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, "", err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	t, err := m.attachLockedBody(ctx, partition, stateKey, nil)
	if err != nil {
		return nil, "", err
	}
	return t, stateKey, nil
}

// OpenHeadless creates a new headless tab under a fresh stateKey and returns
// that key with its target. It has no FrameSink, so no panel shows it.
func (m *Manager) OpenHeadless(ctx context.Context) (*Target, string, error) {
	stateKey := "tab:" + newTabID()
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, "", err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	t, err := m.attachLocked(ctx, stateKey, nil)
	if err != nil {
		return nil, "", err
	}
	return t, stateKey, nil
}

// PartitionFromContext returns the project login pool carried on ctx by
// WithPartition ("" when absent: legacy per-surface behaviour).
func PartitionFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(partitionCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// WithPartition returns a context carrying the project login pool for a
// browser attach. The agent browser tool sets it from its projectKey; the
// panel/socket path sets it from the redeemed grant's partition.
func WithPartition(ctx context.Context, partition string) context.Context {
	if partition == "" {
		return ctx
	}
	return context.WithValue(ctx, partitionCtxKey{}, partition)
}

type partitionCtxKey struct{}

// AttachPartition lazily launches Chrome and creates the target in the
// project's pooled browser context. partition must be non-empty.
func (m *Manager) AttachPartition(ctx context.Context, partition, stateKey string, sink FrameSink) (*Target, error) {
	if err := m.preflightChrome(ctx, stateKey); err != nil {
		return nil, err
	}
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	return m.attachLockedPartition(ctx, partition, stateKey, sink)
}

// attachLockedPartition is attachLocked with an explicit project pool. A
// target that already exists keeps its original context; attachLocked
// returns it untouched apart from the sink.
func (m *Manager) attachLockedPartition(ctx context.Context, partition, stateKey string, sink FrameSink) (*Target, error) {
	if partition == "" {
		return m.attachLocked(ctx, stateKey, sink)
	}
	return m.attachLockedWithPartition(ctx, partition, stateKey, sink)
}

func (m *Manager) attachLockedWithPartition(ctx context.Context, partition, stateKey string, sink FrameSink) (*Target, error) {
	// Same body as attachLocked, but the browser context comes from the
	// project pool. Kept as its own function so the unpartitioned path —
	// and every test pinning it — stays byte-for-byte the old behaviour.
	return m.attachLockedBody(ctx, partition, stateKey, sink)
}

// attachLocked is Attach's body. The caller holds attachMu.
func (m *Manager) attachLocked(ctx context.Context, stateKey string, sink FrameSink) (*Target, error) {
	return m.attachLockedBody(ctx, "", stateKey, sink)
}

func (m *Manager) attachLockedBody(ctx context.Context, partition, stateKey string, sink FrameSink) (*Target, error) {
	if err := m.ensureChrome(ctx); err != nil {
		if errors.Is(err, ErrChromeNotFound) || errors.Is(err, ErrUnsupportedPlatform) {
			if m.opts.EmitNav != nil {
				m.opts.EmitNav(NavEvent{StateKey: stateKey, Error: err.Error()})
			}
		}
		return nil, err
	}

	m.mu.Lock()
	if existing, ok := m.targets[stateKey]; ok {
		// Replace sink
		existing.mu.Lock()
		existing.sink = sink
		existing.mu.Unlock()
		m.mu.Unlock()
		// Only a panel sink reads frames, so only a sink starts the screencast.
		if sink != nil {
			_ = existing.restartScreencast(ctx)
		}
		return existing, nil
	}
	m.mu.Unlock()

	// Create new target: need proxyServer URL. Chrome does not honor userinfo
	// in proxyServer, so the Fetch.authRequired handler (startHandlers) answers
	// 407 challenges with the tab's SCOPED username and the shared password.
	// The scope is the partition (one pooled context) or the state key (one
	// context per tab), the same identity the browser context is created for.
	scope := tabScope(partition, stateKey)
	m.mu.Lock()
	proxyURL := ""
	var proxyUser, proxyPass string
	if m.proxy != nil {
		proxyURL = m.proxy.ProxyServerURL()
		proxyUser = m.proxy.ScopedUser(scope)
		_, proxyPass = m.proxy.UserPass()
	}
	conn := m.conn
	m.mu.Unlock()
	if conn == nil {
		return nil, errors.New("chrome not running")
	}

	// 1. createBrowserContext: the project's pooled context when
	// partitioned, else today's per-tab context (launch) or the one
	// shared context (attach mode).
	var bcID string
	var err error
	pooled := partition != "" && !m.attachMode
	if pooled {
		bcID, err = m.browserContextForPartition(ctx, conn, partition, proxyURL)
	} else {
		bcID, err = m.browserContextFor(ctx, conn, proxyURL)
	}
	if err != nil {
		return nil, err
	}
	// 2. createTarget
	var tgtRes struct {
		TargetID string `json:"targetId"`
	}
	err = conn.Call(ctx, "", "Target.createTarget", map[string]string{
		"url":              "about:blank",
		"browserContextId": bcID,
	}, &tgtRes)
	if err != nil {
		if !m.attachMode && !pooled {
			_ = conn.Call(context.Background(), "", "Target.disposeBrowserContext", map[string]string{"browserContextId": bcID}, nil)
		}
		return nil, err
	}
	targetID := tgtRes.TargetID

	// 3. attachToTarget
	var attRes struct {
		SessionID string `json:"sessionId"`
	}
	err = conn.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID,
		"flatten":  true,
	}, &attRes)
	if err != nil {
		_ = conn.Call(context.Background(), "", "Target.closeTarget", map[string]string{"targetId": targetID}, nil)
		if !m.attachMode && !pooled {
			_ = conn.Call(context.Background(), "", "Target.disposeBrowserContext", map[string]string{"browserContextId": bcID}, nil)
		}
		return nil, err
	}
	sessionID := attRes.SessionID

	// Register the targetID early: attachedToTarget/targetInfoChanged can
	// arrive before the m.targets insert below. Removed on insert/Revoke.
	m.mu.Lock()
	m.pending[targetID] = stateKey
	m.mu.Unlock()

	// 4. Enable domains and auto-attach. Attach mode sets auto-attach inside
	// startHandlers instead, once its child-session guard is subscribed.
	if !m.attachMode {
		_ = conn.Call(ctx, sessionID, "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true}, nil)
	}
	_ = conn.Call(ctx, sessionID, "Page.enable", nil, nil)
	_ = conn.Call(ctx, sessionID, "Runtime.enable", nil, nil)
	_ = conn.Call(ctx, sessionID, "Network.enable", nil, nil)
	_ = conn.Call(ctx, sessionID, "Performance.enable", nil, nil)
	_ = conn.Call(ctx, sessionID, "Log.enable", nil, nil)
	m.injectInPageSelectPicker(ctx, conn, sessionID)

	t := &Target{
		manager:          m,
		stateKey:         stateKey,
		partition:        partition,
		proxyUser:        proxyUser,
		proxyPass:        proxyPass,
		scope:            scope,
		browserContextID: bcID,
		// A shared context is never disposed on tab close: attach mode
		// puts every tab in it, and a pooled project context holds the
		// project's login until RevokePartition.
		sharedContext: m.attachMode || pooled,
		targetID:      targetID,
		sessionID:     sessionID,
		sink:          sink,
		conn:          conn,
	}
	// The Performance domain was enabled above, so recording starts on.
	// PerfStop/PerfStart toggle it per socket command; the flag is the
	// authoritative state re-sent to each newly attached socket.
	t.perfRecording = true
	// Setup per-target event handlers + screencast
	if err := t.startHandlers(); err != nil {
		m.abandonTarget(t, targetID)
		return nil, err
	}
	// The login-state seed goes on before the tab is registered, so it is in
	// place before the caller's first navigation. A tab without it is closed.
	if err := m.registerLoginSeed(ctx, conn, sessionID, targetID, stateKey); err != nil {
		m.abandonTarget(t, targetID)
		return nil, err
	}
	m.installVaultObserver(ctx, conn, sessionID)
	t.startFileChooser()
	// A headless target has no sink to read frames: Chrome would stream them
	// into nothing, so the screencast starts only with a panel sink.
	if sink != nil {
		_ = t.restartScreencast(ctx)
	}

	m.mu.Lock()
	m.targets[stateKey] = t
	if m.partitionOf == nil {
		m.partitionOf = make(map[string]string)
	}
	m.partitionOf[stateKey] = partition
	delete(m.pending, targetID)
	// Cancel idle timer if any
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	m.mu.Unlock()

	// The target's own title poll (Target.watchTitle) probes immediately, so no
	// initial TitleEvent is needed here.
	return t, nil
}

// ErrNoTarget is returned by SetFiles when stateKey has no attached target.
var ErrNoTarget = errors.New("no chrome target for state key")

// SetFiles forwards uploaded file paths to stateKey's pending file chooser.
func (m *Manager) SetFiles(ctx context.Context, stateKey string, paths []string) error {
	m.mu.Lock()
	t, ok := m.targets[stateKey]
	m.mu.Unlock()
	if !ok {
		return ErrNoTarget
	}
	return t.SetFiles(ctx, paths)
}

// TrustHost records that the user accepted host's untrusted certificate for
// stateKey (host is "name" or "name:port", as the SPA reports it) and, when
// that tab is already on the host, tells Chrome to stop enforcing it.
func (m *Manager) TrustHost(ctx context.Context, stateKey, host string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	m.mu.Lock()
	if m.trusted == nil {
		m.trusted = make(map[string]map[string]bool)
	}
	if m.trusted[stateKey] == nil {
		m.trusted[stateKey] = make(map[string]bool)
	}
	m.trusted[stateKey][host] = true
	t, ok := m.targets[stateKey]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return t.applyCertPolicy(ctx)
}

func (m *Manager) isTrusted(stateKey, hostname, hostport string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	hosts := m.trusted[stateKey]
	return hosts[hostname] || hosts[hostport]
}

// RevokePartition closes every target in one project pool and disposes its
// pooled browser context. Called on project removal / explicit sign-out;
// never on ordinary tab close (which keeps the pooled context and login).
func (m *Manager) RevokePartition(partition string) {
	if partition == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	m.mu.Lock()
	var keys []string
	for k, p := range m.partitionOf {
		if p == partition {
			keys = append(keys, k)
		}
	}
	bcID := m.partitionCtxs[partition]
	delete(m.partitionCtxs, partition)
	conn := m.conn
	m.mu.Unlock()
	for _, k := range keys {
		if err := m.closeTarget(ctx, k); err != nil && !errors.Is(err, ErrNoTarget) && m.opts.Log != nil {
			m.opts.Log.Printf("browse cdp: revoke partition %s tab %s: %v", partition, k, err)
		}
	}
	if conn != nil && bcID != "" {
		_ = conn.Call(ctx, "", "Target.disposeBrowserContext", map[string]string{"browserContextId": bcID}, nil)
	}
}

// Revoke closes target + disposes context; no-op if absent.
func (m *Manager) Revoke(stateKey string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := m.closeTarget(ctx, stateKey)
	if err != nil && !errors.Is(err, ErrNoTarget) && m.opts.Log != nil {
		m.opts.Log.Printf("browse cdp: revoke %s: %v", stateKey, err)
	}
}

// CloseTarget closes stateKey's tab for good: its Chrome target and, unless the
// tab shares its opener's browser context, that context too. The tab is removed
// from the manager first, so a later EnsureHeadless for the key attaches a fresh
// one. An absent key is an error wrapping ErrNoTarget, and Chrome is not called.
// ctx bounds the Chrome calls.
func (m *Manager) CloseTarget(ctx context.Context, stateKey string) error {
	m.attachMu.Lock()
	defer m.attachMu.Unlock()
	return m.closeTarget(ctx, stateKey)
}

// closeTarget unlinks stateKey's target, tears it down in Chrome, and arms the
// idle shutdown when no target remains. Every Chrome error is returned, joined,
// after the teardown has run as far as it can.
func (m *Manager) closeTarget(ctx context.Context, stateKey string) error {
	m.mu.Lock()
	t, ok := m.targets[stateKey]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("close %s: %w", stateKey, ErrNoTarget)
	}
	delete(m.targets, stateKey)
	delete(m.trusted, stateKey)
	delete(m.partitionOf, stateKey)
	delete(m.pending, t.targetID)
	needIdle := len(m.targets) == 0 && m.opts.IdleTimeout > 0
	conn := m.conn
	m.mu.Unlock()

	// Stop screencast and close target
	t.Detach()
	t.stopHandlers()
	t.releaseTopLevelHost()
	var errs []error
	if conn != nil {
		if err := conn.Call(ctx, "", "Target.closeTarget", map[string]string{"targetId": t.targetID}, nil); err != nil {
			errs = append(errs, fmt.Errorf("Target.closeTarget %s: %w", t.targetID, err))
		}
		if !t.sharedContext {
			if err := conn.Call(ctx, "", "Target.disposeBrowserContext", map[string]string{"browserContextId": t.browserContextID}, nil); err != nil {
				errs = append(errs, fmt.Errorf("Target.disposeBrowserContext %s: %w", t.browserContextID, err))
			}
		}
	}

	if needIdle {
		m.mu.Lock()
		m.armIdleLocked()
		m.mu.Unlock()
	}
	return errors.Join(errs...)
}

// armIdleLocked starts the idle shutdown timer. When it fires with no target
// left, Chrome is closed. The caller holds m.mu.
func (m *Manager) armIdleLocked() {
	if m.idleTimer != nil {
		m.idleTimer.Stop()
	}
	m.idleTimer = time.AfterFunc(m.opts.IdleTimeout, func() {
		m.mu.Lock()
		conn := m.conn
		cfn := m.cleanup
		should := len(m.targets) == 0 && m.conn != nil && m.cleanup != nil
		if should {
			m.cleanup = nil
			m.conn = nil
			m.exited = nil
			// Chrome is about to close: pooled contexts go with it.
			m.partitionCtxs = make(map[string]string)
			m.partitionOf = make(map[string]string)
		}
		m.mu.Unlock()
		if should {
			bctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = conn.Call(bctx, "", "Browser.close", nil, nil)
			cancel()
			cfn()
		}
	})
}

// Close shuts down Chrome via Browser.close, waits for exit bounded by ctx, closes proxy, removes temp dir (via cleanup).
func (m *Manager) Close(ctx context.Context) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	conn := m.conn
	exited := m.exited
	cleanup := m.cleanup
	proxy := m.proxy
	targets := m.targets
	contexts := m.attachContexts
	m.cleanup = nil
	m.conn = nil
	m.exited = nil
	m.proxy = nil
	m.targets = make(map[string]*Target)
	m.attachContexts = nil
	m.sharedBC = ""
	m.sharedBCOwner = nil
	m.partitionCtxs = make(map[string]string)
	m.partitionOf = make(map[string]string)
	m.mu.Unlock()

	if conn != nil {
		if m.attachMode {
			// An attached browser is not ours to shut down: close our tabs and
			// the contexts we created, then the connection. Never Browser.close.
			m.releaseAttached(ctx, conn, targets, contexts)
		} else {
			_ = conn.Call(ctx, "", "Browser.close", nil, nil)
		}
		_ = conn.Close()
	}
	if exited != nil {
		waitCtx := ctx
		var cancel context.CancelFunc
		if _, ok := ctx.Deadline(); !ok {
			waitCtx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
			defer cancel()
		}
		select {
		case <-exited:
		case <-waitCtx.Done():
		}
	}
	if cleanup != nil {
		cleanup()
	}
	if proxy != nil {
		_ = proxy.Close()
	}
	return nil
}

func (m *Manager) emitNav(ev NavEvent) {
	if m.opts.EmitNav != nil {
		m.opts.EmitNav(ev)
	}
}

func (m *Manager) emitTitle(ev TitleEvent) {
	if m.opts.EmitTitle != nil {
		m.opts.EmitTitle(ev)
	}
}

// EmitTitleForTest fires the configured EmitTitle closure exactly as
// emitTargetTitle would (payload passthrough, no lock held by the caller).
func (m *Manager) EmitTitleForTest(ev TitleEvent) { m.emitTitle(ev) }

// TargetKeys lists the stateKeys with a live Chrome target.
func (m *Manager) TargetKeys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.targets))
	for k := range m.targets {
		keys = append(keys, k)
	}
	return keys
}

// LookupTarget returns the live target for stateKey without touching its
// FrameSink, so an agent tool can drive a tab the user is viewing without
// stealing its screencast. Unlike Attach it never creates a target: a tab
// that was never attached in Chrome mode reports false.
func (m *Manager) LookupTarget(stateKey string) (*Target, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.targets[stateKey]
	return t, ok
}

// TargetPerf snapshots every target's Performance metrics, keyed by stateKey.
// JSHeapUsedSize backs the Processes tab memory column; TaskDuration is
// available for CPU attribution. Targets without samples yet are absent.
func (m *Manager) TargetPerf() map[string]map[string]float64 {
	m.mu.Lock()
	targets := make(map[string]*Target, len(m.targets))
	for k, t := range m.targets {
		targets[k] = t
	}
	m.mu.Unlock()
	out := make(map[string]map[string]float64, len(targets))
	for k, t := range targets {
		out[k] = t.PerfSnapshot()
	}
	return out
}

// RendererProcess is one Chrome renderer from SystemInfo.getProcessInfo.
type RendererProcess struct {
	PID     int32
	CPUTime float64 // cumulative seconds of CPU time
	Title   string  // page title/URL as reported by Chrome
}

// RendererProcesses queries the browser-level SystemInfo.getProcessInfo and
// returns the renderer-type processes. Best-effort: older Chrome builds may
// lack the method (nil error, empty result — callers fall back to JS heap).
func (m *Manager) RendererProcesses(ctx context.Context) ([]RendererProcess, error) {
	m.mu.Lock()
	conn := m.conn
	m.mu.Unlock()
	if conn == nil {
		return nil, nil
	}
	var res struct {
		ProcessInfo []struct {
			ID      string  `json:"id"`
			Type    string  `json:"type"`
			Title   string  `json:"title"`
			CPUTime float64 `json:"cpuTime"`
		} `json:"processInfo"`
	}
	if err := conn.Call(ctx, "", "SystemInfo.getProcessInfo", nil, &res); err != nil {
		return nil, nil
	}
	var out []RendererProcess
	for _, pi := range res.ProcessInfo {
		if pi.Type != "renderer" {
			continue
		}
		var pid int32
		if n, err := strconv.Atoi(pi.ID); err == nil {
			pid = int32(n)
		}
		out = append(out, RendererProcess{PID: pid, CPUTime: pi.CPUTime, Title: pi.Title})
	}
	return out, nil
}

// EmitNavForTest fires the configured EmitNav closure exactly as emitNav
// would. Package consumers (internal/browse) use it to pin the adapter
// contract — payload passthrough plus the chrome-mode stamp — without
// launching Chrome.
func (m *Manager) EmitNavForTest(ev NavEvent) { m.emitNav(ev) }

// isHTTPSScheme checks http/https
func isHTTPSScheme(u string) bool {
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// inPageSelectPickerScript switches every <select> to Chrome's customizable
// select (appearance: base-select) so its picker renders in the page's top
// layer. Headless Chrome draws the native <select> popup as a separate OS
// widget: the screencast never shows it and Input.dispatchKeyEvent on the
// page session never reaches it, so clicking a dropdown or pressing
// ArrowDown appeared to do nothing. With base-select the picker is part of
// the frame and mouse/arrow/Enter work as in-page DOM events. Uses
// adoptedStyleSheets because the script runs before <head> exists.
//
// The second rule hides the date/time picker icon: its calendar/clock popup
// is the same kind of invisible off-frame widget, and opening then dismissing
// it can freeze the page session for ~10s. Without the icon the value is
// still editable per segment (click a segment, ArrowUp/Down or type digits).
const inPageSelectPickerScript = `(() => {
	try {
		const s = new CSSStyleSheet();
		s.replaceSync(
			'select, ::picker(select) { appearance: base-select; }' +
			'input::-webkit-calendar-picker-indicator { display: none; }');
		document.adoptedStyleSheets = [...document.adoptedStyleSheets, s];
	} catch (e) {
		console.warn('ocode: in-page select picker unavailable', e);
	}
})();`

// injectInPageSelectPicker registers inPageSelectPickerScript for every
// document (all frames) of the session, including one already loaded
// (runImmediately). Failure is non-fatal: the tab still works, only native
// <select> dropdowns stay invisible.
func (m *Manager) injectInPageSelectPicker(ctx context.Context, conn *Conn, sessionID string) {
	if err := conn.Call(ctx, sessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": inPageSelectPickerScript, "runImmediately": true,
	}, nil); err != nil && m.opts.Log != nil {
		m.opts.Log.Printf("browse: addScriptToEvaluateOnNewDocument (select picker) failed: %v", err)
	}
}
