package cdp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// TestEgressScopeChromeLoopbackFetch drives real Chrome through the egress
// proxy with the block-list policy dialer (private and loopback refused for any
// request the scope does not admit). A loopback page in one project partition
// fetches a second loopback port: that must succeed, because the page's own
// loopback top-level admits loopback ports in its scope. The same fetch from a
// tab in another partition, which never navigated, must be refused, and the
// second server must never see it. Gated on OCODE_CHROME_PATH.
func TestEgressScopeChromeLoopbackFetch(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome integration test")
	}

	var secondHits atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		secondHits.Add(1)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write([]byte("second"))
	}))
	defer second.Close()
	_, secondPort, err := net.SplitHostPort(second.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split second addr: %v", err)
	}

	reports := make(chan string, 8)
	page := fmt.Sprintf(`<!doctype html><title>scope-a</title><script>
fetch("http://localhost:%s/", {mode: "cors"})
  .then(function (r) { return r.text(); })
  .then(function () { return fetch("/report?result=ok"); })
  .catch(function () { return fetch("/report?result=err"); });
</script>`, secondPort)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(page))
		case "/report":
			select {
			case reports <- r.URL.Query().Get("result"):
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer first.Close()

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newBlockListDialer(),
		EmitNav:    func(NavEvent) {},
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Tab A: a loopback page in partition projA, which fetches the second port.
	sinkA := &recordingSink{}
	tabA, err := m.AttachPartition(ctx, "projA", "tab:scope-a", sinkA)
	if err != nil {
		t.Fatalf("AttachPartition A: %v", err)
	}
	if err := tabA.Navigate(ctx, first.URL+"/"); err != nil {
		t.Fatalf("Navigate A: %v", err)
	}
	select {
	case got := <-reports:
		if got != "ok" {
			t.Fatalf("same-scope loopback fetch reported %q, want ok", got)
		}
	case <-time.After(45 * time.Second):
		t.Fatal("tab A never reported back; the page did not load")
	}
	if n := secondHits.Load(); n == 0 {
		t.Fatal("tab A reported ok but the second loopback port saw no request")
	}
	// The admitted request went through the proxy and was answered 200, so the
	// proxy's scope rule (not a bypass) let it through.
	if !waitForNetwork(sinkA, secondPort, 200, 10*time.Second) {
		t.Fatalf("no 200 network entry for the second port in tab A")
	}

	// Tab B: another partition that never navigated, so it holds no top-level
	// registration. Its fetch to the same second port must be refused.
	hitsBefore := secondHits.Load()
	tabB, err := m.AttachPartition(ctx, "projB", "tab:scope-b", &recordingSink{})
	if err != nil {
		t.Fatalf("AttachPartition B: %v", err)
	}
	// The proxy answers a refusal 403 with ACAO *, so the page sees a resolved
	// response with status 403 (or a network error). Either is a refusal; a
	// 200 would mean the request reached the second server.
	raw, err := tabB.EvaluateValue(ctx, fmt.Sprintf(
		`fetch("http://localhost:%s/", {mode: "cors"}).then(function (r) { return "status:" + r.status; }, function () { return "err"; })`,
		secondPort))
	if err != nil {
		t.Fatalf("EvaluateValue B: %v", err)
	}
	if got := strings.Trim(string(raw), `"`); got != "status:403" && got != "err" {
		t.Fatalf("other-scope fetch resolved %q, want a refusal (status:403 or err)", got)
	}
	if n := secondHits.Load() - hitsBefore; n != 0 {
		t.Fatalf("other-scope tab reached the second port %d time(s); must be refused", n)
	}
}

// waitForNetwork polls sink until a network entry for host:port with the given
// status exists, or the timeout passes.
func waitForNetwork(sink *recordingSink, port string, status int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		_, _, networks := sink.snapshot()
		for _, n := range networks {
			if strings.Contains(n.URL, ":"+port+"/") && n.Status == status {
				return true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
