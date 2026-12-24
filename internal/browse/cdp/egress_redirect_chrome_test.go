package cdp

// Real-Chrome regression for the login round trip: a localhost app sends the
// tab to an outside login site, which sends it back to localhost/callback. The
// loopback allow rule is released when the outside page commits, so the return
// navigation must be admitted by the per-request navigation rule in handlePlain
// (Sec-Fetch-Mode navigate, Sec-Fetch-Dest document, no Sec-Purpose), and the
// callback's own subresources must then load through the re-registered host.
//
// idp.test is a fake PUBLIC name. Its DNS answer (127.0.0.1) comes from an
// in-test DNS responder wired into the dialer's Resolver and into the proxy's
// top-level resolver. The policy dialer's Control refuses loopback and private
// addresses except the one exact idp address, which stands in for a public IP.
// Gated on OCODE_CHROME_PATH.

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// redirectHit is one request the rig's servers recorded.
type redirectHit struct {
	Server, Path, Method, From, Token, Cookie string
	// Released reports, for a callback, that the localhost allow rule was
	// already gone when the callback request reached the app.
	Released bool
}

// redirectRig holds the app, the outside (idp) site, a second loopback server
// the callback page fetches, and the record of what each one saw.
type redirectRig struct {
	proxy      *EgressProxy
	appBase    string
	idpBase    string
	idpAddr    string
	appPort    int
	secondBase string

	mu   sync.Mutex
	hits []redirectHit

	started     chan struct{} // a slow callback reached the app
	release     chan struct{} // closed to let slow callbacks finish
	reports     chan string   // stage names the outside page reports
	releaseOnce sync.Once
}

func (g *redirectRig) record(h redirectHit) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hits = append(g.hits, h)
}

// count returns how many recorded hits satisfy keep.
func (g *redirectRig) count(keep func(redirectHit) bool) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, h := range g.hits {
		if keep(h) {
			n++
		}
	}
	return n
}

func (g *redirectRig) callbackHits(sc string) []redirectHit {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []redirectHit
	for _, h := range g.hits {
		if h.Server == "app" && h.Path == "/callback" && h.From == sc {
			out = append(out, h)
		}
	}
	return out
}

func (g *redirectRig) releaseSlow() {
	g.releaseOnce.Do(func() { close(g.release) })
}

// partitionOf and scopeOf name one scenario's browser partition and its proxy
// scope (tabScope with a non-empty partition).
func partitionOf(sc string) string { return "rd-" + sc }

func scopeOf(sc string) string { return tabScope(partitionOf(sc), "tab:"+partitionOf(sc)) }

// kindOf maps a scenario to its outside-site behaviour. Iteration scenarios
// (I00..I19) use the timed-page shape, the one that commits the outside page.
func kindOf(sc string) string {
	if strings.HasPrefix(sc, "I") {
		return "B"
	}
	return sc
}

// cookieAttrOf is the SameSite setting a real browser needs for the callback
// navigation to carry the app's earlier cookie: Lax for a top-level GET, None
// with Secure for a cross-site top-level POST. Scenario D has no app page
// before the hop, so it sets no cookie.
func cookieAttrOf(sc string) string {
	switch sc {
	case "C":
		return "SameSite=None; Secure"
	case "D":
		return ""
	default:
		return "SameSite=Lax"
	}
}

// waitReleased polls until the proxy no longer admits localhost for scope, or
// the wait runs out. It reports the final state.
func (g *redirectRig) waitReleased(scope string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if !g.proxy.hostAllowed(scope, "localhost", g.appPort) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// callbackPage is the localhost callback. Its <head> script and its fetch to a
// second loopback port must both succeed; the result lands in window.__result.
const callbackPage = `<!doctype html><html><head><title>callback-%[1]s</title>
<script>window.__s="pending";window.__f="pending";window.__result="";function __done(){if(window.__s!=="pending"&&window.__f!=="pending"){window.__result=window.__s+"/"+window.__f;}}</script>
<script src="/asset.js?sc=%[1]s&n=%[2]s" onload="window.__s='ok';__done()" onerror="window.__s='err';__done()"></script>
</head><body><p>callback reached (%[3]s, from %[1]s)</p>
<script>fetch(%[4]q,{mode:"cors"}).then(function(r){window.__f=r.ok?"ok":"bad";__done()},function(){window.__f="err";__done()});</script>
</body></html>`

// probeScript runs four probes at base (a loopback origin) under prefix: fetch,
// img, iframe and WebSocket. Each records its outcome in window.__p. A timer
// fills any probe that never settled, so the test never waits on a hang.
const probeScript = `window.__probe = function (prefix, base) {
  var p = window.__p = {};
  var n = Math.random().toString(36).slice(2);
  function set(k, v) { if (!(k in p)) { p[k] = v; } }
  fetch(base + "/" + prefix + "/fetch?" + n, {mode: "no-cors"}).then(function () { set("fetch", "resolved"); }, function () { set("fetch", "rejected"); });
  var img = new Image();
  img.onload = function () { set("img", "load"); };
  img.onerror = function () { set("img", "error"); };
  img.src = base + "/" + prefix + "/img.gif?" + n;
  var f = document.createElement("iframe");
  f.onload = function () { set("iframe", "load"); };
  f.src = base + "/" + prefix + "/iframe?" + n;
  document.body.appendChild(f);
  try {
    var ws = new WebSocket(base.replace(/^http/, "ws") + "/" + prefix + "/ws?" + n);
    ws.onopen = function () { set("ws", "open"); ws.close(); };
    ws.onerror = function () { set("ws", "error"); };
    ws.onclose = function () { set("ws", "close"); };
  } catch (e) { set("ws", "throw"); }
  setTimeout(function () { ["fetch", "img", "iframe", "ws"].forEach(function (k) { set(k, "timeout"); }); }, 2500);
};`

// probePage runs the probes once on load, with requests under prefix.
func probePage(prefix, base string) string {
	return `<!doctype html><title>probe</title><body><script>` + probeScript +
		`window.__probe(` + strconv.Quote(prefix) + `, ` + strconv.Quote(base) + `);</script></body>`
}

// outsidePage is the login page the probe scenario starts on. It probes the
// app's loopback port, then starts a slow callback, probes again while that
// callback is pending, and probes again after window.stop(). Each stage reports
// to the outside site, the one channel that still works while a navigation is
// pending (the test cannot evaluate in the tab then).
func outsidePage(g *redirectRig) string {
	return `<!doctype html><title>idp-E</title><body><p>idp outside page</p><script>` + probeScript + `
var base = ` + strconv.Quote(g.appBase) + `, cb = ` + strconv.Quote(g.appBase+"/callback?from=S") +
		`, report = ` + strconv.Quote(g.idpBase+"/report?stage=") + `;
function settled(next) { var iv = setInterval(function () { if (Object.keys(window.__p || {}).length === 4) { clearInterval(iv); next(); } }, 50); }
function stage(name, next) { settled(function () { fetch(report + name, {method: "POST", body: JSON.stringify(window.__p)}).then(function () { if (next) { next(); } }); }); }
window.__probe("probe", base);
stage("first", function () {
  window.location.href = cb;
  setTimeout(function () {
    window.__probe("probe", base);
    stage("pending", function () {
      setTimeout(function () { window.stop(); window.__probe("probe", base); stage("after-stop"); }, 300);
    });
  }, 300);
});
</script></body>`
}

func (g *redirectRig) appHandler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/":
		sc := r.URL.Query().Get("scenario")
		if attr := cookieAttrOf(sc); attr != "" {
			w.Header().Add("Set-Cookie", "sid=cookie-"+sc+"; Path=/; "+attr)
		}
		g.record(redirectHit{Server: "app", Path: "/", Method: r.Method, From: sc})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>app-home-%s</title><p>app home</p><script>window.location.href=%q;</script>`,
			sc, g.idpBase+"/idp/"+kindOf(sc)+"?from="+sc)
	case r.URL.Path == "/callback":
		from := r.URL.Query().Get("from")
		_ = r.ParseForm()
		released := g.waitReleased(scopeOf(from), 3*time.Second)
		g.record(redirectHit{Server: "app", Path: "/callback", Method: r.Method, From: from,
			Token: r.PostForm.Get("token"), Cookie: r.Header.Get("Cookie"), Released: released})
		if from == "S" {
			select {
			case g.started <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-g.release:
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, callbackPage, from, strconv.FormatInt(time.Now().UnixNano(), 36), r.Method,
			g.secondBase+"/check?sc="+from)
	case r.URL.Path == "/asset.js":
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = io.WriteString(w, "window.__scriptRan = true;")
	case r.URL.Path == "/control":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, probePage("control", g.appBase))
	case strings.HasPrefix(r.URL.Path, "/probe/"), strings.HasPrefix(r.URL.Path, "/control/"):
		g.record(redirectHit{Server: "app", Path: r.URL.Path, Method: r.Method})
		_, _ = io.WriteString(w, "ok")
	default:
		http.NotFound(w, r)
	}
}

func (g *redirectRig) idpHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/report" {
		select {
		case g.reports <- r.URL.Query().Get("stage"):
		default:
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	kind := strings.TrimPrefix(r.URL.Path, "/idp/")
	sc := r.URL.Query().Get("from")
	g.record(redirectHit{Server: "idp", Path: r.URL.Path, Method: r.Method, From: sc})
	cb := g.appBase + "/callback?from=" + sc
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	switch kind {
	case "A", "D": // already signed in (A) or opened directly (D): 302 back
		http.Redirect(w, r, cb, http.StatusFound)
	case "B": // a page that navigates back after a short delay
		fmt.Fprintf(w, `<!doctype html><title>idp-%s</title><p>idp login page</p><script>setTimeout(function(){window.location.href=%q;},300);</script>`,
			sc, cb)
	case "C": // a page that POSTs a form back, carrying a token
		fmt.Fprintf(w, `<!doctype html><title>idp-C</title><p>idp form page</p><form id="f" method="POST" action=%q><input type="hidden" name="token" value="tok-123"></form><script>setTimeout(function(){document.getElementById("f").submit();},300);</script>`,
			cb)
	case "E": // the outside page that probes the app's loopback port
		_, _ = io.WriteString(w, outsidePage(g))
	default:
		http.NotFound(w, r)
	}
}

// TestEgressRedirectChrome drives real Chrome through the egress proxy: the
// login round trip for four redirect shapes, a 20-round loop of the timed shape
// (each with a fresh partition), outside probes that must never reach the app,
// and a positive control proving the probes do reach the app from its own page.
func TestEgressRedirectChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome redirect test")
	}

	g := &redirectRig{started: make(chan struct{}, 1), release: make(chan struct{}), reports: make(chan string, 8)}
	app := httptest.NewUnstartedServer(http.HandlerFunc(g.appHandler))
	idp := httptest.NewUnstartedServer(http.HandlerFunc(g.idpHandler))
	second := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = io.WriteString(w, "second")
	}))
	g.appPort = rdPort(t, app.Listener.Addr().String())
	idpPort := rdPort(t, idp.Listener.Addr().String())
	g.appBase = "http://localhost:" + strconv.Itoa(g.appPort)
	g.idpBase = "http://idp.test:" + strconv.Itoa(idpPort)
	g.idpAddr = idp.Listener.Addr().String()
	app.Start()
	idp.Start()
	second.Start()
	g.secondBase = "http://localhost:" + strconv.Itoa(rdPort(t, second.Listener.Addr().String()))
	defer app.Close()
	defer idp.Close()
	defer second.Close()
	defer g.releaseSlow()

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     redirectPolicyDialer(g.idpAddr, ErrBlocked),
		EmitNav:    func(NavEvent) {},
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 170*time.Second)
	defer cancel()

	// The warm-up attach launches Chrome and creates the proxy.
	if _, err := m.AttachPartition(ctx, "rd-warmup", "tab:rd-warmup", &recordingSink{}); err != nil {
		t.Fatalf("warm-up AttachPartition: %v", err)
	}
	m.mu.Lock()
	proxy := m.proxy
	m.mu.Unlock()
	if proxy == nil {
		t.Fatal("manager has no egress proxy after launch")
	}
	proxy.resolver = rdFakeDNS()
	g.proxy = proxy

	// hop runs start -> outside -> callback in a fresh partition and waits for
	// the callback page to report both its script and its second-port fetch.
	hop := func(t *testing.T, sc string) *Target {
		t.Helper()
		part := partitionOf(sc)
		tab, err := m.AttachPartition(ctx, part, "tab:"+part, &recordingSink{})
		if err != nil {
			t.Fatalf("%s: AttachPartition: %v", sc, err)
		}
		start := g.appBase + "/?scenario=" + sc
		if sc == "D" {
			start = g.idpBase + "/idp/D?from=D"
		}
		if err := tab.Navigate(ctx, start); err != nil {
			t.Fatalf("%s: Navigate: %v", sc, err)
		}
		if !rdWaitEval(ctx, tab, `String(window.__result||"")`, "ok/ok", 20*time.Second) {
			// Dump this scenario's network entries: a failed start page shows
			// up here with its Chrome error (e.g. ERR_INVALID_AUTH_CREDENTIALS).
			entries, _ := tab.NetworkEntries(500)
			for _, e := range entries {
				if strings.Contains(e.URL, g.appBase) || strings.Contains(e.URL, g.idpBase) {
					t.Logf("%s: net %s status=%d failed=%v err=%q url=%s", sc, e.Method, e.Status, e.Failed, e.Error, e.URL)
				}
			}
			t.Fatalf("%s: callback page never reported ok/ok (last: %s)", sc, rdLast(ctx, tab))
		}
		return tab
	}

	// checkCallback asserts one callback reached the app exactly once, with the
	// released rule and the cookie a real browser would send.
	checkCallback := func(t *testing.T, sc string, wantReleased, wantCookie bool) redirectHit {
		t.Helper()
		hits := g.callbackHits(sc)
		if len(hits) != 1 {
			t.Fatalf("%s: callback hits = %d, want 1", sc, len(hits))
		}
		h := hits[0]
		if wantReleased && !h.Released {
			t.Fatalf("%s: localhost allow rule still held when the callback arrived; the outside commit did not release it", sc)
		}
		if wantCookie && !strings.Contains(h.Cookie, "sid=cookie-"+sc) {
			t.Fatalf("%s: callback Cookie = %q, want the app's sid=cookie-%s", sc, h.Cookie, sc)
		}
		return h
	}

	t.Run("A_idp_302_back", func(t *testing.T) {
		hop(t, "A")
		checkCallback(t, "A", false, true) // no outside page commits, so no release to check
	})
	t.Run("B_idp_page_js_navigates_back", func(t *testing.T) {
		hop(t, "B")
		checkCallback(t, "B", true, true)
	})
	t.Run("C_idp_form_post_back", func(t *testing.T) {
		hop(t, "C")
		h := checkCallback(t, "C", true, true)
		if h.Method != http.MethodPost || h.Token != "tok-123" {
			t.Fatalf("C: callback got method %s token %q, want POST token tok-123", h.Method, h.Token)
		}
	})
	// D: a tab opened directly on the outside page never showed a loopback page,
	// so its scope has no release to ride on. The 302 back must be refused.
	t.Run("D_tab_opened_on_idp_302_back_refused", func(t *testing.T) {
		part := partitionOf("D")
		tab, err := m.AttachPartition(ctx, part, "tab:"+part, &recordingSink{})
		if err != nil {
			t.Fatalf("D: AttachPartition: %v", err)
		}
		if err := tab.Navigate(ctx, g.idpBase+"/idp/D?from=D"); err != nil {
			t.Fatalf("D: Navigate: %v", err)
		}
		if !rdWaitEval(ctx, tab, `String(document.body && document.body.innerText.indexOf("blocked") >= 0)`, "true", 20*time.Second) {
			t.Fatalf("D: tab did not show the proxy's refusal (last: %s)", rdLast(ctx, tab))
		}
		if n := len(g.callbackHits("D")); n != 0 {
			t.Fatalf("D: callback reached the app %d time(s); a scope with no loopback release must be refused", n)
		}
	})

	t.Run("iterations_script_and_fetch_20x", func(t *testing.T) {
		ok := 0
		for i := 0; i < 20; i++ {
			sc := fmt.Sprintf("I%02d", i)
			hop(t, sc)
			checkCallback(t, sc, true, false)
			ok++
		}
		if ok != 20 {
			t.Fatalf("iterations ok = %d, want 20", ok)
		}
	})

	t.Run("outside_probes_blocked_then_control", func(t *testing.T) {
		probeHits := func() int {
			return g.count(func(h redirectHit) bool { return h.Server == "app" && strings.HasPrefix(h.Path, "/probe/") })
		}
		keysFull := `String(Object.keys(window.__p||{}).length)`

		// The outside page runs the probe sequence itself (see outsidePage). It
		// reports after each stage; no hit may reach the app at any stage.
		tabE, err := m.AttachPartition(ctx, partitionOf("E"), "tab:"+partitionOf("E"), &recordingSink{})
		if err != nil {
			t.Fatalf("E: AttachPartition: %v", err)
		}
		// Start on the app page, as a real login does: the loopback page is
		// released when the outside page commits, which is what admits the
		// return navigation. (A tab opened on the outside page is refused: D.)
		if err := tabE.Navigate(ctx, g.appBase+"/?scenario=E"); err != nil {
			t.Fatalf("E: Navigate: %v", err)
		}
		for _, want := range []string{"first", "pending", "after-stop"} {
			select {
			case got := <-g.reports:
				if got != want {
					t.Fatalf("outside page reported stage %q, want %q", got, want)
				}
			case <-time.After(30 * time.Second):
				t.Fatalf("outside page never reported stage %q", want)
			}
			if want == "pending" {
				// The app holds the callback until release, so the navigation
				// was genuinely pending while the probes above ran.
				select {
				case <-g.started:
				case <-time.After(10 * time.Second):
					t.Fatal("the slow callback never reached the app; the navigation was not pending")
				}
			}
			if n := probeHits(); n != 0 {
				t.Fatalf("outside probes reached the app %d time(s) at stage %q; must be 0", n, want)
			}
		}

		// Positive control: the same probes from the app's own page do reach it,
		// so the zero above means refusal, not a probe that never left Chrome.
		tabC, err := m.AttachPartition(ctx, partitionOf("control"), "tab:"+partitionOf("control"), &recordingSink{})
		if err != nil {
			t.Fatalf("control: AttachPartition: %v", err)
		}
		if err := tabC.Navigate(ctx, g.appBase+"/control"); err != nil {
			t.Fatalf("control: Navigate: %v", err)
		}
		if !rdWaitEval(ctx, tabC, keysFull, "4", 20*time.Second) {
			t.Fatalf("control: probes never settled (last: %s)", rdLast(ctx, tabC))
		}
		for _, path := range []string{"/control/fetch", "/control/img.gif", "/control/iframe", "/control/ws"} {
			n := g.count(func(h redirectHit) bool { return h.Server == "app" && strings.HasPrefix(h.Path, path) })
			if n == 0 {
				t.Fatalf("control probe %s never reached the app; the probe harness is not sending requests", path)
			}
		}
	})
}

// rdWaitEval polls expr in tab until it returns want (a JS string compared
// unquoted) or the timeout passes.
func rdWaitEval(ctx context.Context, tab *Target, expr, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		raw, err := tab.EvaluateValue(ctx, expr)
		if err == nil && strings.Trim(string(raw), `"`) == want {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// rdLast returns the current value of the page's state for a failure message.
func rdLast(ctx context.Context, tab *Target) string {
	raw, err := tab.EvaluateValue(ctx, `JSON.stringify({href: location.href, result: window.__result||"", p: window.__p||{}})`)
	if err != nil {
		return "error: " + err.Error()
	}
	return string(raw)
}

func rdPort(t *testing.T, addr string) int {
	t.Helper()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("port in %q: %v", addr, err)
	}
	return n
}

// redirectPolicyDialer is the block-list dialer plus one exception: the idp
// fixture's exact address is treated as a public address. The refusal wraps
// blockErr, so the proxy's classification follows that error.
func redirectPolicyDialer(idpAddr string, blockErr error) *net.Dialer {
	return &net.Dialer{
		Timeout:  5 * time.Second,
		Resolver: rdFakeDNS(),
		Control: func(_, address string, _ syscall.RawConn) error {
			if address == idpAddr {
				return nil
			}
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("unparseable %q: %w", address, err)
			}
			if isTestPrivateIP(ap.Addr()) {
				return fmt.Errorf("%w: %s", blockErr, ap.Addr())
			}
			return nil
		},
	}
}

// rdFakeDNS is a *net.Resolver whose transport is an in-process DNS responder.
// It answers A for idp.test and localhost with 127.0.0.1, NODATA for other
// types of those names, and NXDOMAIN for everything else.
func rdFakeDNS() *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
			client, server := net.Pipe()
			go rdServeDNS(server)
			return client, nil
		},
	}
}

// rdServeDNS answers length-prefixed (TCP-style) DNS queries on c until the
// resolver closes it. Go's resolver uses stream framing on a non-PacketConn.
func rdServeDNS(c net.Conn) {
	defer c.Close()
	for {
		var lenBuf [2]byte
		if _, err := io.ReadFull(c, lenBuf[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(lenBuf[:]))
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		resp := rdDNSAnswer(q)
		if resp == nil {
			return
		}
		out := make([]byte, 2+len(resp))
		binary.BigEndian.PutUint16(out, uint16(len(resp)))
		copy(out[2:], resp)
		if _, err := c.Write(out); err != nil {
			return
		}
	}
}

func rdDNSAnswer(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	i := 12
	var labels []string
	for {
		if i >= len(q) {
			return nil
		}
		l := int(q[i])
		i++
		if l == 0 {
			break
		}
		if l > 63 || i+l > len(q) {
			return nil
		}
		labels = append(labels, strings.ToLower(string(q[i:i+l])))
		i += l
	}
	if i+4 > len(q) {
		return nil
	}
	qtype := binary.BigEndian.Uint16(q[i : i+2])
	question := q[12 : i+4]
	name := strings.Join(labels, ".")

	var rcode uint16
	var answer []byte
	switch name {
	case "idp.test", "localhost":
		if qtype == 1 { // A
			answer = []byte{127, 0, 0, 1}
		}
	default:
		rcode = 3 // NXDOMAIN
	}
	resp := make([]byte, 12, 12+len(question)+16)
	copy(resp[0:2], q[0:2])
	flags := uint16(0x8000|0x0080) | rcode | (binary.BigEndian.Uint16(q[2:4]) & 0x0100)
	binary.BigEndian.PutUint16(resp[2:4], flags)
	binary.BigEndian.PutUint16(resp[4:6], 1)
	if answer != nil {
		binary.BigEndian.PutUint16(resp[6:8], 1)
	}
	resp = append(resp, question...)
	if answer != nil {
		resp = append(resp, 0xC0, 0x0C)  // name: pointer to the question name
		resp = append(resp, 0, 1, 0, 1)  // TYPE A, CLASS IN
		resp = append(resp, 0, 0, 0, 60) // TTL
		resp = append(resp, 0, 4)        // RDLENGTH
		resp = append(resp, answer...)
	}
	return resp
}
