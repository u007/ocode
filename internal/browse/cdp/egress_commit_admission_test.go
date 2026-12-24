package cdp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"
)

// admissionRig is a proxy, a manager holding it, and a stub Chrome for targets
// that register under testScope. These checks drive page commits, explicit
// navigations and releases without a real browser.
type admissionRig struct {
	m     *Manager
	proxy *EgressProxy
	stub  *stubChrome
}

func newAdmissionRig(t *testing.T, res *fakeResolver) *admissionRig {
	t.Helper()
	proxy := newScopeProxy(t, res, nil)
	stub := newStubChrome()
	t.Cleanup(func() { stub.Close() })
	m := NewManager(ManagerOptions{})
	m.mu.Lock()
	m.proxy = proxy
	m.mu.Unlock()
	return &admissionRig{m: m, proxy: proxy, stub: stub}
}

// tab returns a target in testScope, as a tab of the rig's browser context.
func (r *admissionRig) tab(stateKey string) *Target {
	return &Target{
		manager:   r.m,
		stateKey:  stateKey,
		scope:     testScope,
		conn:      r.stub.Conn(),
		sessionID: "sess-" + stateKey,
		targetID:  "target-" + stateKey,
	}
}

// admissionCommit feeds one main-frame commit the page started (frameNavigated).
func admissionCommit(t *testing.T, tab *Target, url string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"frame": map[string]string{"id": "frame-main", "url": url}})
	if err != nil {
		t.Fatalf("marshal frame event: %v", err)
	}
	ch := make(chan json.RawMessage, 1)
	ch <- raw
	close(ch)
	tab.handleFrameNavigated(ch)
}

// A page commit to a LAN literal, or to a name that resolves to a private
// address, registers nothing: the scope never admitted either host.
func TestPageCommitRegistersNoLANOrPrivateHost(t *testing.T) {
	res := newFakeResolver(map[string][]netip.Addr{
		"lan.example": {netip.MustParseAddr("10.1.2.3")},
	})
	r := newAdmissionRig(t, res)
	tab := r.tab("tab:lan")

	admissionCommit(t, tab, "http://10.1.2.3:8080/")
	if r.proxy.hostAllowed(testScope, "10.1.2.3", 8080) {
		t.Fatal("LAN literal committed by a page was registered")
	}
	admissionCommit(t, tab, "https://lan.example/")
	if r.proxy.hostAllowed(testScope, "lan.example", 443) {
		t.Fatal("private-resolving name committed by a page was registered")
	}
	if r.proxy.hostAllowed(testScope, "10.1.2.3", 443) {
		t.Fatal("private address reached through a committed name was registered")
	}
	if code, body := scopedGet(t, r.proxy, scopedCred(r.proxy, testScope), "10.1.2.3:8080"); code != http.StatusForbidden {
		t.Fatalf("GET 10.1.2.3:8080 after the page commit: status %d body %q, want 403", code, body)
	}
}

// A refused page commit does not stop an explicit navigation to the same host:
// Navigate registers it, even though the page's own commit did not.
func TestExplicitNavigateRegistersRefusedHost(t *testing.T) {
	_, port := okUpstream(t)
	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	r := newAdmissionRig(t, res)
	tab := r.tab("tab:explicit")
	cred := scopedCred(r.proxy, testScope)
	url := "http://localhost:" + port + "/"

	admissionCommit(t, tab, url)
	if code, _ := scopedGet(t, r.proxy, cred, "localhost:"+port); code != http.StatusForbidden {
		t.Fatalf("after the refused commit: status %d, want 403", code)
	}
	tab.setTopLevelHost(context.Background(), url)
	if code, body := scopedGet(t, r.proxy, cred, "localhost:"+port); code != http.StatusOK || body != "ok" {
		t.Fatalf("after the explicit navigation: status %d body %q, want 200 ok", code, body)
	}
}

// A private literal move (10.0.0.5:3000 to 10.0.0.5:8080) by a page commit is
// admitted by the rule it replaces, because admission is checked before the
// previous host is released.
func TestPrivateLiteralMoveStaysAdmitted(t *testing.T) {
	r := newAdmissionRig(t, newFakeResolver(nil))
	tab := r.tab("tab:lan-move")

	tab.setTopLevelHost(context.Background(), "http://10.0.0.5:3000/")
	admissionCommit(t, tab, "http://10.0.0.5:8080/")
	if !r.proxy.hostAllowed(testScope, "10.0.0.5", 8080) {
		t.Fatal("page commit inside the private literal's range was refused after the move")
	}
}

// Releasing a target whose commit was refused drops only what it registered.
// The other tab's loopback rule stays.
func TestReleaseOfRefusedTargetKeepsOtherTabRule(t *testing.T) {
	r := newAdmissionRig(t, newFakeResolver(nil))
	a := r.tab("tab:a")
	a.setTopLevelHost(context.Background(), "http://localhost:3000/")

	b := r.tab("tab:b")
	admissionCommit(t, b, "http://10.1.2.3/")
	b.releaseTopLevelHost()

	if !r.proxy.hostAllowed(testScope, "localhost", 3000) {
		t.Fatal("releasing a refused target dropped another tab's loopback rule")
	}
}

// Releasing a target whose loopback commit was refused must not start the
// return window: it never registered anything, so nothing was released.
func TestReleaseOfRefusedLoopbackCommitStartsNoWindow(t *testing.T) {
	r := newAdmissionRig(t, newFakeResolver(nil))
	b := r.tab("tab:refused-loopback")
	admissionCommit(t, b, "http://localhost:3000/")
	b.releaseTopLevelHost()

	if r.proxy.loopbackReleasedWithin(testScope) {
		t.Fatal("releasing a refused loopback commit opened the return window")
	}
	if r.proxy.hostAllowed(testScope, "localhost", 3000) {
		t.Fatal("refused loopback commit left a registration behind")
	}
}

// An abandoned target and a crashed target both release their registration, and
// a target released that way admits no later registration.
func TestAbandonAndCrashReleaseRegistration(t *testing.T) {
	r := newAdmissionRig(t, newFakeResolver(nil))

	abandoned := r.tab("tab:abandon")
	abandoned.setTopLevelHost(context.Background(), "http://localhost:3000/")
	if !r.proxy.hostAllowed(testScope, "localhost", 3000) {
		t.Fatal("precondition: explicit navigation did not register")
	}
	r.m.abandonTarget(abandoned, abandoned.targetID)
	if r.proxy.hostAllowed(testScope, "localhost", 3000) {
		t.Fatal("abandoned target kept its registration")
	}

	crashed := r.tab("tab:crash")
	crashed.sharedContext = true
	crashed.setTopLevelHost(context.Background(), "http://localhost:4000/")
	r.m.mu.Lock()
	r.m.targets["tab:crash"] = crashed
	r.m.mu.Unlock()
	raw, err := json.Marshal(map[string]any{"targetId": crashed.targetID, "status": "crashed", "errorCode": 0})
	if err != nil {
		t.Fatalf("marshal crash event: %v", err)
	}
	ch := make(chan json.RawMessage, 1)
	ch <- raw
	close(ch)
	r.m.handleTargetCrashed(ch, r.stub.Conn())
	if r.proxy.hostAllowed(testScope, "localhost", 4000) {
		t.Fatal("crashed target kept its registration")
	}

	// Released means closed: a later navigation of the dead target registers nothing.
	crashed.setTopLevelHost(context.Background(), "http://localhost:5000/")
	if r.proxy.hostAllowed(testScope, "localhost", 5000) {
		t.Fatal("registration after release: a closed target must register nothing")
	}
}
