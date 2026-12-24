package cdp

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"
)

// TestPopupRefusedCommitRegistersNoLoopback drives the main-frame commit handler
// without Chrome. A public opener holds only its public host. A popup in the
// same scope then commits a loopback URL that the proxy refused. Chrome still
// commits such a URL, and that commit must not register the loopback host, so
// the scope admits no loopback request afterwards. The contract is that a commit
// the proxy never admitted registers nothing; this feeds no network response.
func TestPopupRefusedCommitRegistersNoLoopback(t *testing.T) {
	_, loopPort := okUpstream(t)
	_, secondPort := okUpstream(t)

	res := newFakeResolver(map[string][]netip.Addr{
		"localhost": {netip.MustParseAddr("127.0.0.1")},
	})
	proxy := newScopeProxy(t, res, nil)
	stub := newStubChrome()
	defer stub.Close()
	m := NewManager(ManagerOptions{})
	m.mu.Lock()
	m.proxy = proxy
	m.mu.Unlock()

	const scope = "partition:public-opener"
	tabIn := func(stateKey string) *Target {
		return &Target{
			manager:   m,
			stateKey:  stateKey,
			scope:     scope,
			conn:      stub.Conn(),
			sessionID: "sess-" + stateKey,
			targetID:  "target-" + stateKey,
		}
	}
	opener, popup := tabIn("tab:opener"), tabIn("tab:popup")
	cred := scopedCred(proxy, scope)

	// commit feeds one main-frame commit to the handler that frame events reach.
	commit := func(tab *Target, url string) {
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

	// The public opener commits its public page. The scope holds no loopback host.
	commit(opener, "https://public.example/")
	if code, body := scopedGet(t, proxy, cred, "127.0.0.1:"+loopPort); code != http.StatusForbidden {
		t.Fatalf("control before the popup: GET 127.0.0.1:%s status %d body %q, want 403", loopPort, code, body)
	}

	// The popup's loopback request is refused by the proxy, and Chrome commits the URL anyway.
	commit(popup, "http://127.0.0.1:"+loopPort+"/popup")

	for _, hostport := range []string{"127.0.0.1:" + loopPort, "localhost:" + secondPort, "127.0.0.1:" + secondPort} {
		if code, body := scopedGet(t, proxy, cred, hostport); code != http.StatusForbidden {
			t.Fatalf("after the refused popup commit: GET %s status %d body %q, want 403", hostport, code, body)
		}
	}
}
