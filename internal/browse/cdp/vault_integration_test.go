package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// vaultLoginForm is the login markup the observer must recognise. It is also
// inserted into a live document below, so it is a plain fragment, not a page.
const vaultLoginForm = `<form><input name=u type=email><input name=p type=password><button>Sign in</button></form>`

// vaultLoginPage serves the form and a submit handler that stops the navigation,
// so a submit reaches the observer without leaving the page.
const vaultLoginPage = `<!doctype html><html><head><title>Login</title></head><body>
` + vaultLoginForm + `
<script>document.querySelector("form").addEventListener("submit", function (e) { e.preventDefault(); });</script>
</body></html>`

// vaultTestUser and vaultTestPassword carry quotes and a closing script tag, so
// a value that reaches the page through string splicing would break.
const (
	vaultTestUser     = "user@example.com"
	vaultTestPassword = `s3cret-"quote</script>`
	// vaultPasswordFragment has no character the accessibility snapshot
	// escapes, so a plaintext leak is found by a plain substring search.
	vaultPasswordFragment = "s3cret"
)

// tLogWriter sends the manager's log lines to the test log. Install failures
// are otherwise swallowed by installVaultObserver.
type tLogWriter struct{ t *testing.T }

func (w tLogWriter) Write(p []byte) (int, error) {
	w.t.Logf("%s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// vaultCaptures copies the captures the sink has recorded so far.
func vaultCaptures(s *vaultSinkFake) [][2]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][2]string(nil), s.captured...)
}

// evalArray runs expr in the top document's main world and decodes an array of
// strings returned by value.
func evalArray(t *testing.T, ctx context.Context, tgt *Target, contextID int64, expr string) []string {
	t.Helper()
	res, err := tgt.evaluateIn(ctx, contextID, expr, true)
	if err != nil {
		t.Fatalf("evaluate %q: %v", expr, err)
	}
	var out []string
	if err := json.Unmarshal(res.Result.Value, &out); err != nil {
		t.Fatalf("evaluate %q: result %s is not a string array: %v", expr, res.Result.Value, err)
	}
	return out
}

// vaultWhenReady runs call, retrying while the vault world is still being
// announced (errVaultNotReady). Any other error is final.
func vaultWhenReady(ctx context.Context, call func() error) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := call()
		if err == nil || !errors.Is(err, errVaultNotReady) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// fillWhenReady fills the test login, as the page at origin.
func fillWhenReady(ctx context.Context, tgt *Target, origin string) error {
	return vaultWhenReady(ctx, func() error {
		return tgt.VaultFill(ctx, vaultTestUser, vaultTestPassword, origin)
	})
}

// vaultRoundTrip runs the fill, read-back, collect, isolation and submit checks
// on whatever login form the top document currently holds. label names the
// phase in failure messages. fill=false means the caller has already put the
// test login into the fields. checkAX also reads the accessibility tree.
func vaultRoundTrip(t *testing.T, ctx context.Context, tgt *Target, sink *vaultSinkFake, label, origin string, fill, checkAX bool) {
	t.Helper()

	if fill {
		if err := fillWhenReady(ctx, tgt, origin); err != nil {
			t.Fatalf("[%s] VaultFill: %v", label, err)
		}
	}

	// 3: the main-world values are exactly the filled ones.
	got := evalArray(t, ctx, tgt, 0, `[document.querySelector("input[name=u]").value, document.querySelector("input[name=p]").value]`)
	if len(got) != 2 || got[0] != vaultTestUser || got[1] != vaultTestPassword {
		t.Errorf("[%s] main-world input values = %q, want [%q %q]", label, got, vaultTestUser, vaultTestPassword)
	}

	// 6: VaultCollect returns the current values.
	cu, cp, err := tgt.VaultCollect(ctx)
	if err != nil {
		t.Errorf("[%s] VaultCollect: %v", label, err)
	} else if cu != vaultTestUser || cp != vaultTestPassword {
		t.Errorf("[%s] VaultCollect = (%q, %q), want (%q, %q)", label, cu, cp, vaultTestUser, vaultTestPassword)
	}

	// 7: the password as the agent's accessibility read sees it.
	if checkAX {
		checkPasswordAX(t, ctx, tgt, label)
	}

	// 5: page JavaScript in the main world cannot see the observer or bindings.
	seen := evalArray(t, ctx, tgt, 0, `[typeof window.__ocodeVaultCapture, typeof window.__ocodeVaultRequestFill, typeof window.__ocodeVaultObserver]`)
	for i, typ := range seen {
		if typ != "undefined" {
			t.Errorf("[%s] main world sees vault global #%d as %q, want \"undefined\"", label, i, typ)
		}
	}

	// Positive control: the bindings and observer do exist in the vault world,
	// so the "undefined" check above is not passing because nothing is installed.
	vaultCtx, err := tgt.vaultWorldContext()
	if err != nil {
		t.Fatalf("[%s] vaultWorldContext: %v", label, err)
	}
	inWorld := evalArray(t, ctx, tgt, vaultCtx, `[typeof globalThis.__ocodeVaultCapture, typeof globalThis.__ocodeVaultRequestFill, typeof globalThis.__ocodeVaultObserver]`)
	if len(inWorld) != 3 || inWorld[0] != "function" || inWorld[1] != "function" || inWorld[2] != "object" {
		t.Errorf("[%s] vault world globals = %q, want [function function object]", label, inWorld)
	}

	// 4: a main-world submit is captured once, with the filled pair.
	before := len(vaultCaptures(sink))
	if _, err := tgt.evaluateIn(ctx, 0, `document.querySelector("form").requestSubmit(); true`, true); err != nil {
		t.Fatalf("[%s] requestSubmit: %v", label, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(vaultCaptures(sink)) == before && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // a duplicate would arrive within this window
	caps := vaultCaptures(sink)
	if len(caps) != before+1 {
		t.Fatalf("[%s] submit produced %d captures, want exactly 1", label, len(caps)-before)
	}
	if last := caps[len(caps)-1]; last != [2]string{vaultTestUser, vaultTestPassword} {
		t.Errorf("[%s] captured = %q, want [%q %q]", label, last, vaultTestUser, vaultTestPassword)
	}
}

// checkPasswordAX reports what the agent's snapshot and find reads expose for
// the password field. A plaintext password fails the test. The log lines show
// the raw node values, which is what the agent would see.
func checkPasswordAX(t *testing.T, ctx context.Context, tgt *Target, label string) {
	t.Helper()
	var refs RefTable
	snap, _, err := tgt.Snapshot(ctx, "", &refs)
	if err != nil {
		t.Fatalf("[%s] Snapshot: %v", label, err)
	}
	t.Logf("[%s] AX snapshot (top document):\n%s", label, snap)

	nodes, err := tgt.axNodesFor(ctx, "snapshot", "")
	if err != nil {
		t.Fatalf("[%s] axNodesFor: %v", label, err)
	}
	leaked := strings.Contains(snap, vaultPasswordFragment)
	for i := range nodes {
		if axString(nodes[i].Role) != "textbox" {
			continue
		}
		v := axString(nodes[i].Value)
		t.Logf("[%s] AX textbox node %s: name=%q raw value=%q", label, nodes[i].NodeID, axString(nodes[i].Name), v)
		if strings.Contains(v, vaultPasswordFragment) {
			leaked = true
		}
	}

	// Chrome's bullets carry one per character, so they leak the length even
	// though the value does not; the password field must read as the fixed mask.
	if strings.Contains(snap, "•") {
		leaked = true
		t.Errorf("[%s] the snapshot carries Chrome's bullet mask for the password, which leaks its length; want %q", label, passwordMask)
	}
	if !strings.Contains(snap, `textbox value="`+passwordMask+`"`) {
		t.Errorf("[%s] snapshot has no password textbox reading %q; see the AX lines above", label, passwordMask)
	}

	find, err := tgt.FindElements(ctx, "", "name=p", 5, &refs)
	if err != nil {
		t.Fatalf("[%s] FindElements(name=p): %v", label, err)
	}
	t.Logf("[%s] FindElements(name=p): %+v", label, find)
	if strings.Contains(fmt.Sprintf("%+v", find), vaultPasswordFragment) {
		leaked = true
	}
	if len(find.Elements) != 1 || find.Elements[0].Text != passwordMask {
		t.Errorf("[%s] FindElements(name=p) text = %+v, want the single mask %q", label, find.Elements, passwordMask)
	}

	controls, err := tgt.Controls(ctx, &refs)
	if err != nil {
		t.Fatalf("[%s] Controls: %v", label, err)
	}
	for _, c := range controls.Controls {
		if strings.Contains(c.Value, vaultPasswordFragment) || strings.Contains(c.Value, "•") {
			leaked = true
		}
	}

	if leaked {
		t.Errorf("[%s] the agent's accessibility/DOM read exposes the vault password in plaintext; see the AX lines above. The snapshot and find reads must not carry the password value.", label)
	}
}

// TestVaultObserverRealChrome drives the Chrome-mode vault observer against a
// real headless Chrome. Phase one inserts the login form into the initial
// about:blank document after the observer is installed on it (the current-
// document path). Phase two navigates to a login page (the new-document path).
// Gated on OCODE_CHROME_PATH like TestPageDOMRealChrome, so CI skips it.
func TestVaultObserverRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome vault observer test")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, vaultLoginPage)
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
		Log:        log.New(tLogWriter{t}, "", 0),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	sink := &vaultSinkFake{}
	tgt, err := m.Attach(ctx, "tab:vault", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// Phase one: the observer was installed on the about:blank document by
	// Attach. Put the form into that live document afterwards.
	formJS, _ := json.Marshal(vaultLoginForm)
	if _, err := tgt.evaluateIn(ctx, 0, fmt.Sprintf(`document.body.innerHTML = %s; true`, formJS), true); err != nil {
		t.Fatalf("insert login form: %v", err)
	}
	if _, err := tgt.evaluateIn(ctx, 0, `document.querySelector("form").addEventListener("submit", function (e) { e.preventDefault(); }); true`, true); err != nil {
		t.Fatalf("submit handler: %v", err)
	}
	// about:blank has an opaque origin. A saved login never matches it, so a fill
	// is refused and the fields stay as they were.
	if loc := evalArray(t, ctx, tgt, 0, `[location.origin]`); len(loc) != 1 || loc[0] != "null" {
		t.Fatalf("about:blank origin = %q, want the opaque \"null\"", loc)
	}
	err = vaultWhenReady(ctx, func() error {
		return tgt.VaultFill(ctx, vaultTestUser, vaultTestPassword, "null")
	})
	if !errors.Is(err, ErrVaultOriginMismatch) {
		t.Fatalf("fill on about:blank = %v, want ErrVaultOriginMismatch", err)
	}
	if got := evalArray(t, ctx, tgt, 0, `[document.querySelector("input[name=u]").value, document.querySelector("input[name=p]").value]`); got[0] != "" || got[1] != "" {
		t.Fatalf("refused fill changed the fields: %q", got)
	}
	// Put the login in by hand, so the rest of the round trip runs on a filled
	// form (no fill step).
	uJS, _ := json.Marshal(vaultTestUser)
	pJS, _ := json.Marshal(vaultTestPassword)
	if _, err := tgt.evaluateIn(ctx, 0, fmt.Sprintf(`document.querySelector("input[name=u]").value = %s; document.querySelector("input[name=p]").value = %s; true`, uJS, pJS), true); err != nil {
		t.Fatalf("set the login by hand: %v", err)
	}
	vaultRoundTrip(t, ctx, tgt, sink, "live document", "", false, false)

	// Phase two: a page loaded after Attach, so the observer comes from the
	// new-document script in the vault world.
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "input[name=p]", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait for the password input: %v", err)
	}
	// The same host on another scheme is another origin: refused, fields unchanged.
	err = vaultWhenReady(ctx, func() error {
		return tgt.VaultFill(ctx, vaultTestUser, vaultTestPassword, "https://"+hostPort)
	})
	if !errors.Is(err, ErrVaultOriginMismatch) {
		t.Fatalf("fill from another origin = %v, want ErrVaultOriginMismatch", err)
	}
	if got := evalArray(t, ctx, tgt, 0, `[document.querySelector("input[name=u]").value, document.querySelector("input[name=p]").value]`); got[0] != "" || got[1] != "" {
		t.Fatalf("refused cross-origin fill changed the fields: %q", got)
	}
	vaultRoundTrip(t, ctx, tgt, sink, "navigated page", srv.URL, true, true)
}

// vaultShadowPage keeps its login in an open shadow root. A document query
// cannot reach it, so the observer must look inside the shadow root.
const vaultShadowPage = `<!doctype html><html><head><title>Shadow login</title></head><body>
<login-box></login-box>
<script>
  var root = document.querySelector("login-box").attachShadow({ mode: "open" });
  root.innerHTML = '<form><input name=u type=email><input name=p type=password><button>Sign in</button></form>';
  root.querySelector("form").addEventListener("submit", function (e) { e.preventDefault(); });
</script>
</body></html>`

// TestVaultObserverShadowRootRealChrome checks the observer's reach into an open
// shadow root: fill and collect must find the login, a trusted click on the
// shadow button must capture it, and a page script's synthetic click must not.
// The agent's accessibility read must still keep the password out.
func TestVaultObserverShadowRootRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome shadow-root vault test")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, vaultShadowPage)
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
		Log:        log.New(tLogWriter{t}, "", 0),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	sink := &vaultSinkFake{}
	tgt, err := m.Attach(ctx, "tab:vault-shadow", sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "login-box", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait for the shadow host: %v", err)
	}

	shadowValues := func() []string {
		return evalArray(t, ctx, tgt, 0, `(() => { const r = document.querySelector("login-box").shadowRoot; return [r.querySelector("input[name=u]").value, r.querySelector("input[name=p]").value]; })()`)
	}

	// Fill reaches the shadow inputs.
	if err := fillWhenReady(ctx, tgt, srv.URL); err != nil {
		t.Fatalf("VaultFill into the shadow root: %v", err)
	}
	if got := shadowValues(); len(got) != 2 || got[0] != vaultTestUser || got[1] != vaultTestPassword {
		t.Fatalf("shadow login values = %q, want [%q %q]", got, vaultTestUser, vaultTestPassword)
	}

	// Collect reads the shadow login back.
	cu, cp, err := tgt.VaultCollect(ctx)
	if err != nil || cu != vaultTestUser || cp != vaultTestPassword {
		t.Fatalf("VaultCollect(shadow) = (%q, %q, %v), want the filled login", cu, cp, err)
	}

	// A click dispatched by page script is not the user's: no capture.
	before := len(vaultCaptures(sink))
	if _, err := tgt.evaluateIn(ctx, 0, `document.querySelector("login-box").shadowRoot.querySelector("button").click(); true`, true); err != nil {
		t.Fatalf("synthetic click: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(vaultCaptures(sink)); n != before {
		t.Fatalf("a page script's click produced %d capture(s), want none", n-before)
	}

	// A trusted pointer click on the shadow button captures the login. This
	// goes through the input pipeline, so the event is the user's.
	res, err := tgt.evaluateIn(ctx, 0, `(() => { const r = document.querySelector("login-box").shadowRoot.querySelector("button").getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`, true)
	if err != nil {
		t.Fatalf("button position: %v", err)
	}
	var pt []float64
	if err := json.Unmarshal(res.Result.Value, &pt); err != nil || len(pt) != 2 {
		t.Fatalf("button position = %s: %v", res.Result.Value, err)
	}
	for _, ev := range []MouseEvent{
		{Kind: "move", X: pt[0], Y: pt[1]},
		{Kind: "down", X: pt[0], Y: pt[1], Button: "left", Buttons: 1, ClickCount: 1},
		{Kind: "up", X: pt[0], Y: pt[1], Button: "left", ClickCount: 1},
	} {
		if err := tgt.Mouse(ctx, ev); err != nil {
			t.Fatalf("Mouse %s: %v", ev.Kind, err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(vaultCaptures(sink)) == before && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	caps := vaultCaptures(sink)
	if len(caps) != before+1 || caps[len(caps)-1] != [2]string{vaultTestUser, vaultTestPassword} {
		t.Fatalf("trusted click on the shadow button captured %q, want one capture of the login", caps[before:])
	}

	// The DOM bundle's reads are document queries and do not enter a shadow root,
	// so a read of the shadow field finds nothing and cannot return its value.
	var refs RefTable
	find, err := tgt.FindElements(ctx, "", "name=p", 5, &refs)
	if err != nil {
		t.Fatalf("FindElements(name=p) on the shadow login: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%+v", find), vaultPasswordFragment) {
		t.Errorf("FindElements(name=p) on the shadow login carries the password: %+v", find)
	}
	if res, err := tgt.execDOM(ctx, "", domCommand{ID: "gv", Action: "getValue", Target: &domTarget{Selector: "input[name=p]"}}); err == nil && strings.Contains(string(res.Data), vaultPasswordFragment) {
		t.Errorf("getValue on the shadow field returned the password: %s", res.Data)
	}

	// The accessibility read pierces shadow roots. The password is masked there
	// (positive control: the masked textbox is present), with no plaintext or bullets.
	snap, _, err := tgt.Snapshot(ctx, "", &refs)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	t.Logf("shadow AX snapshot:\n%s", snap)
	if !strings.Contains(snap, `textbox value="`+passwordMask+`"`) {
		t.Errorf("snapshot has no masked shadow password textbox; the check below would pass on an empty tree")
	}
	if strings.Contains(snap, vaultPasswordFragment) || strings.Contains(snap, "•") {
		t.Errorf("snapshot of the shadow login exposes the password or its bullets")
	}

	// The shadow password's value copied into the light DOM as text, after the
	// snapshot check (the snapshot does not mask page text, so the echo would
	// show there). The needles must reach into the shadow root, or this bundle
	// read leaks the value.
	if _, err := tgt.evaluateIn(ctx, 0, `(() => { const p = document.createElement("p"); p.id = "echo"; p.textContent = document.querySelector("login-box").shadowRoot.querySelector("input[name=p]").value; document.body.appendChild(p); return true; })()`, true); err != nil {
		t.Fatalf("echo the shadow value: %v", err)
	}
	echo, err := tgt.execDOM(ctx, "", domCommand{ID: "echo", Action: "getText", Target: &domTarget{Selector: "#echo"}})
	if err != nil || !echo.Success {
		t.Fatalf("execDOM getText(#echo): %v %+v", err, echo)
	}
	if strings.Contains(string(echo.Data), vaultPasswordFragment) {
		t.Errorf("getText(#echo) = %s, carries the shadow password (the needles did not reach the shadow root)", echo.Data)
	}
}

// shortPasswordPage has a three-character password, and a note that contains
// the same three characters as ordinary text. The note must read back as it
// is: a short password is not a substring needle.
const shortPasswordPage = `<!doctype html><html><head><title>Short</title></head><body>
<form><input name=u type=email><input name=p type=password><button>Sign in</button></form>
<p id="note">Reference code q7z is printed here.</p>
</body></html>`

// shortPassword is three characters, so it is below the substring needle floor.
const shortPassword = "q7z"

// TestShortPasswordMaskingRealChrome covers a password below the needle floor.
// Every read that returns the value itself, as a bare string or inside markup,
// must come back masked. Unrelated text that happens to contain the same
// characters must not be masked.
func TestShortPasswordMaskingRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome short-password test")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, shortPasswordPage)
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
		Log:        log.New(tLogWriter{t}, "", 0),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	tgt, err := m.Attach(ctx, "tab:short-password", &vaultSinkFake{})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "input[name=p]", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait for the password input: %v", err)
	}
	var refs RefTable
	if _, err := tgt.FillElement(ctx, "", "name=p", shortPassword, &refs); err != nil {
		t.Fatalf("FillElement(short password): %v", err)
	}
	// The markup copy: a page mirrors the value into the attribute.
	if _, err := tgt.evaluateIn(ctx, 0, `document.querySelector("input[name=p]").setAttribute("value", "q7z"); true`, true); err != nil {
		t.Fatalf("attribute mirror: %v", err)
	}

	// The bundle reads of the field itself.
	sel := &domTarget{Selector: "input[name=p]"}
	res, err := tgt.execDOM(ctx, "", domCommand{ID: "gv", Action: "getValue", Target: sel})
	if err != nil || !res.Success {
		t.Fatalf("execDOM getValue: %v %+v", err, res)
	}
	if string(res.Data) != `"`+passwordMask+`"` {
		t.Errorf("execDOM getValue data = %s, want the mask %q", res.Data, passwordMask)
	}
	res, err = tgt.execDOM(ctx, "", domCommand{ID: "oh", Action: "getOuterHTML", Target: sel})
	if err != nil || !res.Success {
		t.Fatalf("execDOM getOuterHTML: %v %+v", err, res)
	}
	if strings.Contains(string(res.Data), shortPassword) {
		t.Errorf("execDOM getOuterHTML = %s, carries the short password in the attribute copy", res.Data)
	}

	// The server's bare-string value read of the field.
	raw, err := tgt.EvaluateValue(ctx, MaskedReadExpression(`document.querySelector("input[name=p]").value`))
	if err != nil {
		t.Fatalf("masked value read: %v", err)
	}
	if string(raw) != `"`+passwordMask+`"` {
		t.Errorf("masked bare value read = %s, want the mask (a bare string has no object to key on)", raw)
	}

	// Unrelated text with the same characters is not masked: the note reads back as is.
	res, err = tgt.execDOM(ctx, "", domCommand{ID: "note", Action: "getText", Target: &domTarget{Selector: "#note"}})
	if err != nil || !res.Success {
		t.Fatalf("execDOM getText(#note): %v %+v", err, res)
	}
	if !strings.Contains(string(res.Data), "Reference code q7z is printed here.") {
		t.Errorf("getText(#note) = %s, want the note unmasked", res.Data)
	}
}

// TestPasswordFieldWritesAndReadsRealChrome covers the agent's write and
// read-back paths on a password field that a test page holds in plaintext: fill
// and type must verify through the page without returning the value, the
// DOM-bundle getValue/getText/getOuterHTML reads must not carry it, and the
// fill-form read-back must report the mask. Gated on OCODE_CHROME_PATH like the
// vault test.
func TestPasswordFieldWritesAndReadsRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome password read test")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, vaultLoginPage)
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
		Log:        log.New(tLogWriter{t}, "", 0),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	tgt, err := m.Attach(ctx, "tab:password-read", &vaultSinkFake{})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "input[name=p]", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait for the password input: %v", err)
	}
	// An unshimmed copy of the bundle, as an older build or htrcli --cdp leaves
	// in a realm. The next read must reinstall the mask shim, not trust the global.
	if _, err := tgt.evaluateIn(ctx, 0, domBundleSrc, false); err != nil {
		t.Fatalf("install raw bundle: %v", err)
	}

	const secret = "pw-first-7"
	const typed = "-more"
	const formSecret = "pw-form-9"
	var refs RefTable
	mainValue := func() string {
		got := evalArray(t, ctx, tgt, 0, `[document.querySelector("input[name=p]").value]`)
		if len(got) != 1 {
			t.Fatalf("main-world value read returned %q", got)
		}
		return got[0]
	}

	// fill: verified through the page, and the reply carries no value.
	msg, err := tgt.FillElement(ctx, "", "name=p", secret, &refs)
	if err != nil {
		t.Fatalf("FillElement(password): %v", err)
	}
	if strings.Contains(msg, secret) || mainValue() != secret {
		t.Fatalf("FillElement(password) reply %q, main-world value %q; want the fill to land and not echo", msg, mainValue())
	}

	// type: the field must grow and contain the text, again without a value.
	msg, err = tgt.TypeIntoElement(ctx, "", "name=p", typed, &refs)
	if err != nil {
		t.Fatalf("TypeIntoElement(password): %v", err)
	}
	if strings.Contains(msg, secret) || mainValue() != secret+typed {
		t.Fatalf("TypeIntoElement(password) reply %q, main-world value %q; want %q", msg, mainValue(), secret+typed)
	}

	// The DOM-bundle reads: getValue, getText and getOuterHTML, each one a
	// command the agent's read tools send through execDOM.
	sel := &domTarget{Selector: "input[name=p]"}
	for _, action := range []string{"getValue", "getText", "getOuterHTML", "getHTML"} {
		res, err := tgt.execDOM(ctx, "", domCommand{ID: action, Action: action, Target: sel})
		if err != nil {
			t.Fatalf("execDOM %s: %v", action, err)
		}
		if !res.Success {
			t.Fatalf("execDOM %s failed: %s", action, res.Error)
		}
		if strings.Contains(string(res.Data), secret+typed) || strings.Contains(string(res.Data), secret) {
			t.Errorf("execDOM %s data = %s, carries the plaintext password", action, res.Data)
		}
	}
	res, err := tgt.execDOM(ctx, "", domCommand{ID: "gv", Action: "getValue", Target: sel})
	if err != nil {
		t.Fatalf("execDOM getValue: %v", err)
	}
	if string(res.Data) != `"`+passwordMask+`"` {
		t.Errorf("execDOM getValue data = %s, want the mask %q", res.Data, passwordMask)
	}

	// fill-form: the read-back reports the mask and still verifies the write.
	allowed := func(string) error { return nil }
	fields := []FormField{{Selector: "name=p", Value: json.RawMessage(`"` + formSecret + `"`)}}
	reports, err := tgt.FillForm(ctx, "", fields, &refs, allowed)
	if err != nil {
		t.Fatalf("FillForm: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("FillForm reports = %+v, want one row", reports)
	}
	r := reports[0]
	if strings.Contains(fmt.Sprintf("%+v", r), formSecret) || strings.Contains(fmt.Sprintf("%+v", r), secret) {
		t.Errorf("FillForm report carries the plaintext password: %+v", r)
	}
	if r.Actual != passwordMask || r.Status != FieldOK {
		t.Errorf("FillForm report = %+v, want Actual %q and Status ok", r, passwordMask)
	}
	if mainValue() != formSecret {
		t.Errorf("after FillForm the main-world value = %q, want %q", mainValue(), formSecret)
	}

	// Markup copy: a page that mirrors the live value into the value attribute
	// (React's controlled inputs do) puts the password into serialised HTML,
	// escaped. The HTML reads must not carry it, raw or escaped.
	if _, err := tgt.evaluateIn(ctx, 0, `document.querySelector("input[name=p]").addEventListener("input", function (e) { e.target.setAttribute("value", e.target.value); }); true`, true); err != nil {
		t.Fatalf("install attribute mirror: %v", err)
	}
	if _, err := tgt.FillElement(ctx, "", "name=p", vaultTestPassword, &refs); err != nil {
		t.Fatalf("FillElement(markup password): %v", err)
	}
	for _, read := range []struct{ action, selector string }{
		{"getOuterHTML", "input[name=p]"},
		{"getHTML", "form"},
	} {
		res, err := tgt.execDOM(ctx, "", domCommand{ID: read.action, Action: read.action, Target: &domTarget{Selector: read.selector}})
		if err != nil {
			t.Fatalf("execDOM %s %s: %v", read.action, read.selector, err)
		}
		if strings.Contains(string(res.Data), vaultPasswordFragment) {
			t.Errorf("execDOM %s %s = %s, carries the password (the attribute copy)", read.action, read.selector, res.Data)
		}
	}

	// The server's local read actions (value, attr, html, find_all) run their own
	// expressions in the main document, wrapped by MaskedReadExpression. Each must
	// come back masked, with the markup copy in place.
	reads := map[string]string{
		"value":    `(() => { const e = document.querySelector("input[name=p]"); return e ? (e.value ?? '') : null; })()`,
		"attr":     `(() => { const e = document.querySelector("input[name=p]"); return e ? e.getAttribute("value") : null; })()`,
		"html":     `(() => { const e = document.querySelector("form"); return e ? e.innerHTML : null; })()`,
		"find_all": `Array.from(document.querySelectorAll("input[name=p]")).slice(0,5).map(e => ({tag:e.tagName,text:(e.innerText||'').slice(0,200),value:e.value||''}))`,
	}
	for name, expr := range reads {
		raw, err := tgt.EvaluateValue(ctx, MaskedReadExpression(expr))
		if err != nil {
			t.Fatalf("masked %s read: %v", name, err)
		}
		if strings.Contains(string(raw), vaultPasswordFragment) {
			t.Errorf("masked %s read = %s, carries the password", name, raw)
		}
		if name == "value" && string(raw) != `"`+passwordMask+`"` {
			t.Errorf("masked value read = %s, want the mask", raw)
		}
	}
}
