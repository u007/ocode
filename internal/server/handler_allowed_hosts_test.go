package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
)

func putAllowedHosts(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-hosts", strings.NewReader(body))
	h.HandleSetAllowedHostsConfig(w, r)
	return w
}

func getAllowedHosts(t *testing.T, h *Handler) []string {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/ocode/permissions-hosts", nil)
	h.HandleGetAllowedHostsConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("GET body %q: %v", w.Body.String(), err)
	}
	return resp.Hosts
}

// TestHandleAllowedHostsPutThenGetRoundTrips pins that the PUT replies and the
// GET returns the same normalised, de-duplicated, sorted list, and that the
// list reaches the config file on disk.
func TestHandleAllowedHostsPutThenGetRoundTrips(t *testing.T) {
	h := testConfigHandler(t)

	w := putAllowedHosts(t, h, `{"hosts":["App.Example.com","*.Example.org","app.example.com","https://docs.site:8443/guide"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	// The URL keeps its path prefix, so it is "docs.site/guide", not the bare host.
	want := []string{"*.example.org", "app.example.com", "docs.site/guide"}
	var reply struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatalf("PUT body %q: %v", w.Body.String(), err)
	}
	if !reflect.DeepEqual(reply.Hosts, want) {
		t.Fatalf("PUT reply hosts = %#v, want %#v", reply.Hosts, want)
	}
	if got := getAllowedHosts(t, h); !reflect.DeepEqual(got, want) {
		t.Fatalf("GET hosts = %#v, want %#v", got, want)
	}

	var cfg config.Config
	if err := config.LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Ocode.Permissions.AllowedHosts; !reflect.DeepEqual(got, want) {
		t.Fatalf("on-disk allowed_hosts = %#v, want %#v", got, want)
	}

	w = putAllowedHosts(t, h, `{"hosts":[]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body=%s", w.Code, w.Body.String())
	}
	if got := getAllowedHosts(t, h); len(got) != 0 {
		t.Fatalf("empty PUT did not clear the list: %#v", got)
	}
}

// TestHandleAllowedHostsRejectsInvalidEntry pins that an entry which normalises
// to nothing is a 400 that names the entry, and that nothing is saved.
func TestHandleAllowedHostsRejectsInvalidEntry(t *testing.T) {
	h := testConfigHandler(t)
	if w := putAllowedHosts(t, h, `{"hosts":["keep.example.com"]}`); w.Code != http.StatusOK {
		t.Fatalf("seed status = %d, body=%s", w.Code, w.Body.String())
	}

	for _, bad := range []string{"*", "https://", "*.*.example.com"} {
		body, _ := json.Marshal(map[string]any{"hosts": []string{"ok.example.com", bad}})
		w := putAllowedHosts(t, h, string(body))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("entry %q: status = %d, want 400, body=%s", bad, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), bad) {
			t.Fatalf("entry %q: 400 body does not name it: %s", bad, w.Body.String())
		}
	}

	if got := getAllowedHosts(t, h); !reflect.DeepEqual(got, []string{"keep.example.com"}) {
		t.Fatalf("rejected PUT changed the saved list: %#v", got)
	}
}

// TestHandleAllowedHostsKeepsURLPathCase pins that a URL prefix is saved and
// returned as its normalised form: scheme, query and trailing slash dropped, the
// host lower-cased, and the path case kept.
func TestHandleAllowedHostsKeepsURLPathCase(t *testing.T) {
	h := testConfigHandler(t)
	if w := putAllowedHosts(t, h, `{"hosts":["https://Example.com/Docs/"]}`); w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	if got, want := getAllowedHosts(t, h), []string{"example.com/Docs"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("saved allowed hosts = %#v, want %#v", got, want)
	}
}

func TestHandleAllowedHostsRejectsMalformedBody(t *testing.T) {
	h := testConfigHandler(t)
	if w := putAllowedHosts(t, h, `{`); w.Code != http.StatusBadRequest {
		t.Fatalf("malformed body status = %d, want 400", w.Code)
	}
}

// TestHandleAllowedHostsPushesToLiveAgents pins that a saved list takes effect
// on an already-open chat's permission manager, with no rebuild.
func TestHandleAllowedHostsPushesToLiveAgents(t *testing.T) {
	h := testConfigHandler(t)

	live := agent.NewAgent(nil, nil, &config.Config{}, nil)
	h.mu.Lock()
	h.agents["ses_live"] = &agentSession{agent: live}
	h.mu.Unlock()
	if live.Permissions().HostAllowed("live.example.com") {
		t.Fatal("precondition: live agent already allows the host")
	}

	if w := putAllowedHosts(t, h, `{"hosts":["*.example.com"]}`); w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	pm := live.Permissions()
	if !pm.HostAllowed("live.example.com") {
		t.Fatalf("live agent did not receive the list: %#v", pm.AllowedHosts())
	}
	if pm.HostAllowed("example.com") {
		t.Fatal("wildcard entry must not cover the apex")
	}
}

func putContentGuardPermission(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/config/ocode/permissions-content-guard", strings.NewReader(body))
	h.HandleSetContentGuardPermissionConfig(w, r)
	return w
}

func getContentGuardPermission(t *testing.T, h *Handler) (urls []string, enabled bool) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/config/ocode/permissions-content-guard", nil)
	h.HandleGetContentGuardPermissionConfig(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		AllowedURLs    []string `json:"allowed_urls"`
		BrowserEnabled bool     `json:"browser_enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("GET body %q: %v", w.Body.String(), err)
	}
	return resp.AllowedURLs, resp.BrowserEnabled
}

// TestHandleContentGuardPermissionRoundTrips pins that the GET defaults to
// browser_enabled=true, the PUT normalises and persists allowed URLs plus the
// toggle, and the GET returns the saved values.
func TestHandleContentGuardPermissionRoundTrips(t *testing.T) {
	h := testConfigHandler(t)

	urls, enabled := getContentGuardPermission(t, h)
	if len(urls) != 0 || !enabled {
		t.Fatalf("initial content guard = (%#v, %v), want ([], true)", urls, enabled)
	}

	w := putContentGuardPermission(t, h, `{"allowed_urls":["App.Example.com","https://docs.site:8443/guide","app.example.com"],"browser_enabled":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	want := []string{"app.example.com", "docs.site/guide"}
	var reply struct {
		AllowedURLs    []string `json:"allowed_urls"`
		BrowserEnabled bool     `json:"browser_enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatalf("PUT body %q: %v", w.Body.String(), err)
	}
	if !reflect.DeepEqual(reply.AllowedURLs, want) || reply.BrowserEnabled {
		t.Fatalf("PUT reply = (%#v, %v), want (%#v, false)", reply.AllowedURLs, reply.BrowserEnabled, want)
	}
	if gotURLs, gotEnabled := getContentGuardPermission(t, h); !reflect.DeepEqual(gotURLs, want) || gotEnabled {
		t.Fatalf("GET = (%#v, %v), want (%#v, false)", gotURLs, gotEnabled, want)
	}

	var cfg config.Config
	if err := config.LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("load: %v", err)
	}
	cg := cfg.Ocode.Permissions.ContentGuard
	if cg == nil || !reflect.DeepEqual(cg.AllowedURLs, want) || cg.BrowserGuardEnabled() {
		t.Fatalf("on-disk content_guard = %#v, want allowed_urls=%#v browser_enabled=false", cg, want)
	}

	w = putContentGuardPermission(t, h, `{"allowed_urls":[],"browser_enabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body=%s", w.Code, w.Body.String())
	}
	if gotURLs, gotEnabled := getContentGuardPermission(t, h); len(gotURLs) != 0 || !gotEnabled {
		t.Fatalf("cleared GET = (%#v, %v), want ([], true)", gotURLs, gotEnabled)
	}
}

// TestHandleContentGuardPermissionRejectsInvalidEntry pins that an invalid URL
// entry is a 400 naming the entry and changes nothing.
func TestHandleContentGuardPermissionRejectsInvalidEntry(t *testing.T) {
	h := testConfigHandler(t)
	if w := putContentGuardPermission(t, h, `{"allowed_urls":["keep.example.com"],"browser_enabled":true}`); w.Code != http.StatusOK {
		t.Fatalf("seed status = %d, body=%s", w.Code, w.Body.String())
	}
	for _, bad := range []string{"*", "https://", "*.*.example.com"} {
		body, _ := json.Marshal(map[string]any{"allowed_urls": []string{"ok.example.com", bad}, "browser_enabled": false})
		w := putContentGuardPermission(t, h, string(body))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("entry %q: status = %d, want 400, body=%s", bad, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), bad) {
			t.Fatalf("entry %q: 400 body does not name it: %s", bad, w.Body.String())
		}
	}
	got, enabled := getContentGuardPermission(t, h)
	if !reflect.DeepEqual(got, []string{"keep.example.com"}) || !enabled {
		t.Fatalf("rejected PUT changed saved settings: %#v enabled=%v", got, enabled)
	}
}

// TestHandleContentGuardPermissionPushesToLiveAgents pins that a saved URL list
// and toggle take effect on an already-open chat with no rebuild.
func TestHandleContentGuardPermissionPushesToLiveAgents(t *testing.T) {
	h := testConfigHandler(t)

	live := agent.NewAgent(nil, nil, &config.Config{}, nil)
	h.mu.Lock()
	h.agents["ses_live"] = &agentSession{agent: live}
	h.mu.Unlock()
	pm := live.Permissions()
	if !pm.ContentGuardBrowserEnabled() || pm.ContentGuardURLAllowed("https://live.example.com/x") {
		t.Fatal("precondition: live agent does not start with browser guard on and empty allowlist")
	}

	if w := putContentGuardPermission(t, h, `{"allowed_urls":["live.example.com"],"browser_enabled":false}`); w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", w.Code, w.Body.String())
	}
	if pm.ContentGuardBrowserEnabled() {
		t.Fatal("live agent did not receive browser_enabled=false")
	}
	if !pm.ContentGuardURLAllowed("https://live.example.com/x") {
		t.Fatalf("live agent did not receive the allowlist: %#v", pm.ContentGuardAllowedURLs())
	}
	if pm.URLAllowed("https://live.example.com/x") {
		t.Fatal("content guard allowlist must not widen PermissionManager.URLAllowed")
	}

	if w := putContentGuardPermission(t, h, `{"allowed_urls":[],"browser_enabled":true}`); w.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body=%s", w.Code, w.Body.String())
	}
	if !pm.ContentGuardBrowserEnabled() || pm.ContentGuardURLAllowed("https://live.example.com/x") {
		t.Fatal("live agent did not receive the restored browser guard settings")
	}
}

// TestHandleContentGuardPermissionRequiresToggle pins that a PUT omitting
// browser_enabled is rejected instead of silently disabling the guard.
func TestHandleContentGuardPermissionRequiresToggle(t *testing.T) {
	h := testConfigHandler(t)
	if w := putContentGuardPermission(t, h, `{"allowed_urls":["keep.example.com"],"browser_enabled":true}`); w.Code != http.StatusOK {
		t.Fatalf("seed status = %d, body=%s", w.Code, w.Body.String())
	}
	w := putContentGuardPermission(t, h, `{"allowed_urls":["other.example.com"]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing browser_enabled status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "browser_enabled") {
		t.Fatalf("400 body does not name browser_enabled: %s", w.Body.String())
	}
	if got, enabled := getContentGuardPermission(t, h); !reflect.DeepEqual(got, []string{"keep.example.com"}) || !enabled {
		t.Fatalf("rejected PUT changed saved settings: %#v enabled=%v", got, enabled)
	}
}
