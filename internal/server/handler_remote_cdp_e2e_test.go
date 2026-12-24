package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/u007/ocode/internal/browse"
	"github.com/u007/ocode/internal/remote"
)

// TestRemoteCDPSocketKeepsSPAOriginThroughProxy drives a remote tab's screencast
// the way the SPA does now: POST the grant through /api/remote/{host}/api/browse/grant,
// then dial the MAIN origin's /api/browse/cdp/{key}?host=<remote> with the SPA's
// Origin. The host's ServeCDP compares that Origin with the one recorded at grant
// mint, so the proxy must forward the Origin header unchanged on both legs.
//
// The host is a real browse server with no Chrome manager, so a request that gets
// past grant, origin and upgrade is answered with the "chrome not found" error
// frame. Any refusal earlier on the path is a 401/403 instead.
func TestRemoteCDPSocketKeepsSPAOriginThroughProxy(t *testing.T) {
	const stateKey = "tab:cdp-e2e"

	hostBrowse := browse.New(remoteTabToken, nil)
	t.Cleanup(func() { _ = hostBrowse.Close(context.Background()) })

	authorized := func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer "+remoteTabToken
	}
	api := http.NewServeMux()
	api.HandleFunc("POST /api/browse/grant", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			StateKey string `json:"state_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Recorded exactly as the host's grant handler records it.
		writeJSON(w, http.StatusOK, map[string]string{"grant": hostBrowse.MintGrant(req.StateKey, requestOrigin(r))})
	})
	api.HandleFunc("GET /api/browse/cdp/{stateKey}", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// The local side removes host=; the host's own handler must never see it.
		if r.URL.Query().Has("host") {
			http.Error(w, "host parameter leaked to the remote", http.StatusBadRequest)
			return
		}
		hostBrowse.ServeCDP(w, r, nil)
	})
	upstream := httptest.NewServer(api)
	t.Cleanup(upstream.Close)

	ws := &fakeTestWorkspace{apiURL: upstream.URL, token: remoteTabToken, state: remote.ServeState{BrowsePort: 1}}
	h := newTestProxyHandler(t, remoteTabHost, "/home/user/project", ws)
	connectTestHost(t, h, remoteTabHost, "/home/user/project")
	s := &Server{handler: h, rl: newRateLimiter()}

	local := http.NewServeMux()
	local.HandleFunc("POST /api/remote/{host}/api/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		s.handler.HandleRemoteProxy(w, r)
	})
	local.HandleFunc("GET /api/browse/cdp/{stateKey}", s.handleBrowseCDP)
	front := httptest.NewServer(local)
	t.Cleanup(front.Close)

	mint := func(t *testing.T) string {
		t.Helper()
		body := []byte(`{"state_key":"` + stateKey + `"}`)
		req, err := http.NewRequest(http.MethodPost, front.URL+"/api/remote/"+remoteTabHost+"/api/browse/grant", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", remoteTabSPAOrigin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("grant: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("grant status = %d, want 200", resp.StatusCode)
		}
		var out struct {
			Grant string `json:"grant"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Grant == "" {
			t.Fatalf("grant reply: %v %+v", err, out)
		}
		return out.Grant
	}
	dialURL := func(grant string) string {
		q := url.Values{"__grant": {grant}, "host": {remoteTabHost}}
		return "ws" + strings.TrimPrefix(front.URL, "http") + "/api/browse/cdp/" + stateKey + "?" + q.Encode()
	}

	t.Run("matching SPA origin upgrades and reaches the host's socket", func(t *testing.T) {
		conn, resp, err := websocket.DefaultDialer.Dial(dialURL(mint(t)), http.Header{"Origin": {remoteTabSPAOrigin}})
		if err != nil {
			t.Fatalf("dial: %v (resp %v)", err, resp)
		}
		defer conn.Close()
		if resp.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("handshake status = %d, want 101", resp.StatusCode)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var frame struct {
			T       string `json:"t"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(msg, &frame); err != nil {
			t.Fatalf("frame %q: %v", msg, err)
		}
		// No Chrome on this host: the host's own socket answered, which proves the
		// grant, the Origin check and the upgrade all passed on the host.
		if frame.T != "error" || !strings.Contains(frame.Message, "chrome not found") {
			t.Fatalf("frame = %+v, want the host's chrome-not-found error", frame)
		}
	})

	t.Run("a different Origin is refused by the host", func(t *testing.T) {
		_, resp, err := websocket.DefaultDialer.Dial(dialURL(mint(t)), http.Header{"Origin": {"https://evil.example"}})
		if err == nil {
			t.Fatal("dial with a foreign Origin succeeded, want refusal")
		}
		if resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("status = %v (err %v), want 403 from the host's origin check", resp, err)
		}
	})
}
