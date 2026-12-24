package cdp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrBlocked is wrapped by a policy dialer's Control hook (or a test dialer)
// to signal that the connect target fell in a blocked/private range. The
// proxy maps it to HTTP 403 so the page sees a "blocked" network error rather
// than a generic connection failure. Part 05's browse.NewSafeDialer wraps its
// private-address sentinel with this so the real Chrome egress guard also
// yields 403.
var ErrBlocked = errors.New("cdp: proxy policy blocked connection")

// proxyRealm authenticates proxy clients (Chrome). Both plain and CONNECT
// requests require it.
const proxyRealm = "ocode-browse"

// EgressProxy is an in-process HTTP forward proxy bound to loopback whose
// outbound connections all go through a caller-supplied SSRF-safe dialer. It
// handles plain absolute-URI requests (GET/POST…), HTTP Upgrade (WebSocket)
// tunnels, and CONNECT (https/wss) tunnels. Chrome is configured to route a
// browser context through it via Target.createBrowserContext proxyServer.
type EgressProxy struct {
	ln       net.Listener
	server   *http.Server
	dialer   *net.Dialer
	username string
	password string

	mu      sync.Mutex
	tunnels map[net.Conn]struct{}
	closed  bool

	// allowed holds, per scope, the canonical "host:port" keys (lowercase,
	// explicit port) of hosts that scope's targets show as their TOP-LEVEL
	// page, refcounted. A scope is the browser context a request came from
	// (tabScope); the proxy learns it from the scoped username (authScope), so
	// one context's top-level pages never open a dial for another context.
	// What a registration admits is decided by allowFor: a public host admits
	// only its own host:port, a loopback host admits any port on a loopback
	// name, a private literal admits any port on that same literal. Dials to
	// an admitted host bypass the policy dialer's private-IP guard. Link-local
	// and metadata destinations stay denied even for these (dialTopLevel).
	// Everything else, including a public page's subrequests to private
	// ranges, stays policed.
	allowMu sync.Mutex
	allowed map[string]map[string]int

	// loopbackReleased records, per scope, when a loopback top-level host was
	// last released (ReleaseHost). The navigation rule (navigationToLoopback)
	// admits a return navigation to any loopback port only within
	// navigationReleaseWindow of that release, so a scope that never showed a
	// loopback page, or showed one long ago, gets no such exception. Guarded by
	// allowMu.
	loopbackReleased map[string]time.Time
	// clock is the time source for loopbackReleased; nil means time.Now. Tests
	// inject it.
	clock func() time.Time

	// resolver looks up top-level host names before they are pinned.
	// net.DefaultResolver in production; tests inject a fake.
	resolver upstreamResolver
	// dialPinned connects to one already-checked IP literal. Defaults to a
	// net.Dialer with the metadata/link-local deny on its Control hook.
	dialPinned func(ctx context.Context, network, addr string) (net.Conn, error)
}

// upstreamResolver is the name lookup for top-level hosts.
type upstreamResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// upstreamMetadataHost is the GCP metadata name. It is refused before any
// lookup, so a resolver answering it with a public address cannot pass.
const upstreamMetadataHost = "metadata.google.internal"

// upstreamDeniedPrefixes and upstreamDeniedAddrs are the destinations a
// top-level navigation may never reach: link-local ranges and cloud metadata
// endpoints. Loopback, LAN, CGNAT and ULA stay governed by the allow rules,
// so the exact metadata addresses are listed rather than their enclosing ranges.
var upstreamDeniedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"), // IPv4 link-local, incl. 169.254.169.254
	netip.MustParsePrefix("fe80::/10"),      // IPv6 link-local
}

var upstreamDeniedAddrs = []netip.Addr{
	netip.MustParseAddr("100.100.100.200"), // Alibaba Cloud metadata (sits inside CGNAT)
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IPv6 metadata (sits inside ULA)
}

// upstreamDenied reports whether ip is a link-local or metadata destination.
// IPv4-mapped IPv6 is unmapped first, and the zone is stripped because
// netip.Prefix.Contains returns false for zoned addresses (fe80::1%en0).
func upstreamDenied(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	for _, p := range upstreamDeniedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return slices.Contains(upstreamDeniedAddrs, ip)
}

// denyUpstreamControl is the connect-time form of upstreamDenied. It sees the
// address the socket is about to dial, so it re-checks the pinned IP literal.
func denyUpstreamControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("egress: unparseable dial address %q: %w", address, err)
	}
	if upstreamDenied(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrBlocked, ap.Addr())
	}
	return nil
}

// newPinnedDial returns the connect function for top-level hosts, using the
// policy dialer's timeouts and the metadata/link-local deny at connect time.
func newPinnedDial(policy *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: policy.Timeout, KeepAlive: policy.KeepAlive, Control: denyUpstreamControl}
	return d.DialContext
}

// NewEgressProxy binds 127.0.0.1:0, generates a random 24-byte proxy
// credential, and starts serving. dialer may be nil (then outbound dials are
// unrestricted — used by tests reaching httptest loopback upstreams).
func NewEgressProxy(dialer *net.Dialer) (*EgressProxy, error) {
	if dialer == nil {
		dialer = &net.Dialer{}
	}
	cred := make([]byte, 18) // 18 bytes -> 24 base64 chars across two fields
	if _, err := rand.Read(cred); err != nil {
		return nil, fmt.Errorf("egress: generate credential: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("egress: listen: %w", err)
	}
	p := &EgressProxy{
		ln:               ln,
		dialer:           dialer,
		username:         base64.RawURLEncoding.EncodeToString(cred[:9]),
		password:         base64.RawURLEncoding.EncodeToString(cred[9:]),
		tunnels:          make(map[net.Conn]struct{}),
		allowed:          make(map[string]map[string]int),
		loopbackReleased: make(map[string]time.Time),
		resolver:         net.DefaultResolver,
	}
	p.dialPinned = newPinnedDial(dialer)
	p.server = &http.Server{
		Handler:           http.HandlerFunc(p.handle),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = p.server.Serve(ln) }()
	return p, nil
}

// canonHostPort lowercases host and fills in defaultPort when hostport has
// none, so "LocalHost" (plain http) and "localhost:80" key identically.
func canonHostPort(hostport string, defaultPort int) string {
	h, prt, err := net.SplitHostPort(hostport)
	if err != nil {
		h, prt = hostport, strconv.Itoa(defaultPort)
	}
	return net.JoinHostPort(strings.ToLower(strings.Trim(h, "[]")), prt)
}

// tabScope is the proxy scope of a tab's browser context: the project partition
// when it has one (one pooled context per partition, launch mode), else the
// state key (one context per unpartitioned tab). The prefix keeps a partition
// name and a state key from ever naming the same scope.
func tabScope(partition, stateKey string) string {
	if partition != "" {
		return "partition:" + partition
	}
	return "state:" + stateKey
}

// scopeUserSep joins the base proxy username and an encoded scope. Neither the
// base (base64url) nor base64url itself contains '.', so the first '.' splits.
const scopeUserSep = "."

// ScopedUser returns the proxy username a browser context in scope answers
// Fetch.authRequired with. The scope is base64url-encoded, because Basic auth
// usernames cannot contain ':' and scope strings do. An empty scope returns the
// base username, which authenticates but never gains an allow rule.
func (p *EgressProxy) ScopedUser(scope string) string {
	if scope == "" {
		return p.username
	}
	return p.username + scopeUserSep + base64.RawURLEncoding.EncodeToString([]byte(scope))
}

// authScope maps a Proxy-Authorization username to its scope. It accepts the
// base username (scope "") and base + "." + base64url(scope), and only the
// canonical encoding of a non-empty scope, so each scope has exactly one
// username. Any other form is refused by handle.
func (p *EgressProxy) authScope(user string) (string, bool) {
	if user == p.username {
		return "", true
	}
	enc, ok := strings.CutPrefix(user, p.username+scopeUserSep)
	if !ok || enc == "" {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != enc {
		return "", false
	}
	return string(raw), true
}

// AllowHost registers hostport (default port 80 when absent) as a top-level
// navigation host of scope. Refcounted; pair every call with ReleaseHost. An
// empty scope is ignored: only a scoped username can hold a rule.
func (p *EgressProxy) AllowHost(scope, hostport string) {
	if scope == "" {
		return
	}
	key := canonHostPort(hostport, 80)
	p.allowMu.Lock()
	defer p.allowMu.Unlock()
	rules := p.allowed[scope]
	if rules == nil {
		rules = make(map[string]int)
		p.allowed[scope] = rules
	}
	rules[key]++
}

// ReleaseHost drops one AllowHost reference of scope. The host is policed again
// once no target of that scope holds it, and the scope's rules are dropped with
// its last reference.
func (p *EgressProxy) ReleaseHost(scope, hostport string) {
	if scope == "" {
		return
	}
	key := canonHostPort(hostport, 80)
	p.allowMu.Lock()
	defer p.allowMu.Unlock()
	rules := p.allowed[scope]
	if rules == nil {
		return
	}
	if n := rules[key]; n <= 1 {
		delete(rules, key)
	} else {
		rules[key] = n - 1
	}
	if len(rules) == 0 {
		delete(p.allowed, scope)
	}
	// A loopback page leaving the tab starts its return-navigation window.
	// Only a loopback release is recorded: a public page's release grants
	// nothing to a loopback return.
	if host, _, err := net.SplitHostPort(key); err == nil && loopbackName(host) {
		p.recordLoopbackReleaseLocked(scope)
	}
}

// navigationReleaseWindow bounds how long after a loopback page leaves a tab a
// return navigation to a loopback port is still admitted (navigationToLoopback).
const navigationReleaseWindow = 10 * time.Minute

// recordLoopbackReleaseLocked stamps scope's loopback release with the current
// time and drops stamps older than the window. The caller holds allowMu.
func (p *EgressProxy) recordLoopbackReleaseLocked(scope string) {
	now := p.timeNow()
	if p.loopbackReleased == nil {
		p.loopbackReleased = make(map[string]time.Time)
	}
	for s, at := range p.loopbackReleased {
		if now.Sub(at) >= navigationReleaseWindow {
			delete(p.loopbackReleased, s)
		}
	}
	p.loopbackReleased[scope] = now
}

// timeNow is the proxy's clock: the injected one, else time.Now.
func (p *EgressProxy) timeNow() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

// loopbackReleasedWithin reports whether scope released a loopback top-level
// host less than navigationReleaseWindow ago. A scope that never held one
// reports false.
func (p *EgressProxy) loopbackReleasedWithin(scope string) bool {
	p.allowMu.Lock()
	at, ok := p.loopbackReleased[scope]
	now := p.timeNow()
	p.allowMu.Unlock()
	return ok && now.Sub(at) < navigationReleaseWindow
}

// commitAdmitted reports whether a page-started commit of hostport may register
// under scope. It may when the scope already admits the host (allowFor: an exact
// registration, the private literal rule, or a loopback name under a loopback
// registration), or when hostport is a loopback name inside the return window
// after a loopback release. A public or LAN host the scope never admitted
// registers nothing. The decision reads host text only, never a resolved address.
func (p *EgressProxy) commitAdmitted(scope, hostport string) bool {
	if scope == "" {
		return false
	}
	if p.allowFor(scope, hostport, 80) != allowNone {
		return true
	}
	host, _, err := net.SplitHostPort(canonHostPort(hostport, 80))
	return err == nil && loopbackName(host) && p.loopbackReleasedWithin(scope)
}

// allowMode is what a scope's registrations admit for one request.
type allowMode int

const (
	// allowNone: no registration covers the request; the policy dialer decides.
	allowNone allowMode = iota
	// allowExact: the request's host:port is itself a registered top-level host.
	allowExact
	// allowLoopback: a loopback top-level is registered and the request host is
	// a loopback name (localhost, *.localhost, 127/8, ::1), any port.
	allowLoopback
	// allowPrivate: a private (RFC 1918 / ULA) literal top-level is registered
	// and the request host is that same literal, any port.
	allowPrivate
)

// allowFor decides what scope's registrations admit for hostport. The decision
// reads only the literal host text of the request and of each registration,
// never a resolved address, so a public name that resolves to loopback or to a
// LAN address is not matched (DNS rebinding). Metadata and link-local literals
// are never private or loopback, so no registration admits them.
func (p *EgressProxy) allowFor(scope, hostport string, defaultPort int) allowMode {
	if scope == "" {
		return allowNone
	}
	key := canonHostPort(hostport, defaultPort)
	host, _, err := net.SplitHostPort(key)
	if err != nil {
		return allowNone
	}
	p.allowMu.Lock()
	defer p.allowMu.Unlock()
	rules := p.allowed[scope]
	if rules[key] > 0 {
		return allowExact
	}
	reqLit, reqIsLit := hostLiteral(normalizeHost(host))
	for top := range rules {
		th, _, err := net.SplitHostPort(top)
		if err != nil {
			continue
		}
		if loopbackName(th) {
			if loopbackName(host) {
				return allowLoopback
			}
			continue
		}
		topLit, ok := hostLiteral(normalizeHost(th))
		if !ok || !topLit.Unmap().IsPrivate() || !reqIsLit {
			continue
		}
		if reqLit.Unmap() == topLit.Unmap() {
			return allowPrivate
		}
	}
	return allowNone
}

// loopbackName reports whether host (canonical, lowercase) is a loopback name:
// "localhost", "*.localhost", or a loopback IP literal (127/8, ::1, and their
// IPv4-mapped forms). It never resolves a name.
func loopbackName(host string) bool {
	h := normalizeHost(host)
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	a, ok := hostLiteral(h)
	return ok && a.Unmap().IsLoopback()
}

// hostAllowed reports whether scope's registrations admit host:port.
func (p *EgressProxy) hostAllowed(scope, host string, port int) bool {
	return p.allowFor(scope, net.JoinHostPort(host, strconv.Itoa(port)), port) != allowNone
}

// dialFor picks the dial function for one upstream of scope: the policy dialer
// normally, dialLoopback for a loopback wildcard, or dialTopLevel for an exact
// or private-literal registration.
func (p *EgressProxy) dialFor(scope, hostport string, defaultPort int) func(ctx context.Context, network, addr string) (net.Conn, error) {
	switch p.allowFor(scope, hostport, defaultPort) {
	case allowExact, allowPrivate:
		return p.dialTopLevel
	case allowLoopback:
		return p.dialLoopback
	default:
		return p.dialer.DialContext
	}
}

// dialTopLevel dials a registered top-level navigation host. The name is
// resolved here, every address is checked against upstreamDenied, and the
// checked addresses are dialed as IP literals in order. The connect never
// re-resolves the name, so DNS rebinding cannot swap in a different answer.
// Loopback and LAN stay reachable, as the allow rules always permitted.
func (p *EgressProxy) dialTopLevel(ctx context.Context, network, hostport string) (net.Conn, error) {
	return p.dialChecked(ctx, network, hostport, nil)
}

// dialLoopback dials a request admitted by a loopback top-level registration.
// It keeps only the loopback addresses the name resolved to, so a loopback name
// that answers with a LAN or public address cannot reach that address.
func (p *EgressProxy) dialLoopback(ctx context.Context, network, hostport string) (net.Conn, error) {
	return p.dialChecked(ctx, network, hostport, netip.Addr.IsLoopback)
}

// dialChecked resolves hostport's host once, keeps the addresses keep admits
// (all of them when keep is nil), and dials them as IP literals in order.
func (p *EgressProxy) dialChecked(ctx context.Context, network, hostport string, keep func(netip.Addr) bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, fmt.Errorf("egress: top-level dial %q: %w", hostport, err)
	}
	addrs, err := p.resolveTopLevel(ctx, host)
	if err != nil {
		return nil, err
	}
	if keep != nil {
		kept := make([]netip.Addr, 0, len(addrs))
		for _, a := range addrs {
			if keep(a) {
				kept = append(kept, a)
			}
		}
		if len(kept) == 0 {
			return nil, fmt.Errorf("%w: %s resolves to no loopback address", ErrBlocked, host)
		}
		addrs = kept
	}
	var lastErr error
	for _, a := range addrs {
		conn, dialErr := p.dialPinned(ctx, network, net.JoinHostPort(a.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// resolveTopLevel returns the checked addresses for one top-level host. An IP
// literal is used as-is; a name is looked up once. Any denied address refuses
// the whole host (fail closed), wrapping ErrBlocked so the page sees a 403.
func (p *EgressProxy) resolveTopLevel(ctx context.Context, host string) ([]netip.Addr, error) {
	name := strings.TrimSuffix(strings.ToLower(host), ".")
	if name == upstreamMetadataHost {
		return nil, fmt.Errorf("%w: metadata hostname %s", ErrBlocked, host)
	}
	var addrs []netip.Addr
	if lit, perr := netip.ParseAddr(name); perr == nil {
		addrs = []netip.Addr{lit}
	} else {
		resolved, rerr := p.resolver.LookupNetIP(ctx, "ip", name)
		if rerr != nil {
			return nil, fmt.Errorf("egress: resolve %q: %w", host, rerr)
		}
		addrs = resolved
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("egress: resolve %q: no addresses", host)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		a = a.Unmap().WithZone("")
		if upstreamDenied(a) {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlocked, host, a)
		}
		out = append(out, a)
	}
	return out, nil
}

// ProxyServerURL returns the proxy URL to hand to Chrome's
// Target.createBrowserContext proxyServer. Chrome does not reliably honor
// userinfo embedded in this URL, so credentials are supplied out-of-band via
// CDP Fetch.authRequired (see target.go:handleAuthRequired).
func (p *EgressProxy) ProxyServerURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", p.AddrPort())
}

// AddrPort returns the bound port (test/manager convenience).
func (p *EgressProxy) AddrPort() int {
	return p.ln.Addr().(*net.TCPAddr).Port
}

// Addr returns the full bound address.
func (p *EgressProxy) Addr() string { return p.ln.Addr().String() }

// Credential returns "username:password" (test-only auth inspection).
func (p *EgressProxy) Credential() string { return p.username + ":" + p.password }

// UserPass returns the base proxy username and the password, for CDP
// Fetch.authRequired handling: Chrome does not honor userinfo embedded in
// createBrowserContext's proxyServer, so the manager answers 407 challenges
// itself. A browser context answers with ScopedUser(scope) and this password.
// The base username carries no scope, so it never gains an allow rule.
func (p *EgressProxy) UserPass() (string, string) { return p.username, p.password }

// Close stops the listener and closes all active tunnels.
func (p *EgressProxy) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	tunnels := p.tunnels
	p.tunnels = make(map[net.Conn]struct{})
	p.mu.Unlock()

	for c := range tunnels {
		_ = c.Close()
	}
	return p.server.Close()
}

func (p *EgressProxy) handle(w http.ResponseWriter, r *http.Request) {
	// Belt-and-braces peer check: only loopback clients may use the proxy.
	if ip := loopbackPeer(r.RemoteAddr); ip == "" {
		http.Error(w, "proxy: non-loopback peer refused", http.StatusForbidden)
		return
	}
	user, pass, ok := parseProxyAuth(r.Header.Get("Proxy-Authorization"))
	scope, scopeOK := p.authScope(user)
	if !ok || !scopeOK || pass != p.password {
		w.Header().Set("Proxy-Authenticate", `Basic realm="`+proxyRealm+`"`)
		w.WriteHeader(http.StatusProxyAuthRequired)
		return
	}
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r, scope)
		return
	}
	// Check for WebSocket upgrade before stripping hop-by-hop headers,
	// otherwise the Upgrade header would already be gone.
	isUpgrade := isUpgradeRequest(r)
	if isUpgrade {
		p.handleUpgrade(w, r, scope)
		return
	}
	stripHopByHop(r.Header)
	p.handlePlain(w, r, scope)
}

// parseProxyAuth decodes a Proxy-Authorization: Basic <base64> header.
func parseProxyAuth(header string) (user, pass string, ok bool) {
	const prefix = "Basic "
	if !strings.HasPrefix(header, prefix) {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(header[len(prefix):]))
	if err != nil {
		return "", "", false
	}
	s := string(decoded)
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

func loopbackPeer(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip != nil && ip.IsLoopback() {
		return host
	}
	return ""
}

func isUpgradeRequest(r *http.Request) bool {
	for _, v := range r.Header.Values("Upgrade") {
		if strings.EqualFold(strings.TrimSpace(v), "websocket") {
			return true
		}
	}
	return false
}

// handlePlain forwards an absolute-URI HTTP request to the upstream, relaying
// status/headers/body. Dialer policy blocks map to 403; other failures to 502.
func (p *EgressProxy) handlePlain(w http.ResponseWriter, r *http.Request, scope string) {
	req := r.Clone(r.Context())
	req.RequestURI = ""
	req.URL.Scheme = r.URL.Scheme
	req.URL.Host = r.URL.Host
	// Ensure the Host header matches the upstream, not the proxy.
	req.Host = r.URL.Host

	dial := p.dialFor(scope, req.URL.Host, 80)
	if p.allowFor(scope, req.URL.Host, 80) == allowNone && p.navigationToLoopback(scope, r) {
		dial = p.dialLoopback
	}
	tr := &http.Transport{DialContext: dial, Proxy: nil, DisableCompression: true}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		p.classifyDialErr(w, err)
		return
	}
	defer resp.Body.Close()
	copyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// navigationToLoopback reports whether a plain request is a browser top-level
// document navigation to a loopback name, from a scope that released a loopback
// page within navigationReleaseWindow. It is the OAuth/login return path: an
// outside login page sends the tab back to the localhost app, and the allow
// rule for that app was released when the outside page committed. Any loopback
// port qualifies, because a callback often lives on a different port than the
// app page. A scope that never showed a loopback page, or showed one too long
// ago, gets nothing. The request is admitted per request and leaves no state
// behind, so a cancelled navigation opens nothing.
//
// The three Sec-Fetch/Sec-Purpose headers are set by the browser, and page
// scripts cannot forge them. CONNECT, upgrades, iframes and fetch never reach
// this rule. Only a loopback host qualifies, never a LAN literal. The caller
// must check allowFor first.
func (p *EgressProxy) navigationToLoopback(scope string, r *http.Request) bool {
	if scope == "" {
		return false
	}
	host, _, err := net.SplitHostPort(canonHostPort(r.URL.Host, 80))
	if err != nil || !loopbackName(host) {
		return false
	}
	if r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document" {
		return false
	}
	// Presence, not value: any Sec-Purpose (prefetch, prerender) disqualifies.
	if _, ok := r.Header["Sec-Purpose"]; ok {
		return false
	}
	return p.loopbackReleasedWithin(scope)
}

// classifyDialErr writes the proxy's dial-failure response: 403 for a policy
// block (ErrBlocked), 502 otherwise.
func (p *EgressProxy) classifyDialErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrBlocked) {
		// Readable by the page (ACAO:*) and by CDP Network.responseReceived:
		// the static body/headers carry only the block verdict, nothing from
		// the refused upstream. Without ACAO the page sees an opaque CORS
		// failure (net::ERR_FAILED) and the drawer cannot attribute the block.
		w.Header().Set("X-Ocode-Blocked", "private address")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, "blocked: private address", http.StatusForbidden)
		return
	}
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		http.Error(w, "proxy closing", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "proxy: dial failed", http.StatusBadGateway)
}

// handleUpgrade tunnels an Upgrade (WebSocket) request: dial the upstream, relay
// the request, then byte-pipe both directions once the upstream answers 101.
func (p *EgressProxy) handleUpgrade(w http.ResponseWriter, r *http.Request, scope string) {
	target := r.URL.Host
	if target == "" {
		target = r.Host
	}
	up, err := p.dialFor(scope, target, 80)(r.Context(), "tcp", target)
	if err != nil {
		p.classifyDialErr(w, err)
		return
	}
	p.trackTunnel(up)
	defer p.untrackTunnel(up)
	closeUp := true
	defer func() {
		if closeUp {
			_ = up.Close()
		}
	}()

	req := r.Clone(r.Context())
	req.RequestURI = r.URL.RequestURI()
	stripHopByHop(req.Header)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	if err := req.Write(up); err != nil {
		http.Error(w, "proxy: upgrade write failed", http.StatusBadGateway)
		return
	}
	br := bufio.NewReader(up)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		http.Error(w, "proxy: upgrade response failed", http.StatusBadGateway)
		return
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		http.Error(w, "proxy: upstream refused upgrade", resp.StatusCode)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "proxy: hijack unsupported", http.StatusInternalServerError)
		return
	}
	clientRW, clientW, err := hj.Hijack()
	if err != nil {
		http.Error(w, "proxy: hijack failed", http.StatusInternalServerError)
		return
	}
	// Relay the 101 response (status line + relevant headers) to the client.
	fmt.Fprintf(clientRW, "HTTP/1.1 101 Switching Protocols\r\n")
	fmt.Fprintf(clientRW, "Upgrade: websocket\r\n")
	fmt.Fprintf(clientRW, "Connection: Upgrade\r\n")
	for k, vs := range resp.Header {
		if strings.EqualFold(k, "Upgrade") || strings.EqualFold(k, "Connection") {
			continue
		}
		for _, v := range vs {
			fmt.Fprintf(clientRW, "%s: %s\r\n", k, v)
		}
	}
	fmt.Fprint(clientRW, "\r\n")
	if err := clientW.Flush(); err != nil {
		_ = up.Close()
		_ = clientRW.Close()
		return
	}
	// Bidirectional pipe. Use br (buffered reader wrapping up) for the
	// upstream→client direction so any bytes already buffered beyond the
	// 101 headers (early WebSocket frames) are not lost.
	closeUp = false
	go func() { _, _ = io.Copy(up, clientRW); up.Close(); _ = clientRW.Close() }()
	go func() { _, _ = io.Copy(clientRW, br); up.Close(); _ = clientRW.Close() }()
}

// handleConnect establishes a CONNECT tunnel to the requested host.
func (p *EgressProxy) handleConnect(w http.ResponseWriter, r *http.Request, scope string) {
	host := r.Host
	up, err := p.dialFor(scope, host, 443)(r.Context(), "tcp", host)
	if err != nil {
		p.classifyDialErr(w, err)
		return
	}
	p.trackTunnel(up)
	defer p.untrackTunnel(up)

	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		http.Error(w, "proxy: hijack unsupported", http.StatusInternalServerError)
		return
	}
	clientRW, clientW, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		http.Error(w, "proxy: hijack failed", http.StatusInternalServerError)
		return
	}
	fmt.Fprint(clientRW, "HTTP/1.1 200 Connection Established\r\n\r\n")
	if err := clientW.Flush(); err != nil {
		_ = up.Close()
		_ = clientRW.Close()
		return
	}
	go func() { _, _ = io.Copy(up, clientRW); _ = up.Close(); _ = clientRW.Close() }()
	go func() { _, _ = io.Copy(clientRW, up); _ = up.Close(); _ = clientRW.Close() }()
}

func (p *EgressProxy) trackTunnel(c net.Conn) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = c.Close()
		return
	}
	p.tunnels[c] = struct{}{}
	p.mu.Unlock()
}

func (p *EgressProxy) untrackTunnel(c net.Conn) {
	p.mu.Lock()
	delete(p.tunnels, c)
	p.mu.Unlock()
}

// stripHopByHop removes hop-by-hop headers a proxy must not forward.
func stripHopByHop(h http.Header) {
	for _, k := range []string{
		"Proxy-Authorization",
		"Proxy-Connection",
		"Connection",
		"Keep-Alive",
		"TE",
		"Trailer",
		"Transfer-Encoding",
	} {
		h.Del(k)
	}
}

func copyHeader(dst, src http.Header) {
	for k, vs := range src {
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}
