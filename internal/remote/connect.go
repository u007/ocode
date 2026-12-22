package remote

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/version"
)

// ConnectOptions configures a single `ocode remote` invocation.
type ConnectOptions struct {
	Target Target
	// Path is the remote project directory, verbatim (remote-side "~"
	// expansion applies since it's passed through a shell command).
	// Callers resolve the "omitted → recent project, else $HOME" default
	// before calling Connect — Connect itself always launches into a
	// concrete path.
	Path string
	// NoSync skips the credential/config sync stage entirely.
	NoSync bool
	// ModuleDir overrides cross-compile source-root detection (tests only;
	// "" auto-detects from the running executable / cwd).
	ModuleDir string
	// Out receives staged progress; nil defaults to os.Stdout.
	Out io.Writer
	// PortMapHook, when set, is consulted by ConnectWeb (KindSSH targets
	// only — see PortMapHook doc) to auto-start persisted extra port
	// forwards and to run "/port ..." commands typed at the foreground
	// wait prompt. nil means no port-map support (Connect/plain TUI mode
	// never sets it; there is no local tunnel to manage there).
	PortMapHook PortMapHook
	// OnEstablished, when non-nil, is called exactly once as soon as the
	// remote host is confirmed usable — immediately after the shared
	// prepare stages (reachability, platform detect, ensure-binary,
	// credential sync) succeed, before any launch/tunnel/browser stage.
	// It is NOT called when prepare fails.
	//
	// This is the boundary between "this host is real" and "something
	// later went wrong": everything past it (multiplexer detection, remote
	// server start, tunnel setup, the foreground wait, or the user simply
	// hitting Ctrl-C) can fail for reasons that still leave a genuine
	// project worth remembering. Callers that persist a project entry use
	// this to tell a deliberate disconnect (keep the entry) apart from a
	// host that was never reachable (persist nothing).
	OnEstablished func()
}

// Connect runs the full Phase-1 connect flow: reachability, platform
// detect, ensure binary, credential sync, multiplex detect, launch. It
// blocks until the remote TUI exits (or the connection drops). See
// docs/superpowers/specs/2026-08-29-remote-ssh/02-phase1-connect.md.
func Connect(opts ConnectOptions) error {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if opts.Path == "" {
		return fmt.Errorf("internal error: Connect requires a resolved Path")
	}

	progress := NewProgress(out, fmt.Sprintf("Connecting to %s…", opts.Target.String()))
	transport, sup, err := runPrepareStages(opts, progress)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sup.Shutdown(ctx)
	}()
	if err != nil {
		return err
	}
	if opts.OnEstablished != nil {
		opts.OnEstablished()
	}

	progress.Start("multiplex", "checking for tmux/screen")
	mux := DetectMultiplexer(transport)
	if warn := ResumeWarning(mux); warn != "" {
		progress.Warn(warn)
	} else {
		progress.Done(mux.String())
	}

	progress.Start("launch", "launching remote TUI")
	remoteCmd := shellQuotePath(RemoteBinaryPath(version.Version)) + " " + shellQuotePath(opts.Path)
	launchCmd := WrapLaunch(mux, opts.Path, remoteCmd)
	progress.Done("")

	return transport.ExecInteractive(launchCmd)
}

// runPrepareStages executes the shared reachability → platform-detect →
// ensure-binary → credential-sync stages (1-4 of the spec's numbering; TUI
// mode additionally runs multiplex-detect as its own stage 5, web mode
// never does — see 01-architecture.md "Session resume on disconnect").
// Returns the constructed Transport plus the supervisor it was built with,
// so ConnectWeb can register the tunnel process on the same supervisor
// (and Connect can pass it through to ExecInteractive unchanged, exactly
// as before this refactor). The caller owns shutting the supervisor down.
func runPrepareStages(opts ConnectOptions, progress *Progress) (Transport, *tool.ProcessSupervisor, error) {
	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{})
	transport, err := newTransportForTarget(opts.Target, sup)
	if err != nil {
		progress.Fail(err, "")
		return nil, sup, err
	}

	progress.Start("reachable", transport.Describe()+" reachable")
	if res, err := transport.Exec("true"); err != nil {
		progress.Fail(namedError("reachable", transport.Describe(), res.Stderr, err), "check the host, your ssh_config, and known_hosts")
		return nil, sup, err
	}
	progress.Done("")

	progress.Start("platform", "platform detect")
	goos, goarch, err := DetectPlatform(transport)
	if err != nil {
		progress.Fail(err, "")
		return nil, sup, err
	}
	progress.Done(goos + "/" + goarch)

	ver := version.Version
	if BinaryExists(transport, ver) {
		progress.Start("build", fmt.Sprintf("ocode v%s", ver))
		progress.Done("already installed")
	} else {
		progress.Start("build", fmt.Sprintf("preparing ocode v%s for %s/%s", ver, goos, goarch))
		build, err := PrepareLocalBuild(goos, goarch, opts.ModuleDir)
		if err != nil {
			progress.Fail(err, "rebuild with make desktop-app, or install Go and run from an ocode source checkout")
			return nil, sup, err
		}
		if !build.Reused {
			defer os.Remove(build.Path)
			progress.Done("cross-compiled")
		} else {
			progress.Done("reused local binary")
		}

		progress.Start("upload", "uploading")
		if err := UploadBinary(transport, ver, build.Path); err != nil {
			progress.Fail(err, "")
			return nil, sup, err
		}
		progress.Done("")

		progress.Start("verify", "installing + verifying")
		if err := ActivateAndVerify(transport, ver); err != nil {
			progress.Fail(err, "")
			return nil, sup, err
		}
		progress.Done("")

		_ = GCVersions(transport)
	}

	progress.Start("htrcli", "htrcli")
	htrcli, err := EnsureHTRCli(transport, goos, goarch)
	switch {
	case err != nil:
		progress.Fail(err, "")
		return nil, sup, err
	case htrcli.Digest == "":
		progress.Warn("no bundled build for " + goos + "/" + goarch)
	case htrcli.Installed:
		progress.Done("installed " + htrcli.Version + " sha256:" + htrcli.Digest[:12])
	default:
		progress.Done("up to date " + htrcli.Version + " sha256:" + htrcli.Digest[:12])
	}

	// velo is optional: a host with its own velo keeps it, and a failure here
	// must never block the connection. The watcher reports unavailable later.
	progress.Start("velo", "velo")
	if err := EnsureVelo(transport, goos, goarch); err != nil {
		log.Printf("remote velo: %v", err)
		progress.Warn("not installed: " + err.Error())
	} else {
		progress.Done("")
	}

	if opts.NoSync {
		progress.Start("sync", "credentials synced")
		progress.Warn("skipped (--no-sync)")
	} else if err := runSyncStage(progress, transport, opts.Target.String(), ver, false); err != nil {
		// Deliberately non-fatal here: the CLI proceeds with an out-of-date or
		// partially synced host and the user can fix it, whereas a web/desktop
		// session cannot (RemoteWorkspace.Connect makes it fatal). runSyncStage
		// already surfaced err, including the remote's stderr, through
		// progress.Warn — this only discards the RETURN value.
		_ = err
	}

	return transport, sup, nil
}

// newTransportForTarget is a var so tests can drive runPrepareStages (and with
// it the OnEstablished boundary) through a fakeTransport, with no real ssh
// process ever spawned. Production leaves it as the constructor below.
var newTransportForTarget = func(t Target, sup *tool.ProcessSupervisor) (Transport, error) {
	if err := validateTargetOS(t.Kind, runtime.GOOS); err != nil {
		return nil, err
	}
	switch t.Kind {
	case KindWSL:
		return NewWSLTransport(t.Distro, sup), nil
	default:
		return NewSSHTransport(t, sup), nil
	}
}

// TransportForTarget builds the kind-appropriate Transport for t (nil
// supervisor), validating that the target's transport is usable on this OS.
// It is the exported form of newTransportForTarget for callers outside this
// package — notably internal/server's remote shell probe, which must reach a
// WSL distro via wsl.exe rather than assuming ssh.
func TransportForTarget(t Target) (Transport, error) {
	return newTransportForTarget(t, nil)
}

// ConnectWeb runs the shared prepare stages, then discovers-or-launches a
// detached remote server, tunnels it to a local port (skipped for WSL —
// Windows forwards WSL2 localhost natively), and opens the browser with a
// one-time token in the URL fragment. Unlike Connect, it does not block on
// the remote process: it blocks supervising the local tunnel (SSH targets)
// until the user disconnects (Ctrl-C) or the tunnel dies. The remote server
// itself is a detached long-lived process and outlives this call by design.
func ConnectWeb(opts ConnectOptions) error {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if opts.Path == "" {
		return fmt.Errorf("internal error: ConnectWeb requires a resolved Path")
	}

	progress := NewProgress(out, fmt.Sprintf("Connecting to %s (web)…", opts.Target.String()))
	transport, sup, err := runPrepareStages(opts, progress)
	// Mirror Connect's pattern exactly: the defer is registered before the
	// err check, right after sup exists, so every return path below —
	// prepare-stage failure included — shuts it down, not just the one
	// failure path that used to have its own explicit shutdownSupervisor
	// call. ProcessSupervisor.Shutdown is idempotent (a second call just
	// waits on the same in-flight/finished shutdown) and a no-op with no
	// registered children, so this is safe alongside superviseTunnel's own
	// shutdownSupervisor call on Ctrl-C.
	defer shutdownSupervisor(sup)
	if err != nil {
		return err
	}
	if opts.OnEstablished != nil {
		opts.OnEstablished()
	}

	progress.Start("server", "discovering or starting remote server")
	state, reused, err := EnsureRemoteServer(transport, version.Version, "")
	if err != nil {
		progress.Fail(err, "check ~/.ocode/remote/serve.log on the remote")
		return err
	}
	if reused && state.Outdated {
		progress.Done(fmt.Sprintf("reusing existing server v%s (older than local v%s; restart it to upgrade)", state.Version, version.Version))
	} else if reused {
		progress.Done("reusing existing server")
	} else {
		progress.Done("started fresh")
	}

	if opts.Target.Kind == KindWSL {
		progress.Start("open", "opening browser")
		url := fmt.Sprintf("http://localhost:%d/#token=%s", state.Port, state.Token)
		if err := openBrowserURL(url); err != nil {
			progress.Fail(err, "")
			return err
		}
		progress.Done("")
		fmt.Fprintln(out, "Remote server running inside WSL; this command can now exit — the server keeps running.")
		return nil
	}

	progress.Start("tunnel", "opening SSH tunnel")
	localPort, tunnelCmd, err := startTunnelWithRetry(sup, opts.Target, state.Port, state.BrowsePort)
	if err != nil {
		progress.Fail(err, "")
		return err
	}
	progress.Done(fmt.Sprintf("localhost:%d → remote:%d", localPort, state.Port))

	// startTunnelWithRetry only starts the `ssh -N -L` process; it never
	// waits for the forwarding to actually establish. Without this check, a
	// remote sshd that refuses forwarding, or a network drop mid-handshake,
	// would leave a live ssh process but a dead local port — and the
	// browser would open against it with no error surfaced anywhere until
	// superviseTunnel eventually notices the process died.
	progress.Start("ready", "waiting for tunnel to accept connections")
	if err := waitForTunnelReady(localPort); err != nil {
		progress.Fail(err, "check remote sshd's AllowTcpForwarding setting and your network")
		return err
	}
	progress.Done("")

	progress.Start("open", "opening browser")
	url := fmt.Sprintf("http://localhost:%d/#token=%s", localPort, state.Token)
	if err := openBrowserURL(url); err != nil {
		progress.Fail(err, "")
		// The deferred shutdownSupervisor above tears the tunnel down on
		// this return, same as every other failure path here.
		return err
	}
	progress.Done("")

	fm := NewForwardManager(sup, opts.Target)
	if opts.PortMapHook != nil {
		if maps, err := opts.PortMapHook.Load(); err != nil {
			fmt.Fprintf(out, "port maps: load failed: %v\n", err)
		} else {
			for _, pm := range maps {
				if !pm.Enabled {
					continue
				}
				if err := fm.Start(pm); err != nil {
					fmt.Fprintf(out, "port maps: %v\n", err)
				} else {
					fmt.Fprintf(out, "port map active: localhost:%d → remote:%d\n", pm.LocalPort, pm.RemotePort)
				}
			}
		}
	}

	fmt.Fprintln(out, "Tunnel active. Press Ctrl-C to close it (the remote server keeps running).")
	if opts.PortMapHook != nil {
		fmt.Fprintln(out, "Type /port for extra port forwards (add/remove/enable/disable/status).")
	}
	return superviseTunnel(sup, tunnelCmd, fm, opts.PortMapHook, out)
}

// shutdownSupervisor shuts sup down with the standard 5s grace timeout used
// everywhere a connect flow tears down its supervisor. Errors are
// intentionally swallowed — the caller is already on an error/exit path and
// a shutdown failure has nothing further for it to do.
func shutdownSupervisor(sup *tool.ProcessSupervisor) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = sup.Shutdown(ctx)
}

// openBrowserURL opens url in the platform default browser. Duplicated
// (deliberately, it's five lines) rather than exported from
// internal/server, to avoid remotecli/remote depending on the server
// package for one helper.
func openBrowserURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return fmt.Errorf("unsupported platform %q for opening a browser", runtime.GOOS)
	}
	return cmd.Start()
}

// startTunnelWithRetry picks a free local API port and starts the tunnel; per
// the spec's error-handling table, a bind failure (port grabbed by another
// process between FreeLocalPort's probe and ssh's actual bind — an
// accepted, narrow TOCTOU race) gets exactly one retry with a fresh port
// before the failure is surfaced with ssh's own stderr.
//
// The browse forward keeps the remote browse port number: ConnectWeb opens
// the remote server's page directly through the API tunnel, so its
// /api/browse/config answer names the remote browse port and the browser
// reaches it only on the same local number.
func startTunnelWithRetry(sup *tool.ProcessSupervisor, target Target, remotePort, browsePort int) (localPort int, tunnelCmd *exec.Cmd, err error) {
	// Reclaim the fixed browse port if a stale ocode tunnel holds it from a
	// previous ungraceful exit. Every attempt shares the same browse port, so
	// one reclaim before the loop covers all of them.
	if err := reclaimStaleTunnelPort(browsePort); err != nil {
		log.Printf("remote: reclaim browse port %d: %v", browsePort, err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		localPort, err = FreeLocalPort()
		if err != nil {
			return 0, nil, err
		}
		tunnelCmd, err = StartTunnel(sup, target, localPort, remotePort, browsePort, browsePort)
		if err == nil {
			return localPort, tunnelCmd, nil
		}
	}
	return 0, nil, fmt.Errorf("open ssh tunnel after retry: %w", err)
}

// tunnelReadyAttempts/Interval bound how long waitForTunnelReady polls a
// freshly started tunnel before giving up. Package-level vars (not consts)
// so tests can shrink them instead of taking seconds per run.
var (
	tunnelReadyAttempts = 25
	tunnelReadyInterval = 200 * time.Millisecond
)

// waitForTunnelReady dials 127.0.0.1:localPort in a bounded retry loop
// (tunnelReadyAttempts × tunnelReadyInterval, 5s total at the defaults),
// closing the connection immediately on success. Returns the last dial
// error if no attempt succeeds in time.
func waitForTunnelReady(localPort int) error {
	addr := fmt.Sprintf("127.0.0.1:%d", localPort)
	var lastErr error
	for i := 0; i < tunnelReadyAttempts; i++ {
		conn, err := net.DialTimeout("tcp", addr, tunnelReadyInterval)
		if err == nil {
			conn.Close()
			return nil
		}
		lastErr = err
		time.Sleep(tunnelReadyInterval)
	}
	return fmt.Errorf("tunnel at %s never accepted a connection: %w", addr, lastErr)
}

// superviseTunnel blocks until either the tunnel process exits on its own
// (reported as an error — the connection is gone) or the user sends
// SIGINT/SIGTERM (reported as nil — a clean, requested disconnect). The
// tunnel's own process group (StartSupervised via setProcGroup) is separate
// from this process's, so a terminal Ctrl-C does not reach it automatically
// — this signal handler explicitly kills it on the way out.
// superviseTunnel waits for the fixed tunnel to die or Ctrl-C, meanwhile
// running any "/port ..." line typed on stdin against hook (nil hook: stdin
// is simply not read, matching the pre-/port behavior exactly). fm is always
// constructed (even with a nil hook) so a future line-reading feature has
// somewhere to act; today it only ever gets used via hook.Handle.
func superviseTunnel(sup *tool.ProcessSupervisor, tunnelCmd *exec.Cmd, fm *ForwardManager, hook PortMapHook, out io.Writer) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	waitCh := make(chan error, 1)
	go func() { waitCh <- tunnelCmd.Wait() }()

	var lineCh chan string
	if hook != nil {
		lineCh = make(chan string)
		go func() {
			defer close(lineCh)
			scanner := bufio.NewScanner(os.Stdin)
			for scanner.Scan() {
				lineCh <- scanner.Text()
			}
			if err := scanner.Err(); err != nil {
				log.Printf("remote: reading /port commands from stdin: %v", err)
			}
		}()
	}

	for {
		select {
		case err := <-waitCh:
			if err != nil {
				return fmt.Errorf("tunnel closed unexpectedly: %w", err)
			}
			return fmt.Errorf("tunnel closed unexpectedly")
		case <-sigCh:
			shutdownSupervisor(sup)
			<-waitCh
			return nil
		case line, ok := <-lineCh:
			if !ok {
				// stdin closed (e.g. piped/non-interactive invocation):
				// stop reading it, keep supervising the tunnel.
				lineCh = nil
				continue
			}
			output, handled := hook.Handle(fm, line)
			if !handled {
				output = "unrecognized command; try: /port [status|add <remotePort>[:<localPort>]|remove <remotePort>|enable <remotePort>|disable <remotePort>]"
			}
			if output != "" {
				fmt.Fprintln(out, output)
			}
		}
	}
}

// buildSyncPayloadFn is BuildSyncPayload, overridable in tests so the source
// fingerprint gate can be shown to skip the build itself.
var buildSyncPayloadFn = BuildSyncPayload

// runSyncStage builds and pushes the credential/config payload, honoring two
// skip-if-unchanged gates (both bypassed by force). The first is the in-memory
// source fingerprint (syncFingerprint), checked before the payload is built, so
// an unchanged tree costs only stat calls. The second is the persisted per-host
// payload hash, checked after the build. The caller decides what to do with
// errors: the CLI call site warns-and-continues, while
// RemoteWorkspace.Connect treats it as fatal per the no-fallback rule.
func runSyncStage(progress *Progress, transport Transport, hostKey, ver string, force bool) error {
	progress.Start("sync", "syncing credentials")

	// The fingerprint is taken BEFORE the build: a source edited while the payload
	// is built must not be masked by a fingerprint taken after the edit.
	fp, fpErr := syncFingerprint()
	if fpErr != nil {
		log.Printf("sync: source fingerprint for %s failed, running the full sync: %v", hostKey, fpErr)
	}
	if !force && fpErr == nil {
		if stored, ok := storedSyncFingerprint(hostKey); ok && stored == fp {
			progress.Done("unchanged, skipped")
			return nil
		}
	}

	payload, err := buildSyncPayloadFn()
	if err != nil {
		progress.Warn("build payload failed: " + err.Error())
		return err
	}
	hash, err := PayloadHash(payload)
	if err != nil {
		progress.Warn("hash payload failed: " + err.Error())
		return err
	}
	if !force {
		if cached, ok := CachedHash(hostKey); ok && cached == hash {
			if fpErr == nil {
				setSyncFingerprint(hostKey, fp)
			}
			progress.Done("unchanged, skipped")
			return nil
		}
	}

	gated, sentCreds := gateCredentialFiles(payload, CachedCredentialHashes(hostKey), force)
	frame, err := EncodeFrame(ver, gated)
	if err != nil {
		progress.Warn("encode payload failed: " + err.Error())
		return err
	}

	res, err := transport.ExecStdin(
		shellQuotePath(RemoteBinaryPath(ver))+" remote-receive-config",
		bytes.NewReader(frame),
	)
	if err != nil || res.ExitCode != 0 {
		if err == nil {
			err = fmt.Errorf("exit %d", res.ExitCode)
		}
		// Fold the remote's stderr in. It is where the actionable reason lives
		// (e.g. the receiver refusing to overwrite a config it cannot merge), and
		// returning a bare "exit 1" left the caller unable to say anything useful.
		if stderr := strings.TrimSpace(res.Stderr); stderr != "" {
			err = fmt.Errorf("%w: %s", err, stderr)
		}
		// A failed push leaves the host in an unknown state, so forget its
		// fingerprint: the next attempt runs the full path, never the gate.
		clearSyncFingerprint(hostKey)
		progress.Warn(fmt.Sprintf("remote-receive-config failed: %v", err))
		return err
	}

	// The send succeeded, so the host holds the state fp describes. Record it
	// now, whether or not the disk cache write below succeeds: the cache is a
	// separate record, and a write failure must not force a rebuild next time.
	if fpErr == nil {
		setSyncFingerprint(hostKey, fp)
	}
	if err := RecordCredentialHashes(hostKey, sentCreds); err != nil {
		// Non-fatal: worst case the credentials are re-pushed next sync.
		progress.Warn("record credential hashes failed: " + err.Error())
	}
	if err := SetCachedHash(hostKey, hash); err != nil {
		// Non-fatal: the sync itself succeeded, only the local cache write
		// failed — next connect just re-syncs unnecessarily.
		progress.Done("synced (cache write failed)")
		return nil
	}
	progress.Done("synced")
	return nil
}
