package cdp

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"name":"t","manifest_version":3,"version":"1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChromeArgsFor_Extension(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir)
	args := chromeArgsFor(t.TempDir(), dir, true, false)
	// The extension is loaded post-handshake via Extensions.loadUnpacked
	// (enableInIncognito), so the args must carry the unsafe-debugging flag
	// that call needs — and neither --load-extension (content scripts would
	// never run in created contexts) nor --disable-extensions.
	if !slices.Contains(args, "--enable-unsafe-extension-debugging") {
		t.Fatalf("args missing --enable-unsafe-extension-debugging: %v", args)
	}
	for _, a := range args {
		if strings.HasPrefix(a, "--load-extension") {
			t.Fatalf("args must not contain --load-extension (loaded via CDP): %v", args)
		}
	}
	if slices.Contains(args, "--disable-extensions") {
		t.Fatalf("args must not contain --disable-extensions when extension loads: %v", args)
	}
}

func TestChromeArgsFor_Default(t *testing.T) {
	for _, ext := range []string{"", t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		args := chromeArgsFor(t.TempDir(), ext, true, false)
		if !slices.Contains(args, "--disable-extensions") {
			t.Fatalf("ext %q: args missing --disable-extensions: %v", ext, args)
		}
		if slices.Contains(args, "--enable-unsafe-extension-debugging") {
			t.Fatalf("ext %q: args must not enable unsafe extension debugging without an extension: %v", ext, args)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "--load-extension") {
				t.Fatalf("ext %q: unexpected load-extension flag: %v", ext, args)
			}
		}
	}
}

func TestHasExtensionDir(t *testing.T) {
	dir := t.TempDir()
	if hasExtensionDir(dir) {
		t.Fatal("empty dir must not count as extension")
	}
	writeManifest(t, dir)
	if !hasExtensionDir(dir) {
		t.Fatal("dir with manifest.json must count as extension")
	}
	if hasExtensionDir(filepath.Join(dir, "missing")) {
		t.Fatal("missing dir must not count as extension")
	}
}

func TestIsBrandedChrome(t *testing.T) {
	if !isBrandedChrome("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome") {
		t.Fatal("branded Chrome path must report branded")
	}
	for _, p := range []string{
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		"/usr/bin/chromium",
	} {
		if isBrandedChrome(p) {
			t.Fatalf("%q must not report branded", p)
		}
	}
}

// TestLoadHTRExtension_SendsAbsolutePathWithIncognito pins the CDP call the
// registration fix depends on: path must be absolute and enableInIncognito
// true, or content scripts again miss the created (off-the-record) contexts.
func TestLoadHTRExtension_SendsAbsolutePathWithIncognito(t *testing.T) {
	p := newFakePeer(t)
	dir := t.TempDir()
	// Pinned-key manifest so the expected-ID derivation in loadHTRExtension
	// runs against a real key.
	writeManifest(t, dir)
	if err := pinExtensionKey(dir); err != nil {
		t.Fatal(err)
	}
	origins, err := nativeHostAllowedOrigins(dir)
	if err != nil || len(origins) != 1 {
		t.Fatalf("origins = %#v err=%v", origins, err)
	}
	wantID := strings.TrimSuffix(strings.TrimPrefix(origins[0], "chrome-extension://"), "/")

	done := make(chan error, 1)
	go func() { done <- loadHTRExtension(context.Background(), p.conn, dir, log.Default()) }()
	c := p.next()
	if c.method != "Extensions.loadUnpacked" {
		t.Fatalf("method = %q, want Extensions.loadUnpacked", c.method)
	}
	abs, _ := filepath.Abs(dir)
	if c.params["path"] != abs {
		t.Fatalf("path = %#v, want absolute %q", c.params["path"], abs)
	}
	if c.params["enableInIncognito"] != true {
		t.Fatalf("enableInIncognito = %#v, want true", c.params["enableInIncognito"])
	}
	p.respond(fmt.Sprintf(`{"id":%d,"result":{"id":%q}}`, c.id, wantID))
	if err := <-done; err != nil {
		t.Fatalf("loadHTRExtension: %v", err)
	}
}

// TestLoadHTRExtension_ErrorPropagates: a CDP error reply must surface as an
// error (the launch path logs it and continues without HTR; a dead pipe is
// ErrConnClosed and fails the launch instead).
func TestLoadHTRExtension_ErrorPropagates(t *testing.T) {
	p := newFakePeer(t)
	dir := t.TempDir()
	writeManifest(t, dir)

	done := make(chan error, 1)
	go func() { done <- loadHTRExtension(context.Background(), p.conn, dir, log.Default()) }()
	c := p.next()
	p.respond(fmt.Sprintf(`{"id":%d,"error":{"code":-32000,"message":"Cannot load extension"}}`, c.id))
	if err := <-done; err == nil {
		t.Fatal("expected error from error reply")
	} else if !strings.Contains(err.Error(), "Cannot load extension") {
		t.Fatalf("error = %v, want it to mention the CDP error", err)
	}
}

func TestHTRBrowserCompatibilityNotice(t *testing.T) {
	if notice := HTRBrowserCompatibilityNotice("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"); notice == "" {
		t.Fatal("branded Chrome must produce a visible HTR notice")
	}
	if notice := HTRBrowserCompatibilityNotice("/usr/bin/chromium"); notice != "" {
		t.Fatalf("Chromium must not produce an HTR notice: %q", notice)
	}
}
