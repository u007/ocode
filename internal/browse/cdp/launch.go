package cdp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"runtime"

	"github.com/u007/ocode/internal/tool"
)

// ErrChromeNotFound is returned when no Chrome binary can be located.
var ErrChromeNotFound = errors.New("chrome not found — set browser.chrome_path")

// ErrUnsupportedPlatform is returned on Windows where Chrome mode is not supported.
var ErrUnsupportedPlatform = errors.New("Chrome mode is not supported on Windows yet")

// injectable for tests
var chromeGOOS = runtime.GOOS

var chromeStat = func(path string) (os.FileInfo, error) {
	return os.Stat(path)
}

var chromeLookPath = exec.LookPath

var macOSCandidates = []string{
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
}

var linuxCandidates = []string{
	"chromium",
	"chromium-browser",
	"google-chrome",
	"google-chrome-stable",
}

// FindChrome locates the Chrome binary.
// Order: configured path → OCODE_CHROME_PATH env → platform defaults (non-branded preferred).
// Non-branded Chromium/Canary/Edge/Brave are prioritized over branded Google Chrome:
// branded Chrome restricts unpacked-extension loading, so the HTR preload
// (Extensions.loadUnpacked) is unavailable there; Canary is included in the
// non-branded group because it still honors unpacked loads.
// Explicit chrome_path or OCODE_CHROME_PATH always overrides discovery.
// Returns ErrChromeNotFound or ErrUnsupportedPlatform as appropriate.
func FindChrome(configured string) (string, error) {
	if chromeGOOS == "windows" {
		return "", ErrUnsupportedPlatform
	}
	if configured != "" {
		if _, err := chromeStat(configured); err != nil {
			return "", fmt.Errorf("%w: %s", ErrChromeNotFound, configured)
		}
		return configured, nil
	}
	if env := os.Getenv("OCODE_CHROME_PATH"); env != "" {
		if _, err := chromeStat(env); err != nil {
			return "", fmt.Errorf("%w: %s", ErrChromeNotFound, env)
		}
		return env, nil
	}
	if chromeGOOS == "darwin" {
		for _, p := range macOSCandidates {
			if _, err := chromeStat(p); err == nil {
				return p, nil
			}
		}
		return "", ErrChromeNotFound
	}
	// Linux and other Unix: probe $PATH names.
	for _, name := range linuxCandidates {
		if p, err := chromeLookPath(name); err == nil {
			return p, nil
		}
	}
	return "", ErrChromeNotFound
}

func chromeArgs(tmpDir string) []string {
	return chromeArgsFor(tmpDir, "", true, true)
}

// chromeArgsFor builds the Chrome argument list. extDir is deliberately NOT
// passed as --load-extension: every ocode tab lives in a CDP-created browser
// context (off-the-record), where a --load-extension preload installs the
// service worker but content scripts never run, so tabs never register with
// the daemon. Instead the caller loads extDir after the pipe handshake via
// Extensions.loadUnpacked(enableInIncognito=true) — see loadHTRExtension.
// extDir here only decides --disable-extensions vs neither (--disable-
// extensions would also block the CDP load). The profile is persistent when
// ManagerOptions.ProfileDir is set (so extension storage survives restarts);
// native-messaging relay additionally needs a stable extension ID (pinned
// manifest key), which unpacked loads without a key do not provide — see
// htr.go for the documented limits.
// noSandbox adds --no-sandbox (browser.no_sandbox in ocode config, default
// true for remote/WSL/container compatibility).
// remoteDebugging adds --remote-debugging-port=0 next to the pipe
// (browser.remote_debugging, default on). Port 0 is an ephemeral port on
// Chrome's loopback default bind; the bound port is read back from the
// DevToolsActivePort file (see waitDevToolsActivePort). The pipe stays the
// transport ocode drives.
func chromeArgsFor(tmpDir, extDir string, noSandbox, remoteDebugging bool) []string {
	args := []string{
		"--headless=new",
		"--remote-debugging-pipe",
		"--user-data-dir=" + tmpDir,
		"--no-first-run",
		"--no-default-browser-check",
	}
	if remoteDebugging {
		args = append(args, "--remote-debugging-port=0")
	}
	if hasExtensionDir(extDir) {
		// No --load-extension: loaded post-handshake via
		// Extensions.loadUnpacked(enableInIncognito=true) so content
		// scripts run in created (off-the-record) contexts too. The
		// unsafe-debugging flag that call needs is added below.
		args = append(args, "--enable-unsafe-extension-debugging")
	} else {
		args = append(args, "--disable-extensions")
	}
	if noSandbox {
		args = append(args, "--no-sandbox")
	}
	return append(args,
		"--disable-background-networking",
		"--disable-sync",
		"--disable-component-update",
		"--window-size=1280,800",
	)
}

// hasExtensionDir reports whether dir looks like an unpacked extension.
func hasExtensionDir(dir string) bool {
	if dir == "" {
		return false
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	mfi, err := os.Stat(filepath.Join(dir, "manifest.json"))
	if err != nil || mfi.IsDir() {
		return false
	}
	return true
}

// isBrandedChrome reports whether chromePath looks like branded Google Chrome
// (as opposed to Chromium/Canary/Edge/Brave), which restricts unpacked loads.
func isBrandedChrome(chromePath string) bool {
	base := strings.ToLower(filepath.Base(chromePath))
	if strings.Contains(base, "chromium") || strings.Contains(base, "canary") ||
		strings.Contains(base, "edge") || strings.Contains(base, "brave") {
		return false
	}
	// macOS .app bundle paths carry the edition in the full path.
	lower := strings.ToLower(chromePath)
	if strings.Contains(lower, "canary") || strings.Contains(lower, "chromium") ||
		strings.Contains(lower, "edge") || strings.Contains(lower, "brave") {
		return false
	}
	return true
}

// HTRBrowserCompatibilityNotice reports the known branded-Chrome extension
// preload incompatibility. The browser remains usable, but HTR must be
// disabled rather than silently pretending the extension loaded.
func HTRBrowserCompatibilityNotice(chromePath string) string {
	if chromePath != "" && isBrandedChrome(chromePath) {
		return "HTR automation is unavailable with branded Google Chrome; use Chromium, Chrome Canary, Edge, or Brave for extension preload. Browsing continues without the HTR extension."
	}
	return ""
}

// loadHTRExtension installs the unpacked HTR extension over the debugging
// pipe with incognito contexts enabled, so its content scripts run in the
// CDP-created (off-the-record) browser contexts every ocode tab uses. A
// --load-extension preload installs the service worker everywhere but its
// content scripts never run in those contexts, so tabs never register with
// the daemon (proven live 2026-12-23: flag-ON registered in both contexts,
// flag-OFF only in the default). A loaded ID that differs from the one
// derived from the pinned manifest key is logged (the native-host manifest
// would refuse this extension's relay), not treated as fatal here.
func loadHTRExtension(ctx context.Context, conn *Conn, extDir string, lg *log.Logger) error {
	abs, err := filepath.Abs(extDir)
	if err != nil {
		return fmt.Errorf("resolve extension dir: %w", err)
	}
	var res struct {
		ID string `json:"id"`
	}
	params := map[string]any{
		"path":              abs,
		"enableInIncognito": true,
	}
	if err := conn.Call(ctx, "", "Extensions.loadUnpacked", params, &res); err != nil {
		return fmt.Errorf("Extensions.loadUnpacked: %w", err)
	}
	if origins, oerr := nativeHostAllowedOrigins(abs); oerr == nil && len(origins) == 1 {
		want := strings.TrimSuffix(strings.TrimPrefix(origins[0], "chrome-extension://"), "/")
		if res.ID != "" && res.ID != want {
			if lg != nil {
				lg.Printf("browse: HTR extension loaded with unexpected id %q (manifest allows %q) — relay will be refused", res.ID, want)
			}
		}
	}
	return nil
}

// launchChrome starts a headless Chrome process via the supervisor and returns
// a CDP Conn over the pipe. The caller must call cleanup when done.
// It is the production launcher injected into Manager; tests replace it.
// extDir is an optional unpacked-extension directory ("" = none); when it
// points at a directory containing manifest.json it is loaded via
// Extensions.loadUnpacked after the handshake (see loadHTRExtension).
func launchChrome(ctx context.Context, chromePath string, sup *tool.ProcessSupervisor, lg *log.Logger, extDir ...string) (*Conn, <-chan int, func(), error) {
	ext := ""
	if len(extDir) > 0 {
		ext = extDir[0]
	}
	// The DevTools port is off here: this entry point is also driven by fake
	// Chrome binaries in tests that speak only the pipe. The Manager's
	// defaultLaunch passes browser.remote_debugging from config.
	conn, exited, cleanup, _, err := launchChromeWithOptions(ctx, chromePath, sup, lg, htrLaunchConfig{ExtensionDir: ext}, "", true, false)
	return conn, exited, cleanup, err
}

// htrSharedModeShared is the only SharedMode value that suppresses the launch
// env overrides. It matches SharedDaemon.Mode as produced by
// ResolveSharedDaemon; every other value (including the empty string a caller
// that never threaded the mode leaves behind) means private/legacy behaviour.
const htrSharedModeShared = "shared"

// htrLaunchConfig is the HTR preload configuration for one Chrome launch. The
// fields are grouped rather than passed as adjacent positional strings because
// four same-typed strings in a row make a swapped socket/native-host/mode
// invisible at every call site and to the compiler.
type htrLaunchConfig struct {
	// ExtensionDir is the unpacked MV3 extension to preload ("" = none).
	ExtensionDir string
	// SocketPath is the daemon socket ocode hands the preload's relay
	// through HTR_SOCKET_PATH ("" = inject nothing).
	SocketPath string
	// NativeHostName is the namespaced native-messaging host injected as
	// HTR_NATIVE_HOST_NAME ("" = inject nothing).
	NativeHostName string
	// SharedMode is SharedDaemon.Mode: "shared" or "private". See
	// filterSharedLaunchEnv for what it changes.
	SharedMode string
}

// filterSharedLaunchEnv decides which HTR env vars reach the embedded Chromium.
//
// In shared mode the preload's relay must fall back to htrcli's own default
// socket (~/.htrcli/daemon.sock) so it reaches the SAME daemon the user's
// browser extension attaches to. That extension cannot read a process
// environment, so it always uses htrcli's default; injecting ocode's socket for
// our Chromium alone is what re-creates the two-daemon split this mode exists to
// remove — one socket is the only thing that makes "one daemon" true.
//
// HTR_NATIVE_HOST_NAME is dropped because nothing in htrcli reads it and an
// extension cannot read process environment either: it is inert, so dropping it
// is cleanup rather than a fix. ocode's own namespaced host name still applies
// to the manifest ocode writes (ensureNativeHostManifest), which is what the
// preload actually resolves.
//
// Private (legacy) mode, and the empty mode a caller that never threaded the
// field leaves behind, keep today's behaviour exactly. The result is always a
// freshly allocated slice, never the caller's, so a caller may append to it (or
// mutate it) without disturbing the environment it was handed.
func filterSharedLaunchEnv(env []string, mode string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if mode == htrSharedModeShared &&
			(strings.HasPrefix(kv, "HTR_SOCKET_PATH=") || strings.HasPrefix(kv, "HTR_NATIVE_HOST_NAME=")) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// profileDir is the persistent --user-data-dir ("" = ephemeral temp profile);
// see prepareProfileDir for lock handling. remoteDebugging adds the loopback
// DevTools port; the returned int is that port (0 when off).
func launchChromeWithOptions(ctx context.Context, chromePath string, sup *tool.ProcessSupervisor, lg *log.Logger, htrCfg htrLaunchConfig, profileDir string, noSandbox, remoteDebugging bool) (*Conn, <-chan int, func(), int, error) {
	ext, socketPath, nativeHostName := htrCfg.ExtensionDir, htrCfg.SocketPath, htrCfg.NativeHostName
	tmpDir, cleanupDir, err := prepareProfileDir(profileDir, lg)
	if err != nil {
		return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
	}
	// A stale profile-local native-host manifest shadows the refreshed
	// system one (connectNative "forbidden"); sync before Chrome starts so
	// the extension's relay resolves either location. See profile.go.
	if profileDir != "" && ext != "" {
		syncProfileNativeHostManifest(tmpDir, ext, nativeHostName, chromePath, lg)
	}
	if remoteDebugging {
		// A persistent profile keeps the previous Chrome's DevToolsActivePort;
		// remove it so the wait below can only ever read this launch's port.
		if err := os.Remove(filepath.Join(tmpDir, devToolsActivePortFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
			cleanupDir()
			return nil, nil, nil, 0, fmt.Errorf("launch failed: remove stale %s: %w", devToolsActivePortFile, err)
		}
	}

	r3Read, r3Write, err := os.Pipe()
	if err != nil {
		cleanupDir()
		return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
	}
	r4Read, r4Write, err := os.Pipe()
	if err != nil {
		_ = r3Read.Close()
		_ = r3Write.Close()
		cleanupDir()
		return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
	}
	// Child reads from r3Read (fd 3), writes to r4Write (fd 4).
	// Parent keeps r3Write (write end) and r4Read (read end).
	//
	// exec.Command, NOT exec.CommandContext: ctx here is the first caller's
	// request context (the CDP websocket handler's Attach). Chrome's lifetime
	// is owned by the manager + supervisor — tying it to the launching
	// request meant the first socket close (React StrictMode double-mount,
	// tab switch) killed Chrome and every panel saw "chrome exited". ctx
	// still bounds the handshake below.
	if ext != "" {
		if !hasExtensionDir(ext) {
			if lg != nil {
				lg.Printf("browse: htr extension dir %q missing manifest.json — launching without extensions", ext)
			}
			ext = ""
		} else if isBrandedChrome(chromePath) && lg != nil {
			lg.Printf("browse: branded Google Chrome restricts unpacked-extension loading; prefer Chromium/Canary/Edge for extension preload: %s", ext)
		}
	}
	cmd := exec.Command(chromePath, chromeArgsFor(tmpDir, ext, noSandbox, remoteDebugging)...)
	if socketPath != "" {
		env := append(os.Environ(), "HTR_SOCKET_PATH="+socketPath)
		if nativeHostName != "" {
			env = append(env, "HTR_NATIVE_HOST_NAME="+nativeHostName)
		}
		// filterSharedLaunchEnv is the whole point of this block in shared
		// mode: the preload's relay must dial htrcli's own default socket so
		// it lands on the same daemon the user's browser extension uses.
		cmd.Env = filterSharedLaunchEnv(env, htrCfg.SharedMode)
	}
	cmd.ExtraFiles = []*os.File{r3Read, r4Write}
	if lg != nil {
		cmd.Stderr = &logWriter{lg: lg}
	}

	// Start via supervisor.
	rec, err := tool.StartSupervised(sup, cmd, tool.ProcessRegistration{
		ID:   "browse-chrome",
		Name: "headless chrome",
		Kind: tool.ProcessKindBrowser,
	})
	if err != nil {
		_ = r3Read.Close()
		_ = r3Write.Close()
		_ = r4Read.Close()
		_ = r4Write.Close()
		cleanupDir()
		return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
	}
	// Parent no longer needs the child ends.
	_ = r3Read.Close()
	_ = r4Write.Close()

	// Capture PID for generation-aware exit marking. After a crash/relaunch
	// the old waiter must not clobber the new browser record.
	browserPID := rec.PID
	if browserPID == 0 && cmd.Process != nil {
		browserPID = cmd.Process.Pid
	}

	exited := make(chan int, 1)
	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = 1
			}
		}
		if sup != nil && browserPID != 0 {
			if !sup.MarkExitedPID("browse-chrome", browserPID, code) {
				// PID mismatch means this is a stale waiter from a previous
				// Chrome generation that has already been replaced; do not
				// clobber the new record.
			}
		} else if sup != nil {
			sup.MarkExited("browse-chrome", code)
		}
		select {
		case exited <- code:
		default:
		}
		close(exited)
	}()

	conn := NewConn(r4Read, r3Write)

	cleanup := func() {
		_ = conn.Close()
		_ = r3Write.Close()
		_ = r4Read.Close()
		// Ensure process is terminated; supervisor will handle SIGTERM/SIGKILL
		// but we also try to kill if still running.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		cleanupDir()
	}

	// Handshake: Browser.getVersion with 10s timeout.
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var ver struct {
		Product string `json:"product"`
	}
	if err := conn.Call(hctx, "", "Browser.getVersion", nil, &ver); err != nil {
		cleanup()
		// Drain exited if needed
		return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
	}

	// Load the HTR extension now that the pipe is live. This must precede
	// every Target.createBrowserContext (Attach), whose off-the-record
	// contexts exclude a --load-extension preload's content scripts.
	// Failure degrades to browsing without HTR, like a missing manifest;
	// only a dead pipe (context done / conn closed) fails the launch.
	if ext != "" {
		loadCtx, loadCancel := context.WithTimeout(ctx, 10*time.Second)
		loadErr := loadHTRExtension(loadCtx, conn, ext, lg)
		loadCancel()
		if loadErr != nil {
			// A dead pipe or a cancelled parent launch fails the launch; the
			// loader's own 10s timeout (loadCtx only) degrades to no HTR.
			if errors.Is(loadErr, ErrConnClosed) || ctx.Err() != nil {
				cleanup()
				return nil, nil, nil, 0, fmt.Errorf("launch failed: load HTR extension: %w", loadErr)
			}
			if lg != nil {
				lg.Printf("browse: HTR extension load failed (%v) — launching without HTR automation", loadErr)
			}
		}
	}

	debugPort := 0
	if remoteDebugging {
		// The port file is written once Chrome's DevTools server is up. Waiting
		// after the pipe handshake means a Chrome that answers the pipe but not
		// the port still fails the launch; cleanup kills it.
		p, err := waitDevToolsActivePort(ctx, tmpDir)
		if err != nil {
			cleanup()
			return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
		}
		if err := hardenDevToolsPortFile(tmpDir); err != nil {
			cleanup()
			return nil, nil, nil, 0, fmt.Errorf("launch failed: %w", err)
		}
		debugPort = p
		// The port itself is deliberately not logged: it is an attack surface
		// locator and only the in-process DebugPort accessor needs it.
		if lg != nil {
			lg.Printf("browse: chrome remote-debugging endpoint ready (loopback)")
		} else {
			log.Printf("browse: chrome remote-debugging endpoint ready (loopback)")
		}
	}

	// Register real Browser.close callback now that we have a live conn.
	_ = sup.RegisterShutdownCallback(func() {
		bctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Call(bctx, "", "Browser.close", nil, nil)
	})

	return conn, exited, cleanup, debugPort, nil
}

// devToolsActivePortFile is the file Chrome writes into its --user-data-dir
// once --remote-debugging-port is listening. Line 1 is the bound port, line 2
// the browser websocket path.
const devToolsActivePortFile = "DevToolsActivePort"

const (
	devToolsPortTimeout  = 10 * time.Second
	devToolsPortInterval = 100 * time.Millisecond
)

// readDevToolsActivePort returns the port named on the first line of a
// DevToolsActivePort file. The line must be newline-terminated, so a file
// caught mid-write reads as not ready instead of as a truncated port.
func readDevToolsActivePort(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	line, _, found := strings.Cut(string(data), "\n")
	if !found {
		return 0, fmt.Errorf("devtools port file %s: first line not terminated", path)
	}
	port, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("devtools port file %s: invalid port %q", path, line)
	}
	return port, nil
}

// hardenDevToolsPortFile sets the DevToolsActivePort file to 0600 so other local
// users cannot read the port. It leaves the profile dir alone: an ephemeral dir
// is already 0700 from MkdirTemp, and a user-supplied profile dir keeps its mode.
// Chrome's own --remote-allow-origins default is left untouched, so browser pages
// still cannot attach over WebSocket.
func hardenDevToolsPortFile(dir string) error {
	if err := enforceMode(filepath.Join(dir, devToolsActivePortFile), 0o600); err != nil {
		return fmt.Errorf("%s mode: %w", devToolsActivePortFile, err)
	}
	return nil
}

// enforceMode chmods path to want when its permission bits differ.
func enforceMode(path string, want os.FileMode) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Mode().Perm() == want {
		return nil
	}
	return os.Chmod(path, want)
}

// waitDevToolsActivePort polls dir's DevToolsActivePort until Chrome writes a
// valid port, the deadline passes, or ctx is cancelled.
func waitDevToolsActivePort(ctx context.Context, dir string) (int, error) {
	path := filepath.Join(dir, devToolsActivePortFile)
	deadline := time.Now().Add(devToolsPortTimeout)
	for {
		port, err := readDevToolsActivePort(path)
		if err == nil {
			return port, nil
		}
		if time.Now().After(deadline) {
			return 0, fmt.Errorf("chrome did not expose a remote-debugging port within %s: %w", devToolsPortTimeout, err)
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(devToolsPortInterval):
		}
	}
}

type logWriter struct {
	lg *log.Logger
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.lg.Printf("chrome: %s", string(p))
	return len(p), nil
}
