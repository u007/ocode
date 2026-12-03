package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

func TestFindChrome_ConfiguredExists(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "chrome")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho hi"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindChrome(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != p {
		t.Fatalf("got %q want %q", got, p)
	}
}

func TestFindChrome_ConfiguredMissing(t *testing.T) {
	_, err := FindChrome("/nonexistent/chrome-xyz-123")
	if !errors.Is(err, ErrChromeNotFound) {
		t.Fatalf("want ErrChromeNotFound, got %v", err)
	}
}

func TestFindChrome_EnvVar(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "chrome-env")
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OCODE_CHROME_PATH", p)
	got, err := FindChrome("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != p {
		t.Fatalf("got %q want %q", got, p)
	}
}

func TestFindChrome_ProbeOrder(t *testing.T) {
	origGOOS := chromeGOOS
	origStat := chromeStat
	origLookPath := chromeLookPath
	defer func() {
		chromeGOOS = origGOOS
		chromeStat = origStat
		chromeLookPath = origLookPath
	}()

	// darwin order: stat probed in candidate order
	t.Run("darwin", func(t *testing.T) {
		chromeGOOS = "darwin"
		var probed []string
		chromeStat = func(p string) (os.FileInfo, error) {
			probed = append(probed, p)
			if p == macOSCandidates[2] {
				return nil, nil // third candidate exists
			}
			return nil, os.ErrNotExist
		}
		chromeLookPath = func(string) (string, error) {
			t.Fatal("lookPath should not be called on darwin")
			return "", errors.New("no")
		}
		t.Setenv("OCODE_CHROME_PATH", "")
		got, err := FindChrome("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != macOSCandidates[2] {
			t.Fatalf("got %q want %q", got, macOSCandidates[2])
		}
		if len(probed) != 3 {
			t.Fatalf("probed %v want first 3", probed)
		}
		for i := 0; i < 3; i++ {
			if probed[i] != macOSCandidates[i] {
				t.Fatalf("probe %d: got %q want %q", i, probed[i], macOSCandidates[i])
			}
		}
	})

	// linux order
	t.Run("linux", func(t *testing.T) {
		chromeGOOS = "linux"
		var probed []string
		chromeStat = func(p string) (os.FileInfo, error) { return nil, os.ErrNotExist }
		chromeLookPath = func(name string) (string, error) {
			probed = append(probed, name)
			if name == linuxCandidates[1] {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		}
		t.Setenv("OCODE_CHROME_PATH", "")
		got, err := FindChrome("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "/usr/bin/"+linuxCandidates[1] {
			t.Fatalf("got %q", got)
		}
		if len(probed) != 2 || probed[0] != linuxCandidates[0] || probed[1] != linuxCandidates[1] {
			t.Fatalf("probed %v", probed)
		}
	})
}

func TestFindChrome_NonBrandedPreferredOverBranded(t *testing.T) {
	origStat := chromeStat
	origGOOS := chromeGOOS
	origLook := chromeLookPath
	defer func() {
		chromeStat = origStat
		chromeGOOS = origGOOS
		chromeLookPath = origLook
	}()

	chromeGOOS = "darwin"
	chromeLookPath = func(string) (string, error) { return "", errors.New("no") }
	t.Setenv("OCODE_CHROME_PATH", "")

	// When Chromium (.app) exists, it must be selected before branded Chrome.
	chromeStat = func(p string) (os.FileInfo, error) {
		if strings.Contains(p, "/Chromium.app/") {
			return nil, nil // exists
		}
		return nil, os.ErrNotExist
	}

	got, err := FindChrome("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "Chromium") {
		t.Fatalf("expected Chromium selected over branded Chrome, got %q", got)
	}
}

func TestFindChrome_CandidateOrderTable(t *testing.T) {
	cases := []struct {
		name     string
		exists   []string // which candidates exist (by base name)
		wantName string   // expected selected binary base name
	}{
		{"chromium_first", []string{"Chromium"}, "Chromium"},
		{"canary_before_branded", []string{"Canary"}, "Canary"},
		{"edge_before_branded", []string{"Edge"}, "Edge"},
		{"brave_before_branded", []string{"Brave"}, "Brave"},
		{"branded_fallback", []string{"Google Chrome"}, "Google Chrome"},
		{"chromium_wins_over_all", []string{"Chromium", "Canary", "Edge", "Brave", "Google Chrome"}, "Chromium"},
	}

	origStat := chromeStat
	origGOOS := chromeGOOS
	origLook := chromeLookPath
	defer func() {
		chromeStat = origStat
		chromeGOOS = origGOOS
		chromeLookPath = origLook
	}()

	chromeGOOS = "darwin"
	chromeLookPath = func(string) (string, error) { return "", errors.New("no") }

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("OCODE_CHROME_PATH", "")
			chromeStat = func(p string) (os.FileInfo, error) {
				base := filepath.Base(p)
				for _, e := range c.exists {
					if strings.Contains(strings.ToLower(base), strings.ToLower(e)) {
						return nil, nil
					}
				}
				return nil, os.ErrNotExist
			}
			got, err := FindChrome("")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			gotBase := filepath.Base(got)
			if !strings.Contains(strings.ToLower(gotBase), strings.ToLower(c.wantName)) {
				t.Fatalf("expected %q to contain %q, got %q", gotBase, c.wantName, got)
			}
		})
	}
}

func TestFindChrome_Windows(t *testing.T) {
	origGOOS := chromeGOOS
	defer func() { chromeGOOS = origGOOS }()
	chromeGOOS = "windows"
	t.Setenv("OCODE_CHROME_PATH", "")
	_, err := FindChrome("")
	if !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("want ErrUnsupportedPlatform, got %v", err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "chrome.exe")
	_ = os.WriteFile(p, []byte("x"), 0o755)
	_, err = FindChrome(p)
	if !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("want ErrUnsupportedPlatform even with configured path, got %v", err)
	}
}

func TestFindChrome_AutoDetectFails(t *testing.T) {
	origGOOS := chromeGOOS
	origStat := chromeStat
	origLookPath := chromeLookPath
	defer func() {
		chromeGOOS = origGOOS
		chromeStat = origStat
		chromeLookPath = origLookPath
	}()

	chromeGOOS = "darwin"
	chromeStat = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	chromeLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	t.Setenv("OCODE_CHROME_PATH", "")

	if _, err := FindChrome(""); !errors.Is(err, ErrChromeNotFound) {
		t.Fatalf("want ErrChromeNotFound, got %v", err)
	}
}

func TestFindChrome_NoSandboxNoPort(t *testing.T) {
	has := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	portArgs := func(args []string) int {
		n := 0
		for _, a := range args {
			if strings.HasPrefix(a, "--remote-debugging-port") {
				n++
			}
		}
		return n
	}

	// Default config: sandbox opt-out and the loopback DevTools port are on,
	// and the pipe transport stays.
	args := chromeArgsFor(t.TempDir(), "", true, true)
	if !has(args, "--no-sandbox") {
		t.Errorf("noSandbox=true chromeArgsFor missing --no-sandbox: %v", args)
	}
	if !has(args, "--remote-debugging-pipe") {
		t.Errorf("chromeArgsFor missing --remote-debugging-pipe: %v", args)
	}
	if portArgs(args) != 1 || !has(args, "--remote-debugging-port=0") {
		t.Errorf("remoteDebugging=true want exactly --remote-debugging-port=0, got %v", args)
	}
	// Chrome's default origin check must stay in force: no origin allowlist,
	// so browser pages cannot attach to the DevTools WebSocket.
	for _, a := range args {
		if strings.HasPrefix(a, "--remote-allow-origins") {
			t.Errorf("chromeArgsFor must not pass --remote-allow-origins: %v", args)
		}
	}

	// Opt-outs: no sandbox flag and no DevTools port.
	args = chromeArgsFor(t.TempDir(), "", false, false)
	if has(args, "--no-sandbox") {
		t.Errorf("noSandbox=false should omit --no-sandbox: %v", args)
	}
	if portArgs(args) != 0 {
		t.Errorf("remoteDebugging=false should omit --remote-debugging-port: %v", args)
	}
	if !has(args, "--remote-debugging-pipe") {
		t.Errorf("remoteDebugging=false must keep --remote-debugging-pipe: %v", args)
	}
}

func TestHardenDevToolsPortFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(dir, devToolsActivePortFile)
	if err := os.WriteFile(port, []byte("9222\n/devtools/browser/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := hardenDevToolsPortFile(dir); err != nil {
		t.Fatalf("harden: %v", err)
	}
	if fi, err := os.Stat(port); err != nil {
		t.Fatal(err)
	} else if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("port file mode = %o, want 600", got)
	}
	// A user-supplied profile dir keeps its own mode.
	if fi, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	} else if got := fi.Mode().Perm(); got != 0o755 {
		t.Errorf("profile dir mode = %o, want 755 (left alone)", got)
	}
	if err := hardenDevToolsPortFile(filepath.Join(dir, "missing")); err == nil {
		t.Error("hardening a missing port file must fail the launch")
	}
}

func TestReadDevToolsActivePort(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, devToolsActivePortFile)
	if err := os.WriteFile(valid, []byte("43119\n/devtools/browser/abc-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, err := readDevToolsActivePort(valid)
	if err != nil {
		t.Fatalf("valid file: %v", err)
	}
	if port != 43119 {
		t.Fatalf("valid file: port = %d, want 43119", port)
	}

	if _, err := readDevToolsActivePort(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: want os.ErrNotExist, got %v", err)
	}

	for name, content := range map[string]string{
		"garbage":    "not-a-port\n/devtools/browser/x\n",
		"empty":      "",
		"truncated":  "4311",
		"zero":       "0\n",
		"negative":   "-5\n",
		"over range": "70000\n",
	} {
		p := filepath.Join(dir, "bad-"+strings.ReplaceAll(name, " ", "-"))
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if port, err := readDevToolsActivePort(p); err == nil {
			t.Errorf("%s: want error, got port %d", name, port)
		}
	}
}

func TestLaunchChrome_Gated(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set — gated test")
	}
	if _, err := os.Stat(chromePath); err != nil {
		t.Skipf("chrome not found at %s: %v", chromePath, err)
	}
	ctx := t.Context()
	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{})
	lg := log.New(os.Stderr, "", 0)
	conn, exited, cleanup, err := launchChrome(ctx, chromePath, sup, lg)
	if err != nil {
		t.Fatalf("launchChrome failed: %v", err)
	}
	defer cleanup()
	var ver struct {
		Product string `json:"product"`
	}
	if err := conn.Call(ctx, "", "Browser.getVersion", nil, &ver); err != nil {
		t.Fatalf("Browser.getVersion: %v", err)
	}
	if ver.Product == "" {
		t.Error("expected product string")
	}
	found := false
	for _, rec := range sup.Snapshot() {
		if rec.ID == "browse-chrome" {
			found = true
			if rec.Kind != "browser" {
				t.Errorf("kind %q want browser", rec.Kind)
			}
		}
	}
	if !found {
		t.Error("supervisor missing browse-chrome record")
	}
	cleanup()
	select {
	case <-exited:
	case <-ctx.Done():
		t.Fatal("timeout waiting for exit")
	}
}

// TestMain doubles as a fake Chrome when re-exec'd with OCODE_FAKE_CHROME=1:
// it answers the Browser.getVersion handshake over the debugging pipe
// (fd 3 in, fd 4 out) and then sleeps, like a healthy idle Chrome.
func TestMain(m *testing.M) {
	if os.Getenv("OCODE_FAKE_CHROME") == "1" {
		runFakeChrome()
		return
	}
	os.Exit(m.Run())
}

func runFakeChrome() {
	// Optional environment dump, used by the HTR launch-env tests to read back
	// what this process actually received. Written before the first CDP read
	// so it exists as soon as the handshake is answered.
	if dump := os.Getenv("OCODE_FAKE_CHROME_ENV_DUMP"); dump != "" {
		if f, err := os.Create(dump); err == nil {
			for _, kv := range os.Environ() {
				if strings.HasPrefix(kv, "HTR_") {
					_, _ = f.WriteString(kv + "\n")
				}
			}
			_ = f.Close()
		}
	}
	in := os.NewFile(3, "cdp-in")
	out := os.NewFile(4, "cdp-out")
	buf := make([]byte, 0, 4096)
	one := make([]byte, 1)
	for {
		if _, err := in.Read(one); err != nil {
			os.Exit(0) // pipe closed: parent went away
		}
		if one[0] != 0 {
			buf = append(buf, one[0])
			continue
		}
		var msg struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.Unmarshal(buf, &msg); err != nil {
			os.Exit(2)
		}
		buf = buf[:0]
		resp := fmt.Sprintf(`{"id":%d,"result":{"product":"FakeChrome/1.0"}}`, msg.ID)
		if _, err := out.Write(append([]byte(resp), 0)); err != nil {
			os.Exit(0)
		}
	}
}

// Chrome's lifetime is owned by the manager/supervisor, NOT the first
// caller's request context: cancelling the Attach ctx after a successful
// launch must not kill the process. Regression test for the live bug where
// closing the first CDP websocket (React StrictMode double-mount) killed
// Chrome via exec.CommandContext → "chrome exited" on every navigation.
func TestLaunchChromeSurvivesCallerCtxCancel(t *testing.T) {
	t.Setenv("OCODE_FAKE_CHROME", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Second})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sup.Shutdown(ctx)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	conn, exited, cleanup, err := launchChrome(ctx, exe, sup, nil)
	if err != nil {
		t.Fatalf("launchChrome: %v", err)
	}
	defer cleanup()

	cancel() // caller's request context goes away (websocket closed)

	// The process must still be alive and answering CDP calls.
	select {
	case code := <-exited:
		t.Fatalf("chrome exited (code %d) after caller ctx cancel", code)
	case <-time.After(300 * time.Millisecond):
	}
	hctx, hcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer hcancel()
	var ver struct {
		Product string `json:"product"`
	}
	if err := conn.Call(hctx, "", "Browser.getVersion", nil, &ver); err != nil {
		t.Fatalf("CDP call after ctx cancel: %v", err)
	}
	if ver.Product == "" {
		t.Fatal("empty product from fake chrome")
	}
}
