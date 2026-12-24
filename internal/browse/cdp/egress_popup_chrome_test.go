package cdp

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// popupPage is a localhost popup that fetches the second localhost port and
// records the token that identifies this document, so a reload is observable.
const popupPage = `<!doctype html><title>popup</title><body data-token="%[1]s" data-fetch="pending">
<script>
fetch(%[2]q, {mode: "cors"}).then(function (r) { return r.text(); }).then(function () {
  document.body.dataset.fetch = "ok";
}, function () { document.body.dataset.fetch = "err"; });
</script>`

// popupEval evaluates expr in tab and returns the unquoted string result.
func popupEval(ctx context.Context, tab *Target, expr string) string {
	raw, err := tab.EvaluateValue(ctx, expr)
	if err != nil {
		return "eval error: " + err.Error()
	}
	return strings.Trim(string(raw), `"`)
}

// TestEgressPopupScopeChrome: a popup opened from a localhost page is adopted
// into its opener's browser context scope. After the opener navigates away to
// an outside page, the popup can still reload, fetch a second localhost port,
// and navigate to a third localhost port. Closing the popup releases every
// loopback registration it held. Gated on OCODE_CHROME_PATH.
func TestEgressPopupScopeChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome popup scope test")
	}

	var appBase, secondBase, otherBase, idpBase string
	app := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/opener":
			_, _ = io.WriteString(w, `<!doctype html><title>opener</title><button id="go" style="position:fixed;left:0;top:0;width:100px;height:100px" onclick="window.open('/popup')">open</button>`)
		case "/popup":
			fmt.Fprintf(w, popupPage, strconv.FormatInt(time.Now().UnixNano(), 36), secondBase+"/check")
		default:
			http.NotFound(w, r)
		}
	}))
	second := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = io.WriteString(w, "second")
	}))
	other := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><title>other</title><body data-page="other">other</body>`)
	}))
	idp := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/outside" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><title>outside</title><p>outside</p>`)
	}))
	// Listeners exist before Start, so every base is set before a handler can read it.
	appBase = "http://localhost:" + strconv.Itoa(rdPort(t, app.Listener.Addr().String()))
	secondBase = "http://localhost:" + strconv.Itoa(rdPort(t, second.Listener.Addr().String()))
	otherBase = "http://localhost:" + strconv.Itoa(rdPort(t, other.Listener.Addr().String()))
	idpBase = "http://idp.test:" + strconv.Itoa(rdPort(t, idp.Listener.Addr().String()))
	app.Start()
	second.Start()
	other.Start()
	idp.Start()
	defer app.Close()
	defer second.Close()
	defer other.Close()
	defer idp.Close()

	newTab := make(chan NewTabEvent, 4)
	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     redirectPolicyDialer(idp.Listener.Addr().String(), ErrBlocked),
		EmitNav:    func(NavEvent) {},
		EmitNewTab: func(e NewTabEvent) {
			select {
			case newTab <- e:
			default:
			}
		},
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 170*time.Second)
	defer cancel()

	const partition = "rd-popup"
	scope := tabScope(partition, "tab:"+partition)
	opener, err := m.AttachPartition(ctx, partition, "tab:"+partition, &recordingSink{})
	if err != nil {
		t.Fatalf("AttachPartition: %v", err)
	}
	m.mu.Lock()
	proxy := m.proxy
	m.mu.Unlock()
	if proxy == nil {
		t.Fatal("manager has no egress proxy after launch")
	}
	proxy.resolver = rdFakeDNS()

	if err := opener.Navigate(ctx, appBase+"/opener"); err != nil {
		t.Fatalf("opener Navigate: %v", err)
	}
	if !rdWaitEval(ctx, opener, `String(!!document.getElementById("go"))`, "true", 20*time.Second) {
		t.Fatalf("opener button never rendered; title=%q", popupEval(ctx, opener, "document.title"))
	}
	click(t, opener, 50, 50)

	var key string
	select {
	case ev := <-newTab:
		key = ev.StateKey
	case <-time.After(20 * time.Second):
		t.Fatal("popup never reported as a new tab")
	}
	popup, ok := m.LookupTarget(key)
	if !ok {
		t.Fatalf("popup state key %q has no registered target", key)
	}
	if popup.scope != scope {
		t.Fatalf("popup scope = %q, want opener scope %q", popup.scope, scope)
	}

	if !rdWaitEval(ctx, popup, `String(document.body.dataset.fetch)`, "ok", 20*time.Second) {
		t.Fatalf("popup first fetch to second port did not succeed; fetch=%q", popupEval(ctx, popup, "document.body.dataset.fetch"))
	}
	firstToken := popupEval(ctx, popup, "document.body.dataset.token")

	// The opener leaves localhost. The popup's own localhost registration must survive.
	if err := opener.Navigate(ctx, idpBase+"/outside"); err != nil {
		t.Fatalf("opener Navigate to outside: %v", err)
	}
	if !rdWaitEval(ctx, opener, `document.title`, "outside", 20*time.Second) {
		t.Fatalf("opener never reached the outside page; title=%q", popupEval(ctx, opener, "document.title"))
	}

	if err := popup.Reload(ctx); err != nil {
		t.Fatalf("popup Reload: %v", err)
	}
	reloaded := `String(document.body.dataset.token !== ` + strconv.Quote(firstToken) + ` && document.body.dataset.fetch === "ok")`
	if !rdWaitEval(ctx, popup, reloaded, "true", 20*time.Second) {
		t.Fatalf("popup after reload: fetch=%q token-unchanged=%v",
			popupEval(ctx, popup, "document.body.dataset.fetch"),
			popupEval(ctx, popup, "document.body.dataset.token") == firstToken)
	}

	// Navigating to a different localhost port is admitted by the release record the opener left behind.
	if err := popup.Navigate(ctx, otherBase+"/other"); err != nil {
		t.Fatalf("popup Navigate to other port: %v", err)
	}
	if !rdWaitEval(ctx, popup, `String(document.body.dataset.page)`, "other", 20*time.Second) {
		t.Fatalf("popup never reached the other localhost port; page=%q title=%q",
			popupEval(ctx, popup, "document.body.dataset.page"), popupEval(ctx, popup, "document.title"))
	}

	if err := m.CloseTarget(ctx, key); err != nil {
		t.Fatalf("CloseTarget(popup): %v", err)
	}
	var leftover []string
	proxy.allowMu.Lock()
	for hostport, n := range proxy.allowed[scope] {
		host, _, splitErr := net.SplitHostPort(hostport)
		if splitErr == nil && n > 0 && loopbackName(host) {
			leftover = append(leftover, hostport)
		}
	}
	proxy.allowMu.Unlock()
	if len(leftover) != 0 {
		t.Fatalf("closed popup left loopback registrations in scope %q: %v", scope, leftover)
	}
}
