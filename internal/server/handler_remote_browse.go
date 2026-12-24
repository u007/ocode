package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
)

// handleRemoteBrowseConfig answers /api/browse/config?host=<remote> with the
// browse origin that `ocode serve --remote` runs on that host. The workspace
// tunnel forwards the same port number to this machine (see
// remote.StartTunnel), so the base is the local end of that tunnel
// (RemoteWorkspace.BrowseURL): a page on the host's `localhost` is then
// reached from the host, not from here.
//
// Admission matches the path-less remote proxy: the host must have a saved
// project. A failed connect or a remote without a browse origin is an error,
// never a fallback to this machine's own browse origin — that would dial
// localhost on the wrong machine.
func (s *Server) handleRemoteBrowseConfig(w http.ResponseWriter, r *http.Request, host string) {
	h := s.handler
	if h.remoteHosts == nil {
		writeError(w, http.StatusServiceUnavailable, "remote connections not available")
		return
	}
	project, ok := h.firstSavedProjectForHost(host)
	if !ok {
		writeError(w, http.StatusForbidden, "unknown host")
		return
	}
	ws, err := h.remoteHosts.workspaceForPort(host, project.Path, project.RemotePort)
	if err != nil {
		if errors.Is(err, errConnectInProgress) {
			// Not a failure: the connect is still running in the background. The
			// SPA retries a 503 (remote-connecting), never a 502 (remote-connect).
			w.Header().Set("Retry-After", "2")
			writeError(w, http.StatusServiceUnavailable, "remote connecting")
			return
		}
		log.Printf("remote browse config: connect host %s failed: %v", host, err)
		writeError(w, http.StatusBadGateway, fmt.Sprintf("remote connect failed: %v", err))
		return
	}
	tunnelBase := ws.BrowseURL()
	if tunnelBase == "" {
		log.Printf("remote browse config: host %s reports no browse origin (browse port 0)", host)
		writeError(w, http.StatusBadGateway, "remote server has no browse origin")
		return
	}
	// The browse proxy is served on the main server's second listener, and
	// the client must reach it the same way it reaches a local project's
	// browser: a tailnet phone gets the shared HTTPS URL, a loopback client
	// the same-site loopback one (browseProxyBaseURL). Fail loudly if the
	// listener is not up — never fall back to this machine's browse origin
	// for a remote host (the global rule).
	proxyBase := s.browseProxyBaseURL(r)
	if proxyBase == "" {
		writeError(w, http.StatusServiceUnavailable, "browse proxy listener not available")
		return
	}
	baseURL := proxyBase
	// stream_via_main: a remote tab is always Chrome (CDP). Its screencast rides
	// the MAIN origin's /api/browse/cdp/{key}?host=, which proxies to the host's
	// own ServeCDP through HandleRemoteProxy, never the separate browse listener.
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url":        baseURL,
		"remote_mode":     true,
		"stream_via_main": true,
	})
}

// handleRemoteBrowseCDP streams the Chrome-mode screencast of a remote host
// (/api/browse/cdp/{key}?host=<remote>). The grant and the page live on the
// host's browse server, so the socket is that host's own /api/browse/cdp/{key},
// reached through the same saved-host proxy as every other remote call (its
// admission, connect and 503-while-connecting rules, and the websocket token
// rewrite). The host parameter is removed first: the host's handler would
// otherwise read it as a remote request of its own.
func (s *Server) handleRemoteBrowseCDP(w http.ResponseWriter, r *http.Request, host string) {
	prepareRemoteCDPRequest(r, host)
	s.handler.HandleRemoteProxy(w, r)
}

// prepareRemoteCDPRequest rewrites a main-origin CDP request into the host's
// own /api/browse/cdp/<key> request. The host parameter is removed: the host's
// handler would otherwise read it as a remote request of its own. Split out so
// the rewrite is testable without a live remote workspace.
func prepareRemoteCDPRequest(r *http.Request, host string) {
	q := r.URL.Query()
	q.Del("host")
	r.URL.RawQuery = q.Encode()
	r.SetPathValue("host", host)
	r.SetPathValue("rest", "browse/cdp/"+r.PathValue("stateKey"))
}
