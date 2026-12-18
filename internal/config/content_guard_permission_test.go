package config

import (
	"reflect"
	"testing"
)

// TestSaveOcodePermissionsPreservesContentGuardAndAllowedHosts pins that a stale
// PermissionConfig snapshot without the newer lists does not erase them from disk.
func TestSaveOcodePermissionsPreservesContentGuardAndAllowedHosts(t *testing.T) {
	tmpHome := t.TempDir()
	setHomeTree(t, tmpHome)
	chdirTempForConfigTest(t)

	off := false
	if err := SaveOcodeContentGuardPermission(&PermissionContentGuardConfig{
		BrowserEnabled: &off,
		AllowedURLs:    []string{"trusted.test/docs"},
	}); err != nil {
		t.Fatalf("save content guard: %v", err)
	}
	if err := SaveOcodeAllowedHosts([]string{"api.test"}); err != nil {
		t.Fatalf("save allowed hosts: %v", err)
	}
	if err := SaveOcodePermissions(PermissionConfig{Mode: "normal"}); err != nil {
		t.Fatalf("SaveOcodePermissions: %v", err)
	}

	var cfg Config
	if err := LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("load: %v", err)
	}
	cg := cfg.Ocode.Permissions.ContentGuard
	if cg == nil || cg.BrowserGuardEnabled() || !reflect.DeepEqual(cg.AllowedURLs, []string{"trusted.test/docs"}) {
		t.Fatalf("stale SaveOcodePermissions erased content_guard: %#v", cg)
	}
	if got := cfg.Ocode.Permissions.AllowedHosts; !reflect.DeepEqual(got, []string{"api.test"}) {
		t.Fatalf("stale SaveOcodePermissions erased allowed_hosts: %#v", got)
	}
}

// TestPermissionContentGuardRoundTrip proves permissions.content_guard survives a
// save/load cycle, normalises allowed URLs, preserves browser_enabled=false, and
// that an absent block still reports the browser guard enabled.
func TestPermissionContentGuardRoundTrip(t *testing.T) {
	tmpHome := t.TempDir()
	setHomeTree(t, tmpHome)
	chdirTempForConfigTest(t)

	off := false
	if err := SaveOcodeContentGuardPermission(&PermissionContentGuardConfig{
		BrowserEnabled: &off,
		AllowedURLs:    []string{"  API.example.com ", "Example.COM/Docs/Guide", "api.example.com", ""},
	}); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	var cfg Config
	if err := LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("load failed: %v", err)
	}
	cg := cfg.Ocode.Permissions.ContentGuard
	if cg == nil {
		t.Fatal("content_guard did not survive load")
	}
	want := []string{"api.example.com", "example.com/Docs/Guide"}
	if !reflect.DeepEqual(cg.AllowedURLs, want) {
		t.Fatalf("allowed_urls round trip: got %#v want %#v", cg.AllowedURLs, want)
	}
	if cg.BrowserGuardEnabled() {
		t.Fatal("browser_enabled=false did not survive load")
	}

	if err := SaveOcodeContentGuardPermission(nil); err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	var cleared Config
	if err := LoadOcodeConfig(&cleared); err != nil {
		t.Fatalf("load after clear failed: %v", err)
	}
	cg = cleared.Ocode.Permissions.ContentGuard
	if cg != nil {
		t.Fatalf("clear did not remove content_guard: %#v", cg)
	}
	if !cg.BrowserGuardEnabled() {
		t.Fatal("absent content_guard must default browser_enabled to true")
	}
	if got := cg.Clone(); got != nil {
		t.Fatalf("nil clone = %#v, want nil", got)
	}
}
