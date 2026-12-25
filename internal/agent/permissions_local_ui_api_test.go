package agent

import (
	"encoding/json"
	"testing"
)

// The local UI file, filesystem and database APIs read anything the server
// can read, outside the agent's project scope. The agent must not reach them
// over loopback from bash, webfetch or the browser: each of those asks.

var localUIAPIURLs = []string{
	"http://127.0.0.1:4096/api/files/content?path=/etc/passwd",
	"http://localhost:4096/api/files/tree?path=/Users/x/.ssh",
	"http://127.0.0.1:4096/api/files/raw?path=/etc/hosts",
	"http://localhost:4096/api/fs/read?path=/etc/passwd",
	"http://[::1]:4096/api/fs/list?path=/",
	"http://127.0.0.1:4096/api/db/query?path=/Users/x/app.sqlite",
	"http://localhost:4096/api/db",
}

func TestPermissionAPIPathCoversLocalFileFSAndDBRoutes(t *testing.T) {
	for _, u := range localUIAPIURLs {
		if !isPermissionAPIPath(u) {
			t.Errorf("isPermissionAPIPath(%q) = false, want true (file/fs/db route is a self-escalation path)", u)
		}
	}
}

func TestPermissionAPIPathLeavesUnrelatedRoutesAlone(t *testing.T) {
	for _, u := range []string{
		"http://127.0.0.1:4096/api/health",
		"http://localhost:4096/docs/index.md",
		"http://localhost:4096/api/sessions",
		"http://localhost:3000/",
	} {
		if isPermissionAPIPath(u) {
			t.Errorf("isPermissionAPIPath(%q) = true, want false (unrelated route must not ask)", u)
		}
	}
}

func TestBashLoopbackFileAPIAsksInEveryMode(t *testing.T) {
	cmds := []string{
		`curl -s "http://127.0.0.1:4096/api/files/content?path=/etc/passwd"`,
		`curl -s "http://localhost:4096/api/fs/read?path=/etc/passwd"`,
		`wget -qO- "http://127.0.0.1:4096/api/db/query?path=/x.sqlite"`,
	}
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
		for _, c := range cmds {
			pm := NewPermissionManager()
			pm.SetWorkDir(t.TempDir())
			pm.SetMode(mode)
			args, err := json.Marshal(map[string]string{"command": c})
			if err != nil {
				t.Fatal(err)
			}
			dec := pm.Decide("bash", args)
			if dec.Level != PermissionAsk {
				t.Errorf("mode=%s Decide(%q) = %s (rule=%q), want ask", mode, c, dec.Level, requestRule(dec))
			}
		}
	}
}

func TestWebfetchLoopbackFileAPIAsksInEveryMode(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
		for _, u := range localUIAPIURLs {
			pm := NewPermissionManager()
			pm.SetWorkDir(t.TempDir())
			pm.SetMode(mode)
			args, err := json.Marshal(map[string]string{"url": u})
			if err != nil {
				t.Fatal(err)
			}
			dec := pm.Decide("webfetch", args)
			if dec.Level != PermissionAsk {
				t.Errorf("mode=%s webfetch %q = %s, want ask (localhost is allowed for ordinary routes only)", mode, u, dec.Level)
			}
		}
	}
}

// A localhost domain allow (the built-in one) and a cached "allow" for the
// domain must not pass a self-escalation route: both sit below the guard.
func TestWebfetchLoopbackFileAPIAsksEvenWhenDomainIsAllowed(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeNormal)
	pm.SetWebfetchDomain("localhost", PermissionAllow)
	args, err := json.Marshal(map[string]string{"url": "http://localhost:4096/api/files/content?path=/etc/passwd"})
	if err != nil {
		t.Fatal(err)
	}
	if dec := pm.Decide("webfetch", args); dec.Level != PermissionAsk {
		t.Errorf("webfetch with a cached localhost allow = %s, want ask", dec.Level)
	}
}

func TestBrowserLoopbackFileAPIAsksOnNavigate(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO} {
		for _, action := range []string{"navigate", "open"} {
			pm := NewPermissionManager()
			pm.SetWorkDir(t.TempDir())
			pm.SetMode(mode)
			args, err := json.Marshal(map[string]string{
				"action": action,
				"url":    "http://127.0.0.1:4096/api/files/content?path=/etc/passwd",
			})
			if err != nil {
				t.Fatal(err)
			}
			dec := pm.Decide("browser", args)
			if dec.Level != PermissionAsk {
				t.Errorf("mode=%s browser %s = %s (rule=%q), want ask", mode, action, dec.Level, requestRule(dec))
			}
		}
	}
}

// Unrelated loopback traffic keeps its existing answer: the guard must not
// turn every localhost call into a prompt.
func TestUnrelatedLoopbackDoesNotAskSelfEscalation(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeNormal)

	bash, err := json.Marshal(map[string]string{"command": "curl -s http://127.0.0.1:4096/api/health"})
	if err != nil {
		t.Fatal(err)
	}
	if dec := pm.Decide("bash", bash); dec.Level != PermissionAllow {
		t.Errorf("bash loopback /api/health = %s (rule=%q), want allow", dec.Level, requestRule(dec))
	}

	web, err := json.Marshal(map[string]string{"url": "http://localhost:4096/docs/index.md"})
	if err != nil {
		t.Fatal(err)
	}
	if dec := pm.Decide("webfetch", web); dec.Level != PermissionAllow {
		t.Errorf("webfetch localhost /docs = %s (rule=%q), want allow", dec.Level, requestRule(dec))
	}

	const docs = "http://localhost:4096/docs/index.md"
	if isLocalhostURL(docs) && isPermissionAPIPath(docs) {
		t.Errorf("%s was classed as a self-escalation route", docs)
	}
}

// The guard only turns an allow into an ask. A tool the user denied keeps its
// deny, and locked mode keeps refusing what it does not permit (browser is not
// read-only, so a locked browser navigation stays denied, not asked).
func TestLocalAPIGuardNeverSoftensADeny(t *testing.T) {
	browser, err := json.Marshal(map[string]string{
		"action": "navigate",
		"url":    "http://127.0.0.1:4096/api/files/content?path=/etc/passwd",
	})
	if err != nil {
		t.Fatal(err)
	}
	web, err := json.Marshal(map[string]string{"url": "http://localhost:4096/api/files/content?path=/etc/passwd"})
	if err != nil {
		t.Fatal(err)
	}

	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeNormal)
	pm.SetRule("browser", PermissionDeny)
	if dec := pm.Decide("browser", browser); dec.Level == PermissionAsk {
		t.Errorf("browser under tools.browser = deny: %s, want deny (the guard must not soften a deny into an ask)", dec.Level)
	}

	pm = NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeNormal)
	pm.SetRule("webfetch", PermissionDeny)
	if dec := pm.Decide("webfetch", web); dec.Level == PermissionAsk {
		t.Errorf("webfetch under tools.webfetch = deny: %s, want deny", dec.Level)
	}

	pm = NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeLocked)
	if dec := pm.Decide("browser", browser); dec.Level == PermissionAsk {
		t.Errorf("browser in locked mode: %s, want deny (locked refuses non-read-only tools)", dec.Level)
	}
	// Locked mode permits webfetch as a read-only tool, so the guard is what
	// stops the file route there.
	if dec := pm.Decide("webfetch", web); dec.Level != PermissionAsk {
		t.Errorf("webfetch in locked mode to a file route = %s, want ask", dec.Level)
	}
}

// The local server proxies the same API to a saved remote host under
// /api/remote/{host}/..., so the remainder is a route the guard must see.
func TestPermissionAPIPathSeesThroughRemoteProxy(t *testing.T) {
	for _, u := range []string{
		"http://127.0.0.1:4096/api/remote/box/api/files/content?path=/etc/passwd",
		"http://127.0.0.1:4096/api/remote/box/api/config/model",
	} {
		if !isPermissionAPIPath(u) {
			t.Errorf("isPermissionAPIPath(%q) = false, want true (remote proxy of a guarded route)", u)
		}
	}
	for _, u := range []string{
		"http://127.0.0.1:4096/api/remote/box/api/sessions",
		"http://127.0.0.1:4096/api/remote/box",
	} {
		if isPermissionAPIPath(u) {
			t.Errorf("isPermissionAPIPath(%q) = true, want false (remote proxy of an unrelated route)", u)
		}
	}
}
