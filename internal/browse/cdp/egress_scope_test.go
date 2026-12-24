package cdp

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testScope is the scope the top-level tests register under. scopedCred is the
// username a browser context in that scope answers Fetch.authRequired with.
const testScope = "partition:test"

func scopedCred(p *EgressProxy, scope string) string {
	return p.ScopedUser(scope) + ":" + p.password
}

// newScopeProxy returns a proxy whose policy dialer refuses every private
// address, so only a registration can open a dial. rec, when set, replaces the
// pinned connect (see pinRecorder); nil keeps the real pinned connect, which
// reaches a loopback httptest upstream.
func newScopeProxy(t *testing.T, res *fakeResolver, rec *pinRecorder) *EgressProxy {
	t.Helper()
	p := newTopLevelProxy(t, res, rec)
	return p
}

// okUpstream starts a loopback server answering "ok" and returns its port.
func okUpstream(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split upstream addr: %v", err)
	}
	return srv, port
}

func scopedGet(t *testing.T, p *EgressProxy, cred, hostport string) (int, string) {
	t.Helper()
	raw := fmt.Sprintf("GET http://%s/ HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\nConnection: close\r\n\r\n",
		hostport, hostport, proxyAuthHeader(cred))
	resp, body := dialProxyRaw(t, p.Addr(), raw)
	return resp.StatusCode, body
}

// connectStatus sends a CONNECT and returns only its status line. A successful
// tunnel stays open, so the body is never read.
func connectStatus(t *testing.T, p *EgressProxy, cred, hostport string) int {
	t.Helper()
	conn, err := net.DialTimeout("tcp", p.Addr(), 5*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\n\r\n",
		hostport, hostport, proxyAuthHeader(cred))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("read CONNECT status: %v", err)
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		t.Fatalf("malformed status line %q", line)
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil {
		t.Fatalf("status code in %q: %v", line, err)
	}
	return code
}

// The same scope reaches another loopback port of the loopback top-level host,
// by name and by literal, over plain HTTP and over CONNECT.
func TestEgressScope_SameScopeReachesOtherLoopbackPort(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	p := newScopeProxy(t, res, nil)
	p.AllowHost(testScope, "localhost:3000")
	cred := scopedCred(p, testScope)

	for _, host := range []string{"localhost:" + port, "127.0.0.1:" + port} {
		if code, body := scopedGet(t, p, cred, host); code != http.StatusOK || body != "ok" {
			t.Fatalf("GET %s: status %d body %q, want 200 ok", host, code, body)
		}
		if code := connectStatus(t, p, cred, host); code != http.StatusOK {
			t.Fatalf("CONNECT %s: status %d, want 200", host, code)
		}
	}
}

// A *.localhost name is a loopback name too, and a loopback top-level admits
// any loopback literal. Both are dialed to loopback only.
func TestEgressScope_LoopbackNamesAndLiterals(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"app.localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	p := newScopeProxy(t, res, nil)
	p.AllowHost(testScope, "127.0.0.1:3000")
	cred := scopedCred(p, testScope)

	if code, body := scopedGet(t, p, cred, "app.localhost:"+port); code != http.StatusOK || body != "ok" {
		t.Fatalf("app.localhost: status %d body %q, want 200 ok", code, body)
	}
	// Only 127.0.0.1 is bound by httptest on macOS, so admission is checked
	// directly rather than with a dial.
	if !p.hostAllowed(testScope, "127.0.0.2", 9999) {
		t.Fatal("127.0.0.2 is in 127/8 and must be admitted by a loopback top-level")
	}
}

// A loopback name that resolves to a public or LAN address is not admitted by
// the loopback rule: the dial keeps only loopback answers, and nothing is
// dialed when none is left. A public name that resolves to loopback is not a
// loopback name at all, so the rule never matches it (DNS rebinding).
func TestEgressScope_LoopbackNameRebindingDoesNotEscape(t *testing.T) {
	res := newFakeResolver(map[string][]netip.Addr{
		"rebind.localhost": {netip.MustParseAddr("203.0.113.5")},
		"evil.example":     {netip.MustParseAddr("127.0.0.1")},
	})
	rec := &pinRecorder{refuse: map[string]bool{}}
	p := newScopeProxy(t, res, rec)
	p.AllowHost(testScope, "localhost:3000")
	cred := scopedCred(p, testScope)

	// rebind.localhost is a loopback name whose answer is public: the dial
	// keeps no loopback address and is refused (403). evil.example is not a
	// loopback name, so it gets only the policy dialer, which resolves names
	// through the system resolver (not the fake), so here it fails to resolve.
	// Either way nothing may succeed.
	if code, _ := scopedGet(t, p, cred, "rebind.localhost:80"); code != http.StatusForbidden {
		t.Fatalf("rebind.localhost: status %d, want 403", code)
	}
	if code, _ := scopedGet(t, p, cred, "evil.example:80"); code == http.StatusOK {
		t.Fatalf("evil.example: status 200, a rebinding name must not be admitted")
	}
	// The decision itself: a public name is never matched by a loopback
	// registration, whatever address it would resolve to.
	if got := p.allowFor(testScope, "evil.example:80", 80); got != allowNone {
		t.Fatalf("allowFor(evil.example) = %v, want allowNone", got)
	}
	if got := rec.dialedAddrs(); len(got) != 0 {
		t.Fatalf("pinned connect reached %v; a rebinding name must never dial", got)
	}
}

// A different scope, the base (unscoped) username, and a wrong password get no
// loopback rule from a registration held by testScope.
func TestEgressScope_OtherScopeGets403(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	p := newScopeProxy(t, res, nil)
	p.AllowHost(testScope, "localhost:3000")
	host := "localhost:" + port

	if code, _ := scopedGet(t, p, scopedCred(p, testScope), host); code != http.StatusOK {
		t.Fatalf("own scope: status %d, want 200", code)
	}
	if code, _ := scopedGet(t, p, scopedCred(p, "partition:other"), host); code != http.StatusForbidden {
		t.Fatalf("other scope: status %d, want 403", code)
	}
	if code, _ := scopedGet(t, p, scopedCred(p, "state:tab:x"), host); code != http.StatusForbidden {
		t.Fatalf("other state scope: status %d, want 403", code)
	}
	if code, _ := scopedGet(t, p, p.Credential(), host); code != http.StatusForbidden {
		t.Fatalf("base username: status %d, want 403 (authenticates, no rule)", code)
	}
	if code := connectStatus(t, p, scopedCred(p, "partition:other"), host); code != http.StatusForbidden {
		t.Fatalf("CONNECT other scope: status %d, want 403", code)
	}
	if code := connectStatus(t, p, p.Credential(), host); code != http.StatusForbidden {
		t.Fatalf("CONNECT base username: status %d, want 403", code)
	}
}

// Usernames that are neither the base nor a canonical scoped form, and a
// scoped username with the wrong password, fail authentication outright.
func TestEgressScope_MalformedUsernameRefused(t *testing.T) {
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	base := p.username
	enc := base64.RawURLEncoding.EncodeToString([]byte(testScope))
	// Flip the final character's padding bits: it still decodes, but does not
	// re-encode to itself, so it is not the one username of its scope.
	last := "B"
	if enc[len(enc)-1] == 'B' {
		last = "C"
	}
	for name, cred := range map[string]string{
		"empty suffix":   base + ".",
		"bad base64":     base + ".!!!",
		"non-canonical":  base + "." + enc[:len(enc)-1] + last,
		"other base":     "xxxx." + enc,
		"wrong password": p.ScopedUser(testScope) + ":nope",
		"unseparated":    base + "x" + enc,
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(cred, ":") {
				cred += ":" + p.password
			}
			if code, _ := scopedGet(t, p, cred, "localhost:1"); code != http.StatusProxyAuthRequired {
				t.Fatalf("status %d, want 407", code)
			}
		})
	}
}

// Scoped usernames round-trip, and a scope's username has no ':' (Basic auth
// usernames cannot carry one).
func TestEgressScope_UsernameRoundTrip(t *testing.T) {
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	for _, scope := range []string{"partition:proj", "state:tab:abc", "partition:tab:abc", "state:tab:abc"} {
		user := p.ScopedUser(scope)
		if strings.Contains(user, ":") {
			t.Fatalf("username %q for %q contains ':'", user, scope)
		}
		got, ok := p.authScope(user)
		if !ok || got != scope {
			t.Fatalf("authScope(%q) = %q, %v; want %q", user, got, ok, scope)
		}
	}
	if got, ok := p.authScope(p.username); !ok || got != "" {
		t.Fatalf("base username: scope %q ok %v, want empty and ok", got, ok)
	}
	if tabScope("", "x") == tabScope("x", "") {
		t.Fatal("state key and partition with the same name must not share a scope")
	}
	if tabScope("", "tab:abc") == tabScope("tab:abc", "") {
		t.Fatal("a partition named like a state key must not share its scope")
	}
}

// A top-level page of an empty scope registers nothing.
func TestEgressScope_EmptyScopeRegistersNothing(t *testing.T) {
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	p.AllowHost("", "localhost:3000")
	if p.hostAllowed("", "localhost", 3000) || p.hostAllowed("", "localhost", 9999) {
		t.Fatal("empty scope must never admit a host")
	}
	if len(p.allowed) != 0 {
		t.Fatalf("empty-scope AllowHost left %d scope entries", len(p.allowed))
	}
}

// A public top-level host admits only its own host:port. It opens no loopback
// or LAN host, by name or literal, not even the port the page itself uses.
func TestEgressScope_PublicTopLevelOpensNoLoopback(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"public.example": {netip.MustParseAddr("203.0.113.5")},
	})
	rec := &pinRecorder{refuse: map[string]bool{}}
	p := newScopeProxy(t, res, rec)
	p.AllowHost(testScope, "public.example:80")
	cred := scopedCred(p, testScope)

	for _, host := range []string{"localhost:" + port, "127.0.0.1:" + port, "[::1]:" + port, "10.0.0.1:80"} {
		if code, _ := scopedGet(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("GET %s under public top-level: status %d, want 403", host, code)
		}
		if code := connectStatus(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("CONNECT %s under public top-level: status %d, want 403", host, code)
		}
	}
	if got := rec.dialedAddrs(); len(got) != 0 {
		t.Fatalf("dialed %v; a public top-level must open no private host", got)
	}
}

// A private literal top-level admits any port on that same literal, and no
// other address of the same range.
func TestEgressScope_PrivateLiteralOpensOnlyThatIP(t *testing.T) {
	upstream, _ := okUpstream(t)
	rec := &pinRecorder{refuse: map[string]bool{}, redirect: upstream.Listener.Addr().String()}
	p := newScopeProxy(t, newFakeResolver(nil), rec)
	p.AllowHost(testScope, "10.1.2.3:3000")
	p.AllowHost(testScope, "[fd12::5]:3000")
	cred := scopedCred(p, testScope)

	if code, body := scopedGet(t, p, cred, "10.1.2.3:9999"); code != http.StatusOK || body != "ok" {
		t.Fatalf("10.1.2.3:9999: status %d body %q, want 200 ok", code, body)
	}
	if code := connectStatus(t, p, cred, "10.1.2.3:8443"); code != http.StatusOK {
		t.Fatalf("CONNECT 10.1.2.3:8443: status %d, want 200", code)
	}
	if code, _ := scopedGet(t, p, cred, "[fd12::5]:9999"); code != http.StatusOK {
		t.Fatalf("[fd12::5]:9999: status %d, want 200", code)
	}
	for _, host := range []string{"10.1.2.4:9999", "10.1.2.0:80", "[fd12::6]:9999", "192.168.1.10:80"} {
		if code, _ := scopedGet(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("GET %s: status %d, want 403 (other address)", host, code)
		}
		if code := connectStatus(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("CONNECT %s: status %d, want 403 (other address)", host, code)
		}
	}
	// A loopback name is not the private literal, even if it resolved there.
	if code, _ := scopedGet(t, p, cred, "localhost:9999"); code != http.StatusForbidden {
		t.Fatalf("localhost under private top-level: status %d, want 403", code)
	}
	for _, addr := range rec.dialedAddrs() {
		if !strings.HasPrefix(addr, "10.1.2.3:") && !strings.HasPrefix(addr, "[fd12::5]:") {
			t.Fatalf("dialed %s, which the private top-level does not cover", addr)
		}
	}
}

// Link-local and metadata destinations stay denied under every registration:
// a loopback top-level, a private literal, and an exact metadata registration.
func TestEgressScope_LinkLocalAndMetadataStayDenied(t *testing.T) {
	rec := &pinRecorder{refuse: map[string]bool{}}
	p := newScopeProxy(t, newFakeResolver(nil), rec)
	p.AllowHost(testScope, "localhost:3000")
	p.AllowHost(testScope, "10.1.2.3:3000")
	p.AllowHost(testScope, "[fd12::5]:3000")
	p.AllowHost(testScope, "169.254.169.254:80")
	cred := scopedCred(p, testScope)

	for _, host := range []string{
		"169.254.1.1:80", "169.254.169.254:80", "[fe80::1]:80",
		"[fd00:ec2::254]:80", "100.100.100.200:80",
	} {
		if code, _ := scopedGet(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("GET %s: status %d, want 403", host, code)
		}
		if code := connectStatus(t, p, cred, host); code != http.StatusForbidden {
			t.Fatalf("CONNECT %s: status %d, want 403", host, code)
		}
	}
	if got := rec.dialedAddrs(); len(got) != 0 {
		t.Fatalf("pinned connect reached %v for a link-local or metadata address", got)
	}
}

// Refcounting holds per scope: a second holder keeps the rule after one release,
// and a second loopback top-level keeps the wildcard while the first is gone.
func TestEgressScope_RefcountAcrossTargets(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	p := newScopeProxy(t, res, nil)
	cred := scopedCred(p, testScope)
	host := "localhost:" + port

	p.AllowHost(testScope, "localhost:3000")
	p.AllowHost(testScope, "localhost:3000")
	p.ReleaseHost(testScope, "localhost:3000")
	if code, _ := scopedGet(t, p, cred, host); code != http.StatusOK {
		t.Fatalf("one holder left: status %d, want 200", code)
	}
	p.ReleaseHost(testScope, "localhost:3000")
	if code, _ := scopedGet(t, p, cred, host); code != http.StatusForbidden {
		t.Fatalf("released: status %d, want 403", code)
	}

	p.AllowHost(testScope, "localhost:3000")
	p.AllowHost(testScope, "127.0.0.1:4000")
	p.ReleaseHost(testScope, "localhost:3000")
	if code, _ := scopedGet(t, p, cred, host); code != http.StatusOK {
		t.Fatalf("second loopback top-level still held: status %d, want 200", code)
	}
	p.ReleaseHost(testScope, "127.0.0.1:4000")
	if code, _ := scopedGet(t, p, cred, host); code != http.StatusForbidden {
		t.Fatalf("all released: status %d, want 403", code)
	}
	if len(p.allowed) != 0 {
		t.Fatalf("released scope kept %d entries", len(p.allowed))
	}
}

// A release with no matching allow is a no-op, and a release never reaches a
// different scope's rule.
func TestEgressScope_ReleaseIsScopedAndSafe(t *testing.T) {
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	p.AllowHost("partition:a", "localhost:3000")
	p.ReleaseHost("partition:b", "localhost:3000")
	p.ReleaseHost(testScope, "localhost:3000")
	p.ReleaseHost("", "localhost:3000")
	if !p.hostAllowed("partition:a", "localhost", 9999) {
		t.Fatal("releasing another scope removed this scope's rule")
	}
}

// navRequest builds an absolute-URI request to host with the given headers, the
// shape handlePlain receives from the browser.
func navRequest(t *testing.T, host string, hdr map[string]string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "http://"+host+"/callback", nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	return r
}

// navHeaders is what Chrome sends with a top-level document navigation.
var navHeaders = map[string]string{
	"Sec-Fetch-Mode": "navigate",
	"Sec-Fetch-Dest": "document",
	"Sec-Fetch-Site": "cross-site",
}

// releasedLoopbackProxy returns a proxy whose scope has just released a
// loopback top-level page, the state a login round trip starts from.
func releasedLoopbackProxy(t *testing.T, scope string) *EgressProxy {
	t.Helper()
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	p.AllowHost(scope, "localhost:3000")
	p.ReleaseHost(scope, "localhost:3000")
	return p
}

// The navigation rule admits a scoped top-level document navigation to a
// loopback name or literal, and nothing else.
func TestEgressScope_NavigationHeaderAdmitsLoopback(t *testing.T) {
	p := releasedLoopbackProxy(t, testScope)
	for _, host := range []string{"localhost:8080", "app.localhost:8080", "127.0.0.1:8080", "[::1]:8080"} {
		if !p.navigationToLoopback(testScope, navRequest(t, host, navHeaders)) {
			t.Errorf("navigation to %s: refused, want admitted", host)
		}
	}
}

// A scope that never held a loopback page gets no navigation exception, with
// or without the right headers.
func TestEgressScope_NavigationNeverHeldRefused(t *testing.T) {
	p := newScopeProxy(t, newFakeResolver(nil), nil)
	if p.navigationToLoopback(testScope, navRequest(t, "localhost:8080", navHeaders)) {
		t.Fatal("scope that never held a loopback page: navigation admitted, want refused")
	}
	// A public page's release is not a loopback release either.
	p.AllowHost(testScope, "example.com:443")
	p.ReleaseHost(testScope, "example.com:443")
	if p.navigationToLoopback(testScope, navRequest(t, "localhost:8080", navHeaders)) {
		t.Fatal("scope released only a public page: loopback navigation admitted, want refused")
	}
}

// The exception ends after navigationReleaseWindow, measured on the injected
// clock, and is only ever granted to the scope that released the page.
func TestEgressScope_NavigationReleaseWindow(t *testing.T) {
	p := releasedLoopbackProxy(t, testScope)
	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	p.clock = func() time.Time { return base }
	p.ReleaseHost(testScope, "localhost:3000") // no-op: nothing held; must not move the stamp
	p.AllowHost(testScope, "localhost:3000")
	p.ReleaseHost(testScope, "localhost:3000") // stamped at base

	p.clock = func() time.Time { return base.Add(navigationReleaseWindow - time.Second) }
	if !p.navigationToLoopback(testScope, navRequest(t, "localhost:8080", navHeaders)) {
		t.Fatal("just inside the window: refused, want admitted")
	}
	p.clock = func() time.Time { return base.Add(navigationReleaseWindow + time.Second) }
	if p.navigationToLoopback(testScope, navRequest(t, "localhost:8080", navHeaders)) {
		t.Fatal("after the window: admitted, want refused")
	}
	p.clock = func() time.Time { return base }
	if p.navigationToLoopback("partition:other", navRequest(t, "localhost:8080", navHeaders)) {
		t.Fatal("other scope inside the window: admitted, want refused")
	}
}

func TestEgressScope_NavigationHeaderRefusals(t *testing.T) {
	withHdr := func(k, v string) map[string]string {
		h := map[string]string{}
		for kk, vv := range navHeaders {
			h[kk] = vv
		}
		h[k] = v
		return h
	}
	cases := []struct {
		name  string
		scope string
		host  string
		hdr   map[string]string
	}{
		{"no Sec-Fetch headers", testScope, "localhost:8080", nil},
		{"Sec-Fetch-Mode missing", testScope, "localhost:8080", map[string]string{"Sec-Fetch-Dest": "document"}},
		{"Sec-Fetch-Mode cors", testScope, "localhost:8080", withHdr("Sec-Fetch-Mode", "cors")},
		{"Sec-Fetch-Mode no-cors", testScope, "localhost:8080", withHdr("Sec-Fetch-Mode", "no-cors")},
		{"Sec-Fetch-Dest missing", testScope, "localhost:8080", map[string]string{"Sec-Fetch-Mode": "navigate"}},
		{"Sec-Fetch-Dest iframe", testScope, "localhost:8080", withHdr("Sec-Fetch-Dest", "iframe")},
		{"Sec-Fetch-Dest empty", testScope, "localhost:8080", withHdr("Sec-Fetch-Dest", "empty")},
		{"Sec-Fetch-Dest image", testScope, "localhost:8080", withHdr("Sec-Fetch-Dest", "image")},
		{"Sec-Purpose prefetch", testScope, "localhost:8080", withHdr("Sec-Purpose", "prefetch")},
		{"Sec-Purpose present but empty", testScope, "localhost:8080", withHdr("Sec-Purpose", "")},
		{"empty scope", "", "localhost:8080", navHeaders},
		{"public name", testScope, "example.com:8080", navHeaders},
		{"public name answering loopback", testScope, "evil.example:8080", navHeaders},
		{"LAN literal", testScope, "192.168.1.10:8080", navHeaders},
		{"10/8 literal", testScope, "10.0.0.5:8080", navHeaders},
		{"link-local literal", testScope, "169.254.169.254:80", navHeaders},
	}
	// Every scope here has released a loopback page, so each refusal below is
	// for its own reason (headers or host), never for a missing release.
	p := releasedLoopbackProxy(t, testScope)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if p.navigationToLoopback(tc.scope, navRequest(t, tc.host, tc.hdr)) {
				t.Fatalf("%s: admitted, want refused", tc.name)
			}
		})
	}
}

// The rule is per request and holds no state: only the header-bearing
// navigation gets through, the same URL without headers is refused, and a
// registration-free scope reaches nothing else. CONNECT and Upgrade never
// reach the rule, so headers on them admit nothing.
func TestEgressScope_NavigationRuleIsPerRequest(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(up.Close)
	_, port, err := net.SplitHostPort(up.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split upstream: %v", err)
	}
	hostport := "localhost:" + port
	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	p := newScopeProxy(t, res, nil)
	// testScope released a loopback page (a register-then-release), so its
	// return navigations are inside the window.
	p.AllowHost(testScope, "localhost:3000")
	p.ReleaseHost(testScope, "localhost:3000")
	cred := scopedCred(p, testScope)

	rawGet := func(hostport string, extra string) (*http.Response, string) {
		raw := fmt.Sprintf("GET http://%s/callback HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\nConnection: close\r\n%s\r\n",
			hostport, hostport, proxyAuthHeader(cred), extra)
		return dialProxyRaw(t, p.Addr(), raw)
	}
	navExtra := "Sec-Fetch-Mode: navigate\r\nSec-Fetch-Dest: document\r\nSec-Fetch-Site: cross-site\r\n"

	// Admitted: the navigation reaches the upstream.
	if resp, body := rawGet(hostport, navExtra); resp.StatusCode != http.StatusOK || body != "ok" {
		t.Fatalf("navigation: status %d body %q, want 200 ok", resp.StatusCode, body)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("upstream hits after navigation = %d, want 1", n)
	}

	// Nothing kept: the same URL without the headers is refused, and no hit.
	if resp, _ := rawGet(hostport, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("same URL without headers: status %d, want 403", resp.StatusCode)
	}
	if resp, _ := rawGet(hostport, "Sec-Purpose: prefetch\r\n"+navExtra); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("navigation with Sec-Purpose: status %d, want 403", resp.StatusCode)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("refused requests reached upstream: hits = %d, want 1", n)
	}

	// Another scope never released a loopback page, so the navigation rule
	// gives its top-level navigation nothing, and neither does a subresource
	// fetch: the isolation the rule keeps.
	otherCred := proxyAuthHeader(scopedCred(p, "partition:other"))
	otherNav := fmt.Sprintf("GET http://%s/callback HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\nConnection: close\r\n%s\r\n",
		hostport, hostport, otherCred, navExtra)
	if resp, _ := dialProxyRaw(t, p.Addr(), otherNav); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("other scope navigation: status %d, want 403", resp.StatusCode)
	}
	otherFetch := fmt.Sprintf("GET http://%s/sub HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\nConnection: close\r\n"+
		"Sec-Fetch-Mode: cors\r\nSec-Fetch-Dest: empty\r\nSec-Fetch-Site: cross-site\r\n\r\n",
		hostport, hostport, otherCred)
	if resp, _ := dialProxyRaw(t, p.Addr(), otherFetch); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("other scope subresource fetch: status %d, want 403", resp.StatusCode)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("other scope requests reached upstream: hits = %d, want 1", n)
	}

	// CONNECT with navigation headers: the rule does not apply, so no tunnel.
	connRaw := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\n%s\r\n",
		hostport, hostport, proxyAuthHeader(cred), navExtra)
	if resp, _ := dialProxyRaw(t, p.Addr(), connRaw); resp.StatusCode == http.StatusOK {
		t.Fatal("CONNECT with navigation headers opened a tunnel; the rule must not apply to CONNECT")
	}

	// WebSocket upgrade with navigation headers: refused, never 101.
	upRaw := fmt.Sprintf("GET http://%s/ws HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n%s\r\n",
		hostport, hostport, proxyAuthHeader(cred), navExtra)
	if resp, _ := dialProxyRaw(t, p.Addr(), upRaw); resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatal("upgrade with navigation headers switched protocols; the rule must not apply to upgrades")
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("CONNECT or upgrade reached upstream: hits = %d, want 1", n)
	}
}
