package server

import "testing"

// remoteTabToken is the host's bearer token. The proxy injects it on the grant call,
// and it must never reach the browser, so every reply is scanned for it.
const remoteTabToken = "remote-token-must-not-leak"

// remoteTabHost is the saved project host the forwarded tabs open for.
const remoteTabHost = "user@realhost"

// remoteTabSPAOrigin is the SPA page's origin, as the browser sends it on POST.
const remoteTabSPAOrigin = "http://localhost:3510"

// browseProxyTestWorkspace is a fake remote workspace whose browse origin is browseURL.
type browseProxyTestWorkspace struct {
	fakeTestWorkspace
	browseURL string
}

func (w *browseProxyTestWorkspace) BrowseURL() string { return w.browseURL }

// connectTestHost brings the host up the way the authenticated
// /api/browse/config call does; the unauthenticated proxy only reuses it.
func connectTestHost(t *testing.T, h *Handler, host, path string) {
	t.Helper()
	if _, err := h.remoteHosts.workspaceForPort(host, path, 0); err != nil {
		t.Fatalf("connect %s: %v", host, err)
	}
}
