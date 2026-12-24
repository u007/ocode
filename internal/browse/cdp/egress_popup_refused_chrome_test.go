package cdp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// popupRefusedOpener is the public page that opens the loopback popup. The open
// button is a real click, so window.open runs under a user gesture as in the
// popup test. Later steps are driven by evaluating script in the opener.
const popupRefusedOpener = `<!doctype html><title>opener</title>
<button id="open" style="position:fixed;left:0;top:0;width:100px;height:100px">open</button>
<script>
var popupURL = %[1]q;
document.getElementById("open").onclick = function () { window.__w = window.open(popupURL); };
</script>`

// TestEgressPopupRefusedChrome: a public page, whose scope never held a loopback
// page, opens a popup to a loopback port. The egress proxy refuses that request,
// but Chrome still commits the URL, and the commit used to register the loopback
// host under the opener's scope. Afterwards neither the page's own retry
// navigation of the popup nor the opener's fetch to a second loopback port may
// reach a loopback server. Gated on OCODE_CHROME_PATH.
func TestEgressPopupRefusedChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome popup refusal test")
	}

	var popupHits, secondHits atomic.Int32
	var popupBase, secondBase string
	loop := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		popupHits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><title>loopback</title><body>loopback</body>`)
	}))
	second := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		secondHits.Add(1)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = io.WriteString(w, "second")
	}))
	idp := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/opener" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, popupRefusedOpener, popupBase+"/popup")
	}))
	// Listeners exist before Start, so every base is set before a handler can read it.
	loopPort := rdPort(t, loop.Listener.Addr().String())
	popupBase = "http://127.0.0.1:" + strconv.Itoa(loopPort)
	secondBase = "http://localhost:" + strconv.Itoa(rdPort(t, second.Listener.Addr().String()))
	idpBase := "http://idp.test:" + strconv.Itoa(rdPort(t, idp.Listener.Addr().String()))
	loop.Start()
	second.Start()
	idp.Start()
	defer loop.Close()
	defer second.Close()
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

	// The opener's partition is its scope; the popup shares that browser context.
	const partition = "rd-popup-refused"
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

	// The opener is public: idp.test is the only host its scope ever registers.
	if err := opener.Navigate(ctx, idpBase+"/opener"); err != nil {
		t.Fatalf("opener Navigate: %v", err)
	}
	if !rdWaitEval(ctx, opener, `String(!!document.getElementById("open"))`, "true", 20*time.Second) {
		t.Fatalf("opener page never rendered; title=%q", popupEval(ctx, opener, "document.title"))
	}

	// fetchExpr is the opener's fetch to the second loopback port, as a page would run it.
	fetchExpr := fmt.Sprintf(`fetch(%q, {mode: "cors"}).then(function (r) { return "status:" + r.status; }, function () { return "err"; })`, secondBase+"/check")

	// Control: before any popup, the proxy refuses the public opener's loopback
	// fetch. The status must be the proxy's 403, so the request really went
	// through the proxy and was not stopped inside Chrome.
	if got := popupEval(ctx, opener, fetchExpr); got != "status:403" {
		t.Fatalf("control: opener fetch to the loopback port = %q, want status:403 from the proxy", got)
	}
	if n := secondHits.Load(); n != 0 {
		t.Fatalf("control: the public opener reached the second loopback port %d time(s) before any popup", n)
	}

	// The public page opens the loopback popup.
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

	// The popup's first request is refused: the proxy's 403 body says so. The
	// commit that follows the refusal registers asynchronously, so give it time.
	if !rdWaitEval(ctx, popup, `String(document.body && document.body.innerText.indexOf("blocked") >= 0)`, "true", 20*time.Second) {
		t.Fatalf("popup never showed the proxy's refusal; last: %s", rdLast(ctx, popup))
	}
	time.Sleep(2 * time.Second)
	if n := popupHits.Load(); n != 0 {
		t.Errorf("the popup's first request reached the loopback server %d time(s); must be refused", n)
	}

	// The page itself navigates the popup to the same loopback port again.
	if _, err := opener.EvaluateValue(ctx, fmt.Sprintf(`window.__w.location.href = %q; "ok"`, popupBase+"/popup?retry=1")); err != nil {
		t.Fatalf("retry navigation from the opener: %v", err)
	}
	if _, seen := refusedWaitNetwork(popup, "retry=1", 20*time.Second); !seen {
		t.Fatal("the retry navigation never appeared in the popup's network log")
	}
	// Let the retry's commit land before the opener's fetch, as the first commit did.
	time.Sleep(2 * time.Second)
	if n := popupHits.Load(); n != 0 {
		t.Errorf("the page's retry navigation reached the loopback server %d time(s); must be refused", n)
	}

	// The opener fetches the second loopback port after the refused commit.
	got := popupEval(ctx, opener, fetchExpr)
	if n := secondHits.Load(); n != 0 {
		t.Errorf("the opener reached the second loopback port %d time(s) after the popup's refused commit (fetch=%q); must be refused", n, got)
	}
}

// refusedWaitNetwork polls tab's network log until a request whose URL contains
// needle has a response status, and returns that status. It reports false when
// the timeout passes first.
func refusedWaitNetwork(tab *Target, needle string, timeout time.Duration) (int, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		entries, _ := tab.NetworkEntries(500)
		for _, e := range entries {
			if strings.Contains(e.URL, needle) && e.Status != 0 {
				return e.Status, true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0, false
}
