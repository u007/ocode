// ocode-desktop is the cross-platform desktop shell for ocode. It wraps the
// existing ocode HTTP/SSE API server in a native Wails v3 webview window and
// provides tray, dock badge, and notification features.
//
// Build: go build -o bin/ocode-desktop ./cmd/ocode-desktop
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/bundled"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/desktop"
	"github.com/u007/ocode/internal/logfile"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/mcpcli"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/server"
	"github.com/u007/ocode/internal/shell/sandbox"
	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/version"
	"github.com/u007/ocode/web"
	// Register provider plugins in the desktop binary as well as the CLI. Without
	// these side-effect imports, OAuth-backed OpenAI requests fall through to the
	// API-key endpoint and ChatGPT tokens fail with missing_scope.
	_ "github.com/u007/ocode/internal/plugin/codex"
	_ "github.com/u007/ocode/internal/plugin/grok"
)

//go:embed all:embedded-assets
var embeddedAssets embed.FS

//go:embed appicon.png
var appIcon []byte

// showQuittingIndicator updates the native window title and injects a visible
// DOM overlay so the user sees an immediate, non-blocking indicator that the
// app is quitting — before the synchronous OnShutdown drains agents.
func showQuittingIndicator(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	win.SetTitle("ocode — Quitting…")
	// The overlay runs async (InvokeAsync inside ExecJS) so it paints even
	// when the main thread is about to block in OnShutdown.
	win.ExecJS(`(function(){if(window.__ocodeQuittingOverlay)return;var d=document.createElement('div');d.id='ocode-quitting';d.style.cssText='position:fixed;top:0;left:0;right:0;bottom:0;background:#0a0a0aff;color:#e8e8e8;font-family:system-ui,sans-serif;z-index:2147483646;display:flex;align-items:center;justify-content:center;flex-direction:column;font-size:20px;letter-spacing:0.5px;pointer-events:none;';d.innerHTML='<div style="font-size:28px;margin-bottom:12px;">ocode</div><div>Quitting — finishing active tasks</div><div style="margin-top:18px;font-size:13px;color:#999;">Please wait a moment</div>';document.body.appendChild(d);window.__ocodeQuittingOverlay=true;})();`)
}

// notifyQuitBlocked tells the web UI that a quit attempt was refused, so it
// can re-surface the persistence error the user may have dismissed. reason may
// be empty. Uses ExecJS with a plain DOM CustomEvent (same mechanism as the
// Settings…/Share menu items) because this SPA never loads the full Wails
// runtime, so window.EmitEvent is unavailable.
func notifyQuitBlocked(win *application.WebviewWindow, reason string) {
	if win == nil {
		return
	}
	win.ExecJS(fmt.Sprintf(
		`window.dispatchEvent(new CustomEvent("ocode:quit-blocked",{detail:{reason:%s}}))`,
		strconv.Quote(reason),
	))
}

// configureLoginShell points the agent bash tool at the user's login shell
// (tool.SetLoginShell). A Finder/Dock-launched .app inherits launchd's minimal
// PATH (/usr/bin:/bin:/usr/sbin:/sbin) and no $SHELL, so the default
// non-login `bash -c` cannot find user toolchains initialized in profile
// files — homebrew, nvm, go ("go: command not found"). Running agent commands
// through `<login shell> -l -c` sources /etc/zprofile + ~/.zprofile (or the
// bash equivalents) and restores the user's environment — the same treatment
// the interactive terminal already gets via terminalShellCommand. TUI and
// server modes launched from a real shell already have the full environment
// and never call this.
// See docs/superpowers/specs/2026-09-10-desktop-login-shell-env.md.
func configureLoginShell() {
	if runtime.GOOS == "windows" {
		return // the bash tool runs `cmd /C`; no login-shell concept
	}
	candidates := []string{}
	if shell := os.Getenv("SHELL"); shell != "" {
		candidates = append(candidates, shell)
	}
	candidates = append(candidates, "/bin/zsh", "/bin/bash")
	for _, shell := range candidates {
		// Agent commands are POSIX/bash-syntax; a fish/tcsh/nu login shell
		// would reject them (`export FOO=1` fails in fish), so only zsh/bash/sh
		// are eligible. $SHELL pointing at something exotic falls through to
		// the system zsh/bash below.
		switch filepath.Base(shell) {
		case "zsh", "bash", "sh":
		default:
			continue
		}
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		tool.SetLoginShell(shell)
		log.Printf("ocode-desktop: agent bash tool runs via login shell %s -l -c", shell)
		return
	}
	log.Printf("ocode-desktop: no zsh/bash/sh found; agent bash tool keeps default bash -c")
}

// mcpRun is the stdio MCP server entrypoint; a var so tests can stub it.
var mcpRun = mcpcli.Run

// desktopUsage is the short help `-h`/`--help` prints; the desktop binary has
// no run/serve/TUI subcommands.
const desktopUsage = "Usage: ocode [--session <id>]\n       ocode mcp <command> [args]\n       ocode version\n"

// runDesktopLocalSubcommand handles the non-GUI commands that reach this
// binary. The desktop app's own executable is what ocode installs as the
// `ocode` MCP command for external clients (mcpconnect.OcodeCommand), so
// `mcp serve` must run the stdio server here instead of falling through to
// the Wails bootstrap: that path hits the single-instance lock and raises the
// running window on every client spawn. A bare unknown word is refused for
// the same reason — it is a CLI subcommand, never a window launch. Only no
// args or window-launch flags (such as -session) continue into the GUI.
func runDesktopLocalSubcommand(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) < 2 {
		return false, 0
	}
	switch args[1] {
	case "mcp":
		config.EnsureUserBinPath()
		if err := mcpRun(args[2:]); err != nil {
			fmt.Fprintln(stderr, err)
			return true, 1
		}
		return true, 0
	case "version", "--version", "-version":
		fmt.Fprintln(stdout, version.Version)
		return true, 0
	case "-h", "--help":
		fmt.Fprint(stdout, desktopUsage)
		return true, 0
	}
	if strings.HasPrefix(args[1], "-") {
		return false, 0
	}
	fmt.Fprintf(stderr, "ocode-desktop: unknown subcommand %q; use the ocode CLI\n", args[1])
	return true, 2
}

func main() {
	// Wails' FluidUI automation (pkg/fluidui/window/automation_dev.go, built unless
	// the production tag is set) serves a loopback MCP endpoint when this variable is
	// set, and every child process would inherit it. The desktop app never needs it.
	if err := os.Unsetenv("WAILS_FLUIDUI_MCP"); err != nil {
		log.Printf("ocode-desktop: unset WAILS_FLUIDUI_MCP: %v", err)
	}

	// Hidden subcommand: internal/lsp/manager.go's spawnDaemonProcess re-execs
	// os.Executable() with "lsp-daemon" to start a detached broker. In this
	// binary os.Executable() resolves to ocode-desktop itself, so without this
	// dispatch the child falls straight through to the Wails bootstrap below
	// and opens a second full desktop window instead of running the daemon.
	// Mirrors the "lsp-daemon" case in the root cmd/ocode main().
	if len(os.Args) > 1 && os.Args[1] == "lsp-daemon" {
		if err := lsp.RunDaemon(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// Hidden subcommand: the Linux Landlock sandbox backend re-execs
	// os.Executable() with "sandbox-confine" (internal/shell/sandbox). In this
	// binary os.Executable() resolves to ocode-desktop itself, so without this
	// dispatch the confined child would fall through to the Wails bootstrap and
	// open a second full desktop window instead of applying the ruleset and
	// exec'ing the agent's command — every sandboxed bash call would hang or
	// fail. Mirrors the "sandbox-confine" case in the root cmd/ocode main().
	if len(os.Args) > 1 && os.Args[1] == "sandbox-confine" {
		os.Exit(sandbox.ConfineEntrypoint(os.Args))
	}

	// External MCP clients spawn this binary as their ocode MCP server; run
	// those CLI commands before any Wails or desktop-log setup.
	if handled, code := runDesktopLocalSubcommand(os.Args, os.Stdout, os.Stderr); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}

	installDesktopLog()

	// The desktop shell hosts the web UI, so resume a requested session by
	// navigating to the same session route used by the web application.
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "-session", "--session":
			if i+1 >= len(os.Args) || os.Args[i+1] == "" {
				log.Printf("ocode-desktop: %s requires a session ID", os.Args[i])
				os.Exit(2)
			}
			i++
		}
	}
	sessionID := sessionIDFromArgs(os.Args)

	// Before any agent session can run a bash command: pin the login shell so
	// Finder/Dock-launched processes still see the user's full PATH.
	configureLoginShell()

	// Hydrate the process PATH before the in-process server starts. Finder/Dock
	// launches inherit a minimal PATH, so exec.LookPath in the server's LSP
	// manager otherwise cannot see user toolchains such as ~/go/bin, Homebrew,
	// Cargo, or version-manager installations. This is platform-aware: Unix
	// probes the supported login shell, while Windows adds conventional user
	// tool directories without invoking a shell.
	desktop.EnsureExecutablePath()

	// The pin above makes agent commands run via `<shell> -l -c`, which sources
	// the login profiles (/etc/zprofile, ~/.zprofile) but NOT the interactive
	// ~/.zshrc where ~/.local/bin is added. Prepend the user's bin dirs to the
	// process PATH so the login shell (which preserves inherited entries) and
	// every other child — the `!` composer command (internal/shell.Build), the
	// advisor's `claude` subprocess — can resolve user-installed CLIs.
	config.EnsureUserBinPath()

	// macOS routes a held key to the accent chooser instead of repeating it.
	// The shell embeds a real terminal (xterm) plus Monaco and chat inputs, all
	// of which need key repeat, so opt this application out before the WKWebView
	// exists and its text input context handles the first key event. No-op off
	// macOS (see native_darwin.m for why the web layer cannot do this).
	disablePressAndHold()

	// The webview talks to the in-process server over TLS so it negotiates
	// HTTP/2: over plain HTTP every webview engine caps a host at six HTTP/1.1
	// connections, and long-lived SSE streams exhaust them (other requests then
	// queue client-side and look like server hangs). The certificate is
	// per-launch and pinned in-app — WKWebView/WebKitGTK via pinLocalCert,
	// WebView2 via the SPKI browser argument below — never trusted system-wide.
	// It is created before application.New because WebView2's browser
	// arguments are fixed when the app is created.
	// A failure is reported through the boot-error dialog below (log output
	// goes nowhere in a double-clicked .app).
	localCert, certErr := server.NewLocalCert()
	if certErr == nil {
		certErr = pinLocalCert(localCert)
	}

	// Only one desktop instance may run: it owns the in-process API server,
	// the terminal ptys, and the per-window profile state, so a second copy
	// would silently fork all of that. application.New acquires the instance
	// lock and, for a second launch, forwards its argv to the first instance
	// and exits — which is why the app is created *before* the server boots
	// below, so the loser never starts a second server. The first instance
	// reacts by raising its window (and jumping to a requested --session).
	// The callback runs on Wails' listener goroutine and the window does not
	// exist yet, so it reads the window through an atomic set after creation;
	// nil means a second launch raced our own startup and is simply dropped.
	var mainWin atomic.Pointer[desktopWindow]
	// quitGuard lets the web UI veto a quit while it holds unsaved work it
	// could not persist (see desktop.QuitGuard). The web reports failures
	// through the minimal _wails.invoke bridge, which lands in
	// RawMessageHandler below.
	quitGuard := desktop.NewQuitGuard()
	dockSvc := dock.New()
	ensurePendingSaveReaper()
	services := []application.Service{application.NewService(dockSvc)}
	var notifier *notifications.NotificationService
	if notificationsSupported() {
		notifier = notifications.New()
		services = append(services, application.NewService(notifier))
	}
	app := application.New(application.Options{
		Name:        "ocode",
		Description: "AI coding agent",
		Icon:        appIcon,
		Services:    services,
		Windows: application.WindowsOptions{
			// Chromium's pin flag: exempts only this key from certificate
			// errors (see localCert above).
			AdditionalBrowserArgs: localCertBrowserArgs(localCert),
		},
		ShouldQuit: func() bool {
			// Refuse to quit while the web UI reports unsaved work it could not
			// persist; the user resolves it in the UI (retry the save) or uses
			// the native "Quit anyway" action, which clears the guard first.
			if blocked, _ := quitGuard.Blocked(); blocked {
				relaunchAfterQuit.Store(false)
				return false
			}
			// Show the quitting indicator synchronously (before any block in OnShutdown)
			// and return true so Wails proceeds with Quit(). The indicator uses the
			// atomic pointer set after window creation; it may be nil on very early
			// signals before the window exists, so it is a no-op in that case.
			dw := mainWin.Load()
			if dw != nil && dw.window != nil {
				showQuittingIndicator(dw.window)
			}
			return true
		},
		// RawMessageHandler receives every webview message that does not start
		// with "wails:". The SPA sends quit-guard transitions here through the
		// minimal _wails.invoke bridge (the full Wails runtime is never loaded).
		RawMessageHandler: func(window application.Window, message string, origin *application.OriginInfo) {
			// Print windows show user documents, so their bridge access is limited
			// to the ready message. Nothing else they send reaches the handling below.
			if isPrintWindow(window) {
				handlePrintWindowMessage(window, message)
				return
			}
			quitGuard.HandleRawMessage(message)
			// The Pulse dashboard can be opened from the tray or the app menu
			// while ocode is in the background, so the page asks us to raise
			// and focus the window. Going the OTHER direction (shell → page) is
			// why this does not exist: see the ExecJS comment in buildAppMenu.
			if message == msgFocusWindow {
				if dw := mainWin.Load(); dw != nil && dw.window != nil {
					dw.window.Show()
					dw.window.Focus()
				}
			}
			// Terminal copies: a program's OSC 52 write arrives over the
			// terminal websocket, outside any user gesture, so WKWebView refuses
			// navigator.clipboard and execCommand("copy") alike. The shell's
			// native clipboard has no gesture rule (see writePageClipboard).
			if dw := mainWin.Load(); dw != nil {
				if text, ok := pageClipboardText(message, origin, dw.host, dw.clipNonce); ok {
					writePageClipboard(text)
				}
				// Print documents stream as start → chunk* → end messages; the
				// print window opens only after the whole document arrives.
				handlePrintDocumentMessage(window, message, origin, dw.host, dw.clipNonce)
				// External links: the SPA is served by ocode's own HTTP server, so
				// it cannot import the Wails runtime module (see the handshake note
				// in App.tsx) and asks the shell to open the URL in the system
				// browser over this same bridge. The request is authenticated
				// exactly like a clipboard write or print request: a frame outside
				// the ocode page cannot make the shell open a URL, and a stale
				// nonce (a page from before a relaunch) is refused.
				if raw, ok := pageOpenExternalURL(message, origin, dw.host, dw.clipNonce); ok {
					openExternalURL(raw)
				}
				// The desktop save streams as start → chunk* → end messages,
				// each handled and acked to the page by handleSaveMessage.
				handleSaveMessage(window, message, origin, dw.host, dw.clipNonce)
			} else if strings.HasPrefix(message, msgClipboardWrite) {
				log.Printf("ocode-desktop: refused clipboard write: window not ready")
			} else if strings.HasPrefix(message, msgPrintDocumentStart) ||
				strings.HasPrefix(message, msgPrintDocumentChunk) ||
				strings.HasPrefix(message, msgPrintDocumentEnd) {
				log.Printf("ocode-desktop: refused print request: window not ready")
			} else if strings.HasPrefix(message, msgOpenExternal) {
				log.Printf("ocode-desktop: refused external URL: window not ready")
			} else if strings.HasPrefix(message, msgSaveFileStart) ||
				strings.HasPrefix(message, msgSaveFileChunk) ||
				strings.HasPrefix(message, msgSaveFileEnd) {
				log.Printf("ocode-desktop: refused save file: window not ready")
			}
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.ocode.desktop",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				log.Printf("ocode-desktop: second instance launch blocked (args %q), focusing existing window", data.Args)
				dw := mainWin.Load()
				if dw == nil {
					return
				}
				if id := sessionIDFromArgs(data.Args); id != "" {
					dw.window.SetURL(dw.sessionURL(id))
				}
				dw.window.UnMinimise()
				dw.window.Show()
				dw.window.Focus()
			},
		},
	})

	// Resolve the working directory the server anchors relative paths to.
	// A Finder/Dock-launched .app starts with cwd "/"; the old fallback used
	// $HOME which is a huge tree that triggers macOS TCC prompts (Documents,
	// Desktop, Downloads) when the file tree or LSP walker scans it. Instead
	// reuse the most-recent saved project, or a small safe dir
	// (~/.local/share/ocode) on fresh installs.
	workDir, err := os.Getwd()
	if err != nil || desktop.IsUnsafeDesktopRoot(workDir) {
		fb := desktop.ResolveFallbackWorkDir()
		if err != nil {
			log.Printf("ocode-desktop: cwd error %v, using fallback workDir %q", err, fb)
		} else {
			log.Printf("ocode-desktop: unsafe cwd %q, using fallback workDir %q", workDir, fb)
		}
		workDir = fb
	}

	// Register the embedded skills/plugins so the server can serve them even
	// when no disk copy exists. The assets are copied into embedded-assets/ by
	// the build (make desktop); a bare `go build` embeds only the placeholder
	// and the fallback becomes a no-op.
	assetsSub, _ := fs.Sub(embeddedAssets, "embedded-assets")
	skill.SetBundledFS(assetsSub)
	bundled.SetEmbeddedSkills(embeddedAssets)
	bundled.SetEmbeddedPlugins(embeddedAssets)
	if err := bundled.EnsureExtracted(); err != nil {
		log.Printf("ocode-desktop: bundled asset extraction failed: %v", err)
	}
	if assetsSub != nil {
		agent.SetBundledModelConfigFS(assetsSub)
	}

	// Boot the ocode API server. If a remote SSH workspace is saved
	// on disk, connect to it; otherwise start locally.
	var (
		handle  *desktop.Handle
		bootErr error
	)
	if certErr != nil {
		bootErr = fmt.Errorf("local TLS certificate: %w", certErr)
	} else if cfg, err := desktop.LoadWorkspaceConfig(); err == nil && cfg.Mode == desktop.WorkspaceRemoteSSH && cfg.TargetHost != "" {
		log.Printf("ocode-desktop: booting remote workspace %s:%d %s", cfg.TargetHost, cfg.TargetPort, cfg.RemotePath)
		target := remote.Target{Kind: remote.KindSSH, Host: cfg.TargetHost, User: ""}
		ws, err := desktop.OpenRemoteWorkspace(target, cfg.RemotePath)
		if err != nil {
			bootErr = fmt.Errorf("open remote workspace: %w", err)
		} else {
			handle, bootErr = desktop.StartServer(web.FS(), workDir, ws.Remote, localCert)
			if bootErr == nil {
				// Persist the target for reconnect on next launch.
				_ = desktop.SaveWorkspaceConfig(desktop.WorkspaceConfig{
					Mode:       desktop.WorkspaceRemoteSSH,
					TargetHost: cfg.TargetHost,
					RemotePath: cfg.RemotePath,
				})
			}
		}
	} else {
		handle, bootErr = desktop.StartServer(web.FS(), workDir, nil, localCert)
	}
	if bootErr != nil {
		log.Printf("ocode-desktop: server boot failed: %v", bootErr)
	} else {
		log.Printf("ocode-desktop: server running at %s", handle.URL)
		// Attach a scheduler.Service so the `cron` tool is available in
		// agent sessions created in the desktop-hosted server, and /api/cron
		// routes are live. This is the desktop counterpart of the
		// schedulerSetup() hook in cmd/ocode's serve/web paths.
		// Skipped in remote mode (handle.Srv == nil) — scheduler runs on the remote server.
		if handle.Srv != nil {
			desktop.AttachScheduler(handle.Srv, workDir)
		}
	}

	// The Wails app (badge + notification services) was created above, ahead
	// of the server boot, so the single-instance check runs first. The
	// notifier is only created when supported: on macOS, touching
	// UNUserNotificationCenter from a non-.app binary aborts the process.
	if bootErr != nil {
		// Native dialog so a double-clicked .app surfaces the failure. Dialog
		// dispatch requires the Wails main-thread run loop, which only starts
		// inside app.Run() below — calling Show() any earlier dereferences a
		// nil dispatcher and crashes the whole process instead of reporting
		// the error. events.Common.ApplicationStarted fires once that loop is
		// live, so the dialog is deferred to there and the app quits after.
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			app.Dialog.Error().
				SetTitle("ocode failed to start").
				SetMessage(bootErr.Error()).
				Show()
			app.Quit()
		})
		if err := app.Run(); err != nil {
			log.Printf("ocode-desktop: app run error: %v", err)
		}
		os.Exit(1)
	}

	// Per-launch secret the page must echo on every clipboard write (see
	// pageClipboardText). It rides in the window URL as ?clip=.
	clipNonceBytes := make([]byte, 16)
	if _, err := rand.Read(clipNonceBytes); err != nil {
		log.Printf("ocode-desktop: generate clipboard nonce: %v", err)
		os.Exit(1)
	}
	clipNonce := hex.EncodeToString(clipNonceBytes)

	// Build the webview URL with the auth token (same ?token= param the TUI /rc
	// command and EventSource use) and the stable windowId.
	appURL := fmt.Sprintf("%s/?token=%s&windowId=%s&clip=%s", handle.URL, handle.Token, desktopWindowName, clipNonce)
	sessionURL := func(id string) string {
		return fmt.Sprintf("%s/session/%s?token=%s&windowId=%s&clip=%s", handle.URL, url.PathEscape(id), handle.Token, desktopWindowName, clipNonce)
	}
	if sessionID != "" {
		appURL = sessionURL(sessionID)
	}

	// Determine desktop URL via env override (for dev hot-reload).
	desktopURL := appURL
	// First launch after the move to https: open the old http origin once so
	// the SPA can hand its localStorage to the https origin, which it then
	// redirects to (web/src/lib/desktopStorageMigration.ts).
	if handle.MigrateStorage {
		desktopURL = debugURLFor(appURL, handle) + "&migrateTo=" + url.QueryEscape(appURL+"&storageImport=1")
	}
	if devURL := os.Getenv("OCODE_DESKTOP_DEV_URL"); devURL != "" {
		log.Printf("ocode-desktop: using dev URL %s", devURL)
		parsed, err := url.Parse(devURL)
		if err == nil {
			q := parsed.Query()
			q.Set("windowId", desktopWindowName)
			q.Set("clip", clipNonce)
			// The desktop server boots with a random auth token that gates every
			// /api/* route. The webview SPA reads it from the ?token= query param
			// at load time and replays it as a Bearer header on every fetch. The
			// production URL (appURL) already carries it; the dev override must
			// too, or every API call (incl. /api/chat) returns 401 Unauthorized.
			if handle != nil {
				q.Set("token", handle.Token)
			}
			parsed.RawQuery = q.Encode()
			desktopURL = parsed.String()
		} else {
			desktopURL = devURL
		}
		if sessionID != "" {
			parsed, err := url.Parse(desktopURL)
			if err == nil {
				parsed.Path = strings.TrimRight(parsed.Path, "/") + "/session/" + url.PathEscape(sessionID)
				desktopURL = parsed.String()
			}
		}
	}

	// Create the main webview window. The native title bar always shows the
	// app name and version; the project name lives in the in-app top bar.
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      desktopWindowName,
		Title:     "ocode v" + version.Version,
		Width:     1280,
		Height:    800,
		MinWidth:  800,
		MinHeight: 600,
		URL:       desktopURL,
		Linux: application.LinuxWindow{
			Icon: appIcon,
		},
	})

	var desktopHost string
	if parsed, err := url.Parse(desktopURL); err == nil {
		desktopHost = parsed.Host
	}
	mainWin.Store(&desktopWindow{window: window, sessionURL: sessionURL, host: desktopHost, clipNonce: clipNonce})

	// Set up the application menu. The Wails default binds CmdOrCtrl+W to
	// "Close Window" (which on this single-window shell quits the whole app)
	// and CmdOrCtrl+Q to an unconfirmed quit. ocode sessions are web tabs, so
	// Cmd/Ctrl+W is deliberately left unbound — the key reaches the webview,
	// which closes the active session tab — and Cmd/Ctrl+Q asks for
	// confirmation before quitting. The menu needs the window reference for
	// the confirmation dialog, so it is built after window creation.
	app.Menu.SetApplicationMenu(buildAppMenu(app, window, handle, quitGuard))

	// Refuse a user-initiated window close while the web UI reports unsaved
	// editor drafts it could not persist. RegisterHook runs BEFORE Wails'
	// internal WindowClosing listener (which destroys the window); a hook
	// Cancel() skips that listener, so the window stays open. An
	// OnWindowEvent listener runs too late — it would only run after the
	// window was already destroyed.
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if blocked, reason := quitGuard.Blocked(); blocked {
			event.Cancel()
			notifyQuitBlocked(window, reason)
		}
	})

	// Closing the window quits the app. Without this, the system tray below
	// keeps the process (and its in-process server) alive after the window
	// closes — surprising on macOS where closing the last window normally
	// terminates a non-tray app.
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		showQuittingIndicator(window)
		app.Quit()
	})

	// After a rebuild, macOS invalidates the TCC grants the app previously held
	// (they are keyed to the code signature), so the file tree, terminal, and
	// computer-use tool silently lose access. Once the UI is up, re-request
	// every grant the user enabled — the startup reconcile. It runs off the UI
	// thread because each request can block on an OS consent dialog.
	var sysPermReconcileOnce sync.Once
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		enableWebInspector(window)
		sysPermReconcileOnce.Do(func() {
			crashguard.Go(func() {
				results := handle.Srv.ReconcileSystemPermissions(context.Background())
				if len(results) == 0 {
					return
				}
				log.Printf("ocode-desktop: re-requested %d enabled OS permission(s) after startup", len(results))
				for _, res := range results {
					log.Printf("ocode-desktop: permission %s: %s (%s)", res.ID, res.Status, res.Message)
				}
				if notifier != nil {
					if err := notifier.SendNotification(notifications.NotificationOptions{
						ID:    "system-permissions-reconcile",
						Title: "ocode re-requested OS permissions",
						Body:  fmt.Sprintf("%d permission(s) need approval after this build", len(results)),
					}); err != nil {
						log.Printf("ocode-desktop: send system-permissions notification: %v", err)
					}
				}
			})
		})
	})

	// System tray for show/hide and quit.
	tray := app.SystemTray.New()
	tray.SetLabel("ocode")
	tray.SetIcon(appIcon)
	tray.SetMenu(application.NewMenuFromItems(
		application.NewMenuItem("Show ocode").OnClick(func(ctx *application.Context) {
			window.Show()
			window.Focus()
		}),
		// The Pulse dashboard (cross-project live sessions). Raised here because
		// the tray is the one surface available when the window is hidden, and
		// the dock badge it mirrors (running + needs-permission counts) is
		// exactly what this view answers.
		//
		// NOTE: there is deliberately no dock-BADGE-click handler. Wails
		// v3.2.0's dock service is still display-only
		// (SetBadge/SetCustomBadge/RemoveBadge), and the only dock event
		// (`Mac.ApplicationShouldHandleReopen`) fires for a click anywhere on
		// the dock icon — Wails already consumes it to reveal hidden windows,
		// and there is no badge-vs-icon distinction. This tray item is the
		// reachable equivalent.
		application.NewMenuItem("Open Pulse").OnClick(func(ctx *application.Context) {
			window.Show()
			window.Focus()
			openPulseInPage(window)
		}),
		// Quick Panel: a separate native FluidUI window listing live sessions. It
		// is created on this click, never before app.Run, and is not attached to
		// the tray icon. Closing it closes only that window.
		application.NewMenuItem("Quick Panel").OnClick(func(ctx *application.Context) {
			openQuickPanel(app, window, handle)
		}),
		// Web inspector for debugging the frontend. Also available from the
		// native menu bar (View → Open Developer Tools, ⌥⌘I) in non-production
		// builds; the tray entry makes it discoverable. On macOS this only works
		// when Wails' private-API bridge is compiled in — the desktop build
		// targets pass -tags private_mac_apis (see DESKTOP_TAGS in the Makefile),
		// and when enableWebInspector has run (WindowRuntimeReady); otherwise
		// OpenDevTools is a silent no-op.
		application.NewMenuItem("Open DevTools").OnClick(func(ctx *application.Context) {
			window.OpenDevTools()
		}),
		// The desktop shell runs on WKWebView (macOS)/WebKitGTK (Linux), neither
		// of which exposes Chrome DevTools Protocol — CDP-based tools (Playwright,
		// claude-in-chrome, htrcli) cannot attach to this window directly. The
		// same port also serves plain HTTP, so pointing a real Chromium-based
		// browser at the http form of the URL (token included, since every
		// /api/* route requires it) gets full CDP support against an
		// otherwise-identical UI without tripping over the pinned certificate.
		application.NewMenuItem("Copy Debug URL").OnClick(func(ctx *application.Context) {
			app.Clipboard.SetText(debugURLFor(desktopURL, handle))
		}),
		application.NewMenuItemSeparator(),
		application.NewMenuItem("Share Session…").OnClick(func(ctx *application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:share-session"))`)
		}),
		application.NewMenuItem("Share Entire Desktop…").OnClick(func(ctx *application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:share-desktop"))`)
		}),
		application.NewMenuItemSeparator(),
		application.NewMenuItem("Quit").OnClick(func(ctx *application.Context) {
			confirmQuit(app, window, handle, quitGuard)
		}),
	))

	// Dock badge, notifications, and focus tracking driven by run state.
	wireNative(app.Context(), window, handle, notifier, dockSvc)

	// Graceful shutdown on quit: when the app quits (Cmd+Q, tray Quit, window
	// close), drain agent sessions and terminate any running terminal ptys
	// within a TTL. Wails runs OnShutdown synchronously on the main thread
	// before the process exits, so this blocks the quit only up to the timeout
	// and guarantees shells aren't slaughtered mid-command.
	app.OnShutdown(func() {
		timeout := desktopShutdownTimeout()
		// Arm the relaunch helper before the drain; its SIGKILL escalation sits
		// relaunchKillMargin past the TTL that bounds Srv.Shutdown below, so a
		// drain that uses its whole budget still gets to finish its teardown.
		if relaunchAfterQuit.Load() {
			if err := spawnRelaunchHelper(timeout); err != nil {
				log.Printf("restart: relaunch helper not started, the app will not reopen: %v", err)
			}
		}
		if handle == nil || handle.Srv == nil {
			return
		}
		window.SetTitle("ocode — Waiting for processes to gracefully shut down…")
		log.Printf("ocode-desktop: graceful shutdown (timeout %s)", timeout)
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		handle.Srv.Shutdown(ctx)
	})

	// Run the application (blocks until the window closes).
	if err := app.Run(); err != nil {
		log.Printf("ocode-desktop: app run error: %v", err)
	}
}

// desktopWindow is what the single-instance callback needs from the first
// instance once its window exists: the window to raise and how to build a
// session URL for a forwarded --session argument.
// msgFocusWindow is the page → shell message asking the native window to be
// raised and focused. It travels the minimal _wails.invoke bridge and lands in
// application.Options.RawMessageHandler.
//
// The reverse direction (shell → page) cannot use Wails' event system: the
// webview is served over plain http:// by ocode's own embed.FS-backed server,
// so the wails:// scheme handler that injects window._wails never runs and
// window.EmitEvent is a structural no-op. Shell → page is therefore an ExecJS
// CustomEvent (see openPulseInPage), and the event name is the contract.
const msgFocusWindow = "ocode:focus-window"

// msgOpenExternal is the page → shell message asking the OS to open an http(s)
// URL in the default browser. The wire format is msgOpenExternal + nonce + ":"
// + URL; the URL is deliberately never logged (it can carry a one-time token).
const msgOpenExternal = "ocode:open-external:"

// pageOpenExternalURL extracts the URL of an open-external message. It applies
// the same checks as pageClipboardText, so only the ocode page itself can make
// the shell open a URL in the system browser.
func pageOpenExternalURL(message string, origin *application.OriginInfo, appHost, nonce string) (string, bool) {
	return pageBridgePayload(message, msgOpenExternal, "external URL", origin, appHost, nonce)
}

// msgClipboardWrite is the page → shell message asking for text to be placed on
// the system clipboard. The text follows the prefix verbatim.
const msgClipboardWrite = "ocode:clipboard-write:"

// pageClipboardText extracts the text of a clipboard-write message. The page's
// own guard against unsolicited OSC 52 writes lives in TerminalPanel.tsx.
func pageClipboardText(message string, origin *application.OriginInfo, appHost, nonce string) (string, bool) {
	return pageBridgePayload(message, msgClipboardWrite, "clipboard write", origin, appHost, nonce)
}

// pageBridgePayload extracts the payload of a page → shell message that must be
// authenticated, such as a clipboard write, a print request or an external-URL
// open. The wire format is prefix + nonce + ":" + payload, and what names the
// request in refusal log lines. Only the ocode page itself may send one, and it
// must prove it holds the per-launch nonce (the ?clip= query param on the window
// URL). Two checks, both required:
//
//   - The nonce must match the one the window was opened with. A cross-origin
//     iframe cannot read the top window's location, so it never learns the
//     nonce. This closes the gap the host check leaves open on Linux.
//   - The host check: appHost is the host:port the window was opened on. A page
//     loaded in an iframe (embedded browser, preview) must not be able to reach
//     the clipboard, open print windows or open external URLs through the shell.
//     The host is compared rather than OriginInfo.IsMainFrame, which Wails fills
//     in only on darwin.
//     darwin and Windows report the sending frame's URL; Linux reports the
//     webview's top URL, so there the host check alone cannot tell an iframe apart.
func pageBridgePayload(message, prefix, what string, origin *application.OriginInfo, appHost, nonce string) (string, bool) {
	payload, ok := strings.CutPrefix(message, prefix)
	if !ok {
		return "", false
	}
	gotNonce, body, _ := strings.Cut(payload, ":")
	// An empty expected nonce must never match, so a window that somehow has
	// none refuses every request.
	if nonce == "" || subtle.ConstantTimeCompare([]byte(gotNonce), []byte(nonce)) != 1 {
		log.Printf("ocode-desktop: refused %s: bad nonce", what)
		return "", false
	}
	if body == "" {
		return "", false
	}
	if origin == nil {
		log.Printf("ocode-desktop: refused %s with no sender origin", what)
		return "", false
	}
	u, err := url.Parse(origin.Origin)
	if err != nil || appHost == "" || u.Host != appHost {
		log.Printf("ocode-desktop: refused %s from a frame outside the ocode page", what)
		return "", false
	}
	return body, true
}

// writePageClipboard sets the system clipboard. The text is deliberately never
// logged: it is whatever the user copied.
func writePageClipboard(text string) {
	app := application.Get()
	if app == nil {
		log.Printf("ocode-desktop: refused clipboard write: application not ready")
		return
	}
	if !app.Clipboard.SetText(text) {
		log.Printf("ocode-desktop: clipboard write of %d bytes failed", len(text))
	}
}

// openExternalURL opens raw in the user's default browser. It is the desktop
// counterpart of the web build's window.open: the SPA asks for it over the
// minimal _wails.invoke bridge because the full Wails runtime module is
// unavailable (see the handshake note in App.tsx).
//
// Only http(s) is accepted — the page must not be able to talk the shell into
// opening file:// or a custom scheme. The URL is deliberately never logged: it
// can carry a one-time token or signed query string.
func openExternalURL(raw string) {
	if !isAllowedExternalURL(raw) {
		log.Printf("ocode-desktop: refused external URL with unsupported scheme")
		return
	}
	app := application.Get()
	if app == nil {
		log.Printf("ocode-desktop: refused external URL: application not ready")
		return
	}
	if err := app.Browser.OpenURL(raw); err != nil {
		log.Printf("ocode-desktop: opening external URL failed: %v", err)
	}
}

// isAllowedExternalURL reports whether raw is a well-formed http/https URL.
// Split out from openExternalURL so the scheme guard is unit-testable without
// a running Wails application.
func isAllowedExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// openPulseInPage asks the loaded page to switch to the Pulse dashboard.
//
// ExecJS runs arbitrary JS in the page regardless of how it was loaded, so it
// works here where EmitEvent does not. dispatchEvent on a bare CustomEvent (no
// detail) keeps the two sides decoupled: the page is the only thing that knows
// what "open Pulse" means.
func openPulseInPage(window *application.WebviewWindow) {
	if window == nil {
		return
	}
	window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:open-pulse"))`)
}

type desktopWindow struct {
	window     *application.WebviewWindow
	sessionURL func(id string) string
	// host is the host:port the window was opened on, the only page allowed to
	// use the authenticated bridges — clipboard, print, save and external URLs
	// (see pageBridgePayload).
	host string
	// clipNonce is the per-launch secret in the window URL's ?clip= param; the
	// page must echo it on every authenticated bridge message (see
	// pageBridgePayload).
	clipNonce string
}

// sessionIDFromArgs extracts the -session/--session value from an argv (the
// last one wins). Shared by the first launch and the second-instance forward,
// so both resolve the requested session identically. Missing/empty values
// yield ""; the first launch separately rejects those with a usage error.
func sessionIDFromArgs(args []string) string {
	var id string
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "-session", "--session":
			if i+1 < len(args) && args[i+1] != "" {
				id = args[i+1]
			}
			i++
		}
	}
	return id
}

// desktopShutdownTimeout returns the maximum time the desktop app waits for a
// graceful shutdown before the process exits. It is the TTL that bounds the
// whole teardown: agent sessions drain and running terminals are SIGTERM'd then
// SIGKILL'd within this window. Override with OCODE_DESKTOP_SHUTDOWN_TIMEOUT
// (seconds). The default of 5s is long enough for terminals to flush and short
// enough that a quit never feels frozen; the sane range is 3–10s.
func desktopShutdownTimeout() time.Duration {
	const defaultTimeout = 5 * time.Second
	if v := os.Getenv("OCODE_DESKTOP_SHUTDOWN_TIMEOUT"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
			d := time.Duration(secs) * time.Second
			if d > 60*time.Second {
				d = 60 * time.Second
			}
			return d
		}
	}
	return defaultTimeout
}

// desktopWindowName is the stable per-window id threaded into the webview so the
// frontend binds per-window profile state (active profile, chat config) to this
// desktop window and survives webview reloads (the random per-tab id the web
// falls back to would otherwise reset on every reload). The Quick Panel sends
// the same id, so its sends bind to the same profile as the main window.
const desktopWindowName = "main"

// relaunchAfterQuit is set by restartDesktopApp just before it asks Wails to
// quit. OnShutdown reads it to arm the relaunch helper, so a helper exists only
// when the quit actually proceeds. ShouldQuit clears it when it refuses.
var relaunchAfterQuit atomic.Bool

// restartDesktopApp restarts the app through the normal graceful quit: Wails
// runs OnShutdown, which drains sessions within desktopShutdownTimeout, and only
// then does the relaunch helper reopen the bundle. Signalling the process
// directly would skip that drain and could drop in-flight session saves.
func restartDesktopApp(app *application.App, window *application.WebviewWindow, handle *desktop.Handle, quitGuard *desktop.QuitGuard) {
	if _, err := currentAppBundle(); err != nil {
		log.Printf("restart: %v", err)
		app.Dialog.Error().
			SetTitle("Restart unavailable").
			SetMessage(err.Error()).
			Show()
		return
	}
	if blocked, _ := quitGuard.Blocked(); blocked {
		confirmQuit(app, window, handle, quitGuard)
		return
	}
	relaunchAfterQuit.Store(true)
	showQuittingIndicator(window)
	app.Quit()
}

// currentAppBundle returns the .app bundle containing this executable. A go-run
// or bare-binary build sits outside any bundle; reopening an ancestor directory
// would be wrong, so that is an error rather than a guess.
func currentAppBundle() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	return appBundleFromExecutable(exe)
}

// appBundleFromExecutable maps <bundle>.app/Contents/MacOS/<binary> to <bundle>.app.
func appBundleFromExecutable(exe string) (string, error) {
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	bundle := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(bundle, ".app") {
		return "", fmt.Errorf("executable %s is not inside a .app bundle; restart needs the packaged app", exe)
	}
	return bundle, nil
}

// spawnRelaunchHelper starts the detached helper that reopens the bundle once
// this process has exited. It waits up to timeout + relaunchKillMargin (the
// graceful-drain TTL plus time for the post-drain teardown), then SIGKILLs the
// process and records that escalation in
// desktop.log. It is deliberately not routed through tool.ProcessSupervisor:
// the supervisor terminates its children on shutdown, and StartSupervised
// signals the child's process group, the opposite of what this helper needs.
//
// The helper MUST NOT be a child of this process. kill_tree walks the app's
// descendants with `pgrep -P`, so a helper still parented to the app could be
// reached by it. The worker is therefore started inside a subshell that the
// outer shell backgrounds and exits from, so it is reparented to launchd well
// before the escalation path can run.
//
// The pid, bundle, timeout and log path are passed as argv, never interpolated:
// Go's %q is a Go string literal, not shell-safe, and a path containing $ or a
// backtick would expand or command-substitute inside the shell.
// relaunchWorkerScript is the body of the detached relaunch helper. It takes
// the app pid, bundle path, graceful-shutdown timeout (seconds) and log path as
// positional parameters ($1..$4). Nothing is interpolated into it: Go's %q is a
// Go string literal, not shell-safe, and a path containing $ or a backtick
// would expand or command-substitute inside the shell.
const relaunchWorkerScript = `kill_tree() {
  for c in $(pgrep -P "$1" 2>/dev/null); do
    kill_tree "$c"
    kill "$c" 2>/dev/null || true
  done
}
waited=0
while kill -0 "$1" 2>/dev/null; do
  if [ "$waited" -ge "$3" ]; then
    printf '%s restart: still running after %ss graceful shutdown, sending SIGKILL\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$3" >> "$4"
    kill_tree "$1"
    kill -9 "$1" 2>/dev/null || true
    break
  fi
  sleep 1
  waited=$((waited + 1))
done
sleep 1
open "$2"
`

// relaunchHelperArgv builds the argv for /bin/sh that runs the relaunch worker
// in a backgrounded subshell, so it is reparented to launchd and is never a
// descendant of the app it signals. The pid, bundle, timeout and log path are
// passed as ARGV, never interpolated into the script (see relaunchWorkerScript).
func relaunchHelperArgv(pid int, bundle string, timeout time.Duration, logPath string) []string {
	return []string{
		"-c", "( " + relaunchWorkerScript + " ) &", "sh",
		strconv.Itoa(pid), bundle, strconv.Itoa(int(timeout / time.Second)), logPath,
	}
}

// relaunchKillMargin is how long past the graceful-drain TTL the helper waits
// before SIGKILL. The helper is armed before the drain starts and the drain may
// use its full TTL, so an equal deadline would kill the app mid-teardown
// (session flush, window close) at the same instant the drain gives up.
const relaunchKillMargin = 10 * time.Second

func spawnRelaunchHelper(timeout time.Duration) error {
	bundle, err := currentAppBundle()
	if err != nil {
		return err
	}
	logDir, err := paths.LogsDir()
	if err != nil {
		return fmt.Errorf("resolve logs dir: %w", err)
	}
	// ( … ) & reparents the worker to launchd; the outer shell exits at once.
	cmd := exec.Command("/bin/sh", relaunchHelperArgv(os.Getpid(), bundle, timeout+relaunchKillMargin, filepath.Join(logDir, desktopLogName))...)
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err == nil {
		cmd.Stdin = devNull
		cmd.Stdout = devNull
		cmd.Stderr = devNull
	} else {
		log.Printf("restart: open %s: %v", os.DevNull, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("spawn helper: %w", err)
	}
	// Reap the short-lived outer shell so it does not linger as a zombie.
	go func() { _ = cmd.Wait() }()
	return nil
}

// buildAppMenu builds the native application menu. It differs from the Wails
// default in two deliberate ways:
//
//   - CmdOrCtrl+W is NOT bound to any menu item. The default binds it to
//     "Close Window", which on this single-window shell quits the whole app
//     (WindowClosing → app.Quit). Desktop sessions are web tabs, so the key
//     is left to fall through to the webview, where the frontend closes the
//     active session tab instead. The frontend handles it in useKeyboard.
//
//   - CmdOrCtrl+Q (Quit) shows a native confirmation dialog first; the app
//     only quits when the user confirms, so a stray ⌘Q cannot kill the app
//     (and its in-process agent server) by accident.
//
// The standard Edit/View/Window menus are kept for text editing (Cmd+C/V),
// reload/devtools, and window management. The View menu's developer-tools item
// depends on the macOS build tag documented at DESKTOP_TAGS in the Makefile.
func buildAppMenu(app *application.App, window *application.WebviewWindow, handle *desktop.Handle, quitGuard *desktop.QuitGuard) *application.Menu {
	menu := application.NewMenu()
	quitHandler := rapidQuitHandler(app, window, handle, quitGuard)

	// macOS application menu (first menu, named after the app).
	if runtime.GOOS == "darwin" {
		appMenu := menu.AddSubmenu("ocode")
		appMenu.AddRole(application.About)
		appMenu.AddSeparator()
		appMenu.Add("Settings…").
			SetAccelerator("CmdOrCtrl+,").
			OnClick(func(*application.Context) {
				window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:open-settings"))`)
			})
		// Pulse dashboard. CmdOrCtrl+Shift+J, not plain Cmd+J: the app menu
		// accelerator is consumed by the native menu before the webview ever
		// sees the key, so binding plain Cmd+J here would take the in-app
		// toggle away. This mirrors the Settings accelerator style (+Shift for
		// the app-level variant).
		appMenu.Add("Dashboard…").
			SetAccelerator("CmdOrCtrl+Shift+J").
			OnClick(func(*application.Context) {
				// See the Settings comment in buildAppMenu: ExecJS is the only
				// shell → page transport available to a plain-http webview.
				openPulseInPage(window)
			})
		appMenu.AddSeparator()
		appMenu.AddRole(application.ServicesMenu)
		appMenu.AddSeparator()
		appMenu.AddRole(application.Hide)
		appMenu.AddRole(application.HideOthers)
		appMenu.AddRole(application.UnHide)
		appMenu.AddSeparator()
		appMenu.Add("Restart ocode").
			OnClick(func(*application.Context) {
				restartDesktopApp(app, window, handle, quitGuard)
			})
		appMenu.AddSeparator()
		appMenu.Add("Quit ocode").
			SetAccelerator("CmdOrCtrl+q").
			OnClick(func(*application.Context) {
				quitHandler()
			})
	} else {
		// Windows/Linux: Settings + Quit live in the File menu.
		fileMenu := menu.AddSubmenu("File")
		fileMenu.Add("Settings…").
			SetAccelerator("CmdOrCtrl+,").
			OnClick(func(*application.Context) {
				window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:open-settings"))`)
			})
		fileMenu.Add("Dashboard…").
			SetAccelerator("CmdOrCtrl+Shift+J").
			OnClick(func(*application.Context) {
				openPulseInPage(window)
			})
		fileMenu.AddSeparator()
		// "Restart ocode" is deliberately macOS-only (see restartDesktopApp:
		// /bin/sh + `open` + a bundle path); it is not offered here.
		fileMenu.Add("Quit ocode").
			SetAccelerator("CmdOrCtrl+q").
			OnClick(func(*application.Context) {
				quitHandler()
			})
	}

	// Standard Edit menu (Cmd+C/V/X/A/Z for webview text fields).
	menu.AddRole(application.EditMenu)

	// View menu (reload, devtools, zoom, fullscreen). Wails adds "Open Developer
	// Tools" (⌥⌘I) here in non-production builds, but on macOS its handler is a
	// no-op unless the binary was built with -tags private_mac_apis
	// (DESKTOP_TAGS in the Makefile) and enableWebInspector has run.
	menu.AddRole(application.ViewMenu)

	// Share menu — native entry points for remote-control / desktop sharing.
	// Mirrors TUI's /rc (share session) and surfaces the already-running
	// desktop server URL (share entire desktop). The handlers dispatch DOM
	// CustomEvents to the React frontend (same mechanism as Settings…) so the
	// SPA can show the share dialog / copy the token URL without duplicating
	// dialog logic in Go.
	//
	// The URL those dialogs build carries the DURABLE share token
	// (internal/desktop.ShareTokenStore), not this launch's token, so a link
	// already in someone's hands keeps working across restarts. That makes
	// revocation the counterpart: "Reset Share Token…" rotates it, which
	// invalidates every outstanding link immediately while leaving this
	// window's own session untouched.
	shareMenu := menu.AddSubmenu("Share")
	shareMenu.Add("Share Session…").
		SetAccelerator("CmdOrCtrl+Shift+S").
		OnClick(func(*application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:share-session"))`)
		})
	shareMenu.Add("Share Entire Desktop…").
		OnClick(func(*application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:share-desktop"))`)
		})
	shareMenu.AddSeparator()
	shareMenu.Add("Copy Desktop URL").
		OnClick(func(*application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:copy-desktop-url"))`)
		})
	shareMenu.Add("Reset Share Token…").
		OnClick(func(*application.Context) {
			window.ExecJS(`window.dispatchEvent(new CustomEvent("ocode:reset-share-token"))`)
		})

	// Window menu. The macOS role is fine (Minimise/Zoom/Front, no Cmd+W).
	// On Windows/Linux the default role adds "Close Window" bound to Cmd+W,
	// which we must not bind — build it manually without that item.
	if runtime.GOOS == "darwin" {
		menu.AddRole(application.WindowMenu)
	} else {
		winMenu := menu.AddSubmenu("Window")
		winMenu.AddRole(application.Minimise)
		winMenu.AddRole(application.Zoom)
	}

	return menu
}

// rapidQuitThreshold is the window within which a second CmdOrCtrl+Q is
// treated as deliberate double-tap-to-quit, bypassing the confirmation
// dialog. A single press still confirms, so an accidental shortcut remains
// protected by the confirmation dialog.
const rapidQuitThreshold = 1500 * time.Millisecond

// rapidQuitHandler returns a quit handler that quits immediately if invoked
// twice within rapidQuitThreshold, and otherwise shows the confirmation
// dialog (see confirmQuit).
func rapidQuitHandler(app *application.App, window *application.WebviewWindow, handle *desktop.Handle, quitGuard *desktop.QuitGuard) func() {
	var mu sync.Mutex
	var lastPress time.Time
	return func() {
		mu.Lock()
		now := time.Now()
		rapid := !lastPress.IsZero() && now.Sub(lastPress) < rapidQuitThreshold
		lastPress = now
		mu.Unlock()

		// The rapid double-⌘Q bypass must not defeat the unsaved-work guard:
		// route it through the confirmation dialog so the user is told why and
		// can still cancel.
		if blocked, _ := quitGuard.Blocked(); blocked {
			confirmQuit(app, window, handle, quitGuard)
			return
		}

		if rapid {
			showQuittingIndicator(window)
			app.Quit()
			return
		}
		confirmQuit(app, window, handle, quitGuard)
	}
}

// confirmQuit asks for explicit confirmation before quitting. Quit is
// cancelled by default (Enter/Escape dismisses safely); the app only exits
// when the user clicks the "Quit" button.
func confirmQuit(app *application.App, window *application.WebviewWindow, handle *desktop.Handle, quitGuard *desktop.QuitGuard) {
	// The web UI is holding editor edits that are not in its local draft yet
	// (a write still in flight, or a write that failed), so quit is refused
	// (ShouldQuit / the WindowClosing hook). Give the user an explicit escape
	// hatch that discards them, matching the editor's own Discard affordance.
	// The preamble stays state-neutral because Go cannot tell the two apart —
	// the web appends the specific reason.
	if blocked, reason := quitGuard.Blocked(); blocked {
		message := "Some editor changes aren't in the local draft yet, so ocode won't quit. Wait a moment for them to be written, or save the file(s) to disk."
		if reason != "" {
			message += "\n\n" + reason
		}
		dlg := app.Dialog.Question().
			SetTitle("Unsaved changes — can't quit").
			SetMessage(message).
			AttachToWindow(window)
		keep := dlg.AddButton("Keep editing")
		keep.SetAsCancel()
		keep.SetAsDefault()
		dlg.AddButton("Quit anyway").OnClick(func() {
			quitGuard.Clear()
			showQuittingIndicator(window)
			app.Quit()
		})
		dlg.Show()
		return
	}

	message := "Are you sure you want to quit ocode?"
	title := "Quit ocode?"
	buttonLabel := "Quit"

	// Build graceful-shutdown status from the live server state.
	if handle != nil && handle.Srv != nil {
		runs := handle.Srv.RunStates()
		pendingAsks := handle.Srv.PendingPermissionAsks()
		activeRuns := 0
		runNames := []string{}
		for _, r := range runs {
			if !r.Ended && !r.Failed {
				activeRuns++
				runNames = append(runNames, r.Name)
			}
		}
		if activeRuns > 0 || pendingAsks > 0 {
			title = "Graceful shutdown — still working"
			buttonLabel = "Force Close"
			parts := []string{}
			if activeRuns > 0 {
				parts = append(parts, fmt.Sprintf("%d active agent run(s)", activeRuns))
				for _, n := range runNames {
					if n != "" {
						parts = append(parts, fmt.Sprintf("  • %s", n))
					}
				}
			}
			if pendingAsks > 0 {
				parts = append(parts, fmt.Sprintf("%d session(s) waiting for permission approval", pendingAsks))
			}
			message = strings.Join(parts, "\n")
		}
	}

	dlg := app.Dialog.Question().
		SetTitle(title).
		SetMessage(message).
		AttachToWindow(window)
	cancel := dlg.AddButton("Cancel")
	cancel.SetAsCancel()
	cancel.SetAsDefault()
	dlg.AddButton(buttonLabel).OnClick(func() {
		showQuittingIndicator(window)
		app.Quit()
	})
	dlg.Show()
}

// localCertBrowserArgs is WebView2's certificate pin: Chromium's
// --ignore-certificate-errors-spki-list exempts only this key. Nil when the
// certificate could not be created (boot then fails with a dialog).
func localCertBrowserArgs(cert *server.LocalCert) []string {
	if cert == nil {
		return nil
	}
	return []string{"--ignore-certificate-errors-spki-list=" + cert.SPKISHA256}
}

// debugURLFor maps the webview's https URL to the same path on the plain-HTTP
// side of the port, which an external browser can open without the pinned
// certificate. A dev-override URL (OCODE_DESKTOP_DEV_URL) is returned as is.
func debugURLFor(webviewURL string, handle *desktop.Handle) string {
	if rest, ok := strings.CutPrefix(webviewURL, handle.URL); ok {
		return handle.HTTPURL + rest
	}
	return webviewURL
}

// desktopLogName is this process's file in the shared paths.LogsDir(), next to
// the TUI's tui-crash.log / compact.log / tokens.log.
const desktopLogName = "desktop.log"

// desktopLogMaxBytes is the rotation cap (one previous generation is kept as
// desktop.log.1).
const desktopLogMaxBytes = 5 << 20

// installDesktopLog sends the standard logger — and with it slog's default
// handler, which writes through it — to desktop.log as well as stderr. A
// double-clicked .app has fd 2 on /dev/null, so without this every server
// log line (git failures, storage migration, boot errors) is lost.
func installDesktopLog() {
	dir, err := paths.LogsDir()
	if err != nil {
		log.Printf("ocode-desktop: file logging disabled (logs dir: %v)", err)
		return
	}
	w, err := logfile.Open(filepath.Join(dir, desktopLogName), desktopLogMaxBytes)
	if err != nil {
		log.Printf("ocode-desktop: file logging disabled: %v", err)
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, w))
	log.Printf("ocode-desktop: logging to %s (pid %d)", filepath.Join(dir, desktopLogName), os.Getpid())
}
