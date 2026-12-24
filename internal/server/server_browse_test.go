package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/u007/ocode/internal/browse"
)

func TestBrowseConfigEndpoint(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil) // no-auth loopback form
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "http://127.0.0.1:54321" {
		t.Fatalf("base_url = %q", body.BaseURL)
	}
}

// The advertised base reuses the loopback hostname the SPA was loaded from.
// Non-loopback hosts are left as-is.
func TestBrowseConfigEndpointReusesRequestLoopbackHost(t *testing.T) {
	cases := []struct{ reqHost, want string }{
		{"localhost:4096", "http://localhost:54321"},
		{"app.localhost:4096", "http://app.localhost:54321"},
		{"[::1]:4096", "http://[::1]:54321"},
		{"127.0.0.1:4096", "http://127.0.0.1:54321"},
		{"192.168.1.20:4096", "http://127.0.0.1:54321"}, // not loopback: leave as-is
	}
	for _, tc := range cases {
		s := New("127.0.0.1:0", "", "", nil)
		s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
		r := httptest.NewRequest("GET", "/api/browse/config", nil)
		r.Host = tc.reqHost
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		var body struct {
			BaseURL string `json:"base_url"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: decode: %v", tc.reqHost, err)
		}
		if body.BaseURL != tc.want {
			t.Errorf("Host %s: base_url = %q, want %q", tc.reqHost, body.BaseURL, tc.want)
		}
	}
}

// A `--remote` server must advertise remote_mode so the SPA's browser panel
// forces the reverse-proxy pipeline (local mode) for every host instead of
// chrome/CDP mode — the remote workspace has no Chrome and browsing must
// egress from the remote host.
func TestBrowseConfigEndpointRemoteModeFlag(t *testing.T) {
	s := New("127.0.0.1:0", "", "secret-token", nil)
	s.SetRemoteMode(true)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d body %q", w.Code, w.Body.String())
	}
	var body struct {
		RemoteMode bool `json:"remote_mode"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.RemoteMode {
		t.Fatal("remote_mode = false, want true for a --remote server")
	}
}

// TestBrowseGrantEndpointRoundTrip proves the main server mints grants on the
// browse server it was wired with. A grant is redeemed only by the websocket
// GET /b/{stateKey}/__cdp?__grant=..., which requires the Origin header to equal
// the SPA origin recorded at mint (requestOrigin of the grant POST, i.e. its
// Origin header). Grants are one-time: a second dial with the same grant is
// refused with 401.
func TestBrowseGrantEndpointRoundTrip(t *testing.T) {
	const spaOrigin = "http://localhost:4096"
	bs := browse.New("apitoken", nil)
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:9999", bs)

	r := httptest.NewRequest("POST", "/api/browse/grant",
		strings.NewReader(`{"state_key":"tab:abc"}`))
	r.Header.Set("Origin", spaOrigin)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("grant: got %d want 200", w.Code)
	}
	var resp struct {
		Grant string `json:"grant"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode grant: %v", err)
	}
	if resp.Grant == "" {
		t.Fatal("empty grant")
	}

	ts := httptest.NewServer(bs.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") +
		"/b/tab:abc/__cdp?__grant=" + url.QueryEscape(resp.Grant)
	hdr := http.Header{"Origin": []string{spaOrigin}}

	conn, nav, err := (&websocket.Dialer{}).Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("grant redeem over websocket: dial: %v", err)
	}
	if nav == nil || nav.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("grant redeem over websocket: status %v want 101", nav)
	}
	conn.Close()

	_, again, err := (&websocket.Dialer{}).Dial(wsURL, hdr)
	if err == nil {
		t.Fatal("second dial with a used grant succeeded, want refused")
	}
	if again == nil || again.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second dial with a used grant: resp %v want 401", again)
	}
}

func TestBrowseGrantRejectsEmptyStateKey(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:9999", browse.New("", nil))
	r := httptest.NewRequest("POST", "/api/browse/grant", strings.NewReader(`{"state_key":""}`))
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty state_key: got %d want 400", w.Code)
	}
}

func TestBrowseGrantRejectsBadJSON(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:9999", browse.New("", nil))
	r := httptest.NewRequest("POST", "/api/browse/grant", strings.NewReader(`{oops`))
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON: got %d want 400", w.Code)
	}
}

// The upload endpoint stores chooser files under a per-stateKey temp dir and
// hands them to the browse server. Without Chrome mode configured that
// hand-off fails (502) but the files are already on disk; revoke removes
// them.
func TestBrowseUploadEndpointSavesFilesAndRevokeCleans(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("state_key", "tab:up1")
	for _, name := range []string{"a.txt", "../../evil.txt"} {
		fw, _ := mw.CreateFormFile("files", name)
		_, _ = fw.Write([]byte("hello " + name))
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/api/browse/upload", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s (want 502: chrome mode not configured)", w.Code, w.Body.String())
	}
	dir := browseUploadDir("tab:up1")
	for _, name := range []string{"a.txt", "evil.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected saved file %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "..", "evil.txt")); err == nil {
		t.Error("path traversal: file written outside upload dir")
	}

	// Missing state_key → 400.
	var buf2 bytes.Buffer
	mw2 := multipart.NewWriter(&buf2)
	fw, _ := mw2.CreateFormFile("files", "x")
	_, _ = fw.Write([]byte("x"))
	_ = mw2.Close()
	r2 := httptest.NewRequest("POST", "/api/browse/upload", &buf2)
	r2.Header.Set("Content-Type", mw2.FormDataContentType())
	w2 := httptest.NewRecorder()
	s.mux.ServeHTTP(w2, r2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("missing state_key: status = %d", w2.Code)
	}

	// Revoke removes the upload dir.
	r3 := httptest.NewRequest("POST", "/api/browse/revoke", strings.NewReader(`{"state_key":"tab:up1"}`))
	w3 := httptest.NewRecorder()
	s.mux.ServeHTTP(w3, r3)
	if w3.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d", w3.Code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("upload dir still present after revoke: %v", err)
	}
}

// TestBrowseConfigLoopbackHostUsesSameSiteOrigin proves that when the SPA is
// loaded from a loopback host (desktop webview / local browser), the browse
// origin shares that host so the SameSite=Lax cookie stays first-party.
// Non-loopback hosts keep the tailnet URL (when available).
func TestBrowseConfigLoopbackHostUsesSameSiteOrigin(t *testing.T) {
	cases := []struct {
		reqHost string
		want    string
	}{
		{"localhost:4096", "http://localhost:64435"},
		{"127.0.0.1:4096", "http://127.0.0.1:64435"},
		{"[::1]:4096", "http://[::1]:64435"},
	}
	for _, tc := range cases {
		// A local desktop client: loopback peer, no proxy headers.
		body := browseConfigBaseURL(t, "127.0.0.1:5555", tc.reqHost, nil, "")
		if body != tc.want {
			t.Errorf("Host %s: base_url = %q, want %q", tc.reqHost, body, tc.want)
		}
	}
}

// browseConfigBaseURL serves GET /api/browse/config on a server whose browse
// proxy listens on 64435, with the tailnet URL tailnetURL reported as running
// (empty means tailscale is not running), and returns the base_url.
func browseConfigBaseURL(t *testing.T, remoteAddr, reqHost string, headers map[string]string, tailnetURL string) string {
	t.Helper()
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.shutdownMu.Lock()
	s.browseProxyPort = 64435
	s.shutdownMu.Unlock()
	if tailnetURL != "" {
		s.handler.tailscaleShareSnapshot = func() tailscaleShareStatus {
			return tailscaleShareStatus{Running: true, Available: true, URL: tailnetURL, BrowseURL: tailnetURL}
		}
	}
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.RemoteAddr = remoteAddr
	r.Host = reqHost
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode browse config (Host %s, peer %s): %v", reqHost, remoteAddr, err)
	}
	return body.BaseURL
}

// TestBrowseConfigDecidesByPeerNotHost pins the review fix: Host is
// client-supplied, so a proxied or remote request that presents a loopback Host
// must NOT get the localhost origin. The tailnet URL is served instead when
// tailscale is running. A genuine local client keeps the same-site origin even
// when tailscale is running.
func TestBrowseConfigDecidesByPeerNotHost(t *testing.T) {
	const tailnet = "https://host.ts.net:8443/browse"
	const local = "http://localhost:64435"
	cases := []struct {
		name       string
		remoteAddr string
		reqHost    string
		headers    map[string]string
		want       string
	}{
		{
			name:       "local desktop client keeps same-site origin",
			remoteAddr: "127.0.0.1:5555", reqHost: "localhost:4096",
			want: local,
		},
		{
			name:       "tailscale serve proxy to loopback with loopback Host gets tailnet URL",
			remoteAddr: "127.0.0.1:5555", reqHost: "localhost:4096",
			headers: map[string]string{"Tailscale-User-Login": "james@example.com"},
			want:    tailnet,
		},
		{
			name:       "X-Forwarded-For from a loopback proxy gets tailnet URL",
			remoteAddr: "127.0.0.1:5555", reqHost: "localhost:4096",
			headers: map[string]string{"X-Forwarded-For": "100.64.0.9"},
			want:    tailnet,
		},
		{
			name:       "X-Forwarded-Host alone counts as proxied",
			remoteAddr: "[::1]:5555", reqHost: "localhost:4096",
			headers: map[string]string{"X-Forwarded-Host": "host.ts.net"},
			want:    tailnet,
		},
		{
			name:       "spoofed loopback Host from a remote peer gets tailnet URL",
			remoteAddr: "100.64.0.9:44321", reqHost: "localhost:4096",
			want: tailnet,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := browseConfigBaseURL(t, tc.remoteAddr, tc.reqHost, tc.headers, tailnet)
			if got != tc.want {
				t.Fatalf("base_url = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBrowseConfigEndpoint_HTS_WhenTLS verifies that when the browse listener
// serves TLS (localTLS set) and the request arrives over a real TLS connection
// (r.TLS set), the advertised base URL uses https://.
func TestBrowseConfigEndpoint_HTS_WhenTLS(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.browseProxyPort = 54321
	s.localTLS = &LocalCert{}
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Host = "localhost:4096"
	r.TLS = &tls.ConnectionState{}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "https://localhost:54321" {
		t.Fatalf("base_url = %q, want https://localhost:54321", body.BaseURL)
	}
}

// TestBrowseConfigEndpoint_HTS_WhenForwardedProtoViaProxy verifies that when the
// browse listener serves TLS (localTLS set) and the request comes through a
// reverse proxy (requestViaProxy true) with X-Forwarded-Proto: https, the
// advertised base URL uses https://.
func TestBrowseConfigEndpoint_HTS_WhenForwardedProtoViaProxy(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.browseProxyPort = 54321
	s.localTLS = &LocalCert{}
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Host = "localhost:4096"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "https://localhost:54321" {
		t.Fatalf("base_url = %q, want https://localhost:54321", body.BaseURL)
	}
}

// TestBrowseConfigEndpoint_HTTP_WithoutTLS verifies that without TLS or a
// proxied X-Forwarded-Proto, the advertised base URL uses http://.
func TestBrowseConfigEndpoint_HTTP_WithoutTLS(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.browseProxyPort = 54321
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Host = "localhost:4096"
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "http://localhost:54321" {
		t.Fatalf("base_url = %q, want http://localhost:54321", body.BaseURL)
	}
}

// TestBrowseConfigEndpoint_HTTP_SpoofedForwardedProtoNoTLSListener verifies
// that X-Forwarded-Proto: https on a proxied request still yields http:// when
// the browse listener has no TLS. Without localTLS the listener is plain HTTP,
// so https must never be advertised, whatever the headers claim.
func TestBrowseConfigEndpoint_HTTP_SpoofedForwardedProtoNoTLSListener(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.browseProxyPort = 54321
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Host = "localhost:4096"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "http://localhost:54321" {
		t.Fatalf("base_url = %q, want http://localhost:54321 (no TLS listener)", body.BaseURL)
	}
}

// TestBrowseConfigEndpoint_HTTP_TLSListenerPlainRequest verifies that a listener
// which serves TLS still advertises http:// for a plain request with no proxy
// headers: the sniff listener accepts plain HTTP too, so https is only chosen
// for a real TLS connection or a proxied X-Forwarded-Proto.
func TestBrowseConfigEndpoint_HTTP_TLSListenerPlainRequest(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	s.browseProxyPort = 54321
	s.localTLS = &LocalCert{}
	r := httptest.NewRequest("GET", "/api/browse/config", nil)
	r.Host = "localhost:4096"
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var body struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BaseURL != "http://localhost:54321" {
		t.Fatalf("base_url = %q, want http://localhost:54321", body.BaseURL)
	}
}

// A client that is not on this machine (a phone behind tailscale serve arrives
// from loopback WITH forwarding headers) must be told to stream Chrome over the
// main origin; the desktop webview / local browser must not.
func TestBrowseConfigStreamViaMain(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		host       string
		headers    map[string]string
		want       bool
	}{
		{"local browser", "127.0.0.1:50000", "localhost:4096", nil, false},
		{"tailscale-proxied phone", "127.0.0.1:50000", "box.tail1.ts.net", map[string]string{"X-Forwarded-For": "100.72.233.102"}, true},
		{"lan peer", "192.168.1.9:50000", "192.168.1.20:4096", nil, true},
	}
	for _, tc := range cases {
		s := New("127.0.0.1:0", "", "", nil)
		s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
		r := httptest.NewRequest("GET", "/api/browse/config", nil)
		r.RemoteAddr = tc.remoteAddr
		r.Host = tc.host
		for k, v := range tc.headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		var body struct {
			StreamViaMain bool `json:"stream_via_main"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: decode: %v", tc.name, err)
		}
		if body.StreamViaMain != tc.want {
			t.Errorf("%s: stream_via_main = %v, want %v", tc.name, body.StreamViaMain, tc.want)
		}
	}
}

// The main-origin CDP socket must sit behind the main server's auth AND keep
// the browse server's own checks (grant + SPA-origin match).
func TestBrowseCDPRouteAuthAndOrigin(t *testing.T) {
	s := New("127.0.0.1:0", "", "secret-token", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))

	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/browse/cdp/tab:x?__grant=g", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", w.Code)
	}

	grant := s.browse.MintGrant("tab:x", "https://spa.example")
	r := httptest.NewRequest("GET", "/api/browse/cdp/tab:x?__grant="+grant, nil)
	r.Header.Set("Authorization", "Bearer secret-token")
	r.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "origin mismatch") {
		t.Fatalf("wrong origin: got %d %q, want 403 origin mismatch", w.Code, w.Body.String())
	}
}

// Without a browse origin (the browser panel failed to start) the CDP socket
// must answer 503, not dereference a nil browse server.
func TestBrowseCDPWithoutBrowseOriginReturns503(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	r := httptest.NewRequest("GET", "/api/browse/cdp/key1?__grant=g", nil)
	w := httptest.NewRecorder()
	s.handleBrowseCDP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", w.Code)
	}
}

// The main-origin route must complete a real websocket handshake and echo the
// offered ocode.bearer.<token> subprotocol. Dropping terminalUpgradeRespHeader
// from the route leaves every other test green while a browser handshake fails.
func TestBrowseCDPRouteEchoesBearerSubprotocol(t *testing.T) {
	s := New("127.0.0.1:0", "", "secret-token", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	ts := httptest.NewServer(s.mux)
	defer ts.Close()

	grant := s.browse.MintGrant("tab:x", "https://spa.example")
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") +
		"/api/browse/cdp/tab:x?__grant=" + url.QueryEscape(grant) + "&token=secret-token"
	dialer := websocket.Dialer{Subprotocols: []string{"ocode.bearer.secret-token"}}
	conn, resp, err := dialer.Dial(wsURL, http.Header{"Origin": []string{"https://spa.example"}})
	if err != nil {
		t.Fatalf("dial: %v (resp %+v)", err, resp)
	}
	defer conn.Close()
	if resp == nil {
		t.Fatal("no handshake response")
	}
	if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "ocode.bearer.secret-token" {
		t.Fatalf("selected subprotocol = %q, want ocode.bearer.secret-token", got)
	}
}

// A client that offers no subprotocol must still complete the handshake: an
// echoed empty Sec-WebSocket-Protocol header would fail the browser.
func TestBrowseCDPRouteWithoutSubprotocol(t *testing.T) {
	s := New("127.0.0.1:0", "", "secret-token", nil)
	s.EnableBrowse("http://127.0.0.1:54321", browse.New("", nil))
	ts := httptest.NewServer(s.mux)
	defer ts.Close()

	grant := s.browse.MintGrant("tab:x", "https://spa.example")
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") +
		"/api/browse/cdp/tab:x?__grant=" + url.QueryEscape(grant) + "&token=secret-token"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://spa.example"}})
	if err != nil {
		t.Fatalf("dial: %v (resp %+v)", err, resp)
	}
	defer conn.Close()
	if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "" {
		t.Fatalf("selected subprotocol = %q, want none", got)
	}
}
